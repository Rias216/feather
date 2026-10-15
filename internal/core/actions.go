package core

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/tiling"
)

// ActionKind is everything feather can be asked to do. The leader keymap and
// the command palette are two front ends onto this one list, so a command added
// here shows up in both.
type ActionKind int

const (
	ActLaunch ActionKind = iota
	ActDirectory
	ActRestartHere
	ActBrowserHelp
	// Sessions: another tiled workspace in the same window.
	ActSessionNew
	ActSessionStep
	ActSessionPick
	ActSessionClose
	ActRail
	ActPreset
	ActSplit
	ActFocus
	ActFocusCycle
	ActFocusIndex
	ActMovePane
	ActResize
	ActZoom
	ActRotate
	ActBalance
	ActCycleLayout
	ActClose
	ActRestart
	ActMark
	ActMarkAll
	ActBrowser
	ActSidebar
	ActSideTab
	ActPrompt
	ActPalette
	ActScroll
	ActHelp
	ActWelcome
	ActWriteConfig
	ActQuit
)

type Action struct {
	Kind   ActionKind
	Agent  string
	Preset string
	// Text carries whatever the action needs spelling out: the address a
	// browser tile opens on, and nothing else so far.
	Text string
	// Axis is nil where the split direction is left to feather to choose. It is
	// a pointer rather than a value because Horizontal is the zero value, so
	// there would otherwise be no way to say "beside" and be heard.
	Axis *tiling.Axis
	Dir  tiling.Dir
	// N carries a count: a direction for cycling, or a pane index.
	N int
}

// Beside and Below name the two splits, for the tables that ask for one by
// name rather than letting feather choose.
var (
	Beside = ptr(tiling.Horizontal)
	Below  = ptr(tiling.Vertical)
)

func ptr[T any](v T) *T { return &v }

