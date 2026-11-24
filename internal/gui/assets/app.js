// feather — window mode frontend.
//
// Go owns processes, sessions, input routing and layout. The page draws their
// state and handles local interactions: editing fields, terminal selection and
// search, browser previews and pointer gestures. Workspace actions go back to
// the same session code used by the terminal frontend.

import { System, Events, Window, Browser } from "/wails/runtime.js";
import { createGitPanel } from "/git.js";
import { createVoicePanel } from "/voice.js";
import { createBackgroundPicker } from "/backgrounds.js";
import { createSettings } from "/settings.js";
import { listPlacement, retireListItem } from "/motion.js";
import { installChromeControls } from "/controls.js";

// Read lazily: the terminal library is a classic script, and reaching for it at
// module-evaluation time would tie startup to script ordering.
const Terminal = () => window.Terminal;
const CanvasRenderer = () => window.CanvasAddon.CanvasAddon;

const cards = document.getElementById("cards");
const stage = document.getElementById("stage");
const dividerLayer = document.getElementById("dividers");
const dropLayer = document.getElementById("drops");
dropLayer.hidden = true;
const rail = document.getElementById("rail");
const sidebar = document.getElementById("sidebar");
const appbar = document.getElementById("appbar");
const appContext = document.getElementById("app-context");
const sidebarToggle = document.getElementById("sidebar-toggle");
const tileMenu = document.getElementById("tile-menu");
const overviewViewport = document.getElementById("overview");
const overviewWorld = document.getElementById("overview-world");
const overviewGroups = document.getElementById("overview-groups");
const overviewToggle = document.getElementById("overview-toggle");
const overviewMap = document.getElementById("overview-map");
const overviewSurface = document.getElementById("overview-surface");
const overviewLight = document.getElementById("overview-light");
for (const canvas of [overviewSurface, overviewLight]) canvas.addEventListener("contextrestored", () => {
  renderedInputs.delete(overviewWorld);
  if (overview.active) drawOverviewCamera();
});
const overview = {
  active: false, inputEpoch: 0, selected: null, hover: null, x: 0, y: 0, scale: 1, fit: 1,
  width: 1, height: 1, tiles: [], groups: [], pointer: null, focus: null,
  // Everything the animation loop owns: a glide in progress, the drift left
  // by a flick, where the eye is leaning, and how
  // far each tile has risen towards the pointer.
  last: 0, glide: null, drift: null,
  eyeX: 0, eyeY: 0, eyeAimX: 0, eyeAimY: 0, lifts: new Map(),
};

// The panel is built once and then updated a region at a time. Rebuilding it
// whole would be simpler, but the browser view holds a live viewport that must
// survive every other part of the panel being redrawn — and a mounted element
// is the only way to promise that.
sidebar.innerHTML =
  `<div id="side-resize" role="separator" tabindex="0" aria-label="Resize workspace panel" aria-orientation="vertical" title="Drag to resize the panel"></div>` +
  `<header id="side-head"></header>` +
  `<div id="side-tabrail"><nav id="side-tabs" role="tablist" aria-label="Workspace views"></nav><button class="side-icon side-close" data-cmd="sidebar" aria-label="Hide sidebar" title="Hide sidebar">${chromeIcon("close")}</button></div>` +
  `<div id="side-views" role="tabpanel" aria-labelledby="side-tab-tiles"><div id="side-view" class="side-body"></div>` +
  `<section id="browser-host" hidden></section>` +
  `<section id="app-host" hidden></section></div>` +
  `<footer id="side-foot"></footer>`;
const sideHead = sidebar.querySelector("#side-head");
const sideTabs = sidebar.querySelector("#side-tabs");
const tabRail = sidebar.querySelector("#side-tabrail");
const sideView = sidebar.querySelector("#side-view");
const sideViews = sidebar.querySelector("#side-views");
const sideFoot = sidebar.querySelector("#side-foot");
const appHost = sidebar.querySelector("#app-host");
sidebarToggle.innerHTML = chromeIcon("panel") + `<span>Sidebar</span>`;

// Writes html into node only when it actually differs, so the reader's scroll
// position and any :hover survive a frame that changed nothing they can see.
const painted = new WeakMap();
const styled = new WeakMap();
const renderedInputs = new WeakMap();

function paint(node, html) {
  if (painted.get(node) === html) return false;
  node.innerHTML = html;
  painted.set(node, html);
  return true;
}

// Keep scalar snapshots: transport objects and nested child lists can be mutated
// in place, and detached nodes must not be retained by render caches.
function renderChanged(node, inputs) {
  const previous = renderedInputs.get(node);
  if (previous?.length === inputs.length && inputs.every((value, i) => value === previous[i])) return false;
  renderedInputs.set(node, inputs);
  return true;
}

function setStyle(node, name, value) {
  let values = styled.get(node);
  if (!values) styled.set(node, (values = Object.create(null)));
  if (values[name] === value) return;
  node.style.setProperty(name, value);
  values[name] = value;
}

function setHidden(node, hidden) {
  if (node.hidden !== hidden) node.hidden = hidden;
}

function setText(node, value) {
  const next = String(value ?? "");
  if (node.textContent !== next) node.textContent = next;
}
const statusBar = document.getElementById("status");
const composer = document.getElementById("composer");
const overlay = document.getElementById("overlay");
const probeHost = document.getElementById("probe");
const interactionFeedback = document.createElement("div");
interactionFeedback.id = "interaction-feedback";
interactionFeedback.setAttribute("role", "status");
interactionFeedback.setAttribute("aria-live", "polite");
document.body.appendChild(interactionFeedback);
interactionFeedback.hidden = true;
let interactionFeedbackTimer = 0;
function announceInteraction(text) {
  clearTimeout(interactionFeedbackTimer);
  interactionFeedback.hidden = false;
  interactionFeedback.textContent = text;
  interactionFeedback.classList.add("visible");
  interactionFeedbackTimer = setTimeout(() => {
    interactionFeedback.classList.remove("visible");
    interactionFeedback.hidden = true;
  }, 3500);
}

/** id -> { term, card, termEl, title, lastScroll, kind, frame, address, nav } */
const panes = new Map();
/** Output that arrived before its terminal existed. */
const early = new Map();
// Identifies the actual parser instances in this page. Repeated readiness can
// reuse them; a fresh page cannot safely acknowledge another page's bytes.
const outputViewer = window.crypto?.randomUUID?.() || `${Date.now()}-${Math.random()}`;
const motionPreference = window.matchMedia?.("(prefers-reduced-motion: reduce)");
const prefersReducedMotion = () => settings.reducedMotion(motionPreference?.matches);
const surfaceFade = [{ opacity: 0 }, { opacity: 1 }];
const motionTokens = getComputedStyle(document.documentElement);
const motionEase = motionTokens.getPropertyValue("--motion-ease").trim() || "cubic-bezier(.2,.8,.2,1)";
const motionPanel = parseFloat(motionTokens.getPropertyValue("--motion-panel")) || 240;
const pressHold = parseFloat(motionTokens.getPropertyValue("--motion-press-hold")) || 90;
const pressRelease = parseFloat(motionTokens.getPropertyValue("--motion-press-release")) || 180;
const surfaceMotions = new Map();
const listMotions = new Map();
function animateListMove(node, x, y) {
  const previous = listMotions.get(node);
  if (previous) {
    const translate = getComputedStyle(node).translate.split(" ");
    x += parseFloat(translate[0]) || 0;
    y += parseFloat(translate[1]) || 0;
  }
  animateSurface(node, [{ translate: `${x}px ${y}px` }, { translate: "0px 0px" }], 180, undefined, motionEase, listMotions);
}
function animateSurface(node, frames, duration = 180, done = () => {}, easing = motionEase, motions = surfaceMotions) {
  const previous = motions.get(node);
  previous?.animation.cancel();
  motions.delete(node);
  if (prefersReducedMotion() || !node?.animate) {
    done();
    return;
  }
  const animation = node.animate(frames, { duration, easing, fill: "both" });
  const finish = () => {
    if (motions.get(node)?.animation !== animation) return;
    motions.delete(node);
    animation.cancel();
    done();
  };
  motions.set(node, { animation, finish });
  animation.onfinish = finish;
}

// A fast click still needs a visible acknowledgment. Press ink appears on the
// first frame, stays briefly, then eases away independently of navigation.
// Additive shadows preserve selection, primary colors and surface animations.
const pressFeedback = new Map(), pointerFeedback = new Map(), keyboardFeedback = new Map();
let lastPointerFeedback = null, pointerFeedbackTimer = 0;
function pressTarget(event) {
  const node = event.target?.closest?.('button, [role="button"], summary, a[href], select, input[type="checkbox"], [role="slider"], input[type="range"], #overview .card');
  if (!node || node.closest('[hidden], [inert], :disabled, [aria-disabled="true"]') ||
      node.matches('.divider, [role="separator"]') || node.closest("#probe")) return null;
  return node;
}
function clearPressFeedback(node) {
  const feedback = pressFeedback.get(node);
  if (!feedback) return;
  clearTimeout(feedback.timer);
  feedback.animation.cancel();
  pressFeedback.delete(node);
}
function beginPressFeedback(node) {
  if (!node?.animate) return;
  clearPressFeedback(node);
  const color = getComputedStyle(node).color;
  const animation = node.animate([
    { boxShadow: `inset 0 0 0 999px color-mix(in srgb, ${color} 12%, transparent)` },
    { boxShadow: "inset 0 0 0 999px transparent" },
  ], { duration: pressRelease, easing: motionEase, composite: "add", fill: "both" });
  animation.pause();
  animation.currentTime = 0;
  const feedback = { animation, started: performance.now(), held: true, timer: 0 };
  pressFeedback.set(node, feedback);
  animation.onfinish = () => {
    if (pressFeedback.get(node) === feedback) clearPressFeedback(node);
  };
}
function releasePressFeedback(node) {
  const feedback = pressFeedback.get(node);
  if (!feedback || [...pointerFeedback.values(), ...keyboardFeedback.values()].includes(node)) return;
  feedback.held = false;
  clearTimeout(feedback.timer);
  feedback.timer = setTimeout(() => {
    if (pressFeedback.get(node) !== feedback) return;
    if (!node.isConnected || prefersReducedMotion()) clearPressFeedback(node);
    else feedback.animation.play();
  }, Math.max(0, pressHold - (performance.now() - feedback.started)));
}
document.addEventListener("pointerdown", event => {
  if (event.button !== 0 || !event.isPrimary) return;
  const node = pressTarget(event);
  if (!node) return;
  const previous = pointerFeedback.get(event.pointerId);
  pointerFeedback.delete(event.pointerId);
  if (previous) releasePressFeedback(previous);
  pointerFeedback.set(event.pointerId, node);
  beginPressFeedback(node);
}, true);
for (const type of ["pointerup", "pointercancel"]) document.addEventListener(type, event => {
  const node = pointerFeedback.get(event.pointerId);
  pointerFeedback.delete(event.pointerId);
  if (!node) return;
  lastPointerFeedback = { node, at: performance.now() };
  clearTimeout(pointerFeedbackTimer);
  pointerFeedbackTimer = setTimeout(() => { lastPointerFeedback = null; }, 60);
  releasePressFeedback(node);
}, true);
document.addEventListener("keydown", event => {
  if (event.repeat || event.ctrlKey || event.metaKey || event.altKey || !["Enter", " "].includes(event.key)) return;
  const node = pressTarget(event);
  if (!node) return;
  const key = event.code || event.key, previous = keyboardFeedback.get(key);
  keyboardFeedback.delete(key);
  if (previous) releasePressFeedback(previous);
  keyboardFeedback.set(key, node);
  beginPressFeedback(node);
}, true);
document.addEventListener("keyup", event => {
  const key = event.code || event.key, node = keyboardFeedback.get(key);
  keyboardFeedback.delete(key);
  if (node) releasePressFeedback(node);
}, true);
document.addEventListener("click", event => {
  const node = pressTarget(event);
  if (!node || pressFeedback.get(node)?.held ||
      lastPointerFeedback?.node === node && performance.now() - lastPointerFeedback.at < 60) return;
  beginPressFeedback(node);
  releasePressFeedback(node);
}, true);
window.addEventListener("blur", () => {
  clearTimeout(pointerFeedbackTimer); lastPointerFeedback = null;
  pointerFeedback.clear(); keyboardFeedback.clear();
  for (const node of pressFeedback.keys()) releasePressFeedback(node);
});
document.addEventListener("visibilitychange", () => {
  if (!document.hidden) return;
  pointerFeedback.clear(); keyboardFeedback.clear();
  for (const node of pressFeedback.keys()) clearPressFeedback(node);
});
// Selection follows a damped spring. Retargeting keeps its current position and
// velocity, so quick keyboard navigation never restarts a canned transition.
const markerSprings = new Map();
let markerSpringFrame = 0;
function placeMarker(node, values, immediate = false) {
  let spring = markerSprings.get(node);
  if (!spring) {
    spring = { values: { ...values }, target: values, velocity: {}, last: 0 };
    markerSprings.set(node, spring);
    immediate = true;
  }
  spring.target = values;
  if (immediate || prefersReducedMotion() || document.body.classList.contains("resizing")) {
    spring.values = { ...values };
    spring.velocity = {};
    spring.last = 0;
    paintMarker(node, values);
    return;
  }
  if (!markerSpringFrame) markerSpringFrame = requestAnimationFrame(stepMarkerSprings);
}
function paintMarker(node, { x = 0, y = 0, width, height }) {
  setStyle(node, "transform", `translate3d(${x}px, ${y}px, 0)`);
  if (width != null) setStyle(node, "width", px(width));
  if (height != null) setStyle(node, "height", px(height));
  setStyle(node, "opacity", "1");
}
function stepMarkerSprings(now) {
  markerSpringFrame = 0;
  let moving = false;
  for (const [node, spring] of markerSprings) {
    if (!node.isConnected) { markerSprings.delete(node); continue; }
    const dt = Math.min((now - (spring.last || now - 16)) / 1000, .032);
    spring.last = now;
    let settled = true;
    // Small integration steps keep the spring stable on slower webviews.
    const steps = Math.ceil(dt / .008), step = dt / steps;
    for (const [key, target] of Object.entries(spring.target)) {
      let value = spring.values[key] ?? target, velocity = spring.velocity[key] || 0;
      for (let i = 0; i < steps; i++) {
        velocity += ((target - value) * 520 - velocity * 40) * step;
        value += velocity * step;
      }
      if (Math.abs(target - value) < .08 && Math.abs(velocity) < .6) {
        value = target; velocity = 0;
      } else settled = false;
      spring.values[key] = value;
      spring.velocity[key] = velocity;
    }
    paintMarker(node, spring.values);
    if (settled) spring.last = 0;
    else moving = true;
  }
  if (moving) markerSpringFrame = requestAnimationFrame(stepMarkerSprings);
}
function settleMotion() {
  if (!prefersReducedMotion()) return;
  for (const [node, feedback] of pressFeedback) {
    if (feedback.held) feedback.animation.pause();
    else clearPressFeedback(node);
  }
  finishSidebarMotion();
  finishSidebarFace();
  for (const motion of [...surfaceMotions.values(), ...listMotions.values()]) motion.finish();
  cancelAnimationFrame(markerSpringFrame);
  markerSpringFrame = 0;
  for (const [node, spring] of markerSprings) placeMarker(node, spring.target, true);
  if (overview.active) {
    const target = overview.glide;
    stopOverviewMotion();
    if (target) Object.assign(overview, { x: target.x, y: target.y, scale: target.scale });
    if (overview.selected != null) overview.lifts.set(overview.selected, selectedLift);
    drawOverviewCamera();
  }
}
motionPreference?.addEventListener?.("change", (event) => {
  for (const pane of panes.values()) pane.term.options.cursorBlink = !prefersReducedMotion();
  settleMotion();
});
/** Which sidebar rows the reader has opened. Purely local: Go does not care. */
const expanded = new Set();

let cell = { w: 8, h: 17 };
let state = null;
let currentTheme = null;
let themeSnapshot = "";
const workspaceModals = new Set();
let menuPaneID = null;
let menuSessionID = null, menuReturnFocus = null;
let findPaneID = null;
let terminalLineHeight = 1.25;
let measuredFont = "";
let fontMeasureVersion = 0;
let sidebarShown = null;
let sidebarAnimation = null;
let sidebarFaceAnimation = null;
let sidebarFace = "";
let sidebarSession = "";
const sidebarReturns = new Map();
let railWidth = 176;
let railCollapsed = false;
try {
  const saved = JSON.parse(localStorage.getItem("feather.sessionRail") || "null");
  if (saved) {
    railWidth = Math.max(140, Math.min(320, Number(saved.width) || 176));
    railCollapsed = saved.collapsed === true;
  }
} catch { /* Storage may be disabled in an embedded webview. */ }

function saveRailSize() {
  try { localStorage.setItem("feather.sessionRail", JSON.stringify({ width: railWidth, collapsed: railCollapsed })); } catch { /* Optional preference. */ }
}

function updateRailSize({ persist = true } = {}) {
  const metrics = windowMetrics();
  const changingMode = rail.classList.contains("compact") !== railCollapsed;
  rail.classList.toggle("compact", railCollapsed);
  if (changingMode && !document.body.classList.contains("resizing")) animateSurface(railList, surfaceFade);
  const toggle = rail.querySelector("#rail-collapse");
  toggle.setAttribute("aria-expanded", String(!railCollapsed));
  toggle.setAttribute("aria-label", railCollapsed ? "Expand sessions" : "Collapse sessions");
  toggle.title = railCollapsed ? "Expand sessions" : "Collapse sessions";
  railResize.setAttribute("aria-valuenow", String(railCollapsed ? 52 : railWidth));
  if (persist) saveRailSize();
  send({ t: "metrics", ...metrics });
}

const send = (msg) => System.invoke(JSON.stringify(msg));
const gitPanel = createGitPanel({ animateMove: animateListMove, send, icon: chromeIcon, animate: animateSurface, openURL: url => Browser.OpenURL(url),
  onModal: open => setWorkspaceModal("git", open) });
const voicePanel = createVoicePanel({ send, icon: chromeIcon, animate: animateSurface, getState: () => state, openSettings: () => settings.open("voice"), prepareController: () => settings.ensureSaved() });
const settings = createSettings({
  send, icon: chromeIcon, animate: animateSurface, getState: () => state,
  onVisibility: open => setWorkspaceModal("settings", open),
  onChange() {
    themeSnapshot = "";
    if (state) applyTheme(state);
    for (const pane of panes.values()) pane.term.options.cursorBlink = !prefersReducedMotion();
    if (state) settleMotion();
  },
  onTab(tab) { if (tab === "appearance") backgroundPicker.refresh(); },
});
const backgroundPicker = createBackgroundPicker({ onChange() {
  if (state) for (const pane of panes.values()) syncPaneBackground(pane, state);
}, showSettings: () => settings.open("backgrounds"), hideSettings: () => settings.close() });
const chromeControls = installChromeControls(animateSurface);

// A webview that fails early fails silently, so anything that goes wrong goes
// back to Go over a channel that does not depend on the runtime bridge working.
const report = (what) => window.__featherLog?.(what);

appbar.addEventListener("click", (event) => {
  if (event.target.closest("#overview-toggle")) {
    toggleOverview();
    return;
  }
  if (overview.active && !event.target.closest("[data-window]")) return;
  const git = event.target.closest("[data-app-git]");
  if (git) {
    gitPanel.openBranches(git);
    return;
  }
  const command = event.target.closest("[data-cmd]");
  if (command) {
    send({ t: "cmd", do: command.dataset.cmd });
    return;
  }
  const control = event.target.closest("[data-window]");
  if (!control) return;
  const actions = { minimise: "Minimise", maximise: "ToggleMaximise", close: "Close" };
  const action = actions[control.dataset.window];
  if (action) Promise.resolve(Window[action]()).catch((error) => report(error));
});

// ---------------------------------------------------------------------------
// Measuring
// ---------------------------------------------------------------------------

// A timer rather than an animation frame: a window that is not painting yet
// never fires the latter, and measuring only needs layout, which
// getBoundingClientRect forces on its own.
const tick = () => new Promise((resolve) => setTimeout(resolve, 16));

function installTerminalRenderer(term) {
  const renderer = new (CanvasRenderer())();
  term.loadAddon(renderer);
  const dispose = term.dispose.bind(term);
  term.dispose = () => {
    // The canvas addon restores the default renderer during disposal, while
    // the terminal's rendering services must still be alive.
    renderer.dispose();
    dispose();
  };
}

// Go lays panes out in cells, so it needs to know exactly how big one is. The
// only authority on that is a real terminal with the real font, so we build one
// off-screen and measure what it produced. It takes a frame or two after open()
// before the renderer has measured the font, hence the retries.
async function measureCell(font) {
  await loadTerminalFont(font);
  const host = document.createElement("div");
  host.style.width = "900px";
  host.style.height = "600px";
  probeHost.appendChild(host);
  const term = new (Terminal())({
    fontFamily: font.family,
    fontSize: font.size,
    lineHeight: terminalLineHeight,
    customGlyphs: true,
  });
  term.open(host);
  installTerminalRenderer(term);

  let size = null;
  for (let attempt = 0; attempt < 30 && !size; attempt++) {
    const screen = host.querySelector(".xterm-screen");
    if (screen && term.cols >= 1 && term.rows >= 1) {
      const box = screen.getBoundingClientRect();
      if (box.width > 0 && box.height > 0) {
        size = { w: box.width / term.cols, h: box.height / term.rows };
        break;
      }
    }
    await tick();
  }
  term.dispose();
  host.remove();
  return size;
}

async function loadTerminalFont(font) {
  if (!document.fonts?.load) return;
  try {
    await Promise.all([
      document.fonts.load(`${font.size}px ${font.family}`),
      document.fonts.load(`700 ${font.size}px ${font.family}`),
    ]);
  } catch (error) {
    report("font fallback: " + error);
  }
}

function fontIdentity(font) {
  return `${font.family}\n${font.size}\n${terminalLineHeight}`;
}

function syncConfiguredFont(s) {
  if (!s.font?.family || !s.font?.size) return;
  const identity = fontIdentity(s.font);
  if (identity === measuredFont) return;
  measuredFont = identity;
  const version = ++fontMeasureVersion;
  measureCell(s.font).then((measured) => {
    if (!measured || version !== fontMeasureVersion) return;
    cell = measured;
    for (const pane of panes.values()) {
      pane.term.options.fontFamily = s.font.family;
      pane.term.options.fontSize = s.font.size;
      pane.term.options.lineHeight = terminalLineHeight;
    }
    send({ t: "metrics", ...windowMetrics() });
  }).catch((error) => report("font measurement: " + error));
}

async function hello() {
  const style = getComputedStyle(document.documentElement);
  const family = style.getPropertyValue("--font").trim();
  const size = parseFloat(style.getPropertyValue("--font-size"));
  terminalLineHeight = parseFloat(style.getPropertyValue("--term-line-height")) || 1.25;

  const measured = await measureCell({ family, size });
  if (!measured) {
    report("could not measure a terminal cell; falling back to an estimate");
  } else {
    cell = measured;
  }
  measuredFont = fontIdentity({ family, size });
  send({ t: "hello", viewer: outputViewer, ...windowMetrics() });
}

function windowMetrics() {
  const style = getComputedStyle(document.documentElement);
  const value = (name, fallback) => {
    const number = parseFloat(style.getPropertyValue(name));
    return Number.isFinite(number) ? number : fallback;
  };
  return {
    cellW: cell.w,
    cellH: cell.h,
    pixelW: window.innerWidth,
    pixelH: window.innerHeight,
    topInset: value("--app-h", 54),
    bottomInset: value("--status-h", 44),
    titleHeight: value("--title-h", 48),
    contentPadding: value("--card-pad", 14),
    railCols: Math.ceil((railCollapsed ? 52 : railWidth) / cell.w),
    workspacePadding: 0,
  };
}

let resizeTimer = null;
let resizeQueued = false;
let resizeEndTimer = null;
function queueWindowMetrics() {
  // One metrics message per frame while the window moves, so the tiles track
  // the pointer instead of jumping once it stops. The cell size cannot change
  // without the font changing, so measuring is cheap and Go coalesces the
  // resulting resizes onto its own frame.
  if (resizeQueued) return;
  resizeQueued = true;
  const flush = () => {
    resizeQueued = false;
    send({ t: "metrics", ...windowMetrics() });
  };
  if (typeof requestAnimationFrame === "function") requestAnimationFrame(flush);
  else setTimeout(flush, 16);
}
window.addEventListener("resize", () => {
  closeTileMenu();
  document.body.classList.add("resizing");
  queueWindowMetrics();
  clearTimeout(resizeTimer);
  clearTimeout(resizeEndTimer);
  resizeTimer = setTimeout(() => {
    send({ t: "metrics", ...windowMetrics() });
    resizeEndTimer = setTimeout(() => document.body.classList.remove("resizing"), 60);
  }, 40);
});

// Both panel edges follow the latest pointer position once per frame. Persist
// preferences only after dragging, and flush the last move before releasing.
function bindPanelResize(handle, move, finish = () => {}) {
  let frame = 0;
  let pendingX = null;
  const flush = () => {
    frame = 0;
    if (pendingX === null) return;
    const x = pendingX;
    pendingX = null;
    move(x);
  };
  handle.addEventListener("pointerdown", (event) => {
    if (event.button !== 0 || !event.isPrimary) return;
    event.preventDefault();
    handle.setPointerCapture(event.pointerId);
    handle.classList.add("dragging");
    document.body.classList.add("resizing", "panel-resizing");
  });
  handle.addEventListener("pointermove", (event) => {
    if (!handle.hasPointerCapture(event.pointerId)) return;
    pendingX = event.clientX;
    if (!frame) frame = requestAnimationFrame(flush);
  });
  for (const kind of ["pointerup", "pointercancel", "lostpointercapture"]) {
    handle.addEventListener(kind, (event) => {
      if (!handle.classList.contains("dragging")) return;
      cancelAnimationFrame(frame);
      flush();
      handle.classList.remove("dragging");
      document.body.classList.remove("resizing", "panel-resizing");
      if (handle.hasPointerCapture(event.pointerId)) handle.releasePointerCapture(event.pointerId);
      finish();
      // Metadata and title updates are deferred while resizing.
      if (state) apply(state);
    });
  }
}

// ---------------------------------------------------------------------------
// Applying state
// ---------------------------------------------------------------------------

// Wails delivers an event's payload on `.data`, wrapping it in an array only
// when several were emitted. Indexing unconditionally would take the first
// *character* of a string payload, which is a maddening way to read an error.
const payload = (event) => (Array.isArray(event?.data) ? event.data[0] : event?.data);

Events.On("feather:state", (event) => apply(payload(event)));
Events.On("feather:git", (event) => gitPanel.handleResult(payload(event)));
Events.On("feather:voice", (event) => { const data = payload(event); voicePanel.handleResult(data); settings.handleVoiceResult(data); });
Events.On("feather:data", (event) => {
  const chunk = payload(event);
  if (chunk) write(chunk.id, chunk.b64, chunk.generation, chunk);
});
Events.On("feather:fatal", (event) => {
  const message = payload(event);
  const node = document.createElement("div");
  node.id = "fatal";
  node.textContent = "feather: " + message;
  document.body.appendChild(node);
});

function write(id, b64, generation, delivery = null) {
  if (delivery?.viewer && delivery.viewer !== outputViewer) return;
  const pane = panes.get(id);
  const pending = early.get(id);
  if (pane?.generation > generation || pending?.generation > generation) return;
  let bytes;
  try { bytes = decode(b64); }
  catch (error) {
    if (pane?.generation === generation) failOutput(pane, error);
    else early.set(id, { generation, chunks: [], error });
    return;
  }
  if (!pane?.term || pane.generation !== generation) {
    // The state message that creates this pane is on its way; hold the bytes
    // until it lands rather than losing the first thing a program prints.
    if (pending?.generation === generation) pending.chunks.push({ bytes, delivery });
    else early.set(id, { generation, chunks: [{ bytes, delivery }] });
    return;
  }
  writePane(pane, bytes, delivery);
}

function acknowledgeOutput(pane, end) {
  if (pane.disposed || pane.outputFailed) return;
  try {
    Promise.resolve(send({ t: "outputAck", viewer: outputViewer, id: pane.id, generation: pane.generation, end })).catch(() => {
      // Cumulative ACKs are idempotent. A temporary bridge failure should not
      // strand producer credit; one retry timer suffices for this parser.
      if (!pane.disposed && !pane.ackTimer) pane.ackTimer = setTimeout(() => {
        pane.ackTimer = 0;
        acknowledgeOutput(pane, pane.outputParsed);
      }, 250);
    });
  } catch (error) { failOutput(pane, error); }
}

function failOutput(pane, error) {
  if (pane.disposed || pane.outputFailed) return;
  pane.outputFailed = true;
  clearTimeout(pane.outputWatchdog);
  const notice = document.createElement("div");
  notice.className = "terminal-output-error";
  notice.setAttribute("role", "alert");
  notice.textContent = "Terminal output paused. Restart this terminal to continue.";
  const restart = document.createElement("button");
  restart.type = "button";
  restart.textContent = "Restart terminal";
  restart.addEventListener("click", () => send({ t: "tile", id: pane.id, do: "restart" }));
  notice.appendChild(restart);
  pane.card.appendChild(notice);
  report(`terminal ${pane.id}:${pane.generation} output paused: ${error}`);
  send({ t: "outputError", viewer: outputViewer, id: pane.id, generation: pane.generation });
}

function queueTermWrite(pane, bytes, done) {
  if (pane.disposed || pane.outputFailed) return;
  pane.pendingWrites++;
  try {
    pane.term.write(bytes, () => {
      pane.pendingWrites--;
      if (!pane.disposed && !pane.outputFailed) {
        try { done?.(); } catch (error) { failOutput(pane, error); }
      }
    });
  } catch (error) {
    pane.pendingWrites--;
    failOutput(pane, error);
  }
}

function writePane(pane, bytes, delivery) {
  if (pane.disposed || pane.outputFailed) return;
  const end = delivery?.viewer ? delivery.end : 0;
  if (delivery?.viewer) {
    if (!Number.isSafeInteger(end) || end <= 0) {
      failOutput(pane, "terminal output has an invalid byte position");
      return;
    }
    if (end <= (pane.outputReceived || 0)) {
      if (end <= pane.outputParsed) acknowledgeOutput(pane, pane.outputParsed);
      return;
    }
    if (end !== (pane.outputReceived || 0) + bytes.length) {
      failOutput(pane, "terminal output arrived out of order");
      return;
    }
    pane.outputReceived = end;
    watchOutput(pane);
  }
  queueTermWrite(pane, bytes, () => {
    if (!end) return;
    pane.outputParsed = end;
    clearTimeout(pane.outputWatchdog);
    pane.outputWatchdog = 0;
    acknowledgeOutput(pane, end);
    if (pane.outputParsed < pane.outputReceived) watchOutput(pane);
  });
}

function watchOutput(pane) {
  if (pane.outputWatchdog) return;
  pane.outputWatchdog = setTimeout(() => {
    pane.outputWatchdog = 0;
    failOutput(pane, "terminal parser stopped acknowledging output");
  }, 15000);
}

function afterWrites(pane, action) {
  if (!pane.pendingWrites) {
    action();
    return;
  }
  queueTermWrite(pane, "", action);
}

