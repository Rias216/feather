// Real private-desktop capture -> Go bridge -> Chromium decode -> canvas paint.
// Build .qa/preview-server.exe (go test -c ./internal/gui), the native worker,
// and scripts/fixtures/app-lab.cpp first. No npm dependencies are required.
const fs = require('node:fs');
const path = require('node:path');
const net = require('node:net');
const {spawn} = require('node:child_process');
const root = path.resolve(__dirname, '..');
const options = {seconds: 10, variant:'current'};
for (let i=2;i<process.argv.length;i+=2) {
  if (!['--server','--fixture','--native','--browser','--output','--seconds','--variant'].includes(process.argv[i]) || !process.argv[i+1]) throw Error('Expected --server EXE --fixture EXE --native DIR [--browser EXE] [--output JSON] [--seconds N] [--variant current|legacy]');
  options[process.argv[i].slice(2)] = process.argv[i+1];
}
if (!options.server || !options.fixture || !options.native) throw Error('--server, --fixture and --native are required');
if (!['current','legacy'].includes(options.variant)) throw Error('--variant must be current or legacy');
options.seconds = Number(options.seconds);
if (!Number.isFinite(options.seconds) || options.seconds<2 || options.seconds>60) throw Error('--seconds must be 2..60');
const browsers = options.browser ? [options.browser] : [process.env.ProgramFiles, process.env['ProgramFiles(x86)'], process.env.LOCALAPPDATA].filter(Boolean).flatMap(base => [path.join(base,'Google/Chrome/Application/chrome.exe'),path.join(base,'Microsoft/Edge/Application/msedge.exe')]);
const browser = browsers.find(p=>fs.existsSync(p));
if (!browser) throw Error('Pass --browser with a Chrome/Edge executable');
const directory = fs.mkdtempSync(path.join(root,'.qa','app-preview-'));
let assets=path.join(root,'internal/gui/assets');
if(options.variant==='legacy') {
  const legacy=path.join(directory,'assets');fs.cpSync(assets,legacy,{recursive:true});assets=legacy;
  const file=path.join(legacy,'app.js');
  const source=fs.readFileSync(file,'utf8');
  if(!source.includes('quality: 90, patches: !!appCtx') || !source.includes('const appMotionInterval = 1000 / 60;'))throw Error('Legacy settings substitution no longer matches the current viewer');
  fs.writeFileSync(file,source.replace('const appMotionInterval = 1000 / 60;','const appMotionInterval = 125;').replace('quality: 90, patches: !!appCtx','quality: 82, patches: false').replace('maxWidth: Math.min(4096,','maxWidth: Math.min(2048,'));
}
const pause = ms=>new Promise(resolve=>setTimeout(resolve,ms));
async function until(read, label) {
  const deadline=Date.now()+20000;
  while(Date.now()<deadline) { const value=await read(); if(value)return value; await pause(40); }
  throw Error('Timed out: '+label);
}
async function main() {
  const listener=net.createServer(); await new Promise(r=>listener.listen(0,'127.0.0.1',r));
  const address='127.0.0.1:'+listener.address().port; await new Promise(r=>listener.close(r));
  const config=path.join(directory,'config.toml');
  fs.writeFileSync(config,"[sidebar]\nopen=true\nwidth=80\n");
  const server=spawn(path.resolve(options.server),['-test.run=^TestBrowserPreview$','-test.v','-test.timeout=3m'],{cwd:root,windowsHide:true,env:{...process.env,FEATHER_CONFIG:config,FEATHER_PREVIEW_ADDR:address,FEATHER_PREVIEW_ASSETS:assets,FEATHER_PREVIEW_WORKSPACE:root,FEATHER_PREVIEW_APP:path.resolve(options.fixture),FEATHER_PREVIEW_APP_ARGS:'--preview',FEATHER_NATIVE_HOST:path.resolve(options.native)},stdio:['ignore','pipe','pipe']});
  let logs=''; for(const stream of [server.stdout,server.stderr])stream.on('data',b=>{logs=(logs+b).slice(-16000)});
  const chrome=spawn(browser,['--headless=new','--no-first-run','--no-default-browser-check','--disable-background-timer-throttling','--remote-debugging-port=0','--user-data-dir='+path.join(directory,'profile'),'about:blank'],{windowsHide:true,stdio:'ignore'});
  const browserExited=new Promise(resolve=>chrome.once('exit',resolve));
  let ws;
  try {
    const portFile=path.join(directory,'profile','DevToolsActivePort');
    await until(()=>fs.existsSync(portFile),'private browser');
    const port=Number(fs.readFileSync(portFile,'utf8').split('\n')[0]);
    const tabs=await(await fetch('http://127.0.0.1:'+port+'/json/list')).json();
    ws=new WebSocket(tabs.find(t=>t.type==='page').webSocketDebuggerUrl);
    await new Promise((r,j)=>{ws.onopen=r;ws.onerror=j});
    let sequence=0;const pending=new Map();
    ws.onmessage=e=>{const m=JSON.parse(e.data),p=pending.get(m.id);if(p){pending.delete(m.id);m.error?p.reject(m.error):p.resolve(m.result)}};
    ws.onclose=()=>{for(const p of pending.values())p.reject(Error('Browser closed'));pending.clear()};
    const call=(method,params={})=>new Promise((resolve,reject)=>{
      const id=++sequence,timer=setTimeout(()=>{pending.delete(id);reject(Error('CDP timeout: '+method))},15000);
      pending.set(id,{resolve:v=>{clearTimeout(timer);resolve(v)},reject:e=>{clearTimeout(timer);reject(e)}});ws.send(JSON.stringify({id,method,params}));
    });
    const evaluate=async expression=>{const r=await call('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true});if(r.exceptionDetails)throw Error(JSON.stringify(r.exceptionDetails));return r.result.value};
    await until(async()=>{if(server.exitCode!==null)throw Error(logs);try{return (await fetch('http://'+address+'/')).ok}catch{return false}},'preview server');
    await call('Emulation.setDeviceMetricsOverride',{width:1600,height:1000,deviceScaleFactor:1,mobile:false});
    await call('Page.navigate',{url:'http://'+address+'/'});
    await until(()=>evaluate('window.previewAppMetrics?.paints > 5'),'painted app frames').catch(async error=>{
      throw Error(error.message+' '+JSON.stringify(await evaluate('({metrics:window.previewAppMetrics,error:window.previewAppError,status:document.querySelector("#app-stream-status")?.textContent})'))+'\n'+logs);
    });
    await call('Performance.enable');
    const read=async()=>({time:Date.now(),...await evaluate('({...window.previewAppMetrics, width:document.querySelector("#app-canvas").width,height:document.querySelector("#app-canvas").height})')});
    const before=await read(); const cpuBefore=await call('Performance.getMetrics');
    await pause(options.seconds*1000);
    const after=await read(); const cpuAfter=await call('Performance.getMetrics');
    const seconds=(after.time-before.time)/1000,delta=Object.fromEntries(Object.keys(before).filter(k=>!['time','width','height'].includes(k)).map(k=>[k,after[k]-before[k]]));
    const cpu=metrics=>Object.fromEntries(metrics.metrics.map(m=>[m.name,m.value]));
    const metricBefore=cpu(cpuBefore),metricAfter=cpu(cpuAfter);
    const result={variant:options.variant,browser:(await call('Browser.getVersion')).product,seconds,width:after.width,height:after.height,displayedFPS:delta.paints/seconds,wireKiBPerSecond:delta.bytes/seconds/1024,patchFraction:delta.patches/delta.replies,averageCaptureMs:delta.captureMs/delta.replies,averageWorkMs:delta.workMs/delta.replies,rendererTaskMsPerSecond:(metricAfter.TaskDuration-metricBefore.TaskDuration)*1000/seconds,...delta};
    // Pause must stop polling entirely after the one outstanding frame settles.
    await evaluate('document.querySelector("#app-preview-btn").click()'); await pause(500);
    const paused=await read(); await pause(1500); const pausedAfter=await read();
    result.pausedAdditionalRequests=pausedAfter.replies-paused.replies;
    result.pausedAdditionalPaints=pausedAfter.paints-paused.paints;
    result.visibleButtonInkPixels=await evaluate(`(()=>{
      const canvas=document.querySelector('#app-canvas'),frame=window.previewLastFullAppFrame;
      const sx=canvas.width/frame.nativeWidth,sy=canvas.height/frame.nativeHeight;
      const pixels=canvas.getContext('2d').getImageData(Math.floor(24*sx),Math.floor(112*sy),Math.ceil(120*sx),Math.ceil(34*sy)).data;
      let ink=0;for(let i=0;i<pixels.length;i+=4)if(Math.min(pixels[i],pixels[i+1],pixels[i+2])<180 && pixels[i+3]===255)ink++;
      return ink;
    })()`);
    const screenshot=await call('Page.captureScreenshot',{format:'png'});
    fs.writeFileSync(path.join(directory,'preview.png'),Buffer.from(screenshot.data,'base64'));
    for(const [name, expression] of [['base','window.previewLastFullAppFrame'],['latest','window.previewLastAppFrame']]) {
      const frame=await evaluate(expression);
      if(frame?.data) {
        fs.writeFileSync(path.join(directory,name+(frame.data.startsWith('data:image/png')?'.png':'.jpg')),Buffer.from(frame.data.split(',')[1],'base64'));
        delete frame.data;fs.writeFileSync(path.join(directory,name+'.json'),JSON.stringify(frame,null,2));
      }
    }
    result.screenshot=path.join(directory,'preview.png');
    if(options.output)fs.writeFileSync(path.resolve(options.output),JSON.stringify(result,null,2));
    if(result.errors || result.displayedFPS<(options.variant==='legacy'?3:15) || (options.variant==='current' && result.patchFraction<0.5) || result.pausedAdditionalRequests || result.pausedAdditionalPaints || result.visibleButtonInkPixels<20)throw Error('Preview failed: '+JSON.stringify(result)+'\n'+logs);
    console.log(JSON.stringify(result,null,2));
    await call('Page.navigate',{url:'about:blank'}); await pause(300);
    try { await call('Browser.close'); } catch {}
  } finally {
    ws?.close(); if(chrome.exitCode===null)chrome.kill();
    // Closing the SSE connection triggers sessions.Shutdown and private-job cleanup.
    await Promise.race([browserExited,pause(2000)]);
    if(logs.includes('preview session closed'))await pause(50);
    else await Promise.race([until(()=>logs.includes('preview session closed') || server.exitCode!==null,'private app cleanup').catch(()=>{}),pause(5000)]);
    if(server.exitCode===null)server.kill();
    fs.writeFileSync(path.join(directory,'server.log'),logs);
    const profile=path.resolve(directory,'profile'),qaRoot=path.resolve(root,'.qa')+path.sep;
    if(!profile.startsWith(qaRoot) || !path.basename(directory).startsWith('app-preview-'))throw Error('Unexpected generated browser profile path');
    try { fs.rmSync(profile,{recursive:true,force:true,maxRetries:10,retryDelay:100}); }
    catch(error) { console.error('Could not remove generated profile: '+error.message); }
  }
}
main().catch(error=>{console.error(error);process.exitCode=1});
