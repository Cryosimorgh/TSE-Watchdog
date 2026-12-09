'use strict';(()=>{const p=location.pathname;const selected=p==='/opportunities'?'/opportunities':p==='/options'||p==='/options-lab'?'/options':p==='/mock'||p==='/paper'||p==='/portfolio'?'/mock':p==='/alerts'?'/alerts':'/research';for(const a of document.querySelectorAll('.four-tabs a'))if(a.getAttribute('href')===selected)a.setAttribute('aria-current','page');})();

(()=>{if(location.pathname!=='/mock')return;
let busy=false;
async function refresh(){
  if(busy||document.hidden||document.activeElement?.closest('form'))return;
  busy=true;
  try{
    const r=await fetch(location.href,{cache:'no-store'});
    if(!r.ok)throw Error('HTTP '+r.status);
    const html=new DOMParser().parseFromString(await r.text(),'text/html');
    if(document.activeElement?.closest('form'))return;
    const ids=['mock-balances','mock-quote','mock-positions'];
    if(ids.some(id=>!html.getElementById(id)||!document.getElementById(id)))return;
    const qty=document.querySelector('#mock-quote input[name=qty]')?.value;
    for(const id of ids){const old=document.getElementById(id),next=html.getElementById(id);old.replaceChildren(...next.childNodes);}
    const input=document.querySelector('#mock-quote input[name=qty]');if(input&&qty)input.value=qty;
    document.dispatchEvent(new Event('watchdog:refresh'));
  }catch{const note=document.querySelector('#mock-balances .note');if(note&&!note.textContent.includes('Refresh failed'))note.textContent+=' · Refresh failed; displayed quotes may be outdated.'}
  finally{busy=false;}
}
setInterval(refresh,15000);
})();
