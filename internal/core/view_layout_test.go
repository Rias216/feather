package core

import (
	"image"
	"path/filepath"
	"testing"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/tiling"
)

func TestViewLayoutReservesContentInsets(t *testing.T) {
	s := NewSession(config.Defaults(), NewNotifier())
	t.Cleanup(s.Shutdown)
	s.ViewLayout = &ViewLayout{Left: 2, Top: 4, Right: 2, Bottom: 1}
	outer := tiling.Rect(7, 3, 42, 20)
	want := tiling.Rect(9, 7, 38, 15)
	for _, border := range []config.BorderStyle{config.BorderRounded, config.BorderNone} {
		s.Cfg.Border = border
		if got := s.Inner(outer); got != want {
			t.Errorf("border %v inner = %v, want %v", border, got, want)
		}
	}
	for _, outer := range []image.Rectangle{tiling.Rect(5, 8, 1, 1), tiling.Rect(2, 4, 3, 2)} {
		inner := s.Inner(outer)
		if !inner.In(outer) || inner.Dx() < 1 || inner.Dy() < 1 {
			t.Errorf("small card %v has invalid content %v", outer, inner)
		}
	}
}

func TestViewLayoutUsesExternalStatusAndSingleRail(t *testing.T) {
	w := newSessions(t, 200, 50)
	s := w.Active()
	s.Rail, s.Sidebar = true, true
	s.ViewLayout = &ViewLayout{AlwaysRail: true}
	s.Relayout()
	if s.RailWidth() == 0 {
		t.Fatal("desktop rail is hidden for one session")
	}
	for name, area := range map[string]image.Rectangle{
		"tiles": s.TilesArea(), "rail": s.RailRect(), "sidebar": s.SidebarRect(),
	} {
		if area.Min.Y != s.Area.Min.Y || area.Max.Y != s.Area.Max.Y {
			t.Errorf("%s reserves an internal status row: %v", name, area)
		}
	}
	s.ViewLayout = nil
	if s.RailWidth() != 0 || s.TilesArea().Max.Y != s.Area.Max.Y-1 {
		t.Fatal("terminal chrome did not keep its original geometry")
	}
}

func TestViewLayoutSidebarRemainsReachable(t *testing.T) {
	w := newSessions(t, 80, 40)
	s := w.Active()
	s.ViewLayout = &ViewLayout{PanelGap: 2}
	s.Sidebar = true
	for _, cols := range []int{80, 96, 120, 200} {
		s.OnResize(tiling.Rect(0, 0, cols, 40))
		for _, tab := range []SideTab{SideTiles, SideBrowser, SideActivity, SideKeys} {
			s.SideTab = tab
			s.Relayout()
			panel, tiles := s.SidebarRect(), s.TilesArea()
			if panel.Dx() < 24 || panel.Max.X != cols || tiles.Max.X+s.panelGap() != panel.Min.X {
				t.Fatalf("%v at %d columns: sidebar %v, tiles %v", tab, cols, panel, tiles)
			}
			s.ToggleSidebar()
			if s.SidebarWidth() != 0 {
				t.Fatal("collapsed sidebar remains visible")
			}
			s.ToggleSidebar()
			if s.SidebarRect() != panel {
				t.Fatal("reopening sidebar changed its geometry")
			}
		}
	}
	s.SideTab = SideTiles
	s.Cfg.Sidebar.Width = 120
	if s.SidebarWidth() != 200-minTiles {
		t.Fatal("desktop sidebar lost its wider configured size")
	}
	s.ViewLayout = nil
	s.OnResize(tiling.Rect(0, 0, 80, 40))
	if s.SidebarWidth() != 0 {
		t.Fatal("terminal mode lost its minimum workspace")
	}
}

func TestNewSessionInheritsViewLayoutBeforeOpening(t *testing.T) {
	w := newSessions(t, 200, 50)
	first := w.Active()
	first.ViewLayout = &ViewLayout{Left: 2, Top: 4, Right: 2, Bottom: 1, AlwaysRail: true, PanelGap: 2, RailCols: 22}
	first.Cfg.Shell = []string{filepath.Join(t.TempDir(), "missing-shell")}
	second := w.New()
	if second.ViewLayout == nil || *second.ViewLayout != *first.ViewLayout {
		t.Fatalf("inherited layout = %+v", second.ViewLayout)
	}
	if second.ViewLayout == first.ViewLayout {
		t.Fatal("sessions share a mutable view layout")
	}
	if second.Inner(second.TilesArea()).Min.Y != first.Area.Min.Y+4 {
		t.Fatal("new session did not reserve its header")
	}
}

