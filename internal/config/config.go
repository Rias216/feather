// Package config loads feather's settings: agents, presets, keys and theme.
// Everything has a sane default, so feather runs with no config file at all.
package config

import (
	_ "embed"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/Rias216/feather/internal/tiling"
)

// DefaultTOML is the starter config `feather init` writes. It is also the
// documentation: every key feather understands appears in it.
//
//go:embed default.toml
var DefaultTOML string

type BorderStyle int

const (
	BorderRounded BorderStyle = iota
	BorderPlain
	BorderThick
	BorderNone
)

func parseBorder(s string) BorderStyle {
	switch strings.ToLower(s) {
	case "plain", "square":
		return BorderPlain
	case "thick", "bold":
		return BorderThick
	case "none", "off":
		return BorderNone
	default:
		return BorderRounded
	}
}

// Agent is a launchable CLI. `feather claude` and the command palette both
// resolve to one of these.
type Agent struct {
	Name string
	// Argv is empty for the shell agent, which means "whatever Shell says".
	Argv   []string
	Icon   string
	Accent color.Color
	Dir    string
	Env    map[string]string
	// Key is an optional single-key shortcut under the leader.
	Key string
}

// Command is what this agent actually runs, given the configured shell.
func (a Agent) Command(shell []string) []string {
	if len(a.Argv) == 0 {
		return shell
	}
	return a.Argv
}

type Preset struct {
	Name   string
	Layout tiling.Layout
	Panes  []string
}

// Shared palette
type Theme struct {
	Surface   color.RGBA
	SurfaceHi color.RGBA
	Text      color.RGBA
	Dim       color.RGBA
	Accent    color.RGBA
	OK        color.RGBA
	Warn      color.RGBA
	Error     color.RGBA
	// Accents is cycled per pane, so every agent gets its own identity colour.
	Accents []color.RGBA
}

// AccentN returns the nth accent, wrapping.
func (t Theme) AccentN(n int) color.RGBA {
	if len(t.Accents) == 0 {
		return t.Accent
	}
	return t.Accents[n%len(t.Accents)]
}

// GUI holds settings only window mode reads. They are parsed by every build so
// one config file works for both modes.
type GUI struct {
	// FontFamily is a CSS font stack, since window mode renders in a webview.
	FontFamily string
	FontSize   float64
	Cols, Rows int
	// Padding is pixels of breathing room around the whole grid.
	Padding int
}

// Sidebar is the panel down the right of the session.
type Sidebar struct {
	// Open is whether it starts showing.
	Open bool
	// Width is how many columns it takes. Columns rather than pixels, because
	// the tiles are laid out in columns and the two have to agree exactly.
	Width int
}

// Browser defaults
type Browser struct {
	Home      string
	Bookmarks []string
	// Tint colours browser tabs. Empty means the theme's accent.
	Tint string
}

// Accent is the colour browser tabs take, if the config named one.
func (b Browser) Accent() (color.RGBA, bool) {
	if b.Tint == "" {
		return color.RGBA{}, false
	}
	return ParseColor(b.Tint)
}

type Config struct {
	Voice         Voice
	Leader        string
	Gap           int
	Border        BorderStyle
	Scrollback    int
	DefaultPreset string
	Shell         []string
	Theme         Theme
	GUI           GUI
	Sidebar       Sidebar
	Browser       Browser
	Agents        []Agent
	Presets       []Preset
	// Source is where the config was loaded from, if anywhere.
	Source string
}

// Agent finds an agent by name, case-insensitively.
func (c *Config) Agent(name string) (Agent, bool) {
	for _, a := range c.Agents {
		if strings.EqualFold(a.Name, name) {
			return a, true
		}
	}
	return Agent{}, false
}

// AgentForKey finds the agent bound to a single-key leader shortcut.
func (c *Config) AgentForKey(key string) (Agent, bool) {
	for _, a := range c.Agents {
		if a.Key != "" && a.Key == key {
			return a, true
		}
	}
	return Agent{}, false
}