func (s *Session) Act(a Action) {
	s.Dirty = true
	switch a.Kind {
	case ActSessionNew:
		if s.sessions != nil {
			s.sessions.New()
		}
	case ActSessionStep:
		if s.sessions != nil {
			s.sessions.Step(a.N)
		}
	case ActSessionPick:
		if s.sessions != nil {
			s.sessions.Select(a.N)
		}
	case ActSessionClose:
		if s.sessions != nil {
			s.sessions.Close(s.sessions.Index())
		}
	case ActRail:
		s.Rail = !s.Rail
		s.Relayout()
	case ActDirectory:
		s.BeginDirectory("workspace")
	case ActRestartHere:
		s.BeginDirectory("restart")
	case ActBrowserHelp:
		s.Sidebar = true
		s.SideTab = SideBrowser
		s.Say(Info, "feather browser --help · guide: %s", s.Browser.GuidePath)
		s.Relayout()
	case ActLaunch:
		if _, err := s.OpenAgent(a.Agent, a.Axis); err != nil {
			s.Say(Error, "%v", err)
		}

	case ActPreset:
		if err := s.OpenPreset(a.Preset); err != nil {
			s.Say(Error, "%v", err)
		}

	case ActSplit:
		// Splitting repeats whatever is focused, which is almost always what
		// you want: another shell beside a shell, another agent beside an
		// agent, another page beside a page — starting where that one is.
		name := "shell"
		if p := s.Focused(); p != nil {
			name = p.Spec.Label

		}
		if _, err := s.OpenAgent(name, a.Axis); err != nil {
			s.Say(Error, "%v", err)
		}

	case ActFocus:
		if s.Zoom {
			s.Zoom = false
			s.Relayout()
		}
		if id, ok := tiling.Neighbor(s.Geom, s.Focus, a.Dir); ok {
			s.SetFocus(id)
		}

	case ActFocusCycle:
		order := s.Order()
		if len(order) == 0 {
			return
		}
		at := 0
		for i, id := range order {
			if id == s.Focus {
				at = i
				break
			}
		}
		n := len(order)
		s.SetFocus(order[((at+a.N)%n+n)%n])
		if s.Zoom {
			s.Relayout()
		}

	case ActFocusIndex:
		order := s.Order()
		if a.N >= 0 && a.N < len(order) {
			s.SetFocus(order[a.N])
			if s.Zoom {
				s.Relayout()
			}
		}

	case ActMovePane:
		order := s.Order()
		if len(order) < 2 {
			return
		}
		at := 0
		for i, id := range order {
			if id == s.Focus {
				at = i
				break
			}
		}
		n := len(order)
		s.Root.Swap(s.Focus, order[((at+a.N)%n+n)%n])
		s.LayoutHint = nil
		s.Relayout()

	case ActResize:
		s.Root.Resize(s.Focus, a.Dir, 0.04)
		s.LayoutHint = nil
		s.Relayout()

	case ActZoom:
		if len(s.Order()) > 1 {
			s.Zoom = !s.Zoom
			s.Relayout()
		}

	case ActRotate:
		s.Root.Rotate(s.Focus)
		s.LayoutHint = nil
		s.Relayout()

	case ActBalance:
		s.Root.Balance()
		s.Relayout()

	case ActCycleLayout:
		order := s.Order()
		if len(order) < 2 {
			return
		}
		next := tiling.Columns
		if s.LayoutHint != nil {
			switch *s.LayoutHint {
			case tiling.Columns:
				next = tiling.Rows
			case tiling.Rows:
				next = tiling.Grid
			case tiling.Grid:
				next = tiling.MainStack
			default:
				next = tiling.Columns
			}
		}
		// Whichever pane is focused leads a main-stack layout: it is the only
		// arrangement where position carries meaning.
		if next == tiling.MainStack {
			for i, id := range order {
				if id == s.Focus {
					order[0], order[i] = order[i], order[0]
					break
				}
			}
		}
		s.Root = tiling.FromPreset(order, next)
		s.LayoutHint = &next
		s.Zoom = false
		s.Relayout()
		s.Say(Info, "%s", next)

	case ActClose:
		s.Close(s.Focus)

	case ActRestart:
		if err := s.Restart(s.Focus); err != nil {
			s.Say(Error, "%v", err)
		}

	case ActMark:
		if p := s.Focused(); p != nil {
			p.Marked = !p.Marked
		}
		s.Say(Info, "%d marked", len(s.Marked()))

	case ActMarkAll:
		all := true
		for _, p := range s.Panes {
			if !p.Marked {
				all = false
				break
			}
		}
		for _, p := range s.Panes {
			p.Marked = !all
		}
		s.Say(Info, "%d marked", len(s.Marked()))

	case ActBrowser:
		if _, err := s.OpenBrowser(a.Text, a.Axis); err != nil {
			s.Say(Error, "%v", err)
		}

	case ActSidebar:
		s.ToggleSidebar()

	case ActSideTab:
		s.SideTab = s.SideTab.Next()
		if !s.Sidebar {
			s.ToggleSidebar()
		}

	case ActPrompt:
		s.Mode, s.Editor = ModePrompt, NewEditor()

	case ActPalette:
		s.Mode, s.Picker = ModePalette, NewPicker(s.PaletteItems())

	case ActScroll:
		s.Mode = ModeScroll

	case ActHelp:
		s.Mode = ModeHelp

	case ActWelcome:
		s.Mode = ModeWelcome

	case ActWriteConfig:
		path, err := config.WriteDefault()
		if err != nil {
			s.Say(Error, "%v", err)
		} else {
			s.Say(Info, "wrote %s", path)
		}

	case ActQuit:
		s.Quit = true
	}
}

// SetFocus moves focus and clears the markers that only mean "something
// happened while you were not looking".
func (s *Session) SetFocus(id tiling.ID) {
	if s.Focus == id {
		return
	}
	s.Focus = id
	if p := s.Pane(id); p != nil {
		p.Activity, p.Bell = false, false
	}
	s.Dirty = true
}

