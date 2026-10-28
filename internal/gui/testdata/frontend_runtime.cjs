const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(require.main === module ? process.argv[2] : path.join(__dirname, "..", "assets", "app.js"), "utf8")
  .replace(/^import\s+\{[^}]+\}\s+from\s+"\/wails\/runtime\.js";/m, "")
  .replace(/^import\s+\{[^}]+\}\s+from\s+"\/git\.js";/m, "")
  .replace(/^import\s+\{[^}]+\}\s+from\s+"\/voice\.js";/m, "")
  .replace(/^import\s+\{[^}]+\}\s+from\s+"\/backgrounds\.js";/m, "")
  .replace(/^import\s+\{[^}]+\}\s+from\s+"\/settings\.js";/m, "")
  .replace('hello().catch((err) => report("startup failed: " + (err?.stack || err)));', "");

function runtime({ deferWrites = false, TerminalEngine = null, deferFonts = false, fontsAvailable = true, reducedMotion = false, realGit = false, clipboardReader = async () => "", storage = new Map(), onSend = null, recordWrites = true } = {}) {
  const counts = { html: 0, styles: 0, layout: 0, focus: 0, blur: 0, resize: 0, src: 0 };
  const renderWork = { escapes: 0, text: 0 };
  const events = new Map();
  const windowEvents = new Map();
  const windowActions = [];
  const fontLoads = [];
  const pendingFonts = [];
  const reports = [];
  const motionListeners = [];
  const mediaQueries = [];
  const animations = [];
  const motionQuery = {
    matches: reducedMotion,
    addEventListener(name, listener) { if (name === "change") motionListeners.push(listener); },
  };
  const sent = [];
  const gitCalls = { contexts: [], updates: [], results: [], branches: 0, focused: 0, destroyed: 0 };
  const gitWork = { diffs: 0, lines: 0 };
  const timers = new Map();
  const terminals = [];
  const images = [];
  const observers = [];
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
      this.disabled = false;
      this.inert = false;
      this.tabIndex = ["BUTTON", "INPUT", "TEXTAREA"].includes(this.tagName) ? 0 : -1;
      this.value = "";
      this.scrollTop = 0;
      this.htmlWrites = 0;
      this._html = "";
      this._text = "";
      this._content = [];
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
      this._text = "";
      this._content = [];
      const stack = [this];
      for (const token of value.match(/<[^>]+>|[^<]+/g) || []) {
        if (token.startsWith("</")) { if (stack.length > 1) stack.pop(); continue; }
        if (!token.startsWith("<")) { stack.at(-1)._text += token; stack.at(-1)._content.push(token); continue; }
        const match = token.match(/^<([\w-]+)/);
        if (!match) continue;
        const child = new Element(match[1]);
        for (const attr of token.slice(match[0].length, -1).matchAll(/([\w-]+)(?:="([^"]*)")?/g)) {
          const [, name, value = ""] = attr;
          child.attributes[name] = value;
          if (name === "id") child.id = value;
          if (name === "class") child.className = value;
          if (name === "hidden") child.hidden = true;
          if (name === "disabled") child.disabled = true;
          if (name === "tabindex") child.tabIndex = Number(value);
          if (name === "value") child.value = value;
          if (name.startsWith("data-")) child.dataset[name.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase())] = value;
        }
        stack.at(-1).appendChild(child);
        if (!token.endsWith("/>") && !["INPUT", "IMG", "BR", "HR", "META", "LINK"].includes(child.tagName)) stack.push(child);
      }
    }
    get innerHTML() { return this._html; }
    set textContent(value) { renderWork.text++; this._text = value; for (const child of this.children) child.parentNode = null; this.children = []; this._content = [value]; }
    get textContent() { return this._content.map(part => typeof part === "string" ? part : part.textContent).join(""); }
    set src(value) { counts.src++; this.attributes.src = value; }
    get src() { return this.attributes.src || ""; }
    // Canvas stub: the overview paints its dome on one, and the tests care that
    // it is driven without NaNs, not what it looks like.
    getContext() {
      if (this.tagName !== "CANVAS") return null;
      this.canvasCalls ??= [];
      const record = (name) => (...args) => { this.canvasCalls.push([name, ...args]); };
      return {
        setTransform: record("setTransform"), clearRect: record("clearRect"), beginPath: record("beginPath"),
        moveTo: record("moveTo"), lineTo: record("lineTo"), closePath: record("closePath"), rect: record("rect"),
        fill: record("fill"), stroke: record("stroke"), fillRect: record("fillRect"), clip: record("clip"),
        save: record("save"), restore: record("restore"), drawImage: record("drawImage"),
        createRadialGradient: () => ({ addColorStop() {} }),
        createLinearGradient: () => ({ addColorStop() {} }),
        set fillStyle(value) {}, set strokeStyle(value) {}, set lineWidth(value) {},
        set filter(value) {}, set globalAlpha(value) {}, set globalCompositeOperation(value) {},
      };
    }
    getAttribute(name) { return this.attributes[name] ?? null; }
    setAttribute(name, value) { this.attributes[name] = String(value); }
    removeAttribute(name) { delete this.attributes[name]; }
    contains(node) { return node === this || this.children.some((child) => child.contains(node)); }
    get isConnected() { return document?.contains(this) || false; }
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
      this._content.splice(before ? this._content.indexOf(before) : this._content.length, 0, child);
      child.parentNode = this;
      return child;
    }
    remove() {
      if (this.parentNode) {
        const siblings = this.parentNode.children;
        siblings.splice(siblings.indexOf(this), 1);
        const content = this.parentNode._content;
        content.splice(content.indexOf(this), 1);
        this.parentNode = null;
      }
    }
    matches(selector) {
      return selector.split(",").some((value) => {
        value = value.trim();
        const descendant = value.match(/^(.*)\s+([^\s]+)$/);
        if (descendant) {
          if (!this.matches(descendant[2])) return false;
          for (let node = this.parentNode; node; node = node.parentNode) if (node.matches(descendant[1])) return true;
          return false;
        }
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
    click() {
      if (this.disabled) return;
      const event = { target: this, detail: 0, preventDefault() {}, stopPropagation() { this.stopped = true; } };
      for (let node = this; node; node = node.parentNode) {
        for (const listener of node.listeners.get("click") || []) listener(event);
        if (event.stopped) break;
      }
    }
    focus() { document.activeElement = this; }
    select() {}
    setPointerCapture(id) { this.capturedPointer = id; }
    hasPointerCapture(id) { return this.capturedPointer === id; }
    releasePointerCapture() { this.capturedPointer = null; }
    animate(keyframes, options) {
      const animation = {
        target: this, keyframes, options, playState: "running", onfinish: null,
        cancel() { this.playState = "idle"; timers.delete(timer); },
      };
      const timer = setTimer(() => {
        animation.playState = "finished";
        animation.onfinish?.();
      }, options.duration);
      animations.push(animation);
      return animation;
    }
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
  for (const id of ["appbar", "cards", "stage", "dividers", "drops", "rail", "sidebar", "status", "composer", "overlay", "probe", "tile-menu", "voice-panel", "background-panel"]) {
    const node = new Element();
    node.id = id;
    document.body.appendChild(node);
  }
  document.getElementById("tile-menu").hidden = true;
  const page = fs.readFileSync(path.join(__dirname, "..", "assets", "index.html"), "utf8");
  document.getElementById("appbar").innerHTML = page.match(/<header id="appbar">([\s\S]*?)<\/header>/)?.[1] || "";
  const overviewHost = new Element("section");
  overviewHost.id = "overview";
  overviewHost.hidden = true;
  overviewHost.rect = { left: 0, top: 54, width: 1400, height: 846 };
  overviewHost.innerHTML = page.match(/<section id="overview"[^>]*>([\s\S]*?)<\/section>/)?.[1] || "";
  document.body.appendChild(overviewHost);
  const workspace = document.getElementById("stage");
  for (const id of ["cards", "dividers", "drops"]) workspace.appendChild(document.getElementById(id));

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
      this.addons = [];
      this.disposed = false;
      terminals.push(this);
    }
    loadAddon(addon) {
      this.addons.push(addon);
      addon.activate?.(this);
    }
    get cols() { return this.engine?.cols ?? this._cols; }
    set cols(value) { this._cols = value; }
    get rows() { return this.engine?.rows ?? this._rows; }
    set rows(value) { this._rows = value; }
    open(node) {
      this.opened = true;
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
        if (recordWrites && bytes.length) this.writes.push({ bytes: Buffer.from(bytes), cols: this.cols, rows: this.rows });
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
    dispose() {
      this.disposed = true;
      for (const addon of this.addons) addon.dispose?.();
      this.engine?.dispose();
    }
  }

  const setTimer = (fn, delay = 0) => {
    const id = nextTimer++;
    timers.set(id, { fn, at: clock + delay });
    return id;
  };
  const context = vm.createContext({
    document,
    renderWork,
    localStorage: { getItem: (key) => storage.get(key) ?? null, setItem: (key, value) => storage.set(key, value) },
    window: {
      Terminal, innerWidth: 1400, innerHeight: 900,
      CanvasAddon: { CanvasAddon: class { activate(term) { this.term = term; term.canvasRenderer = true; } dispose() { this.term.canvasRenderer = false; } } },
      __featherLog: (message) => reports.push(message),
      matchMedia(query) { mediaQueries.push(query); return motionQuery; },
      addEventListener(name, callback) { windowEvents.set(name, [...(windowEvents.get(name) || []), callback]); },
      removeEventListener(name, callback) { windowEvents.set(name, (windowEvents.get(name) || []).filter((handler) => handler !== callback)); },
    },
    System: { invoke: (json) => { const message = JSON.parse(json); sent.push(message); return onSend?.(message); } },
    createGitPanel: () => ({
      setContext(side) { gitCalls.contexts.push(side); },
      update(host, side) {
        gitCalls.updates.push({ host, side });
        if (!host.querySelector(".git-panel")) {
          const panel = document.createElement("section");
          panel.className = "git-panel";
          panel.setAttribute("data-git-ui", "");
          host.appendChild(panel);
        }
      },
      handleResult(data) { gitCalls.results.push(data); },
      openBranches() { gitCalls.branches++; },
      focus() { gitCalls.focused++; },
      destroy() { gitCalls.destroyed++; },
    }),
    Events: { On: (name, callback) => events.set(name, callback) },
    Window: Object.fromEntries(["Minimise", "ToggleMaximise", "Close"].map((action) => [action, () => {
      windowActions.push(action);
      return Promise.resolve();
    }])),
    ResizeObserver: class {
      constructor(callback) { this.callback = callback; this.nodes = []; observers.push(this); }
      observe(node) { this.nodes.push(node); }
    },
    Image: class {
      constructor() { images.push(this); this.naturalWidth = 640; this.naturalHeight = 480; }
      set src(value) { this.source = value; }
    },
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
    navigator: { clipboard: { readText: clipboardReader } },
    console,
  });
  if (realGit) {
    const gitSource = fs.readFileSync(process.env.FEATHER_GIT_SOURCE || path.join(__dirname, "..", "assets", "git.js"), "utf8").replace("export function createGitPanel", "function createGitPanel");
    vm.runInContext(gitSource, context);
    context.gitWork = gitWork;
    vm.runInContext(`const originalReviewDiffHTML = reviewDiffHTML;
      reviewDiffHTML = (diff, ...args) => { gitWork.diffs++; gitWork.lines += diff.split("\\n").length; return originalReviewDiffHTML(diff, ...args); };`, context);
  }
  const voiceSource = fs.readFileSync(path.join(__dirname, "..", "assets", "voice.js"), "utf8").replace("export function createVoicePanel", "function createVoicePanel");
  vm.runInContext(voiceSource, context);
  const effectsSource = fs.readFileSync(path.join(__dirname, "..", "assets", "background-effects.js"), "utf8").replaceAll("export function ", "function ");
  vm.runInContext(effectsSource, context);
  const preferenceSource = fs.readFileSync(path.join(__dirname, "..", "assets", "preference-store.js"), "utf8").replaceAll("export function ", "function ");
  vm.runInContext(preferenceSource, context);
  const backgroundSource = fs.readFileSync(path.join(__dirname, "..", "assets", "backgrounds.js"), "utf8").replace(/^import[^\n]+\n/gm, "").replace("export function createBackgroundPicker", "function createBackgroundPicker");
  vm.runInContext(backgroundSource, context);
  const settingsSource = fs.readFileSync(path.join(__dirname, "..", "assets", "settings.js"), "utf8").replace(/^import[^\n]+\n/gm, "").replace("export function createSettings", "function createSettings");
  vm.runInContext(settingsSource, context);
  vm.runInContext(source + `
const originalEscapeHTML = esc;
esc = (value) => { renderWork.escapes++; return originalEscapeHTML(value); };
measuredFont = fontIdentity({ family: "monospace", size: 14 });
globalThis.frontend = { apply, write, panes, early, outputViewer, drawSidebar, resizeBrowser, browserFrames, gitPanel, voicePanel,
  hello, measureCell, loadTerminalFont, syncConfiguredFont, overview, openOverview, closeOverview, fitOverview, zoomOverview, overviewKey, selectOverview, pasteClipboard, get state() { return state; } };`, context);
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
    ...context.frontend, document, counts, renderWork, sent, gitCalls, gitWork, terminals, images, advance, windowActions, fontLoads, pendingFonts, reports, mediaQueries, animations,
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
    resize: (node) => observers.filter((observer) => observer.nodes.includes(node)).forEach((observer) => observer.callback()),
    resetCounts: () => {
      Object.keys(counts).forEach((key) => { counts[key] = 0; });
      Object.keys(renderWork).forEach((key) => { renderWork[key] = 0; });
    },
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
  result.sidebar.browserSession = "b1";
  result.sidebar.browserTabs = ["1:1", "2:1"].map((owner, i) => ({ id: "t" + (i + 1), owner, label: owner, index: 1, active: true, open: true, width: 640, height: 480, notes: [], url: "https://example.com", title: "Example" }));
  return result;
}

function appState(owner = "1:1") {
  const result = state();
  result.sidebar.tab = "app";
  result.sidebar.appOwner = owner;
  result.sidebar.appSession = "app1";
  result.sidebar.appInstances = [
    { id: "a1", owner, label: owner, index: 1, active: true, name: "Calculator", title: "Calculator", pid: 1234, width: 640, height: 480 },
    { id: "a2", owner, label: owner, index: 2, active: false, name: "Notepad", title: "Notepad", pid: 5678, width: 640, height: 480 },
  ];
  return result;
}

function browserReply(app, data) {
  const request = app.sent.findLast((m) => m.t === "browserAction" && m.owner === data.owner && m.request.action === data.action);
  return { session: request?.session || "b1", tab: request?.request.tab, requestId: request?.requestId, ...data };
}

function browserAction(app) {
  const { session, requestId, ...message } = app.sent.at(-1);
  assert.equal(session, "b1");
  assert.ok(requestId);
  return message;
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
const test = (name, run) => { if (require.main !== module || process.argv.includes("--git-benchmark") || process.argv.includes("--benchmark")) return; run(); console.log(`PASS ${name}`); };

function overviewState() {
  const first = pane(1), hidden = pane(2), other = pane(3);
  first.scroll = 7;
  hidden.x = 82;
  const snapshot = state([first]);
  snapshot.alive = [1, 2, 3];
  snapshot.terminals.push(...[hidden, other].map((p) => ({ id: p.id, generation: 1, cols: p.iw, rows: p.ih })));
  snapshot.status.zoom = true;
  snapshot.overview = [
    { index: 0, name: "Work", active: true, area: { x: 20, y: 0, w: 124, h: 40 }, panes: [first, hidden] },
    { index: 1, name: "Research", active: false, area: { x: 20, y: 0, w: 124, h: 40 }, panes: [other] },
  ];
  return snapshot;
}

function overviewSidebarState(tab) {
  const snapshot = overviewState();
  snapshot.sidebar = (tab === "browser" ? browserState() : appState()).sidebar;
  return snapshot;
}

test("terminal keys reach Go once from the focused xterm textarea across session switches", () => {
  const app = runtime();
  const keys = [
    { key: "Enter" }, { key: " ", code: "Space" }, { key: "F2" },
    { key: "Tab" }, { key: "Tab", shiftKey: true }, { key: "Backspace" }, { key: "Escape" },
    ...["ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "Home", "End", "Delete", "F5"].map(key => ({ key })),
    ...["a", "b", "c", "d", "l", "r", "u", "v"].map(key => ({ key, ctrlKey: true })),
    { key: "f", altKey: true }, { key: "H", shiftKey: true }, { key: "Enter", repeat: true },
  ];
  for (const active of [0, 1, 0]) {
    const snapshot = state(); snapshot.rail.active = active; app.apply(snapshot);
    const textarea = app.panes.get(1).term.textarea; textarea.focus();
    // Unrelated workspace metadata must never be a session navigation target.
    byID(app, "cards").dataset.session = String(active);
    for (const key of keys) {
      app.sent.length = 0;
      const event = { ctrlKey: false, altKey: false, shiftKey: false, metaKey: false, target: textarea, preventDefault() {}, stopPropagation() {}, ...key };
      app.dispatch(app.document, "keydown", event);
      assert.equal(app.sent.length, 1, `${JSON.stringify(key)} was swallowed or duplicated`);
      assert.equal(app.sent[0].t, "key"); assert.equal(app.sent[0].key, key.key);
      assert.equal(app.sent[0].ctrl, event.ctrlKey); assert.equal(app.sent[0].alt, event.altKey); assert.equal(app.sent[0].shift, event.shiftKey);
    }
  }
});

test("Enter and Space still activate actual session controls and F2 renames only a rail row", () => {
  const app = runtime(); app.apply(state());
  const row = byID(app, "rail").querySelector("[data-session]");
  for (const key of ["Enter", " "]) {
    app.sent.length = 0; row.focus();
    app.dispatch(app.document, "keydown", { key, target: row, preventDefault() {}, stopPropagation() {} });
    assert.equal(app.sent.length, 1); assert.equal(app.sent[0].t, "session");
  }
  app.sent.length = 0;
  app.dispatch(app.document, "keydown", { key: "F2", target: row, preventDefault() {}, stopPropagation() {} });
  assert.ok(row.querySelector(".rail-rename")); assert.equal(app.sent.length, 0);
});

test("background preferences preserve the terminal and keep settings keys out of its input", () => {
  const storage = new Map();
  const app = runtime({ storage }); app.apply(state());
  const term = app.panes.get(1).term;
  assert.equal(term.options.theme.background, "#11111100");
  const panel = byID(app, "background-panel");
  app.dispatch(byID(app, "settings-toggle"), "click");
  byID(app, "settings-tab-appearance").click();
  assert.equal(panel.hidden, false);
  const choose = id => app.dispatch(panel, "click", { target: panel.querySelectorAll("[data-background]").find(option => option.dataset.background === id) });
  choose("none");
  assert.equal(term.options.theme.background, state().theme.terminal.background);
  choose("carina");
  assert.equal(term.options.theme.background, "#11111100");
  const strength = byID(app, "background-strength"); strength.value = "42";
  app.dispatch(strength, "input");
  app.sent.length = 0;
  app.dispatch(app.document, "keydown", { target: strength, key: "ArrowRight" });
  assert.equal(app.sent.length, 0);
  app.apply(state());
  assert.equal(app.panes.get(1).term, term);
  assert.equal(term.disposed, false);
  const restored = runtime({ storage }); restored.apply(state());
  assert.match(css(restored.panes.get(1).card, "--terminal-wallpaper"), /carina.webp/);
  assert.equal(byID(restored, "background-strength").value, "42");
});

test("terminal backgrounds inherit by identity across sessions, restarts, renames and closes", () => {
  const storage = new Map(), app = runtime({ storage });
  const first = pane(1), second = pane(2), hidden = pane(3);
  const snapshot = state([first, second]); snapshot.sessionID = "session-a";
  snapshot.alive = [1, 2, 3];
  snapshot.terminals = [first, second, hidden].map(p => ({ id: p.id, generation: p.generation, cols: p.iw, rows: p.ih, sessionID: p.id === 3 ? "session-b" : "session-a" }));
  snapshot.overview = [{ id: "session-a", index: 0, name: "Same name", panes: [first, second] }, { id: "session-b", index: 1, name: "Same name", panes: [hidden] }];
  app.apply(snapshot);
  const panel = byID(app, "background-panel"), scope = byID(app, "background-scope");
  const selectScope = value => { scope.value = value; app.dispatch(scope, "change"); };
  const choose = id => app.dispatch(panel, "click", { target: panel.querySelectorAll("[data-background]").find(option => option.dataset.background === id) });
  const art = id => css(app.panes.get(id).card, "--terminal-wallpaper");
  selectScope("session"); choose("fuji");
  assert.match(art(1), /fuji/); assert.match(art(2), /fuji/); assert.match(art(3), /tokyo/);
  selectScope("terminal"); choose("carina");
  assert.match(art(1), /carina/); assert.match(art(2), /fuji/);
  const oldTerm = app.panes.get(1).term;
  first.generation = 2; snapshot.terminals[0].generation = 2; app.apply(snapshot);
  assert.equal(oldTerm.disposed, true); assert.match(art(1), /carina/);
  snapshot.overview.reverse(); snapshot.overview[0].name = "Renamed";
  snapshot.sessionID = "session-b"; snapshot.panes = [{ ...hidden, focused: true }]; app.apply(snapshot);
  selectScope("session"); choose("none");
  assert.equal(app.panes.get(3).term.options.theme.background, snapshot.theme.terminal.background);
  assert.match(art(1), /carina/); assert.match(art(2), /fuji/);
  snapshot.sessionID = "session-a"; snapshot.panes = [first, second]; app.apply(snapshot);
  selectScope("terminal"); app.dispatch(byID(app, "background-inherit"), "click");
  assert.match(art(1), /fuji/);
  const restored = runtime({ storage }); restored.apply(snapshot);
  assert.match(css(restored.panes.get(1).card, "--terminal-wallpaper"), /fuji/);
  assert.equal(restored.panes.get(3).term.options.theme.background, snapshot.theme.terminal.background);
  snapshot.sessionID = "session-new"; snapshot.overview = [{ id: "session-new", index: 0, name: "Same name", panes: [first] }];
  snapshot.panes = [first]; snapshot.terminals = [{ ...snapshot.terminals[0], sessionID: "session-new" }]; snapshot.alive = [1];
  app.apply(snapshot); assert.match(art(1), /tokyo/);
  const saved = JSON.parse(storage.get("feather.terminalBackground.v2"));
  assert.deepEqual(saved.sessions, {}); assert.deepEqual(saved.terminals, {});
});

test("ordered dither is deterministic, preserves alpha and is reversible at zero strength", () => {
  const effects = fs.readFileSync(path.join(__dirname, "..", "assets", "background-effects.js"), "utf8").replaceAll("export function ", "function ");
  const context = vm.createContext({}); vm.runInContext(effects, context);
  const input = new Uint8ClampedArray(8 * 8 * 4).fill(128);
  for (let at = 3; at < input.length; at += 4) input[at] = at % 8 === 3 ? 255 : 0;
  const unchanged = input.slice(); context.ditherPixels(unchanged, 8, 8, 0, 1); assert.deepEqual(unchanged, input);
  const first = input.slice(), second = input.slice();
  context.ditherPixels(first, 8, 8, 85, 1); context.ditherPixels(second, 8, 8, 85, 1);
  assert.deepEqual(first, second); assert.notDeepEqual(first, input);
  for (let at = 3; at < first.length; at += 4) assert.equal(first[at], input[at]);
});

test("matching backgrounds share coordinates through tiling, resizing and image changes", () => {
  const app = runtime(), left = pane(1), right = pane(2);
  right.x = 82; right.ix = 83;
  const snapshot = state([left, right]); app.apply(snapshot);
  const a = app.panes.get(1).card, b = app.panes.get(2).card;
  assert.equal(css(a, "--terminal-wallpaper-width"), css(b, "--terminal-wallpaper-width"));
  assert.equal(parseFloat(css(a, "left")) + parseFloat(css(a, "--terminal-wallpaper-x")), parseFloat(css(b, "left")) + parseFloat(css(b, "--terminal-wallpaper-x")));
  right.y = 22; right.iy = 24; snapshot.cellW = 9.25; snapshot.cellH = 18.5; app.apply(snapshot);
  assert.equal(parseFloat(css(a, "top")) + parseFloat(css(a, "--terminal-backdrop-top")) + parseFloat(css(a, "--terminal-wallpaper-y")), parseFloat(css(b, "top")) + parseFloat(css(b, "--terminal-backdrop-top")) + parseFloat(css(b, "--terminal-wallpaper-y")));
  left.focused = false; right.focused = true; app.apply(snapshot);
  const scope = byID(app, "background-scope"); scope.value = "terminal"; app.dispatch(scope, "change");
  const panel = byID(app, "background-panel");
  app.dispatch(panel, "click", { target: panel.querySelectorAll("[data-background]").find(option => option.dataset.background === "fuji") });
  assert.equal(css(a, "--terminal-wallpaper-width"), "100%"); assert.equal(css(b, "--terminal-wallpaper-width"), "100%");
  app.dispatch(byID(app, "background-inherit"), "click");
  assert.notEqual(css(a, "--terminal-wallpaper-width"), "100%");
  assert.equal(css(a, "--terminal-wallpaper-height"), css(b, "--terminal-wallpaper-height"));
});

test("complete visual themes recolor existing terminals and interface surfaces without replacing buffers or fonts", () => {
  const storage = new Map(), app = runtime({ storage }); app.apply(state());
  const term = app.panes.get(1).term, font = term.options.fontFamily, writes = term.writes.length;
  app.dispatch(byID(app, "settings-toggle"), "click");
  const host = byID(app, "settings-overlay"); assert.equal(host.hidden, false);
  app.dispatch(host, "click", { target: host.querySelectorAll("[data-visual-theme]").find(option => option.dataset.visualTheme === "slate") });
  const root = app.document.documentElement, colors = term.options.theme;
  assert.equal(css(root, "--bg"), "#1a1f27");
  assert.equal(css(root, "--accent"), "#a3bddb");
  assert.equal(css(root, "--ok"), "#a4c2ad");
  assert.equal(css(root, "--warn"), "#d5bc91");
  assert.equal(css(root, "--error"), "#d89b9e");
  assert.equal(css(root, "--syntax-keyword"), colors.magenta);
  assert.equal(css(root, "--identity-blue"), colors.blue);
  assert.equal(colors.foreground, "#dce3ed");
  assert.equal(colors.cursor, "#a3bddb");
  assert.equal(colors.selectionBackground, "#3a4a5e");
  assert.equal(css(app.panes.get(1).card, "--terminal-bg"), "#1d232c");
  const fontChoice = byID(app, "visual-font"); fontChoice.value = "system"; app.dispatch(fontChoice, "change");
  const motion = byID(app, "visual-motion"); motion.value = "reduce"; app.dispatch(motion, "change");
  assert.equal(term.options.cursorBlink, false); assert.equal(term.options.fontFamily, font); assert.equal(term.options.theme, colors);
  app.sent.length = 0; app.dispatch(app.document, "keydown", { target: motion, key: "a" }); assert.equal(app.sent.length, 0);
  app.dispatch(host, "click", { target: byID(app, "settings-tab-appearance") });
  assert.equal(byID(app, "background-panel").hidden, false); assert.equal(byID(app, "settings-appearance").hidden, false);
  const restored = runtime({ storage }); restored.apply(state());
  assert.equal(css(restored.document.documentElement, "--bg"), "#1a1f27"); assert.equal(restored.panes.get(1).term.options.cursorBlink, false);
  assert.equal(app.panes.get(1).term, term); assert.equal(term.writes.length, writes);
  app.dispatch(byID(app, "visual-reset"), "click"); assert.equal(css(root, "--bg"), state().theme.background);
  assert.equal(term.options.theme.foreground, state().theme.terminal.foreground);
  assert.equal(css(root, "--identity-blue"), "");
});

test("light themes, accent overrides and configured terminal palette changes reach hidden sessions", () => {
  const app = runtime(), snapshot = overviewState(); app.apply(snapshot);
  const host = byID(app, "settings-overlay"), hidden = app.panes.get(2).term;
  const choose = id => app.dispatch(host, "click", { target: host.querySelectorAll("[data-visual-theme]").find(option => option.dataset.visualTheme === id) });
  choose("paper");
  const root = app.document.documentElement;
  assert.equal(css(root, "color-scheme"), "light");
  assert.equal(hidden.options.theme.foreground, "#303238");
  assert.equal(css(app.panes.get(2).card, "--terminal-bg"), "#f6f5f1");
  const accent = byID(app, "visual-accent"); accent.value = "#417299"; app.dispatch(accent, "input");
  assert.equal(hidden.options.theme.cursor, "#417299");
  app.dispatch(byID(app, "visual-accent-reset"), "click");
  assert.equal(hidden.options.theme.cursor, "#466887");
  const contrast = byID(app, "visual-contrast"); contrast.checked = true; app.dispatch(contrast, "change");
  assert.equal(css(root, "--line-weight"), "50%");
  assert.notEqual(css(root, "--dim"), "#b1b9c2");
  app.dispatch(byID(app, "visual-reset"), "click");
  snapshot.theme.terminal.foreground = "#fedcba"; snapshot.theme.ansi = ["#123456", "#abcdef"]; app.apply(snapshot);
  assert.equal(hidden.options.theme.foreground, "#fedcba"); assert.equal(hidden.options.theme.red, "#abcdef");
  assert.equal(app.panes.get(2).term, hidden);
});

test("terminal base colors persist, inherit by scope and recolor solid and image backgrounds immediately", () => {
  const storage = new Map(), app = runtime({ storage }), first = pane(1), second = pane(2);
  const snapshot = state([first, second]); snapshot.sessionID = "session-a"; app.apply(snapshot);
  const panel = byID(app, "background-panel"), scope = byID(app, "background-scope"), picker = byID(app, "background-base-color"), hex = byID(app, "background-base-hex");
  const choose = id => app.dispatch(panel, "click", { target: panel.querySelectorAll("[data-background]").find(option => option.dataset.background === id) });
  const setScope = value => { scope.value = value; app.dispatch(scope, "change"); };
  const setColor = value => { picker.value = value; app.dispatch(picker, "input"); };
  const term = app.panes.get(1).term;
  setColor("#252329");
  assert.equal(term.options.theme.background, "#25232900");
  assert.equal(css(app.panes.get(1).card, "--terminal-bg"), "#252329");
  assert.equal(css(app.panes.get(1).card, "--terminal-shade-rgb"), "37 35 41");
  choose("none"); assert.equal(term.options.theme.background, "#252329");
  const visuals = byID(app, "settings-overlay"), themes = visuals.querySelectorAll("[data-visual-theme]");
  app.dispatch(visuals, "click", { target: themes.find(option => option.dataset.visualTheme === "paper") });
  assert.equal(term.options.theme.background, "#252329"); assert.equal(term.options.theme.foreground, "#303238");
  assert.notEqual(css(app.panes.get(1).card, "--terminal-caption-text"), "#303238");
  assert.equal(app.panes.get(1).card.classList.contains("terminal-base-contrast"), true);
  app.dispatch(visuals, "click", { target: themes.find(option => option.dataset.visualTheme === "config") });
  assert.equal(term.options.theme.background, "#252329");
  setScope("session"); setColor("#181a20");
  assert.equal(app.panes.get(2).term.options.theme.background, "#181a20");
  setScope("terminal"); hex.value = "324056"; app.dispatch(hex, "input");
  assert.equal(term.options.theme.background, "#324056");
  assert.equal(app.panes.get(2).term.options.theme.background, "#181a20");
  hex.value = "invalid"; app.dispatch(hex, "change");
  assert.equal(hex.getAttribute("aria-invalid"), "true"); assert.equal(term.options.theme.background, "#324056");
  const restored = runtime({ storage }); restored.apply(snapshot);
  assert.equal(restored.panes.get(1).term.options.theme.background, "#324056");
  assert.equal(restored.panes.get(2).term.options.theme.background, "#181a20");
  app.dispatch(byID(app, "background-inherit"), "click"); assert.equal(term.options.theme.background, "#181a20");
  setScope("session"); app.dispatch(byID(app, "background-inherit"), "click"); assert.equal(term.options.theme.background, "#252329");
  setScope("workspace"); app.dispatch(byID(app, "background-base-reset"), "click");
  assert.equal(term.options.theme.background, snapshot.theme.terminal.background);
  assert.equal(term.options.theme.cursorAccent, snapshot.theme.terminal.background);
  assert.equal(app.panes.get(1).term, term); assert.equal(term.disposed, false);
});

test("legacy visual preferences migrate and malformed base colors fall back to the selected theme", () => {
  const storage = new Map([
    ["feather.visuals", JSON.stringify({ theme: "midnight" })],
    ["feather.terminalBackground.v2", JSON.stringify({ version: 2, workspace: { picture: "none", baseColor: "red; background: url(bad)" } })],
  ]);
  const app = runtime({ storage }); app.apply(state());
  assert.equal(css(app.document.documentElement, "--bg"), "#1a1f27");
  assert.equal(app.panes.get(1).term.options.theme.background, "#1d232c");
  app.dispatch(byID(app, "settings-toggle"), "click"); byID(app, "settings-tab-appearance").click();
  assert.equal(byID(app, "background-base-hex").value, "#1d232c");
});

test("voice reviews speech by default and executes only on Run", () => {
  const app = runtime(); app.apply(state());
  app.dispatch(byID(app, "voice-toggle"), "click");
  assert.equal(byID(app, "voice-panel").hidden, false);
  const listen = app.sent.find((m) => m.t === "voice" && m.do === "listen");
  app.emit("feather:voice", { requestId: listen.requestId, type: "ready" });
  app.emit("feather:voice", { requestId: listen.requestId, type: "transcript", text: "select window two" });
  assert.equal(byID(app, "voice-transcript").value, "select window two");
  assert.equal(app.sent.filter((m) => m.do === "run").length, 0);
  app.dispatch(byID(app, "voice-run"), "click");
  const run = app.sent.find((m) => m.do === "run");
  assert.equal(run.text, "select window two");
  app.emit("feather:voice", { requestId: run.requestId, type: "result", error: "unknown window" });
  assert.equal(byID(app, "voice-run").disabled, false);
  assert.equal(byID(app, "voice-result").textContent, "unknown window");
});

test("voice hands-free stop discards late transcripts and commands", () => {
  const app = runtime(); app.apply(state());
  app.dispatch(byID(app, "voice-toggle"), "click");
  byID(app, "voice-auto").checked = true;
  const listen = app.sent.find((m) => m.do === "listen");
  app.emit("feather:voice", { requestId: listen.requestId, type: "ready" });
  app.emit("feather:voice", { requestId: listen.requestId, type: "transcript", text: "layout grid" });
  assert.equal(app.sent.filter((m) => m.do === "run").length, 1);
  app.emit("feather:voice", { requestId: listen.requestId, type: "transcript", text: "Stop listening." });
  assert.equal(byID(app, "voice-status").textContent, "Microphone off");
  assert.equal(byID(app, "voice-run").disabled, false);
  app.emit("feather:voice", { requestId: listen.requestId, type: "transcript", text: "close window" });
  assert.equal(app.sent.filter((m) => m.do === "run").length, 1);
});

test("voice dictation preserves its pane target across focus changes", () => {
  const app = runtime(); app.apply(state([pane(1), pane(2)]));
  app.dispatch(byID(app, "voice-toggle"), "click");
  const dictation = byID(app, "voice-panel").querySelectorAll('[data-voice-mode]').find((b) => b.dataset.voiceMode === "dictate");
  app.dispatch(dictation, "click");
  const next = state([pane(1), pane(2)]); next.panes[0].focused = false; next.panes[1].focused = true;
  app.apply(next);
  byID(app, "voice-transcript").value = "Explain the API";
  app.dispatch(byID(app, "voice-run"), "click");
  const request = app.sent.find((m) => m.do === "dictate");
  assert.equal(request.id, 1); assert.equal(request.owner, "1:1");
  assert.equal(request.text, "Explain the API");
});

test("voice switches modes by speech without reopening the microphone", () => {
  const app = runtime(); app.apply(state());
  app.dispatch(byID(app, "voice-toggle"), "click");
  byID(app, "voice-auto").checked = true;
  const listen = app.sent.find((m) => m.do === "listen");
  app.emit("feather:voice", { requestId: listen.requestId, type: "ready" });
  app.emit("feather:voice", { requestId: listen.requestId, type: "transcript", text: "Dictation mode." });
  app.emit("feather:voice", { requestId: listen.requestId, type: "transcript", text: "Explain this code" });
  const dictate = app.sent.find((m) => m.do === "dictate");
  assert.equal(dictate.text, "Explain this code");
  app.emit("feather:voice", { requestId: dictate.requestId, type: "result" });
  app.emit("feather:voice", { requestId: listen.requestId, type: "transcript", text: "Command mode" });
  app.emit("feather:voice", { requestId: listen.requestId, type: "transcript", text: "send" });
  assert.equal(app.sent.find((m) => m.do === "run").text, "send");
  assert.equal(app.sent.filter((m) => m.do === "listen").length, 1);
  assert.equal(app.sent.filter((m) => m.do === "stop").length, 0);
});

test("voice keyboard focus stays in controls while terminals update", () => {
  const app = runtime(); app.apply(state());
  app.dispatch(byID(app, "voice-toggle"), "click");
  byID(app, "voice-listen").focus();
  app.apply(state());
  assert.equal(app.document.activeElement, byID(app, "voice-listen"));
  app.sent.length = 0;
  app.dispatch(app.document, "keydown", { key: "Enter", target: byID(app, "voice-listen"), preventDefault() {}, stopPropagation() {} });
  assert.equal(app.sent.length, 0, "voice button key leaked into terminal");
});

test("overview keeps live terminals and restores focus without resizing", () => {
  const app = runtime(), snapshot = overviewState();
  app.apply(snapshot);
  const originals = [...app.panes.values()].map((p) => p.term);
  const before = originals.map((t) => [t.cols, t.rows, t.buffer.active.viewportY]);
  app.resetCounts();
  app.sent.length = 0;
  app.openOverview();
  assert.equal(app.overview.active, true);
  assert.equal(byID(app, "cards").parentNode.id, "overview-world");
  assert.equal(app.panes.get(2).card.hidden, false);
  assert.equal(app.panes.get(3).card.hidden, false);
  assert.equal(byID(app, "sidebar").inert, true);
  app.write(3, bytes("still running"), 1);
  const camera = [app.overview.x, app.overview.y, app.overview.scale];
  app.apply(structuredClone(snapshot));
  assert.deepEqual([app.overview.x, app.overview.y, app.overview.scale], camera);
  assert.match(originals[2].writes.at(-1).bytes.toString(), /still running/);
  assert.equal(app.counts.resize, 0);
  app.closeOverview();
  assert.equal(byID(app, "cards").parentNode.id, "stage");
  assert.equal(byID(app, "sidebar").inert, false);
  assert.equal(app.document.activeElement, originals[0].textarea);
  assert.equal(app.panes.get(2).card.hidden, true);
  assert.equal(app.panes.get(3).card.hidden, true);
  assert.deepEqual(originals.map((t) => [t.cols, t.rows, t.buffer.active.viewportY]), before);
  assert.ok(originals.every((term, index) => term === app.panes.get(index + 1).term && !term.disposed));
  assert.equal(app.counts.resize, 0);
  assert.deepEqual(app.sent, []);
});

test("stationary overview keeps its scenery and hit targets during live metadata", () => {
  const app = runtime({ reducedMotion: true }), snapshot = overviewState();
  app.apply(snapshot);
  app.openOverview();
  app.advance(300);
  const surface = byID(app, "overview-surface"), light = byID(app, "overview-light");
  const painted = [surface.canvasCalls.length, light.canvasCalls.length];
  const quad = JSON.stringify(app.overview.tiles[0].quad);
  for (let i = 0; i < 10; i++) {
    snapshot.overview[0].panes[0].title = `Agent 1 · Working ${i}`;
    app.apply(structuredClone(snapshot));
    app.advance(16);
  }
  assert.deepEqual([surface.canvasCalls.length, light.canvasCalls.length], painted);
  assert.match(app.panes.get(1).title.querySelector(".sub").textContent, /Working 9/);
  app.write(1, bytes("live output"), 1);
  assert.equal(app.panes.get(1).term.writes.at(-1).bytes.toString(), "live output");
  const viewport = byID(app, "overview"), tile = app.overview.tiles[0];
  assert.equal(JSON.stringify(tile.quad), quad);
  const pointer = {
    target: viewport, pointerId: 1, button: 0, preventDefault() {}, stopPropagation() {},
    clientX: tile.quad.reduce((sum, [x]) => sum + x, 0) / 4,
    clientY: 54 + tile.quad.reduce((sum, [, y]) => sum + y, 0) / 4,
  };
  app.dispatch(viewport, "pointerdown", pointer);
  app.dispatch(viewport, "pointerup", pointer);
  assert.deepEqual(app.sent.at(-1), { t: "overviewSelect", id: 1 });
  app.openOverview();
  app.advance(32);
  assert.ok(surface.canvasCalls.length > painted[0], "reopening must restore the projected scenery");
  assert.match(css(app.panes.get(1).card, "transform"), /rotate3d/);
});

test("overview scenery follows scene and camera changes and recovers its canvases", () => {
  const app = runtime({ reducedMotion: true }), snapshot = overviewState();
  app.apply(snapshot);
  app.openOverview();
  app.advance(300);
  const surface = byID(app, "overview-surface");
  const changes = [
    () => { snapshot.overview[0].panes[0].w += 4; app.apply(snapshot); },
    () => { snapshot.theme.background = "#303840"; app.apply(snapshot); },
    () => { snapshot.overview[0].name = "Renamed session"; app.apply(snapshot); },
    () => { snapshot.overview[0].active = false; snapshot.overview[1].active = true; app.apply(snapshot); },
    () => {
      const previous = app.panes.get(1);
      snapshot.overview[0].panes[0].generation++;
      snapshot.terminals[0].generation++;
      app.apply(snapshot);
      assert.notEqual(app.panes.get(1), previous);
      assert.equal(previous.term.disposed, true);
      assert.match(css(app.panes.get(1).card, "transform"), /rotate3d/);
    },
    () => { app.zoomOverview(1.1); },
    () => { press(app, "ArrowRight"); app.advance(300); },
    () => { byID(app, "overview").rect.width -= 100; app.dispatchWindow("resize"); },
    () => { app.dispatch(surface, "contextrestored"); },
  ];
  for (const change of changes) {
    const before = surface.canvasCalls.length;
    change();
    assert.ok(surface.canvasCalls.length > before, "a scene change must repaint its scenery");
    assert.doesNotMatch(byID(app, "overview-map").innerHTML, /NaN|Infinity/);
  }
});

test("overview isolates input and supports keyboard selection", () => {
  const app = runtime();
  app.apply(overviewState());
  app.sent.length = 0;
  app.dispatch(app.document, "keydown", { key: "O", ctrlKey: true, shiftKey: true, preventDefault() {}, stopPropagation() {} });
  assert.equal(app.overview.active, true);
  for (const key of ["x", "b", "v"]) press(app, key);
  app.dispatch(app.document, "paste", { clipboardData: { getData: () => "blocked" }, preventDefault() {}, stopPropagation() {} });
  const event = { target: app.panes.get(1).termEl, key: "x", preventDefault() {}, stopPropagation() {} };
  for (const kind of ["mousedown", "pointerdown", "wheel", "click"]) app.dispatch(byID(app, "cards"), kind, event);
  assert.deepEqual(app.sent, []);
  press(app, "ArrowRight");
  assert.equal(app.overview.selected, 2);
  press(app, "Tab");
  assert.equal(app.document.activeElement, byID(app, "overview-toggle"));
  press(app, "Enter");
  assert.deepEqual(app.sent, [{ t: "overviewSelect", id: 2 }]);
  assert.equal(app.overview.active, false);
});

test("overview distinguishes pan from click and keeps camera finite", () => {
  const app = runtime();
  app.apply(overviewState());
  app.openOverview();
  app.sent.length = 0;
  const viewport = byID(app, "overview");
  const tile = app.overview.tiles[0];
  // Tiles sit on a dome, so a tile's pixels are wherever its projected corners
  // ended up -- not where multiplying its world position by the scale lands.
  const at = (box) => ({
    target: viewport, pointerId: 1, button: 0, preventDefault() {}, stopPropagation() {},
    clientX: box.quad.reduce((sum, [x]) => sum + x, 0) / 4,
    clientY: 54 + box.quad.reduce((sum, [, y]) => sum + y, 0) / 4,
  });
  assert.ok(tile.quad.every(([x, y]) => Number.isFinite(x) && Number.isFinite(y)));
  const pointer = at(tile);
  const previousX = app.overview.x;
  app.dispatch(viewport, "pointerdown", pointer);
  app.dispatch(viewport, "pointermove", { ...pointer, clientX: pointer.clientX + 50 });
  app.dispatch(viewport, "pointerup", { ...pointer, clientX: pointer.clientX + 50 });
  assert.equal(app.overview.active, true);
  // The press lands on a projected float, so the drag arrives back through
  // one subtraction of it -- exact to a rounding error, not to the bit.
  assert.ok(Math.abs(app.overview.x - (previousX + 50)) < 1e-9);
  assert.deepEqual(app.sent, []);
  const before = app.overview.scale;
  app.dispatch(viewport, "wheel", { ...pointer, deltaY: -150, deltaMode: 0 });
  assert.ok(app.overview.scale > before);
  app.zoomOverview(1e50);
  app.zoomOverview(1e-50);
  const retainedCamera = [app.overview.x, app.overview.y, app.overview.scale];
  viewport.rect.width = 1;
  viewport.rect.height = 1;
  app.dispatchWindow("resize");
  assert.deepEqual([app.overview.x, app.overview.y, app.overview.scale], retainedCamera);
  app.fitOverview();
  assert.ok([app.overview.x, app.overview.y, app.overview.scale].every(Number.isFinite));
  assert.doesNotMatch(byID(app, "overview-map").innerHTML, /NaN|Infinity/);
  viewport.rect.width = 1400;
  viewport.rect.height = 846;
  app.fitOverview();
  const click = at(tile);
  app.dispatch(viewport, "pointerdown", click);
  app.dispatch(viewport, "pointerup", click);
  assert.deepEqual(app.sent, [{ t: "overviewSelect", id: 1 }]);
  // A point on the flat camera plane is not the same point on the dome once it
  // is away from the centre: the projection has to be inverted, not divided.
  const off = app.overview.tiles.at(-1);
  assert.notDeepEqual(
    [Math.round(at(off).clientX), Math.round(at(off).clientY)],
    [Math.round(app.overview.x + (off.x + off.w / 2) * app.overview.scale), Math.round(54 + app.overview.y + (off.y + off.h / 2) * app.overview.scale)]);
  app.sent.length = 0;
  app.openOverview();
  const far = at(app.overview.tiles.at(-1));
  app.dispatch(viewport, "pointerdown", far);
  app.dispatch(viewport, "pointerup", far);
  assert.deepEqual(app.sent, [{ t: "overviewSelect", id: off.id }]);
});

test("overview respects modal state and removes closed terminals", () => {
  const app = runtime(), snapshot = overviewState();
  app.apply({ ...snapshot, prompt: { head: "draft", tail: "", targets: [] } });
  app.openOverview();
  assert.equal(app.overview.active, false);
  app.apply(snapshot);
  const field = byID(app, "directory-dialog").querySelector("input");
  field.focus();
  app.openOverview();
  const removed = app.panes.get(3).term;
  snapshot.alive = [1, 2];
  snapshot.terminals.pop();
  snapshot.overview.pop();
  app.apply(snapshot);
  assert.equal(removed.disposed, true);
  app.closeOverview();
  assert.equal(app.document.activeElement, field);
});

if (process.argv.includes("--benchmark")) {
  for (const workload of ["idle4", "idle64", "activity64", "focus16", "resize16", "app-idle", "browser-idle", "browser-notes"]) {
    const app = runtime();
    const count = workload.includes("64") ? 64 : workload.includes("16") ? 16 : 4;
    const snapshot = workload === "app-idle" ? appState() : workload.startsWith("browser-") ? browserState() : state(Array.from({ length: count }, (_, i) => pane(i + 1)));
    if (workload === "browser-notes") {
      const tab = snapshot.sidebar.browserTabs[0];
      tab.notes = Array.from({ length: 64 }, (_, i) => ({ id: "n" + i, text: "Annotation " + i,
        url: tab.url, width: tab.width, height: tab.height, x: 100, y: 100 }));
    }
    app.apply(snapshot);
    app.advance(800);
    const durations = [];
    let counts;
    for (let trial = 0; trial < 5; trial++) {
      // Prepare distinct transport snapshots outside the rendering timer.
      const frames = Array.from({ length: 500 }, (_, i) => {
        const frame = structuredClone(snapshot);
        if (workload === "activity64") frame.sidebar.items[0].line = "Build step " + i;
        if (workload === "focus16") frame.panes.forEach((p) => { p.focused = p.id === (i % count) + 1; });
        if (workload === "resize16") { frame.panes[0].iw += i % 2; frame.terminals[0].cols += i % 2; }
        return frame;
      });
      app.resetCounts();
      const start = performance.now();
      for (const frame of frames) { app.apply(frame); app.advance(16); }
      durations.push((performance.now() - start) * 1000 / frames.length);
      counts = { ...app.counts, ...app.renderWork };
    }
    durations.sort((a,b) => a-b);
    console.log(JSON.stringify({ workload, states: 500, medianUs: durations[2], counts }));
  }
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

test("idle chrome skips chip formatting, voice text writes and session marker layout", () => {
  const app = runtime();
  const snapshot = state(Array.from({ length: 64 }, (_, i) => pane(i + 1)));
  snapshot.voice = { speech: "Speech", controller: "Controller", model: "Model", config: "/voice.toml" };
  app.apply(snapshot);
  app.advance(800);
  app.resetCounts();
  for (let i = 0; i < 20; i++) {
    app.apply(structuredClone(snapshot));
    app.advance(16);
  }
  assert.equal(app.renderWork.text, 0, "idle snapshots must not replace voice text nodes");
  assert.equal(app.counts.layout, 0, "the session marker only measures when rows or their size change");
  assert.ok(app.renderWork.escapes < 1000, "idle formatting must not scale with 64 status chips");
  snapshot.voice.model = "Updated";
  snapshot.voice.config = "/new.toml";
  snapshot.panes[0].label = "Changed agent";
  app.apply(snapshot);
  assert.match(byID(app, "voice-provider").textContent, /Updated/);
  assert.match(byID(app, "voice-config").textContent, /new.toml/);
  assert.match(byID(app, "voice-target").textContent, /Changed agent/);
  assert.match(byID(app, "status").textContent, /Changed agent/);
});

test("cached status tracks mutable chips, modes, dimensions and attention", () => {
  const app = runtime(), snapshot = state([pane(1), pane(2)]);
  app.apply(snapshot);
  const status = byID(app, "status");
  snapshot.status.chips[0].name = "Renamed";
  snapshot.status.chips[0].marked = true;
  snapshot.status.chips[0].bell = true;
  snapshot.panes[0].iw = 74;
  snapshot.sidebar.attention = { pane: 2 };
  snapshot.sidebar.space.waiting = 2;
  app.apply(snapshot);
  assert.match(status.textContent, /Renamed/);
  assert.match(status.textContent, /74 × 17/);
  assert.match(status.textContent, /2 waiting/);
  assert.ok(status.querySelector(".chip.bell"));
  snapshot.status.mode = "leader";
  snapshot.status.hints = [["a", "Before"]];
  app.apply(snapshot);
  snapshot.status.hints[0][1] = "After";
  app.apply(snapshot);
  assert.match(status.textContent, /After/);
  snapshot.status.mode = "scroll";
  snapshot.status.scroll = 42;
  app.apply(snapshot);
  assert.match(status.textContent, /↑42/);
  snapshot.prompt = { head: "", tail: "", targets: ["One"] };
  app.apply(snapshot);
  snapshot.prompt.targets.push("Two");
  app.apply(snapshot);
  assert.match(status.textContent, /2 panes/);
  snapshot.prompt.head = "Typed";
  app.apply(snapshot);
  assert.match(byID(app, "composer").textContent, /Typed/);
  snapshot.prompt = null;
  snapshot.status.mode = "normal";
  app.apply(snapshot);
  assert.match(status.textContent, /Renamed/);
  assert.equal(status.classList.contains("prompt"), false);
});

test("resizing preserves status controls while updating terminal dimensions", () => {
  const app = runtime(), snapshot = state([pane(1), pane(2)]);
  app.apply(snapshot);
  const status = byID(app, "status");
  const chip = status.querySelector(".chip");
  const size = status.querySelector(".status-size");
  const writes = status.htmlWrites;
  for (let i = 0; i < 30; i++) {
    snapshot.panes[0].iw = 40 + i;
    snapshot.panes[0].ih = 10 + i;
    app.apply(structuredClone(snapshot));
    assert.equal(status.querySelector(".chip"), chip);
    assert.equal(status.querySelector(".status-size"), size);
    assert.equal(size.textContent, `${40 + i} × ${10 + i}`);
    assert.equal(size.title, `Focused terminal: ${40 + i} columns × ${10 + i} rows`);
  }
  assert.equal(status.htmlWrites, writes, "resizing must not replace status buttons");
  snapshot.prompt = { head: "", tail: "", targets: ["One"] };
  app.apply(snapshot);
  snapshot.panes[0].iw = 80;
  app.apply(snapshot);
  assert.equal(status.querySelector(".status-size"), null);
  snapshot.prompt = null;
  app.apply(snapshot);
  assert.equal(status.querySelector(".status-size").textContent, "80 × 39");
});

test("cached browser tabs and annotations follow in-place edits and viewport changes", () => {
  const app = runtime(), snapshot = browserState();
  const tab = snapshot.sidebar.browserTabs[0];
  const note = { id: "n1", text: "First", kind: "element", tag: "button", elementText: "Save", x: 100, y: 80,
    width: tab.width, height: tab.height, url: tab.url };
  tab.notes.push(note);
  app.apply(snapshot);
  const list = byID(app, "browser-notes-list");
  const pins = byID(app, "browser-pins");
  const first = list.firstElementChild;
  app.apply(structuredClone(snapshot));
  assert.equal(list.firstElementChild, first);
  tab.title = "Updated page";
  tab.marks = 7;
  note.text = "Changed";
  note.elementText = "Submit";
  note.x = 200;
  app.apply(snapshot);
  assert.match(byID(app, "agent-tabs").textContent, /Updated page/);
  assert.match(list.textContent, /Changed/);
  assert.match(list.textContent, /button · Submit/);
  assert.match(pins.innerHTML, /left:31.25%/);
  tab.scrollX = 200;
  app.apply(snapshot);
  assert.match(pins.innerHTML, /left:1.5%/);
  note.missing = true;
  app.apply(snapshot);
  assert.match(list.textContent, /Element no longer visible/);
  assert.equal(pins.children.length, 0);
});

test("cached titles refresh mutated metadata and preserve an open menu", () => {
  const app = runtime();
  const item = pane();
  const snapshot = state([item]);
  app.apply(snapshot);
  const header = app.panes.get(item.id).title;
  item.name = "Wren"; item.label = "codex"; item.title = "codex · Checking";
  item.dir = "/work/project"; item.n = 7; item.marked = true; item.bell = true;
  app.apply(snapshot);
  assert.equal(header.querySelector(".name").textContent, "Wren");
  assert.equal(header.querySelector(".sub").textContent, "codex");
  assert.equal(header.querySelector(".sub").getAttribute("title"), "Checking · /work/project");
  assert.equal(header.querySelector(".num").textContent, "7");
  assert.ok(header.querySelector(".badge.mark"));
  assert.ok(header.querySelector(".badge.bell"));
  openMenu(app);
  item.bell = false; item.activity = true; item.scroll = 12;
  app.apply(snapshot);
  assert.ok(header.querySelector(".badge.activity"));
  assert.equal(header.querySelector(".badge.scroll").textContent, "↑12");
  assert.equal(menuTrigger(app).getAttribute("aria-expanded"), "true");
  item.exited = true; item.exitCode = 23;
  app.apply(snapshot);
  assert.equal(header.querySelector(".badge.exit").textContent, "exit 23");
  assert.equal(header.querySelector(".badge.live"), null);
  assert.equal(menuTrigger(app).getAttribute("aria-expanded"), "true");
});

test("cached expanded rows refresh mutable child lists and facts", () => {
  const app = runtime();
  const item = pane();
  item.children = [{ depth: 1, name: "worker", pid: 42 }];
  const snapshot = state([item]);
  app.apply(snapshot);
  const sidebar = byID(app, "sidebar");
  const row = byID(app, "side-view").querySelector(".tile-slot");
  app.dispatch(sidebar, "mousedown", { target: row.querySelector(".row-name"), preventDefault() {} });
  app.apply(snapshot);
  item.children[0].name = "compiler"; item.children[0].pid = 84; item.children[0].depth = 2;
  item.age = "9m"; item.dir = "/work/updated"; item.line = "Running checks";
  item.name = "Finch"; item.work = "waiting"; item.since = "3s";
  app.apply(snapshot);
  assert.equal(row.querySelector(".row-name").textContent, "Finch");
  assert.equal(row.querySelector(".row-line").textContent, "Running checks");
  assert.match(row.querySelector(".row-work").textContent, /waiting3s/);
  const child = row.querySelector(".kid-list").firstElementChild;
  assert.match(child.textContent, /compiler84/);
  assert.equal(child.getAttribute("style"), "--depth:2");
  assert.match(row.querySelector(".detail-facts").textContent, /9m/);
  assert.match(row.querySelector(".detail-facts").textContent, /\/work\/updated/);
  item.children.length = 0;
  app.apply(snapshot);
  assert.match(row.querySelector(".kid-list").textContent, /nothing spawned/);
  app.dispatch(sidebar, "mousedown", { target: row.querySelector(".row-name"), preventDefault() {} });
  assert.equal(row.querySelector(".tile-detail"), null);
});

test("metadata caches follow focus, mode, theme and recreated pane nodes", () => {
  const app = runtime();
  const first = pane(1), second = pane(2);
  const snapshot = state([first, second]);
  app.apply(snapshot);
  const header = app.panes.get(1).title;
  const row = byID(app, "side-view").querySelector(".tile-list").firstElementChild;
  first.focused = false; second.focused = true; first.icon = "!";
  snapshot.theme.accent = "#f0a"; snapshot.status.mode = "leader";
  app.apply(snapshot);
  assert.equal(row.querySelector(".tile-row").classList.contains("on"), false);
  assert.equal(row.querySelector(".row-icon").textContent, "!");
  assert.equal(app.document.activeElement, app.panes.get(2).term.textarea);
  assert.equal(css(app.document.documentElement, "--accent"), "#f0a");
  assert.equal(byID(app, "status").querySelector(".leader-badge").textContent, "ctrl+b");
  app.apply(state([]));
  first.name = "Reopened"; first.generation++; first.focused = true;
  const reopened = state([first]);
  app.apply(reopened);
  assert.notEqual(app.panes.get(1).title, header);
  assert.equal(app.panes.get(1).title.querySelector(".name").textContent, "Reopened");
  const newRow = byID(app, "side-view").querySelector(".tile-list").firstElementChild;
  assert.notEqual(newRow, row);
  assert.equal(newRow.querySelector(".row-name").textContent, "Reopened");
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
  app.advance(200);
  assert.equal(sidebar.hidden, true);
  assert.equal(rail.hidden, true);
  assert.equal(css(stage, "width"), "1280px");
  assert.equal(css(stage, "top"), "62px");
});

test("sidebar toggle remains reachable and rapid transitions keep the latest state", () => {
  const app = runtime();
  const snapshot = browserState();
  app.apply(snapshot);
  app.advance(250);
  const sidebar = byID(app, "sidebar");
  const toggle = byID(app, "sidebar-toggle");
  const browser = byID(app, "browser-host");
  const address = browser.querySelector(".web-input");
  const addressValue = address.value;
  address.focus();
  toggle.click();
  assert.deepEqual(app.sent.at(-1), { t: "cmd", do: "sidebar" });
  snapshot.sidebar.open = false;
  snapshot.status.toast = { level: "info", text: "Saved" };
  app.apply(snapshot);
  assert.equal(toggle.getAttribute("aria-expanded"), "false");
  assert.equal(toggle.getAttribute("aria-label"), "Show sidebar");
  assert.equal(app.document.activeElement, toggle);
  assert.equal(sidebar.hidden, false);
  assert.equal(sidebar.classList.contains("closing"), true);
  assert.equal(browser.hidden, true);
  const closing = app.animations.at(-1);
  const before = app.sent.filter((message) => message.t === "key").length;
  app.dispatch(app.document, "keydown", { key: "Enter", target: toggle, preventDefault() {}, stopPropagation() {} });
  assert.deepEqual(app.sent.at(-1), { t: "cmd", do: "sidebar" });
  const commands = app.sent.length;
  app.dispatch(app.document, "keydown", { key: "Enter", target: toggle, repeat: true, preventDefault() {}, stopPropagation() {} });
  assert.equal(app.sent.length, commands);
  assert.equal(app.sent.filter((message) => message.t === "key").length, before);
  snapshot.sidebar.open = true;
  app.apply(snapshot);
  closing.onfinish();
  assert.equal(sidebar.hidden, false);
  assert.equal(sidebar.classList.contains("closing"), false);
  assert.equal(toggle.getAttribute("aria-expanded"), "true");
  app.advance(250);
  assert.equal(sidebar.classList.contains("opening"), false);
  assert.equal(byID(app, "browser-host"), browser);
  assert.equal(address.value, addressValue);
  const count = app.animations.length;
  app.apply(structuredClone(snapshot));
  assert.equal(app.animations.length, count);
  snapshot.sidebar.open = false;
  app.apply(snapshot);
  app.advance(150);
  assert.equal(sidebar.hidden, true);
  assert.equal(sidebar.classList.contains("closing"), false);
  assert.equal(toggle.hidden, false);
});

test("browser returns to the previous sidebar view with keyboard focus and its page intact", () => {
  const app = runtime();
  const snapshot = browserState();
  snapshot.sidebar.tab = "activity";
  app.apply(snapshot);
  app.advance(250);
  const sidebar = byID(app, "sidebar");
  const browser = byID(app, "browser-host");
  const browserTab = byID(app, "side-tabs").children.find((node) => node.dataset.tab === "browser");
  browserTab.focus();
  app.dispatch(app.document, "keydown", { key: "Enter", target: browserTab, preventDefault() {}, stopPropagation() {} });
  assert.deepEqual(app.sent.at(-1), { t: "side", tab: "browser" });
  snapshot.sidebar.tab = "browser";
  app.apply(snapshot);
  assert.equal(byID(app, "side-views").classList.contains("switching"), true);
  const back = browser.querySelector(".web-back");
  assert.equal(back.dataset.sideTab, "activity");
  assert.equal(back.getAttribute("aria-label"), "Back to sidebar");
  assert.match(back.textContent, /Sidebar/);
  back.focus();
  app.dispatch(app.document, "keydown", { key: " ", target: back, preventDefault() {}, stopPropagation() {} });
  assert.deepEqual(app.sent.at(-1), { t: "side", tab: "activity" });
  snapshot.sidebar.tab = "activity";
  app.apply(snapshot);
  assert.equal(app.document.activeElement.dataset.tab, "activity");
  app.advance(200);
  assert.equal(byID(app, "side-views").classList.contains("switching"), false);
  assert.equal(byID(app, "browser-host"), browser);
  assert.equal(app.sent.some((message) => message.request?.action === "close"), false);
  snapshot.sidebar.browserSession = "b2";
  snapshot.sidebar.tab = "browser";
  app.apply(snapshot);
  assert.equal(back.dataset.sideTab, "tiles");
  snapshot.sidebar.browserSession = "b1";
  app.apply(snapshot);
  assert.equal(back.dataset.sideTab, "activity");
});

test("app sidebar switches between different tabs and returns to previous sidebar view", () => {
  const app = runtime();
  const snapshot = appState();
  snapshot.sidebar.tab = "activity";
  app.apply(snapshot);
  app.advance(250);
  const appTab = byID(app, "side-tabs").children.find((node) => node.dataset.tab === "app");
  appTab.focus();
  app.dispatch(app.document, "keydown", { key: "Enter", target: appTab, preventDefault() {}, stopPropagation() {} });
  assert.deepEqual(app.sent.at(-1), { t: "side", tab: "app" });
  snapshot.sidebar.tab = "app";
  app.apply(snapshot);

  const host = byID(app, "app-host");
  const back = host.querySelector(".app-back");
  assert.equal(back.dataset.sideTab, "activity");
  back.click();
  assert.deepEqual(app.sent.at(-1), { t: "side", tab: "activity" });

  const tabA2 = host.querySelectorAll("[data-app-id]").find((node) => node.dataset.appId === "a2");
  assert.ok(tabA2);
  tabA2.click();
  assert.deepEqual(app.sent.findLast((m) => m.t === "appSelect"), { t: "appSelect", session: "app1", app: "a2", owner: "1:1" });
});

test("app sidebar opens even when no apps are running and stays open", () => {
  const app = runtime();
  const snapshot = state();
  snapshot.sidebar.open = true;
  snapshot.sidebar.tab = "tiles";
  snapshot.sidebar.appInstances = [];
  app.apply(snapshot);

  const appTab = byID(app, "side-tabs").children.find((node) => node.dataset.tab === "app");
  appTab.click();
  assert.deepEqual(app.sent.at(-1), { t: "side", tab: "app" });

  snapshot.sidebar.tab = "app";
  app.apply(snapshot);

  const host = byID(app, "app-host");
  assert.equal(host.hidden, false);
  const blank = host.querySelector("#app-blank");
  assert.equal(blank.hidden, false);
  assert.match(blank.textContent, /App Lab/);
  assert.equal(app.sent.at(-1)?.tab, "app");
});

const appActions = (app, action) => app.sent.filter((m) => m.t === "appAction" && (!action || m.appRequest.action === action));
function appReply(app, request, value = {}, error = "") {
  app.emit("feather:app", { session: request.session, requestId: request.requestId, app: request.appRequest.app, action: request.appRequest.action, value, error });
}
function paintedApp(app) {
  app.apply(appState());
  app.advance(450);
  appReply(app, appActions(app, "frame").at(-1), { data: "data:image/jpeg;base64,frame", revision: "r1", width: 640, height: 480, nativeWidth: 1920, nativeHeight: 1440 });
  app.images.at(-1).onload();
  return byID(app, "app-viewport");
}
function appKey(app, viewport, key, options = {}) {
  app.dispatch(viewport, "keydown", { key, preventDefault() {}, stopPropagation() {}, ...options });
}

test("CLI cursor metadata is scaled correctly and stays with its native app", () => {
  const app = runtime();
  const view = paintedApp(app);
  view.rect = { left: 0, top: 0, width: 800, height: 600 };
  byID(app, "app-canvas").rect = { left: 10, top: 20, width: 640, height: 480 };
  const snapshot = appState();
  snapshot.sidebar.appInstances[0].cursor = { x: 960, y: 720, sequence: 1, action: "move" };
  app.apply(snapshot);
  const cursor = byID(app, "app-cursor");
  assert.equal(cursor.hidden, false);
  assert.equal(cursor.style.transform, "translate(330px, 260px)");
  snapshot.sidebar.appInstances[0].active = false;
  snapshot.sidebar.appInstances[1].active = true;
  app.apply(snapshot);
  assert.equal(cursor.hidden, true, "another app must not inherit the pointer");
});

test("native app input is sent once, in order, with native coordinates", () => {
  const app = runtime();
  const view = paintedApp(app);
  const canvas = byID(app, "app-canvas");
  canvas.rect = { left: 10, top: 20, width: 640, height: 480 };
  const pointer = { target: canvas, clientX: 330, clientY: 260, button: 2, pointerId: 1, detail: 1, preventDefault() {} };
  app.dispatch(view, "pointerdown", pointer);
  app.dispatch(view, "pointerup", pointer);
  app.dispatch(view, "click", pointer);
  assert.equal(appActions(app, "click").length, 0);
  assert.deepEqual(appActions(app, "pointer")[0].appRequest, { action: "pointer", phase: "down", app: "a1", x: 960, y: 720, button: "right", clicks: 1 });
  appKey(app, view, "a");
  appKey(app, view, "b");
  appKey(app, view, "s", { ctrlKey: true });
  assert.equal(appActions(app, "type").length, 0);
  appReply(app, appActions(app, "pointer")[0], { phase: "down" });
  assert.equal(appActions(app, "type").length, 0, "text must wait for pointer release");
  appReply(app, appActions(app, "pointer").at(-1), { phase: "up" });
  assert.equal(appActions(app, "type").length, 1);
  assert.equal(appActions(app, "type")[0].appRequest.text, "ab");
  assert.equal(appActions(app, "key").length, 0);
  appReply(app, appActions(app, "type")[0]);
  assert.equal(appActions(app, "key")[0].appRequest.key, "ctrl+s");
  appReply(app, appActions(app, "key")[0]);
  appKey(app, view, "F12", { shiftKey: true });
  assert.equal(appActions(app, "key").at(-1).appRequest.key, "shift+f12");
});

test("native app paste, modifiers, and composition do not duplicate text", () => {
  const app = runtime();
  const view = paintedApp(app);
  appKey(app, view, "Control");
  appKey(app, view, "v", { ctrlKey: true });
  appKey(app, view, "a", { isComposing: true });
  assert.equal(appActions(app, "key").length, 0);
  assert.equal(appActions(app, "type").length, 0);
  app.dispatch(view, "paste", { clipboardData: { getData: () => "Zażółć\n世界" }, preventDefault() {}, stopPropagation() {} });
  assert.equal(appActions(app, "type").length, 1);
  assert.equal(appActions(app, "type")[0].appRequest.text, "Zażółć\n世界");
  appReply(app, appActions(app, "type")[0]);
  app.dispatch(view, "compositionend", { data: "猫" });
  assert.equal(appActions(app, "type").at(-1).appRequest.text, "猫");
});

test("native frame revisions avoid decoding and pause hidden polling", () => {
  const app = runtime();
  paintedApp(app);
  const canvas = byID(app, "app-canvas");
  const draws = canvas.canvasCalls.filter(([name]) => name === "drawImage").length;
  app.advance(200);
  const next = appActions(app, "frame").at(-1);
  assert.equal(next.appRequest.revision, "r1");
  assert.equal(next.appRequest.maxWidth, 640);
  appReply(app, next, { unchanged: true, revision: "r1" });
  for (let i = 0; i < 20; i++) app.apply(appState());
  assert.equal(app.images.length, 1);
  assert.equal(canvas.canvasCalls.filter(([name]) => name === "drawImage").length, draws);
  const hidden = appState();
  hidden.sidebar.tab = "tiles";
  app.apply(hidden);
  const count = appActions(app, "frame").length;
  app.advance(5000);
  assert.equal(appActions(app, "frame").length, count);
  app.apply(appState());
  app.advance(1500);
  assert.ok(appActions(app, "frame").length > count);
});

test("Overview pauses browser captures and viewport work until its sidebar returns", () => {
  const app = runtime(), snapshot = overviewSidebarState("browser");
  app.apply(snapshot);
  app.advance(0);
  const first = frames(app)[0];
  const viewport = byID(app, "browser-viewport");
  const resizes = app.sent.filter(m => m.request?.action === "resize").length;
  app.openOverview();
  assert.equal(app.sent.at(-1).t, "browserCancel");
  viewport.rect.width = 800;
  app.resizeBrowser();
  app.emit("feather:browser", { session: "b1", requestId: first.requestId, owner: "1:1", tab: "t1", action: "frame", value: { data: "obsolete" } });
  for (let i = 0; i < 20; i++) { app.apply(structuredClone(snapshot)); app.advance(100); }
  assert.equal(frames(app).length, 1);
  assert.equal(app.sent.filter(m => m.request?.action === "resize").length, resizes);
  assert.equal(app.browserFrames.has("t1"), false);
  app.write(1, bytes("still live"), 1);
  assert.equal(app.panes.get(1).term.writes.at(-1).bytes.toString(), "still live");
  app.closeOverview();
  app.advance(0);
  assert.equal(frames(app).length, 2);
  assert.equal(frames(app).at(-1).owner, "1:1");
  assert.equal(app.sent.filter(m => m.request?.action === "resize").at(-1).request.width, 800);
});

test("Overview defers native preview decoding and resumes the latest cached pixels", () => {
  for (const phase of ["decode", "capture"]) {
    const app = runtime(), snapshot = overviewSidebarState("app");
    app.apply(snapshot);
    app.advance(0);
    appReply(app, appActions(app, "frame").at(-1), { data: "first", revision: "r1", width: 640, height: 480, nativeWidth: 1920, nativeHeight: 1440 });
    const initial = app.images[0];
    if (phase === "capture") { initial.onload(); app.advance(100); }
    const framesBefore = appActions(app, "frame").length;
    const canvas = byID(app, "app-canvas");
    const drawsBefore = canvas.canvasCalls.filter(([name]) => name === "drawImage").length;
    app.openOverview();
    if (phase === "decode") initial.onload();
    else appReply(app, appActions(app, "frame").at(-1), { data: "latest", revision: "r2", width: 640, height: 480, nativeWidth: 1920, nativeHeight: 1440 });
    for (let i = 0; i < 20; i++) { app.apply(structuredClone(snapshot)); app.advance(100); }
    assert.equal(app.images.length, 1, "hidden previews must not start another decode");
    assert.equal(canvas.canvasCalls.filter(([name]) => name === "drawImage").length, drawsBefore);
    assert.equal(appActions(app, "frame").length, framesBefore);
    app.closeOverview();
    assert.equal(app.images.length, 2);
    assert.match(app.images[1].source, phase === "decode" ? /first$/ : /latest$/);
    app.images[1].onload();
    app.advance(0);
    assert.equal(appActions(app, "frame").length, framesBefore + 1);
    assert.equal(appActions(app, "frame").at(-1).appRequest.revision, phase === "decode" ? "r1" : "r2");
  }
});

test("Overview drains already queued native text once and releases a held pointer", () => {
  const app = runtime(), snapshot = overviewSidebarState("app");
  snapshot.sidebar.appInstances[0].hwnd = 101;
  app.apply(snapshot);
  app.advance(0);
  appReply(app, appActions(app, "frame").at(-1), { data: "first", revision: "r1", width: 640, height: 480, nativeWidth: 1920, nativeHeight: 1440 });
  app.images[0].onload();
  const viewport = byID(app, "app-viewport");
  appKey(app, viewport, "a");
  appKey(app, viewport, "b");
  const first = appActions(app, "type")[0];
  app.openOverview();
  appKey(app, viewport, "c");
  appReply(app, first);
  const second = appActions(app, "type").at(-1);
  assert.equal(second.appRequest.text, "b", "accepted text must finish on its original target");
  assert.equal(second.session, first.session);
  assert.equal(second.appRequest.app, first.appRequest.app);
  appReply(app, first);
  appReply(app, second);
  app.closeOverview();
  app.advance(0);
  assert.deepEqual(appActions(app, "type").map(m => m.appRequest.text), ["a", "b"]);
  app.dispatch(viewport, "pointerdown", { target: viewport, pointerId: 7, clientX: 100, clientY: 100, button: 0, preventDefault() {}, stopPropagation() {} });
  const down = appActions(app, "pointer").at(-1);
  app.openOverview();
  const cancel = appActions(app, "pointer").at(-1);
  assert.equal(cancel.appRequest.phase, "cancel");
  assert.equal(cancel.appRequest.app, down.appRequest.app);
  assert.equal(cancel.appRequest.window, down.appRequest.window);
});

test("Overview resumes previews only for the current native session", () => {
  const app = runtime(), snapshot = overviewSidebarState("app");
  app.apply(snapshot);
  app.advance(0);
  const old = appActions(app, "frame").at(-1);
  app.openOverview();
  const replacement = overviewSidebarState("app");
  replacement.sidebar.appSession = "app2";
  replacement.sidebar.appInstances = [{ ...replacement.sidebar.appInstances[0], id: "replacement" }];
  app.apply(replacement);
  appReply(app, old, { data: "obsolete", revision: "old" });
  app.advance(1000);
  assert.equal(app.images.length, 0);
  assert.equal(appActions(app, "frame").length, 1);
  app.closeOverview();
  app.advance(0);
  const next = appActions(app, "frame").at(-1);
  assert.equal(next.session, "app2");
  assert.equal(next.appRequest.app, "replacement");
});

test("native input wakes an idle frame timer and timeout never retries input", () => {
  const app = runtime();
  const view = paintedApp(app);
  for (let i = 0; i < 5; i++) {
    app.advance(1300);
    appReply(app, appActions(app, "frame").at(-1), { unchanged: true });
  }
  const count = appActions(app, "frame").length;
  appKey(app, view, "a");
  appKey(app, view, "b");
  app.advance(100);
  assert.equal(appActions(app, "frame").length, count + 1);
  app.advance(6000);
  appKey(app, view, "c");
  assert.equal(appActions(app, "type").length, 1);
  appReply(app, appActions(app, "type")[0]);
  assert.equal(appActions(app, "type").length, 1);
  appKey(app, view, "d");
  assert.equal(appActions(app, "type").at(-1).appRequest.text, "d");
});

test("switching native tabs discards queued input and stale frame replies", () => {
  const app = runtime();
  const view = paintedApp(app);
  appKey(app, view, "a");
  appKey(app, view, "b");
  const oldInput = appActions(app, "type")[0];
  const oldFrame = appActions(app, "frame").at(-1);
  const tab = byID(app, "app-host").querySelectorAll("[data-app-id]").find((node) => node.dataset.appId === "a2");
  tab.click();
  appReply(app, oldInput);
  appReply(app, oldFrame, { data: "stale" });
  assert.equal(appActions(app, "type").length, 1);
  assert.equal(app.images.length, 1);
  assert.equal(appActions(app, "select").length, 0);
  appKey(app, view, "c");
  assert.equal(appActions(app, "type").at(-1).appRequest.app, "a2");
});

test("window handoff clears old controls, queued input and delayed inspection replies", () => {
  const app = runtime();
  const view = paintedApp(app);
  const snapshot = appState();
  snapshot.sidebar.appInstances[0].hwnd = 100;
  snapshot.sidebar.appInstances[0].pid = 50;
  app.apply(snapshot);
  byID(app, "app-inspect-btn").click();
  const first = appActions(app, "inspect").at(-1);
  appReply(app, first, { elements: [{ ref: "ref:old:1", name: "Old control", type: "Button", enabled: true, patterns: ["Invoke"] }] });
  byID(app, "app-control-refresh").click();
  const delayed = appActions(app, "inspect").at(-1);
  appKey(app, view, "a");
  appKey(app, view, "b");
  const pending = appActions(app, "type").at(-1);
  assert.equal(pending.appRequest.window, 100);
  snapshot.sidebar.appInstances[0].hwnd = 200;
  app.apply(snapshot);
  assert.equal(byID(app, "app-inspect-btn").getAttribute("aria-pressed"), "false");
  appReply(app, delayed, { elements: [{ ref: "ref:old:2", name: "Stale control", enabled: true }] });
  appReply(app, pending);
  assert.equal(byID(app, "app-controls").querySelectorAll("[data-control-ref]").length, 0);
  assert.equal(appActions(app, "type").length, 1, "queued typing must not cross the handoff");
});

test("native dragging coalesces moves, clamps outside release and cancels on tab switch", () => {
  const app = runtime(), view = paintedApp(app);
  const canvas = byID(app, "app-canvas");
  const pointer = { target: canvas, clientX: 100, clientY: 100, button: 0, pointerId: 7, detail: 1, preventDefault() {} };
  app.dispatch(view, "pointerdown", pointer);
  assert.equal(view.capturedPointer, 7);
  for (let x = 101; x < 200; x++) app.dispatch(view, "pointermove", { ...pointer, clientX: x });
  app.dispatch(view, "pointerup", { ...pointer, clientX: 9999, clientY: 9999 });
  appReply(app, appActions(app, "pointer")[0], { phase: "down" });
  assert.equal(appActions(app, "pointer").length, 2, "moves should coalesce behind the press");
  assert.equal(appActions(app, "pointer").at(-1).appRequest.x, 597);
  appReply(app, appActions(app, "pointer").at(-1), { phase: "move" });
  assert.equal(appActions(app, "pointer").at(-1).appRequest.phase, "up");
  assert.equal(appActions(app, "pointer").at(-1).appRequest.x, 1919);
  assert.equal(appActions(app, "pointer").at(-1).appRequest.y, 1439);
  const tab = byID(app, "app-host").querySelectorAll("[data-app-id]").find((n) => n.dataset.appId === "a2");
  tab.click();
  const cancel = appActions(app, "pointer").at(-1).appRequest;
  assert.equal(cancel.phase, "cancel", "switching before release acknowledgment must release the old app");
  assert.equal(cancel.app, "a1");
});

test("native precision scrolling preserves both axes and accumulates queued wheel units", () => {
  const app = runtime(), view = paintedApp(app);
  const wheel = { target: view, clientX: 100, clientY: 100, deltaMode: 0, deltaX: 0, deltaY: 5, preventDefault() {} };
  app.dispatch(view, "wheel", wheel);
  assert.equal(appActions(app, "scroll")[0].appRequest.wheelDelta, -5);
  for (let i = 0; i < 20; i++) app.dispatch(view, "wheel", wheel);
  appReply(app, appActions(app, "scroll")[0]);
  assert.equal(appActions(app, "scroll").at(-1).appRequest.wheelDelta, -100);
  appReply(app, appActions(app, "scroll").at(-1));
  app.dispatch(view, "wheel", { ...wheel, deltaY: 1, deltaX: 2, deltaMode: 1 });
  assert.equal(appActions(app, "scroll").at(-1).appRequest.wheelDelta, -40);
  appReply(app, appActions(app, "scroll").at(-1));
  assert.equal(appActions(app, "scroll").at(-1).appRequest.wheelDelta, 80);
  assert.equal(appActions(app, "scroll").at(-1).appRequest.key, "horizontal");
});

test("native preview rests at one capture per second and reports measured frame latency", () => {
  const app = runtime();
  paintedApp(app);
  assert.equal(appActions(app, "frame")[0].appRequest.quality, 82);
  for (let i = 0; i < 10; i++) {
    const before = appActions(app, "frame").length;
    app.advance(1000);
    assert.equal(appActions(app, "frame").length, before + 1, "idle updates should arrive within one second plus capture");
    appReply(app, appActions(app, "frame").at(-1), { unchanged: true, captureMs: 30 });
  }
  assert.match(byID(app, "app-stream-status").textContent, /ms/);
  assert.match(byID(app, "app-stream-status").title, /capture: 30 ms/);
  app.advance(0);
  const settled = appActions(app, "frame").length;
  appReply(app, appActions(app, "frame").at(-1), { unchanged: true });
  app.advance(999);
  assert.equal(appActions(app, "frame").length, settled, "settled apps should avoid four captures per second");
  app.advance(1);
  assert.equal(appActions(app, "frame").length, settled + 1);
});

test("native preview waits for decoding while input stays immediate and later refines detail", () => {
  const app = runtime(), view = paintedApp(app);
  view.rect.width = 1800;
  appKey(app, view, "a");
  assert.equal(appActions(app, "type").length, 1);
  appReply(app, appActions(app, "type")[0]);
  app.advance(60);
  const moving = appActions(app, "frame").at(-1);
  assert.equal(moving.appRequest.quality, 70);
  assert.equal(moving.appRequest.maxWidth, 1280);
  appReply(app, moving, { data: "moving-frame", revision: "r2", width: 1280, height: 960, nativeWidth: 1920, nativeHeight: 1440 });
  const pending = app.images.at(-1), count = appActions(app, "frame").length;
  appKey(app, view, "b");
  assert.equal(appActions(app, "type").at(-1).appRequest.text, "b", "input must not wait for decode");
  app.advance(3000);
  assert.equal(appActions(app, "frame").length, count, "no capture queue while image decoding is slow");
  pending.onload();
  app.advance(50);
  const detail = appActions(app, "frame").at(-1);
  assert.equal(detail.appRequest.quality, 82);
  assert.equal(detail.appRequest.maxWidth, 1800);
  assert.match(byID(app, "app-stream-status").title, /decode and paint: 3000 ms/);
});

test("native preview recovers from failed or stalled decoding with fresh pixels", () => {
  const app = runtime();
  paintedApp(app);
  app.advance(100);
  appReply(app, appActions(app, "frame").at(-1), { data: "bad", revision: "bad" });
  app.images.at(-1).onerror();
  app.advance(200);
  assert.equal(appActions(app, "frame").at(-1).appRequest.revision, "");
  appReply(app, appActions(app, "frame").at(-1), { data: "stalled", revision: "stall" });
  const stalled = app.images.at(-1), before = appActions(app, "frame").length;
  app.advance(6200);
  assert.equal(appActions(app, "frame").length, before + 1);
  stalled.onload();
  assert.equal(appActions(app, "frame").at(-1).appRequest.revision, "");
});

test("native app recents remember successful launches and their mode across reloads", () => {
  const storage = new Map(), app = runtime({ storage });
  app.apply(appState());
  const target = byID(app, "app-open-target"), mode = byID(app, "app-launch-mode");
  target.value = "C:\\Tools\\editor.exe";
  mode.value = "compatibility";
  app.dispatch(byID(app, "app-open"), "submit", { preventDefault() {} });
  assert.equal(byID(app, "app-launch").textContent, "Launching…");
  appReply(app, appActions(app, "launch").at(-1), {}, "not found");
  assert.equal(storage.has("feather.appRecents"), false);
  assert.equal(target.value, "C:\\Tools\\editor.exe", "keep failed input editable");
  app.dispatch(byID(app, "app-open"), "submit", { preventDefault() {} });
  appReply(app, appActions(app, "launch").at(-1), { id: "new" });
  assert.equal(byID(app, "app-launch").textContent, "Launch");
  const restored = runtime({ storage });
  restored.apply(appState());
  byID(restored, "app-recents").querySelector("[data-app-recent]").click();
  const launch = appActions(restored, "launch").at(-1).appRequest;
  assert.equal(launch.path, "C:\\Tools\\editor.exe");
  assert.equal(launch.mode, "compatibility");
});

test("native control finder bounds large trees, keeps drafts through filtering and supports keyboard actions", () => {
  const app = runtime(), view = paintedApp(app);
  appKey(app, view, "f", { ctrlKey: true, shiftKey: true });
  assert.equal(appActions(app, "key").length, 0);
  assert.equal(app.document.activeElement, byID(app, "app-control-search"));
  let reads = 0;
  const elements = Array.from({ length: 2000 }, (_, index) => ({ ref: `ref:w:${index}`, mark: index + 1, type: index === 1999 ? "Edit" : "Button", patterns: index === 1999 ? ["Value"] : ["Invoke"], enabled: true,
    get name() { reads++; return index === 1999 ? "Last field" : `Action ${index}`; }, value: index === 1999 ? "old" : "" }));
  appReply(app, appActions(app, "inspect").at(-1), { elements });
  const list = byID(app, "app-control-list"), search = byID(app, "app-control-search"), host = byID(app, "app-host");
  assert.equal(list.querySelectorAll("[data-control-ref]").length, 80);
  const initialReads = reads;
  for (let i = 0; i < 30; i++) app.apply(appState());
  assert.equal(reads, initialReads, "unchanged control snapshots must not scan the tree again");
  list.querySelector("[data-control-more]").click();
  assert.equal(list.querySelectorAll("[data-control-ref]").length, 160);
  search.value = "Last field"; app.dispatch(search, "input", {});
  const input = list.querySelector("[data-control-value]");
  input.value = "unsaved draft"; app.dispatch(list, "input", { target: input });
  search.value = "Action 0"; app.dispatch(search, "input", {});
  app.dispatch(host, "keydown", { target: search, key: "Enter", preventDefault() {}, stopPropagation() {} });
  assert.equal(appActions(app, "click").at(-1).appRequest.ref, "ref:w:0");
  appReply(app, appActions(app, "click").at(-1));
  search.value = "Last field"; app.dispatch(search, "input", {});
  const restored = list.querySelector("[data-control-value]");
  assert.equal(restored.value, "unsaved draft");
  app.dispatch(host, "keydown", { target: restored, key: "Enter", preventDefault() {}, stopPropagation() {} });
  assert.equal(appActions(app, "type").at(-1).appRequest.text, "unsaved draft");
  app.dispatch(host, "keydown", { target: restored, key: "Escape", preventDefault() {}, stopPropagation() {} });
  assert.equal(app.document.activeElement, view);
});

test("native input errors remain readable while healthy previews continue", () => {
  const app = runtime(), view = paintedApp(app);
  appKey(app, view, "a");
  appReply(app, appActions(app, "type").at(-1), {}, "application rejected input");
  app.advance(100);
  appReply(app, appActions(app, "frame").at(-1), { unchanged: true });
  assert.equal(byID(app, "app-note").hidden, false);
  assert.match(byID(app, "app-note").textContent, /rejected input/);
});

test("native fit resizes once, follows viewport dimensions and disables on rejection", () => {
  const app = runtime(), view = paintedApp(app), fit = byID(app, "app-fit-btn");
  fit.click();
  for (let i = 0; i < 20; i++) app.apply(appState());
  app.advance(120);
  assert.equal(appActions(app, "resize").length, 1, "state updates must not starve or repeat resizing");
  assert.equal(appActions(app, "resize")[0].appRequest.width, 640);
  assert.equal(appActions(app, "resize")[0].appRequest.height, 480);
  appReply(app, appActions(app, "resize")[0], { resized: true });
  app.advance(150);
  assert.equal(appActions(app, "resize").length, 1);
  view.rect.width = 900;
  app.apply(appState());
  app.advance(120);
  assert.equal(appActions(app, "resize").at(-1).appRequest.width, 900);
  appReply(app, appActions(app, "resize").at(-1), {}, "close the app dialog before fitting its window");
  assert.equal(fit.getAttribute("aria-pressed"), "false");
  assert.match(byID(app, "app-note").textContent, /dialog/);
});

test("native pointer coordinates use the painted frame while replacement pixels decode", () => {
  const app = runtime(), view = paintedApp(app);
  app.advance(200);
  appReply(app, appActions(app, "frame").at(-1), { data: "new-size", width: 640, height: 480, nativeWidth: 640, nativeHeight: 480, revision: "r2" });
  const pointer = { target: byID(app, "app-canvas"), pointerId: 1, clientX: 100, clientY: 100, button: 0, detail: 1, preventDefault() {} };
  app.dispatch(view, "pointerdown", pointer);
  assert.equal(appActions(app, "pointer")[0].appRequest.x, 300, "old painted frame still represents the 1920 px surface");
  app.dispatch(view, "pointercancel", pointer);
  appReply(app, appActions(app, "pointer")[0], { phase: "down" });
  app.images.at(-1).onload();
  app.dispatch(view, "pointerdown", pointer);
  assert.equal(appActions(app, "pointer").at(-1).appRequest.x, 100);
});

test("native wheel retains fractional trackpad motion", () => {
  const app = runtime(), view = paintedApp(app);
  for (let i = 0; i < 4; i++) app.dispatch(view, "wheel", { clientX: 100, clientY: 100, deltaMode: 0, deltaX: 0, deltaY: 0.25, preventDefault() {} });
  assert.equal(appActions(app, "scroll").length, 1);
  assert.equal(appActions(app, "scroll")[0].appRequest.wheelDelta, -1);
});

test("native app controls follow scale changes and owner selection", () => {
  const app = runtime();
  paintedApp(app);
  const inspect = byID(app, "app-inspect-btn");
  inspect.click();
  const request = appActions(app, "inspect").at(-1);
  assert.equal(request.appRequest.app, "a1");
  const elements = [{ mark: 1, name: "Save", type: "Button", x: 930, y: 690, width: 60, height: 60 }];
  appReply(app, request, { elements });
  const pins = byID(app, "app-pins");
  assert.match(pins.innerHTML, /left:320px;top:240px/);
  const canvas = byID(app, "app-canvas");
  canvas.rect.width = 320;
  canvas.rect.height = 240;
  app.resize(canvas);
  assert.match(pins.innerHTML, /left:160px;top:120px/);
  assert.equal(inspect.getAttribute("aria-pressed"), "true");
  inspect.click();
  assert.equal(appActions(app, "unannotate").at(-1).appRequest.app, "a1");
  appReply(app, appActions(app, "unannotate").at(-1));
  assert.equal(pins.innerHTML, "");
  const snapshot = appState();
  snapshot.sidebar.appOwner = "2:1";
  snapshot.sidebar.appInstances[1].owner = "2:1";
  snapshot.sidebar.appInstances[1].active = true;
  app.apply(snapshot);
  const selected = byID(app, "app-host").querySelectorAll("[data-app-id]").find((node) => node.dataset.appId === "a2");
  assert.equal(selected.getAttribute("aria-selected"), "true");
});

test("native controls use exact references and work without a frame", () => {
  const app = runtime();
  app.apply(appState());
  byID(app, "app-inspect-btn").click();
  const inspect = appActions(app, "inspect").at(-1);
  appReply(app, inspect, { elements: [
    { ref: "ref:worker:1", mark: 1, name: "Save", type: "Button", handle: 42, enabled: true, patterns: ["Invoke"], width: 0, height: 0 },
    { ref: "ref:worker:2", mark: 2, name: "Name", type: "Edit", handle: 42, enabled: true, patterns: ["Value"], value: "old", width: 0, height: 0 }
  ] });
  const controls = byID(app, "app-controls");
  assert.equal(controls.hidden, false);
  const save = controls.querySelectorAll("[data-control-ref]").find((row) => row.dataset.controlRef === "ref:worker:1");
  save.querySelectorAll("[data-control-action]").find((button) => button.dataset.controlAction === "click").click();
  const click = appActions(app, "click").at(-1);
  assert.equal(click.appRequest.ref, "ref:worker:1");
  assert.equal(click.appRequest.handle, undefined);
  appReply(app, click);
  const field = controls.querySelectorAll("[data-control-ref]").find((row) => row.dataset.controlRef === "ref:worker:2");
  field.querySelector("[data-control-value]").value = "new";
  field.querySelectorAll("[data-control-action]").find((button) => button.dataset.controlAction === "type").click();
  const type = appActions(app, "type").at(-1);
  assert.equal(type.appRequest.ref, "ref:worker:2");
  assert.equal(type.appRequest.text, "new");
  appReply(app, type);
  const search = byID(app, "app-control-search");
  search.value = "Name";
  app.dispatch(search, "input", {});
  assert.equal(controls.querySelectorAll("[data-control-ref]").find((row) => row.dataset.controlRef === "ref:worker:1"), undefined);
});

test("native partial inspection notices survive frames and clear on refresh", () => {
  const app = runtime();
  paintedApp(app);
  byID(app, "app-inspect-btn").click();
  const request = appActions(app, "inspect").at(-1);
  const elements = [{ ref: "ref:worker:1", name: "Name", type: "Edit", enabled: true, patterns: ["Value"] }];
  appReply(app, request, { elements, truncated: true, incomplete: true });
  const status = byID(app, "app-control-status");
  assert.equal(status.hidden, false);
  assert.match(status.textContent, /first 1 controls/);
  assert.match(status.textContent, /unavailable/);
  app.advance(500);
  appReply(app, appActions(app, "frame").at(-1), { unchanged: true });
  assert.match(status.textContent, /unavailable/, "frame updates must not erase provider warnings");
  byID(app, "app-control-refresh").click();
  appReply(app, appActions(app, "inspect").at(-1), { elements, truncated: false, incomplete: false });
  assert.equal(status.hidden, true);
});

test("agent app selection follows changes within the same owner", () => {
  const app = runtime();
  const snapshot = appState();
  snapshot.sidebar.appInstances[0].active = true;
  snapshot.sidebar.appInstances[1].active = false;
  app.apply(snapshot);
  snapshot.sidebar.appInstances[0].active = false;
  snapshot.sidebar.appInstances[1].active = true;
  app.apply(snapshot);
  const selected = byID(app, "app-host").querySelectorAll("[data-app-id]").find((node) => node.dataset.appId === "a2");
  assert.equal(selected.getAttribute("aria-selected"), "true");
});

test("reduced motion skips and immediately finishes sidebar animations", () => {
  const app = runtime({ reducedMotion: true });
  const snapshot = state();
  app.apply(snapshot);
  snapshot.sidebar.tab = "browser";
  app.apply(snapshot);
  snapshot.sidebar.open = false;
  app.apply(snapshot);
  assert.equal(app.animations.length, 0);
  assert.equal(byID(app, "sidebar").hidden, true);
  app.setReducedMotion(false);
  snapshot.sidebar.open = true;
  app.apply(snapshot);
  snapshot.sidebar.tab = "tiles";
  app.apply(snapshot);
  assert.equal(app.animations.length, 2);
  app.setReducedMotion(true);
  assert.equal(byID(app, "sidebar").hidden, false);
  assert.equal(byID(app, "sidebar").classList.contains("opening"), false);
  assert.equal(byID(app, "side-views").classList.contains("switching"), false);
  assert.equal(app.animations.every((animation) => animation.playState === "idle"), true);
  app.setReducedMotion(false);
  snapshot.sidebar.open = false;
  app.apply(snapshot);
  assert.equal(byID(app, "sidebar").hidden, false);
  app.setReducedMotion(true);
  assert.equal(byID(app, "sidebar").hidden, true);
  app.advance(300);
  assert.equal(byID(app, "sidebar").hidden, true);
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
  assert.deepEqual(tabs.children.map((node) => node.dataset.tab), ["tiles", "review", "browser", "app", "activity"]);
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
  assert.deepEqual(byID(app, "side-tabs").children.map((node) => node.dataset.tab), ["tiles", "review", "browser", "app", "activity"]);
  assert.match(byID(app, "app-context").textContent, /main/);
  assert.equal(byID(app, "side-head").querySelector("[data-directory]").dataset.directory, "workspace");
  assert.equal(app.gitCalls.updates.at(-1).side.repo, snapshot.sidebar.repo);
  assert.equal(app.gitCalls.updates.at(-1).host, view.querySelector(".side-changes"));
  assert.equal(view.querySelectorAll(".opener").length, 0);
  app.dispatch(sidebar, "mousedown", { target: view.querySelector("[data-goto]"), preventDefault() {} });
  assert.deepEqual(app.sent.at(-1), { t: "focus", id: 2 });
  assert.equal(list.firstElementChild, first);
  app.dispatch(sidebar, "mousedown", { target: byID(app, "side-foot").querySelectorAll('[data-cmd]').find(node => node.dataset.cmd === "palette"), preventDefault() {} });
  assert.deepEqual(app.sent.at(-1), { t: "cmd", do: "palette" });
  app.dispatch(sidebar, "mousedown", { target: list.children[1].querySelector(".row-name"), preventDefault() {} });
  const detail = list.children[1].querySelector(".tile-detail");
  assert.ok(detail.classList.contains("opening"));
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
  assert.equal(app.gitCalls.updates.at(-1).side.repo, snapshot.sidebar.repo);
  const refreshedDetail = list.children[1].querySelector(".tile-detail");
  assert.ok(refreshedDetail);
  assert.equal(refreshedDetail.classList.contains("opening"), false);
});

test("session marker survives live rail updates", () => {
  const app = runtime();
  const snapshot = state();
  snapshot.rail.items = [
    { name: "One", dir: "/one", tiles: 1, states: ["working"], active: true, uptime: "1m" },
    { name: "Two", dir: "/two", tiles: 1, states: ["idle"], active: false, uptime: "1m" },
  ];
  app.apply(snapshot);
  app.advance(800);
  const list = byID(app, "rail-list");
  const marker = list.querySelector(".rail-marker");
  const rows = list.querySelectorAll(".rail-row");
  const updated = structuredClone(snapshot);
  updated.rail.active = 1;
  updated.rail.items[0].active = false;
  updated.rail.items[1].active = true;
  updated.rail.items[1].uptime = "2m";
  app.apply(updated);
  assert.equal(list.querySelector(".rail-marker"), marker);
  assert.equal(list.querySelectorAll(".rail-row")[0], rows[0]);
  assert.equal(list.querySelectorAll(".rail-row")[1], rows[1]);
  assert.equal(rows[1].classList.contains("on"), true);
  app.resetCounts();
  app.advance(16);
  assert.equal(app.counts.layout, 2, "a changed active session still measures its marker");
});

test("cancelled session renames invalidate the row render cache", () => {
  const app = runtime();
  app.apply(state());
  const rail = byID(app, "rail");
  const row = byID(app, "rail-list").querySelector(".rail-row");
  app.dispatch(rail, "dblclick", { target: row.querySelector(".rail-name"), preventDefault() {} });
  const field = row.querySelector(".rail-rename");
  field.value = "Uncommitted name";
  app.dispatch(field, "keydown", { key: "Escape", preventDefault() {}, stopPropagation() {} });
  assert.equal(row.querySelector(".rail-name").textContent, "Session");
  assert.equal(row.querySelector(".rail-rename"), null);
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

test("Git context follows sessions even while the panel is hidden", () => {
  const app = runtime();
  const snapshot = state();
  snapshot.sidebar.repo = { git: true, root: "C:/fixture", session: "session-a", branch: "main" };
  app.apply(snapshot);
  const updates = app.gitCalls.updates.length;
  snapshot.sidebar.open = false;
  snapshot.sidebar.repo = { git: true, root: "C:/other", session: "session-b", branch: "review" };
  app.apply(snapshot);
  assert.equal(app.gitCalls.contexts.at(-1), snapshot.sidebar);
  assert.equal(app.gitCalls.updates.length, updates);
  const result = { requestId: "git-1", session: "session-b", root: "C:/other", ok: true };
  app.emit("feather:git", result);
  assert.equal(app.gitCalls.results.at(-1), result);
  const branch = byID(app, "app-context").querySelector("[data-app-git]");
  assert.match(branch.textContent, /review/);
  app.dispatch(byID(app, "appbar"), "click", { target: branch });
  assert.equal(app.gitCalls.branches, 1);
});

test("Git controls keep keyboard, pointer and paste events out of terminals", () => {
  const app = runtime();
  app.apply(state());
  const panel = byID(app, "sidebar").querySelector(".git-panel");
  const button = app.document.createElement("button");
  button.setAttribute("data-cmd", "palette");
  panel.appendChild(button);
  button.focus();
  app.dispatch(app.document, "keydown", { target: button, key: "Enter", preventDefault() { throw new Error("intercepted Git key"); } });
  app.dispatch(byID(app, "sidebar"), "mousedown", { target: button, preventDefault() { throw new Error("intercepted Git click"); } });
  app.dispatch(app.document, "paste", { clipboardData: { getData: () => "private draft" }, preventDefault() { throw new Error("intercepted Git paste"); } });
  assert.equal(app.sent.length, 0);
  app.dispatchWindow("beforeunload");
  assert.equal(app.gitCalls.destroyed, 1);
  assert.deepEqual(app.sent.at(-1), { t: "quit" });
});

function gitState(overrides = {}) {
  const snapshot = state();
  snapshot.sidebar.repo = {
    git: true, root: "/work", session: "session-a", branch: "main", upstream: "origin/main", head: "1234567890abcdef1234567890abcdef12345678",
    total: 2, staged: 1, changed: 2, untracked: 0, conflicts: 0,
    files: [
      { path: "src/partial.js", name: "partial.js", dir: "src", code: "M", indexCode: "M", worktreeCode: "M", staged: true, unstaged: true, age: "2m" },
      { path: "src/working.js", name: "working.js", dir: "src", code: "M", indexCode: ".", worktreeCode: "M", staged: false, unstaged: true, age: "1m" },
    ],
    ...overrides,
  };
  return snapshot;
}

const gitRequests = (app) => app.sent.filter((message) => message.t === "git");
// The DOM stub stores each node's assigned markup, rather than serializing its
// descendants. Review now updates its bodies independently of the scroll host.
const reviewHTML = (app) => app.document.querySelectorAll(".git-review-body").map(body => body.innerHTML).join("");
const gitAction = (app, action) => app.document.querySelector(".git-panel").querySelectorAll("[data-git-action]").find((element) => element.dataset.gitAction === action);
const gitResult = (app, request, data = {}) => app.emit("feather:git", { requestId: request.requestId, action: request.action, root: request.root, session: request.session, ok: true, ...data });
const gitInput = (app, element, value) => {
  element.value = value;
  app.dispatch(element, "input", { target: element });
};
const submitGitForm = (app, selector) => app.dispatch(app.document.querySelector(selector), "submit", { preventDefault() {} });

test("Git keeps partial changes in both groups and preserves live inputs", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState();
  app.apply(snapshot);
  const input = app.document.querySelector(".git-commit-input");
  const staged = app.document.querySelector(".git-staged .git-file");
  const working = app.document.querySelector(".git-working .git-file");
  assert.equal(staged.dataset.path, working.dataset.path);
  assert.match(working.querySelector(".git-file-open").title, /partially staged/);
  assert.equal(working.querySelector(".git-file-dir").textContent, "src/");
  assert.equal(working.querySelector(".git-file-name").textContent, "partial.js");
  gitInput(app, input, "Keep this draft");
  input.focus();
  input.selectionStart = 5;
  input.selectionEnd = 9;
  app.resetCounts();
  for (let i = 0; i < 20; i++) app.apply(structuredClone(snapshot));
  assert.equal(app.document.querySelector(".git-commit-input"), input);
  assert.equal(app.document.activeElement, input);
  assert.equal(input.value, "Keep this draft");
  assert.equal(input.selectionStart, 5);
  assert.equal(input.selectionEnd, 9);
  assert.equal(app.document.querySelector(".git-staged .git-file"), staged);
  assert.equal(app.counts.html, 0);
});

test("Git stages individual and all paths without mixing partial versions", () => {
  const app = runtime({ realGit: true });
  app.apply(gitState());
  gitAction(app, "stage").click();
  let request = gitRequests(app).at(-1);
  assert.equal(request.path, "src/partial.js");
  assert.equal(request.action, "stage");
  assert.equal(request.root, "/work");
  assert.equal(request.session, "session-a");
  assert.equal(request.expectedBranch, "main");
  assert.equal(request.expectedUpstream, "origin/main");
  assert.equal(request.expectedHead, "1234567890abcdef1234567890abcdef12345678");
  assert.equal(gitAction(app, "unstage").disabled, true);
  gitResult(app, request);
  gitAction(app, "unstage").click();
  request = gitRequests(app).at(-1);
  assert.equal(request.action, "unstage");
  assert.equal(request.path, "src/partial.js");
  gitResult(app, request);
  for (const action of ["stage-all", "unstage-all"]) {
    gitAction(app, action).click();
    request = gitRequests(app).at(-1);
    assert.equal(request.action, action.split("-")[0]);
    assert.equal("path" in request, false);
    gitResult(app, request);
  }
});

test("Git diff escapes content and preserves selection surfaces during state refreshes", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState();
  app.apply(snapshot);
  // Opening from the changes list asks Go for the review face; the diff is read
  // once the panel is actually showing it.
  app.document.querySelector(".git-working .git-file-open").click();
  assert.ok(app.sent.some(message => message.t === "side" && message.tab === "review"));
  snapshot.sidebar.tab = "review";
  app.apply(structuredClone(snapshot));
  const request = gitRequests(app).at(-1);
  assert.equal(request.action, "diff");
  assert.equal(request.staged, false);
  const diff = "diff --git a/src/partial.js b/src/partial.js\n--- a/src/partial.js\n+++ b/src/partial.js\n@@ -1,2 +1,2 @@\n-old\n+<script>alert(1)</script>\n+++ marker\n";
  gitResult(app, request, { diff, truncated: true });
  const content = app.document.querySelector(".git-review-scroll");
  assert.match(reviewHTML(app), /&lt;script&gt;/);
  assert.equal(content.querySelector("script"), null);
  assert.equal(content.querySelectorAll(".is-add").length, 2);
  assert.match(app.document.querySelector(".git-review-note").textContent, /truncated/);
  const firstFile = content.firstElementChild;
  content.scrollTop = 160;
  const writes = content.htmlWrites;
  for (let i = 0; i < 10; i++) app.apply(structuredClone(snapshot));
  assert.equal(content.firstElementChild, firstFile);
  assert.equal(content.htmlWrites, writes);
  assert.equal(content.scrollTop, 160);
  assert.equal(byID(app, "sidebar").inert, false);
});

test("Review keeps unrelated diff nodes while replies, controls and mutable stats change", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState();
  snapshot.sidebar.tab = "review";
  snapshot.sidebar.repo.files[0].staged = false;
  snapshot.sidebar.repo.files[0].workingStats = { known: true, added: 1, removed: 0 };
  app.apply(snapshot);
  gitResult(app, gitRequests(app).at(-1), { diff: "@@ -1 +1 @@\n+first <escaped>" });
  const column = app.document.querySelector(".git-review-scroll");
  const first = column.firstElementChild;
  const line = first.querySelector(".git-diff-line");
  const toggle = first.querySelector(".git-review-toggle");
  toggle.focus();
  column.scrollTop = 120;
  const reads = app.gitWork.diffs;
  for (let i = 0; i < 5; i++) app.apply(structuredClone(snapshot));
  assert.equal(app.gitWork.diffs, reads, "unchanged snapshots never parse cached diffs");
  assert.equal(first.querySelector(".git-review-toggle"), toggle);
  assert.equal(app.document.activeElement, toggle);
  column.children[1].querySelector(".git-review-toggle").click();
  gitResult(app, gitRequests(app).at(-1), { diff: "@@ -1 +1 @@\n+second reply" });
  assert.equal(app.gitWork.diffs, reads + 1, "a reply only parses its own diff");
  assert.equal(first.querySelector(".git-diff-line"), line);
  assert.equal(app.document.activeElement, toggle);
  assert.equal(column.scrollTop, 120);
  snapshot.sidebar.repo.files[0].workingStats.added = 9;
  app.apply({ ...snapshot, sidebar: { ...snapshot.sidebar } });
  assert.match(first.querySelector(".git-line-counts").textContent, /\+9/);
  assert.equal(first.querySelector(".git-diff-line"), line);
  assert.equal(app.gitWork.diffs, reads + 1);
  first.querySelector(".git-file-action").click();
  assert.equal(first.querySelector(".git-file-action").disabled, true);
  assert.equal(first.querySelector(".git-diff-line"), line);
  gitResult(app, gitRequests(app).at(-1));
  assert.equal(first.querySelector(".git-file-action").disabled, false);
  app.document.querySelector(".git-review-wrap").click();
  assert.equal(first.querySelector(".git-diff-line"), line);
  first.querySelector(".git-review-toggle").click();
  assert.equal(first.querySelector(".git-review-body").hidden, true);
  assert.equal(first.querySelector(".git-diff-line"), null, "closing releases diff DOM");
  first.querySelector(".git-review-toggle").click();
  assert.equal(first.querySelector(".git-review-body").hidden, false);
  assert.match(reviewHTML(app), /first &lt;escaped&gt;/);
  assert.equal(app.gitWork.diffs, reads + 2, "reopening builds only that body's markup");
  assert.equal(gitRequests(app).filter(request => request.action === "diff").length, 2, "reopening retains the loaded raw result");
});

test("Review actual read revisions refresh same-count content while preserving unchanged diff DOM", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState({ revision: "10" });
  snapshot.sidebar.tab = "review";
  app.apply(structuredClone(snapshot));
  const original = "@@ -1 +1 @@\n-before\n+version one";
  gitResult(app, gitRequests(app).at(-1), { diff: original });
  const article = app.document.querySelector(".git-review-file");
  const line = article.querySelector(".git-diff-line");
  const toggle = article.querySelector(".git-review-toggle");
  toggle.focus();
  const requests = gitRequests(app).length;
  app.resetCounts();
  for (let i = 0; i < 20; i++) app.apply(structuredClone(snapshot));
  assert.equal(gitRequests(app).length, requests, "CPU/age snapshots do not refetch diffs");
  assert.equal(app.counts.html, 0);
  assert.equal(app.counts.layout, 0, "unchanged snapshots reuse the visibility scan");
  snapshot.sidebar.repo.revision = "11";
  app.apply(structuredClone(snapshot));
  assert.equal(article.querySelector(".git-diff-line"), line, "old content remains while a fresh read is pending");
  gitResult(app, gitRequests(app).at(-1), { diff: original });
  assert.equal(article.querySelector(".git-diff-line"), line, "identical raw diff retains parsed DOM and selection");
  snapshot.sidebar.repo.revision = "12";
  app.apply(structuredClone(snapshot));
  gitResult(app, gitRequests(app).at(-1), { diff: "@@ -1 +1 @@\n-before\n+version two" });
  assert.match(reviewHTML(app), /version two/);
  assert.doesNotMatch(reviewHTML(app), /version one/);
  assert.equal(app.document.querySelector(".git-review-file"), article);
  assert.equal(article.querySelector(".git-review-toggle"), toggle);
  assert.equal(app.document.activeElement, toggle);
  // This delayed same-root snapshot predates checkout; branch/head must not roll back.
  const old = structuredClone(snapshot);
  old.sidebar.repo.revision = "11";
  old.sidebar.repo.branch = "obsolete";
  app.apply(old);
  assert.match(reviewHTML(app), /version two/);
  article.querySelector(".git-file-action").click();
  assert.equal(gitRequests(app).at(-1).expectedBranch, "main", "old same-root reads cannot roll the branch back");
});

test("Review manual refresh validates content and rejects older action snapshots", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState({ revision: "20" });
  snapshot.sidebar.tab = "review";
  app.apply(structuredClone(snapshot));
  gitResult(app, gitRequests(app).at(-1), { diff: "@@ -1 +1 @@\n+old" });
  app.document.querySelector(".git-review-refresh").click();
  const refresh = gitRequests(app).at(-1);
  assert.equal(refresh.action, "refresh");
  gitResult(app, refresh, { repo: structuredClone(snapshot.sidebar.repo) });
  const reread = gitRequests(app).at(-1);
  assert.equal(reread.action, "diff", "manual refresh refetches even an equal read revision");
  gitResult(app, reread, { diff: "@@ -1 +1 @@\n+manual update" });
  app.document.querySelector(".git-review-refresh").click();
  const delayed = gitRequests(app).at(-1);
  snapshot.sidebar.repo.revision = "21";
  snapshot.sidebar.repo.branch = "new-branch";
  app.apply(structuredClone(snapshot));
  gitResult(app, gitRequests(app).at(-1), { diff: "@@ -1 +1 @@\n+fresh branch" });
  const count = gitRequests(app).length;
  gitResult(app, delayed, { repo: { ...snapshot.sidebar.repo, revision: "20", branch: "main" } });
  assert.equal(gitRequests(app).length, count, "late refresh cannot invalidate a newer status");
  assert.match(reviewHTML(app), /fresh branch/);
  app.document.querySelector(".git-review-file .git-file-action").click();
  assert.equal(gitRequests(app).at(-1).expectedBranch, "new-branch");
});

test("Review refreshes only visible stale files with four concurrent requests and advances queued work", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState({ revision: "30", total: 100, staged: 0, changed: 100,
    files: Array.from({ length: 100 }, (_, i) => ({ path: `file-${i}.js`, code: "M", unstaged: true })) });
  snapshot.sidebar.tab = "review";
  app.apply(structuredClone(snapshot));
  const column = app.document.querySelector(".git-review-scroll");
  gitResult(app, gitRequests(app).at(-1), { diff: "@@ -1 +1 @@\n+first" });
  const rows = [...column.children];
  for (let i = 1; i < rows.length; i++) rows[i].rect.top = 5000 + i * 100;
  app.document.querySelector(".git-review-fold").click();
  app.document.querySelector(".git-review-fold").click();
  assert.equal(gitRequests(app).length, 1, "open offscreen rows stay lazy");
  snapshot.sidebar.repo.revision = "31";
  app.apply(structuredClone(snapshot));
  const obsolete = gitRequests(app).at(-1);
  snapshot.sidebar.repo.revision = "32";
  app.apply(structuredClone(snapshot));
  assert.equal(gitRequests(app).length, 2, "new revisions do not duplicate in-flight work");
  gitResult(app, obsolete, { diff: "@@ -1 +1 @@\n+stale reply" });
  assert.doesNotMatch(reviewHTML(app), /stale reply/);
  gitResult(app, gitRequests(app).at(-1), { diff: "@@ -1 +1 @@\n+latest" });
  assert.match(reviewHTML(app), /latest/);
  for (const row of rows) row.rect.top = 0;
  app.dispatch(column, "scroll", { target: column });
  const firstBatch = gitRequests(app).slice(-4);
  assert.equal(gitRequests(app).length, 7, "only four newly visible requests enter the bridge");
  gitResult(app, firstBatch[0], { diff: "@@ -1 +1 @@\n+another" });
  assert.equal(gitRequests(app).length, 8, "a completed slot advances the fifth visible file");
  snapshot.sidebar.open = false;
  app.apply(structuredClone(snapshot));
  snapshot.sidebar.repo.revision = "33";
  app.apply(structuredClone(snapshot));
  for (const request of gitRequests(app).slice(-4)) gitResult(app, request, { diff: "@@ -1 +1 @@\n+late hidden" });
  assert.equal(gitRequests(app).length, 8, "hidden review does not start stale loads");
});

