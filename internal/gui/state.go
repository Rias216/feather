package gui

import (
	"image"
	"path"
	"strconv"
	"sync"

	"strings"
	"time"

	"github.com/Rias216/feather/internal/apphost"
	"github.com/Rias216/feather/internal/browse"
	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/repo"
	"github.com/Rias216/feather/internal/tiling"
)

// Render snapshot.
type stateOut struct {
	SessionID      string       `json:"sessionID"`
	Voice          voiceInfoOut `json:"voice"`
	Cols           int          `json:"cols"`
	Rows           int          `json:"rows"`
	CellW          float64      `json:"cellW"`
	CellH          float64      `json:"cellH"`
	Pad            int          `json:"pad"`
	TopInset       int          `json:"topInset"`
	BottomInset    int          `json:"bottomInset"`
	TitleHeight    int          `json:"titleHeight"`
	ContentPadding int          `json:"contentPadding"`
	TileArea       rectOut      `json:"tileArea"`

	Theme    themeOut             `json:"theme"`
	Font     fontOut              `json:"font"`
	Panes    []paneOut            `json:"panes"`
	Overview []overviewSessionOut `json:"overview"`
	// Alive is every pane in the window, including the ones belonging to
	// sessions that are not on screen. The page keeps a terminal per pane and
	// has to know the difference between a pane that has gone and a pane that
	// is merely somewhere else — one of those is worth throwing scrollback away
	// for and the other very much is not.
	Alive        []int              `json:"alive"`
	Terminals    []terminalOut      `json:"terminals"`
	Dividers     []dividerOut       `json:"dividers"`
	Rail         railOut            `json:"rail"`
	Sidebar      sidebarOut         `json:"sidebar"`
	Status       statusOut          `json:"status"`
	Prompt       *promptOut         `json:"prompt,omitempty"`
	Palette      *paletteOut        `json:"palette,omitempty"`
	Help         []helpOut          `json:"help,omitempty"`
	Welcome      *welcomeOut        `json:"welcome,omitempty"`
	Confirmation *core.Confirmation `json:"confirmation,omitempty"`
}

type voiceInfoOut struct {
	Controller string       `json:"controller"`
	Speech     string       `json:"speech"`
	Model      string       `json:"model"`
	Reasoning  string       `json:"reasoning"`
	Config     string       `json:"config"`
	Settings   config.Voice `json:"settings"`
}

type rectOut struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

type terminalOut struct {
	SessionID  string `json:"sessionID"`
	ID         int    `json:"id"`
	Generation uint64 `json:"generation"`
	Cols       int    `json:"cols"`
	Rows       int    `json:"rows"`
}

type overviewSessionOut struct {
	ID     string    `json:"id"`
	Index  int       `json:"index"`
	Name   string    `json:"name"`
	Active bool      `json:"active"`
	Area   rectOut   `json:"area"`
	Panes  []paneOut `json:"panes"`
}

// welcomeOut is the first-run introduction: what feather is for, what it can
// see, and the few keys worth learning.
type welcomeOut struct {
	Agents []welcomeAgentOut `json:"agents"`
	Keys   [][2]string       `json:"keys"`
}

type welcomeAgentOut struct {
	Icon  string `json:"icon"`
	Name  string `json:"name"`
	Key   string `json:"key"`
	Found bool   `json:"found"`
}

type fontOut struct {
	Family string  `json:"family"`
	Size   float64 `json:"size"`
}

// themeOut carries feather's chrome colours and the palette the terminals
// render text with, both as CSS-ready hex.
type themeOut struct {
	Background string   `json:"background"`
	Surface    string   `json:"surface"`
	SurfaceHi  string   `json:"surfaceHi"`
	Text       string   `json:"text"`
	Dim        string   `json:"dim"`
	Accent     string   `json:"accent"`
	OK         string   `json:"ok"`
	Warn       string   `json:"warn"`
	Error      string   `json:"error"`
	Terminal   termOut  `json:"terminal"`
	ANSI       []string `json:"ansi"`
}

// termOut is the subset of an xterm.js theme feather sets; the sixteen ANSI
// colours travel separately.
type termOut struct {
	Background string `json:"background"`
	Foreground string `json:"foreground"`
	Cursor     string `json:"cursor"`
	Selection  string `json:"selectionBackground"`
}

