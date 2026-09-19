package core

import (
	"image"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/tiling"
)

func newSession(t *testing.T, cols, rows int) *Session {
	t.Helper()
	s := NewSession(config.Defaults(), NewNotifier())
	t.Cleanup(s.Shutdown)
	s.OnResize(tiling.Rect(0, 0, cols, rows))
	return s
}

func open(t *testing.T, s *Session, label string, argv []string) tiling.ID {
	t.Helper()
	id, err := s.Open(Spec{Label: label, Argv: argv}, nil, nil)
	if err != nil {
		t.Fatalf("opening %s: %v", label, err)
	}
	return id
}

// waitFor polls until the condition holds, so tests never depend on how fast a
// child process gets going.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// ---------------------------------------------------------------------------
// The keymap
// ---------------------------------------------------------------------------

func TestEveryPaletteCommandHasALeaderKey(t *testing.T) {
	// The palette and the leader keymap are two doors onto one list. A command
	// that advertises a key the keymap does not honour is a lie in the help.
	for _, cmd := range Commands() {
		if cmd.Key == "" {
			continue
		}
		action, ok := leaderAction(cmd.Key)
		if !ok {
			t.Errorf("%q is advertised as %q but the keymap ignores it", cmd.Label, cmd.Key)
			continue
		}
		if action.Kind != cmd.Action.Kind {
			t.Errorf("%q runs %v from the palette but %v from the keyboard",
				cmd.Label, cmd.Action.Kind, action.Kind)
		}
	}
}