test("Review reorders retained articles and removes absent files", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState();
  snapshot.sidebar.tab = "review";
  app.apply(snapshot);
  gitResult(app, gitRequests(app).at(-1), { diff: "@@ -1 +1 @@\n+retained content" });
  const column = app.document.querySelector(".git-review-scroll");
  const [first, second] = column.children;
  const line = first.querySelector(".git-diff-line");
  snapshot.sidebar.repo.files.reverse();
  app.apply(structuredClone(snapshot));
  assert.deepEqual(column.children, [second, first]);
  assert.equal(first.querySelector(".git-diff-line"), line);
  snapshot.sidebar.repo.files.pop();
  app.apply(structuredClone(snapshot));
  assert.deepEqual(column.children, [second]);
  assert.equal(first.parentNode, null);
  snapshot.sidebar.repo.files.push({ path: "src/new.js", unstaged: true, code: "?" });
  app.apply(structuredClone(snapshot));
  const added = column.children[1];
  added.querySelector(".git-review-toggle").click();
  assert.equal(gitRequests(app).at(-1).path, "src/new.js");
  gitResult(app, gitRequests(app).at(-1), { diff: "@@ -0,0 +1 @@\n+new content" });
  assert.match(added.querySelector(".git-review-body").textContent, /new content/);
});

