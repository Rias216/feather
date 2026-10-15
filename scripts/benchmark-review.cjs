const fs = require('node:fs');
const path = require('node:path');
const http = require('node:http');
const os = require('node:os');
const { spawn, execFileSync } = require('node:child_process');
const root = path.resolve(__dirname, '..');
const usage = `Usage: node scripts/benchmark-review.cjs [--baseline PATH_OR_REF] [--browser PATH] [--output PATH]

Compare the current Git Review renderer with a baseline in a private headless
Chrome/Edge profile. Default baseline: git show HEAD:internal/gui/assets/git.js.
--baseline accepts an existing file, Git revision, or revision:path specifier.
Browser selection: --browser, CHROME_PATH, then installed Chrome/Edge/Chromium.
Requires Node.js 22+ and Git when using a revision. No package dependencies.

Workload: 24 open files x 300 diff lines in an intentionally tall review viewport
(all rows eligible); 24 sequential replies, then 50 unchanged
snapshots; five alternating trials after warming both versions. Timings measure
synchronous renderer JavaScript and forced DOM/layout work. They exclude the
bridge, terminal rendering, asynchronous paint and whole-process CPU usage.
JSON results go to stdout and optionally --output; progress goes to stderr.
`;
const options = {};
for (let index = 2; index < process.argv.length; index++) {
 const arg = process.argv[index];
 if (arg === '--help' || arg === '-h') { console.log(usage); process.exit(0); }
 if (!['--baseline', '--browser', '--output'].includes(arg) || !process.argv[index + 1]) {
  console.error(usage); process.exit(1);
 }
 options[arg.slice(2)] = process.argv[++index];
}
if (typeof WebSocket !== 'function' || typeof fetch !== 'function') {
 console.error('Node.js 22+ is required.'); process.exit(1);
}
function findBrowser() {
 const requested = options.browser || process.env.CHROME_PATH;
 const names = requested ? [requested] : ['google-chrome', 'chrome', 'chromium', 'chromium-browser', 'microsoft-edge', 'msedge'];
 const candidates = requested ? [requested] : [];
 if (!requested && process.platform === 'win32') {
  for (const base of [process.env.ProgramFiles, process.env['ProgramFiles(x86)'], process.env.LOCALAPPDATA].filter(Boolean)) {
   candidates.push(path.join(base, 'Google', 'Chrome', 'Application', 'chrome.exe'), path.join(base, 'Microsoft', 'Edge', 'Application', 'msedge.exe'));
  }
 }
 if (!requested && process.platform === 'darwin') candidates.push('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', '/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge');
 for (const directory of (process.env.PATH || '').split(path.delimiter)) {
  for (const name of names) candidates.push(path.join(directory, process.platform === 'win32' && !name.endsWith('.exe') ? name + '.exe' : name));
 }
 const binary = candidates.find(candidate => { try { return fs.statSync(candidate).isFile(); } catch { return false; } });
 if (!binary) throw Error('Chrome/Edge/Chromium not found. Supply --browser PATH or CHROME_PATH.');
 return path.resolve(binary);
}
const baselineInput = options.baseline || 'HEAD';
let baselineSource;
try {
 baselineSource = fs.existsSync(baselineInput) && fs.statSync(baselineInput).isFile()
  ? fs.readFileSync(baselineInput, 'utf8')
  : execFileSync('git', ['show', baselineInput.includes(':') ? baselineInput : baselineInput + ':internal/gui/assets/git.js'], { cwd: root, encoding: 'utf8', windowsHide: true, maxBuffer: 5 * 1024 * 1024 });
} catch (error) { console.error('Cannot read baseline: ' + error.message); process.exit(1); }
let browserBinary;
try { browserBinary = findBrowser(); } catch (error) { console.error(error.message); process.exit(1); }
const profilePrefix = path.join(path.resolve(os.tmpdir()), 'feather-review-bench-');
const profile = fs.mkdtempSync(profilePrefix);
const html = `<!doctype html><html><head><link rel="stylesheet" href="/style.css"><link rel="stylesheet" href="/workspace.css"><style>
#sidebar {position:static;width:700px;height:200000px} #side-views {height:200000px} .git-review-scroll {flex:0 0 180000px;height:180000px;overflow:auto} [hidden]{display:none!important}
</style></head><body><aside id="sidebar"><div id="side-views"><div id="changes"></div></div></aside><script type="module">
const modules={before:await import('/before.js'),after:await import('/after.js')};
window.benchWork={diffs:0,html:0,characters:0};
const descriptor=Object.getOwnPropertyDescriptor(Element.prototype,'innerHTML');
Object.defineProperty(Element.prototype,'innerHTML',{...descriptor,set(value){benchWork.html++;benchWork.characters+=value.length;descriptor.set.call(this,value)}});
window.runBenchmark=(version,mountChanges=false)=>{
 const sent=[];const panel=modules[version].createGitPanel({send:message=>sent.push(message)});
 const count=24,lines=300;
 const side={open:true,tab:'review',space:{path:'/fixture'},repo:{git:true,root:'/fixture',session:'fixture',branch:'main',head:'initial',total:count,changed:count,staged:0,
 files:Array.from({length:count},(_,i)=>({path:'src/file-'+i+'.js',code:'M',unstaged:true}))}};
 if(mountChanges)panel.update(document.querySelector('#changes'),{...side,tab:'tiles'});
 panel.setContext(structuredClone(side));
 document.querySelector('.git-review-fold').click();document.querySelector('.git-review-fold').click();
 const column=document.querySelector('.git-review-scroll');
 const diff='@@ -1,150 +1,150 @@\\n'+Array.from({length:lines},(_,i)=>(i%2?'+':'-')+'const line'+i+' = "example & <value>";').join('\\n');
 const reset=()=>Object.assign(benchWork,{diffs:0,html:0,characters:0});
 reset();let firstLine,retained=0;let started=performance.now();
 for(let i=0;i<count;i++){
  const request=sent.filter(request=>request.action==='diff')[i];
  if(!request)throw Error('bounded diff queue did not advance to file '+i);
  panel.handleResult({...request,ok:true,diff});
  column.getBoundingClientRect();
  if(i===0)firstLine=document.querySelector('.git-line-text');
  else if(firstLine.isConnected)retained++;
 }
 const load={ms:performance.now()-started,...benchWork,retainedAfterLaterReplies:retained,totalLaterReplies:count-1};
 const frames=Array.from({length:50},()=>structuredClone(side));
 const snapshotLine=document.querySelector('.git-line-text');
 column.getBoundingClientRect();reset();started=performance.now();
 for(const frame of frames)panel.setContext(frame);
 const repeat={usPerState:(performance.now()-started)*1000/frames.length,...benchWork,firstLineRetained:snapshotLine.isConnected};
 const nodes=document.querySelectorAll('*').length;
 panel.destroy();return {version,mountChanges,load,repeat,nodes};
};
window.benchReady=true;
</script></body></html>`;
const assets = path.join(root, 'internal', 'gui', 'assets');
const server=http.createServer((req,res)=>{
 if(req.url==='/'){res.setHeader('Content-Type','text/html');res.end(html);return;}
 if(req.url==='/before.js'||req.url==='/after.js'){
  const source=(req.url==='/before.js'?baselineSource:fs.readFileSync(path.join(assets,'git.js'),'utf8'))
    .replace('function reviewDiffHTML(diff) {','function reviewDiffHTML(diff) { window.benchWork.diffs++;');
  res.setHeader('Content-Type','text/javascript');res.end(source);return;
 }
 const name=req.url.slice(1);if(!['style.css','workspace.css'].includes(name)){res.statusCode=404;res.end();return;}
 res.setHeader('Content-Type','text/css');res.end(fs.readFileSync(path.join(assets,name)));
});
const pause=ms=>new Promise(resolve=>setTimeout(resolve,ms));
async function main(){
 await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve));
 const chrome=spawn(browserBinary,[
  '--headless','--disable-gpu','--no-first-run','--no-default-browser-check','--remote-debugging-port=0',
  '--user-data-dir='+profile,'about:blank'
 ],{windowsHide:true,stdio:'ignore'});
 let ws, launchError;
 chrome.on('error', error => { launchError = error; });
 const exited = new Promise(resolve => chrome.once('exit', resolve));
 try{
  const portFile=path.join(profile,'DevToolsActivePort');
  for(let i=0;!fs.existsSync(portFile)&&i<500;i++)await pause(20);
  if (launchError) throw launchError;
  if (!fs.existsSync(portFile)) throw Error('Browser did not publish its private debugging port within 10 seconds.');
  const port=Number(fs.readFileSync(portFile,'utf8').split('\n')[0]);
  const tabs=await (await fetch('http://127.0.0.1:'+port+'/json/list')).json();
  const target=tabs.find(tab=>tab.type==='page'&&tab.url==='about:blank');
  if(!target)throw Error('private benchmark page target unavailable');
  ws=new WebSocket(target.webSocketDebuggerUrl);await new Promise((resolve,reject)=>{ws.onopen=resolve;ws.onerror=reject});
  let serial=0;const pending=new Map();
  ws.onmessage=event=>{const message=JSON.parse(event.data);if(message.method==='Runtime.exceptionThrown')console.error(JSON.stringify(message.params));const entry=pending.get(message.id);if(entry){pending.delete(message.id);message.error?entry.reject(message.error):entry.resolve(message.result)}};
  ws.onclose=()=>{for(const entry of pending.values())entry.reject(Error('Private browser connection closed.'));pending.clear();};
  const call=(method,params={})=>new Promise((resolve,reject)=>{
   const id=++serial;
   const timer=setTimeout(()=>{pending.delete(id);reject(Error('Browser command timed out: '+method));},120000);
   pending.set(id,{resolve:value=>{clearTimeout(timer);resolve(value);},reject:error=>{clearTimeout(timer);reject(error);}});
   ws.send(JSON.stringify({id,method,params}));
  });
  const evaluate=async expression=>{const result=await call('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true});if(result.exceptionDetails)throw result.exceptionDetails;return result.result.value};
  await call('Runtime.enable');
  await call('Page.navigate',{url:'http://127.0.0.1:'+server.address().port+'/'});
  for(let i=0;i<100&&!await evaluate('window.benchReady===true');i++)await pause(20);
  if(!await evaluate('window.benchReady===true'))throw Error('benchmark module did not initialize');
  const version=await call('Browser.getVersion');
  const runs=[];
  // Warm both module and DOM paths before recording alternating trials.
  await evaluate('runBenchmark("before")');await evaluate('runBenchmark("after")');
  for(let trial=0;trial<5;trial++){
   for(const name of trial%2?['after','before']:['before','after']){
    await call('HeapProfiler.collectGarbage');
    const result=await evaluate('runBenchmark('+JSON.stringify(name)+')');runs.push({trial,...result});
    console.error(JSON.stringify({progress:true,trial,version:name,loadMs:result.load.ms,repeatUs:result.repeat.usPerState}));
   }
  }
  const median=values=>values.sort((a,b)=>a-b)[Math.floor(values.length/2)];
  const summary=Object.fromEntries(['before','after'].map(name=>{const selected=runs.filter(run=>run.version===name);return [name,{
   loadMs:median(selected.map(run=>run.load.ms)),repeatUsPerState:median(selected.map(run=>run.repeat.usPerState)),
   loadDiffParses:selected[0].load.diffs,repeatDiffParses:selected[0].repeat.diffs,
   loadHTMLWrites:selected[0].load.html,repeatHTMLWrites:selected[0].repeat.html,
   retainedLaterReplies:selected[0].load.retainedAfterLaterReplies,firstLineRetainedAfterSnapshots:selected[0].repeat.firstLineRetained
  }]}));
  const result={browser:version.product,baseline:baselineInput,measurement:'Synchronous Git renderer JavaScript and forced DOM/layout work; excludes bridge, terminals, asynchronous paint and whole-process CPU.',workload:'24 open files x 300 lines in a deliberately tall scroller making all rows eligible; 24 sequential replies + 50 unchanged snapshots; 5 alternating trials after warmup',summary,runs};
  if(options.output)fs.writeFileSync(path.resolve(options.output),JSON.stringify(result,null,2));
  console.log(JSON.stringify(result));
  try { await call('Browser.close'); } catch { /* Chrome can close before acknowledging. */ }
 }finally{
  ws?.close();if(chrome.exitCode===null)chrome.kill();
  await Promise.race([exited,pause(5000)]);
  server.close();
  // Only remove this invocation's mkdtemp directory, never a supplied profile.
  if(path.dirname(profile)!==path.resolve(os.tmpdir())||!path.basename(profile).startsWith('feather-review-bench-'))throw Error('Unexpected private profile path: '+profile);
  try { fs.rmSync(profile,{recursive:true,force:true,maxRetries:10,retryDelay:100}); }
  catch(error){console.error('Could not remove private profile '+profile+': '+error.message);}
 }
}
main().catch(error=>{console.error(error);server.close();process.exitCode=1});
