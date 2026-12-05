'use strict';
(() => {
  const tooltip = document.getElementById('tooltip');
  let active = null, pinned = false, refreshing = false;
  const svgNS = 'http://www.w3.org/2000/svg';
  function node(tag, attrs, text) { const el = document.createElementNS(svgNS,tag); Object.entries(attrs).forEach(([k,v])=>el.setAttribute(k,String(v))); if(text!==undefined)el.textContent=text;return el; }
  function draw(el) {
    const type = el.dataset.chart || el.dataset.diagram;
    if(!type)return;
    const svg=node('svg',{viewBox:'0 0 300 88',role:'img','aria-label':type==='zone'?'Price and entry range':'Illustrative expiry payoff'});
    const add=(tag,attrs,text)=>svg.append(node(tag,attrs,text));
    if(type==='zone') {
      const vals=(el.dataset.values||'').split(',').map(Number);
      const real=vals.length===3&&vals.every(Number.isFinite)&&vals[0]>0&&vals[1]>0&&vals[2]>=vals[1];
      const [price,low,high]=real?vals:[85,100,120];
      const min=Math.min(price,low),max=Math.max(price,high),span=Math.max(max-min,1),left=min-span*.15,right=max+span*.15;
      const x=v=>24+252*(v-left)/(right-left);
      add('line',{x1:24,y1:40,x2:276,y2:40,stroke:'var(--muted)'});
      add('rect',{x:x(low),y:29,width:Math.max(3,x(high)-x(low)),height:22,fill:'var(--good)',opacity:.3,rx:3});
      add('line',{x1:x(price),x2:x(price),y1:19,y2:60,stroke:'var(--warn)','stroke-width':2});
      add('text',{x:x(price),y:14,fill:'var(--warn)','text-anchor':'middle','font-size':10},real?price.toLocaleString('en-US'):'Current');
      add('text',{x:150,y:78,fill:'var(--text)','text-anchor':'middle','font-size':11},real?`Entry: ${low.toLocaleString('en-US')}–${high.toLocaleString('en-US')} IRR`:'Illustrative entry zone');
    }else if(type==='payoff') {
      add('line',{x1:14,y1:47,x2:286,y2:47,stroke:'var(--muted)','stroke-dasharray':'3 3'});
      add('path',{d:'M14 74 H111 L253 10',stroke:'var(--good)','stroke-width':2.5,fill:'none'});
      add('path',{d:'M14 10 L156 74 H286',stroke:'var(--warn)','stroke-width':2.5,fill:'none'});
      add('text',{x:249,y:13,fill:'var(--good)','font-size':11},'Call');add('text',{x:16,y:13,fill:'var(--warn)','font-size':11},'Put');
      add('text',{x:150,y:86,fill:'var(--text)','text-anchor':'middle','font-size':10},'Illustrative expiry profit/loss vs spot');
    } else return;
    tooltip.append(svg);
  }
  function hide(){ if(active)active.removeAttribute('aria-describedby'); active=null;pinned=false;if(tooltip)tooltip.hidden=true; }
  function show(el){ if(!tooltip)return; if(active&&active!==el)active.removeAttribute('aria-describedby'); active=el;tooltip.replaceChildren();const title=document.createElement('strong');title.textContent=el.dataset.title;tooltip.append(title);const short=document.createElement('p');short.textContent=el.dataset.short||'';tooltip.append(short);if(el.dataset.detail){const d=document.createElement('p');d.className='detail';d.textContent=el.dataset.detail;tooltip.append(d);}draw(el);tooltip.hidden=false;el.setAttribute('aria-describedby','tooltip');const r=el.getBoundingClientRect(),w=tooltip.offsetWidth,h=tooltip.offsetHeight;tooltip.style.left=`${Math.max(10,Math.min(r.left,innerWidth-w-10))}px`;tooltip.style.top=`${Math.max(10,Math.min(r.bottom+8+h>innerHeight?r.top-h-8:r.bottom+8,innerHeight-h-10))}px`; }
  document.addEventListener('pointerover',e=>{const el=e.target.closest?.('[data-title]');if(el&&!pinned&&el!==active)show(el);});
  document.addEventListener('pointerout',e=>{if(active&&!pinned&&!active.contains(e.relatedTarget))hide();});
  document.addEventListener('focusin',e=>{const el=e.target.closest?.('[data-title]');if(el&&!pinned)show(el);});
  document.addEventListener('focusout',e=>{if(active&&!pinned&&!active.contains(e.relatedTarget))hide();});
  document.addEventListener('click',e=>{const el=e.target.closest?.('[data-title]');if(el){if(pinned&&active===el)hide();else{show(el);pinned=true;}}else if(active)hide();});
  document.addEventListener('keydown',e=>{if(e.key==='Escape')hide();});
  window.addEventListener('resize',()=>{if(active)show(active);});
  window.addEventListener('scroll',()=>{if(active)hide();},true);
  document.querySelectorAll('details[data-persist-open]').forEach(el=>{try{const key='tse-v03:'+location.pathname+':'+el.id;const state=localStorage.getItem(key);if(state!==null)el.open=state==='true';el.addEventListener('toggle',()=>{try{localStorage.setItem(key,String(el.open));}catch{}});}catch{}});
  const search=document.getElementById('table-search');if(search)search.addEventListener('input',()=>{const q=search.value.trim().toLowerCase();document.querySelectorAll('#instrument-rows tr').forEach(row=>row.hidden=!row.textContent.toLowerCase().includes(q));});
  async function refresh(){if(refreshing||document.hidden||active)return;refreshing=true;const state=document.getElementById('poll-state');try{const res=await fetch('/api/fragment',{cache:'no-store'});if(!res.ok)throw Error('HTTP '+res.status);const html=new DOMParser().parseFromString(await res.text(),'text/html');const ids=['scanmeta','watchrows','liqrows','recordedmeta','recordedshares','recordedoptions','notes'];if(ids.some(id=>!html.getElementById(id)))throw Error('Invalid refresh');for(const id of ids){const old=document.getElementById(id),fresh=html.getElementById(id);if(old&&old.innerHTML!==fresh.innerHTML)old.replaceChildren(...fresh.childNodes);}state.textContent='Auto-refresh: '+(window.WatchdogDisplay?.refresh||30)+'s · updated '+new Date().toLocaleTimeString();document.dispatchEvent(new Event('watchdog:refresh'));}catch{state.textContent='Refresh failed — displayed snapshot may be stale';}finally{refreshing=false;}}
  if(document.body.dataset.live==='true'){const seconds=window.WatchdogDisplay?.refresh||30;document.getElementById('poll-state').textContent='Auto-refresh: '+seconds+'s';setInterval(refresh,seconds*1000);}
})();
