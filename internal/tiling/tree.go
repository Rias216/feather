// Package tiling is the layout engine: an i3-style tree of splits with
// weighted children.
//
// Horizontal means children sit side by side, left to right; Vertical means
// they stack, top to bottom. Weights are relative and always renormalised to
// sum to 1, so a tree survives any sequence of splits and closes without
// drifting.
package tiling

import (
	"image"
	"math"
)

// ID identifies a pane. Zero is never a valid pane.
type ID uint32

type Axis int

const (
	Horizontal Axis = iota
	Vertical
)

func (a Axis) Flip() Axis {
	if a == Horizontal {
		return Vertical
	}
	return Horizontal
}

type Dir int

const (
	Left Dir = iota
	Right
	Up
	Down
)

func (d Dir) Axis() Axis {
	if d == Left || d == Right {
		return Horizontal
	}
	return Vertical
}

// Forward reports whether the direction points at increasing coordinates.
func (d Dir) Forward() bool { return d == Right || d == Down }

func (d Dir) Opposite() Dir {
	switch d {
	case Left:
		return Right
	case Right:
		return Left
	case Up:
		return Down
	default:
		return Up
	}
}

// Layout is one of the named arrangements a set of panes can be poured into.
type Layout int

const (
	Columns Layout = iota
	Rows
	Grid
	MainStack
)

func (l Layout) String() string {
	switch l {
	case Rows:
		return "rows"
	case Grid:
		return "grid"
	case MainStack:
		return "main-stack"
	default:
		return "columns"
	}
}

// ParseLayout accepts the spellings a config file or a command line might use.
func ParseLayout(s string) (Layout, bool) {
	switch s {
	case "columns", "cols", "c":
		return Columns, true
	case "rows", "r":
		return Rows, true
	case "grid", "g":
		return Grid, true
	case "main-stack", "main_stack", "main", "m":
		return MainStack, true
	}
	return Columns, false
}

// minWeight is the smallest share a tile may be squeezed to when resizing.
const minWeight = 0.06

// Node is either a leaf holding one pane, or a split holding children. Children
// being empty is what makes it a leaf.
type Node struct {
	Pane     ID
	Axis     Axis
	Children []*Node
	Weights  []float64
}

func Leaf(id ID) *Node { return &Node{Pane: id} }

func (n *Node) IsLeaf() bool { return n != nil && len(n.Children) == 0 }

// Tile is one pane and the rectangle it was given.
type Tile struct {
	Pane ID
	Rect image.Rectangle
}

// Rect builds a rectangle from a position and a size, which is how tiles are
// described everywhere else in feather.
func Rect(x, y, w, h int) image.Rectangle {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return image.Rect(x, y, x+w, y+h)
}

// Panes lists every pane in the tree, left to right and top to bottom. This is
// also the order panes are numbered in.
func (n *Node) Panes() []ID {
	var out []ID
	n.collect(&out)
	return out
}

func (n *Node) collect(out *[]ID) {
	if n == nil {
		return
	}
	if n.IsLeaf() {
		*out = append(*out, n.Pane)
		return
	}
	for _, c := range n.Children {
		c.collect(out)
	}
}

// Clone deep-copies a subtree, so an edit can be tried without committing to it.
func (n *Node) Clone() *Node {
	if n == nil {
		return nil
	}
	out := &Node{Pane: n.Pane, Axis: n.Axis}
	if n.IsLeaf() {
		return out
	}
	out.Children = make([]*Node, len(n.Children))
	for i, c := range n.Children {
		out.Children[i] = c.Clone()
	}
	out.Weights = append([]float64(nil), n.Weights...)
	return out
}

func (n *Node) Contains(id ID) bool {
	if n == nil {
		return false
	}
	if n.IsLeaf() {
		return n.Pane == id
	}
	for _, c := range n.Children {
		if c.Contains(id) {
			return true
		}
	}
	return false
}

func (n *Node) FirstLeaf() ID {
	if n == nil {
		return 0
	}
	if n.IsLeaf() {
		return n.Pane
	}
	return n.Children[0].FirstLeaf()
}

// Split inserts newID next to target. If the containing split already runs
// along axis the pane joins it as a sibling, so three vertical splits give
// three equal columns rather than a lopsided nest; otherwise the target leaf
// becomes a new split.
func (n *Node) Split(target, newID ID, axis Axis) bool {
	if n == nil {
		return false
	}
	if n.IsLeaf() {
		if n.Pane != target {
			return false
		}
		*n = Node{
			Axis:     axis,
			Children: []*Node{Leaf(n.Pane), Leaf(newID)},
			Weights:  []float64{0.5, 0.5},
		}
		return true
	}
	if n.Axis == axis {
		for i, c := range n.Children {
			if c.IsLeaf() && c.Pane == target {
				half := n.Weights[i] / 2
				n.Weights[i] = half
				n.Weights = append(n.Weights, 0)
				copy(n.Weights[i+2:], n.Weights[i+1:])
				n.Weights[i+1] = half
				n.Children = append(n.Children, nil)
				copy(n.Children[i+2:], n.Children[i+1:])
				n.Children[i+1] = Leaf(newID)
				return true
			}
		}
	}
	for _, c := range n.Children {
		if c.Split(target, newID, axis) {
			return true
		}
	}
	return false
}