func TestViewLayoutPanelGuttersFollowVisiblePanels(t *testing.T) {
	w := newSessions(t, 200, 50)
	s := w.Active()
	s.Cfg.Sidebar.Width = 50
	s.ViewLayout = &ViewLayout{AlwaysRail: true, PanelGap: 2, RailCols: 22}
	for _, tc := range []struct {
		name          string
		rail, sidebar bool
		left, right   int
	}{
		{"both", true, true, 24, 148},
		{"rail", true, false, 24, 200},
		{"sidebar", false, true, 0, 148},
		{"neither", false, false, 0, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.Rail, s.Sidebar = tc.rail, tc.sidebar
			s.Relayout()
			area := s.TilesArea()
			if area != image.Rect(tc.left, 0, tc.right, 50) {
				t.Fatalf("tile area = %v", area)
			}
			if tc.rail && s.RailRect() != image.Rect(0, 0, 22, 50) {
				t.Fatalf("rail rectangle includes its gutter: %v", s.RailRect())
			}
			if tc.sidebar && s.SidebarRect() != image.Rect(150, 0, 200, 50) {
				t.Fatalf("sidebar rectangle includes its gutter: %v", s.SidebarRect())
			}
		})
	}
}

func TestViewLayoutRailReservesPanelsAndGutters(t *testing.T) {
	w := newSessions(t, 160, 50)
	s := w.Active()
	s.Rail, s.Sidebar = true, true
	s.Cfg.Sidebar.Width = 50
	s.ViewLayout = &ViewLayout{AlwaysRail: true, PanelGap: 2, RailCols: 22}
	if s.RailWidth() != 22 || s.TilesArea().Dx() != minTiles {
		t.Fatalf("threshold layout: rail %d, tiles %v", s.RailWidth(), s.TilesArea())
	}
	s.OnResize(tiling.Rect(0, 0, 159, 50))
	if s.RailWidth() != 0 || s.TilesArea().Min.X != 0 {
		t.Fatalf("narrow rail left reserved space: rail %d, tiles %v", s.RailWidth(), s.TilesArea())
	}
	for _, tab := range []SideTab{SideTiles, SideBrowser} {
		s.SideTab = tab
		for cols := 0; cols <= 260; cols++ {
			s.OnResize(tiling.Rect(3, 2, cols, 30))
			area := s.TilesArea()
			if area.Dx() < 0 || area.Min.X < s.Area.Min.X || area.Max.X > s.Area.Max.X {
				t.Fatalf("tab %v at %d columns has invalid tile bounds %v in %v", tab, cols, area, s.Area)
			}
			if s.RailWidth() > 0 && area.Dx() < minTiles {
				t.Fatalf("visible rail left only %d tile columns", area.Dx())
			}
		}
	}
}

func TestViewLayoutKeepsTerminalRailWidth(t *testing.T) {
	w := newSessions(t, 200, 50)
	w.Active().Cfg.Shell = []string{filepath.Join(t.TempDir(), "missing-shell")}
	s := w.New()
	s.Rail, s.Sidebar = true, true
	s.Cfg.Sidebar.Width = 50
	if s.RailWidth() != 17 || s.TilesArea() != image.Rect(17, 0, 150, 49) {
		t.Fatalf("terminal panel geometry changed: rail %d, tiles %v", s.RailWidth(), s.TilesArea())
	}
}

func TestViewLayoutGuttersStayOutsideTileHits(t *testing.T) {
	w := newSessions(t, 200, 50)
	s := w.Active()
	s.Rail, s.Sidebar = true, true
	s.Cfg.Sidebar.Width = 50
	s.ViewLayout = &ViewLayout{AlwaysRail: true, PanelGap: 2, RailCols: 22}
	s.Panes = []*Pane{{ID: 1}}
	s.Root = tiling.Leaf(1)
	s.Relayout()
	area := s.TilesArea()
	for _, x := range []int{s.RailRect().Max.X, area.Min.X - 1, area.Max.X, s.SidebarRect().Min.X - 1} {
		if _, _, ok := s.tileAt(x, 10); ok {
			t.Errorf("gutter column %d belongs to a tile", x)
		}
	}
	for _, x := range []int{area.Min.X, area.Max.X - 1} {
		if id, _, ok := s.tileAt(x, 10); !ok || id != 1 {
			t.Errorf("tile column %d has no tile hit", x)
		}
	}
}
