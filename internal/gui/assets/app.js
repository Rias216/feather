// feather — window mode frontend.
//
// This file draws and nothing else. Every key, click and wheel notch is handed
// straight to Go, which routes it through exactly the same session code the
// terminal frontend uses; what comes back is pane output and a description of
// what the screen should look like. Keeping all the behaviour on one side is
// what stops the two modes from drifting apart.
//
// Two things here are more than drawing, and both are the same exception: a
// browser tile's frame and the pointer gestures over the tiles. Neither can be
// expressed in cells, so the page measures them in pixels and tells Go what it
// found — which tile was dropped on which edge, where a divider was dragged to.
// The decision is still Go's every time.

import { System, Events } from "/wails/runtime.js";

// Read lazily: the terminal library is a classic script, and reaching for it at
// module-evaluation time would tie startup to script ordering.
const Terminal = () => window.Terminal;

const cards = document.getElementById("cards");
const stage = document.getElementById("stage");
const dividerLayer = document.getElementById("dividers");
const dropLayer = document.getElementById("drops");
const rail = document.getElementById("rail");
const sidebar = document.getElementById("sidebar");

// The panel is built once and then updated a region at a time. Rebuilding it
// whole would be simpler, but the browser view holds a live viewport that must
// survive every other part of the panel being redrawn — and a mounted element
// is the only way to promise that.
sidebar.innerHTML =
  `<div id="side-resize" title="drag to resize the panel"></div>` +
  `<header id="side-head"></header>` +
  `<nav id="side-tabs"></nav>` +
  `<div id="side-views"><div id="side-view" class="side-body"></div>` +
  `<section id="browser-host" hidden></section></div>` +
  `<footer id="side-foot"></footer>`;
const sideHead = sidebar.querySelector("#side-head");
const sideTabs = sidebar.querySelector("#side-tabs");
const sideView = sidebar.querySelector("#side-view");
const sideFoot = sidebar.querySelector("#side-foot");

// Writes html into node only when it actually differs, so the reader's scroll
// position and any :hover survive a frame that changed nothing they can see.
function paint(node, html) {
  if (node.dataset.html === html) return false;
  node.innerHTML = html;
  node.dataset.html = html;
  return true;
}
const statusBar = document.getElementById("status");
const composer = document.getElementById("composer");
const overlay = document.getElementById("overlay");
const probeHost = document.getElementById("probe");

/** id -> { term, card, termEl, title, lastScroll, kind, frame, address, nav } */
const panes = new Map();
/** Output that arrived before its terminal existed. */
const early = new Map();
/** Which sidebar rows the reader has opened. Purely local: Go does not care. */
const expanded = new Set();

let cell = { w: 8, h: 17 };
let state = null;

const send = (msg) => System.invoke(JSON.stringify(msg));

// A webview that fails early fails silently, so anything that goes wrong goes
// back to Go over a channel that does not depend on the runtime bridge working.
const report = (what) => window.__featherLog?.(what);

// ---------------------------------------------------------------------------
// Measuring
// ---------------------------------------------------------------------------

// A timer rather than an animation frame: a window that is not painting yet
// never fires the latter, and measuring only needs layout, which
// getBoundingClientRect forces on its own.
const tick = () => new Promise((resolve) => setTimeout(resolve, 16));

// Go lays panes out in cells, so it needs to know exactly how big one is. The
// only authority on that is a real terminal with the real font, so we build one
// off-screen and measure what it produced. It takes a frame or two after open()
// before the renderer has measured the font, hence the retries.
async function measureCell(font) {
  probeHost.innerHTML = "";
  const term = new (Terminal())({ fontFamily: font.family, fontSize: font.size });
  term.open(probeHost);

  let size = null;
  for (let attempt = 0; attempt < 30 && !size; attempt++) {
    await tick();
    const screen = probeHost.querySelector(".xterm-screen");
    if (!screen || term.cols < 1 || term.rows < 1) continue;
    const box = screen.getBoundingClientRect();
    if (box.width > 0 && box.height > 0) {
      size = { w: box.width / term.cols, h: box.height / term.rows };
    }
  }
  term.dispose();
  probeHost.innerHTML = "";
  return size;
}

async function hello() {
  const style = getComputedStyle(document.documentElement);
  const family = style.getPropertyValue("--font").trim();
  const size = parseFloat(style.getPropertyValue("--font-size"));

  const measured = await measureCell({ family, size });
  if (!measured) {
    report("could not measure a terminal cell; falling back to an estimate");
  } else {
    cell = measured;
  }
  send({ t: "hello", cellW: cell.w, cellH: cell.h, pixelW: window.innerWidth, pixelH: window.innerHeight });
}

let resizeTimer = null;
window.addEventListener("resize", () => {
  // Re-measuring on every pixel of a window drag would be wasteful; the cell
  // size cannot change without the font changing anyway.
  clearTimeout(resizeTimer);
  document.body.classList.add("resizing");
  resizeTimer = setTimeout(() => {
    send({ t: "metrics", cellW: cell.w, cellH: cell.h, pixelW: window.innerWidth, pixelH: window.innerHeight });
    setTimeout(() => document.body.classList.remove("resizing"), 60);
  }, 40);
});

// ---------------------------------------------------------------------------
// Applying state
// ---------------------------------------------------------------------------

// Wails delivers an event's payload on `.data`, wrapping it in an array only
// when several were emitted. Indexing unconditionally would take the first
// *character* of a string payload, which is a maddening way to read an error.
const payload = (event) => (Array.isArray(event?.data) ? event.data[0] : event?.data);

Events.On("feather:state", (event) => apply(payload(event)));
Events.On("feather:data", (event) => {
  const chunk = payload(event);
  if (chunk) write(chunk.id, chunk.b64,chunk.generation);
});
Events.On("feather:fatal", (event) => {
  const message = payload(event);
  const node = document.createElement("div");
  node.id = "fatal";
  node.textContent = "feather: " + message;
  document.body.appendChild(node);
});

function write(id, b64,generation) {
  const bytes = decode(b64);
  const pane = panes.get(id);
  if(pane?.generation>generation)return;
 if (!pane?.term || pane.generation!==generation) {
    // The state message that creates this pane is on its way; hold the bytes
    // until it lands rather than losing the first thing a program prints.
    const pending=early.get(id);early.set(id,{generation, chunks:pending?.generation===generation?pending.chunks.concat([bytes]):[bytes]});
    return;
  }
  pane.term.write(bytes);
}