function decode(b64) {
  if (typeof Uint8Array.fromBase64 === "function") {
    try {
      return Uint8Array.fromBase64(b64);
    } catch {}
  }
  const binary = atob(b64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
  return bytes;
}

function apply(s) {
  if (!s) return;
  state = s;
  cell = { w: s.cellW || cell.w, h: s.cellH || cell.h };
  const isResizing = document.body.classList.contains("resizing");
  if (isResizing) {
    layoutStage(s);
    syncPanes(s);
    drawDividers(s);
    drawStatus(s);
    return;
  }

  const sidebarNavigation = s.sidebar?.open && sidebarFace !== s.sidebar.tab && document.activeElement?.closest?.("button[data-tab],.web-back,.app-back");
  voicePanel.update(s);
  settings.update(s);

  applyTheme(s);
  syncConfiguredFont(s);
  layoutStage(s);
  syncPanes(s);
  drawDividers(s);
  drawRail(s);
  drawAppContext(s);
  drawSidebar(s, !!sidebarNavigation);
  if (findPaneID !== null && (s.prompt || s.palette || s.confirmation || s.welcome || s.help?.length || !s.panes?.some(p => p.id === findPaneID))) closeTerminalFind(false);
  if (menuSessionID !== null && !s.rail?.items?.some(item => item.id === menuSessionID)) closeTileMenu();
  if (menuPaneID !== null && (s.palette || s.prompt || s.confirmation || s.welcome || s.help?.length || !(s.panes || []).some((p) => p.id === menuPaneID))) closeTileMenu();

  const active = s.rail?.active ?? 0;
  if (cards.dataset.activeSession !== String(active)) {
    cards.dataset.activeSession = String(active);
  }
  drawStatus(s);
  drawOverlay(s);
  overviewToggle.disabled = overviewBlocked(s);
  if (overview.active && overviewBlocked(s)) closeOverview();
}

function applyTheme(s) {
  const root = document.documentElement;
  const snapshot = JSON.stringify([s.theme, s.font, cell.w, cell.h, s.pad,
    s.topInset, s.bottomInset, s.titleHeight, s.contentPadding]);
  const changed = snapshot !== themeSnapshot;
  const t = changed ? settings.theme(s.theme) : currentTheme;
  if (changed) {
    themeSnapshot = snapshot;
    currentTheme = t;
    setStyle(root, "--bg", t.background);
    setStyle(root, "--surface", t.surface);
    setStyle(root, "--surface-hi", t.surfaceHi);
    setStyle(root, "--text", t.text);
    setStyle(root, "--dim", t.dim);
    setStyle(root, "--accent", t.accent);
    setStyle(root, "--ok", t.ok);
    setStyle(root, "--warn", t.warn);
    setStyle(root, "--error", t.error);
    setStyle(root, "--terminal-bg", t.terminal.background);
    setStyle(root, "color-scheme", t.light ? "light" : "dark");
    setStyle(root, "--shadow-opacity", t.light ? ".14" : ".28");
    setStyle(root, "--plane-depth", t.light ? t.surfaceHi : "#000000");
    setStyle(root, "--line-weight", (t.contrast ? 50 : t.lineWeight ?? 30) + "%");
    setStyle(root, "--line-soft-weight", (t.contrast ? 30 : t.lineSoftWeight ?? 15) + "%");
    setStyle(root, "--line-bright-weight", (t.contrast ? 70 : t.lineBrightWeight ?? 46) + "%");
    setStyle(root, "--syntax-keyword", `color-mix(in oklab, ${t.ansi?.[5] || t.accent} 36%, var(--ink))`);
    setStyle(root, "--syntax-string", "color-mix(in oklab, var(--ok) 78%, var(--ink))");
    setStyle(root, "--syntax-number", t.warn);
    setStyle(root, "--syntax-comment", t.dim);
    for (const [index, name] of ["red", "yellow", "green", "cyan", "blue", "purple"].entries()) setStyle(root, "--identity-" + name, t.identities[index] || "");
    setStyle(root, "--identity-muted", t.identities.length ? t.dim : "");
    for (const [name, value] of Object.entries({ bg: s.theme.background, surface: s.theme.surface, text: s.theme.text, accent: s.theme.accent })) setStyle(root, "--config-" + name, value);
    setStyle(root, "--cell-w", cell.w + "px");
    setStyle(root, "--cell-h", cell.h + "px");
    setStyle(root, "--pad", s.pad + "px");
    if (s.topInset) setStyle(root, "--app-h", s.topInset + "px");
    if (s.bottomInset) setStyle(root, "--status-h", s.bottomInset + "px");
    if (s.titleHeight) setStyle(root, "--title-h", s.titleHeight + "px");
    if (s.contentPadding != null) setStyle(root, "--card-pad", s.contentPadding + "px");
    if (s.font?.family) setStyle(root, "--font", s.font.family);
    if (s.font?.size) setStyle(root, "--font-size", s.font.size + "px");
    shadeGround(t);
  }
  backgroundPicker.update(s, t.terminal.background);
  // Include terminals kept alive in other sessions. Recoloring an existing
  // renderer preserves its buffer, selection, scrollback and input routing.
  for (const pane of panes.values()) syncPaneBackground(pane, s);
}

// layoutStage keeps the two halves of the window exactly where Go put them:
// the tiles get the columns left of the sidebar, and the sidebar gets the rest.
function layoutStage(s) {
  const pad = s.pad;
  const top = pad + (s.topInset || 0);
  const rows = s.topInset ? s.rows : s.rows - 1;
  const side = s.sidebar || { open: false };
  const strip = s.rail || { open: false };
  const left = strip.open ? strip.x + strip.w : 0;
  const right = side.open ? side.x : s.cols;
  // The stage still starts where the window does, even with a rail in the way.
  // Tiles are positioned inside it from the columns Go gave them, and those are
  // counted from the window's edge; moving the stage would offset every one of
  // them by the width of the rail.
  setStyle(stage, "left", pad + "px");
  setStyle(stage, "top", top + "px");
  setStyle(stage, "width", px(right * cell.w));
  setStyle(stage, "height", px(rows * cell.h));

  setHidden(rail, !strip.open);
  if (strip.open) {
    setStyle(rail, "left", px(pad + strip.x * cell.w));
    setStyle(rail, "top", top + "px");
    setStyle(rail, "width", px(strip.w * cell.w));
    setStyle(rail, "height", px(rows * cell.h));
  }

  // The composer floats over the tiles, so it lines up with them rather than
  // with the window — otherwise it would sit half under a panel.
  const tileLeft = pad + (s.tileArea?.x ?? left) * cell.w;
  const tileWidth = (s.tileArea?.w ?? right - left) * cell.w;
  const composerWidth = Math.min(680, tileWidth - 24);
  setStyle(composer, "width", px(composerWidth));
  setStyle(composer, "left", px(tileLeft + Math.round((tileWidth - composerWidth) / 2)));

  showSidebar(!!side.open);
  if (side.open) {
    sideResize.setAttribute("aria-valuenow", String(Math.round(side.w * cell.w)));
    setStyle(sidebar, "left", px(pad + side.x * cell.w));
    setStyle(sidebar, "top", top + "px");
    setStyle(sidebar, "width", px(side.w * cell.w));
    setStyle(sidebar, "height", px(rows * cell.h));
  }
}

// Sidebar motion
function finishSidebarMotion() {
  const animation = sidebarAnimation;
  sidebarAnimation = null;
  animation?.cancel();
  sidebar.classList.remove("opening", "closing");
  setHidden(sidebar, !sidebarShown);
}

function showSidebar(open) {
  if (sidebarShown === open) return;
  const previous = sidebarShown;
  const current = sidebar.hidden ? null : getComputedStyle(sidebar);
  const from = current ? { opacity: current.opacity, transform: current.transform } : { opacity: 0, transform: "translateX(8px)" };
  const returnFocus = !open && document.activeElement?.closest?.("#sidebar");
  sidebarShown = open;
  finishSidebarMotion();
  if (!open) finishSidebarFace();
  sidebar.setAttribute("aria-hidden", String(!open));
  sidebar.inert = !open;
  sidebarToggle.setAttribute("aria-expanded", String(open));
  sidebarToggle.setAttribute("aria-label", open ? "Hide sidebar" : "Show sidebar");
  if (returnFocus) sidebarToggle.focus();
  if ((!open && previous === null) || prefersReducedMotion() || !sidebar.animate) return;
  setHidden(sidebar, false);
  sidebar.classList.add(open ? "opening" : "closing");
  const animation = sidebar.animate([from, open ? { opacity: 1, transform: "translateX(0)" } : { opacity: 0, transform: "translateX(6px)" }], {
    duration: open ? 240 : 160, easing: motionEase, fill: "both",
  });
  sidebarAnimation = animation;
  animation.onfinish = () => {
    if (sidebarAnimation === animation) finishSidebarMotion();
  };
}

function finishSidebarFace() {
  const animation = sidebarFaceAnimation;
  sidebarFaceAnimation = null;
  animation?.cancel();
  sideViews.classList.remove("switching");
}

function showSidebarFace(face, sessionID) {
  if (sidebarFace === face && sidebarSession === sessionID) return;
  const previous = sidebarFace;
  const opacity = sidebarFaceAnimation ? getComputedStyle(sideViews).opacity : .4;
  sidebarFace = face;
  sidebarSession = sessionID;
  finishSidebarFace();
  // Session changes leave this surface anchored. Only an actual tab change
  // needs a content transition; an identity transform can also rebase fixed UI.
  if (!previous || previous === face || !sidebarShown || prefersReducedMotion() || !sideViews.animate) return;
  sideViews.classList.add("switching");
  const animation = sideViews.animate([
    { opacity },
    { opacity: 1 },
  ], { duration: 200, easing: motionEase, fill: "both" });
  sidebarFaceAnimation = animation;
  animation.onfinish = () => {
    if (sidebarFaceAnimation === animation) finishSidebarFace();
  };
}

const px = (v) => v + "px";

// Overview
// The overview is a dome, not a corkboard. World coordinates are flattened by
// the camera, wrapped onto the inside of a sphere, then pushed through the same
// perspective the browser applies to the cards. Cards, session plates, the dot
// grid and hit testing all run through domeWrap, so the whole thing reads as
// one curved surface instead of a flat sheet with decoration painted on it.
const dome = { radius: 1600, depth: 5760, limit: 1.13, lean: 0 };

// One lamp for the whole scene, hung above and in front of the viewer. Every
// piece of shading below comes off this single vector -- the wash across a
// tile's face, the shadow it drops on the ground -- so the dome reads as a
// surface under a light rather than a pile of separately decorated rectangles.
const light = [0, -Math.sin(.44), Math.cos(.44)];

// How far a tile rises off the surface under the pointer, in screen pixels
// along its own normal: far enough to part it from the ground and let its
// shadow open up, not so far that it stops belonging to the dome. The selected
// tile stands proud by a fraction of it, so keyboard navigation has the same
// spatial answer the pointer gets.
const hoverLift = 46;
const selectedLift = .34;

// The ground is painted on a canvas, which cannot read the stylesheet's tokens,
// so the planes it needs are mixed here from the same nine configured colours.
// Keep these in step with --plane-sunk and --plane-void.
const ground = { void: "#0d0e0f", plate: "#111213", lift: "rgba(255,255,255,.03)", dot: "rgba(140,145,150,.3)", edge: "rgba(255,255,255,.06)", plateEdge: "rgba(255,255,255,.09)", pad: "rgba(255,255,255,.05)", padHi: "rgba(255,255,255,.08)", sheen: "rgba(255,255,255,.1)", shadow: "rgba(0,0,0,.5)" };

function readInk(value) {
  const hex = String(value || "").trim().replace(/^#/, "");
  const full = hex.length === 3 ? [...hex].map((c) => c + c).join("") : hex;
  const n = parseInt(full.slice(0, 6), 16);
  return full.length >= 6 && Number.isFinite(n) ? [n >> 16 & 255, n >> 8 & 255, n & 255] : [22, 23, 24];
}

const mixInk = (a, b, amount) => a.map((v, i) => Math.round(v + (b[i] - v) * amount));
const ink = (rgb, alpha = 1) => `rgba(${rgb[0]}, ${rgb[1]}, ${rgb[2]}, ${alpha})`;
const luminance = rgb => rgb.reduce((sum, v, i) => sum + (v / 255 <= .04045 ? v / 255 / 12.92 : ((v / 255 + .055) / 1.055) ** 2.4) * [.2126, .7152, .0722][i], 0);

function captionInk(color, background) {
  const from = readInk(color), base = luminance(readInk(background));
  const contrast = rgb => (Math.max(luminance(rgb), base) + .05) / (Math.min(luminance(rgb), base) + .05);
  if (contrast(from) >= 4.5) return color;
  const to = base > .179 ? [0, 0, 0] : [255, 255, 255];
  let low = 0, high = 1;
  for (let i = 0; i < 8; i++) {
    const amount = (low + high) / 2;
    if (contrast(mixInk(from, to, amount)) >= 4.5) high = amount;
    else low = amount;
  }
  return ink(mixInk(from, to, high));
}

function shadeGround(theme) {
  if (!renderChanged(overviewSurface, [theme?.background, theme?.dim, theme?.surfaceHi])) return;
  const bg = readInk(theme?.background), dim = readInk(theme?.dim);
  ground.void = ink(mixInk(bg, theme.light ? readInk(theme.surfaceHi) : [0, 0, 0], theme.light ? .6 : .68));
  // The ground has to sit clearly above the void or the dome has no silhouette
  // and the whole frame collapses into one dark field. The vignette takes the
  // rim back down towards the void, so this is the value at the middle, where
  // the light is.
  ground.plate = ink(mixInk(bg, [0, 0, 0], theme.light ? .02 : .3));
  // Four steps of value from the void up to a tile: the dark it all floats in,
  // the workspace ground, the pad a session sits on, and the tile standing on
  // that. Each one has to be a visible step or a shadow has nothing to fall
  // onto. The pads stay slightly transparent so the grid still reads under
  // them.
  ground.pad = ink(mixInk(bg, readInk(theme?.surfaceHi), .18), .85);
  ground.padHi = ink(mixInk(bg, readInk(theme?.surfaceHi), .55), .9);
  // A soft lift under the middle of the dome, where the lamp is pointing.
  ground.lift = ink(mixInk(bg, readInk(theme?.surfaceHi), .6), .5);
  ground.dot = ink(dim, .4);
  ground.edge = ink(dim, .2);
  ground.plateEdge = ink(dim, .34);
  // The same hairline of light along the top edge that every panel in the
  // window gets, bent around the dome.
  ground.sheen = ink(mixInk(bg, [255, 255, 255], .92), .11);
  // A shadow is an absence of light, so it is the void showing through the
  // ground rather than a grey laid on top of it.
  ground.shadow = ink(mixInk(bg, [0, 0, 0], .92), .72);
}

function domeShape(size) {
  // A wide dome: the arc that matters is the one the viewport sits on, and at
  // this radius the corners bow by about a fifth while the middle stays flat
  // enough to read. Anything tighter and the tiles start looking like a lens
  // effect rather than a surface.
  //
  // The bow belongs to standing back. Lean in past the fitted view and it eases
  // open until the ground is flat: a tile you are reading close up should not
  // be sitting on a slope, and one wider than the window would otherwise pivot
  // around a centre far off screen and show you nothing but its steep edge.
  dome.lean = Math.min(1, Math.max(0, (overview.scale / (overview.fit || 1) - 1) / 2.2));
  dome.radius = Math.max(560, Math.hypot(size.w, size.h) * .68) * (1 + dome.lean * dome.lean * 11);
  dome.depth = dome.radius * 4;
  // Past the fold angle the perspective divide starts pulling points back
  // towards the centre and the surface turns inside out. Stop well short of it;
  // anything that reaches the clamp is faded away rather than drawn.
  dome.limit = Math.min(1.2, Math.acos(1 / (dome.depth / dome.radius + 1)) * .84);
}

// domeWrap takes an offset from the viewport centre on the flat camera plane
// and says where it sits in the browser's 3D space: the point itself, the tilt
// that keeps a tile flat against the surface there, and the direction that
// patch of surface faces.
function domeWrap(u, v) {
  const distance = Math.hypot(u, v);
  const raw = distance / dome.radius;
  const angle = Math.min(dome.limit, raw);
  const spread = distance < 1e-6 ? 1 : dome.radius * Math.sin(angle) / distance;
  const z = dome.radius * (Math.cos(angle) - 1);
  const x = u * spread, y = v * spread;
  const axis = distance < 1e-6 ? [0, 1] : [-v / distance, u / distance];
  // On a sphere the normal is the radius through the point, so the direction
  // the surface faces falls out of the position for free.
  const normal = [x / dome.radius, y / dome.radius, (z + dome.radius) / dome.radius];
  return { x, y, z, angle, raw, axis, normal };
}

// domeUnwrap answers the opposite question -- which flat offset is under this
// pixel -- which zooming needs so the point under the cursor stays put. The eye
// sits at (ex, ey, depth) and the screen at z = 0, so this is one ray fired
// back through the pixel until it meets the sphere.
function domeUnwrap(x, y, ex = 0, ey = 0) {
  const radius = dome.radius, depth = dome.depth;
  const dx = x - ex, dy = y - ey, dz = -depth;
  // The eye measured from the sphere's centre, which sits one radius behind the
  // apex.
  const ax = ex, ay = ey, az = depth + radius;
  const along = ax * dx + ay * dy + az * dz;
  const span = dx * dx + dy * dy + dz * dz;
  const outside = ax * ax + ay * ay + az * az - radius * radius;
  // A pixel beyond the dome's silhouette never crosses the sphere. Its closest
  // approach is the rim, which is where it would have been clamped anyway.
  const step = (-along - Math.sqrt(Math.max(0, along * along - span * outside))) / span;
  const px = ex + step * dx, py = ey + step * dy, pz = depth + step * dz;
  const flat = Math.hypot(px, py);
  if (flat < 1e-6) return { u: 0, v: 0 };
  const angle = Math.min(dome.limit, Math.acos(Math.max(-1, Math.min(1, (pz + radius) / radius))));
  const reach = angle * radius / flat;
  return { u: px * reach, v: py * reach };
}

// A face turned away from the lamp loses value. That is the whole lighting
// model: no colour, no highlight, just how much light a plane at this angle
// still catches.
function tileShade(normal) {
  const facing = normal[0] * light[0] + normal[1] * light[1] + normal[2] * light[2];
  return Math.max(0, Math.min(.24, (1 - facing) * .46));
}

// overviewCamera bundles one frame's projection so the cards, the canvas and
// the hit test cannot drift apart.
function overviewCamera(size) {
  domeShape(size);
  const cx = size.w / 2, cy = size.h / 2;
  const scale = overview.scale;
  const originX = overview.x, originY = overview.y;
  // The eye leans with the pointer. Nothing rotates and nothing at the apex
  // moves; the rim swings by a few pixels, which is the whole difference
  // between a picture of a curve and a surface you are standing in front of.
  // CSS is handed the same eye, so the cards and the canvas stay glued
  // together while it moves.
  const ex = overview.eyeX, ey = overview.eyeY;
  const flat = (wx, wy) => domeWrap(originX + wx * scale - cx, originY + wy * scale - cy);
  const screen = (x, y, z) => {
    const k = dome.depth / (dome.depth - z);
    return [cx + ex + (x - ex) * k, cy + ey + (y - ey) * k];
  };
  const project = (wx, wy) => {
    const point = flat(wx, wy);
    return screen(point.x, point.y, point.z);
  };
  // place builds the CSS transform for a box of world size w by h hung from the
  // world point (wx, wy). Pass a size to hang it from its centre -- tiles want
  // that -- or zero to hang it from its own top-left corner. lift pushes it off
  // the surface along the normal, which is what the pointer does to a tile.
  const place = (wx, wy, w, h, lift = 0) => {
    const point = flat(wx, wy);
    return `translate3d(${cx + point.x}px, ${cy + point.y}px, ${point.z}px)` +
      ` rotate3d(${point.axis[0]}, ${point.axis[1]}, 0, ${point.angle}rad)` +
      (lift ? ` translateZ(${lift}px)` : "") + ` scale(${scale})` +
      (w || h ? ` translate(${-w / 2}px, ${-h / 2}px)` : "");
  };
  // reach reports how far past the dome's usable arc a point has run: 0 while
  // it is still projected faithfully, 1 once it has been clamped onto the rim.
  // Past the clamp a tile keeps its size but loses its angle, so it smears
  // across the rim edge-on. Fade those out rather than let them pile up.
  const reach = (wx, wy) => Math.max(0, (flat(wx, wy).raw / dome.limit - .85) / .15);
  // A tile is a flat quad glued to the dome at its centre, so everything that
  // belongs to it rides the tangent plane there rather than the curve itself:
  // its corners, the wash of shade across its face, the shadow it drops. plane
  // works that frame out once and the transform, the hit test, the light and
  // the shadow all read it back, rather than each deriving it again slightly
  // differently.
  const plane = (box, lift = 0) => {
    const point = flat(box.x + box.w / 2, box.y + box.h / 2);
    const [ax, ay] = point.axis;
    const cos = Math.cos(point.angle), sin = Math.sin(point.angle), rest = 1 - cos;
    const right = [cos + ax * ax * rest, ax * ay * rest, -ay * sin];
    const down = [ax * ay * rest, cos + ay * ay * rest, ax * sin];
    const normal = point.normal;
    const ox = point.x + normal[0] * lift, oy = point.y + normal[1] * lift, oz = point.z + normal[2] * lift;
    // at maps an offset from the tile's centre, in the tile's own unscaled
    // pixels, to the pixel it lands on.
    const at = (dx, dy) => {
      const sx = dx * scale, sy = dy * scale;
      return screen(ox + sx * right[0] + sy * down[0], oy + sx * right[1] + sy * down[1], oz + sx * right[2] + sy * down[2]);
    };
    // How squarely this face meets the lamp, and which way is uphill towards it
    // across the face. Between them they give the depth of the shade and the
    // direction the shadow falls.
    const facing = normal[0] * light[0] + normal[1] * light[1] + normal[2] * light[2];
    const slope = [
      light[0] * right[0] + light[1] * right[1] + light[2] * right[2],
      light[0] * down[0] + light[1] * down[1] + light[2] * down[2],
    ];
    const corners = () => [[-1, -1], [1, -1], [1, 1], [-1, 1]].map(([sx, sy]) => at(sx * box.w / 2, sy * box.h / 2));
    // The tile's own rounded outline, optionally grown and shoved sideways --
    // which is all a dropped shadow is. Its edges are straight lines on a flat
    // plane, so only the corners need subdividing.
    const outline = (radius, grow = 0, offX = 0, offY = 0) =>
      plateOutline({ x: -box.w / 2 - grow, y: -box.h / 2 - grow, w: box.w + grow * 2, h: box.h + grow * 2 }, radius + grow, 1)
        .map(([dx, dy]) => at(dx + offX, dy + offY));
    return { at, right, down, normal, facing, slope, corners, outline, shade: tileShade(normal) };
  };
  return { size, cx, cy, scale, eyeX: ex, eyeY: ey, x: originX, y: originY, flat, screen, project, place, plane, reach };
}

// insideQuad is a point-in-convex-polygon test: the point is inside when it
// stays on the same side of every edge.
function insideQuad(quad, x, y) {
  let side = 0;
  for (let i = 0; i < quad.length; i++) {
    const [ax, ay] = quad[i], [bx, by] = quad[(i + 1) % quad.length];
    const cross = (bx - ax) * (y - ay) - (by - ay) * (x - ax);
    if (!cross) continue;
    const sign = cross > 0 ? 1 : -1;
    if (side && sign !== side) return false;
    side = sign;
  }
  return side !== 0;
}

// plateOutline walks a rounded rectangle in short steps. On the ground the
// straight edges have to be subdivided or they cut chords across the dome
// instead of bending with it; on a tile's own flat plane they are straight
// lines and one step is exact.
function plateOutline(box, radius, steps = 10) {
  const r = Math.max(0, Math.min(radius, box.w / 2, box.h / 2));
  const x0 = box.x, y0 = box.y, x1 = box.x + box.w, y1 = box.y + box.h;
  const points = [[x0 + r, y0]];
  const edge = (ax, ay, bx, by) => {
    for (let i = 1; i <= steps; i++) points.push([ax + (bx - ax) * i / steps, ay + (by - ay) * i / steps]);
  };
  const arc = (ax, ay, from) => {
    for (let i = 1; i <= 5; i++) {
      const a = from + i / 5 * Math.PI / 2;
      points.push([ax + Math.cos(a) * r, ay + Math.sin(a) * r]);
    }
  };
  edge(x0 + r, y0, x1 - r, y0);
  arc(x1 - r, y0 + r, -Math.PI / 2);
  edge(x1, y0 + r, x1, y1 - r);
  arc(x1 - r, y1 - r, 0);
  edge(x1 - r, y1, x0 + r, y1);
  arc(x0 + r, y1 - r, Math.PI / 2);
  edge(x0, y1 - r, x0, y0 + r);
  arc(x0 + r, y0 + r, Math.PI);
  return points;
}

function overviewBlocked(s) {
  return !s || !!(s.palette || s.prompt || s.confirmation || s.welcome || s.help?.length || directoryDialog.open || document.querySelector(".git-dialog-backdrop"));
}

function toggleOverview() {
  if (overview.active) closeOverview();
  else openOverview();
}

function openOverview() {
  if (overview.active || overviewBlocked(state) || dividerLayer.classList.contains("resizing") || sideResize.classList.contains("dragging")) return;
  overview.focus = document.activeElement;
  closeTileMenu();
  closeTerminalFind(false);
  cancelDrag();
  dragging = false;
  overview.active = true;
  pauseSidebarPreviews();
  renderedInputs.delete(overviewWorld);
  overview.inputEpoch++;
  overview.selected = state.panes?.find((p) => p.focused)?.id ?? null;
  for (const pane of panes.values()) pane.term.blur();
  for (const node of [rail, sidebar, composer, statusBar, appContext, sidebarToggle, stage]) node.inert = true;
  document.body.classList.add("overview-open");
  overviewToggle.setAttribute("aria-expanded", "true");
  setHidden(overviewViewport, false);
  overviewWorld.appendChild(cards);
  cards.inert = true;
  drawOverview(state, false);
  if (overview.selected != null) overview.lifts.set(overview.selected, selectedLift);
  fitOverview();
  overviewAnimate();
  overviewViewport.focus({ preventScroll: true });
}

function closeOverview(restore = true) {
  if (!overview.active) return;
  stopOverviewMotion();
  overview.pointer = null;
  overview.active = false;
  overviewViewport.classList.remove("panning", "over-tile");
  cards.inert = false;
  // The dome placed every card with a transform; the stage places them with
  // left and top, so hand them back untransformed.
  for (const pane of panes.values()) {
    pane.card.classList.remove("overview-lifted");
    setStyle(pane.card, "transform", "none");
    setStyle(pane.card, "opacity", "");
    setStyle(pane.card, "visibility", "");
  }
  stage.insertBefore(cards, dividerLayer);
  for (const node of [rail, sidebar, composer, statusBar, appContext, sidebarToggle, stage]) node.inert = false;
  document.body.classList.remove("overview-open");
  overviewToggle.setAttribute("aria-expanded", "false");
  setHidden(overviewViewport, true);
  if (restore && overview.focus?.isConnected) overview.focus.focus({ preventScroll: true });
  if (state) syncPanes(state);
  overview.focus = null;
  resumeSidebarPreviews();
}

function selectOverview(id = overview.selected) {
  if (!overview.tiles.some((tile) => tile.id === id)) return;
  closeOverview(false);
  send({ t: "overviewSelect", id });
}

function drawOverview(s, drawCamera = true) {
  const groups = s.overview || [];
  const projected = new Map(overview.tiles.map((tile) => [tile.id, tile]));
  const columns = Math.max(1, Math.ceil(Math.sqrt(groups.length)));
  const groupW = Math.max(840, ...groups.map((group) => group.area.w * cell.w));
  const groupH = Math.max(480, ...groups.map((group) => group.area.h * cell.h));
  // The header band has to clear the tiles' top corners, which ride above the
  // dome surface where the session sits off to one side.
  const gap = 120, header = 94;
  overview.tiles = [];
  overview.groups = [];
  const visible = new Set();
  const html = groups.map((group, index) => {
    const x = index % columns * (groupW + gap);
    const y = Math.floor(index / columns) * (groupH + header + gap);
    overview.groups.push({ x, y, w: groupW, h: groupH + header, active: !!group.active });
    const sx = groupW / Math.max(1, group.area.w * cell.w);
    const sy = groupH / Math.max(1, group.area.h * cell.h);
    for (const p of group.panes || []) {
      visible.add(p.id);
      const pane = ensurePane(p, s);
      const box = {
        id: p.id, generation: p.generation, kind: p.kind, group: index, x: x + (p.x - group.area.x) * cell.w * sx,
        y: y + header + (p.y - group.area.y) * cell.h * sy,
        w: Math.max(1, p.w * cell.w * sx), h: Math.max(1, p.h * cell.h * sy),
      };
      // Metadata snapshots rebuild the scene description. Keep its last
      // projection for hit testing when the camera and geometry are unchanged.
      const previous = projected.get(p.id);
      if (previous) Object.assign(box, { frame: previous.frame, quad: previous.quad, lift: previous.lift, fade: previous.fade });
      overview.tiles.push(box);
      const { card, termEl, term } = pane;
      const revealed = card.hidden;
      setHidden(card, false);
      // The dome transform carries the position, so the card sits at the
      // container origin and drawOverviewCamera moves it from there.
      setStyle(card, "left", "0px");
      setStyle(card, "top", "0px");
      setStyle(card, "width", px(box.w));
      setStyle(card, "height", px(box.h));
      setStyle(card, "--card-accent", settings.accent(p.accent));
      card.classList.toggle("focused", group.active && p.focused);
      card.classList.toggle("marked", p.marked);
      card.classList.toggle("exited", p.exited);
      card.setAttribute("aria-label", `${group.name} · ${p.title || p.label}`);
      drawTitle(pane, p);
      const contentW = Math.max(1, pane.cols * cell.w);
      const contentH = Math.max(1, pane.rows * cell.h);
      const top = s.titleHeight ?? 48, padding = s.contentPadding ?? 14;
      const scale = Math.max(.001, Math.min((box.w - padding * 2) / contentW, (box.h - top - padding * 2) / contentH, 1));
      setStyle(termEl, "width", px(contentW));
      setStyle(termEl, "height", px(contentH));
      setStyle(termEl, "left", px(Math.max(padding, (box.w - contentW * scale) / 2)));
      setStyle(termEl, "top", px(top + padding));
      setStyle(termEl, "transform", `scale(${scale})`);
      openTerm(pane);
      if (revealed) term.refresh(0, term.rows - 1);
    }
    return `<section class="overview-group${group.active ? " current" : ""}">` +
      `<h2>${esc(group.name)} <span>${(group.panes || []).length} ${(group.panes || []).length === 1 ? "tile" : "tiles"}${group.active ? " · Current session" : ""}</span></h2>` +
      (!(group.panes || []).length ? `<p class="overview-empty">No tiles in this session</p>` : "") + `</section>`;
  }).join("");
  for (const [id, pane] of panes) if (!visible.has(id)) setHidden(pane.card, true);
  if (!visible.has(overview.selected)) overview.selected = overview.tiles[0]?.id ?? null;
  overview.width = Math.max(1, ...overview.groups.map((group) => group.x + group.w));
  overview.height = Math.max(1, ...overview.groups.map((group) => group.y + group.h));
  if (paint(overviewGroups, html)) renderedInputs.delete(overviewWorld);
  overview.fit = overviewFitScale(overviewSize());
  const count = document.getElementById("overview-count");
  const label = `${groups.length} ${groups.length === 1 ? "session" : "sessions"} · ${visible.size} ${visible.size === 1 ? "tile" : "tiles"}`;
  if (count.textContent !== label) count.textContent = label;
  if (drawCamera) drawOverviewCamera();
}

// One loop drives everything that moves in here: the eye leaning after the
// pointer, a tile rising under it, a glide between two
// framings, and the drift left behind by a flick. They share a frame, so the
// dome is redrawn once however many of them happen to be running.
let overviewLoop = null;

function overviewAnimate() {
  if (overviewLoop || !overview.active || workspaceModals.size) return;
  const token = overviewLoop = {};
  overview.last = Date.now();
  const step = () => {
    if (overviewLoop !== token || !overview.active) return;
    const now = Date.now();
    const dt = Math.max(1, Math.min(64, now - overview.last));
    overview.last = now;
    const running = [advanceGlide(now), advanceDrift(dt), advanceEye(dt), advanceLift(dt)].some(Boolean);
    drawOverviewCamera();
    if (running) requestAnimationFrame(step);
    else overviewLoop = null;
  };
  requestAnimationFrame(step);
}

function stopOverviewMotion() {
  overviewLoop = null;
  overview.glide = null;
  overview.drift = null;
  overview.hover = null;
  overview.lifts.clear();
  overview.eyeX = overview.eyeY = overview.eyeAimX = overview.eyeAimY = 0;
}

// glideOverview eases the camera to a framing instead of cutting to it.
// Anything the hand is driving directly stays direct -- a drag and a wheel have
// to answer it exactly -- but a command with no position behind it, fit or the
// zoom buttons or arrowing onto an off-screen tile, travels there instead of
// teleporting and leaving you to work out what moved.
function glideOverview(to, span = 340) {
  overview.drift = null;
  if (prefersReducedMotion()) {
    overview.glide = null;
    overview.x = to.x;
    overview.y = to.y;
    overview.scale = to.scale;
    drawOverviewCamera();
    return;
  }
  overview.glide = { ...to, fromX: overview.x, fromY: overview.y, fromScale: overview.scale, at: Date.now(), span };
  overviewAnimate();
}

function advanceGlide(now) {
  const glide = overview.glide;
  if (!glide) return false;
  const t = Math.min(1, (now - glide.at) / glide.span);
  const eased = 1 - Math.pow(1 - t, 3);
  overview.x = glide.fromX + (glide.x - glide.fromX) * eased;
  overview.y = glide.fromY + (glide.y - glide.fromY) * eased;
  // Zoom is multiplicative, so it has to be interpolated that way or the first
  // half of the glide covers most of the distance.
  overview.scale = glide.fromScale * Math.pow(glide.scale / glide.fromScale, eased);
  if (t < 1) return true;
  overview.scale = glide.scale;
  overview.glide = null;
  return false;
}

// A flick keeps going. Friction is high enough that the dome comes to rest
// inside a second: this is a workspace with a few sessions on it, not a map to
// be thrown across the room.
function advanceDrift(dt) {
  const drift = overview.drift;
  if (!drift) return false;
  overview.x += drift.vx * dt;
  overview.y += drift.vy * dt;
  const decay = Math.exp(-dt / 190);
  drift.vx *= decay;
  drift.vy *= decay;
  if (Math.hypot(drift.vx, drift.vy) > .015) return true;
  overview.drift = null;
  return false;
}

// The eye trails the pointer rather than tracking it, so crossing the window
// leans the dome around slowly. Tracking exactly would tie the parallax to the
// hand and make the surface feel like it was stuck to the cursor.
function advanceEye(dt) {
  const dx = overview.eyeAimX - overview.eyeX, dy = overview.eyeAimY - overview.eyeY;
  if (Math.hypot(dx, dy) < .25) {
    overview.eyeX = overview.eyeAimX;
    overview.eyeY = overview.eyeAimY;
    return false;
  }
  const k = 1 - Math.exp(-dt / 110);
  overview.eyeX += dx * k;
  overview.eyeY += dy * k;
  return true;
}

function advanceLift(dt) {
  let running = false;
  const rise = prefersReducedMotion() ? 1 : dt / 165, fall = prefersReducedMotion() ? 1 : dt / 220;
  for (const tile of overview.tiles) {
    const to = tile.id === overview.hover ? 1 : tile.id === overview.selected ? selectedLift : 0;
    const from = overview.lifts.get(tile.id) || 0;
    if (from === to) continue;
    const next = to > from ? Math.min(to, from + rise) : Math.max(to, from - fall);
    if (next) overview.lifts.set(tile.id, next);
    else overview.lifts.delete(tile.id);
    if (next !== to) running = true;
  }
  return running;
}

function overviewSize() {
  const rect = overviewViewport.getBoundingClientRect();
  return { w: Math.max(1, rect.width), h: Math.max(1, rect.height), left: rect.left, top: rect.top };
}

// overviewFitScale is the zoom that frames every session with room to spare:
// filling the window edge to edge flattens the dome back into a wall of tiles.
// It also anchors the zoom range, so pulling back cannot strand the workspace
// as a speck in an empty void.
function overviewFitScale(size) {
  return Math.max(.01, Math.min(1, Math.max(1, size.w * .84) / overview.width, Math.max(1, size.h * .78) / overview.height));
}

function fitOverview(animate = false) {
  const size = overviewSize();
  overview.fit = overviewFitScale(size);
  const to = { scale: overview.fit };
  to.x = (size.w - overview.width * to.scale) / 2;
  to.y = 72 + (Math.max(1, size.h - 190) - overview.height * to.scale) / 2;
  if (animate) return glideOverview(to);
  overview.glide = null;
  overview.drift = null;
  overview.x = to.x;
  overview.y = to.y;
  overview.scale = to.scale;
  drawOverviewCamera();
}

function zoomOverview(factor, x, y, animate = false) {
  overview.drift = null;
  const size = overviewSize();
  domeShape(size);
  // Anchor the zoom on the flat point under the cursor, not the pixel: on a
  // curved surface those are different places once you leave the centre.
  const anchor = domeUnwrap((x ?? size.w / 2) - size.w / 2, (y ?? size.h / 2) - size.h / 2, overview.eyeX, overview.eyeY);
  const flatX = anchor.u + size.w / 2, flatY = anchor.v + size.h / 2;
  // Pulling back past half the fitted view strands the workspace as a speck in
  // an empty void, and there is nothing out there to go and look at.
  const floor = overviewFitScale(size) * .5;
  // Tapping the zoom button twice should step twice, so a glide already under
  // way is measured from where it is going rather than from where it is.
  const glide = overview.glide;
  const fromScale = glide?.scale ?? overview.scale;
  const fromX = glide?.x ?? overview.x, fromY = glide?.y ?? overview.y;
  const scale = Math.max(floor, Math.min(2.5, fromScale * factor));
  const ratio = scale / fromScale;
  const to = { scale, x: flatX - (flatX - fromX) * ratio, y: flatY - (flatY - fromY) * ratio };
  if (animate) return glideOverview(to, 260);
  overview.glide = null;
  overview.x = to.x;
  overview.y = to.y;
  overview.scale = to.scale;
  drawOverviewCamera();
}

function drawOverviewCamera() {
  const size = overviewSize();
  // Live terminal bytes and title updates do not move the scenery. Only
  // projection, lighting, scene or selection changes need another canvas draw.
  const inputs = [size.w, size.h, window.devicePixelRatio || 1, overview.x, overview.y,
    overview.scale, overview.fit, overview.eyeX, overview.eyeY,
    overview.width, overview.height, overview.selected, overview.hover,
    overview.groups.length, overview.tiles.length, ...Object.values(ground)];
  for (const group of overview.groups) inputs.push(group.x, group.y, group.w, group.h, group.active);
  for (const tile of overview.tiles) inputs.push(tile.id, tile.generation, tile.kind,
    tile.group, tile.x, tile.y, tile.w, tile.h, overview.lifts.get(tile.id) || 0);
  if (!renderChanged(overviewWorld, inputs)) return;
  const camera = overviewCamera(size);
  setStyle(overviewWorld, "--dome-depth", px(dome.depth));
  // The browser has to be told where the eye is, or the cards keep looking
  // straight ahead while the canvas leans.
  setStyle(overviewWorld, "perspective-origin", `${(camera.cx + camera.eyeX).toFixed(2)}px ${(camera.cy + camera.eyeY).toFixed(2)}px`);
  const sections = overviewGroups.children || [];
  // Session labels hang from the top centre of their plate. Out at the corner
  // the tangent plane is steep enough that the text reads as a glitch, and it
  // fights the first tile's raised corner for the same pixels.
  overview.groups.forEach((group, index) => {
    if (!sections[index]) return;
    const gone = camera.reach(group.x + group.w / 2, group.y + 14);
    setStyle(sections[index], "opacity", gone ? String(Math.max(0, 1 - gone).toFixed(3)) : "");
    setStyle(sections[index], "visibility", gone < 1 ? "" : "hidden");
    if (gone < 1) setStyle(sections[index], "transform", camera.place(group.x + group.w / 2, group.y + 14, 0, 0) + " translate(-50%, 0)");
  });
  for (const tile of overview.tiles) {
    const gone = camera.reach(tile.x + tile.w / 2, tile.y + tile.h / 2);
    const raised = overview.lifts.get(tile.id) || 0;
    tile.lift = raised * hoverLift;
    tile.fade = Math.max(0, 1 - gone);
    // One frame per tile per draw, shared by the transform below, the hit test,
    // the light over it and the shadow under it.
    tile.frame = gone < 1 ? camera.plane(tile, tile.lift) : null;
    tile.quad = tile.frame ? tile.frame.corners() : null;
    const pane = panes.get(tile.id);
    if (!pane) continue;
    setStyle(pane.card, "opacity", gone ? String(tile.fade.toFixed(3)) : "");
    setStyle(pane.card, "visibility", gone < 1 ? "" : "hidden");
    pane.card.classList.toggle("overview-lifted", raised > .5);
    if (gone < 1) setStyle(pane.card, "transform", camera.place(tile.x + tile.w / 2, tile.y + tile.h / 2, tile.w, tile.h, tile.lift));
  }
  // The ground is scenery for finding your way around. Lean in far enough to
  // read a terminal and it steps back out of the way with the curve.
  setStyle(overviewSurface, "opacity", (1 - dome.lean * .6).toFixed(3));
  drawOverviewSurface(camera);
  drawOverviewLight(camera);
  const zoom = document.getElementById("overview-zoom"), label = `${Math.round(overview.scale * 100)}%`;
  if (zoom.textContent !== label) zoom.textContent = label;
  for (const [id, pane] of panes) pane.card.classList.toggle("overview-selected", id === overview.selected);
  const margin = 50;
  // The dome shows more world than a flat camera would, so ask it how far the
  // screen edges actually reach rather than dividing by the scale.
  const vw = 2 * Math.abs(domeUnwrap(size.w / 2, 0).u) / overview.scale;
  const vh = 2 * Math.abs(domeUnwrap(0, size.h / 2).v) / overview.scale;
  const vx = (size.w / 2 - overview.x) / overview.scale - vw / 2;
  const vy = (size.h / 2 - overview.y) / overview.scale - vh / 2;
  paint(overviewMap, `<svg viewBox="${-margin} ${-margin} ${overview.width + margin * 2} ${overview.height + margin * 2}" preserveAspectRatio="xMidYMid meet">` +
    overview.tiles.map((tile) => `<rect class="map-tile${tile.id === overview.selected ? " selected" : ""}${tile.id === overview.hover ? " hovered" : ""}" x="${tile.x}" y="${tile.y}" width="${tile.w}" height="${tile.h}" rx="8"/>`).join("") +
    `<rect class="map-viewport" x="${vx}" y="${vy}" width="${vw}" height="${vh}"/></svg>`);
}

// Both canvases cover the viewport at device resolution: the ground under the
// cards and the light over them.
function fitCanvas(canvas, size) {
  const ctx = canvas?.getContext?.("2d");
  if (!ctx) return null;
  const ratio = Math.min(2, window.devicePixelRatio || 1);
  const width = Math.max(1, Math.round(size.w * ratio)), height = Math.max(1, Math.round(size.h * ratio));
  if (canvas.width !== width) canvas.width = width;
  if (canvas.height !== height) canvas.height = height;
  ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
  ctx.clearRect(0, 0, size.w, size.h);
  return ctx;
}

// drawOverviewSurface paints the ground the sessions rest on: one bounded plate
// for the whole workspace, a session plate per group, a dot grid that bends
// with them, and the shadows the tiles drop onto all of it. Canvas rather than
// CSS because every dot needs its own projection.
function drawOverviewSurface(camera) {
  const ctx = fitCanvas(overviewSurface, camera.size);
  if (!ctx || !overview.groups.length) return;
  const size = camera.size;
  const trace = (box, radius) => {
    ctx.beginPath();
    const drawn = [];
    const points = plateOutline(box, radius);
    for (let i = 0; i < points.length; i++) {
      const [x, y] = camera.project(points[i][0], points[i][1]);
      drawn.push([x, y]);
      if (i) ctx.lineTo(x, y);
      else ctx.moveTo(x, y);
    }
    ctx.closePath();
    return drawn;
  };
  // A hairline of light along the upper edge and nowhere else, which is how
  // every other panel in the window is drawn. On a curve it is what tells you
  // which way the surface is tipped.
  const litEdge = (drawn) => {
    let top = Infinity, bottom = -Infinity;
    for (const [, y] of drawn) {
      if (y < top) top = y;
      if (y > bottom) bottom = y;
    }
    const fade = ctx.createLinearGradient(0, top, 0, top + Math.max(1, bottom - top) * .42);
    fade.addColorStop(0, ground.sheen);
    fade.addColorStop(1, "rgba(0, 0, 0, 0)");
    return fade;
  };
  const pad = 170;
  const field = { x: -pad, y: -pad, w: overview.width + pad * 2, h: overview.height + pad * 2 };
  ctx.lineWidth = 1;
  trace(field, 90);
  ctx.fillStyle = ground.plate;
  ctx.fill();
  ctx.save();
  ctx.clip();
  // A soft lift under the middle of the dome. The vignette darkens the rim in
  // screen space; this is the other half of the same gradient, and without it
  // the surface reads as flat paper with a shadow drawn on it.
  const lift = ctx.createRadialGradient(camera.cx, camera.cy * .9, 0, camera.cx, camera.cy * .9, Math.hypot(size.w, size.h) * .58);
  lift.addColorStop(0, ground.lift);
  lift.addColorStop(1, "rgba(0, 0, 0, 0)");
  ctx.fillStyle = lift;
  ctx.fillRect(0, 0, size.w, size.h);
  // Keep the dots roughly a constant distance apart on screen by doubling the
  // world step as the camera pulls back; otherwise they fuse into a haze.
  let step = 26;
  while (step * camera.scale < 15) step *= 2;
  while (step * camera.scale > 46) step /= 2;
  const reach = dome.radius * dome.limit;
  const minX = Math.max(field.x, (camera.cx - reach - camera.x) / camera.scale);
  const maxX = Math.min(field.x + field.w, (camera.cx + reach - camera.x) / camera.scale);
  const minY = Math.max(field.y, (camera.cy - reach - camera.y) / camera.scale);
  const maxY = Math.min(field.y + field.h, (camera.cy + reach - camera.y) / camera.scale);
  ctx.fillStyle = ground.dot;
  for (let wy = Math.ceil(minY / step) * step; wy <= maxY; wy += step) {
    for (let wx = Math.ceil(minX / step) * step; wx <= maxX; wx += step) {
      const [x, y] = camera.project(wx, wy);
      if (x < -2 || y < -2 || x > size.w + 2 || y > size.h + 2) continue;
      ctx.fillRect(x - .7, y - .7, 1.4, 1.4);
    }
  }
  ctx.restore();
  ctx.strokeStyle = ground.edge;
  const rim = trace(field, 90);
  ctx.stroke();
  ctx.strokeStyle = litEdge(rim);
  ctx.stroke();
  // The session a tile belongs to answers itself when you reach for the tile:
  // its plate comes up a step in value under the whole group.
  const near = overview.tiles.find((tile) => tile.id === overview.hover)?.group;
  if (overview.groups.length > 1) overview.groups.forEach((group, index) => {
    const plate = trace({ x: group.x - 34, y: group.y - 26, w: group.w + 68, h: group.h + 52 }, 28);
    ctx.fillStyle = index === near ? ground.padHi : ground.pad;
    ctx.fill();
    ctx.strokeStyle = group.active || index === near ? ground.plateEdge : ground.edge;
    ctx.stroke();
    ctx.strokeStyle = litEdge(plate);
    ctx.stroke();
  });
  trace(field, 90);
  ctx.save();
  ctx.clip();
  drawOverviewShadows(ctx, camera);
  ctx.restore();
  // Anything further out than the dome's arc gets clamped onto the rim, where a
  // long straight edge collapses into a hard circle. Dissolve the last stretch
  // so the surface curves away into black instead of ending on a drawn line.
  const horizon = dome.radius * Math.sin(dome.limit) * dome.depth / (dome.depth - dome.radius * (Math.cos(dome.limit) - 1));
  const edge = ctx.createRadialGradient(camera.cx, camera.cy, horizon * .9, camera.cx, camera.cy, horizon);
  edge.addColorStop(0, "#00000000");
  edge.addColorStop(1, "#000000ff");
  ctx.globalCompositeOperation = "destination-out";
  ctx.fillStyle = edge;
  ctx.fillRect(0, 0, size.w, size.h);
  ctx.globalCompositeOperation = "source-over";
}

// Every tile drops its shadow from the one lamp, which is what makes them read
// as objects standing on the ground rather than pictures printed on it. The
// offset is where a panel of that thickness would actually throw it, so a tile
// picked up by the pointer walks its shadow out from under itself. Tiles at the
// same height share a pass: the blur is the expensive part and there is no
// reason to pay for it once per tile.
function drawOverviewShadows(ctx, camera) {
  const standing = overview.tiles.filter((tile) => tile.frame && tile.fade > .01);
  if (!standing.length) return;
  const cast = (tiles, spread) => {
    if (!tiles.length) return;
    ctx.save();
    // A canvas filter isolates the entire viewport for every cast. A native
    // shadow blurs only the silhouettes, keeping panning within a frame.
    ctx.shadowColor = ground.shadow;
    ctx.shadowBlur = Math.max(4, Math.min(30, spread)) * Math.min(2, window.devicePixelRatio || 1);
    ctx.fillStyle = ground.shadow;
    ctx.beginPath();
    for (const tile of tiles) {
      const frame = tile.frame;
      // How far a panel standing this far off the surface throws its shadow:
      // the lamp's direction across the face, over how squarely the face meets
      // it. The lift arrives in screen pixels, so it comes back to the tile's
      // own units before it can be added to the thickness.
      const away = (17 + tile.lift / camera.scale) / Math.max(.35, frame.facing);
      const points = frame.outline(10, 2, -frame.slope[0] * away, -frame.slope[1] * away);
      for (let i = 0; i < points.length; i++) {
        if (i) ctx.lineTo(points[i][0], points[i][1]);
        else ctx.moveTo(points[i][0], points[i][1]);
      }
      ctx.closePath();
    }
    ctx.globalAlpha = Math.min(...tiles.map((tile) => tile.fade));
    ctx.fill();
    ctx.restore();
  };
  cast(standing.filter((tile) => !tile.lift), 5 + 9 * Math.min(1.4, camera.scale));
  for (const tile of standing) if (tile.lift) cast([tile], 5 + 9 * Math.min(1.4, camera.scale) + tile.lift * .55);
}

// drawOverviewLight lays the lamp over the tiles. A face turned away from it
// loses value across its whole width, and the edge tipped towards it catches a
// hairline of light -- the same two things that happen to every other panel in
// this window, except that here the angle is different for every tile and
// changes as you move. Because the loss runs with the tilt rather than sitting
// flat on top of it, a face reads as a plane leaning away instead of a
// rectangle somebody dimmed. It is painted above the cards because it is light
// falling on them, not a property of the card.
function drawOverviewLight(camera) {
  const ctx = fitCanvas(overviewLight, camera.size);
  if (!ctx) return;
  ctx.lineWidth = 1.2;
  for (const tile of overview.tiles) {
    const frame = tile.frame;
    if (!frame) continue;
    const raised = overview.lifts.get(tile.id) || 0;
    // A tile the pointer has picked up comes up into the light.
    const depth = frame.shade * tile.fade * (1 - raised * .8);
    const points = frame.outline(10);
    ctx.beginPath();
    for (let i = 0; i < points.length; i++) {
      if (i) ctx.lineTo(points[i][0], points[i][1]);
      else ctx.moveTo(points[i][0], points[i][1]);
    }
    ctx.closePath();
    // Uphill towards the lamp across this face, and the two points where that
    // direction leaves the tile. Both the wash and the lit edge are measured
    // between them.
    const across = Math.hypot(frame.slope[0], frame.slope[1]);
    const ux = across > .01 ? frame.slope[0] / across : 0, uy = across > .01 ? frame.slope[1] / across : -1;
    const half = Math.abs(ux) * tile.w / 2 + Math.abs(uy) * tile.h / 2;
    const [litX, litY] = frame.at(ux * half, uy * half);
    const [darkX, darkY] = frame.at(-ux * half, -uy * half);
    if (depth > .006) {
      // The lamp is a place in the room, not a direction at infinity, so the far
      // end of a tile this size is measurably deeper in shadow than the near
      // end. That difference is what a wide panel under a light looks like, and
      // it is what keeps a big tile from reading as flat paint.
      const wash = ctx.createLinearGradient(litX, litY, darkX, darkY);
      wash.addColorStop(0, `rgba(0, 0, 0, ${(depth * .45).toFixed(3)})`);
      wash.addColorStop(1, `rgba(0, 0, 0, ${Math.min(.44, depth * 1.4).toFixed(3)})`);
      ctx.fillStyle = wash;
      ctx.fill();
    }
    const edge = (.09 + raised * .07) * tile.fade;
    const rim = ctx.createLinearGradient(litX, litY, darkX, darkY);
    rim.addColorStop(0, `rgba(255, 255, 255, ${edge.toFixed(3)})`);
    rim.addColorStop(.5, "rgba(255, 255, 255, 0)");
    ctx.strokeStyle = rim;
    ctx.stroke();
  }
}

function overviewHit(e) {
  const size = overviewSize();
  const x = e.clientX - size.left, y = e.clientY - size.top;
  // Tiles are quads on a curved surface, so test the projected corners instead
  // of inverting the projection. Later tiles paint over earlier ones.
  for (let i = overview.tiles.length - 1; i >= 0; i--) {
    const tile = overview.tiles[i];
    if (tile.quad && insideQuad(tile.quad, x, y)) return tile;
  }
  return null;
}

// A pointer that is only moving around does two things: it picks up the tile
// under it, and it leans the eye. Neither touches the camera, so panning stays
// exactly as direct as it was.
function overviewHover(e) {
  if (!overview.active || overview.pointer) return;
  const size = overviewSize();
  const hit = overviewHit(e)?.id ?? null;
  const lean = prefersReducedMotion() ? 0 : .3;
  const aimX = Math.max(-170, Math.min(170, (e.clientX - size.left - size.w / 2) * lean));
  const aimY = Math.max(-170, Math.min(170, (e.clientY - size.top - size.h / 2) * lean));
  overviewViewport.classList.toggle("over-tile", hit != null);
  if (hit === overview.hover && Math.abs(aimX - overview.eyeAimX) < .5 && Math.abs(aimY - overview.eyeAimY) < .5) return;
  overview.hover = hit;
  overview.eyeAimX = aimX;
  overview.eyeAimY = aimY;
  overviewAnimate();
}

function overviewLeave() {
  if (!overview.active) return;
  overviewViewport.classList.remove("over-tile");
  overview.hover = null;
  overview.eyeAimX = 0;
  overview.eyeAimY = 0;
  overviewAnimate();
}

function overviewKey(e) {
  const shortcut = (e.ctrlKey || e.metaKey) && e.shiftKey && e.key.toLowerCase() === "o";
  if (!overview.active && !shortcut) return false;
  e.preventDefault();
  e.stopPropagation();
  if (shortcut) { if (!e.repeat) toggleOverview(); return true; }
  if (e.key === "Escape") closeOverview();
  else if (e.key === "0") fitOverview(true);
  else if (e.key === "+" || e.key === "=") zoomOverview(1.2, undefined, undefined, true);
  else if (e.key === "-") zoomOverview(1 / 1.2, undefined, undefined, true);
  else if (e.key === "Enter" || e.key === " ") {
    if (e.target?.closest?.(".overview-toolbar button,#overview-toggle,[data-window]")) { if (!e.repeat) e.target.closest("button").click(); }
    else selectOverview();
  } else if (e.key === "Tab") {
    const controls = [overviewToggle, ...overviewViewport.querySelectorAll("button")];
    const index = controls.indexOf(document.activeElement);
    controls[(index + (e.shiftKey ? -1 : 1) + controls.length) % controls.length]?.focus();
  } else if (e.key.startsWith("Arrow")) {
    const from = overview.tiles.find((tile) => tile.id === overview.selected);
    if (from) {
      const horizontal = e.key === "ArrowLeft" || e.key === "ArrowRight";
      const direction = e.key === "ArrowLeft" || e.key === "ArrowUp" ? -1 : 1;
      const candidates = overview.tiles.filter((tile) => tile.id !== from.id).map((tile) => {
        const dx = tile.x + tile.w / 2 - from.x - from.w / 2;
        const dy = tile.y + tile.h / 2 - from.y - from.h / 2;
        return { tile, forward: (horizontal ? dx : dy) * direction, cross: Math.abs(horizontal ? dy : dx) };
      }).filter((item) => item.forward > 0).sort((a, b) => a.forward + a.cross * 2 - b.forward - b.cross * 2);
      if (candidates.length) {
        const tile = candidates[0].tile;
        overview.selected = tile.id;
        const size = overviewSize();
        // Arrowing onto a tile that is off screen has to take the camera with
        // it, and travelling there is what says which way you just went.
        glideOverview({
          scale: overview.scale,
          x: size.w / 2 - (tile.x + tile.w / 2) * overview.scale,
          y: size.h / 2 - (tile.y + tile.h / 2) * overview.scale,
        }, 300);
      }
    }
  }
  return true;
}

overviewViewport.addEventListener("wheel", (e) => {
  if (!overview.active) return;
  e.preventDefault();
  e.stopPropagation();
  const size = overviewSize();
  const delta = e.deltaY * (e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? size.h : 1);
  zoomOverview(Math.exp(-Math.max(-300, Math.min(300, delta)) * .002), e.clientX - size.left, e.clientY - size.top);
}, { passive: false, capture: true });

overviewViewport.addEventListener("pointerdown", (e) => {
  if (!overview.active || e.button !== 0 || e.target.closest(".overview-toolbar")) return;
  e.preventDefault();
  e.stopPropagation();
  overviewViewport.focus({ preventScroll: true });
  overviewViewport.setPointerCapture(e.pointerId);
  // Resolve the tile against the currently displayed camera before panning.
  const hit = overviewHit(e)?.id;
  overview.glide = null;
  overview.drift = null;
  overview.pointer = {
    id: e.pointerId, x: e.clientX, y: e.clientY, cameraX: overview.x, cameraY: overview.y,
    tile: hit, moved: false, moves: 0, at: Date.now(), lastX: e.clientX, lastY: e.clientY, vx: 0, vy: 0,
  };
}, true);

overviewViewport.addEventListener("pointermove", (e) => {
  const pointer = overview.pointer;
  if (!pointer || pointer.id !== e.pointerId) return overviewHover(e);
  const dx = e.clientX - pointer.x, dy = e.clientY - pointer.y;
  if (!pointer.moved && Math.hypot(dx, dy) < 6) return;
  pointer.moved = true;
  overviewViewport.classList.add("panning");
  // Remember how fast the hand was going, smoothed over the last few moves, so
  // letting go can hand that speed to the dome.
  const now = Date.now();
  const span = Math.max(1, now - pointer.at);
  pointer.vx = pointer.vx * .55 + (e.clientX - pointer.lastX) / span * .45;
  pointer.vy = pointer.vy * .55 + (e.clientY - pointer.lastY) / span * .45;
  pointer.at = now;
  pointer.lastX = e.clientX;
  pointer.lastY = e.clientY;
  pointer.moves++;
  overview.x = pointer.cameraX + dx;
  overview.y = pointer.cameraY + dy;
  drawOverviewCamera();
});

overviewViewport.addEventListener("pointerleave", overviewLeave);

for (const type of ["pointerup", "pointercancel", "lostpointercapture"]) {
  overviewViewport.addEventListener(type, (e) => {
    const pointer = overview.pointer;
    if (!pointer || pointer.id !== e.pointerId) return;
    overview.pointer = null;
    overviewViewport.classList.remove("panning");
    if (overviewViewport.hasPointerCapture(e.pointerId)) overviewViewport.releasePointerCapture(e.pointerId);
    if (type === "pointerup" && !pointer.moved && pointer.tile != null) return selectOverview(pointer.tile);
    // One sample is a position, not a speed. Two or more and the release can
    // let go of the dome rather than nailing it down where the hand stopped.
    const speed = Math.hypot(pointer.vx, pointer.vy);
    if (pointer.moves > 1 && speed > .05) {
      const cap = Math.min(1, 3.5 / speed);
      overview.drift = { vx: pointer.vx * cap, vy: pointer.vy * cap };
      overviewAnimate();
    }
    if (type === "pointerup") overviewHover(e);
  });
}

for (const type of ["mousedown", "click", "dblclick", "contextmenu"]) {
  overviewViewport.addEventListener(type, (e) => {
    if (!overview.active || e.target.closest(".overview-toolbar")) return;
    e.preventDefault();
    e.stopPropagation();
  }, true);
}

document.getElementById("overview-fit").addEventListener("click", () => fitOverview(true));
document.getElementById("overview-in").addEventListener("click", () => zoomOverview(1.2, undefined, undefined, true));
document.getElementById("overview-out").addEventListener("click", () => zoomOverview(1 / 1.2, undefined, undefined, true));
document.getElementById("overview-close").addEventListener("click", () => closeOverview());
window.addEventListener("resize", () => { if (overview.active) drawOverviewCamera(); });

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

  const visibleIDs = new Set((s.panes || []).map((p) => p.id));
  for (const terminal of s.terminals || []) {
    const pane = ensurePane({
      id: terminal.id,
      generation: terminal.generation,
      kind: "term",
      iw: terminal.cols,
      ih: terminal.rows,
    }, s);
    if (!visibleIDs.has(terminal.id)) {
      resizeTerm(pane, terminal.cols, terminal.rows);
    }
  }

  if (overview.active) {
    const alive = new Set(s.alive || []);
    for (const id of panes.keys()) if (!alive.has(id)) disposePane(id);
    drawOverview(s);
    return;
  }

  for (const p of s.panes || []) {
    seen.add(p.id);
    const pane = ensurePane(p, s);

    const box = tileBox(p);
    const { card } = pane;
    const revealed = card.hidden || pane.leaving;
    const interrupted = pane.leaving ? getComputedStyle(card) : null;
    const from = interrupted ? { opacity: interrupted.opacity } : null;
    pane.leaving = false;
    card.inert = false;
    setHidden(card, false);
    if (card.classList.contains("overview-selected")) card.classList.remove("overview-selected");
    if (card.getAttribute("aria-label") !== null) card.removeAttribute("aria-label");
    setStyle(card, "left", px(box.left));
    setStyle(card, "top", px(box.top));
    setStyle(card, "width", px(box.width));
    setStyle(card, "height", px(box.height));
    setStyle(card, "--card-accent", settings.accent(p.accent));
    card.classList.toggle("focused", p.focused);
    card.classList.toggle("exited", p.exited);
    card.classList.toggle("marked", p.marked);

    if (!document.body.classList.contains("resizing")) drawTitle(pane, p);
    syncTerm(pane, p, revealed);
    if (revealed && !document.body.classList.contains("resizing")) {
      const fresh = !pane.presented;
      // Terminal text stays on its pixel grid throughout a switch. The rail's
      // spring supplies the spatial cue while the live terminal fades in place.
      animateSurface(card, [
        from || { opacity: 0 },
        { opacity: 1 },
      ], fresh ? 280 : 210);
    }
    pane.presented = true;
  }

  // A pane missing from this session's list may still be running in another
  // one. Those are hidden and kept — their terminal holds the only copy of
  // their scrollback, and switching away from a session is not a reason to
  // lose it.
  const alive = new Set(s.alive || []);
  for (const id of [...panes.keys()]) {
    if (seen.has(id)) continue;
    const pane = panes.get(id);
    if (document.activeElement === pane.term?.textarea) pane.term.blur();
    if (pane.card.hidden) {
      if (!alive.has(id)) disposePane(id);
      continue;
    }
    if (pane.leaving) continue;
    pane.leaving = true;
    pane.card.inert = true;
    const current = getComputedStyle(pane.card);
    animateSurface(pane.card, [
      { opacity: current.opacity },
      { opacity: 0 },
    ], 130, () => {
      pane.leaving = false;
      if (state?.alive?.includes(id)) setHidden(pane.card, true);
      else disposePane(id);
    }, "cubic-bezier(.4,0,1,1)");
  }
}

function ensurePane(p, s) {
  let pane = panes.get(p.id);
  if (!pane || pane.kind !== p.kind || pane.generation !== p.generation) {
    if (pane) {
      const pending = early.get(p.id);
      disposePane(p.id);
      if (pending?.generation === p.generation) early.set(p.id, pending);
    }
    pane = createPane(p, s);
  }
  syncPaneBackground(pane, s);
  return pane;
}

function syncPaneBackground(pane, s) {
  const enabled = backgroundPicker.decorate(pane);
  pane.backgroundEnabled = enabled;
  const t = currentTheme || settings.theme(s.theme), base = backgroundPicker.baseColor(pane.id);
  const caption = [t.text, t.dim, base].join(",");
  if (pane.captionSignature !== caption) {
    pane.captionSignature = caption;
    const text = captionInk(t.text, base);
    setStyle(pane.card, "--terminal-caption-text", text);
    setStyle(pane.card, "--terminal-caption-dim", captionInk(t.dim, base));
    pane.card.classList.toggle("terminal-base-contrast", text !== t.text);
  }
  const theme = xtermTheme(t, enabled, base);
  const signature = JSON.stringify(theme);
  if (pane.themeSignature === signature) return;
  pane.themeSignature = signature;
  pane.term.options.theme = theme;
}

function disposePane(id) {
  if (findPaneID === id) closeTerminalFind(false);
  const pane = panes.get(id);
  if (!pane) return;
  pane.disposed = true;
  surfaceMotions.get(pane.card)?.animation.cancel();
  surfaceMotions.delete(pane.card);
  backgroundPicker.release(id);
  clearTimeout(pane.outputWatchdog);
  clearTimeout(pane.ackTimer);
  pane.term?.dispose();
  pane.card.remove();
  panes.delete(id);
  early.delete(id);
  terminalScrolls.delete(id);
}

function syncTerm(pane, p, revealed) {
  const { termEl, term } = pane;
  if (state?.contentPadding === 0) setStyle(pane.title, "height", px((p.iy - p.y) * cell.h));
  else setStyle(pane.title, "height", "var(--title-h)");
  setStyle(termEl, "transform", "none");
  // Content insets
  setStyle(termEl, "left", px((p.ix - p.x) * cell.w));
  setStyle(termEl, "top", px((p.iy - p.y) * cell.h));
  setStyle(termEl, "width", px(p.iw * cell.w));
  setStyle(termEl, "height", px(p.ih * cell.h));

  openTerm(pane);
  resizeTerm(pane, p.iw, p.ih);
  syncScroll(pane, p, revealed);

  // xterm only draws its cursor when it believes it has focus, and feather
  // decides who is focused, not the DOM.
  if (p.focused && !typingInChrome() && !workspaceModals.size) {
    if (document.activeElement !== term.textarea) term.focus();
  } else if (document.activeElement === term.textarea) term.blur();
}

function resizeTerm(pane, cols, rows) {
  if (cols <= 0 || rows <= 0 || (pane.cols === cols && pane.rows === rows)) return;
  pane.cols = cols;
  pane.rows = rows;
  pane.pendingResizes++;
  const scroll = pane.lastScroll;
  if (document.body.classList.contains("resizing") || !pane.pendingWrites) {
    pane.scrollAfterRender = true;
    pane.term.resize(cols, rows);
    pane.pendingResizes--;
    restoreScroll(pane, scroll);
    return;
  }
  afterWrites(pane, () => {
    pane.scrollAfterRender = true;
    pane.term.resize(cols, rows);
    pane.pendingResizes--;
    restoreScroll(pane, scroll);
  });
}

function observeViewport(pane) {
  pane.term.onRender(() => {
    if (!pane.scrollAfterRender || pane.card.hidden || pane.scrollFrame) return;
    if (document.body.classList.contains("resizing")) return;
    const { cols, rows } = pane.term;
    pane.scrollFrame = requestAnimationFrame(() => {
      pane.scrollFrame = 0;
      if (pane.disposed || pane.card.hidden || pane.pendingResizes || pane.term.cols !== cols || pane.term.rows !== rows) return;
      pane.scrollAfterRender = false;
      restoreScroll(pane, pane.lastScroll);
    });
  });
}

function createPane(p, s) {
  const card = document.createElement("div");
  card.className = "card kind-" + p.kind;
  card.id = `terminal-${p.id}`;
  card.hidden = true;
  card.dataset.id = String(p.id);

  const title = document.createElement("div");
  title.className = "title";
  title.tabIndex = 0;
  title.setAttribute("role", "button");
  card.appendChild(title);
  cards.appendChild(card);

  const pane = { id: p.id, generation: p.generation, kind: p.kind, card, title, lastScroll: 0 };
  panes.set(p.id, pane);

  buildTerm(pane,p,s);
  return pane;
}

function buildTerm(pane, p, s) {
  const backdrop = document.createElement("div");
  backdrop.className = "terminal-backdrop";
  backdrop.setAttribute("aria-hidden", "true");
  backdrop.innerHTML = '<div class="terminal-art"></div><div class="terminal-shade"></div>';
  pane.card.appendChild(backdrop);
  const termEl = document.createElement("div");
  termEl.className = "term";
  pane.card.appendChild(termEl);

  pane.backgroundEnabled = backgroundPicker.decorate(pane);
  const theme = xtermTheme(currentTheme || settings.theme(s.theme), pane.backgroundEnabled, backgroundPicker.baseColor(pane.id));
  pane.themeSignature = JSON.stringify(theme);

  const term = new (Terminal())({
    cols: p.iw > 0 ? p.iw : 80,
    rows: p.ih > 0 ? p.ih : 24,
    fontFamily: s.font?.family,
    fontSize: s.font?.size,
    lineHeight: terminalLineHeight,
    theme,
    minimumContrastRatio: 4.5,
    customGlyphs: true,
    scrollback: 5000,
    // Input is feather's business; this widget only ever displays.
    disableStdin: true,
    cursorBlink: !prefersReducedMotion(),
    allowProposedApi: true,
    allowTransparency: true,
  });
  // Every key is handled at the document level and routed through Go, so the
  // terminal must not act on any of them itself.
  term.attachCustomKeyEventHandler(() => false);

  pane.term = term;
  pane.termEl = termEl;
  pane.cols = term.cols;
  pane.rows = term.rows;
  pane.pendingWrites = 0;
  pane.pendingResizes = 0;
  observeViewport(pane);
  const pending = early.get(p.id);
  if (pending?.generation === p.generation) {
    if (pending.error) failOutput(pane, pending.error);
    for (const chunk of pending.chunks) writePane(pane, chunk.bytes, chunk.delivery);
  }
  early.delete(p.id);
}

function openTerm(pane) {
  if (pane.opened) return;
  // Background sessions still parse bytes and resize in order. Only their
  // first reveal needs xterm's DOM, canvas, observers and rendering services.
  // Keep that parser instance so opening cannot replay or lose scrollback.
  const term = pane.term;
  term.open(pane.termEl);
  installTerminalRenderer(term);
  pane.opened = true;
}

function xtermTheme(t, transparent = false, background = t.terminal.background) {
  const a = t.ansi || [];
  // Retain the base RGB underneath alpha so the renderer can calculate text
  // contrast against the actual backdrop while leaving the wallpaper visible.
  const backdrop = "#" + readInk(background).map(v => v.toString(16).padStart(2, "0")).join("");
  return {
    background: transparent ? backdrop + "00" : background,
    foreground: t.terminal.foreground,
    cursor: t.terminal.cursor,
    cursorAccent: background,
    selectionBackground: t.terminal.selectionBackground,
    black: a[0], red: a[1], green: a[2], yellow: a[3],
    blue: a[4], magenta: a[5], cyan: a[6], white: a[7],
    brightBlack: a[8], brightRed: a[9], brightGreen: a[10], brightYellow: a[11],
    brightBlue: a[12], brightMagenta: a[13], brightCyan: a[14], brightWhite: a[15],
  };
}

// syncScroll keeps the widget's viewport where feather thinks it is. Go counts
// lines back from the live edge; xterm counts absolute buffer lines.
function syncScroll(pane, p, force = false) {
  if (pane.lastScroll === p.scroll && !force) return;
  pane.lastScroll = p.scroll;
  const scroll = p.scroll;
  afterWrites(pane, () => {
    restoreScroll(pane, scroll);
    if (force) {
      pane.scrollAfterRender = true;
      pane.term.refresh(0, pane.term.rows - 1);
    }
  });
}

function restoreScroll(pane, scroll) {
  if (scroll === 0) {
    pane.term.scrollToBottom();
    return;
  }
  const buffer = pane.term.buffer.active;
  const line = Math.max(0, buffer.baseY - scroll);
  if (buffer.viewportY !== line) pane.term.scrollToLine(line);
}

// ---------------------------------------------------------------------------
// Tile headers
// ---------------------------------------------------------------------------

function drawTitle(pane, p) {
  const label = `${p.n} · ${p.name || p.label}. Click to select; Control-click to select multiple.`;
  const selected = String(p.marked || p.focused);
  if (pane.title.getAttribute("aria-label") !== label) pane.title.setAttribute("aria-label", label);
  if (pane.title.getAttribute("aria-pressed") !== selected) pane.title.setAttribute("aria-pressed", selected);
  pane.title.title = "Double-click header to zoom · Double-click name or F2 to rename · Right-click for actions";
  if (!renderChanged(pane.title, [p.id, p.n, p.marked, p.bell, p.exited, p.activity,
    p.scroll, p.exitCode, p.label, p.title, p.name, p.dir, menuPaneID === p.id])) return;
  const badges = [];
  if (p.marked) badges.push(`<i class="badge mark" title="marked for a shared prompt">◉</i>`);
  if (p.bell) badges.push(`<i class="badge bell" title="rang the bell">▲</i>`);
  else if (!p.exited) badges.push(`<i class="badge live${p.activity ? " activity" : ""}" title="${p.activity ? "producing output" : "running"}">●</i>`);
  if (p.scroll > 0) badges.push(`<button class="badge scroll" data-tile="${p.id}" data-do="live" title="Return to live output" aria-label="Return to live output">↑${p.scroll}</button>`);
  if (p.exited) {
    badges.push(
      `<button class="badge exit${p.exitCode === 0 ? " clean" : ""}" data-tile="${p.id}" data-do="restart" title="Restart this terminal" aria-label="Restart this terminal">exit ${p.exitCode}</button>`,
    );
  }

  // A tile is called by its own name; the agent is what it is, quieter beside
  // it. A row of identical "python.exe"s tells nobody which pane is which —
  // and neither does a row of identical "claude"s.
  const runningTitle = subtitle(p.label, p.title);
  const shellAgent = p.label === "shell" && /^(OpenCode|Codex|Claude)(?:\b|$)/i.test(runningTitle);
  const agent = shellAgent ? runningTitle : p.label || p.title;
  const name = p.name || agent;
  const sub = p.name ? agent : shellAgent ? "shell" : runningTitle;
  const hint = [p.name ? runningTitle : "", p.dir || ""].filter(Boolean).join(" · ");

  if (!pane.titleParts) {
    paint(pane.title,
    `<span class="grip" data-grip="${p.id}" title="Click to select · Ctrl-click to select multiple · Drag to move">` +
    `<b class="num" title="Terminal ${p.n}">${p.n}</b>` +
    `<span class="terminal-caption"><span class="name">${esc(name)}</span>` +
    `<span class="sub"></span></span>` +
    `</span>` +
    `<span class="badges">${badges.join("")}</span>` +
    `<span class="tools">` +
    `<button class="tool" data-tile="${p.id}" data-do="splitBeside" title="Split beside — a new tile takes half this one" ` +
    `aria-label="Split ${esc(name)} beside">${chromeIcon("columns")}</button>` +
    `<button class="tool" data-tile="${p.id}" data-do="splitBelow" title="Split below — a new tile takes half this one" ` +
    `aria-label="Split ${esc(name)} below">${chromeIcon("rows")}</button>` +
    `<button class="tool tile-menu-trigger" data-menu="${p.id}" title="Tile actions" ` +
    `aria-label="Actions for ${esc(name)}" aria-haspopup="menu" aria-expanded="false">${chromeIcon("more")}</button>` +
    `</span>`);
    pane.titleParts = {
      number: pane.title.querySelector(".num"), name: pane.title.querySelector(".name"),
      sub: pane.title.querySelector(".sub"), badges: pane.title.querySelector(".badges"),
      beside: pane.title.querySelector('[data-do="splitBeside"]'),
      below: pane.title.querySelector('[data-do="splitBelow"]'),
      trigger: pane.title.querySelector(".tile-menu-trigger"),
    };
  }
  // Activity and scroll badges change while the pointer or keyboard is on a
  // control. Keep those controls mounted so their press and focus survive.
  const parts = pane.titleParts;
  setText(parts.number, p.n);
  parts.number.title = `Terminal ${p.n}`;
  if (!parts.name.querySelector("input")) setText(parts.name, name);
  parts.name.title = "Double-click to rename tile · F2";
  setText(parts.sub, sub);
  setHidden(parts.sub, !sub);
  parts.sub.title = hint;
  paint(parts.badges, badges.join(""));
  parts.beside.setAttribute("aria-label", `Split ${name} beside`);
  parts.below.setAttribute("aria-label", `Split ${name} below`);
  parts.trigger.setAttribute("aria-label", `Actions for ${name}`);
  const trigger = parts.trigger;
  const isOpen = String(menuPaneID === p.id);
  if (trigger?.getAttribute("aria-expanded") !== isOpen) trigger?.setAttribute("aria-expanded", isOpen);
}

// Go sends "agent · what it is running". The agent's name is the heading; the
// rest is the subtitle, and there is nothing to say when they are the same.
function subtitle(label, title) {
  if (!title || !label || title === label) return "";
  title = title.replace(/\uFFFD/g, "");
  const joined = label + " · ";
  return (title.startsWith(joined) ? title.slice(joined.length) : title).trim();
}

function chromeIcon(name) {
  const paths = {
    more: '<circle cx="4" cy="8" r=".8"/><circle cx="8" cy="8" r=".8"/><circle cx="12" cy="8" r=".8"/>',
    mark: '<circle cx="8" cy="8" r="5"/><circle cx="8" cy="8" r="1.5"/>',
    columns: '<rect x="2.5" y="3" width="11" height="10" rx="1.5"/><path d="M8 3v10"/>',
    rows: '<rect x="2.5" y="3" width="11" height="10" rx="1.5"/><path d="M2.5 8h11"/>',
    zoom: '<path d="M6 3H3v3m7-3h3v3M3 10v3h3m4 0h3v-3"/>',
    restart: '<path d="M13 7a5 5 0 1 0-1.3 4.4M13 3v4H9"/>',
    close: '<path d="m4 4 8 8m0-8-8 8"/>',
    plus: '<path d="M8 3v10M3 8h10"/>',
    search: '<circle cx="7" cy="7" r="4"/><path d="m10 10 3 3"/>',
    collapse: '<path d="m5 4 4 4-4 4m5-8 4 4-4 4"/>',
    branch: '<circle cx="4" cy="3" r="1.5"/><circle cx="4" cy="13" r="1.5"/><circle cx="12" cy="3" r="1.5"/><path d="M4 4.5v7m0-4c6 0 8-1 8-3"/>',
    review: '<rect x="2" y="2.5" width="12" height="11" rx="1.5"/><path d="M5 6h2m-1-1v2m3 3h2"/>',
    activity: '<path d="M1.5 8h3l2-5 3 10 2-5h3"/>',
    prompt: '<path d="m3 4 4 4-4 4m6 0h4"/>',
    folder: '<path d="M2 5V3.5h4l1.5 2H14v7H2Z"/>',
    panel: '<rect x="2" y="2.5" width="12" height="11" rx="1.5"/><path d="M10 2.5v11"/>',
    chevron: '<path d="m5 6 3 3 3-3"/>',
    back: '<path d="m9.5 3-5 5 5 5"/>',
    forward: '<path d="m6.5 3 5 5-5 5"/>',
    arrow: '<path d="M3 8h10m-5-5 5 5-5 5"/>',
    globe: '<circle cx="8" cy="8" r="6"/><path d="M2 8h12M8 2c-3 3-3 9 0 12 3-3 3-9 0-12"/>',
    select: '<path d="M3 2.5 13 8l-4.5 1-2 4.5Z"/>',
    pencil: '<path d="m10 2 4 4-8 8H2v-4ZM8 4l4 4M2 10l4 4"/>',
    comment: '<path d="M3 2.5h10a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1H7l-4 3v-3H2v-8a1 1 0 0 1 1-1Z"/>',
    rectangle: '<rect x="2.5" y="3.5" width="11" height="9" rx="1" stroke-dasharray="3 2"/>',
    check: '<path d="m3 8 3 3 7-7"/>',
    app: '<rect x="2.5" y="2.5" width="11" height="11" rx="1.5"/><path d="M2.5 5.5h11M5 8.5h2M9 8.5h2"/>',
  };
  return `<svg class="ui-icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${paths[name] || paths.more}</svg>`;
}

function menuAction(p, action, icon, label, extra = "") {
  return `<button class="menu-action ${extra}" role="menuitem" data-tile="${p.id}" data-do="${action}">` +
    `${chromeIcon(icon)}<span>${label}</span></button>`;
}

function openTileMenu(id, anchor, point = null, terminal = false) {
  if (menuPaneID === id && !point) {
    closeTileMenu();
    return;
  }
  const p = state?.panes.find((pane) => pane.id === id);
  if (!p) return;
  closeTileMenu();
  menuPaneID = id;
  menuReturnFocus = anchor;
  tileMenu.setAttribute("aria-label", terminal ? "Terminal actions" : "Tile actions");
  const local = (action, icon, label, disabled = false) =>
    `<button class="menu-action" role="menuitem" data-terminal-action="${action}"${disabled ? " disabled" : ""}>${chromeIcon(icon)}<span>${label}</span></button>`;
  paint(tileMenu,
    (terminal ? local("copy", "rows", "Copy selection", !panes.get(id)?.term.hasSelection()) +
      local("paste", "prompt", "Paste") + local("selectAll", "select", "Select all") + local("find", "search", "Find in terminal") +
      `<div class="menu-separator" role="separator"></div>` : "") +
    menuAction(p, "rename", "pencil", "Rename tile") +
    menuAction(p, "mark", "mark", p.marked ? "Unmark tile" : "Mark for shared prompt") +
    menuAction(p, "splitBeside", "columns", "Split beside") +
    menuAction(p, "splitBelow", "rows", "Split below") +
    menuAction(p, "zoom", "zoom", state.status.zoom && p.focused ? "Restore tile" : "Zoom tile") +
    (p.exited ? menuAction(p, "restart", "restart", "Restart") : "") +
    `<div class="menu-separator" role="separator"></div>` +
    menuAction(p, "close", "close", "Close tile", "danger"));
  anchor.setAttribute("aria-expanded", "true");
  positionContextMenu(anchor, point);
}

function positionContextMenu(anchor, point = null) {
  setHidden(tileMenu, false);
  const box = anchor.getBoundingClientRect();
  const menu = tileMenu.getBoundingClientRect();
  setStyle(tileMenu, "left", px(Math.max(8, Math.min(point?.x ?? box.right - menu.width, window.innerWidth - menu.width - 8))));
  setStyle(tileMenu, "top", px(Math.max(8, Math.min(point?.y ?? box.bottom + 8, window.innerHeight - menu.height - 8))));
  tileMenu.querySelector(".menu-action:not(:disabled)")?.focus();
}

function closeTileMenu(restoreFocus = false) {
  if (tileMenu.hidden) return;
  const trigger = menuReturnFocus;
  trigger?.setAttribute("aria-expanded", "false");
  menuPaneID = null;
  menuSessionID = null;
  menuReturnFocus = null;
  setHidden(tileMenu, true);
  if (restoreFocus) trigger?.focus();
}

tileMenu.addEventListener("click", (event) => {
  const terminal = event.target.closest("[data-terminal-action]");
  if (terminal) {
    const id = menuPaneID, pane = panes.get(id), action = terminal.dataset.terminalAction;
    closeTileMenu();
    if (!pane) return;
    if (action === "find") openTerminalFind(id);
    else if (action === "selectAll") { pane.term.selectAll(); pane.term.focus(); }
    else if (action === "copy") { copySelection(pane); pane.term.focus(); }
    else if (action === "paste") pasteClipboard(pane);
    return;
  }
  const session = event.target.closest("[data-session-menu]");
  if (session) {
    const id = menuSessionID, action = session.dataset.sessionMenu;
    const row = [...railList.querySelectorAll("[data-session]")].find(row => row.dataset.sessionId === id);
    closeTileMenu();
    if (!row) return;
    if (action === "rename") beginSessionRename(row);
    else if (action === "earlier" || action === "later") {
      const rows = [...railList.querySelectorAll("[data-session]")];
      const target = rows[rows.indexOf(row) + (action === "later" ? 1 : -1)];
      if (target) send({ t: "session", do: "move", sessionId: id, text: target.dataset.sessionId, dir: action === "later" ? "after" : "before" });
    } else send({ t: "session", do: action, sessionId: id });
    return;
  }
  const action = event.target.closest("[data-tile]");
  if (!action) return;
  const id = Number(action.dataset.tile);
  closeTileMenu();
  if (action.dataset.do === "rename") beginTileRename(id);
  else send({ t: "tile", id, do: action.dataset.do });
});

function beginTileRename(id) {
  const pane = panes.get(id), p = state?.panes.find(p => p.id === id);
  const label = pane?.titleParts?.name;
  if (!p || !label || label.querySelector("input")) return;
  const sessionId = state.sessionID, generation = p.generation, before = p.name || p.label || "";
  const field = document.createElement("input");
  field.className = "tile-rename"; field.value = before; field.maxLength = 80;
  field.setAttribute("aria-label", "Tile name"); field.spellcheck = false;
  label.replaceChildren(field); field.focus(); field.select();
  let done = false;
  const finish = commit => {
    if (done) return;
    done = true;
    const text = field.value.trim();
    label.textContent = before;
    renderedInputs.delete(pane.title);
    if (commit && text && text !== before) send({ t: "tile", id, do: "rename", text, sessionId, generation });
    if (state?.sessionID === sessionId) pane.term.focus();
  };
  field.addEventListener("keydown", event => {
    event.stopPropagation();
    if (["Enter", "Escape"].includes(event.key)) { event.preventDefault(); finish(event.key === "Enter"); }
  });
  field.addEventListener("blur", () => finish(true));
}

function closeTerminalFind(restoreFocus = true) {
  const pane = panes.get(findPaneID);
  pane?.cancelFind?.();
  if (pane?.findBar) retireSurface(pane.findBar);
  if (pane) { pane.findBar = null; pane.findNext = null; pane.cancelFind = null; pane.term.clearSelection(); }
  findPaneID = null;
  if (restoreFocus) pane?.term.focus();
}

function openTerminalFind(id = focusedPane()?.id) {
  const pane = panes.get(id);
  if (!pane || overview.active) return;
  if (findPaneID === id) { pane.findBar.querySelector("input").select(); return; }
  closeTerminalFind(false);
  findPaneID = id;
  const bar = document.createElement("form");
  bar.className = "terminal-find"; bar.setAttribute("role", "search"); bar.setAttribute("aria-label", "Find in terminal");
  bar.innerHTML = `<input type="search" aria-label="Find in terminal" placeholder="Find in terminal" autocomplete="off" spellcheck="false"><output aria-live="polite"></output>` +
    `<button type="button" data-find="previous" title="Previous match · Shift+Enter" aria-label="Previous match">↑</button>` +
    `<button type="submit" title="Next match · Enter" aria-label="Next match">↓</button>` +
    `<button type="button" data-find="close" title="Close search · Escape" aria-label="Close search">${chromeIcon("close")}</button>`;
  pane.card.appendChild(bar); pane.findBar = bar;
  const input = bar.querySelector("input"), count = bar.querySelector("output");
  input.value = pane.term.getSelection().split(/[\r\n]/)[0] || "";
  let matches = [], selected = -1, timer = 0;
  pane.cancelFind = () => clearTimeout(timer);
  const scan = () => {
    matches = [];
    const query = input.value, buffer = pane.term.buffer.active;
    if (!query) return;
    const needle = new RegExp(query.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "giu");
    let text = "", cells = [];
    for (let y = 0; y < buffer.length; y++) {
      const line = buffer.getLine(y), wrapped = buffer.getLine(y + 1)?.isWrapped;
      if (!line) continue;
      // Keep cell coordinates as text is assembled: wide characters and soft
      // wraps must still select the same cells as the text the user searched.
      let fragment = "", positions = [];
      for (let x = 0; x < pane.term.cols; x++) {
        const cell = line.getCell(x);
        if (!cell || cell.getWidth() === 0) continue;
        const chars = cell.getChars() || " ";
        fragment += chars;
        for (let i = 0; i < chars.length; i++) positions.push({ x, y, width: cell.getWidth() });
      }
      if (!wrapped) { fragment = fragment.trimEnd(); positions.length = fragment.length; }
      text += fragment; cells.push(...positions);
      if (wrapped) continue;
      for (const match of text.matchAll(needle)) {
        const start = cells[match.index], end = cells[match.index + match[0].length - 1];
        if (start && end) matches.push({ ...start, length: (end.y - start.y) * pane.term.cols + end.x - start.x + end.width });
      }
      text = ""; cells = [];
    }
  };
  const show = (direction = 0) => {
    clearTimeout(timer); scan();
    if (!matches.length) {
      selected = -1; pane.term.clearSelection();
      count.textContent = input.value ? "No matches" : "";
    } else {
      selected = direction ? (selected + direction + matches.length) % matches.length :
        Math.max(0, matches.findIndex(match => match.y >= pane.term.buffer.active.viewportY));
      const match = matches[selected], scroll = Math.max(0, pane.term.buffer.active.baseY - match.y);
      pane.term.select(match.x, match.y, match.length);
      pane.term.scrollToLine(match.y);
      pane.lastScroll = scroll;
      send({ t: "scrollTo", id, sessionId: state.sessionID, generation: pane.generation, y: scroll, shift: true });
      count.textContent = `${selected + 1} / ${matches.length}`;
    }
    for (const button of bar.querySelectorAll('button:not([data-find="close"])')) button.disabled = !matches.length;
  };
  pane.findNext = direction => show(direction);
  input.addEventListener("input", () => { clearTimeout(timer); timer = setTimeout(() => show(), 80); });
  bar.addEventListener("submit", event => { event.preventDefault(); show(1); });
  bar.addEventListener("click", event => {
    const action = event.target.closest("[data-find]")?.dataset.find;
    if (action === "close") { clearTimeout(timer); closeTerminalFind(); }
    if (action === "previous") show(-1);
  });
  bar.addEventListener("keydown", event => {
    event.stopPropagation();
    if (event.key === "Escape") { event.preventDefault(); clearTimeout(timer); closeTerminalFind(); }
    if (event.key === "Enter") { event.preventDefault(); show(event.shiftKey ? -1 : 1); }
    if (event.key === "F3") { event.preventDefault(); show(event.shiftKey ? -1 : 1); }
  });
  show(); input.focus(); input.select();
}

cards.addEventListener("dblclick", event => {
  if (overview.active || event.target.closest("button,input")) return;
  const header = event.target.closest(".title");
  if (!header) return;
  event.preventDefault(); cancelDrag();
  const id = Number(header.closest(".card").dataset.id);
  if (event.target.closest(".name")) beginTileRename(id);
  else send({ t: "tile", id, do: "zoom" });
});

cards.addEventListener("contextmenu", event => {
  if (overview.active || event.target.closest("input")) return;
  const p = paneAt(event), header = event.target.closest(".title");
  if (!p) return;
  event.preventDefault();
  if (!header && p.wantMouse && !event.shiftKey) return;
  openTileMenu(p.id, panes.get(p.id).titleParts.trigger, { x: event.clientX, y: event.clientY }, !header);
});

document.addEventListener("pointerdown", (event) => {
  if (!tileMenu.hidden && !event.target.closest("#tile-menu, .tile-menu-trigger")) closeTileMenu();
});

// ---------------------------------------------------------------------------
// Dividers
// ---------------------------------------------------------------------------

// Every boundary between two tiles gets a handle sitting in the gap. Go worked
// out where they are; dragging one reports a cell position back, and Go decides
// what that does to the weights.
const dividerNodes = new Map();
function drawDividers(s) {
  const seen = new Set();
  for (const d of s.dividers || []) {
    const key = `${d.id}:${d.dir}`;
    seen.add(key);
    let node = dividerNodes.get(key);
    if (!node) {
      node = document.createElement("button");
      node.innerHTML = "<i></i>";
      node.tabIndex = 0;
      node.setAttribute("role", "separator");
      node.setAttribute("aria-valuemin", "0");
      node.setAttribute("aria-valuemax", "100");
      node.title = "Drag or use arrow keys to resize · Shift for larger steps · Double-click to balance";
      dividerNodes.set(key, node);
      dividerLayer.appendChild(node);
    }
    node.classList.add("divider");
    node.classList.toggle("is-left", d.dir === "left");
    node.classList.toggle("is-up", d.dir === "up");
    node.classList.toggle("is-right", d.dir === "right");
    node.classList.toggle("is-down", d.dir === "down");
    node.dataset.id = d.id;
    node.dataset.dir = d.dir;
    const horizontal = d.dir === "down", area = s.tileArea;
    const primary = s.panes.find(p => p.id === d.id);
    node.setAttribute("aria-orientation", horizontal ? "horizontal" : "vertical");
    node.setAttribute("aria-label", `Resize ${primary?.name || primary?.label || "terminal"}`);
    node.setAttribute("aria-controls", `terminal-${d.id}`);
    node.setAttribute("aria-valuenow", String(Math.round(100 * (horizontal ? d.y - area.y : d.x - area.x) / Math.max(1, horizontal ? area.h : area.w))));
    setStyle(node, "left", px(d.x * cell.w));
    setStyle(node, "top", px(d.y * cell.h));
    setStyle(node, "width", px(d.w * cell.w));
    setStyle(node, "height", px(d.h * cell.h));
  }
  for (const [id, node] of dividerNodes) {
    if (seen.has(id)) continue;
    retireSurface(node);
    dividerNodes.delete(id);
  }
}

let lastDragCell = null;
let dragFrame = 0;
let pendingDragX = 0;
let pendingDragY = 0;

dividerLayer.addEventListener("pointerdown", (e) => {
  const handle = e.target.closest(".divider");
  if (!handle || e.button !== 0) return;
  e.preventDefault();
  handle.setPointerCapture(e.pointerId);
  handle.classList.add("dragging");
  dividerLayer.classList.add("resizing");
  document.body.classList.add("resizing");
  lastDragCell = toCell(e);
  cancelAnimationFrame(dragFrame);
  dragFrame = 0;
  send({ t: "dragStart", id: Number(handle.dataset.id), dir: handle.dataset.dir });
});

dividerLayer.addEventListener("pointermove", (e) => {
  const handle = e.target.closest(".divider");
  if (!handle?.classList.contains("dragging")) return;
  e.preventDefault();
  const at = toCell(e);
  pendingDragX = at.x;
  pendingDragY = at.y;
  if (lastDragCell && lastDragCell.x === at.x && lastDragCell.y === at.y) return;
  if (dragFrame) return;
  dragFrame = requestAnimationFrame(() => {
    dragFrame = 0;
    if (lastDragCell && lastDragCell.x === pendingDragX && lastDragCell.y === pendingDragY) return;
    lastDragCell = { x: pendingDragX, y: pendingDragY };
    send({ t: "dragTo", x: pendingDragX, y: pendingDragY });
  });
});

for (const kind of ["pointerup", "pointercancel", "lostpointercapture"]) {
  dividerLayer.addEventListener(kind, (e) => {
    const handle = e.target.closest(".divider");
    if (!handle?.classList.contains("dragging")) return;
    handle.classList.remove("dragging");
    dividerLayer.classList.remove("resizing");
    document.body.classList.remove("resizing");
    if (dragFrame) {
      cancelAnimationFrame(dragFrame);
      dragFrame = 0;
      if (!lastDragCell || lastDragCell.x !== pendingDragX || lastDragCell.y !== pendingDragY) {
        lastDragCell = { x: pendingDragX, y: pendingDragY };
        send({ t: "dragTo", x: pendingDragX, y: pendingDragY });
      }
    }
    lastDragCell = null;
    send({ t: "dragEnd" });
    if (state) apply(state);
  });
}

dividerLayer.addEventListener("dblclick", (e) => {
  if (!e.target.closest(".divider")) return;
  e.preventDefault();
  send({ t: "cmd", do: "even" });
});

dividerLayer.addEventListener("keydown", event => {
  const handle = event.target.closest(".divider");
  if (!handle || !["normal", "scroll"].includes(state?.status?.mode)) return;
  const horizontal = handle.dataset.dir === "down";
  const keys = horizontal ? ["ArrowUp", "ArrowDown"] : ["ArrowLeft", "ArrowRight"];
  if (!keys.includes(event.key)) return;
  event.preventDefault(); event.stopPropagation();
  const d = state.dividers.find(d => d.id === Number(handle.dataset.id) && d.dir === handle.dataset.dir);
  const p = state.panes.find(p => p.id === d?.id);
  if (!p) return;
  const step = (event.shiftKey ? 5 : 1) * (event.key === keys[0] ? -1 : 1);
  send({ t: "tile", do: "resize", id: p.id, sessionId: state.sessionID, generation: p.generation,
    dir: d.dir, x: d.x - 1 + (horizontal ? 0 : step), y: d.y - 1 + (horizontal ? step : 0) });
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

function tileUnder(clientX, clientY) {
  const card = document.elementFromPoint(clientX, clientY)?.closest("#stage .card");
  if (!card || card.inert) return null;
  const pane = state?.panes.find(p => p.id === Number(card.dataset.id));
  if (!pane) return null;
  return { pane, box: card.getBoundingClientRect(), x: clientX, y: clientY };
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
  setHidden(dropLayer, true);
}

function paintDropZone() {
  if (!drag?.target || !drag.zone) {
    setHidden(dropLayer, true);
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
  if (!dropLayer.firstElementChild) {
    dropLayer.innerHTML = '<div class="drop-outline"></div><div class="drop-half"><span class="drop-label"></span></div>';
  }
  const outline = dropLayer.firstElementChild, area = dropLayer.lastElementChild;
  for (const key of ["left", "top", "width", "height"]) {
    setStyle(outline, key, px(box[key]));
    setStyle(area, key, px(half[key]));
  }
  setText(area.firstElementChild, `${what} ${where} ${p.label || p.title}`);
  setHidden(dropLayer, false);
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
function retireSurface(node) {
  node.inert = true;
  animateSurface(node, [{ opacity: getComputedStyle(node).opacity }, { opacity: 0 }], 120, () => node.remove());
}

function hideGhost() {
  if (ghost) retireSurface(ghost);
  ghost = null;
}

// A tile is picked up by its header. The buttons in the header are not part of
// the grip, or every click on one would start a drag first.
cards.addEventListener("pointerdown", (e) => {
  if (overview.active) return;
  const header = e.target.closest?.(".title");
  if (!header || e.target.closest?.("button,input") || e.button !== 0) return;
  e.preventDefault();
  const id = Number(header.closest(".card").dataset.id);
  send({ t: "select", id, ctrl: !!e.ctrlKey, meta: !!e.metaKey });
  if (e.ctrlKey || e.metaKey) { header.focus(); return; }
  panes.get(id)?.term.focus();
  const pane = (state?.panes || []).find((p) => p.id === id);
  beginDrag("tile", e, id, pane ? `${pane.n} ${pane.name || pane.title}` : "tile");
});

cards.addEventListener("click", e => {
  const badge = e.target.closest(".badge[data-tile]");
  if (badge) { flushTerminalScroll(); send({ t: "tile", id: Number(badge.dataset.tile), do: badge.dataset.do }); return; }
  // Accessibility activation has no pointerdown. Physical clicks are already
  // selected above, before any drag, so never toggle their selection twice.
  if (overview.active || e.detail !== 0 || e.target.closest?.("button")) return;
  const header = e.target.closest?.(".title");
  if (!header) return;
  e.preventDefault();
  send({ t: "select", id: Number(header.closest(".card").dataset.id), ctrl: !!e.ctrlKey, meta: !!e.metaKey });
});

cards.addEventListener("mousedown", (e) => {
  if (overview.active) return;
  const button = e.target.closest?.(".tool");
  if (!button) return;
  e.preventDefault();
  e.stopPropagation();
  if (button.dataset.menu !== undefined) openTileMenu(Number(button.dataset.menu), button);
  else send({ t: "tile", id: Number(button.dataset.tile), do: button.dataset.do });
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

rail.innerHTML = `<div id="rail-resize" role="separator" tabindex="0" aria-label="Resize sessions" aria-orientation="vertical" aria-valuemin="52" aria-valuemax="320" title="Drag to resize sessions · double-click to collapse"></div>` +
  `<header id="rail-head"><button id="rail-collapse" class="side-icon" aria-controls="rail-list" aria-expanded="true" aria-label="Collapse sessions" title="Collapse sessions">${chromeIcon("panel")}</button><span>Sessions</span>` +
  `<button class="side-icon" data-session-do="new" aria-label="New session" title="New session">${chromeIcon("plus")}</button></header>` +
  `<div id="rail-list"></div><footer id="rail-foot"></footer>` +
  `<div id="rail-floor" aria-label="This session in numbers"></div>`;
const railList = rail.querySelector("#rail-list");
const railFoot = rail.querySelector("#rail-foot");
const railFloor = rail.querySelector("#rail-floor");
const railResize = rail.querySelector("#rail-resize");
rail.title = "Double-click empty space for a new session · Right-click a session for actions";
railList.title = "Drag sessions to reorder · Alt+Up/Down to move · Double-click empty space for a new session";
rail.classList.toggle("compact", railCollapsed);
rail.querySelector("#rail-collapse").setAttribute("aria-expanded", String(!railCollapsed));
rail.querySelector("#rail-collapse").setAttribute("aria-label", railCollapsed ? "Expand sessions" : "Collapse sessions");
rail.querySelector("#rail-collapse").addEventListener("click", () => {
  railCollapsed = !railCollapsed;
  updateRailSize();
});
bindPanelResize(railResize, (x) => {
  const width = x - (state?.pad || 0);
  const collapsed = width < 100;
  const nextWidth = collapsed ? railWidth : Math.round(Math.max(140, Math.min(320, width)));
  if (collapsed === railCollapsed && nextWidth === railWidth) return;
  railCollapsed = collapsed;
  railWidth = nextWidth;
  updateRailSize({ persist: false });
}, saveRailSize);
railResize.addEventListener("dblclick", () => {
  railCollapsed = !railCollapsed;
  updateRailSize();
});
railResize.addEventListener("keydown", (event) => {
  if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
  event.preventDefault();
  event.stopPropagation();
  const width = event.key === "Home" ? 52 : event.key === "End" ? 320 : (railCollapsed ? 124 : railWidth) + (event.key === "ArrowRight" ? 16 : -16);
  railCollapsed = width < 140;
  if (!railCollapsed) railWidth = Math.min(320, width);
  updateRailSize();
});
const railMarker = document.createElement("span");
railMarker.className = "rail-marker";
railMarker.setAttribute("aria-hidden", "true");
railList.appendChild(railMarker);
const railRows = new Map();
const railRowObserver = new ResizeObserver(scheduleRailMarker);
let activeRailSession = "";
let railMarkerTarget = null;

function animateRailRow(row, opening) {
  const style = getComputedStyle(row);
  const full = Object.fromEntries(["height", "paddingTop", "paddingBottom", "marginBottom", "borderTopWidth", "borderBottomWidth", "opacity", "transform"].map(key => [key, style[key]]));
  full.minHeight = "0px";
  const folded = { height: "0px", minHeight: "0px", paddingTop: "0px", paddingBottom: "0px", marginBottom: "0px", borderTopWidth: "0px", borderBottomWidth: "0px", opacity: 0, transform: "translateX(-6px)" };
  if (opening && railList.scrollHeight > railList.clientHeight + 1) {
    animateSurface(row, [{ opacity: 0, transform: "translateY(4px)" }, { opacity: 1, transform: "translateY(0)" }], 180);
    return;
  }
  if (opening) row.dataset.motionHeight = full.height;
  row.classList.add("rail-moving");
  animateSurface(row, opening ? [folded, full] : [full, folded], opening ? 210 : 150, () => {
    delete row.dataset.motionHeight;
    row.classList.remove("rail-moving");
    if (!opening) { railRowObserver.unobserve(row); row.remove(); }
    scheduleRailMarker();
  });
}

function drawRail(s) {
  const strip = s.rail || { open: false };
  if (!strip.open) return;
  // A repaint mid-rename would take the field out from under the typing.
  if (railList.querySelector(".rail-rename")) return;

  const keys = new Set((strip.items || []).map((item, i) => item.id || String(i)));
  let markerChanged = false;
  const revealNewRows = railRows.size > 0;
  let returnFocus = false;
  for (const [key, row] of railRows) {
    if (keys.has(key)) continue;
    returnFocus ||= row.contains(document.activeElement);
    row.classList.remove("on");
    row.classList.add("retiring");
    row.inert = true;
    row.setAttribute("aria-hidden", "true");
    delete row.dataset.session;
    delete row.dataset.sessionId;
    railRows.delete(key);
    animateRailRow(row, false);
    markerChanged = true;
  }
  const railPlacement = listPlacement(railList, animateListMove);
  let cursor = railMarker.nextElementSibling;
  (strip.items || []).forEach((item, i) => {
    while (cursor?.classList.contains("retiring")) cursor = cursor.nextElementSibling;
    const key = item.id || String(i);
    let row = railRows.get(key);
    const created = !row;
    if (!row) {
      row = document.createElement("div");
      row.className = "rail-row";
      row.draggable = true;
      row.setAttribute("role", "button");
      row.tabIndex = 0;
      row.innerHTML =
        `<span class="rail-symbol">${chromeIcon("folder")}</span>` +
        `<span class="rail-initial" aria-hidden="true"></span>` +
        `<span class="rail-copy"><span class="rail-name"></span><span class="rail-context"></span></span>` +
        `<span class="rail-tail"><span class="rail-count"></span><span class="rail-row-actions">` +
        `<span class="rail-action rail-rename-trigger" data-session-rename role="button" tabindex="0" title="Rename session · F2">${chromeIcon("pencil")}</span>` +
        `<span class="rail-action rail-x" data-session-close role="button" tabindex="0" title="Close session">${chromeIcon("close")}</span>` +
        `</span></span>`;
      railRows.set(key, row);
    }
    const inputs = [i, item.id, item.active, item.name, item.tiles, item.dir, item.waiting, item.busy, item.bell, item.branch, (item.states || []).join(",")];
    if (renderChanged(row, inputs)) {
      markerChanged = true;
      row.classList.toggle("on", item.active);
      row.dataset.session = String(i);
      row.dataset.sessionId = item.id || "";
      row.setAttribute("title", `${item.name} · ${item.tiles} terminals · ${item.dir} · Double-click or F2 to rename · Drag to reorder`);
      row.setAttribute("aria-label", `${item.name}, ${item.tiles} terminals${item.waiting ? `, ${item.waiting} waiting` : ""}`);
      row.setAttribute("aria-current", item.active ? "page" : "false");
      setStyle(row, "--i", String(i));

      // One bar per tile, coloured by what that tile is doing. It says the
      // size and the shape of a session in the same glance, which a count
      // never could.
      const bars = (item.states || [])
        .slice(0, 12)
        .map((status) => `<i class="bar ${status}"></i>`)
        .join("");
      // Keep action elements mounted when activity changes, so keyboard focus
      // and a pointer already over a control survive incoming status updates.
      row.querySelector(".rail-symbol").className = `rail-symbol${item.waiting ? " waiting" : item.busy ? " busy" : ""}`;
      row.querySelector(".rail-initial").textContent = (item.name || String(i + 1)).slice(0, 2).toUpperCase();
      paint(row.querySelector(".rail-name"), esc(item.name) + (item.bell ? `<i class="rail-bell" title="rang the bell">▲</i>` : ""));
      paint(
        row.querySelector(".rail-context"),
        (item.branch
          ? `${chromeIcon("branch")}<span class="rail-branch">${esc(item.branch)}</span>`
          : "") +
        `<span class="rail-bars">${bars}</span>`,
      );
      row.querySelector(".rail-count").textContent = item.tiles;
      const rename = row.querySelector("[data-session-rename]");
      rename.dataset.sessionRename = String(i);
      rename.setAttribute("aria-label", `Rename ${item.name}`);
      const close = row.querySelector("[data-session-close]");
      close.dataset.sessionClose = String(i);
      close.setAttribute("aria-label", `Close ${item.name}`);
    }
    if (row !== cursor) {
      railPlacement.insert(row, cursor);
      markerChanged = true;
    }
    if (created) railRowObserver.observe(row);
    cursor = row.nextElementSibling;
    if (created && revealNewRows) animateRailRow(row, true);
  });
  railPlacement.finish();
  if (returnFocus) railList.querySelector(".rail-row.on")?.focus({ preventScroll: true });
  const activeRow = railList.querySelector(".rail-row.on");
  if (activeRow && activeRow.dataset.sessionId !== activeRailSession) {
    activeRailSession = activeRow.dataset.sessionId;
    const top = activeRow.offsetTop;
    const bottom = top + (parseFloat(activeRow.dataset.motionHeight) || activeRow.offsetHeight);
    const visibleTop = railList.scrollTop, visibleBottom = visibleTop + railList.clientHeight;
    if (top < visibleTop || bottom > visibleBottom) railList.scrollTo({
      top: top < visibleTop ? top : bottom - railList.clientHeight,
      behavior: prefersReducedMotion() ? "instant" : "smooth",
    });
  }

  if (markerChanged) scheduleRailMarker();

  if (renderChanged(railFoot, [s.status?.leader])) {
    paint(
      railFoot,
      `<button class="rail-new" data-session-do="new" title="open another session · ${esc(s.status.leader)} S">` +
        `${chromeIcon("plus")}<span>New session</span><em>${esc(s.status.leader)} S</em></button>`,
    );
  }

  // The session you are in, in numbers, standing on the floor of the column.
  // Everything here is countable from the tiles when they are all on screen —
  // which, in the window this rail exists for, they are not.
  const here = (strip.items || []).find((item) => item.active);
  if (renderChanged(railFloor, [here?.tiles, here?.busy, here?.waiting, here?.exited, here?.uptime])) {
    paint(
      railFloor,
      here
        ? floorRow("tiles", here.tiles) +
          (here.busy ? floorRow("working", here.busy, "live") : "") +
          (here.waiting ? floorRow("waiting", here.waiting, "wants") : "") +
          (here.exited ? floorRow("exited", here.exited, "gone") : "") +
          floorRow("up", here.uptime)
        : "",
    );
  }
}

// One line of the readout: what it counts on the left, the count on the right,
// and a colour only when the number is worth looking at.
function floorRow(name, value, tone) {
  return (
    `<div class="floor-row${tone ? ` ${tone}` : ""}">` +
    `<span>${name}</span><b>${esc(String(value))}</b></div>`
  );
}

// The marker is one element that slides between rows rather than a border that
// blinks from one to the next. It is the difference between a list that
// changes and a list that moves.
function moveRailMarker() {
  const marker = railMarker;
  const active = railList.querySelector(".rail-row.on");
  if (!marker || !active) return;
  const top = active.offsetTop;
  const height = Math.round(parseFloat(active.dataset.motionHeight) || active.offsetHeight);
  if (railMarkerTarget?.top === top && railMarkerTarget.height === height) return;
  const previous = railMarkerTarget;
  const current = previous && getComputedStyle(marker);
  const from = current && { transform: current.transform, height: current.height };
  railMarkerTarget = { top, height };
  paintMarker(marker, { y: top, height });
  if (!previous || prefersReducedMotion() || document.body.classList.contains("resizing")) {
    surfaceMotions.get(marker)?.finish();
    return;
  }
  // A short, non-overshooting glide lands exactly on the row. Retarget from
  // the visible position without the spring's long settling tail.
  animateSurface(marker, [from, { transform: marker.style.transform, height: marker.style.height }],
    150, () => {}, "cubic-bezier(.2,.7,.2,1)");
}

let railMarkerFrame = 0;
function scheduleRailMarker() {
  if (railMarkerFrame) return;
  railMarkerFrame = requestAnimationFrame(() => {
    railMarkerFrame = 0;
    moveRailMarker();
  });
}
new ResizeObserver(scheduleRailMarker).observe(railList);

rail.addEventListener("mousedown", (e) => {
  if (e.target.closest(".rail-rename,#rail-collapse,#rail-resize")) return;
  if (e.button !== 0 || !e.target.closest("[data-session]")) e.preventDefault();
});

rail.addEventListener("click", (e) => {
  if (e.target.closest(".rail-rename,#rail-collapse,#rail-resize")) return;
  const rename = e.target.closest("[data-session-rename]");
  if (rename) { beginSessionRename(rename.closest("[data-session]")); return; }

  const create = e.target.closest("[data-session-do]");
  if (create) {
    send({ t: "session", do: create.dataset.sessionDo });
    return;
  }
  const close = e.target.closest("[data-session-close]");
  if (close) {
    send({ t: "session", do: "close", index: Number(close.dataset.sessionClose), sessionId: close.closest("[data-session]")?.dataset.sessionId || "" });
    return;
  }
  const row = e.target.closest("[data-session]");
  if (row) send({ t: "session", index: Number(row.dataset.session), sessionId: row.dataset.sessionId || "" });
});

// Double-clicking a name edits it in place. A session called "session 3" is a
// session you will have to open to remember the point of.
rail.addEventListener("dblclick", (e) => {
  if (e.target.closest(".rail-action,input")) return;
  const row = e.target.closest("[data-session]");
  if (!row) {
    if (e.target === railList || e.target === rail) { e.preventDefault(); send({ t: "session", do: "new" }); }
    return;
  }
  e.preventDefault();
  beginSessionRename(row);
});

rail.addEventListener("contextmenu", event => {
  const row = event.target.closest("[data-session]");
  if (!row || event.target.closest("input")) return;
  event.preventDefault(); openSessionMenu(row, { x: event.clientX, y: event.clientY });
});

function openSessionMenu(row, point = null) {
  closeTileMenu(); menuSessionID = row.dataset.sessionId; menuReturnFocus = row;
  tileMenu.setAttribute("aria-label", "Session actions");
  const rows = [...railList.querySelectorAll("[data-session]")], index = rows.indexOf(row);
  paint(tileMenu, [["new", "plus", "New session"], ["rename", "pencil", "Rename session"],
    ["earlier", "back", "Move up", index === 0], ["later", "forward", "Move down", index === rows.length - 1], ["close", "close", "Close session"]]
    .map(([action, icon, label, disabled]) => `<button class="menu-action${action === "close" ? " danger" : ""}" role="menuitem" data-session-menu="${action}"${disabled ? " disabled" : ""}>${chromeIcon(icon)}<span>${label}</span></button>`).join(""));
  positionContextMenu(row, point);
}

railList.addEventListener("keydown", event => {
  if (event.target.closest("input")) return;
  const row = event.target.closest("[data-session]");
  if (!row) return;
  if (event.key === "ContextMenu" || event.shiftKey && event.key === "F10") {
    event.preventDefault(); event.stopPropagation(); openSessionMenu(row); return;
  }
  if (!["ArrowUp", "ArrowDown", "Home", "End"].includes(event.key)) return;
  event.preventDefault(); event.stopPropagation();
  const rows = [...railList.querySelectorAll("[data-session]")], index = rows.indexOf(row);
  const next = event.key === "Home" ? 0 : event.key === "End" ? rows.length - 1 :
    (index + (event.key === "ArrowDown" ? 1 : -1) + rows.length) % rows.length;
  if (event.altKey && ["ArrowUp", "ArrowDown"].includes(event.key)) {
    const target = rows[index + (event.key === "ArrowDown" ? 1 : -1)];
    if (target) send({ t: "session", do: "move", sessionId: row.dataset.sessionId, text: target.dataset.sessionId, dir: event.key === "ArrowDown" ? "after" : "before" });
    return;
  }
  rows[next]?.focus(); rows[next]?.click();
});

railList.addEventListener("auxclick", event => {
  const row = event.target.closest("[data-session]");
  if (event.button !== 1 || !row || event.target.closest("input")) return;
  event.preventDefault(); send({ t: "session", do: "close", sessionId: row.dataset.sessionId });
});

let draggedSessionID = null;
function clearSessionDrop() {
  for (const row of railList.querySelectorAll(".session-drop-before,.session-drop-after")) row.classList.remove("session-drop-before", "session-drop-after");
}
railList.addEventListener("dragstart", event => {
  const row = event.target.closest("[data-session]");
  if (!row || event.target.closest("input,.rail-action") || railList.querySelector("input")) { event.preventDefault(); return; }
  closeTileMenu(); draggedSessionID = row.dataset.sessionId;
  event.dataTransfer.setData("application/x-feather-session", draggedSessionID);
  event.dataTransfer.effectAllowed = "move";
});
railList.addEventListener("dragover", event => {
  if (!draggedSessionID) return;
  event.preventDefault(); event.dataTransfer.dropEffect = "move";
  clearSessionDrop();
  const row = event.target.closest("[data-session]");
  if (!row || row.dataset.sessionId === draggedSessionID) return;
  const box = row.getBoundingClientRect();
  row.classList.add(event.clientY > box.top + box.height / 2 ? "session-drop-after" : "session-drop-before");
});
railList.addEventListener("drop", event => {
  if (!draggedSessionID) return;
  event.preventDefault();
  const row = event.target.closest("[data-session]");
  if (row && row.dataset.sessionId !== draggedSessionID) send({ t: "session", do: "move", sessionId: draggedSessionID, text: row.dataset.sessionId, dir: row.classList.contains("session-drop-after") ? "after" : "before" });
  clearSessionDrop(); draggedSessionID = null;
});
railList.addEventListener("dragleave", event => { if (!railList.contains(event.relatedTarget)) clearSessionDrop(); });
railList.addEventListener("dragend", () => { clearSessionDrop(); draggedSessionID = null; });

function beginSessionRename(row) {
  if (!row) return;
  const label = row.querySelector(".rail-name");
  if (!label || label.querySelector(".rail-rename")) return;

  const index = Number(row.dataset.session);
  const sessionId = row.dataset.sessionId || "";
  const before = (sessionId ? state?.rail?.items?.find(item => item.id === sessionId) : state?.rail?.items?.[index])?.name || "";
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
    painted.delete(label);
    renderedInputs.delete(row);
    if (commit && name && name !== before) send({ t: "session", do: "rename", index, sessionId, text: name });
    // Whatever happened, the next frame draws the rail from state again.
    if (state) drawRail(state);
  };
  field.addEventListener("keydown", (event) => {
    event.stopPropagation();
    if (event.key === "Enter" || event.key === "Escape") {
      event.preventDefault();
      finish(event.key === "Enter");
    }
  });
  field.addEventListener("blur", () => finish(true));
}

const tabMarker = document.createElement("span");
tabMarker.className = "tab-marker";
tabMarker.setAttribute("aria-hidden", "true");
tabRail.appendChild(tabMarker);

function moveTabMarker() {
  const active = sideTabs.querySelector(".side-tab.on");
  if (!active) return;
  // The marker is positioned from the rail's padding edge.
  placeMarker(tabMarker, { width: active.offsetWidth, height: active.offsetHeight,
    x: active.offsetLeft - tabRail.clientLeft, y: active.offsetTop - tabRail.clientTop });
}

let tabMarkerFrame = 0;
function scheduleTabMarker() {
  if (tabMarkerFrame) return;
  tabMarkerFrame = requestAnimationFrame(() => {
    tabMarkerFrame = 0;
    moveTabMarker();
  });
}
new ResizeObserver(scheduleTabMarker).observe(sideTabs);

let tileView = null;

// Workspace context
function drawAppContext(s) {
  const label = s.sidebar?.open ? "Hide sidebar" : "Show sidebar";
  const hint = `${label} · ${s.status.leader} w`;
  if (sidebarToggle.title !== hint) sidebarToggle.title = hint;
  if (!appContext) return;
  const space = s.sidebar?.space || {};
  const tree = s.sidebar?.repo;
  const branch = tree?.branch || space.branch;
  if (renderChanged(appContext, [space.name, branch, space.path])) {
    // Keep the breadcrumb mounted and fully opaque during session switches.
    // Replacing or fading the whole group makes unchanged text flicker too.
    if (!appContext.firstElementChild) paint(appContext,
      `<span class="app-project">${chromeIcon("folder")}<span></span></span>` +
      `<span class="app-divider" aria-hidden="true">/</span>` +
        `<button class="app-branch" data-app-git aria-label="Switch Git branch" aria-haspopup="dialog" aria-expanded="false" title="Switch or create a branch">` +
        `${chromeIcon("branch")}<span></span>${chromeIcon("chevron")}</button>` +
      `<button class="app-path" data-directory="workspace" title="Change working directory"></button>`);
    const project = appContext.querySelector(".app-project > span");
    const branchButton = appContext.querySelector(".app-branch");
    const branchLabel = branchButton.querySelector("span");
    const path = appContext.querySelector(".app-path");
    const name = space.name || "Workspace";
    if (project.textContent !== name) project.textContent = name;
    if (branchLabel.textContent !== (branch || "")) branchLabel.textContent = branch || "";
    if (path.textContent !== (space.path || "")) path.textContent = space.path || "";
    setHidden(branchButton, !branch);
    setHidden(appContext.querySelector(".app-divider"), !branch);
  }
}

function drawSidebar(s, returnFocus = false) {
  const side = s.sidebar;
  gitPanel.setContext(side);
  syncBrowserSidebar(s);
  syncAppSidebar(s);
  if (!side?.open) return;
  if (side.tab !== "browser" && side.tab !== "app") sidebarReturns.set(side.browserSession || "", side.tab);
  const returnTab = sidebarReturns.get(side.browserSession || "") || "tiles";
  if (browserBack.dataset.sideTab !== returnTab) browserBack.dataset.sideTab = returnTab;
  if (appBack && appBack.dataset.sideTab !== returnTab) appBack.dataset.sideTab = returnTab;

  const space = side.space;
  paint(
    sideHead,
    `<span class="side-title">` +
      `<b>Workspace</b>` +
      `<button class="side-path" data-directory="workspace" ` +
      `title="${esc(space.path)} · click to start new tiles somewhere else">` +
      `${esc(space.path)}</button>` +
      `</span>` +
      `<button class="side-icon" data-cmd="palette" aria-label="Command palette" title="command palette · ${esc(s.status.leader)} p">${chromeIcon("search")}</button>` +
      `<button class="side-icon" data-cmd="sidebar" aria-label="Hide sidebar" title="Hide sidebar · ${esc(s.status.leader)} w">${chromeIcon("collapse")}</button>`,
  );

  // Navigation controls stay mounted: changing counts or selection must not
  // take focus, a pointer press, or a screen reader's current tab away.
  const tabs = [["tiles", "Git", side.repo?.total || 0], ["review", "Review", 0],
    ["browser", "Browser", (side.browserTabs || []).length],
    ["app", "App Lab", (side.appInstances || []).length], ["activity", "Activity", 0]];
  if (!sideTabs.firstElementChild) paint(sideTabs, tabs.map(([name, label, count]) => tab(side.tab, name, label, count)).join(""));
  for (const [name, , count] of tabs) {
    const button = sideTabs.querySelector(`[data-tab="${name}"]`);
    const selected = side.tab === name;
    if (!renderChanged(button, [selected, count])) continue;
    button.classList.toggle("on", selected);
    button.tabIndex = selected ? 0 : -1;
    button.setAttribute("aria-selected", String(selected));
    button.setAttribute("aria-current", selected ? "page" : "false");
    const badge = button.querySelector("i");
    badge.textContent = count || "";
    setHidden(badge, !count);
    scheduleTabMarker();
  }

  paint(
    sideFoot,
    `<button class="side-new" data-cmd="palette">` +
      `<span>${chromeIcon("plus")} New agent</span><em>${esc(s.status.leader)} p</em></button>` +
      `<button class="side-icon" data-cmd="prompt" aria-label="Prompt marked panes" title="prompt every marked pane · ${esc(s.status.leader)} enter">${chromeIcon("prompt")}</button>` +
      `<button class="side-icon" data-cmd="help" aria-label="Keymap" title="the whole keymap · ${esc(s.status.leader)} ?">?</button>`,
  );

  // Mounted views
  sidebar.classList.toggle("browsing", side.tab === "browser");
  sidebar.classList.toggle("apping", side.tab === "app");
  sidebar.classList.toggle("git-workspacing", side.tab === "tiles");
  sideViews.setAttribute("aria-labelledby", `side-tab-${side.tab}`);
  setHidden(sideView, side.tab === "browser" || side.tab === "review" || side.tab === "app");
  showSidebarFace(side.tab, s.sessionID);
  if (side.tab === "browser") {
    if (returnFocus) sideTabs.querySelector(".on")?.focus();
    return;
  }
  if (side.tab === "review") {
    if (returnFocus) sideTabs.querySelector(".on")?.focus();
    return;
  }
  if (side.tab === "app") {
    if (returnFocus) sideTabs.querySelector(".on")?.focus();
    return;
  }

  if (side.tab === "activity" || side.tab === "keys") {
    const face = side.tab === "activity" ? activityHTML(side) : keysHTML(side, s.status.leader);
    if (painted.get(sideView) !== face) {
      const scrolled = sideView.scrollTop;
      paint(sideView, face);
      sideView.scrollTop = scrolled;
    }
    tileView = null;
  } else drawTiles(side, s);
  if (sideView.dataset.tab !== side.tab) {
    sideView.dataset.tab = side.tab;
    sideView.scrollTop = 0;
  }
  if (returnFocus) sideTabs.querySelector(".on")?.focus();
}

function tab(active, name, label, count) {
  const icon = { tiles: "branch", review: "review", browser: "globe", app: "app", activity: "activity" }[name];
  return (
    `<button class="side-tab${active === name ? " on" : ""}" id="side-tab-${name}" role="tab" aria-label="${label}" title="${label}" aria-controls="side-views" tabindex="${active === name ? 0 : -1}" aria-selected="${active === name}" data-tab="${name}" aria-current="${active === name ? "page" : "false"}">` +
    `${chromeIcon(icon)}<span>${label}</span><i${count ? "" : " hidden"}>${count || ""}</i></button>`
  );
}

// The tiles view answers three questions, in the order anyone has them: who
// needs me, what is everything doing, and what has been changed on disk. The
// stats, the sparklines and the launcher wall that used to live here answered
// none of them — a tile count is visible by counting tiles.
function drawTiles(side, s) {
  if (!tileView) {
    paint(
      sideView,
      `<div class="side-headline"></div>` +
        `<div class="side-label tile-label"></div>` +
        `<div class="tile-list"></div>` +
        `<div class="side-changes"></div>` +
        `<div class="side-openers"></div>`,
    );
    tileView = {
      headline: sideView.querySelector(".side-headline"),
      label: sideView.querySelector(".tile-label"),
      list: sideView.querySelector(".tile-list"),
      changes: sideView.querySelector(".side-changes"),
      openers: sideView.querySelector(".side-openers"),
      rows: new Map(),
    };
  }
  paint(tileView.headline, headlineHTML(side));
  paint(tileView.label, `<span>Active terminals</span><i>${side.items.length}</i>`);
  gitPanel.update(tileView.changes, side);
  paint(tileView.openers, "");

  const seen = new Set();
  const tilePlacement = listPlacement(tileView.list, animateListMove);
  let cursor = tileView.list.firstElementChild;
  side.items.forEach((item, i) => {
    seen.add(item.id);
    let row = tileView.rows.get(item.id);
    if (!row) {
      row = document.createElement("div");
      row.className = "tile-slot";
      tileView.rows.set(item.id, row);
    }
    const open = expanded.has(item.id);
    const toggling = row.isConnected && open !== (row.dataset.open === "true");
    const opening = toggling && open;
    const inputs = [i, item.id, item.n, item.kind, item.url, item.line, item.exited, item.exitCode,
      item.work, item.since, item.name, item.label, item.title, item.focused, item.accent,
      item.icon, item.marked, item.bell, open];
    if (open) {
      const children = item.children || [];
      inputs.push(item.age, item.dir, children.length);
      for (const child of children) inputs.push(child.depth, child.name, child.pid);
    }
    if (renderChanged(row, inputs)) {
      const previousHeight = toggling ? row.getBoundingClientRect().height : 0;
      const hadFocus = row.contains(document.activeElement);
      paint(row, tileRowHTML(item, i, opening));
      if (toggling) {
        animateSurface(row, [
          { height: px(previousHeight), overflow: "clip" },
          { height: px(row.scrollHeight), overflow: "clip" },
        ], 180);
        if (hadFocus) row.querySelector(".tile-row").focus({ preventScroll: true });
      }
      row.dataset.open = String(open);
    }
    if (row !== cursor) tilePlacement.insert(row, cursor);
    cursor = row.nextElementSibling;
  });
  for (const [id, row] of tileView.rows) {
    if (seen.has(id)) continue;
    retireListItem(row);
    tileView.rows.delete(id);
  }
  tilePlacement.finish();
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
    `<span><b>${want.n} ${esc(want.name || want.label)}</b> ` +
    `${gone ? "has exited" : "is waiting for you"}${others}</span>` +
    (want.text ? `<em>${esc(want.text)}</em>` : "") +
    `</span><u>${esc(want.since)}</u><span class="head-go">→</span></button>`
  );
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
        (o, i) =>
          `<button class="opener" data-opener="${esc(o.name)}" data-kind="${o.kind}" ` +
          `style="--opener-accent:${settings.accent(o.accent)};--i:${i}" ` +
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

function tileRowHTML(item, i, opening = false) {
  const open = expanded.has(item.id);
  const kids = item.children || [];
  // The last line the pane printed, rather than its directory: every tile in a
  // session usually shares a directory, and none of them share this.
  const detail = item.kind === "browser" ? item.url || "new tab" : item.line || "";
  const badge = item.exited ? `exit ${item.exitCode}` : item.work;
  const since = item.since && item.since !== "0s" ? item.since : "";
  // Named tiles read "Wren · claude"; the process title, which is usually the
  // directory again, stays in the line underneath.
  const sub = item.name ? item.label : subtitle(item.label, item.title);

  let body =
    `<div class="tile-row${item.focused ? " on" : ""}${item.exited ? " done" : ""}" ` +
    `data-row="${item.id}" style="--row-accent:${settings.accent(item.accent)};--i:${i}" role="button" tabindex="0" aria-expanded="${open}">` +
    `<div class="row-top">` +
    `<b class="row-num">${item.n}</b>` +
    `<i class="row-icon">${esc(item.icon || "▪")}</i>` +
    `<span class="row-name">${esc(item.name || item.label || item.title)}</span>` +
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
    `<div class="tile-detail${opening ? " opening" : ""}">` +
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
      (e, i) =>
        `<li class="event ${e.level}" style="--i:${i}">` +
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
  if (e.target.closest("[data-git-ui]")) return;
  const goto = e.target.closest("[data-goto]");
  if (goto) {
    e.preventDefault();
    send({ t: "focus", id: Number(goto.dataset.goto) });
    return;
  }
  const cmd = e.target.closest("[data-cmd]");
  if (cmd) {
    e.preventDefault();
    send({ t: "cmd", do: cmd.dataset.cmd });
    return;
  }
  const tabButton = e.target.closest("button[data-tab]");
  if (tabButton) {
    e.preventDefault();
    const tab = tabButton.dataset.tab;
    if (state?.sidebar && state.sidebar.tab !== tab) {
      state.sidebar.tab = tab;
      drawSidebar(state);
    }
    send({ t: "side", tab });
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
  if (e.detail === 0 && !e.target.closest("[data-git-ui]")) {
    const command = e.target.closest("[data-cmd]");
    const tab = e.target.closest("button[data-tab]");
    if (command || tab) {
      send(command ? { t: "cmd", do: command.dataset.cmd } : { t: "side", tab: tab.dataset.tab });
      return;
    }
  }
  const opener = e.target.closest("[data-opener]");
  if (!opener || drag?.active) return;
  if (opener.classList.contains("missing")) return;
  const kind = opener.dataset.kind;
  if (kind === "browser") send({ t: "cmd", do: "browser" });
  else if (kind === "preset") send({ t: "openAt", agent: opener.dataset.opener, do: "preset" });
  else send({ t: "openAt", agent: opener.dataset.opener, target: 0, dir: "right" });
});

// Tabs keep their navigation keys in the panel, away from the terminals.
sideTabs.addEventListener("keydown", (event) => {
  if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
  event.preventDefault();
  event.stopPropagation();
  const tabs = [...sideTabs.querySelectorAll("button[data-tab]")];
  const current = tabs.indexOf(event.target.closest("button[data-tab]"));
  const next = event.key === "Home" ? 0 : event.key === "End" ? tabs.length - 1 :
    (current + (event.key === "ArrowRight" ? 1 : -1) + tabs.length) % tabs.length;
  tabs[next]?.focus();
  if (tabs[next]) send({ t: "side", tab: tabs[next].dataset.tab });
});

// ---------------------------------------------------------------------------
// Status bar
// ---------------------------------------------------------------------------

let statusSize = null;

function drawStatusSize(focused) {
  if (!statusSize || !focused || !renderChanged(statusSize, [focused.iw, focused.ih])) return;
  statusSize.textContent = `${focused.iw} × ${focused.ih}`;
  statusSize.title = `Focused terminal: ${focused.iw} columns × ${focused.ih} rows`;
}

function drawStatus(s) {
  const status = s.status;
  drawComposer(s);
  const focused = s.panes?.find((p) => p.focused);
  const space = s.sidebar?.space;
  const attention = s.sidebar?.attention;
  // The transport sends new objects even when only terminal output changed.
  // Compare the displayed fields before building and escaping every chip.
  // Store values rather than object identities so in-place edits still render.
  const inputs = [!!s.prompt, s.prompt?.targets?.length, status.mode, status.leader,
    status.scroll, status.toast?.level, status.toast?.text, status.zoom, status.marked,
    status.layout, focused?.id, attention?.pane,
    space?.waiting, space?.busy, (status.hints || []).length, (status.chips || []).length];
  for (const hint of status.hints || []) inputs.push(hint[0], hint[1]);
  for (const chip of status.chips || []) inputs.push(chip.id, chip.n, chip.focused,
    chip.exited, chip.bell, chip.activity, chip.marked, chip.accent, chip.name, chip.label, chip.icon);
  if (!renderChanged(statusBar, inputs)) {
    drawStatusSize(focused);
    return;
  }
  statusSize = null;
  statusBar.classList.toggle("prompt", !!s.prompt);

  if (s.prompt) {
    // The composer above says everything; the bar underneath stays quiet.
    paint(
      statusBar,
      `<span class="pill toast-info">typing one prompt for ` +
      `${(s.prompt.targets || []).length} pane${(s.prompt.targets || []).length === 1 ? "" : "s"}</span>` +
      `<span class="spacer"></span>` +
      `<span class="pill">esc cancels</span>`,
    );
    return;
  }

  let left = "";
  if (status.mode === "leader") {
    left = `<span class="leader-badge">${esc(status.leader)}</span>`;
    for (const [key, what] of status.hints || []) {
      left += `<span class="hint"><b>${esc(key)}</b><span>${esc(what)}</span></span>`;
    }
  } else if (status.mode === "scroll") {
    left =
      `<span class="leader-badge warn">Scroll</span>` +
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
        `<button class="${classes.join(" ")}" style="--chip-accent:${settings.accent(chip.accent)}" data-focus="${chip.id}" aria-label="Focus terminal ${chip.n}: ${esc(chip.name || chip.label)}" title="${esc(chip.label)}" aria-pressed="${!!chip.focused}">` +
        `<span class="num">${mark}${chip.n}</span>` +
        (chip.icon ? `<span>${esc(chip.icon)}</span>` : "") +
        `<span>${esc(chip.name || chip.label)}</span></button>`;
    }
    left += `<span class="status-divider"></span>`;
    if (attention) left += `<button class="status-action attention" data-focus="${attention.pane}" title="Focus the terminal waiting for you"><i></i>${space?.waiting || 1} waiting</button>`;
    else left += `<span class="status-health"><i></i>${space?.busy ? `${space.busy} working` : "All quiet"}</span>`;
  }

  let right = `<span class="spacer"></span>`;
  if (status.toast) {
    right += `<span class="pill toast-${status.toast.level}">${esc(status.toast.text)}</span>`;
  }
  {
    if (focused) right += `<span class="status-size"></span>`;
    if (status.zoom && focused) right += `<button class="status-action" data-status-restore="${focused.id}" title="Show all terminals">${chromeIcon("zoom")}Restore tiles</button>`;
    if (status.marked > 0) right += `<button class="status-action" data-cmd="prompt" title="Write a shared prompt for marked terminals">${chromeIcon("prompt")}Prompt ${status.marked}</button>`;
    right += `<button class="status-action status-layout" data-cmd="layout" title="Cycle terminal layout">${chromeIcon("columns")}<span>${esc(status.layout || "Layout")}</span></button>`;
    right += `<button class="status-action status-balance" data-cmd="even" title="Make terminal panels equal sizes"${(status.chips || []).length < 2 ? " disabled" : ""}>${chromeIcon("rows")}Balance</button>`;
    right += `<span class="status-divider"></span><button class="status-action status-new" data-cmd="palette" title="Open the agent and command palette · ${esc(status.leader)} p">${chromeIcon("plus")}New agent</button>`;
    right += `<button class="status-action status-help" data-cmd="help" aria-label="Keyboard shortcuts" title="Keyboard shortcuts">?</button>`;
  }
  paint(statusBar, left + right);
  statusSize = statusBar.querySelector(".status-size");
  drawStatusSize(focused);
}

// The prompt is the one thing feather does that a multiplexer cannot, so it
// gets a surface of its own rather than a caret in the status bar. It floats
// over the tiles instead of taking a row from them: the layout is Go's, in
// cells, and a composer that changed it would move every pane on the screen.
let composerClosing = false;
function drawComposer(s) {
  if (!s.prompt) {
    if (composer.hidden || composerClosing) return;
    composerClosing = true;
    composer.inert = true;
    const style = getComputedStyle(composer);
    animateSurface(composer, [
      { opacity: style.opacity, transform: style.transform },
      { opacity: 0, transform: "translateY(5px)" },
    ], 140, () => { composerClosing = false; setHidden(composer, true); });
    return;
  }
  const entering = composer.hidden || composerClosing;
  const style = !composer.hidden && entering ? getComputedStyle(composer) : null;
  const from = style ? { opacity: style.opacity, transform: style.transform } : { opacity: 0, transform: "translateY(8px)" };
  composerClosing = false;
  composer.inert = false;
  const targets = s.prompt.targets || [];
  const renaming = s.status.mode === "rename";
  const chips = targets.map((name) => `<i>${esc(name)}</i>`).join("");
  paint(
    composer,
    `<div class="composer-head">` +
      `<b>${renaming ? "Rename session" : `Prompt ${targets.length} pane${targets.length === 1 ? "" : "s"}`}</b>` +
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
      `<button type="button" data-composer-key="Enter"><kbd>↵</kbd> ${renaming ? "save name" : "send"}</button>` +
      (renaming ? "" : `<button type="button" data-composer-key="Enter" data-alt="true"><kbd>alt</kbd><kbd>↵</kbd> without a return</button><span><kbd>↑</kbd> earlier prompts</span>`) +
      `<span class="grow"></span>` +
      `<button type="button" data-composer-key="Escape"><kbd>esc</kbd> cancel</button>` +
      `</div>`,
  );
  setHidden(composer, false);
  if (entering) animateSurface(composer, [from, { opacity: 1, transform: "translateY(0)" }], 240);
}

composer.addEventListener("click", event => {
  const button = event.target.closest("[data-composer-key]");
  if (!button || !state?.prompt) return;
  send({ t: "key", key: button.dataset.composerKey, alt: button.dataset.alt === "true" });
  focusedPane()?.term.focus();
});

// Clicking a chip focuses that pane, and the pills on the right are the few
// session commands worth a target you can hit without a keyboard.
statusBar.addEventListener("click", (e) => {
  const restore = e.target.closest("[data-status-restore]");
  if (restore) {
    send({ t: "tile", id: Number(restore.dataset.statusRestore), do: "zoom" });
    panes.get(Number(restore.dataset.statusRestore))?.term.focus();
    return;
  }
  const chip = e.target.closest("[data-focus]");
  if (chip) {
    e.preventDefault();
    send({ t: "focus", id: Number(chip.dataset.focus) });
    panes.get(Number(chip.dataset.focus))?.term.focus();
    return;
  }
  const cmd = e.target.closest("[data-cmd]");
  if (cmd) {
    e.preventDefault();
    send({ t: "cmd", do: cmd.dataset.cmd });
    focusedPane()?.term.focus();
  }
});

// ---------------------------------------------------------------------------
// Overlays
// ---------------------------------------------------------------------------

let overlayKind = "", overlayLeaving = false, overlayReturnFocus = null;
const paletteMarker = document.createElement("span");
paletteMarker.className = "palette-marker";
paletteMarker.setAttribute("aria-hidden", "true");

function presentOverlay(kind, html, preserve = false) {
  setWorkspaceModal("overlay", true);
  const changed = overlayKind !== kind;
  const entering = overlay.hidden || overlayLeaving;
  if (entering) overlayReturnFocus = document.activeElement;
  const opacity = entering && !overlay.hidden ? getComputedStyle(overlay).opacity : 0;
  overlayKind = kind;
  overlayLeaving = false;
  overlay.inert = false;
  overlay.classList.remove("closing");
  setHidden(overlay, false);
  const updated = (!preserve || changed) && paint(overlay, html);
  if (entering) animateSurface(overlay, [{ opacity }, { opacity: 1 }], 180);
  if (changed || entering) animateSurface(overlay.querySelector(".panel"), [
    { opacity: 0, transform: "translateY(-8px) scale(.985)" },
    { opacity: 1, transform: "translateY(0) scale(1)" },
  ], motionPanel);
  return updated;
}

function dismissOverlaySurface() {
  if (overlay.hidden || overlayLeaving) return;
  const restoreFocus = overlay.contains(document.activeElement);
  const origin = overlayReturnFocus;
  overlayReturnFocus = null;
  setWorkspaceModal("overlay", false);
  overlayKind = "";
  overlayLeaving = true;
  overlay.inert = true;
  overlay.classList.add("closing");
  if (restoreFocus) {
    if (origin?.isConnected && !origin.closest?.("[inert]")) origin.focus({ preventScroll: true });
    else focusedPane()?.term.focus();
  }
  const panel = overlay.querySelector(".panel"), style = panel && getComputedStyle(panel);
  if (panel) animateSurface(panel, [
    { opacity: style.opacity, transform: style.transform },
    { opacity: 0, transform: "translateY(-4px) scale(.99)" },
  ], 140);
  animateSurface(overlay, [{ opacity: getComputedStyle(overlay).opacity }, { opacity: 0 }], 160, () => {
    overlayLeaving = false;
    setHidden(overlay, true);
    paint(overlay, "");
    markerSprings.delete(paletteMarker);
  });
}

function drawPalette(palette) {
  palette = { ...palette, items: palette.items || [] };
  const entering = overlayKind !== "palette" || overlay.hidden || overlayLeaving;
  presentOverlay("palette", paletteHTML(palette), true);
  const panel = overlay.querySelector(".palette"), list = panel.querySelector(".panel-list"), input = panel.querySelector(".query");
  // State updates must not reset the caret or overwrite a newer local edit
  // while Go is still processing the previous input event.
  if (entering || document.activeElement !== input) input.value = palette.query;
  if (entering) input.focus({ preventScroll: true });
  const changed = renderChanged(panel, [palette.query, ...palette.items.flatMap(item => [item.label, item.group, item.hint, item.icon, item.accent, item.ready])]);
  if (changed) {
    if (paint(list, paletteRowsHTML(palette)) && !entering) animateSurface(list, [{ opacity: .72 }, { opacity: 1 }], 120);
    list.prepend(paletteMarker);
    const count = palette.items.length;
    panel.querySelector(".count").textContent = `${count} ${count === 1 ? "result" : "results"}`;
  }
  for (const row of list.querySelectorAll("[data-index]")) {
    row.classList.toggle("sel", Number(row.dataset.index) === palette.sel);
    row.setAttribute("aria-selected", String(Number(row.dataset.index) === palette.sel));
  }
  const selected = list.querySelector(".sel");
  if (selected) {
    if (input.getAttribute("aria-activedescendant") !== selected.id) input.setAttribute("aria-activedescendant", selected.id);
    selected.scrollIntoView({ block: "nearest" });
    placeMarker(paletteMarker, { x: selected.offsetLeft, y: selected.offsetTop, width: selected.offsetWidth, height: selected.offsetHeight });
  } else {
    input.removeAttribute("aria-activedescendant");
    markerSprings.delete(paletteMarker);
    setStyle(paletteMarker, "opacity", "0");
  }
}
new ResizeObserver(() => {
  if (overlayKind === "palette" && state?.palette) drawPalette(state.palette);
}).observe(overlay);

function drawOverlay(s) {
  const confirmation = s.confirmation;
  if (confirmation) {
    const action = "data-confirm";
    if (presentOverlay("confirmation", `<section class="panel confirmation" role="alertdialog" aria-modal="true" aria-labelledby="confirmation-title"><div class="panel-head"><b id="confirmation-title">${esc(confirmation.title)}</b></div><p>${esc(confirmation.text)}</p><div class="panel-foot"><button type="button" ${action}="cancel" data-confirmation-id="${esc(confirmation.id || "")}">Cancel</button><button type="button" class="confirmation-accept" ${action}="accept" data-confirmation-id="${esc(confirmation.id || "")}">${esc(confirmation.confirmLabel)}</button></div></section>`)) overlay.querySelector(`[${action}="cancel"]`)?.focus();
    return;
  }
  if (s.palette) {
    drawPalette(s.palette);
    return;
  }
  if (s.help && s.help.length) {
    if (overlayKind !== "help" || overlayLeaving || overlay.hidden) {
      presentOverlay("help", helpHTML(s.status.leader, s.help));
      overlay.querySelector(".help-search")?.focus();
    }
    return;
  }
  if (s.welcome) {
    if (presentOverlay("welcome", welcomeHTML(s.welcome, s.status.leader))) overlay.querySelector("button")?.focus();
    return;
  }
  dismissOverlaySurface();
}

function paletteRowsHTML(palette) {
  const searching = palette.query.trim() !== "";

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
        `<button class="row${item.ready === false ? " off" : ""}" role="option" ` +
        `id="palette-option-${i}" data-index="${i}" style="--row-accent:${settings.accent(item.accent)};--i:${i}" tabindex="-1">` +
        `<span class="icon">${esc(item.icon)}</span>` +
        `<span class="label">${esc(item.label)}</span>` +
        (item.hint ? `<span class="hint">${esc(item.hint)}</span>` : "") +
        (searching && item.group ? `<span class="tag">${esc(item.group)}</span>` : "") +
        `</button>`;
    });
  }

  return rows;
}

function paletteHTML(palette) {
  const count = palette.items.length;
  return (
    `<div class="panel palette" role="dialog" aria-modal="true" aria-label="Command palette">` +
    `<div class="panel-search"><span class="glyph" aria-hidden="true">${chromeIcon("search")}</span><input type="search" class="query" role="combobox" aria-label="Search agents, layouts and commands" aria-autocomplete="list" aria-expanded="true" aria-controls="palette-results" placeholder="Search agents, pages, layouts and commands" autocomplete="off" spellcheck="false"></div>` +
    `<div id="palette-results" class="panel-list" role="listbox" aria-label="Agents, layouts and commands">${paletteRowsHTML(palette)}</div>` +
    `<div class="panel-foot">` +
    `<span><kbd>↑</kbd><kbd>↓</kbd> move</span>` +
    `<span><kbd>↵</kbd> open</span>` +
    `<span><kbd>esc</kbd> close</span>` +
    `<span class="grow"></span>` +
    `<span class="count" role="status" aria-live="polite">${count} ${count === 1 ? "result" : "results"}</span>` +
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
    `<div class="panel welcome" role="dialog" aria-modal="true" aria-label="Welcome to Feather">` +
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
    `<button type="button" class="ghost-key" data-overlay-key="Escape"><kbd>esc</kbd> not now</button>` +
    `<button type="button" class="primary-key" data-overlay-key="Enter"><kbd>↵</kbd> write a starter config</button>` +
    `</div></div>`
  );
}

function helpHTML(leader, sections) {
  sections = [...sections, { name: "Window shortcuts", rows: [
    ["Ctrl/Cmd+Shift+F", "find text in the active terminal"],
    ["Ctrl/Cmd+Shift+A", "select all terminal text"],
    ["Ctrl+Tab / Ctrl+Shift+Tab", "next / previous session"],
    ["Ctrl/Cmd+,", "open Settings"],
    ["Ctrl/Cmd+Shift+P", "open the command palette"],
    ["Ctrl/Cmd+L", "focus browser address when the browser panel is open"],
    ["Alt+Up / Alt+Down", "reorder a focused session row"],
    ["F2 on a tile header", "rename that tile"],
    ["Arrows on a tile divider", "resize adjacent tiles; hold Shift for larger steps"],
    ["Arrows / Home / End on a session", "switch sessions"],
    ["F2 on a session", "rename that session"],
    ["Arrows / Home / End on a browser tab", "choose a page; Delete closes it"],
    ["Shift+F10 / Menu key", "open actions for a terminal or focused session"],
    ["F3 / Shift+F3", "next / previous terminal search result"],
  ] }, { name: "Mouse gestures", rows: [
    ["Double-click a tile name", "rename the tile"],
    ["Double-click a tile header", "zoom or restore the tile"],
    ["Right-click a terminal", "copy, paste, select all, search and tile actions; Shift bypasses app mouse handling"],
    ["Click a scroll or exit badge", "return to live output or restart the terminal"],
    ["Drop text onto a terminal", "paste into that terminal"],
    ["Drag a session", "reorder sessions; Move up/down in its menu also works"],
    ["Middle-click a session or browser tab", "close it"],
    ["Double-click empty session space", "open a new session"],
    ["Double-click the sidebar edge", "reset the panel width"],
  ] }];
  let body = "";
  for (const section of sections) {
    body += `<div class="help-section"><h3>${esc(section.name)}</h3>`;
    for (const [keys, what] of section.rows) {
      body += `<div class="key-row"><kbd>${esc(keys)}</kbd><span>${esc(what)}</span></div>`;
    }
    body += `</div>`;
  }
  return (
    `<div class="panel wide help" role="dialog" aria-modal="true" aria-label="Keyboard shortcuts and gestures">` +
    `<div class="panel-head"><b>Keymap</b><span>hold <kbd>${esc(leader)}</kbd>, let go, then press</span></div>` +
    `<input type="search" class="help-search" aria-label="Search keyboard shortcuts" placeholder="Search shortcuts" autocomplete="off">` +
    `<div class="panel-list columns">${body}<p class="help-empty" role="status" hidden>No matching shortcuts.</p></div>` +
    `<div class="panel-foot"><span class="grow"></span><button type="button" data-overlay-key="Escape"><kbd>esc</kbd> close</button></div>` +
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
  if (document.activeElement?.closest?.("#settings-overlay,#settings-toggle")) return true;
  if (document.activeElement?.closest?.("#background-panel")) return true;
  if (document.activeElement?.closest?.("#voice-panel,#voice-toggle")) return true;
  const at = document.activeElement;
  // xterm parks the caret in a hidden textarea of its own whenever a terminal
  // has focus, which is almost always. Reading that as "typing in a field"
  // silently swallowed every key the moment a pane produced output.
  if (!at || at.classList?.contains("xterm-helper-textarea")) return false;
  if (at.closest?.("#browser-host") && !(state?.sidebar?.open && state.sidebar.tab === "browser")) return false;
  if (at.closest?.("#app-host") && !(state?.sidebar?.open && state.sidebar.tab === "app")) return false;
  return !!at.closest?.("input,textarea,select,.feather-color-picker,.feather-color-trigger,.title,.terminal-find,.divider,#browser-host,#app-host,#directory-dialog,#tile-menu,.tool,.badge[data-tile],[data-git-ui],#app-context,#sidebar-toggle,#overview-toggle,#side-head button,#side-tabrail button,button[data-tab],[data-window],[data-row],#rail button,#rail [data-session],[data-session-do],[data-session-close],[data-session-rename],#rail-resize,#side-resize,#status button,[data-confirm],[data-overlay-key],[data-composer-key]");
}

document.addEventListener(
  "keydown",
  (e) => {
    // A key after a wheel gesture must reach the terminal after its scroll,
    // including a key that returns the viewport to the live edge.
    flushTerminalScroll();
    if (chromeControls.key(e)) return;
    if ((state?.confirmation) && e.key === "Escape") {
      e.preventDefault(); e.stopPropagation();
      send({ t: "confirm", confirm: false, confirmationId: state.confirmation.id });
      return;
    }
    if (!overlay.hidden && !overlayLeaving && overlay.contains(e.target) && e.key === "Tab") {
      e.preventDefault(); e.stopPropagation();
      const choices = [...overlay.querySelectorAll("input,button")].filter(node => !node.disabled && node.tabIndex >= 0 && node.offsetParent !== null);
      const index = choices.indexOf(document.activeElement);
      choices[(index + (e.shiftKey ? -1 : 1) + choices.length) % choices.length]?.focus();
      return;
    }
    const accel = e.ctrlKey || e.metaKey;
    const remoteApp = e.target?.closest?.("#app-host");
    if (accel && !e.altKey && e.key === "," && !remoteApp && !overview.active && !state?.confirmation) {
      e.preventDefault(); e.stopPropagation(); closeTileMenu(); settings.open(); return;
    }
    if (state && !workspaceModals.size && !overview.active && !state.prompt && !remoteApp) {
      if (e.ctrlKey && e.key === "Tab" && !e.altKey && !e.metaKey) {
        e.preventDefault(); e.stopPropagation();
        const items = state.rail?.items || [], current = items.findIndex(item => item.active);
        const next = items[(current + (e.shiftKey ? -1 : 1) + items.length) % items.length];
        if (next) { closeTileMenu(); send({ t: "session", sessionId: next.id }); }
        return;
      }
      if (accel && e.shiftKey && e.key.toLowerCase() === "p") {
        e.preventDefault(); e.stopPropagation(); closeTileMenu(); send({ t: "cmd", do: "palette" }); return;
      }
      if (accel && !e.shiftKey && e.key.toLowerCase() === "l" && state.sidebar?.open && state.sidebar.tab === "browser") {
        e.preventDefault(); e.stopPropagation(); browserAddress.focus(); browserAddress.select(); return;
      }
    }
    if (settings.key(e)) return;
    if (backgroundPicker.key(e)) return;
    if (voicePanel.key(e)) return;
    if (overviewKey(e)) return;
    if (e.target?.matches?.(".palette .query")) {
      if (e.isComposing || e.key === "Process") return;
      if (["ArrowUp", "ArrowDown", "Enter", "Escape"].includes(e.key) || e.ctrlKey && ["n", "p"].includes(e.key.toLowerCase())) {
        e.preventDefault(); e.stopPropagation();
        send({ t: "key", key: e.key, ctrl: e.ctrlKey, shift: e.shiftKey });
      } else if (e.ctrlKey && e.key.toLowerCase() === "u") {
        e.preventDefault(); e.stopPropagation(); e.target.value = "";
        send({ t: "paletteQuery", text: "", sessionId: state.sessionID });
      }
      return;
    }
    if (e.target?.closest?.(".tile-rename,.terminal-find")) return;
    if (e.key === "ContextMenu" || e.shiftKey && e.key === "F10") {
      const pane = focusedPane();
      if (pane && !typingInChrome()) {
        e.preventDefault(); e.stopPropagation(); openTileMenu(pane.id, pane.titleParts.trigger, null, true); return;
      }
    }
    const header = e.target?.closest?.(".title");
    if (header && (e.key === "F2" || e.key === "ContextMenu" || e.shiftKey && e.key === "F10")) {
      e.preventDefault(); e.stopPropagation();
      const id = Number(header.closest(".card").dataset.id);
      if (e.key === "F2") beginTileRename(id);
      else openTileMenu(id, panes.get(id).titleParts.trigger);
      return;
    }
    if (e.target?.matches?.(".title") && ["Enter", " "].includes(e.key)) {
      e.preventDefault(); e.stopPropagation();
      if (!e.repeat) send({ t: "select", id: Number(e.target.closest(".card").dataset.id), ctrl: !!e.ctrlKey, meta: !!e.metaKey });
      return;
    }
    if (e.target?.closest?.("[data-git-ui]")) return;
    const sessionRow = e.target?.closest?.("#rail [data-session]");
    if (e.target?.closest?.(".rail-rename")) return;
    if (sessionRow && ["ArrowUp", "ArrowDown", "Home", "End", "ContextMenu", "F10"].includes(e.key)) return;
    if (sessionRow && e.key === "F2" && !e.target.closest(".rail-rename")) {
      e.preventDefault(); e.stopPropagation(); beginSessionRename(sessionRow); return;
    }
    if (e.target?.closest?.(".help-search")) {
      if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); dismissOverlay(); }
      return;
    }
    const navigation = e.target?.closest?.("#sidebar-toggle,#overview-toggle,.web-back,.app-back,#side-tabrail button,button[data-tab],#side-head [data-cmd],#rail-collapse,[data-session-do],[data-session-close],[data-session-rename],#rail [data-session],.tool[data-do],.badge[data-tile],#status button,[data-confirm],[data-overlay-key],[data-composer-key]");
    if (navigation && (e.key === "Enter" || e.key === " ") && !e.ctrlKey && !e.altKey && !e.metaKey) {
      e.preventDefault();
      e.stopPropagation();
      if (!e.repeat) navigation.click();
      return;
    }
    const row = e.target?.closest?.("[data-row]");
    if (row && (e.key === "Enter" || e.key === " ")) {
      e.preventDefault();
      e.stopPropagation();
      const id = Number(row.dataset.row);
      send({ t: "focus", id });
      if (expanded.has(id)) expanded.delete(id);
      else expanded.add(id);
      if (state) drawSidebar(state);
      sideView.querySelector(`[data-row="${id}"]`)?.focus();
      return;
    }
    if (!tileMenu.hidden) {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        closeTileMenu(true);
        return;
      }
      if (["ArrowDown", "ArrowUp", "Home", "End"].includes(e.key)) {
        e.preventDefault();
        e.stopPropagation();
        const items = [...tileMenu.querySelectorAll(".menu-action:not(:disabled)")];
        let index = items.indexOf(document.activeElement);
        if (e.key === "Home") index = 0;
        else if (e.key === "End") index = items.length - 1;
        else index = (index + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
        items[index]?.focus();
      }
      return;
    }
    if (MODIFIER_KEYS.has(e.key)) return;
    if (typingInChrome()) return;

    // Terminal conventions: the plain chords belong to the program running in
    // the pane, so copy and paste take the shifted ones.
    if (accel && e.shiftKey && e.key.toLowerCase() === "f" && ["normal", "scroll"].includes(state?.status?.mode)) {
      e.preventDefault(); e.stopPropagation(); openTerminalFind(); return;
    }
    if (e.key === "F3" && findPaneID !== null) {
      e.preventDefault(); e.stopPropagation(); panes.get(findPaneID)?.findNext(e.shiftKey ? -1 : 1); return;
    }
    if (accel && e.shiftKey && e.key.toLowerCase() === "a" && ["normal", "scroll"].includes(state?.status?.mode)) {
      e.preventDefault(); e.stopPropagation(); focusedPane()?.term.selectAll(); return;
    }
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

async function copySelection(pane = focusedPane()) {
  const text = pane?.term?.getSelection();
  if (text) {
    try {
      await navigator.clipboard.writeText(text);
      announceInteraction("Copied selection");
    } catch {
      announceInteraction("Could not copy. Clipboard access is unavailable.");
    }
  }
}

async function pasteClipboard(pane = focusedPane()) {
  const epoch = overview.inputEpoch;
  const sessionId = state?.sessionID, id = pane?.id, generation = pane?.generation;
  const mode = state?.status?.mode;
  try {
    const text = await navigator.clipboard.readText();
    if (text && !overview.active && epoch === overview.inputEpoch && state?.sessionID === sessionId && state?.status?.mode === mode && (!id || panes.get(id)?.generation === generation)) {
      send({ t: "paste", text, ...(["normal", "scroll"].includes(mode) ? { id, sessionId, generation } : {}) }); pane?.term.focus();
      announceInteraction("Pasted text");
    }
  } catch {
    announceInteraction("Could not paste. Clipboard access is unavailable.");
  }
}

// A paste that arrives as a DOM event (some webviews deliver it this way even
// when the shortcut was handled) still reaches the pane.
document.addEventListener("paste", (e) => {
  if (overview.active) {
    e.preventDefault();
    e.stopPropagation();
    return;
  }
  if (typingInChrome()) return;
  const text = e.clipboardData?.getData("text");
  if (text) {
    e.preventDefault();
    send({ t: "paste", text });
  }
});

function focusedPane() {
  const focused = state?.panes?.find(pane => pane.focused);
  return focused ? panes.get(focused.id) || null : null;
}

// ---------------------------------------------------------------------------
// Mouse
// ---------------------------------------------------------------------------

// Session coordinates are cells counted from the top left of the whole window,
// which is where Go's layout starts — the stage's own offset is the padding.
function toCell(e) {
  const pane = paneAt(e);
  if (pane) {
    const box = panes.get(pane.id).card.getBoundingClientRect();
    // The PTY already has its destination size while its frame is moving.
    const col = Math.floor((e.clientX - box.left) / cell.w);
    const row = Math.floor((e.clientY - box.top) / cell.h);
    return { x: pane.x + Math.max(0, Math.min(col, pane.w - 1)), y: pane.y + Math.max(0, Math.min(row, pane.h - 1)) };
  }
  const pad = state ? state.pad : 0;
  return {
    x: Math.floor((e.clientX - pad) / cell.w),
    y: Math.floor((e.clientY - pad - (state?.topInset || 0)) / cell.h),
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

// A text drop has the same target and bracketed-paste behavior as Paste from
// that terminal's menu. Files are left alone; their browser names are not paths.
function textDropTarget(event) {
  if (overview.active || workspaceModals.size || !["normal", "scroll"].includes(state?.status?.mode) ||
      !insideTerminal(event) || event.dataTransfer?.files.length || !event.dataTransfer?.types.includes("text/plain")) return null;
  const p = paneAt(event);
  return p?.kind === "term" && !p.exited ? p : null;
}
function clearTextDrop() {
  for (const node of cards.querySelectorAll(".text-drop")) node.classList.remove("text-drop");
}
cards.addEventListener("dragover", event => {
  const p = textDropTarget(event);
  clearTextDrop();
  if (!p) return;
  event.preventDefault(); event.dataTransfer.dropEffect = "copy";
  panes.get(p.id)?.card.classList.add("text-drop");
});
cards.addEventListener("dragleave", event => {
  if (!event.target.closest(".card")?.contains(event.relatedTarget)) clearTextDrop();
});
cards.addEventListener("drop", event => {
  const p = textDropTarget(event);
  clearTextDrop();
  if (!p) return;
  event.preventDefault(); event.stopPropagation();
  const text = event.dataTransfer.getData("text/plain");
  if (!text) return;
  send({ t: "paste", id: p.id, sessionId: state.sessionID, generation: p.generation, text });
  panes.get(p.id)?.term.focus();
  announceInteraction("Pasted text");
});
window.addEventListener("dragend", clearTextDrop);
window.addEventListener("blur", clearTextDrop);

let dragging = false;

cards.addEventListener(
  "mousedown",
  (e) => {
    if (overview.active) return;
    if (e.target.closest(".title, .web-bar, .web-start, .terminal-find")) return;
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

// Trackpads report fractional pixel deltas; mouse wheels may report lines or
// pages. Keep the remainder and combine whole lines once per display frame.
const terminalScrolls = new Map();
let terminalScrollFrame = 0;
function flushTerminalScroll() {
  cancelAnimationFrame(terminalScrollFrame);
  terminalScrollFrame = 0;
  for (const job of terminalScrolls.values()) {
    if (job.lines && job.sessionID === state?.sessionID) {
      send({ t: "scroll", id: job.id, generation: job.generation, sessionId: job.sessionID, y: job.lines, shift: job.shift });
    }
  }
  terminalScrolls.clear();
}

cards.addEventListener(
  "wheel",
  (e) => {
    if (overview.active) return;
    if (e.target.closest(".web-view, .web-bar")) return;
    if (!e.deltaY) return;
    const p = paneAt(e), pane = p && panes.get(p.id);
    if (!pane) return;
    const at = toCell(e);
    // Go owns the scroll position either way, so that leader-[ and the wheel
    // cannot disagree about where the viewport is.
    e.preventDefault();
    if (!p.wantMouse || e.shiftKey) {
      const delta = e.deltaMode === 1 ? e.deltaY : e.deltaMode === 2 ? e.deltaY * p.ih : e.deltaY / cell.h;
      const previous = pane.wheelRemainder || 0;
      const total = delta + (Math.sign(previous) === Math.sign(delta) ? previous : 0);
      const lines = Math.trunc(total + Math.sign(total) * 1e-9);
      pane.wheelRemainder = total - lines;
      if (!lines) return;
      const job = terminalScrolls.get(p.id);
      if (job) job.lines += lines;
      else terminalScrolls.set(p.id, { id: p.id, generation: p.generation, sessionID: state.sessionID, lines, shift: e.shiftKey });
      if (!terminalScrollFrame) terminalScrollFrame = requestAnimationFrame(flushTerminalScroll);
      return;
    }
    pane.wheelRemainder = 0;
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
  if (e.target.closest("[data-confirm],input,button[data-overlay-key]")) return;
  e.preventDefault();
  const row = e.target.closest("[data-index]");
  if (row && state?.palette) {
    send({ t: "pick", index: Number(row.dataset.index) });
    return;
  }
  if (!e.target.closest(".panel")) dismissOverlay();
});
overlay.addEventListener("click", (e) => {
  const choice = e.target.closest("[data-confirm]");
  if (choice) send({ t: "confirm", confirm: choice.dataset.confirm === "accept", confirmationId: choice.dataset.confirmationId });
  const action = e.target.closest("[data-overlay-key]");
  if (action) send({ t: "key", key: action.dataset.overlayKey });
});

overlay.addEventListener("input", event => {
  if (event.target.matches(".palette .query")) {
    if (!event.isComposing) send({ t: "paletteQuery", text: event.target.value, sessionId: state.sessionID });
    return;
  }
  if (!event.target.matches(".help-search")) return;
  const query = event.target.value.trim().toLowerCase();
  let visible = 0;
  for (const section of overlay.querySelectorAll(".help-section")) {
    let count = 0;
    for (const row of section.querySelectorAll(".key-row")) {
      row.hidden = !`${section.querySelector("h3").textContent} ${row.textContent}`.toLowerCase().includes(query);
      if (!row.hidden) count++;
    }
    section.hidden = !count; visible += count;
  }
  overlay.querySelector(".help-empty").hidden = !!visible;
});
overlay.addEventListener("compositionend", event => {
  if (event.target.matches(".palette .query")) send({ t: "paletteQuery", text: event.target.value, sessionId: state.sessionID });
});

// Escape is what every overlay already listens for, so closing by clicking away
// is the same gesture arriving from somewhere else.
function dismissOverlay() {
  if (state?.confirmation) { send({ t: "confirm", confirm: false, confirmationId: state.confirmation.id }); return; }
  send({ t: "key", key: "Escape", ctrl: false, alt: false, shift: false, meta: false });
}

// ---------------------------------------------------------------------------

function esc(text) {
  return String(text ?? "").replace(/[&<>"']/g, (c) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  })[c]);
}

window.addEventListener("beforeunload", () => {
  gitPanel.destroy();
  send({ t: "quit" });
});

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
  `<div class="web-strip">` +
  `<button class="web-back" data-side-tab="tiles" aria-label="Back to sidebar" title="Back to sidebar — your pages stay open">${chromeIcon("back")}<span><span class="web-back-prefix">Back to </span>Sidebar</span></button>` +
  `<div class="web-tabs" id="agent-tabs"></div>` +
  `<button class="web-more" id="browser-more" aria-label="Page actions" title="Page actions" aria-expanded="false">${chromeIcon("more")}</button>` +
  `</div>` +
  `<form class="web-bar" id="browser-address">` +
  `<div class="web-navigation"><button class="web-btn" type="button" data-browser="back" title="Back" aria-label="Back">${chromeIcon("back")}</button>` +
  `<button class="web-btn" type="button" data-browser="forward" title="Forward" aria-label="Forward">${chromeIcon("forward")}</button>` +
  `<button class="web-btn reload" type="button" data-browser="reload" title="Reload" aria-label="Reload">${chromeIcon("restart")}</button></div>` +
  `<div class="web-location">${chromeIcon("globe")}` +
  `<input class="web-input" aria-label="Address" placeholder="Search or enter an address" spellcheck="false">` +
  `<button class="web-btn web-go" type="submit" title="Go" aria-label="Go">${chromeIcon("arrow")}</button></div>` +
  `<div class="web-annotation-tools" role="group" aria-label="Annotation tools">` +
  `<button class="web-btn web-annotate" id="browser-add-note" type="button" title="Select an element to annotate" aria-label="Select element" aria-pressed="false">${chromeIcon("select")}<span>Annotate</span></button>` +
  `<button class="web-btn" id="browser-draw-note" type="button" title="Draw a rectangle to annotate" aria-label="Draw rectangle" aria-pressed="false">${chromeIcon("pencil")}</button>` +
  `<button class="web-btn web-notes-toggle" id="browser-notes-toggle" type="button" title="Annotations" aria-label="Show notes" aria-expanded="false">${chromeIcon("comment")}<span id="browser-note-count" hidden>0</span></button></div>` +
  `</form>` +
  `<div class="web-view" id="browser-viewport" tabindex="0" aria-label="Agent browser page">` +
  `<img id="browser-image" draggable="false" alt="" hidden>` +
  `<div id="browser-pins"></div><div id="browser-selection" hidden><span id="browser-selection-label"></span></div>` +
  `<div class="web-note-hint" id="browser-note-hint" hidden><span id="browser-note-instruction"></span><kbd>Esc</kbd></div>` +
  `<div class="web-blank" id="browser-blank"></div>` +
  `<form id="browser-note-editor" hidden aria-label="Annotation editor">` +
  `<div class="web-note-heading"><span id="browser-note-target"></span><button class="web-btn" type="button" id="browser-note-cancel" aria-label="Cancel annotation" title="Cancel">${chromeIcon("close")}</button></div>` +
  `<textarea aria-label="Note text" maxlength="4000" placeholder="What should change here?" required></textarea>` +
  `<p id="browser-note-error" role="alert" hidden></p>` +
  `<div class="web-note-footer"><span id="browser-note-recipient"></span><button class="web-note-delete" type="button" id="browser-note-delete" hidden>Delete</button><button class="web-note-save" type="submit" id="browser-note-save" title="Save note (Ctrl+Enter)">Save note ${chromeIcon("arrow")}</button></div></form>` +
  `<aside id="browser-notes-panel" hidden aria-label="Annotations"><div class="web-note-heading"><b>Annotations</b><button class="web-btn" id="browser-notes-close" type="button" aria-label="Close annotations">${chromeIcon("close")}</button></div><div id="browser-notes-list"></div></aside>` +
  `</div><div class="web-feedback" id="browser-feedback" role="status" hidden></div>` +
  `<div class="web-actions" id="browser-actions" hidden>` +
  `<button class="ghost" data-browser="annotate" title="Number elements for agent control">Show agent marks</button>` +
  `<button class="ghost" data-browser="unannotate" title="take the numbers off">Clear marks</button>` +
  `<button class="ghost" id="browser-help" title="what an agent can do with this page">Guide</button>` +
  `<button class="ghost" data-browser="dialog" data-accept="true" title="accept a javascript dialog">Accept dialog</button>` +
  `<button class="ghost" data-browser="dialog" data-accept="false" title="dismiss a javascript dialog">Dismiss</button>` +
  `</div>` +
  `<p id="browser-note" hidden></p>` +
  `<pre id="browser-guide" hidden></pre>`;

const browserBack = browserHost.querySelector(".web-back");
const browserViewport = browserHost.querySelector("#browser-viewport");
const browserImage = browserHost.querySelector("#browser-image");
const browserBlank = browserHost.querySelector("#browser-blank");
const browserAddress = browserHost.querySelector(".web-input");
const browserNote = browserHost.querySelector("#browser-note");
const browserTabsEl = browserHost.querySelector("#agent-tabs");
const browserTabNodes = new Map();
const browserActions = browserHost.querySelector("#browser-actions");
const browserPins = browserHost.querySelector("#browser-pins");
const browserNotesList = browserHost.querySelector("#browser-notes-list");
const browserNotesPanel = browserHost.querySelector("#browser-notes-panel");
const browserNoteEditor = browserHost.querySelector("#browser-note-editor");
const browserNoteText = browserNoteEditor.querySelector("textarea");
const browserNoteHint = browserHost.querySelector("#browser-note-hint");
const browserSelection = browserHost.querySelector("#browser-selection");
let annotationMode = "";
let editingNote = null;
let noteRequest = "";
let selectionTarget = null;
let selectionDrag = null;
let pickRequest = "";
let pickTimer = 0;
let pickWatchdog = 0;
let pendingPick = null;
let pickCommit = false;
let feedbackTimer = 0;

// An agent can hold several pages at once, so everything here is keyed by the
// instance rather than by the agent that owns it.
let activeTab = "";
let frameTab = "";
let frameRequest = "";
let frameSequence = 0;
let frameOwner = "";
let frameWatchdog = 0;
let browserSession = "";
let browserSequence = 0;
let browserOwner = "";
let frameTimer = 0;
let lastFrame = 0;
let browserFrameGap = 350;
let browserActiveUntil = 0;
const browserActiveFrame = 33;
const browserInteractions = new Map();
const browserFrameSequences = new Map();
const browserRefreshActions = new Set(["text", "key", "pointer", "scroll", "resize", "open", "navigate", "reload", "back", "forward", "dialog", "annotate", "unannotate"]);
const browserFrames = new Map();
const browserSizes = new Map();
const ownerSelections = new Map();

const allTabs = () => state?.sidebar?.browserTabs || [];
const tabById = (id) => allTabs().find((t) => t.id === id);
const focusedOwner = () => {
  const p = state?.panes?.find((p) => p.focused);
  return p ? p.id + ":" + p.generation : "";
};
// The owner is the credential; the instance is the address. A request with no
// instance goes to whichever one that agent has made current, which is how the
// agent keeps control of its own place in the panel.
const browserSend = (request, tab = activeTab) => {
  const owner = tabById(tab)?.owner || focusedOwner();
  if (!owner) return;
  const requestId = "browser-" + ++browserSequence;
  if (tab && browserRefreshActions.has(request.action)) {
    // These are bounded preview hints, not an input queue. Every input goes
    // through the existing transport exactly once, even if its reply is lost.
    const gap = request.action === "pointer" && request.kind === "mouseMoved" && !request.buttons ? 80 : browserActiveFrame;
    browserActiveUntil = Math.max(browserActiveUntil, Date.now() + (gap <= browserActiveFrame ? 800 : 200));
    browserFrameGap = Math.min(browserFrameGap, gap);
    browserInteractions.set(requestId, { tab, owner, action: request.action, sequence: browserSequence, gap });
    if (browserInteractions.size > 64) browserInteractions.delete(browserInteractions.keys().next().value);
  }
  send({ t: "browserAction", session: browserSession, requestId, owner, request: tab ? { ...request, tab } : request });
  return requestId;
};

function syncBrowserSidebar(s) {
  const side = s.sidebar || {};
  if (browserSession !== (side.browserSession || "")) {
    cancelBrowserFrame();
    browserSession = side.browserSession || "";
    activeTab = browserOwner = "";
    browserFrames.clear();
    browserInteractions.clear();
    browserFrameSequences.clear();
    browserFrameGap = 350;
    browserActiveUntil = 0;
    lastFrame = 0;
    browserSizes.clear();
    ownerSelections.clear();
    resetBrowserFrame();
    cancelBrowserNote();
  }
  const wasHidden = browserHost.hidden;
  setHidden(browserHost, !(side.open && side.tab === "browser"));
  if (browserHost.hidden) cancelBrowserFrame();

  const tabs = side.browserTabs || [];
  const live = new Set(tabs.map((t) => t.id));
  for (const id of browserFrames.keys()) if (!live.has(id)) browserFrames.delete(id);
  for (const id of browserFrameSequences.keys()) if (!live.has(id)) browserFrameSequences.delete(id);
  for (const id of browserSizes.keys()) if (!live.has(id)) browserSizes.delete(id);

  // A page the agent has just opened is the one worth looking at, so the view
  // follows it. Everything else leaves the choice where the reader put it.
  const previous = activeTab;
  const hint = side.browserOwner || focusedOwner();
  const selected = tabs.find((t) => t.owner === hint && t.active)?.id || "";
  if (hint !== browserOwner || selected !== (ownerSelections.get(hint) || "") || !live.has(activeTab)) {
    activeTab =
      selected ||
      tabs.find((t) => t.owner === hint)?.id ||
      tabs.find((t) => t.active)?.id ||
      tabs[0]?.id ||
      "";
  }
  browserOwner = hint;
  ownerSelections.clear();
  for (const t of tabs) if (t.active) ownerSelections.set(t.owner, t.id);
  if (frameTab && (frameTab !== activeTab || !live.has(frameTab))) cancelBrowserFrame();

  if (previous !== activeTab) {
    cancelBrowserNote();
    const saved = browserFrames.get(activeTab);
    if (saved) showBrowserFrame(saved);
  }
  if ((previous !== activeTab || wasHidden) && !browserHost.hidden && activeTab) {
    browserSizes.delete(activeTab);
    scheduleBrowserResize(0);
    refreshBrowserPreview();
  }

  // One chip per instance. The agent's name alone is enough until it opens a
  // second page; then the chips have to say which is which.
  const tabInputs = [activeTab];
  for (const t of tabs) tabInputs.push(t.id, t.owner, t.label, t.url, t.title, t.index, t.marks);
  const perOwner = {};
  for (const t of tabs) perOwner[t.owner] = (perOwner[t.owner] || 0) + 1;
  if (renderChanged(browserTabsEl, tabInputs)) {
    let create = browserTabsEl.querySelector("[data-browser-new]");
    if (!create) {
      create = document.createElement("button");
      create.className = "web-tab-new"; create.dataset.browserNew = "";
      create.setAttribute("aria-label", "Open another page");
      create.title = "Open another page for the focused agent";
      create.innerHTML = chromeIcon("plus"); browserTabsEl.appendChild(create);
    }
    let returnFocus = false;
    for (const [id, node] of browserTabNodes) if (!live.has(id)) {
      returnFocus ||= node.contains(document.activeElement);
      retireListItem(node); browserTabNodes.delete(id);
    }
    const tabPlacement = listPlacement(browserTabsEl, animateListMove);
    let cursor = browserTabsEl.firstElementChild;
    for (const t of tabs) {
      let node = browserTabNodes.get(t.id);
      if (!node) {
        node = document.createElement("span"); node.className = "web-tab";
        node.innerHTML = `<button>${chromeIcon("globe")}<span class="web-tab-title"></span><small></small><em class="web-marks"></em></button>` +
          `<button class="web-tab-x" aria-label="Close this page" title="Close this page">${chromeIcon("close")}</button>`;
        browserTabNodes.set(t.id, node);
      }
      if (renderChanged(node, [t.id, t.owner, t.label, t.url, t.title, t.index, t.marks, t.id === activeTab, perOwner[t.owner]])) {
        node.classList.toggle("on", t.id === activeTab);
        const button = node.firstElementChild;
        button.dataset.tabId = t.id; button.dataset.owner = t.owner;
        button.title = `${t.label} · ${t.url || "New tab"}`;
        button.setAttribute("aria-pressed", String(t.id === activeTab));
        button.querySelector(".web-tab-title").textContent = t.title || (t.url && t.url !== "about:blank" ? t.url.replace(/^https?:\/\//, "").replace(/\/$/, "") : "New tab");
        button.querySelector("small").textContent = t.label + (perOwner[t.owner] > 1 ? ` ${t.index}` : "");
        const marks = button.querySelector("em"); marks.textContent = t.marks || "";
        marks.title = `${t.marks || 0} numbered elements`; setHidden(marks, !t.marks);
        node.lastElementChild.dataset.closeTab = t.id;
      }
      if (node !== cursor) tabPlacement.insert(node, cursor);
      cursor = node.nextElementSibling;
    }
    tabPlacement.finish();
    if (returnFocus) (browserTabNodes.get(activeTab)?.firstElementChild || create).focus({ preventScroll: true });
  }

  const current = tabById(activeTab);
  const address = current?.url || "";
  if (document.activeElement !== browserAddress && browserAddress.value !== address) browserAddress.value = address;

  const has = browserFrames.has(activeTab);
  setHidden(browserImage, !has);
  setHidden(browserBlank, has);
  if (!has) {
    paint(
      browserBlank,
      tabs.length
        ? `<b>Loading…</b><span>${esc(current?.url || "waiting for the first frame")}</span>`
        : `<div class="web-empty-icon">${chromeIcon("globe")}</div><b>A little room to explore</b><span>Open a page, then point to anything<br>you’d like your agent to work on.</span>` +
            `<button class="web-note-save" data-browser-new>${chromeIcon("plus")} Open browser</button>`,
    );
  }

  // The note is for what went wrong. A title and an address are already on
  // screen, and repeating them under the page only costs it a row.
  const note = current?.error || "";
  if (browserNote.textContent !== note) browserNote.textContent = note;
  setHidden(browserNote, !note);
  renderBrowserNotes();
  scheduleBrowserFrame();
}

function resetBrowserFrame() {
  clearTimeout(frameTimer);
  clearTimeout(frameWatchdog);
  frameTimer = frameWatchdog = 0;
  frameTab = frameRequest = "";
  frameSequence = 0;
  frameOwner = "";
}

function cancelBrowserFrame() {
  if (frameTab && frameRequest) send({ t: "browserCancel", session: browserSession, requestId: frameRequest, owner: frameOwner, request: { tab: frameTab } });
  resetBrowserFrame();
}

function resizeBrowser() {
  if (!browserFrameReady()) return;
  const box = browserViewport.getBoundingClientRect();
  if (box.width <= 0 || box.height <= 0) return;
  const size = {
    width: Math.max(200, Math.min(2400, Math.round(box.width))),
    height: Math.max(150, Math.min(1800, Math.round(box.height))),
  };
  const previous = browserSizes.get(activeTab);
  if (previous?.width === size.width && previous?.height === size.height) return;
  browserSizes.set(activeTab, size);
  if (editingNote) positionBrowserEditor(editingNote);
  browserSend({ action: "resize", ...size });
}

function showBrowserFrame(src) {
  if (browserImage.getAttribute("src") !== src) browserImage.src = src;
  setHidden(browserImage, false);
  setHidden(browserBlank, true);
}

function browserFrameReady() {
  if (overview.active || workspaceModals.size || browserHost.hidden || !activeTab || document.hidden) return false;
  return !!tabById(activeTab)?.open;
}

function refreshBrowserPreview(gap = browserActiveFrame) {
  if (!browserFrameReady()) return;
  // Keep capturing while a click, scroll or navigation is settling. Returning
  // immediately to the idle cadence would freeze the next animation frame.
  browserActiveUntil = Math.max(browserActiveUntil, Date.now() + (gap <= browserActiveFrame ? 800 : 200));
  browserFrameGap = Math.min(browserFrameGap, gap);
  clearTimeout(frameTimer);
  frameTimer = 0;
  scheduleBrowserFrame();
}

function scheduleBrowserFrame() {
  if (!browserFrameReady()) {
    clearTimeout(frameTimer);
    frameTimer = 0;
    return;
  }
  if (frameTimer || frameTab) return;
  frameTimer = setTimeout(() => {
    frameTimer = 0;
    if (!browserFrameReady() || frameTab) return;
    lastFrame = Date.now();
    browserFrameGap = Date.now() < browserActiveUntil ? browserActiveFrame : 350;
    frameTab = activeTab;
    frameOwner = tabById(frameTab)?.owner || focusedOwner();
    frameRequest = browserSend({ action: "frame" }, frameTab);
    frameSequence = browserSequence;
    frameWatchdog = setTimeout(() => {
      cancelBrowserFrame();
      scheduleBrowserFrame();
    }, 6000);
  }, Math.max(0, browserFrameGap - (Date.now() - lastFrame)));
}

Events.On("feather:browser", (event) => {
  const data = payload(event);
  if (!data || data.session !== browserSession) return;
  const interaction = browserInteractions.get(data.requestId);
  if (interaction && interaction.tab === data.tab && interaction.owner === data.owner && interaction.action === data.action) {
    browserInteractions.delete(data.requestId);
    // An owner FIFO's later capture already includes earlier input. Its reply
    // can arrive before or after the frame without causing a redundant draw.
    const covered = Math.max(frameTab === data.tab ? frameSequence : 0, browserFrameSequences.get(data.tab) || 0) > interaction.sequence;
    if (!covered && !data.error && data.tab === activeTab) refreshBrowserPreview(interaction.gap);
  }
  if (data.action === "frame") {
    if (data.tab !== frameTab || data.requestId !== frameRequest || data.owner !== frameOwner) return;
    const sequence = frameSequence;
    resetBrowserFrame();
    if (data.value?.data && tabById(data.tab)) {
      browserFrameSequences.set(data.tab, sequence);
      const src = "data:image/png;base64," + data.value.data;
      browserFrames.set(data.tab, src);
      if (data.tab === activeTab) showBrowserFrame(src);
    }
    scheduleBrowserFrame();
  }
  if (data.requestId === noteRequest) {
    noteRequest = "";
    browserHost.querySelector("#browser-note-save").disabled = false;
    if (!data.error) {
      const returnMode = data.action === "note" ? editingNote?.returnMode : "";
      if (data.value?.notes && tabById(data.tab)) tabById(data.tab).notes = data.value.notes;
      cancelBrowserNote();
      renderBrowserNotes();
      if (returnMode) setAnnotationMode(returnMode);
      browserFeedback(data.action === "note-delete" ? "Annotation deleted" : "Annotation saved");
    } else {
      const error = browserHost.querySelector("#browser-note-error");
      error.textContent = data.error;
      setHidden(error, false);
    }
  }
  if (data.action === "pick") receiveBrowserPick(data);
  if (data.action === "resize" && data.error) browserSizes.delete(data.tab);
  if (data.error && data.action !== "pick" && (!data.tab || data.tab === activeTab)) {
    browserNote.textContent = data.error;
    setHidden(browserNote, false);
  }
});

// ---------------------------------------------------------------------------
// App Lab — shared controls for the agent's isolated workspace.
// ---------------------------------------------------------------------------

appHost.innerHTML =
  `<header class="app-strip">` +
  `<button class="app-back side-icon" data-side-tab="tiles" aria-label="Back to sidebar" title="Back to sidebar">${chromeIcon("back")}</button>` +
  `<span class="app-heading">App Lab</span>` +
  `<span id="app-stream-status" class="app-stream-status" role="status" hidden></span>` +
  `<button id="app-sessions-btn" class="app-tool" aria-label="Saved desktops" aria-expanded="false" title="Saved desktops">${chromeIcon("app")}<span>Sessions</span></button>` +
  `<button id="app-expand-btn" class="app-tool app-square" aria-label="Expand App Lab" aria-pressed="false" title="Expand App Lab"><svg class="ui-icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3"><path d="M6 2H2v4m8-4h4v4M2 10v4h4m8-4v4h-4"/></svg></button>` +
  `<button id="app-preview-btn" class="app-preview-toggle" aria-label="Pause preview" aria-pressed="false" title="Pause preview" hidden></button>` +
  `</header>` +
  `<nav class="app-tabs" id="agent-app-tabs" aria-label="Desktop and app previews" hidden></nav>` +
  `<div class="app-toolbar" id="app-toolbar" hidden>` +
  `<div class="app-tool-group" aria-label="Preview zoom"><button class="app-tool app-square" id="app-zoom-out" aria-label="Zoom out">−</button><button class="app-tool app-zoom-label" id="app-fit-btn" title="Fit the whole preview">Fit</button><button class="app-tool app-square" id="app-zoom-in" aria-label="Zoom in">+</button><button class="app-tool" id="app-actual-btn" title="Show native pixels at 100%">1:1</button></div>` +
  `<button class="app-tool" id="app-pan-btn" aria-pressed="false" title="Pan the preview by dragging">Pan</button>` +
  `<span class="app-toolbar-spacer"></span><select class="app-tool" id="app-quality" aria-label="Preview quality"><option value="sharp">Sharp · ≤90 fps</option><option value="smooth">Smooth · ≤90 fps</option><option value="native">Lossless · ≤90 fps</option></select>` +
  `<select class="app-tool" id="app-resolution" aria-label="Desktop resolution" hidden><option value="1280x800">1280 × 800</option><option value="1600x1000">1600 × 1000</option><option value="1920x1080">1920 × 1080</option><option value="2560x1440">2560 × 1440</option><option value="3840x2160">3840 × 2160</option></select></div>` +
  `<section id="app-sessions" class="app-sessions" aria-label="Saved desktop sessions" hidden><div class="app-library-heading"><div><strong>Your desktops</strong><p>Files and app profiles stay here between sessions.</p></div><button id="app-sessions-close" class="app-tool app-square" aria-label="Close saved desktops">×</button></div><form id="app-session-form" class="app-session-form"><input id="app-session-name" aria-label="Desktop name" placeholder="Desktop name" maxlength="120"><button class="app-tool app-primary" type="submit">New desktop</button></form><div class="app-session-current" id="app-session-current" hidden><button class="app-tool" id="app-rename-session">Rename current</button><button class="app-tool" id="app-stop-session">Stop desktop</button></div><p id="app-session-message" class="app-session-message" role="status"></p><div id="app-session-list"></div></section>` +
  `<div class="app-view" id="app-viewport" tabindex="0" aria-label="Live app preview. Click to interact; press F6 to return to Feather.">` +
  `<div id="app-stage" class="app-stage">` +
  `<canvas id="app-canvas" hidden></canvas><img id="app-image" draggable="false" alt="Live view of the agent's app" hidden>` +
  `<textarea id="app-input" class="app-input" tabindex="-1" aria-label="App keyboard input" autocomplete="off" autocapitalize="off" spellcheck="false"></textarea>` +
  `<div id="app-cursor" class="app-cursor" hidden aria-hidden="true"><svg class="app-cursor-arrow" viewBox="0 0 24 24" width="22" height="22"><path d="M4 2 L20 10 L12 13 L8 21 Z" fill="var(--accent)" stroke="var(--surface)" stroke-width="1.6" stroke-linejoin="round"/></svg><span class="app-cursor-badge" id="app-cursor-badge"></span></div>` +
  `<div id="app-cursor-ripple" class="app-cursor-ripple" hidden aria-hidden="true"></div>` +
  `</div><div class="app-blank" id="app-blank"></div>` +
  `</div>` +
  `<footer class="app-caption"><span class="app-isolation" title="Separate apps and profiles on a private desktop, with regular Windows file and network access."><svg class="ui-icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.2" aria-hidden="true"><rect x="3.5" y="7" width="9" height="6.5" rx="1.5"/><path d="M5.5 7V5a2.5 2.5 0 0 1 5 0v2"/></svg><span id="app-storage-label">Private workspace</span></span><span id="app-input-note" role="status" hidden></span><span id="app-frame-stats"></span><span id="app-agent-label"></span><span class="app-key-hint">F6 to leave</span></footer>`;

const appBack = appHost.querySelector(".app-back");
const appViewport = appHost.querySelector("#app-viewport");
const appCanvas = appHost.querySelector("#app-canvas");
const appCtx = appCanvas ? appCanvas.getContext("2d", { alpha: false, desynchronized: true }) : null;
const appImage = appHost.querySelector("#app-image");
const appInput = appHost.querySelector("#app-input");
const appInputNote = appHost.querySelector("#app-input-note");
const appBlank = appHost.querySelector("#app-blank");
const appTabsEl = appHost.querySelector("#agent-app-tabs");
const appTabNodes = new Map();
const appCursor = appHost.querySelector("#app-cursor");
const appCursorBadge = appHost.querySelector("#app-cursor-badge");
const appCursorRipple = appHost.querySelector("#app-cursor-ripple");
const appStreamStatus = appHost.querySelector("#app-stream-status");
const appPreviewBtn = appHost.querySelector("#app-preview-btn");
const appAgentLabel = appHost.querySelector("#app-agent-label");
const appIsolationLabel = appHost.querySelector(".app-isolation");
const appStage = appHost.querySelector("#app-stage");
const appToolbar = appHost.querySelector("#app-toolbar");
const appZoomLabel = appHost.querySelector("#app-fit-btn");
const appQuality = appHost.querySelector("#app-quality");
const appResolution = appHost.querySelector("#app-resolution");
const appSessions = appHost.querySelector("#app-sessions");
const appSessionsBtn = appHost.querySelector("#app-sessions-btn");
const appSessionList = appHost.querySelector("#app-session-list");
const appSessionMessage = appHost.querySelector("#app-session-message");
const appSessionName = appHost.querySelector("#app-session-name");
const appExpandBtn = appHost.querySelector("#app-expand-btn");
const appFrameStats = appHost.querySelector("#app-frame-stats");
let activeApp = "", previousApp = "", appSession = "", appOwner = "", appPinnedApp = "";
let appPendingPin = null;
let appSequence = 0, appFrameTimer = 0, appFrameWatchdog = 0, lastAppFrame = 0;
let appFrameTab = "", appFrameRequest = "", appShown = "";
let appPreviewEnabled = true, appFrameInterval = 100, appDecodeJob = null, appQueuedFrame = null, appCursorBadgeTimer = 0;
let appBaseRevision = "", appWorkMs = 0, appLastChangedFrame = 0;
let appPreviewChannel = null, appPreviewFallbackUntil = 0;
const appMotionInterval = 1000 / 60;
const appViewPreferences = new Map(), appSessionRequests = new Map();
const appThemeKeys = new Map();
let appZoom = "fit", appPan = false, appPanGesture = null, appExpanded = false, appSavedList = [], appDeleteConfirm = "";
let appLayoutKey = "";
let appStatsStart = 0, appStatsFrames = 0, appLastLatency = 0;
let appLibraryTimer = 0;
try { appQuality.value = localStorage.getItem("feather.appQuality") || "sharp"; } catch { appQuality.value = "sharp"; }
function appStreamOptions() {
  return ({ smooth: { quality: 82, cap: 1920, fps: 90 }, sharp: { quality: 94, cap: 4096, fps: 90 }, native: { quality: 100, cap: 4096, fps: 90 } })[appQuality.value] || { quality: 94, cap: 4096, fps: 90 };
}
function appDesktop() {
  const app = appById(activeApp);
  return app?.kind === "desktop" ? app : appById(app?.desktopId);
}
function syncAppZoom(force = true) {
  const info = appPaintedInfo.get(activeApp);
  if (!info) return;
  const width = info.nativeWidth || info.width, height = info.nativeHeight || info.height;
  const key = `${activeApp}:${width}:${height}:${appZoom}:${appPan}`;
  if (!force && key === appLayoutKey) return;
  appLayoutKey = key;
  const view = appViewport.getBoundingClientRect();
  const fit = Math.min(Math.max(1, view.width - 32) / width, Math.max(1, view.height - 32) / height, 1);
  const scale = appZoom === "fit" ? fit : appZoom / 100;
  for (const picture of [appCanvas, appImage]) {
    const w = Math.round(width * scale) + "px", h = Math.round(height * scale) + "px";
    if (picture.style.width !== w) picture.style.width = w;
    if (picture.style.height !== h) picture.style.height = h;
  }
  for (const [key, value] of [["width", Math.max(view.width, width * scale + 32)], ["height", Math.max(view.height, height * scale + 32)]]) {
    const px = Math.round(value) + "px";
    if (appStage.style[key] !== px) appStage.style[key] = px;
  }
  const label = appZoom === "fit" ? "Fit" : Math.round(appZoom) + "%";
  const title = `Fit preview · currently ${Math.round(scale * 100)}% · Ctrl + wheel to zoom`;
  if (appZoomLabel.textContent !== label) appZoomLabel.textContent = label;
  if (appZoomLabel.title !== title) appZoomLabel.title = title;
  appHost.classList.toggle("app-panning", appPan);
}
function setAppZoom(value, anchor = null) {
  cancelAppInteraction();
  const picture = appCanvas && !appCanvas.hidden ? appCanvas : appImage, before = picture.getBoundingClientRect();
  const view = appViewport.getBoundingClientRect();
  const point = anchor || { x: view.left + view.width / 2, y: view.top + view.height / 2 };
  const nx = before.width ? (point.x - before.left) / before.width : .5, ny = before.height ? (point.y - before.top) / before.height : .5;
  appZoom = value === "fit" ? value : Math.max(10, Math.min(400, value));
  appViewPreferences.set(activeApp, { zoom: appZoom });
  syncAppZoom();
  if (appZoom === "fit") { appViewport.scrollLeft = appViewport.scrollTop = 0; }
  else {
    const after = picture.getBoundingClientRect();
    appViewport.scrollLeft += after.left + nx * after.width - point.x;
    appViewport.scrollTop += after.top + ny * after.height - point.y;
  }
  appBaseRevision = "";
  clearTimeout(appFrameTimer); appFrameTimer = 0; scheduleAppFrame(0);
}
function stepAppZoom(direction, anchor) {
  const info = appPaintedInfo.get(activeApp), rect = appCanvas.getBoundingClientRect();
  const current = appZoom === "fit" ? rect.width / (info?.nativeWidth || info?.width || rect.width) * 100 : appZoom;
  setAppZoom(Math.round(current * (direction > 0 ? 1.25 : .8)), anchor);
}
appZoomLabel.addEventListener("click", () => setAppZoom("fit"));
appHost.querySelector("#app-zoom-in").addEventListener("click", () => stepAppZoom(1));
appHost.querySelector("#app-zoom-out").addEventListener("click", () => stepAppZoom(-1));
appHost.querySelector("#app-actual-btn").addEventListener("click", () => setAppZoom(100));
appHost.querySelector("#app-pan-btn").addEventListener("click", event => {
  cancelAppInteraction(); appPan = !appPan;
  event.currentTarget.setAttribute("aria-pressed", String(appPan)); syncAppZoom();
});
appQuality.addEventListener("change", () => {
  try { localStorage.setItem("feather.appQuality", appQuality.value); } catch { /* Optional preference. */ }
  appBaseRevision = ""; appFrameInterval = 1000 / appStreamOptions().fps;
  clearTimeout(appFrameTimer); appFrameTimer = 0; scheduleAppFrame(0);
});
appResolution.addEventListener("change", () => {
  const [width, height] = appResolution.value.split("x").map(Number);
  if (width && height && appDesktop()?.id === activeApp) sendAppControl({ action: "resize", width, height });
});
appExpandBtn.addEventListener("click", () => {
  cancelAppInteraction(); appExpanded = !appExpanded;
  appHost.classList.toggle("app-expanded", appExpanded);
  appExpandBtn.setAttribute("aria-pressed", String(appExpanded));
  appExpandBtn.setAttribute("aria-label", appExpanded ? "Restore App Lab panel" : "Expand App Lab");
  appExpandBtn.title = appExpanded ? "Restore App Lab panel" : "Expand App Lab";
  syncAppZoom();
});

function appSessionRequest(request) {
  if (["desktop", "resume"].includes(request.action) && [...appSessionRequests.values()].some(job => ["desktop", "resume"].includes(job.request.action))) return;
  if (request.action === "sessions" && [...appSessionRequests.values()].some(job => job.request.action === "sessions")) return;
  const owner = appById(activeApp)?.owner || focusedOwner();
  if (!owner) { appSessionMessage.textContent = "Open an agent or terminal to start a desktop."; return; }
  const requestId = "app-session-" + ++appSequence;
  const timer = setTimeout(() => {
    if (!appSessionRequests.delete(requestId)) return;
    renderAppSessions();
    appSessionMessage.textContent = "The request is still taking time. Check the running desktops before trying again.";
  }, request.action === "resume" ? 121000 : 31000);
  appSessionRequests.set(requestId, { request, timer, session: appSession, owner });
  renderAppSessions();
  send({ t: "appAction", session: appSession, owner, requestId, appRequest: request });
  if (request.action !== "sessions") appSessionMessage.textContent = ({
    desktop: "Opening desktop…", resume: "Opening desktop and restoring apps…",
    "rename-session": "Renaming desktop…", close: "Closing desktop…",
    "cancel-close": "Keeping desktop open…", "delete-session": "Deleting saved desktop…",
  })[request.action] || "Working…";
}
function renderAppSessions() {
  const desktop = appDesktop();
  const opening = [...appSessionRequests.values()].find(job => ["desktop", "resume"].includes(job.request.action));
  const create = appHost.querySelector('#app-session-form button[type="submit"]');
  create.disabled = !!opening;
  create.textContent = opening?.request.action === "desktop" ? "Opening…" : "New desktop";
  create.setAttribute("aria-busy", String(opening?.request.action === "desktop"));
  setHidden(appHost.querySelector("#app-session-current"), !desktop?.sessionId);
  appHost.querySelector("#app-stop-session").textContent = desktop?.closing ? "Keep desktop open" : "Stop desktop";
  paint(appSessionList, appSavedList.length ? appSavedList.map(session => `<article class="app-saved-session"><div><strong>${esc(session.name)}</strong><span>${session.apps?.length || 0} apps · ${session.width} × ${session.height} · ${session.running ? "Open" : "Saved"}</span></div><button class="app-tool" data-resume-session="${esc(session.id)}" ${session.running || opening ? "disabled" : ""}>${session.running ? "Open" : opening?.request.sessionId === session.id ? "Opening…" : "Resume"}</button><button class="app-tool ${appDeleteConfirm === session.id ? "app-delete-confirm" : ""}" data-delete-session="${esc(session.id)}" ${session.running ? "disabled" : ""} aria-label="${appDeleteConfirm === session.id ? "Confirm delete" : "Delete"} ${esc(session.name)}">${appDeleteConfirm === session.id ? "Delete files?" : "×"}</button></article>`).join("") : `<p class="app-session-empty">No saved desktops yet.<br>Create one here or ask your agent to open one.</p>`);
}
function showAppSessions(show) {
  cancelAppInteraction();
  clearTimeout(appLibraryTimer); appLibraryTimer = 0;
  setHidden(appSessions, !show);
  appSessionsBtn.setAttribute("aria-expanded", String(show));
  if (show) { renderAppSessions(); appSessionRequest({ action: "sessions" }); appSessionName.focus(); }
  else appSessionsBtn.focus();
}
appSessionsBtn.addEventListener("click", () => showAppSessions(appSessions.hidden));
appHost.querySelector("#app-sessions-close").addEventListener("click", () => showAppSessions(false));
appHost.querySelector("#app-session-form").addEventListener("submit", event => {
  event.preventDefault(); appSessionRequest({ action: "desktop", name: appSessionName.value, width: 1600, height: 1000 });
});
appHost.querySelector("#app-rename-session").addEventListener("click", () => {
  if (appDesktop()?.sessionId) appSessionRequest({ action: "rename-session", sessionId: appDesktop().sessionId, name: appSessionName.value });
});
appHost.querySelector("#app-stop-session").addEventListener("click", () => {
  const desktop = appDesktop();
  if (desktop) appSessionRequest({ action: desktop.closing ? "cancel-close" : "close", app: desktop.id, window: desktop.hwnd });
});
appSessionList.addEventListener("click", event => {
  const resume = event.target.closest("[data-resume-session]"), remove = event.target.closest("[data-delete-session]");
  if (resume && !resume.disabled) appSessionRequest({ action: "resume", sessionId: resume.dataset.resumeSession });
  if (remove && !remove.disabled) {
    if (appDeleteConfirm === remove.dataset.deleteSession) { appSessionRequest({ action: "delete-session", sessionId: appDeleteConfirm, confirm: true }); appDeleteConfirm = ""; }
    else { appDeleteConfirm = remove.dataset.deleteSession; renderAppSessions(); }
  }
});
const appFrames = new Map(), appFrameInfo = new Map(), appPaintedInfo = new Map();
const appWindowIdentities = new Map(), appPointerSequences = new Map();
const allApps = () => state?.sidebar?.appInstances || [];
const appById = (id) => allApps().find((app) => app.id === id);
let appGesture = null, appPressedRoute = null, appControlPending = null, appLastClick = null;
let appControlQueue = [], appComposing = false, appCommittedText = "", appControlFocused = false;

function appControlRoute(request = {}) {
  const app = appById(activeApp), info = appPaintedInfo.get(activeApp);
  if (request.action === "resize" && app?.kind === "desktop" && app.hwnd && !appHost.hidden && !overview.active) {
    return { session: appSession, owner: app.owner, app: app.id, window: app.hwnd, surface: app.hwnd };
  }
  if (!appFrameReady() || !app || !info || appBlank.hidden === false || !appSessions.hidden || appPan) return null;
  return { session: appSession, owner: app.owner, app: app.id, window: app.hwnd, surface: info.surface || app.hwnd };
}

function sameAppRoute(a, b) {
  return !!a && !!b && ["session", "owner", "app", "window", "surface"].every(key => a[key] === b[key]);
}

function appInputMessage(message = "") {
  appInputNote.textContent = message ? "Input unavailable" : "";
  appInputNote.title = message;
  setHidden(appInputNote, !message);
}

function pumpAppControl() {
  if (appControlPending) return;
  let job;
  while ((job = appControlQueue.shift())) {
    if (job.cleanup || sameAppRoute(job.route, appControlRoute(job.request))) break;
  }
  if (!job) return;
  const requestId = "app-input-" + ++appSequence;
  appControlPending = { ...job, requestId, watchdog: setTimeout(() => {
    if (appControlPending?.requestId !== requestId) return;
    appControlPending = null;
    cancelAppInteraction();
    appInputMessage("App input timed out. Wait for the preview to reconnect and try again.");
    pumpAppControl();
  }, 5000) };
  send({ t: "appAction", session: job.route.session, owner: job.route.owner, requestId,
    appRequest: { ...job.request, app: job.route.app, window: job.route.window, surface: job.route.surface } });
}

function sendAppControl(request, route = appControlRoute(request), cleanup = false) {
  if (!route) return false;
  const last = appControlQueue.at(-1);
  if (!cleanup && last && sameAppRoute(last.route, route) &&
      ((request.action === "move" && last.request.action === "move") ||
       (request.action === "pointer" && request.phase === "move" && last.request.action === "pointer" && last.request.phase === "move"))) {
    last.request = request;
  } else if (!cleanup && request.action === "type" && last?.request.action === "type" && sameAppRoute(last.route, route) && last.request.text.length + request.text.length < 65536) {
    last.request.text += request.text;
  } else {
    appControlQueue.push({ request, route, cleanup });
  }
  pumpAppControl();
  appFrameInterval = appMotionInterval;
  clearTimeout(appFrameTimer); appFrameTimer = 0;
  scheduleAppFrame(0);
  return true;
}

function cancelAppInteraction() {
  appControlQueue = appControlQueue.filter(job => job.cleanup);
  const gesture = appGesture, route = appPressedRoute;
  appGesture = appPressedRoute = null;
  appLastClick = null;
  if (appPanGesture && appViewport.hasPointerCapture?.(appPanGesture.id)) appViewport.releasePointerCapture(appPanGesture.id);
  appPanGesture = null;
  appComposing = false;
  appCommittedText = appInput.value = "";
  if (gesture && appViewport.hasPointerCapture?.(gesture.id)) appViewport.releasePointerCapture(gesture.id);
  if (route) sendAppControl({ action: "pointer", phase: "cancel" }, route, true);
}

function appPoint(event, clamp = false) {
  const info = appPaintedInfo.get(activeApp), picture = appCanvas && !appCanvas.hidden ? appCanvas : appImage;
  if (!appControlRoute() || !info) return null;
  const r = picture.getBoundingClientRect();
  const width = info.nativeWidth || info.width, height = info.nativeHeight || info.height;
  if (!(r.width > 0 && r.height > 0 && width > 0 && height > 0)) return null;
  let x = (event.clientX - r.left) / r.width, y = (event.clientY - r.top) / r.height;
  if (!Number.isFinite(x) || !Number.isFinite(y) || !clamp && (x < 0 || x >= 1 || y < 0 || y >= 1)) return null;
  return { x: Math.max(0, Math.min(width - 1, Math.floor(x * width))), y: Math.max(0, Math.min(height - 1, Math.floor(y * height))) };
}

appViewport.addEventListener("focus", () => { if (appControlRoute()) appInput.focus({ preventScroll: true }); });
appViewport.addEventListener("focusin", () => {
  appControlFocused = true;
  setHidden(appCursor, true); setHidden(appCursorRipple, true);
});
appViewport.addEventListener("focusout", event => {
  if (appViewport.contains(event.relatedTarget)) return;
  appControlFocused = false;
  cancelAppInteraction();
  const cursor = appById(activeApp)?.cursor;
  if (cursor) updateAppCursor(cursor.x, cursor.y);
});
appViewport.addEventListener("pointerdown", event => {
  if (appPan && event.button === 0 && appPaintedInfo.has(activeApp)) {
    event.preventDefault(); event.stopPropagation();
    appPanGesture = { id: event.pointerId, x: event.clientX, y: event.clientY, left: appViewport.scrollLeft || 0, top: appViewport.scrollTop || 0 };
    appViewport.setPointerCapture?.(event.pointerId); return;
  }
  const point = appPoint(event), route = appControlRoute();
  if (!point || !route || appGesture || ![0, 1, 2].includes(event.button)) return;
  // PointerEvent.detail is zero in some WebView versions. Count successive
  // nearby presses locally so native double-click and title-bar maximize work.
  const double = event.detail >= 2 || appLastClick && sameAppRoute(appLastClick.route, route) &&
    appLastClick.button === event.button && Date.now() - appLastClick.time <= 500 &&
    Math.abs(event.clientX - appLastClick.x) <= 4 && Math.abs(event.clientY - appLastClick.y) <= 4;
  appLastClick = double ? null : { route, button: event.button, x: event.clientX, y: event.clientY, time: Date.now() };
  event.preventDefault(); event.stopPropagation();
  appPinnedApp = activeApp;
  appInput.focus({ preventScroll: true });
  appControlFocused = true;
  setHidden(appCursor, true); setHidden(appCursorRipple, true);
  appGesture = { id: event.pointerId, button: event.button, route };
  appPressedRoute = route;
  appViewport.setPointerCapture?.(event.pointerId);
  sendAppControl({ action: "pointer", phase: "down", button: ["left", "middle", "right"][event.button], clicks: double ? 2 : 1, ...point }, route);
});
appViewport.addEventListener("pointermove", event => {
  if (appGesture && appLastClick && (Math.abs(event.clientX - appLastClick.x) > 4 || Math.abs(event.clientY - appLastClick.y) > 4)) appLastClick = null;
  if (appPanGesture?.id === event.pointerId) {
    appViewport.scrollLeft = appPanGesture.left - (event.clientX - appPanGesture.x);
    appViewport.scrollTop = appPanGesture.top - (event.clientY - appPanGesture.y); return;
  }
  if (appGesture && event.pointerId !== appGesture.id) return;
  const point = appPoint(event, !!appGesture);
  if (!point) return;
  if (appGesture) sendAppControl({ action: "pointer", phase: "move", ...point }, appGesture.route);
  else sendAppControl({ action: "move", ...point });
});
appViewport.addEventListener("pointerup", event => {
  if (appPanGesture?.id === event.pointerId) {
    appPanGesture = null;
    if (appViewport.hasPointerCapture?.(event.pointerId)) appViewport.releasePointerCapture(event.pointerId);
    return;
  }
  const gesture = appGesture;
  if (!gesture || gesture.id !== event.pointerId || gesture.button !== event.button) return;
  event.preventDefault(); event.stopPropagation();
  const point = appPoint(event, true);
  appGesture = null;
  if (point) sendAppControl({ action: "pointer", phase: "up", ...point }, gesture.route);
  else cancelAppInteraction();
  if (appViewport.hasPointerCapture?.(event.pointerId)) appViewport.releasePointerCapture(event.pointerId);
});
for (const kind of ["pointercancel", "lostpointercapture"]) {
  appViewport.addEventListener(kind, event => {
    if (appPanGesture?.id === event.pointerId) appPanGesture = null;
    if (appGesture?.id === event.pointerId) cancelAppInteraction();
  });
}
appViewport.addEventListener("contextmenu", event => { if (appControlRoute()) event.preventDefault(); });
appViewport.addEventListener("wheel", event => {
  appLastClick = null;
  if (event.ctrlKey || event.metaKey) {
    event.preventDefault(); event.stopPropagation();
    if (event.deltaY) stepAppZoom(-event.deltaY, { x: event.clientX, y: event.clientY });
    return;
  }
  if (appPan) {
    event.preventDefault(); event.stopPropagation();
    appViewport.scrollLeft += event.deltaX || 0; appViewport.scrollTop += event.deltaY || 0; return;
  }
  const point = appPoint(event);
  if (!point) return;
  event.preventDefault(); event.stopPropagation();
  const unit = event.deltaMode === 1 ? 40 : event.deltaMode === 2 ? appViewport.getBoundingClientRect().height : 1;
  for (const [delta, horizontal] of [[event.deltaY, false], [event.deltaX, true]]) {
    const wheelDelta = Math.max(-12000, Math.min(12000, Math.round((delta || 0) * unit * (horizontal ? 1 : -1))));
    if (wheelDelta) sendAppControl({ action: "scroll", wheelDelta, ...(horizontal ? { key: "horizontal" } : {}), ...point });
  }
}, { passive: false });

appViewport.addEventListener("keydown", event => {
  event.stopPropagation();
  if (event.key === "F6" && !event.ctrlKey && !event.altKey && !event.metaKey) {
    event.preventDefault(); cancelAppInteraction();
    appTabsEl.querySelector(`[data-app-id="${activeApp}"]`)?.focus();
    return;
  }
  if (!appControlRoute()) { event.preventDefault(); return; }
  if (event.isComposing || appComposing || event.key === "Process" || event.key === "Dead") return;
  if (MODIFIER_KEYS.has(event.key)) return;
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "v") return;
  // Text goes through a real input so dead keys, IME and virtual keyboards work.
  if (event.key.length === 1 && (!event.ctrlKey && !event.altKey && !event.metaKey || event.getModifierState?.("AltGraph"))) return;
  event.preventDefault();
  const key = ({ ArrowLeft: "Left", ArrowRight: "Right", ArrowUp: "Up", ArrowDown: "Down", " ": "Space" })[event.key] || event.key;
  if (!/^(?:[a-z0-9]|Enter|Backspace|Tab|Escape|Space|Delete|Left|Right|Up|Down|Home|End|PageUp|PageDown|Insert|F(?:[1-9]|1[0-2]))$/i.test(key)) return;
  const desktopKey = appById(activeApp)?.kind === "desktop";
  sendAppControl({ action: "key", key: [event.ctrlKey || event.metaKey && !desktopKey ? "Ctrl" : "", event.metaKey && desktopKey ? "Win" : "", event.altKey ? "Alt" : "", event.shiftKey ? "Shift" : "", key].filter(Boolean).join("+") });
});
appInput.addEventListener("input", event => {
  event.stopPropagation();
  if (event.isComposing || appComposing) return;
  const text = appInput.value;
  appInput.value = "";
  if (appCommittedText && (text === appCommittedText || event.data === appCommittedText)) { appCommittedText = ""; return; }
  if (text) sendAppControl({ action: "type", text });
});
appViewport.addEventListener("compositionstart", () => { appComposing = true; });
appViewport.addEventListener("compositionend", event => {
  appComposing = false;
  const text = event.data || appInput.value;
  appInput.value = "";
  if (text) sendAppControl({ action: "type", text });
  appCommittedText = text;
  setTimeout(() => { appCommittedText = ""; }, 0);
});
appViewport.addEventListener("paste", event => {
  event.preventDefault(); event.stopPropagation();
  const text = event.clipboardData?.getData("text/plain") || "";
  if (text) sendAppControl({ action: "type", text });
});
window.addEventListener("blur", cancelAppInteraction);

function setAppStreamStatus(text) {
  if (appStreamStatus.textContent !== text) appStreamStatus.textContent = text;
  const status = text.toLowerCase();
  if (appStreamStatus.dataset.status !== status) appStreamStatus.dataset.status = status;
}

function syncAppPlayback() {
  const paused = !appPreviewEnabled;
  appPreviewBtn.setAttribute("aria-pressed", String(paused));
  appPreviewBtn.setAttribute("aria-label", paused ? "Resume preview" : "Pause preview");
  appPreviewBtn.title = paused ? "Resume preview" : "Pause preview";
  paint(appPreviewBtn, `<svg class="ui-icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" aria-hidden="true">${paused ? '<path d="m5 3 8 5-8 5Z"/>' : '<path d="M5.5 3v10M10.5 3v10"/>'}</svg>`);
  appHost.classList.toggle("preview-paused", paused);
  if (paused) {
    setAppStreamStatus("Paused");
    setHidden(appCursor, true);
    setHidden(appCursorRipple, true);
  }
}
syncAppPlayback();
appPreviewBtn.addEventListener("click", () => {
  cancelAppInteraction();
  appPreviewEnabled = !appPreviewEnabled;
  syncAppPlayback();
  resetAppDecode();
  appShown = "";
  if (!appPreviewEnabled) { stopAppPreview(); clearTimeout(appFrameTimer); appFrameTimer = 0; }
  else {
    setAppStreamStatus("Live");
    showAppFrame(appFrames.get(activeApp));
    scheduleAppFrame(0);
  }
});

function resetAppFrame() {
  clearTimeout(appFrameTimer);
  clearTimeout(appFrameWatchdog);
  appFrameTimer = appFrameWatchdog = 0;
  appFrameTab = appFrameRequest = "";
}

function clearAppPicture() {
  appLayoutKey = "";
  stopAppPreview();
  resetAppDecode();
  appBaseRevision = "";
  appLastChangedFrame = Date.now();
  appShown = "";
  if (appImage.getAttribute("src")) appImage.removeAttribute("src");
  if (appCtx) appCtx.clearRect(0, 0, appCanvas.width, appCanvas.height);
  setHidden(appCanvas || appImage, true);
  setHidden(appBlank, false);
  setHidden(appCursor, true);
  setHidden(appCursorRipple, true);
}

function syncAppSidebar(s) {
  const side = s.sidebar || {}, apps = side.appInstances || [];
  if (appSession !== (side.appSession || "")) {
    cancelAppInteraction();
    clearTimeout(appLibraryTimer); appLibraryTimer = 0;
    for (const job of appSessionRequests.values()) clearTimeout(job.timer);
    appSessionRequests.clear(); appViewPreferences.clear(); appThemeKeys.clear();
    appSavedList = []; appDeleteConfirm = ""; appPendingPin = null;
    appSessionMessage.textContent = ""; appSessionName.value = "";
    setHidden(appSessions, true); appSessionsBtn.setAttribute("aria-expanded", "false");
    appSession = side.appSession || "";
    activeApp = previousApp = appOwner = appPinnedApp = "";
    resetAppFrame();
    clearAppPicture();
    for (const cache of [appFrames, appFrameInfo, appPaintedInfo, appWindowIdentities, appPointerSequences]) cache.clear();
    appFrameInterval = 100;
  }
  setHidden(appHost, !(side.open && side.tab === "app"));
  const live = new Set(apps.map((app) => app.id));
  for (const cache of [appFrames, appFrameInfo, appPaintedInfo, appWindowIdentities, appPointerSequences]) {
    for (const id of cache.keys()) if (!live.has(id)) cache.delete(id);
  }
  for (const app of apps) {
    const identity = `${app.pid || 0}:${app.hwnd || 0}`, previous = appWindowIdentities.get(app.id);
    appWindowIdentities.set(app.id, identity);
    if (previous === undefined || previous === identity) continue;
    for (const cache of [appFrames, appFrameInfo, appPaintedInfo, appPointerSequences]) cache.delete(app.id);
    if (appFrameTab === app.id) resetAppFrame();
    if (activeApp === app.id) { clearAppPicture(); previousApp = ""; }
  }
  if (appOwner !== (side.appOwner || "")) {
    appOwner = side.appOwner || "";
    if (appPendingPin?.owner !== appOwner) appPinnedApp = "";
  }
  if (appPendingPin && (live.has(appPendingPin.id) || Date.now() >= appPendingPin.until)) appPendingPin = null;
  if (!live.has(appPinnedApp) && appPendingPin?.id !== appPinnedApp) appPinnedApp = "";
  const owned = apps.filter((app) => app.owner === (appOwner || focusedOwner()));
  const agentActive = owned.find((app) => app.active);
  const desktopView = agentActive?.desktopId && owned.find((app) => app.id === agentActive.desktopId && app.kind === "desktop");
  activeApp = (live.has(appPinnedApp) ? appPinnedApp : "") || desktopView?.id || agentActive?.id || owned[0]?.id || apps.find((app) => app.active)?.id || apps[0]?.id || "";
  if (previousApp !== activeApp) {
    cancelAppInteraction();
    resetAppFrame();
    clearAppPicture();
    appFrameInterval = 100;
    previousApp = activeApp;
    appZoom = appViewPreferences.get(activeApp)?.zoom || "fit";
    appStatsStart = appStatsFrames = 0;
    appFrameStats.textContent = "";
  }
  if (appHost.hidden) { stopAppPreview(); cancelAppInteraction(); clearTimeout(appFrameTimer); appFrameTimer = 0; return; }
  const selected = appById(activeApp);
  const desktopPreview = selected?.kind === "desktop";
  const themedDesktop = appDesktop();
  if (themedDesktop?.hwnd) {
    const palette = ["--bg", "--surface", "--text", "--dim", "--accent"].map(key => getComputedStyle(document.documentElement).getPropertyValue(key).trim());
    const themeKey = palette.join(":");
    if (palette.every(color => /^#[0-9a-f]{6}$/i.test(color)) && appThemeKeys.get(appSession + themedDesktop.id) !== themeKey) {
      appThemeKeys.set(appSession + themedDesktop.id, themeKey);
      send({ t: "appAction", session: appSession, owner: themedDesktop.owner, requestId: "app-theme-" + ++appSequence, appRequest: { action: "desktop-theme", app: themedDesktop.id, window: themedDesktop.hwnd, colors: palette } });
    }
  }
  setHidden(appToolbar, !activeApp);
  setHidden(appResolution, !desktopPreview);
  if (desktopPreview && selected.width && selected.height) appResolution.value = `${selected.width}x${selected.height}`;
  const storageLabel = appHost.querySelector("#app-storage-label");
  const storageError = [selected?.error, themedDesktop?.error].find(error => error?.startsWith("Session save failed:"));
  const storageText = storageError ? "Save failed" : selected?.sessionId ? "Auto-saved" : "Private workspace";
  if (storageLabel.textContent !== storageText) storageLabel.textContent = storageText;
  storageLabel.title = storageError || selected?.error || (selected?.sessionId ? "Files and app profiles are saved automatically. Unsaved document edits still need to be saved in the app." : "This standalone app uses temporary storage.");
  if (!appSessions.hidden) renderAppSessions();
  appViewport.setAttribute("aria-label", `Live ${desktopPreview ? "desktop" : "app"} preview. Click to interact; press F6 to return to Feather.`);
  appImage.alt = desktopPreview ? "Live view of the agent's desktop" : "Live view of the agent's app";
  const isolationTitle = "Separate apps and profiles on a private desktop, with regular Windows file and network access. " +
    (selected?.isolation?.clipboard ? "This app shares the Windows clipboard." : "Host clipboard access is blocked.");
  if (appIsolationLabel.title !== isolationTitle) appIsolationLabel.title = isolationTitle;
  setHidden(appTabsEl, apps.length === 0);
  setHidden(appPreviewBtn, !activeApp);
  setHidden(appStreamStatus, !activeApp);
  const agentLabel = selected?.label || "";
  if (appAgentLabel.textContent !== agentLabel) appAgentLabel.textContent = agentLabel;
  const agentTitle = selected?.closing ? "The agent is closing this app" : "Click the preview to interact. Press F6 to return to Feather.";
  if (appAgentLabel.title !== agentTitle) appAgentLabel.title = agentTitle;
  let returnTabFocus = false;
  for (const [id, button] of appTabNodes) if (!live.has(id)) {
    returnTabFocus ||= button === document.activeElement;
    retireListItem(button); appTabNodes.delete(id);
  }
  const tabPlacement = listPlacement(appTabsEl, animateListMove);
  let tabCursor = appTabsEl.firstElementChild;
  for (const app of apps) {
    let button = appTabNodes.get(app.id);
    if (!button) {
      button = document.createElement("button"); button.className = "app-tab";
      button.dataset.appId = app.id;
      button.innerHTML = `${chromeIcon("app")}<span class="app-tab-title"></span><span class="app-tab-closing" hidden>Closing</span>`;
      appTabNodes.set(app.id, button);
    }
    if (renderChanged(button, [app.title, app.name, app.label, app.closing, app.id === activeApp])) {
      button.classList.toggle("on", app.id === activeApp);
      button.setAttribute("aria-pressed", String(app.id === activeApp));
      button.title = [app.title || app.name || "App", app.label].filter(Boolean).join(" · ");
      button.querySelector(".app-tab-title").textContent = app.title || app.name || "App";
      setHidden(button.querySelector(".app-tab-closing"), !app.closing);
    }
    if (button !== tabCursor) tabPlacement.insert(button, tabCursor);
    tabCursor = button.nextElementSibling;
  }
  tabPlacement.finish();
  if (returnTabFocus) (appTabNodes.get(activeApp) || appSessionsBtn).focus({ preventScroll: true });
  if (!activeApp) {
    paint(appBlank, `<div class="app-empty-art" aria-hidden="true"><span class="app-empty-window app-empty-window-back"></span><span class="app-empty-window"><i></i>${chromeIcon("app")}</span><svg class="app-empty-pointer" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.4"><path d="M4 2 20 10l-8 3-4 8Z" stroke-linejoin="round"/></svg></div><h2>Your agent’s apps, live.</h2><p>Ask your agent to open a desktop or an app.<br>Click the preview to use it together.</p>`);
  } else if (!appFrames.has(activeApp) && !appBaseRevision) {
    paint(appBlank, `<span class="app-connecting-icon" aria-hidden="true">${chromeIcon("app")}</span><h2>${esc(selected?.title || selected?.name || "Opening app")}</h2><p>${appPreviewEnabled ? "Waiting for the live preview…" : "Preview paused"}</p>`);
    setAppStreamStatus(appPreviewEnabled ? "Connecting" : "Paused");
  } else if (!appShown) showAppFrame(appFrames.get(activeApp));
  const cursor = selected?.cursor;
  if (appPreviewEnabled && cursor && appPaintedInfo.has(activeApp) && appPointerSequences.get(activeApp) !== cursor.sequence) {
    appPointerSequences.set(activeApp, cursor.sequence);
    updateAppCursor(cursor.x, cursor.y, cursor.action === "click" ? "Agent click" : "Agent move", cursor.action === "click");
    if (!appFrameTab && !appDecodeJob) { clearTimeout(appFrameTimer); appFrameTimer = 0; scheduleAppFrame(0); }
  }
  scheduleAppFrame();
}

// Selecting a preview is local: it never changes the agent's active app.
appTabsEl.addEventListener("click", (event) => {
  const tab = event.target.closest("[data-app-id]");
  if (!tab || !appById(tab.dataset.appId)) return;
  appPinnedApp = tab.dataset.appId;
  appPendingPin = null;
  if (state) syncAppSidebar(state);
  scheduleAppFrame(0);
});
appBack.addEventListener("click", () => send({ t: "side", tab: appBack.dataset.sideTab }));

function appFrameReady() {
  return appPreviewEnabled && !overview.active && !workspaceModals.size && !appHost.hidden && !document.hidden && !!appById(activeApp);
}

// Modal input has priority over live previews and decorative camera movement.
// Track surfaces independently so closing one cannot restart work behind another.
function setWorkspaceModal(name, open) {
  const wasPaused = workspaceModals.size > 0;
  if (open) workspaceModals.add(name);
  else workspaceModals.delete(name);
  const paused = workspaceModals.size > 0;
  if (paused === wasPaused) return;
  if (paused) {
    overviewLoop = null;
    pauseSidebarPreviews();
  } else {
    resumeSidebarPreviews();
    overviewAnimate();
  }
}

function pauseSidebarPreviews() {
  stopAppPreview();
  cancelAppInteraction();
  cancelBrowserFrame();
  clearTimeout(appFrameTimer);
  appFrameTimer = 0;
  if (appDecodeJob) { resetAppDecode(); appShown = ""; }
}

function resumeSidebarPreviews() {
  if (browserFrameReady()) { scheduleBrowserResize(0); refreshBrowserPreview(); }
  if (appFrameReady()) { showAppFrame(appFrames.get(activeApp)); scheduleAppFrame(0); }
}

function scheduleAppFrame(delay = appFrameInterval) {
  if (!appFrameReady()) { stopAppPreview(); clearTimeout(appFrameTimer); appFrameTimer = 0; return; }
  if (useAppPreviewStream()) { ensureAppPreview(); return; }
  if (appFrameTimer || appFrameTab || appQueuedFrame) return;
  appFrameTimer = setTimeout(() => {
    appFrameTimer = 0;
    if (!appFrameReady() || appFrameTab || appQueuedFrame) return;
    const app = appById(activeApp);
    lastAppFrame = Date.now();
    appFrameTab = activeApp;
    appFrameRequest = "app-" + ++appSequence;
    send({ t: "appAction", session: appSession, requestId: appFrameRequest, owner: app.owner, appRequest: {
      action: "frame", app: app.id, ...(app.hwnd ? { window: app.hwnd } : {}),
      maxWidth: Math.min(appStreamOptions().cap, Math.max(320, Math.round((appStreamOptions().quality === 100 ? appPaintedInfo.get(activeApp)?.nativeWidth || 4096 : parseFloat(appCanvas.style.width) || appViewport.getBoundingClientRect().width) * (window.devicePixelRatio || 1)))),
      quality: appStreamOptions().quality, patches: !!appCtx, revision: appDecodeJob?.revision || appBaseRevision,
    } });
    appFrameWatchdog = setTimeout(() => { resetAppFrame(); scheduleAppFrame(); }, 6000);
  }, Math.max(0, delay - (Date.now() - lastAppFrame)));
}

function useAppPreviewStream() {
  return !state?.previewPolling && Date.now() >= appPreviewFallbackUntil &&
    typeof WebSocket === "function" && typeof Blob === "function" && typeof TextDecoder === "function" &&
    typeof URL === "function" && typeof URL.createObjectURL === "function" && !!window.location?.origin;
}

function appPreviewOptions() {
  const app = appById(activeApp), options = appStreamOptions();
  return { app: app.id, window: app.hwnd, quality: options.quality, patches: !!appCtx,
    maxWidth: Math.min(options.cap, Math.max(320, Math.round((options.quality === 100 ? appPaintedInfo.get(activeApp)?.nativeWidth || 4096 : parseFloat(appCanvas.style.width) || appViewport.getBoundingClientRect().width) * (window.devicePixelRatio || 1)))) };
}

function stopAppPreview() {
  const channel = appPreviewChannel;
  appPreviewChannel = null;
  if (!channel) return;
  clearTimeout(channel.timer);
  if (channel.socket) channel.socket.close();
  resetAppDecode();
  appBaseRevision = appShown = "";
}

function failAppPreview(channel) {
  if (appPreviewChannel !== channel) return;
  stopAppPreview();
  appPreviewFallbackUntil = Date.now() + 3000;
  setAppStreamStatus("Reconnecting");
  scheduleAppFrame(0);
}

function ensureAppPreview() {
  const options = appPreviewOptions(), app = appById(activeApp);
  const key = JSON.stringify([appSession, app.owner, options]);
  if (appPreviewChannel?.key === key) return;
  stopAppPreview(); resetAppFrame(); resetAppDecode();
  appBaseRevision = appShown = "";
  appFrames.delete(activeApp); appFrameInfo.delete(activeApp);
  const channel = { key, app: app.id, owner: app.owner, session: appSession, sequence: 0,
    requestId: "app-preview-" + ++appSequence, timer: 0, socket: null };
  appPreviewChannel = channel;
  channel.timer = setTimeout(() => failAppPreview(channel), 6000);
  send({ t: "appAction", session: appSession, owner: app.owner, requestId: channel.requestId,
    origin: window.location.origin, appRequest: { ...options, action: "preview" } });
}

function openAppPreview(channel, endpoint) {
  try {
    const address = new URL(endpoint?.url);
    if (address.protocol !== "ws:" || address.hostname !== "127.0.0.1" ||
        !/^\/preview\/[0-9a-f]{64}$/.test(address.pathname) || address.search || address.hash || address.username || address.password) throw new Error("Invalid preview endpoint");
    const socket = new WebSocket(address.href);
    channel.socket = socket; socket.binaryType = "arraybuffer";
    socket.onopen = () => { if (appPreviewChannel === channel) clearTimeout(channel.timer); };
    socket.onclose = socket.onerror = () => failAppPreview(channel);
    socket.onmessage = (event) => {
      if (appPreviewChannel !== channel || appSession !== channel.session || activeApp !== channel.app || !appFrameReady()) return;
      let release = () => {};
      try {
        const bytes = new Uint8Array(event.data), view = new DataView(bytes.buffer);
        if (bytes.length < 4 || bytes.length > 64 * 1024 * 1024) throw new Error("Invalid preview packet");
        const size = view.getUint32(0);
        if (!size || size > 65536 || size + 4 > bytes.length) throw new Error("Invalid preview header");
        const packet = JSON.parse(new TextDecoder().decode(bytes.subarray(4, size + 4))), frame = packet.frame;
        if (packet.sequence !== channel.sequence + 1 || !frame?.revision ||
            ![frame.width, frame.height, frame.nativeWidth, frame.nativeHeight].every(n => Number.isInteger(n) && n > 0 && n <= 4096)) throw new Error("Invalid preview frame");
        channel.sequence = packet.sequence;
        const acknowledge = () => {
          if (appPreviewChannel === channel && socket.readyState === WebSocket.OPEN)
            socket.send(JSON.stringify({ sequence: packet.sequence, revision: frame.revision }));
        };
        let released = false, src = "", blob = null;
        if (!frame.unchanged) {
          if (!['image/png', 'image/jpeg'].includes(packet.mime) || bytes.length === size + 4) throw new Error("Missing preview pixels");
          blob = new Blob([bytes.subarray(size + 4)], { type: packet.mime });
          src = URL.createObjectURL(blob);
        }
        const delivery = { release: () => { if (src && !released) { released = true; URL.revokeObjectURL(src); } },
          onPaint: acknowledge, onError: () => failAppPreview(channel), imageKey: packet.imageKey || "", blob };
        release = delivery.release;
        appFrameTab = channel.app; appFrameRequest = channel.requestId + "-" + packet.sequence;
        lastAppFrame = Date.now();
        receiveAppFrame({ session: channel.session, app: channel.app, action: "frame", requestId: appFrameRequest,
          value: { ...frame, data: src } }, delivery);
      } catch { release(); failAppPreview(channel); }
    };
  } catch { failAppPreview(channel); }
}

function resetAppDecode(discardQueued = true) {
  if (appDecodeJob) { clearTimeout(appDecodeJob.watchdog); appDecodeJob.delivery?.release(); }
  appDecodeJob = null;
  if (discardQueued) { appQueuedFrame?.delivery?.release(); appQueuedFrame = null; }
}

function showAppFrame(src, frameInfo = appFrameInfo.get(activeApp), patch = null, delivery = null) {
  if (!src || !appFrameReady()) { delivery?.release(); return; }
  // Capture may run one frame ahead of decoding. Keep one bounded reply and
  // paint in revision order; a failed decode discards the dependent reply.
  if (appDecodeJob) { appQueuedFrame = { src, frameInfo, patch, delivery }; return; }
  if (!patch && (src === appShown || appShown && delivery?.imageKey && delivery.imageKey === appPaintedInfo.get(activeApp)?.imageKey)) {
    // JPEG can encode two slightly different captures to identical bytes.
    // The pixels are already correct, but acknowledge the newer revision.
    if (!appDecodeJob) {
      if (appPaintedInfo.get(activeApp)?.surface !== frameInfo?.surface) cancelAppInteraction();
      appPaintedInfo.set(activeApp, frameInfo);
      appBaseRevision = frameInfo?.revision || "";
    }
    delivery?.release(); delivery?.onPaint();
    updateAppFrameStats(false);
    return;
  }
  // A patch is only useful against the exact pixels currently on this canvas.
  if (patch && (!appCtx || !patch.baseRevision || patch.baseRevision !== appBaseRevision)) {
    appBaseRevision = "";
    delivery?.release(); delivery?.onError();
    scheduleAppFrame(0);
    return;
  }
  appShown = src;
  const shownApp = activeApp, shownSession = appSession, shownInfo = frameInfo;
  const temp = new Image();
  temp.decoding = "async";
  resetAppDecode();
  const job = { started: Date.now(), watchdog: 0, revision: shownInfo?.revision || "", delivery };
  appDecodeJob = job;
  const paintDecoded = image => {
    if (appDecodeJob !== job || appShown !== src || activeApp !== shownApp || appSession !== shownSession) return;
    const decodedWidth = image.naturalWidth ?? image.width, decodedHeight = image.naturalHeight ?? image.height;
    if (decodedWidth <= 0 || decodedHeight <= 0) { temp.onerror(); return; }
    let rectangles = null;
    if (patch) {
      rectangles = patch.rects || [{ ...patch, sourceX: 0, sourceY: 0 }];
      if (appBaseRevision !== patch.baseRevision ||
          !Array.isArray(rectangles) || rectangles.length < 1 || rectangles.length > 128 ||
          shownInfo?.width !== appCanvas.width || shownInfo?.height !== appCanvas.height ||
          (!patch.rects && (patch.width !== decodedWidth || patch.height !== decodedHeight)) ||
          rectangles.some(r => ![r.x, r.y, r.width, r.height, r.sourceX, r.sourceY].every(Number.isInteger) ||
            r.x < 0 || r.y < 0 || r.sourceX < 0 || r.sourceY < 0 || r.width <= 0 || r.height <= 0 ||
            r.x + r.width > appCanvas.width || r.y + r.height > appCanvas.height ||
            r.sourceX + r.width > decodedWidth || r.sourceY + r.height > decodedHeight)) { temp.onerror(); return; }
    }
    resetAppDecode(false);
    if (appPaintedInfo.get(shownApp)?.surface !== shownInfo?.surface) cancelAppInteraction();
    appPaintedInfo.set(shownApp, shownInfo);
    if (appCanvas && appCtx) {
      if (!patch) {
        if (appCanvas.width !== decodedWidth) appCanvas.width = decodedWidth;
        if (appCanvas.height !== decodedHeight) appCanvas.height = decodedHeight;
      }
      if (rectangles) {
        for (const r of rectangles) appCtx.drawImage(image, r.sourceX, r.sourceY, r.width, r.height, r.x, r.y, r.width, r.height);
      } else appCtx.drawImage(image, 0, 0);
      setHidden(appCanvas, false);
      setHidden(appImage, true);
    } else {
      if (appImage.getAttribute("src") !== src) appImage.src = src;
      setHidden(appImage, false);
    }
    appBaseRevision = shownInfo?.revision || "";
    delivery?.onPaint();
    syncAppZoom(false);
    const decodeMs = Math.max(0, Date.now() - job.started);
    appFrameInterval = Math.max(1000 / appStreamOptions().fps, Math.ceil(appWorkMs * 1.15 + Math.min(32, decodeMs)));
    updateAppFrameStats(true);
    setHidden(appBlank, true);
    const cursor = appById(activeApp)?.cursor;
    if (cursor) updateAppCursor(cursor.x, cursor.y);
    setAppStreamStatus("Live");
    appStreamStatus.title += ` · decode and paint: ${Math.round(decodeMs)} ms`;
    const queued = appQueuedFrame;
    appQueuedFrame = null;
    if (queued) showAppFrame(queued.src, queued.frameInfo, queued.patch, queued.delivery);
    scheduleAppFrame();
  };
  temp.onload = () => paintDecoded(temp);
  temp.onerror = () => {
    if (appDecodeJob !== job || appShown !== src || activeApp !== shownApp || appSession !== shownSession) return;
    resetAppDecode();
    appBaseRevision = "";
    appShown = "";
    appFrames.delete(shownApp);
    appFrameInfo.delete(shownApp);
    setAppStreamStatus("Reconnecting");
    delivery?.onError();
    scheduleAppFrame(200);
  };
  job.watchdog = setTimeout(() => temp.onerror(), 6000);
  if (delivery?.blob && appCtx && typeof createImageBitmap === "function") {
    createImageBitmap(delivery.blob).then(bitmap => {
      try { paintDecoded(bitmap); }
      finally { bitmap.close(); }
    }, () => {
      // Some runtimes expose the API without supporting every image codec.
      if (appDecodeJob === job) temp.src = src;
    });
  } else temp.src = src;
  scheduleAppFrame();
}

function updateAppFrameStats(painted) {
  if (painted) appStatsFrames++;
  if (!appStatsStart) appStatsStart = Date.now();
  const elapsed = Date.now() - appStatsStart;
  if (elapsed < 1000) return;
  appFrameStats.textContent = appStatsFrames ? `${Math.round(appStatsFrames * 1000 / elapsed)} fps · ${Math.round(appLastLatency)} ms` : `Idle · ${Math.round(appLastLatency)} ms`;
  const info = appPaintedInfo.get(activeApp);
  if (info) appFrameStats.title = `${info.nativeWidth} × ${info.nativeHeight} desktop · ${info.width} × ${info.height} stream · measured changed frames and ${appPreviewChannel ? "capture time" : "request latency"}`;
  appStatsStart = Date.now(); appStatsFrames = 0;
}

function updateAppCursor(nativeX, nativeY, label = "", triggerRipple = false) {
  if (!appPreviewEnabled || !activeApp || appHost.hidden) return;
  if (appControlFocused || appPan) { setHidden(appCursor, true); setHidden(appCursorRipple, true); return; }
  const target = appCanvas && !appCanvas.hidden ? appCanvas : appImage;
  const bounds = target.getBoundingClientRect(), view = appViewport.getBoundingClientRect();
  const info = appPaintedInfo.get(activeApp);
  if (info?.surface && appById(activeApp)?.cursor?.surface !== info.surface) {
    // A modal has its own native coordinate space. Keep the last root/dialog
    // pointer hidden until it belongs to the surface actually on the canvas.
    setHidden(appCursor, true);
    setHidden(appCursorRipple, true);
    return;
  }
  if (!info || bounds.width <= 0 || bounds.height <= 0) return;
  const nativeWidth = info.nativeWidth || info.width, nativeHeight = info.nativeHeight || info.height;
  if (!nativeWidth || !nativeHeight) return;
  const x = bounds.left - view.left + (appViewport.scrollLeft || 0) + nativeX * bounds.width / nativeWidth;
  const y = bounds.top - view.top + (appViewport.scrollTop || 0) + nativeY * bounds.height / nativeHeight;
  appCursor.style.transform = `translate(${Math.round(x)}px, ${Math.round(y)}px)`;
  setHidden(appCursor, false);
  if (label) {
    appCursorBadge.textContent = label;
    setHidden(appCursorBadge, false);
    clearTimeout(appCursorBadgeTimer);
    appCursorBadgeTimer = setTimeout(() => setHidden(appCursorBadge, true), 1400);
  }
  if (triggerRipple && !prefersReducedMotion()) {
    appCursorRipple.style.left = x + "px";
    appCursorRipple.style.top = y + "px";
    appCursorRipple.classList.remove("active");
    void appCursorRipple.offsetWidth;
    appCursorRipple.classList.add("active");
    setHidden(appCursorRipple, false);
  }
}

new ResizeObserver(() => {
  const cursor = appById(activeApp)?.cursor;
  if (cursor && !appHost.hidden) updateAppCursor(cursor.x, cursor.y);
}).observe(appCanvas || appImage);
let appResizeFrame = 0;
new ResizeObserver(() => {
  if (appHost.hidden || appResizeFrame) return;
  // Zoom can add/remove scrollbars and change the observed viewport itself.
  // Apply layout on the next frame so ResizeObserver can finish delivering.
  appResizeFrame = requestAnimationFrame(() => {
    appResizeFrame = 0;
    if (!appHost.hidden) syncAppZoom();
  });
}).observe(appViewport);

Events.On("feather:app", (event) => {
  const data = payload(event);
  if (data?.action === "preview") {
    const channel = appPreviewChannel;
    if (channel && data.requestId === channel.requestId && data.session === channel.session && data.app === channel.app) {
      if (data.error) failAppPreview(channel); else openAppPreview(channel, data.value);
    }
    return;
  }
  if (data && appSessionRequests.has(data.requestId)) {
    const job = appSessionRequests.get(data.requestId);
    clearTimeout(job.timer); appSessionRequests.delete(data.requestId);
    if (data.session !== appSession || job.session !== appSession) return;
    renderAppSessions();
    if (data.error) appSessionMessage.textContent = data.error;
    else if (job.request.action === "sessions") {
      appSavedList = Array.isArray(data.value) ? data.value : []; renderAppSessions();
      if (!appSessionMessage.textContent) appSessionMessage.textContent = "Save documents inside the app. Closing a desktop keeps its saved files and profiles.";
      clearTimeout(appLibraryTimer);
      if (!appSessions.hidden && !appHost.hidden && !document.hidden) appLibraryTimer = setTimeout(() => appSessionRequest({ action: "sessions" }), 2000);
    } else {
      const inst = data.value?.instance || (data.value?.kind === "desktop" ? data.value : null);
      if (inst) {
        appPinnedApp = inst.id;
        appPendingPin = { id: inst.id, owner: inst.owner || job.owner, until: Date.now() + 10000 };
        if (data.value?.errors?.length) appSessionMessage.textContent = "Desktop opened. " + data.value.errors.join(" · ");
        else { appSessionMessage.textContent = ""; showAppSessions(false); }
      } else {
        appSessionMessage.textContent = job.request.action === "close" ? "Closing apps… resolve any save dialog in the preview." : "Saved.";
        if (job.request.action === "close") showAppSessions(false);
      }
      appSessionRequest({ action: "sessions" });
    }
    return;
  }
  if (data && appControlPending && data.requestId === appControlPending.requestId && data.session === appControlPending.route.session && data.app === appControlPending.route.app) {
    const job = appControlPending;
    clearTimeout(job.watchdog);
    appControlPending = null;
    if (data.error) {
      cancelAppInteraction();
      if (sameAppRoute(job.route, appControlRoute(job.request))) appInputMessage(data.error);
    } else {
      if (job.request.action === "pointer" && ["up", "cancel"].includes(job.request.phase) && sameAppRoute(job.route, appPressedRoute)) appPressedRoute = null;
      if (sameAppRoute(job.route, appControlRoute(job.request))) appInputMessage();
    }
    pumpAppControl();
    if (sameAppRoute(job.route, appControlRoute(job.request))) { clearTimeout(appFrameTimer); appFrameTimer = 0; scheduleAppFrame(0); }
    return;
  }
  receiveAppFrame(data);
});

function receiveAppFrame(data, delivery = null) {
  if (!data || data.session !== appSession || data.action !== "frame" || data.requestId !== appFrameRequest || data.app !== appFrameTab) { delivery?.release(); return; }
  const elapsed = Math.max(0, delivery ? data.value?.captureMs || 0 : Date.now() - lastAppFrame);
  appLastLatency = elapsed;
  resetAppFrame();
  if (!data.error) {
    setAppStreamStatus(appPreviewEnabled ? "Live" : "Paused");
    appStreamStatus.title = delivery ? `Capture: ${Math.round(elapsed)} ms${data.value?.sourceMs > 0 ? ` · app render: ${Math.round(data.value.sourceMs)} ms · image age: ${Math.round(data.value.sourceAgeMs)} ms` : ""}` : `Preview round trip: ${Math.round(elapsed)} ms · capture: ${Math.round(data.value?.captureMs || 0)} ms`;
  } else {
    setAppStreamStatus(appPreviewEnabled ? "Reconnecting" : "Paused");
    appStreamStatus.title = "Waiting for the agent's app to become available";
  }
  if (!data.error && data.value?.unchanged) {
    delivery?.onPaint();
    updateAppFrameStats(false);
    if (!appFrames.has(data.app)) appFrameInfo.delete(data.app);
    // A capture between two animation ticks is not an idle desktop. Retain
    // motion pacing through brief duplicate frames before backing off.
    appFrameInterval = Date.now() - appLastChangedFrame < 500
      ? 1000 / appStreamOptions().fps
      : Math.min(1000, Math.round(appFrameInterval * 1.4) + 16);
    if (appFrameInterval >= 1000) appFrameStats.textContent = "Idle · " + Math.round(elapsed) + " ms";
  } else if (!data.error && data.value?.data && appById(data.app)) {
    appLastChangedFrame = Date.now();
    // Keep headroom above 60 FPS for capture/encoding and the last paint.
    // Start-to-start pacing includes transport; one dependent reply may wait
    // for decoding so that capture and paint overlap without building a backlog.
    appWorkMs = Math.max(0, data.value.workMs ?? data.value.captureMs ?? 0);
    appFrameInterval = Math.max(1000 / appStreamOptions().fps, Math.ceil(appWorkMs * 1.15));
    const src = delivery || data.value.data.startsWith("data:") ? data.value.data : "data:image/jpeg;base64," + data.value.data;
    const info = { width: data.value.width, height: data.value.height, nativeWidth: data.value.nativeWidth, nativeHeight: data.value.nativeHeight, revision: data.value.revision, surface: data.value.surface, imageKey: delivery?.imageKey || "" };
    if (delivery || data.value.patch || data.value.atlas) {
      // Never cache a patch as a complete image. Returning to a tab requests a
      // full frame if its canvas was cleared, without retaining image chains.
      appFrames.delete(data.app);
      appFrameInfo.delete(data.app);
    } else {
      appFrameInfo.set(data.app, info);
      appFrames.set(data.app, src);
    }
    if (data.app === activeApp) showAppFrame(src, info, data.value.patch || data.value.atlas, delivery);
  }
  if (data.error) appFrameInterval = Math.min(3000, Math.max(400, appFrameInterval * 2));
  scheduleAppFrame();
}

document.addEventListener("visibilitychange", () => {
  if (document.hidden) cancelAppInteraction();
  if (document.hidden) cancelBrowserFrame();
  scheduleBrowserFrame();
  scheduleAppFrame();
  if (!document.hidden) scheduleBrowserResize(0);
});

cards.addEventListener("click", (event) => {
  if (overview.active) return;
  if (event.detail !== 0) return;
  const trigger = event.target.closest(".tile-menu-trigger");
  if (trigger) openTileMenu(Number(trigger.dataset.menu), trigger);
  else {
    const tool = event.target.closest(".tool[data-tile][data-do]");
    if (tool) send({ t: "tile", id: Number(tool.dataset.tile), do: tool.dataset.do });
  }
});

// Clicking an address bar means "I am about to type a different address", the
// same as it does in every other browser.
browserAddress.addEventListener("focus", () => browserAddress.select());
browserAddress.addEventListener("mouseup", (e) => e.preventDefault());

browserHost.querySelector("#browser-address").addEventListener("submit", (e) => {
  e.preventDefault();
  navigateBrowser();
});
browserAddress.addEventListener("keydown", (e) => {
  if (e.key !== "Enter") return;
  e.preventDefault();
  e.stopPropagation();
  navigateBrowser();
});
function navigateBrowser() {
  browserSend({ action: "open", url: browserAddress.value.trim() });
}

function selectBrowserTab(id) {
  if (!tabById(id)) return;
  cancelBrowserNote();
  activeTab = id;
  browserSizes.delete(activeTab);
  const saved = browserFrames.get(activeTab);
  if (saved) showBrowserFrame(saved);
  scheduleBrowserResize(0);
  if (state) syncBrowserSidebar(state);
  refreshBrowserPreview();
}

function closeBrowserTab(id) {
  if (!tabById(id)) return;
  if (frameTab === id || activeTab === id) cancelBrowserFrame();
  for (const [requestId, interaction] of browserInteractions) if (interaction.tab === id) browserInteractions.delete(requestId);
  browserFrames.delete(id);
  browserSizes.delete(id);
  browserSend({ action: "close" }, id);
}

browserTabsEl.addEventListener("mousedown", event => { if (event.button === 1) event.preventDefault(); });
browserTabsEl.addEventListener("auxclick", event => {
  const tab = event.target.closest(".web-tab")?.querySelector("[data-tab-id]");
  if (event.button !== 1 || !tab) return;
  event.preventDefault(); closeBrowserTab(tab.dataset.tabId);
});
browserTabsEl.addEventListener("keydown", event => {
  const current = event.target.closest("[data-tab-id]");
  if (!current || !["ArrowLeft", "ArrowRight", "Home", "End", "Delete"].includes(event.key)) return;
  event.preventDefault(); event.stopPropagation();
  if (event.key === "Delete") { closeBrowserTab(current.dataset.tabId); return; }
  const tabs = [...browserTabsEl.querySelectorAll("[data-tab-id]")], index = tabs.indexOf(current);
  const next = event.key === "Home" ? 0 : event.key === "End" ? tabs.length - 1 :
    (index + (event.key === "ArrowRight" ? 1 : -1) + tabs.length) % tabs.length;
  selectBrowserTab(tabs[next].dataset.tabId);
  tabs[next].focus({ preventScroll: true });
  tabs[next].scrollIntoView({ block: "nearest", inline: "nearest" });
});

browserHost.addEventListener("click", (e) => {
  const face = e.target.closest("[data-side-tab]");
  if (face) {
    send({ t: "side", tab: face.dataset.sideTab });
    return;
  }
  // Looking at a page is not the same as driving it: the chip moves the view,
  // and leaves whichever instance the agent made current alone.
  const chip = e.target.closest("[data-tab-id]");
  if (chip) {
    selectBrowserTab(chip.dataset.tabId);
    return;
  }
  const close = e.target.closest("[data-close-tab]");
  if (close) {
    closeBrowserTab(close.dataset.closeTab);
    return;
  }
  if (e.target.closest("[data-browser-new]")) {
    browserSend({ action: "new", url: "about:blank" }, "");
    return;
  }
  if (e.target.closest("#browser-add-note") || e.target.closest("#browser-empty-annotate")) {
    setAnnotationMode(annotationMode === "element" ? "" : "element");
    return;
  }
  if (e.target.closest("#browser-draw-note")) {
    setAnnotationMode(annotationMode === "region" ? "" : "region");
    return;
  }
  if (e.target.closest("#browser-notes-toggle")) {
    setHidden(browserNotesPanel, !browserNotesPanel.hidden);
    browserHost.querySelector("#browser-notes-toggle").setAttribute("aria-expanded", String(!browserNotesPanel.hidden));
    return;
  }
  if (e.target.closest("#browser-notes-close")) {
    setHidden(browserNotesPanel, true);
    browserHost.querySelector("#browser-notes-toggle").setAttribute("aria-expanded", "false");
    return;
  }
  const pin = e.target.closest("[data-note-id]");
  if (pin) {
    const note = tabById(activeTab)?.notes?.find((n) => n.id === pin.dataset.noteId);
    if (note) {
      const tab = tabById(activeTab);
      editBrowserNote({ ...note, tab: activeTab, x: note.x - (tab.scrollX || 0), y: note.y - (tab.scrollY || 0) }, note.text);
    }
    return;
  }
  if (e.target.closest("#browser-more")) {
    setHidden(browserActions, !browserActions.hidden);
    browserHost.querySelector("#browser-more").setAttribute("aria-expanded", String(!browserActions.hidden));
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
  const width = browserImage.naturalWidth || tabById(activeTab)?.width || box.width;
  const height = browserImage.naturalHeight || tabById(activeTab)?.height || box.height;
  return {
    x: Math.max(0, Math.min(width, ((e.clientX - box.left) * width) / box.width)),
    y: Math.max(0, Math.min(height, ((e.clientY - box.top) * height) / box.height)),
  };
}

function browserPageContext() {
  const tab = tabById(activeTab);
  return { url: tab?.url, width: tab?.width, height: tab?.height, scrollX: tab?.scrollX || 0, scrollY: tab?.scrollY || 0 };
}

function resetBrowserPick() {
  clearTimeout(pickTimer);
  clearTimeout(pickWatchdog);
  pickTimer = pickWatchdog = 0;
  pickRequest = "";
  pendingPick = null;
  pickCommit = false;
}

function setAnnotationMode(mode) {
  if (mode && (!activeTab || browserImage.hidden)) return;
  cancelBrowserNote();
  annotationMode = mode;
  browserViewport.classList.toggle("annotating", !!mode);
  browserViewport.classList.toggle("drawing", mode === "region");
  browserHost.querySelector("#browser-add-note").setAttribute("aria-pressed", String(mode === "element"));
  browserHost.querySelector("#browser-draw-note").setAttribute("aria-pressed", String(mode === "region"));
  browserHost.querySelector("#browser-note-instruction").textContent = mode === "region" ? "Drag to draw a rectangle" : "Select an element, or drag to mark an area";
  setHidden(browserNoteHint, !mode);
  setHidden(browserNotesPanel, true);
  browserHost.querySelector("#browser-notes-toggle").setAttribute("aria-expanded", "false");
  if (mode) browserViewport.focus();
}

function cancelBrowserNote() {
  const drag = selectionDrag;
  selectionDrag = null;
  if (drag && browserImage.hasPointerCapture?.(drag.id)) browserImage.releasePointerCapture(drag.id);
  annotationMode = "";
  editingNote = null;
  noteRequest = "";
  selectionTarget = null;
  resetBrowserPick();
  setHidden(browserNoteEditor, true);
  setHidden(browserNoteHint, true);
  setHidden(browserSelection, true);
  browserViewport.classList.remove("annotating", "drawing");
  browserHost.querySelector("#browser-add-note").setAttribute("aria-pressed", "false");
  browserHost.querySelector("#browser-draw-note").setAttribute("aria-pressed", "false");
}

function selectionLabel(note) {
  if (note.kind === "element") return note.tag + (note.elementText ? " · " + note.elementText.slice(0, 55) : "");
  if (note.kind === "region") return "Area · " + Math.round(note.boxWidth) + " × " + Math.round(note.boxHeight);
  return "Page note";
}

function showBrowserSelection(target) {
  selectionTarget = target;
  setHidden(browserSelection, !target);
  if (!target) return;
  const box = browserImage.getBoundingClientRect();
  const tab = tabById(activeTab);
  const sx = box.width / (tab?.width || 1), sy = box.height / (tab?.height || 1);
  setStyle(browserSelection, "left", px(Math.max(0, target.x * sx)));
  setStyle(browserSelection, "top", px(Math.max(0, target.y * sy)));
  setStyle(browserSelection, "width", px(Math.max(1, Math.min(box.width - Math.max(0, target.x * sx), (target.boxWidth || 1) * sx + Math.min(0, target.x * sx)))));
  setStyle(browserSelection, "height", px(Math.max(1, Math.min(box.height - Math.max(0, target.y * sy), (target.boxHeight || 1) * sy + Math.min(0, target.y * sy)))));
  browserSelection.classList.toggle("label-inside", target.y * sy < 28);
  browserHost.querySelector("#browser-selection-label").textContent = selectionLabel(target);
}

function requestBrowserPick(point, commit = false) {
  if (annotationMode !== "element") return;
  pendingPick = { point, commit };
  if (pickRequest) return;
  clearTimeout(pickTimer);
  pickTimer = setTimeout(sendBrowserPick, commit ? 0 : 75);
}

function sendBrowserPick() {
  pickTimer = 0;
  if (!pendingPick || annotationMode !== "element") return;
  const { point, commit } = pendingPick;
  pendingPick = null;
  pickCommit = commit;
  pickRequest = browserSend({ action: "pick", ...point, ...browserPageContext() });
  pickWatchdog = setTimeout(() => {
    const committed = pickCommit;
    resetBrowserPick();
    showBrowserSelection(null);
    if (committed) browserFeedback("Selection timed out. Try again or draw an area.");
  }, 3000);
}

function receiveBrowserPick(data) {
  if (data.requestId !== pickRequest || data.tab !== activeTab || annotationMode !== "element") return;
  clearTimeout(pickWatchdog);
  pickWatchdog = 0;
  pickRequest = "";
  if (pendingPick) { sendBrowserPick(); return; }
  const target = data.value;
  const page = browserPageContext();
  const valid = !data.error && target?.selector && target.url === page.url && target.width === page.width && target.height === page.height && Math.abs(target.scrollX - page.scrollX) < 2 && Math.abs(target.scrollY - page.scrollY) < 2;
  showBrowserSelection(valid ? target : null);
  if (pickCommit && valid) editBrowserNote({ ...target, tab: activeTab });
  else if (pickCommit) browserFeedback("Couldn’t select that element. Drag to mark an area.");
  pickCommit = false;
}

function editBrowserNote(note, text = "") {
  const returnMode = annotationMode;
  cancelBrowserNote();
  editingNote = { ...note, returnMode };
  setHidden(browserNotesPanel, true);
  browserHost.querySelector("#browser-notes-toggle").setAttribute("aria-expanded", "false");
  browserNoteText.value = text;
  setHidden(browserNoteEditor, false);
  setHidden(browserHost.querySelector("#browser-note-delete"), !note.id);
  setHidden(browserHost.querySelector("#browser-note-error"), true);
  browserHost.querySelector("#browser-note-save").disabled = false;
  browserHost.querySelector("#browser-note-target").textContent = selectionLabel(note);
  browserHost.querySelector("#browser-note-target").title = note.selector || note.url || "";
  browserHost.querySelector("#browser-note-recipient").textContent = "For " + (tabById(activeTab)?.label || "your agent");
  if (!note.missing && note.url === tabById(activeTab)?.url && note.width === tabById(activeTab)?.width && note.boxWidth) showBrowserSelection(note);
  positionBrowserEditor(note);
  browserNoteText.focus();
}

function positionBrowserEditor(note) {
  const box = browserViewport.getBoundingClientRect();
  const tab = tabById(activeTab);
  const width = Math.min(330, box.width - 24);
  const sx = box.width / (tab?.width || 1), sy = box.height / (tab?.height || 1);
  const right = (note.x + (note.boxWidth || 0)) * sx + 14;
  let left = right + width < box.width - 12 ? right : Math.max(12, note.x * sx);
  let top = right + width < box.width - 12 ? note.y * sy : (note.y + (note.boxHeight || 0)) * sy + 14;
  const height = browserNoteEditor.getBoundingClientRect().height;
  if (top + height > box.height - 12) top = Math.max(12, note.y * sy - height - 14);
  setStyle(browserNoteEditor, "width", px(width));
  setStyle(browserNoteEditor, "left", px(Math.max(12, Math.min(left, box.width - width - 12))));
  setStyle(browserNoteEditor, "top", px(Math.max(12, Math.min(top, box.height - height - 12))));
}

function browserFeedback(text) {
  const feedback = browserHost.querySelector("#browser-feedback");
  feedback.textContent = text;
  setHidden(feedback, false);
  clearTimeout(feedbackTimer);
  feedbackTimer = setTimeout(() => setHidden(feedback, true), 3000);
}

function renderBrowserNotes() {
  const tab = tabById(activeTab);
  const notes = tab?.notes || [];
  const inputs = [activeTab, tab?.open, tab?.url, tab?.width, tab?.height, tab?.scrollX, tab?.scrollY, notes.length];
  for (const n of notes) inputs.push(n.id, n.text, n.url, n.missing, n.width, n.height,
    n.x, n.y, n.boxWidth, n.boxHeight, n.kind, n.tag, n.elementText);
  if (!renderChanged(browserNotesList, inputs)) return;
  const count = browserHost.querySelector("#browser-note-count");
  count.textContent = String(notes.length);
  setHidden(count, notes.length === 0);
  browserHost.querySelector("#browser-add-note").disabled = !tab?.open;
  browserHost.querySelector("#browser-draw-note").disabled = !tab?.open;
  paint(browserNotesList, notes.length ? notes.map((n) => `<button data-note-id="${esc(n.id)}"><b>${esc(n.id.slice(1))}</b><span>${esc(n.text)}</span><small>${esc(n.url !== tab.url ? "On another page" : n.missing ? "Element no longer visible" : selectionLabel(n))}</small></button>`).join("") : `<div class="web-notes-empty">${chromeIcon("comment")}<b>A thought, right where it belongs.</b><p>Select an element or draw around an area.<br>Your agent can read every annotation.</p><button type="button" class="web-note-save" id="browser-empty-annotate">${chromeIcon("select")} Annotate page</button></div>`);
  if (tab) setStyle(browserPins, "aspect-ratio", tab.width + " / " + tab.height);
  const visible = notes.filter((n) => !n.missing && n.url === tab.url && n.width === tab.width && n.height === tab.height && n.x + (n.boxWidth || 0) >= (tab.scrollX || 0) && n.y + (n.boxHeight || 0) >= (tab.scrollY || 0) && n.x - (tab.scrollX || 0) <= tab.width && n.y - (tab.scrollY || 0) <= tab.height);
  paint(browserPins, visible.map((n) => {
    const left = (n.x - (tab.scrollX || 0)) / tab.width * 100;
    const top = (n.y - (tab.scrollY || 0)) / tab.height * 100;
    const rect = n.boxWidth ? `<span class="web-saved-region" style="left:${left}%;top:${top}%;width:${n.boxWidth / tab.width * 100}%;height:${n.boxHeight / tab.height * 100}%"></span>` : "";
    return rect + `<button data-note-id="${esc(n.id)}" aria-label="Edit note ${esc(n.id)}" title="${esc(n.text)}" style="left:${Math.max(1.5, left)}%;top:${Math.max(2, top)}%">${esc(n.id.slice(1))}</button>`;
  }).join(""));
}

browserHost.querySelector("#browser-note-cancel").addEventListener("click", cancelBrowserNote);
browserHost.querySelector("#browser-note-delete").addEventListener("click", () => {
  if (editingNote?.id && !noteRequest) noteRequest = browserSend({ action: "note-delete", note: editingNote.id }, editingNote.tab);
});
browserNoteEditor.addEventListener("submit", (e) => {
  e.preventDefault();
  saveBrowserNote();
});
function saveBrowserNote() {
  if (!editingNote || noteRequest || !browserNoteText.value.trim()) return;
  const { tab, id, x, y, kind, boxWidth, boxHeight, selector, url, width, height, scrollX, scrollY } = editingNote;
  const context = id ? {} : { x: Math.max(0, x), y: Math.max(0, y), kind, boxWidth, boxHeight, selector, url, width, height, scrollX, scrollY };
  noteRequest = browserSend({ action: id ? "note-update" : "note", note: id, text: browserNoteText.value.trim(), ...context }, tab);
  browserHost.querySelector("#browser-note-save").disabled = !!noteRequest;
}
browserNoteEditor.addEventListener("keydown", (e) => {
  e.stopPropagation();
  if (e.key === "Escape") { e.preventDefault(); cancelBrowserNote(); }
  if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) { e.preventDefault(); saveBrowserNote(); }
});
browserNoteEditor.addEventListener("paste", (e) => e.stopPropagation());
browserNoteEditor.addEventListener("wheel", (e) => e.stopPropagation());
browserNotesPanel.addEventListener("wheel", (e) => e.stopPropagation());
browserNotesPanel.addEventListener("keydown", (e) => {
  e.stopPropagation();
  if (e.key === "Escape") { setHidden(browserNotesPanel, true); browserHost.querySelector("#browser-notes-toggle").setAttribute("aria-expanded", "false"); }
});

function browserDrawTarget(point) {
  const start = selectionDrag.start;
  return { kind: "region", x: Math.min(start.x, point.x), y: Math.min(start.y, point.y), boxWidth: Math.abs(point.x - start.x), boxHeight: Math.abs(point.y - start.y), ...selectionDrag.page };
}

for (const [event, kind] of [["pointerdown", "mousePressed"], ["pointerup", "mouseReleased"]]) {
  browserImage.addEventListener(event, (e) => {
    e.preventDefault();
    if (editingNote) return;
    if (annotationMode) {
      if (e.button !== 0) return;
      if (event === "pointerdown") {
        resetBrowserPick();
        selectionDrag = { id: e.pointerId, start: browserPoint(e), page: browserPageContext() };
        browserImage.setPointerCapture?.(e.pointerId);
      } else if (selectionDrag) {
        const target = browserDrawTarget(browserPoint(e));
        const dragged = target.boxWidth >= 5 && target.boxHeight >= 5;
        const id = selectionDrag.id;
        selectionDrag = null;
        if (browserImage.hasPointerCapture?.(id)) browserImage.releasePointerCapture(id);
        if (dragged) editBrowserNote({ ...target, tab: activeTab });
        else if (annotationMode === "element") requestBrowserPick(browserPoint(e), true);
        else showBrowserSelection(null);
      }
      return;
    }
    flushBrowserMove();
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
    if (editingNote || selectionDrag) return;
    resetBrowserPick();
    showBrowserSelection(null);
    browserSend({ action: "scroll", x: e.deltaX, y: e.deltaY });
  },
  { passive: false },
);

browserViewport.addEventListener("keydown", (e) => {
  if (annotationMode || editingNote) {
    e.preventDefault();
    e.stopPropagation();
    if (e.key === "Escape") cancelBrowserNote();
    return;
  }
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
  if (annotationMode || editingNote) return;
  browserSend({ action: "text", text: e.clipboardData?.getData("text") || "" });
});

let viewportTimer;
function scheduleBrowserResize(delay = 80) {
  clearTimeout(viewportTimer);
  viewportTimer = setTimeout(resizeBrowser, delay);
}
new ResizeObserver(() => scheduleBrowserResize()).observe(browserViewport);

let browserMoveFrame = 0;
let pendingBrowserMove = null;
function flushBrowserMove() {
  cancelAnimationFrame(browserMoveFrame);
  browserMoveFrame = 0;
  const move = pendingBrowserMove;
  pendingBrowserMove = null;
  if (move && move.tab === activeTab && !annotationMode && !editingNote && browserFrameReady()) {
    browserSend(move.request, move.tab);
  }
}
browserImage.addEventListener("pointermove", (e) => {
  if (editingNote) return;
  if (selectionDrag) {
    const target = browserDrawTarget(browserPoint(e));
    if (target.boxWidth > 4 || target.boxHeight > 4) { resetBrowserPick(); showBrowserSelection(target); }
    return;
  }
  if (annotationMode) {
    if (annotationMode === "element") requestBrowserPick(browserPoint(e));
    return;
  }
  pendingBrowserMove = { tab: activeTab, request: {
    action: "pointer",
    kind: "mouseMoved",
    button: e.buttons ? "left" : "none",
    buttons: e.buttons,
    ...browserPoint(e),
  } };
  if (!browserMoveFrame) browserMoveFrame = requestAnimationFrame(flushBrowserMove);
});
browserImage.addEventListener("pointerleave", () => {
  flushBrowserMove();
  if (!selectionDrag && !editingNote) { resetBrowserPick(); showBrowserSelection(null); }
});
for (const kind of ["pointercancel", "lostpointercapture"]) {
  browserImage.addEventListener(kind, () => {
    if (!selectionDrag) return;
    selectionDrag = null;
    showBrowserSelection(null);
  });
}

// The panel's own edge is a resize handle. Go keeps the width in columns, so
// the pointer's position becomes a column count on the way in.
const sideResize = sidebar.querySelector("#side-resize");
sideResize.title = "Drag or use Left/Right to resize · Double-click to reset width";
let lastSideWidth = null;
bindPanelResize(sideResize, (x) => {
  const width = Math.round((window.innerWidth - x - (state?.pad || 0)) / cell.w);
  if (width === lastSideWidth) return;
  lastSideWidth = width;
  send({ t: "sideWidth", x: width });
}, () => {
  lastSideWidth = null;
});
sideResize.addEventListener("keydown", (event) => {
  if (!["ArrowLeft", "ArrowRight"].includes(event.key)) return;
  event.preventDefault();
  event.stopPropagation();
  send({ t: "sideWidth", x: (state?.sidebar?.w || 50) + (event.key === "ArrowLeft" ? 4 : -4) });
});
sideResize.addEventListener("dblclick", event => {
  event.preventDefault();
  send({ t: "sideWidth", do: "reset" });
});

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
let directoryClosing = false;

function closeDirectory() {
  if (!directoryDialog.open || directoryClosing) return;
  directoryClosing = true;
  directoryDialog.classList.add("closing");
  const panel = directoryDialog.querySelector(".panel"), style = getComputedStyle(panel);
  animateSurface(panel, [
    { opacity: style.opacity, transform: style.transform },
    { opacity: 0, transform: "translateY(4px) scale(.99)" },
  ], 150, () => {
    directoryDialog.close();
    directoryClosing = false;
    directoryDialog.classList.remove("closing");
  });
}

// Scoped to the panel. The dividers between tiles carry a direction of their
// own, and a looser selector used to open this dialog every time one was let go.
function chooseDirectory(button) {
  if (!button || !state) return;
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
  directoryClosing = false;
  directoryDialog.classList.remove("closing");
  setWorkspaceModal("directory", true);
  if (!directoryDialog.open) directoryDialog.showModal();
  animateSurface(directoryDialog.querySelector(".panel"), [
    { opacity: 0, transform: "translateY(8px) scale(.985)" },
    { opacity: 1, transform: "translateY(0) scale(1)" },
  ], motionPanel);
  directoryInput.focus();
  directoryInput.select();
}

for (const host of [sidebar, appbar]) {
  host.addEventListener("click", (e) => chooseDirectory(e.target.closest("[data-directory]")));
}

directoryDialog.querySelector("#directory-cancel").onclick = closeDirectory;
directoryDialog.addEventListener("cancel", (event) => { event.preventDefault(); closeDirectory(); });
directoryDialog.addEventListener("close", () => setWorkspaceModal("directory", false));
// A click on the backdrop lands on the dialog itself, never on the panel inside.
directoryDialog.addEventListener("click", (e) => {
  if (e.target === directoryDialog) closeDirectory();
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
    closeDirectory();
    return;
  }
  directoryError.textContent = data.error;
  directoryError.hidden = false;
});
