//! The tiling engine: an i3-style tree of splits with weighted children.
//!
//! `Axis::Horizontal` means children sit side by side (left to right);
//! `Axis::Vertical` means they stack (top to bottom). Weights are relative and
//! always renormalised to sum to 1, so a tree survives any sequence of splits
//! and closes without drifting.

use ratatui::layout::Rect;

use crate::config::PresetLayout;

pub type PaneId = u32;

#[derive(Copy, Clone, PartialEq, Eq, Debug)]
pub enum Axis {
    Horizontal,
    Vertical,
}

impl Axis {
    pub fn flip(self) -> Axis {
        match self {
            Axis::Horizontal => Axis::Vertical,
            Axis::Vertical => Axis::Horizontal,
        }
    }
}

#[derive(Copy, Clone, PartialEq, Eq, Debug)]
pub enum Dir {
    Left,
    Right,
    Up,
    Down,
}

impl Dir {
    pub fn axis(self) -> Axis {
        match self {
            Dir::Left | Dir::Right => Axis::Horizontal,
            Dir::Up | Dir::Down => Axis::Vertical,
        }
    }

    pub fn is_forward(self) -> bool {
        matches!(self, Dir::Right | Dir::Down)
    }
}

#[derive(Debug, Clone)]
pub enum Node {
    Leaf(PaneId),
    Split {
        axis: Axis,
        children: Vec<Node>,
        weights: Vec<f32>,
    },
}

/// Smallest share a tile may be squeezed to when resizing.
const MIN_WEIGHT: f32 = 0.06;

impl Node {
    pub fn leaf(id: PaneId) -> Node {
        Node::Leaf(id)
    }

    pub fn collect(&self, out: &mut Vec<PaneId>) {
        match self {
            Node::Leaf(id) => out.push(*id),
            Node::Split { children, .. } => children.iter().for_each(|c| c.collect(out)),
        }
    }

    pub fn panes(&self) -> Vec<PaneId> {
        let mut v = Vec::new();
        self.collect(&mut v);
        v
    }

    pub fn contains(&self, id: PaneId) -> bool {
        match self {
            Node::Leaf(p) => *p == id,
            Node::Split { children, .. } => children.iter().any(|c| c.contains(id)),
        }
    }

    pub fn first_leaf(&self) -> PaneId {
        match self {
            Node::Leaf(p) => *p,
            Node::Split { children, .. } => children[0].first_leaf(),
        }
    }

    /// Insert `new_id` next to `target`. If the containing split already runs
    /// along `axis` the pane joins it as a sibling (so three vertical splits
    /// give three equal columns, not a lopsided nest); otherwise the target
    /// leaf becomes a new split.
    pub fn split(&mut self, target: PaneId, new_id: PaneId, axis: Axis) -> bool {
        match self {
            Node::Leaf(p) => {
                if *p != target {
                    return false;
                }
                *self = Node::Split {
                    axis,
                    children: vec![Node::Leaf(*p), Node::Leaf(new_id)],
                    weights: vec![0.5, 0.5],
                };
                true
            }
            Node::Split {
                axis: a,
                children,
                weights,
            } => {
                if *a == axis {
                    let at = children
                        .iter()
                        .position(|c| matches!(c, Node::Leaf(p) if *p == target));
                    if let Some(i) = at {
                        let half = weights[i] / 2.0;
                        weights[i] = half;
                        weights.insert(i + 1, half);
                        children.insert(i + 1, Node::Leaf(new_id));
                        return true;
                    }
                }
                children.iter_mut().any(|c| c.split(target, new_id, axis))
            }
        }
    }

    /// Remove a pane, collapsing any split left with a single child.
    /// Returns `None` when the whole subtree is gone.
    pub fn without(self, id: PaneId) -> Option<Node> {
        match self {
            Node::Leaf(p) => (p != id).then_some(Node::Leaf(p)),
            Node::Split {
                axis,
                children,
                weights,
            } => {
                let mut kept = Vec::with_capacity(children.len());
                let mut kept_w = Vec::with_capacity(weights.len());
                for (c, w) in children.into_iter().zip(weights) {
                    if let Some(c) = c.without(id) {
                        kept.push(c);
                        kept_w.push(w);
                    }
                }
                match kept.len() {
                    0 => None,
                    1 => kept.pop(),
                    _ => {
                        normalize(&mut kept_w);
                        Some(Node::Split {
                            axis,
                            children: kept,
                            weights: kept_w,
                        })
                    }
                }
            }
        }
    }