func (c *Config) Preset(name string) (Preset, bool) {
	for _, p := range c.Presets {
		if strings.EqualFold(p.Name, name) {
			return p, true
		}
	}
	return Preset{}, false
}

// ---------------------------------------------------------------------------
// On-disk shapes
// ---------------------------------------------------------------------------

// Cmd accepts either a command line or an argv array, so both of these work:
//
//	cmd = "claude --resume"
//	cmd = ["claude", "--resume"]
type Cmd []string

func (c *Cmd) UnmarshalTOML(v any) error {
	switch x := v.(type) {
	case string:
		*c = SplitArgs(x)
	case []any:
		out := make(Cmd, 0, len(x))
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return fmt.Errorf("command arguments must be strings, got %T", e)
			}
			out = append(out, s)
		}
		*c = out
	default:
		return fmt.Errorf("a command must be a string or an array of strings, got %T", v)
	}
	return nil
}

type rawConfig struct {
	Voice         Voice       `toml:"voice"`
	Leader        *string     `toml:"leader"`
	Gap           *int        `toml:"gap"`
	Border        *string     `toml:"border"`
	Scrollback    *int        `toml:"scrollback"`
	DefaultPreset *string     `toml:"default_preset"`
	Shell         *Cmd        `toml:"shell"`
	Theme         rawTheme    `toml:"theme"`
	GUI           rawGUI      `toml:"gui"`
	Sidebar       rawSidebar  `toml:"sidebar"`
	Browser       rawBrowser  `toml:"browser"`
	Agents        []rawAgent  `toml:"agent"`
	Presets       []rawPreset `toml:"preset"`
}

type rawTheme struct {
	Surface   *string  `toml:"surface"`
	SurfaceHi *string  `toml:"surface_hi"`
	Text      *string  `toml:"text"`
	Dim       *string  `toml:"dim"`
	Accent    *string  `toml:"accent"`
	OK        *string  `toml:"ok"`
	Warn      *string  `toml:"warn"`
	Error     *string  `toml:"error"`
	Accents   []string `toml:"accents"`
}

type rawGUI struct {
	FontFamily *string  `toml:"font_family"`
	FontSize   *float64 `toml:"font_size"`
	Cols       *int     `toml:"cols"`
	Rows       *int     `toml:"rows"`
	Padding    *int     `toml:"padding"`
}

type rawSidebar struct {
	Open  *bool `toml:"open"`
	Width *int  `toml:"width"`
}

type rawBrowser struct {
	Home      *string  `toml:"home"`
	Bookmarks []string `toml:"bookmarks"`
	Tint      *string  `toml:"tint"`
}

type rawAgent struct {
	Name   string            `toml:"name"`
	Cmd    Cmd               `toml:"cmd"`
	Icon   *string           `toml:"icon"`
	Accent *string           `toml:"accent"`
	Dir    *string           `toml:"dir"`
	Env    map[string]string `toml:"env"`
	Key    *string           `toml:"key"`
}

type rawPreset struct {
	Name   string   `toml:"name"`
	Layout *string  `toml:"layout"`
	Panes  []string `toml:"panes"`
}

// ---------------------------------------------------------------------------
// Loading
// ---------------------------------------------------------------------------

// Path is where feather looks for its config.
func Path() string {
	if p := os.Getenv("FEATHER_CONFIG"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "feather", "config.toml")
}

// Load never fails: a broken config yields the defaults plus a warning to show
// in the status bar, because losing your whole session to a typo is worse than
// running with the wrong colours.
func Load() (*Config, string) {
	cfg := Defaults()
	path := Path()
	if path == "" {
		return cfg, ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return cfg, fmt.Sprintf("could not read %s: %v", path, err)
		}
		return cfg, ""
	}

	var raw rawConfig
	meta, err := toml.Decode(string(data), &raw)
	if err != nil {
		return cfg, fmt.Sprintf("config error in %s: %v", path, err)
	}
	warning := ""
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, 0, len(undecoded))
		for _, k := range undecoded {
			keys = append(keys, k.String())
		}
		warning = fmt.Sprintf("unknown config key(s): %s", strings.Join(keys, ", "))
	}
	cfg.apply(raw)
	cfg.Source = path
	return cfg, warning
}

