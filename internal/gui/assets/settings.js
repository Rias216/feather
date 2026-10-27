import { loadPreference, savePreference } from "/preference-store.js";

const visualDefaults = { theme: "config", accent: "", font: "inter", corners: "original", contrast: false, motion: "system" };
const visualThemes = {
  graphite: { background: "#141617", surface: "#1c1f20", surfaceHi: "#2b3032", text: "#e5e7e8", dim: "#929b9e" },
  midnight: { background: "#0e1420", surface: "#151d2b", surfaceHi: "#253246", text: "#e0e8f3", dim: "#8f9eb3" },
  warm: { background: "#1b1715", surface: "#241f1c", surfaceHi: "#38302b", text: "#eee5db", dim: "#a69a8f" },
};

export function createSettings({ onChange, onTab }) {
  const toggle = document.getElementById("settings-toggle"), backgroundToggle = document.getElementById("background-toggle");
  const backgrounds = document.getElementById("background-panel"), root = document.documentElement;
  const host = document.createElement("div"); host.id = "settings-overlay"; host.hidden = true;
  host.innerHTML = `<section id="settings-panel" role="dialog" aria-modal="true" aria-labelledby="settings-heading">
    <header class="settings-header"><div><h2 id="settings-heading">Settings</h2><p>Make Feather feel like your workspace.</p></div><button id="settings-close" type="button" aria-label="Close settings">×</button></header>
    <div class="settings-layout"><nav class="settings-tabs" role="tablist" aria-label="Settings tabs"><button id="settings-tab-general" type="button" role="tab" aria-controls="settings-general" aria-selected="true" data-settings-tab="general">General visuals</button><button id="settings-tab-backgrounds" type="button" role="tab" aria-controls="settings-backgrounds" aria-selected="false" data-settings-tab="backgrounds">Terminal backgrounds</button></nav>
    <div class="settings-content"><section id="settings-general" role="tabpanel" aria-labelledby="settings-tab-general">
      <h3>General visuals</h3><p class="settings-description">Colors, typography and motion for Feather’s interface.</p>
      <fieldset class="settings-theme"><legend>Interface theme</legend><div class="settings-theme-options">
        <button type="button" data-visual-theme="config" aria-pressed="true"><span class="settings-swatches swatch-config"></span>From config</button><button type="button" data-visual-theme="graphite" aria-pressed="false"><span class="settings-swatches swatch-graphite"></span>Graphite</button><button type="button" data-visual-theme="midnight" aria-pressed="false"><span class="settings-swatches swatch-midnight"></span>Midnight</button><button type="button" data-visual-theme="warm" aria-pressed="false"><span class="settings-swatches swatch-warm"></span>Warm</button>
      </div></fieldset>
      <div class="settings-row"><label for="visual-accent"><b>Accent color</b><span>Buttons, focus and interface highlights</span></label><div class="settings-accent"><input id="visual-accent" type="color" aria-label="Interface accent color"><button id="visual-accent-reset" type="button">From config</button></div></div>
      <div class="settings-row"><label for="visual-font"><b>Interface font</b><span>Terminal fonts keep their own configuration</span></label><select id="visual-font"><option value="inter">Inter</option><option value="system">System</option></select></div>
      <div class="settings-row"><label for="visual-corners"><b>Corners</b><span>Terminal frames and interface surfaces</span></label><select id="visual-corners"><option value="original">Original</option><option value="square">Square</option><option value="soft">Soft</option><option value="rounded">Rounded</option></select></div>
      <div class="settings-row"><label for="visual-contrast"><b>Higher interface contrast</b><span>Brighter labels and stronger dividing lines</span></label><input id="visual-contrast" type="checkbox" role="switch"></div>
      <div class="settings-row"><label for="visual-motion"><b>Motion</b><span>Transitions, overview and cursor blinking</span></label><select id="visual-motion"><option value="system">Follow system</option><option value="reduce">Reduced</option><option value="full">Full</option></select></div>
      <footer class="settings-general-footer"><span>Saved on this device. Changes apply immediately.</span><button id="visual-reset" type="button">Reset visuals</button></footer>
    </section><section id="settings-backgrounds" role="tabpanel" aria-labelledby="settings-tab-backgrounds" hidden></section></div></div>
  </section>`;
  document.body.appendChild(host); host.querySelector("#settings-backgrounds").appendChild(backgrounds);
  let preferences = { ...visualDefaults }, returnFocus, active = "general", configuredAccent = "#b4d4c4", canRecover = true;
  function restore(saved) {
    if (saved && typeof saved === "object" && !Array.isArray(saved)) {
      preferences = { ...visualDefaults };
      if (["config", ...Object.keys(visualThemes)].includes(saved.theme)) preferences.theme = saved.theme;
      if (/^#[\da-f]{6}$/i.test(saved.accent)) preferences.accent = saved.accent;
      if (saved.font === "system") preferences.font = "system";
      if (["square", "soft", "rounded"].includes(saved.corners)) preferences.corners = saved.corners;
      if (["reduce", "full"].includes(saved.motion)) preferences.motion = saved.motion;
      preferences.contrast = saved.contrast === true;
      return true;
    }
    return false;
  }
  try {
    if (restore(JSON.parse(localStorage.getItem("feather.visuals") || "null"))) canRecover = false;
  } catch { /* Interface preferences are optional. */ }
  const el = name => host.querySelector("#visual-" + name);
  function apply(save = true) {
    root.style.setProperty("--ui", preferences.font === "system" ? '"Segoe UI Variable Text", "Segoe UI", system-ui, sans-serif' : '"InterVariable", "Segoe UI Variable Text", "Segoe UI", system-ui, sans-serif');
    document.body.dataset.featherMotion = preferences.motion;
    document.body.dataset.featherCorners = preferences.corners;
    const radius = ({ square: 0, soft: 8, rounded: 14 })[preferences.corners];
    root.style.setProperty("--visual-corner-radius", (radius ?? 0) + "px");
    root.style.setProperty("--radius", (radius ?? 8) + "px");
    root.style.setProperty("--radius-lg", (radius == null ? 14 : radius + 4) + "px");
    for (const option of host.querySelectorAll("[data-visual-theme]")) option.setAttribute("aria-pressed", String(option.dataset.visualTheme === preferences.theme));
    for (const name of ["font", "corners", "motion"]) el(name).value = preferences[name];
    el("accent").value = preferences.accent || configuredAccent; el("contrast").checked = preferences.contrast;
    if (save) {
      canRecover = false;
      try { localStorage.setItem("feather.visuals", JSON.stringify(preferences)); } catch { /* Apply without immediate persistence. */ }
      savePreference("feather.visuals", preferences).catch(() => { /* The immediate preference cache remains available. */ });
    }
    onChange();
  }
  function showTab(name) {
    active = name;
    for (const tab of host.querySelectorAll("[data-settings-tab]")) {
      const selected = tab.dataset.settingsTab === name;
      tab.setAttribute("aria-selected", String(selected)); tab.tabIndex = selected ? 0 : -1;
    }
    host.querySelector("#settings-general").hidden = name !== "general";
    host.querySelector("#settings-backgrounds").hidden = name !== "backgrounds";
    backgrounds.hidden = name !== "backgrounds";
    backgroundToggle.setAttribute("aria-expanded", String(name === "backgrounds"));
    onTab(name);
  }
  function open(name = "general") {
    if (host.hidden) returnFocus = document.activeElement;
    host.hidden = false; toggle.setAttribute("aria-expanded", "true"); el("accent").value = preferences.accent || configuredAccent; showTab(name);
    host.querySelector("#settings-tab-" + name).focus();
  }
  function close() {
    host.hidden = true; backgrounds.hidden = true; toggle.setAttribute("aria-expanded", "false"); backgroundToggle.setAttribute("aria-expanded", "false"); returnFocus?.focus?.();
  }
  toggle.addEventListener("click", () => host.hidden ? open() : close());
  host.querySelector("#settings-close").addEventListener("click", close);
  host.addEventListener("pointerdown", event => { if (event.target === host) close(); });
  host.addEventListener("click", event => {
    const tab = event.target.closest("[data-settings-tab]"); if (tab) { showTab(tab.dataset.settingsTab); return; }
    const theme = event.target.closest("[data-visual-theme]"); if (theme) { preferences.theme = theme.dataset.visualTheme; apply(); }
  });
  for (const name of ["font", "corners", "motion"]) el(name).addEventListener("change", () => { preferences[name] = el(name).value; apply(); });
  el("accent").addEventListener("input", () => { preferences.accent = el("accent").value; apply(); });
  el("accent-reset").addEventListener("click", () => { preferences.accent = ""; apply(); });
  el("contrast").addEventListener("change", () => { preferences.contrast = el("contrast").checked; apply(); });
  el("reset").addEventListener("click", () => { preferences = { ...visualDefaults }; apply(); });
  apply(false);
  if (typeof indexedDB !== "undefined" && canRecover) loadPreference("feather.visuals").then(saved => {
    if (canRecover && restore(saved)) apply();
  }).catch(() => { /* Keep the startup palette. */ });
  return {
    open, close,
    theme(config) {
      configuredAccent = config.accent;
      return { ...config, ...(visualThemes[preferences.theme] || {}), ...(preferences.accent ? { accent: preferences.accent } : {}), ...(preferences.contrast ? { dim: "#b1b9c2" } : {}) };
    },
    reducedMotion(system) { return preferences.motion === "reduce" || preferences.motion === "system" && !!system; },
    key(event) {
      if (host.hidden) return event.target?.closest?.("#settings-toggle") != null;
      if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); close(); return true; }
      if (event.key === "Tab") {
        const controls = [...host.querySelectorAll("button,input,select,summary,a")].filter(node => !node.disabled && node.offsetParent !== null && !node.closest("[hidden]"));
        const at = controls.indexOf(document.activeElement);
        if (controls.length && (event.shiftKey && at <= 0 || !event.shiftKey && at === controls.length - 1)) { event.preventDefault(); controls[event.shiftKey ? controls.length - 1 : 0].focus(); }
      }
      if (["ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight"].includes(event.key) && event.target?.closest?.("[data-settings-tab]")) {
        event.preventDefault(); showTab(active === "general" ? "backgrounds" : "general"); host.querySelector("#settings-tab-" + active).focus();
      }
      return true;
    },
  };
}
