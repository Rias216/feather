const $=s=>document.querySelector(s), $$=s=>[...document.querySelectorAll(s)];
const reduceMotion=matchMedia('(prefers-reduced-motion: reduce)').matches;
// nav shadow + toTop
const nav=$('#nav'), toTop=$('#toTop');
addEventListener('scroll',()=>{
  nav.style.boxShadow=scrollY>10?'0 8px 30px rgba(0,0,0,.08)':'none';
  toTop.style.display=scrollY>700?'block':'none';
},{passive:true});
toTop.onclick=()=>scrollTo({top:0,behavior:reduceMotion?'auto':'smooth'});
// burger with aria
const burger=$('#burger'), navLinks=$('#navLinks');
burger.onclick=()=>{
  const open=navLinks.classList.toggle('open');
  burger.setAttribute('aria-expanded',open);
  burger.textContent=open?'✕':'☰';
};
$$('#navLinks a').forEach(a=>a.onclick=()=>{navLinks.classList.remove('open');burger.setAttribute('aria-expanded','false');burger.textContent='☰'});
addEventListener('keydown',e=>{if(e.key==='Escape'){navLinks.classList.remove('open');closeLb();}});
// reveal (skip if reduced motion)
if(reduceMotion){$$('.reveal').forEach(el=>el.classList.add('visible'))}
else{const io=new IntersectionObserver(es=>es.forEach(e=>e.isIntersecting&&(e.target.classList.add('visible'),io.unobserve(e.target))),{threshold:.1});$$('.reveal').forEach(el=>io.observe(el));}
// counters
const cio=new IntersectionObserver(es=>es.forEach(e=>{
  if(!e.isIntersecting) return; cio.unobserve(e.target);
  const el=e.target, end=parseInt(el.dataset.count||'0',10); if(!end) return;
  if(reduceMotion){el.textContent=end.toLocaleString('pl-PL');return}
  const t0=performance.now(), dur=1400;
  (function tick(t){const p=Math.min(1,(t-t0)/dur), v=Math.round(end*(1-Math.pow(1-p,3)));
    el.textContent=v.toLocaleString('pl-PL'); if(p<1) requestAnimationFrame(tick)})(t0);
}),{threshold:.6});
$$('[data-count]').forEach(el=>cio.observe(el));
// tabs
$$('.tab').forEach(b=>b.onclick=()=>{
  $$('.tab').forEach(x=>{x.classList.remove('active');x.setAttribute('aria-selected','false')}); b.classList.add('active');b.setAttribute('aria-selected','true');
  $$('.price-panel').forEach(p=>p.classList.toggle('active',p.id==='panel-'+b.dataset.tab));
});
// filters with fade
$$('.filter').forEach(f=>f.onclick=()=>{
  $$('.filter').forEach(x=>x.classList.remove('active')); f.classList.add('active');
  const v=f.dataset.filter;
  $$('#gallery figure').forEach(fig=>{
    const show=v==='all'||fig.dataset.cat===v;
    fig.style.display=show?'':'none';
  });
});
// testimonials
const quotes=$$('#testi blockquote'), dotsWrap=$('#tDots'); let ti=0, timer;
quotes.forEach((_,i)=>{const d=document.createElement('button');d.setAttribute('aria-label','Opinia '+(i+1));d.setAttribute('role','tab');d.onclick=()=>show(i);dotsWrap.appendChild(d)});
function show(i){ti=(i+quotes.length)%quotes.length;
  quotes.forEach((q,k)=>q.classList.toggle('active',k===ti));
  [...dotsWrap.children].forEach((d,k)=>d.classList.toggle('active',k===ti));
  restart();
}
function restart(){clearInterval(timer);if(!reduceMotion)timer=setInterval(()=>show(ti+1),6500)}
$('#tPrev').onclick=()=>show(ti-1); $('#tNext').onclick=()=>show(ti+1); show(0);
// lightbox
const lb=$('#lightbox'), lbImg=$('#lbImg'), lbCap=$('#lbCap');
let lbList=[], lbIdx=0;
function visibleFigs(){return $$('#gallery figure').filter(f=>f.style.display!=='none')}
function openLb(fig){
  lbList=visibleFigs(); lbIdx=Math.max(0,lbList.indexOf(fig));
  renderLb(); lb.hidden=false; document.body.style.overflow='hidden'; $('#lbClose').focus();
}
function renderLb(){const fig=lbList[lbIdx]; if(!fig) return;
  const img=fig.querySelector('img'); lbImg.src=img.src.replace('w=600','w=1200'); lbImg.alt=img.alt; lbCap.textContent=fig.querySelector('figcaption').textContent+` — ${lbIdx+1}/${lbList.length}`;
}
function closeLb(){if(lb.hidden) return; lb.hidden=true; document.body.style.overflow='';}
$$('#gallery figure').forEach(fig=>{
  fig.addEventListener('click',()=>openLb(fig));
  fig.addEventListener('keydown',e=>{if(e.key==='Enter'||e.key===' '){e.preventDefault();openLb(fig)}});
});
$('#lbClose').onclick=closeLb; $('#lbPrev').onclick=()=>{lbIdx=(lbIdx-1+lbList.length)%lbList.length;renderLb()};
$('#lbNext').onclick=()=>{lbIdx=(lbIdx+1)%lbList.length;renderLb()};
lb.addEventListener('click',e=>{if(e.target===lb)closeLb()});
addEventListener('keydown',e=>{if(lb.hidden) return; if(e.key==='ArrowLeft')$('#lbPrev').click(); if(e.key==='ArrowRight')$('#lbNext').click()});
// booking — PL validation
const form=$('#bookingForm');
const dInput=$('#fDate'); dInput.min=new Date().toISOString().slice(0,10);
form.onsubmit=e=>{
  e.preventDefault();
  const name=$('#fName').value.trim(), phone=$('#fPhone').value.trim(), date=dInput.value;
  const digits=phone.replace(/\D/g,'');
  const ok=name.length>1 && digits.length>=9 && digits.length<=12 && date;
  $('#formErr').hidden=ok; $('#formOk').hidden=!ok;
  if(!ok){(!$('#fName').value.trim()?$('#fName'):!date?dInput:$('#fPhone')).focus();return}
  const niceDate=new Date(date+'T12:00:00').toLocaleDateString('pl-PL',{weekday:'long',day:'numeric',month:'long'});
  $('#formOk').innerHTML=`✓ Dziękujemy, <b>${name}</b>! Wstępnie zapisaliśmy: <b>${$('#fService').value}</b> — ${niceDate} o ${$('#fTime').value} (${$('#fStylist').value}). Oddzwonimy na <b>${phone}</b> w max 15 min (9:00–19:00). 💛`;
  const btn=form.querySelector('button[type=submit]'); btn.textContent='✓ Zgłoszenie wysłane — czekaj na telefon'; btn.disabled=true; setTimeout(()=>{btn.disabled=false;btn.textContent='✦ Rezerwuję — oddzwońcie do mnie'},8000);
};
