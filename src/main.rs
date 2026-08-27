//! feather — a tiling harness for coding agents.
//!
//! Runs several CLIs side by side in one window, keeps their terminals honest,
//! and lets you talk to all of them at once.

mod app;
mod config;
mod event;
#[cfg(feature = "gui")]
mod gui;
mod keys;
mod layout;
mod pty;
mod theme;
mod ui;

use std::io::{self, IsTerminal, Stdout, Write};
use std::process::ExitCode;
use std::sync::mpsc::{Receiver, RecvTimeoutError, Sender, channel};
use std::time::{Duration, Instant};

use anyhow::{Context, Result};
use ratatui::Terminal;
use ratatui::backend::CrosstermBackend;
use ratatui::crossterm::event::{
    DisableBracketedPaste, DisableMouseCapture, EnableBracketedPaste, EnableMouseCapture,
    Event as TermEvent,
};
use ratatui::crossterm::terminal::{
    EnterAlternateScreen, LeaveAlternateScreen, disable_raw_mode, enable_raw_mode,
};
use ratatui::crossterm::{cursor, execute};
use ratatui::layout::Rect;

use crate::app::{App, Level};
use crate::config::{Config, PresetLayout};
use crate::event::Ev;
use crate::layout::Node;

/// Never draw more often than this. Agents can produce output far faster than
/// anyone can read it, and coalescing frames is most of what keeps feather
/// cheap when three of them are building at once.
const FRAME: Duration = Duration::from_millis(8);
/// How often to wake with nothing to do, for toast expiry.
const IDLE: Duration = Duration::from_millis(400);

const HELP: &str = "\
feather — a tiling harness for coding agents

USAGE
  feather [OPTIONS] [AGENT...]      open a pane per agent
  feather [OPTIONS] -- CMD [ARG...] open one pane running CMD
  feather run PRESET                open a named layout
  feather ls                        list agents and presets
  feather init                      write a starter config

OPTIONS
  -l, --layout LAYOUT   columns | rows | grid | main-stack
  -g, --gui             open in a window instead of this terminal
  -t, --tui             stay in this terminal (the default)
  -h, --help            this text
  -V, --version         version

EXAMPLES
  feather claude codex             two agents, side by side
  feather -l grid claude codex gemini aider
  feather run cockpit
  feather -- npm run dev

Press the leader key (ctrl+b by default) then ? for the keymap.
";

fn main() -> ExitCode {
    match run() {
        Ok(()) => ExitCode::SUCCESS,
        Err(e) => {
            eprintln!("feather: {e:#}");
            ExitCode::FAILURE
        }
    }
}

// ---------------------------------------------------------------------------
// Command line
// ---------------------------------------------------------------------------

/// What to put on screen at startup.
enum Plan {
    /// Whatever the config says, or a single shell.
    Default,
    Preset(String),
    Agents(Vec<String>),
    Command(Vec<String>),
}

struct Args {
    plan: Plan,
    layout: Option<PresetLayout>,
    gui: bool,
}

fn parse_args() -> Result<Option<Args>> {
    let mut argv = std::env::args().skip(1).peekable();
    let mut names = Vec::new();
    let mut command = None;
    let mut layout = None;
    let mut gui = false;
    let mut preset = None;

    while let Some(arg) = argv.next() {
        match arg.as_str() {
            "-h" | "--help" => {
                print!("{HELP}");
                return Ok(None);
            }
            "-V" | "--version" => {
                println!("feather {}", env!("CARGO_PKG_VERSION"));
                return Ok(None);
            }
            "-g" | "--gui" => gui = true,
            "-t" | "--tui" => gui = false,
            "-l" | "--layout" => {
                let v = argv.next().context("--layout needs a value")?;
                layout = Some(parse_layout(&v)?);
            }
            "--" => {
                let rest: Vec<String> = argv.by_ref().collect();
                anyhow::ensure!(!rest.is_empty(), "`--` needs a command after it");
                command = Some(rest);
            }
            "init" if names.is_empty() && preset.is_none() => {
                let path = config::write_default_config()?;
                println!("wrote {}", path.display());
                return Ok(None);
            }
            "ls" if names.is_empty() && preset.is_none() => {
                list();
                return Ok(None);
            }
            "run" if names.is_empty() && preset.is_none() => {
                preset = Some(argv.next().context("`run` needs a preset name")?);
            }
            other if other.starts_with('-') => anyhow::bail!("unknown option `{other}`"),
            other => names.push(other.to_string()),
        }
    }

    let plan = match (preset, command) {
        (Some(p), _) => Plan::Preset(p),
        (None, Some(c)) => Plan::Command(c),
        (None, None) if names.is_empty() => Plan::Default,
        (None, None) => Plan::Agents(names),
    };
    Ok(Some(Args { plan, layout, gui }))
}

