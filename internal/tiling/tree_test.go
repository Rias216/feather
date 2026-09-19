package tiling

import (
	"image"
	"math"
	"testing"
)

func area() image.Rectangle { return Rect(0, 0, 100, 40) }

func TestSiblingsStayFlatAndEven(t *testing.T) {
	root := Leaf(1)
	root.Split(1, 2, Horizontal)
	root.Split(2, 3, Horizontal)

	tiles := root.Geometry(area(), 0)
	if len(tiles) != 3 {
		t.Fatalf("want 3 tiles, got %d", len(tiles))
	}
	// Three columns spanning the full width, with no overlap and no gaps.
	if tiles[0].Rect.Min.X != 0 {
		t.Errorf("first tile starts at %d, want 0", tiles[0].Rect.Min.X)
	}
	if tiles[2].Rect.Max.X != 100 {
		t.Errorf("last tile ends at %d, want 100", tiles[2].Rect.Max.X)
	}
	for i := 0; i+1 < len(tiles); i++ {
		if tiles[i].Rect.Max.X != tiles[i+1].Rect.Min.X {
			t.Errorf("tiles %d and %d do not meet: %v vs %v", i, i+1, tiles[i].Rect, tiles[i+1].Rect)
		}
	}
}

func TestClosingCollapsesTheSplit(t *testing.T) {
	root := Leaf(1)
	root.Split(1, 2, Vertical)

	root = root.Without(2)
	if !root.IsLeaf() || root.Pane != 1 {
		t.Fatalf("want the surviving leaf, got %+v", root)
	}
	if got := root.Geometry(area(), 1)[0].Rect; got != area() {
		t.Errorf("lone pane got %v, want the whole area %v", got, area())
	}
	if root.Without(1) != nil {
		t.Error("removing the last pane should leave nothing")
	}
}

func TestGapsAreCarvedOutBetweenTiles(t *testing.T) {
	root := Leaf(1)
	root.Split(1, 2, Horizontal)

	tiles := root.Geometry(Rect(0, 0, 21, 10), 1)
	if w := tiles[0].Rect.Dx() + tiles[1].Rect.Dx(); w != 20 {
		t.Errorf("tiles total %d columns, want 20 with a 1-cell gap", w)
	}
	if tiles[1].Rect.Min.X != tiles[0].Rect.Max.X+1 {
		t.Errorf("gap is not one cell: %v then %v", tiles[0].Rect, tiles[1].Rect)
	}
}

func TestResizeMovesWeightFromTheNeighbor(t *testing.T) {
	root := Leaf(1)
	root.Split(1, 2, Horizontal)

	if !root.Resize(1, Right, 0.2) {
		t.Fatal("resize reported no movement")
	}
	tiles := root.Geometry(area(), 0)
	if tiles[0].Rect.Dx() <= tiles[1].Rect.Dx() {
		t.Errorf("pane did not grow: %v vs %v", tiles[0].Rect, tiles[1].Rect)
	}

	// A neighbour can never be shoved below the minimum.
	for i := 0; i < 20; i++ {
		root.Resize(1, Right, 0.2)
	}
	if w := root.Geometry(area(), 0)[1].Rect.Dx(); w < 1 {
		t.Errorf("neighbour squeezed to %d columns", w)
	}
}

func TestResizeNegativeDeltaShrinksTowardThatSide(t *testing.T) {
	root := Leaf(1)
	root.Split(1, 2, Horizontal)

	before := root.Geometry(area(), 0)
	if !root.Resize(1, Right, -0.2) {
		t.Fatal("shrinking reported no movement")
	}
	after := root.Geometry(area(), 0)
	if after[0].Rect.Dx() >= before[0].Rect.Dx() {
		t.Errorf("pane did not shrink: %v vs %v", before[0].Rect, after[0].Rect)
	}
	if after[1].Rect.Dx() <= before[1].Rect.Dx() {
		t.Errorf("neighbour did not grow: %v vs %v", before[1].Rect, after[1].Rect)
	}

	// A pane can never shrink itself below the minimum either.
	for i := 0; i < 20; i++ {
		root.Resize(1, Right, -0.2)
	}
	if w := root.Geometry(area(), 0)[0].Rect.Dx(); w < 1 {
		t.Errorf("pane squeezed to %d columns", w)
	}
}

