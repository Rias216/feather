const assert = require("node:assert/strict");
const test = require("node:test");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../assets/app.js"), "utf8");
const appSource = source.slice(source.indexOf("// App Lab —"), source.indexOf('cards.addEventListener("click"', source.indexOf("// App Lab —")));

function runtime() {
  const elements = new Map(), events = new Map(), sent = [], timers = new Map(), images = [], resizes = [], frames = new Map();
  let nextTimer = 0;
  class Element {
    constructor() {
      this.hidden = false; this.disabled = false; this.value = ""; this.textContent = "";
      this.style = {}; this.dataset = {}; this.attributes = {}; this.listeners = new Map();
      this.scrollLeft = this.scrollTop = 0; this.width = 560; this.height = 360;
      this.rect = { left: 16, top: 16, width: 560, height: 360 };
      const classes = new Set();
      this.classList = { add: name => classes.add(name), remove: name => classes.delete(name), toggle(name, on) { if (on) classes.add(name); else classes.delete(name); }, contains: name => classes.has(name) };
    }
    set innerHTML(value) {
      this.html = value;
      for (const match of value.matchAll(/<[a-z][\w-]*\b([^>]+)>/gi)) {
        const id = /\bid="([^"]+)"/.exec(match[1]);
        if (id) { const e = element("#" + id[1]); e.hidden = /\shidden(?:\s|$)/.test(match[1]); }
      }
    }
    get innerHTML() { return this.html || ""; }
    querySelector(selector) { return element(selector); }
    addEventListener(kind, fn) { if (!this.listeners.has(kind)) this.listeners.set(kind, []); this.listeners.get(kind).push(fn); }
    dispatch(kind, extra = {}) { const event = { target: this, currentTarget: this, preventDefault() {}, stopPropagation() {}, ...extra }; for (const fn of this.listeners.get(kind) || []) fn(event); }
    setAttribute(name, value) { this.attributes[name] = String(value); }
    getAttribute(name) { return this.attributes[name] ?? null; }
    removeAttribute(name) { delete this.attributes[name]; }
    getBoundingClientRect() { return this.rect; }
    focus() { document.activeElement = this; }
    contains(target) { return target === this; }
    hasPointerCapture() { return false; }
    setPointerCapture() {}
    releasePointerCapture() {}
    getContext() { return { clearRect() {}, drawImage() {} }; }
  }
  function element(selector) { if (!elements.has(selector)) elements.set(selector, new Element()); return elements.get(selector); }
  const document = { hidden: false, documentElement: {}, activeElement: null, addEventListener() {} };
  const context = vm.createContext({
    appHost: element("#app-host"), document, state: null, overview: { active: false },
    chromeIcon: () => "", esc: value => String(value).replaceAll('"', "&quot;"),
    paint: (element, html) => { element.innerHTML = html; }, setHidden: (element, hidden) => { element.hidden = hidden; },
    focusedOwner: () => "owner", send: message => sent.push(message), payload: value => value,
    Events: { On: (name, fn) => events.set(name, fn) }, MODIFIER_KEYS: new Set(["Control", "Alt", "Shift", "Meta"]),
    localStorage: { getItem() { return null; }, setItem() {} }, getComputedStyle: () => ({ getPropertyValue: () => "#223344" }),
    prefersReducedMotion: () => true, ResizeObserver: class { constructor(callback) { this.callback = callback; } observe(target) { resizes.push({ target, callback: this.callback }); } },
    requestAnimationFrame: fn => { const id = ++nextTimer; frames.set(id, fn); return id; },
    Image: class { constructor() { images.push(this); } },
    setTimeout: (fn, delay) => { const id = ++nextTimer; timers.set(id, { fn, delay }); return id; },
    clearTimeout: id => timers.delete(id), devicePixelRatio: 1, addEventListener() {},
  });
  context.window = context;
  vm.runInContext(appSource, context);
  const run = code => vm.runInContext(code, context);
  const desktop = { id: "a1", kind: "desktop", owner: "owner", hwnd: 100, pid: 10, width: 1280, height: 800, sessionId: "saved", active: true };
  function state(apps = [desktop], session = "runtime") {
    context.state = { sidebar: { open: true, tab: "app", appSession: session, appInstances: apps } };
    run("syncAppSidebar(state)");
  }
  state();
  sent.length = 0;
  return { run, element, events, sent, timers, images, resizes, frames, state, desktop, emit: value => events.get("feather:app")(value) };
}

test("resolution changes work while preview is paused or still connecting", () => {
  for (const paused of [false, true]) {
    const r = runtime();
    r.run(`appPreviewEnabled = ${!paused}`);
    r.element("#app-resolution").value = "1920x1080";
    r.element("#app-resolution").dispatch("change");
    assert.equal(r.sent.filter(message => message.appRequest.action === "resize").length, 1);
  }
});