function decode(b64) {
  const binary = atob(b64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
  return bytes;
}

function apply(s) {
  if (!s) return;
  state = s;
  cell = { w: s.cellW || cell.w, h: s.cellH || cell.h };

  applyTheme(s);
  layoutStage(s);
  syncPanes(s);
  drawDividers(s);
  drawRail(s);
  drawSidebar(s);

  // Switching sessions replaces everything on the stage at once. A short fade
  // is the difference between the tiles having changed and the tiles having
  // been swapped out from under you.
  const active = s.rail?.active ?? 0;
  if (cards.dataset.session !== String(active)) {
    cards.dataset.session = String(active);
    cards.classList.remove("swap");
    void cards.offsetWidth;
    cards.classList.add("swap");
  }
  drawStatus(s);
  drawOverlay(s);
}

function applyTheme(s) {
  const root = document.documentElement.style;
  const t = s.theme;
  root.setProperty("--bg", t.background);
  root.setProperty("--surface", t.surface);
  root.setProperty("--surface-hi", t.surfaceHi);
  root.setProperty("--text", t.text);
  root.setProperty("--dim", t.dim);
  root.setProperty("--accent", t.accent);
  root.setProperty("--ok", t.ok);
  root.setProperty("--warn", t.warn);
  root.setProperty("--error", t.error);
  root.setProperty("--cell-w", cell.w + "px");
  root.setProperty("--cell-h", cell.h + "px");
  root.setProperty("--pad", s.pad + "px");
  if (s.font?.family) root.setProperty("--font", s.font.family);
  if (s.font?.size) root.setProperty("--font-size", s.font.size + "px");
}

// layoutStage keeps the two halves of the window exactly where Go put them:
// the tiles get the columns left of the sidebar, and the sidebar gets the rest.
function layoutStage(s) {
  const pad = s.pad;
  const side = s.sidebar || { open: false };
  const strip = s.rail || { open: false };
  const left = strip.open ? strip.x + strip.w : 0;
  const right = side.open ? side.x : s.cols;
  // The stage still starts where the window does, even with a rail in the way.
  // Tiles are positioned inside it from the columns Go gave them, and those are
  // counted from the window's edge; moving the stage would offset every one of
  // them by the width of the rail.
  stage.style.left = pad + "px";
  stage.style.top = pad + "px";
  stage.style.width = px(right * cell.w);
  stage.style.height = px((s.rows - 1) * cell.h);

  rail.hidden = !strip.open;
  if (strip.open) {
    rail.style.left = px(pad + strip.x * cell.w);
    rail.style.top = pad + "px";
    rail.style.width = px(strip.w * cell.w);
    rail.style.height = px((s.rows - 1) * cell.h);
  }

  // The composer floats over the tiles, so it lines up with them rather than
  // with the window — otherwise it would sit half under a panel.
  const tileLeft = pad + left * cell.w;
  const tileWidth = (right - left) * cell.w;
  const composerWidth = Math.min(680, tileWidth - 24);
  composer.style.width = px(composerWidth);
  composer.style.left = px(tileLeft + Math.round((tileWidth - composerWidth) / 2));

  sidebar.hidden = !side.open;
  if (side.open) {
    sidebar.style.left = px(pad + side.x * cell.w);
    sidebar.style.top = pad + "px";
    sidebar.style.width = px(side.w * cell.w);
    sidebar.style.height = px((s.rows - 1) * cell.h);
  }
}

const px = (v) => v + "px";

// cellsToPixels converts a rectangle Go described in cells, taking the outer
// padding into account. Positions inside the stage are relative to it, so the
// padding is already gone.
function tileBox(p) {
  return {
    left: p.x * cell.w,
    top: p.y * cell.h,
    width: p.w * cell.w,
    height: p.h * cell.h,
  };
}

function syncPanes(s) {
  const seen = new Set();

  for (const p of s.panes || []) {
    seen.add(p.id);
    
    let pane = panes.get(p.id);
    if (!pane || pane.kind !== p.kind || pane.generation!==p.generation) {
      if (pane) { const pending=early.get(p.id);disposePane(p.id);if(pending?.generation===p.generation)early.set(p.id,pending); }
      pane = createPane(p, s);
    }

    const box = tileBox(p);
    const { card } = pane;
    card.hidden = false;
    card.style.left = px(box.left);
    card.style.top = px(box.top);
    card.style.width = px(box.width);
    card.style.height = px(box.height);
    card.style.setProperty("--card-accent", p.accent);
    card.classList.toggle("focused", p.focused);
    card.classList.toggle("exited", p.exited);
    card.classList.toggle("marked", p.marked);

    drawTitle(pane, p);
    syncTerm(pane,p);
  }

  // A pane missing from this session's list may still be running in another
  // one. Those are hidden and kept — their terminal holds the only copy of
  // their scrollback, and switching away from a session is not a reason to
  // lose it.
  const alive = new Set(s.alive || []);
  for (const id of [...panes.keys()]) {
    if (seen.has(id)) continue;
    if (alive.has(id)) {
      const pane = panes.get(id);
      pane.card.hidden = true;
      pane.term?.blur();
      continue;
    }
    disposePane(id);
  }
}

function disposePane(id) {
  const pane = panes.get(id);
  if (!pane) return;
  pane.term?.dispose();
  pane.card.remove();
  panes.delete(id);
  early.delete(id);
}

function syncTerm(pane, p) {
  const { termEl, term } = pane;
  // The terminal sits at the inner rectangle Go worked out, which leaves
  // exactly one cell of frame on every side.
  termEl.style.left = px((p.ix - p.x) * cell.w);
  termEl.style.top = px((p.iy - p.y) * cell.h);
  termEl.style.width = px(p.iw * cell.w);
  termEl.style.height = px(p.ih * cell.h);

  if (term.cols !== p.iw || term.rows !== p.ih) {
    if (p.iw > 0 && p.ih > 0) term.resize(p.iw, p.ih);
  }
  syncScroll(pane, p);

  // xterm only draws its cursor when it believes it has focus, and feather
  // decides who is focused, not the DOM.
  if (p.focused && !typingInChrome()) term.focus();
  else term.blur();
}

function createPane(p, s) {
  const card = document.createElement("div");
  card.className = "card kind-" + p.kind;
  card.dataset.id = String(p.id);

  const title = document.createElement("div");
  title.className = "title";
  card.appendChild(title);
  cards.appendChild(card);

  const pane = { generation:p.generation,kind: p.kind, card, title, lastScroll: 0 };
  panes.set(p.id, pane);

  buildTerm(pane,p,s);
  return pane;
}

function buildTerm(pane, p, s) {
  const termEl = document.createElement("div");
  termEl.className = "term";
  pane.card.appendChild(termEl);

  const term = new (Terminal())({
    fontFamily: s.font?.family,
    fontSize: s.font?.size,
    theme: xtermTheme(s.theme),
    scrollback: 5000,
    // Input is feather's business; this widget only ever displays.
    disableStdin: true,
    cursorBlink: true,
    allowProposedApi: true,
  });
  term.open(termEl);
  // Every key is handled at the document level and routed through Go, so the
  // terminal must not act on any of them itself.
  term.attachCustomKeyEventHandler(() => false);

  pane.term = term;
  pane.termEl = termEl;
  const pending=early.get(p.id);if(pending?.generation===p.generation)for(const chunk of pending.chunks)term.write(chunk);
  early.delete(p.id);
}

function xtermTheme(t) {
  const a = t.ansi || [];
  return {
    background: t.terminal.background,
    foreground: t.terminal.foreground,
    cursor: t.terminal.cursor,
    cursorAccent: t.terminal.background,
    selectionBackground: t.terminal.selectionBackground,
    black: a[0], red: a[1], green: a[2], yellow: a[3],
    blue: a[4], magenta: a[5], cyan: a[6], white: a[7],
    brightBlack: a[8], brightRed: a[9], brightGreen: a[10], brightYellow: a[11],
    brightBlue: a[12], brightMagenta: a[13], brightCyan: a[14], brightWhite: a[15],
  };
}

// syncScroll keeps the widget's viewport where feather thinks it is. Go counts
// lines back from the live edge; xterm counts absolute buffer lines.
function syncScroll(pane, p) {
  if (pane.lastScroll === p.scroll) return;
  pane.lastScroll = p.scroll;
  const base = pane.term.buffer.active.baseY;
  pane.term.scrollToLine(Math.max(0, base - p.scroll));
}

// ---------------------------------------------------------------------------
// Tile headers
// ---------------------------------------------------------------------------

function drawTitle(pane, p) {
  const badges = [];
  if (p.marked) badges.push(`<i class="badge mark" title="marked for a shared prompt">◉</i>`);
  if (p.bell) badges.push(`<i class="badge bell" title="rang the bell">▲</i>`);
  else if (p.activity) badges.push(`<i class="badge activity" title="producing output">●</i>`);
  if (p.scroll > 0) badges.push(`<i class="badge scroll" title="scrolled back">↑${p.scroll}</i>`);
  if (p.exited) {
    badges.push(
      `<i class="badge exit${p.exitCode === 0 ? " clean" : ""}" title="the program finished">exit ${p.exitCode}</i>`,
    );
  }

  // The name is the agent; what it actually runs is quieter beside it. A row
  // of identical "python.exe"s tells nobody which pane is which.
  const name = p.label || p.title;
  const sub = subtitle(p.label, p.title);

  const html =
    `<span class="grip" data-grip="${p.id}" title="drag onto another tile's edge to move it there">` +
    `<b class="num">${p.n}</b>` +
    (p.icon ? `<i class="icon">${esc(p.icon)}</i>` : "") +
    `<span class="name">${esc(name)}</span>` +
    (sub ? `<span class="sub" title="${esc(p.dir || "")}">${esc(sub)}</span>` : "") +
    `</span>` +
    `<span class="badges">${badges.join("")}</span>` +
    `<span class="tools">` +
    tool(p.id, "mark", "◉", p.marked ? "unmark" : "mark for a shared prompt") +
    tool(p.id, "splitBeside", "▥", "split beside") +
    tool(p.id, "splitBelow", "▤", "split below") +
    tool(p.id, "zoom", "⤢", "zoom") +
    (p.exited ? tool(p.id, "restart", "⟳", "restart") : "") +
    tool(p.id, "close", "✕", "close", "danger") +
    `</span>`;

  if (pane.title.dataset.html !== html) {
    pane.title.innerHTML = html;
    pane.title.dataset.html = html;
  }
}

// Go sends "agent · what it is running". The agent's name is the heading; the
// rest is the subtitle, and there is nothing to say when they are the same.
function subtitle(label, title) {
  if (!title || !label || title === label) return "";
  const joined = label + " · ";
  return title.startsWith(joined) ? title.slice(joined.length) : title;
}

function tool(id, action, glyph, label, extra = "") {
  return `<button class="tool ${extra}" data-tile="${id}" data-do="${action}" title="${esc(label)}" tabindex="-1">${glyph}</button>`;
}

// ---------------------------------------------------------------------------
// Dividers
// ---------------------------------------------------------------------------

// Every boundary between two tiles gets a handle sitting in the gap. Go worked
// out where they are; dragging one reports a cell position back, and Go decides
// what that does to the weights.
function drawDividers(s) {
  const wanted = s.dividers || [];
  const html = wanted
    .map(
      (d) =>
        `<button class="divider is-${d.dir}" data-id="${d.id}" data-dir="${d.dir}" ` +
        `style="left:${d.x * cell.w}px;top:${d.y * cell.h}px;width:${d.w * cell.w}px;height:${d.h * cell.h}px" ` +
        `tabindex="-1" title="drag to resize · double-click to even out"><i></i></button>`,
    )
    .join("");
  if (dividerLayer.dataset.html !== html) {
    dividerLayer.innerHTML = html;
    dividerLayer.dataset.html = html;
  }
}

dividerLayer.addEventListener("pointerdown", (e) => {
  const handle = e.target.closest(".divider");
  if (!handle || e.button !== 0) return;
  e.preventDefault();
  handle.setPointerCapture(e.pointerId);
  handle.classList.add("dragging");
  dividerLayer.classList.add("resizing");
  // Tiles animate into a new layout, but not while a pointer is already
  // moving the edge: there, the drag is the animation.
  document.body.classList.add("resizing");
  send({ t: "dragStart", id: Number(handle.dataset.id), dir: handle.dataset.dir });
});

dividerLayer.addEventListener("pointermove", (e) => {
  const handle = e.target.closest(".divider");
  if (!handle?.classList.contains("dragging")) return;
  e.preventDefault();
  const at = toCell(e);
  send({ t: "dragTo", x: at.x, y: at.y });
});

for (const kind of ["pointerup", "pointercancel", "lostpointercapture"]) {
  dividerLayer.addEventListener(kind, (e) => {
    const handle = e.target.closest(".divider");
    if (!handle?.classList.contains("dragging")) return;
    handle.classList.remove("dragging");
    dividerLayer.classList.remove("resizing");
    document.body.classList.remove("resizing");
    send({ t: "dragEnd" });
  });
}

dividerLayer.addEventListener("dblclick", (e) => {
  if (!e.target.closest(".divider")) return;
  e.preventDefault();
  send({ t: "cmd", do: "even" });
});

// ---------------------------------------------------------------------------
// Rearranging: dragging tiles, and dragging things onto tiles
// ---------------------------------------------------------------------------

const DRAG_THRESHOLD = 6;
let drag = null;

// dropZoneFor picks the edge the pointer is nearest, so every drop over a tile
// resolves to a side. The side edges put the tile beside the target; the top and
// bottom edges open a row, which is how a column of tiles becomes a grid.
function dropZoneFor(box, x, y) {
  const fromLeft = (x - box.left) / Math.max(1, box.width);
  const fromTop = (y - box.top) / Math.max(1, box.height);
  const edges = [
    ["left", fromLeft],
    ["right", 1 - fromLeft],
    ["up", fromTop],
    ["down", 1 - fromTop],
  ];
  return edges.reduce((best, edge) => (edge[1] < best[1] ? edge : best))[0];
}

function stageOffset() {
  const box = stage.getBoundingClientRect();
  return { x: box.left, y: box.top };
}

function tileUnder(clientX, clientY) {
  const origin = stageOffset();
  const x = clientX - origin.x;
  const y = clientY - origin.y;
  for (const p of state?.panes || []) {
    const box = tileBox(p);
    if (x >= box.left && x < box.left + box.width && y >= box.top && y < box.top + box.height) {
      return { pane: p, box, x, y };
    }
  }
  return null;
}

function beginDrag(kind, e, payloadValue, label) {
  drag = {
    kind,
    payload: payloadValue,
    label,
    startX: e.clientX,
    startY: e.clientY,
    active: false,
    target: null,
    zone: null,
  };
  window.addEventListener("pointermove", onDragMove);
  window.addEventListener("pointerup", onDragEnd);
  window.addEventListener("pointercancel", cancelDrag);
}

function onDragMove(e) {
  if (!drag) return;
  if (!drag.active) {
    if (Math.hypot(e.clientX - drag.startX, e.clientY - drag.startY) < DRAG_THRESHOLD) return;
    drag.active = true;
    document.body.classList.add("dragging");
    showGhost(drag.label);
  }
  e.preventDefault();
  moveGhost(e.clientX, e.clientY);

  const hit = tileUnder(e.clientX, e.clientY);
  drag.target = hit ? hit.pane.id : null;
  drag.zone = hit ? dropZoneFor(hit.box, hit.x, hit.y) : null;
  // Dropping a tile on itself is the one gesture with nothing to do.
  if (drag.kind === "tile" && drag.target === drag.payload) {
    drag.target = null;
    drag.zone = null;
  }
  paintDropZone();
}

function onDragEnd() {
  const current = drag;
  cancelDrag();
  if (!current?.active || !current.target || !current.zone) return;
  if (current.kind === "tile") {
    send({ t: "move", id: current.payload, target: current.target, dir: current.zone });
  } else if (current.kind === "opener") {
    send({
      t: "openAt",
      agent: current.payload.name,
      do: current.payload.kind,
      target: current.target,
      dir: current.zone,
    });
  } else if (current.kind === "link") {
    send({ t: "openAt", url: current.payload, target: current.target, dir: current.zone });
  }
}

function cancelDrag() {
  drag = null;
  document.body.classList.remove("dragging");
  window.removeEventListener("pointermove", onDragMove);
  window.removeEventListener("pointerup", onDragEnd);
  window.removeEventListener("pointercancel", cancelDrag);
  hideGhost();
  dropLayer.innerHTML = "";
  dropLayer.dataset.html = "";
}

function paintDropZone() {
  if (!drag?.target || !drag.zone) {
    dropLayer.innerHTML = "";
    dropLayer.dataset.html = "";
    return;
  }
  const p = (state?.panes || []).find((pane) => pane.id === drag.target);
  if (!p) return;
  const box = tileBox(p);
  const half = { left: box.left, top: box.top, width: box.width, height: box.height };
  if (drag.zone === "left") half.width = box.width / 2;
  else if (drag.zone === "right") {
    half.left = box.left + box.width / 2;
    half.width = box.width / 2;
  } else if (drag.zone === "up") half.height = box.height / 2;
  else {
    half.top = box.top + box.height / 2;
    half.height = box.height / 2;
  }
  // Saying where it will land beats making anyone infer it from a rectangle.
  const where = { left: "left of", right: "right of", up: "above", down: "below" }[drag.zone];
  const what = drag.kind === "tile" ? "move" : "open";
  const html =
    `<div class="drop-outline" style="left:${box.left}px;top:${box.top}px;width:${box.width}px;height:${box.height}px"></div>` +
    `<div class="drop-half is-${drag.zone}" style="left:${half.left}px;top:${half.top}px;width:${half.width}px;height:${half.height}px">` +
    `<span class="drop-label">${esc(what)} ${where} ${esc(p.label || p.title)}</span></div>`;
  if (dropLayer.dataset.html !== html) {
    dropLayer.innerHTML = html;
    dropLayer.dataset.html = html;
  }
}

let ghost = null;
function showGhost(label) {
  ghost = document.createElement("div");
  ghost.className = "drag-ghost";
  ghost.textContent = label;
  document.body.appendChild(ghost);
}
function moveGhost(x, y) {
  if (ghost) ghost.style.transform = `translate(${x + 14}px, ${y + 14}px)`;
}
function hideGhost() {
  ghost?.remove();
  ghost = null;
}

// A tile is picked up by its header. The buttons in the header are not part of
// the grip, or every click on one would start a drag first.
cards.addEventListener("pointerdown", (e) => {
  const grip = e.target.closest?.(".grip");
  if (!grip || e.button !== 0) return;
  const id = Number(grip.dataset.grip);
  send({ t: "focus", id });
  const pane = (state?.panes || []).find((p) => p.id === id);
  beginDrag("tile", e, id, pane ? `${pane.n} ${pane.title}` : "tile");
});

cards.addEventListener("mousedown", (e) => {
  const button = e.target.closest?.(".tool");
  if (!button) return;
  e.preventDefault();
  e.stopPropagation();
  send({ t: "tile", id: Number(button.dataset.tile), do: button.dataset.do });
});

// ---------------------------------------------------------------------------
// Sidebar
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// The session rail
// ---------------------------------------------------------------------------
//
// One row per session in the window. They are all running whether or not they
// are on screen, so each row carries enough to be read without switching to
// it: how many tiles, how many of those are working, and whether any of them
// rang the bell.

rail.innerHTML = `<div id="rail-list"></div><footer id="rail-foot"></footer>`;
const railList = rail.querySelector("#rail-list");
const railFoot = rail.querySelector("#rail-foot");

function drawRail(s) {
  const strip = s.rail || { open: false };
  if (!strip.open) return;
  // A repaint mid-rename would take the field out from under the typing.
  if (railList.querySelector(".rail-rename")) return;

  const rows = (strip.items || [])
    .map((item, i) => {
      // One bar per tile, coloured by what that tile is doing. It says the
      // size and the shape of a session in the same glance, which a count
      // never could.
      const bars = (item.states || [])
        .slice(0, 12)
        .map((state) => `<i class="bar ${state}"></i>`)
        .join("");
      return (
        `<button class="rail-row${item.active ? " on" : ""}" data-session="${i}" ` +
        `style="--i:${i}" title="${esc(item.dir)}">` +
        `<span class="rail-name">${esc(item.name)}` +
        (item.bell ? `<i class="rail-bell" title="rang the bell">▲</i>` : "") +
        `</span>` +
        `<span class="rail-meta">` +
        `<span class="rail-bars">${bars}</span>` +
        `<span class="rail-count">${item.tiles}</span>` +
        `</span>` +
        `<span class="rail-x" data-session-close="${i}" role="button" ` +
        `title="close this session and everything running in it">×</span>` +
        `</button>`
      );
    })
    .join("");

  if (paint(railList, `<span class="rail-marker"></span>${rows}`)) moveRailMarker();
  else moveRailMarker();

  paint(
    railFoot,
    `<button class="rail-new" data-session-do="new" title="open another session · ${esc(s.status.leader)} S">` +
      `<i>＋</i><span>Session</span></button>`,
  );
}

// The marker is one element that slides between rows rather than a border that
// blinks from one to the next. It is the difference between a list that
// changes and a list that moves.
function moveRailMarker() {
  const marker = railList.querySelector(".rail-marker");
  const active = railList.querySelector(".rail-row.on");
  if (!marker || !active) return;
  marker.style.transform = `translateY(${active.offsetTop}px)`;
  marker.style.height = px(active.offsetHeight);
  marker.style.opacity = "1";
}

rail.addEventListener("mousedown", (e) => {
  if (e.target.closest(".rail-rename")) return;
  e.preventDefault();

  const create = e.target.closest("[data-session-do]");
  if (create) {
    send({ t: "session", do: create.dataset.sessionDo });
    return;
  }
  const close = e.target.closest("[data-session-close]");
  if (close) {
    send({ t: "session", do: "close", index: Number(close.dataset.sessionClose) });
    return;
  }
  const row = e.target.closest("[data-session]");
  if (row) send({ t: "session", index: Number(row.dataset.session) });
});

// Double-clicking a name edits it in place. A session called "session 3" is a
// session you will have to open to remember the point of.
rail.addEventListener("dblclick", (e) => {
  const row = e.target.closest("[data-session]");
  if (!row) return;
  e.preventDefault();
  const label = row.querySelector(".rail-name");
  if (!label || label.querySelector(".rail-rename")) return;

  const index = Number(row.dataset.session);
  const before = label.textContent.trim();
  const field = document.createElement("input");
  field.className = "rail-rename";
  field.value = before;
  field.spellcheck = false;
  label.textContent = "";
  label.appendChild(field);
  field.focus();
  field.select();

  let done = false;
  const finish = (commit) => {
    if (done) return;
    done = true;
    const name = field.value.trim();
    field.remove();
    label.textContent = commit && name ? name : before;
    if (commit && name && name !== before) send({ t: "session", do: "rename", index, text: name });
    // Whatever happened, the next frame draws the rail from state again.
    if (state) drawRail(state);
  };
  field.addEventListener("keydown", (event) => {
    event.stopPropagation();
    if (event.key === "Enter") finish(true);
    if (event.key === "Escape") finish(false);
  });
  field.addEventListener("blur", () => finish(true));
});

let swapTimer = 0;

function drawSidebar(s) {
  const side = s.sidebar;
  syncBrowserSidebar(s);
  if (!side?.open) return;

  const space = side.space;
  paint(
    sideHead,
    `<span class="side-title">` +
      `<b>${esc(space.name || "feather")}</b>` +
      (space.branch ? `<i class="branch" title="checked out branch">⎇ ${esc(space.branch)}</i>` : "") +
      `<button class="side-path" data-directory="workspace" ` +
      `title="${esc(space.path)} · click to start new tiles somewhere else">` +
      `${esc(space.path)}</button>` +
      `</span>` +
      `<button class="side-icon" data-cmd="palette" title="command palette · ${esc(s.status.leader)} p">⌕</button>` +
      `<button class="side-icon" data-cmd="sidebar" title="hide the panel · ${esc(s.status.leader)} w">»</button>`,
  );

  paint(
    sideTabs,
    tab(side.tab, "tiles", "Tiles", side.items.length) +
      tab(side.tab, "browser", "Browser", (side.browserTabs || []).length) +
      tab(side.tab, "activity", "Activity", side.events.length) +
      tab(side.tab, "keys", "Keys", 0),
  );

  paint(
    sideFoot,
    `<button class="side-new" data-cmd="palette">` +
      `<span>＋ New tile</span><em>${esc(s.status.leader)} p</em></button>` +
      `<button class="side-icon" data-cmd="prompt" title="prompt every marked pane · ${esc(s.status.leader)} enter">❯</button>` +
      `<button class="side-icon" data-cmd="help" title="the whole keymap · ${esc(s.status.leader)} ?">?</button>`,
  );

  // The browser keeps its own mounted view; the others are redrawn from state.
  sideView.hidden = side.tab === "browser";
  if (side.tab === "browser") return;

  const face =
    side.tab === "activity" ? activityHTML(side)
    : side.tab === "keys" ? keysHTML(side, s.status.leader)
    : tilesHTML(side, s);

  const scrolled = sideView.scrollTop;
  if (paint(sideView, face)) sideView.scrollTop = scrolled;
  if (sideView.dataset.tab !== side.tab) {
    sideView.dataset.tab = side.tab;
    sideView.classList.remove("swap");
    // Reading a layout property is what lets the animation start again.
    void sideView.offsetWidth;
    sideView.classList.add("swap");
    sideView.scrollTop = 0;
    // And off again once it has played. The panel is repainted about once a
    // second — the elapsed times in it tick — so a rule that stayed on would
    // send every row back through its entrance every second.
    clearTimeout(swapTimer);
    swapTimer = setTimeout(() => sideView.classList.remove("swap"), 700);
  }
}

function tab(active, name, label, count) {
  return (
    `<button class="side-tab${active === name ? " on" : ""}" data-tab="${name}">` +
    `<span>${label}</span>${count ? `<i>${count}</i>` : ""}</button>`
  );
}

// The tiles view answers three questions, in the order anyone has them: who
// needs me, what is everything doing, and what has been changed on disk. The
// stats, the sparklines and the launcher wall that used to live here answered
// none of them — a tile count is visible by counting tiles.
function tilesHTML(side, s) {
  return (
    headlineHTML(side) +
    label("Tiles", `${side.items.length}`) +
    `<div class="tile-list">${side.items.map(tileRowHTML).join("")}</div>` +
    changesHTML(side) +
    openersHTML(side, s)
  );
}

// The headline is the whole reason the panel is worth its width. With four
// agents running, the one that needs you is the one that stopped moving, and
// every other signal on screen — scrolling text, spinners — points at the ones
// that do not.
function headlineHTML(side) {
  const want = side.attention;
  if (!want) {
    const busy = side.space.busy;
    return (
      `<div class="headline calm">` +
      `<i class="dot"></i>` +
      `<span class="head-text"><span>${busy ? `${busy} working` : "All quiet"}</span>` +
      `<em>nothing is waiting on you</em></span>` +
      `<u>${esc(side.space.uptime)}</u></div>`
    );
  }
  const gone = want.state === "exited";
  const others = want.count > 1 ? `, and ${want.count - 1} more` : "";
  return (
    `<button class="headline ${gone ? "gone" : "wants"}" data-goto="${want.pane}" ` +
    `title="${esc(want.text || "")}">` +
    `<i class="dot"></i>` +
    `<span class="head-text">` +
    // One flex item, or the column would break the sentence after the name.
    `<span><b>${want.n} ${esc(want.label)}</b> ` +
    `${gone ? "has exited" : "is waiting for you"}${others}</span>` +
    (want.text ? `<em>${esc(want.text)}</em>` : "") +
    `</span><u>${esc(want.since)}</u><span class="head-go">→</span></button>`
  );
}

// changesOpen is the page's own state: whether the file list is showing the
// first handful or all of them.
let changesOpen = false;
const changesShort = 6;

// What the agents have actually done. It is the only thing in the window that
// is not in a terminal somewhere, and after watching one work for five minutes
// it is the thing anybody wants.
function changesHTML(side) {
  const tree = side.repo;
  if (!tree?.git) return "";
  const head =
    (tree.behind ? `<u class="behind" title="commits to pull">↓${tree.behind}</u>` : "") +
    (tree.ahead ? `<u class="ahead" title="commits not pushed">↑${tree.ahead}</u>` : "") +
    (tree.total ? `${tree.total} file${tree.total === 1 ? "" : "s"}` : "clean");

  if (tree.err) {
    return labelHTML("Changes", "") + `<p class="changes-note bad">${esc(tree.err)}</p>`;
  }
  if (!tree.files?.length) {
    return (
      labelHTML("Changes", head) +
      `<p class="changes-note">Nothing has been touched since the last commit.</p>`
    );
  }

  const shown = changesOpen ? tree.files : tree.files.slice(0, changesShort);
  const rows = shown
    .map(
      (f, i) =>
        `<li class="change ${codeClass(f.code)}${f.staged ? " staged" : ""}" ` +
        `style="--i:${i}" title="${esc(f.path)}${f.staged ? " · staged" : ""}">` +
        `<i>${esc(f.code)}</i><b>${esc(f.name)}</b>` +
        `<span>${esc(f.dir)}</span>` +
        `<em>${esc(f.age)}</em></li>`,
    )
    .join("");
  const rest = tree.files.length - shown.length;
  return (
    labelHTML("Changes", head) +
    `<ul class="change-list">${rows}</ul>` +
    (rest > 0 || changesOpen
      ? `<button class="ghost more" data-changes="toggle">` +
        (changesOpen ? "show less" : `${rest} more…`) +
        `</button>`
      : "")
  );
}

// The status letter git uses, turned into something to colour by.
function codeClass(code) {
  switch (code) {
    case "A":
      return "add";
    case "D":
      return "del";
    case "R":
    case "C":
      return "mov";
    case "?":
      return "new";
    case "U":
      return "bad";
    default:
      return "mod";
  }
}

// One strip of openers, because dragging one onto a tile's edge is the only way
// to place a tile exactly where you want it with the mouse. Everything else
// about launching — the keys, the ones that are missing, the presets — belongs
// to the palette, which does it better and is one keypress away.
function openersHTML(side, s) {
  const ready = (side.openers || []).filter((o) => o.ready);
  if (!ready.length) return "";
  return (
    label("Open", `drag onto a tile · ${s.status.leader} p for all`) +
    `<div class="openers">` +
    ready
      .map(
        (o) =>
          `<button class="opener" data-opener="${esc(o.name)}" data-kind="${o.kind}" ` +
          `style="--opener-accent:${o.accent || "var(--accent)"}" ` +
          `title="click to open beside the focused tile · drag onto an edge to place it">` +
          `<i>${esc(o.icon)}</i><span>${esc(o.name)}</span></button>`,
      )
      .join("") +
    `</div>`
  );
}

function label(text, note) {
  return labelHTML(text, note ? esc(note) : "");
}

// The same header, for the few notes that carry markup of their own — the
// ahead/behind arrows, which want colours of their own.
function labelHTML(text, note) {
  return `<div class="side-label"><span>${esc(text)}</span>${note ? `<i>${note}</i>` : ""}</div>`;
}

function tileRowHTML(item, i) {
  const open = expanded.has(item.id);
  const kids = item.children || [];
  // The last line the pane printed, rather than its directory: every tile in a
  // session usually shares a directory, and none of them share this.
  const detail = item.kind === "browser" ? item.url || "new tab" : item.line || "";
  const badge = item.exited ? `exit ${item.exitCode}` : item.work;
  const since = item.since && item.since !== "0s" ? item.since : "";
  const sub = subtitle(item.label, item.title);

  let body =
    `<div class="tile-row${item.focused ? " on" : ""}${item.exited ? " done" : ""}" ` +
    `data-row="${item.id}" style="--row-accent:${item.accent};--i:${i}" role="button" tabindex="-1">` +
    `<div class="row-top">` +
    `<b class="row-num">${item.n}</b>` +
    `<i class="row-icon">${esc(item.icon || "▪")}</i>` +
    `<span class="row-name">${esc(item.label || item.title)}</span>` +
    (sub ? `<em class="row-sub">${esc(sub)}</em>` : "") +
    (item.marked ? `<i class="row-mark" title="marked for a shared prompt">◉</i>` : "") +
    (item.bell ? `<i class="row-bell" title="rang the bell">▲</i>` : "") +
    `<span class="row-work ${item.work}">${esc(badge)}` +
    (since ? `<u>${esc(since)}</u>` : "") +
    `</span>` +
    `<i class="row-chevron${open ? " open" : ""}">›</i>` +
    `</div>` +
    (detail
      ? `<div class="row-line${item.kind === "browser" ? " path" : ""}" ` +
        `title="${esc(detail)}">${esc(detail)}</div>`
      : "") +
    `</div>`;

  if (!open) return body;

  const children = kids.length
    ? kids
        .map(
          (c) =>
            `<li style="--depth:${c.depth}"><i>${c.depth > 1 ? "└" : "├"}</i>` +
            `<span>${esc(c.name)}</span><em>${c.pid}</em></li>`,
        )
        .join("")
    : `<li class="none"><span>nothing spawned</span></li>`;

  body +=
    `<div class="tile-detail">` +
    `<div class="detail-facts">` +
    `<span><i>running</i>${esc(item.age)}</span>` +
    (item.kind === "browser" ? "" : `<span><i>under it</i>${kids.length}</span>`) +
    (item.dir ? `<span class="wide"><i>in</i>${esc(item.dir)}</span>` : "") +
    `</div>` +
    (item.kind === "browser" ? "" : `<ul class="kid-list">${children}</ul>`) +
    `<div class="detail-actions">` +
    `<button data-tile="${item.id}" data-do="mark">${item.marked ? "unmark" : "mark"}</button>` +
    `<button data-tile="${item.id}" data-do="zoom">zoom</button>` +
    `<button data-tile="${item.id}" data-do="restart">${item.kind === "browser" ? "reload" : "restart"}</button>` +
    (item.kind === "browser"
      ? ""
      : `<button data-directory="restart" data-pane="${item.id}">restart elsewhere…</button>`) +
    `<button class="danger" data-tile="${item.id}" data-do="close">close</button>` +
    `</div></div>`;
  return body;
}

function activityHTML(side) {
  if (!side.events.length) {
    return empty("Nothing has happened yet.", "Opens, exits, bells and page loads land here.");
  }
  const rows = side.events
    .map(
      (e) =>
        `<li class="event ${e.level}">` +
        `<time>${esc(e.at)}</time>` +
        (e.pane ? `<b>${e.pane}</b>` : `<b class="none">·</b>`) +
        `<span>${esc(e.text)}</span></li>`,
    )
    .join("");
  return `<ul class="event-list">${rows}</ul>`;
}

function empty(title, note) {
  return `<div class="side-empty"><b>${esc(title)}</b>${note ? `<span>${esc(note)}</span>` : ""}</div>`;
}

function keysHTML(side, leader) {
  const sections = (side.keys || [])
    .map(
      (section) =>
        `<div class="key-section"><h3>${esc(section.name)}</h3>` +
        section.rows
          .map(
            (row) =>
              `<div class="key-row"><kbd>${esc(row[0])}</kbd><span>${esc(row[1])}</span></div>`,
          )
          .join("") +
        `</div>`,
    )
    .join("");
  return (
    `<p class="keys-lede">Hold <kbd>${esc(leader)}</kbd>, let go, then press:</p>` + sections
  );
}

sidebar.addEventListener("mousedown", (e) => {
  const goto = e.target.closest("[data-goto]");
  if (goto) {
    e.preventDefault();
    send({ t: "focus", id: Number(goto.dataset.goto) });
    return;
  }
  const more = e.target.closest("[data-changes]");
  if (more) {
    e.preventDefault();
    changesOpen = !changesOpen;
    if (state) drawSidebar(state);
    return;
  }
  const cmd = e.target.closest("[data-cmd]");
  if (cmd) {
    e.preventDefault();
    send({ t: "cmd", do: cmd.dataset.cmd });
    return;
  }
  const tabButton = e.target.closest("[data-tab]");
  if (tabButton) {
    e.preventDefault();
    send({ t: "side", tab: tabButton.dataset.tab });
    return;
  }
  const action = e.target.closest("[data-tile]");
  if (action) {
    e.preventDefault();
    send({ t: "tile", id: Number(action.dataset.tile), do: action.dataset.do });
    return;
  }
  const row = e.target.closest("[data-row]");
  if (row) {
    e.preventDefault();
    const id = Number(row.dataset.row);
    // One click does both: the tile comes to the front, and the row opens to
    // show what is running under it. Clicking again closes it.
    send({ t: "focus", id });
    if (expanded.has(id)) expanded.delete(id);
    else expanded.add(id);
    // Redrawn here rather than waiting for the next frame, because opening a
    // row is this page's own state and Go has no opinion about it.
    if (state) drawSidebar(state);
  }
});

// The openers are the quickest way to add a tile: click to put one beside the
// focused tile, or drag it onto the edge you want it on.
sidebar.addEventListener("pointerdown", (e) => {
  const opener = e.target.closest("[data-opener]");
  if (!opener || e.button !== 0 || opener.classList.contains("missing")) return;
  beginDrag(
    "opener",
    e,
    { name: opener.dataset.opener, kind: opener.dataset.kind },
    opener.dataset.opener,
  );
});

sidebar.addEventListener("click", (e) => {
  const opener = e.target.closest("[data-opener]");
  if (!opener || drag?.active) return;
  if (opener.classList.contains("missing")) return;
  const kind = opener.dataset.kind;
  if (kind === "browser") send({ t: "cmd", do: "browser" });
  else if (kind === "preset") send({ t: "openAt", agent: opener.dataset.opener, do: "preset" });
  else send({ t: "openAt", agent: opener.dataset.opener, target: 0, dir: "right" });
});

// ---------------------------------------------------------------------------
// Status bar
// ---------------------------------------------------------------------------

function drawStatus(s) {
  const status = s.status;
  drawComposer(s);

  if (s.prompt) {
    // The composer above says everything; the bar underneath stays quiet.
    statusBar.classList.add("prompt");
    statusBar.innerHTML =
      `<span class="pill toast-info">typing one prompt for ` +
      `${(s.prompt.targets || []).length} pane${(s.prompt.targets || []).length === 1 ? "" : "s"}</span>` +
      `<span class="spacer"></span>` +
      `<span class="pill">esc cancels</span>`;
    return;
  }
  statusBar.classList.remove("prompt");

  let left = "";
  if (status.mode === "leader") {
    left = `<span class="leader-badge">${esc(status.leader)}</span>`;
    for (const [key, what] of status.hints || []) {
      left += `<span class="hint"><b>${esc(key)}</b><span>${esc(what)}</span></span>`;
    }
  } else if (status.mode === "scroll") {
    left =
      `<span class="leader-badge warn">SCROLL</span>` +
      `<span class="hint"><b>↑${status.scroll}</b></span>` +
      `<span class="hint"><span>j/k line · f/b page · g top · G live · esc done</span></span>`;
  } else {
    for (const chip of status.chips || []) {
      const classes = ["chip"];
      if (chip.focused) classes.push("focused");
      if (chip.exited) classes.push("exited");
      else if (chip.bell) classes.push("bell");
      else if (chip.activity) classes.push("activity");
      const mark = chip.marked ? "◉" : "";
      left +=
        `<span class="${classes.join(" ")}" style="--chip-accent:${chip.accent}" data-focus="${chip.id}">` +
        `<span class="num">${mark}${chip.n}</span>` +
        (chip.icon ? `<span>${esc(chip.icon)}</span>` : "") +
        `<span>${esc(chip.label)}</span></span>`;
    }
  }

  let right = `<span class="spacer"></span>`;
  if (status.toast) {
    right += `<span class="pill toast-${status.toast.level}">${esc(status.toast.text)}</span>`;
  } else {
    if (status.zoom) right += `<span class="pill zoom">zoom</span>`;
    if (status.marked > 0) right += `<span class="pill marked">◉${status.marked}</span>`;
    if (status.layout) right += `<span class="pill" data-cmd="layout" title="cycle the layout">${esc(status.layout)}</span>`;
    if (!s.sidebar?.open) right += `<span class="pill" data-cmd="sidebar" title="show the panel">«</span>`;
    right += `<span class="pill" data-cmd="help">${esc(status.leader)} ?</span>`;
  }
  statusBar.innerHTML = left + right;
}

// The prompt is the one thing feather does that a multiplexer cannot, so it
// gets a surface of its own rather than a caret in the status bar. It floats
// over the tiles instead of taking a row from them: the layout is Go's, in
// cells, and a composer that changed it would move every pane on the screen.
function drawComposer(s) {
  if (!s.prompt) {
    composer.hidden = true;
    composer.dataset.html = "";
    return;
  }
  const targets = s.prompt.targets || [];
  const chips = targets.map((name) => `<i>${esc(name)}</i>`).join("");
  paint(
    composer,
    `<div class="composer-head">` +
      `<b>Prompt ${targets.length} pane${targets.length === 1 ? "" : "s"}</b>` +
      `<span class="composer-targets">${chips}</span>` +
      `</div>` +
      `<div class="composer-line">` +
      `<span class="composer-arrow">❯</span>` +
      `<span class="composer-text">${esc(s.prompt.head)}<i class="caret"></i>${esc(s.prompt.tail)}` +
      (s.prompt.head === "" && s.prompt.tail === ""
        ? `<span class="placeholder">the same question, to every marked pane</span>`
        : "") +
      `</span></div>` +
      `<div class="composer-foot">` +
      `<span><kbd>↵</kbd> send</span>` +
      `<span><kbd>alt</kbd><kbd>↵</kbd> without a return</span>` +
      `<span><kbd>↑</kbd> earlier prompts</span>` +
      `<span class="grow"></span>` +
      `<span><kbd>esc</kbd> cancel</span>` +
      `</div>`,
  );
  composer.hidden = false;
}

// Clicking a chip focuses that pane, and the pills on the right are the few
// session commands worth a target you can hit without a keyboard.
statusBar.addEventListener("mousedown", (e) => {
  const chip = e.target.closest("[data-focus]");
  if (chip) {
    e.preventDefault();
    send({ t: "focus", id: Number(chip.dataset.focus) });
    return;
  }
  const cmd = e.target.closest("[data-cmd]");
  if (cmd) {
    e.preventDefault();
    send({ t: "cmd", do: cmd.dataset.cmd });
  }
});

// ---------------------------------------------------------------------------
// Overlays
// ---------------------------------------------------------------------------

function drawOverlay(s) {
  if (s.palette) {
    overlay.hidden = false;
    overlay.innerHTML = paletteHTML(s.palette);
    const sel = overlay.querySelector(".row.sel");
    if (sel) sel.scrollIntoView({ block: "nearest" });
    return;
  }
  if (s.help && s.help.length) {
    overlay.hidden = false;
    overlay.innerHTML = helpHTML(s.status.leader, s.help);
    return;
  }
  if (s.welcome) {
    overlay.hidden = false;
    overlay.innerHTML = welcomeHTML(s.welcome, s.status.leader);
    return;
  }
  overlay.hidden = true;
  overlay.innerHTML = "";
}

function paletteHTML(palette) {
  const searching = palette.query.trim() !== "";
  const query = searching
    ? esc(palette.query)
    : `<span class="placeholder">Search agents, pages, layouts and commands</span>`;

  let rows = "";
  if (!palette.items.length) {
    rows = `<div class="row empty">Nothing matches “${esc(palette.query)}”.</div>`;
  } else {
    let group = null;
    palette.items.forEach((item, i) => {
      // Browsing shows the groups as headings. Searching ranks across all of
      // them at once, so the group travels on the row instead.
      if (!searching && item.group !== group) {
        group = item.group;
        rows += `<div class="row-group">${esc(group)}</div>`;
      }
      rows +=
        `<button class="row${i === palette.sel ? " sel" : ""}${item.ready === false ? " off" : ""}" ` +
        `data-index="${i}" style="--row-accent:${item.accent};--i:${i}" tabindex="-1">` +
        `<span class="icon">${esc(item.icon)}</span>` +
        `<span class="label">${esc(item.label)}</span>` +
        (item.hint ? `<span class="hint">${esc(item.hint)}</span>` : "") +
        (searching && item.group ? `<span class="tag">${esc(item.group)}</span>` : "") +
        `</button>`;
    });
  }

  const count = palette.items.length;
  return (
    `<div class="panel palette">` +
    `<div class="panel-search"><span class="glyph">⌕</span><span class="query">${query}</span></div>` +
    `<div class="panel-list">${rows}</div>` +
    `<div class="panel-foot">` +
    `<span><kbd>↑</kbd><kbd>↓</kbd> move</span>` +
    `<span><kbd>↵</kbd> open</span>` +
    `<span><kbd>esc</kbd> close</span>` +
    `<span class="grow"></span>` +
    `<span class="count">${count} ${count === 1 ? "result" : "results"}</span>` +
    `</div></div>`
  );
}

// The first thing a new user sees: what feather is for, which agents it can
// actually find, and the few keys worth learning. Everything else is one
// keypress away and does not belong here.
function welcomeHTML(welcome, leader) {
  let agents = "";
  for (const a of welcome.agents) {
    const trailing = a.found
      ? a.key
        ? `<span class="hint"><kbd>${esc(leader)}</kbd><kbd>${esc(a.key)}</kbd></span>`
        : ""
      : `<span class="tag off">not on PATH</span>`;
    agents +=
      `<div class="row${a.found ? "" : " off"}">` +
      `<span class="tick">${a.found ? "✓" : "·"}</span>` +
      `<span class="icon">${esc(a.icon)}</span>` +
      `<span class="label">${esc(a.name)}</span>` +
      trailing +
      `</div>`;
  }

  let keys = "";
  for (const [combo, what] of welcome.keys) {
    keys += `<div class="key-row"><kbd>${esc(combo)}</kbd><span>${esc(what)}</span></div>`;
  }

  return (
    `<div class="panel welcome">` +
    `<div class="panel-head"><b>feather</b><span>a tiling harness for coding agents</span></div>` +
    `<div class="panel-list">` +
    `<p class="blurb">Run several coding agents side by side, prompt them all at once, ` +
    `and keep a web page in the panel beside them. Drag a tile by its header to ` +
    `rearrange, drag the gap between two tiles to resize.</p>` +
    `<h3>what feather can find on your PATH</h3>${agents}` +
    `<h3>the four keys worth knowing</h3><div class="key-list">${keys}</div>` +
    `</div>` +
    `<div class="panel-foot actions">` +
    `<span class="grow"></span>` +
    `<span class="ghost-key"><kbd>esc</kbd> not now</span>` +
    `<span class="primary-key"><kbd>↵</kbd> write a starter config</span>` +
    `</div></div>`
  );
}

function helpHTML(leader, sections) {
  let body = "";
  for (const section of sections) {
    body += `<div class="help-section"><h3>${esc(section.name)}</h3>`;
    for (const [keys, what] of section.rows) {
      body += `<div class="key-row"><kbd>${esc(keys)}</kbd><span>${esc(what)}</span></div>`;
    }
    body += `</div>`;
  }
  return (
    `<div class="panel wide help">` +
    `<div class="panel-head"><b>Keymap</b><span>hold <kbd>${esc(leader)}</kbd>, let go, then press</span></div>` +
    `<div class="panel-list columns">${body}</div>` +
    `<div class="panel-foot"><span class="grow"></span><span><kbd>esc</kbd> close</span></div>` +
    `</div>`
  );
}

// ---------------------------------------------------------------------------
// Input
// ---------------------------------------------------------------------------

const MODIFIER_KEYS = new Set(["Control", "Shift", "Alt", "Meta", "CapsLock", "Dead"]);

// A field in feather's own chrome — the address bar — keeps its keys. Anything
// else on the page belongs to the session.
function typingInChrome() {
  const at = document.activeElement;
  // xterm parks the caret in a hidden textarea of its own whenever a terminal
  // has focus, which is almost always. Reading that as "typing in a field"
  // silently swallowed every key the moment a pane produced output.
  if (!at || at.classList?.contains("xterm-helper-textarea")) return false;
  return !!at.closest?.("input,textarea,select,#browser-host,#directory-dialog");
}

document.addEventListener(
  "keydown",
  (e) => {
    if (MODIFIER_KEYS.has(e.key)) return;
    if (typingInChrome()) return;

    // Terminal conventions: the plain chords belong to the program running in
    // the pane, so copy and paste take the shifted ones.
    const accel = e.ctrlKey || e.metaKey;
    if (accel && e.shiftKey && e.key.toLowerCase() === "c") {
      e.preventDefault();
      copySelection();
      return;
    }
    if ((accel && e.shiftKey && e.key.toLowerCase() === "v") || (e.metaKey && e.key.toLowerCase() === "v")) {
      e.preventDefault();
      pasteClipboard();
      return;
    }

    e.preventDefault();
    e.stopPropagation();
    send({
      t: "key",
      key: e.key,
      ctrl: e.ctrlKey,
      alt: e.altKey,
      shift: e.shiftKey,
      meta: e.metaKey,
    });
  },
  true,
);

async function copySelection() {
  const pane = focusedPane();
  const text = pane?.term?.getSelection();
  if (text) {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      /* Denied clipboard access is not worth interrupting anyone over. */
    }
  }
}