func TestLeaderKeymapCoversItsDocumentedKeys(t *testing.T) {
	for _, key := range []string{
		`\`, "|", "-", "_", "h", "j", "k", "l", "H", "J", "K", "L",
		"left", "down", "up", "right", "shift+left", "tab", "shift+tab",
		"<", ">", "1", "9", "z", "r", "=", "space", "x", "R", "m", "M",
		"p", "enter", "[", "?", "q",
	} {
		if _, ok := leaderAction(key); !ok {
			t.Errorf("the leader keymap has no entry for %q", key)
		}
	}
	if _, ok := leaderAction("~"); ok {
		t.Error("an unbound key should not resolve to an action")
	}
}

func TestLeaderPressedTwiceReachesThePane(t *testing.T) {
	s := newSession(t, 80, 24)
	open(t, s, "shell", shellArgv())

	leader := uv.KeyPressEvent{Code: 'b', Mod: uv.ModCtrl}
	s.OnKey(leader)
	if s.Mode != ModeLeader {
		t.Fatalf("mode is %v after the leader, want leader mode", s.Mode)
	}
	// Pressing it again sends it on rather than eating it, so a program that
	// wants the same chord is still reachable.
	s.OnKey(leader)
	if s.Mode != ModeNormal {
		t.Errorf("mode is %v, want back to normal", s.Mode)
	}
}

func TestLeaderKeyLaunchesTheAgentBoundToIt(t *testing.T) {
	s := newSession(t, 80, 24)
	open(t, s, "shell", shellArgv())

	s.Cfg.Agents = []config.Agent{{Name: "probe", Argv: echoArgv("probe"), Key: "e"}}
	s.OnKey(uv.KeyPressEvent{Code: 'b', Mod: uv.ModCtrl})
	s.OnKey(uv.KeyPressEvent{Code: 'e', Text: "e"})

	if len(s.Panes) != 2 {
		t.Fatalf("want 2 panes after launching, got %d", len(s.Panes))
	}
	if s.Focused().Spec.Label != "probe" {
		t.Errorf("focus is on %q, want the pane just opened", s.Focused().Spec.Label)
	}
}

// ---------------------------------------------------------------------------
// Panes and layout
// ---------------------------------------------------------------------------

func TestOpeningAndClosingKeepsTheLayoutWhole(t *testing.T) {
	s := newSession(t, 100, 30)
	first := open(t, s, "one", shellArgv())
	second := open(t, s, "two", shellArgv())
	third := open(t, s, "three", shellArgv())

	if got := len(s.Geom); got != 3 {
		t.Fatalf("want 3 tiles, got %d", got)
	}
	// Every tile is inside the area above the status bar, and none overlap it.
	for _, tile := range s.Geom {
		if !tile.Rect.In(s.TilesArea()) {
			t.Errorf("tile %v escapes the tiling area %v", tile.Rect, s.TilesArea())
		}
	}

	s.Close(second)
	if len(s.Panes) != 2 || len(s.Geom) != 2 {
		t.Fatalf("after closing: %d panes, %d tiles", len(s.Panes), len(s.Geom))
	}
	if s.Root.Contains(second) {
		t.Error("the closed pane is still in the tree")
	}
	if s.Focus != first && s.Focus != third {
		t.Errorf("focus landed on %d, which is not a surviving pane", s.Focus)
	}

	s.Close(s.Focus)
	s.Close(s.Focus)
	if !s.Quit {
		t.Error("closing the last pane should end the session")
	}
}

func TestClosingAPaneResizesTheRest(t *testing.T) {
	s := newSession(t, 100, 30)
	open(t, s, "one", shellArgv())
	second := open(t, s, "two", shellArgv())

	before, _ := s.Pane(second).Size()
	s.Close(s.Order()[0])
	waitFor(t, "the survivor to be widened", func() bool {
		after, _ := s.Pane(second).Size()
		return after > before
	})
}

func TestFocusMovesByDirection(t *testing.T) {
	s := newSession(t, 100, 30)
	left := open(t, s, "left", shellArgv())
	right := open(t, s, "right", shellArgv())

	s.SetFocus(left)
	s.Act(Action{Kind: ActFocus, Dir: tiling.Right})
	if s.Focus != right {
		t.Errorf("focus is %d, want the pane on the right", s.Focus)
	}
	s.Act(Action{Kind: ActFocus, Dir: tiling.Left})
	if s.Focus != left {
		t.Errorf("focus is %d, want the pane on the left", s.Focus)
	}
	// Walking off the edge leaves focus where it was.
	s.Act(Action{Kind: ActFocus, Dir: tiling.Left})
	if s.Focus != left {
		t.Errorf("focus wandered to %d at the edge", s.Focus)
	}
}

func TestCycleLayoutWalksThroughEveryArrangement(t *testing.T) {
	s := newSession(t, 120, 40)
	for _, name := range []string{"a", "b", "c"} {
		open(t, s, name, shellArgv())
	}

	want := []tiling.Layout{tiling.Columns, tiling.Rows, tiling.Grid, tiling.MainStack, tiling.Columns}
	for _, expected := range want {
		s.Act(Action{Kind: ActCycleLayout})
		if s.LayoutHint == nil || *s.LayoutHint != expected {
			t.Fatalf("cycled to %v, want %v", s.LayoutHint, expected)
		}
		if len(s.Geom) != 3 {
			t.Errorf("%v lost a tile: %d remain", expected, len(s.Geom))
		}
	}
}

func TestEditingTheLayoutForgetsItsName(t *testing.T) {
	s := newSession(t, 120, 40)
	open(t, s, "a", shellArgv())
	open(t, s, "b", shellArgv())

	s.Act(Action{Kind: ActCycleLayout})
	if s.LayoutHint == nil {
		t.Fatal("cycling should name the layout")
	}
	// Once a split has been resized by hand the name no longer describes it.
	s.Act(Action{Kind: ActResize, Dir: tiling.Right})
	if s.LayoutHint != nil {
		t.Errorf("layout is still called %v after a manual resize", s.LayoutHint)
	}
}

func TestZoomHidesTheOtherPanesAndComesBack(t *testing.T) {
	s := newSession(t, 100, 30)
	open(t, s, "a", shellArgv())
	open(t, s, "b", shellArgv())
	full := s.TilesArea()

	s.Act(Action{Kind: ActZoom})
	if len(s.Geom) != 1 || s.Geom[0].Rect != full {
		t.Fatalf("zoomed geometry is %v, want one tile covering %v", s.Geom, full)
	}
	s.Act(Action{Kind: ActZoom})
	if len(s.Geom) != 2 {
		t.Errorf("unzooming left %d tiles", len(s.Geom))
	}
}

func TestOpeningAPaneThatIsNotThereSaysSo(t *testing.T) {
	s := newSession(t, 80, 24)
	open(t, s, "shell", shellArgv())

	s.Act(Action{Kind: ActLaunch, Agent: "definitely-not-installed"})
	if s.Toast == nil || s.Toast.Level != Error {
		t.Fatalf("toast is %+v, want an error", s.Toast)
	}
	// The layout is left exactly as it was.
	if len(s.Panes) != 1 || len(s.Geom) != 1 {
		t.Errorf("a failed launch disturbed the layout: %d panes, %d tiles", len(s.Panes), len(s.Geom))
	}
}

// ---------------------------------------------------------------------------
// Talking to several agents at once
// ---------------------------------------------------------------------------

// hasLine reports whether any line of a pane is exactly want. Matching a whole
// line rather than a substring is what distinguishes a command that *ran* from
// one merely echoed back as it was typed: the echo carries a prompt in front of
// it, the output does not.
func hasLine(text, want string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == want {
			return true
		}
	}
	return false
}

func TestPromptGoesToEveryMarkedPane(t *testing.T) {
	// Wide enough that the echoed command does not wrap, which would split the
	// marker across two lines.
	s := newSession(t, 200, 30)
	open(t, s, "one", shellArgv())
	open(t, s, "two", shellArgv())

	// Wait for both shells to be listening before typing at them.
	for _, p := range s.Panes {
		pane := p
		waitFor(t, "a prompt in "+pane.Spec.Label, func() bool {
			cols, rows := pane.Size()
			return strings.TrimSpace(pane.Text(0, 0, rows-1, cols-1)) != ""
		})
	}

	s.Act(Action{Kind: ActMarkAll})
	if got := len(s.Targets()); got != 2 {
		t.Fatalf("%d targets marked, want 2", got)
	}

	s.Act(Action{Kind: ActPrompt})
	for _, r := range "echo feather-ok" {
		s.OnKey(uv.KeyPressEvent{Code: r, Text: string(r)})
	}
	s.OnKey(uv.KeyPressEvent{Code: uv.KeyEnter})

	for _, p := range s.Panes {
		pane := p
		deadline := time.Now().Add(15 * time.Second)
		ran := false
		for time.Now().Before(deadline) && !ran {
			cols, rows := pane.Size()
			ran = hasLine(pane.Text(0, 0, rows-1, cols-1), "feather-ok")
			if !ran {
				time.Sleep(20 * time.Millisecond)
			}
		}
		if !ran {
			for _, q := range s.Panes {
				cols, rows := q.Size()
				t.Logf("pane %s (%dx%d, marked=%v, running=%v):\n%s",
					q.Spec.Label, cols, rows, q.Marked, q.Running(), q.Text(0, 0, rows-1, cols-1))
			}
			t.Fatalf("the broadcast never ran in %s", pane.Spec.Label)
		}
	}
	if s.Mode != ModeNormal {
		t.Errorf("mode is %v after sending, want normal", s.Mode)
	}
	if len(s.History) != 1 || s.History[0] != "echo feather-ok" {
		t.Errorf("history is %v, want the line just sent", s.History)
	}
}

func TestPromptFallsBackToTheFocusedPane(t *testing.T) {
	s := newSession(t, 100, 30)
	open(t, s, "one", shellArgv())
	second := open(t, s, "two", shellArgv())

	// With nothing marked, a prompt is a message to whichever pane you are in.
	targets := s.Targets()
	if len(targets) != 1 || targets[0] != second {
		t.Errorf("targets are %v, want just the focused pane %d", targets, second)
	}
}

func TestMarkingTogglesAllAtOnce(t *testing.T) {
	s := newSession(t, 100, 30)
	open(t, s, "one", shellArgv())
	open(t, s, "two", shellArgv())

	s.Act(Action{Kind: ActMarkAll})
	if len(s.Marked()) != 2 {
		t.Fatalf("%d marked, want both", len(s.Marked()))
	}
	s.Act(Action{Kind: ActMarkAll})
	if len(s.Marked()) != 0 {
		t.Errorf("%d still marked, want none", len(s.Marked()))
	}
	s.Act(Action{Kind: ActMark})
	if len(s.Marked()) != 1 {
		t.Errorf("%d marked, want just the focused pane", len(s.Marked()))
	}
}

// ---------------------------------------------------------------------------
// Small pieces
// ---------------------------------------------------------------------------

func TestFuzzyMatchingPrefersPrefixesAndWordStarts(t *testing.T) {
	if _, ok := Score("opencode", "cl"); ok {
		t.Error("cl is not a subsequence of opencode and should not match")
	}
	if _, ok := Score("abc", "abcd"); ok {
		t.Error("a query longer than the label should not match")
	}
	if score, ok := Score("anything", ""); !ok || score != 0 {
		t.Errorf("an empty query should match everything at zero, got %d, %v", score, ok)
	}

	// A match at a word start beats the same letters buried mid-word.
	atStart, _ := Score("main-stack", "ms")
	buried, _ := Score("commits", "ms")
	if atStart <= buried {
		t.Errorf("word-start match scored %d, buried match %d", atStart, buried)
	}
}

func TestEditorEditsOnRuneBoundaries(t *testing.T) {
	e := NewEditor()
	for _, r := range "héllo wörld" {
		e.Insert(r)
	}
	if e.Cursor != len(e.Text) {
		t.Fatalf("cursor is %d, want the end at %d", e.Cursor, len(e.Text))
	}

	e.DeleteWord()
	if e.Text != "héllo " {
		t.Errorf("after deleting a word: %q", e.Text)
	}
	e.Backspace()
	e.Backspace()
	if e.Text != "héll" {
		t.Errorf("after two backspaces: %q", e.Text)
	}
	e.Left()
	e.Delete()
	if e.Text != "hél" {
		t.Errorf("after deleting forward: %q", e.Text)
	}
	e.DeleteToStart()
	if e.Text != "" || e.Cursor != 0 {
		t.Errorf("after clearing: %q at %d", e.Text, e.Cursor)
	}
}

func TestEditorWalksItsHistory(t *testing.T) {
	history := []string{"first", "second"}
	e := NewEditor()

	e.historyBack(history)
	if e.Text != "second" {
		t.Errorf("first step back gave %q, want the most recent", e.Text)
	}
	e.historyBack(history)
	if e.Text != "first" {
		t.Errorf("second step back gave %q", e.Text)
	}
	e.historyForward(history)
	if e.Text != "second" {
		t.Errorf("stepping forward gave %q", e.Text)
	}
	e.historyForward(history)
	if e.Text != "" {
		t.Errorf("walking off the end should leave an empty line, got %q", e.Text)
	}
}

func TestSelectionReadsInBothDirections(t *testing.T) {
	// Dragging up and to the left has to cover the same cells as dragging down
	// and to the right.
	forward := Selection{Anchor: Position{Row: 1, Col: 2}, Head: Position{Row: 3, Col: 4}}
	backward := Selection{Anchor: Position{Row: 3, Col: 4}, Head: Position{Row: 1, Col: 2}}
	for _, sel := range []Selection{forward, backward} {
		from, to := sel.Bounds()
		if from != (Position{Row: 1, Col: 2}) || to != (Position{Row: 3, Col: 4}) {
			t.Errorf("bounds are %v..%v", from, to)
		}
		if !sel.Contains(2, 0) || !sel.Contains(1, 2) || !sel.Contains(3, 4) {
			t.Error("a cell inside the selection reads as outside it")
		}
		if sel.Contains(1, 1) || sel.Contains(3, 5) {
			t.Error("a cell outside the selection reads as inside it")
		}
	}
	if !(Selection{}).IsEmpty() {
		t.Error("a selection that never moved is empty")
	}
}

func TestGrabbingAnEdgeOnlyCatchesTheFrame(t *testing.T) {
	r := tiling.Rect(10, 5, 20, 10)
	cases := []struct {
		x, y int
		want tiling.Dir
		ok   bool
	}{
		{10, 8, tiling.Left, true},
		{29, 8, tiling.Right, true},
		{15, 5, tiling.Up, true},
		{15, 14, tiling.Down, true},
		{15, 8, 0, false},
	}
	for _, c := range cases {
		got, ok := grabEdge(r, c.x, c.y)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("grabEdge(%d,%d) = %v,%v; want %v,%v", c.x, c.y, got, ok, c.want, c.ok)
		}
	}
	// A tile with no room for a frame has no edges to grab.
	if _, ok := grabEdge(tiling.Rect(0, 0, 1, 1), 0, 0); ok {
		t.Error("a one-cell tile should have no grabbable edge")
	}
}

func TestSuccessorPrefersTheNextPane(t *testing.T) {
	order := []tiling.ID{1, 2, 3}
	if got := successor(order, 2); got != 3 {
		t.Errorf("successor of the middle pane is %d, want 3", got)
	}
	// The last pane hands focus back rather than off the end.
	if got := successor(order, 3); got != 2 {
		t.Errorf("successor of the last pane is %d, want 2", got)
	}
	if got := successor([]tiling.ID{1}, 1); got != 0 {
		t.Errorf("a lone pane has no successor, got %d", got)
	}
}

func TestInnerLeavesRoomForTheFrame(t *testing.T) {
	s := NewSession(config.Defaults(), NewNotifier())
	outer := tiling.Rect(4, 2, 20, 10)

	inner := s.Inner(outer)
	if inner.Dx() != 18 || inner.Dy() != 8 {
		t.Errorf("inner is %v, want one cell of frame on every side", inner)
	}
	if !inner.In(outer) {
		t.Errorf("inner %v escapes %v", inner, outer)
	}

	// With no frame configured, the content gets the whole tile.
	s.Cfg.Border = config.BorderNone
	if got := s.Inner(outer); got != outer {
		t.Errorf("borderless inner is %v, want the whole tile", got)
	}
	// A tile too small for a frame yields nothing rather than a negative size.
	s.Cfg.Border = config.BorderRounded
	if got := s.Inner(tiling.Rect(0, 0, 1, 1)); got.Dx() != 0 || got.Dy() != 0 {
		t.Errorf("a one-cell tile gave inner %v", got)
	}
}

func TestTilesAreaLeavesRoomForTheStatusBar(t *testing.T) {
	s := NewSession(config.Defaults(), NewNotifier())
	s.OnResize(tiling.Rect(0, 0, 80, 24))
	if got := s.TilesArea(); got != (image.Rect(0, 0, 80, 23)) {
		t.Errorf("tiles area is %v, want one row shorter than the screen", got)
	}
}

// ---------------------------------------------------------------------------
// First run
// ---------------------------------------------------------------------------

func TestWelcomeListsAgentsAndWhetherTheyAreInstalled(t *testing.T) {
	s := newSession(t, 80, 24)

	// One that exists and one that certainly does not, so both branches show.
	s.Cfg.Agents = []config.Agent{
		{Name: "here", Argv: shellArgv(), Icon: "◆", Key: "h"},
		{Name: "absent", Argv: []string{"definitely-not-installed"}, Icon: "◇"},
	}

	agents := s.WelcomeAgents()
	if len(agents) != 2 {
		t.Fatalf("want a row per agent, got %d", len(agents))
	}
	if !agents[0].Found || agents[0].Name != "here" {
		t.Errorf("%+v should have been found", agents[0])
	}
	if agents[1].Found {
		t.Errorf("%+v should not have been found", agents[1])
	}

	// The keys it teaches all have to be real ones.
	for _, pair := range s.WelcomeKeys() {
		combo := strings.TrimPrefix(pair[0], s.Cfg.Leader+" ")
		if combo == pair[0] {
			t.Errorf("%q does not start with the leader", pair[0])
			continue
		}
		if _, ok := leaderAction(combo); !ok {
			t.Errorf("the welcome screen teaches %q, which the keymap does not bind", combo)
		}
	}
}

func TestWelcomeIsDismissedByAnyKey(t *testing.T) {
	s := newSession(t, 80, 24)
	open(t, s, "shell", shellArgv())

	s.Act(Action{Kind: ActWelcome})
	if s.Mode != ModeWelcome || !s.Mode.IsOverlay() {
		t.Fatalf("mode is %v, want an overlay", s.Mode)
	}

	s.OnKey(uv.KeyPressEvent{Code: uv.KeyEscape})
	if s.Mode != ModeNormal {
		t.Errorf("esc left the mode at %v", s.Mode)
	}

	// Enter also dismisses it, and is the only key that does anything else.
	s.Act(Action{Kind: ActWelcome})
	s.OnKey(uv.KeyPressEvent{Code: 'x', Text: "x"})
	if s.Mode != ModeNormal {
		t.Errorf("an ordinary key left the mode at %v", s.Mode)
	}
}

func TestWelcomeIsReachableFromThePalette(t *testing.T) {
	s := newSession(t, 80, 24)
	open(t, s, "shell", shellArgv())

	// It is a first-run screen, but nobody should have to reinstall to see it.
	found := false
	for _, item := range s.PaletteItems() {
		if item.Action.Kind == ActWelcome {
			found = true
		}
	}
	if !found {
		t.Error("the palette offers no way back to the introduction")
	}
}

// ---------------------------------------------------------------------------
// Missing agents
// ---------------------------------------------------------------------------

func TestPresetOpensWhatItCanAndSaysWhatItCannot(t *testing.T) {
	s := newSession(t, 120, 30)
	s.Cfg.Agents = []config.Agent{
		{Name: "here", Argv: shellArgv()},
		{Name: "absent", Argv: []string{"definitely-not-installed"}},
	}
	s.Cfg.Presets = []config.Preset{
		{Name: "mixed", Layout: tiling.Columns, Panes: []string{"here", "absent", "here"}},
	}

	// One uninstalled agent should cost you that pane, not the whole layout.
	if err := s.OpenPreset("mixed"); err != nil {
		t.Fatalf("a partially available preset should still open: %v", err)
	}
	if len(s.Panes) != 2 {
		t.Errorf("opened %d panes, want the 2 that were available", len(s.Panes))
	}
	if s.Toast == nil || !strings.Contains(s.Toast.Text, "absent") {
		t.Errorf("toast is %+v, want it to name what was skipped", s.Toast)
	}
}

func TestPresetWithNothingAvailableLeavesTheLayoutAlone(t *testing.T) {
	s := newSession(t, 120, 30)
	open(t, s, "keep", shellArgv())
	before := s.Panes[0]

	s.Cfg.Agents = []config.Agent{{Name: "absent", Argv: []string{"definitely-not-installed"}}}
	s.Cfg.Presets = []config.Preset{
		{Name: "hopeless", Layout: tiling.Columns, Panes: []string{"absent"}},
	}

	// Nothing to switch to means nothing gets torn down.
	if err := s.OpenPreset("hopeless"); err == nil {
		t.Fatal("a preset with nothing available should fail")
	}
	if len(s.Panes) != 1 || s.Panes[0] != before {
		t.Error("the failed preset disturbed the running layout")
	}
	if !s.Panes[0].Running() {
		t.Error("the surviving pane was killed")
	}
}

func TestDividerDragMovesBothWays(t *testing.T) {
	widthOf := func(s *Session, id tiling.ID) int {
		for _, tile := range s.Geom {
			if tile.Pane == id {
				return tile.Rect.Dx()
			}
		}
		return -1
	}

	t.Run("columns", func(t *testing.T) {
		s := newSession(t, 120, 40)
		s.Sidebar, s.Rail = false, false
		s.Panes = []*Pane{{ID: 1}, {ID: 2}}
		s.Root = tiling.Leaf(1)
		s.Root.Split(1, 2, tiling.Horizontal)
		s.Focus = 1
		s.Relayout()

		balanced := widthOf(s, 1)
		midY := s.TilesArea().Min.Y + s.TilesArea().Dy()/2

		// Dragging the right edge right grows the tile.
		s.BeginDrag(1, tiling.Right)
		s.DragTo(s.TilesArea().Max.X, midY)
		s.EndDrag()
		if grown := widthOf(s, 1); grown <= balanced {
			t.Fatalf("dragging right did not grow: %d -> %d", balanced, grown)
		}

		// Dragging it back left has to shrink it again. This used to be a
		// no-op: the shrink path asked the tree for a negative share of the
		// wrong neighbour, which the tree always declined.
		s.BeginDrag(1, tiling.Right)
		s.DragTo(s.TilesArea().Min.X, midY)
		s.EndDrag()
		if shrunk := widthOf(s, 1); shrunk >= widthOf(s, 2) {
			t.Fatalf("dragging left did not shrink: pane 1 is %d wide, pane 2 is %d", shrunk, widthOf(s, 2))
		}
	})

	t.Run("rows", func(t *testing.T) {
		s := newSession(t, 120, 40)
		s.Sidebar, s.Rail = false, false
		s.Panes = []*Pane{{ID: 1}, {ID: 2}}
		s.Root = tiling.Leaf(1)
		s.Root.Split(1, 2, tiling.Vertical)
		s.Focus = 1
		s.Relayout()

		heightOf := func(id tiling.ID) int {
			for _, tile := range s.Geom {
				if tile.Pane == id {
					return tile.Rect.Dy()
				}
			}
			return -1
		}
		balanced := heightOf(1)
		midX := s.TilesArea().Min.X + s.TilesArea().Dx()/2

		s.BeginDrag(1, tiling.Down)
		s.DragTo(midX, s.TilesArea().Max.Y)
		s.EndDrag()
		if grown := heightOf(1); grown <= balanced {
			t.Fatalf("dragging down did not grow: %d -> %d", balanced, grown)
		}

		s.BeginDrag(1, tiling.Down)
		s.DragTo(midX, s.TilesArea().Min.Y)
		s.EndDrag()
		if shrunk := heightOf(1); shrunk >= heightOf(2) {
			t.Fatalf("dragging up did not shrink: pane 1 is %d tall, pane 2 is %d", shrunk, heightOf(2))
		}
	})
}
