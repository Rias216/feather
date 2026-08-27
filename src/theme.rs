//! Colour palette for feather's chrome. Pane *contents* are never recoloured —
//! child programs keep their own colours so they look exactly as they would
//! standalone. Only the frame around them is themed.

use ratatui::style::Color;

#[derive(Clone, Debug)]
pub struct Theme {
    /// Background of the status bar and overlays.
    pub surface: Color,
    /// Slightly lifted surface, for the selected palette row.
    pub surface_hi: Color,
    /// Primary chrome text.
    pub text: Color,
    /// Secondary chrome text and inactive borders.
    pub dim: Color,
    /// Default accent, used where no pane accent applies.
    pub accent: Color,
    pub ok: Color,
    pub warn: Color,
    pub error: Color,
    /// Cycled per pane so every agent gets its own identity colour.
    pub accents: Vec<Color>,
}

impl Default for Theme {
    fn default() -> Self {
        Self {
            surface: Color::Rgb(0x14, 0x17, 0x1f),
            surface_hi: Color::Rgb(0x21, 0x26, 0x33),
            text: Color::Rgb(0xd7, 0xdc, 0xe5),
            dim: Color::Rgb(0x4d, 0x55, 0x66),
            accent: Color::Rgb(0x7d, 0xd3, 0xfc),
            ok: Color::Rgb(0x86, 0xef, 0xac),
            warn: Color::Rgb(0xfc, 0xd3, 0x4d),
            error: Color::Rgb(0xf8, 0x71, 0x71),
            accents: vec![
                Color::Rgb(0x7d, 0xd3, 0xfc), // sky
                Color::Rgb(0xc4, 0xb5, 0xfd), // violet
                Color::Rgb(0x86, 0xef, 0xac), // mint
                Color::Rgb(0xfc, 0xd3, 0x4d), // amber
                Color::Rgb(0xf9, 0xa8, 0xd4), // pink
                Color::Rgb(0x5e, 0xea, 0xd4), // teal
                Color::Rgb(0xfd, 0xa4, 0xaf), // rose
                Color::Rgb(0x93, 0xc5, 0xfd), // blue
            ],
        }
    }
}

impl Theme {
    /// Nth accent, wrapping. Used to colour panes as they are created.
    pub fn accent_n(&self, n: usize) -> Color {
        if self.accents.is_empty() {
            return self.accent;
        }
        self.accents[n % self.accents.len()]
    }
}

/// Accepts `#rrggbb`, `rrggbb`, a 0-255 palette index, or a handful of names.
pub fn parse_color(s: &str) -> Option<Color> {
    let s = s.trim();
    let hex = s.strip_prefix('#').unwrap_or(s);
    if hex.len() == 6 && hex.chars().all(|c| c.is_ascii_hexdigit()) {
        let r = u8::from_str_radix(&hex[0..2], 16).ok()?;
        let g = u8::from_str_radix(&hex[2..4], 16).ok()?;
        let b = u8::from_str_radix(&hex[4..6], 16).ok()?;
        return Some(Color::Rgb(r, g, b));
    }
    if let Ok(i) = s.parse::<u8>() {
        return Some(Color::Indexed(i));
    }
    Some(match s.to_ascii_lowercase().as_str() {
        "black" => Color::Black,
        "red" => Color::Red,
        "green" => Color::Green,
        "yellow" => Color::Yellow,
        "blue" => Color::Blue,
        "magenta" => Color::Magenta,
        "cyan" => Color::Cyan,
        "white" => Color::White,
        "gray" | "grey" => Color::DarkGray,
        "reset" | "default" => Color::Reset,
        _ => return None,
    })
}
