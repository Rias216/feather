// Run the actual Feather frontend and bundled xterm in an isolated browser.
// No Wails/native application commands are connected to this fixture.
const fs = require('node:fs');
const path = require('node:path');
const http = require('node:http');
const os = require('node:os');
const { spawn, execFileSync } = require('node:child_process');
const root = path.resolve(__dirname, '..');
const assets = path.join(root, 'internal', 'gui', 'assets');
const options = {};
for (let i = 2; i < process.argv.length; i++) {
  const arg = process.argv[i];
  if (!['--baseline', '--browser', '--output'].includes(arg) || !process.argv[i + 1]) {
    console.error('Usage: node scripts/benchmark-terminals.cjs [--baseline PATH_OR_REF] [--browser PATH] [--output PATH]');
    process.exit(arg === '--help' ? 0 : 1);
  }
  options[arg.slice(2)] = process.argv[++i];
}
if (typeof WebSocket !== 'function') throw Error('Node.js 22+ is required.');
function findBrowser() {
  const requested = options.browser || process.env.CHROME_PATH;
  const candidates = requested ? [requested] : [];
  if (!requested) {
    for (const base of [process.env.ProgramFiles, process.env['ProgramFiles(x86)'], process.env.LOCALAPPDATA].filter(Boolean)) {
      candidates.push(path.join(base, 'Google', 'Chrome', 'Application', 'chrome.exe'), path.join(base, 'Microsoft', 'Edge', 'Application', 'msedge.exe'));
    }
    for (const dir of (process.env.PATH || '').split(path.delimiter)) {
      for (const name of ['google-chrome', 'chrome', 'chromium', 'chromium-browser', 'msedge']) candidates.push(path.join(dir, name + (process.platform === 'win32' ? '.exe' : '')));
    }
    candidates.push('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome');
  }
  const found = candidates.find(candidate => { try { return fs.statSync(candidate).isFile(); } catch { return false; } });
  if (!found) throw Error('Chrome/Edge/Chromium not found. Supply --browser PATH or CHROME_PATH.');
  return path.resolve(found);
}
const baseline = options.baseline || 'HEAD';
const before = fs.existsSync(baseline) && fs.statSync(baseline).isFile()
  ? fs.readFileSync(baseline, 'utf8')
  : execFileSync('git', ['show', baseline.includes(':') ? baseline : baseline + ':internal/gui/assets/app.js'], { cwd: root, encoding: 'utf8', windowsHide: true, maxBuffer: 5 * 1024 * 1024 });
