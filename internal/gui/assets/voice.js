// Compose locally; only deliver the part not already acknowledged by the agent.
export function createVoicePanel({ send, getState }) {
  const panel = document.getElementById("voice-panel"), toggle = document.getElementById("voice-toggle");
  panel.hidden = true;
  panel.innerHTML = `
    <header><div><h2>Voice control</h2><p>Speak, review, then send</p></div><button id="voice-close" aria-label="Close voice controls">×</button></header>
    <div class="voice-modes" role="group" aria-label="Voice mode"><button data-voice-mode="run" aria-pressed="true">Commands</button><button data-voice-mode="dictate" aria-pressed="false">Dictation</button></div>
    <div class="voice-target-row"><p id="voice-target"></p><button id="voice-retarget" type="button">Use focused pane</button></div>
    <div class="voice-record"><button id="voice-listen" aria-pressed="false">Start listening</button><span id="voice-status" role="status" aria-live="polite">Microphone off</span></div>
    <label class="voice-auto"><input id="voice-auto" type="checkbox"><span id="voice-auto-label">Hands-free: run spoken commands</span></label>
    <label for="voice-transcript" id="voice-transcript-label">Command · speech or typing</label>
    <textarea id="voice-transcript" rows="5" maxlength="32000" placeholder="Select window two"></textarea><p id="voice-draft-state"></p>
    <div class="voice-actions"><button id="voice-run">Run command</button><button id="voice-submit" hidden>Send + Enter</button><button id="voice-clear" type="button">Clear draft</button><button id="voice-cancel">Cancel</button></div>
    <p id="voice-result" role="status" aria-live="polite"></p>
    <details><summary>Commands & providers</summary>
      <p>Try a command:</p><div class="voice-examples"><button type="button" data-voice-example="Select window two">Select window two</button><button type="button" data-voice-example="Show changes">Show changes</button><button type="button" data-voice-example="Prompt: fix the tests">Prompt: fix the tests</button></div>
      <p>“New session called API” · “New agent codex” · “Prompt marked: review this” · “Layout grid” · “Press enter”</p>
      <p>Dictation composes a draft. Insert keeps it in the agent without Enter; Send submits it once. After insertion, edit that text in the agent. Further speech appends. Clear draft starts again without erasing agent text.</p>
      <p>Say “command mode”, “dictation mode”, or “stop listening”. In dictation mode, “send dictation” submits the draft. Closing, Escape, and Cancel stop capture and pending interpretation. Drafts are kept.</p>
      <p id="voice-provider"></p><p>Built-in commands work without a controller. Configure <code>[voice]</code> for natural-language commands: <code>controller</code> is an argument array, <code>model</code> chooses its model. Optional <code>speech_command</code> replaces local speech recognition. Restart after changing providers.</p><p id="voice-config"></p>
    </details>`;
  const elements = new Map();
  const el = id => { if (!elements.has(id)) elements.set(id, panel.querySelector(`#voice-${id}`)); return elements.get(id); };
  const text = (id, value) => { if (el(id).textContent !== value) el(id).textContent = value; };
  const drafts = { run: "", dictate: "" };
  let mode = "run", capture = "off", listenID = "", serial = 0, pending = null;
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
    text("target", mode === "run" ? `Command target: ${p ? `${p.n} · ${p.label}` : "active session"}` : `Dictation target: ${target?.label || "none"}${target && !valid ? " · unavailable; select it again" : ""}`);
    el("retarget").hidden = mode === "run"; el("retarget").disabled = busy || !!inserted || !isTerminal(p);
    el("retarget").title = inserted ? "Submit or clear the inserted draft before changing its target" : "Pin dictation to the focused running terminal";
    el("run").disabled = busy || !drafts[mode].trim() || (mode === "dictate" && (!valid || !drafts.dictate.startsWith(inserted) || drafts.dictate === inserted));
    el("submit").hidden = mode === "run"; el("submit").disabled = busy || !valid || !drafts.dictate.trim() || !drafts.dictate.startsWith(inserted);
    text("submit", inserted && drafts.dictate === inserted ? "Send Enter" : "Send + Enter");
    el("clear").disabled = busy || !drafts[mode]; el("transcript").readOnly = busy && pending.action !== "run";
    text("draft-state", mode === "run" ? "Review before Run. Hands-free runs completed commands automatically." : inserted ? "Inserted in the agent. New speech appends; Send submits without repeating it. Edit inserted text in the agent." : "Draft only · nothing sent. Speech appends here; Insert or Send when ready.");
    text("listen", capture === "off" || capture === "error" ? (capture === "error" ? "Retry microphone" : "Start listening") : "Stop listening");
    el("listen").setAttribute("aria-pressed", String(capture === "starting" || capture === "listening"));
    toggle.classList.toggle("listening", capture === "listening");
    text("status", ({ off: "Microphone off", starting: "Starting microphone…", listening: "Listening", error: "Microphone unavailable" })[capture]);
  }
  function update(s) {
    if (s?.voice) { text("provider", `Speech: ${s.voice.speech} · Controller: ${s.voice.controller}${s.voice.model ? ` · Model: ${s.voice.model}` : ""}`); text("config", `Config: ${s.voice.config}`); }
    if (target && !currentTarget()) autoPaused = true;
    render();
  }
  function show() {
    returnFocus = document.activeElement; panel.hidden = false; toggle.setAttribute("aria-expanded", "true");
    if (!target) pin(); update(getState()); el("transcript").focus();
  }
  function stop() {
    clearTimeout(startupTimer); startupTimer = 0;
    capture = "off"; listenID = ""; autoPaused = true; submitQueued = false;
    // Literal delivery is synchronous in Go. Keep its acknowledgement ledger
    // even if the panel closes between delivery and the result arriving.
    if (pending?.action === "run") pending = null;
    transmit({ t: "voice", do: "stop", requestId: nextID() }); render();
  }
  function close() { stop(); panel.hidden = true; toggle.setAttribute("aria-expanded", "false"); returnFocus?.focus?.(); }
  function listen() {
    if (capture === "starting" || capture === "listening") { stop(); return; }
    capture = "starting"; listenID = nextID(); autoPaused = false; if (!target) pin();
    result("Waiting for speech recognition. Speak when Listening appears."); render();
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
    if ([el("run"), el("submit")].includes(document.activeElement)) el("transcript").focus();
    result(action === "run" ? "Interpreting command… Cancel stops pending interpretation." : action === "dictate" ? "Inserting draft…" : "Submitting draft…"); render();
    transmit({ t: "voice", do: action, requestId: job.id, text: value, ...(action !== "run" ? { id: target.id, owner: target.owner } : {}) }, error => {
      if (pending !== job) return;
      pending = null; autoPaused = true; result(`Could not deliver request: ${error?.message || error}. Check the agent before retrying.`, true); render();
    });
  }
  function setMode(next) {
    remember();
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
    if (listenID && event.requestId === listenID) {
      if (event.type === "ready") { clearTimeout(startupTimer); startupTimer = 0; capture = "listening"; result("Listening. Review your draft before sending."); render(); }
      if (event.type === "stopped" || (event.type === "result" && event.error)) {
        clearTimeout(startupTimer); startupTimer = 0;
        listenID = ""; capture = event.error ? "error" : "off"; result(event.error || "Listening stopped. Draft kept.", !!event.error); render();
      }
      if (event.type === "transcript") {
        if (capture !== "listening") return;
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
          if (pending) { result("A command is still running. Repeat the next command after it finishes.", true); return; }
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
        result(job.action === "dictate" ? "Inserted once · continue dictating, or Send Enter." : job.action === "run" ? "Command completed." : "Sent to the pinned agent.");
      }
      render();
      if (!event.error && submitQueued && !panel.hidden && mode === "dictate") { submitQueued = false; run("prompt"); }
      else if (!event.error) drain();
    }
  }
  function key(e) {
    if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key.toLowerCase() === "m") {
      e.preventDefault(); e.stopPropagation(); if (!e.repeat) panel.hidden ? show() : listen(); return true;
    }
    if (!panel.hidden && e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); return true; }
    return !!e.target?.closest?.("#voice-panel,#voice-toggle");
  }
  toggle.addEventListener("click", () => panel.hidden ? show() : close());
  el("close").addEventListener("click", close); el("listen").addEventListener("click", listen);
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