// paneOut positions one card. Every measurement is in cells: the page turns
// them into pixels, and nothing else needs to know about pixels at all.
type paneOut struct {
	Generation uint64 `json:"generation"`
	Dir        string `json:"dir"`
	ID         int    `json:"id"`
	Number     int    `json:"n"`
	// The card, frame included.
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
	// The terminal inside it.
	IX int `json:"ix"`
	IY int `json:"iy"`
	IW int `json:"iw"`
	IH int `json:"ih"`

	Label string `json:"label"`
	// Name is the tile's own name, the one thing that tells three tiles of the
	// same agent apart at a glance.
	Name      string `json:"name"`
	Icon      string `json:"icon"`
	Title     string `json:"title"`
	Accent    string `json:"accent"`
	Focused   bool   `json:"focused"`
	Marked    bool   `json:"marked"`
	Activity  bool   `json:"activity"`
	Bell      bool   `json:"bell"`
	Exited    bool   `json:"exited"`
	ExitCode  int    `json:"exitCode"`
	Scroll    int    `json:"scroll"`
	WantMouse bool   `json:"wantMouse"`

	// Kind is "term" or "browser". A browser tab is drawn by the page rather
	// than by a terminal widget, and everything it needs is in Page.
	Kind string `json:"kind"`
}

// dividerOut is one draggable boundary between two tiles, in cells. Go works
// out where they are because Go owns the tree; the page only has to put a
// handle there and report where it was dragged to.
type dividerOut struct {
	ID  int    `json:"id"`
	Dir string `json:"dir"`
	X   int    `json:"x"`
	Y   int    `json:"y"`
	W   int    `json:"w"`
	H   int    `json:"h"`
}

// ---------------------------------------------------------------------------
// Sidebar
// ---------------------------------------------------------------------------

// sidebarOut is the whole right-hand panel. It is sent every frame like
// everything else: it is a few hundred bytes, and a panel that computes what
// changed is a panel that can be wrong about it.
type sidebarOut struct {
	BrowserSession string             `json:"browserSession"`
	BrowserTabs    []browse.Tab       `json:"browserTabs"`
	BrowserOwner   string             `json:"browserOwner"`
	Guide          string             `json:"guide"`
	GuidePath      string             `json:"guidePath"`
	AppSession     string             `json:"appSession"`
	AppInstances   []apphost.Instance `json:"appInstances"`
	AppOwner       string             `json:"appOwner"`
	AppGuide       string             `json:"appGuide"`
	AppGuidePath   string             `json:"appGuidePath"`
	Open           bool               `json:"open"`
	X              int                `json:"x"`
	W              int                `json:"w"`
	Tab            string             `json:"tab"`
	Space          spaceOut           `json:"space"`
	Items          []sideItemOut      `json:"items"`
	Events         []eventOut         `json:"events"`
	Keys           []helpOut          `json:"keys"`
	Openers        []openerOut        `json:"openers"`
	Bookmarks      []linkOut          `json:"bookmarks"`
	// Repo is what the agents have done to the files. It is the one thing in
	// the panel that is not visible in any terminal.
	Repo repoOut `json:"repo"`
	// Attention is the pane a person should go to next, when there is one.
	Attention *attentionOut `json:"attention,omitempty"`
}

// repoOut is the working tree as the panel shows it.
type repoOut struct {
	Git            bool          `json:"git"`
	Root           string        `json:"root"`
	Session        string        `json:"session"`
	Branch         string        `json:"branch"`
	Head           string        `json:"head"`
	Detached       bool          `json:"detached,omitempty"`
	Revision       string        `json:"revision,omitempty"`
	Upstream       string        `json:"upstream"`
	Ahead          int           `json:"ahead"`
	Behind         int           `json:"behind"`
	Staged         int           `json:"staged"`
	Changed        int           `json:"changed"`
	Untracked      int           `json:"untracked"`
	Conflicts      int           `json:"conflicts"`
	Total          int           `json:"total"`
	Clean          bool          `json:"clean"`
	Err            string        `json:"err"`
	Files          []repoFileOut `json:"files"`
	FilesTruncated bool          `json:"filesTruncated"`
}

// repoFileOut is one changed path, split so the panel can put weight on the
// filename and let the directory fade — which is the way anyone reads a list of
// paths that mostly share a prefix.
type repoFileOut struct {
	Path         string         `json:"path"`
	Name         string         `json:"name"`
	Dir          string         `json:"dir"`
	Code         string         `json:"code"`
	Staged       bool           `json:"staged"`
	Unstaged     bool           `json:"unstaged"`
	IndexCode    string         `json:"indexCode"`
	WorktreeCode string         `json:"worktreeCode"`
	OriginalPath string         `json:"originalPath,omitempty"`
	Age          string         `json:"age"`
	WorkingStats repo.LineStats `json:"workingStats"`
	StagedStats  repo.LineStats `json:"stagedStats"`
}

// attentionOut is the answer to the only question a window full of agents
// actually poses: which one of them is waiting for me?
type attentionOut struct {
	Pane   int    `json:"pane"`
	Number int    `json:"n"`
	Label  string `json:"label"`
	Name   string `json:"name"`
	State  string `json:"state"`
	Since  string `json:"since"`
	Text   string `json:"text"`
	Count  int    `json:"count"`
}

