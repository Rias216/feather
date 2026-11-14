package core

import (
	"crypto/rand"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"

	"github.com/Rias216/feather/internal/apphost"
	"github.com/Rias216/feather/internal/browse"
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/proc"
	"github.com/Rias216/feather/internal/repo"
	"github.com/Rias216/feather/internal/tiling"
)

// toastLife is how long a message sits in the status bar before fading away.
const toastLife = 5 * time.Second

// wheelLines is how far one notch of the wheel scrolls, matching what
// terminals conventionally do.
const wheelLines = 3

// Mode is what the next keypress means.
type Mode int

const (
	// ModeNormal sends keys to the focused pane.
	ModeNormal Mode = iota
	// ModeLeader means the leader was pressed and the next key is a command.
	ModeLeader
	// ModeScroll reads scrollback; keys move the view instead of reaching the child.
	ModeScroll
	// ModePalette is the fuzzy launcher over agents, presets and commands.
	ModePalette
	// ModePrompt is one line of text on its way to every marked pane at once.
	ModePrompt
	// ModeHelp is the keymap overlay.
	ModeHelp
	// ModeWelcome is the first-run introduction: what feather is for, which
	// agents it can see, and the three keys worth knowing.
	ModeWelcome
	// ModeConfirm asks before replacing a running workspace.
	ModeConfirm
	// ModeRename edits the active session's name without sending text to a pane.
	ModeRename
)

// IsOverlay reports whether the mode draws a panel over the tiles, which is
// also when the mouse belongs to feather rather than to any pane.
func (m Mode) IsOverlay() bool {
	return m == ModePalette || m == ModeHelp || m == ModeWelcome || m == ModeConfirm || m == ModeRename
}

type Level int

const (
	Info Level = iota
	Warn
	Error
)

type Toast struct {
	Text  string
	Level Level
	At    time.Time
}

// Position is a cell inside a pane, counted from its top left.
type Position struct{ Row, Col int }

func (p Position) before(o Position) bool {
	return p.Row < o.Row || (p.Row == o.Row && p.Col < o.Col)
}

// Selection is a run of text a pointer has swept out. Only window mode sets
// one: inside a terminal the host's own selection still works with shift held,
// and second-guessing it would be worse.
type Selection struct {
	Pane         tiling.ID
	Anchor, Head Position
}

// Bounds returns the pair in reading order, whichever way the pointer went.
func (s Selection) Bounds() (from, to Position) {
	if s.Head.before(s.Anchor) {
		return s.Head, s.Anchor
	}
	return s.Anchor, s.Head
}

// Contains reports whether a cell falls inside the selection. Both ends are
// inclusive, so the cell under the pointer is part of it.
func (s Selection) Contains(row, col int) bool {
	from, to := s.Bounds()
	at := Position{Row: row, Col: col}
	return !at.before(from) && !to.before(at)
}

func (s Selection) IsEmpty() bool { return s.Anchor == s.Head }

// drag is an in-progress border drag, which resizes the tile it was grabbed
// from.
type drag struct {
	pane tiling.ID
	dir  tiling.Dir
}

// View geometry.
type ViewLayout struct {
	PanelGap                 int
	RailCols                 int
	Left, Top, Right, Bottom int
	StatusRows               int
	AlwaysRail               bool
}

// Session is one tiled workspace: a layout, the panes in it, and everything
// that has happened to them. A window holds several — see Sessions — and only
// one of them is on screen at a time.
type Session struct {
	// ID survives renaming and rail reordering, but is never reused by a new session.
	ID string
	// Name is what the rail calls this session.
	Name string
	// sessions is the list this one belongs to, so a key that switches or
	// opens a session can be routed through the same keymap as everything
	// else. It is nil for a session standing on its own.
	sessions *Sessions

	Browser          *browse.Manager
	BrowserOwner     string
	BrowserWidth     int
	App              *apphost.Manager
	AppOwner         string
	AppWidth         int
	GitWidth         int
	appChanged       atomic.Bool
	appOpened        atomic.Pointer[string]
	generation       uint64
	DirectoryMode    string
	DirectoryTarget  tiling.ID
	DirectoryConfirm bool
	DirectoryValue   string
	Confirmation     *Confirmation
	Cfg              *config.Config
	Panes            []*Pane
	Root             *tiling.Node
	Focus            tiling.ID
	// Geom is the last computed tile rectangles, in tree order.
	Geom []tiling.Tile
	Zoom bool
	Mode Mode
	// LayoutHint is set when the tree came from a named layout and has not been
	// edited since, so the status bar can name it.
	LayoutHint *tiling.Layout
	Toast      *Toast
	Area       image.Rectangle
	ViewLayout *ViewLayout
	Dirty      bool
	Quit       bool

	// Rail is the strip down the left listing every session in the window.
	Rail bool

	// Sidebar is the panel down the right: what is running, what each pane
	// spawned, and what has happened since the session opened.
	Sidebar bool
	SideTab SideTab
	Events  []Event

	Picker    *Picker
	Editor    *Editor
	History   []string
	Selection *Selection
	// SelectWithMouse turns on drag-to-select. Window mode sets it; inside a
	// terminal the host already does this better with shift held.
	SelectWithMouse bool
	// OnOutput, when set, receives a copy of every pane's raw output. Window
	// mode uses it to feed its own terminals. Set it before opening any pane,
	// or the first thing a child prints is missed.
	OnOutput OutputSink

	// OnPaneClosed, when set, is told which pane went away, so a frontend
	// holding anything on its behalf — a cookie jar, a live view — can let go
	// of it at the moment it stops being anybody's.
	OnPaneClosed func(tiling.ID)

	notifier       *Notifier
	accentN        int
	drag           *drag
	started        time.Time
	cwd            string
	workspace      Workspace
	workspaceAt    time.Time
	executables    map[string]*executableAvailability
	executablePath string
	executableExt  string
	executableDir  string
	activity       map[tiling.ID]*pulse
	children       map[tiling.ID][]proc.Child
	// states is what each pane looks like it is doing and since when. The
	// second half is the part worth having: "waiting" is a shrug, and "waiting
	// four minutes" is a thing to go and do something about.
	states map[tiling.ID]*workState
	// lines is each pane's last line of output, sampled on the tick rather than
	// read per frame. Reading the screen takes the emulator's lock, and the
	// panel redraws a great deal more often than a pane says anything new.
	lines map[tiling.ID]string
	// procs is the last process table read, and scanning guards against
	// starting a second read while one is still going. Both are written from a
	// goroutine of their own; see rescan.
	procs    atomic.Pointer[proc.Table]
	scanning atomic.Bool
	// tree is the last reading of the working tree, refreshed on its own
	// goroutine the same way, because git is a process and the panel is drawn
	// sixty times a second.
	tree     atomic.Pointer[repo.Status]
	treeScan atomic.Bool
	treeAt   time.Time
	// The shared snapshot last copied into this session's own mutable file list.
	treeShared *repo.Status
}

func NewSession(cfg *config.Config, n *Notifier) *Session {
	cwd, _ := os.Getwd()
	s := &Session{
		ID:       rand.Text(),
		Browser:  browse.NewManager(),
		App:      apphost.NewManager(),
		cwd:      cwd,
		Cfg:      cfg,
		notifier: n,
		Dirty:    true,
		Sidebar:  cfg.Sidebar.Open,
		started:  time.Now(),
		activity: map[tiling.ID]*pulse{},
		children: map[tiling.ID][]proc.Child{},
		states:   map[tiling.ID]*workState{},
		lines:    map[tiling.ID]string{},
	}
	s.App.OnChange = func(ownerID, action string) {
		// App workers never touch session state or re-enter the app registry.
		if action == "launch" || action == "attach" {
			s.appOpened.Store(&ownerID)
		}
		s.appChanged.Store(true)
		if s.notifier != nil {
			s.notifier.Wakeup()
		}
	}

	return s
}

