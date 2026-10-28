const assert = require("node:assert/strict");
const { runtime, pane, state } = require("./frontend_runtime.cjs");
const byID = (app, id) => app.document.getElementById(id);
const click = (app, id) => app.dispatch(byID(app, id), "click");
const requests = (app, action) => app.sent.filter(m => m.t === "voice" && (!action || m.do === action));
const last = (app, action) => requests(app, action).at(-1);
const reply = (app, request, error = "") => app.emit("feather:voice", { requestId: request.requestId, type: "result", error });
const mode = (app, next) => app.dispatch(byID(app, "voice-panel").querySelectorAll("[data-voice-mode]").find(b => b.dataset.voiceMode === next), "click");
const type = (app, value) => { byID(app, "voice-transcript").value = value; app.dispatch(byID(app, "voice-transcript"), "input"); };
function setup() { const app = runtime(); app.apply(state([pane(1), pane(2)])); click(app, "voice-toggle"); mode(app, "dictate"); return app; }
function listen(app, ready = true) {
  if (byID(app, "voice-listen").getAttribute("aria-pressed") !== "true") click(app, "voice-listen");
  const request = last(app, "listen");
  if (ready) app.emit("feather:voice", { requestId: request.requestId, type: "ready" });
  return request;
}
const phrase = (app, request, text) => app.emit("feather:voice", { requestId: request.requestId, type: "transcript", text });
function test(name, fn) { fn(); console.log(`PASS ${name}`); }

test("dictation composes multiple phrases locally with punctuation", () => {
  const app = setup(), mic = listen(app);
  phrase(app, mic, "fix the tests"); phrase(app, mic, "and update docs"); phrase(app, mic, "comma"); phrase(app, mic, "please");
  assert.equal(byID(app, "voice-transcript").value, "fix the tests and update docs, please");
  assert.equal(requests(app, "dictate").length, 0); assert.equal(requests(app, "prompt").length, 0);
  click(app, "voice-submit"); assert.equal(last(app, "prompt").text, "fix the tests and update docs, please");
  reply(app, last(app, "prompt")); assert.equal(byID(app, "voice-transcript").value, "");
});

test("insert acknowledgement makes Send Enter-only and repeated actions inert", () => {
  const app = setup(); type(app, "hello"); click(app, "voice-run"); const insert = last(app, "dictate");
  reply(app, insert); click(app, "voice-submit");
  assert.equal(last(app).do, "enter"); assert.equal(last(app).text, "");
  reply(app, last(app)); click(app, "voice-submit"); click(app, "voice-run");
  assert.equal(requests(app, "dictate").length, 1); assert.equal(requests(app, "enter").length, 1); assert.equal(requests(app, "prompt").length, 0);
  reply(app, insert); assert.equal(byID(app, "voice-transcript").value, "", "late result restored delivered draft");
});

test("hands-free serializes appended phrases and sends only uninserted suffix", () => {
  const app = setup(); byID(app, "voice-auto").checked = true; const mic = listen(app);
  phrase(app, mic, "fix the tests"); const first = last(app, "dictate");
  phrase(app, mic, "and update docs"); assert.equal(requests(app, "dictate").length, 1);
  assert.equal(byID(app, "voice-transcript").value, "fix the tests and update docs");
  reply(app, first); const second = last(app, "dictate");
  assert.equal(second.text, " and update docs"); assert.equal(second.owner, first.owner);
  phrase(app, mic, "send dictation"); assert.equal(requests(app, "enter").length, 0);
  reply(app, second); assert.equal(last(app).do, "enter");
  reply(app, last(app)); assert.equal(byID(app, "voice-transcript").value, "");
});

test("drafts survive mode switches, microphone stops and panel reopen", () => {
  const app = setup(), mic = listen(app); phrase(app, mic, "unfinished prompt");
  phrase(app, mic, "command mode"); type(app, "show changes"); mode(app, "dictate");
  assert.equal(byID(app, "voice-transcript").value, "unfinished prompt");
  click(app, "voice-listen"); click(app, "voice-close"); click(app, "voice-toggle");
  assert.equal(byID(app, "voice-transcript").value, "unfinished prompt");
  mode(app, "run"); assert.equal(byID(app, "voice-transcript").value, "show changes");
});