test("Review defers hidden diff markup and rejects replies from an invalidated branch", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState();
  snapshot.sidebar.tab = "review";
  app.apply(structuredClone(snapshot));
  const old = gitRequests(app).at(-1);
  snapshot.sidebar.repo.branch = "topic";
  app.apply(structuredClone(snapshot));
  const current = gitRequests(app).at(-1);
  assert.notEqual(current.requestId, old.requestId);
  gitResult(app, old, { diff: "@@ -1 +1 @@\n+obsolete branch" });
  assert.equal(app.gitWork.diffs, 0);
  assert.doesNotMatch(reviewHTML(app), /obsolete branch/);
  snapshot.sidebar.open = false;
  app.apply(structuredClone(snapshot));
  gitResult(app, current, { diff: "@@ -1 +1 @@\n+current branch" });
  assert.equal(app.gitWork.diffs, 0, "hidden replies retain data without building markup");
  snapshot.sidebar.open = true;
  app.apply(structuredClone(snapshot));
  assert.equal(app.gitWork.diffs, 1);
  assert.match(reviewHTML(app), /current branch/);
  assert.doesNotMatch(reviewHTML(app), /obsolete branch/);
  snapshot.sidebar.repo.head = "new-head";
  app.apply(structuredClone(snapshot));
  gitResult(app, gitRequests(app).at(-1), { diff: "@@ -1 +1 @@\n+changed current content" });
  assert.equal(app.gitWork.diffs, 2);
  assert.match(reviewHTML(app), /changed current content/);
  assert.doesNotMatch(reviewHTML(app), /\+current branch/);
});

