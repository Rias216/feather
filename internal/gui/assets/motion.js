// Keyed lists can forget a removed item immediately. CSS collapses its space
// while the node is inert, including when a new item reuses its logical key.
export function retireListItem(node) {
  node.inert = true;
  node.hidden = true;
  afterHidden(node, () => node.remove());
}

export function afterHidden(node, done) {
  const transitions = node.getAnimations().filter(animation => animation.transitionProperty === "display");
  if (transitions.length) {
    Promise.allSettled(transitions.map(animation => animation.finished)).then(() => {
      if (node.hidden) done();
    });
  } else {
    done();
  }
}

// Only measure when an existing row really changes order. Batch all reads
// before insertion and again after reconciliation so siblings also glide.
export function listPlacement(parent, animateMove) {
  let origins;
  return {
    insert(node, before) {
      if (node === before) return;
      if (!origins && node.parentNode === parent && !before?.inert) {
        origins = new Map();
        for (const child of parent.children) {
          if (child === node || (!child.inert && !child.hidden)) origins.set(child, child.getBoundingClientRect());
        }
      }
      if (node.parentNode === parent && parent.moveBefore) parent.moveBefore(node, before);
      else parent.insertBefore(node, before);
    },
    finish() {
      if (!origins) return;
      const moves = [];
      for (const [node, from] of origins) {
        if (node.parentNode !== parent || node.hidden || node.inert || !from.width) continue;
        const to = node.getBoundingClientRect();
        const x = from.left - to.left, y = from.top - to.top;
        if (x || y) moves.push({ node, x, y });
      }
      for (const { node, x, y } of moves) animateMove(node, x, y);
    },
  };
}
