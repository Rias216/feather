//! Application state and behaviour.
//!
//! `App` owns the panes, the layout tree and the current input mode. It knows
//! nothing about drawing — `ui` reads it, and `main` feeds it events — which
//! keeps the same state usable from both the terminal and the window backend.

use std::collections::BTreeMap;
use std::sync::mpsc::Sender;
use std::time::{Duration, Instant};

use anyhow::{Context, Result};
use ratatui::crossterm::event::{
    KeyCode, KeyEvent, KeyEventKind, KeyModifiers, MouseButton, MouseEvent, MouseEventKind,
};
use ratatui::layout::Rect;
use ratatui::style::Color;

use crate::config::{Agent, BorderStyle, Config, PresetLayout, which};
use crate::event::{Ev, ExitInfo};
use crate::keys::{self, Chord};
use crate::layout::{Axis, Dir, Node, PaneId, neighbor};
use crate::pty::{Pane, Spec, Status};

/// How long a message sits in the status bar before fading away.
const TOAST_LIFE: Duration = Duration::from_secs(5);
/// Rows scrolled per wheel notch, matching what terminals conventionally do.
const WHEEL_LINES: usize = 3;

// ---------------------------------------------------------------------------
// Modes
// ---------------------------------------------------------------------------

pub enum Mode {
    /// Keys go to the focused pane.
    Normal,
    /// The leader was pressed; the next key is a feather command.
    Leader,
    /// Reading scrollback; keys move the view instead of reaching the child.
    Scroll,
    /// Fuzzy launcher over agents, presets and commands.
    Palette(Picker),
    /// One line of text, on its way to every marked pane at once.
    Prompt(Editor),
    /// Help overlay.
    Help,
}