test("target stays pinned until explicit retarget and invalid targets block delivery", () => {
  const app = setup(); const next = state([pane(1), pane(2)]); next.panes[0].focused = false; next.panes[1].focused = true;
  app.apply(next); type(app, "target one"); click(app, "voice-run");
  assert.equal(last(app, "dictate").owner, "1:1"); reply(app, last(app));
  assert.equal(byID(app, "voice-retarget").disabled, true);
  click(app, "voice-clear"); click(app, "voice-retarget"); type(app, "target two"); click(app, "voice-run");
  assert.equal(last(app, "dictate").owner, "2:1"); reply(app, last(app)); click(app, "voice-clear");
  const restarted = pane(2, 2); restarted.focused = true;
  app.apply(state([restarted])); type(app, "after restart"); const before = requests(app).length;
  click(app, "voice-run"); assert.equal(requests(app).length, before);
  click(app, "voice-retarget"); click(app, "voice-run"); assert.equal(last(app, "dictate").owner, "2:2");
});

test("session switch never redirects pending dictation or queued speech", () => {
  const app = setup(); byID(app, "voice-auto").checked = true; const mic = listen(app);
  phrase(app, mic, "original"); const first = last(app, "dictate");
  app.apply(state([pane(3)])); phrase(app, mic, "more text"); reply(app, first);
  assert.equal(requests(app, "dictate").length, 1); assert.equal(byID(app, "voice-submit").disabled, true);
  assert.match(byID(app, "voice-target").textContent, /unavailable/);
});

test("inserted prefix cannot be edited into a duplicate paste", () => {
  const app = setup(); type(app, "hello"); click(app, "voice-run"); reply(app, last(app));
  type(app, "HELLO"); assert.equal(byID(app, "voice-transcript").value, "hello"); assert.match(byID(app, "voice-result").textContent, /already in the agent/);
  type(app, "hello world"); click(app, "voice-submit"); assert.equal(last(app, "prompt").text, " world");
  reply(app, last(app)); assert.equal(byID(app, "voice-transcript").value, "");
});

test("microphone timeout, retry, stop and stale callbacks preserve draft", () => {
  const app = setup(); type(app, "kept"); const first = listen(app, false);
  phrase(app, first, "too early"); assert.equal(byID(app, "voice-transcript").value, "kept");
  app.advance(22000); assert.equal(byID(app, "voice-status").textContent, "Microphone unavailable");
  const second = listen(app); app.emit("feather:voice", { requestId: first.requestId, type: "ready" });
  phrase(app, first, "stale"); phrase(app, second, "fresh"); assert.equal(byID(app, "voice-transcript").value, "kept fresh");
  click(app, "voice-cancel"); phrase(app, second, "late"); assert.equal(byID(app, "voice-status").textContent, "Microphone off");
  assert.equal(byID(app, "voice-transcript").value, "kept fresh");
});

test("cancelling an interpretation ignores its eventual completion", () => {
  const app = setup(); mode(app, "run"); type(app, "layout grid"); click(app, "voice-run"); const command = last(app, "run");
  click(app, "voice-cancel"); const message = byID(app, "voice-result").textContent;
  reply(app, command); assert.equal(byID(app, "voice-result").textContent, message); assert.equal(byID(app, "voice-run").disabled, false);
});

test("closing during insertion retains its acknowledgement without draining more speech", () => {
  const app = setup(); byID(app, "voice-auto").checked = true; const mic = listen(app);
  phrase(app, mic, "first"); const insert = last(app, "dictate"); phrase(app, mic, "second");
  click(app, "voice-close"); reply(app, insert); assert.equal(requests(app, "dictate").length, 1);
  click(app, "voice-toggle"); click(app, "voice-submit"); assert.equal(last(app).do, "prompt"); assert.equal(last(app).text, " second");
});

test("provider failure keeps the draft and retry ignores old provider errors", () => {
  const app = setup(); type(app, "saved draft"); const first = listen(app);
  app.emit("feather:voice", { requestId: first.requestId, type: "stopped", error: "Microphone access denied" });
  assert.equal(byID(app, "voice-listen").textContent, "Retry microphone"); assert.match(byID(app, "voice-result").textContent, /access denied/);
  const second = listen(app);
  app.emit("feather:voice", { requestId: first.requestId, type: "stopped", error: "old error" });
  assert.equal(byID(app, "voice-status").textContent, "Listening");
  phrase(app, second, "more"); assert.equal(byID(app, "voice-transcript").value, "saved draft more");
});

test("command-mode send retires an inserted draft for the same pane", () => {
  const app = setup(); type(app, "hello"); click(app, "voice-run"); reply(app, last(app));
  mode(app, "run"); type(app, "send"); click(app, "voice-run"); reply(app, last(app)); mode(app, "dictate");
  assert.equal(byID(app, "voice-transcript").value, ""); type(app, "next prompt"); click(app, "voice-run");
  assert.equal(last(app).text, "next prompt");
});

