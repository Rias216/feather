import { createBackgroundEffects } from "/background-effects.js";
import { loadPreference, savePreference } from "/preference-store.js";

const pictures = [
  { id: "tokyo", name: "Tokyo after dark", image: "/backgrounds/tokyo.webp", credit: "mos design · Unsplash", source: "https://unsplash.com/photos/a-city-street-filled-with-lots-of-neon-signs-QX9kO8vO35Q" },
  { id: "fuji", name: "Red Fuji", image: "/backgrounds/fuji.webp", credit: "Katsushika Hokusai · The Met · Public domain", source: "https://www.metmuseum.org/art/collection/search/57007" },
  { id: "carina", name: "Carina nebula", image: "/backgrounds/carina.webp", credit: "ESO · CC BY 4.0 · Cropped, darkened & textured", source: "https://www.eso.org/public/images/eso1208dc/" },
];
const storageKey = "feather.terminalBackground.v2";
const defaults = { picture: "tokyo", baseColor: "", strength: 34, halftone: true, texture: "dither", amount: 75, size: 1, fade: 82, vignette: 38, saturation: 85, contrast: 112, position: "center", fit: "cover", bleed: false, spread: 72 };
const ranges = { strength: [0, 80], amount: [0, 100], size: [1, 6], fade: [0, 100], vignette: [0, 100], saturation: [0, 150], contrast: [50, 180], spread: [16, 160] };
const escape = value => String(value).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);

