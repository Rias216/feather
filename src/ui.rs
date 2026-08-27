//! Drawing.
//!
//! Everything feather puts on screen goes through `draw`, into a plain ratatui
//! buffer. The terminal backend writes that buffer to stdout and the window
//! backend rasterises it, so there is exactly one renderer to keep beautiful.

use ratatui::Frame;
use ratatui::layout::{Position, Rect};
use ratatui::style::{Color, Modifier, Style};
use ratatui::text::{Line, Span};
use ratatui::widgets::{Block, BorderType, Clear, Paragraph};
use unicode_width::{UnicodeWidthChar, UnicodeWidthStr};

use crate::app::{App, Level, Mode, Selection, layout_name};
use crate::config::BorderStyle;
use crate::layout::PaneId;
use crate::pty::{Pane, Status};
use crate::theme::Theme;

pub fn draw(f: &mut Frame, app: &App) {
    let area = f.area();
    if area.width < 4 || area.height < 3 {
        return;
    }

    for (id, rect) in &app.geom {
        if let Some(pane) = app.pane(*id) {
            draw_pane(f, app, pane, *rect);
        }
    }

    let bar = Rect::new(area.x, area.bottom().saturating_sub(1), area.width, 1);
    match &app.mode {
        Mode::Prompt(ed) => draw_prompt(f, app, ed, bar),
        _ => draw_status(f, app, bar),
    }

    match &app.mode {
        Mode::Palette(p) => draw_palette(f, app, p, area),
        Mode::Help => draw_help(f, app, area),
        _ => {}
    }

    place_cursor(f, app);
}

// ---------------------------------------------------------------------------
// Panes
// ---------------------------------------------------------------------------

fn draw_pane(f: &mut Frame, app: &App, pane: &Pane, rect: Rect) {
    if rect.width == 0 || rect.height == 0 {
        return;
    }
    let t = &app.cfg.theme;
    let focused = pane.id == app.focus;
    let exited = !pane.status.is_running();

    let number = app
        .order()
        .iter()
        .position(|p| *p == pane.id)
        .map_or(0, |i| i + 1);

    let edge = match (focused, exited) {
        (true, true) => t.error,
        (true, false) => pane.accent,
        (false, _) => t.dim,
    };

    let inner = if app.cfg.border == BorderStyle::None {
        // No frame to hang a title on, so the status bar is the only label.
        rect
    } else {
        let mut left = vec![
            Span::styled(format!(" {number} "), Style::new().fg(t.dim)),
        ];
        if !pane.spec.icon.is_empty() {
            left.push(Span::styled(
                format!("{} ", pane.spec.icon),
                Style::new().fg(if exited { t.dim } else { pane.accent }),
            ));
        }
        let name_style = if focused {
            Style::new().fg(t.text).add_modifier(Modifier::BOLD)
        } else {
            Style::new().fg(t.dim)
        };
        let room = rect.width.saturating_sub(14) as usize;
        left.push(Span::styled(trunc(&pane.display_name(), room), name_style));
        left.push(Span::raw(" "));

        let block = Block::bordered()
            .border_type(border_type(app.cfg.border))
            .border_style(Style::new().fg(edge))
            .title(Line::from(left))
            .title_top(Line::from(badges(app, pane, t)).right_aligned());
        let inner = block.inner(rect);
        f.render_widget(block, rect);
        inner
    };

    if inner.width == 0 || inner.height == 0 {
        return;
    }
    blit(f, inner, pane, app.selection.as_ref());
}

/// The little markers on the right of a pane's frame. Kept to single glyphs so
/// they never crowd out the title.
fn badges<'a>(app: &App, pane: &Pane, t: &Theme) -> Vec<Span<'a>> {
    let mut out = Vec::new();
    if pane.marked {
        out.push(Span::styled(" \u{25c9}", Style::new().fg(t.accent)));
    }
    if pane.bell {
        out.push(Span::styled(" \u{25b2}", Style::new().fg(t.warn)));
    } else if pane.activity && pane.id != app.focus {
        out.push(Span::styled(" \u{25cf}", Style::new().fg(pane.accent)));
    }
    if pane.scroll > 0 {
        out.push(Span::styled(
            format!(" \u{2191}{}", pane.scroll),
            Style::new().fg(t.warn),
        ));
    }
    if let Status::Exited { code, signal } = &pane.status {
        let text = match signal {
            Some(s) => format!(" {s}"),
            None => format!(" exit {code}"),
        };
        let style = if *code == 0 {
            Style::new().fg(t.dim)
        } else {
            Style::new().fg(t.error)
        };
        out.push(Span::styled(text, style));
    }
    if !out.is_empty() {
        out.push(Span::raw(" "));
    }
    out
}

