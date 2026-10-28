const assert = require("node:assert/strict");
const { runtime, state } = require("./frontend_runtime.cjs");
const byID = (app, id) => app.document.getElementById(id);
const field = (app, name) => byID(app, `controller-${name}`);
const last = (app, action) => app.sent.filter(message => message.t === "voice" && message.do === action).at(-1);
const count = (app, action) => app.sent.filter(message => message.t === "voice" && message.do === action).length;
function change(app, name, value, event = "change") {
  const input = field(app, name);
  if (name === "free-only") input.checked = value; else input.value = value;
  app.dispatch(input, event, { target: input });
  app.dispatch(byID(app, "voice-settings-form"), event, { target: input });
}
function snapshot(settings) {
  return { ...state(), voice: { settings, controller: settings.harness, model: settings.model || "" } };
}
function setup(settings = { harness: "codex", model: "deep", reasoning: "high" }, options) {
  const app = runtime(options); app.apply(snapshot(settings));
  byID(app, "settings-toggle").click(); byID(app, "settings-tab-voice").click();
  return app;
}
const models = [{ id: "deep", reasoning: ["low", "high"] }, { id: "quick", reasoning: [] }];
function catalog(app, entries = models, extra = {}) {
  app.emit("feather:voice", { requestId: last(app, "models").requestId, type: "models", models: entries, ...extra });
}
const save = app => app.dispatch(byID(app, "voice-settings-form"), "submit", { preventDefault() {} });
let failures = 0;
function test(name, fn) {
  try { fn(); console.log(`PASS ${name}`); }
  catch (error) { failures++; console.error(`FAIL ${name}\n${error.stack}`); }
}

test("an incoming catalog keeps the custom model editor open", () => {
  const app = setup(); change(app, "model-picker", "__custom__");
  catalog(app);
  assert.equal(field(app, "model-picker").value, "__custom__");
  assert.equal(field(app, "model-manual").hidden, false);
  change(app, "model", "quick", "input");
  field(app, "refresh-models").click(); catalog(app);
  assert.equal(field(app, "model-picker").value, "__custom__");
  assert.equal(field(app, "model").value, "quick");
});

test("custom model mode and free filtering survive harness switches", () => {
  const app = setup({ harness: "opencode", model: "provider/free" });
  catalog(app, [{ id: "provider/free", free: true, reasoning: [] }]);
  change(app, "free-only", false); change(app, "model-picker", "__custom__");
  change(app, "model", "", "input");
  change(app, "harness", "codex"); catalog(app);
  change(app, "harness", "opencode");
  assert.equal(field(app, "model-picker").value, "__custom__");
  assert.equal(field(app, "model-manual").hidden, false);
  assert.equal(field(app, "free-only").checked, false);
});

test("empty custom model IDs cannot silently save the harness default", () => {
  const app = setup(); catalog(app); change(app, "model-picker", "__custom__");
  change(app, "model", "  ", "input"); save(app);
  assert.equal(count(app, "configure"), 0);
  assert.match(field(app, "save-status").textContent, /model ID/i);
});

test("empty custom reasoning stays open when the model catalog arrives", () => {
  const app = setup({ harness: "opencode", model: "provider/unknown" });
  change(app, "reasoning", "__custom__"); change(app, "reasoning-custom", "", "input");
  catalog(app, [{ id: "provider/free", free: true, reasoning: [] }]);
  assert.equal(field(app, "reasoning").value, "__custom__");
  assert.equal(field(app, "reasoning-manual").hidden, false);
  change(app, "harness", "custom"); change(app, "harness", "opencode");
  assert.equal(field(app, "reasoning").value, "__custom__");
});

test("custom reasoning drafts do not leak between harnesses", () => {
  const app = setup({ harness: "opencode", model: "provider/unknown", reasoning: "thinking" });
  change(app, "harness", "custom"); change(app, "reasoning", "__custom__");
  assert.equal(field(app, "reasoning-custom").value, "");
  change(app, "reasoning-custom", "budget-4096", "input");
  change(app, "harness", "opencode"); assert.equal(field(app, "reasoning-custom").value, "thinking");
  change(app, "harness", "custom"); assert.equal(field(app, "reasoning-custom").value, "budget-4096");
});

test("successful saves preserve newer model and harness edits", () => {
  const app = setup(); catalog(app); save(app); const request = last(app, "configure");
  change(app, "harness", "claude"); change(app, "model-picker", "__custom__");
  change(app, "model", "opus", "input");
  app.emit("feather:voice", { requestId: request.requestId, type: "configured" });
  app.apply(snapshot(request.voiceSettings));
  assert.equal(field(app, "harness").value, "claude");
  assert.equal(field(app, "model").value, "opus");
  assert.match(field(app, "save-status").textContent, /unsaved/i);
  save(app); assert.equal(last(app, "configure").voiceSettings.model, "opus");
});