// railOut is the strip down the left: every session in the window, and which
// one is on screen.
type railOut struct {
	Open   bool          `json:"open"`
	X      int           `json:"x"`
	W      int           `json:"w"`
	Active int           `json:"active"`
	Items  []railItemOut `json:"items"`
}

// railItemOut is one session as the rail describes it. It carries enough to be
// read without switching to it: how many tiles, how many of them are working,
// and whether any of them wants attention.
type railItemOut struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Dir    string `json:"dir"`
	Branch string `json:"branch"`
	Tiles  int    `json:"tiles"`
	Busy   int    `json:"busy"`
	// Waiting is how many of its tiles have stopped and want a person. A
	// session you are not looking at is exactly where that goes unnoticed.
	Waiting int    `json:"waiting"`
	Marked  int    `json:"marked"`
	Exited  int    `json:"exited"`
	Bell    bool   `json:"bell"`
	Accent  string `json:"accent"`
	Active  bool   `json:"active"`
	Uptime  string `json:"uptime"`
	// States is one entry per tile — working, idle or exited — so the rail can
	// show the shape of a session rather than only its size.
	States []string `json:"states"`
}

// spaceOut is what the session is about: the directory it was started in, the
// branch checked out there, and how it is arranged.
type spaceOut struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Branch string `json:"branch"`
	Uptime string `json:"uptime"`
	Tiles  int    `json:"tiles"`
	Marked int    `json:"marked"`
	Layout string `json:"layout"`
	Busy   int    `json:"busy"`
	// Waiting is how many tiles have stopped and want something.
	Waiting int `json:"waiting"`
}

// sideItemOut is one tile as the sidebar describes it, which is a good deal
// more than the tile itself can show: what it spawned, how long it has been at
// it, and the shape of its recent output.
type sideItemOut struct {
	ID     int    `json:"id"`
	Number int    `json:"n"`
	Kind   string `json:"kind"`
	Icon   string `json:"icon"`
	Label  string `json:"label"`
	Name   string `json:"name"`
	Title  string `json:"title"`
	Accent string `json:"accent"`
	Work   string `json:"work"`
	// Since is how long the tile has been in that condition. "waiting" is a
	// shrug; "waiting 6m" is the reason to get up.
	Since    string `json:"since"`
	Age      string `json:"age"`
	Dir      string `json:"dir"`
	URL      string `json:"url"`
	Focused  bool   `json:"focused"`
	Marked   bool   `json:"marked"`
	Activity bool   `json:"activity"`
	Bell     bool   `json:"bell"`
	Exited   bool   `json:"exited"`
	ExitCode int    `json:"exitCode"`
	// Line is the last thing the pane put on screen. A sparkline says a tile is
	// busy; this says what it is busy with.
	Line     string     `json:"line"`
	Children []childOut `json:"children,omitempty"`
	Pulse    []float64  `json:"pulse,omitempty"`
}

// childOut is one process running under a pane: the sub-agents, the greps, the
// language servers. Depth is how far below the pane's own program it sits.
type childOut struct {
	PID   int    `json:"pid"`
	Name  string `json:"name"`
	Depth int    `json:"depth"`
}

type eventOut struct {
	At    string `json:"at"`
	Pane  int    `json:"pane"`
	Level string `json:"level"`
	Text  string `json:"text"`
}

// openerOut is one thing the sidebar offers to open, either by a click or by
// being dragged onto the edge of a tile.
type openerOut struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	Key    string `json:"key"`
	Accent string `json:"accent"`
	Ready  bool   `json:"ready"`
}

type linkOut struct {
	URL   string `json:"url"`
	Label string `json:"label"`
}

type chipOut struct {
	Number   int    `json:"n"`
	ID       int    `json:"id"`
	Label    string `json:"label"`
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	Accent   string `json:"accent"`
	Focused  bool   `json:"focused"`
	Marked   bool   `json:"marked"`
	Activity bool   `json:"activity"`
	Bell     bool   `json:"bell"`
	Exited   bool   `json:"exited"`
}

type statusOut struct {
	Mode   string      `json:"mode"`
	Leader string      `json:"leader"`
	Chips  []chipOut   `json:"chips"`
	Zoom   bool        `json:"zoom"`
	Marked int         `json:"marked"`
	Layout string      `json:"layout"`
	Scroll int         `json:"scroll"`
	Toast  *toastOut   `json:"toast,omitempty"`
	Hints  [][2]string `json:"hints,omitempty"`
}

type toastOut struct {
	Text  string `json:"text"`
	Level string `json:"level"`
}

type promptOut struct {
	// Head and Tail are the text either side of the caret, so the page can draw
	// the caret without knowing anything about runes or byte offsets.
	Head    string   `json:"head"`
	Tail    string   `json:"tail"`
	Targets []string `json:"targets"`
}

