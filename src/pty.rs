//! One pane = one pseudo-terminal + one VT emulator.
//!
//! Each pane owns two threads: a reader that feeds bytes into the emulator and
//! nudges the UI, and a waiter that reports the child's exit. Nothing polls;
//! the main loop only wakes when there is genuinely something to draw.

use std::collections::BTreeMap;
use std::io::{Read, Write};
use std::path::PathBuf;
use std::sync::mpsc::Sender;
use std::sync::{Arc, Mutex};

use anyhow::{Context, Result};
use portable_pty::{ChildKiller, CommandBuilder, MasterPty, PtySize, native_pty_system};
use ratatui::style::Color;

use crate::event::{Ev, ExitInfo};
use crate::layout::PaneId;

/// Escape sequences the emulator handles out-of-band.
#[derive(Default, Debug)]
pub struct Hooks {
    pub title: Option<String>,
    pub bell: bool,
}

impl vt100::Callbacks for Hooks {
    fn audible_bell(&mut self, _: &mut vt100::Screen) {
        self.bell = true;
    }

    fn set_window_title(&mut self, _: &mut vt100::Screen, title: &[u8]) {
        let title = String::from_utf8_lossy(title).trim().to_string();
        self.title = (!title.is_empty()).then_some(title);
    }
}

pub type Term = vt100::Parser<Hooks>;

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Status {
    Running,
    Exited { code: u32, signal: Option<String> },
}

impl Status {
    pub fn is_running(&self) -> bool {
        matches!(self, Status::Running)
    }
}

/// Everything needed to (re)start a pane's program.
#[derive(Debug, Clone)]
pub struct Spec {
    pub label: String,
    pub icon: String,
    pub argv: Vec<String>,
    pub cwd: Option<PathBuf>,
    pub env: BTreeMap<String, String>,
}

pub struct Pane {
    pub id: PaneId,
    pub spec: Spec,
    pub accent: Color,
    pub term: Arc<Mutex<Term>>,
    pub status: Status,
    /// Output arrived while this pane was not focused.
    pub activity: bool,
    /// Bell rang while this pane was not focused.
    pub bell: bool,
    /// Included in broadcasts and prompt sends when the target is "marked".
    pub marked: bool,
    /// Lines scrolled back from the live edge; 0 means following output.
    pub scroll: usize,
    pub size: (u16, u16),
    scrollback_len: usize,
    writer: Option<Box<dyn Write + Send>>,
    master: Box<dyn MasterPty + Send>,
    killer: Box<dyn ChildKiller + Send + Sync>,
}

impl Pane {
    pub fn spawn(
        id: PaneId,
        spec: Spec,
        accent: Color,
        size: (u16, u16),
        scrollback_len: usize,
        tx: Sender<Ev>,
    ) -> Result<Pane> {
        anyhow::ensure!(!spec.argv.is_empty(), "no command to run");
        let (rows, cols) = (size.0.max(1), size.1.max(1));

        let pty = native_pty_system();
        let pair = pty
            .openpty(PtySize {
                rows,
                cols,
                pixel_width: 0,
                pixel_height: 0,
            })
            .context("opening a pty")?;

        let mut cmd = CommandBuilder::new(&spec.argv[0]);
        for arg in &spec.argv[1..] {
            cmd.arg(arg);
        }
        let cwd = spec
            .cwd
            .clone()
            .or_else(|| std::env::current_dir().ok())
            .filter(|p| p.is_dir());
        if let Some(dir) = cwd {
            cmd.cwd(dir);
        }
        cmd.env("TERM", "xterm-256color");
        cmd.env("COLORTERM", "truecolor");
        cmd.env("FEATHER", "1");
        cmd.env("FEATHER_PANE", id.to_string());
        for (k, v) in &spec.env {
            cmd.env(k, v);
        }

        let mut child = pair
            .slave
            .spawn_command(cmd)
            .with_context(|| format!("starting `{}`", spec.argv.join(" ")))?;
        // Closing our copy of the slave lets the child see EOF when it exits.
        drop(pair.slave);

        let killer = child.clone_killer();
        let mut reader = pair.master.try_clone_reader().context("pty reader")?;
        let writer = pair.master.take_writer().context("pty writer")?;

        let term = Arc::new(Mutex::new(vt100::Parser::new_with_callbacks(
            rows,
            cols,
            scrollback_len,
            Hooks::default(),
        )));

        {
            let term = Arc::clone(&term);
            let tx = tx.clone();
            std::thread::Builder::new()
                .name(format!("feather-pty-{id}"))
                .spawn(move || {
                    let mut buf = [0u8; 16 * 1024];
                    loop {
                        match reader.read(&mut buf) {
                            Ok(0) | Err(_) => break,
                            Ok(n) => {
                                if let Ok(mut t) = term.lock() {
                                    t.process(&buf[..n]);
                                }
                                if tx.send(Ev::Output(id)).is_err() {
                                    break;
                                }
                            }
                        }
                    }
                })
                .context("spawning pty reader")?;
        }

        std::thread::Builder::new()
            .name(format!("feather-wait-{id}"))
            .spawn(move || {
                let status = child.wait();
                // Give the reader a moment to drain the child's last words.
                std::thread::sleep(std::time::Duration::from_millis(40));
                let info = match status {
                    Ok(s) => ExitInfo {
                        code: s.exit_code(),
                        signal: None,
                    },
                    Err(e) => ExitInfo {
                        code: 1,
                        signal: Some(e.to_string()),
                    },
                };
                let _ = tx.send(Ev::Exited(id, info));
            })
            .context("spawning pty waiter")?;

        Ok(Pane {
            id,
            spec,
            accent,
            term,
            status: Status::Running,
            activity: false,
            bell: false,
            marked: false,
            scroll: 0,
            size: (rows, cols),
            scrollback_len,
            writer: Some(writer),
            master: pair.master,
            killer,
        })
    }

