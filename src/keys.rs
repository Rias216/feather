//! Input translation.
//!
//! Two jobs live here: parsing the leader chord from config, and turning the
//! events our own terminal hands us into the bytes a child program would have
//! received had it been running alone. Everything a pane does not consume as a
//! feather command goes through `encode_key`, so the illusion has to be exact —
//! an agent running inside feather must not be able to tell.

use ratatui::crossterm::event::{
    KeyCode, KeyEvent, KeyModifiers, MouseButton, MouseEvent, MouseEventKind,
};
use vt100::{MouseProtocolEncoding as Enc, MouseProtocolMode as Mode};

const ESC: u8 = 0x1b;

// ---------------------------------------------------------------------------
// Chords
// ---------------------------------------------------------------------------

/// A single key plus modifiers, as written in config: `"ctrl+b"`, `"alt+f"`, `"f12"`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Chord {
    pub code: KeyCode,
    pub mods: KeyModifiers,
}

impl Chord {
    pub fn parse(s: &str) -> Option<Chord> {
        let mut mods = KeyModifiers::NONE;
        let mut last: Option<String> = None;
        for part in s.split('+').map(str::trim).filter(|p| !p.is_empty()) {
            match part.to_ascii_lowercase().as_str() {
                "ctrl" | "control" if last.is_none() => mods |= KeyModifiers::CONTROL,
                "alt" | "meta" | "option" if last.is_none() => mods |= KeyModifiers::ALT,
                "shift" if last.is_none() => mods |= KeyModifiers::SHIFT,
                "super" | "cmd" | "win" if last.is_none() => mods |= KeyModifiers::SUPER,
                _ => last = Some(part.to_string()),
            }
        }
        let code = key_code(&last?)?;
        if matches!(code, KeyCode::Char(c) if c.is_ascii_uppercase()) {
            mods |= KeyModifiers::SHIFT;
        }
        Some(Chord {
            code: lower(code),
            mods: mods & RELEVANT,
        })
    }

    /// Does this event *mean* this chord? Terminals disagree about how they
    /// report a few combinations, so a couple of well-known aliases are
    /// accepted rather than the leader silently never firing.
    pub fn matches(&self, ev: &KeyEvent) -> bool {
        let code = lower(ev.code);
        let mods = ev.modifiers & RELEVANT;
        if code == self.code && mods == self.mods {
            return true;
        }
        // ctrl+space arrives as NUL, or as ctrl+@, depending on the terminal.
        let ctrl_space = self.mods == KeyModifiers::CONTROL && self.code == KeyCode::Char(' ');
        ctrl_space
            && (code == KeyCode::Null
                || (code == KeyCode::Char('@') && mods.contains(KeyModifiers::CONTROL)))
    }

    pub fn describe(&self) -> String {
        let mut s = String::new();
        for (bit, name) in [
            (KeyModifiers::CONTROL, "ctrl"),
            (KeyModifiers::ALT, "alt"),
            (KeyModifiers::SUPER, "super"),
            (KeyModifiers::SHIFT, "shift"),
        ] {
            if self.mods.contains(bit) {
                s.push_str(name);
                s.push('+');
            }
        }
        s.push_str(&key_name(self.code));
        s
    }
}

const RELEVANT: KeyModifiers = KeyModifiers::CONTROL
    .union(KeyModifiers::ALT)
    .union(KeyModifiers::SHIFT)
    .union(KeyModifiers::SUPER);

/// Uppercase letters carry their shift in the modifier set, not in the char, so
/// that `Char('B') + SHIFT` and `Char('b') + SHIFT` compare equal.
fn lower(code: KeyCode) -> KeyCode {
    match code {
        KeyCode::Char(c) if c.is_ascii_uppercase() => KeyCode::Char(c.to_ascii_lowercase()),
        other => other,
    }
}