    /// Merge nested splits that share their parent's axis, keeping the tree
    /// shallow so sibling resizing stays intuitive after many closes.
    pub fn flatten(self) -> Node {
        match self {
            Node::Leaf(p) => Node::Leaf(p),
            Node::Split {
                axis,
                children,
                weights,
            } => {
                let mut nc: Vec<Node> = Vec::with_capacity(children.len());
                let mut nw: Vec<f32> = Vec::with_capacity(weights.len());
                for (c, w) in children.into_iter().zip(weights) {
                    match c.flatten() {
                        Node::Split {
                            axis: ca,
                            children: gc,
                            weights: gw,
                        } if ca == axis => {
                            let sum: f32 = gw.iter().sum();
                            for (g, gwi) in gc.into_iter().zip(gw) {
                                nc.push(g);
                                nw.push(w * (gwi / sum));
                            }
                        }
                        other => {
                            nc.push(other);
                            nw.push(w);
                        }
                    }
                }
                normalize(&mut nw);
                Node::Split {
                    axis,
                    children: nc,
                    weights: nw,
                }
            }
        }
    }

    /// Give every sibling at every level an equal share.
    pub fn balance(&mut self) {
        if let Node::Split {
            children, weights, ..
        } = self
        {
            let even = 1.0 / children.len() as f32;
            weights.iter_mut().for_each(|w| *w = even);
            children.iter_mut().for_each(|c| c.balance());
        }
    }

    /// Flip the orientation of the split directly containing `id`.
    pub fn rotate(&mut self, id: PaneId) -> bool {
        if let Node::Split {
            axis, children, ..
        } = self
        {
            if children
                .iter()
                .any(|c| matches!(c, Node::Leaf(p) if *p == id))
            {
                *axis = axis.flip();
                return true;
            }
            return children.iter_mut().any(|c| c.rotate(id));
        }
        false
    }

    pub fn swap(&mut self, a: PaneId, b: PaneId) {
        match self {
            Node::Leaf(p) => {
                if *p == a {
                    *p = b;
                } else if *p == b {
                    *p = a;
                }
            }
            Node::Split { children, .. } => children.iter_mut().for_each(|c| c.swap(a, b)),
        }
    }

    fn path_to(&self, id: PaneId) -> Option<Vec<usize>> {
        match self {
            Node::Leaf(p) => (*p == id).then(Vec::new),
            Node::Split { children, .. } => {
                for (i, c) in children.iter().enumerate() {
                    if let Some(mut p) = c.path_to(id) {
                        p.insert(0, i);
                        return Some(p);
                    }
                }
                None
            }
        }
    }

    fn at_mut(&mut self, path: &[usize]) -> Option<&mut Node> {
        let mut node = self;
        for i in path {
            match node {
                Node::Split { children, .. } => node = children.get_mut(*i)?,
                Node::Leaf(_) => return None,
            }
        }
        Some(node)
    }

    /// Grow the tile holding `id` toward `dir` by `delta` (a fraction of its
    /// parent). Walks up until it finds a split oriented the right way, so
    /// resizing works from any depth.
    pub fn resize(&mut self, id: PaneId, dir: Dir, delta: f32) -> bool {
        let Some(path) = self.path_to(id) else {
            return false;
        };
        for k in (0..path.len()).rev() {
            let idx = path[k];
            let Some(Node::Split {
                axis,
                children,
                weights,
            }) = self.at_mut(&path[..k])
            else {
                continue;
            };
            if *axis != dir.axis() || children.len() < 2 {
                continue;
            }
            let neighbor = if dir.is_forward() {
                if idx + 1 >= children.len() {
                    continue;
                }
                idx + 1
            } else {
                if idx == 0 {
                    continue;
                }
                idx - 1
            };
            let room = (weights[neighbor] - MIN_WEIGHT).max(0.0);
            let take = delta.min(room);
            if take <= 0.0 {
                return false;
            }
            weights[idx] += take;
            weights[neighbor] -= take;
            return true;
        }
        false
    }

    /// Lay the tree out over `area`, leaving `gap` cells between tiles.
    pub fn geometry(&self, area: Rect, gap: u16) -> Vec<(PaneId, Rect)> {
        let mut out = Vec::new();
        geom(self, area, gap, &mut out);
        out
    }

    pub fn from_preset(ids: &[PaneId], layout: PresetLayout) -> Node {
        assert!(!ids.is_empty(), "a preset needs at least one pane");
        if ids.len() == 1 {
            return Node::Leaf(ids[0]);
        }
        match layout {
            PresetLayout::Columns => even_split(Axis::Horizontal, ids.iter().copied().map(Node::Leaf)),
            PresetLayout::Rows => even_split(Axis::Vertical, ids.iter().copied().map(Node::Leaf)),
            PresetLayout::Grid => {
                let cols = (ids.len() as f64).sqrt().ceil() as usize;
                let per = ids.len().div_ceil(cols);
                let columns = ids
                    .chunks(per)
                    .map(|chunk| even_split(Axis::Vertical, chunk.iter().copied().map(Node::Leaf)));
                even_split(Axis::Horizontal, columns)
            }
            PresetLayout::MainStack => {
                let stack = even_split(Axis::Vertical, ids[1..].iter().copied().map(Node::Leaf));
                Node::Split {
                    axis: Axis::Horizontal,
                    children: vec![Node::Leaf(ids[0]), stack],
                    weights: vec![0.6, 0.4],
                }
            }
        }
    }
}