// ---------------------------------------------------------------------------
// Lookups
// ---------------------------------------------------------------------------

func (s *Session) Pane(id tiling.ID) *Pane {
	for _, p := range s.Panes {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (s *Session) Focused() *Pane { return s.Pane(s.Focus) }

// Order lists pane ids in tree order, which is also how they are numbered.
func (s *Session) Order() []tiling.ID { return s.Root.Panes() }

// Number is the 1-based position of a pane in the layout, or 0 if it is gone.
func (s *Session) Number(id tiling.ID) int {
	for i, p := range s.Order() {
		if p == id {
			return i + 1
		}
	}
	return 0
}

func (s *Session) Marked() []tiling.ID {
	out := make([]tiling.ID, 0, len(s.Panes))
	for _, id := range s.Order() {
		if p := s.Pane(id); p != nil && p.Marked {
			out = append(out, id)
		}
	}
	return out
}

func (s *Session) MarkedCount() int {
	n := 0
	for _, p := range s.Panes {
		if p.Marked {
			n++
		}
	}
	return n
}

// Targets is who a prompt goes to: every marked pane, or just the focused one.
func (s *Session) Targets() []tiling.ID {
	if marked := s.Marked(); len(marked) > 0 {
		return marked
	}
	if s.Focus != 0 {
		return []tiling.ID{s.Focus}
	}
	return nil
}

func (s *Session) Say(level Level, format string, args ...any) {
	s.Toast = &Toast{Text: fmt.Sprintf(format, args...), Level: level, At: time.Now()}
	// Everything worth a toast is worth a line in the log: a message that has
	// already faded is exactly the one you go looking for.
	s.Log(level, 0, format, args...)
	s.Dirty = true
}

// ---------------------------------------------------------------------------
// Geometry
// ---------------------------------------------------------------------------

// TilesArea is the region the tiles live in: everything above the status bar
// and left of the sidebar.
func (s *Session) TilesArea() image.Rectangle {
	a := s.contentArea()
	rail, sidebar := s.RailWidth(), s.SidebarWidth()
	if s.ViewLayout == nil {
		a.Min.X += rail
		a.Max.X -= sidebar
		return a
	}
	gap := s.panelGap()
	if rail > 0 {
		a.Min.X = min(a.Max.X, a.Min.X+rail+gap)
	}
	if sidebar > 0 {
		a.Max.X = max(a.Min.X, a.Max.X-sidebar-gap)
	}
	return a
}

func (s *Session) panelGap() int {
	if s.ViewLayout != nil {
		return max(s.ViewLayout.PanelGap, 0)
	}
	return 0
}

func (s *Session) contentArea() image.Rectangle {
	a := s.Area
	statusRows := 1
	if s.ViewLayout != nil {
		statusRows = max(s.ViewLayout.StatusRows, 0)
	}
	a.Max.Y = max(a.Min.Y, a.Max.Y-statusRows)
	return a
}

// railWidth is what the session rail asks for. Wide enough for a name and the
// number of tiles beside it, and no wider: it is a list of a handful of things.
const railWidth = 17

// RailWidth is how many columns the rail down the left takes, or zero when it
// is shut or there is nowhere to put it. Like the sidebar it gives way before
// the tiles do — and unlike the sidebar it also gives way when there is only
// one session, because a list of one is not worth a column of the screen.
func (s *Session) RailWidth() int {
	if !s.Rail || s.sessions == nil {
		return 0
	}
	if len(s.sessions.All()) < 2 && (s.ViewLayout == nil || !s.ViewLayout.AlwaysRail) {
		return 0
	}
	cols := railWidth
	if s.ViewLayout != nil && s.ViewLayout.RailCols > 0 {
		cols = s.ViewLayout.RailCols
	}
	sidebar, gaps := s.SidebarWidth(), s.panelGap()
	if sidebar > 0 {
		gaps += s.panelGap()
	}
	minimum := minTiles
	if s.ViewLayout != nil && s.SideTab == SideTiles {
		minimum = 28
	}
	if s.Area.Dx()-sidebar-cols-gaps < minimum {
		return 0
	}
	return cols
}

// RailRect is where the rail goes, in session cells.
func (s *Session) RailRect() image.Rectangle {
	w := s.RailWidth()
	if w == 0 {
		return image.Rectangle{}
	}
	a := s.contentArea()
	return tiling.Rect(a.Min.X, a.Min.Y, w, a.Dy())
}

// SidebarWidth is how many columns the sidebar takes, or zero when it is shut.
// It gives way before the tiles do: a window too narrow for both keeps the
// tiles, because that is what the session is.
func (s *Session) SidebarWidth() int {
	if !s.Sidebar {
		return 0
	}
	want := clamp(s.Cfg.Sidebar.Width, 20, 160)
	if s.ViewLayout != nil && s.SideTab == SideTiles {
		// Git needs room for a list and its diff or discussion. Keep a terminal
		// beside it, and let the resize handle remember the reader's preference.
		want = s.GitWidth
		if want <= 0 {
			want = max(76, s.Area.Dx()*55/100)
		}
		return max(0, min(max(28, want), s.Area.Dx()-28))
	}
	if s.SideTab == SideBrowser || s.SideTab == SideApp {
		room := s.Area.Dx() - 24
		if room < 16 {
			return 0
		}
		if s.SideTab == SideApp {
			want = s.AppWidth
			if want <= 0 {
				want = s.Area.Dx() * 40 / 100
			}
		} else {
			want = s.BrowserWidth
			if want <= 0 {
				want = s.Area.Dx() * 35 / 100
			}
		}
		return min(max(16, want), room)
	}
	room := s.Area.Dx() - minTiles
	if s.ViewLayout != nil {
		room = max(room, min(s.Area.Dx()/2, s.Area.Dx()-32-s.panelGap()))
	}
	if room < 16 {
		return 0
	}
	return min(want, room)
}

// minTiles is how much room the tiles keep for themselves whatever else wants
// space: two comfortable columns. Below this the sidebar simply does not
// appear, which is what keeps a config that asks for one from ruining an
// eighty-column terminal.
const minTiles = 84

// SidebarRect is where the sidebar goes, in session cells. It is empty when
// the sidebar is shut or there was no room for it.
func (s *Session) SidebarRect() image.Rectangle {
	w := s.SidebarWidth()
	if w == 0 {
		return image.Rectangle{}
	}
	a := s.contentArea()
	return tiling.Rect(a.Max.X-w, a.Min.Y, w, a.Dy())
}

// ToggleSidebar opens or shuts the panel, re-tiling around it.
func (s *Session) ToggleSidebar() {
	s.Sidebar = !s.Sidebar
	s.Relayout()
}

// Inner is where the content of a tile goes, once its border is accounted for.
func (s *Session) Inner(r image.Rectangle) image.Rectangle {
	if view := s.ViewLayout; view != nil {
		left := min(max(view.Left, 0), max(r.Dx()-1, 0))
		top := min(max(view.Top, 0), max(r.Dy()-1, 0))
		right := min(max(view.Right, 0), max(r.Dx()-left-1, 0))
		bottom := min(max(view.Bottom, 0), max(r.Dy()-top-1, 0))
		return tiling.Rect(r.Min.X+left, r.Min.Y+top, max(r.Dx()-left-right, 0), max(r.Dy()-top-bottom, 0))
	}
	if s.Cfg.Border == config.BorderNone {
		return r
	}
	return tiling.Rect(r.Min.X+1, r.Min.Y+1, max(r.Dx()-2, 0), max(r.Dy()-2, 0))
}

// computeGeom lays out the tree without touching any pane. Drag-resizing needs
// to try several weights per mouse move, and only the last one should reach a
// pty.
func (s *Session) computeGeom() []tiling.Tile {
	area := s.TilesArea()
	switch {
	case s.Root == nil:
		return nil
	case s.Zoom:
		return []tiling.Tile{{Pane: s.Focus, Rect: area}}
	default:
		return s.Root.Geometry(area, s.Cfg.Gap)
	}
}

// Relayout re-tiles and tells every visible pane its new size. Panes hidden
// behind a zoom keep their old size until the zoom is released.
func (s *Session) Relayout() {
	// Cells move under a selection when the tiling changes, so it goes.
	s.Selection = nil
	s.Geom = s.computeGeom()
	for _, t := range s.Geom {
		if p := s.Pane(t.Pane); p != nil {
			inner := s.Inner(t.Rect)
			p.Resize(inner.Dx(), inner.Dy())
		}
	}
	s.Dirty = true
}

// RelayoutSoft re-tiles and updates pane sizes in-memory immediately while
// debouncing the operating system pty resize. During continuous drag or
// window resize interactions, this keeps layout tracking real-time and fluid
// without flooding ConPTY with full-screen redraws on every frame.
func (s *Session) RelayoutSoft() {
	s.Selection = nil
	s.Geom = s.computeGeom()
	for _, t := range s.Geom {
		if p := s.Pane(t.Pane); p != nil {
			inner := s.Inner(t.Rect)
			p.ResizeSoft(inner.Dx(), inner.Dy())
		}
	}
	s.Dirty = true
}

func (s *Session) RectOf(id tiling.ID) (image.Rectangle, bool) {
	for _, t := range s.Geom {
		if t.Pane == id {
			return t.Rect, true
		}
	}
	return image.Rectangle{}, false
}

// autoAxis splits whichever way leaves two tiles closest to square. Cells are
// about twice as tall as they are wide, hence the factor.
func (s *Session) autoAxis(target tiling.ID) tiling.Axis {
	r, ok := s.RectOf(target)
	if ok && r.Dx() >= r.Dy()*2 {
		return tiling.Horizontal
	}
	if ok {
		return tiling.Vertical
	}
	return tiling.Horizontal
}

// ---------------------------------------------------------------------------
// Opening and closing panes
// ---------------------------------------------------------------------------

// SpecFor turns an agent name into something runnable, resolving the empty
// command to the configured shell and failing early if the binary is missing.
func (s *Session) SpecFor(name string) (Spec, error) {
	if name == BrowserAgent {
		return s.BrowserSpec(""), nil
	}
	agent, ok := s.Cfg.Agent(name)
	if !ok {
		return Spec{}, fmt.Errorf("no agent named %q", name)
	}
	argv := agent.Command(s.Cfg.Shell)
	if len(argv) == 0 {
		return Spec{}, fmt.Errorf("agent %q has no command", name)
	}
	if _, found := config.Which(argv[0]); !found {
		return Spec{}, fmt.Errorf("%q is not on PATH — install it, or point an [[agent]] at it in your config", argv[0])
	}
	return Spec{
		Label: agent.Name,
		Icon:  agent.Icon,
		Argv:  argv,
		Dir:   agent.Dir,
		Env:   agent.Env,
	}, nil
}

// SpecForArgv builds a spec for a bare command line, used by `feather -- cmd`.
func (s *Session) SpecForArgv(argv []string) (Spec, error) {
	if len(argv) == 0 {
		return Spec{}, fmt.Errorf("empty command")
	}
	if _, found := config.Which(argv[0]); !found {
		return Spec{}, fmt.Errorf("%q is not on PATH", argv[0])
	}
	label := strings.TrimSuffix(filepath.Base(argv[0]), filepath.Ext(argv[0]))
	return Spec{Label: label, Argv: argv}, nil
}

func (s *Session) nextAccent(preferred color.Color) color.RGBA {
	if preferred != nil {
		if c, ok := preferred.(color.RGBA); ok {
			return c
		}
	}
	c := s.Cfg.Theme.AccentN(s.accentN)
	s.accentN++
	return c
}

// Open starts a program in a new tile next to the focused one. A nil axis picks
// whichever split keeps the tiles closest to square.
func (s *Session) Open(spec Spec, accent color.Color, axis *tiling.Axis) (tiling.ID, error) {
	return s.open(spec, accent, s.Focus, axis, nil)
}

// OpenAt starts a program on a named side of a named tile. This is what a
// dropped launcher does: the pointer already said where the tile goes, and
// "beside" is not precise enough to honour it.
func (s *Session) OpenAt(spec Spec, accent color.Color, target tiling.ID, dir tiling.Dir) (tiling.ID, error) {
	if s.Pane(target) == nil {
		target = s.Focus
	}
	return s.open(spec, accent, target, nil, &dir)
}

func (s *Session) open(spec Spec, accent color.Color, target tiling.ID, axis *tiling.Axis, dir *tiling.Dir) (tiling.ID, error) {
	if spec.Kind == KindBrowser {
		return s.OpenBrowser(spec.URL, axis)
	}
	var err error
	spec, err = s.validateSpec(spec)
	if err != nil {
		return 0, err
	}
	id := nextPaneID()
	previous := s.Root
	s.Root = s.Root.Clone()

	// Place the tile first so it can be measured, and only then spawn: a pty
	// started at the wrong size makes full-screen programs redraw twice.
	switch {
	case s.Root == nil:
		s.Root = tiling.Leaf(id)
	case dir != nil:
		if !s.Root.Insert(target, id, *dir) {
			s.Root = wrap(s.Root, id, dir.Axis(), dir.Forward())
		}
		s.Root = s.Root.Flatten()
	default:
		a := s.autoAxis(target)
		if axis != nil {
			a = *axis
		}
		if !s.Root.Split(target, id, a) {
			s.Root = wrap(s.Root, id, a, true)
		}
		s.Root = s.Root.Flatten()
	}

	s.Geom = s.computeGeom()
	rect, ok := s.RectOf(id)
	if !ok {
		rect = s.TilesArea()
	}
	inner := s.Inner(rect)

	pane, err := s.spawn(SpawnOptions{
		ID: id, Spec: spec, Accent: s.nextAccent(accent),
		Cols: inner.Dx(), Rows: inner.Dy(),
		Scrollback: s.Cfg.Scrollback, Notifier: s.notifier, Tee: s.OnOutput,
	})
	if err != nil {
		s.Root = previous
		s.Geom = s.computeGeom()
		return 0, err
	}

	s.Panes = append(s.Panes, pane)
	s.Focus = id
	s.Zoom = false
	if previous != nil {
		s.LayoutHint = nil
	}
	// The name, because that is what the log will be read against later; the
	// spec is what it was asked for, the pane is what came back.
	s.Log(Info, id, "opened %s · %s", pane.Spec.Name, spec.Label)
	s.Relayout()
	return id, nil
}

// wrap puts a whole tree beside one new leaf, for the case where the target
// tile could not be found and there is nowhere else sensible to put it.
func wrap(root *tiling.Node, id tiling.ID, axis tiling.Axis, after bool) *tiling.Node {
	children := []*tiling.Node{root, tiling.Leaf(id)}
	if !after {
		children = []*tiling.Node{tiling.Leaf(id), root}
	}
	return &tiling.Node{Axis: axis, Children: children, Weights: []float64{0.5, 0.5}}
}

// MoveTile picks a tile up and puts it down on one side of another, which is
// the whole of drag-to-rearrange.
func (s *Session) MoveTile(src, target tiling.ID, dir tiling.Dir) bool {
	if src == target || s.Pane(src) == nil || s.Pane(target) == nil {
		return false
	}
	moved := s.Root.Move(src, target, dir)
	if moved == s.Root {
		return false
	}
	s.Root = moved
	s.Zoom = false
	s.LayoutHint = nil
	s.SetFocus(src)
	s.Relayout()
	return true
}

// AgentAccent is the colour a named agent's tiles take, or nil to let the
// session pick the next one in the rotation.
func (s *Session) AgentAccent(name string) color.Color {
	if name == BrowserAgent {
		return s.browserAccent()
	}
	if a, ok := s.Cfg.Agent(name); ok && a.Accent != nil {
		return a.Accent
	}
	return nil
}

func (s *Session) OpenAgent(name string, axis *tiling.Axis) (tiling.ID, error) {
	spec, err := s.SpecFor(name)
	if err != nil {
		return 0, err
	}
	return s.Open(spec, s.AgentAccent(name), axis)
}

// SplitFocused repeats the actual runnable command, including an explicit
// restart directory, rather than resolving its display label as a config name.
func (s *Session) SplitFocused(axis *tiling.Axis) (tiling.ID, error) {
	p := s.Focused()
	if p == nil {
		return s.OpenAgent("shell", axis)
	}
	spec := p.Spec
	if spec.Kind == KindBrowser {
		return s.OpenBrowser(spec.URL, axis)
	}
	spec.Name = ""
	spec.Dir = p.WorkDir()
	spec.Argv = append([]string(nil), spec.Argv...)
	if spec.Env != nil {
		spec.Env = make(map[string]string, len(p.Spec.Env))
		for key, value := range p.Spec.Env {
			spec.Env[key] = value
		}
	}
	return s.Open(spec, p.Accent, axis)
}

// OpenPreset replaces the whole layout with a named one.
func (s *Session) OpenPreset(name string) error {
	preset, ok := s.Cfg.Preset(name)
	if !ok {
		return fmt.Errorf("no preset named %q", name)
	}
	if len(preset.Panes) == 0 {
		return fmt.Errorf("preset %q has no panes", name)
	}

	// Resolve every pane before disturbing what is on screen. A preset naming
	// one binary you have not installed should cost you that pane, not the
	// layout you are already looking at — but if none of them resolve there is
	// nothing to switch to, so nothing is torn down.
	type plan struct {
		spec   Spec
		accent color.Color
	}
	var (
		plans   = make([]plan, 0, len(preset.Panes))
		missing []string
		first   error
	)
	browserRequested := false
	for _, paneName := range preset.Panes {
		if paneName == BrowserAgent {
			browserRequested = true
			continue
		}
		spec, err := s.SpecFor(paneName)
		if err == nil {
			spec, err = s.validateSpec(spec)
		}
		if err != nil {
			missing = append(missing, paneName)
			if first == nil {
				first = err
			}
			continue
		}
		plans = append(plans, plan{spec: spec, accent: s.AgentAccent(paneName)})
	}
	if len(plans) == 0 {
		if first == nil {
			_, e := s.OpenBrowser("", nil)
			return e
		}
		return first
	}

	s.CloseAll()
	ids := make([]tiling.ID, 0, len(plans))
	for _, pl := range plans {
		id := nextPaneID()
		// Size properly once the whole tree exists; the Relayout below corrects
		// every pane at once.
		pane, err := s.spawn(SpawnOptions{
			ID: id, Spec: pl.spec, Accent: s.nextAccent(pl.accent),
			Cols: 80, Rows: 24,
			Scrollback: s.Cfg.Scrollback, Notifier: s.notifier, Tee: s.OnOutput,
		})
		if err != nil {
			s.Root = tiling.FromPreset(ids, preset.Layout)
			if len(ids) > 0 {
				s.Focus = ids[0]
			}
			s.Relayout()
			return err
		}
		s.Panes = append(s.Panes, pane)
		ids = append(ids, id)
	}

	s.Root = tiling.FromPreset(ids, preset.Layout)
	layout := preset.Layout
	s.LayoutHint = &layout
	s.Focus = ids[0]
	if browserRequested {
		s.OpenBrowser("", nil)
	}
	s.Zoom = false
	s.Relayout()
	if len(missing) > 0 {
		s.Say(Warn, "skipped %s — not on PATH", strings.Join(missing, ", "))
	}
	return nil
}

func (s *Session) CloseAll() {
	for _, p := range s.Panes {
		s.Browser.Revoke(p.Owner())
		s.App.Revoke(p.Owner())
		p.Close()
		if s.OnPaneClosed != nil {
			s.OnPaneClosed(p.ID)
		}
	}
	if s.SideTab == SideApp && len(s.App.Instances()) == 0 {
		s.SideTab = SideTiles
		if !s.Cfg.Sidebar.Open {
			s.Sidebar = false
		}
	}
	s.Panes = nil
	s.Root = nil
	s.Geom = nil
	s.Focus = 0
	// Drop per-pane caches now rather than waiting for the next sample tick.
	// A shutdown session never ticks again, and its scrollback is already gone
	// with the panes above.
	for id := range s.activity {
		delete(s.activity, id)
	}
	for id := range s.children {
		delete(s.children, id)
	}
	for id := range s.states {
		delete(s.states, id)
	}
	for id := range s.lines {
		delete(s.lines, id)
	}
}

// Close kills a pane and heals the layout around it.
func (s *Session) Close(id tiling.ID) {
	order := s.Order()
	for i, p := range s.Panes {
		if p.ID == id {
			s.Browser.Revoke(p.Owner())
			s.App.Revoke(p.Owner())
			p.Close()
			s.Panes = append(s.Panes[:i], s.Panes[i+1:]...)
			break
		}
	}
	if s.SideTab == SideApp && len(s.App.Instances()) == 0 {
		s.SideTab = SideTiles
		if !s.Cfg.Sidebar.Open {
			s.Sidebar = false
		}
	}
	s.Root = s.Root.Without(id).Flatten()
	delete(s.activity, id)
	delete(s.children, id)
	delete(s.states, id)
	delete(s.lines, id)
	if s.OnPaneClosed != nil {
		s.OnPaneClosed(id)
	}

	if s.Focus == id {
		s.Focus = successor(order, id)
		if s.Focus == 0 && s.Root != nil {
			s.Focus = s.Root.FirstLeaf()
		}
	}
	s.Zoom = false
	s.LayoutHint = nil
	if s.Root == nil {
		if s.sessions != nil {
			for index, session := range s.sessions.All() {
				if session == s {
					s.sessions.Close(index)
					return
				}
			}
		}
		s.Quit = true
	}
	s.Relayout()
}

// successor picks the pane that should take focus when id goes away: the one
// after it, or failing that the one before.
func successor(order []tiling.ID, id tiling.ID) tiling.ID {
	at := -1
	for i, p := range order {
		if p == id {
			at = i
			break
		}
	}
	if at < 0 {
		return 0
	}
	for i := at + 1; i < len(order); i++ {
		if order[i] != id {
			return order[i]
		}
	}
	for i := at - 1; i >= 0; i-- {
		if order[i] != id {
			return order[i]
		}
	}
	return 0
}

// Restart runs a finished pane's command again, in place.
func (s *Session) Restart(id tiling.ID) error { return s.restart(id, "") }
func (s *Session) restart(id tiling.ID, directory string) error {
	at := -1
	for i, p := range s.Panes {
		if p.ID == id {
			at = i
			break
		}
	}
	if at < 0 {
		return nil
	}
	old := s.Panes[at]
	cols, rows := old.Size()
	spec, accent := old.Spec, old.Accent
	if directory != "" {
		spec.Dir = directory
	}
	var err error
	spec, err = s.validateSpec(spec)
	if err != nil {
		return err
	}
	s.Browser.Revoke(old.Owner())
	s.App.Revoke(old.Owner())
	if s.SideTab == SideApp && len(s.App.Instances()) == 0 {
		s.SideTab = SideTiles
		if !s.Cfg.Sidebar.Open {
			s.Sidebar = false
		}
	}
	if s.OnPaneClosed != nil {
		s.OnPaneClosed(id)
	}
	// Release the old pty before opening another.
	old.Close()

	pane, err := s.spawn(SpawnOptions{
		ID: id, Spec: spec, Accent: accent, Cols: cols, Rows: rows,
		Scrollback: s.Cfg.Scrollback, Notifier: s.notifier, Tee: s.OnOutput,
	})
	if err != nil {
		return err
	}
	s.Panes[at] = pane
	s.Relayout()
	return nil
}

// ---------------------------------------------------------------------------
// Events
// ---------------------------------------------------------------------------

// OnWake is called when a pane produced output. It refreshes the little
// per-pane markers and asks for a redraw.
func (s *Session) applyAppChanges() {
	if !s.appChanged.Swap(false) {
		return
	}
	if owner := s.appOpened.Swap(nil); owner != nil {
		s.Sidebar = true
		s.SideTab = SideApp
		s.AppOwner = *owner
	}
	// An empty Lab still contains the launcher; closing an app should leave
	// the user's selected view available for the next launch.
	s.RelayoutSoft()
}

func (s *Session) OnWake() {
	s.applyAppChanges()
	for _, p := range s.Panes {
		if p.TakeBell() && p.ID != s.Focus {
			p.Bell = true
		}
		if p.ID != s.Focus {
			p.Activity = true
		}
	}
	s.Dirty = true
}

func (s *Session) OnExit(info ExitInfo) {
	p := s.Pane(info.Pane)
	if p == nil || p.Generation != info.Generation {
		return
	}
	s.Browser.Revoke(p.Owner())
	s.App.Revoke(p.Owner())
	if s.SideTab == SideApp && len(s.App.Instances()) == 0 {
		s.SideTab = SideTiles
		if !s.Cfg.Sidebar.Open {
			s.Sidebar = false
		}
	}
	s.Dirty = true
	s.Log(exitLevel(info.Code), info.Pane, "%s exited with %d", p.Spec.Label, info.Code)
	// Panes are kept after they exit so the last output stays readable; that is
	// usually where the reason for the exit is.
	if info.Code != 0 {
		if info.Err != "" {
			s.Say(Warn, "%s: %s", p.Spec.Label, info.Err)
		} else {
			s.Say(Warn, "%s exited with %d", p.Spec.Label, info.Code)
		}
	}
}

func (s *Session) OnTick() {
	s.applyAppChanges()
	if s.Toast != nil && time.Since(s.Toast.At) > toastLife {
		s.Toast = nil
		s.Dirty = true
	}
	s.sample()
}

func (s *Session) OnResize(area image.Rectangle) {
	if s.Area != area {
		s.Area = area
		s.RelayoutSoft()
	}
}

func (s *Session) OnPaste(text string) {
	if s.Mode == ModeConfirm {
		return
	}
	if s.DirectoryMode != "" {
		if !s.DirectoryConfirm {
			for _, r := range text {
				if !unicode.IsControl(r) {
					s.Editor.Insert(r)
				}
			}
		}
		s.Dirty = true
		return
	}
	switch s.Mode {
	case ModePrompt, ModeRename:
		if s.Editor != nil {
			for _, r := range text {
				if !unicode.IsControl(r) {
					s.Editor.Insert(r)
				}
			}
		}
	case ModePalette:
		if s.Picker != nil {
			s.Picker.Query += strings.TrimSpace(text)
			s.Picker.refilter()
		}
	default:
		if p := s.Focused(); p != nil {
			p.Paste(text)
		}
	}
	s.Dirty = true
}

// OnKey routes a keypress according to the current mode.
func (s *Session) OnKey(ev uv.KeyPressEvent) {
	if s.DirectoryMode != "" {
		s.keyDirectory(ev)
		s.Dirty = true
		return
	}
	// Typing anywhere dismisses a selection, the way a text field does.
	s.Selection = nil
	s.Dirty = true

	switch s.Mode {
	case ModeNormal:
		s.keyNormal(ev)
	case ModeLeader:
		s.keyLeader(ev)
	case ModeScroll:
		s.keyScroll(ev)
	case ModeHelp:
		s.Mode = ModeNormal
	case ModeWelcome:
		s.keyWelcome(ev)
	case ModePalette:
		s.keyPalette(ev)
	case ModePrompt:
		s.keyPrompt(ev)
	case ModeConfirm:
		s.keyConfirmation(ev)
	case ModeRename:
		s.keyRename(ev)
	}
}

func (s *Session) keyNormal(ev uv.KeyPressEvent) {
	if uv.Key(ev).MatchString(s.Cfg.Leader) {
		s.Mode = ModeLeader
		return
	}
	if p := s.Focused(); p != nil {
		p.SendKey(ev)
	}
}

func (s *Session) keyLeader(ev uv.KeyPressEvent) {
	s.Mode = ModeNormal

	// The leader twice over sends it to the pane, so a program that wants the
	// same chord is still reachable.
	if uv.Key(ev).MatchString(s.Cfg.Leader) {
		if p := s.Focused(); p != nil {
			p.SendKey(ev)
		}
		return
	}

	key := uv.Key(ev).String()
	if action, ok := leaderAction(key); ok {
		s.Act(action)
		return
	}
	if len(key) == 1 {
		if agent, ok := s.Cfg.AgentForKey(key); ok {
			s.Act(Action{Kind: ActLaunch, Agent: agent.Name})
		}
	}
}

// leaderAction maps a keystroke under the leader to what it does. Keeping it a
// plain table means the help overlay and the palette can both describe it
// without any of them drifting apart.
func leaderAction(key string) (Action, bool) {
	focus := func(d tiling.Dir) Action { return Action{Kind: ActFocus, Dir: d} }
	resize := func(d tiling.Dir) Action { return Action{Kind: ActResize, Dir: d} }

	switch key {
	case "S":
		return Action{Kind: ActSessionNew}, true
	case "f2":
		return Action{Kind: ActSessionRename}, true
	case ".", "]":
		return Action{Kind: ActSessionStep, N: 1}, true
	case ",":
		return Action{Kind: ActSessionStep, N: -1}, true
	case "d":
		return Action{Kind: ActDirectory}, true
	case "D":
		return Action{Kind: ActRestartHere}, true
	case "b":
		return Action{Kind: ActBrowser}, true
	case "w":
		return Action{Kind: ActSidebar}, true
	case "W":
		return Action{Kind: ActSideTab}, true
	case `\`, "|":
		return Action{Kind: ActSplit, Axis: Beside}, true
	case "-", "_":
		return Action{Kind: ActSplit, Axis: Below}, true
	case "h", "left":
		return focus(tiling.Left), true
	case "j", "down":
		return focus(tiling.Down), true
	case "k", "up":
		return focus(tiling.Up), true
	case "l", "right":
		return focus(tiling.Right), true
	case "H", "shift+left":
		return resize(tiling.Left), true
	case "J", "shift+down":
		return resize(tiling.Down), true
	case "K", "shift+up":
		return resize(tiling.Up), true
	case "L", "shift+right":
		return resize(tiling.Right), true
	case "tab", "n":
		return Action{Kind: ActFocusCycle, N: 1}, true
	case "shift+tab", "N":
		return Action{Kind: ActFocusCycle, N: -1}, true
	case "<":
		return Action{Kind: ActMovePane, N: -1}, true
	case ">":
		return Action{Kind: ActMovePane, N: 1}, true
	case "z":
		return Action{Kind: ActZoom}, true
	case "r":
		return Action{Kind: ActRotate}, true
	case "=":
		return Action{Kind: ActBalance}, true
	case "space":
		return Action{Kind: ActCycleLayout}, true
	case "x":
		return Action{Kind: ActClose}, true
	case "R":
		return Action{Kind: ActRestart}, true
	case "m":
		return Action{Kind: ActMark}, true
	case "M":
		return Action{Kind: ActMarkAll}, true
	case "p":
		return Action{Kind: ActPalette}, true
	case "enter":
		return Action{Kind: ActPrompt}, true
	case "[":
		return Action{Kind: ActScroll}, true
	case "?":
		return Action{Kind: ActHelp}, true
	case "q":
		return Action{Kind: ActQuit}, true
	}
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		return Action{Kind: ActFocusIndex, N: int(key[0] - '1')}, true
	}
	return Action{}, false
}

func (s *Session) keyScroll(ev uv.KeyPressEvent) {
	p := s.Focused()
	if p == nil {
		s.Mode = ModeNormal
		return
	}
	page := 10
	if r, ok := s.RectOf(s.Focus); ok {
		page = max(r.Dy()-2, 1)
	}
	switch uv.Key(ev).String() {
	case "esc", "q":
		s.Mode = ModeNormal
	case "j", "down":
		p.ScrollBy(-1)
	case "k", "up":
		p.ScrollBy(1)
	case "f", "pgdown":
		p.ScrollBy(-page)
	case "b", "pgup":
		p.ScrollBy(page)
	case "g", "home":
		p.SetScroll(p.ScrollbackLen())
	case "G", "end":
		p.SetScroll(0)
		s.Mode = ModeNormal
	}
}

// keyWelcome dismisses the introduction. Enter is the one key that does
// something, because writing a config is the only thing there is to decide.
func (s *Session) keyWelcome(ev uv.KeyPressEvent) {
	s.Mode = ModeNormal
	if uv.Key(ev).String() == "enter" {
		s.Act(Action{Kind: ActWriteConfig})
	}
}

// WelcomeAgent is one row of the first-run agent list.
type WelcomeAgent struct {
	Icon  string
	Name  string
	Key   string
	Found bool
}

// WelcomeAgents is every configured agent and whether feather can actually see
// it, which is the first question anyone has.
func (s *Session) WelcomeAgents() []WelcomeAgent {
	out := make([]WelcomeAgent, 0, len(s.Cfg.Agents))
	for _, a := range s.Cfg.Agents {
		argv := a.Command(s.Cfg.Shell)
		found := false
		if len(argv) > 0 {
			found = s.executableReady(argv[0])
		}
		out = append(out, WelcomeAgent{Icon: a.Icon, Name: a.Name, Key: a.Key, Found: found})
	}
	return out
}

// WelcomeKeys is the short list worth learning before anything else. The full
// keymap is one keypress away and does not need repeating here.
func (s *Session) WelcomeKeys() [][2]string {
	leader := s.Cfg.Leader
	return [][2]string{
		{leader + " p", "open anything — agents, layouts, commands"},
		{leader + " m", "mark a pane"},
		{leader + " enter", "prompt every marked pane at once"},
		{leader + " ?", "the whole keymap"},
	}
}

func (s *Session) keyPalette(ev uv.KeyPressEvent) {
	if s.Picker == nil {
		s.Mode = ModeNormal
		return
	}
	k := uv.Key(ev)
	switch k.String() {
	case "esc":
		s.Mode, s.Picker = ModeNormal, nil
	case "enter":
		item, ok := s.Picker.Selected()
		s.Mode, s.Picker = ModeNormal, nil
		if ok {
			s.Act(item.Action)
		}
	case "up", "shift+tab", "ctrl+p":
		s.Picker.step(-1)
	case "down", "tab", "ctrl+n":
		s.Picker.step(1)
	case "ctrl+u":
		s.Picker.Query = ""
		s.Picker.refilter()
	case "backspace":
		s.Picker.backspace()
	default:
		if text := k.Text; text != "" && !k.Mod.Contains(uv.ModCtrl) {
			s.Picker.Query += text
			s.Picker.refilter()
		}
	}
}

func (s *Session) keyPrompt(ev uv.KeyPressEvent) {
	if s.Editor == nil {
		s.Mode = ModeNormal
		return
	}
	k := uv.Key(ev)
	ed := s.Editor
	switch k.String() {
	case "esc":
		s.Mode, s.Editor = ModeNormal, nil
	case "enter", "alt+enter":
		text := ed.Text
		submit := k.String() == "enter"
		s.Mode, s.Editor = ModeNormal, nil
		if strings.TrimSpace(text) != "" {
			s.sendPrompt(text, submit)
			s.remember(text)
		}
	case "backspace":
		ed.Backspace()
	case "ctrl+w", "ctrl+backspace":
		ed.DeleteWord()
	case "ctrl+u":
		ed.DeleteToStart()
	case "ctrl+k":
		ed.DeleteToEnd()
	case "delete":
		ed.Delete()
	case "left", "ctrl+b":
		ed.Left()
	case "right", "ctrl+f":
		ed.Right()
	case "home", "ctrl+a":
		ed.Cursor = 0
	case "end", "ctrl+e":
		ed.Cursor = len(ed.Text)
	case "up":
		ed.historyBack(s.History)
	case "down":
		ed.historyForward(s.History)
	default:
		if text := k.Text; text != "" && !k.Mod.Contains(uv.ModCtrl) {
			for _, r := range text {
				ed.Insert(r)
			}
		}
	}
}

func (s *Session) remember(text string) {
	kept := s.History[:0]
	for _, h := range s.History {
		if h != text {
			kept = append(kept, h)
		}
	}
	s.History = append(kept, text)
	// Prompts accumulate one per submit; cap the list so a long-lived
	// session cannot grow it without bound.
	const historyLimit = 200
	if len(s.History) > historyLimit {
		s.History = append([]string(nil), s.History[len(s.History)-historyLimit:]...)
	}
}

// sendPrompt delivers one line to every target pane at once, which is the whole
// point of running several agents side by side.
func (s *Session) sendPrompt(text string, submit bool) {
	sent := 0
	for _, id := range s.Targets() {
		p := s.Pane(id)
		if p == nil || !p.Running() {
			continue
		}
		if submit {
			p.Submit(text)
		} else {
			p.Paste(text)
		}
		sent++
	}
	switch {
	case sent == 0:
		s.Say(Warn, "nothing running to send to")
	case sent > 1:
		s.Say(Info, "sent to %d panes", sent)
	}
}

// ---------------------------------------------------------------------------
// Mouse
// ---------------------------------------------------------------------------

// OnMouse routes a mouse event whose coordinates are in session cells.
func (s *Session) OnMouse(ev uv.MouseEvent) {
	if s.Mode.IsOverlay() {
		return
	}
	m := ev.Mouse()
	_, isClick := ev.(uv.MouseClickEvent)
	_, isRelease := ev.(uv.MouseReleaseEvent)
	_, isMotion := ev.(uv.MouseMotionEvent)
	_, isWheel := ev.(uv.MouseWheelEvent)
	dragging := isMotion && m.Button != uv.MouseNone

	// A drag that began on a border keeps resizing until the button comes up,
	// even once the pointer has run ahead of the tile edge.
	if s.drag != nil {
		switch {
		case dragging:
			s.dragResize(s.drag.pane, s.drag.dir, m.X, m.Y)
			return
		case isRelease:
			s.drag = nil
			s.Relayout()
			return
		}
	}

	// A selection in progress owns the pointer the same way.
	if s.Selection != nil {
		switch {
		case dragging && m.Button == uv.MouseLeft:
			if r, ok := s.RectOf(s.Selection.Pane); ok {
				inner := s.Inner(r)
				s.Selection.Head = clampInto(inner, m.X, m.Y)
				s.Dirty = true
			}
			return
		case isRelease && m.Button == uv.MouseLeft:
			if s.Selection.IsEmpty() {
				s.Selection = nil
			}
			s.Dirty = true
			return
		}
	}

	id, rect, ok := s.tileAt(m.X, m.Y)
	if !ok {
		return
	}
	inner := s.Inner(rect)
	insideContent := inside(inner, m.X, m.Y)

	if isClick && m.Button == uv.MouseLeft {
		if !insideContent {
			if dir, ok := grabEdge(rect, m.X, m.Y); ok {
				s.drag = &drag{pane: id, dir: dir}
				return
			}
		}
		s.SetFocus(id)
	}

	if !insideContent {
		return
	}
	p := s.Pane(id)
	if p == nil {
		return
	}

	// Shift is the usual escape hatch for reaching past a program that has
	// grabbed the mouse.
	shift := m.Mod.Contains(uv.ModShift)
	if s.SelectWithMouse && (!p.WantsMouse() || shift) {
		if isClick && m.Button == uv.MouseLeft {
			at := clampInto(inner, m.X, m.Y)
			s.Selection = &Selection{Pane: id, Anchor: at, Head: at}
			s.Dirty = true
			return
		}
	}

	if p.WantsMouse() && !shift {
		p.SendMouse(relocate(ev, m.X-inner.Min.X, m.Y-inner.Min.Y))
		s.Dirty = true
		return
	}

	// A program that has not asked for the mouse gets scrollback instead.
	if isWheel {
		switch m.Button {
		case uv.MouseWheelUp:
			p.ScrollBy(wheelLines)
		case uv.MouseWheelDown:
			p.ScrollBy(-wheelLines)
		}
		s.Dirty = true
	}
}

// BeginDrag, DragTo and EndDrag are the border drag as a frontend can drive it
// directly. Window mode draws real handles in the gaps between tiles and needs
// to start a resize from one, rather than by landing a click on a border cell.
func (s *Session) BeginDrag(id tiling.ID, dir tiling.Dir) {
	if s.Pane(id) == nil {
		return
	}
	s.drag = &drag{pane: id, dir: dir}
}

func (s *Session) DragTo(x, y int) {
	if s.drag == nil {
		return
	}
	s.dragResize(s.drag.pane, s.drag.dir, x, y)
}

func (s *Session) EndDrag() {
	if s.drag == nil {
		return
	}
	s.drag = nil
	s.Relayout()
}

func (s *Session) tileAt(x, y int) (tiling.ID, image.Rectangle, bool) {
	for _, t := range s.Geom {
		if inside(t.Rect, x, y) {
			return t.Pane, t.Rect, true
		}
	}
	return 0, image.Rectangle{}, false
}

// SelectedText is whatever the current selection covers, if anything.
func (s *Session) SelectedText() (string, bool) {
	if s.Selection == nil || s.Selection.IsEmpty() {
		return "", false
	}
	p := s.Pane(s.Selection.Pane)
	if p == nil {
		return "", false
	}
	from, to := s.Selection.Bounds()
	text := p.Text(from.Row, from.Col, to.Row, to.Col)
	if strings.TrimSpace(text) == "" {
		return "", false
	}
	return text, true
}

// dragResize tracks the pointer with a tile edge. Nested splits make the
// relationship between a weight and a screen column awkward to invert, so this
// nudges the weight until the edge lands where the pointer is: laying out the
// tree is cheap, and the intermediate tries never reach a pty — only the final
// geometry from this pointer position resizes one, so the terminals under the
// drag update smoothly in real time.
func (s *Session) dragResize(pane tiling.ID, dir tiling.Dir, x, y int) {
	target := x
	if dir.Axis() == tiling.Vertical {
		target = y
	}
	for range 48 {
		var rect image.Rectangle
		found := false
		for _, t := range s.computeGeom() {
			if t.Pane == pane {
				rect, found = t.Rect, true
				break
			}
		}
		if !found {
			return
		}
		var edge int
		switch dir {
		case tiling.Left:
			edge = rect.Min.X
		case tiling.Right:
			edge = rect.Max.X - 1
		case tiling.Up:
			edge = rect.Min.Y
		case tiling.Down:
			edge = rect.Max.Y - 1
		}
		offset := target - edge
		if offset == 0 {
			break
		}
		// Growing means pushing the edge outward, which is a negative offset on
		// the near sides and a positive one on the far sides.
		grow := offset < 0
		if dir.Forward() {
			grow = offset > 0
		}
		var moved bool
		if grow {
			moved = s.Root.Resize(pane, dir, 0.01)
		} else {
			// Shrinking hands the same edge back: a negative delta on the
			// same side, so the neighbour on that side grows toward us.
			moved = s.Root.Resize(pane, dir, -0.01)
		}
		if !moved {
			break
		}
	}
	s.Geom = s.computeGeom()
	s.LayoutHint = nil
	// Cells move under a selection when the tiling changes, so it goes.
	s.Selection = nil
	for _, t := range s.Geom {
		if p := s.Pane(t.Pane); p != nil {
			inner := s.Inner(t.Rect)
			p.ResizeSoft(inner.Dx(), inner.Dy())
		}
	}
	s.Dirty = true
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func exitLevel(code int) Level {
	if code == 0 {
		return Info
	}
	return Warn
}

// configWhich and hexOf keep the sidebar from having to import the config
// package's odds and ends directly.
func configWhich(bin string) (string, bool) { return config.Which(bin) }

func hexOf(c color.Color, fallback color.RGBA) string {
	if c == nil {
		return config.Hex(fallback)
	}
	return config.Hex(c)
}

func inside(r image.Rectangle, x, y int) bool {
	return r.Dx() > 0 && r.Dy() > 0 && image.Pt(x, y).In(r)
}

func clampInto(r image.Rectangle, x, y int) Position {
	return Position{
		Row: clamp(y-r.Min.Y, 0, max(r.Dy()-1, 0)),
		Col: clamp(x-r.Min.X, 0, max(r.Dx()-1, 0)),
	}
}

// grabEdge reports which edge of a tile the pointer grabbed, if any. Corners
// belong to the vertical edges, which is what people aim for when resizing
// side-by-side panes.
func grabEdge(r image.Rectangle, x, y int) (tiling.Dir, bool) {
	if r.Dx() < 2 || r.Dy() < 2 {
		return 0, false
	}
	switch {
	case x == r.Min.X:
		return tiling.Left, true
	case x == r.Max.X-1:
		return tiling.Right, true
	case y == r.Min.Y:
		return tiling.Up, true
	case y == r.Max.Y-1:
		return tiling.Down, true
	}
	return 0, false
}

// relocate rebuilds a mouse event at new coordinates, keeping its kind.
func relocate(ev uv.MouseEvent, x, y int) uv.MouseEvent {
	m := ev.Mouse()
	m.X, m.Y = x, y
	switch ev.(type) {
	case uv.MouseClickEvent:
		return uv.MouseClickEvent(m)
	case uv.MouseReleaseEvent:
		return uv.MouseReleaseEvent(m)
	case uv.MouseWheelEvent:
		return uv.MouseWheelEvent(m)
	case uv.MouseMotionEvent:
		return uv.MouseMotionEvent(m)
	}
	return ev
}

// ---------------------------------------------------------------------------
// Fuzzy matching
// ---------------------------------------------------------------------------

// Score rates how well a label matches a query, with the usual niceties:
// consecutive runs and matches at word starts score higher, and shorter labels
// win ties. A query that is not a subsequence of the label does not match.
func Score(label, query string) (int, bool) {
	if query == "" {
		return 0, true
	}
	return scoreLowered(label, []rune(strings.ToLower(query)))
}

// scoreLowered rates a label against an already-lowered query. The palette
// filters every item per keystroke, and lowering the same query once instead
// of once per item is what keeps that cheap.
func scoreLowered(label string, needle []rune) (int, bool) {
	if len(needle) == 0 {
		return 0, true
	}
	var stackBuf [64]rune
	var hay []rune
	if len(label) <= 64 {
		hay = stackBuf[:0]
		for _, r := range label {
			hay = append(hay, unicode.ToLower(r))
		}
	} else {
		hay = make([]rune, 0, len(label))
		for _, r := range label {
			hay = append(hay, unicode.ToLower(r))
		}
	}

	total, at := 0, 0
	prev := -1
	for _, want := range needle {
		found := -1
		for i := at; i < len(hay); i++ {
			if hay[i] == want {
				found = i
				break
			}
		}
		if found < 0 {
			return 0, false
		}
		total += 10
		if prev == found-1 {
			total += 15
		}
		if found == 0 || !isWordRune(hay[found-1]) {
			total += 20
		}
		if prev < 0 {
			// Prefer matches that start early in the label.
			total -= min(found, 20)
		}
		prev, at = found, found+1
	}
	return total - len(hay)/8, true
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// ---------------------------------------------------------------------------
// Palette
// ---------------------------------------------------------------------------

type Item struct {
	Icon string
	// Group is the heading this item sits under while the palette is being
	// browsed, and the tag on its row once it is being searched.
	Group  string
	Label  string
	Hint   string
	Accent color.Color
	// Ready is false for something the palette can offer but not run — an
	// agent that is configured and not installed, most often.
	Ready  bool
	Action Action
}

type Picker struct {
	Query string
	Items []Item
	// Hits indexes Items, best match first.
	Hits []int
	Sel  int
}

func NewPicker(items []Item) *Picker {
	p := &Picker{Items: items}
	p.refilter()
	return p
}

func (p *Picker) refilter() {
	type hit struct{ score, index int }
	// Lower once for the whole pass: Score would redo it for every item.
	var needle []rune
	if query := strings.TrimSpace(p.Query); query != "" {
		needle = []rune(strings.ToLower(query))
	}
	var hits []hit
	for i, item := range p.Items {
		if score, ok := scoreLowered(item.Label, needle); ok {
			hits = append(hits, hit{score: score, index: i})
		}
	}
	// Best score first, then original order so equal matches stay put.
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].score > hits[b].score })
	p.Hits = p.Hits[:0]
	for _, h := range hits {
		p.Hits = append(p.Hits, h.index)
	}
	p.Sel = clamp(p.Sel, 0, max(len(p.Hits)-1, 0))
}

// SetPaletteQuery accepts edits from window mode's native search field.
func (s *Session) SetPaletteQuery(query string) {
	if s.Mode != ModePalette || s.Picker == nil {
		return
	}
	s.Picker.Query = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, query)
	s.Picker.Sel = 0
	s.Picker.refilter()
	s.Dirty = true
}

// PickIndex runs the nth entry in the open palette.
func (s *Session) PickIndex(i int) {
	if s.Picker == nil {
		return
	}
	s.Picker.Sel = clamp(i, 0, max(len(s.Picker.Hits)-1, 0))
	item, ok := s.Picker.Selected()
	s.Mode, s.Picker = ModeNormal, nil
	if ok {
		s.Act(item.Action)
	}
	s.Dirty = true
}

func (p *Picker) backspace() {
	if p.Query == "" {
		return
	}
	runes := []rune(p.Query)
	p.Query = string(runes[:len(runes)-1])
	p.refilter()
}

func (p *Picker) step(delta int) {
	if len(p.Hits) == 0 {
		return
	}
	n := len(p.Hits)
	p.Sel = ((p.Sel+delta)%n + n) % n
}

func (p *Picker) Selected() (Item, bool) {
	if p.Sel < 0 || p.Sel >= len(p.Hits) {
		return Item{}, false
	}
	return p.Items[p.Hits[p.Sel]], true
}

// ---------------------------------------------------------------------------
// Prompt editor
// ---------------------------------------------------------------------------

// Editor is a single line of text with a cursor. Deliberately small: this is a
// prompt box, not an editor, and anything longer is better pasted in.
type Editor struct {
	Text string
	// Cursor is a byte offset into Text, always on a rune boundary.
	Cursor  int
	history int
}

func NewEditor() *Editor { return &Editor{history: -1} }

func (e *Editor) Insert(r rune) {
	e.Text = e.Text[:e.Cursor] + string(r) + e.Text[e.Cursor:]
	e.Cursor += len(string(r))
}

func (e *Editor) Backspace() {
	if e.Cursor == 0 {
		return
	}
	_, size := lastRune(e.Text[:e.Cursor])
	e.Text = e.Text[:e.Cursor-size] + e.Text[e.Cursor:]
	e.Cursor -= size
}

func (e *Editor) Delete() {
	if e.Cursor >= len(e.Text) {
		return
	}
	_, size := firstRune(e.Text[e.Cursor:])
	e.Text = e.Text[:e.Cursor] + e.Text[e.Cursor+size:]
}

func (e *Editor) Left() {
	if e.Cursor > 0 {
		_, size := lastRune(e.Text[:e.Cursor])
		e.Cursor -= size
	}
}

func (e *Editor) Right() {
	if e.Cursor < len(e.Text) {
		_, size := firstRune(e.Text[e.Cursor:])
		e.Cursor += size
	}
}

// DeleteWord removes the word before the cursor, skipping any run of spaces
// first so that a trailing space does not swallow a whole keystroke.
func (e *Editor) DeleteWord() {
	head := strings.TrimRight(e.Text[:e.Cursor], " \t")
	start := strings.LastIndexAny(head, " \t") + 1
	e.Text = e.Text[:start] + e.Text[e.Cursor:]
	e.Cursor = start
}

func (e *Editor) DeleteToStart() {
	e.Text = e.Text[e.Cursor:]
	e.Cursor = 0
}

func (e *Editor) DeleteToEnd() { e.Text = e.Text[:e.Cursor] }

func (e *Editor) set(text string) {
	e.Text = text
	e.Cursor = len(text)
}

func (e *Editor) historyBack(history []string) {
	if len(history) == 0 {
		return
	}
	switch {
	case e.history < 0:
		e.history = len(history) - 1
	case e.history > 0:
		e.history--
	}
	e.set(history[e.history])
}

func (e *Editor) historyForward(history []string) {
	if e.history < 0 {
		return
	}
	if e.history+1 < len(history) {
		e.history++
		e.set(history[e.history])
		return
	}
	e.history = -1
	e.set("")
}

func lastRune(s string) (rune, int) {
	runes := []rune(s)
	if len(runes) == 0 {
		return 0, 0
	}
	r := runes[len(runes)-1]
	return r, len(string(r))
}

func firstRune(s string) (rune, int) {
	for _, r := range s {
		return r, len(string(r))
	}
	return 0, 0
}
