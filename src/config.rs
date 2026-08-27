//! Configuration: agents, presets, keys, theme. Everything has a sane default,
//! so feather runs with no config file at all.

use std::collections::BTreeMap;
use std::path::{Path, PathBuf};

use anyhow::{Context, Result};
use serde::Deserialize;

use crate::theme::{Theme, parse_color};

#[derive(Debug, Clone, Deserialize)]
#[serde(untagged)]
pub enum Cmd {
    Line(String),
    Argv(Vec<String>),
}

impl Cmd {
    pub fn argv(&self) -> Vec<String> {
        match self {
            Cmd::Line(s) => split_args(s),
            Cmd::Argv(v) => v.clone(),
        }
    }
}

/// A launchable CLI. `feather claude` and the command palette both resolve to one of these.
#[derive(Debug, Clone)]
pub struct Agent {
    pub name: String,
    pub argv: Vec<String>,
    pub icon: String,
    pub accent: Option<ratatui::style::Color>,
    pub cwd: Option<PathBuf>,
    pub env: BTreeMap<String, String>,
    /// Optional single-key shortcut under the leader.
    pub key: Option<char>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "kebab-case")]
pub enum PresetLayout {
    Columns,
    Rows,
    Grid,
    MainStack,
}

#[derive(Debug, Clone)]
pub struct Preset {
    pub name: String,
    pub layout: PresetLayout,
    pub panes: Vec<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum BorderStyle {
    Rounded,
    Plain,
    Thick,
    None,
}

/// Settings that only window mode reads. They are parsed by every build, so a
/// config written on a machine with the `gui` feature still loads on one without.
#[derive(Debug, Clone)]
pub struct GuiConfig {
    pub font: Option<PathBuf>,
    pub bold_font: Option<PathBuf>,
    pub font_size: f32,
    /// Size of the window at startup, in cells.
    pub cols: u16,
    pub rows: u16,
    /// Pixels of breathing room around the whole grid.
    pub padding: u16,
}

impl Default for GuiConfig {
    fn default() -> Self {
        GuiConfig {
            font: None,
            bold_font: None,
            font_size: 14.0,
            cols: 120,
            rows: 34,
            padding: 10,
        }
    }
}

#[derive(Debug, Clone)]
pub struct Config {
    pub leader: String,
    pub gap: u16,
    pub border: BorderStyle,
    pub scrollback: usize,
    pub default_preset: Option<String>,
    pub shell: Vec<String>,
    pub theme: Theme,
    pub gui: GuiConfig,
    pub agents: Vec<Agent>,
    pub presets: Vec<Preset>,
    /// Where the config was loaded from, if anywhere.
    pub source: Option<PathBuf>,
}

impl Config {
    pub fn agent(&self, name: &str) -> Option<&Agent> {
        self.agents
            .iter()
            .find(|a| a.name.eq_ignore_ascii_case(name))
    }

    pub fn preset(&self, name: &str) -> Option<&Preset> {
        self.presets
            .iter()
            .find(|p| p.name.eq_ignore_ascii_case(name))
    }
}

// ---------------------------------------------------------------------------
// Raw (on-disk) shapes
// ---------------------------------------------------------------------------

#[derive(Debug, Default, Deserialize)]
#[serde(default, deny_unknown_fields)]
struct RawConfig {
    leader: Option<String>,
    gap: Option<u16>,
    border: Option<String>,
    scrollback: Option<usize>,
    default_preset: Option<String>,
    shell: Option<Cmd>,
    theme: RawTheme,
    gui: RawGui,
    #[serde(rename = "agent")]
    agents: Vec<RawAgent>,
    #[serde(rename = "preset")]
    presets: Vec<RawPreset>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, deny_unknown_fields)]
struct RawGui {
    font: Option<String>,
    bold_font: Option<String>,
    font_size: Option<f32>,
    cols: Option<u16>,
    rows: Option<u16>,
    padding: Option<u16>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, deny_unknown_fields)]