test("saving does not cancel the catalog for newer harness edits", () => {
  const app = setup(); catalog(app); save(app); const request = last(app, "configure");
  change(app, "harness", "claude"); const query = last(app, "models");
  app.emit("feather:voice", { requestId: request.requestId, type: "configured" });
  app.emit("feather:voice", { requestId: query.requestId, type: "models", models: [{ id: "opus", reasoning: ["high"] }] });
  assert.equal(field(app, "harness").value, "claude");
  assert.ok(field(app, "model-picker").children.some(option => option.value === "opus"));
  assert.equal(field(app, "refresh-models").disabled, false);
});

test("explicit model changes reset unavailable reasoning after delayed catalogs", () => {
  const app = setup();
  change(app, "model-picker", "__custom__"); change(app, "model", "quick", "input");
  catalog(app);
  assert.equal(field(app, "reasoning").value, "");
  save(app); assert.equal(last(app, "configure").voiceSettings.reasoning, "");
});

test("stale saved drafts cannot replace newly loaded settings", () => {
  const app = setup(); catalog(app); change(app, "harness", "claude");
  save(app); const request = last(app, "configure");
  app.emit("feather:voice", { requestId: request.requestId, type: "configured" });
  app.apply(snapshot({ harness: "codex", model: "quick", reasoning: "" }));
  change(app, "harness", "claude"); change(app, "harness", "codex");
  assert.equal(field(app, "model").value, "quick");
});

test("refresh errors keep the selected model and allow retry", () => {
  const app = setup(); catalog(app); change(app, "model-picker", "quick");
  field(app, "refresh-models").click(); const request = last(app, "models");
  catalog(app, null, { error: "catalog unavailable" });
  assert.equal(field(app, "model").value, "quick");
  assert.equal(field(app, "refresh-models").disabled, false);
  field(app, "refresh-models").click();
  app.emit("feather:voice", { requestId: request.requestId, type: "models", models });
  assert.equal(field(app, "refresh-models").disabled, true);
  catalog(app); assert.equal(field(app, "model-picker").value, "quick");
});

test("refreshing a removed harness default clears its old reasoning metadata", () => {
  const app = setup({ harness: "codex", model: "" });
  catalog(app, models, { defaultModel: "quick" });
  assert.equal(field(app, "reasoning").disabled, true);
  field(app, "refresh-models").click(); catalog(app, models, { defaultModel: "" });
  assert.equal(field(app, "reasoning").disabled, false);
  assert.ok(field(app, "reasoning").children.some(option => option.value === "high"));
});

test("automatic and explicit OpenCode share their model draft", () => {
  const app = setup({ harness: "opencode", model: "provider/selected", reasoning: "thinking" });
  change(app, "harness", "auto");
  assert.equal(field(app, "model").value, "provider/selected");
  assert.equal(field(app, "reasoning-custom").value, "thinking");
  assert.equal(count(app, "models"), 1);
  change(app, "harness", "codex"); const stale = last(app, "models");
  change(app, "harness", "opencode"); catalog(app, [{ id: "provider/selected", reasoning: ["thinking"] }]);
  app.emit("feather:voice", { requestId: stale.requestId, type: "models", models });
  assert.equal(field(app, "model-picker").value, "provider/selected");
  assert.equal(field(app, "reasoning").value, "thinking");
});

test("a selected paid model stays selected when free-only is enabled", () => {
  const app = setup({ harness: "opencode", model: "provider/paid", reasoning: "high" });
  catalog(app, [{ id: "provider/paid", free: false, reasoning: ["high"] }, { id: "provider/free", free: true, reasoning: [] }]);
  change(app, "free-only", true);
  assert.equal(field(app, "model-picker").value, "provider/paid");
  assert.equal(field(app, "reasoning").value, "high");
  save(app); assert.equal(last(app, "configure").voiceSettings.model, "provider/paid");
});

test("failed saves retain edits and a later success ignores old acknowledgements", () => {
  const app = setup(); catalog(app); change(app, "model-picker", "quick"); save(app);
  const first = last(app, "configure");
  app.emit("feather:voice", { requestId: first.requestId, type: "configured", error: "disk full" });
  app.apply(snapshot({ harness: "codex", model: "deep" }));
  assert.equal(field(app, "model").value, "quick");
  assert.equal(field(app, "save").disabled, false);
  save(app); const second = last(app, "configure");
  app.emit("feather:voice", { requestId: first.requestId, type: "configured" });
  assert.equal(field(app, "save").disabled, true);
  app.emit("feather:voice", { requestId: second.requestId, type: "configured" });
  app.apply(snapshot(second.voiceSettings));
  assert.equal(field(app, "model-picker").value, "quick");
});