test("one microphone click starts capture and partial words never execute", () => {
  const app = runtime(); app.apply(state()); click(app, "voice-toggle");
  assert.equal(requests(app, "listen").length, 1);
  const mic = last(app, "listen");
  app.emit("feather:voice", { requestId: mic.requestId, type: "partial", text: "too early" });
  assert.doesNotMatch(byID(app, "voice-live").textContent, /too early/);
  app.emit("feather:voice", { requestId: mic.requestId, type: "ready" });
  byID(app, "voice-auto").checked = true;
  app.emit("feather:voice", { requestId: mic.requestId, type: "partial", text: "select window" });
  assert.equal(byID(app, "voice-live").textContent, "select window");
  assert.equal(byID(app, "voice-transcript").value, ""); assert.equal(requests(app, "run").length, 0);
  phrase(app, mic, "select window two"); assert.equal(last(app, "run").text, "select window two");
  click(app, "voice-close");
  app.emit("feather:voice", { requestId: mic.requestId, type: "partial", text: "late words" });
  assert.doesNotMatch(byID(app, "voice-live").textContent, /late words/);
});

test("first-use model setup shows progress, survives the microphone timeout and remains cancellable", () => {
  const app = runtime(); app.apply(state()); click(app, "voice-toggle"); const mic = last(app, "listen");
  app.emit("feather:voice", { requestId: mic.requestId, type: "preparing", text: "Downloading speech model · 42%" });
  app.advance(30000);
  assert.equal(byID(app, "voice-status").textContent, "Preparing speech model…");
  assert.match(byID(app, "voice-result").textContent, /42%/);
  click(app, "voice-listen"); assert.equal(byID(app, "voice-status").textContent, "Microphone off");
  app.emit("feather:voice", { requestId: mic.requestId, type: "ready" });
  assert.equal(byID(app, "voice-status").textContent, "Microphone off");
});

test("controller settings save explicit argv and model and keep edits during workspace updates", () => {
  const app = runtime(), snapshot = state();
  snapshot.voice = { settings: { harness: "builtin", controller: [], speechCommand: [] }, speech: "Windows speech", controller: "Feather built-in" };
  app.apply(snapshot); click(app, "settings-toggle"); byID(app, "settings-tab-voice").click();
  assert.equal(byID(app, "settings-appearance").hidden, true); assert.equal(byID(app, "background-panel").hidden, true);
  const form = byID(app, "voice-settings-form");
  byID(app, "controller-harness").value = "custom"; app.dispatch(form, "change");
  byID(app, "controller-command").value = '["voice-harness","--model","{model}"]';
  byID(app, "controller-model").value = "chosen-model"; app.dispatch(form, "input"); app.apply(snapshot);
  assert.equal(byID(app, "controller-model").value, "chosen-model");
  app.dispatch(form, "submit", { preventDefault() {} }); const save = last(app, "configure");
  assert.equal(save.voiceSettings.model, "chosen-model"); assert.equal(save.voiceSettings.controller[0], "voice-harness");
  app.emit("feather:voice", { requestId: save.requestId, type: "configured", error: "disk full" });
  assert.match(byID(app, "controller-save-status").textContent, /disk full/); assert.equal(byID(app, "controller-save").disabled, false);
  assert.equal(byID(app, "controller-model").value, "chosen-model");
  byID(app, "controller-command").value = '"invalid"'; app.dispatch(form, "submit", { preventDefault() {} });
  assert.equal(requests(app, "configure").length, 1); assert.match(byID(app, "controller-save-status").textContent, /JSON array/);
});

