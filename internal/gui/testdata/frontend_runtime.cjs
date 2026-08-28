const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(process.argv[2], "utf8")
  .replace(/^import\s+\{[^}]+\}\s+from\s+"\/wails\/runtime\.js";/m, "")
  .replace('hello().catch((err) => report("startup failed: " + (err?.stack || err)));', "");

function runtime({ deferWrites = false, TerminalEngine = null, deferFonts = false, fontsAvailable = true, reducedMotion = false } = {}) {
  const counts = { html: 0, styles: 0, layout: 0, focus: 0, blur: 0, resize: 0, src: 0 };
  const events = new Map();
  const windowEvents = new Map();
  const windowActions = [];
  const fontLoads = [];
  const pendingFonts = [];
  const reports = [];
  const motionListeners = [];
  const mediaQueries = [];
  const motionQuery = {
    matches: reducedMotion,
    addEventListener(name, listener) { if (name === "change") motionListeners.push(listener); },
  };
  const sent = [];
  const timers = new Map();
  const terminals = [];
  let clock = 1000;
  let nextTimer = 1;
  let document;

  class Element {
    constructor(tag = "div") {
      this.tagName = tag.toUpperCase();
      this.children = [];
      this.parentNode = null;
      this.attributes = {};
      this.dataset = new Proxy({}, { set: (target, name, value) => {
        target[name] = String(value);
        this.attributes["data-" + name.replace(/[A-Z]/g, (c) => "-" + c.toLowerCase())] = String(value);
        return true;
      } });
      this.listeners = new Map();
      this.hidden = false;
      this.value = "";
      this.scrollTop = 0;
      this.htmlWrites = 0;
      this._html = "";
      this._text = "";
      this._class = new Set();
      this.rect = { left: 0, top: 0, width: 640, height: 480 };
      this.style = new Proxy({ setProperty: (name, value) => {
        counts.styles++;
        this.attributes[`style:${name}`] = value;
      } }, { set: (target, name, value) => {
        counts.styles++;
        target[name] = value;
        return true;
      } });
      this.classList = {
        add: (...names) => names.forEach((name) => this._class.add(name)),
        remove: (...names) => names.forEach((name) => this._class.delete(name)),
        contains: (name) => this._class.has(name),
        toggle: (name, force = !this._class.has(name)) => {
          if (force) this._class.add(name);
          else this._class.delete(name);
          return force;
        },
      };
    }
    set className(value) { this._class = new Set(value.split(/\s+/).filter(Boolean)); }
    get className() { return [...this._class].join(" "); }
    set innerHTML(value) {
      counts.html++;
      this.htmlWrites++;
      this._html = value;
      for (const child of this.children) child.parentNode = null;
      this.children = [];
      const stack = [this];
      for (const token of value.match(/<[^>]+>|[^<]+/g) || []) {
        if (token.startsWith("</")) { if (stack.length > 1) stack.pop(); continue; }
        if (!token.startsWith("<")) { stack.at(-1)._text += token; continue; }
        const match = token.match(/^<([\w-]+)/);
        if (!match) continue;
        const child = new Element(match[1]);
        for (const attr of token.slice(match[0].length, -1).matchAll(/([\w-]+)(?:="([^"]*)")?/g)) {
          const [, name, value = ""] = attr;
          child.attributes[name] = value;
          if (name === "id") child.id = value;
          if (name === "class") child.className = value;
          if (name === "hidden") child.hidden = true;
          if (name.startsWith("data-")) child.dataset[name.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase())] = value;
        }
        stack.at(-1).appendChild(child);
        if (!token.endsWith("/>") && !["INPUT", "IMG", "BR", "HR", "META", "LINK"].includes(child.tagName)) stack.push(child);
      }
    }
    get innerHTML() { return this._html; }
    set textContent(value) { this._text = value; this.children = []; }
    get textContent() { return this._text + this.children.map((child) => child.textContent).join(""); }
    set src(value) { counts.src++; this.attributes.src = value; }
    get src() { return this.attributes.src || ""; }
    getAttribute(name) { return this.attributes[name] ?? null; }
    setAttribute(name, value) { this.attributes[name] = String(value); }
    removeAttribute(name) { delete this.attributes[name]; }
    contains(node) { return node === this || this.children.some((child) => child.contains(node)); }
    get firstElementChild() { return this.children[0] || null; }
    get nextElementSibling() {
      if (!this.parentNode) return null;
      return this.parentNode.children[this.parentNode.children.indexOf(this) + 1] || null;
    }
    get offsetTop() { counts.layout++; return 12; }
    get offsetHeight() { counts.layout++; return 32; }
    get offsetWidth() { counts.layout++; return 640; }
    getBoundingClientRect() {
      counts.layout++;
      return { right: this.rect.left + this.rect.width, bottom: this.rect.top + this.rect.height, ...this.rect };
    }
    appendChild(child) { return this.insertBefore(child, null); }
    insertBefore(child, before) {
      child.remove();
      const at = before ? this.children.indexOf(before) : this.children.length;
      assert.ok(at >= 0);
      this.children.splice(at, 0, child);
      child.parentNode = this;
      return child;
    }
    remove() {
      if (this.parentNode) {
        const siblings = this.parentNode.children;
        siblings.splice(siblings.indexOf(this), 1);
        this.parentNode = null;
      }
    }
    matches(selector) {
      return selector.split(",").some((value) => {
        value = value.trim();
        if (value.startsWith("#")) return this.id === value.slice(1);
        if (value.startsWith(".")) return value.slice(1).split(".").every((name) => this._class.has(name));
        const attr = value.match(/^([a-z][\w-]*)?\[([\w-]+)\]$/);
        return attr ? (!attr[1] || this.tagName.toLowerCase() === attr[1]) && attr[2] in this.attributes : this.tagName.toLowerCase() === value;
      });
    }
    querySelector(selector) {
      for (const child of this.children) {
        if (child.matches(selector)) return child;
        const match = child.querySelector(selector);
        if (match) return match;
      }
      return null;
    }
    querySelectorAll(selector) {
      return this.children.flatMap((child) => [
        ...(child.matches(selector) ? [child] : []),
        ...child.querySelectorAll(selector),
      ]);
    }
    closest(selector) {
      for (let node = this; node; node = node.parentNode) if (node.matches(selector)) return node;
      return null;
    }
    addEventListener(name, fn) { this.listeners.set(name, [...(this.listeners.get(name) || []), fn]); }
    focus() { document.activeElement = this; }
    select() {}
    scrollIntoView() { counts.layout++; }
    showModal() { this.open = true; }
    close() { this.open = false; }
  }

  document = new Element("document");
  document.documentElement = new Element("html");
  document.body = new Element("body");
  document.appendChild(document.documentElement);
  document.documentElement.appendChild(document.body);
  document.activeElement = document.body;
  document.hidden = false;
  if (fontsAvailable) document.fonts = {
    ready: Promise.resolve(),
    load(font) {
      fontLoads.push(font);
      return deferFonts ? new Promise((resolve, reject) => pendingFonts.push({ font, resolve, reject })) : Promise.resolve([]);
    },
  };
  document.createElement = (tag) => new Element(tag);
  document.getElementById = (id) => document.querySelector(`#${id}`);
  for (const id of ["appbar", "cards", "stage", "dividers", "drops", "rail", "sidebar", "status", "composer", "overlay", "probe", "tile-menu"]) {
    const node = new Element();
    node.id = id;
    document.body.appendChild(node);
  }
  document.getElementById("tile-menu").hidden = true;
  const page = fs.readFileSync(path.join(__dirname, "..", "assets", "index.html"), "utf8");
  document.getElementById("appbar").innerHTML = page.match(/<header id="appbar">([\s\S]*?)<\/header>/)?.[1] || "";

  class Terminal {
    constructor(options) {
      this.options = options;
      this.engine = TerminalEngine ? new TerminalEngine(options) : null;
      this.cols = options.cols || 80;
      this.rows = options.rows || 24;
      this.textarea = new Element("textarea");
      this.textarea.className = "xterm-helper-textarea";
      this.buffer = this.engine?.buffer || { active: { baseY: 100, viewportY: 100 } };
      this.writes = [];
      this.pending = [];
      this.scrolls = [];
      this.renderListeners = [];
      this.disposed = false;
      terminals.push(this);
    }
    get cols() { return this.engine?.cols ?? this._cols; }
    set cols(value) { this._cols = value; }
    get rows() { return this.engine?.rows ?? this._rows; }
    set rows(value) { this._rows = value; }
    open(node) {
      this.isProbe = !!node.closest("#probe");
      if (this.isProbe) {
        const screen = new Element();
        screen.className = "xterm-screen";
        screen.rect = {
          left: 0, top: 0,
          width: this.cols * (this.options.fontSize || 14) * 0.6,
          height: this.rows * (this.options.fontSize || 14) * (this.options.lineHeight || 1),
        };
        node.appendChild(screen);
      }
      node.appendChild(this.textarea);
    }
    attachCustomKeyEventHandler() {}
    onRender(callback) { this.renderListeners.push(callback); }
    refresh() { setTimer(() => this.renderListeners.forEach((callback) => callback()), 16); }
    write(bytes, callback) {
      const apply = () => {
        if (this.disposed) return;
        if (bytes.length) this.writes.push({ bytes: Buffer.from(bytes), cols: this.cols, rows: this.rows });
        callback?.();
      };
      if (this.engine) this.engine.write(bytes, apply);
      else if (deferWrites) this.pending.push(apply);
      else apply();
    }
    flush() { while (this.pending.length) this.pending.shift()(); }
    settle() { return new Promise((resolve) => this.engine.write("", resolve)); }
    resize(cols, rows) {
      counts.resize++;
      if (this.engine) this.engine.resize(cols, rows);
      else { this.cols = cols; this.rows = rows; }
    }
    focus() { counts.focus++; document.activeElement = this.textarea; }
    blur() { counts.blur++; if (document.activeElement === this.textarea) document.activeElement = document.body; }
    scrollToLine(line) {
      this.scrolls.push(line);
      if (this.engine) this.engine.scrollToLine(line);
      else this.buffer.active.viewportY = line;
    }
    scrollToBottom() {
      if (this.engine) this.engine.scrollToBottom();
      else if (this.buffer.active.viewportY !== this.buffer.active.baseY) this.scrollToLine(this.buffer.active.baseY);
    }
    dispose() { this.disposed = true; this.engine?.dispose(); }
  }

  const setTimer = (fn, delay = 0) => {
    const id = nextTimer++;
    timers.set(id, { fn, at: clock + delay });
    return id;
  };
  const context = vm.createContext({
    document,
    window: {
      Terminal, innerWidth: 1400, innerHeight: 900,
      __featherLog: (message) => reports.push(message),
      matchMedia(query) { mediaQueries.push(query); return motionQuery; },
      addEventListener(name, callback) { windowEvents.set(name, [...(windowEvents.get(name) || []), callback]); },
      removeEventListener(name, callback) { windowEvents.set(name, (windowEvents.get(name) || []).filter((handler) => handler !== callback)); },
    },
    System: { invoke: (json) => sent.push(JSON.parse(json)) },
    Events: { On: (name, callback) => events.set(name, callback) },
    Window: Object.fromEntries(["Minimise", "ToggleMaximise", "Close"].map((action) => [action, () => {
      windowActions.push(action);
      return Promise.resolve();
    }])),
    ResizeObserver: class { observe() {} },
    setTimeout: setTimer,
    clearTimeout: (id) => timers.delete(id),
    setInterval: setTimer,
    requestAnimationFrame: (fn) => setTimer(fn, 16),
    Date: { now: () => clock },
    getComputedStyle: (node) => ({ getPropertyValue: (name) => node.attributes[`style:${name}`] || ({
      "--app-h": "54px", "--status-h": "44px", "--title-h": "48px", "--card-pad": "14px",
      "--font": '"JetBrains Mono", monospace', "--font-size": "14px", "--term-line-height": "1.25",
    })[name] || "" }),
    atob: (value) => Buffer.from(value, "base64").toString("binary"),
    navigator: {},
    console,
  });
  vm.runInContext(source + `
measuredFont = fontIdentity({ family: "monospace", size: 14 });
globalThis.frontend = { apply, write, panes, early, drawSidebar, resizeBrowser, browserFrames,
  hello, measureCell, loadTerminalFont, syncConfiguredFont, get state() { return state; } };`, context);
  const advance = (duration) => {
    const target = clock + duration;
    for (let i = 0; i < 1000; i++) {
      const entry = [...timers.entries()].filter(([, timer]) => timer.at <= target).sort((a, b) => a[1].at - b[1].at)[0];
      if (!entry) { clock = target; return; }
      timers.delete(entry[0]);
      clock = entry[1].at;
      entry[1].fn();
    }
    throw new Error("timer loop");
  };
  return {
    ...context.frontend, document, counts, sent, terminals, advance, windowActions, fontLoads, pendingFonts, reports, mediaQueries,
    setReducedMotion(matches) {
      motionQuery.matches = matches;
      for (const listener of motionListeners) listener({ matches });
    },
    releaseFonts(predicate = () => true, error = null) {
      for (let i = pendingFonts.length - 1; i >= 0; i--) {
        const pending = pendingFonts[i];
        if (!predicate(pending.font)) continue;
        pendingFonts.splice(i, 1);
        if (error) pending.reject(error);
        else pending.resolve([]);
      }
    },
    emit: (name, data) => events.get(name)({ data }),
    dispatchWindow: (name, event = {}) => (windowEvents.get(name) || []).forEach((fn) => fn(event)),
    dispatch: (node, name, event = {}) => (node.listeners.get(name) || []).forEach((fn) => fn(event)),
    resetCounts: () => Object.keys(counts).forEach((key) => { counts[key] = 0; }),
  };
}