test("Review has its own column and opening a file from Changes lands on it there", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState();
  app.apply(snapshot);
  const search = app.document.querySelector(".git-filter");
  gitInput(app, search, "WORKING");
  const rows = app.document.querySelectorAll(".git-file");
  assert.equal(rows.filter(row => !row.hidden).length, 1);
  rows.find(row => !row.hidden).querySelector(".git-file-open").click();
  assert.equal(byID(app, "sidebar").inert, false);
  assert.equal(byID(app, "stage").inert, false);
  const review = app.document.querySelector(".git-review");
  assert.equal(review.parentNode, byID(app, "side-views"));
  assert.ok(app.sent.some(message => message.t === "side" && message.tab === "review"));
  assert.equal(review.hidden, true); // Wait for the backend's selected tab.
  snapshot.sidebar.tab = "review";
  app.apply(structuredClone(snapshot));
  assert.equal(byID(app, "sidebar").classList.contains("reviewing"), true);
  assert.equal(review.hidden, false);
  // The file that was clicked is the one open, on the side that was clicked.
  assert.equal(app.document.querySelector(".git-scope span").textContent, "Unstaged");
  const open = app.document.querySelectorAll(".git-review-file.is-open");
  assert.equal(open.length, 1);
  assert.equal(open[0].dataset.path, "src/working.js");
  assert.equal(gitRequests(app).at(-1).path, "src/working.js");
  assert.equal(gitRequests(app).at(-1).staged, false);
  // The changes list keeps its own search while the column reads.
  snapshot.sidebar.tab = "tiles";
  app.apply(structuredClone(snapshot));
  assert.equal(review.hidden, true);
  assert.equal(app.document.querySelector(".git-filter"), search);
  assert.equal(search.value, "WORKING");
  assert.equal(app.document.querySelectorAll(".git-file.is-selected").length, 1);
  gitInput(app, search, "does-not-exist");
  assert.equal(app.document.querySelector(".git-filter-empty").hidden, false);
});

