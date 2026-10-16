// Run disposable Feather windows with real WebView2, Go input routing and ConPTY.
// Only the profiling builds receive a debugging port; release settings are untouched.
const fs=require('node:fs');
const path=require('node:path');
const os=require('node:os');
const net=require('node:net');
const {spawn,execFileSync}=require('node:child_process');
const {createHash}=require('node:crypto');
const root=path.resolve(__dirname,'..');
const options={baseline:'HEAD',trials:5,samples:35};
for(let i=2;i<process.argv.length;i++){
 const arg=process.argv[i];
 if(!['--baseline','--trials','--samples','--output','--profile'].includes(arg)||!process.argv[i+1])throw Error('Usage: node scripts/benchmark-workflow.cjs [--baseline PATH_OR_REF] [--trials N] [--samples N] [--output PATH] [--profile PATH]');
 options[arg.slice(2)]=process.argv[++i];
}
for(const key of ['trials','samples']){options[key]=Number(options[key]);if(!Number.isInteger(options[key])||options[key]<1||options[key]>200)throw Error('Invalid --'+key)}
if(process.platform!=='win32')throw Error('This workflow benchmark requires Windows, WebView2, Go and Node.js 22+');
const sha256=bytes=>createHash('sha256').update(bytes).digest('hex');

async function runOne(executable,expectedRendererHash,profile){
const temporary=fs.mkdtempSync(path.join(os.tmpdir(),'feather-workflow-'));
const config=path.join(temporary,'config.toml'),program=path.join(temporary,'echo.cjs');
fs.writeFileSync(program,`
process.stdin.setRawMode(true);process.stdin.resume();
let sequence=0,flood=false,blocked=false,tick=0;
process.stdout.write('\\x1b[2J\\x1b[HBENCH_READY\\r\\n');
process.stdin.on('data',bytes=>{for(const ch of bytes.toString('utf8')){
 if(ch==='~'){flood=!flood;process.stdout.write('BENCH_FLOOD '+flood+'\\r\\n');}
 else process.stdout.write('BENCH_ACK '+(++sequence)+' '+ch+'\\r\\n');
}});
process.stdout.on('drain',()=>blocked=false);
setInterval(()=>{if(!flood||blocked)return;blocked=!process.stdout.write(
 ('\\x1b[36mbuild '+(++tick)+' '+'.'.repeat(48)+'\\x1b[0m\\r\\n').repeat(16));},10);
`);
const tomlString=s=>"'"+s.replaceAll('\\','/')+"'";
fs.writeFileSync(config,`[gui]\ncols=150\nrows=38\n[sidebar]\nopen=false\n[[agent]]\nname='fixture'\ncmd=[${tomlString(process.execPath)},${tomlString(program)}]\n`);
const wait=ms=>new Promise(r=>setTimeout(r,ms));
const until=async(predicate,label)=>{const deadline=Date.now()+20000;while(Date.now()<deadline){const v=await predicate();if(v)return v;await wait(20);}throw Error('Timed out: '+label)};
let child,ws;
const pending=new Map();let serial=0;
const call=(method,params={})=>new Promise((resolve,reject)=>{
 const id=++serial,timer=setTimeout(()=>{pending.delete(id);reject(Error('CDP timed out: '+method));},20000);
 pending.set(id,{resolve:v=>{clearTimeout(timer);resolve(v)},reject:e=>{clearTimeout(timer);reject(e)}});
 ws.send(JSON.stringify({id,method,params}));
});
const evaluate=async expression=>{const reply=await call('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true});if(reply.exceptionDetails)throw Error(JSON.stringify(reply.exceptionDetails));return reply.result.value};
async function main(){
 const server=net.createServer();await new Promise(r=>server.listen(0,'127.0.0.1',r));const port=server.address().port;await new Promise(r=>server.close(r));
 child=spawn(executable,['--gui','fixture','fixture','fixture','fixture'],{cwd:temporary,windowsHide:true,env:{...process.env,APPDATA:temporary,FEATHER_CONFIG:config,FEATHER_DETACHED:'1',FEATHER_WORKFLOW_DEBUG_PORT:String(port)},stdio:['ignore','ignore','pipe']});
 let errors='';child.stderr.on('data',bytes=>{errors=(errors+bytes).slice(-6000)});
 await new Promise((resolve,reject)=>{child.once('spawn',resolve);child.once('error',reject)});
 const target=await until(async()=>{
  if(child.exitCode!==null)throw Error('Feather exited '+child.exitCode+': '+errors);
  try{return(await(await fetch('http://127.0.0.1:'+port+'/json/list')).json()).find(t=>t.type==='page')}catch{return false}
 },'WebView2 endpoint');
 ws=new WebSocket(target.webSocketDebuggerUrl);await new Promise((r,j)=>{ws.onopen=r;ws.onerror=j});
 ws.onmessage=event=>{const reply=JSON.parse(event.data);const entry=pending.get(reply.id);if(entry){pending.delete(reply.id);reply.error?entry.reject(reply.error):entry.resolve(reply.result)}};
 ws.onclose=()=>{for(const p of pending.values())p.reject(Error('WebView2 disconnected'));pending.clear()};
 await call('Runtime.enable');await call('Performance.enable');
 await until(()=>evaluate("document.querySelectorAll('#cards .xterm').length===4"),'four real terminals');
 const rendererHash=sha256(await evaluate("fetch('/vendor/xterm-addon-canvas.js').then(r=>r.text())"));
 if(rendererHash!==expectedRendererHash)throw Error('Profiling executable embedded the wrong renderer: '+rendererHash);
 const proto=await call('Runtime.evaluate',{expression:'window.Terminal.prototype'});
 const objects=await call('Runtime.queryObjects',{prototypeObjectId:proto.result.objectId});
 await call('Runtime.callFunctionOn',{objectId:objects.objects.objectId,functionDeclaration:`function(){window.workflowTerms=this.filter(t=>t.element?.isConnected);return window.workflowTerms.length}`,returnByValue:true});
 await evaluate(`(()=>{
  window.workflowRecords=[];window.workflowPending=null;window.workflowBytes=0;window.workflowLongTasks=[];window.workflowGaps=[];
  let lastFrame=performance.now();const frame=now=>{if(now-lastFrame>50)workflowGaps.push(now-lastFrame);lastFrame=now;requestAnimationFrame(frame)};requestAnimationFrame(frame);
  new PerformanceObserver(list=>workflowLongTasks.push(...list.getEntries().map(e=>({start:e.startTime,duration:e.duration})))).observe({type:'longtask'});
  window.workflowAck=term=>{const b=term.buffer.active;for(let i=b.length-1;i>=Math.max(0,b.length-150);i--){const m=b.getLine(i)?.translateToString(true).match(/BENCH_ACK (\\d+)/);if(m)return Number(m[1])}return 0};
  for(const term of workflowTerms){
   const original=term.write.bind(term);term.write=(bytes,callback)=>{workflowBytes+=bytes.length;return original(bytes,callback)};
   term.workflowSequence=0;
   term.onWriteParsed(()=>{const p=workflowPending;if(p&&p.term===term&&p.started&&!p.parsed){const ack=workflowAck(term);if(ack===p.sequence)p.parsed=performance.now();else if(ack>p.sequence){workflowPending=null;p.reject(Error('Input sequence skipped: '+p.sequence+' to '+ack))}}});
   term.onRender(()=>{const p=workflowPending;if(!p||p.term!==term||!p.parsed)return;const now=performance.now();const record={parsedMs:p.parsed-p.started,renderMs:now-p.started,sequence:p.sequence};p.term.workflowSequence=p.sequence;workflowRecords.push(record);workflowPending=null;p.resolve(record)});
  }
  document.addEventListener('keydown',e=>{if(e.key==='a'&&workflowPending)workflowPending.started=performance.now()},true);
  window.workflowArm=()=>{const term=workflowTerms.find(t=>t.element.closest('.card').classList.contains('focused'));if(!term)throw Error('No focused terminal');if(workflowPending)throw Error('Previous key still pending');window.workflowNext=new Promise((resolve,reject)=>workflowPending={term,sequence:term.workflowSequence+1,resolve,reject});return workflowPending.sequence};
  return workflowTerms.map(t=>({id:t.element.closest('.card').dataset.id,cols:t.cols,rows:t.rows}));
 })()`);
 try{await until(()=>evaluate("workflowTerms.every(t=>{const b=t.buffer.active;return Array.from({length:b.length},(_,i)=>b.getLine(i)?.translateToString(true)||'').join(' ').includes('BENCH_READY')})"),'fixture ready');}
 catch(error){console.error(await evaluate("workflowTerms.map(t=>{const b=t.buffer.active;return Array.from({length:b.length},(_,i)=>b.getLine(i)?.translateToString(true)||'')})"));throw error}
 const key=async k=>{await call('Input.dispatchKeyEvent',{type:'keyDown',key:k,code:k==='a'?'KeyA':'Backquote',text:k,windowsVirtualKeyCode:k==='a'?65:192});await call('Input.dispatchKeyEvent',{type:'keyUp',key:k,code:k==='a'?'KeyA':'Backquote',windowsVirtualKeyCode:k==='a'?65:192})};
 const focus=async id=>{await evaluate(`import('/wails/runtime.js').then(({System})=>System.invoke(JSON.stringify({t:'focus',id:${JSON.stringify(Number(id))}})))`);await until(()=>evaluate(`document.querySelector('.card[data-id="${id}"]')?.classList.contains('focused')`),'focus '+id)};
 const metrics=async()=>Object.fromEntries((await call('Performance.getMetrics')).metrics.map(m=>[m.name,m.value]));
 const version=await call('Browser.getVersion');const phases=[];
 if(profile){await call('Profiler.enable');await call('Profiler.start')}
 for(const phase of ['idle','output']){
  if(phase==='output'){
   const ids=await evaluate('workflowTerms.map(t=>t.element.closest(".card").dataset.id)');
   for(const id of ids){await focus(id);await key('~')}
   await focus(ids[0]);await wait(500);
   await until(()=>evaluate("workflowTerms.every(t=>{const b=t.buffer.active;return Array.from({length:Math.min(150,b.length)},(_,i)=>b.getLine(b.length-1-i)?.translateToString(true)||'').join(' ').includes('build ')})"),'output from every pane');
  }
  await wait(200);
  const start=await metrics();const bytesBefore=await evaluate('workflowBytes');const tasksBefore=await evaluate('workflowLongTasks.length');const gapsBefore=await evaluate('workflowGaps.length');const started=Date.now();
  const records=[];
  for(let i=0;i<options.samples+5;i++){
   await evaluate('workflowArm()');await key('a');const record=await evaluate('workflowNext');if(i>=5)records.push(record);await wait(70+(i%4)*7);
  }
  const end=await metrics();const stats={};for(const key of ['TaskDuration','ScriptDuration','LayoutDuration','LayoutCount','RecalcStyleDuration','RecalcStyleCount'])stats[key]=end[key]-start[key];
  const result={phase,elapsedMs:Date.now()-started,bytes:await evaluate('workflowBytes')-bytesBefore,longTasks:await evaluate('workflowLongTasks.slice('+tasksBefore+')'),frameGaps:await evaluate('workflowGaps.slice('+gapsBefore+')'),...stats,records};phases.push(result);
  console.error(JSON.stringify({phase,bytes:result.bytes,samples:records.length,parsedMedianMs:quantile(records.map(r=>r.parsedMs),.5),renderMedianMs:quantile(records.map(r=>r.renderMs),.5),longTasks:result.longTasks.length,frameGaps:result.frameGaps.length,...stats}));
 }
 if(profile)fs.writeFileSync(path.resolve(profile),JSON.stringify((await call('Profiler.stop')).profile));
 return {rendererHash,webview:version.product,profiled:!!profile,phases};
}
try{return await main()}finally{
 ws?.close();if(child?.pid&&child.exitCode===null){const done=new Promise(r=>child.once('exit',r));child.kill();await done;await wait(300)}
 if(path.dirname(temporary)!==path.resolve(os.tmpdir())||!path.basename(temporary).startsWith('feather-workflow-'))throw Error('Unexpected fixture path');
 try{fs.rmSync(temporary,{recursive:true,force:true,maxRetries:5,retryDelay:100})}catch(e){console.error('Could not remove fixture '+temporary+': '+e.message)}
}
}

function quantile(values,fraction){const ordered=values.slice().sort((a,b)=>a-b);return ordered[Math.min(ordered.length-1,Math.floor(ordered.length*fraction))]}
async function compare(){
 const buildRoot=fs.mkdtempSync(path.join(os.tmpdir(),'feather-workflow-build-'));
 try{
  const rendererPath=path.join(root,'internal/gui/assets/vendor/xterm-addon-canvas.js');
  const before=fs.existsSync(options.baseline)&&fs.statSync(options.baseline).isFile()?fs.readFileSync(options.baseline):execFileSync('git',['show',options.baseline+':internal/gui/assets/vendor/xterm-addon-canvas.js'],{cwd:root,windowsHide:true});
  const after=fs.readFileSync(rendererPath),beforePath=path.join(buildRoot,'canvas-before.js');fs.writeFileSync(beforePath,before);
  const windowsPath=path.join(root,'internal/gui/webview_options_windows.go'),windowsSource=fs.readFileSync(windowsPath,'utf8');
  const profiledSource=windowsSource.replace('DisabledFeatures: []string{"msWindowsTaskManager"},','DisabledFeatures: []string{"msWindowsTaskManager"},\n\t\tAdditionalBrowserArgs: []string{"--remote-debugging-port=" + os.Getenv("FEATHER_WORKFLOW_DEBUG_PORT")},');
  if(profiledSource===windowsSource)throw Error('WebView2 profiling overlay did not match');
  const profiledPath=path.join(buildRoot,'webview_options_windows.go');fs.writeFileSync(profiledPath,profiledSource);
  const executables={},hashes={before:sha256(before),after:sha256(after)};
  for(const version of ['before','after']){
   const overlay=path.join(buildRoot,version+'.json');fs.writeFileSync(overlay,JSON.stringify({Replace:{[windowsPath]:profiledPath,...(version==='before'?{[rendererPath]:beforePath}:{})}}));
   const executable=path.join(buildRoot,'feather-'+version+'.exe');
   console.error('Building isolated '+version+' workflow executable');
   execFileSync('go',['build','-trimpath','-ldflags=-s -w','-overlay',overlay,'-o',executable,'./cmd/feather'],{cwd:root,windowsHide:true,stdio:'pipe'});
   executables[version]=executable;
  }
  const runs=[];
  for(let trial=-1;trial<options.trials;trial++)for(const version of trial%2?['after','before']:['before','after']){
   console.error(JSON.stringify({trial,version}));
   const run=await runOne(executables[version],hashes[version],options.profile&&trial===options.trials-1&&version==='after'?options.profile:null);
   if(trial>=0)runs.push({trial,version,...run});
  }
  const summary={};
  for(const version of ['before','after']){
   summary[version]={};
   for(const phase of ['idle','output']){
    const selected=runs.filter(r=>r.version===version).map(r=>r.phases.find(p=>p.phase===phase));
    const samples=selected.map(p=>({parsedP50Ms:quantile(p.records.map(r=>r.parsedMs),.5),parsedP95Ms:quantile(p.records.map(r=>r.parsedMs),.95),renderP50Ms:quantile(p.records.map(r=>r.renderMs),.5),renderP95Ms:quantile(p.records.map(r=>r.renderMs),.95),rendererTaskPercent:100000*p.TaskDuration/p.elapsedMs,...(phase==='output'?{rendererTaskMsPerMiB:1000*p.TaskDuration/(p.bytes/1048576),scriptMsPerMiB:1000*p.ScriptDuration/(p.bytes/1048576)}:{})}));
    summary[version][phase]=Object.fromEntries(Object.keys(samples[0]).map(key=>[key,quantile(samples.map(p=>p[key]),.5)]));
   }
  }
  const result={baseline:options.baseline,rendererHashes:hashes,trials:options.trials,samplesPerPhase:options.samples,measurement:'Actual WebView2 DOM keydown to exact echo parsed by xterm and its render callback, through Wails, Go routing, ConPTY and four Node.js fixture processes. Idle and changing-output phases. Renderer TaskDuration and ScriptDuration from CDP, normalized by parsed bytes across all four panes; excludes native process CPU and input-device/display-presentation latency. Both builds use the current source tree, substituting only the baseline canvas renderer for before. A test-only Go overlay enables each private debugging port without changing release settings. Fresh profiles per run, five key warmups per phase, one warmup run per version.',summary,runs};
  if(options.output)fs.writeFileSync(path.resolve(options.output),JSON.stringify(result,null,2));
  console.log(JSON.stringify({summary}));
 }finally{
  if(path.dirname(buildRoot)!==path.resolve(os.tmpdir())||!path.basename(buildRoot).startsWith('feather-workflow-build-'))throw Error('Unexpected workflow build path');
  fs.rmSync(buildRoot,{recursive:true,force:true,maxRetries:5,retryDelay:100});
 }
}
compare().catch(error=>{console.error(error);process.exitCode=1});