test("partial restore errors stay visible without repeating successful launches", () => {
  const r = runtime();
  r.run("showAppSessions(true)");
  r.run("appSessionRequest({action:'resume',sessionId:'saved'})");
  const request = r.sent.at(-1);
  r.emit({ requestId: request.requestId, session: "runtime", value: { instance: { ...r.desktop, id: "a2" }, apps: [], errors: ["Unavailable app"] } });
  assert.equal(r.run("appPinnedApp"), "a2");
  assert.equal(r.element("#app-sessions").hidden, false);
  assert.match(r.element("#app-session-message").textContent, /Unavailable app/);
  assert.equal(r.sent.filter(message => message.appRequest.action === "resume").length, 1);
});

test("resolving a surface change cancels old input before painting", () => {
  const r = runtime();
  r.run("appPaintedInfo.set('a1',{width:560,height:360,nativeWidth:560,nativeHeight:360,surface:100,revision:'old'}); appBlank.hidden=true; appPressedRoute={session:'runtime',owner:'owner',app:'a1',window:100,surface:100}");
  r.run("showAppFrame('data:image/png;base64,new',{width:560,height:360,nativeWidth:560,nativeHeight:360,surface:200,revision:'new'})");
  const image = r.images.at(-1);
  image.naturalWidth = 560; image.naturalHeight = 360; image.onload();
  assert.equal(r.sent.at(-1).appRequest.phase, "cancel");
  assert.equal(r.run("appPaintedInfo.get('a1').surface"), 200);
});

test("identical encoded pixels still cancel input when the app surface changes", () => {
  const r = runtime();
  r.run("appShown='same-pixels'; appPaintedInfo.set('a1',{surface:100,revision:'old'}); appBlank.hidden=true; appPressedRoute={session:'runtime',owner:'owner',app:'a1',window:100,surface:100}");
  r.run("showAppFrame('same-pixels',{width:560,height:360,nativeWidth:560,nativeHeight:360,surface:200,revision:'new'})");
  assert.equal(r.sent.at(-1)?.appRequest.phase, "cancel");
  assert.equal(r.run("appPressedRoute"), null);
  assert.equal(r.run("appPaintedInfo.get('a1').surface"), 200);
});

test("switching workspaces clears saved-session UI and delete confirmation", () => {
  const r = runtime();
  r.run("appSavedList=[{id:'old',name:'Old workspace',apps:[]}]; appDeleteConfirm='old'");
  r.state([{ ...r.desktop, id: "other" }], "other-runtime");
  assert.equal(r.run("appSavedList.length"), 0);
  assert.equal(r.run("appDeleteConfirm"), "");
});

test("restoring a desktop keeps the selected new tab until metadata arrives", () => {
  const r = runtime();
  r.run("appSessionRequest({action:'resume',sessionId:'saved'})");
  const request = r.sent.at(-1);
  r.emit({ requestId: request.requestId, session: "runtime", value: { instance: { ...r.desktop, id: "a2" }, apps: [], errors: [] } });
  r.state([r.desktop]);
  r.state([r.desktop, { ...r.desktop, id: "a2", active: false }]);
  assert.equal(r.run("activeApp"), "a2");
});

test("app previews report their desktop's autosave failure", () => {
  const r = runtime();
  r.state([{ ...r.desktop, error: "Session save failed: disk full" }, { id: "a2", owner: "owner", desktopId: "a1", sessionId: "saved", hwnd: 200, pid: 20 }]);
  r.run("appPinnedApp='a2'; syncAppSidebar(state)");
  assert.equal(r.element("#app-storage-label").textContent, "Save failed");
  assert.match(r.element("#app-storage-label").title, /disk full/);
});

test("viewport resize waits for animation frame and coalesces layout writes", () => {
  const r = runtime();
  r.run("appPaintedInfo.set('a1',{width:560,height:360,nativeWidth:560,nativeHeight:360}); appStage.style.width='pending'");
  const observer = r.resizes.find(observer => observer.target === r.element("#app-viewport"));
  observer.callback(); observer.callback();
  assert.equal(r.element("#app-stage").style.width, "pending");
  assert.equal(r.frames.size, 1);
  [...r.frames.values()][0]();
  assert.notEqual(r.element("#app-stage").style.width, "pending");
});

