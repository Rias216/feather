package browse

import (
	"encoding/json"
	"fmt"
	"math"
)

func validPoint(x, y float64, width, height int) bool {
	return !math.IsNaN(x) && !math.IsNaN(y) && !math.IsInf(x, 0) && !math.IsInf(y, 0) && x >= 0 && y >= 0 && x <= float64(width) && y <= float64(height)
}

func pickScript(x, y float64, selector string) string {
	encoded, _ := json.Marshal(selector)
	return fmt.Sprintf(`(()=>{
const selector=%s;
let el=selector?document.querySelector(selector):document.elementFromPoint(%g,%g);
if(!el||el.closest('#__feather-marks'))return null;
if(!selector){
  const control=el.closest('button,a[href],input,textarea,select,[role=button],[role=link],label');
  if(control)el=control;
  while(el.shadowRoot){const child=el.shadowRoot.elementFromPoint(%g,%g);if(!child||child===el)break;el=child;}
}
const root=el.getRootNode();
if(root!==document)el=root.host;
const b=el.getBoundingClientRect(),style=getComputedStyle(el);
if(!b.width||!b.height||style.visibility==='hidden'||style.display==='none')return null;
const unique=s=>{try{return document.querySelectorAll(s).length===1}catch{return false}};
let path='';
if(el.id&&unique('#'+CSS.escape(el.id)))path='#'+CSS.escape(el.id);
if(!path){
  const parts=[];
  for(let node=el;node&&node.nodeType===1;node=node.parentElement){
    let part=node.localName;
    if(node.id&&unique('#'+CSS.escape(node.id))){parts.unshift('#'+CSS.escape(node.id));break;}
    const siblings=node.parentElement?[...node.parentElement.children].filter(s=>s.localName===node.localName):[];
    if(siblings.length>1)part+=':nth-of-type('+(siblings.indexOf(node)+1)+')';
    parts.unshift(part);
    if(unique(parts.join(' > ')))break;
  }
  path=parts.join(' > ');
}
return {kind:'element',selector:path,tag:el.localName,elementText:(el.getAttribute('aria-label')||el.innerText||el.getAttribute('alt')||el.getAttribute('placeholder')||'').trim().replace(/\s+/g,' ').slice(0,160),x:b.x,y:b.y,boxWidth:b.width,boxHeight:b.height,url:location.href,width:innerWidth,height:innerHeight,scrollX,scrollY};
})()`, encoded, x, y, x, y)
}

func noteMetadata(notes []Note) string {
	targets := make([]map[string]string, 0)
	for _, note := range notes {
		if note.Kind == "element" && note.Selector != "" {
			targets = append(targets, map[string]string{"id": note.ID, "url": note.URL, "selector": note.Selector})
		}
	}
	encoded, _ := json.Marshal(targets)
	return `(()=>{const anchors={};for(const n of ` + string(encoded) + `){
if(n.url!==location.href)continue;
try{const e=document.querySelector(n.selector),b=e?.getBoundingClientRect();
anchors[n.id]=b&&b.width&&b.height&&getComputedStyle(e).visibility!=='hidden'?{x:b.x+scrollX,y:b.y+scrollY,boxWidth:b.width,boxHeight:b.height}:null;
}catch{anchors[n.id]=null;}}
return {url:location.href,title:document.title,marks:(window.__featherMarks||[]).length,scrollX,scrollY,anchors};})()`
}