test("The review column reads one side of a file and shows the diff without gutters", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState();
  snapshot.sidebar.repo.files[0].workingStats = { known: true, added: 15, removed: 3 };
  snapshot.sidebar.repo.files[0].stagedStats = { known: true, added: 2, removed: 1 };
  snapshot.sidebar.repo.files[1].workingStats = { binary: true, known: false };
  app.apply(snapshot);
  assert.match(app.document.querySelector(".git-working .git-file-stats").textContent, /\+15−3/);
  assert.match(app.document.querySelector(".git-staged .git-file-stats").textContent, /\+2−1/);
  snapshot.sidebar.tab = "review";
  app.apply(structuredClone(snapshot));
  // Every changed file is in the column, and the first one is already reading.
  const files = app.document.querySelectorAll(".git-review-file");
  assert.deepEqual(files.map(file => file.dataset.path), ["src/partial.js", "src/working.js"]);
  assert.equal(app.document.querySelectorAll(".git-review-file.is-open").length, 1);
  const working = gitRequests(app).at(-1);
  assert.equal(working.path, "src/partial.js");
  gitResult(app, working, { diff: "@@ -1,2 +5,3 @@\n-old\n+new one\n+new two\n context" });
  // The four unchanged lines git left out are counted rather than dropped.
  assert.match(reviewHTML(app), /4 unmodified lines/);
  assert.doesNotMatch(reviewHTML(app), /@@/);
  const lines = app.document.querySelectorAll(".git-diff-line");
  assert.deepEqual(lines.map(line => line.querySelector(".git-line-text").textContent), ["old", "new one", "new two", "context"]);
  assert.deepEqual(lines.map(line => line.querySelector(".git-line-number").textContent), ["1", "5", "6", "7"]);
  assert.equal(lines.filter(line => line.querySelectorAll(".git-line-number").length !== 1).length, 0);
});