function profile(value = {}) {
  if (!value || typeof value !== "object") value = {};
  const clean = { ...defaults };
  if (/^#[\da-f]{6}$/i.test(value.baseColor)) clean.baseColor = value.baseColor.toLowerCase();
  if (["none", ...pictures.map(p => p.id)].includes(value.picture) || /^user:[\w-]+$/.test(value.picture)) clean.picture = value.picture;
  for (const [name, [min, max]] of Object.entries(ranges)) if (Number.isFinite(value[name])) clean[name] = Math.max(min, Math.min(max, value[name]));
  clean.halftone = value.halftone !== false;
  clean.bleed = value.bleed === true;
  clean.texture = value.texture === "dots" ? "dots" : "dither";
  if (["top", "center", "bottom"].includes(value.position)) clean.position = value.position;
  if (value.fit === "contain") clean.fit = "contain";
  return clean;
}

async function imageIdentity(blob) {
  const bytes = await blob.arrayBuffer();
  if (window.crypto?.subtle) {
    try { return [...new Uint8Array(await window.crypto.subtle.digest("SHA-256", bytes))].map(byte => byte.toString(16).padStart(2, "0")).join(""); }
    catch { /* Older embedded origins can restrict Web Crypto. */ }
  }
  // Deduplication also works in webviews without a secure-context digest API.
  let first = 2166136261, second = 2246822507;
  for (const byte of new Uint8Array(bytes)) { first = Math.imul(first ^ byte, 16777619); second = Math.imul(second ^ byte, 3266489909); }
  return bytes.byteLength.toString(16) + "-" + (first >>> 0).toString(16) + "-" + (second >>> 0).toString(16);
}

// Multiple custom pictures live as compressed blobs in IndexedDB, separately
// from the small preferences. A large picture cannot exhaust preference space.
function imageLibrary() {
  let opening;
  const database = () => opening ||= new Promise((resolve, reject) => {
    if (typeof indexedDB === "undefined") return reject(Error("Image storage unavailable"));
    const request = indexedDB.open("feather.backgrounds", 1);
    request.onupgradeneeded = () => request.result.createObjectStore("images", { keyPath: "id" });
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
    request.onblocked = () => reject(Error("Image storage is busy"));
  });
  async function request(mode, run) {
    const db = await database();
    return new Promise((resolve, reject) => {
      const tx = db.transaction("images", mode), result = run(tx.objectStore("images"));
      tx.oncomplete = () => resolve(result.result);
      tx.onerror = () => reject(tx.error); tx.onabort = () => reject(tx.error || Error("Image storage stopped"));
    });
  }
  return { all: () => request("readonly", store => store.getAll()), put: image => request("readwrite", store => store.put(image)) };
}

export function createBackgroundPicker({ onChange, showSettings, hideSettings }) {
  const panel = document.getElementById("background-panel");
  panel.hidden = true;
  const menuBackdrop = document.createElement("div");
  menuBackdrop.className = "terminal-menu-backdrop";
  menuBackdrop.hidden = true;
  menuBackdrop.setAttribute("aria-hidden", "true");
  menuBackdrop.innerHTML = '<div class="terminal-art"></div>';
  document.body.prepend(menuBackdrop);
  const custom = new Map(), owners = new Map(), sessions = new Map(), geometry = new Map(), regions = new Map(), library = imageLibrary();
  const effects = createBackgroundEffects(() => notify());
  let preferences = { version: 2, workspace: { ...defaults }, sessions: {}, terminals: {} };
  let snapshot = null, themeBackground = "#1b1c1e", scope = "workspace", returnFocus = null, importVersion = 0, panelSignature = "", menuSignature = "", legacyImage = "", canRecover = true;
  function restore(saved) {
    if (saved?.version !== 2) return false;
    preferences = { version: 2, workspace: profile(saved.workspace), sessions: {}, terminals: {} };
    for (const kind of ["sessions", "terminals"]) for (const [id, value] of Object.entries(saved[kind] || {})) if (id !== "__proto__") preferences[kind][id] = profile(value);
    return true;
  }
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey) || "null");
    if (restore(saved)) canRecover = false;
    else {
      const old = JSON.parse(localStorage.getItem("feather.terminalBackground") || "null");
      if (old) preferences.workspace = profile({ ...old, picture: old.picture === "custom" ? "user:legacy" : old.picture, texture: "dots", amount: 92, size: 3 });
    }
    legacyImage = localStorage.getItem("feather.terminalBackground.custom") || "";
  } catch { /* Defaults remain usable without preference storage. */ }

  const slider = (name, label, suffix = "%") => `<label class="background-strength-label" for="background-${name}"><span>${label}</span><output id="background-${name}-value" for="background-${name}" data-suffix="${suffix}"></output></label><input id="background-${name}" type="range" min="${ranges[name][0]}" max="${ranges[name][1]}" step="1">`;
  panel.innerHTML = `
    <header class="background-header"><div><h2 id="background-heading">Terminal background</h2><p>Set a base color, add an image, and tune the effect.</p></div><button id="background-close" type="button" aria-label="Close background settings">×</button></header>
    <label class="background-scope-label" for="background-scope">Apply to</label><select id="background-scope"><option value="workspace">Workspace default</option><option value="session">This session</option><option value="terminal">This terminal</option></select>
    <div class="background-target-row"><span id="background-target"></span><button id="background-inherit" type="button" hidden>Use inherited</button></div>
    <div class="background-base"><label for="background-base-color"><b>Base color</b><span>Solid background and the color beneath images</span></label><div class="background-base-controls"><input id="background-base-color" type="color" aria-label="Terminal base color"><input id="background-base-hex" type="text" aria-label="Terminal base hex color" maxlength="7" spellcheck="false" autocomplete="off"><button id="background-base-reset" type="button">Use theme</button></div></div>
    <div id="background-grid" class="background-grid" role="group" aria-label="Background picture"></div>
    <div class="background-custom"><button id="background-upload" type="button">Choose your own…</button><input id="background-file" type="file" accept="image/jpeg,image/png,image/webp,image/avif" multiple hidden></div>
    <div class="background-presets" role="group" aria-label="Effect presets"><span>Look</span><button type="button" data-background-look="reference">Reference</button><button type="button" data-background-look="subtle">Subtle</button><button type="button" data-background-look="clean">Clean</button></div>
    <div class="background-adjustments">${slider("strength", "Image strength")}
      <label class="background-texture background-bleed"><span><b>Fade into menus</b><small>Let this image softly extend into the surrounding interface.</small></span><input id="background-bleed" type="checkbox" role="switch" aria-controls="background-spread-controls"></label>
      <div id="background-spread-controls" hidden>${slider("spread", "Fade distance", " px")}</div>
      <label class="background-texture"><span><b>Texture</b><small>Dithered ink or halftone dots.</small></span><input id="background-halftone" type="checkbox" role="switch"></label>
      <details class="background-effects"><summary>Customize effect</summary>
        <label class="background-select-label" for="background-texture">Pattern<select id="background-texture"><option value="dither">Ordered dither</option><option value="dots">Halftone dots</option></select></label>
        ${slider("amount", "Texture strength")}${slider("size", "Texture size", " px")}${slider("fade", "Bottom fade")}${slider("vignette", "Edge shadow")}${slider("saturation", "Saturation")}${slider("contrast", "Contrast")}
        <div class="background-selects"><label for="background-fit">Image fit<select id="background-fit"><option value="cover">Fill</option><option value="contain">Fit whole image</option></select></label><label for="background-position">Position<select id="background-position"><option value="top">Top</option><option value="center">Center</option><option value="bottom">Bottom</option></select></label></div>
      </details>
    </div><p id="background-credit"></p><p id="background-message" role="status" aria-live="polite"></p>`;
  const el = name => panel.querySelector("#background-" + name);
  const activeSession = () => snapshot?.sessionID || snapshot?.rail?.items?.[snapshot?.rail?.active || 0]?.id || "session-0";
  const focused = () => snapshot?.panes?.find(p => p.focused && p.kind === "term") || null;
  const terminalKey = (id, sessionID = owners.get(Number(id)) || activeSession()) => sessionID + "/" + id;
  const effective = id => preferences.terminals[terminalKey(id)] || preferences.sessions[owners.get(Number(id)) || activeSession()] || preferences.workspace;
  const targetKey = () => scope === "terminal" ? terminalKey(focused()?.id) : scope === "session" ? activeSession() : "workspace";
  const selected = () => scope === "terminal" && focused() ? effective(focused().id) : scope === "session" ? preferences.sessions[activeSession()] || preferences.workspace : preferences.workspace;
  const picture = p => custom.get(p.picture) || pictures.find(item => item.id === p.picture);
  function sharedRegions() {
    regions.clear(); geometry.clear();
    const groups = snapshot?.overview?.length ? snapshot.overview : [{ id: activeSession(), panes: snapshot?.panes || [] }];
    for (const group of groups) {
      const matching = new Map();
      for (const pane of group.panes || []) {
        if (pane.kind !== "term") continue;
        geometry.set(pane.id, pane);
        const image = effective(pane.id).picture;
        if (image === "none") continue;
        if (!matching.has(image)) matching.set(image, []);
        matching.get(image).push(pane);
      }
      for (const panes of matching.values()) if (panes.length > 1) {
        const left = Math.min(...panes.map(p => p.x)), top = Math.min(...panes.map(p => p.iy));
        const right = Math.max(...panes.map(p => p.x + p.w)), bottom = Math.max(...panes.map(p => p.y + p.h));
        for (const pane of panes) regions.set(pane.id, { left, top, width: right - left, height: bottom - top });
      }
    }
    // Zoom uses the focused terminal's full image; the ordinary tiled view
    // uses one common image coordinate system across all matching terminals.
    for (const pane of snapshot?.panes || []) {
      geometry.set(pane.id, pane);
      if (snapshot?.status?.zoom) regions.delete(pane.id);
    }
  }
  function paintArtwork(element, p, base, effect) {
    element.style.setProperty("--terminal-bg", base);
    let hex = base.replace(/^#/, ""); if (hex.length === 3) hex = [...hex].map(c => c + c).join("");
    element.style.setProperty("--terminal-shade-rgb", [0, 2, 4].map(i => parseInt(hex.slice(i, i + 2), 16)).join(" "));
    element.classList.toggle("terminal-halftone", p.halftone && !effect.processed);
    element.style.setProperty("--terminal-wallpaper", effect.source ? `url(${JSON.stringify(effect.source)})` : "none");
    for (const [name, value] of Object.entries({ strength: p.strength / 100, "texture-amount": p.amount / 100, "texture-size": p.size + "px", fade: p.fade / 100, vignette: p.vignette / 100, saturation: p.saturation / 100, contrast: p.contrast / 100, position: p.position, fit: p.fit })) element.style.setProperty("--terminal-wallpaper-" + name, String(value));
  }
  function paintMenuBackground() {
    const pane = focused() || snapshot?.panes?.find(p => p.kind === "term");
    const p = pane && effective(pane.id), item = p && picture(p);
    const active = !!(p?.bleed && p.strength && item?.image);
    menuBackdrop.hidden = !active;
    document.body.classList.toggle("terminal-menu-background-enabled", active);
    if (!active) { effects.release("menus"); return; }
    const region = regions.get(pane.id) || { left: pane.x, top: pane.iy, width: pane.w, height: pane.y + pane.h - pane.iy };
    const cellW = snapshot.cellW || 8, cellH = snapshot.cellH || 17;
    const effect = effects.get(item.image, p, "menus");
    const position = { left: (snapshot.pad || 0) + region.left * cellW, top: (snapshot.pad || 0) + (snapshot.topInset || 0) + region.top * cellH, width: region.width * cellW, height: region.height * cellH };
    const signature = JSON.stringify([p, themeBackground, effect.source, effect.processed, position]);
    if (menuSignature === signature) return;
    menuSignature = signature;
    paintArtwork(menuBackdrop, p, p.baseColor || themeBackground, effect);
    menuBackdrop.style.setProperty("--terminal-menu-spread", p.spread + "px");
    for (const [name, value] of Object.entries(position)) menuBackdrop.style.setProperty(name, value + "px");
  }
  function notify() { sharedRegions(); paintMenuBackground(); onChange(); }
  function message(text = "") { el("message").textContent = text; }
  function save() {
    canRecover = false;
    try { localStorage.setItem(storageKey, JSON.stringify(preferences)); }
    catch { message("Applied for this window. Preference storage is unavailable."); }
    savePreference(storageKey, preferences).catch(() => { /* The immediate preference cache remains available. */ });
  }
  function renderLibrary() {
    const all = [...pictures, ...custom.values()];
    el("grid").innerHTML = `<button type="button" class="background-option" data-background="none" aria-pressed="false"><span class="background-thumb background-plain"><span>—</span></span><span class="background-name">Plain</span></button>` + all.map(item => `<button type="button" class="background-option" data-background="${escape(item.id)}" aria-pressed="false"><span class="background-thumb"><img src="${escape(item.image)}" alt="" loading="lazy"></span><span class="background-name">${escape(item.name)}</span></button>`).join("");
  }
  function render() {
    const p = selected(), active = p.picture !== "none";
    const base = p.baseColor || themeBackground;
    el("base-color").value = base; el("base-hex").value = base;
    el("base-hex").removeAttribute("aria-invalid");
    for (const name of ["base-color", "base-hex", "base-reset"]) el(name).disabled = scope === "terminal" && !focused();
    el("base-reset").disabled ||= !p.baseColor;
    el("grid").style.setProperty("--terminal-bg", base);
    el("scope").value = scope;
    const sessionName = sessions.get(activeSession()) || snapshot?.sidebar?.space?.name || "Current session";
    const pane = focused();
    el("target").textContent = scope === "workspace" ? "Inherited by sessions and terminals" : scope === "session" ? sessionName : pane ? [pane.name || pane.title, pane.label].filter(Boolean).join(" · ") : "Focus a terminal to customize it";
    el("inherit").hidden = scope === "workspace";
    el("inherit").disabled = scope === "session" ? !preferences.sessions[activeSession()] : !pane || !preferences.terminals[terminalKey(pane.id)];
    el("inherit").textContent = scope === "session" ? "Use workspace default" : "Use session background";
    for (const option of el("grid").querySelectorAll("[data-background]")) { option.setAttribute("aria-pressed", String(option.dataset.background === p.picture)); option.disabled = scope === "terminal" && !pane; }
    for (const name of Object.keys(ranges)) {
      el(name).value = String(p[name]); el(name).disabled = !active || scope === "terminal" && !pane;
      el(name + "-value").textContent = p[name] + el(name + "-value").dataset.suffix;
    }
    for (const name of ["texture", "position", "fit"]) { el(name).value = p[name]; el(name).disabled = !active; }
    el("halftone").checked = p.halftone; el("halftone").disabled = !active;
    el("bleed").checked = p.bleed; el("bleed").disabled = !active || scope === "terminal" && !pane;
    el("spread-controls").hidden = !p.bleed;
    el("spread").disabled ||= !p.bleed;
    const item = picture(p), credit = el("credit"); credit.textContent = "";
    if (item?.source) {
      const link = document.createElement("a"); link.href = item.source; link.target = "_blank"; link.rel = "noopener noreferrer"; link.textContent = item.credit; credit.appendChild(link);
    } else credit.textContent = item ? `${item.name} · ${item.saved ? "saved on this device" : "this window only"}` : p.picture === "none" ? "Solid background, using your base color." : "Loading your saved image…";
    panelSignature = contextSignature();
  }
  function contextSignature() { return JSON.stringify([scope, targetKey(), focused()?.id, focused()?.name, focused()?.label, sessions.get(activeSession()), themeBackground, selected()]); }
  function change(values) {
    if (scope === "terminal" && !focused()) return;
    const next = profile({ ...selected(), ...values });
    if (scope === "workspace") preferences.workspace = next;
    else preferences[scope === "session" ? "sessions" : "terminals"][targetKey()] = next;
    save(); render(); notify();
  }
  function close(restore = true) {
    if (panel.hidden) return;
    panel.hidden = true;
    if (hideSettings) hideSettings();
    else if (restore) returnFocus?.focus?.();
  }
  function open(nextScope = scope) {
    scope = nextScope; returnFocus = document.activeElement;
    showSettings?.();
    panel.hidden = false; render(); el("scope").focus();
  }
  el("close").addEventListener("click", () => close());
  document.addEventListener("pointerdown", e => { if (!panel.hidden && !e.target.closest("#background-panel,#settings-overlay")) close(false); }, true);
  el("scope").addEventListener("change", () => { importVersion++; scope = el("scope").value; message(); render(); });
  el("base-color").addEventListener("input", () => { message(); change({ baseColor: el("base-color").value }); });
  function editBaseColor(commit = false) {
    const value = el("base-hex").value.trim();
    if (/^#?[\da-f]{6}$/i.test(value)) { message(); change({ baseColor: "#" + value.replace(/^#/, "") }); }
    else if (commit) { el("base-hex").setAttribute("aria-invalid", "true"); message("Use a hex color such as #18181b."); }
  }
  el("base-hex").addEventListener("input", () => editBaseColor());
  el("base-hex").addEventListener("change", () => editBaseColor(true));
  el("base-reset").addEventListener("click", () => { message(); change({ baseColor: "" }); });
  el("inherit").addEventListener("click", () => {
    importVersion++; delete preferences[scope === "session" ? "sessions" : "terminals"][targetKey()];
    message(); save(); render(); notify();
  });
  panel.addEventListener("click", e => {
    const option = e.target.closest("[data-background]");
    if (option) { importVersion++; message(); change({ picture: option.dataset.background }); return; }
    const look = e.target.closest("[data-background-look]")?.dataset.backgroundLook;
    if (look) {
      message();
      const looks = {
        reference: { strength: 48, texture: "dither", halftone: true, amount: 85, size: 1, fade: 95, vignette: 45, saturation: 90, contrast: 120 },
        subtle: { strength: 25, texture: "dots", halftone: true, amount: 55, size: 3, fade: 80, vignette: 35, saturation: 75, contrast: 105 },
        clean: { strength: 34, halftone: false, fade: 75, vignette: 25, saturation: 100, contrast: 100 },
      };
      change(looks[look]);
    }
  });
  let sliderTimer;
  for (const name of Object.keys(ranges)) el(name).addEventListener("input", () => {
    // Image work is debounced; moving the image/fade/color sliders stays instant.
    const value = Number(el(name).value);
    if (["amount", "size"].includes(name)) {
      el(name + "-value").textContent = value + el(name + "-value").dataset.suffix;
      clearTimeout(sliderTimer); const target = targetKey(), editingScope = scope;
      sliderTimer = setTimeout(() => { if (target === targetKey() && editingScope === scope) change({ [name]: value }); }, 100);
    } else change({ [name]: value });
  });
  for (const name of ["texture", "position", "fit"]) el(name).addEventListener("change", () => change({ [name]: el(name).value }));
  el("halftone").addEventListener("change", () => change({ halftone: el("halftone").checked }));
  el("bleed").addEventListener("change", () => change({ bleed: el("bleed").checked }));
  el("upload").addEventListener("click", () => el("file").click());
  el("file").addEventListener("change", async () => {
    const files = [...(el("file").files || [])]; el("file").value = ""; if (!files.length) return;
    const version = ++importVersion, target = targetKey(), editingScope = scope;
    for (const file of files) {
      if (!/^image\/(jpeg|png|webp|avif)$/.test(file.type) || file.size > 20 * 1024 * 1024) { message("Choose a JPG, PNG, WebP or AVIF smaller than 20 MB."); continue; }
      let url;
      try {
        message("Preparing image…"); url = URL.createObjectURL(file);
        const picture = new Image(); picture.src = url; await picture.decode();
        if (version !== importVersion) return;
        if (!picture.naturalWidth || !picture.naturalHeight || picture.naturalWidth * picture.naturalHeight > 50_000_000) throw Error("Image is too large");
        const scale = Math.min(1, 1920 / Math.max(picture.naturalWidth, picture.naturalHeight));
        const canvas = document.createElement("canvas"); canvas.width = Math.max(1, Math.round(picture.naturalWidth * scale)); canvas.height = Math.max(1, Math.round(picture.naturalHeight * scale));
        canvas.getContext("2d").drawImage(picture, 0, 0, canvas.width, canvas.height);
        const blob = await new Promise(resolve => canvas.toBlob(resolve, "image/webp", .86)); if (!blob) throw Error("Image encoding failed");
        const digest = await imageIdentity(blob);
        const record = { id: "user:" + digest, name: file.name, blob };
        let saved = true; try { await library.put(record); } catch { saved = false; }
        if (!custom.has(record.id)) custom.set(record.id, { ...record, image: URL.createObjectURL(blob), saved });
        renderLibrary();
        if (version === importVersion && target === targetKey() && editingScope === scope) change({ picture: record.id });
        else render();
        message(saved ? "" : "Image applied for this window. Device storage is unavailable.");
      } catch { if (version === importVersion) message("Could not open that image. Try a smaller JPG, PNG or WebP."); }
      finally { if (url) URL.revokeObjectURL(url); }
    }
  });

  if (/^data:image\/(webp|jpeg|png);base64,/.test(legacyImage)) custom.set("user:legacy", { id: "user:legacy", name: "Saved custom image", image: legacyImage, saved: true });
  renderLibrary(); render();
  if (typeof indexedDB !== "undefined" && canRecover) loadPreference(storageKey).then(saved => {
    if (!canRecover || !restore(saved)) return;
    pruneOverrides(); save(); render(); notify();
  }).catch(() => { /* Keep the startup preference cache. */ });
  if (typeof indexedDB !== "undefined") (async () => {
    try {
      const saved = await library.all();
      for (const record of saved) if (/^user:[\w-]+$/.test(record.id) && record.blob instanceof Blob) custom.set(record.id, { ...record, image: URL.createObjectURL(record.blob), saved: true });
      if (/^data:image\/(webp|jpeg|png);base64,/.test(legacyImage) && !saved.some(record => record.id === "user:legacy")) {
        const record = { id: "user:legacy", name: "Saved custom image", blob: await (await fetch(legacyImage)).blob() };
        await library.put(record); custom.set(record.id, { ...record, image: URL.createObjectURL(record.blob), saved: true });
      }
    } catch { /* Built-in images remain usable if IndexedDB is unavailable. */ }
    renderLibrary(); render(); notify();
  })();
  window.addEventListener("beforeunload", () => { effects.dispose(); for (const item of custom.values()) URL.revokeObjectURL(item.image); });
  function pruneOverrides() {
    const s = snapshot;
    if (!s?.sessionID || !s.overview?.every(group => group.id)) return;
    const live = new Set(s.overview.map(group => group.id)); live.add(s.sessionID);
    const alive = new Set((s.terminals || []).map(terminal => terminalKey(terminal.id)));
    let removed = false;
    for (const id of Object.keys(preferences.sessions)) if (!live.has(id)) { delete preferences.sessions[id]; removed = true; }
    for (const id of Object.keys(preferences.terminals)) if (!alive.has(id)) { delete preferences.terminals[id]; removed = true; }
    if (removed) save();
  }
  return {
    update(s, background = s.theme.terminal.background) {
      snapshot = s; themeBackground = background; owners.clear(); sessions.clear();
      for (const group of s.overview || []) {
        const id = group.id || s.rail?.items?.[group.index]?.id || "session-" + group.index;
        sessions.set(id, group.name); for (const pane of group.panes || []) owners.set(pane.id, id);
      }
      for (const terminal of s.terminals || []) if (terminal.sessionID) owners.set(terminal.id, terminal.sessionID);
      for (const pane of s.panes || []) owners.set(pane.id, activeSession());
      sharedRegions();
      paintMenuBackground();
      if (!panel.hidden && contextSignature() !== panelSignature) { importVersion++; render(); }
      // Random session identities prevent old overrides attaching to a new
      // session with the same name, position, or pane number after app restart.
      pruneOverrides();
    },
    enabled(id) { return !!picture(effective(id))?.image; },
    baseColor(id) { return effective(id).baseColor || themeBackground; },
    decorate(pane) {
      const p = effective(pane.id), item = picture(p), active = !!item?.image;
      const base = p.baseColor || themeBackground;
      const effect = active ? effects.get(item.image, p, pane.id) : (effects.release(pane.id), { source: "", processed: false });
      const region = regions.get(pane.id), tile = geometry.get(pane.id);
      const cellW = snapshot?.cellW || 8, cellH = snapshot?.cellH || 17;
      const position = region && tile ? {
        x: (region.left - tile.x) * cellW + "px", y: (region.top - tile.iy) * cellH + "px",
        width: region.width * cellW + "px", height: region.height * cellH + "px",
      } : { x: "0px", y: "0px", width: "100%", height: "100%" };
      const signature = JSON.stringify([p, base, effect.source, effect.processed, position, tile?.iy, tile?.y]);
      if (pane.backgroundSignature !== signature) {
        pane.backgroundSignature = signature;
        const card = pane.card;
        paintArtwork(card, p, base, effect);
        card.classList.toggle("terminal-background-enabled", active);
        if (tile) card.style.setProperty("--terminal-backdrop-top", (tile.iy - tile.y) * cellH + "px");
        for (const [name, value] of Object.entries(position)) card.style.setProperty("--terminal-wallpaper-" + name, value);
      }
      return active;
    },
    open, refresh: render, release: id => effects.release(id),
    key(e) {
      if (panel.hidden || panel.closest("[inert]")) return false;
      if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); return true; }
      return e.target?.closest?.("#background-panel") != null;
    },
  };
}