/// Copy a pane's emulated screen into the frame. This is the hot path: it runs
/// for every visible cell of every pane on every frame, so it holds the lock
/// once and touches nothing it does not have to.
fn blit(f: &mut Frame, area: Rect, pane: &Pane, sel: Option<&Selection>) {
    let Ok(term) = pane.term.lock() else { return };
    let screen = term.screen();
    let (rows, cols) = screen.size();
    let buf = f.buffer_mut();
    let sel = sel.filter(|s| s.pane == pane.id);

    for y in 0..area.height.min(rows) {
        for x in 0..area.width.min(cols) {
            let Some(src) = screen.cell(y, x) else { continue };
            let Some(dst) = buf.cell_mut(Position::new(area.x + x, area.y + y)) else {
                continue;
            };
            if src.is_wide_continuation() {
                // The wide character before it already covers this column;
                // an empty symbol tells the diff to leave the column alone.
                dst.set_symbol("");
                continue;
            }
            if src.has_contents() {
                dst.set_symbol(src.contents());
            } else {
                dst.set_char(' ');
            }
            dst.set_style(cell_style(src, sel.is_some_and(|s| s.contains(y, x))));
        }
    }
}

fn cell_style(c: &vt100::Cell, selected: bool) -> Style {
    let mut s = Style::new().fg(convert(c.fgcolor())).bg(convert(c.bgcolor()));
    let mut m = Modifier::empty();
    if c.bold() {
        m |= Modifier::BOLD;
    }
    if c.dim() {
        m |= Modifier::DIM;
    }
    if c.italic() {
        m |= Modifier::ITALIC;
    }
    if c.underline() {
        m |= Modifier::UNDERLINED;
    }
    // Reversed rather than swapping colours by hand, so a cell using the
    // terminal's own defaults still inverts correctly. A selection over
    // already-inverted text flips back, which is what makes it stand out.
    if c.inverse() != selected {
        m |= Modifier::REVERSED;
    }
    if !m.is_empty() {
        s = s.add_modifier(m);
    }
    s
}

/// A child's default colour stays *the terminal's* default, so programs look
/// exactly as they would running on their own.
fn convert(c: vt100::Color) -> Color {
    match c {
        vt100::Color::Default => Color::Reset,
        vt100::Color::Idx(i) => Color::Indexed(i),
        vt100::Color::Rgb(r, g, b) => Color::Rgb(r, g, b),
    }
}

fn place_cursor(f: &mut Frame, app: &App) {
    if let Mode::Prompt(ed) = &app.mode {
        let bar = Rect::new(0, f.area().bottom().saturating_sub(1), f.area().width, 1);
        let x = bar.x + 2 + ed.text[..ed.cursor].width() as u16;
        f.set_cursor_position(Position::new(x.min(bar.right().saturating_sub(1)), bar.y));
        return;
    }
    if app.mode.is_overlay() || matches!(app.mode, Mode::Scroll) {
        return;
    }
    let Some(pane) = app.focused() else { return };
    // While scrolled back, the cursor is off-screen and drawing it somewhere
    // arbitrary is worse than not drawing it at all.
    if pane.scroll > 0 || !pane.status.is_running() {
        return;
    }
    let Some(rect) = app.rect_of(pane.id) else { return };
    let inner = app.inner(rect);
    let Ok(term) = pane.term.lock() else { return };
    let screen = term.screen();
    if screen.hide_cursor() {
        return;
    }
    let (row, col) = screen.cursor_position();
    if row < inner.height && col < inner.width {
        f.set_cursor_position(Position::new(inner.x + col, inner.y + row));
    }
}

// ---------------------------------------------------------------------------
// Status bar
// ---------------------------------------------------------------------------

fn draw_status(f: &mut Frame, app: &App, bar: Rect) {
    let t = &app.cfg.theme;
    f.buffer_mut().set_style(bar, Style::new().bg(t.surface));

    let right = status_right(app);
    let right_w = right.iter().map(|s| s.content.width()).sum::<usize>() as u16;

    let left = match &app.mode {
        Mode::Leader => leader_hints(app),
        Mode::Scroll => scroll_hints(app),
        _ => pane_chips(app, bar.width.saturating_sub(right_w + 2)),
    };

    f.render_widget(Paragraph::new(Line::from(left)), bar);
    if right_w > 0 && right_w < bar.width {
        let at = Rect::new(bar.right() - right_w, bar.y, right_w, 1);
        f.render_widget(Paragraph::new(Line::from(right)), at);
    }
}