fn key_code(name: &str) -> Option<KeyCode> {
    let lower = name.to_ascii_lowercase();
    if let Some(digits) = lower.strip_prefix('f') {
        if let Ok(n) = digits.parse::<u8>() {
            if (1..=24).contains(&n) {
                return Some(KeyCode::F(n));
            }
        }
    }
    Some(match lower.as_str() {
        "space" | "spc" => KeyCode::Char(' '),
        "enter" | "return" | "cr" => KeyCode::Enter,
        "tab" => KeyCode::Tab,
        "backtab" => KeyCode::BackTab,
        "esc" | "escape" => KeyCode::Esc,
        "bs" | "backspace" => KeyCode::Backspace,
        "del" | "delete" => KeyCode::Delete,
        "ins" | "insert" => KeyCode::Insert,
        "home" => KeyCode::Home,
        "end" => KeyCode::End,
        "pgup" | "pageup" => KeyCode::PageUp,
        "pgdn" | "pagedown" => KeyCode::PageDown,
        "up" => KeyCode::Up,
        "down" => KeyCode::Down,
        "left" => KeyCode::Left,
        "right" => KeyCode::Right,
        _ => {
            let mut chars = name.chars();
            let c = chars.next()?;
            if chars.next().is_some() {
                return None;
            }
            KeyCode::Char(c)
        }
    })
}

fn key_name(code: KeyCode) -> String {
    match code {
        KeyCode::Char(' ') => "space".into(),
        KeyCode::Char(c) => c.to_string(),
        KeyCode::F(n) => format!("f{n}"),
        KeyCode::Enter => "enter".into(),
        KeyCode::Tab => "tab".into(),
        KeyCode::Esc => "esc".into(),
        KeyCode::Backspace => "backspace".into(),
        other => format!("{other:?}").to_ascii_lowercase(),
    }
}

// ---------------------------------------------------------------------------
// Keys out to the child
// ---------------------------------------------------------------------------

/// xterm's modifier parameter: 1, plus a bit per held modifier.
fn mod_param(m: KeyModifiers) -> u8 {
    1 + u8::from(m.contains(KeyModifiers::SHIFT))
        + 2 * u8::from(m.contains(KeyModifiers::ALT))
        + 4 * u8::from(m.contains(KeyModifiers::CONTROL))
}

/// `ESC [ 1 ; m <final>`, or the unmodified form when nothing is held. `ss3`
/// picks the DECCKM/application variant for cursor and edit keys.
fn csi_letter(out: &mut Vec<u8>, m: KeyModifiers, ss3: bool, final_byte: u8) {
    let p = mod_param(m);
    if p == 1 {
        out.push(ESC);
        out.push(if ss3 { b'O' } else { b'[' });
    } else {
        out.extend_from_slice(b"\x1b[1;");
        out.extend_from_slice(p.to_string().as_bytes());
    }
    out.push(final_byte);
}

/// `ESC [ n ~`, gaining `; m` when a modifier is held.
fn csi_tilde(out: &mut Vec<u8>, m: KeyModifiers, n: u8) {
    out.extend_from_slice(b"\x1b[");
    out.extend_from_slice(n.to_string().as_bytes());
    let p = mod_param(m);
    if p != 1 {
        out.push(b';');
        out.extend_from_slice(p.to_string().as_bytes());
    }
    out.push(b'~');
}

/// The control byte for `ctrl+<c>`, or `None` when that combination has none
/// and the character should be sent on its own.
fn ctrl_byte(c: char) -> Option<u8> {
    let c = c.to_ascii_lowercase();
    Some(match c {
        'a'..='z' => c as u8 - b'a' + 1,
        ' ' | '@' | '2' => 0,
        '[' | '3' => 27,
        '\\' | '4' => 28,
        ']' | '5' => 29,
        '^' | '6' => 30,
        '_' | '7' | '/' => 31,
        '?' | '8' => 127,
        _ => return None,
    })
}