fn even_split(axis: Axis, nodes: impl IntoIterator<Item = Node>) -> Node {
    let children: Vec<Node> = nodes.into_iter().collect();
    if children.len() == 1 {
        return children.into_iter().next().unwrap();
    }
    let even = 1.0 / children.len() as f32;
    Node::Split {
        weights: vec![even; children.len()],
        axis,
        children,
    }
}

fn normalize(weights: &mut [f32]) {
    let sum: f32 = weights.iter().sum();
    if sum <= 0.0 || !sum.is_finite() {
        let even = 1.0 / weights.len().max(1) as f32;
        weights.iter_mut().for_each(|w| *w = even);
        return;
    }
    weights.iter_mut().for_each(|w| *w /= sum);
}

fn geom(node: &Node, area: Rect, gap: u16, out: &mut Vec<(PaneId, Rect)>) {
    match node {
        Node::Leaf(id) => out.push((*id, area)),
        Node::Split {
            axis,
            children,
            weights,
        } => {
            let n = children.len();
            let total = match axis {
                Axis::Horizontal => area.width,
                Axis::Vertical => area.height,
            };
            let gaps = gap.saturating_mul(n.saturating_sub(1) as u16);
            let avail = total.saturating_sub(gaps);
            let sum: f32 = weights.iter().sum();
            let mut sizes: Vec<u16> = Vec::with_capacity(n);
            let mut used = 0u16;
            for i in 0..n {
                if i + 1 == n {
                    sizes.push(avail.saturating_sub(used));
                    break;
                }
                // Always leave one cell for each tile still to be placed.
                let reserve = (n - i - 1) as u16;
                let cap = avail.saturating_sub(used).saturating_sub(reserve);
                let want = (avail as f32 * (weights[i] / sum)).round() as u16;
                let size = if cap == 0 { 0 } else { want.clamp(1, cap) };
                sizes.push(size);
                used = used.saturating_add(size);
            }
            let mut off = 0u16;
            for (child, size) in children.iter().zip(sizes) {
                // Once the area is smaller than the gaps alone, the offsets
                // would walk off the end of it, so every tile is clipped back
                // inside its parent. Tiles may end up empty; none escape.
                let rect = match axis {
                    Axis::Horizontal => {
                        let x = area.x.saturating_add(off).min(area.right());
                        Rect {
                            x,
                            y: area.y,
                            width: size.min(area.right().saturating_sub(x)),
                            height: area.height,
                        }
                    }
                    Axis::Vertical => {
                        let y = area.y.saturating_add(off).min(area.bottom());
                        Rect {
                            x: area.x,
                            y,
                            width: area.width,
                            height: size.min(area.bottom().saturating_sub(y)),
                        }
                    }
                };
                geom(child, rect, gap, out);
                off = off.saturating_add(size).saturating_add(gap);
            }
        }
    }
}