/// One chip per pane, in the same order they are numbered.
fn pane_chips<'a>(app: &App, budget: u16) -> Vec<Span<'a>> {
    let t = &app.cfg.theme;
    let mut spans: Vec<Span> = Vec::new();
    let mut used = 0usize;
    let budget = budget as usize;
    let order = app.order();

    for (i, id) in order.iter().enumerate() {
        let Some(p) = app.pane(*id) else { continue };
        let focused = *id == app.focus;
        let label = format!(
            "{}{} {}{}",
            if p.marked { "\u{25c9}" } else { "" },
            i + 1,
            if p.spec.icon.is_empty() {
                String::new()
            } else {
                format!("{} ", p.spec.icon)
            },
            p.spec.label
        );
        let chip = format!(" {label} ");
        // Stop before overflowing rather than letting the bar wrap.
        if used + chip.width() > budget && i > 0 {
            spans.push(Span::styled(
                format!(" +{}", order.len() - i),
                Style::new().fg(t.dim).bg(t.surface),
            ));
            break;
        }
        used += chip.width();

        let style = match (focused, p.status.is_running()) {
            (true, true) => Style::new().fg(t.surface).bg(p.accent).bold(),
            (true, false) => Style::new().fg(t.surface).bg(t.error).bold(),
            (false, true) if p.bell => Style::new().fg(t.warn).bg(t.surface),
            (false, true) if p.activity => Style::new().fg(p.accent).bg(t.surface),
            (false, true) => Style::new().fg(t.dim).bg(t.surface),
            (false, false) => Style::new().fg(t.dim).bg(t.surface).dim(),
        };
        spans.push(Span::styled(chip, style));
    }
    spans
}

fn leader_hints<'a>(app: &App) -> Vec<Span<'a>> {
    let t = &app.cfg.theme;
    let mut spans = vec![Span::styled(
        format!(" {} ", app.leader.describe()),
        Style::new().fg(t.surface).bg(t.accent).bold(),
    )];
    let pairs = [
        ("\\ -", "split"),
        ("hjkl", "focus"),
        ("z", "zoom"),
        ("space", "layout"),
        ("m", "mark"),
        ("\u{21b5}", "prompt"),
        ("p", "palette"),
        ("?", "help"),
    ];
    for (key, what) in pairs {
        spans.push(Span::styled(format!(" {key}"), Style::new().fg(t.text).bg(t.surface)));
        spans.push(Span::styled(format!(" {what}"), Style::new().fg(t.dim).bg(t.surface)));
    }
    spans
}

fn scroll_hints<'a>(app: &App) -> Vec<Span<'a>> {
    let t = &app.cfg.theme;
    let at = app.focused().map_or(0, |p| p.scroll);
    vec![
        Span::styled(" SCROLL ", Style::new().fg(t.surface).bg(t.warn).bold()),
        Span::styled(format!(" \u{2191}{at} "), Style::new().fg(t.warn).bg(t.surface)),
        Span::styled(
            " j/k line \u{00b7} f/b page \u{00b7} g top \u{00b7} G live \u{00b7} esc done",
            Style::new().fg(t.dim).bg(t.surface),
        ),
    ]
}

fn status_right<'a>(app: &App) -> Vec<Span<'a>> {
    let t = &app.cfg.theme;
    if let Some(toast) = &app.toast {
        let colour = match toast.level {
            Level::Info => t.accent,
            Level::Warn => t.warn,
            Level::Error => t.error,
        };
        return vec![Span::styled(
            format!(" {} ", toast.text),
            Style::new().fg(colour).bg(t.surface),
        )];
    }

    let mut spans = Vec::new();
    if app.zoom {
        spans.push(Span::styled(
            " zoom ",
            Style::new().fg(t.surface).bg(t.warn).bold(),
        ));
    }
    let marked = app.marked().len();
    if marked > 0 {
        spans.push(Span::styled(
            format!(" \u{25c9}{marked} "),
            Style::new().fg(t.accent).bg(t.surface),
        ));
    }
    if let Some(l) = app.layout_hint {
        spans.push(Span::styled(
            format!(" {} ", layout_name(l)),
            Style::new().fg(t.dim).bg(t.surface),
        ));
    }
    spans.push(Span::styled(
        format!(" {} ? ", app.leader.describe()),
        Style::new().fg(t.dim).bg(t.surface),
    ));
    spans
}