    /// Send raw bytes to the child. Any write error means the child is gone,
    /// which the waiter thread will report; we drop the bytes quietly.
    pub fn write(&mut self, bytes: &[u8]) {
        if bytes.is_empty() || !self.status.is_running() {
            return;
        }
        if let Some(w) = self.writer.as_mut() {
            if w.write_all(bytes).is_err() || w.flush().is_err() {
                self.writer = None;
            }
        }
        // Typing should snap the view back to the live edge.
        self.set_scroll(0);
    }

    pub fn resize(&mut self, rows: u16, cols: u16) {
        let (rows, cols) = (rows.max(1), cols.max(1));
        if self.size == (rows, cols) {
            return;
        }
        self.size = (rows, cols);
        let _ = self.master.resize(PtySize {
            rows,
            cols,
            pixel_width: 0,
            pixel_height: 0,
        });
        if let Ok(mut t) = self.term.lock() {
            t.screen_mut().set_size(rows, cols);
        }
    }

    pub fn set_scroll(&mut self, lines: usize) {
        let lines = lines.min(self.scrollback_len);
        if self.scroll == lines {
            return;
        }
        self.scroll = lines;
        if let Ok(mut t) = self.term.lock() {
            t.screen_mut().set_scrollback(lines);
        }
    }

    pub fn scroll_by(&mut self, delta: isize) {
        let next = (self.scroll as isize + delta).max(0) as usize;
        self.set_scroll(next);
    }

    /// Title reported by the child via OSC, if it set one.
    pub fn title(&self) -> Option<String> {
        self.term.lock().ok()?.callbacks().title.clone()
    }

    /// Take the pending bell, if any.
    pub fn take_bell(&mut self) -> bool {
        let rang = self
            .term
            .lock()
            .ok()
            .map(|mut t| std::mem::take(&mut t.callbacks_mut().bell))
            .unwrap_or(false);
        if rang {
            self.bell = true;
        }
        rang
    }

    pub fn bracketed_paste(&self) -> bool {
        self.term
            .lock()
            .map(|t| t.screen().bracketed_paste())
            .unwrap_or(false)
    }

    pub fn application_cursor(&self) -> bool {
        self.term
            .lock()
            .map(|t| t.screen().application_cursor())
            .unwrap_or(false)
    }

    pub fn mouse_mode(&self) -> vt100::MouseProtocolMode {
        self.term
            .lock()
            .map(|t| t.screen().mouse_protocol_mode())
            .unwrap_or(vt100::MouseProtocolMode::None)
    }

    pub fn mouse_encoding(&self) -> vt100::MouseProtocolEncoding {
        self.term
            .lock()
            .map(|t| t.screen().mouse_protocol_encoding())
            .unwrap_or(vt100::MouseProtocolEncoding::Default)
    }

    pub fn kill(&mut self) {
        let _ = self.killer.kill();
    }

    pub fn display_name(&self) -> String {
        match self.title() {
            Some(t) if t != self.spec.label => format!("{} · {t}", self.spec.label),
            _ => self.spec.label.clone(),
        }
    }
}

impl Drop for Pane {
    fn drop(&mut self) {
        if self.status.is_running() {
            let _ = self.killer.kill();
        }
    }
}