/// Pick the tile that "feels" like the one in `dir` from `from`: prefer the
/// closest tile that overlaps on the perpendicular axis, then fall back to the
/// closest by centre distance.
pub fn neighbor(rects: &[(PaneId, Rect)], from: PaneId, dir: Dir) -> Option<PaneId> {
    let src = rects.iter().find(|(id, _)| *id == from)?.1;
    let (sx1, sy1) = (src.x as i32, src.y as i32);
    let (sx2, sy2) = (sx1 + src.width as i32, sy1 + src.height as i32);

    let mut best: Option<(i32, i32, PaneId)> = None; // (-overlap, distance, id)
    for (id, r) in rects {
        if *id == from {
            continue;
        }
        let (x1, y1) = (r.x as i32, r.y as i32);
        let (x2, y2) = (x1 + r.width as i32, y1 + r.height as i32);
        let (dist, overlap) = match dir {
            Dir::Right if x1 >= sx2 => (x1 - sx2, (sy2.min(y2) - sy1.max(y1)).max(0)),
            Dir::Left if x2 <= sx1 => (sx1 - x2, (sy2.min(y2) - sy1.max(y1)).max(0)),
            Dir::Down if y1 >= sy2 => (y1 - sy2, (sx2.min(x2) - sx1.max(x1)).max(0)),
            Dir::Up if y2 <= sy1 => (sy1 - y2, (sx2.min(x2) - sx1.max(x1)).max(0)),
            _ => continue,
        };
        let key = (-overlap, dist, *id);
        if best.is_none_or(|b| key < b) {
            best = Some(key);
        }
    }
    best.map(|(_, _, id)| id)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn area() -> Rect {
        Rect::new(0, 0, 100, 40)
    }

    #[test]
    fn siblings_stay_flat_and_even() {
        let mut root = Node::leaf(1);
        root.split(1, 2, Axis::Horizontal);
        root.split(2, 3, Axis::Horizontal);
        let rects = root.geometry(area(), 0);
        assert_eq!(rects.len(), 3);
        // Three columns spanning the full width with no overlap or gaps.
        assert_eq!(rects[0].1.x, 0);
        assert_eq!(rects[2].1.right(), 100);
        for w in rects.windows(2) {
            assert_eq!(w[0].1.right(), w[1].1.x);
        }
    }

    #[test]
    fn closing_collapses_the_split() {
        let mut root = Node::leaf(1);
        root.split(1, 2, Axis::Vertical);
        let root = root.without(2).unwrap();
        assert!(matches!(root, Node::Leaf(1)));
        assert_eq!(root.geometry(area(), 1)[0].1, area());
    }

    #[test]
    fn gaps_are_carved_out_between_tiles() {
        let mut root = Node::leaf(1);
        root.split(1, 2, Axis::Horizontal);
        let rects = root.geometry(Rect::new(0, 0, 21, 10), 1);
        assert_eq!(rects[0].1.width + rects[1].1.width, 20);
        assert_eq!(rects[1].1.x, rects[0].1.right() + 1);
    }

    #[test]
    fn resize_moves_weight_from_the_neighbor() {
        let mut root = Node::leaf(1);
        root.split(1, 2, Axis::Horizontal);
        assert!(root.resize(1, Dir::Right, 0.2));
        let rects = root.geometry(area(), 0);
        assert!(rects[0].1.width > rects[1].1.width);
        // Cannot shove a neighbour below the minimum.
        for _ in 0..20 {
            root.resize(1, Dir::Right, 0.2);
        }
        let rects = root.geometry(area(), 0);
        assert!(rects[1].1.width >= 1);
    }

    #[test]
    fn directional_focus_prefers_overlap() {
        // left column, and two stacked tiles on the right
        let mut root = Node::leaf(1);
        root.split(1, 2, Axis::Horizontal);
        root.split(2, 3, Axis::Vertical);
        let rects = root.geometry(area(), 0);
        assert_eq!(neighbor(&rects, 1, Dir::Right), Some(2));
        assert_eq!(neighbor(&rects, 2, Dir::Down), Some(3));
        assert_eq!(neighbor(&rects, 2, Dir::Left), Some(1));
        assert_eq!(neighbor(&rects, 1, Dir::Up), None);
    }

    #[test]
    fn tiny_areas_never_panic_or_overlap() {
        let mut root = Node::leaf(1);
        for id in 2..12 {
            root.split(id - 1, id, if id % 2 == 0 { Axis::Horizontal } else { Axis::Vertical });
        }
        for w in 0..12u16 {
            for h in 0..12u16 {
                let rects = root.geometry(Rect::new(0, 0, w, h), 1);
                assert_eq!(rects.len(), 11);
                // However cramped it gets, no tile may escape the area.
                for (_, r) in rects {
                    assert!(r.right() <= w, "{r:?} escapes width {w}");
                    assert!(r.bottom() <= h, "{r:?} escapes height {h}");
                }
            }
        }
    }

    #[test]
    fn presets_produce_the_expected_shapes() {
        let ids: Vec<PaneId> = vec![1, 2, 3];
        let cols = Node::from_preset(&ids, PresetLayout::Columns).geometry(area(), 0);
        assert_eq!(cols.iter().map(|(_, r)| r.height).max(), Some(40));
        let main = Node::from_preset(&ids, PresetLayout::MainStack).geometry(area(), 0);
        assert_eq!(main[0].1.height, 40);
        assert!(main[0].1.width > main[1].1.width);
        let grid = Node::from_preset(&[1, 2, 3, 4], PresetLayout::Grid).geometry(area(), 0);
        assert_eq!(grid.len(), 4);
        assert!(grid.iter().all(|(_, r)| r.width == 50 && r.height == 20));
    }

    #[test]
    fn flatten_merges_same_axis_nesting() {
        let inner = Node::Split {
            axis: Axis::Horizontal,
            children: vec![Node::Leaf(2), Node::Leaf(3)],
            weights: vec![0.5, 0.5],
        };
        let root = Node::Split {
            axis: Axis::Horizontal,
            children: vec![Node::Leaf(1), inner],
            weights: vec![0.5, 0.5],
        }
        .flatten();
        match root {
            Node::Split { children, weights, .. } => {
                assert_eq!(children.len(), 3);
                assert!((weights.iter().sum::<f32>() - 1.0).abs() < 1e-5);
                assert!((weights[1] - 0.25).abs() < 1e-5);
            }
            _ => panic!("expected a flattened split"),
        }
    }
}
