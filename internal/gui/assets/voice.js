// Microphone lifecycle and transcript editing. Go owns interpretation and actions.
export function createVoicePanel({ send, getState }) {
  const panel = document.getElementById("voice-panel");
  const toggle = document.getElementById("voice-toggle");
  panel.hidden = true;
  panel.innerHTML = `
    <header><div><h2>Voice control</h2><p>Speak to your workspace</p></div><button id="voice-close" aria-label="Close voice controls">×</button></header>
    <div class="voice-modes" role="group" aria-label="Voice mode">
      <button data-voice-mode="run" aria-pressed="true">Commands</button>
      <button data-voice-mode="dictate" aria-pressed="false">Dictation</button>
    </div>
    <p id="voice-target"></p>
    <div class="voice-record"><button id="voice-listen" aria-pressed="false">Start listening</button><span id="voice-status" role="status" aria-live="polite">Microphone off</span></div>
    <label class="voice-auto"><input id="voice-auto" type="checkbox"><span id="voice-auto-label">Hands-free: run each spoken command</span></label>
    <label for="voice-transcript">Transcript <span>or type a command</span></label>
    <textarea id="voice-transcript" rows="4" maxlength="32000" placeholder="Select window two"></textarea>
    <div class="voice-actions"><button id="voice-run">Run command</button><button id="voice-submit" hidden>Send + Enter</button><button id="voice-cancel">Cancel</button></div>
    <p id="voice-result" role="status" aria-live="polite"></p>
    <details><summary>Commands & providers</summary>
      <p>“Select window two” · “New session called API” · “New agent codex” · “Prompt: fix the tests” · “Prompt marked: review this” · “Layout grid” · “Show changes” · “Press enter”</p>
      <p>Window numbers refer to tiles in the active session. “Select session two” switches sessions. Say “stop listening” to turn the microphone off.</p>
      <p>Dictation stays pinned to the selected pane. Hands-free dictation inserts text without Enter. Say “command mode” then “send” to submit; say “dictation mode” to switch back.</p>
      <p id="voice-provider"></p><p>Choose any harness and model in the config’s <code>[voice]</code> section. Set <code>controller</code> to its argument array, <code>model</code> to your model, and optionally <code>speech_command</code> to a streaming speech adapter. Restart feather after changing providers.</p>
      <p id="voice-config"></p>
    </details>`;
  const el = (id) => panel.querySelector(`#voice-${id}`);
  let mode = "run", listening = false, listenID = "", requestID = "", serial = 0, busy = false, target = null, returnFocus = null;
  const nextID = () => `voice-${++serial}`;
  const focused = () => getState()?.panes?.find((p) => p.focused);
  const result = (text, error = false) => { el("result").textContent = text; el("result").classList.toggle("error", error); };
  function pin() { const p = focused(); target = p ? { id: p.id, owner: `${p.id}:${p.generation}`, label: `${p.n} · ${p.label}` } : null; }
  function setBusy(value) {
    // Disabling the focused button blurs it to body, where terminal rendering
    // would otherwise steal the keyboard while interpretation is in flight.
    if (value && [el("run"), el("submit")].includes(document.activeElement)) el("transcript").focus();
    busy = value; el("run").disabled = value; el("submit").disabled = value;
  }
  function show() { returnFocus = document.activeElement; panel.hidden = false; toggle.setAttribute("aria-expanded", "true"); pin(); update(getState()); el("transcript").focus(); }
  function stop() {
    listening = false; listenID = ""; requestID = ""; setBusy(false);
    send({ t: "voice", do: "stop", requestId: nextID() });
    el("listen").textContent = "Start listening"; el("listen").setAttribute("aria-pressed", "false");
    toggle.classList.remove("listening"); el("status").textContent = "Microphone off";
  }
  function close() { stop(); panel.hidden = true; toggle.setAttribute("aria-expanded", "false"); returnFocus?.focus?.(); }
  function listen() {
    if (listening) { stop(); return; }
    pin(); listening = true; listenID = nextID();
    el("listen").textContent = "Stop listening"; el("listen").setAttribute("aria-pressed", "true");
    toggle.classList.add("listening"); el("status").textContent = "Starting microphone…";
    send({ t: "voice", do: "listen", requestId: listenID });
  }
  function run(action = mode) {
    const text = el("transcript").value.trim();
    if (busy || !text) return;
    if (action !== "run" && !target) { result("Select an agent pane before dictating.", true); return; }
    requestID = nextID(); setBusy(true); result(action === "run" ? "Interpreting command…" : "Sending dictation…");
    send({ t: "voice", do: action, requestId: requestID, text, ...(action !== "run" ? { id: target.id, owner: target.owner } : {}) });
  }
  function update(s) {
    const p = s?.panes?.find((p) => p.focused);
    el("target").textContent = mode === "run" ? `Command target: ${p ? `${p.n} · ${p.label}` : "active session"}` : `Dictation target: ${target?.label || "select a pane, then reopen Voice"}`;
    if (s?.voice) {
      el("provider").textContent = `Speech: ${s.voice.speech} · Controller: ${s.voice.controller}${s.voice.model ? ` · Model: ${s.voice.model}` : ""}`;
      el("config").textContent = `Config: ${s.voice.config}`;
    }
  }
  function setMode(next, spoken = false) {
    if (!spoken) stop();
    else if (busy) {
      send({ t: "voice", do: "cancel", requestId: nextID() }); requestID = ""; setBusy(false);
    }
    mode = next; pin();
    for (const b of panel.querySelectorAll("[data-voice-mode]")) b.setAttribute("aria-pressed", String(b.dataset.voiceMode === mode));
    el("run").textContent = mode === "run" ? "Run command" : "Insert text";
    el("auto-label").textContent = mode === "run" ? "Hands-free: run each spoken command" : "Hands-free: insert each spoken phrase";
    el("submit").hidden = mode === "run"; el("transcript").value = "";
    el("transcript").placeholder = mode === "run" ? "Select window two" : "Dictate a prompt for this agent";
    if (!spoken) el("auto").checked = false;
    result(spoken ? (mode === "run" ? "Command mode" : "Dictation mode") : ""); update(getState());
  }
  function handleResult(event) {
    if (!event) return;
    if (event.requestId === listenID) {
      if (event.type === "ready") el("status").textContent = "Listening";
      if (event.type === "stopped" || (event.type === "result" && event.error)) { stop(); if (event.error) result(event.error, true); }
      if (event.type === "transcript") {
        const control = event.text.trim().replace(/[.!?]+$/, "").toLowerCase();
        if (control === "stop listening") { stop(); return; }
        if (control === "command mode" || control === "dictation mode") { setMode(control === "command mode" ? "run" : "dictate", true); return; }
        if (busy) { result("A command is still running. Please repeat when it finishes.", true); return; }
        el("transcript").value = event.text;
        if (el("auto").checked) run(); else result("Transcript ready. Edit it or run it.");
      }
    }
    if (event.requestId === requestID && event.type === "result") {
      setBusy(false); requestID = ""; result(event.error || "Done", !!event.error);
    }
  }
  function key(e) {
    if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key.toLowerCase() === "m") {
      e.preventDefault(); e.stopPropagation(); if (!e.repeat) panel.hidden ? show() : listen(); return true;
    }
    if (!panel.hidden && e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); return true; }
    if (e.target?.closest?.("#voice-panel,#voice-toggle")) return true;
    return false;
  }
  toggle.addEventListener("click", () => panel.hidden ? show() : close());
  el("close").addEventListener("click", close);
  el("listen").addEventListener("click", listen);
  el("run").addEventListener("click", () => run());
  el("submit").addEventListener("click", () => run("prompt"));
  el("cancel").addEventListener("click", () => { stop(); result("Cancelled"); });
  for (const button of panel.querySelectorAll("[data-voice-mode]")) button.addEventListener("click", () => {
    setMode(button.dataset.voiceMode);
  });
  window.addEventListener("pagehide", stop);
  return { handleResult, update, key };
}
