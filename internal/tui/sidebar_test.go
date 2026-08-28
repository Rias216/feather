package tui

import (
	"strings"
	"testing"

	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/tiling"
)

// wide is a screen with room for the sidebar and two comfortable tiles, which
// is the only shape it appears in.
func wide(t *testing.T) *core.Session {
	t.Helper()
	s := newSession(t, 150, 30)
	s.Sidebar = true
	s.Relayout()
	return s
}

func TestTheSidebarNamesTheSessionAndItsTiles(t *testing.T) {
	s := wide(t)
	openEcho(t, s, "alpha", "HELLO")
	s.OnResize(tiling.Rect(0, 0, 150, 30))

	frame := render(s, 150, 30)
	for _, want := range []string{"TILES", "OPEN", "alpha", "tiles"} {
		if !strings.Contains(frame, want) {
			t.Errorf("the sidebar does not mention %q:\n%s", want, frame)
		}
	}
	// The panel and the tiles must not overlap, so the tiles have to stop
	// short of where the panel starts.
	rect := s.SidebarRect()
	if rect.Dx() == 0 {
		t.Fatal("the sidebar is not showing on a 150-column screen")
	}
	if s.TilesArea().Max.X != rect.Min.X {
		t.Errorf("the tiles run to %d, the panel starts at %d", s.TilesArea().Max.X, rect.Min.X)
	}
}

func TestTheSidebarsThreeFacesAllDrawSomething(t *testing.T) {
	s := wide(t)
	openEcho(t, s, "alpha", "HELLO")
	s.Log(core.Info, 0, "a thing happened")

	for _, tt := range []struct {
		tab  core.SideTab
		want string
	}{
		{core.SideTiles, "TILES"},
		{core.SideActivity, "a thing happened"},
		{core.SideKeys, "PANES"},
	} {
		s.SideTab = tt.tab
		frame := render(s, 150, 30)
		if !strings.Contains(frame, tt.want) {
			t.Errorf("the %s tab does not show %q:\n%s", tt.tab, tt.want, frame)
		}
	}
}

func TestBrowserSidebarHasGuide(t *testing.T) {
	s := newSession(t, 120, 30)
	s.Sidebar = true
	s.SideTab = core.SideBrowser
	s.Relayout()
	frame := render(s, 120, 30)
	if !strings.Contains(frame, "feather browser --help") {
		t.Fatal(frame)
	}
}

func TestTheSparklineFitsTheRoomItIsGiven(t *testing.T) {
	for _, tt := range []struct {
		name   string
		values []float64
		cells  int
	}{
		{"nothing to draw", nil, 8},
		{"one sample per cell", []float64{0, 0.5, 1}, 3},
		{"more samples than cells", make([]float64, 45), 10},
		{"no room at all", []float64{1}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := spark(tt.values, tt.cells)
			if n := len([]rune(got)); n != tt.cells {
				t.Errorf("spark drew %d cells, want %d: %q", n, tt.cells, got)
			}
		})
	}

	// The busiest sample must show as the tallest block, or the line says
	// nothing at all.
	if got := spark([]float64{0, 1}, 2); !strings.HasSuffix(got, "█") {
		t.Errorf("a full sample drew as %q", got)
	}
}