func TestDirectionalFocusPrefersOverlap(t *testing.T) {
	// A left column, and two stacked tiles on the right.
	root := Leaf(1)
	root.Split(1, 2, Horizontal)
	root.Split(2, 3, Vertical)
	tiles := root.Geometry(area(), 0)

	cases := []struct {
		from Dir
		of   ID
		want ID
		ok   bool
	}{
		{Right, 1, 2, true},
		{Down, 2, 3, true},
		{Left, 2, 1, true},
		{Up, 1, 0, false},
	}
	for _, c := range cases {
		got, ok := Neighbor(tiles, c.of, c.from)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("Neighbor(%v, %v) = %v, %v; want %v, %v", c.of, c.from, got, ok, c.want, c.ok)
		}
	}
}

func TestTinyAreasNeverPanicOrOverlap(t *testing.T) {
	root := Leaf(1)
	for id := ID(2); id < 12; id++ {
		axis := Vertical
		if id%2 == 0 {
			axis = Horizontal
		}
		root.Split(id-1, id, axis)
	}

	for w := 0; w < 12; w++ {
		for h := 0; h < 12; h++ {
			tiles := root.Geometry(Rect(0, 0, w, h), 1)
			if len(tiles) != 11 {
				t.Fatalf("%dx%d produced %d tiles, want 11", w, h, len(tiles))
			}
			// However cramped it gets, no tile may escape the area.
			for _, tile := range tiles {
				if tile.Rect.Max.X > w || tile.Rect.Max.Y > h {
					t.Fatalf("%dx%d: tile %v escapes", w, h, tile.Rect)
				}
			}
		}
	}
}

func TestPresetsProduceTheExpectedShapes(t *testing.T) {
	ids := []ID{1, 2, 3}

	for _, tile := range FromPreset(ids, Columns).Geometry(area(), 0) {
		if tile.Rect.Dy() != 40 {
			t.Errorf("columns should be full height, got %v", tile.Rect)
		}
	}

	main := FromPreset(ids, MainStack).Geometry(area(), 0)
	if main[0].Rect.Dy() != 40 {
		t.Errorf("main pane should be full height, got %v", main[0].Rect)
	}
	if main[0].Rect.Dx() <= main[1].Rect.Dx() {
		t.Errorf("main pane should be widest: %v vs %v", main[0].Rect, main[1].Rect)
	}

	grid := FromPreset([]ID{1, 2, 3, 4}, Grid).Geometry(area(), 0)
	if len(grid) != 4 {
		t.Fatalf("want 4 tiles, got %d", len(grid))
	}
	for _, tile := range grid {
		if tile.Rect.Dx() != 50 || tile.Rect.Dy() != 20 {
			t.Errorf("grid cell %v is not a quarter of the area", tile.Rect)
		}
	}
}

func TestFlattenMergesSameAxisNesting(t *testing.T) {
	inner := &Node{
		Axis:     Horizontal,
		Children: []*Node{Leaf(2), Leaf(3)},
		Weights:  []float64{0.5, 0.5},
	}
	root := (&Node{
		Axis:     Horizontal,
		Children: []*Node{Leaf(1), inner},
		Weights:  []float64{0.5, 0.5},
	}).Flatten()

	if len(root.Children) != 3 {
		t.Fatalf("want 3 flattened children, got %d", len(root.Children))
	}
	sum := 0.0
	for _, w := range root.Weights {
		sum += w
	}
	if math.Abs(sum-1) > 1e-9 {
		t.Errorf("weights sum to %v, want 1", sum)
	}
	if math.Abs(root.Weights[1]-0.25) > 1e-9 {
		t.Errorf("nested weight became %v, want 0.25", root.Weights[1])
	}
}

func TestSplitInsertsNextToTheTarget(t *testing.T) {
	root := Leaf(1)
	root.Split(1, 2, Horizontal)
	root.Split(1, 3, Horizontal)
	// The new pane belongs beside the one it was split from, not at the end.
	want := []ID{1, 3, 2}
	got := root.Panes()
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("pane order %v, want %v", got, want)
		}
	}
}

func TestRotateAndSwap(t *testing.T) {
	root := Leaf(1)
	root.Split(1, 2, Horizontal)

	if !root.Rotate(1) || root.Axis != Vertical {
		t.Errorf("rotate should have flipped the split, axis is %v", root.Axis)
	}
	root.Swap(1, 2)
	if got := root.Panes(); got[0] != 2 || got[1] != 1 {
		t.Errorf("swap left order %v, want [2 1]", got)
	}
}

func TestParseLayout(t *testing.T) {
	for _, s := range []string{"columns", "rows", "grid", "main-stack", "m"} {
		if _, ok := ParseLayout(s); !ok {
			t.Errorf("%q should parse", s)
		}
	}
	if _, ok := ParseLayout("diagonal"); ok {
		t.Error("diagonal should not parse")
	}
}
