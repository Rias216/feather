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
  click(app, "voice-listen"); const request = last(app, "listen");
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