function pane(id = 1, generation = 1) {
  return {
    id, generation, kind: "term", n: id, x: 20, y: 0, w: 60, h: 20, ix: 21, iy: 2, iw: 58, ih: 17,
    label: `Agent ${id}`, title: `Agent ${id}`, icon: ">", accent: "#abc", focused: id === 1,
    exited: false, marked: false, scroll: 0, work: "working", since: "2s", age: "5m", line: "Working", children: [],
  };
}

function state(items = [pane()]) {
  return {
    cols: 160, rows: 40, cellW: 8, cellH: 16, pad: 8,
    topInset: 54, bottomInset: 44, titleHeight: 48, contentPadding: 14,
    font: { family: "monospace", size: 14 },
    theme: {
      background: "#111", surface: "#222", surfaceHi: "#333", text: "#ddd", dim: "#888", accent: "#abc",
      ok: "#5a5", warn: "#fa5", error: "#f55", terminal: { background: "#111", foreground: "#ddd", cursor: "#abc", selectionBackground: "#345" }, ansi: [],
    },
    panes: items, alive: items.map((item) => item.id), dividers: [],
    terminals: items.map((item) => ({ id: item.id, generation: item.generation, cols: item.iw, rows: item.ih })),
    rail: { open: true, x: 0, w: 20, active: 0, items: [{ name: "Session", dir: "/work", tiles: items.length, states: ["working"], active: true }] },
    sidebar: {
      open: true, x: 120, w: 40, tab: "tiles", space: { name: "Work", path: "/work", busy: 1, uptime: "5m" },
      items, events: [], openers: [], keys: [], browserTabs: [], repo: { git: true, total: 0, files: [] },
    },
    status: { leader: "ctrl+b", mode: "normal", chips: items, marked: 0, layout: "columns" },
  };
}