type paletteOut struct {
	Query string    `json:"query"`
	Items []itemOut `json:"items"`
	Sel   int       `json:"sel"`
}

type itemOut struct {
	Icon   string `json:"icon"`
	Group  string `json:"group"`
	Label  string `json:"label"`
	Hint   string `json:"hint"`
	Accent string `json:"accent"`
	Ready  bool   `json:"ready"`
}

type helpOut struct {
	Name string      `json:"name"`
	Rows [][2]string `json:"rows"`
}

// state gathers everything the page needs to draw. It runs on the session
// goroutine, so reading session state here is safe.
func (b *bridge) state() stateOut {
	s := b.session()
	theme := s.Cfg.Theme

	b.metricsMu.Lock()
	cellW, cellH := b.cellW, b.cellH
	topInset, bottomInset := b.topInset, b.bottomInset
	titleHeight, contentPadding := b.titleHeight, b.contentPadding
	pad := s.Cfg.GUI.Padding
	if b.workspacePadding != nil {
		pad = min(max(*b.workspacePadding, 0), 64)
	}
	b.metricsMu.Unlock()
	tileArea := s.TilesArea()

	out := stateOut{
		SessionID: s.ID,
		Voice:     voiceInfo(s.Cfg),
		Cols:      s.Area.Dx(),
		Rows:      s.Area.Dy(),
		CellW:     cellW,
		CellH:     cellH,
		Pad:       pad,
		TopInset:  topInset, BottomInset: bottomInset,
		TitleHeight: titleHeight, ContentPadding: contentPadding,
		TileArea: rectOut{X: tileArea.Min.X, Y: tileArea.Min.Y, W: tileArea.Dx(), H: tileArea.Dy()},
		Font:     fontOut{Family: s.Cfg.GUI.FontFamily, Size: s.Cfg.GUI.FontSize},
		Theme: themeOut{
			Background: hex(shade(theme.Surface, 0.82)),
			Surface:    hex(theme.Surface),
			SurfaceHi:  hex(theme.SurfaceHi),
			Text:       hex(theme.Text),
			Dim:        hex(theme.Dim),
			Accent:     hex(theme.Accent),
			OK:         hex(theme.OK),
			Warn:       hex(theme.Warn),
			Error:      hex(theme.Error),
			Terminal: termOut{
				Background: hex(theme.Surface),
				Foreground: hex(theme.Text),
				Cursor:     hex(theme.Accent),
				Selection:  hex(theme.SurfaceHi),
			},
			ANSI: ansiPalette(),
		},
		Status: statusOut{
			Mode:   modeName(s.Mode),
			Leader: s.Cfg.Leader,
			Zoom:   s.Zoom,
			Marked: s.MarkedCount(),
		},
	}
	if s.LayoutHint != nil {
		out.Status.Layout = s.LayoutHint.String()
	}
	if s.Toast != nil {
		out.Status.Toast = &toastOut{Text: s.Toast.Text, Level: levelName(s.Toast.Level)}
	}
	if s.Mode == core.ModeLeader {
		out.Status.Hints = leaderHints()
	}
	if p := s.Focused(); p != nil {
		out.Status.Scroll = p.Scroll()
	}

	order := s.Order()
	numbers := make(map[tiling.ID]int, len(order))
	for i, id := range order {
		numbers[id] = i + 1
	}
	out.Panes = make([]paneOut, 0, len(s.Geom))
	for _, tile := range s.Geom {
		p := s.Pane(tile.Pane)
		if p == nil {
			continue
		}
		inner := s.Inner(tile.Rect)
		_, code, _ := p.Status()
		out.Panes = append(out.Panes, paneOut{
			Kind:       p.Spec.Kind.String(),
			Generation: p.Generation, Dir: p.WorkDir(),
			ID:        int(p.ID),
			Number:    numbers[p.ID],
			X:         tile.Rect.Min.X,
			Y:         tile.Rect.Min.Y,
			W:         tile.Rect.Dx(),
			H:         tile.Rect.Dy(),
			IX:        inner.Min.X,
			IY:        inner.Min.Y,
			IW:        inner.Dx(),
			IH:        inner.Dy(),
			Label:     p.Spec.Label,
			Name:      p.Spec.Name,
			Icon:      p.Spec.Icon,
			Title:     p.DisplayName(),
			Accent:    hex(p.Accent),
			Focused:   p.ID == s.Focus,
			Marked:    p.Marked,
			Activity:  p.Activity && p.ID != s.Focus,
			Bell:      p.Bell,
			Exited:    !p.Running(),
			ExitCode:  code,
			Scroll:    p.Scroll(),
			WantMouse: p.WantsMouse(),
		})
	}

	out.Status.Chips = make([]chipOut, 0, len(order))
	for i, id := range order {
		p := s.Pane(id)
		if p == nil {
			continue
		}
		out.Status.Chips = append(out.Status.Chips, chipOut{
			Number:   i + 1,
			ID:       int(id),
			Label:    p.Spec.Label,
			Name:     p.Spec.Name,
			Icon:     p.Spec.Icon,
			Accent:   hex(p.Accent),
			Focused:  id == s.Focus,
			Marked:   p.Marked,
			Activity: p.Activity && id != s.Focus,
			Bell:     p.Bell,
			Exited:   !p.Running(),
		})
	}

	if (s.Mode == core.ModePrompt || s.Mode == core.ModeRename) && s.Editor != nil {
		var targets []string
		for _, id := range s.Targets() {
			if p := s.Pane(id); p != nil {
				targets = append(targets, p.Spec.Label)
			}
		}
		if s.DirectoryMode != "" {
			targets = []string{s.DirectoryMode + " directory"}
			if s.DirectoryConfirm {
				targets = []string{"Stop current process? y / n"}
			}
		}
		if s.Mode == core.ModeRename {
			targets = []string{"Session name"}
		}
		out.Prompt = &promptOut{
			Head:    s.Editor.Text[:s.Editor.Cursor],
			Tail:    s.Editor.Text[s.Editor.Cursor:],
			Targets: targets,
		}
	}
	if s.Mode == core.ModeConfirm {
		out.Confirmation = s.Confirmation
	}

	if s.Mode == core.ModePalette && s.Picker != nil {
		palette := &paletteOut{Query: s.Picker.Query, Sel: s.Picker.Sel}
		for _, hit := range s.Picker.Hits {
			item := s.Picker.Items[hit]
			accent := hex(theme.Accent)
			if item.Accent != nil {
				accent = hex(item.Accent)
			}
			palette.Items = append(palette.Items, itemOut{
				Icon: item.Icon, Group: item.Group, Label: item.Label,
				Hint: item.Hint, Accent: accent, Ready: item.Ready,
			})
		}
		out.Palette = palette
	}

	if s.Mode == core.ModeWelcome {
		welcome := &welcomeOut{Keys: s.WelcomeKeys()}
		for _, a := range s.WelcomeAgents() {
			welcome.Agents = append(welcome.Agents, welcomeAgentOut{
				Icon: a.Icon, Name: a.Name, Key: a.Key, Found: a.Found,
			})
		}
		out.Welcome = welcome
	}

	if s.Mode == core.ModeHelp {
		out.Help = cachedHelpRows(s.Cfg.Leader)
	}

	allSessions := b.sessions.All()
	out.Overview = make([]overviewSessionOut, 0, len(allSessions))
	for index, other := range allSessions {
		area := other.TilesArea()
		group := overviewSessionOut{
			ID:    other.ID,
			Index: index, Name: other.Name, Active: other == s,
			Area: rectOut{X: area.Min.X, Y: area.Min.Y, W: area.Dx(), H: area.Dy()},
		}
		otherNumbers := numbers
		var tiles []tiling.Tile
		if other != s || s.Zoom {
			if other != s {
				order := other.Order()
				otherNumbers = make(map[tiling.ID]int, len(order))
				for i, id := range order {
					otherNumbers[id] = i + 1
				}
			}
			tiles = other.Root.Geometry(area, other.Cfg.Gap)
		} else {
			tiles = s.Geom
		}
		group.Panes = make([]paneOut, 0, len(tiles))
		for _, tile := range tiles {
			if p := other.Pane(tile.Pane); p != nil {
				inner := other.Inner(tile.Rect)
				_, code, _ := p.Status()
				group.Panes = append(group.Panes, paneOut{
					Kind: p.Spec.Kind.String(), Generation: p.Generation, Dir: p.WorkDir(),
					ID: int(p.ID), Number: otherNumbers[p.ID],
					X: tile.Rect.Min.X, Y: tile.Rect.Min.Y, W: tile.Rect.Dx(), H: tile.Rect.Dy(),
					IX: inner.Min.X, IY: inner.Min.Y, IW: inner.Dx(), IH: inner.Dy(),
					Label: p.Spec.Label, Name: p.Spec.Name, Icon: p.Spec.Icon, Title: p.DisplayName(), Accent: hex(p.Accent),
					Focused: p.ID == other.Focus, Marked: p.Marked, Activity: p.Activity,
					Bell: p.Bell, Exited: !p.Running(), ExitCode: code, Scroll: p.Scroll(), WantMouse: p.WantsMouse(),
				})
			}
		}
		out.Overview = append(out.Overview, group)
		for _, p := range other.Panes {
			out.Alive = append(out.Alive, int(p.ID))
			if p.Spec.Kind == core.KindTerm {
				cols, rows := p.Size()
				out.Terminals = append(out.Terminals, terminalOut{
					SessionID: other.ID,
					ID:        int(p.ID), Generation: p.Generation, Cols: cols, Rows: rows,
				})
			}
		}
	}

	out.Dividers = dividers(s)
	out.Rail = b.rail()
	out.Sidebar = b.sidebar()
	return out
}

