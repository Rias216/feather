package gui

import (
	"encoding/json"
	"image"
	"math"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/tiling"
)

func TestOverviewGeometryPreservesSessions(t *testing.T) {
	b := benchmarkBridge(t)
	first := b.session()
	first.Cfg.Shell = []string{filepath.Join(t.TempDir(), "missing-shell")}
	second := b.sessions.New()
	second.Area = first.Area
	second.Panes = []*core.Pane{{ID: 2001, Generation: 1, Spec: core.Spec{Label: "other"}}}
	second.Root = tiling.Leaf(2001)
	second.Focus = 2001
	second.Relayout()
	b.sessions.Select(0)
	first.Zoom = true
	first.Relayout()
	first.Pane(1002).Marked = true
	geometry := append([]tiling.Tile(nil), first.Geom...)
	weights := append([]float64(nil), first.Root.Weights...)
	before := b.state()
	for range 3 {
		out := b.state()
		if len(out.Panes) != 1 || len(out.Overview) != 2 || len(out.Overview[0].Panes) != 4 || len(out.Overview[1].Panes) != 1 {
			t.Fatalf("overview omitted tiles: %+v", out.Overview)
		}
		if !reflect.DeepEqual(out.Terminals, before.Terminals) || !reflect.DeepEqual(first.Geom, geometry) || !reflect.DeepEqual(first.Root.Weights, weights) {
			t.Fatal("snapshot changed terminal dimensions or layout")
		}
		if !first.Zoom || first.Focus != 1001 || !first.Pane(1002).Marked || b.sessions.Index() != 0 || second.Focus != 2001 {
			t.Fatal("snapshot changed session state")
		}
		for i, session := range b.sessions.All() {
			want := session.Root.Geometry(session.TilesArea(), session.Cfg.Gap)
			for j, pane := range out.Overview[i].Panes {
				if pane.ID != int(want[j].Pane) || image.Rect(pane.X, pane.Y, pane.X+pane.W, pane.Y+pane.H) != want[j].Rect {
					t.Fatalf("overview geometry = %+v, want %+v", pane, want[j])
				}
			}
		}
	}
}

func TestReviewTabPreservesEveryTerminal(t *testing.T) {
	b := benchmarkBridge(t)
	s := b.session()
	s.Sidebar = true
	s.SideTab = core.SideTiles
	s.Relayout()
	before := append([]tiling.Tile(nil), s.Geom...)
	for _, tab := range []string{"review", "tiles", "review"} {
		b.apply(inbound{T: "side", Tab: tab})
		if s.SideTab.String() != tab || !reflect.DeepEqual(s.Geom, before) {
			t.Fatalf("tab %s changed terminal layout or failed to open: %s, %+v", tab, s.SideTab, s.Geom)
		}
	}
}

func TestBridgeChromeMetricsReserveGridAndCardSpace(t *testing.T) {
	b := benchmarkBridge(t)
	b.session().Rail = true
	b.started = make(chan struct{})
	metric := inbound{
		T: "hello", CellW: 8.25, CellH: 17.5, PixelW: 1560, PixelH: 900,
		TopInset: 54, BottomInset: 44, TitleHeight: 48, ContentPadding: 14,
	}
	data, err := json.Marshal(metric)
	if err != nil {
		t.Fatal(err)
	}
	b.onMessage(nil, string(data), nil)
	b.resize()
	s := b.session()
	pad := s.Cfg.GUI.Padding
	want := tiling.Rect(0, 0,
		int(float64(metric.PixelW-pad*2)/metric.CellW),
		int(float64(metric.PixelH-pad*2-metric.TopInset-metric.BottomInset)/metric.CellH))
	if s.Area != want {
		t.Fatalf("grid = %v, want %v", s.Area, want)
	}
	if s.TilesArea().Max.Y != s.Area.Max.Y || s.RailWidth() == 0 {
		t.Fatal("desktop chrome reserved the wrong grid space")
	}
	state := b.state()
	if state.TopInset != 54 || state.BottomInset != 44 || state.TitleHeight != 48 || state.ContentPadding != 14 {
		t.Fatalf("chrome state = %+v", state)
	}
	area := s.TilesArea()
	if state.TileArea != (rectOut{X: area.Min.X, Y: area.Min.Y, W: area.Dx(), H: area.Dy()}) {
		t.Fatalf("tile area state = %+v, want %v", state.TileArea, area)
	}
	gap := int(math.Ceil(float64(pad) / metric.CellW))
	if s.RailWidth() != 22 || area.Min.X-s.RailRect().Max.X != gap || s.SidebarRect().Min.X-area.Max.X != gap {
		t.Fatalf("panel gutters: rail %v, tiles %v, sidebar %v", s.RailRect(), area, s.SidebarRect())
	}
	for _, p := range state.Panes {
		card := image.Rect(p.X, p.Y, p.X+p.W, p.Y+p.H)
		if !card.In(area) {
			t.Errorf("pane %d escapes tile area %v", p.ID, area)
		}
		left, top := float64(p.IX-p.X)*metric.CellW, float64(p.IY-p.Y)*metric.CellH
		if left < 14 || left >= 14+metric.CellW || top < 62 || top >= 62+metric.CellH {
			t.Errorf("pane %d content inset = %.2f, %.2f", p.ID, left, top)
		}
		cols, rows := s.Pane(tiling.ID(p.ID)).Size()
		if p.IW != cols || p.IH != rows {
			t.Errorf("pane %d content %dx%d differs from PTY %dx%d", p.ID, p.IW, p.IH, cols, rows)
		}
		if !image.Rect(p.IX, p.IY, p.IX+p.IW, p.IY+p.IH).In(card) {
			t.Errorf("pane %d content escapes its card", p.ID)
		}
	}
	for _, divider := range state.Dividers {
		if !image.Rect(divider.X, divider.Y, divider.X+divider.W, divider.Y+divider.H).In(area) {
			t.Errorf("divider %+v escapes tile area %v", divider, area)
		}
	}
}