function browserState(owner = "1:1") {
  const result = state();
  result.sidebar.tab = "browser";
  result.sidebar.browserOwner = owner;
  result.sidebar.browserTabs = ["1:1", "2:1"].map((owner) => ({ owner, label: owner, open: true, url: "https://example.com", title: "Example" }));
  return result;
}

const bytes = (text) => Buffer.from(text).toString("base64");
const frames = (app) => app.sent.filter((msg) => msg.request?.action === "frame");
const byID = (app, id) => app.document.getElementById(id);
const css = (node, name) => node.attributes[`style:${name}`];
const menuTrigger = (app, id = 1) => app.panes.get(id).title.querySelector(".tile-menu-trigger");
const openMenu = (app, id = 1) => {
  app.dispatch(byID(app, "cards"), "mousedown", {
    target: menuTrigger(app, id).firstElementChild, preventDefault() {}, stopPropagation() {},
  });
  return byID(app, "tile-menu");
};
const press = (app, key) => app.dispatch(app.document, "keydown", { key, preventDefault() {}, stopPropagation() {} });
const test = (name, run) => { run(); console.log(`PASS ${name}`); };

if (process.argv.includes("--benchmark")) {
  const app = runtime();
  const snapshot = state([pane(1), pane(2), pane(3), pane(4)]);
  app.apply(snapshot);
  app.advance(800);
  app.resetCounts();
  for (let i = 0; i < 1000; i++) app.apply(structuredClone(snapshot));
  console.log(JSON.stringify({ states: 1000, ...app.counts }));
  process.exit(0);
}

test("unchanged state leaves the DOM and terminal alone", () => {
  const app = runtime();
  const snapshot = state([pane(1), pane(2)]);
  app.apply(snapshot);
  app.advance(800);
  const status = byID(app, "status").firstElementChild;
  app.resetCounts();
  for (let i = 0; i < 20; i++) app.emit("feather:state", structuredClone(snapshot));
  assert.deepEqual(app.counts, { html: 0, styles: 0, layout: 0, focus: 0, blur: 0, resize: 0, src: 0 });
  assert.equal(byID(app, "status").firstElementChild, status);
});

test("sidebar preserves unrelated rows and sections", () => {
  const app = runtime();
  const snapshot = state([pane(1), pane(2)]);
  app.apply(snapshot);
  const view = byID(app, "side-view");
  const list = view.querySelector(".tile-list");
  const first = list.firstElementChild;
  const second = first.nextElementSibling;
  const secondContent = second.firstElementChild;
  const changes = view.querySelector(".side-changes").firstElementChild;
  const writes = view.htmlWrites;
  view.scrollTop = 125;
  snapshot.sidebar.items[0].line = "New output";
  app.apply(snapshot);
  assert.equal(view.htmlWrites, writes);
  assert.equal(view.scrollTop, 125);
  assert.equal(list.firstElementChild, first);
  assert.equal(second.firstElementChild, secondContent);
  assert.equal(view.querySelector(".side-changes").firstElementChild, changes);
  snapshot.sidebar.items.reverse();
  app.apply(snapshot);
  assert.equal(list.firstElementChild, second);
  assert.equal(second.nextElementSibling, first);
  snapshot.sidebar.items = snapshot.sidebar.items.slice(0, 1);
  app.apply(snapshot);
  assert.equal(list.children.length, 1);
  assert.equal(list.firstElementChild, second);
  snapshot.sidebar.tab = "keys";
  app.apply(snapshot);
  snapshot.sidebar.tab = "tiles";
  app.apply(snapshot);
  assert.ok(view.querySelector(".tile-list").firstElementChild);
});

test("agent subtitles discard replacement glyphs without leaving a label prefix", () => {
  const app = runtime();
  const item = pane();
  item.label = "claude";
  item.title = "claude · \uFFFD";
  const snapshot = state([item]);
  app.apply(snapshot);
  const header = app.panes.get(item.id).title;
  assert.equal(header.querySelector(".name").textContent, "claude");
  assert.equal(header.querySelector(".sub"), null);
  assert.doesNotMatch(header.textContent, /\uFFFD|claude\s*·/);
  assert.equal(byID(app, "side-view").querySelector(".row-sub"), null);
  item.title = "claude · Working on tests";
  app.apply(snapshot);
  assert.equal(header.querySelector(".sub").textContent, "Working on tests");
  assert.equal(byID(app, "side-view").querySelector(".row-sub").textContent, "Working on tests");
});

test("workspace chrome preserves cell geometry and terminal insets", () => {
  const app = runtime();
  const item = pane();
  item.ix = item.x + 2;
  item.iy = item.y + 4;
  item.iw = item.w - 4;
  item.ih = item.h - 5;
  const snapshot = state([item]);
  app.apply(snapshot);
  const stage = byID(app, "stage");
  const sidebar = byID(app, "sidebar");
  const rail = byID(app, "rail");
  const current = app.panes.get(item.id);
  assert.equal(css(stage, "left"), "8px");
  assert.equal(css(stage, "top"), "62px");
  assert.equal(css(stage, "width"), "960px");
  for (const node of [stage, sidebar, rail]) assert.equal(css(node, "height"), "640px");
  assert.equal(css(sidebar, "left"), "968px");
  assert.equal(css(sidebar, "top"), "62px");
  assert.equal(css(sidebar, "width"), "320px");
  assert.equal(css(rail, "left"), "8px");
  assert.equal(css(rail, "top"), "62px");
  assert.equal(css(rail, "width"), "160px");
  assert.equal(css(current.card, "left"), "160px");
  assert.equal(css(current.card, "top"), "0px");
  assert.equal(css(current.termEl, "left"), "16px");
  assert.equal(css(current.termEl, "top"), "64px");
  assert.equal(css(current.termEl, "width"), "448px");
  assert.equal(css(current.termEl, "height"), "240px");
  assert.equal(current.term.cols, 56);
  assert.equal(current.term.rows, 15);
  snapshot.sidebar.open = false;
  snapshot.rail.open = false;
  app.apply(snapshot);
  assert.equal(sidebar.hidden, true);
  assert.equal(rail.hidden, true);
  assert.equal(css(stage, "width"), "1280px");
  assert.equal(css(stage, "top"), "62px");
});

test("compact sidebar retains its controls and mounted browser", () => {
  const app = runtime();
  const snapshot = state();
  snapshot.sidebar.w = 21;
  snapshot.sidebar.x = snapshot.cols - snapshot.sidebar.w;
  app.apply(snapshot);
  const sidebar = byID(app, "sidebar");
  const browser = byID(app, "browser-host");
  const tabs = byID(app, "side-tabs");
  assert.equal(css(sidebar, "width"), "168px");
  assert.equal(sidebar.hidden, false);
  assert.deepEqual(tabs.children.map((node) => node.dataset.tab), ["tiles", "browser", "activity", "keys"]);
  assert.equal(byID(app, "side-head").querySelector("[data-directory]").dataset.directory, "workspace");
  assert.deepEqual(byID(app, "side-foot").querySelectorAll("[data-cmd]").map((node) => node.dataset.cmd), ["palette", "prompt", "help"]);
  const browserTab = tabs.children.find((node) => node.dataset.tab === "browser");
  app.dispatch(sidebar, "mousedown", { target: browserTab.firstElementChild, preventDefault() {} });
  assert.deepEqual(app.sent.at(-1), { t: "side", tab: "browser" });
  snapshot.sidebar.tab = "browser";
  app.apply(snapshot);
  assert.equal(byID(app, "browser-host"), browser);
  assert.equal(browser.hidden, false);
  assert.equal(css(sidebar, "width"), "168px");
});