// ---------------------------------------------------------------------------
// Prompt
// ---------------------------------------------------------------------------

fn draw_prompt(f: &mut Frame, app: &App, ed: &crate::app::Editor, bar: Rect) {
    let t = &app.cfg.theme;
    f.buffer_mut().set_style(bar, Style::new().bg(t.surface_hi));

    let names: Vec<String> = app
        .targets()
        .iter()
        .filter_map(|id| app.pane(*id))
        .map(|p| p.spec.label.clone())
        .collect();
    let to = format!(" \u{2192} {} ", names.join(", "));
    let to_w = (to.width() as u16).min(bar.width / 2);

    let left = vec![
        Span::styled(" \u{276f} ", Style::new().fg(t.accent).bg(t.surface_hi).bold()),
        Span::styled(ed.text.clone(), Style::new().fg(t.text).bg(t.surface_hi)),
    ];
    f.render_widget(
        Paragraph::new(Line::from(left)),
        Rect::new(bar.x, bar.y, bar.width.saturating_sub(to_w), 1),
    );
    if to_w > 0 {
        f.render_widget(
            Paragraph::new(Line::from(Span::styled(
                trunc(&to, to_w as usize),
                Style::new().fg(t.dim).bg(t.surface_hi),
            ))),
            Rect::new(bar.right() - to_w, bar.y, to_w, 1),
        );
    }
}

// ---------------------------------------------------------------------------
// Overlays
// ---------------------------------------------------------------------------

/// A centred panel with a frame and a solid background, returning the area
/// left for content.
fn panel(f: &mut Frame, area: Rect, title: &str, w: u16, h: u16, t: &Theme) -> Rect {
    let w = w.min(area.width.saturating_sub(2));
    let h = h.min(area.height.saturating_sub(2));
    let rect = Rect::new(
        area.x + (area.width.saturating_sub(w)) / 2,
        area.y + (area.height.saturating_sub(h)) / 3,
        w,
        h,
    );
    f.render_widget(Clear, rect);
    let block = Block::bordered()
        .border_type(BorderType::Rounded)
        .border_style(Style::new().fg(t.accent))
        .style(Style::new().bg(t.surface))
        .title(Span::styled(
            format!(" {title} "),
            Style::new().fg(t.accent).bold(),
        ));
    let inner = block.inner(rect);
    f.render_widget(block, rect);
    inner
}

fn draw_palette(f: &mut Frame, app: &App, p: &crate::app::Picker, area: Rect) {
    let t = &app.cfg.theme;
    let rows = (p.hits.len() as u16 + 2).clamp(3, 16);
    let inner = panel(f, area, "run", 68, rows + 1, t);
    if inner.height < 2 {
        return;
    }

    let query = Rect::new(inner.x, inner.y, inner.width, 1);
    f.render_widget(
        Paragraph::new(Line::from(vec![
            Span::styled("\u{276f} ", Style::new().fg(t.accent)),
            Span::styled(p.query.clone(), Style::new().fg(t.text)),
            Span::styled(
                if p.query.is_empty() {
                    "type to filter"
                } else {
                    ""
                },
                Style::new().fg(t.dim),
            ),
        ])),
        query,
    );

    let list = Rect::new(inner.x, inner.y + 1, inner.width, inner.height - 1);
    let visible = list.height as usize;
    // Keep the selection inside the window without jumping around.
    let start = p.sel.saturating_sub(visible.saturating_sub(1));

    for (row, hit) in p.hits.iter().skip(start).take(visible).enumerate() {
        let Some(item) = p.items.get(*hit) else { continue };
        let y = list.y + row as u16;
        let selected = start + row == p.sel;
        let line = Rect::new(list.x, y, list.width, 1);
        if selected {
            f.buffer_mut().set_style(line, Style::new().bg(t.surface_hi));
        }
        let accent = item.accent.unwrap_or(t.accent);
        let mut spans = vec![
            Span::styled(
                if selected { "\u{2503}" } else { " " },
                Style::new().fg(accent),
            ),
            Span::styled(
                format!(" {:1} ", item.icon),
                Style::new().fg(if selected { accent } else { t.dim }),
            ),
            Span::styled(
                item.label.clone(),
                if selected {
                    Style::new().fg(t.text).bold()
                } else {
                    Style::new().fg(t.text)
                },
            ),
        ];
        if !item.hint.is_empty() {
            let used: usize = spans.iter().map(|s| s.content.width()).sum();
            let room = (list.width as usize).saturating_sub(used + 2);
            spans.push(Span::styled(
                format!("  {}", trunc(&item.hint, room)),
                Style::new().fg(t.dim),
            ));
        }
        f.render_widget(Paragraph::new(Line::from(spans)), line);
    }

    if p.hits.is_empty() {
        f.render_widget(
            Paragraph::new(Span::styled("  no matches", Style::new().fg(t.dim))),
            Rect::new(list.x, list.y, list.width, 1),
        );
    }
}