// clip trims a line to something a narrow panel can hold. Anything longer is a
// wrapped paragraph, and the head of it is the part that says what is going on.
// The rune scan stops at the limit instead of converting the whole line, so a
// short line — the common case — costs no allocation at all.
func clip(line string, limit int) string {
	if limit < 0 {
		return line
	}
	seen := 0
	for i := range line {
		if seen == limit {
			return line[:i] + "…"
		}
		seen++
	}
	return line
}

// rail describes every session in the window.
func (b *bridge) rail() railOut {
	s := b.session()
	rect := s.RailRect()
	out := railOut{
		Open:   !rect.Empty(),
		X:      rect.Min.X,
		W:      rect.Dx(),
		Active: b.sessions.Index(),
	}
	for i, other := range b.sessions.All() {
		space := other.Workspace()
		item := railItemOut{
			ID:     other.Browser.ID,
			Name:   other.Name,
			Dir:    space.Path,
			Branch: space.Branch,
			Tiles:  len(other.Panes),
			Active: i == b.sessions.Index(),
			Uptime: since(other.Uptime()),
			Accent: hex(other.Cfg.Theme.Accent),
		}
		for _, p := range other.Panes {
			state := "idle"
			switch work := other.Work(p.ID); {
			case !p.Running():
				state = "exited"
				item.Exited++
				item.Waiting++
			case work == "waiting":
				state = "waiting"
				item.Waiting++
			case work == "working" || work == "running":
				state = "working"
				item.Busy++
			}
			item.States = append(item.States, state)
			if p.Marked {
				item.Marked++
			}
			if p.Bell {
				item.Bell = true
			}
		}
		out.Items = append(out.Items, item)
	}
	return out
}