test("sidebar content and actions survive chrome refreshes", () => {
  const app = runtime();
  const snapshot = state([pane(1), pane(2)]);
  snapshot.sidebar.space.branch = "main";
  snapshot.sidebar.attention = { pane: 2, n: 2, label: "Agent 2", state: "waiting", text: "Continue?", since: "3m", count: 1 };
  snapshot.sidebar.repo = { git: true, ahead: 2, behind: 1, total: 8, files: Array.from({ length: 8 }, (_, i) => ({
    code: "M", path: `src/file${i + 1}.go`, name: `file${i + 1}.go`, dir: "src", age: "2m", staged: i === 0,
  })) };
  snapshot.sidebar.openers = [
    { name: "claude", kind: "agent", ready: true },
    { name: "browser", kind: "browser", ready: true },
    { name: "cockpit", kind: "preset", ready: true },
    { name: "unavailable", kind: "agent", ready: false },
  ];
  app.apply(snapshot);
  const sidebar = byID(app, "sidebar");
  const browser = byID(app, "browser-host");
  const view = byID(app, "side-view");
  const list = view.querySelector(".tile-list");
  const first = list.firstElementChild;
  const shellWrites = sidebar.htmlWrites;
  assert.deepEqual(byID(app, "side-tabs").children.map((node) => node.dataset.tab), ["tiles", "browser", "activity", "keys"]);
  assert.match(byID(app, "side-head").textContent, /main/);
  assert.equal(byID(app, "side-head").querySelector("[data-directory]").dataset.directory, "workspace");
  assert.equal(view.querySelectorAll(".change").length, 6);
  assert.deepEqual(view.querySelectorAll(".opener").map((node) => node.dataset.opener), ["claude", "browser", "cockpit"]);
  app.dispatch(sidebar, "mousedown", { target: view.querySelector("[data-goto]"), preventDefault() {} });
  assert.deepEqual(app.sent.at(-1), { t: "focus", id: 2 });
  app.dispatch(sidebar, "mousedown", { target: view.querySelector("[data-changes]"), preventDefault() {} });
  assert.equal(view.querySelectorAll(".change").length, 8);
  assert.equal(list.firstElementChild, first);
  for (const target of view.querySelectorAll(".opener")) {
    app.dispatch(sidebar, "click", { target });
    const expected = target.dataset.kind === "browser" ? { t: "cmd", do: "browser" }
      : target.dataset.kind === "preset" ? { t: "openAt", agent: "cockpit", do: "preset" }
      : { t: "openAt", agent: "claude", target: 0, dir: "right" };
    assert.deepEqual(app.sent.at(-1), expected);
  }
  app.dispatch(sidebar, "mousedown", { target: list.children[1].querySelector(".row-name"), preventDefault() {} });
  const detail = list.children[1].querySelector(".tile-detail");
  assert.deepEqual(detail.querySelectorAll("[data-tile]").map((node) => node.dataset.do), ["mark", "zoom", "restart", "close"]);
  assert.equal(detail.querySelector("[data-directory]").dataset.directory, "restart");
  for (const target of detail.querySelectorAll("[data-tile]")) {
    app.dispatch(sidebar, "mousedown", { target, preventDefault() {} });
    assert.deepEqual(app.sent.at(-1), { t: "tile", id: 2, do: target.dataset.do });
  }
  snapshot.topInset = 60;
  snapshot.sidebar.items[0].line = "Still working";
  app.apply(snapshot);
  assert.equal(sidebar.htmlWrites, shellWrites);
  assert.equal(byID(app, "browser-host"), browser);
  assert.equal(view.querySelectorAll(".change").length, 8);
  assert.ok(list.children[1].querySelector(".tile-detail"));
});

test("window controls invoke the native window actions", () => {
  const app = runtime();
  const appbar = byID(app, "appbar");
  const buttons = appbar.querySelectorAll("[data-window]");
  assert.equal(buttons.length, 3);
  for (const button of buttons) app.dispatch(appbar, "click", { target: button.firstElementChild });
  assert.deepEqual(app.windowActions, ["Minimise", "ToggleMaximise", "Close"]);
  assert.equal(app.sent.length, 0);
});

test("reduced motion disables initial and live terminal cursor blinking", () => {
  for (const reducedMotion of [true, false]) {
    const app = runtime({ reducedMotion });
    app.apply(state([pane(1), pane(2)]));
    assert.deepEqual(app.mediaQueries, ["(prefers-reduced-motion: reduce)"]);
    for (const terminal of app.terminals) assert.equal(terminal.options.cursorBlink, !reducedMotion);
    app.setReducedMotion(!reducedMotion);
    for (const terminal of app.terminals) assert.equal(terminal.options.cursorBlink, reducedMotion);
    const next = state([pane(3)]);
    next.alive = [1, 2, 3];
    app.apply(next);
    assert.equal(app.panes.get(1).card.hidden, true);
    assert.equal(app.panes.get(3).term.options.cursorBlink, reducedMotion);
    app.setReducedMotion(true);
    for (const terminal of app.terminals) assert.equal(terminal.options.cursorBlink, false);
    app.setReducedMotion(false);
    for (const terminal of app.terminals) assert.equal(terminal.options.cursorBlink, true);
  }
});

test("tile menu routes live and exited actions to its own pane", () => {
  const app = runtime();
  const snapshot = state([pane(1), pane(2)]);
  app.apply(snapshot);
  const menu = openMenu(app, 2);
  const liveActions = ["mark", "splitBeside", "splitBelow", "zoom", "close"];
  assert.deepEqual(menu.querySelectorAll(".menu-action").map((node) => node.dataset.do), liveActions);
  for (const action of liveActions) {
    if (menu.hidden) openMenu(app, 2);
    const button = menu.querySelectorAll(".menu-action").find((node) => node.dataset.do === action);
    assert.equal(button.getAttribute("role"), "menuitem");
    app.dispatch(menu, "click", { target: button.firstElementChild });
    assert.deepEqual(app.sent.at(-1), { t: "tile", id: 2, do: action });
    assert.equal(menu.hidden, true);
    assert.equal(menuTrigger(app, 2).getAttribute("aria-expanded"), "false");
  }
  snapshot.panes[0].marked = true;
  snapshot.panes[0].exited = true;
  snapshot.panes[0].exitCode = 1;
  snapshot.status.zoom = true;
  app.apply(snapshot);
  openMenu(app);
  assert.match(menu.textContent, /Unmark tile/);
  assert.match(menu.textContent, /Restore tile/);
  const restart = menu.querySelectorAll(".menu-action").find((node) => node.dataset.do === "restart");
  assert.ok(restart);
  app.dispatch(menu, "click", { target: restart });
  assert.deepEqual(app.sent.at(-1), { t: "tile", id: 1, do: "restart" });
  assert.equal(menu.hidden, true);
});

test("tile menu trigger accepts keyboard activation", () => {
  const app = runtime();
  app.apply(state());
  const trigger = menuTrigger(app);
  trigger.focus();
  app.dispatch(byID(app, "cards"), "click", { target: trigger, detail: 0, preventDefault() {}, stopPropagation() {} });
  assert.equal(byID(app, "tile-menu").hidden, false);
  assert.ok(app.document.activeElement === byID(app, "tile-menu").querySelector(".menu-action"));
});

test("tile menu keeps keyboard focus across background state updates", () => {
  const app = runtime();
  const snapshot = state();
  app.apply(snapshot);
  const menu = openMenu(app);
  const items = menu.querySelectorAll(".menu-action");
  assert.equal(app.document.activeElement, items[0]);
  app.apply(structuredClone(snapshot));
  assert.equal(app.document.activeElement, items[0]);
  assert.equal(menu.querySelector(".menu-action"), items[0]);
  press(app, "ArrowDown");
  assert.equal(app.document.activeElement, items[1]);
  press(app, "End");
  assert.equal(app.document.activeElement, items.at(-1));
  press(app, "ArrowDown");
  assert.equal(app.document.activeElement, items[0]);
  press(app, "ArrowUp");
  assert.equal(app.document.activeElement, items.at(-1));
  press(app, "Home");
  assert.equal(app.document.activeElement, items[0]);
  press(app, "Escape");
  assert.equal(menu.hidden, true);
  assert.ok(app.document.activeElement === menuTrigger(app), "Escape returns focus to the trigger");
  app.apply(structuredClone(snapshot));
  assert.ok(app.document.activeElement === menuTrigger(app), "background state retains trigger focus");
  assert.equal(app.sent.filter((message) => message.t === "key").length, 0);
});