test("OpenCode model and reasoning selection saves without changing speech", () => {
  const app = runtime(), snapshot = state();
  snapshot.voice = { settings: { harness: "opencode", controller: [], speechCommand: [], speechModel: "moonshine-small", vocabulary: ["Siobhan"] }, controller: "OpenCode", model: "opencode/nemotron-3.5-lightning-free", speech: "Moonshine Small" };
  app.apply(snapshot); click(app, "settings-toggle"); byID(app, "settings-tab-voice").click();
  const query = last(app, "models"); assert.ok(query);
  assert.equal(query.harness, "opencode");
  app.emit("feather:voice", { requestId: query.requestId, type: "models", models: [{ id: "opencode/beam-free", name: "Beam", free: true, reasoning: ["low", "high"] }, { id: "opencode/nemotron-3.5-lightning-free", free: true, reasoning: [] }, { id: "provider/paid", reasoning: ["high"] }], error: "" });
  assert.equal(byID(app, "controller-reasoning").disabled, true, "default model has no adjustable variants");
  const picker = byID(app, "controller-model-picker");
  assert.ok(!picker.children.some(option => option.value === "provider/paid"));
  byID(app, "controller-free-only").checked = false; app.dispatch(byID(app, "controller-free-only"), "change");
  assert.ok(picker.children.some(option => option.value === "provider/paid"));
  picker.value = "opencode/beam-free"; app.dispatch(picker, "change");
  const reasoning = byID(app, "controller-reasoning"); assert.equal(reasoning.disabled, false);
  reasoning.value = "high"; app.dispatch(reasoning, "change");
  assert.equal(byID(app, "controller-model").value, "opencode/beam-free");
  app.dispatch(byID(app, "voice-settings-form"), "submit", { preventDefault() {} });
  const saved = last(app, "configure").voiceSettings;
  assert.equal(saved.harness, "opencode"); assert.equal(saved.model, "opencode/beam-free"); assert.equal(saved.reasoning, "high"); assert.equal(saved.speechModel, "moonshine-small"); assert.equal(saved.vocabulary[0], "Siobhan");
});

test("OpenCode catalog timeouts allow a retry and ignore stale replies", () => {
  const app = runtime(); app.apply(state()); click(app, "settings-toggle"); byID(app, "settings-tab-voice").click();
  const query = last(app, "models"); app.advance(22000);
  assert.equal(byID(app, "controller-refresh-models").disabled, false);
  assert.match(byID(app, "controller-models-status").textContent, /timed out/);
  app.emit("feather:voice", { requestId: query.requestId, type: "models", models: ["opencode/old-free"], error: "" });
  assert.match(byID(app, "controller-models-status").textContent, /timed out/);
});

test("every harness has model and reasoning choices and switching preserves its draft", () => {
  const app = runtime(), snapshot = state();
  snapshot.voice = { settings: { harness: "opencode", model: "opencode/voice-free", reasoning: "high" }, controller: "OpenCode", model: "opencode/voice-free" };
  app.apply(snapshot); click(app, "settings-toggle"); byID(app, "settings-tab-voice").click();
  const oldQuery = last(app, "models"), form = byID(app, "voice-settings-form");
  const harness = value => { const input = byID(app, "controller-harness"); input.value = value; app.dispatch(form, "change", { target: input }); };
  const model = value => { const input = byID(app, "controller-model-picker"); input.value = value; app.dispatch(input, "change"); };
  const effort = value => { const input = byID(app, "controller-reasoning"); input.value = value; app.dispatch(input, "change"); };
  harness("codex"); const codexQuery = last(app, "models"); assert.equal(codexQuery.harness, "codex");
  app.emit("feather:voice", { requestId: oldQuery.requestId, type: "models", models: [{ id: "opencode/stale-free", reasoning: [] }] });
  assert.ok(!byID(app, "controller-model-picker").children.some(option => option.value === "opencode/stale-free"));
  app.emit("feather:voice", { requestId: codexQuery.requestId, type: "models", defaultModel: "codex-choice", models: [{ id: "codex-choice", reasoning: ["low", "high", "xhigh"] }] });
  assert.ok(!byID(app, "controller-reasoning").children.some(option => option.value === "max"), "default uses its model-specific effort list");
  model("codex-choice"); effort("xhigh");
  app.dispatch(form, "submit", { preventDefault() {} }); let save = last(app, "configure");
  assert.equal(save.voiceSettings.model, "codex-choice"); assert.equal(save.voiceSettings.reasoning, "xhigh");
  app.emit("feather:voice", { requestId: save.requestId, type: "configured" });
  harness("claude"); const claudeQuery = last(app, "models"); assert.equal(claudeQuery.harness, "claude");
  app.emit("feather:voice", { requestId: claudeQuery.requestId, type: "models", models: [{ id: "opus", reasoning: ["low", "medium", "high", "xhigh", "max"] }] });
  model("opus"); effort("max"); app.dispatch(form, "submit", { preventDefault() {} }); save = last(app, "configure");
  assert.equal(save.voiceSettings.harness, "claude"); assert.equal(save.voiceSettings.model, "opus"); assert.equal(save.voiceSettings.reasoning, "max");
  app.emit("feather:voice", { requestId: save.requestId, type: "configured" });
  harness("custom"); model("__custom__"); byID(app, "controller-model").value = "local/model";
  byID(app, "controller-command").value = '["adapter","--model","{model}","--effort","{reasoning}"]';
  effort("__custom__"); assert.equal(byID(app, "controller-reasoning-manual").hidden, false);
  byID(app, "controller-reasoning-custom").value = "budget-4096";
  app.dispatch(form, "submit", { preventDefault() {} }); save = last(app, "configure");
  assert.equal(save.voiceSettings.model, "local/model"); assert.equal(save.voiceSettings.reasoning, "budget-4096");
  app.emit("feather:voice", { requestId: save.requestId, type: "configured" });
  harness("codex"); assert.equal(byID(app, "controller-model").value, "codex-choice"); assert.equal(byID(app, "controller-reasoning").value, "xhigh");
  harness("opencode"); assert.equal(byID(app, "controller-model").value, "opencode/voice-free"); assert.equal(byID(app, "controller-reasoning-custom").value, "high");
});

