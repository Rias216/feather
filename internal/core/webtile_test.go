package core

import (
	"github.com/Rias216/feather/internal/tiling"
	"image"
	"testing"
)

func TestTheBrowserIsReachableEverywhereAnAgentIs(t *testing.T) {
	s := newSession(t, 120, 30)

	spec, err := s.SpecFor(BrowserAgent)
	if err != nil {
		t.Fatalf("the browser is not a name the session knows: %v", err)
	}
	if spec.Kind != KindBrowser {
		t.Error("SpecFor gave back something that is not a browser")
	}

	found := false
	for _, item := range s.PaletteItems() {
		if item.Label == BrowserAgent && item.Action.Kind == ActBrowser {
			found = true
		}
	}
	if !found {
		t.Error("the palette does not offer a browser tile")
	}
	if action, ok := leaderAction("b"); !ok || action.Kind != ActBrowser {
		t.Error("the leader key for a browser tile is not bound")
	}
}

// ---------------------------------------------------------------------------
// The sidebar
// ---------------------------------------------------------------------------

func TestTheSidebarTakesColumnsFromTheTiles(t *testing.T) {
	s := newSession(t, 160, 30)
	s.Sidebar = true
	s.Relayout()

	width := s.Cfg.Sidebar.Width
	if got := s.SidebarWidth(); got != width {
		t.Fatalf("the sidebar is %d columns, want %d", got, width)
	}
	tiles := s.TilesArea()
	if tiles.Max.X != 160-width {
		t.Errorf("the tiles run to %d, want %d", tiles.Max.X, 160-width)
	}
	if tiles.Max.Y != 29 {
		t.Errorf("the tiles run to row %d, want one above the status bar", tiles.Max.Y)
	}
	rect := s.SidebarRect()
	if rect.Min.X != tiles.Max.X || rect.Max.X != 160 {
		t.Errorf("the sidebar sits at %v, want it flush against the right edge", rect)
	}
	if rect.Dy() != tiles.Dy() {
		t.Errorf("the sidebar is %d rows, the tiles are %d", rect.Dy(), tiles.Dy())
	}
}

func TestANarrowScreenKeepsItsTiles(t *testing.T) {
	// A config that asks for a sidebar must not ruin an eighty-column terminal.
	s := newSession(t, 80, 24)
	s.Sidebar = true
	s.Relayout()

	if got := s.SidebarWidth(); got != 0 {
		t.Errorf("the sidebar took %d columns from an 80-column screen", got)
	}
	if s.SidebarRect() != (image.Rectangle{}) {
		t.Error("the sidebar was given a rectangle it cannot fit in")
	}
	if s.TilesArea().Max.X != 80 {
		t.Error("the tiles lost room to a sidebar that is not showing")
	}
}

func TestTheLogCollapsesARepeatedLine(t *testing.T) {
	s := newSession(t, 160, 30)
	s.Events = nil
	for range 5 {
		s.Log(Info, 0, "the same thing")
	}
	if len(s.Events) != 1 {
		t.Errorf("five identical lines became %d entries", len(s.Events))
	}
	s.Log(Info, 0, "something else")
	if len(s.Events) != 2 {
		t.Errorf("a different line did not get its own entry: %d", len(s.Events))
	}
}

// ---------------------------------------------------------------------------
// Rearranging
// ---------------------------------------------------------------------------

func TestDroppingATileOnAnEdgeMovesIt(t *testing.T) {
	s := newSession(t, 160, 30)
	first := open(t, s, "alpha", shellArgv())
	second := open(t, s, "beta", shellArgv())

	if !s.MoveTile(second, first, tiling.Left) {
		t.Fatal("the move was declined")
	}
	order := s.Order()
	if len(order) != 2 || order[0] != second {
		t.Errorf("order is %v, want the moved tile first", order)
	}
	if s.Focus != second {
		t.Error("focus did not follow the tile that was dragged")
	}
}

func TestATileCannotBeDroppedOnItself(t *testing.T) {
	s := newSession(t, 160, 30)
	first := open(t, s, "alpha", shellArgv())
	open(t, s, "beta", shellArgv())

	if s.MoveTile(first, first, tiling.Right) {
		t.Error("a tile was moved onto itself")
	}
	if s.MoveTile(first, 999, tiling.Right) {
		t.Error("a tile was moved onto one that does not exist")
	}
}

func TestOpenAtPutsANewTileWhereItWasDropped(t *testing.T) {
	s := newSession(t, 160, 30)
	first := open(t, s, "alpha", shellArgv())

	id, err := s.OpenAt(Spec{Label: "beta", Argv: shellArgv()}, nil, first, tiling.Left)
	if err != nil {
		t.Fatalf("opening: %v", err)
	}
	order := s.Order()
	if len(order) != 2 || order[0] != id {
		t.Errorf("order is %v, want the new tile on the left", order)
	}
	left, _ := s.RectOf(id)
	right, _ := s.RectOf(first)
	if left.Min.X >= right.Min.X {
		t.Errorf("the new tile is at %v, the old one at %v", left, right)
	}
}

func TestBrowserNeverCreatesTile(t *testing.T) {
	s := newSession(t, 160, 30)
	id := open(t, s, "agent", shellArgv())
	s.Pane(id).Marked = true
	got, e := s.OpenBrowser("about:blank", nil)
	if e != nil {
		t.Fatal(e)
	}
	if got != id || len(s.Panes) != 1 || len(s.Order()) != 1 || len(s.Marked()) != 1 || len(s.Targets()) != 1 {
		t.Fatal("browser entered terminal layout")
	}
	if s.SideTab != SideBrowser || !s.Sidebar {
		t.Fatal("browser sidebar closed")
	}
}
func TestBrowserRequiresAgent(t *testing.T) {
	s := newSession(t, 80, 24)
	if _, e := s.OpenBrowser("", nil); e == nil {
		t.Fatal("accepted missing owner")
	}
	if len(s.Panes) != 0 || s.SidebarWidth() == 0 {
		t.Fatal("missing empty sidebar")
	}
}

func TestBrowserWidthKeepsTerminalRoom(t *testing.T) {
	s := newSession(t, 200, 30)
	s.Sidebar, s.SideTab = true, SideBrowser
	if got := s.SidebarWidth(); got != 130 {
		t.Fatalf("default browser width = %d", got)
	}
	s.BrowserWidth = 110
	if got := s.SidebarWidth(); got != 110 {
		t.Fatalf("custom browser width = %d", got)
	}
	s.SideTab = SideTiles
	if got := s.SidebarWidth(); got != s.Cfg.Sidebar.Width {
		t.Fatalf("ordinary sidebar width = %d", got)
	}
	s.SideTab = SideBrowser
	s.Area = image.Rect(0, 0, 80, 30)
	if got := s.SidebarWidth(); got != 56 {
		t.Fatalf("narrow browser width = %d", got)
	}
	s.Area = image.Rect(0, 0, 30, 30)
	if got := s.SidebarWidth(); got != 0 {
		t.Fatalf("tiny browser width = %d", got)
	}
}