// Insert places newID next to target on the side dir points at. It is Split
// with a side: dragging a tile onto the left edge of another has to put it
// before that tile, which a plain split can never do.
func (n *Node) Insert(target, newID ID, dir Dir) bool {
	if n == nil {
		return false
	}
	axis, after := dir.Axis(), dir.Forward()

	if n.IsLeaf() {
		if n.Pane != target {
			return false
		}
		kept := Leaf(n.Pane)
		children := []*Node{kept, Leaf(newID)}
		if !after {
			children = []*Node{Leaf(newID), kept}
		}
		*n = Node{Axis: axis, Children: children, Weights: []float64{0.5, 0.5}}
		return true
	}

	if n.Axis == axis {
		for i, c := range n.Children {
			if !c.IsLeaf() || c.Pane != target {
				continue
			}
			// The new tile takes half of what the target had, so the rest of
			// the row keeps the shape it was arranged into.
			half := n.Weights[i] / 2
			n.Weights[i] = half
			at := i
			if after {
				at = i + 1
			}
			n.Children = insertAt(n.Children, at, Leaf(newID))
			n.Weights = insertWeight(n.Weights, at, half)
			return true
		}
	}
	for _, c := range n.Children {
		if c.Insert(target, newID, dir) {
			return true
		}
	}
	return false
}

func insertAt(nodes []*Node, at int, node *Node) []*Node {
	nodes = append(nodes, nil)
	copy(nodes[at+1:], nodes[at:])
	nodes[at] = node
	return nodes
}

func insertWeight(weights []float64, at int, w float64) []float64 {
	weights = append(weights, 0)
	copy(weights[at+1:], weights[at:])
	weights[at] = w
	return weights
}

// Move takes a pane out of the tree and puts it back beside another one. It
// returns the new root, which may differ from the old one when lifting the
// pane collapsed the split it was in.
//
// Dropping a tile on its own edge, or on a target that vanishes with it, is a
// no-op: the caller gets the tree back untouched.
func (n *Node) Move(src, target ID, dir Dir) *Node {
	if n == nil || src == target || !n.Contains(src) || !n.Contains(target) {
		return n
	}
	// Without and Insert both edit in place, so the work happens on a copy and
	// the caller keeps the tree it had if any step declines.
	pruned := n.Clone().Without(src)
	if pruned == nil || !pruned.Contains(target) {
		return n
	}
	if pruned.IsLeaf() && pruned.Pane == target {
		// Nothing is left to insert into, so build the split by hand.
		children := []*Node{Leaf(target), Leaf(src)}
		if !dir.Forward() {
			children = []*Node{Leaf(src), Leaf(target)}
		}
		return &Node{Axis: dir.Axis(), Children: children, Weights: []float64{0.5, 0.5}}
	}
	if !pruned.Insert(target, src, dir) {
		return n
	}
	return pruned.Flatten()
}

// Without removes a pane, collapsing any split left holding a single child.
// It returns nil when the whole subtree is gone.
func (n *Node) Without(id ID) *Node {
	if n == nil {
		return nil
	}
	if n.IsLeaf() {
		if n.Pane == id {
			return nil
		}
		return n
	}
	kept := make([]*Node, 0, len(n.Children))
	weights := make([]float64, 0, len(n.Weights))
	for i, c := range n.Children {
		if got := c.Without(id); got != nil {
			kept = append(kept, got)
			weights = append(weights, n.Weights[i])
		}
	}
	switch len(kept) {
	case 0:
		return nil
	case 1:
		return kept[0]
	}
	normalize(weights)
	n.Children, n.Weights = kept, weights
	return n
}

// Flatten merges nested splits that share their parent's axis, keeping the
// tree shallow so sibling resizing stays intuitive after many closes.
func (n *Node) Flatten() *Node {
	if n == nil || n.IsLeaf() {
		return n
	}
	children := make([]*Node, 0, len(n.Children))
	weights := make([]float64, 0, len(n.Weights))
	for i, c := range n.Children {
		w := n.Weights[i]
		flat := c.Flatten()
		if !flat.IsLeaf() && flat.Axis == n.Axis {
			sum := 0.0
			for _, gw := range flat.Weights {
				sum += gw
			}
			if sum <= 0 {
				sum = 1
			}
			for j, g := range flat.Children {
				children = append(children, g)
				weights = append(weights, w*(flat.Weights[j]/sum))
			}
			continue
		}
		children = append(children, flat)
		weights = append(weights, w)
	}
	normalize(weights)
	n.Children, n.Weights = children, weights
	return n
}