/// Translate a key press into the bytes a child expects. `app_cursor` is the
/// pane's current DECCKM state, which decides whether arrows are `ESC [ A` or
/// `ESC O A` — get this wrong and every readline-based CLI misbehaves.
pub fn encode_key(ev: &KeyEvent, app_cursor: bool) -> Vec<u8> {
    use KeyCode as K;
    let m = ev.modifiers;
    let alt = m.contains(KeyModifiers::ALT);
    let ctrl = m.contains(KeyModifiers::CONTROL);
    let mut out = Vec::with_capacity(8);

    match ev.code {
        K::Char(c) => {
            if alt {
                out.push(ESC);
            }
            match ctrl.then(|| ctrl_byte(c)).flatten() {
                Some(b) => out.push(b),
                None => {
                    let mut buf = [0u8; 4];
                    out.extend_from_slice(c.encode_utf8(&mut buf).as_bytes());
                }
            }
        }
        K::Enter => {
            if alt {
                out.push(ESC);
            }
            out.push(b'\r');
        }
        K::Tab => {
            if alt {
                out.push(ESC);
            }
            out.push(b'\t');
        }
        K::BackTab => out.extend_from_slice(b"\x1b[Z"),
        K::Backspace => {
            if alt {
                out.push(ESC);
            }
            // DEL is what terminals send; ctrl+backspace conventionally sends BS.
            out.push(if ctrl { 0x08 } else { 0x7f });
        }
        K::Esc => out.push(ESC),
        K::Null => out.push(0),
        K::Up => csi_letter(&mut out, m, app_cursor, b'A'),
        K::Down => csi_letter(&mut out, m, app_cursor, b'B'),
        K::Right => csi_letter(&mut out, m, app_cursor, b'C'),
        K::Left => csi_letter(&mut out, m, app_cursor, b'D'),
        K::Home => csi_letter(&mut out, m, app_cursor, b'H'),
        K::End => csi_letter(&mut out, m, app_cursor, b'F'),
        K::Insert => csi_tilde(&mut out, m, 2),
        K::Delete => csi_tilde(&mut out, m, 3),
        K::PageUp => csi_tilde(&mut out, m, 5),
        K::PageDown => csi_tilde(&mut out, m, 6),
        // F1-F4 are SS3 keys; F5 and up are numbered tilde keys.
        K::F(n @ 1..=4) => csi_letter(&mut out, m, true, b'P' + (n - 1)),
        K::F(n) => {
            let code = match n {
                5 => 15,
                6..=10 => 17 + (n - 6),
                11 | 12 => 23 + (n - 11),
                13..=16 => 25 + (n - 13),
                17..=20 => 31 + (n - 17),
                _ => return out,
            };
            csi_tilde(&mut out, m, code);
        }
        _ => {}
    }
    out
}

/// Wrap pasted text the way the pane asked for it. Without bracketed paste a
/// multi-line paste would run each line as a command, so newlines are folded to
/// carriage returns and nothing else is added.
pub fn encode_paste(text: &str, bracketed: bool) -> Vec<u8> {
    let body = text.replace("\r\n", "\r").replace('\n', "\r");
    if !bracketed {
        return body.into_bytes();
    }
    let mut out = Vec::with_capacity(body.len() + 12);
    out.extend_from_slice(b"\x1b[200~");
    // A literal end-marker inside the payload would end the paste early.
    out.extend_from_slice(body.replace("\x1b[201~", "").as_bytes());
    out.extend_from_slice(b"\x1b[201~");
    out
}

// ---------------------------------------------------------------------------
// Mouse out to the child
// ---------------------------------------------------------------------------