// Command is one entry in the palette's command list, and one row in the help
// overlay. Both read the same table so they can never disagree.
type Command struct {
	Key    string
	Label  string
	Action Action
}

// Commands is everything the palette offers beyond launching agents and
// presets, in the order it offers them.
func Commands() []Command {
	return []Command{
		{`\`, "split beside", Action{Kind: ActSplit, Axis: Beside}},
		{"-", "split below", Action{Kind: ActSplit, Axis: Below}},
		{"space", "cycle layout", Action{Kind: ActCycleLayout}},
		{"=", "even out every split", Action{Kind: ActBalance}},
		{"r", "rotate the surrounding split", Action{Kind: ActRotate}},
		{"z", "zoom pane", Action{Kind: ActZoom}},
		{"m", "mark pane", Action{Kind: ActMark}},
		{"M", "mark or unmark all", Action{Kind: ActMarkAll}},
		{"b", "open a browser tile", Action{Kind: ActBrowser}},
		{"w", "show or hide the sidebar", Action{Kind: ActSidebar}},
		{"W", "next panel: tiles, activity, keys", Action{Kind: ActSideTab}},
		{"enter", "prompt every marked pane", Action{Kind: ActPrompt}},
		{"[", "read scrollback", Action{Kind: ActScroll}},
		{"R", "restart pane", Action{Kind: ActRestart}},
		{"d", "workspace directory", Action{Kind: ActDirectory}},
		{"D", "restart in directory", Action{Kind: ActRestartHere}},
		{"", "browser help", Action{Kind: ActBrowserHelp}},
		{"x", "close pane", Action{Kind: ActClose}},
		{"", "getting started", Action{Kind: ActWelcome}},
		{"", "write a starter config", Action{Kind: ActWriteConfig}},
		{"?", "help", Action{Kind: ActHelp}},
		{"q", "quit", Action{Kind: ActQuit}},
	}
}

// PaletteItems is everything the palette can offer, in a deliberate order:
// agents first, because launching one is what it is mostly used for.
//
// Agent readiness reuses the session's cached PATH probe (30s TTL with async
// refresh, shared with the sidebar launchers) instead of walking PATH on
// every palette open.
func (s *Session) PaletteItems() []Item {
	items := make([]Item, 0, len(s.Cfg.Agents)+len(s.Cfg.Presets)+len(Commands()))

	for _, a := range s.Cfg.Agents {
		argv := a.Command(s.Cfg.Shell)
		ready := len(argv) > 0 && s.executableReady(argv[0])
		items = append(items, Item{
			Icon:   a.Icon,
			Group:  "agents",
			Label:  a.Name,
			Hint:   agentHint(a, argv, ready),
			Accent: a.Accent,
			Ready:  ready,
			Action: Action{Kind: ActLaunch, Agent: a.Name},
		})
	}

	items = append(items, Item{
		Icon:   "◍",
		Group:  "pages",
		Label:  BrowserAgent,
		Hint:   "an isolated page for the focused agent",
		Ready:  true,
		Action: Action{Kind: ActBrowser},
	})
	for _, url := range s.Cfg.Browser.Bookmarks {
		items = append(items, Item{
			Icon:   "◍",
			Group:  "pages",
			Label:  PrettyURL(url),
			Hint:   "open in the sidebar browser",
			Ready:  true,
			Action: Action{Kind: ActBrowser, Text: url},
		})
	}

	if s.sessions != nil {
		for i, other := range s.sessions.All() {
			if i == s.sessions.Index() {
				continue
			}
			items = append(items, Item{
				Icon:   "▤",
				Group:  "sessions",
				Label:  other.Name,
				Hint:   fmt.Sprintf("%s · %s", plural(len(other.Panes), "tile"), other.Workspace().Path),
				Ready:  true,
				Action: Action{Kind: ActSessionPick, N: i},
			})
		}
		items = append(items, Item{
			Icon:   "▤",
			Group:  "sessions",
			Label:  "show or hide the session rail",
			Ready:  true,
			Action: Action{Kind: ActRail},
		})
		items = append(items, Item{
			Icon:   "＋",
			Group:  "sessions",
			Label:  "new session",
			Hint:   s.Cfg.Leader + " S",
			Ready:  true,
			Action: Action{Kind: ActSessionNew},
		})
		if len(s.sessions.All()) > 1 {
			items = append(items, Item{
				Icon:   "✕",
				Group:  "sessions",
				Label:  "close this session",
				Hint:   "and everything running in it",
				Ready:  true,
				Action: Action{Kind: ActSessionClose},
			})
		}
	}

	for _, p := range s.Cfg.Presets {
		items = append(items, Item{
			Icon:   "▣",
			Group:  "layouts",
			Label:  p.Name,
			Hint:   p.Layout.String() + " · " + strings.Join(p.Panes, " "),
			Ready:  true,
			Action: Action{Kind: ActPreset, Preset: p.Name},
		})
	}

	for _, c := range Commands() {
		hint := ""
		if c.Key != "" {
			hint = s.Cfg.Leader + " " + c.Key
		}
		items = append(items, Item{
			Icon:   "•",
			Group:  "commands",
			Label:  c.Label,
			Hint:   hint,
			Ready:  true,
			Action: c.Action,
		})
	}
	return items
}

// plural is "1 tile" and "3 tiles", which is the difference between a label
// written for a reader and one written for a loop.
func plural(n int, thing string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, thing)
	}
	return fmt.Sprintf("%d %ss", n, thing)
}

// agentHint is the one line under an agent's name in the palette. The whole
// command line is what a config file is for; what someone picking from a list
// wants to know is where it will start and whether it will start at all.
func agentHint(a config.Agent, argv []string, ready bool) string {
	short := append([]string{filepath.Base(argv[0])}, argv[1:]...)
	if !ready {
		return short[0] + " is not on PATH"
	}
	if a.Dir != "" {
		return a.Dir
	}
	return strings.Join(short, " ")
}

// HelpSection is one group of keybindings in the help overlay. Both frontends
// read this table, so neither can drift into describing a keymap that is not
// the one in leaderAction.
type HelpSection struct {
	Name string
	Rows [][2]string
}

func HelpSections(leader string) []HelpSection {
	return []HelpSection{
		{"panes", [][2]string{
			{"p", "command palette"},
			{"c o u g a s", "launch that agent"},
			{"b", "open a web page"},
			{`\  |`, "split beside"},
			{"-  _", "split below"},
			{"x", "close"},
			{"R", "restart what exited"},
		}},
		{"move", [][2]string{
			{"h j k l", "focus left/down/up/right"},
			{"tab", "next pane (shift+tab back)"},
			{"1 .. 9", "focus by number"},
			{"< >", "move it in the layout"},
		}},
		{"shape", [][2]string{
			{"H J K L", "grow that way"},
			{"space", "cycle the layout"},
			{"z", "zoom"},
			{"r", "rotate the split"},
			{"=", "even out the splits"},
			{"drag a border", "resize it"},
		}},
		{"talk to agents", [][2]string{
			{"m", "mark this pane"},
			{"M", "mark or unmark all"},
			{"enter", "prompt every marked pane"},
			{"alt+enter", "send without a return"},
		}},
		{"sessions", [][2]string{
			{"S", "new session"},
			{", .", "previous / next session"},
		}},
		{"panel", [][2]string{
			{"w", "show or hide the panel"},
			{"W", "tiles / activity / keys"},
			{"drag a tile", "drop it on an edge"},
			{"drag a chip", "open a tile there"},
		}},
		{"other", [][2]string{
			{"[", "read scrollback"},
			{leader, "send the leader to the pane"},
			{"q", "quit"},
		}},
	}
}