test("Review scope keeps each side's diff apart and stages the file it is showing", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState();
  app.apply(snapshot);
  snapshot.sidebar.tab = "review";
  app.apply(structuredClone(snapshot));
  const working = gitRequests(app).at(-1);
  assert.equal(working.staged, false);
  const scope = app.document.querySelector(".git-scope");
  scope.click();
  app.document.querySelectorAll("[data-scope]").find(item => item.dataset.scope === "staged").click();
  assert.equal(app.document.querySelector(".git-scope span").textContent, "Staged");
  const staged = gitRequests(app).at(-1);
  assert.equal(staged.staged, true);
  // The working read comes back late; it belongs to the side nobody is on.
  gitResult(app, staged, { diff: "@@ -1 +1 @@\n+staged version" });
  gitResult(app, working, { diff: "@@ -1 +1 @@\n+wrong old result" });
  assert.match(reviewHTML(app), /staged version/);
  assert.doesNotMatch(reviewHTML(app), /wrong old result/);
  app.document.querySelector(".git-review-head .git-file-action").click();
  const request = gitRequests(app).at(-1);
  assert.equal(request.action, "unstage");
  assert.equal(request.path, "src/partial.js");
});

test("Git commit waits for explicit submit and retains drafts on errors", () => {
  const app = runtime({ realGit: true });
  app.apply(gitState());
  const input = app.document.querySelector(".git-commit-input");
  assert.equal(app.document.querySelector(".git-commit-submit").disabled, true);
  gitInput(app, input, "Describe staged work");
  assert.equal(gitRequests(app).length, 0);
  submitGitForm(app, ".git-commit-form");
  const request = gitRequests(app).at(-1);
  assert.equal(request.action, "commit");
  assert.equal(request.text, "Describe staged work");
  assert.equal(app.document.querySelector(".git-commit-submit").disabled, true);
  gitResult(app, request, { ok: false, error: "A commit hook rejected the message" });
  assert.equal(input.value, "Describe staged work");
  assert.match(app.document.querySelector(".git-feedback").textContent, /hook rejected/);
  assert.equal(app.document.querySelector(".git-commit-submit").disabled, false);
});

test("Git commit completion clears only the submitted draft", () => {
  const app = runtime({ realGit: true });
  app.apply(gitState());
  const input = app.document.querySelector(".git-commit-input");
  gitInput(app, input, "First commit");
  submitGitForm(app, ".git-commit-form");
  const first = gitRequests(app).at(-1);
  gitInput(app, input, "Next commit draft");
  gitResult(app, first);
  assert.equal(input.value, "Next commit draft");
  submitGitForm(app, ".git-commit-form");
  gitResult(app, gitRequests(app).at(-1));
  assert.equal(input.value, "");
});

test("Git branch picker preserves current state and confirms create or switch", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState();
  app.apply(snapshot);
  gitAction(app, "branches").focus();
  gitAction(app, "branches").click();
  assert.equal(app.document.querySelector(".git-create-branch").disabled, true);
  gitResult(app, gitRequests(app).at(-1), { branches: [{ name: "main", current: true }, { name: "origin/topic", remote: true }] });
  app.apply(structuredClone(snapshot));
  assert.equal(app.document.querySelector(".git-branch-item.is-current").disabled, true);
  const input = app.document.querySelector(".git-branch-input");
  gitInput(app, input, "codex/new-branch");
  submitGitForm(app, ".git-branch-form");
  assert.equal(gitRequests(app).length, 1);
  assert.equal(app.document.activeElement, app.document.querySelector(".git-confirm-cancel"));
  assert.match(app.document.querySelector(".git-confirm").textContent, /Local changes are present/);
  app.document.querySelector(".git-confirm-submit").click();
  const request = gitRequests(app).at(-1);
  assert.equal(request.action, "checkout");
  assert.equal(request.text, "codex/new-branch");
  assert.equal(request.create, true);
  gitResult(app, request);
  assert.equal(app.document.querySelector(".git-dialog"), null);
  assert.equal(app.document.activeElement, gitAction(app, "branches"));
});

test("Git remote writes require confirmation and reject stale branch context", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState({ files: [], total: 0, staged: 0, changed: 0 });
  app.apply(snapshot);
  gitAction(app, "push").click();
  assert.equal(gitRequests(app).length, 0);
  assert.match(app.document.querySelector(".git-confirm").textContent, /origin\/main/);
  const changed = structuredClone(snapshot);
  changed.sidebar.repo.branch = "different";
  app.apply(changed);
  assert.equal(app.document.querySelector(".git-confirm-submit").disabled, true);
  app.document.querySelector(".git-confirm-submit").click();
  assert.equal(gitRequests(app).length, 0);
  app.document.querySelector(".git-confirm-cancel").click();
  gitAction(app, "push").click();
  app.document.querySelector(".git-confirm-submit").click();
  assert.equal(gitRequests(app).at(-1).action, "push");
  gitResult(app, gitRequests(app).at(-1));
  gitAction(app, "pull").click();
  assert.match(app.document.querySelector(".git-confirm").textContent, /fast-forward/);
  app.document.querySelector(".git-confirm-cancel").click();
  assert.equal(gitRequests(app).length, 1);
});

test("Git disables unsupported remote actions and accepts refresh after status errors", () => {
  const app = runtime({ realGit: true });
  app.apply(gitState());
  assert.equal(gitAction(app, "pull").disabled, true);
  app.apply(gitState({ upstream: "", files: [], total: 0, staged: 0, changed: 0 }));
  assert.equal(gitAction(app, "push").disabled, false);
  assert.equal(gitAction(app, "push").textContent, "Publish");
  assert.equal(gitAction(app, "pull").disabled, true);
  assert.equal(gitAction(app, "fetch").disabled, false);
  app.apply(gitState({ err: "Temporary status failure" }));
  assert.equal(gitAction(app, "refresh").disabled, false);
  gitAction(app, "refresh").click();
  assert.equal(gitRequests(app).at(-1).action, "refresh");
});

test("Git confirmation rejects new commits on the same branch", () => {
  const app = runtime({ realGit: true });
  app.apply(gitState());
  gitAction(app, "push").click();
  app.apply(gitState({ head: "abcdef1234567890abcdef1234567890abcdef12" }));
  assert.equal(app.document.querySelector(".git-confirm-submit").disabled, true);
  app.document.querySelector(".git-confirm-submit").click();
  assert.equal(gitRequests(app).length, 0);
  assert.match(app.document.querySelector(".git-dialog .git-feedback").textContent, /new commits/);
});

test("Git counts remain correct when the visible file list is truncated", () => {
  const app = runtime({ realGit: true });
  app.apply(gitState({ files: [], total: 80, staged: 60, changed: 20 }));
  const input = app.document.querySelector(".git-commit-input");
  gitInput(app, input, "Commit all staged files");
  assert.equal(app.document.querySelector(".git-commit-submit").disabled, false);
  assert.match(app.document.querySelector(".git-commit-submit").textContent, /60 staged/);
  assert.match(app.document.querySelector(".git-limit").textContent, /0 of 80/);
  assert.equal(gitAction(app, "stage-all").disabled, false);
  assert.equal(gitAction(app, "pull").disabled, true);
});