/// Encode a mouse event at pane-relative `(col, row)`, both zero-based. Returns
/// `None` when the pane has not asked for this class of event, which is the
/// common case and lets the caller scroll the pane instead.
pub fn encode_mouse(ev: &MouseEvent, mode: Mode, enc: Enc, col: u16, row: u16) -> Option<Vec<u8>> {
    if mode == Mode::None {
        return None;
    }
    let (base, released) = match ev.kind {
        MouseEventKind::Down(b) => (button_code(b), false),
        MouseEventKind::Up(b) => {
            if mode == Mode::Press {
                return None;
            }
            (button_code(b), true)
        }
        MouseEventKind::Drag(b) => {
            if !matches!(mode, Mode::ButtonMotion | Mode::AnyMotion) {
                return None;
            }
            (button_code(b) + 32, false)
        }
        MouseEventKind::Moved => {
            if mode != Mode::AnyMotion {
                return None;
            }
            (35, false)
        }
        MouseEventKind::ScrollUp => (64, false),
        MouseEventKind::ScrollDown => (65, false),
        MouseEventKind::ScrollLeft => (66, false),
        MouseEventKind::ScrollRight => (67, false),
    };

    let mut b = base;
    if ev.modifiers.contains(KeyModifiers::SHIFT) {
        b += 4;
    }
    if ev.modifiers.contains(KeyModifiers::ALT) {
        b += 8;
    }
    if ev.modifiers.contains(KeyModifiers::CONTROL) {
        b += 16;
    }
    let (x, y) = (col + 1, row + 1);

    Some(match enc {
        Enc::Sgr => format!("\x1b[<{b};{x};{y}{}", if released { 'm' } else { 'M' }).into_bytes(),
        Enc::Utf8 => {
            // The same shape as the default encoding, but coordinates are
            // encoded as characters, so they can exceed column 223.
            let b = if released { 3 } else { b };
            let mut out = b"\x1b[M".to_vec();
            let mut buf = [0u8; 4];
            for v in [u32::from(b) + 32, u32::from(x) + 32, u32::from(y) + 32] {
                let c = char::from_u32(v).unwrap_or('\u{fffd}');
                out.extend_from_slice(c.encode_utf8(&mut buf).as_bytes());
            }
            out
        }
        Enc::Default => {
            // One byte per field, so anything past column 223 is unreportable.
            if x > 223 || y > 223 {
                return None;
            }
            let b = if released { 3 } else { b };
            vec![ESC, b'[', b'M', b + 32, (x as u8) + 32, (y as u8) + 32]
        }
    })
}