// Defaults is a complete, working configuration with no file involved.
func Defaults() *Config {
	return &Config{
		Leader:     "ctrl+b",
		Gap:        1,
		Border:     BorderRounded,
		Scrollback: 5000,
		Shell:      DefaultShell(),
		Theme: Theme{
			Surface:   rgb(0x1b, 0x1c, 0x1e),
			SurfaceHi: rgb(0x29, 0x2b, 0x2e),
			Text:      rgb(0xe5, 0xe7, 0xe8),
			Dim:       rgb(0x85, 0x89, 0x8f),
			Accent:    rgb(0xb4, 0xd4, 0xc4),
			OK:        rgb(0x88, 0xc0, 0xa2),
			Warn:      rgb(0xd9, 0xb5, 0x7c),
			Error:     rgb(0xe0, 0x92, 0x92),
			Accents: []color.RGBA{
				rgb(0x4a, 0xa5, 0xeb), // blue
				rgb(0x98, 0x90, 0xd9), // violet
				rgb(0x65, 0xbd, 0x92), // mint
				rgb(0xe2, 0xb8, 0x6b), // amber
				rgb(0xd8, 0x95, 0xb7), // pink
				rgb(0x63, 0xb9, 0xb4), // teal
				rgb(0xde, 0x91, 0x98), // rose
				rgb(0x89, 0xae, 0xde), // sky
			},
		},
		GUI: GUI{
			FontFamily: `"JetBrains Mono", "Cascadia Mono", Consolas, monospace`,
			FontSize:   14,
			// Window size
			Cols:    190,
			Rows:    44,
			Padding: 12,
		},
		Sidebar: Sidebar{Open: true, Width: 50},
		Browser: Browser{
			// No home page on purpose: a tile that opens straight onto a
			// blank start panel with the address bar waiting costs nothing
			// and asks nobody's network a question they did not ask for.
			Home: "",
			Tint: "#a78bfa",
			Bookmarks: []string{
				"http://localhost:3000",
				"https://pkg.go.dev",
				"https://developer.mozilla.org",
			},
		},
		Agents: builtinAgents(),
	}
}