// Balance gives every sibling at every level an equal share.
func (n *Node) Balance() {
	if n == nil || n.IsLeaf() {
		return
	}
	even := 1 / float64(len(n.Children))
	for i := range n.Weights {
		n.Weights[i] = even
	}
	for _, c := range n.Children {
		c.Balance()
	}
}

// Rotate flips the orientation of the split directly containing id.
func (n *Node) Rotate(id ID) bool {
	if n == nil || n.IsLeaf() {
		return false
	}
	for _, c := range n.Children {
		if c.IsLeaf() && c.Pane == id {
			n.Axis = n.Axis.Flip()
			return true
		}
	}
	for _, c := range n.Children {
		if c.Rotate(id) {
			return true
		}
	}
	return false
}

// Swap exchanges two panes' positions, leaving the shape of the tree alone.
func (n *Node) Swap(a, b ID) {
	if n == nil {
		return
	}
	if n.IsLeaf() {
		switch n.Pane {
		case a:
			n.Pane = b
		case b:
			n.Pane = a
		}
		return
	}
	for _, c := range n.Children {
		c.Swap(a, b)
	}
}

func (n *Node) pathTo(id ID) []int {
	if n == nil {
		return nil
	}
	if n.IsLeaf() {
		if n.Pane == id {
			return []int{}
		}
		return nil
	}
	for i, c := range n.Children {
		if p := c.pathTo(id); p != nil {
			return append([]int{i}, p...)
		}
	}
	return nil
}

func (n *Node) at(path []int) *Node {
	node := n
	for _, i := range path {
		if node.IsLeaf() || i >= len(node.Children) {
			return nil
		}
		node = node.Children[i]
	}
	return node
}

// Resize grows the tile holding id toward dir by delta, a fraction of its
// parent. A negative delta shrinks it instead, handing that share to the
// neighbour on that side. It walks up until it finds a split oriented the
// right way, so resizing works from any depth.
func (n *Node) Resize(id ID, dir Dir, delta float64) bool {
	if math.IsNaN(delta) || delta == 0 {
		return false
	}
	path := n.pathTo(id)
	if path == nil {
		return false
	}
	for k := len(path) - 1; k >= 0; k-- {
		idx := path[k]
		parent := n.at(path[:k])
		if parent == nil || parent.IsLeaf() || parent.Axis != dir.Axis() || len(parent.Children) < 2 {
			continue
		}
		var neighbor int
		if dir.Forward() {
			if idx+1 >= len(parent.Children) {
				continue
			}
			neighbor = idx + 1
		} else {
			if idx == 0 {
				continue
			}
			neighbor = idx - 1
		}
		if delta > 0 {
			room := math.Max(parent.Weights[neighbor]-minWeight, 0)
			take := math.Min(delta, room)
			if take <= 0 {
				return false
			}
			parent.Weights[idx] += take
			parent.Weights[neighbor] -= take
			return true
		}
		room := math.Max(parent.Weights[idx]-minWeight, 0)
		take := math.Min(-delta, room)
		if take <= 0 {
			return false
		}
		parent.Weights[idx] -= take
		parent.Weights[neighbor] += take
		return true
	}
	return false
}

// Geometry lays the tree out over area, leaving gap cells between tiles.
func (n *Node) Geometry(area image.Rectangle, gap int) []Tile {
	var out []Tile
	geom(n, area, gap, &out)
	return out
}

func geom(n *Node, area image.Rectangle, gap int, out *[]Tile) {
	if n == nil {
		return
	}
	if n.IsLeaf() {
		*out = append(*out, Tile{Pane: n.Pane, Rect: area})
		return
	}

	count := len(n.Children)
	total := area.Dx()
	if n.Axis == Vertical {
		total = area.Dy()
	}
	avail := max(total-gap*(count-1), 0)

	sum := 0.0
	for _, w := range n.Weights {
		sum += w
	}
	if sum <= 0 || math.IsNaN(sum) {
		sum = 1
	}

	sizes := make([]int, count)
	used := 0
	for i := 0; i < count; i++ {
		if i+1 == count {
			sizes[i] = max(avail-used, 0)
			break
		}
		// Always leave one cell for each tile still to be placed.
		reserve := count - i - 1
		room := max(avail-used-reserve, 0)
		want := int(math.Round(float64(avail) * (n.Weights[i] / sum)))
		if room == 0 {
			sizes[i] = 0
		} else {
			sizes[i] = min(max(want, 1), room)
		}
		used += sizes[i]
	}

	off := 0
	for i, c := range n.Children {
		// Once the area is smaller than the gaps alone the offsets would walk
		// off the end of it, so every tile is clipped back inside its parent.
		// Tiles may end up empty; none escape.
		var r image.Rectangle
		if n.Axis == Horizontal {
			x := min(area.Min.X+off, area.Max.X)
			r = Rect(x, area.Min.Y, min(sizes[i], area.Max.X-x), area.Dy())
		} else {
			y := min(area.Min.Y+off, area.Max.Y)
			r = Rect(area.Min.X, y, area.Dx(), min(sizes[i], area.Max.Y-y))
		}
		geom(c, r, gap, out)
		off += sizes[i] + gap
	}
}