struct RawTheme {
    surface: Option<String>,
    surface_hi: Option<String>,
    text: Option<String>,
    dim: Option<String>,
    accent: Option<String>,
    ok: Option<String>,
    warn: Option<String>,
    error: Option<String>,
    accents: Option<Vec<String>>,
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct RawAgent {
    name: String,
    cmd: Cmd,
    #[serde(default)]
    icon: Option<String>,
    #[serde(default)]
    accent: Option<String>,
    #[serde(default)]
    cwd: Option<String>,
    #[serde(default)]
    env: BTreeMap<String, String>,
    #[serde(default)]
    key: Option<char>,
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct RawPreset {
    name: String,
    #[serde(default = "default_layout")]
    layout: PresetLayout,
    panes: Vec<String>,
}

fn default_layout() -> PresetLayout {
    PresetLayout::Columns
}

// ---------------------------------------------------------------------------
// Loading
// ---------------------------------------------------------------------------

pub fn config_path() -> Option<PathBuf> {
    if let Ok(p) = std::env::var("FEATHER_CONFIG") {
        return Some(PathBuf::from(p));
    }
    dirs::config_dir().map(|d| d.join("feather").join("config.toml"))
}

impl Config {
    /// Never fails: a broken config yields defaults plus a message to show in the bar.
    pub fn load() -> (Self, Option<String>) {
        let mut cfg = Config::builtin();
        let Some(path) = config_path() else {
            return (cfg, None);
        };
        if !path.exists() {
            return (cfg, None);
        }
        match load_from(&path) {
            Ok(raw) => {
                cfg.apply(raw);
                cfg.source = Some(path);
                (cfg, None)
            }
            Err(e) => {
                let msg = format!("config error in {}: {e:#}", path.display());
                (cfg, Some(msg))
            }
        }
    }

    fn builtin() -> Self {
        Config {
            leader: "ctrl+b".into(),
            gap: 1,
            border: BorderStyle::Rounded,
            scrollback: 5000,
            default_preset: None,
            shell: default_shell(),
            theme: Theme::default(),
            gui: GuiConfig::default(),
            agents: builtin_agents(),
            presets: Vec::new(),
            source: None,
        }
    }

    fn apply(&mut self, raw: RawConfig) {
        if let Some(v) = raw.leader {
            self.leader = v;
        }
        if let Some(v) = raw.gap {
            self.gap = v.min(4);
        }
        if let Some(v) = raw.scrollback {
            self.scrollback = v.min(200_000);
        }
        if let Some(v) = raw.border {
            self.border = match v.to_ascii_lowercase().as_str() {
                "plain" | "square" => BorderStyle::Plain,
                "thick" | "bold" => BorderStyle::Thick,
                "none" | "off" => BorderStyle::None,
                _ => BorderStyle::Rounded,
            };
        }
        if raw.default_preset.is_some() {
            self.default_preset = raw.default_preset;
        }
        if let Some(sh) = raw.shell {
            let argv = sh.argv();
            if !argv.is_empty() {
                self.shell = argv;
            }
        }

        let t = &mut self.theme;
        fn set(slot: &mut ratatui::style::Color, v: &Option<String>) {
            if let Some(s) = v {
                if let Some(c) = parse_color(s) {
                    *slot = c;
                }
            }
        }
        set(&mut t.surface, &raw.theme.surface);
        set(&mut t.surface_hi, &raw.theme.surface_hi);
        set(&mut t.text, &raw.theme.text);
        set(&mut t.dim, &raw.theme.dim);
        set(&mut t.accent, &raw.theme.accent);
        set(&mut t.ok, &raw.theme.ok);
        set(&mut t.warn, &raw.theme.warn);
        set(&mut t.error, &raw.theme.error);
        if let Some(list) = raw.theme.accents {
            let parsed: Vec<_> = list.iter().filter_map(|s| parse_color(s)).collect();
            if !parsed.is_empty() {
                t.accents = parsed;
            }
        }

        let g = &mut self.gui;
        g.font = raw.gui.font.map(expand_tilde).or(g.font.take());
        g.bold_font = raw.gui.bold_font.map(expand_tilde).or(g.bold_font.take());
        if let Some(v) = raw.gui.font_size {
            g.font_size = v.clamp(6.0, 72.0);
        }
        if let Some(v) = raw.gui.cols {
            g.cols = v.clamp(20, 500);
        }
        if let Some(v) = raw.gui.rows {
            g.rows = v.clamp(8, 200);
        }
        if let Some(v) = raw.gui.padding {
            g.padding = v.min(64);
        }

        for ra in raw.agents {
            let agent = Agent {
                name: ra.name.clone(),
                argv: ra.cmd.argv(),
                icon: ra.icon.unwrap_or_else(|| "\u{25aa}".into()),
                accent: ra.accent.as_deref().and_then(parse_color),
                cwd: ra.cwd.map(expand_tilde),
                env: ra.env,
                key: ra.key,
            };
            match self.agents.iter_mut().find(|a| a.name == agent.name) {
                Some(slot) => *slot = agent,
                None => self.agents.push(agent),
            }
        }

        for rp in raw.presets {
            let preset = Preset {
                name: rp.name,
                layout: rp.layout,
                panes: rp.panes,
            };
            match self.presets.iter_mut().find(|p| p.name == preset.name) {
                Some(slot) => *slot = preset,
                None => self.presets.push(preset),
            }
        }
    }
}

fn load_from(path: &Path) -> Result<RawConfig> {
    let text = std::fs::read_to_string(path).context("reading config")?;
    let raw: RawConfig = toml::from_str(&text).context("parsing config")?;
    Ok(raw)
}

fn builtin_agents() -> Vec<Agent> {
    let mk = |name: &str, argv: &[&str], icon: &str, key: Option<char>| Agent {
        name: name.into(),
        argv: argv.iter().map(|s| s.to_string()).collect(),
        icon: icon.into(),
        accent: None,
        cwd: None,
        env: BTreeMap::new(),
        key,
    };
    vec![
        mk("claude", &["claude"], "\u{2733}", Some('c')),
        mk("codex", &["codex"], "\u{25c7}", Some('o')),
        mk("opencode", &["opencode"], "\u{25c6}", Some('u')),
        mk("gemini", &["gemini"], "\u{2726}", Some('g')),
        mk("aider", &["aider"], "\u{25c8}", Some('a')),
        // Empty argv means "the configured shell".
        mk("shell", &[], "\u{276f}", Some('s')),
    ]
}

pub fn default_shell() -> Vec<String> {
    #[cfg(windows)]
    {
        for candidate in ["pwsh.exe", "powershell.exe"] {
            if which(candidate).is_some() {
                return vec![candidate.to_string(), "-NoLogo".into()];
            }
        }
        vec![std::env::var("COMSPEC").unwrap_or_else(|_| "cmd.exe".into())]
    }
    #[cfg(not(windows))]
    {
        vec![std::env::var("SHELL").unwrap_or_else(|_| "/bin/sh".into())]
    }
}

/// Minimal PATH lookup; used to pick a default shell and to check agents exist.
pub fn which(bin: &str) -> Option<PathBuf> {
    let p = Path::new(bin);
    if p.components().count() > 1 {
        return p.is_file().then(|| p.to_path_buf());
    }
    let path = std::env::var_os("PATH")?;
    let exts: Vec<String> = if cfg!(windows) {
        std::env::var("PATHEXT")
            .unwrap_or_else(|_| ".EXE;.CMD;.BAT;.COM".into())
            .split(';')
            .map(|s| s.to_ascii_lowercase())
            .collect()
    } else {
        Vec::new()
    };
    for dir in std::env::split_paths(&path) {
        let direct = dir.join(bin);
        if direct.is_file() {
            return Some(direct);
        }
        for ext in &exts {
            if ext.is_empty() {
                continue;
            }
            let cand = dir.join(format!("{bin}{ext}"));
            if cand.is_file() {
                return Some(cand);
            }
        }
    }
    None
}

fn expand_tilde(s: String) -> PathBuf {
    if let Some(rest) = s.strip_prefix("~/").or_else(|| s.strip_prefix("~\\")) {
        if let Some(home) = dirs::home_dir() {
            return home.join(rest);
        }
    }
    PathBuf::from(s)
}

/// Split a command line on whitespace, honouring single and double quotes.
pub fn split_args(s: &str) -> Vec<String> {
    let mut out = Vec::new();
    let mut cur = String::new();
    let mut quote: Option<char> = None;
    let mut quoted = false;
    for c in s.chars() {
        match quote {
            Some(q) if c == q => quote = None,
            Some(_) => cur.push(c),
            None if c == '\'' || c == '"' => {
                quote = Some(c);
                quoted = true;
            }
            None if c.is_whitespace() => {
                if quoted || !cur.is_empty() {
                    out.push(std::mem::take(&mut cur));
                    quoted = false;
                }
            }
            None => cur.push(c),
        }
    }
    if quoted || !cur.is_empty() {
        out.push(cur);
    }
    out
}

pub const DEFAULT_CONFIG: &str = include_str!("../assets/config.toml");

/// Write the starter config, refusing to clobber an existing one.
pub fn write_default_config() -> Result<PathBuf> {
    let path = config_path().context("could not determine a config directory")?;
    if path.exists() {
        anyhow::bail!("{} already exists", path.display());
    }
    if let Some(dir) = path.parent() {
        std::fs::create_dir_all(dir).context("creating config directory")?;
    }
    std::fs::write(&path, DEFAULT_CONFIG).context("writing config")?;
    Ok(path)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn splits_quoted_args() {
        assert_eq!(split_args("claude --resume"), vec!["claude", "--resume"]);
        assert_eq!(
            split_args("sh -c \"echo hi there\""),
            vec!["sh", "-c", "echo hi there"]
        );
        assert_eq!(split_args("  "), Vec::<String>::new());
        assert_eq!(split_args("a \"\" b"), vec!["a", "", "b"]);
    }

    #[test]
    fn shipped_config_parses_and_is_complete() {
        let raw: RawConfig = toml::from_str(DEFAULT_CONFIG).expect("default config parses");
        assert!(raw.agents.iter().any(|a| a.name == "claude"));
        assert!(!raw.presets.is_empty());
    }
}