fn parse_layout(s: &str) -> Result<PresetLayout> {
    Ok(match s.to_ascii_lowercase().replace('_', "-").as_str() {
        "columns" | "cols" | "c" => PresetLayout::Columns,
        "rows" | "r" => PresetLayout::Rows,
        "grid" | "g" => PresetLayout::Grid,
        "main-stack" | "main" | "m" => PresetLayout::MainStack,
        other => anyhow::bail!("unknown layout `{other}`"),
    })
}

fn list() {
    let (cfg, _) = Config::load();
    println!("agents");
    for a in &cfg.agents {
        let cmd = if a.argv.is_empty() {
            cfg.shell.join(" ")
        } else {
            a.argv.join(" ")
        };
        let key = a.key.map(|k| format!("  [{k}]")).unwrap_or_default();
        let missing = if config::which(a.argv.first().unwrap_or(&cfg.shell[0])).is_some() {
            ""
        } else {
            "  (not on PATH)"
        };
        println!("  {:<12} {cmd}{key}{missing}", a.name);
    }
    if !cfg.presets.is_empty() {
        println!("\npresets");
        for p in &cfg.presets {
            println!(
                "  {:<12} {:<11} {}",
                p.name,
                app::layout_name(p.layout),
                p.panes.join(" ")
            );
        }
    }
    match cfg.source {
        Some(p) => println!("\nconfig: {}", p.display()),
        None => println!("\nconfig: none (run `feather init` to write one)"),
    }
}

// ---------------------------------------------------------------------------
// Startup
// ---------------------------------------------------------------------------

fn run() -> Result<()> {
    let Some(args) = parse_args()? else {
        return Ok(());
    };
    let (cfg, warning) = Config::load();

    if args.gui {
        #[cfg(feature = "gui")]
        return gui::run(cfg, warning, args.plan, args.layout);
        #[cfg(not(feature = "gui"))]
        anyhow::bail!("this build has no window mode; rebuild with `--features gui`");
    }

    anyhow::ensure!(
        io::stdout().is_terminal(),
        "feather needs a terminal; pipe nothing into it, or use --gui"
    );
    run_tui(cfg, warning, args.plan, args.layout)
}

/// Open the panes the command line asked for. Called once the app knows how
/// big it is, so every pty starts at the size it will actually be drawn at.
fn seed(app: &mut App, plan: &Plan, layout: Option<PresetLayout>) -> Result<()> {
    match plan {
        Plan::Preset(name) => {
            app.open_preset(name)?;
            return Ok(());
        }
        Plan::Command(argv) => {
            let spec = app.spec_for_argv(argv.clone())?;
            app.open(spec, None, None)?;
            return Ok(());
        }
        Plan::Default => match app.cfg.default_preset.clone() {
            Some(name) => app.open_preset(&name)?,
            None => {
                app.open_agent("shell", None)?;
            }
        },
        Plan::Agents(names) => {
            for name in names {
                app.open_agent(name, None)
                    .with_context(|| format!("opening `{name}`"))?;
            }
        }
    }

    // An explicit --layout overrides the arrangement the splits happened to
    // produce, once every pane exists.
    if let Some(l) = layout {
        let ids = app.order();
        if ids.len() > 1 {
            app.root = Some(Node::from_preset(&ids, l));
            app.layout_hint = Some(l);
            app.focus = ids[0];
            app.relayout();
        }
    }
    Ok(())
}