async function pasteClipboard() {
  try {
    const text = await navigator.clipboard.readText();
    if (text) send({ t: "paste", text });
  } catch {
    /* Same. */
  }
}

// A paste that arrives as a DOM event (some webviews deliver it this way even
// when the shortcut was handled) still reaches the pane.
document.addEventListener("paste", (e) => {
  if (typingInChrome()) return;
  const text = e.clipboardData?.getData("text");
  if (text) {
    e.preventDefault();
    send({ t: "paste", text });
  }
});

function focusedPane() {
  for (const [, pane] of panes) {
    if (pane.card.classList.contains("focused")) return pane;
  }
  return null;
}

// ---------------------------------------------------------------------------
// Mouse
// ---------------------------------------------------------------------------

// Session coordinates are cells counted from the top left of the whole window,
// which is where Go's layout starts — the stage's own offset is the padding.
function toCell(e) {
  const pad = state ? state.pad : 0;
  return {
    x: Math.floor((e.clientX - pad) / cell.w),
    y: Math.floor((e.clientY - pad) / cell.h),
  };
}

function paneAt(e) {
  const card = e.target.closest?.(".card");
  if (!card) return null;
  return (state?.panes || []).find((p) => p.id === Number(card.dataset.id)) || null;
}

// insideTerminal reports whether the pointer is over a pane's contents rather
// than its frame, because the frame is a resize handle.
function insideTerminal(e) {
  return !!e.target.closest?.(".term");
}

