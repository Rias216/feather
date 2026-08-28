package browse

// Set-of-marks annotation.
//
// A CSS selector is a guess an agent has to make from a text dump: it reads
// "Sign in" in the inspect output and has to invent `button.btn-primary` to
// press it. Marks remove the guess. `annotate` numbers every element on the
// page that can actually be operated, draws the number over it, and hands back
// the index; `click 7` then addresses the seventh of those directly.
//
// The overlay is drawn in the page rather than over the viewport in the panel,
// which is what makes it show up in the frames the sidebar streams: the person
// watching sees exactly the numbers the agent is working from.

// markScript numbers the operable elements and pins a badge to each one.
//
// The badges follow their elements: laying them out once and leaving them
// would strand every number the first time the page scrolled, and scrolling is
// the first thing an agent does after clicking anything.
const markScript = `(()=>{
const K='__featherMarks',H='__featherMarksOff';
if(typeof window[H]==='function')window[H]();
const q='a[href],button,input:not([type=hidden]),textarea,select,summary,label[for],[role=button],[role=link],[role=tab],[role=checkbox],[role=menuitem],[contenteditable=true],[onclick]';
const vis=e=>{
  const b=e.getBoundingClientRect();
  if(b.width<3||b.height<3)return false;
  if(b.bottom<0||b.right<0||b.top>innerHeight||b.left>innerWidth)return false;
  const s=getComputedStyle(e);
  return s.visibility!=='hidden'&&s.display!=='none'&&parseFloat(s.opacity)>0.05;
};
const els=[...document.querySelectorAll(q)].filter(vis).slice(0,120);
window[K]=els;
const host=document.createElement('div');
host.id='__feather-marks';
host.style.cssText='position:fixed;left:0;top:0;width:0;height:0;z-index:2147483647;pointer-events:none';
const parts=els.map(()=>{
  const d=document.createElement('div'),t=document.createElement('span');
  d.appendChild(t);host.appendChild(d);return [d,t];
});
const place=()=>{els.forEach((e,i)=>{
  const b=e.getBoundingClientRect(),d=parts[i][0],t=parts[i][1];
  d.style.cssText='position:fixed;box-sizing:border-box;border:2px solid #ff2d78;border-radius:2px;pointer-events:none;left:'+b.left+'px;top:'+b.top+'px;width:'+b.width+'px;height:'+b.height+'px';
  t.textContent=String(i+1);
  t.style.cssText='position:absolute;left:-2px;top:-15px;background:#ff2d78;color:#fff;font:700 11px/13px ui-sans-serif,system-ui,sans-serif;padding:0 4px;border-radius:2px;white-space:nowrap';
})};
place();
addEventListener('scroll',place,true);
addEventListener('resize',place);
window[H]=()=>{removeEventListener('scroll',place,true);removeEventListener('resize',place);host.remove();delete window[H]};
(document.body||document.documentElement).appendChild(host);
const marks=els.map((e,i)=>{
  const b=e.getBoundingClientRect();
  const text=((e.innerText||e.value||e.getAttribute('aria-label')||e.getAttribute('placeholder')||e.getAttribute('title')||'')+'').trim().replace(/\s+/g,' ').slice(0,120);
  const m={n:i+1,tag:e.tagName,text:text,box:[Math.round(b.left),Math.round(b.top),Math.round(b.width),Math.round(b.height)]};
  const type=e.getAttribute('type'),name=e.getAttribute('name'),href=e.getAttribute('href');
  if(type)m.type=type;
  if(name)m.name=name;
  if(href)m.href=href.slice(0,300);
  return m;
});
return {count:marks.length,url:location.href,title:document.title,marks:marks};
})()`

// clearScript takes the overlay down and forgets the elements behind it.
const clearScript = `(()=>{
const H='__featherMarksOff';
const had=typeof window[H]==='function';
if(had)window[H]();
const stray=document.getElementById('__feather-marks');
if(stray)stray.remove();
window.__featherMarks=[];
return {cleared:had};
})()`

// markPoint resolves one mark back to the element it was drawn over and returns
// the point to aim at. Marks belong to the page they were taken on, so a
// navigation quietly empties them — saying so is more use than "element not
// found" from a stale number.
func markPoint(n int, focus bool) string {
	body := `(()=>{
const list=window.__featherMarks||[];
if(!list.length)throw Error('no marks on this page; run annotate first');
const e=list[` + itoa(n) + `-1];
if(!e)throw Error('mark ` + itoa(n) + ` does not exist; annotate found '+list.length+' element(s)');
if(!e.isConnected)throw Error('mark ` + itoa(n) + ` has left the page; run annotate again');
e.scrollIntoView({block:'center',inline:'center'});
`
	if focus {
		body += `try{e.focus()}catch(_){}
if('value' in e&&typeof e.select==='function')e.select();
`
	}
	return body + `const b=e.getBoundingClientRect();
if(b.width<1||b.height<1)throw Error('mark ` + itoa(n) + ` is not visible');
return {x:b.x+b.width/2,y:b.y+b.height/2};
})()`
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}