/// Feed input and timers into the one channel the main loop waits on.
pub fn spawn_sources(tx: Sender<Ev>, read_terminal: bool) {
    if read_terminal {
        let tx = tx.clone();
        std::thread::Builder::new()
            .name("feather-input".into())
            .spawn(move || {
                while let Ok(ev) = ratatui::crossterm::event::read() {
                    if tx.send(Ev::Term(ev)).is_err() {
                        break;
                    }
                }
            })
            .expect("spawning the input thread");
    }
    std::thread::Builder::new()
        .name("feather-tick".into())
        .spawn(move || {
            while tx.send(Ev::Tick).is_ok() {
                std::thread::sleep(Duration::from_secs(1));
            }
        })
        .expect("spawning the tick thread");
}

/// Apply one event. Shared with the window backend, which produces the same
/// `Ev` values from a completely different source of input.
pub fn dispatch(app: &mut App, ev: Ev) {
    match ev {
        Ev::Term(TermEvent::Key(k)) => app.on_key(k),
        Ev::Term(TermEvent::Mouse(m)) => app.on_mouse(m),
        Ev::Term(TermEvent::Paste(s)) => app.on_paste(s),
        Ev::Term(TermEvent::Resize(w, h)) => app.on_resize(Rect::new(0, 0, w, h)),
        Ev::Term(_) => {}
        Ev::Output(id) => app.on_output(id),
        Ev::Exited(id, info) => app.on_exit(id, info),
        Ev::Tick => app.on_tick(),
    }
}

// ---------------------------------------------------------------------------
// Terminal backend
// ---------------------------------------------------------------------------

type Tui = Terminal<CrosstermBackend<Stdout>>;

fn enter() -> Result<Tui> {
    enable_raw_mode().context("entering raw mode")?;
    let mut out = io::stdout();
    execute!(
        out,
        EnterAlternateScreen,
        EnableMouseCapture,
        EnableBracketedPaste
    )
    .context("switching to the alternate screen")?;
    let mut term = Terminal::new(CrosstermBackend::new(out))?;
    term.clear()?;
    Ok(term)
}

/// Put the terminal back exactly as we found it. Safe to call twice, because
/// the panic hook and the normal exit path both run it.
fn leave() {
    let mut out = io::stdout();
    let _ = execute!(
        out,
        DisableBracketedPaste,
        DisableMouseCapture,
        LeaveAlternateScreen,
        cursor::Show
    );
    let _ = disable_raw_mode();
    let _ = out.flush();
}

fn run_tui(
    cfg: Config,
    warning: Option<String>,
    plan: Plan,
    layout: Option<PresetLayout>,
) -> Result<()> {
    // A panic with the terminal in raw mode leaves a shell that cannot echo,
    // so restore first and let the default hook print afterwards.
    let previous = std::panic::take_hook();
    std::panic::set_hook(Box::new(move |info| {
        leave();
        previous(info);
    }));

    let mut term = enter()?;
    let result = (|| -> Result<()> {
        let (tx, rx) = channel();
        let mut app = App::new(cfg, tx.clone());
        let size = term.size()?;
        app.on_resize(Rect::new(0, 0, size.width, size.height));
        seed(&mut app, &plan, layout)?;
        if let Some(w) = warning {
            app.say(Level::Error, w);
        }
        spawn_sources(tx, true);
        pump(&mut term, &mut app, &rx)
    })();

    leave();
    result
}

/// The main loop. It blocks until something happens, drains everything else
/// that has piled up behind it, and only then draws — so a pane dumping a
/// megabyte of build output costs one frame, not thousands.
fn pump(term: &mut Tui, app: &mut App, rx: &Receiver<Ev>) -> Result<()> {
    let mut last = Instant::now() - FRAME;
    loop {
        let wait = if app.dirty {
            FRAME.saturating_sub(last.elapsed())
        } else {
            IDLE
        };
        match rx.recv_timeout(wait) {
            Ok(ev) => {
                dispatch(app, ev);
                while let Ok(ev) = rx.try_recv() {
                    dispatch(app, ev);
                }
            }
            Err(RecvTimeoutError::Timeout) => {}
            Err(RecvTimeoutError::Disconnected) => break,
        }
        if app.quit {
            break;
        }
        if app.dirty && last.elapsed() >= FRAME {
            let size = term.size()?;
            app.on_resize(Rect::new(0, 0, size.width, size.height));
            term.draw(|f| ui::draw(f, app))?;
            app.dirty = false;
            last = Instant::now();
        }
    }
    Ok(())
}