let dragging = false;

cards.addEventListener(
  "mousedown",
  (e) => {
    if (e.target.closest(".tool, .web-bar, .web-start, .grip")) return;
    const at = toCell(e);
    const pane = paneAt(e);
    const forward = !insideTerminal(e) || (pane && pane.wantMouse && !e.shiftKey);

    // Focus always goes to Go; the selection may also start, and both are fine.
    send({ t: "mouse", kind: "down", x: at.x, y: at.y, button: e.button, ctrl: e.ctrlKey, alt: e.altKey, shift: e.shiftKey });
    if (forward) {
      e.preventDefault();
      dragging = true;
    }
  },
  true,
);

window.addEventListener("mousemove", (e) => {
  if (!dragging) return;
  const at = toCell(e);
  send({ t: "mouse", kind: "move", x: at.x, y: at.y, button: e.buttons & 1 ? 0 : -1, ctrl: e.ctrlKey, alt: e.altKey, shift: e.shiftKey });
});

window.addEventListener("mouseup", (e) => {
  if (!dragging) return;
  dragging = false;
  const at = toCell(e);
  send({ t: "mouse", kind: "up", x: at.x, y: at.y, button: e.button, ctrl: e.ctrlKey, alt: e.altKey, shift: e.shiftKey });
});

cards.addEventListener(
  "wheel",
  (e) => {
    if (e.target.closest(".web-view, .web-bar")) return;
    const at = toCell(e);
    // Go owns the scroll position either way, so that leader-[ and the wheel
    // cannot disagree about where the viewport is.
    e.preventDefault();
    send({
      t: "mouse",
      kind: "wheel",
      x: at.x,
      y: at.y,
      wheel: e.deltaY > 0 ? 1 : -1,
      ctrl: e.ctrlKey,
      alt: e.altKey,
      shift: e.shiftKey,
    });
  },
  { passive: false, capture: true },
);