const browser = findBrowser();
const profile = fs.mkdtempSync(path.join(path.resolve(os.tmpdir()), 'feather-terminal-bench-'));
const runtime = `export const System={invoke:()=>Promise.resolve()};export const Events={On:()=>()=>{}};export const Window={};`;
const fixture = `
window.runStartup=()=>{
 const all=Array.from({length:64},(_,i)=>({id:i+1,generation:1,kind:'term',n:i+1,x:20+(i%2)*60,y:Math.floor(i/2)%2*20,w:60,h:20,ix:21+(i%2)*60,iy:2+Math.floor(i/2)%2*20,iw:58,ih:17,label:'Agent '+(i+1),title:'Agent '+(i+1),accent:'#abc',focused:i===0,scroll:0,children:[]}));
 const visible=all.slice(0,4);
 const s={cols:180,rows:50,cellW:8,cellH:16,pad:8,topInset:54,bottomInset:44,titleHeight:48,contentPadding:14,
 font:{family:'monospace',size:14},theme:{background:'#111',surface:'#222',surfaceHi:'#333',text:'#ddd',dim:'#888',accent:'#abc',ok:'#5a5',warn:'#fa5',error:'#f55',terminal:{background:'#111',foreground:'#ddd',cursor:'#abc',selectionBackground:'#345'},ansi:[]},
 panes:visible,alive:all.map(p=>p.id),terminals:all.map(p=>({id:p.id,generation:1,cols:p.iw,rows:p.ih})),dividers:[],
 rail:{open:true,x:0,w:20,active:0,items:Array.from({length:16},(_,i)=>({name:'Session '+i,dir:'/fixture',tiles:4,states:['working'],active:i===0}))},
 sidebar:{open:false,x:140,w:40,tab:'tiles',space:{name:'Work',path:'/fixture',busy:4},items:visible,events:[],openers:[],keys:[],browserTabs:[],repo:{git:false}},
 status:{leader:'ctrl+b',mode:'normal',chips:visible,marked:0,layout:'grid'}};
 // Font loading/measurement is a separate startup phase. Both versions get
 // the same font here, so this measures terminal setup rather than that probe.
 measuredFont=fontIdentity(s.font);
 const started=performance.now();apply(s);document.querySelector('#cards').getBoundingClientRect();
 const ms=performance.now()-started;
 window.benchSnapshot=s;window.benchAll=all;
 return {ms,parsers:panes.size,renderers:document.querySelectorAll('#cards .xterm').length,
   nodes:document.querySelectorAll('*').length,canvases:document.querySelectorAll('#cards canvas').length,
   canvasPixels:[...document.querySelectorAll('#cards canvas')].reduce((sum,c)=>sum+c.width*c.height,0)};
};
window.verifyBackground=async()=>{
 const p=panes.get(5),term=p.term,s=window.benchSnapshot;
 const settle=()=>new Promise(resolve=>term.write('',resolve));
 const transcript=Array.from({length:80},(_,i)=>'background '+i+' '+('x'.repeat(48))+'\\r\\n').join('');
 write(5,btoa(transcript),1);await settle();
 s.terminals[4].cols=40;s.terminals[4].rows=12;apply(s);
 write(5,btoa('after resize\\r\\n'),1);await settle();
 const contents=()=>Array.from({length:term.buffer.active.length},(_,i)=>term.buffer.active.getLine(i).translateToString(true));
 const history=contents(),base=term.buffer.active.baseY;
 const visible={...window.benchAll[4],iw:40,ih:12,scroll:3,focused:true};
 s.panes=[visible];s.sidebar.items=[visible];s.status.chips=[visible];apply(s);await settle();
 // IntersectionObserver, xterm's render scheduler and the scrollbar sync can
 // settle on different frames; allow the existing reveal correction to run.
 for(let frame=0;frame<8;frame++)await new Promise(requestAnimationFrame);
 const preserved=panes.get(5).term===term&&JSON.stringify(contents())===JSON.stringify(history);
 if(!preserved||term.cols!==40||term.rows!==12||term.buffer.active.viewportY!==Math.max(0,base-3))throw Error('Hidden output/geometry/history changed on first reveal: '+JSON.stringify({preserved,cols:term.cols,rows:term.rows,viewport:term.buffer.active.viewportY,expectedViewport:Math.max(0,base-3),historyLines:history.length,currentLines:contents().length}));
 // Overview must initialize every remaining renderer and retain each parser.
 s.overview=Array.from({length:16},(_,i)=>({name:'Session '+i,index:i,active:i===0,area:{x:20,y:0,w:124,h:40},panes:window.benchAll.slice(i*4,i*4+4).map(p=>p.id===5?visible:p)}));
 const retained=[...panes.values()].map(p=>p.term);openOverview();
 const overviewRenderers=document.querySelectorAll('#cards .xterm').length;
 if(overviewRenderers!==64||![...panes.values()].every((p,i)=>p.term===retained[i]))throw Error('Overview replaced a parser or missed a renderer');
 closeOverview();
 return {preserved,historyLines:history.length,cols:term.cols,rows:term.rows,overviewRenderers};
};
window.benchReady=true;
`;
const server = http.createServer((req, res) => {
  const url = new URL(req.url, 'http://127.0.0.1');
  if (url.pathname === '/__log') { res.end(); return; }
  if (url.pathname === '/wails/runtime.js') { res.setHeader('Content-Type', 'text/javascript'); res.end(runtime); return; }
  if (url.pathname === '/app.js') {
    const source = url.searchParams.get('version') === 'before' ? before : fs.readFileSync(path.join(assets, 'app.js'), 'utf8');
    res.setHeader('Content-Type', 'text/javascript');
    res.end(source.replace('hello().catch((err) => report("startup failed: " + (err?.stack || err)));', '') + '\n' + fixture); return;
  }
  const file = url.pathname === '/' ? 'index.html' : url.pathname.slice(1);
  if (!/^(index\.html|[\w-]+\.(css|js)|vendor\/[\w.-]+\.(css|js)|fonts\/[\w.-]+\.woff2)$/.test(file)) { res.statusCode = 404; res.end(); return; }
  let data;
  try { data = fs.readFileSync(path.join(assets, file)); } catch { res.statusCode = 404; res.end(); return; }
  res.setHeader('Content-Type', file.endsWith('.js') ? 'text/javascript' : file.endsWith('.css') ? 'text/css' : file.endsWith('.woff2') ? 'font/woff2' : 'text/html');
  if (file === 'index.html') data = data.toString().replace('src="/app.js"', 'src="/app.js?version=' + (url.searchParams.get('version') === 'before' ? 'before' : 'after') + '"');
  res.end(data);
});
const pause = ms => new Promise(resolve => setTimeout(resolve, ms));
async function main() {
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const chrome = spawn(browser, ['--headless', '--disable-gpu', '--no-first-run', '--no-default-browser-check', '--remote-debugging-port=0', '--window-size=1600,1000', '--user-data-dir=' + profile, 'about:blank'], { windowsHide: true, stdio: 'ignore' });
  let ws, launchError;
  chrome.on('error', error => { launchError = error; });
  const exited = new Promise(resolve => chrome.once('exit', resolve));
  try {
    const portFile = path.join(profile, 'DevToolsActivePort');
    let port;
    for (let i = 0; !port && i < 500; i++) {
      try { port = Number(fs.readFileSync(portFile, 'utf8').split('\n')[0]); }
      catch (error) { if (!['ENOENT', 'EBUSY', 'EACCES'].includes(error.code)) throw error; }
      if (!port) await pause(20);
    }
    if (launchError) throw launchError;
    if (!port) throw Error('Private browser debugging port unavailable.');
    const tabs = await (await fetch('http://127.0.0.1:' + port + '/json/list')).json();
    const target = tabs.find(tab => tab.type === 'page' && tab.url === 'about:blank');
    if (!target) throw Error('Private benchmark page target unavailable.');
    ws = new WebSocket(target.webSocketDebuggerUrl);
    await new Promise((resolve, reject) => { ws.onopen = resolve; ws.onerror = reject; });
    let serial = 0;
    const pending = new Map();
    ws.onmessage = event => {
      const message = JSON.parse(event.data);
      if (message.method === 'Runtime.exceptionThrown') console.error(JSON.stringify(message.params));
      const entry = pending.get(message.id);
      if (entry) { pending.delete(message.id); message.error ? entry.reject(message.error) : entry.resolve(message.result); }
    };
    ws.onclose = () => { for (const entry of pending.values()) entry.reject(Error('Private browser connection closed.')); pending.clear(); };
    const call = (method, params = {}) => new Promise((resolve, reject) => {
      const id = ++serial;
      const timer = setTimeout(() => { pending.delete(id); reject(Error('Browser command timed out: ' + method)); }, 30000);
      pending.set(id, { resolve: value => { clearTimeout(timer); resolve(value); }, reject: error => { clearTimeout(timer); reject(error); } });
      ws.send(JSON.stringify({ id, method, params }));
    });
    const evaluate = async expression => {
      const result = await call('Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true });
      if (result.exceptionDetails) throw result.exceptionDetails;
      return result.result.value;
    };
    await call('Runtime.enable');
    const version = await call('Browser.getVersion');
    const runs = [];
    for (let trial = -1; trial < 5; trial++) {
      for (const name of trial % 2 ? ['after', 'before'] : ['before', 'after']) {
        await call('Page.navigate', { url: 'http://127.0.0.1:' + server.address().port + '/?version=' + name });
        for (let i = 0; i < 200 && !await evaluate('window.benchReady===true'); i++) await pause(20);
        if (!await evaluate('window.benchReady===true')) throw Error('Benchmark frontend failed to initialize.');
        await evaluate('document.fonts.ready');
        await call('HeapProfiler.collectGarbage');
        const initialHeap = (await call('Runtime.getHeapUsage')).usedSize;
        const result = await evaluate('runStartup()');
        await evaluate('new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)))');
        await call('HeapProfiler.collectGarbage');
        result.heapBytes = (await call('Runtime.getHeapUsage')).usedSize - initialHeap;
        result.validation = await evaluate('verifyBackground()');
        if (trial >= 0) runs.push({ trial, version: name, ...result });
        console.error(JSON.stringify({ trial, version: name, ms: result.ms, heapBytes: result.heapBytes, renderers: result.renderers, validation: result.validation }));
      }
    }
    const median = values => values.sort((a, b) => a - b)[Math.floor(values.length / 2)];
    const summary = Object.fromEntries(['before', 'after'].map(name => {
      const selected = runs.filter(run => run.version === name);
      return [name, Object.fromEntries(['ms', 'heapBytes', 'parsers', 'renderers', 'nodes', 'canvases', 'canvasPixels'].map(key => [key, median(selected.map(run => run[key]))]))];
    }));
    const result = { browser: version.product, baseline, workload: '64 terminals across 16 sessions, four visible; five alternating fresh-page trials after warmup', measurement: 'Synchronous first state application plus forced layout; JS heap growth after GC; canvas backing pixels exclude browser/GPU allocation overhead. No Go bridge/native process. Font measurement excluded equally. Every run verifies hidden output/resize/first reveal and overview parser identity.', summary, runs };
    if (options.output) fs.writeFileSync(path.resolve(options.output), JSON.stringify(result, null, 2));
    console.log(JSON.stringify(result));
    try { await call('Browser.close'); } catch { /* Browser may close before acknowledging. */ }
  } finally {
    ws?.close(); if (chrome.exitCode === null) chrome.kill();
    await Promise.race([exited, pause(5000)]);
    server.close();
    if (path.dirname(profile) !== path.resolve(os.tmpdir()) || !path.basename(profile).startsWith('feather-terminal-bench-')) throw Error('Unexpected private profile path: ' + profile);
    try { fs.rmSync(profile, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 }); }
    catch (error) { console.error('Could not remove private profile ' + profile + ': ' + error.message); }
  }
}
main().catch(error => { console.error(error); server.close(); process.exitCode = 1; });