test("model changes clear unsupported reasoning and catalog refreshes preserve edits", () => {
  const app = runtime(), snapshot = state();
  snapshot.voice = { settings: { harness: "codex", model: "deep", reasoning: "xhigh" }, controller: "Codex", model: "deep" };
  app.apply(snapshot); click(app, "settings-toggle"); byID(app, "settings-tab-voice").click();
  const models = [{ id: "deep", reasoning: ["low", "xhigh"] }, { id: "quick", reasoning: ["low", "high"] }];
  app.emit("feather:voice", { requestId: last(app, "models").requestId, type: "models", models });
  assert.equal(byID(app, "controller-reasoning").value, "xhigh");
  const picker = byID(app, "controller-model-picker"); picker.value = "quick"; app.dispatch(picker, "change");
  assert.equal(byID(app, "controller-reasoning").value, "");
  const reasoning = byID(app, "controller-reasoning"); reasoning.value = "high"; app.dispatch(reasoning, "change");
  click(app, "controller-refresh-models"); const query = last(app, "models");
  app.apply(snapshot); assert.equal(byID(app, "controller-model").value, "quick");
  app.emit("feather:voice", { requestId: query.requestId, type: "models", models });
  assert.equal(byID(app, "controller-model").value, "quick"); assert.equal(reasoning.value, "high");
});

test("existing OpenCode model variants migrate into the reasoning field", () => {
  const app = runtime(), snapshot = state();
  snapshot.voice = { settings: { harness: "opencode", model: "provider/model#thinking" }, controller: "OpenCode" };
  app.apply(snapshot); click(app, "settings-toggle"); byID(app, "settings-tab-voice").click();
  assert.equal(byID(app, "controller-model").value, "provider/model");
  assert.equal(byID(app, "controller-reasoning-custom").value, "thinking");
  app.dispatch(byID(app, "voice-settings-form"), "submit", { preventDefault() {} });
  assert.equal(last(app, "configure").voiceSettings.model, "provider/model"); assert.equal(last(app, "configure").voiceSettings.reasoning, "thinking");
});

test("full terminal headers support Ctrl selection without starting a drag or leaking mouse input", () => {
  const app = runtime(); app.apply(state([pane(1), pane(2)]));
  const header = app.panes.get(2).title;
  app.sent.length = 0;
  app.dispatch(byID(app, "cards"), "pointerdown", { target: header, button: 0, ctrlKey: true, preventDefault() {} });
  assert.equal(app.sent.length, 1); assert.equal(app.sent[0].t, "select"); assert.equal(app.sent[0].id, 2); assert.equal(app.sent[0].ctrl, true);
  app.dispatchWindow("pointermove", { clientX: 300, clientY: 300, preventDefault() {} });
  assert.equal(app.document.body.classList.contains("dragging"), false);
  app.dispatch(byID(app, "cards"), "mousedown", { target: header, button: 0 }); assert.equal(app.sent.length, 1);
  app.dispatch(byID(app, "cards"), "click", { target: header, detail: 1 }); assert.equal(app.sent.length, 1, "physical click toggled twice");
  header.click(); assert.equal(app.sent.length, 2, "accessibility activation did not select the header");
  app.sent.length = 0;
  app.dispatch(app.document, "keydown", { target: header, key: "Enter", ctrlKey: true, preventDefault() {}, stopPropagation() {} });
  assert.equal(app.sent.length, 1); assert.equal(app.sent[0].t, "select"); assert.equal(app.sent[0].ctrl, true);
});