// FromPreset pours a list of panes into a named arrangement.
func FromPreset(ids []ID, layout Layout) *Node {
	if len(ids) == 0 {
		return nil
	}
	if len(ids) == 1 {
		return Leaf(ids[0])
	}
	switch layout {
	case Rows:
		return evenSplit(Vertical, leaves(ids))
	case Grid:
		cols := int(math.Ceil(math.Sqrt(float64(len(ids)))))
		per := (len(ids) + cols - 1) / cols
		var columns []*Node
		for i := 0; i < len(ids); i += per {
			columns = append(columns, evenSplit(Vertical, leaves(ids[i:min(i+per, len(ids))])))
		}
		return evenSplit(Horizontal, columns)
	case MainStack:
		return &Node{
			Axis:     Horizontal,
			Children: []*Node{Leaf(ids[0]), evenSplit(Vertical, leaves(ids[1:]))},
			Weights:  []float64{0.6, 0.4},
		}
	default:
		return evenSplit(Horizontal, leaves(ids))
	}
}

func leaves(ids []ID) []*Node {
	out := make([]*Node, len(ids))
	for i, id := range ids {
		out[i] = Leaf(id)
	}
	return out
}

func evenSplit(axis Axis, children []*Node) *Node {
	if len(children) == 1 {
		return children[0]
	}
	even := 1 / float64(len(children))
	weights := make([]float64, len(children))
	for i := range weights {
		weights[i] = even
	}
	return &Node{Axis: axis, Children: children, Weights: weights}
}

func normalize(weights []float64) {
	sum := 0.0
	for _, w := range weights {
		sum += w
	}
	if sum <= 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		even := 1 / float64(max(len(weights), 1))
		for i := range weights {
			weights[i] = even
		}
		return
	}
	for i := range weights {
		weights[i] /= sum
	}
}

// Neighbor picks the tile that "feels" like the one in dir from a given pane:
// the closest tile that overlaps on the perpendicular axis, falling back to the
// closest one by distance.
func Neighbor(tiles []Tile, from ID, dir Dir) (ID, bool) {
	var src image.Rectangle
	found := false
	for _, t := range tiles {
		if t.Pane == from {
			src, found = t.Rect, true
			break
		}
	}
	if !found {
		return 0, false
	}

	var (
		bestID      ID
		bestOverlap int
		bestDist    int
		hasBest     bool
	)
	for _, t := range tiles {
		if t.Pane == from {
			continue
		}
		r := t.Rect
		var dist, overlap int
		switch {
		case dir == Right && r.Min.X >= src.Max.X:
			dist = r.Min.X - src.Max.X
			overlap = max(min(src.Max.Y, r.Max.Y)-max(src.Min.Y, r.Min.Y), 0)
		case dir == Left && r.Max.X <= src.Min.X:
			dist = src.Min.X - r.Max.X
			overlap = max(min(src.Max.Y, r.Max.Y)-max(src.Min.Y, r.Min.Y), 0)
		case dir == Down && r.Min.Y >= src.Max.Y:
			dist = r.Min.Y - src.Max.Y
			overlap = max(min(src.Max.X, r.Max.X)-max(src.Min.X, r.Min.X), 0)
		case dir == Up && r.Max.Y <= src.Min.Y:
			dist = src.Min.Y - r.Max.Y
			overlap = max(min(src.Max.X, r.Max.X)-max(src.Min.X, r.Min.X), 0)
		default:
			continue
		}
		if !hasBest {
			bestID, bestOverlap, bestDist, hasBest = t.Pane, overlap, dist, true
			continue
		}
		if overlap > bestOverlap {
			bestID, bestOverlap, bestDist = t.Pane, overlap, dist
		} else if overlap == bestOverlap {
			if dist < bestDist {
				bestID, bestOverlap, bestDist = t.Pane, overlap, dist
			} else if dist == bestDist && t.Pane < bestID {
				bestID, bestOverlap, bestDist = t.Pane, overlap, dist
			}
		}
	}
	return bestID, hasBest
}