test("synchronous transport errors leave selection editable and save retryable", () => {
  let fail = true;
  const app = setup(undefined, { onSend: message => { if (fail && message.do === "configure") throw Error("disconnected"); } });
  catalog(app); change(app, "model-picker", "quick"); save(app);
  assert.equal(field(app, "save").disabled, false);
  assert.match(field(app, "save-status").textContent, /disconnected/);
  assert.equal(field(app, "model").value, "quick");
  fail = false; save(app);
  assert.equal(last(app, "configure").voiceSettings.model, "quick");
});

test("harness and model choices save automatically without the footer button", () => {
  const app = setup({ harness: "opencode", model: "provider/free" });
  change(app, "harness", "codex"); change(app, "model-picker", "__custom__");
  change(app, "model", "gpt-6.1-terra", "input");
  assert.equal(count(app, "configure"), 0);
  app.advance(500);
  assert.equal(last(app, "configure").voiceSettings.harness, "codex");
  assert.equal(last(app, "configure").voiceSettings.model, "gpt-6.1-terra");
});

test("the voice agent's observed result is shown to the user", () => {
  const app=setup(); command(app); const request=last(app,"run");
  assert.ok(request);
  app.emit("feather:voice",{ requestId:request.requestId,type:"result",text:"The focused terminal is running tests.",error:"" });
  assert.equal(byID(app,"voice-result").textContent,"The focused terminal is running tests.");
});

function command(app) {
  byID(app, "voice-toggle").click();
  const transcript = byID(app, "voice-transcript"); transcript.value = "select window two";
  app.dispatch(transcript, "input", { target: transcript }); byID(app, "voice-run").click();
}
async function asyncTest(name, fn) {
  try { await fn(); console.log(`PASS ${name}`); }
  catch (error) { failures++; console.error(`FAIL ${name}\n${error.stack}`); }
}
async function asynchronousSelectionTests() {
  await asyncTest("voice waits for the selected controller to be applied before dispatch", async () => {
    const app = setup({ harness: "opencode", model: "provider/free" });
    change(app, "harness", "codex"); change(app, "model-picker", "__custom__"); change(app, "model", "gpt-6.1-terra", "input");
    command(app); const request = last(app, "configure");
    assert.ok(request); assert.equal(count(app, "run"), 0);
    app.emit("feather:voice", { type: "reset" });
    app.emit("feather:voice", { requestId: request.requestId, type: "configured" });
    app.apply(snapshot(request.voiceSettings)); await Promise.resolve();
    assert.equal(count(app, "run"), 1);
    assert.equal(last(app, "run").text, "select window two");
    assert.equal(field(app, "harness").value, "codex");
    app.emit("feather:voice", { requestId: last(app, "run").requestId, type: "working", text: "Using Codex · gpt-6.1-terra" });
    assert.match(byID(app, "voice-result").textContent, /Codex · gpt-6.1-terra/);
  });
  await asyncTest("a failed settings save never runs the previous OpenCode controller", async () => {
    const app = setup({ harness: "opencode" }); change(app, "harness", "codex"); command(app);
    const request = last(app, "configure");
    app.emit("feather:voice", { requestId: request.requestId, type: "configured", error: "disk full" });
    await Promise.resolve();
    assert.equal(count(app, "run"), 0);
    assert.match(byID(app, "voice-result").textContent, /disk full/);
    assert.equal(byID(app, "voice-transcript").value, "select window two");
  });
  await asyncTest("cancelling while settings save prevents a later command dispatch", async () => {
    const app = setup(); change(app, "harness", "claude"); command(app);
    const request = last(app, "configure"); byID(app, "voice-cancel").click();
    app.emit("feather:voice", { requestId: request.requestId, type: "configured" }); await Promise.resolve();
    assert.equal(count(app, "run"), 0);
  });
  await asyncTest("voice waits for edits made during the first controller save", async () => {
    const app = setup(); change(app, "model-picker", "__custom__"); change(app, "model", "first", "input");
    command(app); const first = last(app, "configure"); change(app, "model", "gpt-6.1-terra", "input");
    app.emit("feather:voice", { requestId: first.requestId, type: "configured" }); await Promise.resolve();
    assert.equal(count(app, "run"), 0); const second = last(app, "configure");
    assert.notEqual(first.requestId, second.requestId); assert.equal(second.voiceSettings.model, "gpt-6.1-terra");
    app.emit("feather:voice", { requestId: second.requestId, type: "configured" }); await Promise.resolve();
    assert.equal(count(app, "run"), 1);
  });
  if (failures) process.exitCode = 1;
}
asynchronousSelectionTests().catch(error => { console.error(error); process.exitCode = 1; });