test("Git sessions isolate drafts, pending results and open dialogs", () => {
  const app = runtime({ realGit: true });
  const first = gitState();
  app.apply(first);
  const input = app.document.querySelector(".git-commit-input");
  gitInput(app, input, "Session A draft");
  gitAction(app, "refresh").click();
  const old = gitRequests(app).at(-1);
  app.apply(gitState({ session: "session-b" }));
  assert.equal(input.value, "");
  gitInput(app, input, "Session B draft");
  gitResult(app, old, { repo: { ...first.sidebar.repo, branch: "stale-result" } });
  assert.equal(app.document.querySelector(".git-branch span").textContent, "main");
  assert.equal(input.value, "Session B draft");
  gitAction(app, "branches").click();
  assert.ok(app.document.querySelector(".git-dialog"));
  app.apply(structuredClone(first));
  assert.equal(app.document.querySelector(".git-dialog"), null);
  assert.equal(input.value, "Session A draft");
  assert.equal(byID(app, "sidebar").inert, false);
});

test("Git mismatched responses stay pending and delayed operations cannot be repeated", () => {
  const app = runtime({ realGit: true });
  app.apply(gitState());
  gitAction(app, "fetch").click();
  const request = gitRequests(app).at(-1);
  gitResult(app, request, { session: "wrong-session" });
  assert.equal(gitAction(app, "fetch").disabled, true);
  app.advance(120001);
  assert.match(app.document.querySelector(".git-feedback").textContent, /has not responded/);
  gitAction(app, "fetch").click();
  assert.equal(gitRequests(app).length, 1);
  gitResult(app, request);
  assert.equal(gitAction(app, "fetch").disabled, false);
});

test("A diff that fails after its row is closed says so there and nowhere else", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState();
  app.apply(snapshot);
  snapshot.sidebar.tab = "review";
  app.apply(structuredClone(snapshot));
  const request = gitRequests(app).at(-1);
  assert.equal(request.action, "diff");
  const toggle = app.document.querySelector(".git-review-toggle");
  toggle.focus();
  toggle.click();
  assert.equal(app.document.querySelectorAll(".git-review-file.is-open").length, 0);
  gitResult(app, request, { ok: false, error: "Old read error" });
  assert.doesNotMatch(app.document.querySelector(".git-feedback").textContent, /Old read error/);
  // Reopening the row shows what went wrong where it was asked for.
  app.document.querySelector(".git-review-toggle").click();
  assert.match(reviewHTML(app), /Old read error/);
});

test("Git external branch changes invalidate open diffs and refresh branch selection", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState();
  app.apply(snapshot);
  snapshot.sidebar.tab = "review";
  app.apply(structuredClone(snapshot));
  const first = gitRequests(app).at(-1);
  gitResult(app, first, { diff: "@@ -1 +1 @@\n+before the switch" });
  assert.match(app.document.querySelector(".git-review-body").textContent, /before the switch/);
  // The tree the diff describes is gone, so it is read again rather than kept.
  const branched = gitState({ branch: "topic" });
  branched.sidebar.tab = "review";
  app.apply(branched);
  assert.doesNotMatch(app.document.querySelector(".git-review-body").textContent, /before the switch/);
  const again = gitRequests(app).at(-1);
  assert.equal(again.action, "diff");
  assert.equal(again.path, first.path);
  gitAction(app, "branches").click();
  gitResult(app, gitRequests(app).at(-1), { branches: [{ name: "main", current: false }, { name: "topic", current: true }] });
  app.apply(gitState({ branch: "main" }));
  assert.equal(app.document.querySelector(".git-branch-item.is-current").dataset.branch, "main");
});

test("workspace breadcrumb opens the native directory chooser", () => {
  const app = runtime();
  const snapshot = state();
  app.apply(snapshot);
  const pathButton = byID(app, "app-context").querySelector("[data-directory]");
  app.dispatch(byID(app, "appbar"), "click", { target: pathButton });
  assert.equal(byID(app, "directory-dialog").open, true);
  assert.equal(byID(app, "directory-dialog").querySelector("input").value, snapshot.sidebar.space.path);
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
    topInset: 54, bottomInset: 44, titleHeight: 48, contentPadding: 14, railCols: 22, workspacePadding: 0,
  });
});

test("session rail resizing preserves zero terminal padding and restores its expanded width", () => {
  const app = runtime();
  const snapshot = state();
  snapshot.contentPadding = 0;
  app.apply(snapshot);
  const toggle = byID(app, "rail-collapse");
  const resize = byID(app, "rail-resize");
  toggle.click();
  assert.equal(byID(app, "rail").classList.contains("compact"), true);
  assert.equal(app.sent.at(-1).contentPadding, 0);
  assert.equal(app.sent.at(-1).railCols, 7);
  assert.equal(toggle.getAttribute("aria-expanded"), "false");
  toggle.click();
  app.dispatch(resize, "keydown", { key: "ArrowRight", preventDefault() {}, stopPropagation() {} });
  assert.equal(app.sent.at(-1).railCols, 24);
  toggle.click();
  toggle.click();
  assert.equal(app.sent.at(-1).railCols, 24);
  assert.equal(byID(app, "stage").inert, false);
});

test("workspace status actions focus waiting terminals and route layout controls", () => {
  const app = runtime();
  const snapshot = state([pane(1), pane(2)]);
  snapshot.sidebar.attention = { pane: 2 };
  snapshot.sidebar.space.waiting = 1;
  app.apply(snapshot);
  const status = byID(app, "status");
  app.dispatch(status, "click", { target: status.querySelector(".attention"), preventDefault() {} });
  assert.deepEqual(app.sent.at(-1), { t: "focus", id: 2 });
  for (const command of ["layout", "even", "palette", "help"]) {
    app.dispatch(status, "click", { target: status.querySelectorAll("[data-cmd]").find(button => button.dataset.cmd === command), preventDefault() {} });
    assert.deepEqual(app.sent.at(-1), { t: "cmd", do: command });
  }
});

test("the review column opens every diff at once and wraps long lines on request", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState();
  app.apply(snapshot);
  snapshot.sidebar.tab = "review";
  app.apply(structuredClone(snapshot));
  const column = app.document.querySelector(".git-review-scroll");
  assert.equal(column.classList.contains("wrap-lines"), true);
  const wrap = app.document.querySelector(".git-review-wrap");
  wrap.click();
  assert.equal(column.classList.contains("wrap-lines"), false);
  assert.equal(wrap.getAttribute("aria-pressed"), "false");
  // One key opens every file in the column, and the next closes them again.
  const fold = app.document.querySelector(".git-review-fold");
  fold.click();
  assert.equal(app.document.querySelectorAll(".git-review-file.is-open").length, 0);
  fold.click();
  assert.equal(app.document.querySelectorAll(".git-review-file.is-open").length, 2);
  assert.deepEqual(gitRequests(app).filter(request => request.action === "diff").map(request => request.path),
    ["src/partial.js", "src/working.js"]);
  assert.equal(app.document.querySelector(".git-review-scroll").classList.contains("wrap-lines"), false);
  assert.equal(byID(app, "stage").inert, false);
});

test("the review scope menu answers the keyboard, closes on an outside press and respects reduced motion", () => {
  const app = runtime({ realGit: true });
  const snapshot = gitState();
  app.apply(snapshot);
  snapshot.sidebar.tab = "review";
  app.apply(structuredClone(snapshot));
  const scope = app.document.querySelector(".git-scope");
  const menu = app.document.querySelector(".git-scope-menu");
  scope.click();
  assert.equal(menu.hidden, false);
  assert.equal(scope.getAttribute("aria-expanded"), "true");
  assert.ok(app.animations.some(animation => animation.target === menu));
  app.dispatch(app.document.querySelector(".git-review"), "keydown", { key: "Escape", target: menu, preventDefault() {}, stopPropagation() {} });
  assert.equal(app.document.activeElement, scope);
  assert.equal(menu.hidden, true);
  scope.click();
  app.dispatchWindow("pointerdown", { target: byID(app, "stage") });
  assert.equal(menu.hidden, true);
  app.setReducedMotion(true);
  const count = app.animations.length;
  scope.click();
  assert.equal(app.animations.length, count);
  app.document.querySelectorAll("[data-scope]").find(item => item.dataset.scope === "unstaged").click();
  assert.equal(app.document.querySelector(".git-scope span").textContent, "Unstaged");
  assert.equal(menu.hidden, true);
  assert.equal(byID(app, "stage").inert, false);
});

test("divider nodes retain pointer capture through a live layout update", () => {
  const app = runtime();
  const snapshot = state([pane(1), pane(2)]);
  snapshot.dividers = [{ id: 5, dir: "right", x: 60, y: 0, w: 1, h: 40 }, { id: 5, dir: "down", x: 20, y: 20, w: 40, h: 1 }];
  app.apply(snapshot);
  const divider = byID(app, "dividers").querySelector(".divider");
  divider.setPointerCapture(1);
  divider.classList.add("dragging");
  snapshot.dividers[0].x = 70;
  app.apply(structuredClone(snapshot));
  assert.equal(byID(app, "dividers").querySelector(".divider"), divider);
  assert.equal(byID(app, "dividers").querySelectorAll(".divider").length, 2);
  assert.equal(divider.hasPointerCapture(1), true);
  assert.equal(divider.classList.contains("dragging"), true);
  assert.equal(css(divider, "left"), "560px");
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
  const tab = byID(app, "side-tabs").children.find(node => node.dataset.tab === "browser");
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

test("unvisited sessions parse output without allocating terminal renderers", () => {
  const app = runtime({ deferWrites: true });
  const snapshot = state();
  snapshot.alive = Array.from({ length: 64 }, (_, i) => i + 1);
  snapshot.terminals = snapshot.alive.map((id) => ({ id, generation: 1, cols: 58, rows: 17 }));
  app.apply(snapshot);
  assert.equal(app.terminals.filter((term) => term.opened).length, 1);
  const hidden = app.panes.get(2);
  assert.equal(hidden.card.hidden, true);
  assert.equal(hidden.term.opened, undefined);
  assert.equal(hidden.term.canvasRenderer, undefined);
  app.write(2, bytes("background history"), 1);
  snapshot.terminals[1].cols = 40;
  snapshot.terminals[1].rows = 12;
  app.apply(snapshot);
  app.write(2, bytes("after resize"), 1);
  hidden.term.flush();
  assert.deepEqual(hidden.term.writes.map(({ bytes, cols, rows }) => [bytes.toString(), cols, rows]), [
    ["background history", 58, 17], ["after resize", 40, 12],
  ]);
  const visible = { ...pane(2), iw: 40, ih: 12, focused: true, scroll: 3 };
  snapshot.panes = [visible];
  app.apply(snapshot);
  assert.equal(app.panes.get(2), hidden);
  assert.equal(hidden.term.opened, true);
  assert.equal(hidden.term.canvasRenderer, true);
  assert.equal(app.terminals.filter((term) => term.opened).length, 2);
  assert.deepEqual(hidden.term.scrolls, [97]);
  app.apply(snapshot);
  assert.equal(hidden.term.addons.length, 1, "repeat states do not reopen the renderer");
  const unseen = app.panes.get(3).term;
  snapshot.alive = snapshot.alive.filter((id) => id !== 3);
  snapshot.terminals = snapshot.terminals.filter(({ id }) => id !== 3);
  app.apply(snapshot);
  assert.equal(unseen.disposed, true);
  assert.equal(unseen.opened, undefined, "closing an unseen terminal never opens it");
});

test("terminal credit waits for parsing, including hidden output before its first state", () => {
  const app = runtime({ deferWrites: true });
  const packet = (text, end, generation = 1) => ({ id: 2, generation, viewer: app.outputViewer, end, b64: bytes(text) });
  const first = packet("prefix", 6);
  app.emit("feather:data", first);
  assert.equal(app.sent.filter(m => m.t === "outputAck").length, 0);
  const snapshot = state();
  snapshot.alive = [1, 2];
  snapshot.terminals.push({ id: 2, generation: 1, cols: 58, rows: 17 });
  app.apply(snapshot);
  const hidden = app.panes.get(2);
  assert.equal(hidden.term.opened, undefined);
  app.emit("feather:data", first); // Repeated in-flight delivery must not parse twice.
  assert.equal(hidden.pendingWrites, 1);
  assert.equal(app.sent.filter(m => m.t === "outputAck").length, 0);
  hidden.term.flush();
  assert.equal(hidden.term.writes.length, 1);
  assert.deepEqual(app.sent.at(-1), { t: "outputAck", viewer: app.outputViewer, id: 2, generation: 1, end: 6 });
  app.emit("feather:data", first); // Parsed duplicates resend cumulative ACK.
  assert.equal(hidden.term.writes.length, 1);
  const before = app.sent.length;
  app.emit("feather:data", { ...packet("other view", 16), viewer: "replaced-viewer" });
  assert.equal(app.sent.length, before);
  app.emit("feather:data", packet("tail", 10));
  snapshot.terminals[1].generation = 2;
  app.apply(snapshot);
  hidden.term.flush();
  assert.equal(app.sent.length, before, "disposed generation cannot ACK replacement credit");
  app.emit("feather:data", packet("new", 3, 2));
  app.panes.get(2).term.flush();
  assert.equal(app.sent.at(-1).generation, 2);
  assert.equal(app.sent.at(-1).end, 3);
});

test("terminal parser failure pauses only its own producer and offers restart", () => {
  const app = runtime();
  app.apply(state([pane(1), pane(2)]));
  const broken = app.panes.get(1);
  broken.term.write = () => { throw Error("partial write failed"); };
  app.emit("feather:data", { id: 1, generation: 1, viewer: app.outputViewer, end: 4, b64: bytes("data") });
  assert.equal(broken.pendingWrites, 0);
  assert.equal(broken.outputFailed, true);
  assert.match(broken.card.querySelector(".terminal-output-error").textContent, /Restart/);
  assert.equal(app.sent.some(m => m.t === "outputAck" && m.id === 1), false);
  assert.equal(app.sent.at(-1).t, "outputError");
  app.dispatch(broken.card.querySelector(".terminal-output-error button"), "click");
  assert.deepEqual(app.sent.at(-1), { t: "tile", id: 1, do: "restart" });
  app.emit("feather:data", { id: 2, generation: 1, viewer: app.outputViewer, end: 2, b64: bytes("ok") });
  assert.equal(app.sent.at(-1).t, "outputAck");
  assert.equal(app.sent.at(-1).id, 2);
});

test("terminal sequence gaps and stalled parser callbacks never acknowledge discarded bytes", () => {
  for (const gap of [false, true]) {
    const app = runtime({ deferWrites: true });
    app.apply(state());
    app.emit("feather:data", { id: 1, generation: 1, viewer: app.outputViewer, end: gap ? 8 : 4, b64: bytes("data") });
    if (!gap) {
      app.advance(14999);
      assert.equal(app.panes.get(1).outputFailed, undefined);
      app.advance(1);
    }
    assert.equal(app.panes.get(1).outputFailed, true);
    app.panes.get(1).term.flush();
    assert.equal(app.sent.some(m => m.t === "outputAck"), false);
    assert.equal(app.sent.at(-1).t, "outputError");
  }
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

test("browser switches cancel obsolete previews and reject their late replies", () => {
  const app = runtime();
  app.apply(browserState());
  app.advance(0);
  assert.equal(frames(app).length, 1);
  assert.equal(frames(app)[0].owner, "1:1");
  const first = frames(app)[0];
  app.apply(browserState("2:1"));
  assert.deepEqual(app.sent.find(m => m.t === "browserCancel"), {
    t: "browserCancel", session: "b1", requestId: first.requestId, owner: "1:1", request: { tab: "t1" },
  });
  app.advance(49);
  assert.equal(frames(app).length, 1);
  app.advance(1);
  assert.equal(frames(app).length, 2, "the selected owner must not wait for the previous capture");
  const current = frames(app)[1];
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "first" } }));
  assert.equal(app.browserFrames.has("t1"), false, "cancelled frames must not enter the cache");
  app.emit("feather:browser", { session: "b1", requestId: current.requestId, owner: "1:1", tab: "t2", action: "frame", value: { data: "wrong owner" } });
  app.advance(0);
  assert.equal(frames(app).length, 2);
  assert.equal(frames(app)[1].owner, "2:1");
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "2:1", error: "browser queue is full" }));
  app.advance(350);
  assert.equal(frames(app).length, 3);
});

test("successful browser input refreshes its preview within a 50 ms capture gap", () => {
  const app = runtime();
  app.apply(browserState());
  app.advance(0);
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "first" } }));
  app.dispatch(byID(app, "browser-viewport"), "keydown", { key: "x", preventDefault() {}, stopPropagation() {} });
  const input = app.sent.at(-1);
  const reply = { session: "b1", requestId: input.requestId, owner: "1:1", tab: "t1", action: "text", value: {} };
  app.emit("feather:browser", { ...reply, owner: "wrong" });
  app.advance(50);
  assert.equal(frames(app).length, 1, "an unrelated reply must not wake capture");
  app.emit("feather:browser", reply);
  app.advance(0);
  assert.equal(frames(app).length, 2, "completed input must not wait for the 350 ms polling interval");
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "updated" } }));
  app.emit("feather:browser", reply);
  app.advance(349);
  assert.equal(frames(app).length, 2, "a duplicate input reply must not cause another capture");
  app.advance(1);
  assert.equal(frames(app).length, 3, "background polling retains its normal interval");
  assert.equal(app.sent.filter(m => m.request?.action === "text").length, 1, "refreshing never replays input");
});

test("browser preview refreshes coalesce and wait for the outstanding capture", () => {
  const app = runtime();
  app.apply(browserState());
  app.advance(0);
  const initial = frames(app)[0];
  for (const key of ["a", "b", "c"]) {
    app.dispatch(byID(app, "browser-viewport"), "keydown", { key, preventDefault() {}, stopPropagation() {} });
    const input = app.sent.at(-1);
    app.emit("feather:browser", { session: "b1", requestId: input.requestId, owner: "1:1", tab: "t1", action: "text", value: {} });
  }
  app.advance(100);
  assert.equal(frames(app).length, 1);
  app.emit("feather:browser", { session: "b1", requestId: initial.requestId, owner: "1:1", tab: "t1", action: "frame", value: { data: "old" } });
  app.advance(0);
  assert.equal(frames(app).length, 2);
  assert.equal(frames(app)[1].owner, "1:1");
  app.advance(100);
  assert.equal(frames(app).length, 2, "input replies must not stack captures");
  assert.equal(app.sent.filter(m => m.request?.action === "text").length, 3);
});

test("browser input refreshes keep a 50 ms minimum gap between captures", () => {
  const app = runtime();
  app.apply(browserState());
  app.advance(0);
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "first" } }));
  app.dispatch(byID(app, "browser-viewport"), "keydown", { key: "x", preventDefault() {}, stopPropagation() {} });
  const input = app.sent.at(-1);
  app.emit("feather:browser", { session: "b1", requestId: input.requestId, owner: "1:1", tab: "t1", action: "text", value: {} });
  app.advance(49);
  assert.equal(frames(app).length, 1);
  app.advance(1);
  assert.equal(frames(app).length, 2);
});

test("browser hover previews use a lighter cadence and clicks take priority", () => {
  const app = runtime();
  app.apply(browserState());
  app.advance(0);
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "first" } }));
  const image = byID(app, "browser-image");
  app.dispatch(image, "pointermove", { clientX: 10, clientY: 20, buttons: 0 });
  const hover = app.sent.at(-1);
  app.emit("feather:browser", { session: "b1", requestId: hover.requestId, owner: "1:1", tab: "t1", action: "pointer", value: {} });
  app.advance(199);
  assert.equal(frames(app).length, 1);
  app.advance(1);
  assert.equal(frames(app).length, 2);
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "hover" } }));
  app.dispatch(image, "pointermove", { clientX: 12, clientY: 22, buttons: 0 });
  const nextHover = app.sent.at(-1);
  app.emit("feather:browser", { session: "b1", requestId: nextHover.requestId, owner: "1:1", tab: "t1", action: "pointer", value: {} });
  app.dispatch(image, "pointerdown", { clientX: 12, clientY: 22, buttons: 1, button: 0, preventDefault() {} });
  const click = app.sent.at(-1);
  app.emit("feather:browser", { session: "b1", requestId: click.requestId, owner: "1:1", tab: "t1", action: "pointer", value: {} });
  app.advance(49);
  assert.equal(frames(app).length, 2);
  app.advance(1);
  assert.equal(frames(app).length, 3, "a click must shorten an already pending hover refresh");
});

test("a browser frame already queued after an interaction covers its preview hint", () => {
  for (const lateReply of [false, true]) {
    const app = runtime();
    app.apply(browserState());
    app.advance(0);
    const resize = app.sent.find(m => m.request?.action === "resize");
    const reply = { session: "b1", requestId: resize.requestId, owner: "1:1", tab: "t1", action: "resize", value: {} };
    const frame = browserReply(app, { action: "frame", owner: "1:1", value: { data: "resized" } });
    app.emit("feather:browser", lateReply ? frame : reply);
    app.emit("feather:browser", lateReply ? reply : frame);
    app.advance(50);
    assert.equal(frames(app).length, 1, "the queued frame already covers the completed resize");
  }
});

test("lost browser replies retain only the latest 64 preview hints without replaying input", () => {
  const app = runtime();
  app.apply(browserState());
  app.advance(0);
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "first" } }));
  const inputs = [];
  for (let i = 0; i < 80; i++) {
    app.dispatch(byID(app, "browser-viewport"), "keydown", { key: "x", preventDefault() {}, stopPropagation() {} });
    inputs.push(app.sent.at(-1));
  }
  const reply = input => ({ session: "b1", requestId: input.requestId, owner: "1:1", tab: "t1", action: "text", value: {} });
  for (const input of inputs.slice(0, 16)) app.emit("feather:browser", reply(input));
  app.advance(50);
  assert.equal(frames(app).length, 1, "discarded hints must not wake a preview");
  app.emit("feather:browser", reply(inputs[16]));
  app.advance(0);
  assert.equal(frames(app).length, 2, "the retained hint must still wake its preview");
  assert.equal(app.sent.filter(m => m.request?.action === "text").length, 80);
});