test("tile menu clamps to the viewport and dismisses outside or on resize", () => {
  const app = runtime();
  const snapshot = state();
  app.apply(snapshot);
  const menu = byID(app, "tile-menu");
  menu.rect = { left: 0, top: 0, width: 224, height: 252 };
  menuTrigger(app).rect = { left: 1370, top: 870, width: 24, height: 24 };
  openMenu(app);
  assert.equal(css(menu, "left"), "1168px");
  assert.equal(css(menu, "top"), "640px");
  app.dispatch(app.document, "pointerdown", { target: menu.querySelector(".menu-action") });
  assert.equal(menu.hidden, false);
  app.dispatch(app.document, "pointerdown", { target: app.document.body });
  assert.equal(menu.hidden, true);
  openMenu(app);
  openMenu(app);
  assert.equal(menu.hidden, true);
  openMenu(app);
  app.dispatchWindow("resize");
  assert.equal(menu.hidden, true);
  app.advance(40);
  assert.deepEqual(app.sent.find((message) => message.t === "metrics"), {
    t: "metrics", cellW: 8, cellH: 16, pixelW: 1400, pixelH: 900,
    topInset: 54, bottomInset: 44, titleHeight: 48, contentPadding: 14,
  });
});

test("tile menu dismisses for hidden panes and modal chrome", () => {
  for (const modal of ["help", "palette", "prompt", "welcome", "session"]) {
    const app = runtime();
    const snapshot = state();
    app.apply(snapshot);
    const menu = openMenu(app);
    if (modal === "help") snapshot.help = [{ name: "Keys", rows: [["a", "Open"]] }];
    if (modal === "palette") snapshot.palette = { query: "", items: [] };
    if (modal === "prompt") snapshot.prompt = { text: "", targets: ["Agent 1"], cursor: 0 };
    if (modal === "welcome") snapshot.welcome = { agents: [], keys: [] };
    if (modal === "session") {
      snapshot.panes = [pane(2)];
      snapshot.alive = [1, 2];
      snapshot.terminals.push({ id: 2, generation: 1, cols: 58, rows: 17 });
      snapshot.rail.active = 1;
    }
    app.apply(snapshot);
    assert.equal(menu.hidden, true, modal);
  }
});

test("terminal pointer coordinates exclude app chrome", () => {
  const app = runtime();
  const snapshot = state();
  app.apply(snapshot);
  const item = snapshot.panes[0];
  const event = {
    target: app.panes.get(item.id).termEl,
    clientX: snapshot.pad + (item.ix + 3) * snapshot.cellW + 1,
    clientY: snapshot.pad + snapshot.topInset + (item.iy + 2) * snapshot.cellH + 1,
    button: 0, ctrlKey: false, altKey: false, shiftKey: false,
    preventDefault() {}, stopPropagation() {},
  };
  app.dispatch(byID(app, "cards"), "mousedown", event);
  assert.deepEqual(app.sent.at(-1), {
    t: "mouse", kind: "down", x: item.ix + 3, y: item.iy + 2,
    button: 0, ctrl: false, alt: false, shift: false,
  });
});

test("terminal generations retain byte order and discard stale data", () => {
  const app = runtime();
  app.write(1, bytes("first"), 2);
  app.write(1, bytes("stale"), 1);
  app.write(1, bytes("second"), 2);
  assert.equal(app.early.get(1).generation, 2);
  app.apply(state([pane(1, 2)]));
  const term = app.panes.get(1).term;
  assert.deepEqual(term.writes.map((write) => write.bytes.toString()), ["first", "second"]);
  assert.ok(term.writes.every((write) => write.cols === 58 && write.rows === 17));
  app.write(1, bytes("old"), 1);
  app.write(1, bytes("third"), 2);
  app.write(1, bytes("new"), 3);
  app.apply(state([pane(1, 3)]));
  assert.equal(term.disposed, true);
  assert.deepEqual(app.panes.get(1).term.writes.map((write) => write.bytes.toString()), ["new"]);
  assert.equal(term.writes.at(-1).bytes.toString(), "third");
});

test("sidebar delegates nested tile and detail clicks", () => {
  const app = runtime();
  app.apply(state([pane(1), pane(2)]));
  const sidebar = byID(app, "sidebar");
  const view = byID(app, "side-view");
  const wrapper = view.querySelector(".tile-list").firstElementChild.nextElementSibling;
  app.dispatch(sidebar, "mousedown", { target: wrapper.querySelector(".row-name"), preventDefault() {} });
  assert.deepEqual(app.sent.at(-1), { t: "focus", id: 2 });
  const detail = wrapper.querySelector(".tile-detail");
  assert.ok(detail);
  app.dispatch(sidebar, "mousedown", { target: detail.querySelector("[data-tile]"), preventDefault() {} });
  assert.deepEqual(app.sent.at(-1), { t: "tile", id: 2, do: "mark" });
  const tab = byID(app, "side-tabs").children[1];
  app.dispatch(sidebar, "mousedown", { target: tab.firstElementChild, preventDefault() {} });
  assert.deepEqual(app.sent.at(-1), { t: "side", tab: "browser" });
});

test("geometry reaches the terminal before the next byte event", () => {
  const app = runtime();
  const snapshot = state();
  app.emit("feather:state", snapshot);
  snapshot.panes[0].iw = 72;
  snapshot.panes[0].ih = 22;
  snapshot.terminals[0].cols = 72;
  snapshot.terminals[0].rows = 22;
  app.emit("feather:state", snapshot);
  app.emit("feather:data", { id: 1, generation: 1, b64: bytes("resized") });
  assert.equal(app.panes.get(1).term.writes.at(-1).cols, 72);
  assert.equal(app.panes.get(1).term.writes.at(-1).rows, 22);
});

test("hidden sessions retain scrollback and resume the same terminal", () => {
  const app = runtime();
  const first = state();
  first.panes[0].scroll = 4;
  app.apply(first);
  const term = app.panes.get(1).term;
  const second = state([pane(2)]);
  second.alive = [1, 2];
  second.rail.active = 1;
  app.apply(second);
  app.write(1, bytes("hidden output"), 1);
  assert.equal(app.panes.get(1).card.hidden, true);
  assert.equal(term.disposed, false);
  first.alive = [1, 2];
  app.apply(first);
  assert.equal(app.panes.get(1).term, term);
  assert.equal(app.panes.get(1).card.hidden, false);
  assert.equal(term.writes.at(-1).bytes.toString(), "hidden output");
  assert.deepEqual(term.scrolls, [96]);
  first.alive = [1];
  app.apply(first);
  assert.equal(app.panes.has(2), false);
});

