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
  if (!['--baseline', '--browser', '--output', '--workload', '--profile'].includes(arg) || !process.argv[i + 1]) {
    console.error('Usage: node scripts/benchmark-terminals.cjs [--baseline PATH_OR_REF] [--browser PATH] [--output PATH] [--workload startup|resize|updates|overview|previews] [--profile PATH]');
    process.exit(arg === '--help' ? 0 : 1);
  }
  options[arg.slice(2)] = process.argv[++i];
}
if (options.workload && !['startup', 'resize', 'updates', 'overview', 'previews'].includes(options.workload)) throw Error('Unknown workload: ' + options.workload);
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
const runtime = options.workload === 'previews' ? `
window.fixtureMessages=[];window.fixtureEvents=new Map();
export const System={invoke:json=>{const msg=JSON.parse(json);window.fixtureMessages.push(msg);window.fixtureDispatch?.(msg);return Promise.resolve()}};
export const Events={On:(name,callback)=>{window.fixtureEvents.set(name,callback);return()=>window.fixtureEvents.delete(name)}};
export const Window={};` : `export const System={invoke:()=>Promise.resolve()};export const Events={On:()=>()=>{}};export const Window={};`;
const fixture = `
window.runStartup=()=>{
 const all=Array.from({length:64},(_,i)=>({id:i+1,generation:1,kind:'term',n:i+1,x:20+(i%2)*60,y:Math.floor(i/2)%2*20,w:60,h:20,ix:21+(i%2)*60,iy:2+Math.floor(i/2)%2*20,iw:58,ih:17,label:'Agent '+(i+1),title:'Agent '+(i+1),accent:'#abc',focused:i===0,marked:false,exited:false,activity:false,bell:false,exitCode:0,scroll:0,children:[]}));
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
window.prepareResize=async()=>{
 runStartup();
 const s=window.benchSnapshot;
 const columns=4,rows=4;
 s.panes=window.benchAll.slice(0,columns*rows).map((p,i)=>({...p,x:20+(i%columns)*34,y:Math.floor(i/columns)*11,w:34,h:11,ix:21+(i%columns)*34,iy:2+Math.floor(i/columns)*11,iw:32,ih:8}));
 s.status.chips=s.sidebar.items=s.panes;
 for(const p of s.panes)Object.assign(s.terminals.find(t=>t.id===p.id),{cols:p.iw,rows:p.ih});
 document.body.classList.add('resizing');apply(s);
 await Promise.all(s.panes.map(p=>new Promise(resolve=>panes.get(p.id).term.write(Array.from({length:40},(_,i)=>'pane '+p.id+' line '+i+'\\r\\n').join(''),resolve))));
 for(let i=0;i<2;i++)await new Promise(requestAnimationFrame);
 window.resizeHistory=s.panes.map(p=>({id:p.id,term:panes.get(p.id).term,lines:terminalLines(panes.get(p.id).term)}));
};
function terminalLines(term){return Array.from({length:term.buffer.active.length},(_,i)=>term.buffer.active.getLine(i).translateToString(true)).filter(Boolean)}
window.runResize=()=>{
 const s=window.benchSnapshot,started=performance.now();
 for(let step=0;step<60;step++){
  for(const p of s.panes){p.w=34+step%2;p.iw=32+step%2;p.h=11+step%2;p.ih=8+step%2;Object.assign(s.terminals.find(t=>t.id===p.id),{cols:p.iw,rows:p.ih});}
  apply(s);document.querySelector('#cards').getBoundingClientRect();
 }
 return {ms:performance.now()-started};
};
window.runUpdates=()=>{
 const s=window.benchSnapshot,started=performance.now();
 for(let step=0;step<120;step++){apply(structuredClone(s));document.querySelector('#cards').getBoundingClientRect();}
 return {ms:performance.now()-started};
};
window.prepareUpdates=async()=>{
 await window.prepareResize();document.body.classList.remove('resizing');apply(window.benchSnapshot);
 await new Promise(resolve=>setTimeout(resolve,400));
};
window.verifyResize=async()=>{
 const s=window.benchSnapshot;
 for(const p of s.panes){p.w=34;p.iw=32;p.h=11;p.ih=8;Object.assign(s.terminals.find(t=>t.id===p.id),{cols:p.iw,rows:p.ih});}
 apply(s);document.body.classList.remove('resizing');apply(s);
 for(let i=0;i<4;i++)await new Promise(requestAnimationFrame);
 for(const saved of window.resizeHistory){const p=panes.get(saved.id),term=p.term;if(term!==saved.term||term.cols!==32||term.rows!==8||JSON.stringify(terminalLines(term))!==JSON.stringify(saved.lines))throw Error('Resize changed terminal history or geometry for '+saved.id);}
 return {preserved:true,panes:s.panes.length,steps:60};
};
window.prepareOverview=async()=>{
 runStartup();const s=window.benchSnapshot;
 s.overview=Array.from({length:16},(_,i)=>({name:'Session '+i,index:i,active:i===0,area:{x:20,y:0,w:124,h:40},panes:window.benchAll.slice(i*4,i*4+4)}));
 openOverview();stopOverviewMotion();advanceLift(1000);drawOverviewCamera();
 await Promise.all([...panes.values()].map(p=>{p.term.options.cursorBlink=false;return new Promise(resolve=>p.term.write('terminal '+p.id+' history\\r\\n',resolve));}));
 for(let i=0;i<4;i++)await new Promise(requestAnimationFrame);
 window.overviewHistory=[...panes.values()].map(p=>({id:p.id,term:p.term,lines:terminalLines(p.term),cols:p.term.cols,rows:p.term.rows}));
};
window.runOverview=()=>{
 let canvasClears=0;
 const contexts=[overviewSurface,overviewLight].map(c=>c.getContext('2d'));
 const originals=contexts.map(c=>c.clearRect);
 for(const [i,c]of contexts.entries())c.clearRect=function(...args){canvasClears++;return originals[i].apply(this,args)};
 const s=window.benchSnapshot,started=performance.now();
 try{for(let step=0;step<50;step++){s.overview[0].panes[0].title='Agent 1 update '+step;apply(structuredClone(s));document.querySelector('#cards').getBoundingClientRect();}}
 finally{for(const [i,c]of contexts.entries())c.clearRect=originals[i];}
 return {ms:performance.now()-started,canvasClears};
};
window.verifyOverview=async()=>{
 for(const saved of window.overviewHistory){const p=panes.get(saved.id),term=p.term;if(term!==saved.term||term.cols!==saved.cols||term.rows!==saved.rows||JSON.stringify(terminalLines(term))!==JSON.stringify(saved.lines))throw Error('Overview changed terminal history or geometry for '+saved.id);}
 if(overview.tiles.some(t=>!t.quad||t.quad.some(point=>point.some(n=>!Number.isFinite(n)))))throw Error('Overview lost projected hit targets');
 for(let i=0;i<4;i++)await new Promise(requestAnimationFrame);
 return {preserved:true,panes:overview.tiles.length,steps:50,hitTargets:true};
};
window.runPreviews=async()=>{
 const originalImage=window.Image,originalDraw=appCtx.drawImage;
 let images=0,paints=0,sequence=0,ticker;
 window.Image=function(...args){images++;return new originalImage(...args)};
 window.Image.prototype=originalImage.prototype;
 appCtx.drawImage=function(...args){paints++;return originalDraw.apply(this,args)};
 const wait=ms=>new Promise(resolve=>setTimeout(resolve,ms));
 const until=async ready=>{for(let i=0;i<300&&!ready();i++)await wait(10);if(!ready())throw Error('Preview fixture did not become ready')};
 const canvas=document.createElement('canvas');canvas.width=640;canvas.height=360;
 const ctx=canvas.getContext('2d'),cancelled=new Set(),frameReplies=new Map(),result={};
 const encode=format=>{ctx.fillStyle='rgb('+((++sequence*13)%255)+',40,80)';ctx.fillRect(0,0,640,360);return canvas.toDataURL(format)};
 const emit=(name,data)=>window.fixtureEvents.get(name)?.({data});
 window.fixtureDispatch=msg=>{
  if(msg.t==='browserCancel'){cancelled.add(msg.requestId);return;}
  if(msg.t==='browserAction')setTimeout(()=>{
   const action=msg.request.action;
   if(cancelled.delete(msg.requestId))return;
   const value=action==='frame'?{data:encode('image/png').split(',')[1]}:{};
   if(action==='frame')frameReplies.set(msg.requestId,{src:'data:image/png;base64,'+value.data});
   emit('feather:browser',{session:msg.session,requestId:msg.requestId,owner:msg.owner,tab:msg.request.tab,action,value});
  },10);
  if(msg.t==='appAction')setTimeout(()=>{
   const action=msg.appRequest.action;
   const value=action==='frame'?{data:encode('image/jpeg'),revision:'r'+sequence,width:640,height:360,nativeWidth:640,nativeHeight:360,captureMs:20}:{};
   if(action==='frame')frameReplies.set(msg.requestId,{revision:value.revision});
   emit('feather:app',{session:msg.session,requestId:msg.requestId,owner:msg.owner,app:msg.appRequest.app,action,value});
  },10);
 };
 try{
  for(const mode of ['browser','app']){
   runStartup();const s=window.benchSnapshot;
   s.overview=Array.from({length:16},(_,i)=>({name:'Session '+i,index:i,active:i===0,area:{x:20,y:0,w:124,h:40},panes:window.benchAll.slice(i*4,i*4+4)}));
   Object.assign(s.sidebar,{open:true,tab:mode,browserSession:'browser-preview',browserOwner:'1:1',appSession:'native-preview',appOwner:'1:1',
    browserTabs:mode==='browser'?[{id:'t1',owner:'1:1',label:'Fixture',active:true,open:true,width:640,height:360,url:'about:blank',notes:[]}]:[],
    appInstances:mode==='app'?[{id:'a1',owner:'1:1',active:true,name:'Fixture',width:640,height:360,mode:'isolated'}]:[]});
   apply(s);await until(()=>mode==='browser'?browserFrames.has('t1'):appPaintedInfo.has('a1'));
   const parser=panes.get(1).term;
   openOverview();stopOverviewMotion();advanceLift(1000);drawOverviewCamera();
   const start=window.fixtureMessages.length,imagesBefore=images,paintsBefore=paints;
   let ticks=0;
   ticker=setInterval(()=>{apply(structuredClone(s));write(1,btoa(mode+' live tick '+(++ticks)+'\\r\\n'),1)},100);
   await wait(2000);clearInterval(ticker);ticker=null;
   await new Promise(resolve=>parser.write('',resolve));
   const messages=window.fixtureMessages.slice(start);
   const requests=messages.filter(m=>mode==='browser'?m.t==='browserAction'&&m.request.action==='frame':m.t==='appAction'&&m.appRequest.action==='frame').length;
   const contents=terminalLines(parser).join('\\n');
   if(panes.get(1).term!==parser||!contents.includes(mode+' live tick'))throw Error('Overview paused terminal output');
   const measured={requests,imageDecodes:images-imagesBefore,nativePaints:paints-paintsBefore,ticks,terminalLive:true};
   const resumeStart=window.fixtureMessages.length;
   closeOverview();
   let resumedRequest;
   await until(()=>!!(resumedRequest=window.fixtureMessages.slice(resumeStart).find(m=>mode==='browser'?m.t==='browserAction'&&m.request.action==='frame':m.t==='appAction'&&m.appRequest.action==='frame')));
   await until(()=>{
    const frame=frameReplies.get(resumedRequest.requestId);
    return frame&&(mode==='browser'?browserImage.getAttribute('src')===frame.src&&browserImage.complete&&browserImage.naturalWidth===640:appPaintedInfo.get('a1')?.revision===frame.revision&&!appCanvas.hidden&&appCanvas.width===640);
   });
   measured.resumed=true;measured.freshFramePainted=true;result[mode]=measured;
  }
  return result;
 }finally{clearInterval(ticker);window.Image=originalImage;appCtx.drawImage=originalDraw;window.fixtureDispatch=null;}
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
    await call('Performance.enable');
    const version = await call('Browser.getVersion');
    const runs = [];
    for (let trial = -1; trial < 5; trial++) {
      for (const name of trial % 2 ? ['after', 'before'] : ['before', 'after']) {
        await call('Page.navigate', { url: 'http://127.0.0.1:' + server.address().port + '/?version=' + name });
        for (let i = 0; i < 200 && !await evaluate('window.benchReady===true'); i++) await pause(20);
        if (!await evaluate('window.benchReady===true')) throw Error('Benchmark frontend failed to initialize.');
        await evaluate('document.fonts.ready');
        if (options.workload === 'previews') {
          const result = await evaluate('runPreviews()');
          if (trial >= 0) runs.push({ trial, version: name, ...result });
          console.error(JSON.stringify({ trial, version: name, ...result }));
          continue;
        }
        if (['resize', 'updates', 'overview'].includes(options.workload)) {
          const scenario = options.workload === 'overview' ? 'Overview' : options.workload === 'updates' ? 'Updates' : 'Resize';
          await evaluate('prepare' + scenario + '()');
          if (options.profile && trial === 4 && name === 'after') { await call('Profiler.enable'); await call('Profiler.start'); }
          const metrics = async () => Object.fromEntries((await call('Performance.getMetrics')).metrics.map(({ name, value }) => [name, value]));
          const start = await metrics();
          const result = await evaluate('run' + scenario + '()');
          const end = await metrics();
          if (options.profile && trial === 4 && name === 'after') fs.writeFileSync(path.resolve(options.profile), JSON.stringify((await call('Profiler.stop')).profile));
          for (const key of ['LayoutCount', 'LayoutDuration', 'RecalcStyleCount', 'RecalcStyleDuration']) result[key] = end[key] - start[key];
          if (trial === 4 && options.workload !== 'overview') result.dom = await evaluate(`(()=>{const status=document.querySelector('#status'),buttons=[...status.querySelectorAll('button')],observer=new MutationObserver(()=>{});observer.observe(status,{childList:true});run${scenario}();const replacements=observer.takeRecords().length;observer.disconnect();return {statusReplacements:replacements,statusButtonsRetained:buttons.every(button=>button.isConnected)};})()`);
          result.validation = await evaluate(options.workload === 'overview' ? 'verifyOverview()' : 'verifyResize()');
          if (options.workload === 'updates') result.validation.steps = 120;
          if (trial === 4 && options.workload === 'overview' && options.output) {
            const screenshot = await call('Page.captureScreenshot', { format: 'png', captureBeyondViewport: false });
            fs.writeFileSync(path.resolve(options.output).replace(/\.json$/, '') + '-' + name + '.png', Buffer.from(screenshot.data, 'base64'));
          }
          if (trial >= 0) runs.push({ trial, version: name, ...result });
          console.error(JSON.stringify({ trial, version: name, ...result }));
          continue;
        }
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
    const summary = options.workload === 'previews' ? Object.fromEntries(['before','after'].map(name=>{
      const selected=runs.filter(run=>run.version===name);
      return [name,Object.fromEntries(['browser','app'].map(mode=>[mode,Object.fromEntries(['requests','imageDecodes','nativePaints'].map(key=>[key,median(selected.map(run=>run[mode][key]))]))]))];
    })) : Object.fromEntries(['before', 'after'].map(name => {
      const selected = runs.filter(run => run.version === name);
      const keys = options.workload && options.workload !== 'startup' ? ['ms', 'LayoutCount', 'LayoutDuration', 'RecalcStyleCount', 'RecalcStyleDuration', ...(options.workload === 'overview' ? ['canvasClears'] : [])] : ['ms', 'heapBytes', 'parsers', 'renderers', 'nodes', 'canvases', 'canvasPixels'];
      return [name, Object.fromEntries(keys.map(key => [key, median(selected.map(run => run[key]))]))];
    }));
    const result = { browser: version.product, baseline,
      workload: options.workload === 'previews' ? 'Two seconds in Overview with a browser or native-app sidebar, 10 Hz metadata/output; five alternating fresh-page trials after warmup' : options.workload === 'overview' ? '50 metadata updates in a stationary Overview of 64 terminals across 16 sessions; five alternating fresh-page trials after warmup' : options.workload === 'updates' ? '120 identical fresh metadata snapshots with 16 visible terminals; five alternating fresh-page trials after warmup' : options.workload === 'resize' ? '60 alternating resizes of 16 visible terminals with scrollback; five alternating fresh-page trials after warmup' : '64 terminals across 16 sessions, four visible; five alternating fresh-page trials after warmup',
      measurement: options.workload === 'previews' ? 'Actual frontend, DOM and image decoding; simulated frame replies with changing 640x360 pixels after 10 ms. Counts new frame requests, Image creations and native-canvas paints during Overview. No native capture or Go bridge. Verifies live terminal output and preview resumption.' : options.workload && options.workload !== 'startup' ? 'Synchronous state application, xterm resize and forced layout; Chromium layout/style counters. No Go bridge, PTY or asynchronous paint. Every run verifies parser identity, exact scrollback contents and final geometry.' : 'Synchronous first state application plus forced layout; JS heap growth after GC; canvas backing pixels exclude browser/GPU allocation overhead. No Go bridge/native process. Font measurement excluded equally. Every run verifies hidden output/resize/first reveal and overview parser identity.', summary, runs };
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