test("browser input replies cannot wake hidden views, other tabs or replacement sessions", () => {
  const app = runtime(), snapshot = browserState();
  app.apply(snapshot);
  app.advance(0);
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "first" } }));
  const type = () => {
    app.dispatch(byID(app, "browser-viewport"), "keydown", { key: "x", preventDefault() {}, stopPropagation() {} });
    const input = app.sent.at(-1);
    return { session: "b1", requestId: input.requestId, owner: "1:1", tab: "t1", action: "text", value: {} };
  };
  const hiddenReply = type();
  snapshot.sidebar.tab = "tiles";
  app.apply(snapshot);
  app.emit("feather:browser", hiddenReply);
  app.advance(1000);
  assert.equal(frames(app).length, 1);
  snapshot.sidebar.tab = "browser";
  app.apply(snapshot);
  app.advance(0);
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "again" } }));
  const staleTab = type();
  const other = browserState("2:1");
  app.apply(other);
  app.advance(50);
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "2:1", value: { data: "other" } }));
  const captures = frames(app).length;
  app.emit("feather:browser", staleTab);
  app.advance(50);
  assert.equal(frames(app).length, captures, "an old tab's input must not refresh the selected tab");
  const replacement = browserState();
  replacement.sidebar.browserSession = "b2";
  app.apply(replacement);
  app.advance(0);
  app.emit("feather:browser", { ...browserReply(app, { action: "frame", owner: "1:1", value: { data: "replacement" } }), session: "b2" });
  const replacedCaptures = frames(app).length;
  app.emit("feather:browser", staleTab);
  app.advance(50);
  assert.equal(frames(app).length, replacedCaptures);
});

test("closing a browser tab discards its queued preview timer and interaction hints", () => {
  const app = runtime();
  app.apply(browserState());
  app.advance(0);
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "first" } }));
  app.dispatch(byID(app, "browser-viewport"), "keydown", { key: "x", preventDefault() {}, stopPropagation() {} });
  const input = app.sent.at(-1);
  const host = byID(app, "browser-host");
  const close = host.querySelector("[data-close-tab]");
  app.dispatch(host, "click", { target: close });
  assert.equal(app.sent.at(-1).request.action, "close");
  app.emit("feather:browser", { session: "b1", requestId: input.requestId, owner: "1:1", tab: "t1", action: "text", value: {} });
  app.advance(100);
  assert.equal(frames(app).length, 1, "a late input reply must not capture a closing tab");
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
  const frame = browserReply(app, { action: "frame", owner: "1:1", value: { data: "same" } });
  app.emit("feather:browser", frame);
  app.emit("feather:browser", frame);
  assert.equal(app.counts.src, 1);
  snapshot.sidebar.browserTabs = snapshot.sidebar.browserTabs.filter((tab) => tab.owner !== "1:1");
  app.apply(snapshot);
  assert.equal(app.browserFrames.has("t1"), false);
  app.emit("feather:browser", frame);
  assert.equal(app.browserFrames.has("t1"), false);
});

test("browser polling pauses when hidden and resumes when visible", () => {
  const app = runtime();
  app.apply(browserState());
  app.advance(0);
  app.document.hidden = true;
  app.dispatch(app.document, "visibilitychange");
  assert.equal(app.sent.at(-1).t, "browserCancel");
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "frame" } }));
  app.advance(1000);
  assert.equal(frames(app).length, 1);
  app.document.hidden = false;
  app.dispatch(app.document, "visibilitychange");
  app.advance(0);
  assert.equal(frames(app).length, 2);
  const hidden = browserState();
  hidden.sidebar.tab = "tiles";
  app.apply(hidden);
  assert.equal(app.sent.at(-1).t, "browserCancel");
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "frame" } }));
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
  assert.deepEqual(browserAction(app), {
    t: "browserAction", owner: "2:1", request: { tab: "t2", action: "pointer", kind: "mousePressed", button: "left", buttons: 1, x: 320, y: 240 },
  });
  app.dispatch(viewport, "keydown", { key: "x", preventDefault() {}, stopPropagation() {} });
  assert.deepEqual(browserAction(app), { t: "browserAction", owner: "2:1", request: { tab: "t2", action: "text", text: "x" } });
  app.dispatch(viewport, "paste", { clipboardData: { getData: () => "pasted" }, preventDefault() {} });
  assert.deepEqual(browserAction(app), { t: "browserAction", owner: "2:1", request: { tab: "t2", action: "text", text: "pasted" } });
  const address = byID(app, "browser-host").querySelector(".web-input");
  address.focus();
  address.value = "typing a new address";
  app.apply(snapshot);
  assert.equal(address.value, "typing a new address");
  address.value = "example.org/path";
  const form = byID(app, "browser-address");
  assert.ok(form.querySelectorAll("button").some((node) => node.getAttribute("type") === "submit"));
  app.dispatch(form, "submit", { preventDefault() {} });
  // The browser manager normalizes addresses and searches on the Go side.
  assert.deepEqual(browserAction(app), { t: "browserAction", owner: "2:1", request: { tab: "t2", action: "open", url: "example.org/path" } });
  address.value = "example.org/enter";
  app.dispatch(address, "keydown", { key: "Enter", preventDefault() {}, stopPropagation() {} });
  assert.equal(app.sent.at(-1).request.url, "example.org/enter");
});

test("browser edge drag sends width only while captured", () => {
  const app = runtime();
  app.apply(browserState());
  const edge = byID(app, "side-resize");
  let captured = 0;
  edge.setPointerCapture = (id) => { captured = id; };
  edge.hasPointerCapture = (id) => captured === id;
  const before = app.sent.length;
  app.dispatch(edge, "pointermove", { pointerId: 1, clientX: 700 });
  assert.equal(app.sent.length, before);
  app.dispatch(edge, "pointerdown", { pointerId: 1, preventDefault() {} });
  app.dispatch(edge, "pointermove", { pointerId: 1, clientX: 700 });
  assert.equal(app.sent.at(-1).t, "sideWidth");
  assert.ok(app.sent.at(-1).x > 0);
  captured = 0;
  app.dispatch(edge, "pointerup", {});
  assert.equal(edge.classList.contains("dragging"), false);
  const stopped = app.sent.length;
  app.dispatch(edge, "pointermove", { pointerId: 1, clientX: 800 });
  assert.equal(app.sent.length, stopped);
});

test("browser follows agent selection while preserving manual viewing", () => {
  const app = runtime();
  const snapshot = browserState();
  snapshot.sidebar.browserTabs.push({ ...snapshot.sidebar.browserTabs[0], id: "t3", index: 2, active: false });
  app.apply(snapshot);
  const chip = () => byID(app, "agent-tabs").querySelectorAll("[data-tab-id]").find((node) => node.dataset.tabId === "t3");
  chip().click();
  app.apply(structuredClone(snapshot));
  app.dispatch(byID(app, "browser-viewport"), "keydown", { key: "x", preventDefault() {}, stopPropagation() {} });
  assert.equal(app.sent.at(-1).request.tab, "t3");
  snapshot.sidebar.browserTabs[0].active = false;
  snapshot.sidebar.browserTabs[2].active = true;
  app.apply(snapshot);
  snapshot.sidebar.browserTabs[0].active = true;
  snapshot.sidebar.browserTabs[2].active = false;
  app.apply(snapshot);
  app.dispatch(byID(app, "browser-viewport"), "keydown", { key: "y", preventDefault() {}, stopPropagation() {} });
  assert.equal(app.sent.at(-1).request.tab, "t1");
  app.apply({ ...snapshot, sidebar: { ...snapshot.sidebar, browserOwner: "2:1" } });
  app.dispatch(byID(app, "browser-viewport"), "keydown", { key: "z", preventDefault() {}, stopPropagation() {} });
  assert.equal(app.sent.at(-1).request.tab, "t2");
});

test("browser rejects delayed session frames and recovers dropped replies", () => {
  const app = runtime();
  app.apply(browserState());
  app.advance(0);
  const old = browserReply(app, { action: "frame", owner: "1:1", value: { data: "old" } });
  const next = browserState();
  next.sidebar.browserSession = "b2";
  app.apply(next);
  app.advance(350);
  app.emit("feather:browser", old);
  assert.equal(app.browserFrames.size, 0);
  const pending = frames(app).at(-1);
  app.emit("feather:browser", { ...old, session: "b2" });
  app.advance(1000);
  assert.equal(frames(app).at(-1), pending);
  app.advance(6000);
  assert.ok(frames(app).length > 2);
  const reply = browserReply(app, { action: "frame", owner: "1:1", value: { data: "new" } });
  app.emit("feather:browser", reply);
  assert.equal(app.browserFrames.get("t1"), "data:image/png;base64,new");
});

test("browser element notes isolate selection, editor keys and page anchors", () => {
  const app = runtime();
  const snapshot = browserState();
  app.apply(snapshot);
  app.advance(0);
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "page" } }));
  const image = byID(app, "browser-image");
  image.naturalWidth = 640;
  image.naturalHeight = 480;
  const editor = byID(app, "browser-note-editor");
  byID(app, "browser-add-note").click();
  const before = app.sent.length;
  for (const kind of ["pointerdown", "pointermove", "pointerup"]) app.dispatch(image, kind, { clientX: 120, clientY: 80, button: 0, buttons: 1, preventDefault() {} });
  assert.equal(app.sent.length, before);
  assert.equal(editor.hidden, true);
  app.advance(0);
  assert.equal(app.sent.at(-1).request.action, "pick");
  const target = { kind: "element", selector: "#button", tag: "button", elementText: "Continue", x: 100, y: 60, boxWidth: 140, boxHeight: 40, url: "https://example.com", width: 640, height: 480, scrollX: 0, scrollY: 0 };
  app.emit("feather:browser", browserReply(app, { action: "pick", owner: "1:1", value: target }));
  assert.equal(editor.hidden, false);
  const text = editor.querySelector("textarea");
  assert.equal(app.document.activeElement, text);
  app.dispatch(app.document, "keydown", { key: "x", preventDefault() {}, stopPropagation() {} });
  assert.equal(app.sent.length, before + 1);
  text.value = "Fix spacing";
  app.dispatch(editor, "submit", { preventDefault() {} });
  const { tag, elementText, ...context } = target;
  assert.deepEqual(app.sent.at(-1).request, { action: "note", text: "Fix spacing", ...context, tab: "t1" });
  app.emit("feather:browser", browserReply(app, { action: "note", owner: "1:1", value: {} }));
  assert.equal(editor.hidden, true);
  snapshot.sidebar.browserTabs[0].notes = [{ id: "n1", text: "Fix spacing", x: 120, y: 80, width: 640, height: 480, url: "https://example.com" }];
  app.apply(snapshot);
  assert.equal(byID(app, "browser-pins").children.length, 1);
  byID(app, "browser-pins").firstElementChild.click();
  assert.equal(text.value, "Fix spacing");
  text.value = "Less padding";
  app.dispatch(editor, "submit", { preventDefault() {} });
  assert.equal(app.sent.at(-1).request.action, "note-update");
  assert.equal(app.sent.at(-1).request.note, "n1");
  app.emit("feather:browser", browserReply(app, { action: "note-update", owner: "1:1", value: {} }));
  byID(app, "browser-pins").firstElementChild.click();
  byID(app, "browser-note-delete").click();
  assert.equal(app.sent.at(-1).request.action, "note-delete");
  app.emit("feather:browser", browserReply(app, { action: "note-delete", owner: "1:1", value: {} }));
  snapshot.sidebar.browserTabs[0].url = "https://other.example";
  app.apply(snapshot);
  assert.equal(byID(app, "browser-pins").children.length, 0);
  byID(app, "browser-notes-toggle").click();
  assert.equal(byID(app, "browser-notes-panel").hidden, false);
  assert.equal(byID(app, "browser-notes-list").children.length, 1);
  snapshot.sidebar.browserOwner = "2:1";
  app.apply(snapshot);
  assert.equal(byID(app, "browser-pins").children.length, 0);
  assert.equal(byID(app, "browser-note-count").textContent, "0");
});

test("browser rectangle annotations normalize scaled reverse drags", () => {
  const app = runtime();
  const snapshot = browserState();
  app.apply(snapshot);
  app.advance(0);
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "page" } }));
  const image = byID(app, "browser-image");
  image.naturalWidth = 640;
  image.naturalHeight = 480;
  image.rect = { left: 20, top: 30, width: 320, height: 240 };
  byID(app, "browser-draw-note").click();
  const before = app.sent.length;
  const event = (clientX, clientY) => ({ clientX, clientY, button: 0, buttons: 1, pointerId: 3, preventDefault() {} });
  app.dispatch(image, "pointerdown", event(180, 150));
  app.dispatch(image, "pointermove", event(60, 70));
  assert.equal(byID(app, "browser-selection").hidden, false);
  assert.equal(image.hasPointerCapture(3), true);
  app.dispatch(image, "pointerup", event(60, 70));
  assert.equal(image.hasPointerCapture(3), false);
  assert.equal(app.sent.length, before);
  const editor = byID(app, "browser-note-editor");
  assert.equal(editor.hidden, false);
  editor.querySelector("textarea").value = "Bring these together";
  let stopped = false;
  app.dispatch(editor, "keydown", { key: "Enter", ctrlKey: true, preventDefault() {}, stopPropagation() { stopped = true; } });
  assert.equal(stopped, true);
  assert.deepEqual(app.sent.at(-1).request, { action: "note", text: "Bring these together", kind: "region", x: 80, y: 80, boxWidth: 240, boxHeight: 160, url: "https://example.com", width: 640, height: 480, scrollX: 0, scrollY: 0, tab: "t1" });
  app.emit("feather:browser", browserReply(app, { action: "note", owner: "1:1", error: "Page changed" }));
  assert.equal(editor.hidden, false);
  assert.equal(editor.querySelector("textarea").value, "Bring these together");
  assert.equal(byID(app, "browser-note-save").disabled, false);
  assert.equal(byID(app, "browser-note-error").textContent, "Page changed");
  byID(app, "browser-note-cancel").click();
  assert.equal(editor.hidden, true);
  assert.equal(byID(app, "browser-selection").hidden, true);
  byID(app, "browser-draw-note").click();
  app.dispatch(image, "pointerdown", event(80, 80));
  app.dispatch(image, "pointermove", event(140, 100));
  app.dispatch(image, "pointercancel", {});
  app.dispatch(image, "pointerup", event(140, 100));
  assert.equal(editor.hidden, true);
});

test("browser hover selection coalesces and discards stale targets", () => {
  const app = runtime();
  const snapshot = browserState();
  app.apply(snapshot);
  app.advance(0);
  app.emit("feather:browser", browserReply(app, { action: "frame", owner: "1:1", value: { data: "page" } }));
  const image = byID(app, "browser-image");
  image.naturalWidth = 640;
  image.naturalHeight = 480;
  const move = (x) => app.dispatch(image, "pointermove", { clientX: x, clientY: 60, buttons: 0 });
  byID(app, "browser-add-note").click();
  move(80);
  app.advance(75);
  const old = browserReply(app, { action: "pick", owner: "1:1", value: {kind: "element", selector: "#old", tag: "button", x: 70, y: 40, boxWidth: 80, boxHeight: 40, url: "https://example.com", width: 640, height: 480, scrollX: 0, scrollY: 0} });
  move(120);
  move(160);
  app.emit("feather:browser", old);
  assert.equal(app.sent.at(-1).request.x, 160);
  assert.equal(byID(app, "browser-selection").hidden, true);
  const current = browserReply(app, { action: "pick", owner: "1:1", value: {...old.value, selector: "#current", elementText: "Continue"} });
  app.emit("feather:browser", current);
  assert.equal(byID(app, "browser-selection").hidden, false);
  assert.equal(byID(app, "browser-selection-label").textContent, "button · Continue");
  app.emit("feather:browser", old);
  assert.equal(byID(app, "browser-selection-label").textContent, "button · Continue");
  move(200);
  app.advance(75);
  const pending = browserReply(app, { action: "pick", owner: "1:1", value: old.value });
  app.dispatch(image, "pointerleave", {});
  app.emit("feather:browser", pending);
  assert.equal(byID(app, "browser-selection").hidden, true);
  move(200);
  app.advance(75);
  const previous = browserReply(app, { action: "pick", owner: "1:1", value: old.value });
  snapshot.sidebar.browserOwner = "2:1";
  app.apply(snapshot);
  app.emit("feather:browser", previous);
  assert.equal(byID(app, "browser-selection").hidden, true);
  assert.equal(byID(app, "browser-add-note").getAttribute("aria-pressed"), "false");
});

test("browser annotation rectangles follow published element anchors", () => {
  const app = runtime();
  const snapshot = browserState();
  snapshot.sidebar.browserTabs[0].notes = [{ id: "n1", kind: "element", selector: "#go", tag: "button", text: "Make it clearer", url: "https://example.com", width: 640, height: 480, x: 80, y: 120, boxWidth: 100, boxHeight: 40 }];
  app.apply(snapshot);
  const pins = byID(app, "browser-pins");
  assert.equal(css(pins, "aspect-ratio"), "640 / 480");
  assert.equal(pins.querySelectorAll(".web-saved-region").length, 1);
  assert.match(pins.innerHTML, /left:12.5%/);
  snapshot.sidebar.browserTabs[0].notes[0].x = 160;
  app.apply(snapshot);
  assert.match(pins.innerHTML, /left:25%/);
  snapshot.sidebar.browserTabs[0].notes[0].missing = true;
  app.apply(snapshot);
  assert.equal(pins.children.length, 0);
  assert.equal(byID(app, "browser-note-count").textContent, "1");
  assert.match(byID(app, "browser-notes-list").textContent, /Element no longer visible/);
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
  let releaseClipboard;
  const pasteApp = runtime({ clipboardReader: () => new Promise((resolve) => { releaseClipboard = resolve; }) });
  pasteApp.apply(overviewState());
  pasteApp.sent.length = 0;
  const pendingPaste = pasteApp.pasteClipboard();
  pasteApp.openOverview();
  pasteApp.closeOverview();
  releaseClipboard("delayed paste");
  await pendingPaste;
  assert.deepEqual(pasteApp.sent, []);
  console.log("PASS overview cancels clipboard reads across entry and return");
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
    assert.equal(app.terminals[0].options.customGlyphs, true);
    assert.equal(app.terminals[0].canvasRenderer, false, "renderer is disposed before its terminal");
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
    assert.equal(app.panes.get(1).term.options.customGlyphs, true);
    assert.equal(app.panes.get(1).term.options.theme.background, "#11111100");
    assert.ok(app.terminals.every((terminal) => terminal.disposed || terminal.canvasRenderer));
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
  const overviewApp = runtime({ TerminalEngine: Terminal });
  const overviewSnapshot = overviewState();
  overviewApp.apply(overviewSnapshot);
  const retained = [...overviewApp.panes.values()].map((p) => p.term);
  for (let index = 0; index < retained.length; index++) {
    overviewApp.write(index + 1, bytes(Array.from({ length: 90 }, (_, line) => `session ${index + 1} line ${line + 1}\r\n`).join("")), 1);
    await retained[index].settle();
  }
  overviewApp.apply(overviewSnapshot);
  const retainedBefore = retained.map((term) => ({
    cols: term.cols, rows: term.rows, viewport: term.buffer.active.viewportY,
    history: term.buffer.active.getLine(0).translateToString(true),
  }));
  overviewApp.openOverview();
  overviewApp.zoomOverview(2);
  overviewApp.write(3, bytes("hidden live output\r\n"), 1);
  await retained[2].settle();
  overviewApp.apply(overviewSnapshot);
  overviewApp.closeOverview();
  assert.deepEqual(retained.map((term) => ({ cols: term.cols, rows: term.rows, viewport: term.buffer.active.viewportY, history: term.buffer.active.getLine(0).translateToString(true) })), retainedBefore.map((before, index) => ({ ...before, viewport: before.viewport + (index === 2 ? 1 : 0) })));
  assert.ok(retained.every((term, index) => term === overviewApp.panes.get(index + 1).term && !term.disposed));
  assert.match(retained[2].buffer.active.getLine(retained[2].buffer.active.length - 2).translateToString(true), /hidden live output/);
  for (const terminal of retained) terminal.dispose();
  console.log("PASS bundled xterm overview preserves history, scroll and live hidden output");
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

if (process.argv.includes("--git-benchmark")) {
  const runs = [];
  for (let trial = 0; trial < 3; trial++) {
    const app = runtime({ realGit: true });
    const count = 24, lines = 300;
    const snapshot = gitState({ total: count, staged: 0, changed: count,
      files: Array.from({ length: count }, (_, i) => ({ path: `src/file-${i}.js`, code: "M", unstaged: true })) });
    snapshot.sidebar.tab = "review";
    app.apply(snapshot);
    app.document.querySelector(".git-review-fold").click();
    app.document.querySelector(".git-review-fold").click();
    const diff = `@@ -1,${lines / 2} +1,${lines / 2} @@\n` + Array.from({ length: lines }, (_, i) => `${i % 2 ? "+" : "-"}const line${i} = "example & <value>";`).join("\n");
    app.resetCounts();
    app.gitWork.diffs = app.gitWork.lines = 0;
    let started = performance.now();
    for (let i = 0; i < count; i++) {
      const request = gitRequests(app).filter(request => request.action === "diff")[i];
      assert.ok(request, "completed loads advance the bounded diff queue");
      gitResult(app, request, { diff });
    }
    const load = { ms: performance.now() - started, ...app.gitWork, html: app.counts.html };
    const frames = Array.from({ length: 50 }, () => structuredClone(snapshot));
    app.resetCounts();
    app.gitWork.diffs = app.gitWork.lines = 0;
    started = performance.now();
    for (const frame of frames) app.apply(frame);
    const repeat = { usPerState: (performance.now() - started) * 1000 / frames.length, ...app.gitWork, html: app.counts.html };
    runs.push({ load, repeat });
  }
  const median = {
    load: runs.map(run => run.load).sort((a, b) => a.ms - b.ms)[1],
    repeat: runs.map(run => run.repeat).sort((a, b) => a.usPerState - b.usPerState)[1],
  };
  console.log(JSON.stringify({ workload: "review-24-files-300-lines", states: 50, median, runs }));
  process.exit(0);
}

module.exports = { runtime, pane, state };
if (require.main === module) typographyChecks().then(realTerminalChecks).catch((error) => { console.error(error); process.exitCode = 1; });