test("hidden terminals resize before subsequent output", () => {
  const app = runtime();
  const first = state();
  app.apply(first);
  const term = app.panes.get(1).term;
  const second = state([pane(2)]);
  second.alive = [1, 2];
  second.terminals = [
    { id: 1, generation: 1, cols: 72, rows: 22 },
    { id: 2, generation: 1, cols: 58, rows: 17 },
  ];
  app.emit("feather:state", second);
  app.emit("feather:data", { id: 1, generation: 1, b64: bytes("hidden resize") });
  assert.equal(term.writes.at(-1).cols, 72);
  assert.equal(term.writes.at(-1).rows, 22);
  assert.equal(app.panes.get(1).card.hidden, true);
  assert.equal(term.disposed, false);
  app.emit("feather:data", { id: 1, generation: 2, b64: bytes("new generation") });
  second.terminals[0] = { id: 1, generation: 2, cols: 90, rows: 26 };
  app.emit("feather:state", second);
  const replacement = app.panes.get(1).term;
  assert.equal(term.disposed, true);
  assert.equal(replacement.writes.at(-1).bytes.toString(), "new generation");
  assert.equal(replacement.writes.at(-1).cols, 90);
  assert.equal(app.panes.get(1).card.hidden, true);
  app.write(1, bytes("stale"), 1);
  assert.equal(replacement.writes.length, 1);
});

test("unseen terminal bytes retain each intermediate size", () => {
  const app = runtime({ deferWrites: true });
  const snapshot = state([pane(2)]);
  snapshot.alive = [1, 2];
  snapshot.terminals = [{ id: 1, generation: 1, cols: 40, rows: 10 }];
  app.emit("feather:state", snapshot);
  const term = app.panes.get(1).term;
  assert.equal(app.panes.get(1).card.hidden, true);
  app.emit("feather:data", { id: 1, generation: 1, b64: bytes("narrow") });
  snapshot.terminals[0] = { id: 1, generation: 1, cols: 80, rows: 20 };
  app.emit("feather:state", snapshot);
  app.emit("feather:data", { id: 1, generation: 1, b64: bytes("wide") });
  snapshot.terminals[0] = { id: 1, generation: 1, cols: 60, rows: 15 };
  app.emit("feather:state", snapshot);
  app.emit("feather:data", { id: 1, generation: 1, b64: bytes("middle") });
  assert.equal(app.early.has(1), false);
  term.flush();
  assert.deepEqual(term.writes.map(({ bytes, cols, rows }) => [bytes.toString(), cols, rows]), [
    ["narrow", 40, 10], ["wide", 80, 20], ["middle", 60, 15],
  ]);
  const visible = pane();
  visible.iw = 60;
  visible.ih = 15;
  snapshot.panes = [visible];
  app.emit("feather:state", snapshot);
  assert.equal(app.panes.get(1).term, term);
  assert.equal(app.panes.get(1).card.hidden, false);
  app.write(1, bytes("tail"), 1);
  visible.scroll = 3;
  app.emit("feather:state", snapshot);
  assert.equal(term.scrolls.length, 0);
  term.flush();
  assert.deepEqual(term.scrolls, [97]);
});

test("reveal corrects scroll after the renderer updates its viewport", () => {
  const app = runtime();
  const first = state();
  app.apply(first);
  const term = app.panes.get(1).term;
  const hidden = state([pane(2)]);
  hidden.alive = [1, 2];
  hidden.terminals.push({ id: 1, generation: 1, cols: 40, rows: 12 });
  app.apply(hidden);
  first.panes[0].iw = 40;
  first.panes[0].ih = 12;
  first.terminals[0].cols = 40;
  first.terminals[0].rows = 12;
  app.apply(first);
  term.buffer.active.viewportY = term.buffer.active.baseY - 10;
  app.advance(32);
  assert.equal(term.buffer.active.viewportY, term.buffer.active.baseY);
  first.panes[0].scroll = 5;
  app.apply(first);
  app.apply(hidden);
  app.apply(first);
  term.buffer.active.viewportY = term.buffer.active.baseY - 10;
  app.advance(32);
  assert.equal(term.buffer.active.viewportY, term.buffer.active.baseY - 5);
});

test("visible chrome focus and unchanged overlays survive state updates", () => {
  const app = runtime();
  const snapshot = browserState();
  app.apply(snapshot);
  const field = byID(app, "browser-host").querySelector(".web-input");
  field.focus();
  app.resetCounts();
  snapshot.help = [{ name: "Keys", rows: [["a", "Open"]] }];
  app.apply(snapshot);
  const panel = byID(app, "overlay").firstElementChild;
  app.apply(structuredClone(snapshot));
  assert.equal(app.document.activeElement, field);
  assert.equal(app.counts.focus, 0);
  assert.equal(byID(app, "overlay").firstElementChild, panel);
  app.document.activeElement = app.document.body;
  app.apply(snapshot);
  assert.equal(app.document.activeElement, app.panes.get(1).term.textarea);
});

test("browser screenshots stay serialized across owner switches", () => {
  const app = runtime();
  app.apply(browserState());
  app.advance(0);
  assert.equal(frames(app).length, 1);
  assert.equal(frames(app)[0].owner, "1:1");
  app.apply(browserState("2:1"));
  app.advance(500);
  assert.equal(frames(app).length, 1);
  app.emit("feather:browser", { action: "frame", owner: "2:1", value: { data: "other" } });
  app.advance(500);
  assert.equal(frames(app).length, 1);
  app.emit("feather:browser", { action: "frame", owner: "1:1", value: { data: "first" } });
  app.advance(0);
  assert.equal(frames(app).length, 2);
  assert.equal(frames(app)[1].owner, "2:1");
  app.emit("feather:browser", { action: "frame", owner: "2:1", error: "browser queue is full" });
  app.advance(350);
  assert.equal(frames(app).length, 3);
});

test("browser avoids duplicate images and viewport requests", () => {
  const app = runtime();
  const snapshot = browserState();
  app.apply(snapshot);
  app.advance(0);
  const resizeCount = app.sent.filter((msg) => msg.request?.action === "resize").length;
  app.resizeBrowser();
  app.apply(structuredClone(snapshot));
  app.resizeBrowser();
  assert.equal(app.sent.filter((msg) => msg.request?.action === "resize").length, resizeCount);
  const frame = { action: "frame", owner: "1:1", value: { data: "same" } };
  app.emit("feather:browser", frame);
  app.emit("feather:browser", frame);
  assert.equal(app.counts.src, 1);
  snapshot.sidebar.browserTabs = snapshot.sidebar.browserTabs.filter((tab) => tab.owner !== "1:1");
  app.apply(snapshot);
  assert.equal(app.browserFrames.has("1:1"), false);
  app.emit("feather:browser", frame);
  assert.equal(app.browserFrames.has("1:1"), false);
});

test("browser polling pauses when hidden and resumes when visible", () => {
  const app = runtime();
  app.apply(browserState());
  app.advance(0);
  app.document.hidden = true;
  app.dispatch(app.document, "visibilitychange");
  app.emit("feather:browser", { action: "frame", owner: "1:1", value: { data: "frame" } });
  app.advance(1000);
  assert.equal(frames(app).length, 1);
  app.document.hidden = false;
  app.dispatch(app.document, "visibilitychange");
  app.advance(0);
  assert.equal(frames(app).length, 2);
  const hidden = browserState();
  hidden.sidebar.tab = "tiles";
  app.apply(hidden);
  app.emit("feather:browser", { action: "frame", owner: "1:1", value: { data: "frame" } });
  app.advance(1000);
  assert.equal(frames(app).length, 2);
});

test("browser restores its viewport after an agent resizes away", () => {
  const app = runtime();
  app.apply(browserState());
  app.advance(0);
  app.apply(browserState("2:1"));
  app.advance(0);
  const restored = browserState();
  restored.sidebar.browserTabs[0].width = 1200;
  restored.sidebar.browserTabs[0].height = 900;
  const before = app.sent.filter((msg) => msg.owner === "1:1" && msg.request?.action === "resize").length;
  app.apply(restored);
  app.advance(0);
  const resizes = app.sent.filter((msg) => msg.owner === "1:1" && msg.request?.action === "resize");
  assert.equal(resizes.length, before + 1);
  assert.equal(resizes.at(-1).request.width, 640);
  assert.equal(resizes.at(-1).request.height, 480);
  restored.sidebar.open = false;
  app.apply(restored);
  restored.sidebar.open = true;
  app.apply(restored);
  app.advance(0);
  assert.equal(app.sent.filter((msg) => msg.owner === "1:1" && msg.request?.action === "resize").length, before + 2);
});