fn draw_help(f: &mut Frame, app: &App, area: Rect) {
    let t = &app.cfg.theme;
    let leader = app.leader.describe();
    let sections: &[(&str, &[(&str, &str)])] = &[
        (
            "panes",
            &[
                ("p", "command palette"),
                ("c o u g a s", "launch the agent on that key"),
                ("\\  |", "split beside"),
                ("-  _", "split below"),
                ("x", "close"),
                ("R", "restart a finished pane"),
            ],
        ),
        (
            "move",
            &[
                ("h j k l", "focus left/down/up/right"),
                ("tab", "next pane (shift+tab: previous)"),
                ("1 .. 9", "focus by number"),
                ("< >", "move this pane in the layout"),
            ],
        ),
        (
            "shape",
            &[
                ("H J K L", "grow toward that side"),
                ("space", "cycle columns/rows/grid/main-stack"),
                ("z", "zoom"),
                ("r", "rotate the surrounding split"),
                ("=", "even out every split"),
                ("drag a border", "resize with the mouse"),
            ],
        ),
        (
            "talk to agents",
            &[
                ("m", "mark this pane"),
                ("M", "mark or unmark all"),
                ("enter", "prompt every marked pane at once"),
                ("alt+enter", "send without pressing return"),
            ],
        ),
        (
            "other",
            &[
                ("[", "read scrollback"),
                (&leader, "send the leader key to the pane"),
                ("q", "quit"),
            ],
        ),
    ];

    let lines: usize = sections.iter().map(|(_, keys)| keys.len() + 2).sum();
    let inner = panel(
        f,
        area,
        &format!("{leader} then"),
        58,
        lines as u16 + 1,
        t,
    );

    let mut y = inner.y;
    for (name, keys) in sections {
        if y >= inner.bottom() {
            break;
        }
        f.render_widget(
            Paragraph::new(Span::styled(
                format!(" {name}"),
                Style::new().fg(t.accent).bold(),
            )),
            Rect::new(inner.x, y, inner.width, 1),
        );
        y += 1;
        for (key, what) in *keys {
            if y >= inner.bottom() {
                break;
            }
            f.render_widget(
                Paragraph::new(Line::from(vec![
                    Span::styled(format!("  {key:<14}"), Style::new().fg(t.text)),
                    Span::styled(*what, Style::new().fg(t.dim)),
                ])),
                Rect::new(inner.x, y, inner.width, 1),
            );
            y += 1;
        }
        y += 1;
    }
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

fn border_type(b: BorderStyle) -> BorderType {
    match b {
        BorderStyle::Rounded | BorderStyle::None => BorderType::Rounded,
        BorderStyle::Plain => BorderType::Plain,
        BorderStyle::Thick => BorderType::Thick,
    }
}

/// Cut a string to a display width, marking the cut with an ellipsis. Widths,
/// not bytes: a truncated pane title full of CJK would otherwise overflow.
fn trunc(s: &str, max: usize) -> String {
    if max == 0 {
        return String::new();
    }
    if s.width() <= max {
        return s.to_string();
    }
    let mut out = String::new();
    let mut w = 0;
    for c in s.chars() {
        let cw = c.width().unwrap_or(0);
        if w + cw > max.saturating_sub(1) {
            break;
        }
        out.push(c);
        w += cw;
    }
    out.push('\u{2026}');
    out
}

/// Unused pane id, handy in tests.
#[allow(dead_code)]
pub const NO_PANE: PaneId = 0;

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn truncation_counts_display_width() {
        assert_eq!(trunc("claude", 10), "claude");
        assert_eq!(trunc("claude", 4), "cla\u{2026}");
        assert_eq!(trunc("claude", 0), "");
        // Wide characters take two columns each.
        assert_eq!(trunc("日本語", 4).width(), 3);
    }
}
