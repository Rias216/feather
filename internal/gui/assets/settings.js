import { loadPreference, savePreference } from "/preference-store.js";

const visualDefaults = { theme: "config", accent: "", font: "inter", corners: "original", contrast: false, motion: "system" };
const visualThemes = {
  carbon: {
    name: "Carbon", description: "Neutral charcoal", background: "#141416", surface: "#1c1c1f", surfaceHi: "#303034",
    text: "#e4e4e7", dim: "#96969f", accent: "#b5bdce", ok: "#a3bea3", warn: "#d0b48a", error: "#d59696",
    terminal: { background: "#18181b", foreground: "#e4e4e7", selectionBackground: "#3a3b44" },
    ansi: ["#242427", "#cd8f8f", "#a3bea3", "#d0b48a", "#9aafcf", "#b8a1cb", "#97bfbe", "#d4d4d8", "#81818b", "#e3aaaa", "#bad4b7", "#e3cba5", "#b6cae7", "#cfb9e0", "#b1d5d2", "#f4f4f5"],
  },
  "paper-dark": {
    name: "Paper dark", description: "Neutral black", background: "#000000", surface: "#101010", surfaceHi: "#282828",
    text: "#ececec", dim: "#ababab", accent: "#d0d0d0", ok: "#91ac95", warn: "#bba377", error: "#c18b8b",
    lineWeight: 36, lineSoftWeight: 22, lineBrightWeight: 58,
    terminal: { background: "#050505", foreground: "#ececec", selectionBackground: "#363636" },
    ansi: ["#181818", "#c18b8b", "#91ac95", "#bba377", "#98a8ba", "#b0a0b9", "#98aeac", "#dadada", "#ababab", "#d6a4a4", "#aec6b2", "#d5bf99", "#b5c2d1", "#cabbd2", "#b6cbc9", "#f3f3f3"],
  },
  paper: {
    name: "Paper", description: "Warm off-white", background: "#eae9e5", surface: "#f6f5f1", surfaceHi: "#ddddd7",
    text: "#303238", dim: "#666870", accent: "#466887", ok: "#477052", warn: "#86621f", error: "#ad4f50",
    terminal: { background: "#f6f5f1", foreground: "#303238", selectionBackground: "#d4dfe7" },
    ansi: ["#34363b", "#a44246", "#446d46", "#805d1d", "#416c98", "#775a96", "#357578", "#d4d3ce", "#686b72", "#b44d52", "#4d774c", "#8a661f", "#4c76a0", "#82639e", "#3c7e81", "#f6f5f1"],
  },
  slate: {
    name: "Slate", description: "Soft blue gray", background: "#1a1f27", surface: "#222933", surfaceHi: "#35404e",
    text: "#dce3ed", dim: "#98a6b8", accent: "#a3bddb", ok: "#a4c2ad", warn: "#d5bc91", error: "#d89b9e",
    terminal: { background: "#1d232c", foreground: "#dce3ed", selectionBackground: "#3a4a5e" },
    ansi: ["#2a323e", "#ce9298", "#a4c2ad", "#d5bc91", "#97b6da", "#b4a5d1", "#94bec7", "#d3dce8", "#8493a7", "#e3adb1", "#bbd8c3", "#e6cfa9", "#b5d0ee", "#cdbde7", "#afd6dd", "#f0f4f8"],
  },
};
const legacyThemes = { graphite: "carbon", midnight: "slate", warm: "carbon" };
const themeFamilies = ["red", "yellow", "green", "cyan", "blue", "purple"];
function colorRGB(value) {
  let hex = String(value || "").replace(/^#/, "");
  if (hex.length === 3) hex = [...hex].map(c => c + c).join("");
  return /^[\da-f]{6}$/i.test(hex) ? [0, 2, 4].map(i => parseInt(hex.slice(i, i + 2), 16)) : null;
}
function mixColor(a, b, amount) {
  const from = colorRGB(a), to = colorRGB(b);
  return "#" + from.map((v, i) => Math.round(v + (to[i] - v) * amount).toString(16).padStart(2, "0")).join("");
}

export function createSettings({ onChange, onTab, send, getState, icon = () => "×", onVisibility = () => {}, animate = (_node, _frames, _duration, done) => done?.() }) {
  const toggle = document.getElementById("settings-toggle");
  const backgrounds = document.getElementById("background-panel"), root = document.documentElement;
  const host = document.createElement("div"); host.id = "settings-overlay"; host.hidden = true;
  host.innerHTML = `<section id="settings-panel" role="dialog" aria-modal="true" aria-labelledby="settings-heading">
    <header class="settings-header"><div><h2 id="settings-heading">Settings</h2><p>Make Feather feel like your workspace.</p></div><button id="settings-close" type="button" aria-label="Close settings">${icon("close")}</button></header>
    <div class="settings-layout"><nav class="settings-tabs" role="tablist" aria-label="Settings tabs"><button id="settings-tab-appearance" type="button" role="tab" aria-controls="settings-appearance" aria-selected="true" data-settings-tab="appearance">Appearance</button><button id="settings-tab-voice" type="button" role="tab" aria-controls="settings-voice" aria-selected="false" data-settings-tab="voice">Voice controller</button></nav>
    <div class="settings-content"><section id="settings-appearance" role="tabpanel" aria-labelledby="settings-tab-appearance"><div id="settings-general">
      <h3>Appearance</h3><p class="settings-description">Your interface and terminal backgrounds, together.</p>
      <fieldset class="settings-theme"><legend>Theme</legend><div class="settings-theme-options">
        ${[["config", { name: "From config", description: "Your own palette" }], ...Object.entries(visualThemes)].map(([id, t]) => `<button type="button" data-visual-theme="${id}" aria-pressed="${id === "config"}"><span class="settings-theme-preview" aria-hidden="true" style="--preview-bg:${t.background || "var(--config-bg)"};--preview-surface:${t.surface || "var(--config-surface)"};--preview-ink:${t.text || "var(--config-text)"};--preview-accent:${t.accent || "var(--config-accent)"}"><span class="settings-preview-rail"></span><span class="settings-preview-terminal"><i></i><i></i><i></i></span></span><b>${t.name}</b><small>${t.description}</small></button>`).join("")}
      </div></fieldset>
      <div class="settings-row"><label for="visual-accent"><b>Accent color</b><span>Buttons, focus and interface highlights</span></label><div class="settings-accent"><input id="visual-accent" type="color" aria-label="Interface accent color"><button id="visual-accent-reset" type="button">Use theme</button></div></div>
      <div class="settings-row"><label for="visual-font"><b>Interface font</b><span>Terminal fonts keep their own configuration</span></label><select id="visual-font"><option value="inter">Inter</option><option value="system">System</option></select></div>
      <div class="settings-row"><label for="visual-corners"><b>Corners</b><span>Terminal frames and interface surfaces</span></label><select id="visual-corners"><option value="original">Original</option><option value="square">Square</option><option value="soft">Soft</option><option value="rounded">Rounded</option></select></div>
      <div class="settings-row"><label for="visual-contrast"><b>Higher interface contrast</b><span>Brighter labels and stronger dividing lines</span></label><input id="visual-contrast" type="checkbox" role="switch"></div>
      <div class="settings-row"><label for="visual-motion"><b>Motion</b><span>Transitions, overview and cursor blinking</span></label><select id="visual-motion"><option value="system">Follow system</option><option value="reduce">Reduced</option><option value="full">Full</option></select></div>
      <footer class="settings-general-footer"><span>Saved on this device. Changes apply immediately.</span><button id="visual-reset" type="button">Reset visuals</button></footer>
    </div><section id="settings-backgrounds" aria-label="Terminal backgrounds"></section></section>
    <section id="settings-voice" role="tabpanel" aria-labelledby="settings-tab-voice" hidden>
      <h3>Voice controller</h3><p class="settings-description">One workspace agent for every session and terminal.</p>
      <div class="settings-voice-summary"><span class="settings-agent-symbol" aria-hidden="true">✳</span><div><b>Lives outside your terminals</b><p>Select sessions, arrange terminals and send prompts from the microphone panel. The controller stays with Feather when terminals close or restart.</p></div></div>
      <form id="voice-settings-form">
        <div class="settings-row"><label for="controller-harness"><b>Controller harness</b><span>OpenCode can use its free models</span></label><select id="controller-harness"><option value="opencode">OpenCode · free models</option><option value="auto">Automatic · OpenCode</option><option value="codex">Codex</option><option value="claude">Claude Code</option><option value="custom">Custom CLI harness</option></select></div>
        <div id="controller-custom" hidden>
          <label class="settings-field" for="controller-command">Harness command <span>JSON argument array · receives the utterance and workspace</span></label><textarea id="controller-command" rows="3" spellcheck="false" placeholder='["my-harness", "--model", "{model}"]'></textarea>
          <p class="settings-description settings-provider-help">The CLI returns {"actions":[…]} on stdout. Use {model} and {reasoning} in arguments, or read FEATHER_VOICE_MODEL and FEATHER_VOICE_REASONING. Sign-in stays with your harness.</p>
        </div>
        <div class="settings-row settings-model-row"><label for="controller-model-picker"><b>Controller model</b><span id="controller-model-help">Choose a model for the selected harness</span></label><select id="controller-model-picker"><option value="">Model default</option><option value="__custom__">Custom model ID…</option></select></div>
        <div class="settings-model-tools"><label id="controller-model-filter"><input id="controller-free-only" type="checkbox"> Free models only</label><button id="controller-refresh-models" type="button">Refresh models</button></div>
        <p id="controller-models-status" class="settings-provider-help" role="status" aria-live="polite"></p>
        <div id="controller-model-manual" hidden><label class="settings-field" for="controller-model">Custom model ID <span>OpenCode uses provider/model; other harnesses use their own model IDs.</span></label><input id="controller-model" type="text" maxlength="256" placeholder="Harness default" spellcheck="false"></div>
        <div class="settings-row"><label for="controller-reasoning"><b>Reasoning</b><span id="controller-reasoning-help">Use the selected model’s default or choose its effort level</span></label><select id="controller-reasoning"><option value="">Model default</option></select></div>
        <div id="controller-reasoning-manual" hidden><label class="settings-field" for="controller-reasoning-custom">Custom reasoning / variant</label><input id="controller-reasoning-custom" type="text" maxlength="64" spellcheck="false" placeholder="Harness-specific value"></div>
        <p id="controller-model-summary" class="settings-provider-help">Natural-language commands are interpreted by your chosen agent.</p>
        <div class="settings-row"><label for="controller-speech"><b>Speech recognition</b><span id="controller-speech-label">Neural recognition · runs on your CPU</span></label><select id="controller-speech"><option value="managed">Local · Moonshine</option><option value="custom">Custom speech adapter</option></select></div>
        <div class="settings-row" id="controller-local-model-row"><label for="controller-local-model"><b>Local speech model</b><span>Downloaded automatically on first use</span></label><select id="controller-local-model"><option value="moonshine-small">Small · balanced accuracy</option><option value="moonshine-tiny">Tiny · smallest download</option><option value="moonshine-medium">Medium · higher accuracy</option></select></div>
        <div class="settings-row"><label for="controller-language"><b>Speech language</b><span>English by default; language code for your chosen model</span></label><input id="controller-language" type="text" maxlength="64" placeholder="en" spellcheck="false"></div>
        <label class="settings-field" for="controller-vocabulary">Names & vocabulary <span>Optional comma-separated names. Workspace names and agent names are included automatically.</span></label><textarea id="controller-vocabulary" rows="2" maxlength="8192" placeholder="Siobhan, Qdrant, your project name" spellcheck="false"></textarea>
        <div id="controller-speech-custom" hidden><label class="settings-field" for="controller-speech-command">Speech adapter command <span>JSON argument array · streams ready, partial and transcript events</span></label><textarea id="controller-speech-command" rows="3" spellcheck="false" placeholder='["my-speech-adapter"]'></textarea><label class="settings-field" for="controller-speech-model">Speech model</label><input id="controller-speech-model" type="text" maxlength="256" spellcheck="false" placeholder="Adapter default"></div>
        <footer class="settings-voice-footer"><p id="controller-save-status" role="status" aria-live="polite">Valid changes apply automatically. Local speech sets itself up on first use.</p><button id="controller-save" type="submit">Save now</button></footer>
      </form>
    </section></div></div>
  </section>`;
  document.body.appendChild(host); host.querySelector("#settings-backgrounds").appendChild(backgrounds);
  let preferences = { ...visualDefaults }, returnFocus, active = "appearance", configuredAccent = "#b4d4c4", themeAccent = configuredAccent, canRecover = true;
  function restore(saved) {
    if (saved && typeof saved === "object" && !Array.isArray(saved)) {
      preferences = { ...visualDefaults };
      const theme = legacyThemes[saved.theme] || saved.theme;
      if (["config", ...Object.keys(visualThemes)].includes(theme)) preferences.theme = theme;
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
  const controller = name => host.querySelector("#controller-" + name);
  const defaultOpenCodeModel = "opencode/nemotron-3.5-lightning-free";
  let controllerDirty = false, controllerSignature = "", savingController = null, controllerSerial = 0, controllerRevision = 0, modelsRequest = "", modelsHarness = "", modelsTimer = 0, activeHarness = "opencode";
  let modelManual = false, reasoningManual = false, modelChanged = false, controllerSaveTimer = 0;
  const controllerWaiters = [];
  const modelCatalogs = new Map(), harnessDrafts = new Map(), modelDefaults = new Map([["opencode", defaultOpenCodeModel]]);
  const openCodeSelected = () => ["opencode", "auto", ""].includes(controller("harness").value);
  const harnessKey = () => openCodeSelected() ? "opencode" : controller("harness").value;
  const selectedReasoning = () => controller("reasoning").value === "__custom__" ? controller("reasoning-custom").value.trim() : controller("reasoning").value;
  const effectiveModel = () => controller("model").value.trim() || modelDefaults.get(harnessKey()) || "";
  function queueControllerSave() {
    clearTimeout(controllerSaveTimer);
    controllerSaveTimer = setTimeout(() => { controllerSaveTimer = 0; if (controllerDirty && !savingController) saveController(); }, 500);
  }
  const editController = () => { controllerDirty = true; controllerRevision++; controllerStatus("Unsaved changes · applying automatically…"); queueControllerSave(); };
  function settleController(error) {
    for (const waiter of controllerWaiters.splice(0)) error ? waiter.reject(error) : waiter.resolve();
  }
  function ensureSaved() {
    if (!controllerDirty && !savingController) return null;
    return new Promise((resolve, reject) => {
      controllerWaiters.push({ resolve, reject });
      if (!savingController) saveController();
    });
  }
  function option(select, value, label) {
    const item = document.createElement("option"); item.value = value; item.textContent = label; select.appendChild(item);
  }
  function renderReasoning(value = selectedReasoning(), resetInvalid = false) {
    const harness = harnessKey(), model = modelCatalogs.get(harness)?.find(item => item.id === effectiveModel());
    const fallback = harness === "codex" ? ["none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"] : harness === "claude" ? ["low", "medium", "high", "xhigh", "max"] : harness === "custom" ? ["none", "low", "medium", "high", "xhigh", "max"] : [];
    const levels = model?.reasoning || fallback;
    const manual = harness === "custom" || harness === "opencode" && !model;
    if (resetInvalid && !levels.includes(value) && !manual) { value = ""; reasoningManual = false; }
    const list = controller("reasoning"); list.innerHTML = ""; option(list, "", "Model default");
    const labels = { none: "None", minimal: "Minimal", low: "Low", medium: "Medium", high: "High", xhigh: "Extra high", max: "Max", ultra: "Ultra" };
    for (const level of levels) option(list, level, labels[level] || level);
    if (manual) option(list, "__custom__", "Custom value…");
    controller("reasoning-custom").value = value;
    if (manual && reasoningManual) list.value = "__custom__";
    else if (value && !levels.includes(value)) {
      if (manual) list.value = "__custom__";
      else { option(list, value, `${value} · saved`); list.value = value; }
    } else list.value = value;
    list.disabled = !!model && !levels.length && !value;
    controller("reasoning-manual").hidden = list.value !== "__custom__";
    controller("reasoning-help").textContent = model && !levels.length ? "This model exposes no adjustable reasoning level." : harness === "opencode" ? "Variants from the selected OpenCode model" : harness === "custom" ? "Passed through {reasoning} and FEATHER_VOICE_REASONING" : harness === "claude" ? "Claude applies the selected effort within model and account limits." : "Effort levels from your Codex model catalog";
  }
  function renderModels(reasoning = selectedReasoning()) {
    const id = controller("model").value.trim(), catalog = modelCatalogs.get(harnessKey()) || [], list = controller("model-picker");
    list.innerHTML = ""; option(list, "", openCodeSelected() ? "Default · free model" : "Harness default");
    const visible = catalog.filter(item => !openCodeSelected() || !controller("free-only").checked || item.free || item.id === id);
    for (const item of visible) option(list, item.id, `${item.free ? "Free · " : ""}${item.name || item.id}${item.name && item.name !== item.id ? ` — ${item.id}` : ""}`);
    option(list, "__custom__", "Custom model ID…");
    list.value = modelManual ? "__custom__" : !id ? "" : catalog.some(item => item.id === id) ? id : "__custom__";
    controllerVisibility(); renderReasoning(reasoning, modelChanged);
  }
  function controllerVisibility() {
    const custom = controller("harness").value === "custom";
    controller("custom").hidden = !custom;
    controller("model-summary").hidden = false;
    controller("speech-custom").hidden = controller("speech").value !== "custom";
    controller("local-model-row").hidden = controller("speech").value === "custom";
    controller("model-filter").hidden = !openCodeSelected();
    controller("refresh-models").hidden = custom;
    controller("model-manual").hidden = controller("model-picker").value !== "__custom__";
    controller("model").placeholder = openCodeSelected() ? defaultOpenCodeModel : "Harness default";
    controller("model-help").textContent = openCodeSelected() ? "Free models are shown first; the default stays free." : custom ? "Enter the model ID your harness accepts" : "Choose a model or enter a custom ID";
  }
  function cancelModels() {
    clearTimeout(modelsTimer); modelsTimer = 0; modelsRequest = ""; controller("refresh-models").disabled = false;
  }
  function loadModels() {
    if (modelsRequest) return;
    const harness = harnessKey();
    if (harness === "custom") { modelCatalogs.set(harness, []); controller("models-status").textContent = "Custom harness: enter a model ID and choose reasoning below."; renderModels(); return; }
    const id = `voice-models-${Date.now()}-${++controllerSerial}`;
    modelsRequest = id; modelsHarness = harness; controller("refresh-models").disabled = true;
    controller("models-status").textContent = `Reading ${harness === "claude" ? "Claude Code" : harness === "codex" ? "Codex" : "OpenCode"} models…`;
    const failed = error => {
      if (modelsRequest !== id) return;
      clearTimeout(modelsTimer); modelsTimer = 0;
      modelsRequest = ""; controller("refresh-models").disabled = false;
      controller("models-status").textContent = error?.message || String(error);
    };
    modelsTimer = setTimeout(() => failed(Error("Model listing timed out. Try Refresh models or enter a custom model ID.")), 22000);
    try { Promise.resolve(send({ t: "voice", do: "models", harness, requestId: id })).catch(failed); } catch (error) { failed(error); }
  }
  function update(s) {
    const cfg = s?.voice?.settings;
    if (!cfg || controllerDirty || savingController) return;
    const signature = JSON.stringify(cfg);
    if (signature === controllerSignature) return;
    controllerSignature = signature;
    controller("harness").value = cfg.harness && cfg.harness !== "builtin" ? cfg.harness : cfg.controller?.length ? "custom" : "auto";
    controller("command").value = JSON.stringify(cfg.controller || []);
    if (activeHarness !== harnessKey()) cancelModels();
    activeHarness = harnessKey();
    let model = cfg.model || "", reasoning = cfg.reasoning || "";
    if (openCodeSelected() && model.includes("#")) { const [base, variant] = model.split("#"); model = base; reasoning ||= variant; }
    controller("model").value = model;
    modelManual = false; reasoningManual = false; modelChanged = false;
    controller("model").placeholder = s.voice.model || "Harness default";
    controller("model-summary").textContent = `Active: ${s.voice.controller || "your agent"} · ${s.voice.model || "harness default"} · ${reasoning || "model default"} reasoning`;
    controller("speech").value = cfg.speechCommand?.length ? "custom" : "managed";
    controller("local-model").value = ["moonshine-tiny", "moonshine-small", "moonshine-medium"].includes(cfg.speechModel) ? cfg.speechModel : "moonshine-small";
    controller("vocabulary").value = (cfg.vocabulary || []).join(", ");
    controller("speech-command").value = JSON.stringify(cfg.speechCommand || []);
    controller("speech-model").value = cfg.speechModel || "";
    controller("language").value = cfg.language || "";
    controller("speech-label").textContent = s.voice.speech || "Moonshine · local";
    controller("free-only").checked = !model || model.endsWith("-free") || !!modelCatalogs.get(activeHarness)?.find(item => item.id === model)?.free;
    renderModels(reasoning);
    if (!host.hidden && active === "voice" && !modelCatalogs.has(activeHarness)) { cancelModels(); loadModels(); }
  }
  function controllerStatus(message, error = false) {
    controller("save-status").textContent = message;
    controller("save-status").classList.toggle("error", error);
  }
  function handleVoiceResult(event) {
    if (modelsRequest && event?.requestId === modelsRequest && event.type === "models") {
      if (modelsHarness !== harnessKey()) return;
      cancelModels();
      if (event.error) { controller("models-status").textContent = event.error; return; }
      if (typeof event.defaultModel === "string") modelDefaults.set(harnessKey(), event.defaultModel);
      modelCatalogs.set(harnessKey(), event.models || []); renderModels();
      controller("models-status").textContent = harnessKey() === "opencode" ? `${event.models?.filter(item => item.free).length || 0} free models · ${event.models?.length || 0} total. Your selection stays fixed when usage limits are reached.` : harnessKey() === "codex" ? "Models and effort levels from your installed Codex catalog." : "Claude model aliases follow your provider. You can also enter a full model ID.";
      return;
    }
    if (!savingController || event?.requestId !== savingController.id || event.type !== "configured") return;
    const edited = controllerRevision !== savingController.revision;
    savingController = null; controller("save").disabled = false;
    if (!event.error && !edited) { controllerDirty = false; controllerSignature = ""; }
    controllerStatus(event.error || (edited ? "Saved earlier selection. You have unsaved changes." : "Saved. Changes apply now; click the microphone to listen."), !!event.error);
    if (event.error) settleController(Error(event.error));
    else if (!controllerDirty) settleController();
    else if (controllerWaiters.length) saveController();
    else queueControllerSave();
  }
  const form = host.querySelector("#voice-settings-form");
  form.addEventListener("input", event => {
    editController();
    if (event.target === controller("model")) { modelChanged = true; renderReasoning(selectedReasoning(), true); }
  });
  form.addEventListener("change", event => {
    editController();
    if (event.target === controller("harness")) {
      const next = harnessKey();
      if (next !== activeHarness) {
        harnessDrafts.set(activeHarness, { model: controller("model").value, reasoning: selectedReasoning(), modelManual, reasoningManual, modelChanged, freeOnly: controller("free-only").checked });
        const draft = harnessDrafts.get(next) || { model: "", reasoning: "", freeOnly: true };
        activeHarness = next; cancelModels(); controller("model").value = draft.model;
        modelManual = !!draft.modelManual; reasoningManual = !!draft.reasoningManual; modelChanged = !!draft.modelChanged;
        controller("free-only").checked = draft.freeOnly;
        renderModels(draft.reasoning);
        if (!modelCatalogs.has(next)) loadModels();
        else controller("models-status").textContent = next === "custom" ? "Custom harness: enter a model ID and choose reasoning below." : "Choose a model and reasoning level for this harness.";
      }
    }
    controllerVisibility();
  });
  controller("refresh-models").addEventListener("click", loadModels);
  controller("model-picker").addEventListener("change", () => {
    const value = controller("model-picker").value;
    modelManual = value === "__custom__"; modelChanged = true;
    if (value !== "__custom__") controller("model").value = value;
    editController(); controllerVisibility(); renderReasoning(selectedReasoning(), true);
  });
  controller("free-only").addEventListener("change", () => renderModels());
  controller("reasoning").addEventListener("change", () => { editController(); reasoningManual = controller("reasoning").value === "__custom__"; controller("reasoning-manual").hidden = !reasoningManual; });
  function saveController(event) {
    event?.preventDefault(); if (savingController) return;
    clearTimeout(controllerSaveTimer); controllerSaveTimer = 0;
    try {
      const argv = (value, label) => {
        const args = JSON.parse(value || "[]");
        if (!Array.isArray(args) || !args.length || args.some(arg => typeof arg !== "string") || !args[0].trim()) throw Error(`${label} needs a JSON array beginning with an executable.`);
        return args;
      };
      const custom = controller("harness").value === "custom", customSpeech = controller("speech").value === "custom";
      if (controller("model-picker").value === "__custom__" && !controller("model").value.trim()) throw Error("Enter a custom model ID or choose Harness default.");
      if (controller("reasoning").value === "__custom__" && !selectedReasoning()) throw Error("Enter a custom reasoning value or choose Model default.");
      const voiceSettings = {
        harness: controller("harness").value || "auto",
        controller: custom ? argv(controller("command").value, "Harness command") : [],
        model: controller("model").value.trim(),
        reasoning: selectedReasoning(),
        speechCommand: customSpeech ? argv(controller("speech-command").value, "Speech adapter") : [],
        speechModel: customSpeech ? controller("speech-model").value.trim() : controller("local-model").value || "moonshine-small", language: controller("language").value.trim(),
        vocabulary: controller("vocabulary").value.split(",").map(term => term.trim()).filter(Boolean),
      };
      const job = { id: `controller-${Date.now()}-${++controllerSerial}`, revision: controllerRevision };
      savingController = job; controller("save").disabled = true;
      controllerStatus("Saving controller…");
      Promise.resolve(send({ t: "voice", do: "configure", requestId: job.id, voiceSettings })).catch(error => {
        if (savingController !== job) return;
        savingController = null; controller("save").disabled = false; controllerStatus(`Could not save: ${error?.message || error}`, true);
        settleController(error);
      });
    } catch (error) { savingController = null; controller("save").disabled = false; controllerStatus(error.message, true); settleController(error); }
  }
  form.addEventListener("submit", saveController);
  controller("free-only").checked = true; controllerVisibility(); renderReasoning();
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
    el("accent").value = preferences.accent || themeAccent; el("contrast").checked = preferences.contrast;
    if (save) {
      canRecover = false;
      try { localStorage.setItem("feather.visuals", JSON.stringify(preferences)); } catch { /* Apply without immediate persistence. */ }
      savePreference("feather.visuals", preferences).catch(() => { /* The immediate preference cache remains available. */ });
    }
    onChange();
  }
  function showTab(name) {
    const scrollToBackgrounds = name === "backgrounds";
    name = name === "voice" ? "voice" : "appearance";
    const changed = active !== name;
    active = name;
    for (const tab of host.querySelectorAll("[data-settings-tab]")) {
      const selected = tab.dataset.settingsTab === name;
      tab.setAttribute("aria-selected", String(selected)); tab.tabIndex = selected ? 0 : -1;
    }
    host.querySelector("#settings-appearance").hidden = name !== "appearance";
    host.querySelector("#settings-voice").hidden = name !== "voice";
    backgrounds.hidden = name !== "appearance";
    if (changed) animate(host.querySelector("#settings-" + name), [{ opacity: .45 }, { opacity: 1 }], 160);
    onTab(name);
    if (name === "voice" && !modelCatalogs.has(harnessKey())) loadModels();
    if (scrollToBackgrounds) host.querySelector("#settings-backgrounds").scrollIntoView({ block: "start" });
  }
  function open(name = "appearance") {
    onVisibility(true);
    const entering = host.hidden || host.inert;
    const panel = host.querySelector("#settings-panel");
    const from = host.hidden ? { opacity: 0, transform: "translateY(8px) scale(.99)" }
      : { opacity: getComputedStyle(panel).opacity, transform: getComputedStyle(panel).transform };
    const opacity = host.hidden ? 0 : getComputedStyle(host).opacity;
    if (host.hidden || host.inert) returnFocus = document.activeElement;
    host.hidden = false; host.inert = false; host.classList.remove("closing");
    toggle.setAttribute("aria-expanded", "true"); el("accent").value = preferences.accent || themeAccent; update(getState?.()); showTab(name);
    animate(host, [{ opacity }, { opacity: 1 }], 180);
    if (entering) animate(panel, [from, { opacity: 1, transform: "translateY(0) scale(1)" }], 240);
    host.querySelector("#settings-tab-" + active).focus();
  }
  function close() {
    if (host.hidden || host.inert) return;
    const opacity = getComputedStyle(host).opacity;
    host.inert = true; host.classList.add("closing");
    onVisibility(false);
    toggle.setAttribute("aria-expanded", "false"); returnFocus?.focus?.();
    const panel = host.querySelector("#settings-panel"), style = getComputedStyle(panel);
    animate(panel, [{ opacity: style.opacity, transform: style.transform }, { opacity: 0, transform: "translateY(4px) scale(.99)" }], 140);
    animate(host, [{ opacity }, { opacity: 0 }], 140, () => {
      host.hidden = true; backgrounds.hidden = true; host.classList.remove("closing");
    });
  }
  toggle.addEventListener("click", () => host.hidden || host.inert ? open() : close());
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
    open, close, update, handleVoiceResult, ensureSaved,
    theme(config) {
      configuredAccent = config.accent;
      const palette = visualThemes[preferences.theme], t = { ...config, ...palette };
      themeAccent = t.accent;
      if (preferences.accent) t.accent = preferences.accent;
      if (preferences.contrast) t.dim = mixColor(t.background, t.text, .72);
      t.terminal = { ...config.terminal, ...palette?.terminal, cursor: palette || preferences.accent ? t.accent : config.terminal.cursor };
      t.light = colorRGB(t.background).reduce((sum, v, i) => sum + v * [.2126, .7152, .0722][i], 0) > 150;
      t.identities = palette ? [t.error, t.warn, t.ok, t.ansi[6], t.ansi[4], t.ansi[5]] : [];
      t.contrast = preferences.contrast;
      el("accent").value = preferences.accent || themeAccent;
      return t;
    },
    accent(value) {
      if (!value || value.toLowerCase() === configuredAccent.toLowerCase()) return "var(--accent)";
      const rgb = colorRGB(value); if (!rgb) return value;
      const max = Math.max(...rgb), min = Math.min(...rgb), delta = max - min;
      if (delta < 12) return `var(--identity-muted, ${value})`;
      const [r, g, b] = rgb;
      const hue = ((max === r ? (g - b) / delta : max === g ? (b - r) / delta + 2 : (r - g) / delta + 4) * 60 + 360) % 360;
      return `var(--identity-${themeFamilies[Math.round(hue / 60) % 6]}, ${value})`;
    },
    reducedMotion(system) { return preferences.motion === "reduce" || preferences.motion === "system" && !!system; },
    key(event) {
      if (host.hidden || host.inert) return event.target?.closest?.("#settings-toggle") != null;
      if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); close(); return true; }
      if (event.key === "Tab") {
        const controls = [...host.querySelectorAll("button,input,textarea,select,summary,a")].filter(node => !node.disabled && node.tabIndex !== -1 && node.offsetParent !== null && !node.closest("[hidden]"));
        const at = controls.indexOf(document.activeElement);
        if (controls.length && (event.shiftKey && at <= 0 || !event.shiftKey && at === controls.length - 1)) { event.preventDefault(); controls[event.shiftKey ? controls.length - 1 : 0].focus(); }
      }
      if (["ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight"].includes(event.key) && event.target?.closest?.("[data-settings-tab]")) {
        event.preventDefault(); showTab(active === "appearance" ? "voice" : "appearance"); host.querySelector("#settings-tab-" + active).focus();
      }
      return true;
    },
  };
}