test("browser input stays with its selected owner", () => {
  const app = runtime();
  const snapshot = browserState("2:1");
  app.apply(snapshot);
  const viewport = byID(app, "browser-viewport");
  const image = byID(app, "browser-image");
  image.rect = { left: 10, top: 20, width: 320, height: 240 };
  image.naturalWidth = 640;
  image.naturalHeight = 480;
  app.dispatch(image, "pointerdown", { clientX: 170, clientY: 140, button: 0, buttons: 1, preventDefault() {} });
  assert.deepEqual(app.sent.at(-1), {
    t: "browserAction", owner: "2:1", request: { action: "pointer", kind: "mousePressed", button: "left", buttons: 1, x: 320, y: 240 },
  });
  app.dispatch(viewport, "keydown", { key: "x", preventDefault() {}, stopPropagation() {} });
  assert.deepEqual(app.sent.at(-1), { t: "browserAction", owner: "2:1", request: { action: "text", text: "x" } });
  app.dispatch(viewport, "paste", { clipboardData: { getData: () => "pasted" }, preventDefault() {} });
  assert.deepEqual(app.sent.at(-1), { t: "browserAction", owner: "2:1", request: { action: "text", text: "pasted" } });
  const address = byID(app, "browser-host").querySelector(".web-input");
  address.focus();
  address.value = "typing a new address";
  app.apply(snapshot);
  assert.equal(address.value, "typing a new address");
  address.value = "example.org/path";
  const form = byID(app, "browser-address");
  assert.ok(form.children.some((node) => node.tagName === "BUTTON" && node.getAttribute("type") === "submit"));
  app.dispatch(form, "submit", { preventDefault() {} });
  assert.deepEqual(app.sent.at(-1), { t: "browserAction", owner: "2:1", request: { action: "open", url: "https://example.org/path" } });
});

test("leaving the address bar returns keys to the terminal", () => {
  const app = runtime();
  const snapshot = browserState();
  app.apply(snapshot);
  const address = byID(app, "browser-host").querySelector(".web-input");
  address.focus();
  const tiles = byID(app, "side-tabs").firstElementChild;
  app.dispatch(byID(app, "sidebar"), "mousedown", { target: tiles, preventDefault() {} });
  assert.deepEqual(app.sent.at(-1), { t: "side", tab: "tiles" });
  snapshot.sidebar.tab = "tiles";
  app.emit("feather:state", snapshot);
  assert.equal(app.document.activeElement, app.panes.get(1).term.textarea);
  app.dispatch(app.document, "keydown", { key: "x", ctrlKey: false, altKey: false, shiftKey: false, metaKey: false, preventDefault() {}, stopPropagation() {} });
  assert.deepEqual(app.sent.at(-1), { t: "key", key: "x", ctrl: false, alt: false, shift: false, meta: false });
});

test("bundled xterm resynchronizes its scrollbar after a hidden resize", () => {
  const file = path.join(__dirname, "..", "assets", "vendor", "xterm.js");
  const bundle = fs.readFileSync(file, "utf8");
  const entry = "e.Terminal=u})(),s})()));";
  assert.equal(bundle.split(entry).length, 2);
  const context = vm.createContext({ module: { exports: {} }, exports: {}, console, process, performance, queueMicrotask, setTimeout, clearTimeout });
  context.self = context;
  vm.runInContext(bundle.replace(entry, "e.Terminal=u})(),s.testRequire=i,s})()));"), context, { displayErrors: false });
  const requireModule = context.module.exports.testRequire;
  const { Emitter } = requireModule(802);
  const { RenderService } = requireModule(5783);
  const node = () => ({ style: {}, appendChild() {}, remove() {} });
  requireModule(8234).SmoothScrollableElement = class {
    constructor(element, options, scrollable) {
      this.scrollable = scrollable;
      this.onScroll = scrollable.onScroll;
      this.element = node();
    }
    getDomNode() { return this.element; }
    setScrollDimensions(value) { this.scrollable.setScrollDimensions(value); }
    setScrollPosition(value) { this.scrollable.setScrollPositionSmooth(value, value.reuseAnimation); }
    getScrollPosition() { return this.scrollable.getCurrentScrollPosition(); }
    updateOptions() {}
    dispose() {}
  };
  const { Viewport } = requireModule(4017);
  const changes = new Emitter();
  const resizes = new Emitter();
  const ignored = new Emitter();
  const frames = [];
  const calls = [];
  let pendingResize;
  const dimensions = { css: { canvas: { width: 820, height: 496 }, cell: { height: 16 } } };
  const renderService = Object.assign(Object.create(RenderService.prototype), {
    _renderer: { value: { dimensions, handleResize(cols, rows) { dimensions.css.canvas.height = rows * 16; calls.push("resize"); } } },
    _charSizeService: { hasValidSize: true },
    _isPaused: false,
    _needsFullRefresh: false,
    _rowCount: 31,
    _canvasWidth: 820,
    _canvasHeight: 496,
    _onDimensionsChange: changes,
    onDimensionsChange: changes.event,
    _pausedResizeTask: { set(callback) { pendingResize = callback; }, flush() { pendingResize?.(); pendingResize = null; } },
    _renderDebouncer: { addRefreshCallback(callback) { frames.push(callback); return frames.length; } },
    refreshRows() { calls.push("refresh"); },
  });
  changes.event(() => calls.push("dimensions"));
  const buffer = { ydisp: 34, ybase: 34, lines: { length: 65 } };
  const bufferService = { buffer, onResize: resizes.event, onScroll: ignored.event, buffers: { onBufferActivate: ignored.event } };
  const options = {
    rawOptions: { smoothScrollDuration: 0 },
    onSpecificOptionChange: () => ({ dispose() {} }),
    onMultipleOptionChange: () => ({ dispose() {} }),
  };
  const colors = { background: { css: "black" }, scrollbarSliderBackground: { css: "gray" }, scrollbarSliderHoverBackground: { css: "gray" }, scrollbarSliderActiveBackground: { css: "gray" } };
  const viewport = new Viewport(node(), node(), bufferService, { window: {}, mainDocument: { createElement: node } }, { onProtocolChange: ignored.event }, { onChangeColors: ignored.event, colors }, options, renderService);
  viewport.onRequestScrollLines((lines) => { buffer.ydisp += lines; });
  const flush = () => { while (frames.length) frames.shift()(); };

  viewport.queueSync();
  flush();
  assert.equal(viewport._scrollableElement.getScrollPosition().scrollTop, 34 * 16);
  renderService._handleIntersectionChange({ isIntersecting: false });
  buffer.ydisp = buffer.ybase = 60;
  buffer.lines.length = 81;
  renderService.resize(46, 21);
  renderService.handleResize(46, 21);
  resizes.fire();
  flush();
  assert.equal(buffer.ydisp, 50);
  viewport.scrollToLine(buffer.ybase);
  assert.equal(buffer.ydisp, 50);

  calls.length = 0;
  renderService._handleIntersectionChange({ isIntersecting: true });
  assert.deepEqual(calls, ["resize", "dimensions", "refresh"]);
  flush();
  assert.equal(viewport._scrollableElement.getScrollPosition().height, 21 * 16);
  viewport.scrollToLine(buffer.ybase);
  assert.equal(buffer.ydisp, 60);
  viewport.scrollToLine(buffer.ybase - 5);
  assert.equal(buffer.ydisp, 55);
  viewport.dispose();
  changes.fire(dimensions);
  assert.equal(frames.length, 0);
});