// An overlay is a modal thing, so it behaves like one: a row runs, the scrim
// closes, and a click on the panel itself does neither.
overlay.addEventListener("mousedown", (e) => {
  e.preventDefault();
  const row = e.target.closest("[data-index]");
  if (row && state?.palette) {
    send({ t: "pick", index: Number(row.dataset.index) });
    return;
  }
  if (!e.target.closest(".panel")) dismissOverlay();
});

// Escape is what every overlay already listens for, so closing by clicking away
// is the same gesture arriving from somewhere else.
function dismissOverlay() {
  send({ t: "key", key: "Escape", ctrl: false, alt: false, shift: false, meta: false });
}

// ---------------------------------------------------------------------------

function esc(text) {
  return String(text ?? "").replace(/[&<>"']/g, (c) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  })[c]);
}

window.addEventListener("beforeunload", () => send({ t: "quit" }));

hello().catch((err) => report("startup failed: " + (err?.stack || err)));

// ---------------------------------------------------------------------------
// The sidebar browser
// ---------------------------------------------------------------------------
//
// A page belonging to an agent, kept in the panel rather than in the layout.
// The viewport is a live screenshot stream, so it is mounted once and never
// rebuilt: every other part of the panel is redrawn from state, and a frame
// that had to survive that would flicker.

const browserHost = sidebar.querySelector("#browser-host");
browserHost.innerHTML =
  `<div class="web-tabs" id="agent-tabs"></div>` +
  `<form class="web-bar" id="browser-address">` +
  `<button class="web-btn" type="button" data-browser="back" title="Back">‹</button>` +
  `<button class="web-btn" type="button" data-browser="forward" title="Forward">›</button>` +
  `<button class="web-btn reload" type="button" data-browser="reload" title="Reload">↻</button>` +
  `<label class="web-address"><i class="lock">◍</i>` +
  `<input class="web-input" aria-label="Address" placeholder="Search or enter an address" spellcheck="false"></label>` +
  `</form>` +
  `<div class="web-view" id="browser-viewport" tabindex="0" aria-label="Agent browser page">` +
  `<img id="browser-image" draggable="false" alt="" hidden>` +
  `<div class="web-blank" id="browser-blank"></div></div>` +
  `<div class="web-foot">` +
  `<p id="browser-note"></p>` +
  `<div class="web-actions">` +
  `<button class="ghost" id="browser-help" title="what an agent can do with this page">Guide</button>` +
  `<button class="ghost" data-browser="dialog" data-accept="true" title="accept a javascript dialog">Accept dialog</button>` +
  `<button class="ghost" data-browser="dialog" data-accept="false" title="dismiss a javascript dialog">Dismiss</button>` +
  `</div></div>` +
  `<pre id="browser-guide" hidden></pre>`;

const browserViewport = browserHost.querySelector("#browser-viewport");
const browserImage = browserHost.querySelector("#browser-image");
const browserBlank = browserHost.querySelector("#browser-blank");
const browserAddress = browserHost.querySelector(".web-input");
const browserNote = browserHost.querySelector("#browser-note");
const browserTabsEl = browserHost.querySelector("#agent-tabs");

let activeBrowser = "";
let frameBusy = false;
let lastFrame = 0;
const browserFrames = new Map();
const browserSend = (request, owner = activeBrowser) => {
  if (owner) send({ t: "browserAction", owner, request });
};

function syncBrowserSidebar(s) {
  const side = s.sidebar || {};
  browserHost.hidden = !(side.open && side.tab === "browser");

  const tabs = side.browserTabs || [];
  const previous = activeBrowser;
  activeBrowser = side.browserOwner || activeBrowser;
  if (!tabs.some((t) => t.owner === activeBrowser)) activeBrowser = tabs[0]?.owner || "";

  if (previous !== activeBrowser) {
    frameBusy = false;
    if (activeBrowser) resizeBrowser();
    const saved = browserFrames.get(activeBrowser);
    if (saved) browserImage.src = saved;
  }

  paint(
    browserTabsEl,
    tabs
      .map(
        (t) =>
          `<span class="web-tab${t.owner === activeBrowser ? " on" : ""}">` +
          `<button data-owner="${esc(t.owner)}" title="${esc(t.url || "new tab")}">` +
          `<i>◍</i>${esc(t.label)}</button>` +
          `<button class="web-tab-x" data-close-owner="${esc(t.owner)}" ` +
          `aria-label="Close this page" title="close this page">×</button></span>`,
      )
      .join("") +
      `<button class="web-tab-new" data-cmd="browser" title="open a page for the focused agent">＋</button>`,
  );

  const current = tabs.find((t) => t.owner === activeBrowser);
  if (document.activeElement !== browserAddress) browserAddress.value = current?.url || "";

  const has = browserFrames.has(activeBrowser);
  browserImage.hidden = !has;
  browserBlank.hidden = has;
  if (!has) {
    paint(
      browserBlank,
      tabs.length
        ? `<b>Loading…</b><span>${esc(current?.url || "waiting for the first frame")}</span>`
        : `<b>No page open</b><span>Every agent can have one isolated page. Open it here and ` +
            `the agent can navigate, click, type and read it from its own terminal.</span>` +
            `<button class="btn primary" data-cmd="browser">Open a page for the focused agent</button>`,
    );
  }

  const note = current?.error ? current.error : current ? current.title || current.url || "" : "";
  if (browserNote.textContent !== note) browserNote.textContent = note;
  browserNote.classList.toggle("bad", !!current?.error);
}

function resizeBrowser() {
  const box = browserViewport.getBoundingClientRect();
  if (box.width <= 0) return;
  browserSend({
    action: "resize",
    width: Math.max(200, Math.min(2400, Math.round(box.width))),
    height: Math.max(150, Math.min(1800, Math.round(box.height))),
  });
}

Events.On("feather:browser", (event) => {
  const data = payload(event);
  if (!data) return;
  if (data.action === "frame") {
    frameBusy = false;
    if (data.value?.data) {
      const src = "data:image/png;base64," + data.value.data;
      browserFrames.set(data.owner, src);
      if (data.owner === activeBrowser) {
        browserImage.src = src;
        browserImage.hidden = false;
        browserBlank.hidden = true;
      }
    }
  }
  if (data.owner === activeBrowser && data.error) {
    browserNote.textContent = data.error;
    browserNote.classList.add("bad");
  }
});

setInterval(() => {
  if (browserHost.hidden || !activeBrowser || frameBusy || document.hidden) return;
  const tab = state?.sidebar?.browserTabs?.find((t) => t.owner === activeBrowser);
  if (!tab?.open) return;
  if (Date.now() - lastFrame < 350) return;
  lastFrame = Date.now();
  frameBusy = true;
  browserSend({ action: "frame" });
}, 180);

// Clicking an address bar means "I am about to type a different address", the
// same as it does in every other browser.
browserAddress.addEventListener("focus", () => browserAddress.select());
browserAddress.addEventListener("mouseup", (e) => e.preventDefault());

browserHost.querySelector("#browser-address").addEventListener("submit", (e) => {
  e.preventDefault();
  let url = browserAddress.value.trim();
  if (url && !/^[a-z]+:/i.test(url)) url = "https://" + url;
  if (!activeBrowser) {
    const focused = state?.panes?.find((p) => p.focused);
    if (focused) activeBrowser = focused.id + ":" + focused.generation;
  }
  browserNote.textContent = "Loading…";
  browserNote.classList.remove("bad");
  browserSend({ action: "open", url });
});

browserHost.addEventListener("click", (e) => {
  const owner = e.target.closest("[data-owner]");
  if (owner) {
    send({ t: "browserSelect", owner: owner.dataset.owner });
    return;
  }
  const close = e.target.closest("[data-close-owner]");
  if (close) {
    browserFrames.delete(close.dataset.closeOwner);
    browserSend({ action: "close" }, close.dataset.closeOwner);
    return;
  }
  const action = e.target.closest("[data-browser]");
  if (action) browserSend({ action: action.dataset.browser, accept: action.dataset.accept === "true" });
});

browserHost.querySelector("#browser-help").onclick = () => {
  const guide = browserHost.querySelector("#browser-guide");
  guide.hidden = !guide.hidden;
  guide.textContent = state?.sidebar?.guide || "feather browser --help";
};

function browserPoint(e) {
  const box = browserImage.getBoundingClientRect();
  return {
    x: ((e.clientX - box.left) * browserImage.naturalWidth) / box.width,
    y: ((e.clientY - box.top) * browserImage.naturalHeight) / box.height,
  };
}

for (const [event, kind] of [["pointerdown", "mousePressed"], ["pointerup", "mouseReleased"]]) {
  browserImage.addEventListener(event, (e) => {
    e.preventDefault();
    browserViewport.focus();
    browserSend({
      action: "pointer",
      kind,
      button: ["left", "middle", "right"][e.button] || "left",
      buttons: e.buttons,
      ...browserPoint(e),
    });
  });
}

browserViewport.addEventListener(
  "wheel",
  (e) => {
    e.preventDefault();
    browserSend({ action: "scroll", x: e.deltaX, y: e.deltaY });
  },
  { passive: false },
);

browserViewport.addEventListener("keydown", (e) => {
  if (MODIFIER_KEYS.has(e.key)) return;
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "v") return;
  e.preventDefault();
  e.stopPropagation();
  if (e.key.length === 1 && !e.ctrlKey && !e.altKey && !e.metaKey) {
    browserSend({ action: "text", text: e.key });
  } else {
    browserSend({
      action: "key",
      key: e.key,
      modifiers: (e.altKey ? 1 : 0) | (e.ctrlKey ? 2 : 0) | (e.metaKey ? 4 : 0) | (e.shiftKey ? 8 : 0),
    });
  }
});

browserViewport.addEventListener("paste", (e) => {
  e.preventDefault();
  browserSend({ action: "text", text: e.clipboardData?.getData("text") || "" });
});

let viewportTimer;
new ResizeObserver(() => {
  clearTimeout(viewportTimer);
  viewportTimer = setTimeout(() => {
    if (browserHost.hidden || !activeBrowser) return;
    resizeBrowser();
  }, 250);
}).observe(browserViewport);

let browserMoveAt = 0;
browserImage.addEventListener("pointermove", (e) => {
  if (Date.now() - browserMoveAt < 70) return;
  browserMoveAt = Date.now();
  browserSend({
    action: "pointer",
    kind: "mouseMoved",
    button: e.buttons ? "left" : "none",
    buttons: e.buttons,
    ...browserPoint(e),
  });
});

// The panel's own edge is a resize handle. Go keeps the width in columns, so
// the pointer's position becomes a column count on the way in.
const sideResize = sidebar.querySelector("#side-resize");
sideResize.addEventListener("pointerdown", (e) => {
  e.preventDefault();
  sideResize.setPointerCapture(e.pointerId);
  sideResize.classList.add("dragging");
});
sideResize.addEventListener("pointermove", (e) => {
  if (!sideResize.hasPointerCapture(e.pointerId)) return;
  send({ t: "sideWidth", x: Math.round((window.innerWidth - e.clientX - (state?.pad || 0)) / cell.w) });
});
for (const kind of ["pointerup", "pointercancel", "lostpointercapture"]) {
  sideResize.addEventListener(kind, () => sideResize.classList.remove("dragging"));
}

// ---------------------------------------------------------------------------
// Choosing a directory
// ---------------------------------------------------------------------------

const directoryDialog = document.createElement("dialog");
directoryDialog.id = "directory-dialog";
directoryDialog.innerHTML =
  `<form class="panel">` +
  `<div class="panel-head"><b id="directory-title"></b><span id="directory-note"></span></div>` +
  `<div class="panel-body">` +
  `<label class="field"><span>Directory</span>` +
  `<input name="directory" required autocomplete="off" spellcheck="false"></label>` +
  `<p id="directory-error" role="alert" hidden></p>` +
  `</div>` +
  `<div class="panel-foot actions">` +
  `<span class="grow"></span>` +
  `<button type="button" class="btn" id="directory-cancel">Cancel</button>` +
  `<button class="btn primary" id="directory-submit"></button>` +
  `</div></form>`;
document.body.appendChild(directoryDialog);

const directoryTitle = directoryDialog.querySelector("#directory-title");
const directoryNote = directoryDialog.querySelector("#directory-note");
const directoryError = directoryDialog.querySelector("#directory-error");
const directorySubmit = directoryDialog.querySelector("#directory-submit");
const directoryInput = directoryDialog.querySelector("input");
let directoryMode = "workspace";
let directoryPane = 0;

// Scoped to the panel. The dividers between tiles carry a direction of their
// own, and a looser selector used to open this dialog every time one was let go.
sidebar.addEventListener("click", (e) => {
  const button = e.target.closest("[data-directory]");
  if (!button) return;
  const focused = state?.panes?.find((p) => p.focused);
  const paneID = Number(button.dataset.pane || 0) || focused?.id || 0;
  const pane = state?.panes?.find((p) => p.id === paneID);

  directoryMode = button.dataset.directory;
  directoryPane = paneID;
  const restart = directoryMode === "restart";
  directoryTitle.textContent = restart
    ? "Restart " + (pane?.label || "this tile") + " somewhere else"
    : "Working directory";
  directoryNote.textContent = restart
    ? "Stops the program and starts it again in the directory you choose."
    : "Where new tiles will start. The ones already open keep their own.";
  directorySubmit.textContent = restart ? "Stop and restart" : "Use this directory";
  directorySubmit.classList.toggle("danger", restart);
  directorySubmit.classList.toggle("primary", !restart);
  directoryInput.value = restart ? pane?.dir || state.sidebar.space.path : state.sidebar.space.path;
  directoryError.hidden = true;
  directoryError.textContent = "";
  directoryDialog.showModal();
  directoryInput.focus();
  directoryInput.select();
});

directoryDialog.querySelector("#directory-cancel").onclick = () => directoryDialog.close();
// A click on the backdrop lands on the dialog itself, never on the panel inside.
directoryDialog.addEventListener("click", (e) => {
  if (e.target === directoryDialog) directoryDialog.close();
});
directoryDialog.querySelector("form").onsubmit = (e) => {
  e.preventDefault();
  send({
    t: "directory",
    do: directoryMode,
    id: directoryPane,
    text: directoryInput.value,
    confirm: directoryMode === "restart",
  });
};
Events.On("feather:directory", (e) => {
  const data = payload(e);
  if (data.ok) {
    directoryDialog.close();
    return;
  }
  directoryError.textContent = data.error;
  directoryError.hidden = false;
});