var (
	helpMu    sync.RWMutex
	helpCache = map[string][]helpOut{}
)

func cachedHelpRows(leader string) []helpOut {
	helpMu.RLock()
	rows, ok := helpCache[leader]
	helpMu.RUnlock()
	if ok {
		return rows
	}
	helpMu.Lock()
	defer helpMu.Unlock()
	if rows, ok := helpCache[leader]; ok {
		return rows
	}
	rows = helpRows(leader)
	helpCache[leader] = rows
	return rows
}

func helpRows(leader string) []helpOut {
	var out []helpOut
	for _, section := range core.HelpSections(leader) {
		out = append(out, helpOut{Name: section.Name, Rows: section.Rows})
	}
	return out
}

func formatEventTime(t time.Time) string {
	var buf [16]byte
	h, m, s := t.Hour(), t.Minute(), t.Second()
	pos := 0
	pos = appendInt(buf[:], pos, h)
	buf[pos] = ':'
	pos++
	pos = appendInt(buf[:], pos, m)
	buf[pos] = ':'
	pos++
	pos = appendInt(buf[:], pos, s)
	return string(buf[:pos])
}

func appendInt(buf []byte, pos, val int) int {
	if val == 0 {
		buf[pos] = '0'
		return pos + 1
	}
	start := pos
	for val > 0 {
		buf[pos] = byte('0' + (val % 10))
		pos++
		val /= 10
	}
	for i, j := start, pos-1; i < j; i, j = i+1, j-1 {
		buf[i], buf[j] = buf[j], buf[i]
	}
	return pos
}

// page describes a sidebar browser. Src is the address the frame is pointed at,
// which is the page fetched back through feather; nothing else in the app ever
// needs to know that the two are different.

// dividers finds every boundary between two tiles and describes the gap that
// runs along it. Only the right and bottom edges are emitted, so a boundary
// shared by two tiles produces one handle rather than two on top of each other.
func dividers(s *core.Session) []dividerOut {
	if s.Zoom || len(s.Geom) < 2 {
		return nil
	}
	gap := max(s.Cfg.Gap, 1)
	out := make([]dividerOut, 0, len(s.Geom))
	for _, tile := range s.Geom {
		if tile.Rect.Dx() == 0 || tile.Rect.Dy() == 0 {
			continue
		}
		if neighbour, ok := tiling.Neighbor(s.Geom, tile.Pane, tiling.Right); ok {
			if r, found := rectOf(s.Geom, neighbour); found && r.Min.X <= tile.Rect.Max.X+gap {
				out = append(out, dividerOut{
					ID: int(tile.Pane), Dir: "right",
					X: tile.Rect.Max.X, Y: tile.Rect.Min.Y, W: gap, H: tile.Rect.Dy(),
				})
			}
		}
		if neighbour, ok := tiling.Neighbor(s.Geom, tile.Pane, tiling.Down); ok {
			if r, found := rectOf(s.Geom, neighbour); found && r.Min.Y <= tile.Rect.Max.Y+gap {
				out = append(out, dividerOut{
					ID: int(tile.Pane), Dir: "down",
					X: tile.Rect.Min.X, Y: tile.Rect.Max.Y, W: tile.Rect.Dx(), H: gap,
				})
			}
		}
	}
	return out
}