impl Mode {
    pub fn is_overlay(&self) -> bool {
        matches!(self, Mode::Palette(_) | Mode::Help)
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Level {
    Info,
    Warn,
    Error,
}

pub struct Toast {
    pub text: String,
    pub level: Level,
    pub at: Instant,
}

// ---------------------------------------------------------------------------
// Actions
// ---------------------------------------------------------------------------

/// Everything feather can be asked to do. The leader keymap and the command
/// palette are two front ends onto this one list.
#[derive(Debug, Clone)]
pub enum Action {
    Launch { agent: String, axis: Option<Axis> },
    OpenPreset(String),
    Split(Axis),
    Focus(Dir),
    FocusCycle(i32),
    FocusIndex(usize),
    MovePane(i32),
    Resize(Dir),
    Zoom,
    Rotate,
    Balance,
    CycleLayout,
    Close,
    Restart,
    Mark,
    MarkAll,
    Prompt,
    Palette,
    ScrollMode,
    Help,
    WriteConfig,
    Quit,
}

// ---------------------------------------------------------------------------
// Palette
// ---------------------------------------------------------------------------

#[derive(Clone)]
pub struct Item {
    pub icon: String,
    pub label: String,
    pub hint: String,
    pub accent: Option<Color>,
    pub action: Action,
}

pub struct Picker {
    pub query: String,
    pub items: Vec<Item>,
    /// Indices into `items`, best match first.
    pub hits: Vec<usize>,
    pub sel: usize,
}

impl Picker {
    fn new(items: Vec<Item>) -> Picker {
        let mut p = Picker {
            hits: (0..items.len()).collect(),
            items,
            query: String::new(),
            sel: 0,
        };
        p.refilter();
        p
    }

    fn refilter(&mut self) {
        let q = self.query.trim();
        let mut scored: Vec<(i32, usize)> = self
            .items
            .iter()
            .enumerate()
            .filter_map(|(i, it)| score(&it.label, q).map(|s| (s, i)))
            .collect();
        // Higher score first, then original order so equal matches stay stable.
        scored.sort_by(|a, b| b.0.cmp(&a.0).then(a.1.cmp(&b.1)));
        self.hits = scored.into_iter().map(|(_, i)| i).collect();
        self.sel = self.sel.min(self.hits.len().saturating_sub(1));
    }

    pub fn selected(&self) -> Option<&Item> {
        self.items.get(*self.hits.get(self.sel)?)
    }

    fn step(&mut self, delta: i32) {
        if self.hits.is_empty() {
            return;
        }
        let n = self.hits.len() as i32;
        self.sel = (((self.sel as i32 + delta) % n + n) % n) as usize;
    }
}

/// Subsequence match with the usual niceties: consecutive runs and matches at
/// word starts score higher, and shorter labels win ties.
pub fn score(hay: &str, needle: &str) -> Option<i32> {
    if needle.is_empty() {
        return Some(0);
    }
    let hay: Vec<char> = hay.chars().flat_map(char::to_lowercase).collect();
    let needle: Vec<char> = needle.chars().flat_map(char::to_lowercase).collect();

    let mut total = 0i32;
    let mut at = 0usize;
    let mut prev: Option<usize> = None;
    for want in needle {
        let found = hay[at..].iter().position(|c| *c == want)? + at;
        let boundary = found == 0 || !hay[found - 1].is_alphanumeric();
        total += 10;
        if prev == Some(found.saturating_sub(1)) {
            total += 15;
        }
        if boundary {
            total += 20;
        }
        if prev.is_none() {
            // Prefer matches that start early in the label.
            total -= (found as i32).min(20);
        }
        prev = Some(found);
        at = found + 1;
    }
    Some(total - (hay.len() as i32) / 8)
}

// ---------------------------------------------------------------------------
// Prompt editor
// ---------------------------------------------------------------------------

/// A single line of text with a cursor. Deliberately small: this is a prompt
/// box, not an editor, and anything longer is better pasted in.
#[derive(Default)]
pub struct Editor {
    pub text: String,
    /// Byte offset into `text`; always on a character boundary.
    pub cursor: usize,
    pub hist: Option<usize>,
}

impl Editor {
    fn insert(&mut self, c: char) {
        self.text.insert(self.cursor, c);
        self.cursor += c.len_utf8();
    }

    fn backspace(&mut self) {
        if let Some(c) = self.text[..self.cursor].chars().next_back() {
            self.cursor -= c.len_utf8();
            self.text.remove(self.cursor);
        }
    }

    fn delete(&mut self) {
        if self.cursor < self.text.len() {
            self.text.remove(self.cursor);
        }
    }

    fn left(&mut self) {
        if let Some(c) = self.text[..self.cursor].chars().next_back() {
            self.cursor -= c.len_utf8();
        }
    }

    fn right(&mut self) {
        if let Some(c) = self.text[self.cursor..].chars().next() {
            self.cursor += c.len_utf8();
        }
    }

    /// Delete the word before the cursor, skipping any run of spaces first.
    fn delete_word(&mut self) {
        let head = &self.text[..self.cursor];
        let trimmed = head.trim_end();
        let start = match trimmed.rfind(char::is_whitespace) {
            Some(i) => i + 1,
            None => 0,
        };
        self.text.replace_range(start..self.cursor, "");
        self.cursor = start;
    }

    fn set(&mut self, s: &str) {
        self.text = s.to_string();
        self.cursor = self.text.len();
    }
}

// ---------------------------------------------------------------------------
// App
// ---------------------------------------------------------------------------

pub struct App {
    pub cfg: Config,
    pub leader: Chord,
    pub panes: Vec<Pane>,
    pub root: Option<Node>,
    pub focus: PaneId,
    /// Last computed tile rectangles, in tree order.
    pub geom: Vec<(PaneId, Rect)>,
    pub zoom: bool,
    pub mode: Mode,
    pub toast: Option<Toast>,
    /// Set when the tree came from a named layout and has not been edited since.
    pub layout_hint: Option<PresetLayout>,
    pub area: Rect,
    pub dirty: bool,
    pub quit: bool,
    pub history: Vec<String>,
    pub selection: Option<Selection>,
    next_id: PaneId,
    accent_i: usize,
    drag: Option<Drag>,
    tx: Sender<Ev>,
}

/// An in-progress border drag, which resizes the tile it was grabbed from.
struct Drag {
    pane: PaneId,
    dir: Dir,
}

/// A run of text a pointer has swept out, in cells relative to a pane's inner
/// area. Only window mode sets one: inside a terminal, the host's own selection
/// still works with shift held, and second-guessing it would be worse.
#[derive(Clone, Copy, PartialEq, Eq)]
pub struct Selection {
    pub pane: PaneId,
    pub anchor: (u16, u16),
    pub head: (u16, u16),
}

impl Selection {
    /// The pair in reading order, whichever way the pointer travelled.
    pub fn bounds(&self) -> ((u16, u16), (u16, u16)) {
        if self.anchor <= self.head {
            (self.anchor, self.head)
        } else {
            (self.head, self.anchor)
        }
    }

    /// Both ends are inclusive, so the cell under the pointer is part of it.
    pub fn contains(&self, row: u16, col: u16) -> bool {
        let (from, to) = self.bounds();
        (row, col) >= from && (row, col) <= to
    }

    pub fn is_empty(&self) -> bool {
        self.anchor == self.head
    }
}

impl App {
    pub fn new(cfg: Config, tx: Sender<Ev>) -> App {
        let leader = Chord::parse(&cfg.leader).unwrap_or(Chord {
            code: KeyCode::Char('b'),
            mods: KeyModifiers::CONTROL,
        });
        App {
            cfg,
            leader,
            panes: Vec::new(),
            root: None,
            focus: 0,
            geom: Vec::new(),
            zoom: false,
            mode: Mode::Normal,
            toast: None,
            layout_hint: None,
            area: Rect::ZERO,
            dirty: true,
            quit: false,
            history: Vec::new(),
            selection: None,
            next_id: 1,
            accent_i: 0,
            drag: None,
            tx,
        }
    }

    // -- lookups ------------------------------------------------------------

    pub fn pane(&self, id: PaneId) -> Option<&Pane> {
        self.panes.iter().find(|p| p.id == id)
    }

    pub fn pane_mut(&mut self, id: PaneId) -> Option<&mut Pane> {
        self.panes.iter_mut().find(|p| p.id == id)
    }

    pub fn focused(&self) -> Option<&Pane> {
        self.pane(self.focus)
    }

    /// Pane ids in tree order, which is also the order they are numbered in.
    pub fn order(&self) -> Vec<PaneId> {
        self.root.as_ref().map(Node::panes).unwrap_or_default()
    }

    pub fn marked(&self) -> Vec<PaneId> {
        self.panes.iter().filter(|p| p.marked).map(|p| p.id).collect()
    }

    /// Who a prompt goes to: every marked pane, or just the focused one.
    pub fn targets(&self) -> Vec<PaneId> {
        let marked = self.marked();
        if marked.is_empty() {
            self.order().into_iter().filter(|id| *id == self.focus).collect()
        } else {
            // Keep tree order rather than mark order, so it reads left to right.
            self.order().into_iter().filter(|id| marked.contains(id)).collect()
        }
    }

    // -- selection ----------------------------------------------------------

    pub fn begin_selection(&mut self, pane: PaneId, row: u16, col: u16) {
        self.selection = Some(Selection {
            pane,
            anchor: (row, col),
            head: (row, col),
        });
        self.dirty = true;
    }

    pub fn extend_selection(&mut self, row: u16, col: u16) {
        if let Some(s) = &mut self.selection {
            if s.head != (row, col) {
                s.head = (row, col);
                self.dirty = true;
            }
        }
    }

    pub fn clear_selection(&mut self) {
        if self.selection.take().is_some() {
            self.dirty = true;
        }
    }

    /// The text the selection covers, read straight out of the emulator so it
    /// matches what is on screen, scrollback position included.
    pub fn selected_text(&self) -> Option<String> {
        let sel = self.selection?;
        if sel.is_empty() {
            return None;
        }
        let pane = self.pane(sel.pane)?;
        let (from, to) = sel.bounds();
        let term = pane.term.lock().ok()?;
        let text = term
            .screen()
            .contents_between(from.0, from.1, to.0, to.1.saturating_add(1));
        (!text.trim().is_empty()).then_some(text)
    }

    pub fn say(&mut self, level: Level, text: impl Into<String>) {
        self.toast = Some(Toast {
            text: text.into(),
            level,
            at: Instant::now(),
        });
        self.dirty = true;
    }

    // -- geometry -----------------------------------------------------------

    /// The region the tiles live in: everything above the status bar.
    pub fn tiles_area(&self) -> Rect {
        let mut a = self.area;
        a.height = a.height.saturating_sub(1);
        a
    }

    /// Where the content of a tile goes, once its border is accounted for.
    pub fn inner(&self, rect: Rect) -> Rect {
        if self.cfg.border == BorderStyle::None {
            return rect;
        }
        Rect {
            x: rect.x.saturating_add(1),
            y: rect.y.saturating_add(1),
            width: rect.width.saturating_sub(2),
            height: rect.height.saturating_sub(2),
        }
    }

    /// Lay out the tree without touching any pane. Used by drag-resize, which
    /// needs to try several weights per mouse move.
    fn compute_geom(&self) -> Vec<(PaneId, Rect)> {
        let area = self.tiles_area();
        match &self.root {
            None => Vec::new(),
            Some(_) if self.zoom => vec![(self.focus, area)],
            Some(root) => root.geometry(area, self.cfg.gap),
        }
    }

    /// Re-tile, then tell every visible pane its new size. Panes hidden behind
    /// a zoom keep their old size and are resized when the zoom is released.
    pub fn relayout(&mut self) {
        // Cells move under a selection when the tiling changes, so it goes.
        self.selection = None;
        self.geom = self.compute_geom();
        let border = self.cfg.border;
        for (id, rect) in &self.geom {
            let inner = if border == BorderStyle::None {
                *rect
            } else {
                Rect {
                    x: rect.x.saturating_add(1),
                    y: rect.y.saturating_add(1),
                    width: rect.width.saturating_sub(2),
                    height: rect.height.saturating_sub(2),
                }
            };
            if let Some(p) = self.panes.iter_mut().find(|p| p.id == *id) {
                p.resize(inner.height, inner.width);
            }
        }
        self.dirty = true;
    }

    pub fn rect_of(&self, id: PaneId) -> Option<Rect> {
        self.geom.iter().find(|(p, _)| *p == id).map(|(_, r)| *r)
    }

    /// Split along whichever way leaves two tiles closest to square. Cells are
    /// about twice as tall as they are wide, hence the factor.
    fn auto_axis(&self) -> Axis {
        match self.rect_of(self.focus) {
            Some(r) if r.width >= r.height.saturating_mul(2) => Axis::Horizontal,
            Some(_) => Axis::Vertical,
            None => Axis::Horizontal,
        }
    }

    // -- panes --------------------------------------------------------------

    /// Turn an agent name into something runnable, resolving the empty command
    /// to the configured shell and failing early if the binary is missing.
    pub fn spec_for(&self, name: &str) -> Result<Spec> {
        let agent = self.cfg.agent(name);
        let argv = match agent {
            Some(a) if !a.argv.is_empty() => a.argv.clone(),
            // Both an unknown name and the shell agent land on the shell, but an
            // unknown name is almost always a typo, so say so instead.
            Some(_) => self.cfg.shell.clone(),
            None => anyhow::bail!("no agent named `{name}`"),
        };
        let head = argv.first().context("empty command")?;
        anyhow::ensure!(
            which(head).is_some(),
            "`{head}` is not on PATH — install it, or point an [[agent]] at it in your config"
        );
        Ok(Spec {
            label: name.to_string(),
            icon: agent.map(|a| a.icon.clone()).unwrap_or_default(),
            argv,
            cwd: agent.and_then(|a| a.cwd.clone()),
            env: agent.map(|a| a.env.clone()).unwrap_or_default(),
        })
    }

    /// Build a spec for a bare command line, used by `feather -- cmd args`.
    pub fn spec_for_argv(&self, argv: Vec<String>) -> Result<Spec> {
        let head = argv.first().context("empty command")?.clone();
        anyhow::ensure!(which(&head).is_some(), "`{head}` is not on PATH");
        let label = std::path::Path::new(&head)
            .file_stem()
            .map(|s| s.to_string_lossy().into_owned())
            .unwrap_or(head);
        Ok(Spec {
            label,
            icon: String::new(),
            argv,
            cwd: None,
            env: BTreeMap::new(),
        })
    }

    fn next_accent(&mut self, preferred: Option<Color>) -> Color {
        if let Some(c) = preferred {
            return c;
        }
        let c = self.cfg.theme.accent_n(self.accent_i);
        self.accent_i += 1;
        c
    }

    /// Start a program in a new tile next to the focused one. `axis` of `None`
    /// picks whichever split keeps the tiles closest to square.
    pub fn open(&mut self, spec: Spec, accent: Option<Color>, axis: Option<Axis>) -> Result<PaneId> {
        let id = self.next_id;
        let backup = self.root.clone();

        // Place the tile first so we can measure it, and only then spawn: a pty
        // started at the wrong size makes full-screen TUIs redraw twice.
        self.root = Some(match self.root.take() {
            None => Node::leaf(id),
            Some(mut root) => {
                let axis = axis.unwrap_or_else(|| self.auto_axis());
                if !root.split(self.focus, id, axis) {
                    root = Node::Split {
                        axis,
                        children: vec![root, Node::leaf(id)],
                        weights: vec![0.5, 0.5],
                    };
                }
                root.flatten()
            }
        });

        self.geom = self.compute_geom();
        let rect = self.rect_of(id).unwrap_or_else(|| self.tiles_area());
        let inner = self.inner(rect);
        let accent = self.next_accent(accent);

        match Pane::spawn(
            id,
            spec,
            accent,
            (inner.height, inner.width),
            self.cfg.scrollback,
            self.tx.clone(),
        ) {
            Ok(pane) => {
                self.panes.push(pane);
                self.next_id += 1;
                self.focus = id;
                self.zoom = false;
                if backup.is_some() {
                    self.layout_hint = None;
                }
                self.relayout();
                Ok(id)
            }
            Err(e) => {
                self.root = backup;
                self.geom = self.compute_geom();
                Err(e)
            }
        }
    }

    pub fn open_agent(&mut self, name: &str, axis: Option<Axis>) -> Result<PaneId> {
        let spec = self.spec_for(name)?;
        let accent = self.cfg.agent(name).and_then(|a| a.accent);
        self.open(spec, accent, axis)
    }

    /// Replace the whole layout with a named preset.
    pub fn open_preset(&mut self, name: &str) -> Result<()> {
        let preset = self
            .cfg
            .preset(name)
            .cloned()
            .with_context(|| format!("no preset named `{name}`"))?;
        anyhow::ensure!(!preset.panes.is_empty(), "preset `{name}` has no panes");

        // Build every pane before disturbing the current layout, so a preset
        // that names a missing binary leaves what is on screen alone.
        let specs: Vec<(Spec, Option<Color>)> = preset
            .panes
            .iter()
            .map(|n| Ok((self.spec_for(n)?, self.cfg.agent(n).and_then(|a| a.accent))))
            .collect::<Result<_>>()?;

        self.close_all();
        let mut ids = Vec::with_capacity(specs.len());
        for (spec, accent) in specs {
            let id = self.next_id;
            let accent = self.next_accent(accent);
            // Size properly once the whole tree exists; a single relayout below
            // corrects every pane at once.
            let pane = Pane::spawn(
                id,
                spec,
                accent,
                (24, 80),
                self.cfg.scrollback,
                self.tx.clone(),
            )?;
            self.panes.push(pane);
            self.next_id += 1;
            ids.push(id);
        }
        self.root = Some(Node::from_preset(&ids, preset.layout));
        self.layout_hint = Some(preset.layout);
        self.focus = ids[0];
        self.zoom = false;
        self.relayout();
        Ok(())
    }

    fn close_all(&mut self) {
        for p in &mut self.panes {
            p.kill();
        }
        self.panes.clear();
        self.root = None;
        self.geom.clear();
    }

    pub fn close(&mut self, id: PaneId) {
        let order = self.order();
        if let Some(i) = self.panes.iter().position(|p| p.id == id) {
            // Drop kills the child and lets its threads see EOF.
            self.panes.remove(i);
        }
        self.root = self.root.take().and_then(|r| r.without(id)).map(Node::flatten);

        if self.focus == id {
            // Prefer the pane that took its place, then the one before it.
            let at = order.iter().position(|p| *p == id).unwrap_or(0);
            let next = order
                .iter()
                .skip(at + 1)
                .chain(order[..at].iter().rev())
                .find(|p| **p != id)
                .copied();
            self.focus = next
                .or_else(|| self.root.as_ref().map(Node::first_leaf))
                .unwrap_or(0);
        }
        self.zoom = false;
        self.layout_hint = None;
        if self.root.is_none() {
            self.quit = true;
        }
        self.relayout();
    }

    /// Run a finished pane's command again, in place.
    pub fn restart(&mut self, id: PaneId) -> Result<()> {
        let Some(i) = self.panes.iter().position(|p| p.id == id) else {
            return Ok(());
        };
        let (spec, accent, size) = {
            let p = &self.panes[i];
            (p.spec.clone(), p.accent, p.size)
        };
        // Drop the old pane first so its pty is released before we open another.
        self.panes.remove(i);
        let pane = Pane::spawn(id, spec, accent, size, self.cfg.scrollback, self.tx.clone())?;
        self.panes.insert(i, pane);
        self.relayout();
        Ok(())
    }

    // -- events -------------------------------------------------------------

    pub fn on_output(&mut self, id: PaneId) {
        let focused = self.focus == id;
        if let Some(p) = self.pane_mut(id) {
            let bell = p.take_bell();
            if !focused {
                p.activity = true;
            }
            if bell && !focused {
                p.bell = true;
            }
        }
        self.dirty = true;
    }

    pub fn on_exit(&mut self, id: PaneId, info: ExitInfo) {
        let Some(p) = self.pane_mut(id) else { return };
        p.status = Status::Exited {
            code: info.code,
            signal: info.signal.clone(),
        };
        let label = p.spec.label.clone();
        self.dirty = true;
        // Panes are kept after they exit so the last output stays readable;
        // that is usually where the reason for the exit is.
        if info.code != 0 {
            self.say(Level::Warn, format!("{label} exited with {}", info.code));
        }
    }

    pub fn on_tick(&mut self) {
        if let Some(t) = &self.toast {
            if t.at.elapsed() > TOAST_LIFE {
                self.toast = None;
                self.dirty = true;
            }
        }
    }

    pub fn on_resize(&mut self, area: Rect) {
        if self.area != area {
            self.area = area;
            self.relayout();
        }
    }

    pub fn on_paste(&mut self, text: String) {
        match &mut self.mode {
            Mode::Prompt(ed) => {
                for c in text.chars().filter(|c| !c.is_control()) {
                    ed.insert(c);
                }
                self.dirty = true;
            }
            Mode::Palette(p) => {
                p.query.push_str(text.trim());
                p.refilter();
                self.dirty = true;
            }
            _ => {
                let Some(p) = self.pane_mut(self.focus) else { return };
                let bytes = keys::encode_paste(&text, p.bracketed_paste());
                p.write(&bytes);
                self.dirty = true;
            }
        }
    }

    pub fn on_key(&mut self, ev: KeyEvent) {
        // Releases and repeats would double every keystroke.
        if ev.kind == KeyEventKind::Release {
            return;
        }
        // Typing anywhere dismisses a selection, the way a text field does.
        self.clear_selection();
        self.dirty = true;
        match &mut self.mode {
            Mode::Normal => self.key_normal(ev),
            Mode::Leader => self.key_leader(ev),
            Mode::Scroll => self.key_scroll(ev),
            Mode::Help => {
                self.mode = Mode::Normal;
            }
            Mode::Palette(_) => self.key_palette(ev),
            Mode::Prompt(_) => self.key_prompt(ev),
        }
    }

    fn key_normal(&mut self, ev: KeyEvent) {
        if self.leader.matches(&ev) {
            self.mode = Mode::Leader;
            return;
        }
        let Some(p) = self.panes.iter_mut().find(|p| p.id == self.focus) else {
            return;
        };
        let bytes = keys::encode_key(&ev, p.application_cursor());
        p.write(&bytes);
    }

    fn key_leader(&mut self, ev: KeyEvent) {
        self.mode = Mode::Normal;

        // The leader twice over sends it to the pane, so a program that wants
        // the same chord is still reachable.
        if self.leader.matches(&ev) {
            let Some(p) = self.panes.iter_mut().find(|p| p.id == self.focus) else {
                return;
            };
            let chord = KeyEvent::new(self.leader.code, self.leader.mods);
            let bytes = keys::encode_key(&chord, p.application_cursor());
            p.write(&bytes);
            return;
        }

        let shift = ev.modifiers.contains(KeyModifiers::SHIFT);
        let action = match ev.code {
            KeyCode::Char('\\') | KeyCode::Char('|') => Some(Action::Split(Axis::Horizontal)),
            KeyCode::Char('-') | KeyCode::Char('_') => Some(Action::Split(Axis::Vertical)),
            KeyCode::Char('h') => Some(Action::Focus(Dir::Left)),
            KeyCode::Char('j') => Some(Action::Focus(Dir::Down)),
            KeyCode::Char('k') => Some(Action::Focus(Dir::Up)),
            KeyCode::Char('l') => Some(Action::Focus(Dir::Right)),
            KeyCode::Char('H') => Some(Action::Resize(Dir::Left)),
            KeyCode::Char('J') => Some(Action::Resize(Dir::Down)),
            KeyCode::Char('K') => Some(Action::Resize(Dir::Up)),
            KeyCode::Char('L') => Some(Action::Resize(Dir::Right)),
            KeyCode::Left if shift => Some(Action::Resize(Dir::Left)),
            KeyCode::Down if shift => Some(Action::Resize(Dir::Down)),
            KeyCode::Up if shift => Some(Action::Resize(Dir::Up)),
            KeyCode::Right if shift => Some(Action::Resize(Dir::Right)),
            KeyCode::Left => Some(Action::Focus(Dir::Left)),
            KeyCode::Down => Some(Action::Focus(Dir::Down)),
            KeyCode::Up => Some(Action::Focus(Dir::Up)),
            KeyCode::Right => Some(Action::Focus(Dir::Right)),
            KeyCode::Tab | KeyCode::Char('n') => Some(Action::FocusCycle(1)),
            KeyCode::BackTab | KeyCode::Char('N') => Some(Action::FocusCycle(-1)),
            KeyCode::Char('<') => Some(Action::MovePane(-1)),
            KeyCode::Char('>') => Some(Action::MovePane(1)),
            KeyCode::Char(c @ '1'..='9') => Some(Action::FocusIndex(c as usize - '1' as usize)),
            KeyCode::Char('z') => Some(Action::Zoom),
            KeyCode::Char('r') => Some(Action::Rotate),
            KeyCode::Char('=') => Some(Action::Balance),
            KeyCode::Char(' ') => Some(Action::CycleLayout),
            KeyCode::Char('x') => Some(Action::Close),
            KeyCode::Char('R') => Some(Action::Restart),
            KeyCode::Char('m') => Some(Action::Mark),
            KeyCode::Char('M') => Some(Action::MarkAll),
            KeyCode::Char('p') => Some(Action::Palette),
            KeyCode::Enter => Some(Action::Prompt),
            KeyCode::Char('[') => Some(Action::ScrollMode),
            KeyCode::Char('?') => Some(Action::Help),
            KeyCode::Char('q') => Some(Action::Quit),
            KeyCode::Esc => None,
            KeyCode::Char(c) => self
                .cfg
                .agents
                .iter()
                .find(|a| a.key == Some(c))
                .map(|a| Action::Launch {
                    agent: a.name.clone(),
                    axis: None,
                }),
            _ => None,
        };
        if let Some(a) = action {
            self.act(a);
        }
    }

    fn key_scroll(&mut self, ev: KeyEvent) {
        let page = self.rect_of(self.focus).map_or(10, |r| r.height.saturating_sub(2).max(1)) as isize;
        let Some(p) = self.panes.iter_mut().find(|p| p.id == self.focus) else {
            self.mode = Mode::Normal;
            return;
        };
        match ev.code {
            KeyCode::Esc | KeyCode::Char('q') => self.mode = Mode::Normal,
            KeyCode::Char('j') | KeyCode::Down => p.scroll_by(-1),
            KeyCode::Char('k') | KeyCode::Up => p.scroll_by(1),
            KeyCode::PageDown | KeyCode::Char('f') => p.scroll_by(-page),
            KeyCode::PageUp | KeyCode::Char('b') => p.scroll_by(page),
            KeyCode::Char('g') | KeyCode::Home => p.set_scroll(usize::MAX),
            KeyCode::Char('G') | KeyCode::End => {
                p.set_scroll(0);
                self.mode = Mode::Normal;
            }
            _ => {}
        }
    }

    fn key_palette(&mut self, ev: KeyEvent) {
        let Mode::Palette(p) = &mut self.mode else { return };
        let ctrl = ev.modifiers.contains(KeyModifiers::CONTROL);
        match ev.code {
            KeyCode::Esc => self.mode = Mode::Normal,
            KeyCode::Enter => {
                let action = p.selected().map(|i| i.action.clone());
                self.mode = Mode::Normal;
                if let Some(a) = action {
                    self.act(a);
                }
            }
            KeyCode::Up | KeyCode::BackTab => p.step(-1),
            KeyCode::Down | KeyCode::Tab => p.step(1),
            KeyCode::Char('p') if ctrl => p.step(-1),
            KeyCode::Char('n') if ctrl => p.step(1),
            KeyCode::Char('u') if ctrl => {
                p.query.clear();
                p.refilter();
            }
            KeyCode::Backspace => {
                p.query.pop();
                p.refilter();
            }
            KeyCode::Char(c) if !ctrl => {
                p.query.push(c);
                p.refilter();
            }
            _ => {}
        }
    }

    fn key_prompt(&mut self, ev: KeyEvent) {
        let Mode::Prompt(ed) = &mut self.mode else { return };
        let ctrl = ev.modifiers.contains(KeyModifiers::CONTROL);
        let alt = ev.modifiers.contains(KeyModifiers::ALT);
        match ev.code {
            KeyCode::Esc => self.mode = Mode::Normal,
            KeyCode::Enter => {
                let text = std::mem::take(&mut ed.text);
                self.mode = Mode::Normal;
                if !text.is_empty() {
                    // alt+enter leaves the line sitting in the pane unsent, so
                    // you can add to it there before committing.
                    self.send_prompt(&text, !alt);
                    self.history.retain(|h| h != &text);
                    self.history.push(text);
                }
            }
            KeyCode::Backspace if ctrl => ed.delete_word(),
            KeyCode::Char('w') if ctrl => ed.delete_word(),
            KeyCode::Char('u') if ctrl => {
                ed.text.replace_range(..ed.cursor, "");
                ed.cursor = 0;
            }
            KeyCode::Char('k') if ctrl => ed.text.truncate(ed.cursor),
            KeyCode::Backspace => ed.backspace(),
            KeyCode::Delete => ed.delete(),
            KeyCode::Left => ed.left(),
            KeyCode::Right => ed.right(),
            KeyCode::Home | KeyCode::Char('a') if ctrl => ed.cursor = 0,
            KeyCode::End | KeyCode::Char('e') if ctrl => ed.cursor = ed.text.len(),
            KeyCode::Up => {
                let i = match ed.hist {
                    Some(0) | None if self.history.is_empty() => return,
                    Some(0) => 0,
                    Some(i) => i - 1,
                    None => self.history.len() - 1,
                };
                ed.hist = Some(i);
                let line = self.history[i].clone();
                if let Mode::Prompt(ed) = &mut self.mode {
                    ed.set(&line);
                }
            }
            KeyCode::Down => match ed.hist {
                Some(i) if i + 1 < self.history.len() => {
                    ed.hist = Some(i + 1);
                    let line = self.history[i + 1].clone();
                    if let Mode::Prompt(ed) = &mut self.mode {
                        ed.set(&line);
                    }
                }
                Some(_) => {
                    ed.hist = None;
                    ed.set("");
                }
                None => {}
            },
            KeyCode::Char(c) if !ctrl => ed.insert(c),
            _ => {}
        }
    }

    /// Deliver one line to every target pane. Bracketed where the pane asked
    /// for it, so a multi-line prompt arrives as text rather than as commands.
    fn send_prompt(&mut self, text: &str, submit: bool) {
        let targets = self.targets();
        let mut sent = 0;
        for id in &targets {
            let Some(p) = self.panes.iter_mut().find(|p| p.id == *id) else {
                continue;
            };
            if !p.status.is_running() {
                continue;
            }
            let bytes = keys::encode_paste(text, p.bracketed_paste());
            p.write(&bytes);
            if submit {
                p.write(b"\r");
            }
            sent += 1;
        }
        match sent {
            0 => self.say(Level::Warn, "nothing running to send to"),
            1 => {}
            n => self.say(Level::Info, format!("sent to {n} panes")),
        }
    }

    // -- mouse --------------------------------------------------------------

    pub fn on_mouse(&mut self, ev: MouseEvent) {
        if self.mode.is_overlay() {
            return;
        }
        let (col, row) = (ev.column, ev.row);

        // A drag that began on a border keeps resizing until the button is up,
        // even once the pointer has run ahead of the tile edge.
        if let Some(drag) = &self.drag {
            match ev.kind {
                MouseEventKind::Drag(_) => {
                    let (pane, dir) = (drag.pane, drag.dir);
                    self.drag_resize(pane, dir, col, row);
                    return;
                }
                MouseEventKind::Up(_) => {
                    self.drag = None;
                    self.relayout();
                    return;
                }
                _ => {}
            }
        }

        let Some((id, rect)) = self
            .geom
            .iter()
            .find(|(_, r)| contains(*r, col, row))
            .map(|(i, r)| (*i, *r))
        else {
            return;
        };
        let inner = self.inner(rect);

        if matches!(ev.kind, MouseEventKind::Down(MouseButton::Left)) {
            if !contains(inner, col, row) {
                if let Some(dir) = grab_edge(rect, col, row) {
                    self.drag = Some(Drag { pane: id, dir });
                    return;
                }
            }
            if self.focus != id {
                self.focus = id;
                if let Some(p) = self.pane_mut(id) {
                    p.activity = false;
                    p.bell = false;
                }
                self.dirty = true;
            }
        }

        if !contains(inner, col, row) {
            return;
        }
        let (rel_col, rel_row) = (col - inner.x, row - inner.y);
        let Some(p) = self.panes.iter_mut().find(|p| p.id == id) else {
            return;
        };
        let forwarded = keys::encode_mouse(&ev, p.mouse_mode(), p.mouse_encoding(), rel_col, rel_row);
        match forwarded {
            Some(bytes) => p.write(&bytes),
            // A program that has not asked for the mouse gets scrollback instead.
            None => match ev.kind {
                MouseEventKind::ScrollUp => p.scroll_by(WHEEL_LINES as isize),
                MouseEventKind::ScrollDown => p.scroll_by(-(WHEEL_LINES as isize)),
                _ => return,
            },
        }
        self.dirty = true;
    }

    /// Track the pointer with a tile edge. Nested splits make the relationship
    /// between a weight and a screen column awkward to invert, so nudge the
    /// weight until the edge lands where the pointer is — laying out the tree
    /// is cheap, and only the final result reaches any pty.
    fn drag_resize(&mut self, pane: PaneId, dir: Dir, col: u16, row: u16) {
        let target = if dir.axis() == Axis::Horizontal { col } else { row } as i32;
        for _ in 0..48 {
            let Some(rect) = self
                .compute_geom()
                .into_iter()
                .find(|(p, _)| *p == pane)
                .map(|(_, r)| r)
            else {
                return;
            };
            let edge = match dir {
                Dir::Left => rect.x as i32,
                Dir::Right => rect.right() as i32 - 1,
                Dir::Up => rect.y as i32,
                Dir::Down => rect.bottom() as i32 - 1,
            };
            let off = target - edge;
            // Growing means pushing the edge outward, which is a negative
            // offset on the near sides and a positive one on the far sides.
            let grow = if dir.is_forward() { off > 0 } else { off < 0 };
            if off == 0 {
                break;
            }
            let Some(root) = self.root.as_mut() else { return };
            let moved = if grow {
                root.resize(pane, dir, 0.01)
            } else {
                // Shrinking is the neighbour growing back toward us.
                root.resize(pane, opposite(dir), -0.01)
            };
            if !moved {
                break;
            }
        }
        self.geom = self.compute_geom();
        self.layout_hint = None;
        self.dirty = true;
    }

    // -- actions ------------------------------------------------------------

    pub fn act(&mut self, action: Action) {
        self.dirty = true;
        match action {
            Action::Launch { agent, axis } => {
                if let Err(e) = self.open_agent(&agent, axis) {
                    self.say(Level::Error, format!("{e:#}"));
                }
            }
            Action::OpenPreset(name) => {
                if let Err(e) = self.open_preset(&name) {
                    self.say(Level::Error, format!("{e:#}"));
                }
            }
            Action::Split(axis) => {
                let name = self
                    .focused()
                    .map(|p| p.spec.label.clone())
                    .unwrap_or_else(|| "shell".into());
                if let Err(e) = self.open_agent(&name, Some(axis)) {
                    self.say(Level::Error, format!("{e:#}"));
                }
            }
            Action::Focus(dir) => {
                if self.zoom {
                    self.zoom = false;
                    self.relayout();
                }
                if let Some(id) = neighbor(&self.geom, self.focus, dir) {
                    self.set_focus(id);
                }
            }
            Action::FocusCycle(delta) => {
                let order = self.order();
                if order.is_empty() {
                    return;
                }
                let at = order.iter().position(|p| *p == self.focus).unwrap_or(0) as i32;
                let n = order.len() as i32;
                let next = order[(((at + delta) % n + n) % n) as usize];
                self.set_focus(next);
                if self.zoom {
                    self.relayout();
                }
            }
            Action::FocusIndex(i) => {
                if let Some(id) = self.order().get(i).copied() {
                    self.set_focus(id);
                    if self.zoom {
                        self.relayout();
                    }
                }
            }
            Action::MovePane(delta) => {
                let order = self.order();
                if order.len() < 2 {
                    return;
                }
                let at = order.iter().position(|p| *p == self.focus).unwrap_or(0) as i32;
                let n = order.len() as i32;
                let other = order[(((at + delta) % n + n) % n) as usize];
                if let Some(root) = self.root.as_mut() {
                    root.swap(self.focus, other);
                }
                self.layout_hint = None;
                self.relayout();
            }
            Action::Resize(dir) => {
                if let Some(root) = self.root.as_mut() {
                    root.resize(self.focus, dir, 0.04);
                }
                self.layout_hint = None;
                self.relayout();
            }
            Action::Zoom => {
                if self.root.as_ref().is_some_and(|r| r.panes().len() > 1) {
                    self.zoom = !self.zoom;
                    self.relayout();
                }
            }
            Action::Rotate => {
                if let Some(root) = self.root.as_mut() {
                    root.rotate(self.focus);
                }
                self.layout_hint = None;
                self.relayout();
            }
            Action::Balance => {
                if let Some(root) = self.root.as_mut() {
                    root.balance();
                }
                self.relayout();
            }
            Action::CycleLayout => {
                let order = self.order();
                if order.len() < 2 {
                    return;
                }
                let next = match self.layout_hint {
                    Some(PresetLayout::Columns) => PresetLayout::Rows,
                    Some(PresetLayout::Rows) => PresetLayout::Grid,
                    Some(PresetLayout::Grid) => PresetLayout::MainStack,
                    _ => PresetLayout::Columns,
                };
                // Whichever pane is focused leads a main-stack layout, which is
                // the only arrangement where position carries meaning.
                let mut ids = order;
                if next == PresetLayout::MainStack {
                    if let Some(i) = ids.iter().position(|p| *p == self.focus) {
                        ids.swap(0, i);
                    }
                }
                self.root = Some(Node::from_preset(&ids, next));
                self.layout_hint = Some(next);
                self.zoom = false;
                self.relayout();
                self.say(Level::Info, layout_name(next));
            }
            Action::Close => self.close(self.focus),
            Action::Restart => {
                let id = self.focus;
                if let Err(e) = self.restart(id) {
                    self.say(Level::Error, format!("{e:#}"));
                }
            }
            Action::Mark => {
                let id = self.focus;
                if let Some(p) = self.pane_mut(id) {
                    p.marked = !p.marked;
                }
                let n = self.marked().len();
                self.say(Level::Info, format!("{n} marked"));
            }
            Action::MarkAll => {
                let all = self.panes.iter().all(|p| p.marked);
                for p in &mut self.panes {
                    p.marked = !all;
                }
                let n = self.marked().len();
                self.say(Level::Info, format!("{n} marked"));
            }
            Action::Prompt => {
                self.mode = Mode::Prompt(Editor::default());
            }
            Action::Palette => {
                self.mode = Mode::Palette(Picker::new(self.palette_items()));
            }
            Action::ScrollMode => self.mode = Mode::Scroll,
            Action::Help => self.mode = Mode::Help,
            Action::WriteConfig => match crate::config::write_default_config() {
                Ok(p) => self.say(Level::Info, format!("wrote {}", p.display())),
                Err(e) => self.say(Level::Error, format!("{e:#}")),
            },
            Action::Quit => self.quit = true,
        }
    }

    fn set_focus(&mut self, id: PaneId) {
        if self.focus == id {
            return;
        }
        self.focus = id;
        if let Some(p) = self.pane_mut(id) {
            p.activity = false;
            p.bell = false;
        }
        self.dirty = true;
    }

    /// Everything the palette can offer, in a deliberate order: agents first
    /// because launching is what it is mostly used for.
    fn palette_items(&self) -> Vec<Item> {
        let mut items = Vec::new();
        for a in &self.cfg.agents {
            items.push(Item {
                icon: a.icon.clone(),
                label: a.name.clone(),
                hint: agent_hint(a),
                accent: a.accent,
                action: Action::Launch {
                    agent: a.name.clone(),
                    axis: None,
                },
            });
        }
        for p in &self.cfg.presets {
            items.push(Item {
                icon: "\u{25a3}".into(),
                label: p.name.clone(),
                hint: format!("{} · {}", layout_name(p.layout), p.panes.join(" ")),
                accent: None,
                action: Action::OpenPreset(p.name.clone()),
            });
        }
        let cmds: &[(&str, &str, Action)] = &[
            ("split beside", "\\", Action::Split(Axis::Horizontal)),
            ("split below", "-", Action::Split(Axis::Vertical)),
            ("cycle layout", "space", Action::CycleLayout),
            ("balance", "=", Action::Balance),
            ("rotate split", "r", Action::Rotate),
            ("zoom pane", "z", Action::Zoom),
            ("mark pane", "m", Action::Mark),
            ("mark all panes", "M", Action::MarkAll),
            ("prompt all marked", "enter", Action::Prompt),
            ("scroll back", "[", Action::ScrollMode),
            ("restart pane", "R", Action::Restart),
            ("close pane", "x", Action::Close),
            ("write starter config", "", Action::WriteConfig),
            ("help", "?", Action::Help),
            ("quit", "q", Action::Quit),
        ];
        for (label, key, action) in cmds {
            items.push(Item {
                icon: "\u{2022}".into(),
                label: (*label).into(),
                hint: if key.is_empty() {
                    String::new()
                } else {
                    format!("{} {key}", self.leader.describe())
                },
                accent: None,
                action: action.clone(),
            });
        }
        items
    }
}

fn agent_hint(a: &Agent) -> String {
    if a.argv.is_empty() {
        "shell".into()
    } else {
        a.argv.join(" ")
    }
}

pub fn layout_name(l: PresetLayout) -> &'static str {
    match l {
        PresetLayout::Columns => "columns",
        PresetLayout::Rows => "rows",
        PresetLayout::Grid => "grid",
        PresetLayout::MainStack => "main-stack",
    }
}

fn contains(r: Rect, x: u16, y: u16) -> bool {
    r.width > 0 && r.height > 0 && x >= r.x && x < r.right() && y >= r.y && y < r.bottom()
}

fn opposite(d: Dir) -> Dir {
    match d {
        Dir::Left => Dir::Right,
        Dir::Right => Dir::Left,
        Dir::Up => Dir::Down,
        Dir::Down => Dir::Up,
    }
}

/// Which edge of a tile the pointer grabbed, if any. Corners belong to the
/// horizontal edge, which is the one people aim for.
fn grab_edge(rect: Rect, x: u16, y: u16) -> Option<Dir> {
    if rect.width < 2 || rect.height < 2 {
        return None;
    }
    if x == rect.x {
        Some(Dir::Left)
    } else if x + 1 == rect.right() {
        Some(Dir::Right)
    } else if y == rect.y {
        Some(Dir::Up)
    } else if y + 1 == rect.bottom() {
        Some(Dir::Down)
    } else {
        None
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn fuzzy_prefers_prefixes_and_word_starts() {
        let claude = score("claude", "cl").unwrap();
        let opencode = score("opencode", "cl");
        assert!(opencode.is_none(), "cl is not a subsequence of opencode");
        assert!(claude > score("close pane", "cl").unwrap() - 100);
        // A word-start match beats the same letters buried mid-word.
        assert!(score("main-stack", "ms").unwrap() > score("commits", "ms").unwrap());
        assert_eq!(score("anything", ""), Some(0));
        assert!(score("abc", "abcd").is_none());
    }

    #[test]
    fn editor_edits_on_character_boundaries() {
        let mut e = Editor::default();
        for c in "héllo wörld".chars() {
            e.insert(c);
        }
        assert_eq!(e.cursor, e.text.len());
        e.delete_word();
        assert_eq!(e.text, "héllo ");
        e.backspace();
        e.backspace();
        assert_eq!(e.text, "héll");
        e.left();
        e.delete();
        assert_eq!(e.text, "hél");
    }

    #[test]
    fn edge_grabbing_only_catches_the_frame() {
        let r = Rect::new(10, 5, 20, 10);
        assert_eq!(grab_edge(r, 10, 8), Some(Dir::Left));
        assert_eq!(grab_edge(r, 29, 8), Some(Dir::Right));
        assert_eq!(grab_edge(r, 15, 5), Some(Dir::Up));
        assert_eq!(grab_edge(r, 15, 14), Some(Dir::Down));
        assert_eq!(grab_edge(r, 15, 8), None);
        assert_eq!(grab_edge(Rect::new(0, 0, 1, 1), 0, 0), None);
    }
}
