// Compare the bundled terminal renderer with a saved baseline in a real browser.
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const http = require('node:http');
const {spawn,execFileSync} = require('node:child_process');
const root = path.resolve(__dirname, '..');
const assets = path.join(root, 'internal/gui/assets');
const options = {gpu:'enabled'};
for (let i = 2; i < process.argv.length; i++) {
  const key = process.argv[i];
  if (!['--baseline', '--browser', '--output','--gpu'].includes(key) || !process.argv[i + 1]) throw Error('Usage: node scripts/test-terminal-canvas.cjs --baseline PATH_OR_REF [--browser PATH] [--output PATH] [--gpu enabled|disabled]');
  options[key.slice(2)] = process.argv[++i];
}
if (!options.baseline) throw Error('--baseline is required');
if(!['enabled','disabled'].includes(options.gpu))throw Error('--gpu must be enabled or disabled');
const baseline = fs.existsSync(options.baseline) && fs.statSync(options.baseline).isFile()
  ? fs.readFileSync(path.resolve(options.baseline))
  : execFileSync('git', ['show', options.baseline + ':internal/gui/assets/vendor/xterm-addon-canvas.js'], {cwd:root,windowsHide:true});
const candidates = [options.browser, process.env.CHROME_PATH];
for (const base of [process.env.ProgramFiles, process.env['ProgramFiles(x86)'], process.env.LOCALAPPDATA].filter(Boolean)) {
  candidates.push(path.join(base, 'Google/Chrome/Application/chrome.exe'), path.join(base, 'Microsoft/Edge/Application/msedge.exe'));
}
for (const base of (process.env.PATH || '').split(path.delimiter)) for (const name of ['google-chrome', 'chrome', 'chromium', 'chromium-browser', 'msedge']) candidates.push(path.join(base, name + (process.platform === 'win32' ? '.exe' : '')));
candidates.push('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome');
const browser = candidates.filter(Boolean).find(file => { try { return fs.statSync(file).isFile(); } catch { return false; } });
if (!browser) throw Error('Chrome/Edge/Chromium not found; supply --browser PATH');
const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'feather-canvas-'));
const fixture = `<!doctype html><html><head><style>
@font-face{font-family:Fixture;src:url('/fonts/JetBrainsMono-Regular.woff2')}@font-face{font-family:Fixture;src:url('/fonts/JetBrainsMono-Bold.woff2');font-weight:700}
body{background:#161718;margin:0}.pair{display:flex}.before,.after{width:750px;padding:0}
</style><link rel="stylesheet" href="/vendor/xterm.css"></head><body>
<script src="/vendor/xterm.js"></script><script src="/baseline.js"></script><script>window.BeforeAddon=CanvasAddon.CanvasAddon</script>
<script src="/vendor/xterm-addon-canvas.js"></script><script>
const frame=()=>new Promise(requestAnimationFrame);
const settle=async()=>{await frame();await frame();await frame()};
const counts={before:{},after:{}};
for(const name of ['save','restore','clip','drawImage']){
 const original=CanvasRenderingContext2D.prototype[name];
 CanvasRenderingContext2D.prototype[name]=function(...args){const version=this.canvas.closest('.before')?'before':this.canvas.closest('.after')?'after':null;if(version)counts[version][name]=(counts[version][name]||0)+1;return original.apply(this,args)};
}
window.runCase=async variant=>{
 await document.fonts.load('14px Fixture');await document.fonts.load('700 14px Fixture');
 const pair=document.createElement('div');pair.className='pair';document.body.append(pair);
 const terms=[];const results=[];
 for(const [name,Addon] of [['before',BeforeAddon],['after',CanvasAddon.CanvasAddon]]){
  const host=document.createElement('div');host.className=name;pair.append(host);
  const term=new Terminal({cols:70,rows:16,fontFamily:'Fixture,Consolas,monospace',fontSize:14,lineHeight:1.25,letterSpacing:variant?0.4:0,scrollback:300,
   cursorBlink:false,customGlyphs:true,rescaleOverlappingGlyphs:!!variant,allowProposedApi:true,allowTransparency:true,
   theme:{background:'#161718',foreground:'#d9dce3',cursor:'#abdefe',selectionBackground:'#345678aa',selectionInactiveBackground:'#345678aa'}});
  term.open(host);const addon=new Addon();term.loadAddon(addon);
  term.registerCharacterJoiner(text=>{const index=text.indexOf('->');return index<0?[]:[[index,index+2]]});
  terms.push({term,addon,host});
 }
 const write=async text=>{await Promise.all(terms.map(({term})=>new Promise(resolve=>term.write(text,resolve))));await settle()};
 const snapshot=async({term,host})=>{term.focus();term.refresh(0,term.rows-1);await settle();return [...host.querySelectorAll('canvas')].map(canvas=>({name:canvas.className,width:canvas.width,height:canvas.height,pixels:canvas.getContext('2d').getImageData(0,0,canvas.width,canvas.height).data}))};
 const compare=async scene=>{
  const before=await snapshot(terms[0]),after=await snapshot(terms[1]);
  if(before.length!==after.length)throw Error('Canvas layer count differs');
  let checked=0;
  for(let i=0;i<before.length;i++){
   const a=before[i],b=after[i];if(a.width!==b.width||a.height!==b.height||a.name!==b.name)throw Error('Canvas geometry differs: '+scene);
   for(let j=0;j<a.pixels.length;j++)if(a.pixels[j]!==b.pixels[j])throw Error('Pixel differs: '+JSON.stringify({scene,variant,layer:a.name,offset:j,before:a.pixels[j],after:b.pixels[j],dpr:devicePixelRatio}));
   checked+=a.pixels.length;
  }
  results.push({scene,bytesCompared:checked,layers:before.length});
 };
 try{
  await write('ASCII 0123456789  ->  ffi WW ii  /\\\\\\r\\n'+
   '\\x1b[1mBold\\x1b[0m \\x1b[3mItalic fWy\\x1b[0m \\x1b[2mDim\\x1b[0m \\x1b[4mUnderline\\x1b[0m \\x1b[9mStrike\\x1b[0m\\r\\n'+
   '\\x1b[38;2;255;90;30mRGB foreground\\x1b[48;2;20;90;180m + background \\x1b[0m\\r\\n'+
   '\\x1b[7mInverse\\x1b[0m \\x1b[31;44mANSI red on blue\\x1b[0m \\x1b[8mHidden\\x1b[0m\\r\\n'+
   'Wide: 中文 日本語 한글  emoji: 🙂 🚀 👩🏽‍💻\\r\\nCombining: é Å j̣ Z̶  tall: A̍̍ g̲\\r\\n'+
   '┌────────┬────────┐ ╔════╗ ░▒▓█ ▀▄▌▐ ┃━╋ ╭─╮\\r\\n│ Box    │ glyphs │ ║ ◇  ║ ◢◣◤◥ ⠿⡟⢿\\r\\n└────────┴────────┘ ╚════╝    \\r\\n'+
   'Overlaps: \\x1b[3mWf漢Á\\x1b[0m  joined -> arrow  trailing\\r\\n');
  await new Promise(resolve=>setTimeout(resolve,160));await compare('glyphs');
  terms.forEach(({term})=>term.select(3,1,130));await compare('selection');
  terms.forEach(({term})=>{const marker=term.registerMarker(-3);if(!marker)throw Error('Decoration marker missing');if(!term.registerDecoration({marker,x:3,width:19,backgroundColor:'#704020',foregroundColor:'#eedd99',layer:'top'}))throw Error('Decoration missing')});
  await compare('decorations');
  await write('\\x1b[3;5H\\x1b[1;3;38;2;240;200;70moverwrite 漢字 é\\x1b[0m\\x1b[5;20H***\\x1b[11;1H');await compare('partial-update');
  terms.forEach(({term})=>{term.clearSelection();term.options.cursorStyle='underline'});await compare('underline-cursor');
  terms.forEach(({term})=>{term.options.cursorStyle='bar';term.resize(51,12)});await write('\\x1b[11;1Hresize 界🙂 test\\r\\nlast row');await compare('resized-bar-cursor');
  await write(Array.from({length:70},(_,i)=>'scroll '+i+' \\x1b[3'+(i%8)+'mline\\x1b[0m '+'.'.repeat(30)+'\\r\\n').join(''));
  terms.forEach(({term})=>term.scrollLines(-15));await compare('scrollback');
  terms.forEach(({term})=>{term.scrollToBottom();term.options.theme={background:'#233144aa',foreground:'#ddffaa',cursor:'#ffaa77',selectionBackground:'#9f5d5daa'};term.options.lineHeight=1.1});
  await write('\\x1b[2J\\x1b[Hnew theme, transparent background\\r\\n\\x1b[1;3mÉy漢字 ffi ->\\x1b[0m\\r\\n┌─────┐\\r\\n└─────┘');await compare('theme-and-line-height');
  counts.before={};counts.after={};terms.forEach(({term})=>term.refresh(0,term.rows-1));await settle();
  return {dpr:devicePixelRatio,variant,results,work:structuredClone(counts)};
 }finally{for(const {term,addon} of terms){addon.dispose();term.dispose()}pair.remove()}
};
window.ready=true;
</script></body></html>`;
const server = http.createServer((req, res) => {
  const url = new URL(req.url, 'http://127.0.0.1');
  if (url.pathname === '/') { res.setHeader('Content-Type', 'text/html'); res.end(fixture); return; }
  if (url.pathname === '/baseline.js') { res.setHeader('Content-Type', 'text/javascript'); res.end(baseline); return; }
  const file = path.join(assets, url.pathname.slice(1));
  if (!file.startsWith(assets + path.sep)) { res.writeHead(400).end(); return; }
  try { res.setHeader('Content-Type',file.endsWith('.js')?'text/javascript':file.endsWith('.css')?'text/css':'font/woff2');res.end(fs.readFileSync(file)); } catch { res.writeHead(404).end(); }
});
const pause = ms => new Promise(resolve => setTimeout(resolve, ms));
async function main() {
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const chrome = spawn(browser, ['--headless',...(options.gpu==='disabled'?['--disable-gpu']:[]),'--no-first-run', '--no-default-browser-check', '--remote-debugging-port=0', '--window-size=1600,1000', '--user-data-dir=' + profile, 'about:blank'], {windowsHide:true, stdio:'ignore'});
  let launchError;chrome.on('error',error=>{launchError=error});
  const exited = new Promise(resolve => chrome.once('exit', resolve));
  let ws;
  try {
    let port;
    for (let i = 0; !port && i < 500; i++) { if(launchError)throw launchError;if(chrome.exitCode!==null)throw Error('Private browser exited: '+chrome.exitCode);try { port = Number(fs.readFileSync(path.join(profile,'DevToolsActivePort'),'utf8').split('\n')[0]); } catch {} if (!port) await pause(20); }
    if (!port) throw Error('Private browser debugging port unavailable');
    const targets = await (await fetch('http://127.0.0.1:' + port + '/json/list')).json();
    ws = new WebSocket(targets.find(t => t.type === 'page').webSocketDebuggerUrl);
    await new Promise((resolve,reject) => { ws.onopen=resolve; ws.onerror=reject; });
    let serial=0; const pending=new Map();
    ws.onmessage=event=>{const reply=JSON.parse(event.data),entry=pending.get(reply.id);if(entry){pending.delete(reply.id);reply.error?entry.reject(reply.error):entry.resolve(reply.result)}};
    ws.onclose=()=>{for(const entry of pending.values())entry.reject(Error('Browser closed'));pending.clear()};
    const call=(method,params={})=>new Promise((resolve,reject)=>{const id=++serial,timer=setTimeout(()=>{pending.delete(id);reject(Error('Browser command timed out: '+method))},30000);pending.set(id,{resolve:v=>{clearTimeout(timer);resolve(v)},reject:e=>{clearTimeout(timer);reject(e)}});ws.send(JSON.stringify({id,method,params}))});
    const evaluate=async expression=>{const reply=await call('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true});if(reply.exceptionDetails)throw Error(JSON.stringify(reply.exceptionDetails));return reply.result.value};
    await call('Page.navigate',{url:'http://127.0.0.1:'+server.address().port+'/'});
    for(let i=0;i<200&&!await evaluate('window.ready===true');i++)await pause(20);
    if(!await evaluate('window.ready===true'))throw Error('Canvas fixture failed to initialize');
    const cases=[];
    for(const dpr of [1,1.25,1.5,2]){
      await call('Emulation.setDeviceMetricsOverride',{width:1600,height:1000,deviceScaleFactor:dpr,mobile:false});
      for(const variant of [0,1]){const result=await evaluate('runCase('+variant+')');cases.push(result);console.error(JSON.stringify({dpr,variant,scenes:result.results.length,work:result.work}))}
    }
    const bytesCompared=cases.reduce((n,c)=>n+c.results.reduce((n,r)=>n+r.bytesCompared,0),0);
    const result={browser:(await call('Browser.getVersion')).product,gpu:options.gpu,baseline:options.baseline,identical:true,bytesCompared,cases};
    if(options.output)fs.writeFileSync(path.resolve(options.output),JSON.stringify(result,null,2));
    console.log(JSON.stringify({cases:cases.length,scenes:cases.reduce((n,c)=>n+c.results.length,0),bytesCompared,identical:true}));
    try{await call('Browser.close')}catch{}
  }finally{
    ws?.close();if(chrome.exitCode===null)chrome.kill();await Promise.race([exited,pause(5000)]);server.close();
    if(path.dirname(profile)!==path.resolve(os.tmpdir())||!path.basename(profile).startsWith('feather-canvas-'))throw Error('Unexpected private profile path');
    fs.rmSync(profile,{recursive:true,force:true,maxRetries:10,retryDelay:100});
  }
}
main().catch(error=>{console.error(error);server.close();process.exitCode=1});