func rectOf(tiles []tiling.Tile, id tiling.ID) (r image.Rectangle, ok bool) {
	for i := range tiles {
		if tiles[i].Pane == id {
			return tiles[i].Rect, true
		}
	}
	return image.Rectangle{}, false
}

// ---------------------------------------------------------------------------
// Sidebar
// ---------------------------------------------------------------------------

func (b *bridge) sidebar() sidebarOut {
	s := b.session()
	rect := s.SidebarRect()
	out := sidebarOut{
		Open: rect.Dx() > 0,
		X:    rect.Min.X,
		W:    rect.Dx(),
		Tab:  s.SideTab.String(), BrowserSession: s.Browser.ID, BrowserTabs: s.Browser.Tabs(), BrowserOwner: s.BrowserOwner, Guide: browse.Guide, GuidePath: s.Browser.GuidePath,
		AppSession: s.App.ID, AppInstances: s.App.Instances(), AppOwner: s.AppOwner, AppGuide: apphost.Guide, AppGuidePath: s.App.GuidePath,
	}
	space := s.Workspace()
	name := s.Name
	if name == "" {
		name = space.Name
	}
	out.Space = spaceOut{
		// The panel is about this session, so it is named after it. The rail
		// says the same thing, and they had better agree.
		Name:   name,
		Path:   space.Path,
		Branch: space.Branch,
		Uptime: since(s.Uptime()),
		Tiles:  len(s.Panes),
		Marked: s.MarkedCount(),
	}
	if s.LayoutHint != nil {
		out.Space.Layout = s.LayoutHint.String()
	}
	out.Repo = tree(s)
	out.Repo.Session = b.gitDisplaySessionID(s)
	if !out.Open {
		return out
	}

	order := s.Order()
	out.Items = make([]sideItemOut, 0, len(order))
	for i, id := range order {
		p := s.Pane(id)
		if p == nil {
			continue
		}
		_, code, _ := p.Status()
		work := s.Work(id)
		if work == "working" || work == "running" {
			out.Space.Busy++
		}
		if work == "waiting" || work == "exited" {
			out.Space.Waiting++
		}
		item := sideItemOut{
			ID:       int(id),
			Number:   i + 1,
			Kind:     p.Spec.Kind.String(),
			Icon:     p.Spec.Icon,
			Label:    p.Spec.Label,
			Name:     p.Spec.Name,
			Title:    p.DisplayName(),
			Accent:   hex(p.Accent),
			Work:     work,
			Age:      since(p.Age()),
			Dir:      p.WorkDir(),
			Focused:  id == s.Focus,
			Marked:   p.Marked,
			Activity: p.Activity && id != s.Focus,
			Bell:     p.Bell,
			Exited:   !p.Running(),
			ExitCode: code,
			Pulse:    s.Pulse(id),
			Since:    since(s.WorkSince(id)),
			Line:     clip(s.Line(id), 120),
		}
		for _, child := range s.Children(id) {
			item.Children = append(item.Children, childOut{PID: child.PID, Name: child.Name, Depth: child.Depth})
		}
		out.Items = append(out.Items, item)
	}

	// Newest first: the panel is short and the interesting line is the last
	// thing that happened.
	eventLimit := min(len(s.Events), 60)
	out.Events = make([]eventOut, 0, eventLimit)
	for i := len(s.Events) - 1; i >= 0 && len(out.Events) < 60; i-- {
		e := s.Events[i]
		out.Events = append(out.Events, eventOut{
			At:    formatEventTime(e.At),
			Pane:  int(e.Pane),
			Level: levelName(e.Level),
			Text:  e.Text,
		})
	}

	out.Keys = cachedHelpRows(s.Cfg.Leader)

	// The desktop launcher lives in the command palette. Enumerating executable
	// availability here only fed an unused launcher wall on every state update.
	for _, url := range s.Bookmarks() {
		out.Bookmarks = append(out.Bookmarks, linkOut{URL: url, Label: core.PrettyURL(url)})
	}

	if id, ok := s.Attention(); ok {
		if p := s.Pane(id); p != nil {
			num := 0
			for idx, oid := range order {
				if oid == id {
					num = idx + 1
					break
				}
			}
			out.Attention = &attentionOut{
				Pane: int(id), Number: num, Label: p.Spec.Label, Name: p.Spec.Name,
				State: s.Work(id), Since: since(s.WorkSince(id)),
				Text: clip(s.Line(id), 120), Count: out.Space.Waiting,
			}
		}
	}
	return out
}