test("patches with a stale base cannot paint over the selected full image", () => {
  const r = runtime();
  r.run("appBaseRevision='current'; appPaintedInfo.set('a1',{surface:100,revision:'current'})");
  r.run("showAppFrame('patch',{width:560,height:360,surface:100,revision:'next'},{x:0,y:0,width:10,height:10,baseRevision:'old'})");
  assert.equal(r.images.length, 0);
  assert.equal(r.run("appBaseRevision"), "");
  assert.equal(r.run("appPaintedInfo.get('a1').revision"), "current");
});

test("a late decode from another app cannot replace the selected preview", () => {
  const r = runtime();
  r.run("showAppFrame('first-image',{width:560,height:360,surface:100,revision:'old'})");
  const oldImage = r.images.at(-1);
  r.state([r.desktop, { ...r.desktop, id: "a2", hwnd: 200, active: true }]);
  r.run("appPinnedApp='a2'; syncAppSidebar(state)");
  oldImage.naturalWidth = 560; oldImage.naturalHeight = 360; oldImage.onload();
  assert.equal(r.run("appPaintedInfo.has('a2')"), false);
  assert.equal(r.run("appBaseRevision"), "");
});

test("cancelling input drops queued moves and releases the original pointer once", () => {
  const r = runtime();
  r.run("appPaintedInfo.set('a1',{width:560,height:360,nativeWidth:560,nativeHeight:360,surface:100}); appBlank.hidden=true; appPressedRoute=appControlRoute(); sendAppControl({action:'pointer',phase:'down',x:10,y:10}); sendAppControl({action:'pointer',phase:'move',x:20,y:20}); sendAppControl({action:'pointer',phase:'move',x:30,y:30})");
  const press = r.sent.at(-1);
  assert.equal(r.run("appControlQueue.length"), 1);
  assert.equal(r.run("appControlQueue[0].request.x"), 30);
  r.run("cancelAppInteraction()");
  r.emit({ requestId: press.requestId, session: "runtime", app: "a1", value: {} });
  assert.equal(r.sent.at(-1).appRequest.phase, "cancel");
  assert.equal(r.sent.filter(message => message.appRequest.phase === "down").length, 1);
  assert.equal(r.sent.filter(message => message.appRequest.phase === "move").length, 0);
});

function inputRuntime() {
  const r = runtime();
  r.run("appPaintedInfo.set('a1',{width:560,height:360,nativeWidth:560,nativeHeight:360,surface:100,revision:'ready'}); appBlank.hidden=true");
  return r;
}

test("IME composition sends its committed text exactly once", () => {
  const r = inputRuntime(), viewport = r.element("#app-viewport"), input = r.element("#app-input");
  viewport.dispatch("compositionstart");
  input.value = "世";
  input.dispatch("input", { isComposing: true, data: "世" });
  assert.equal(r.sent.length, 0);
  viewport.dispatch("compositionend", { data: "世界" });
  input.value = "世界";
  input.dispatch("input", { data: "世界" });
  assert.equal(r.sent.filter(message => message.appRequest.action === "type").length, 1);
  assert.equal(r.sent[0].appRequest.text, "世界");
});

test("paste preserves Unicode and multiline text through the input queue", () => {
  const r = inputRuntime(), text = "Zażółć — 世界\r\nsecond line";
  r.element("#app-viewport").dispatch("paste", { clipboardData: { getData: format => format === "text/plain" ? text : "" } });
  assert.equal(r.sent.length, 1);
  assert.equal(r.sent[0].appRequest.text, text);
  assert.equal(r.sent[0].appRequest.surface, 100);
});

test("keyboard shortcuts retain modifiers and F6 leaves the app preview", () => {
  const r = inputRuntime(), viewport = r.element("#app-viewport");
  r.run("appInput.focus()");
  viewport.dispatch("keydown", { key: "a", ctrlKey: true });
  assert.equal(r.sent[0].appRequest.key, "Ctrl+a");
  viewport.dispatch("keydown", { key: "F6" });
  assert.equal(r.sent.length, 1);
  assert.equal(r.run('document.activeElement === appTabsEl.querySelector(\'[data-app-id="a1"]\')'), true);
});

test("input timeout drops pending edits and never replays a write", () => {
  const r = inputRuntime();
  r.run("sendAppControl({action:'type',text:'first'}); sendAppControl({action:'type',text:'queued'})");
  const request = r.sent[0];
  const watchdog = [...r.timers.values()].find(timer => timer.delay === 5000);
  assert.ok(watchdog);
  watchdog.fn();
  r.emit({ requestId: request.requestId, session: "runtime", app: "a1", value: {} });
  assert.equal(r.sent.filter(message => message.appRequest.action === "type").length, 1);
  assert.equal(r.run("appControlQueue.length"), 0);
  assert.match(r.element("#app-input-note").title, /timed out/);
});
