import "./index.css";

const $=(s,e=document)=>e.querySelector(s),$$=(s,e=document)=>[...e.querySelectorAll(s)];
const el=(t,c,h)=>{const n=document.createElement(t);if(c)n.className=c;if(h!=null)n.innerHTML=h;return n};
const rnd=(a,b)=>a+Math.random()*(b-a),ri=(a,b)=>Math.floor(rnd(a,b+1)),pick=a=>a[ri(0,a.length-1)];
const fmt=n=>Math.round(n).toLocaleString('en-US'),f2=n=>n.toFixed(2);
const esc=s=>String(s).replace(/[&<>]/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;'}[c]));
const hm=d=>d.toLocaleTimeString('en-US',{hour:'2-digit',minute:'2-digit',hour12:false});
const hms=d=>d.toLocaleTimeString('en-US',{hour12:false});
const css=v=>getComputedStyle(document.documentElement).getPropertyValue(v).trim();
const C={ok:css('--ok'),bad:css('--bad'),brass:css('--brass'),m:css('--m'),l:css('--l'),t:css('--t'),blue:css('--blue'),mono:css('--mono')};
const rem=()=>parseFloat(getComputedStyle(document.documentElement).fontSize);

let paused=false,speed=1,activity=0,tokens=184220,done=37,userQ=[];
const wait=async ms=>{let t=ms/speed;while(t>0||paused){await new Promise(r=>setTimeout(r,40));if(!paused)t-=40}};

// Columns of stacked windows, so every width fills with no holes
const ALL=['term','sheet','market','mail','code','agents','thru','pipe','heat','logs','book','todo'];
const WS=[ALL,['sheet','term','mail','pipe','todo','agents','logs','thru'],['market','book','heat','term','agents','thru','logs','mail'],['code','term','logs','agents','pipe','thru']];
let ORDER=ALL,ws=0,sig='';
function layout(){
  const G=$('#grid'),fs=rem(),W=innerWidth,H=G.clientHeight||innerHeight,phone=W<=700;
  let cols=phone?1:Math.max(2,Math.min(6,Math.floor(W/(fs*30))));
  const rows=phone?8:Math.max(2,Math.min(4,Math.floor(H/(fs*17.5))));
  const n=Math.min(ORDER.length,cols*rows);
  if(!phone)cols=Math.max(2,Math.min(cols,Math.ceil(n/2)));
  if(sig===ws+'/'+cols+'/'+n)return;sig=ws+'/'+cols+'/'+n;
  ALL.forEach(id=>$('#pool').append($('#'+id)));
  G.innerHTML='';
  const cs=[...Array(cols)].map((_,i)=>{const c=el('div','col'+(cols>=4&&i<3?' wide':''));G.append(c);return c});
  ORDER.slice(0,n).forEach((id,i)=>cs[i%cols].append($('#'+id)));
}
addEventListener('resize',layout);
$('#ws').onclick=e=>{const b=e.target.closest('button');if(!b)return;ws=+b.dataset.w;ORDER=WS[ws];$$('#ws button').forEach(x=>x.classList.toggle('on',x===b));$$('.win.max').forEach(w=>w.classList.remove('max'));layout()};
document.addEventListener('pointerdown',e=>{const w=e.target.closest('.win');if(!w)return;$$('.win.focus').forEach(x=>x.classList.remove('focus'));w.classList.add('focus');$('#focus').textContent=$('.ttl',w).textContent});
document.addEventListener('dblclick',e=>{const h=e.target.closest('.win>h2');if(h)h.parentNode.classList.toggle('max')});

function canvas(id,draw){
  const c=$(id),x=c.getContext('2d'),o={w:0,h:0,draw(){if(o.w>4&&o.h>4)draw(x,o.w,o.h)}};
  new ResizeObserver(()=>{const r=c.parentNode.getBoundingClientRect(),d=devicePixelRatio||1;o.w=r.width;o.h=r.height;c.width=r.width*d;c.height=r.height*d;x.setTransform(d,0,0,d,0,0);o.draw()}).observe(c.parentNode);
  return o;
}

const T=$('#term .body');
function line(html,cls){const d=el('div','ln '+(cls||''),html);T.append(d);while(T.children.length>180)T.firstChild.remove();T.scrollTop=1e9;activity+=4;return d}
const out=(t,cls)=>line('<span>  '+esc(t)+'</span>','o '+(cls||''));
async function say(a,text){
  setA(a,'acting',text);
  const s=line(`<b class="a-${a}">${a}</b> <i>▸</i> <span></span>`).lastChild;
  for(const ch of text){s.textContent+=ch;activity+=2;await wait(13)}
  const k=text.length*ri(4,9);AG[a].tok+=k;tokens+=k;AG[a].hist.unshift(text);AG[a].hist.length=Math.min(AG[a].hist.length,4);svc(a,text);
  await wait(rnd(250,600));
}
async function think(a,what,ms){setA(a,'thinking',what);await wait(ms||rnd(700,1500))}

const AG={courier:{role:'inbox and calendar'},ledger:{role:'finance ops'},tape:{role:'markets, paper only'},forge:{role:'code'}};
for(const k in AG)Object.assign(AG[k],{st:'idle',task:'waiting for work',tok:ri(20,60)*1000,n:ri(6,14),hist:[]});
const recent=['closed the November accrual tie out','sent the standup notes','rebased the recon branch','flagged 3 duplicate vendors','refreshed the cash forecast'].map((t,i)=>`${hm(new Date(Date.now()-(i+1)*42e4))} ${t}`);
function fin(a,what){AG[a].n++;recent.unshift(`${hm(new Date())} ${a} ${what}`);recent.length=Math.min(recent.length,9);roster()}
function setA(a,st,task){AG[a].st=st;if(task)AG[a].task=task;roster()}
function roster(){
  $('#roster').innerHTML=Object.entries(AG).map(([k,a])=>`<div class="ag"><i class="dot ${a.st}"></i><b class="a-${k}">${k}</b><span class="mu">${a.role}</span><span class="tk">${a.st}</span><span class="ts">${esc(a.task)}</span>${a.hist.slice(1,3).map(x=>`<span class="hs">↳ ${esc(x)}</span>`).join('')}<span class="hs">${a.n} tasks today · ${fmt(a.tok)} tok · ctx ${Math.min(94,18+a.hist.length*9+a.tok%40)}%</span></div>`).join('');
  const act=Object.values(AG).filter(a=>a.st!=='idle').length;
  $('#agpm').textContent=act+' busy';$('#st1').textContent=`4 agents · ${act} busy`;
  $('#queue').innerHTML='<div>queue '+(userQ.length?'':'· empty, type below to add')+'</div>'+userQ.map(q=>`<div class="a-you">you ▸ ${esc(q)}</div>`).join('')+'<b>recent</b>'+recent.map(r=>`<div>${esc(r)}</div>`).join('');
  $('#t-q').textContent=userQ.length;
}

const L=$('#logs .body');
function logln(h){L.append(el('div','',h));while(L.children.length>60)L.firstChild.remove()}
function svc(a,t){logln(`${hms(new Date())} <span class="ok">INF</span> ${a}.${esc(t.split(' ')[0])} ms=${ri(40,900)} tok=${fmt(ri(200,4000))}`)}
setInterval(()=>{if(paused)return;const r=Math.random();
  logln(`${hms(new Date())} `+(r<.06?`<span class="warn">WRN</span> gateway 429 retry in ${ri(1,4)}s`:r<.5?`<span class="ok">INF</span> gateway 200 POST /v1/messages ${ri(300,2400)}ms`:`<span class="ok">INF</span> ${pick(['sheets','imap','quotes','ci','vault'])}.${pick(['read','write','sync','poll'])} ok ${ri(8,300)}ms`))},1700);

const tbl=$('#sheet .sgrid'),sh={name:'',rows:[]};
function sheetLoad(name,heads,rows){
  sh.name=name;sh.rows=rows;$('#sheet .ttl').textContent=name;
  let h='<table><thead><tr><th></th>'+[...'ABCDEF'].map(c=>`<th>${c}</th>`).join('')+'</tr></thead><tbody><tr class="hd"><th>1</th>'+heads.map(x=>`<td>${x}</td>`).join('')+'</tr>';
  rows.forEach((r,i)=>h+=`<tr><th>${i+2}</th><td>${r.l}</td><td class="n" data-r="${i}" data-k="a"></td><td class="n" data-r="${i}" data-k="b"></td><td class="n c" data-d="${i}"></td><td class="n c" data-p="${i}"></td><td class="nt" data-n="${i}"></td></tr>`);
  tbl.innerHTML=h+`<tr class="tot"><th>${rows.length+2}</th><td>Total</td><td class="n" data-t="a"></td><td class="n" data-t="b"></td><td class="n c" data-d="t"></td><td class="n c" data-p="t"></td><td></td></tr></tbody></table>`;
  $('#stabs').innerHTML=`<span class="on">${name.split('.')[0]}</span><span>gl_actuals</span><span>prior_year</span><span>notes</span><em id="sstat"></em>`;
  sheetCalc();
}
function sheetCalc(){
  let A=0,B=0,n=0;
  const put=(q,v)=>{const td=$(q,tbl);if(td&&!td.querySelector('input'))td.textContent=v;return td};
  const dp=(i,a,b)=>{const d=b-a,p=a?d/a*100:0,c='n c '+(d>0?'bad':'ok');put(`[data-d="${i}"]`,(d>0?'+':'')+fmt(d)).className=c;put(`[data-p="${i}"]`,(d>0?'+':'')+p.toFixed(1)+'%').className=c};
  sh.rows.forEach((r,i)=>{put(`[data-r="${i}"][data-k="a"]`,fmt(r.a));put(`[data-r="${i}"][data-k="b"]`,r.b==null?'':fmt(r.b));
    put(`[data-n="${i}"]`,r.note||'');
    if(r.b==null){put(`[data-d="${i}"]`,'');put(`[data-p="${i}"]`,'')}else{dp(i,r.a,r.b);A+=r.a;B+=r.b;n++}});
  if($('#sstat'))$('#sstat').textContent=n?`sum ${fmt(B)} · avg ${fmt(B/n)} · count ${n}`:'';
  put('[data-t="a"]',fmt(sh.rows.reduce((s,r)=>s+r.a,0)));put('[data-t="b"]',A?fmt(B):'');
  if(A)dp('t',A,B);else{put('[data-d="t"]','');put('[data-p="t"]','')}
  return{A,B,pct:A?(B-A)/A*100:0};
}
async function sheetFill(i,v){const td=$(`[data-r="${i}"][data-k="b"]`,tbl);if(!td)return;td.classList.add('cur');if(td.offsetTop+td.offsetHeight>tbl.scrollTop+tbl.clientHeight)tbl.scrollTop=td.offsetTop+td.offsetHeight*2-tbl.clientHeight;
  $('#cellref').textContent='C'+(i+2);$('#fxv').textContent=`=SUMIFS(gl_actuals!F:F, gl_actuals!B:B, A${i+2}, gl_actuals!C:C, "2026-12")`;
  await wait(380);const r=sh.rows[i];r.b=v;r.note=v>r.a*1.02?pick(['timing, reverses in January','rate increase from the carrier','one off, approved by Priya','volume above plan','two unplanned hires','accrual missed last month']):v<r.a*.93?pick(['under, invoices not in yet','hiring freeze','credit note applied']):'';sheetCalc();activity+=8;await wait(140);td.classList.remove('cur')}
tbl.addEventListener('click',e=>{
  const td=e.target.closest('td[data-k]');if(!td||td.querySelector('input'))return;
  const r=sh.rows[td.dataset.r],k=td.dataset.k,was=r[k],inp=el('input');let fin=false;
  inp.value=was??'';td.textContent='';td.append(inp);inp.focus();inp.select();$('#cellref').textContent=(k==='a'?'B':'C')+(+td.dataset.r+2);$('#fxv').textContent=was??'';
  const end=keep=>{if(fin)return;fin=true;const v=parseFloat(inp.value.replace(/[^0-9.\-]/g,''));if(keep&&!isNaN(v))r[k]=v;inp.remove();const s=sheetCalc();
    if(r[k]!==was){const ref=(k==='a'?'B':'C')+(+td.dataset.r+2);line(`<b class="a-you">you</b> <i>▸</i> <span>set ${ref} = ${fmt(r[k])} in ${esc(sh.name)}</span>`);out(`ledger recalculated, total is ${s.pct>0?'+':''}${s.pct.toFixed(1)}% against plan`,s.pct>0?'bad':'ok')}};
  inp.onblur=()=>end(true);inp.onkeydown=e=>{if(e.key==='Enter')inp.blur();if(e.key==='Escape')end(false)};
});
const SHEETS=[
  ['q4_variance.xlsx',['Region','Budget','Actual','Var','Var %','Note'],['Northeast','Mid-Atlantic','Southeast','Gulf','Midwest','Central','Mountain','West','Pacific NW','Canada','Mexico']],
  ['freight_accruals.xlsx',['Carrier','Accrued','Invoiced','Diff','Diff %','Note'],['Kestrel Freight','Plank Logistics','Timberline Rail','Harrow Lines','Dune Cartage','Oxbow LTL','Quanta Air','Bellweather Drayage','Northgate Parcel','Saltmarsh Marine']],
  ['headcount_cost.xlsx',['Department','Plan','Actual','Var','Var %','Note'],['Operations','Finance','Sales','Support','Engineering','Warehouse','People','Legal','Facilities','Procurement','Data']]];
const mkRows=ls=>ls.map(l=>({l,a:ri(18,96)*5000,b:null}));

const SY=[['NRVA','Norva Systems',184.2],['HLXQ','Helix Quantum',62.4],['BRSM','Brasswork Materials',41.1],['SGEL','Sage Electric',118.7],['ORCD','Orchard Data',233.5],['PLNK','Plank Logistics',27.9],['TMBR','Timberline Rail',96.3],['KSTR','Kestrel Freight',54.6],['DUNE','Dune Cartage',18.3],['OXBW','Oxbow LTL',73.8],['HRRW','Harrow Lines',149.9],['QNTA','Quanta Air',310.4]]
  .map(([s,n,p])=>({s,n,p,o:p,h:[],v:rnd(.0012,.0035),d:rnd(-.00012,.00022),q:Math.random()<.65?ri(1,40)*50:0,c:p*rnd(.95,1.04),vol:ri(200,900)*1000}));
const gauss=()=>(Math.random()+Math.random()+Math.random()-1.5)*1.15;
const step=s=>{s.vol+=ri(0,40)*100;s.p*=1+s.d+s.v*gauss();s.h.push(s.p);if(s.h.length>260)s.h.shift()};
SY.forEach(s=>{for(let i=0;i<220;i++)step(s);s.o=s.h[0]});
const TR=[];
let sel=0,hov=null,showMA=false,userPick=0;
const chg=s=>(s.p/s.o-1)*100,sg=n=>(n>=0?'+':'')+n.toFixed(2)+'%';
const chart=canvas('#cchart',(x,w,h)=>{
  const s=SY[sel],d=s.h,n=d.length,fs=rem(),R=fs*4.2;let lo=Math.min(...d),hi=Math.max(...d);const pd=(hi-lo)*.12||1;lo-=pd;hi+=pd;
  const X=i=>i/(n-1)*(w-R),Y=v=>h-fs-(v-lo)/(hi-lo)*(h-fs*2),col=s.p>=s.o?C.ok:C.bad;
  x.clearRect(0,0,w,h);x.font=`${fs*.7}px ${C.mono}`;x.textBaseline='middle';x.lineWidth=1;
  for(let i=0;i<=4;i++){const v=lo+(hi-lo)*i/4,y=Math.round(Y(v))+.5;x.strokeStyle=C.l;x.setLineDash([]);x.beginPath();x.moveTo(0,y);x.lineTo(w-R,y);x.stroke();x.fillStyle=C.m;x.fillText(f2(v),w-R+fs*.5,y)}
  x.beginPath();d.forEach((v,i)=>i?x.lineTo(X(i),Y(v)):x.moveTo(X(i),Y(v)));x.strokeStyle=col;x.lineWidth=1.4;x.stroke();
  x.lineTo(X(n-1),h);x.lineTo(0,h);const g=x.createLinearGradient(0,0,0,h);g.addColorStop(0,col+'30');g.addColorStop(1,col+'00');x.fillStyle=g;x.fill();
  const oy=Math.round(Y(s.o))+.5;x.setLineDash([2,4]);x.strokeStyle=C.m;x.lineWidth=1;x.beginPath();x.moveTo(0,oy);x.lineTo(w-R,oy);x.stroke();
  if(showMA){x.setLineDash([5,4]);x.strokeStyle=C.blue;x.beginPath();let sum=0;d.forEach((v,i)=>{sum+=v;if(i>=20)sum-=d[i-20];if(i>=19){const y=Y(sum/20);i===19?x.moveTo(X(i),y):x.lineTo(X(i),y)}});x.stroke()}
  x.setLineDash([]);const ly=Y(s.p);x.fillStyle=col;x.fillRect(w-R,ly-fs*.65,R,fs*1.3);x.fillStyle='#111';x.fillText(f2(s.p),w-R+fs*.5,ly);
  if(hov!=null){const i=Math.max(0,Math.min(n-1,Math.round(hov/(w-R)*(n-1)))),hx=Math.round(X(i))+.5;x.strokeStyle=C.brass;x.beginPath();x.moveTo(hx,0);x.lineTo(hx,h);x.stroke();
    x.fillStyle=C.brass;x.fillRect(hx-2.5,Y(d[i])-2.5,5,5);const tx=`${f2(d[i])}  ${n-1-i}s ago`,tw=x.measureText(tx).width+fs;x.fillStyle='#090a0c';x.fillRect(Math.min(hx+6,w-R-tw),4,tw,fs*1.5);x.fillStyle=C.brass;x.fillText(tx,Math.min(hx+6,w-R-tw)+fs*.5,4+fs*.75)}
});
const ch=$('.chart');ch.onmousemove=e=>{hov=e.clientX-ch.getBoundingClientRect().left;chart.draw()};ch.onmouseleave=()=>{hov=null;chart.draw()};
function pickSym(i,user){sel=i;TR.length=0;if(user)userPick=Date.now();market()}
function market(){
  const s=SY[sel],c=chg(s);
  $('#mkpm').innerHTML=`<b style="color:var(--t)">${s.s}</b> ${s.n} · ${f2(s.p)} <span class="${c>=0?'ok':'bad'}">${sg(c)}</span>`;
  $('#watch').innerHTML=SY.map((s,i)=>{const d=s.h.slice(-50),lo=Math.min(...d),hi=Math.max(...d),c=chg(s);
    return `<button class="${i===sel?'on':''}" data-i="${i}"><b>${s.s}</b><svg viewBox="0 0 50 12" preserveAspectRatio="none"><polyline fill="none" stroke="${c>=0?C.ok:C.bad}" stroke-width="1" vector-effect="non-scaling-stroke" points="${d.map((v,j)=>j+','+(11-(v-lo)/(hi-lo||1)*10).toFixed(1)).join(' ')}"/></svg><em class="${c>=0?'ok':'bad'}">${sg(c)}</em></button>`}).join('');
  const pl=(s.p-s.c)*s.q;
  $('#mstats').innerHTML=[['open',f2(s.o)],['high',f2(Math.max(...s.h))],['low',f2(Math.min(...s.h))],['volume',fmt(s.vol)],['position',s.q?fmt(s.q)+' @ '+f2(s.c):'flat'],['paper p&l',`<span class="${pl>=0?'ok':'bad'}">${pl>=0?'+':''}${fmt(pl)}</span>`]].map(([k,v])=>`<div><b>${v}</b>${k}</div>`).join('');
  chart.draw();book();
}
$('#watch').addEventListener('click',e=>{const b=e.target.closest('button');if(b)pickSym(+b.dataset.i,true)});
function book(){
  const s=SY[sel],tk=Math.max(.01,s.p*.0004),lv=(side,i)=>{const z=ri(2,40)*100;return `<div class="lv ${side}"><s style="transform:scaleX(${(z/4000).toFixed(2)})"></s><span class="${side==='a'?'bad':'ok'}">${f2(s.p+(side==='a'?1:-1)*tk*(i+1))}</span><span>${fmt(z)}</span></div>`};
  $('#bookpm').textContent=s.s+' · spread '+f2(tk*2);
  for(let k=ri(1,3);k--;)TR.unshift({t:hms(new Date()),p:s.p+rnd(-1,1)*tk,z:ri(1,30)*100,up:Math.random()<.5});TR.length=Math.min(TR.length,60);
  $('#book .tp').innerHTML=TR.map(t=>`<div><time>${t.t}</time><span class="${t.up?'ok':'bad'}">${f2(t.p)}</span><span>${fmt(t.z)}</span></div>`).join('');
  $('#book .bk').innerHTML=[5,4,3,2,1,0].map(i=>lv('a',i)).join('')+`<div class="lv mid"><span>${f2(s.p)}</span><span>last</span></div>`+[0,1,2,3,4,5].map(i=>lv('b',i)).join('');
}
const HX=['Semis','Software','Rail','Freight','Utilities','Banks','Insurers','Retail','Grocers','Energy','Mining','Biotech','Devices','Media','Telecom','Autos','Airlines','Housing','Chemicals','Defense'].map(n=>({n,c:rnd(-1.8,2),l:pick(SY).s}));
function heat(){$('#heat .body').innerHTML=HX.map(h=>{h.c+=rnd(-.12,.12);const a=Math.min(.5,Math.abs(h.c)/4).toFixed(2);return `<div class="hx"><s style="background:${h.c>=0?C.ok:C.bad};opacity:${a}"></s><span>${h.n}</span><b>${sg(h.c)}</b><small>${h.l} leads</small></div>`}).join('')}
setInterval(()=>{if(paused)return;SY.forEach(step);market()},1000);
setInterval(()=>{if(!paused)heat()},3000);

const M=[];let mid=0,openId=null;
function mailAdd(from,subj,body,ago){const m={id:++mid,from,subj,body,t:new Date(Date.now()-(ago||0)*6e4),unread:!ago,tag:ago?'replied':''};M.unshift(m);mailDraw();return m}
function mailDraw(){
  $('#mailpm').textContent=M.filter(m=>m.unread).length+' unread';
  $('#mlist').innerHTML=M.slice(0,12).map(m=>`<button data-id="${m.id}" class="${m.unread?'':'r'} ${m.id===openId?'on':''}"><i class="u"></i><span class="f">${m.from}${m.tag?`<span class="chip ok">${m.tag}</span>`:''}</span><time>${hm(m.t)}</time><span class="s">${m.subj}</span><span class="pv">${m.body}</span></button>`).join('');
}
function mailOpen(id){
  const m=M.find(m=>m.id===id);if(!m)return;openId=id;m.unread=false;mailDraw();
  const R=$('#mread');R.className='mread on';
  R.innerHTML=`<b>${m.subj}</b><p>${m.body}</p><textarea placeholder="Reply to ${m.from.split(',')[0]}, or let courier draft it"></textarea><div class="row"><button class="btn" type="button">Send</button><span>${m.tag?'courier already answered this':'courier will draft a reply shortly'}</span></div>`;
  $('button',R).onclick=()=>{const ta=$('textarea',R);if(!ta.value.trim())return ta.focus();m.tag='sent';line(`<b class="a-you">you</b> <i>▸</i> <span>replied to ${esc(m.from)}: "${esc(ta.value.trim().slice(0,60))}"</span>`);out('courier filed the thread and will not send a second reply','ok');ta.value='';mailDraw();mailOpen(id)};
}
$('#mlist').addEventListener('click',e=>{const b=e.target.closest('button');if(b)mailOpen(+b.dataset.id)});
async function mailReply(m,text){
  if(m.tag)return;
  const busy=document.activeElement&&document.activeElement.tagName==='TEXTAREA';
  if(!busy){mailOpen(m.id);const ta=$('#mread textarea');for(const c of text){if(document.activeElement===ta||openId!==m.id)break;ta.value+=c;ta.scrollTop=1e9;activity+=2;await wait(16)}await wait(500)}
  if(m.tag)return;m.tag='replied';mailDraw();if(openId===m.id&&document.activeElement.tagName!=='TEXTAREA')mailOpen(m.id);
}

const CB=$('#code .src'),files=[];
function codeTabs(f){const i=files.indexOf(f);if(i>=0)files.splice(i,1);files.unshift(f);files.length=Math.min(files.length,3);$('#code .ttl').textContent=f;$('#nvf').textContent=f;$('#ctabs').innerHTML=files.map((x,i)=>`<span class="${i?'':'on'}">${x.split('/').pop()}</span>`).join('')}
const nvMode=ins=>{$('#nvm').textContent=ins?'INSERT':'NORMAL';$('#nvm').className=ins?'ins':''};
const hl=s=>s.split(/(#.*$|\/\/.*$|--.*$|"[^"]*"|'[^']*'|\b\d[\d_.]*\b|\b(?:def|return|for|in|if|else|not|and|import|from|func|select|where|group|by|join|on|as|sum|order|with|range|var|err|nil|case|when|then|end|desc|count|min|testing|true|false|None)\b)/gi)
  .map((p,i)=>i%2?`<span class="${/^(#|\/\/|--)/.test(p)?'cm':/^["']/.test(p)?'st':/^\d/.test(p)?'nu':'k'}">${esc(p)}</span>`:esc(p)).join('');
async function codeType(file,lines){
  codeTabs(file);CB.innerHTML='';nvMode(true);
  for(let i=0;i<lines.length;i++){
    let t=lines[i],cls='';if(t[0]==='+'||t[0]==='-'){cls=t[0]==='+'?' add':' del'}
    const d=el('div','cl'+cls,`<u>${i+1}</u><span></span>`);CB.append(d);while(CB.scrollHeight>CB.clientHeight&&CB.children.length>1)CB.firstChild.remove();
    const s=d.lastChild;if(cls===' del'){s.innerHTML=hl(t)}else{for(const c of t){s.textContent+=c;activity+=2;await wait(11)}s.innerHTML=hl(t)}
    $('#nvp').textContent=`${i+1}:${t.length+1}`;await wait(60);
  }
  nvMode(false);
}

const TH=Array(140).fill(0);
const thru=canvas('#cthru',(x,w,h)=>{
  x.clearRect(0,0,w,h);const mx=Math.max(120,...TH),bw=w/TH.length;
  x.fillStyle=C.brass+'38';TH.forEach((v,i)=>{const bh=v/mx*(h-8);x.fillRect(i*bw,h-bh,Math.max(1,bw-1),bh)});
  x.beginPath();TH.forEach((v,i)=>{const y=h-v/mx*(h-8);i?x.lineTo(i*bw+bw/2,y):x.moveTo(0,y)});x.strokeStyle=C.brass;x.lineWidth=1.25;x.stroke();
  const s=[...TH].sort((a,b)=>a-b)[70],my=Math.round(h-s/mx*(h-8))+.5;x.setLineDash([1,4]);x.strokeStyle=C.m;x.beginPath();x.moveTo(0,my);x.lineTo(w,my);x.stroke();x.setLineDash([]);
});
setInterval(()=>{
  const v=paused?0:activity*3.2+rnd(0,6);activity=0;TH.push(TH[TH.length-1]*.45+v*.55);TH.shift();thru.draw();
  $('#cpu').textContent=Math.min(96,Math.round(8+TH[TH.length-1]/4))+'%';$('#mem').textContent=(9.2+TH[TH.length-1]/400).toFixed(1)+'G';
  $('#thpm').textContent=Math.round(TH[TH.length-1])+' now';
  $('#t-tok').textContent=tokens>1e6?(tokens/1e6).toFixed(2)+'M':fmt(tokens/1000)+'k';$('#t-done').textContent=done;if(!paused&&Math.random()<.12){$('#t-p50').textContent=rnd(.6,1.1).toFixed(1)+'s';$('#t-p95').textContent=rnd(2.2,4.4).toFixed(1)+'s';$('#t-err').textContent=rnd(.1,.9).toFixed(1)+'%';$('#t-cache').textContent=ri(64,82)+'%'}$('#t-cost').textContent='$'+(tokens*4.1e-6).toFixed(2);
},300);

const JOBS=[['bank rec','matching lines',3880],['vendor match','invoices',1204],['accrual roll','entries',612],['fx revalue','balances',240],['forecast refresh','series',96],['intercompany elim','pairs',148],['payroll accrual','employees',412],['inventory true up','skus',2260],['tax provision','entities',14]].map(([n,u,t])=>({n,u,t,p:rnd(0,.9),r:rnd(.006,.03),run:ri(210,260),hold:0}));
const STEPS=['load source rows','match by amount and date','flag exceptions for review','post entries','write the audit trail'];
const jstep=j=>{if(j.p>=1)return 'posted · audit trail written';const k=Math.min(5,Math.floor(j.p*5)+1);return `step ${k} of 5 · ${STEPS[k-1]} · about ${Math.max(1,Math.round((1-j.p)/j.r*.7))}s left`};
function jobs(){
  $('#pipe .body').innerHTML=JOBS.map(j=>`<div class="job ${j.p>=1?'done':''}"><div class="row"><span>${j.n} <span class="mu">#${j.run}</span></span><span class="${j.p>=1?'ok':'mu'}">${j.p>=1?'done':fmt(j.p*j.t)+' / '+fmt(j.t)+' '+j.u}</span></div><div class="tr"><i style="transform:scaleX(${Math.min(1,j.p).toFixed(3)})"></i></div><small>${jstep(j)}</small></div>`).join('');
  $('#pipepm').textContent=JOBS.filter(j=>j.p>=1).length+' of '+JOBS.length+' done';
}
setInterval(()=>{if(paused)return;JOBS.forEach(j=>{if(j.p>=1){if(++j.hold>12){j.p=0;j.hold=0;j.run++;j.r=rnd(.006,.03)}}else j.p=Math.min(1,j.p+j.r*rnd(.3,1.7))});
  const tr=$$('#pipe .job');if(tr.length&&JOBS.every((j,i)=>tr[i].classList.contains('done')===(j.p>=1)&&j.p>0)){JOBS.forEach((j,i)=>{$('i',tr[i]).style.transform=`scaleX(${j.p.toFixed(3)})`;$('small',tr[i]).textContent=jstep(j);if(j.p<1)$('.row>span:last-child',tr[i]).textContent=fmt(j.p*j.t)+' / '+fmt(j.t)+' '+j.u})}else jobs()},700);

const POOL=[['Close out December accruals','ledger'],['Chase Kestrel Freight on invoice 4471','courier'],['Variance notes for the 3pm review','ledger'],['Board pack draft 4, pages 6 to 9','courier'],['FX revalue once treasury posts rates','ledger'],['Reconcile dock 4 scanner counts','ledger'],['Fix the flaky vendor match test','forge'],['Backtest the rail basket','tape'],['Clean duplicate vendors out of the master','forge'],['Answer People on the headcount freeze','courier'],['Roll the forecast to January','ledger'],['Check paper book exposure before the close','tape'],['Write up the standup notes','courier'],['Move the recon job to the new queue','forge'],['Send carrier accrual differences','courier'],['Tag unposted journals over 30 days','ledger'],['Review open purchase orders over 50k','ledger'],['Update the on call sheet for the holidays','courier'],['Rerun the sector screen after the close','tape'],['Bump the sheets client and rerun tests','forge']];
let TD=[],pi=0;
function tdAdd(t,who,st){const x={t,who,st:st||'open',at:Date.now(),due:pick(['today','by 3pm','by 5pm','before close','tomorrow','this week']),note:st?'started '+hm(new Date()):'not started'};TD.push(x);return x}
function todo(){
  const o={doing:0,open:1,done:2};TD.sort((a,b)=>o[a.st]-o[b.st]);
  $('#todo .body').innerHTML=TD.map((x,i)=>`<button class="td ${x.st}" data-i="${i}"><i></i><span>${esc(x.t)}</span><small>${x.who} · ${x.due} · ${x.note}</small></button>`).join('');
  $('#todopm').textContent=`${TD.filter(x=>x.st!=='done').length} open · ${TD.filter(x=>x.st==='done').length} done`;
}
$('#todo .body').addEventListener('click',e=>{const b=e.target.closest('.td');if(!b)return;const x=TD[b.dataset.i];x.st=x.st==='done'?'open':'done';x.at=Date.now();x.note=(x.st==='done'?'ticked off':'reopened')+' by you '+hm(new Date());todo()});
for(let i=0;i<12;i++)tdAdd(...POOL[pi++]);TD[0].st='done';TD[0].note='done '+hm(new Date(Date.now()-9e5));TD[1].st='done';TD[1].note='done '+hm(new Date(Date.now()-4e5));
(async()=>{for(;;){await wait(rnd(4000,8000));const now=Date.now();
  const dn=TD.filter(x=>x.st==='done').sort((a,b)=>b.at-a.at).slice(4);TD=TD.filter(x=>!dn.includes(x));while(TD.length<12)tdAdd(...POOL[pi++%POOL.length]);
  const d=TD.find(x=>x.st==='doing'&&!x.you&&now-x.at>9000);
  if(d){d.st='done';d.at=now;d.note='done '+hm(new Date());logln(`${hms(new Date())} <span class="ok">INF</span> ${d.who}.todo done "${esc(d.t.slice(0,40))}"`)}
  const open=TD.filter(x=>x.st==='open');if(open.length&&TD.filter(x=>x.st==='doing').length<2){const x=pick(open);x.st='doing';x.at=now;x.note='started '+hm(new Date())}
  todo()}})();

// Each scenario moves several windows, so the screen reads as one job
const PEOPLE=['Dana Whitlock, Finance','Marcus Oyelaran, Ops','Priya Raman, Controller','Tom Brandvold, Kestrel Freight','Elena Soto, People'];
async function scSheet(k){
  const [name,heads,labels]=SHEETS[k],from=PEOPLE[k===1?3:k===2?4:0];
  const ask=[['Q4 variance by region before 3?','Can I get actuals against budget by region before the 3pm review? Rough is fine, I just need to know who is over.'],
    ['Accruals against what you invoiced','Our records show a few of your accruals are off from what we billed in December. Can you send what you have per carrier?'],
    ['Headcount cost for the board pack','Need plan against actual by department for the pack. Flag anything over plan.']][k];
  const m=mailAdd(from,ask[0],ask[1]);
  await think('courier','triage inbox');
  await say('courier',`read "${ask[0]}" from ${from.split(',')[0]}`);out('needs numbers, routing to ledger');setA('courier','idle','waiting on ledger');
  await say('ledger',`open ${name}`);sheetLoad(name,heads,mkRows(labels));out(`${labels.length} rows, column C is empty`);
  await say('ledger',`query gl_actuals where period = '2026-12' group by ${heads[0].toLowerCase()}`);out(`${fmt(ri(1800,9400))} ledger lines read, ${labels.length} groups, ${ri(120,480)}ms`);
  for(let i=0;i<sh.rows.length;i++){if(sh.name!==name)return;const v=Math.round(sh.rows[i].a*rnd(.86,1.13)/10)*10;await sheetFill(i,v);out(`C${i+2} = ${fmt(v)}`)}
  const s=sheetCalc(),over=sh.rows.filter(r=>r.b>r.a).map(r=>r.l);
  await say('ledger','check totals');out(`total ${s.pct>0?'+':''}${s.pct.toFixed(1)}% against ${heads[1].toLowerCase()}, ${over.length} over`,s.pct>0?'bad':'ok');setA('ledger','idle','sheet saved');
  await say('courier',`draft reply to ${from.split(',')[0]}`);
  await mailReply(m,`${from.split(' ')[0]}, ${name} is updated. Total comes in ${Math.abs(s.pct).toFixed(1)}% ${s.pct>0?'over':'under'}. ${over.length?over.slice(0,3).join(', ')+(over.length>1?' are':' is')+' over':'Nothing is over'}. The sheet is in the shared drive.`);
  out('sent','ok');setA('courier','idle','inbox clear');fin('ledger','filled '+name);fin('courier','answered '+from.split(',')[0]);
}
async function scMarket(){
  if(Date.now()-userPick>20000)pickSym(ri(0,SY.length-1));const s=SY[sel];
  await say('tape',`pull quotes for ${SY.length} symbols`);out(`${s.s} ${f2(s.p)} ${sg(chg(s))} · ${SY.filter(x=>chg(x)>=0).length} up, ${SY.filter(x=>chg(x)<0).length} down`);
  await think('tape','reading the tape');
  await say('tape',`write backtest ma_cross(20, 50) for ${s.s}`);
  await codeType('backtest/ma_cross.py',['import numpy as np','','def ma_cross(px, fast=20, slow=50):','    f = px.rolling(fast).mean()','    s = px.rolling(slow).mean()','    pos = (f > s).astype(int).shift(1)','    ret = px.pct_change() * pos','    # paper only, nothing here places an order','    return ret.dropna()','','def sharpe(r, periods=252):','    return np.sqrt(periods) * r.mean() / r.std()','','def max_dd(r):','    curve = (1 + r).cumprod()','    return (curve / curve.cummax() - 1).min()','',`r = ma_cross(load("${s.s}"))`,'print(sharpe(r), max_dd(r), trades(r))']);
  await say('tape','run backtest/ma_cross.py');showMA=true;chart.draw();
  await wait(900);out(`sharpe ${rnd(.4,1.9).toFixed(2)} · max drawdown -${rnd(3,12).toFixed(1)}% · ${ri(18,60)} trades`,'ok');out('no order placed, paper account');
  setA('tape','idle','watching '+s.s);fin('tape','backtested '+s.s);await wait(4000);showMA=false;chart.draw();
}
async function scCode(){
  await say('forge','go test ./recon/...');await wait(700);out('--- FAIL: TestMatchVendor (0.02s)','bad');out('    match_test.go:41: got 3 matches, want 4','bad');
  await think('forge','reading match.go');
  await say('forge','edit recon/match.go');
  await codeType('recon/match.go',['// matchVendor finds the vendor an invoice belongs to.','func matchVendor(inv Invoice, vs []Vendor) (Vendor, bool) {','    for _, v := range vs {','-        if v.Name == inv.Vendor {','+        // the bank export pads names with spaces','+        if strings.EqualFold(strings.TrimSpace(v.Name), strings.TrimSpace(inv.Vendor)) {','            return v, true','        }','    }','    return Vendor{}, false','}','','func TestMatchVendorPadded(t *testing.T) {','    vs := []Vendor{{Name: "Kestrel Freight "}}','    if _, ok := matchVendor(Invoice{Vendor: "kestrel freight"}, vs); !ok {','        t.Fatal("padded name did not match")','    }','}']);
  await say('forge','go test ./recon/...');await wait(800);out('ok      recon   0.412s','ok');
  await say('forge','git commit -m "Fix vendor match on padded names"');out('1 file changed, 2 insertions(+), 1 deletion(-)');setA('forge','idle','tests green');fin('forge','fixed the vendor match');
  JOBS[1].p=Math.min(JOBS[1].p,.2);
}
const SC=[()=>scSheet(0),scMarket,scCode,()=>scSheet(1),scMarket,()=>scSheet(2)];
(async()=>{await wait(600);for(let i=0;;i++){$('#runid').textContent='r-'+(4471+i);await SC[i%SC.length]();done++;await wait(rnd(1500,3500))}})();

// Anything typed here gets a real answer, which is what makes it feel live
async function userTask(q){
  const a=/sheet|budget|number|total|invoice|cost|variance/i.test(q)?'ledger':/stock|price|market|trade|buy|sell/i.test(q)?'tape':/code|bug|test|fix|deploy|build/i.test(q)?'forge':'courier';
  userQ.push(q);const td=tdAdd(q.slice(0,60),a+', from you','doing');td.you=1;todo();roster();await wait(600);
  line(`<b class="a-${a}">${a}</b> <i>▸</i> <span>picked up "${esc(q.slice(0,70))}"</span>`);
  const steps={ledger:['pull the ledger rows it touches','work the numbers','write the result to the sheet'],tape:['pull quotes','check it against the paper book','no order placed, paper account'],forge:['read the code around it','make the change on a branch','run the tests'],courier:['search the inbox and calendar','draft it','leave it in drafts for you']}[a];
  for(const s of steps){await wait(rnd(600,1300));out(s);activity+=20}
  await wait(500);out(`done in ${rnd(2,7).toFixed(1)}s · ${fmt(ri(900,5200))} tokens`,'ok');
  if(a==='courier'&&/mail|email|reply|write|send/i.test(q))mailAdd('courier, draft','Draft: '+esc(q.slice(0,48)),'Left in drafts for you to read before it goes anywhere. Open it and type over anything you want changed.');
  userQ.splice(userQ.indexOf(q),1);done++;td.st='done';td.at=Date.now();td.note='done '+hm(new Date());todo();fin(a,'did "'+q.slice(0,36)+'"');
}
function setPause(p){paused=p;$('#pz').textContent=p?'resume':'pause';$('#st2').textContent=p?'paused':'';$('#term h2 .dot').className='dot '+(p?'':'acting')}
$('#pz').onclick=()=>setPause(!paused);
$('#ask').onsubmit=e=>{
  e.preventDefault();const q=$('#q').value.trim();if(!q)return;$('#q').value='';
  line(`<b class="a-you">you</b> <i>▸</i> <span>${esc(q)}</span>`);
  const i=SY.findIndex(s=>new RegExp('\\b'+s.s+'\\b','i').test(q));
  if(/^(help|\?)$/i.test(q)){['workspaces 1 to 4 are along the top','a ticker like NRVA or KSTR switches the chart','pause, resume, faster, slower','anything else goes to whichever agent fits','click a number in the sheet to change it, click a mail to answer it','tick things off the todo list, or reopen them','double click a window title to make it big'].forEach(t=>out(t))}
  else if(/^(pause|stop|hold)$/i.test(q)){setPause(true);out('paused, say resume')}
  else if(/^(resume|go|continue|start)$/i.test(q)){setPause(false);out('running','ok')}
  else if(/^(faster|slower)$/i.test(q)){speed=Math.max(.5,Math.min(4,speed*(/f/i.test(q)?2:.5)));$('#spd').textContent=speed+'×';out('speed '+speed+'×')}
  else if(i>=0){pickSym(i,true);const s=SY[i];out(`${s.s} ${s.n} · ${f2(s.p)} ${sg(chg(s))}`,chg(s)>=0?'ok':'bad')}
  else userTask(q);
};
addEventListener('keydown',e=>{if(e.key==='/'&&!/INPUT|TEXTAREA/.test(document.activeElement.tagName)){e.preventDefault();$('#q').focus()}});

// The remote session bar and its connect screen
const veil=$('#veil'),vmsg=$('#veilmsg');
async function connect(){veil.className='';for(const t of ['Connecting…','Authenticating…','Starting display…']){vmsg.textContent=t;await new Promise(r=>setTimeout(r,450))}veil.className='off';$('.rd .led').style.background='';setPause(false)}
$('#rdx').onclick=()=>{setPause(true);$('.rd .led').style.background=C.bad;vmsg.textContent='You disconnected. The session is still running on the host.';veil.className='ask'};
$('#veilbtn').onclick=connect;
$('#rdfs').onclick=()=>document.fullscreenElement?document.exitFullscreen():document.documentElement.requestFullscreen().catch(()=>{});
const rdres=()=>$('#rdres').textContent=`${Math.round(innerWidth*devicePixelRatio)} × ${Math.round(innerHeight*devicePixelRatio)} · fit to window`;
addEventListener('resize',rdres);rdres();
setInterval(()=>{if(paused)return;const ms=ri(18,31)+(Math.random()<.06?ri(20,70):0);$('#rdms').textContent=ms+' ms';$('#rdfps').textContent=ms>45?ri(41,55):ri(58,60)},2000);
connect();

[['Priya Raman, Controller','Re: FX rates for the reval','Treasury posts them at 4. Run it after that please.',38],['Marcus Oyelaran, Ops','Dock 4 scanner counts look off','Counts from last night are about 2% under the manifest. Can someone reconcile?',71],['Elena Soto, People','Open enrollment reminder','Closes Friday. Nothing to do if you are keeping the same plan.',124],['Tom Brandvold, Kestrel Freight','Invoice 4471 status','Checking on 4471, it shows past due on our side.',190],['Priya Raman, Controller','Close calendar for January','Draft attached. Day 3 is tight with the holiday, tell me if accruals need another day.',233],['Marcus Oyelaran, Ops','Carrier scorecards','On time rates by carrier for Q4 are in the shared drive. Two of them slipped under 90%.',281],['Dana Whitlock, Finance','Board pack page order','Moving variance ahead of headcount this quarter, the pages update from the sheet either way.',325],['Elena Soto, People','Holiday on call sheet','Need one name per day from the 24th to the 2nd. Courier filled in what it knew.',372]].reverse().forEach(a=>mailAdd(...a));
sheetLoad(...SHEETS[0].slice(0,2),mkRows(SHEETS[0][2]).map(r=>({...r,b:Math.round(r.a*rnd(.9,1.1)/10)*10})));sheetCalc();
CB.innerHTML=['-- open items the close is waiting on','with open_items as (','  select vendor, sum(amount) as amt, min(due) as oldest','  from ap_ledger where status = "open" group by vendor',')','select vendor, amt, oldest from open_items','where amt > 5000 order by oldest','','-- anything older than 60 days goes to Priya','select vendor, amt, julianday("now") - julianday(oldest) as age','from open_items where age > 60','order by age desc','','-- totals by aging bucket for the close pack','select case when age > 90 then "90+" when age > 60 then "61 to 90"','            when age > 30 then "31 to 60" else "current" end as bucket,','       sum(amt) as amt, count(*) as n','from open_items group by bucket order by bucket'].map((t,i)=>`<div class="cl"><u>${i+1}</u><span>${hl(t)}</span></div>`).join('');codeTabs('recon/match.go');codeTabs('backtest/ma_cross.py');codeTabs('close/open_items.sql');
for(let i=14;i>0;i--)logln(`${hms(new Date(Date.now()-i*1900))} <span class="ok">INF</span> ${pick(['sheets','imap','quotes','ci','gateway'])}.${pick(['read','write','sync','poll'])} ok ${ri(8,300)}ms`);
layout();roster();market();heat();jobs();todo();
setInterval(()=>$('#clock').textContent=hms(new Date()),1000);$('#clock').textContent=hms(new Date());
line('<span class="mu">4 agents attached · type below or press / to talk to them</span>','o');