// changeLimit is how many paths travel to the page. The panel shows a handful
// and offers the rest; a rebase that rewrote nine hundred files is a number,
// not a list.
const changeLimit = 200

// tree describes what the agents have done to the files since the last commit.
func tree(s *core.Session) repoOut {
	status := s.Repo()
	return repoState(status)
}

func repoState(status repo.Status) repoOut {
	out := repoOut{
		Git: status.Git, Root: status.Root, Branch: status.Branch, Head: status.Head, Detached: status.Detached, Upstream: status.Upstream,
		Ahead: status.Ahead, Behind: status.Behind,
		Staged: status.Staged, Changed: status.Changed,
		Untracked: status.Untracked, Conflicts: status.Conflicts,
		Total: status.Total(), Clean: status.Clean(), Err: status.Err,
		FilesTruncated: status.Total() > min(len(status.Files), changeLimit),
	}
	if status.Git && status.Revision != 0 {
		out.Revision = strconv.FormatUint(status.Revision, 10)
	}
	// A full panel carries large rows; growing this slice repeatedly copies
	// the same rows several times on every snapshot. Keep the empty list nil
	// so its JSON representation remains unchanged.
	if n := min(len(status.Files), changeLimit); n > 0 {
		out.Files = make([]repoFileOut, 0, n)
	}
	for i, f := range status.Files {
		if i >= changeLimit {
			break
		}
		dir, name := path.Split(f.Path)
		out.Files = append(out.Files, repoFileOut{
			Path: f.Path, Name: name, Dir: strings.TrimSuffix(dir, "/"),
			Code: f.Code, Staged: f.Staged, Age: touched(f.Touched),
			Unstaged: f.Unstaged, IndexCode: f.IndexCode, WorktreeCode: f.WorktreeCode, OriginalPath: f.OriginalPath,
			WorkingStats: f.WorkingStats, StagedStats: f.StagedStats,
		})
	}
	return out
}

// touched is how long ago a file was written, or empty for one that could not
// be read. Anything older than a day is not news.
func touched(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	d := time.Since(at)
	if d < 0 || d > 24*time.Hour {
		return ""
	}
	return since(d)
}

// since is a duration at the resolution anyone actually reads: seconds for the
// first minute, then minutes, then hours. Plain integer formatting keeps it off
// the fmt path; snapshots call it for every pane row on every frame.
func since(d time.Duration) string {
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d.Seconds())) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	default:
		return strconv.Itoa(int(d.Hours())) + "h" + strconv.Itoa(int(d.Minutes())%60) + "m"
	}
}

// shortPath keeps the last two components of a path, which is enough to tell
// two working directories apart without wrapping a narrow panel.
func shortPath(p string) string {
	if p == "" {
		return ""
	}
	p = strings.ReplaceAll(p, "\\", "/")
	parts := strings.Split(strings.TrimRight(p, "/"), "/")
	if len(parts) <= 2 {
		return strings.TrimPrefix(p, "file://")
	}
	return ".../" + parts[len(parts)-2] + "/" + parts[len(parts)-1]
}

// leaderHints is the which-key strip: after the leader, what the next key does.
func leaderHints() [][2]string {
	return [][2]string{
		{`\ -`, "split"}, {"hjkl", "focus"}, {"z", "zoom"}, {"space", "layout"},
		{"m", "mark"}, {"↵", "prompt"}, {"p", "palette"}, {"?", "help"},
	}
}

func modeName(m core.Mode) string {
	switch m {
	case core.ModeLeader:
		return "leader"
	case core.ModeScroll:
		return "scroll"
	case core.ModePalette:
		return "palette"
	case core.ModePrompt:
		return "prompt"
	case core.ModeHelp:
		return "help"
	case core.ModeWelcome:
		return "welcome"
	case core.ModeConfirm:
		return "confirm"
	case core.ModeRename:
		return "rename"
	default:
		return "normal"
	}
}

func levelName(l core.Level) string {
	switch l {
	case core.Warn:
		return "warn"
	case core.Error:
		return "error"
	default:
		return "info"
	}
}

// ansiPalette is the sixteen system colours, so terminals in the window agree
// with terminals outside it about what "red" means. The palette never changes,
// so every snapshot shares one read-only copy instead of building sixteen
// strings per frame.
var ansiPalette = sync.OnceValue(func() []string {
	out := make([]string, 16)
	for i := range out {
		out[i] = hex(config.ANSI(i))
	}
	return out
})