async function typographyChecks() {
  const microtasks = async () => { for (let i = 0; i < 8; i++) await Promise.resolve(); };
  const frames = async (app, count = 40) => {
    for (let i = 0; i < count; i++) {
      await microtasks();
      app.advance(16);
      await microtasks();
    }
  };
  const complete = async (app, promise) => {
    let settled = false;
    let result;
    let failure;
    promise.then((value) => { settled = true; result = value; }, (error) => { settled = true; failure = error; });
    for (let i = 0; i < 40 && !settled; i++) await frames(app, 1);
    assert.ok(settled, "font measurement completed within its retry window");
    if (failure) throw failure;
    return result;
  };

  {
    const app = runtime({ deferFonts: true });
    const font = { family: '"JetBrains Mono", monospace', size: 14 };
    const pending = app.measureCell(font);
    await microtasks();
    assert.deepEqual(app.fontLoads, ['14px "JetBrains Mono", monospace', '700 14px "JetBrains Mono", monospace']);
    assert.equal(app.terminals.length, 0);
    app.releaseFonts((value) => !value.startsWith("700 "));
    await microtasks();
    assert.equal(app.terminals.length, 0, "bold font must load before measuring");
    app.releaseFonts();
    const measured = await complete(app, pending);
    assert.equal(measured.w, 8.4);
    assert.equal(measured.h, 17.5);
    assert.equal(app.terminals[0].options.fontFamily, font.family);
    assert.equal(app.terminals[0].options.lineHeight, 1.25);
    assert.equal(app.terminals[0].disposed, true);
    assert.equal(byID(app, "probe").children.length, 0);
    console.log("PASS terminal measurement waits for regular and bold fonts");
  }

  {
    const app = runtime({ deferFonts: true });
    const started = app.hello();
    await microtasks();
    assert.equal(app.sent.filter((message) => message.t === "hello").length, 0);
    app.releaseFonts();
    await complete(app, started);
    const hello = app.sent.find((message) => message.t === "hello");
    assert.equal(hello.cellW, 8.4);
    assert.equal(hello.cellH, 17.5);
    const snapshot = state();
    snapshot.font.family = '"JetBrains Mono", monospace';
    snapshot.cellW = hello.cellW;
    snapshot.cellH = hello.cellH;
    app.apply(snapshot);
    await microtasks();
    assert.equal(app.fontLoads.length, 2, "matching startup font stays cached");
    assert.equal(app.panes.get(1).term.options.lineHeight, app.terminals[0].options.lineHeight);
    assert.equal(app.panes.get(1).term.options.fontFamily, app.terminals[0].options.fontFamily);
    assert.equal(app.panes.get(1).term.options.fontSize, app.terminals[0].options.fontSize);
    console.log("PASS startup metrics and terminals share the loaded font and line height");
  }

  for (const available of [true, false]) {
    const app = runtime({ deferFonts: true, fontsAvailable: available });
    const pending = app.measureCell({ family: "monospace", size: 14 });
    if (available) app.releaseFonts(() => true, new Error("test font unavailable"));
    const measured = await complete(app, pending);
    assert.equal(measured.h, 17.5);
    if (available) assert.match(app.reports.join("\n"), /font fallback/);
    assert.equal(app.terminals[0].disposed, true);
  }
  console.log("PASS font fallback still measures a usable terminal");

  for (const simultaneous of [true, false]) {
    const app = runtime({ deferFonts: true });
    const snapshot = state();
    app.apply(snapshot);
    const terminal = app.panes.get(1).term;
    const first = structuredClone(snapshot);
    first.font = { family: "Font A", size: 16 };
    const latest = structuredClone(snapshot);
    latest.font = { family: "Font B", size: 20 };
    app.apply(first);
    app.apply(latest);
    assert.equal(app.fontLoads.length, 4);
    app.releaseFonts((font) => simultaneous || font.includes("Font B"));
    await frames(app);
    if (!simultaneous) {
      app.releaseFonts();
      await frames(app);
    }
    const metrics = app.sent.filter((message) => message.t === "metrics");
    assert.equal(metrics.length, 1, `latest font wins after ${simultaneous ? "simultaneous" : "reversed"} loading`);
    assert.equal(metrics[0].cellW, 12);
    assert.equal(metrics[0].cellH, 25);
    assert.equal(terminal.options.fontFamily, "Font B");
    assert.equal(terminal.options.fontSize, 20);
    assert.equal(terminal.options.lineHeight, 1.25);
    assert.equal(byID(app, "probe").children.length, 0);
    assert.ok(app.terminals.filter((term) => term.isProbe).every((term) => term.disposed));
    app.apply(structuredClone(latest));
    await microtasks();
    assert.equal(app.fontLoads.length, 4, "unchanged fonts do not remeasure");
  }
  console.log("PASS concurrent font changes preserve only the latest metrics");
}

async function realTerminalChecks() {
  global.self = globalThis;
  const { Terminal } = require(path.join(__dirname, "..", "assets", "vendor", "xterm.js"));
  const app = runtime({ TerminalEngine: Terminal });
  const visible = pane();
  visible.iw = 82;
  visible.ih = 31;
  const first = state([visible]);
  app.apply(first);
  const term = app.panes.get(1).term;
  const transcript = Array.from({ length: 70 }, (_, i) => `line ${i + 1} of scrollback, wide enough to show wrapping behaviour clearly\r\n`).join("");
  app.write(1, bytes(transcript + "Latest question: Shall I fold them together? (y/n)\r\n"), 1);
  await term.settle();
  assert.equal(term.buffer.active.viewportY, term.buffer.active.baseY);

  const hidden = state([pane(2)]);
  hidden.alive = [1, 2];
  hidden.terminals.push({ id: 1, generation: 1, cols: 46, rows: 21 });
  app.apply(hidden);
  await term.settle();
  assert.equal(term.cols, 46);
  assert.equal(term.rows, 21);
  assert.equal(term.buffer.active.viewportY, term.buffer.active.baseY);
  term.engine.scrollToLine(term.buffer.active.baseY - 10);
  visible.iw = 46;
  visible.ih = 21;
  first.terminals[0].cols = 46;
  first.terminals[0].rows = 21;
  first.alive = [1, 2];
  app.apply(first);
  await term.settle();
  assert.equal(term.buffer.active.viewportY, term.buffer.active.baseY);
  const tail = Array.from({ length: term.rows }, (_, i) => term.buffer.active.getLine(term.buffer.active.viewportY + i)?.translateToString(true) || "").join("\n");
  assert.match(tail, /Latest question/);

  visible.scroll = 5;
  app.apply(first);
  await term.settle();
  app.apply(hidden);
  term.engine.scrollToBottom();
  app.apply(first);
  await term.settle();
  assert.equal(term.buffer.active.viewportY, Math.max(0, term.buffer.active.baseY - 5));

  app.write(1, bytes("before resize\r\n"), 1);
  visible.iw = 35;
  visible.ih = 18;
  first.terminals[0].cols = 35;
  first.terminals[0].rows = 18;
  app.apply(first);
  app.write(1, bytes("after resize\r\n"), 1);
  await term.settle();
  assert.equal(term.writes.at(-2).cols, 46);
  assert.equal(term.writes.at(-1).cols, 35);
  visible.scroll = 0;
  app.apply(first);
  await term.settle();
  app.apply(hidden);
  term.engine.scrollLines(-5);
  hidden.terminals.at(-1).cols = 35;
  hidden.terminals.at(-1).rows = 250;
  app.apply(hidden);
  await term.settle();
  assert.equal(term.buffer.active.viewportY, term.buffer.active.baseY);
  app.write(1, bytes(transcript.repeat(5)), 1);
  await term.settle();
  assert.equal(term.buffer.active.viewportY, term.buffer.active.baseY);
  for (const terminal of app.terminals) terminal.dispose();
  console.log("PASS bundled xterm preserves reflow, hidden viewport and queued resize order");
}

typographyChecks().then(realTerminalChecks).catch((error) => { console.error(error); process.exitCode = 1; });