func TestBridgeChromeResizeKeepsEverySessionAligned(t *testing.T) {
	b := benchmarkBridge(t)
	b.pixelW, b.pixelH = 1544, 870
	b.topInset, b.bottomInset = 54, 44
	b.titleHeight, b.contentPadding = 48, 14
	b.resize()
	first := b.session()
	first.Cfg.Shell = []string{filepath.Join(t.TempDir(), "missing-shell")}
	second := b.sessions.New()
	id := tiling.ID(2001)
	second.Panes = []*core.Pane{{ID: id, Generation: 1, Spec: core.Spec{Label: "shell"}}}
	second.Root = tiling.Leaf(id)
	second.Focus = id
	second.Relayout()
	b.cellW, b.cellH = 9.5, 19
	b.pixelW, b.pixelH = 1700, 960
	b.resize()
	for _, s := range b.sessions.All() {
		if s.ViewLayout == nil || s.ViewLayout.Top != int(math.Ceil(62/b.cellH)) {
			t.Fatalf("session %s layout = %+v", s.Name, s.ViewLayout)
		}
		if s.ViewLayout.RailCols != 22 || s.ViewLayout.PanelGap != int(math.Ceil(float64(s.Cfg.GUI.Padding)/b.cellW)) {
			t.Fatalf("session %s panel layout = %+v", s.Name, s.ViewLayout)
		}
		for _, tile := range s.Geom {
			inner := s.Inner(tile.Rect)
			cols, rows := s.Pane(tile.Pane).Size()
			if cols != inner.Dx() || rows != inner.Dy() {
				t.Errorf("session %s pane %d is %dx%d, want %v", s.Name, tile.Pane, cols, rows, inner)
			}
		}
	}
}

func TestBridgeChromeChangeRelayoutsAnUnchangedGrid(t *testing.T) {
	b := benchmarkBridge(t)
	b.pixelW, b.pixelH = 1544, 870
	b.topInset, b.bottomInset = 54, 44
	b.titleHeight, b.contentPadding = 48, 14
	b.resize()
	area := b.session().Area
	_, before := b.session().Pane(1001).Size()
	b.titleHeight = 70
	b.resize()
	_, after := b.session().Pane(1001).Size()
	if b.session().Area != area || after >= before {
		t.Fatalf("header change: area %v, rows %d -> %d", b.session().Area, before, after)
	}
}

func TestBridgeMetricsWithoutChromeKeepLegacyGeometry(t *testing.T) {
	b := benchmarkBridge(t)
	b.pixelW, b.pixelH = 1200, 800
	b.resize()
	s := b.session()
	pad := s.Cfg.GUI.Padding
	if s.ViewLayout != nil || s.Area.Dy() != (800-pad*2)/17 || s.TilesArea().Max.Y != s.Area.Max.Y-1 {
		t.Fatalf("legacy metrics changed geometry: %v, %+v", s.Area, s.ViewLayout)
	}
	before := s.Area
	b.pixelW, b.pixelH = 0, 0
	b.resize()
	if s.Area != before {
		t.Fatalf("zero viewport changed geometry to %v", s.Area)
	}
}

func TestBridgeCompactRailAndFlushTerminals(t *testing.T) {
	b := benchmarkBridge(t)
	padding := 0
	b.session().Rail = true
	b.started = make(chan struct{})
	metric := inbound{
		T: "hello", CellW: 8, CellH: 17, PixelW: 1500, PixelH: 900,
		TopInset: 48, BottomInset: 34, TitleHeight: 34, ContentPadding: 0, RailCols: 24, WorkspacePadding: &padding,
	}
	data, _ := json.Marshal(metric)
	b.onMessage(nil, string(data), nil)
	b.resize()
	if b.state().Pad != 0 || b.session().Area.Dx() != 1500/8 {
		t.Fatal("desktop padding did not use the full viewport")
	}
	before := b.session().TilesArea().Dx()
	metric.T, metric.RailCols = "metrics", 7
	data, _ = json.Marshal(metric)
	b.onMessage(nil, string(data), nil)
	b.resize()
	if b.session().RailWidth() != 7 || b.session().TilesArea().Dx() != before+17 {
		t.Fatalf("collapsing the rail did not return its columns to terminals: %v", b.session().TilesArea())
	}
	for _, pane := range b.state().Panes {
		if pane.IX != pane.X || pane.IW != pane.W || pane.IY != pane.Y+2 || pane.IH != pane.H-2 {
			t.Fatalf("terminal has blank margins: %+v", pane)
		}
		cols, rows := b.session().Pane(tiling.ID(pane.ID)).Size()
		if cols != pane.IW || rows != pane.IH {
			t.Fatalf("terminal and PTY dimensions differ: %dx%d, %+v", cols, rows, pane)
		}
	}
}
