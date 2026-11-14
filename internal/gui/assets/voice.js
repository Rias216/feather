// Compose locally; only deliver the part not already acknowledged by the agent.
export function createVoicePanel({ send, getState, openSettings, prepareController, icon = () => "×", animate = (_node, _frames, _duration, done) => done?.() }) {
  const panel = document.getElementById("voice-panel"), toggle = document.getElementById("voice-toggle");
  panel.hidden = true;
  panel.innerHTML = `
    <header class="voice-heading"><div class="voice-agent-icon" aria-hidden="true"><svg viewBox="0 0 20 20"><rect x="7" y="2" width="6" height="10" rx="3"/><path d="M4.5 9.5V10a5.5 5.5 0 0 0 11 0v-.5M10 15.5V18M7 18h6"/></svg></div><div class="voice-heading-copy"><h2>Voice agent</h2><span id="voice-status" role="status" aria-live="polite">Microphone off</span></div><button id="voice-close" type="button" aria-label="Close voice controls" title="Stop and close · Esc">${icon("close")}</button></header>
    <div class="voice-listening-line"><span class="voice-signal" aria-hidden="true"><i></i><i></i><i></i><i></i><i></i></span><span id="voice-caption">Speak to your workspace</span><button id="voice-listen" type="button" aria-pressed="false">Start listening</button></div>
    <div id="voice-live" aria-label="Live speech transcript">Say “select window two”</div>
    <p id="voice-result" role="status" aria-live="polite"></p>
    <div class="voice-actions"><button id="voice-run" type="button">Run command</button><button id="voice-submit" type="button" hidden>Send + Enter</button><button id="voice-cancel" type="button">Stop</button></div>
    <details id="voice-options"><summary>Transcript & controls</summary>
    <div class="voice-modes" role="group" aria-label="Voice mode"><button type="button" data-voice-mode="run" aria-pressed="true">Commands</button><button type="button" data-voice-mode="dictate" aria-pressed="false">Dictation</button></div>
    <div class="voice-target-row"><p id="voice-target"></p><button id="voice-retarget" type="button">Use focused pane</button></div>
    <label class="voice-auto"><input id="voice-auto" type="checkbox"><span id="voice-auto-label">Hands-free: run spoken commands</span></label>
    <label for="voice-transcript" id="voice-transcript-label">Command · speech or typing</label>
    <textarea id="voice-transcript" rows="2" maxlength="32000" placeholder="Select window two"></textarea><p id="voice-draft-state"></p><button id="voice-clear" type="button">Clear draft</button>
    <p class="voice-help">Say “command mode”, “dictation mode” or “stop listening”. Use “prompt marked: …” for Ctrl-selected terminals.</p><p id="voice-config" class="voice-config-path"></p>
    </details><footer class="voice-footer"><span id="voice-provider"></span><button id="voice-settings" type="button" title="Choose controller harness, model and reasoning">Settings ↗</button></footer>`;
  const elements = new Map();
  const el = id => { if (!elements.has(id)) elements.set(id, panel.querySelector(`#voice-${id}`)); return elements.get(id); };
  const text = (id, value) => { if (el(id).textContent !== value) el(id).textContent = value; };
  const drafts = { run: "", dictate: "" };
  let mode = "run", capture = "off", listenID = "", serial = 0, pending = null, partial = "";
  let target = null, inserted = "", returnFocus = null, autoPaused = false, submitQueued = false, startupTimer = 0;
  const nextID = () => `voice-${Date.now()}-${++serial}`;
  const focused = () => getState()?.panes?.find(p => p.focused);
  const isTerminal = p => p && p.kind !== "browser" && !p.exited;
  const currentTarget = () => getState()?.panes?.find(p => p.id === target?.id && `${p.id}:${p.generation}` === target.owner && isTerminal(p));
  const result = (message, error = false) => { text("result", message); el("result").classList.toggle("error", error); };
  function transmit(message, failed = error => result(`Could not send request: ${error?.message || error}`, true)) {
    try { Promise.resolve(send(message)).catch(failed); } catch (error) { failed(error); }
  }
  function remember() { drafts[mode] = el("transcript").value; }
  function pin() {
    const p = focused();
    target = isTerminal(p) ? { id: p.id, owner: `${p.id}:${p.generation}`, label: `${p.n} · ${p.label}` } : null;
  }
  function render() {
    const p = focused(), valid = !!currentTarget(), busy = !!pending;
    const selected = getState()?.panes?.filter(pane => pane.marked).length || 0;
    text("target", mode === "run" ? `Command target: ${p ? `${p.n} · ${p.label}` : "active session"}` : `Dictation target: ${target?.label || "none"}${target && !valid ? " · unavailable; select it again" : ""}`);
    el("retarget").hidden = mode === "run"; el("retarget").disabled = busy || !!inserted || !isTerminal(p);
    el("retarget").title = inserted ? "Submit or clear the inserted draft before changing its target" : "Pin dictation to the focused running terminal";
    el("run").disabled = busy || !drafts[mode].trim() || (mode === "dictate" && (!valid || !drafts.dictate.startsWith(inserted) || drafts.dictate === inserted));
    text("run", pending?.action === "run" ? "Running…" : pending?.action === "dictate" ? "Inserting…" : mode === "run" ? "Run command" : "Insert text");
    el("submit").hidden = mode === "run"; el("submit").disabled = busy || !valid || !drafts.dictate.trim() || !drafts.dictate.startsWith(inserted);
    text("submit", ["prompt", "enter"].includes(pending?.action) ? "Sending…" : inserted && drafts.dictate === inserted ? "Send Enter" : "Send + Enter");
    el("clear").disabled = busy || !drafts[mode]; el("transcript").readOnly = busy && pending.action !== "run";
    text("draft-state", mode === "run" ? "Review before Run. Hands-free runs completed commands automatically." : inserted ? "Inserted in the agent. New speech appends; Send submits without repeating it. Edit inserted text in the agent." : "Draft only · nothing sent. Speech appends here; Insert or Send when ready.");
    text("listen", capture === "off" || capture === "error" ? (capture === "error" ? "Retry microphone" : "Start listening") : "Stop listening");
    el("listen").setAttribute("aria-pressed", String(["starting", "preparing", "listening"].includes(capture)));
    toggle.classList.toggle("listening", capture === "listening");
    panel.dataset.capture = capture;
    text("caption", pending ? "Working on your command" : partial ? "Hearing you live" : mode === "dictate" ? "Dictate a prompt" : selected > 1 ? `${selected} terminals selected` : "Speak to your workspace");
    text("live", partial || drafts[mode] || (mode === "run" ? 'Say “select window two”' : "Your words will appear here…"));
    el("live").classList.toggle("partial", !!partial);
    el("live").classList.toggle("empty", !partial && !drafts[mode]);
    text("status", ({ off: "Microphone off", starting: "Starting microphone…", preparing: "Preparing speech model…", listening: "Listening", error: "Microphone unavailable" })[capture]);
  }
  function update(s) {
    if (s?.voice) { text("provider", `${s.voice.controller}${s.voice.model ? ` · ${s.voice.model}` : ""}${s.voice.reasoning ? ` · ${s.voice.reasoning}` : ""}`); text("config", `Settings: ${s.voice.config}`); }
    if (target && !currentTarget()) autoPaused = true;
    render();
  }
  function show() {
    const opacity = panel.hidden ? 0 : getComputedStyle(panel).opacity;
    returnFocus = document.activeElement; panel.hidden = false; panel.inert = false; panel.classList.remove("closing");
    toggle.setAttribute("aria-expanded", "true");
    animate(panel, [{ opacity }, { opacity: 1 }], 180);
    if (!target) pin(); update(getState()); el("listen").focus(); listen();
  }
  function stop() {
    clearTimeout(startupTimer); startupTimer = 0;
    capture = "off"; listenID = ""; partial = ""; autoPaused = true; submitQueued = false;
    // Literal delivery is synchronous in Go. Keep its acknowledgement ledger
    // even if the panel closes between delivery and the result arriving.
    if (pending?.action === "run") pending = null;
    transmit({ t: "voice", do: "stop", requestId: nextID() }); render();
  }
  function close() {
    if (panel.hidden || panel.inert) return;
    const opacity = getComputedStyle(panel).opacity;
    stop(); panel.inert = true; panel.classList.add("closing");
    toggle.setAttribute("aria-expanded", "false"); returnFocus?.focus?.();
    animate(panel, [{ opacity }, { opacity: 0 }], 140, () => { panel.hidden = true; panel.classList.remove("closing"); });
  }
  function listen() {
    if (["starting", "preparing", "listening"].includes(capture)) { stop(); return; }
    capture = "starting"; listenID = nextID(); autoPaused = false; if (!target) pin();
    partial = ""; result("Opening your microphone…"); render();
    const id = listenID;
    startupTimer = setTimeout(() => {
      if (listenID !== id || capture !== "starting") return;
      stop(); capture = "error"; result("Speech recognition did not start. Check microphone access and provider settings, then Retry microphone.", true); render();
    }, 22000);
    transmit({ t: "voice", do: "listen", requestId: id }, error => {
      if (listenID !== id) return;
      clearTimeout(startupTimer); startupTimer = 0;
      listenID = ""; capture = "error"; result(`Microphone could not start: ${error?.message || error}`, true); render();
    });
  }
  function run(action = mode) {
    remember(); if (pending) return;
    let value = drafts[mode];
    if (action !== "run") {
      value = drafts.dictate;
      if (!currentTarget()) { result("Select a running terminal, then choose Use focused pane.", true); render(); return; }
      if (!value.startsWith(inserted)) { result("The inserted part changed. Edit it in the agent, or clear this draft.", true); return; }
      value = value.slice(inserted.length);
      if (action === "prompt" && !value && inserted) action = "enter";
    }
    if (action !== "enter" && !value.trim()) return;
    if (action !== "run") autoPaused = false;
    const focus = focused();
    const job = { id: nextID(), action, value, draft: drafts.dictate, owner: target?.owner, commandOwner: focus ? `${focus.id}:${focus.generation}` : "" };
    pending = job;
    if ([el("run"), el("submit")].includes(document.activeElement)) el("listen").focus();
    result(action === "run" ? "Interpreting command… Cancel stops pending interpretation." : action === "dictate" ? "Inserting draft…" : "Submitting draft…"); render();
    const failed = error => {
      if (pending !== job) return;
      pending = null; autoPaused = true; result(`Could not deliver request: ${error?.message || error}. Check the agent before retrying.`, true); render();
    };
    const deliver = () => {
      if (pending !== job) return;
      job.preparing = false;
      transmit({ t: "voice", do: action, requestId: job.id, text: value, ...(action !== "run" ? { id: target.id, owner: target.owner } : {}) }, failed);
    };
    try {
      job.preparing = action === "run";
      const ready = action === "run" ? prepareController?.() : null;
      if (ready?.then) { result("Applying your controller selection…"); ready.then(deliver, failed); }
      else deliver();
    } catch (error) { failed(error); }
  }
  function setMode(next) {
    remember();
    partial = "";
    submitQueued = false;
    if (pending?.action === "run") { transmit({ t: "voice", do: "cancel", requestId: nextID() }); pending = null; }
    mode = next; if (mode === "dictate" && !target) pin();
    for (const b of panel.querySelectorAll("[data-voice-mode]")) b.setAttribute("aria-pressed", String(b.dataset.voiceMode === mode));
    text("run", mode === "run" ? "Run command" : "Insert text");
    text("auto-label", mode === "run" ? "Hands-free: run spoken commands" : "Hands-free: insert draft without Enter");
    text("transcript-label", mode === "run" ? "Command · speech or typing" : "Dictation draft · speech or typing");
    el("transcript").value = drafts[mode]; el("transcript").placeholder = mode === "run" ? "Select window two" : "Say a prompt; each phrase is added to this draft";
    result(mode === "run" ? "Command mode" : "Dictation mode · review before sending"); render();
  }
  function appendPhrase(phrase) {
    phrase = phrase.trim(); if (!phrase) return;
    const punctuation = { comma: ",", period: ".", "full stop": ".", "question mark": "?", "exclamation mark": "!", "new line": "\n", "new paragraph": "\n\n" };
    phrase = punctuation[phrase.toLowerCase()] ?? phrase;
    const old = drafts.dictate, separator = old && !/\s$/.test(old) && !/^[,.;:!?\n)}\]]/.test(phrase) ? " " : "";
    const next = old + separator + phrase;
    if (next.length > 32000) { autoPaused = true; result("Draft limit reached. Send or clear the draft before continuing.", true); return; }
    drafts.dictate = next; if (mode === "dictate") el("transcript").value = next;
  }
  function drain() {
    if (!panel.hidden && mode === "dictate" && el("auto").checked && !autoPaused && !pending && currentTarget() && drafts.dictate !== inserted) run("dictate");
  }
  function handleResult(event) {
    if (!event) return;
    if (pending && event.requestId === pending.id && event.type === "working") { result(event.text || "Interpreting command…"); return; }
    if (event.type === "reset") {
      const waiting = pending?.preparing ? pending : null;
      stop(); pending = waiting;
      result(waiting ? "Applying your controller selection…" : "Controller updated. Click Start listening to continue."); render(); return;
    }
    if (listenID && event.requestId === listenID) {
      if (event.type === "preparing" && capture !== "listening") {
        clearTimeout(startupTimer); startupTimer = 0; capture = "preparing";
        result(event.text || "Preparing local speech recognition…"); render();
      }
      if (event.type === "ready") { clearTimeout(startupTimer); startupTimer = 0; capture = "listening"; result("Listening. Your words appear here as you speak."); render(); }
      if (event.type === "stopped" || (event.type === "result" && event.error)) {
        clearTimeout(startupTimer); startupTimer = 0;
        listenID = ""; partial = ""; capture = event.error ? "error" : "off"; result(event.error || "Listening stopped. Draft kept.", !!event.error); render();
      }
      if (event.type === "partial" && capture === "listening") { partial = String(event.text || "").slice(0, 32000); render(); }
      if (event.type === "transcript") {
        if (capture !== "listening") return;
        partial = "";
        const phrase = String(event.text || "").trim(), control = phrase.replace(/[.!?]+$/, "").toLowerCase();
        if (control === "stop listening") { stop(); result("Listening stopped. Draft kept."); return; }
        if (control === "command mode" || control === "dictation mode") { setMode(control === "command mode" ? "run" : "dictate"); return; }
        if (mode === "dictate") {
          if (control === "send dictation") {
            if (pending && pending.action !== "run") { submitQueued = true; result("Will send the draft after the current insertion finishes."); }
            else run("prompt");
            return;
          }
          remember(); appendPhrase(phrase); render(); drain(); if (!pending) result("Draft updated. Review, insert, or send it.");
        } else {
          if (pending) { result("A command is still running. Repeat the next command after it finishes.", true); render(); return; }
          drafts.run = phrase; el("transcript").value = phrase; render();
          if (el("auto").checked) run(); else result("Command ready. Review it, then Run.");
        }
      }
    }
    if (pending && event.requestId === pending.id && event.type === "result") {
      const job = pending; pending = null;
      if (event.error) { autoPaused = true; submitQueued = false; result(event.error, true); }
      else {
        if (job.action === "run" && /^(send|press enter)[.!?]*$/i.test(job.value.trim()) && inserted && job.commandOwner === target?.owner) {
          // The normal command-mode Enter path can submit inserted dictation
          // too. Retire that prefix so returning to Dictation starts fresh.
          drafts.dictate = drafts.dictate.slice(inserted.length).trimStart(); inserted = "";
          if (mode === "dictate") el("transcript").value = drafts.dictate;
        }
        if (job.action === "dictate" && job.owner === target?.owner) inserted = job.draft;
        if ((job.action === "prompt" || job.action === "enter") && job.owner === target?.owner) {
          drafts.dictate = drafts.dictate.startsWith(job.draft) ? drafts.dictate.slice(job.draft.length).trimStart() : drafts.dictate;
          inserted = ""; if (mode === "dictate") el("transcript").value = drafts.dictate;
        }
        result(job.action === "dictate" ? "Inserted once · continue dictating, or Send Enter." : job.action === "run" ? event.text || "Command completed." : "Sent to the pinned agent.");
      }
      render();
      if (!event.error && submitQueued && !panel.hidden && mode === "dictate") { submitQueued = false; run("prompt"); }
      else if (!event.error) drain();
    }
  }
  function key(e) {
    if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key.toLowerCase() === "m") {
      e.preventDefault(); e.stopPropagation(); if (!e.repeat) panel.hidden || panel.inert ? show() : listen(); return true;
    }
    if (!panel.hidden && !panel.inert && e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); return true; }
    return !!e.target?.closest?.("#voice-panel,#voice-toggle");
  }
  toggle.addEventListener("click", () => panel.hidden || panel.inert ? show() : close());
  el("close").addEventListener("click", close); el("listen").addEventListener("click", listen);
  el("settings").addEventListener("click", () => { close(); openSettings?.(); });
  el("run").addEventListener("click", () => run()); el("submit").addEventListener("click", () => run("prompt"));
  el("cancel").addEventListener("click", () => { stop(); result("Cancelled. Draft kept; inserted agent text is unchanged."); });
  el("retarget").addEventListener("click", () => { if (pending || inserted) return; pin(); autoPaused = true; result("Target selected. Review the draft before inserting."); render(); });
  el("clear").addEventListener("click", () => {
    if (pending) return;
    drafts[mode] = ""; el("transcript").value = ""; if (mode === "dictate") inserted = "";
    autoPaused = true; result("Draft cleared. Text already inserted stays in the agent."); render();
  });
  el("transcript").addEventListener("input", () => {
    if (mode === "dictate" && inserted && !el("transcript").value.startsWith(inserted)) {
      el("transcript").value = drafts.dictate; result("That text is already in the agent. Edit it there, or clear the draft to start again.", true);
    } else { remember(); autoPaused = true; }
    render();
  });
  el("auto").addEventListener("change", () => { autoPaused = false; render(); });
  for (const button of panel.querySelectorAll("[data-voice-mode]")) button.addEventListener("click", () => setMode(button.dataset.voiceMode));
  for (const button of panel.querySelectorAll("[data-voice-example]")) button.addEventListener("click", () => {
    setMode("run"); drafts.run = button.dataset.voiceExample; el("transcript").value = drafts.run; render(); el("transcript").focus();
  });
  window.addEventListener("pagehide", stop); render();
  return { handleResult, update, key };
}
