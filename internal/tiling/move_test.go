package tiling

import (
	"image"
	"testing"
)

// order is the pane order a tree lays out in, which is what "left of" and
// "above" actually mean once the tree has been drawn.
func order(n *Node) []ID { return n.Panes() }

func TestInsertPutsAPaneOnTheSideItWasAskedFor(t *testing.T) {
	tests := []struct {
		name string
		dir  Dir
		want []ID
	}{
		{"left of the target", Left, []ID{3, 1, 2}},
		{"right of the target", Right, []ID{1, 3, 2}},
		{"above the target", Up, []ID{3, 1, 2}},
		{"below the target", Down, []ID{1, 3, 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tree := FromPreset([]ID{1, 2}, Columns)
			if !tree.Insert(1, 3, tt.dir) {
				t.Fatal("insert declined a target that is in the tree")
			}
			got := order(tree.Flatten())
			if len(got) != len(tt.want) {
				t.Fatalf("order is %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("order is %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestInsertSplitsTheTargetsShareRatherThanEveryones(t *testing.T) {
	// Three equal columns; a fourth dropped beside the first should take half
	// of the first and leave the other two exactly as they were.
	tree := FromPreset([]ID{1, 2, 3}, Columns)
	if !tree.Insert(1, 4, Right) {
		t.Fatal("insert declined")
	}
	tiles := tree.Geometry(Rect(0, 0, 120, 20), 0)
	widths := map[ID]int{}
	for _, tile := range tiles {
		widths[tile.Pane] = tile.Rect.Dx()
	}
	if widths[2] != widths[3] || widths[2] < 38 || widths[2] > 42 {
		t.Errorf("untouched columns changed width: %v", widths)
	}
	if widths[1]+widths[4] < 38 || widths[1]+widths[4] > 42 {
		t.Errorf("the split column did not keep its share: %v", widths)
	}
}

func TestMoveRelocatesATileWithoutDisturbingTheRest(t *testing.T) {
	tree := FromPreset([]ID{1, 2, 3}, Columns)
	moved := tree.Move(3, 1, Left)
	got := order(moved)
	want := []ID{3, 1, 2}
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			t.Fatalf("order is %v, want %v", got, want)
		}
	}
}

func TestMoveOntoAnotherAxisOpensARow(t *testing.T) {
	tree := FromPreset([]ID{1, 2}, Columns)
	moved := tree.Move(2, 1, Down)
	tiles := moved.Geometry(Rect(0, 0, 80, 24), 0)
	if len(tiles) != 2 {
		t.Fatalf("want 2 tiles, got %d", len(tiles))
	}
	var top, bottom image.Rectangle
	for _, tile := range tiles {
		if tile.Pane == 1 {
			top = tile.Rect
		} else {
			bottom = tile.Rect
		}
	}
	if top.Min.Y >= bottom.Min.Y {
		t.Errorf("dropping on the bottom edge should stack them: %v then %v", top, bottom)
	}
	if top.Dx() != bottom.Dx() {
		t.Errorf("stacked tiles should be the same width: %v and %v", top, bottom)
	}
}

func TestMoveLeavesTheTreeAloneWhenThereIsNothingToDo(t *testing.T) {
	tree := FromPreset([]ID{1, 2}, Columns)
	for _, tt := range []struct {
		name        string
		src, target ID
	}{
		{"onto itself", 1, 1},
		{"a pane that is not there", 9, 1},
		{"onto a pane that is not there", 1, 9},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := tree.Move(tt.src, tt.target, Right); got != tree {
				t.Error("the tree was replaced by a move that could not happen")
			}
		})
	}
}

func TestMoveDoesNotEditTheTreeItDeclines(t *testing.T) {
	// Move works on a copy, so a tree handed back unchanged really is
	// unchanged — a half-applied move would leave a pane in neither place.
	tree := FromPreset([]ID{1, 2}, Columns)
	before := order(tree)
	tree.Move(1, 9, Right)
	after := order(tree)
	if len(before) != len(after) {
		t.Fatalf("the tree lost a pane: %v then %v", before, after)
	}
	for i := range before {
		if before[i] != after[i] {
			t.Fatalf("the tree changed: %v then %v", before, after)
		}
	}
}