func (c *Config) apply(raw rawConfig) {
	c.Voice = raw.Voice
	setString(&c.Leader, raw.Leader)
	if raw.Gap != nil {
		c.Gap = clamp(*raw.Gap, 0, 4)
	}
	if raw.Scrollback != nil {
		c.Scrollback = clamp(*raw.Scrollback, 0, 200_000)
	}
	if raw.Border != nil {
		c.Border = parseBorder(*raw.Border)
	}
	setString(&c.DefaultPreset, raw.DefaultPreset)
	if raw.Shell != nil && len(*raw.Shell) > 0 {
		c.Shell = *raw.Shell
	}

	t := &c.Theme
	setColor(&t.Surface, raw.Theme.Surface)
	setColor(&t.SurfaceHi, raw.Theme.SurfaceHi)
	setColor(&t.Text, raw.Theme.Text)
	setColor(&t.Dim, raw.Theme.Dim)
	setColor(&t.Accent, raw.Theme.Accent)
	setColor(&t.OK, raw.Theme.OK)
	setColor(&t.Warn, raw.Theme.Warn)
	setColor(&t.Error, raw.Theme.Error)
	if len(raw.Theme.Accents) > 0 {
		var accents []color.RGBA
		for _, s := range raw.Theme.Accents {
			if c, ok := ParseColor(s); ok {
				accents = append(accents, c)
			}
		}
		if len(accents) > 0 {
			t.Accents = accents
		}
	}

	g := &c.GUI
	setString(&g.FontFamily, raw.GUI.FontFamily)
	if raw.GUI.FontSize != nil {
		g.FontSize = clampF(*raw.GUI.FontSize, 6, 72)
	}
	if raw.GUI.Cols != nil {
		g.Cols = clamp(*raw.GUI.Cols, 20, 500)
	}
	if raw.GUI.Rows != nil {
		g.Rows = clamp(*raw.GUI.Rows, 8, 200)
	}
	if raw.GUI.Padding != nil {
		g.Padding = clamp(*raw.GUI.Padding, 0, 64)
	}

	if raw.Sidebar.Open != nil {
		c.Sidebar.Open = *raw.Sidebar.Open
	}
	if raw.Sidebar.Width != nil {
		c.Sidebar.Width = clamp(*raw.Sidebar.Width, 20, 80)
	}

	setString(&c.Browser.Home, raw.Browser.Home)
	setString(&c.Browser.Tint, raw.Browser.Tint)
	if len(raw.Browser.Bookmarks) > 0 {
		c.Browser.Bookmarks = raw.Browser.Bookmarks
	}

	for _, ra := range raw.Agents {
		if ra.Name == "" {
			continue
		}
		agent := Agent{
			Name: ra.Name,
			Argv: ra.Cmd,
			Icon: "▪",
			Env:  ra.Env,
		}
		if ra.Icon != nil {
			agent.Icon = *ra.Icon
		}
		if ra.Accent != nil {
			if col, ok := ParseColor(*ra.Accent); ok {
				agent.Accent = col
			}
		}
		if ra.Dir != nil {
			agent.Dir = ExpandTilde(*ra.Dir)
		}
		if ra.Key != nil {
			agent.Key = *ra.Key
		}
		c.upsertAgent(agent)
	}

	for _, rp := range raw.Presets {
		if rp.Name == "" || len(rp.Panes) == 0 {
			continue
		}
		layout := tiling.Columns
		if rp.Layout != nil {
			if l, ok := tiling.ParseLayout(strings.ToLower(*rp.Layout)); ok {
				layout = l
			}
		}
		c.upsertPreset(Preset{Name: rp.Name, Layout: layout, Panes: rp.Panes})
	}
}

// upsertAgent replaces a built-in of the same name rather than shadowing it,
// so redefining `claude` in a config changes it instead of adding a duplicate.
func (c *Config) upsertAgent(a Agent) {
	for i := range c.Agents {
		if strings.EqualFold(c.Agents[i].Name, a.Name) {
			c.Agents[i] = a
			return
		}
	}
	c.Agents = append(c.Agents, a)
}

func (c *Config) upsertPreset(p Preset) {
	for i := range c.Presets {
		if strings.EqualFold(c.Presets[i].Name, p.Name) {
			c.Presets[i] = p
			return
		}
	}
	c.Presets = append(c.Presets, p)
}

func builtinAgents() []Agent {
	mk := func(name, icon, key string, argv ...string) Agent {
		return Agent{Name: name, Argv: argv, Icon: icon, Key: key}
	}
	return []Agent{
		mk("claude", "✳", "c", "claude"),
		mk("codex", "◇", "o", "codex"),
		mk("opencode", "◆", "u", "opencode"),
		mk("gemini", "✦", "g", "gemini"),
		mk("aider", "◈", "a", "aider"),
		// An empty command means "use the configured shell".
		mk("shell", "❯", "s"),
	}
}

