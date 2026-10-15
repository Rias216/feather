// Pair the real Go output bridge with the actual frontend and bundled xterm.
// This is a stream-integrity/queue-bound check, not a DOM rendering benchmark.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const { createHash } = require('node:crypto');
const { spawn, execFileSync } = require('node:child_process');
const { createInterface } = require('node:readline');
const root = path.resolve(__dirname, '..');
global.self = globalThis;
const { Terminal } = require(path.join(root, 'internal/gui/assets/vendor/xterm.js'));
const { runtime, pane, state } = require(path.join(root, 'internal/gui/testdata/frontend_runtime.cjs'));
const output = process.argv[2];
async function main() {
  // go test connects its runner's stdin to the null device; use a disposable
  // compiled test binary so parser ACKs reach the harness directly.
  const temporary = fs.mkdtempSync(path.join(path.resolve(os.tmpdir()), 'feather-output-flow-'));
  const executable = path.join(temporary, process.platform === 'win32' ? 'flow.test.exe' : 'flow.test');
  try { execFileSync('go', ['test', '-c', '-o', executable, './internal/gui'], {cwd:root,windowsHide:true,stdio:'pipe'}); }
  catch(error) { fs.rmSync(executable,{force:true}); fs.rmdirSync(temporary); throw error; }
  const child = spawn(executable, ['-test.run=^TestOutputFlowStressHarness$', '-test.timeout=140s', '-test.v'], {
    cwd: root, env: { ...process.env, FEATHER_OUTPUT_STRESS: '1' }, windowsHide: true, stdio: ['pipe', 'pipe', 'pipe'],
  });
  const errors = [];
  child.stderr.on('data', bytes => { errors.push(bytes.toString()); process.stderr.write(bytes); });
  const send = message => { if (!child.stdin.destroyed) child.stdin.write(JSON.stringify(message) + '\n'); };
  const app = runtime({ TerminalEngine: Terminal, recordWrites: false, onSend: message => {
    if (message.t === 'outputAck' || message.t === 'outputError') send(message);
  } });
  const hidden = { ...pane(1001), iw: 80, ih: 24 };
  const visible = pane(1002);
  const snapshot = state([visible]);
  snapshot.alive = [1001,1002];
  snapshot.terminals.push({ id:1001, generation:1, cols:80, rows:24 });
  app.apply(snapshot);
  const parser = app.panes.get(1001);
  assert.equal(parser.term.opened, undefined, 'stress parser must remain unvisited');
  const wireHash = createHash('sha256'), parsedHash = createHash('sha256');
  let wireBytes = 0, parsedBytes = 0, maxParserQueue = 0, maxOutstanding = 0, summary;
  const engineWrite = parser.term.engine.write.bind(parser.term.engine);
  parser.term.engine.write = (bytes, callback) => {
    if (bytes.length) { parsedHash.update(bytes); parsedBytes += bytes.length; }
    const result = engineWrite(bytes, callback);
    maxParserQueue = Math.max(maxParserQueue, parser.term.engine._core._writeBuffer._pendingData);
    return result;
  };
  const lines = createInterface({ input: child.stdout });
  const reading = (async () => {
    for await (const line of lines) {
      if (!line.startsWith('{')) { if (!/^(PASS|ok\s)/.test(line)) process.stderr.write(line + '\n'); continue; }
      const message = JSON.parse(line);
      if (message.kind === 'ready') {
        // The Go producer cannot seed until listeners/parsers are installed.
        // Delayed readiness models a slow-loading WebView without losing prefix.
        await new Promise(resolve => setTimeout(resolve, 100));
        send({ t:'hello', viewer:app.outputViewer });
      } else if (message.kind === 'data') {
        const chunk = message.data;
        const bytes = Buffer.from(chunk.b64, 'base64');
        wireHash.update(bytes); wireBytes += bytes.length;
        app.emit('feather:data', chunk);
        maxOutstanding = Math.max(maxOutstanding, parser.outputReceived - (parser.outputParsed || 0));
        assert.equal(parser.outputFailed, undefined, 'parser failed while reading bounded stream');
      } else if (message.kind === 'geometry') {
        Object.assign(snapshot.terminals.at(-1), { cols:message.cols, rows:message.rows });
        app.apply(snapshot);
      } else if (message.kind === 'summary') {
        summary = message;
        child.stdin.end();
      }
    }
  })();
  const timer = setTimeout(() => { child.kill(); }, 150000);
  try {
    const exitCode = await new Promise((resolve, reject) => { child.on('error', reject); child.on('close', resolve); });
    await reading;
    assert.equal(exitCode, 0, errors.join(''));
    assert.ok(summary, 'Go producer returned no integrity summary');
    assert.ok(summary.bytes >= 50 * 1024 * 1024);
    assert.equal(wireBytes, summary.bytes);
    assert.equal(parsedBytes, summary.bytes);
    assert.equal(wireHash.digest('hex'), summary.sha256);
    assert.equal(parsedHash.digest('hex'), summary.sha256);
    assert.ok(maxParserQueue <= summary.paneLimit);
    assert.ok(maxOutstanding <= summary.paneLimit);
    assert.equal(parser.pendingWrites, 0);
    assert.equal(parser.outputReceived, parser.outputParsed);
    assert.equal(parser.term.cols, 40);
    assert.equal(parser.term.rows, 12);
    assert.equal(parser.term.opened, undefined, 'background flow must not allocate a renderer');
    const reference = new Terminal({ cols:40, rows:12, allowProposedApi:true });
    await new Promise(resolve => reference.write('\x18\x1bc\x1b[32mCOMPLETE\x1b[0m\r\n\x1b[?1049hALT SCREEN\x1b[?1049lEND\r\n', resolve));
    const contents = term => Array.from({length:term.buffer.active.length}, (_,i) => term.buffer.active.getLine(i).translateToString(true));
    assert.deepEqual(contents(parser.term), contents(reference), 'ANSI reset/color/alternate-screen state differs');
    assert.equal(parser.term.buffer.active.getLine(0).getCell(0).getFgColor(), reference.buffer.active.getLine(0).getCell(0).getFgColor());
    const history = contents(parser.term);
    snapshot.panes = [{...hidden,iw:40,ih:12,focused:true}];
    app.apply(snapshot);
    assert.equal(app.panes.get(1001), parser);
    assert.equal(parser.term.opened, true);
    assert.deepEqual(contents(parser.term), history, 'first reveal changed parsed output');
    reference.dispose();
    const result = {...summary, maxParserQueue, maxFrontendOutstanding:maxOutstanding, wireBytes, parsedBytes, hiddenUntilReveal:true, transcriptHashMatched:true, ansiStateMatched:true, finalGeometry:[40,12]};
    if (output) fs.writeFileSync(path.resolve(output), JSON.stringify(result, null, 2));
    console.log(JSON.stringify(result));
  } finally {
    clearTimeout(timer);
    if (child.exitCode === null) child.kill();
    for (const terminal of app.terminals) terminal.dispose();
    fs.rmSync(executable,{force:true});
    fs.rmdirSync(temporary);
  }
}
main().catch(error => { console.error(error); process.exitCode=1; });
