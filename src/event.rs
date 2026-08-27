//! The single event type that funnels input, PTY output and timers into one
//! channel, so the main loop never has to poll anything.

use ratatui::crossterm::event::Event as TermEvent;

use crate::layout::PaneId;

#[derive(Debug, Clone)]
pub struct ExitInfo {
    pub code: u32,
    pub signal: Option<String>,
}

#[derive(Debug)]
pub enum Ev {
    /// A key, mouse, paste or resize event from our own terminal.
    Term(TermEvent),
    /// A pane produced output. Coalesced aggressively before drawing.
    Output(PaneId),
    /// A pane's child process finished.
    Exited(PaneId, ExitInfo),
    /// One-second heartbeat: clock, activity decay, spinner.
    Tick,
}