// WriteDefault writes the starter config, refusing to clobber an existing one.
func WriteDefault() (string, error) {
	path := Path()
	if path == "" {
		return "", fmt.Errorf("could not determine a config directory")
	}
	if _, err := os.Stat(path); err == nil {
		return "", fmt.Errorf("%s already exists", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("creating config directory: %w", err)
	}
	if err := os.WriteFile(path, []byte(DefaultTOML), 0o644); err != nil {
		return "", fmt.Errorf("writing config: %w", err)
	}
	return path, nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

var (
	defaultShellOnce   sync.Once
	cachedDefaultShell []string
)

// DefaultShell picks an interactive shell for the current platform.
func DefaultShell() []string {
	defaultShellOnce.Do(func() {
		cachedDefaultShell = resolveDefaultShell()
	})
	res := make([]string, len(cachedDefaultShell))
	copy(res, cachedDefaultShell)
	return res
}

func resolveDefaultShell() []string {
	if isWindows() {
		for _, candidate := range []string{"pwsh.exe", "powershell.exe"} {
			if _, ok := Which(candidate); ok {
				return []string{candidate, "-NoLogo"}
			}
		}
		if c := os.Getenv("COMSPEC"); c != "" {
			return []string{c}
		}
		return []string{"cmd.exe"}
	}
	if s := os.Getenv("SHELL"); s != "" {
		return []string{s}
	}
	return []string{"/bin/sh"}
}


func isWindows() bool { return os.PathSeparator == '\\' }

// whichTTL bounds how long a PATH lookup is trusted. See Which.
const whichTTL = 30 * time.Second

type whichEntry struct {
	path  string
	found bool
	at    time.Time
}

var (
	whichCacheMu   sync.Mutex
	whichCache     = map[string]whichEntry{}
	whichCachePath string
	whichCacheExt  string
)

// Which resolves a binary on PATH, honouring PATHEXT on Windows.
//
// Results are cached for whichTTL: a Windows PATH walk fans out over dozens
// of directories times PATHEXT, and feather asks about the same handful of
// agent binaries repeatedly (OpenPreset resolves then validates each pane,
// the palette re-checks on every open, `feather ls` checks them all). The
// cache is keyed on PATH/PATHEXT, so a changed environment invalidates it,
// and entries expire so a newly installed agent appears within half a minute.
// Binaries containing a path separator bypass the cache: those resolve against
// the filesystem (and cwd) rather than PATH.
func Which(bin string) (string, bool) {
	if bin == "" {
		return "", false
	}
	if strings.ContainsAny(bin, `/\`) {
		p, err := exec.LookPath(bin)
		if err != nil {
			return "", false
		}
		return p, true
	}
	pathEnv, extEnv := os.Getenv("PATH"), os.Getenv("PATHEXT")
	whichCacheMu.Lock()
	if whichCachePath == pathEnv && whichCacheExt == extEnv {
		if e, ok := whichCache[bin]; ok && time.Since(e.at) < whichTTL {
			whichCacheMu.Unlock()
			return e.path, e.found
		}
	} else {
		whichCache = map[string]whichEntry{}
		whichCachePath, whichCacheExt = pathEnv, extEnv
	}
	whichCacheMu.Unlock()

	p, err := exec.LookPath(bin)
	found := err == nil
	if !found {
		p = ""
	}
	whichCacheMu.Lock()
	whichCache[bin] = whichEntry{path: p, found: found, at: time.Now()}
	whichCacheMu.Unlock()
	if !found {
		return "", false
	}
	return p, true
}

func ExpandTilde(s string) string {
	if s == "~" || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(s[1:], string(os.PathSeparator)))
		}
	}
	return s
}

// SplitArgs splits a command line on whitespace, honouring single and double
// quotes so `sh -c "echo hi there"` stays three arguments.
func SplitArgs(s string) []string {
	var (
		out    []string
		cur    strings.Builder
		quote  rune
		quoted bool
	)
	for _, c := range s {
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(c)
		case c == '\'' || c == '"':
			quote, quoted = c, true
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if quoted || cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
				quoted = false
			}
		default:
			cur.WriteRune(c)
		}
	}
	if quoted || cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// ParseColor accepts `#rrggbb`, `#rgb`, bare `rrggbb`, a 0-255 palette index,
// or a handful of names. The short form requires the `#`, because otherwise
// `196` would be both a valid shorthand hex and a valid palette index.
func ParseColor(s string) (color.RGBA, bool) {
	s = strings.TrimSpace(s)
	if hex, ok := strings.CutPrefix(s, "#"); ok {
		return parseHex(hex)
	}
	if i, err := strconv.Atoi(s); err == nil {
		if i < 0 || i > 255 {
			return color.RGBA{}, false
		}
		return ANSI(i), true
	}
	if len(s) == 6 {
		if c, ok := parseHex(s); ok {
			return c, true
		}
	}
	c, ok := namedColors[strings.ToLower(s)]
	return c, ok
}

func parseHex(hex string) (color.RGBA, bool) {
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return color.RGBA{}, false
	}
	switch len(hex) {
	case 6:
		return rgb(uint8(v>>16), uint8(v>>8), uint8(v)), true
	case 3:
		// Each digit is doubled, so #f0a is #ff00aa.
		r, g, b := uint8(v>>8)&0xf, uint8(v>>4)&0xf, uint8(v)&0xf
		return rgb(r*17, g*17, b*17), true
	}
	return color.RGBA{}, false
}

var namedColors = map[string]color.RGBA{
	"black":   rgb(0x00, 0x00, 0x00),
	"red":     rgb(0xcd, 0x31, 0x31),
	"green":   rgb(0x0d, 0xbc, 0x79),
	"yellow":  rgb(0xe5, 0xe5, 0x10),
	"blue":    rgb(0x24, 0x72, 0xc8),
	"magenta": rgb(0xbc, 0x3f, 0xbc),
	"cyan":    rgb(0x11, 0xa8, 0xcd),
	"white":   rgb(0xe5, 0xe5, 0xe5),
	"gray":    rgb(0x66, 0x66, 0x66),
	"grey":    rgb(0x66, 0x66, 0x66),
}

var ansiPalette = func() [256]color.RGBA {
	var pal [256]color.RGBA
	for i := range pal {
		pal[i] = computeXterm256(i)
	}
	return pal
}()

// ANSI resolves an ANSI palette index to a concrete colour: the sixteen system
// colours, a 6x6x6 cube, then a 24-step grey ramp. Window mode needs these to
// tell its terminals what "red" means.
func ANSI(i int) color.RGBA { return ansiPalette[clamp(i, 0, 255)] }

func computeXterm256(i int) color.RGBA {
	switch {
	case i < 16:
		base := [16]color.RGBA{
			rgb(0x00, 0x00, 0x00), rgb(0xcd, 0x31, 0x31), rgb(0x0d, 0xbc, 0x79), rgb(0xe5, 0xe5, 0x10),
			rgb(0x24, 0x72, 0xc8), rgb(0xbc, 0x3f, 0xbc), rgb(0x11, 0xa8, 0xcd), rgb(0xe5, 0xe5, 0xe5),
			rgb(0x66, 0x66, 0x66), rgb(0xf1, 0x4c, 0x4c), rgb(0x23, 0xd1, 0x8b), rgb(0xf5, 0xf5, 0x43),
			rgb(0x3b, 0x8e, 0xea), rgb(0xd6, 0x70, 0xd6), rgb(0x29, 0xb8, 0xdb), rgb(0xff, 0xff, 0xff),
		}
		return base[i]
	case i < 232:
		levels := [6]uint8{0, 95, 135, 175, 215, 255}
		i -= 16
		return rgb(levels[i/36], levels[(i/6)%6], levels[i%6])
	default:
		v := uint8(8 + (i-232)*10)
		return rgb(v, v, v)
	}
}

// Hex renders a colour the way CSS wants it, for the window frontend.
func Hex(c color.Color) string {
	const digits = "0123456789abcdef"
	r, g, b, _ := c.RGBA()
	var buf [7]byte
	buf[0] = '#'
	buf[1], buf[2] = digits[r>>12&0xf], digits[r>>8&0xf]
	buf[3], buf[4] = digits[g>>12&0xf], digits[g>>8&0xf]
	buf[5], buf[6] = digits[b>>12&0xf], digits[b>>8&0xf]
	return string(buf[:])
}


func rgb(r, g, b uint8) color.RGBA { return color.RGBA{R: r, G: g, B: b, A: 0xff} }

func setString(dst *string, src *string) {
	if src != nil {
		*dst = *src
	}
}

func setColor(dst *color.RGBA, src *string) {
	if src == nil {
		return
	}
	if c, ok := ParseColor(*src); ok {
		*dst = c
	}
}

func clamp(v, lo, hi int) int          { return min(max(v, lo), hi) }
func clampF(v, lo, hi float64) float64 { return min(max(v, lo), hi) }