fn button_code(b: MouseButton) -> u8 {
    match b {
        MouseButton::Left => 0,
        MouseButton::Middle => 1,
        MouseButton::Right => 2,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ev(code: KeyCode, mods: KeyModifiers) -> KeyEvent {
        KeyEvent::new(code, mods)
    }

    fn mouse(kind: MouseEventKind) -> MouseEvent {
        MouseEvent {
            kind,
            column: 0,
            row: 0,
            modifiers: KeyModifiers::NONE,
        }
    }

    #[test]
    fn parses_leader_chords() {
        let c = Chord::parse("ctrl+b").unwrap();
        assert_eq!(c.code, KeyCode::Char('b'));
        assert!(c.mods.contains(KeyModifiers::CONTROL));
        assert_eq!(Chord::parse("f12").unwrap().code, KeyCode::F(12));
        assert_eq!(Chord::parse("ctrl+space").unwrap().code, KeyCode::Char(' '));
        assert!(Chord::parse("ctrl+").is_none());
        assert_eq!(Chord::parse("ctrl+b").unwrap().describe(), "ctrl+b");
    }

    #[test]
    fn shifted_letters_match_regardless_of_case() {
        let c = Chord::parse("ctrl+B").unwrap();
        assert!(c.mods.contains(KeyModifiers::SHIFT));
        assert!(c.matches(&ev(
            KeyCode::Char('B'),
            KeyModifiers::CONTROL | KeyModifiers::SHIFT
        )));
    }

    #[test]
    fn ctrl_space_is_accepted_however_the_terminal_reports_it() {
        let c = Chord::parse("ctrl+space").unwrap();
        assert!(c.matches(&ev(KeyCode::Char(' '), KeyModifiers::CONTROL)));
        assert!(c.matches(&ev(KeyCode::Null, KeyModifiers::NONE)));
        assert!(c.matches(&ev(KeyCode::Char('@'), KeyModifiers::CONTROL)));
        assert!(!c.matches(&ev(KeyCode::Char(' '), KeyModifiers::NONE)));
    }

    #[test]
    fn control_characters_match_the_classics() {
        assert_eq!(
            encode_key(&ev(KeyCode::Char('c'), KeyModifiers::CONTROL), false),
            vec![3]
        );
        assert_eq!(
            encode_key(&ev(KeyCode::Char('d'), KeyModifiers::CONTROL), false),
            vec![4]
        );
        // alt prefixes with ESC rather than replacing the byte
        assert_eq!(
            encode_key(&ev(KeyCode::Char('f'), KeyModifiers::ALT), false),
            vec![ESC, b'f']
        );
        assert_eq!(
            encode_key(&ev(KeyCode::Backspace, KeyModifiers::NONE), false),
            vec![0x7f]
        );
    }

    #[test]
    fn arrows_follow_application_cursor_mode() {
        assert_eq!(
            encode_key(&ev(KeyCode::Up, KeyModifiers::NONE), false),
            b"\x1b[A".to_vec()
        );
        assert_eq!(
            encode_key(&ev(KeyCode::Up, KeyModifiers::NONE), true),
            b"\x1bOA".to_vec()
        );
        // A modifier always forces the CSI form, application mode or not.
        assert_eq!(
            encode_key(&ev(KeyCode::Left, KeyModifiers::CONTROL), true),
            b"\x1b[1;5D".to_vec()
        );
        assert_eq!(
            encode_key(&ev(KeyCode::Right, KeyModifiers::SHIFT), false),
            b"\x1b[1;2C".to_vec()
        );
    }

    #[test]
    fn function_and_edit_keys() {
        assert_eq!(
            encode_key(&ev(KeyCode::F(1), KeyModifiers::NONE), false),
            b"\x1bOP".to_vec()
        );
        assert_eq!(
            encode_key(&ev(KeyCode::F(5), KeyModifiers::NONE), false),
            b"\x1b[15~".to_vec()
        );
        assert_eq!(
            encode_key(&ev(KeyCode::F(12), KeyModifiers::NONE), false),
            b"\x1b[24~".to_vec()
        );
        assert_eq!(
            encode_key(&ev(KeyCode::Delete, KeyModifiers::NONE), false),
            b"\x1b[3~".to_vec()
        );
        assert_eq!(
            encode_key(&ev(KeyCode::PageUp, KeyModifiers::CONTROL), false),
            b"\x1b[5;5~".to_vec()
        );
    }

    #[test]
    fn paste_is_bracketed_only_when_asked() {
        assert_eq!(encode_paste("a\nb", false), b"a\rb".to_vec());
        assert_eq!(
            encode_paste("a\r\nb", true),
            b"\x1b[200~a\rb\x1b[201~".to_vec()
        );
        // An embedded terminator cannot be allowed to end the paste early.
        assert_eq!(
            encode_paste("x\x1b[201~y", true),
            b"\x1b[200~xy\x1b[201~".to_vec()
        );
    }

    #[test]
    fn mouse_respects_the_panes_requested_mode() {
        let down = mouse(MouseEventKind::Down(MouseButton::Left));
        assert!(encode_mouse(&down, Mode::None, Enc::Sgr, 3, 4).is_none());
        assert_eq!(
            encode_mouse(&down, Mode::PressRelease, Enc::Sgr, 3, 4).unwrap(),
            b"\x1b[<0;4;5M".to_vec()
        );

        let up = mouse(MouseEventKind::Up(MouseButton::Left));
        // X10 mode reports presses only.
        assert!(encode_mouse(&up, Mode::Press, Enc::Sgr, 3, 4).is_none());
        assert_eq!(
            encode_mouse(&up, Mode::PressRelease, Enc::Sgr, 3, 4).unwrap(),
            b"\x1b[<0;4;5m".to_vec()
        );

        // The default encoding cannot address past column 223.
        assert!(encode_mouse(&down, Mode::PressRelease, Enc::Default, 300, 4).is_none());
        assert_eq!(
            encode_mouse(&down, Mode::PressRelease, Enc::Default, 3, 4).unwrap(),
            vec![ESC, b'[', b'M', 32, 36, 37]
        );
    }

    #[test]
    fn motion_needs_a_motion_mode() {
        let moved = mouse(MouseEventKind::Moved);
        assert!(encode_mouse(&moved, Mode::ButtonMotion, Enc::Sgr, 0, 0).is_none());
        assert!(encode_mouse(&moved, Mode::AnyMotion, Enc::Sgr, 0, 0).is_some());
    }
}
