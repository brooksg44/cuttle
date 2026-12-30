// The visual editor. It owns no program: every change is sent to the language
// server as an operation, which edits the .fb text; the new text comes back as
// a new model to draw.
(()=>{
const api=acquireVsCodeApi(),$=i=>document.getElementById(i),D=CuttleDiagram,host=$('host'),side=$('side');
let model,data=[],scene,sel=[],zoom=1,drag=null,want=null,busy=0,openTimer;
const h=(tag,props={},...kids)=>{const e=document.createElement(tag);for(const k in props)if(k in e)e[k]=props[k];else e.setAttribute(k,props[k]);e.append(...kids);return e};
const net=()=>model.kind==='network',can=()=>model&&model.editable&&!model.broken;
const same=(a,b)=>a.toLowerCase()===b.toLowerCase();
const say=t=>{$('msg').textContent=t||'';$('msg').hidden=!t};
const parts=()=>net()?scene.blocks:scene.states;
const boxOf=n=>{const p=parts()[n];return p.b};
const posOf=n=>{const b=boxOf(n);return[Math.round(b.x),Math.round(b.y)]};

// ---- sending edits ----
function edit(ops,select){
  ops=[].concat(ops);if(!can()||!ops.length)return;
  // Edits queue up in the extension. One that counts transitions can't wait
  // behind another, which may have renumbered them.
  if(busy&&ops.some(o=>o.index!==undefined)){say('The last change was still being applied. Try that again.');return}
  say('');busy++;want=select||want;
  api.postMessage({type:'edit',ops});
}
// The first change to a diagram that was arranged automatically pins it all
// down, or the rest would jump.
const frozen=()=>{const l={};for(const n in parts()){const p=parts()[n];if(!(p.s||p.b).at)l[n]=posOf(n)}return l};
const place=l=>({do:'layout',layout:{...frozen(),...l}});
const free=(base,used)=>{let i=1;while(used.some(u=>same(u,base+i)))i++;return base+i};

// ---- selection ----
const has=(kind,id)=>sel.some(s=>s.kind===kind&&s.id===id);
function select(l){
  sel=l;want=null;
  for(const n in parts())parts()[n].g.classList.toggle('sel',has('part',n));
  if(net())scene.wires.forEach(w=>{const on=has('part',w.s.split('.')[0])||has('part',w.d.split('.')[0]);
    w.path.classList.toggle('near',on);w.path.classList.toggle('far',!on&&l.some(s=>s.kind==='part'));w.path.classList.toggle('sel',has('wire',w.s+'>'+w.d+w.ev))});
  else scene.trans.forEach(t=>{const near=has('part',t.t.from)||has('part',t.t.to);t.path.classList.toggle('near',near);t.path.classList.toggle('far',!near&&l.some(s=>s.kind==='part'));const on=has('trans',t.index);t.path.classList.toggle('sel',on);t.label.classList.toggle('sel',on)});
  inspect();
}
const wireOf=id=>scene.wires.find(w=>w.s+'>'+w.d+w.ev===id);
function remove(){
  const ops=[];
  for(const s of sel){
    if(s.kind==='wire'){const w=wireOf(s.id);ops.push({do:'disconnect',src:w.s,dst:w.d,event:w.ev})}
    if(s.kind==='part'&&net()&&boxOf(s.id).kind!=='boundary')ops.push({do:'delBlock',name:s.id});
    if(s.kind==='part'&&!net())ops.push({do:'delState',name:s.id});
    if(s.kind==='trans')ops.push({do:'delTransition',index:s.id,from:model.transitions[s.id].from});
  }
  // Wires first, then transitions from the last, so nothing is named twice or renumbered.
  const rank=o=>o.do==='disconnect'?0:o.do==='delTransition'?1:2;
  ops.sort((a,b)=>rank(a)-rank(b)||(b.index??0)-(a.index??0));
  edit(ops,[]);
}

// ---- the inspector ----
const row=(label,node)=>h('label',{className:'row'},h('span',{textContent:label,title:label}),node);
const input=(value,done,props={})=>{const e=h('input',{value,disabled:!can(),spellcheck:false,...props});const old=value;
  e.onchange=()=>{if(e.value!==old)done(e.value.trim())};e.onkeydown=k=>{if(k.key==='Escape'){e.value=old;e.blur()}};return e};
const pick=(value,opts,done)=>{const e=h('select',{disabled:!can()});for(const o of opts){const [v,t]=Array.isArray(o)?o:[o,o];e.append(new Option(t,v))}e.value=value;e.onchange=()=>done(e.value);return e};
const button=(t,f,cls='')=>h('button',{textContent:t,className:cls,onclick:f});
const source=line=>button('Go to source',()=>api.postMessage({type:'goto',line}));
const list=(id,opts)=>{const d=h('datalist',{id});for(const o of opts)d.append(new Option(o));return d};
function inspect(){
  if(document.activeElement&&side.contains(document.activeElement))document.activeElement.blur();
  side.replaceChildren();
  if(sel.length>1){side.append(h('h2',{textContent:sel.length+' selected'}),h('div',{className:'acts'},button('Delete',remove,'edit')));return}
  const s=sel[0];
  if(!s||s.kind==='part'&&net()&&boxOf(s.id).kind==='boundary')return iface();
  ({part:net()?block:state,wire,trans})[s.kind](s.id);
}
function block(name){
  const b=boxOf(name),wired=Object.fromEntries([...model.data].map(([a,c])=>[c,a]));
  side.append(h('h2',{textContent:b.type}));if(b.comment)side.append(h('p',{textContent:b.comment}));
  side.append(row('Name',input(b.name,v=>edit({do:'renameBlock',name,to:v},[{kind:'part',id:v}]))));
  if(model.app&&model.places.length>1){const at=model.places.includes(b.device)?b.device:b.device+'.'+b.resource;side.append(row('Runs on',pick(at,model.places,v=>edit({do:'place',name,to:v}))))}
  if(b.in.length)side.append(h('h2',{textContent:'Inputs'}));
  for(const p of b.in){const from=wired[name+'.'+p],t=b.types?.[p]||'';
    if(from){side.append(row(p,h('span',{textContent:'← '+from,title:from})));continue}
    const e=input(b.params?.[p]??'',v=>edit({do:'setParam',name,pin:p,value:v}),{placeholder:t,title:t});
    if(p==='POINT'){const ty=b.type.replace(/^(READ|WRITE)_/,'');e.setAttribute('list','points');side.append(list('points',model.points.filter(x=>x.type===ty).map(x=>x.name)))}
    side.append(row(p,e))}
  side.append(h('div',{className:'acts'},button('Open type',()=>api.postMessage({type:'open',name:b.type})),source(b.line),button('Delete',remove,'edit')));
}
function wire(id){
  const w=wireOf(id);side.append(h('h2',{textContent:w.ev?'Event connection':'Data connection'}),h('p',{textContent:w.s+' → '+w.d}),h('div',{className:'acts'},button('Delete',remove,'edit')));
}
function state(name){
  const s=scene.states[name].s,first=model.states[0].name===name,outs=model.pins.EVENT_OUTPUT.map(e=>e.name);
  const set=(i,a)=>{const l=s.actions.map(x=>({...x}));if(a)l[i]=a;else l.splice(i,1);edit({do:'setActions',name,actions:l})};
  side.append(h('h2',{textContent:'State'}),row('Name',input(name,v=>edit({do:'renameState',name,to:v},[{kind:'part',id:v}]))));
  side.append(first?h('p',{textContent:'The chart starts here.'}):button('Make it the initial state',()=>edit({do:'initialState',name}),'edit'));
  side.append(h('h2',{textContent:'On entry, in order'}),list('algs',model.algorithms.map(a=>a.name)));
  s.actions.forEach((a,i)=>{const alg=model.algorithms.find(x=>a.algorithm&&same(x.name,a.algorithm)),out=outs.find(o=>a.output&&same(o,a.output))||a.output;
    const e=input(a.algorithm,v=>set(i,{algorithm:v,output:a.output}),{placeholder:'algorithm','aria-label':'Algorithm'});e.setAttribute('list','algs');
    side.append(h('div',{className:'line'},e,pick(out||'',[['','no event'],...outs.map(o=>[o,'→ '+o])],v=>set(i,{algorithm:a.algorithm,output:v})),h('button',{textContent:'×',title:'Remove this action',className:'edit',onclick:()=>set(i)})));
    if(alg)side.append(button('Edit '+alg.name+' in the text',()=>api.postMessage({type:'goto',line:alg.line+1}),'link'))});
  const add=input('',v=>v&&set(s.actions.length,{algorithm:v,output:''}),{placeholder:'add an algorithm: new or existing'});add.setAttribute('list','algs');
  side.append(h('div',{className:'line edit'},add));
  if(outs.length)side.append(h('div',{className:'line edit'},pick('',[['','or emit an event…'],...outs],v=>v&&set(s.actions.length,{algorithm:'',output:v}))));
  side.append(h('div',{className:'acts'},source(s.line),button('Delete',remove,'edit')));
}
function trans(i){
  const t=model.transitions[i],evs=model.pins.EVENT_INPUT.map(e=>e.name),ahead=model.transitions.slice(0,i).filter(x=>x.from===t.from).length;
  const set=o=>edit({do:'setTransition',index:i,from:t.from,to:t.to,on:t.event,guard:t.guard,...o});
  side.append(h('h2',{textContent:'Transition'}),row('From',h('span',{textContent:t.from})),row('To',pick(t.to,model.states.map(s=>s.name),v=>set({to:v}))),
    row('Event',pick(evs.find(e=>same(e,t.event))||t.event,[['','any'],...evs],v=>set({on:v}))),row('Guard',input(t.guard,v=>set({guard:v}),{placeholder:'ST condition, or empty'})));
  if(!t.event&&!t.guard)side.append(h('p',{textContent:'Taken at once: no event and no guard.'}));
  side.append(h('p',{textContent:ahead?`Tried after ${ahead} other${ahead>1?'s':''} from ${t.from}.`:`Tried first from ${t.from}.`}));
  if(ahead)side.append(button('Try it earlier',()=>{let to=i-1;while(model.transitions[to].from!==t.from)to--;edit({do:'raiseTransition',index:i,from:t.from},[{kind:'trans',id:to}])},'edit'));
  side.append(h('div',{className:'acts'},source(t.line),button('Delete',remove,'edit')));
}
function iface(){
  if(model.app){side.append(h('h2',{textContent:model.name}),h('p',{textContent:`${model.blocks?.length||0} blocks. Select one to see its settings.`}));help();return}
  side.append(h('h2',{textContent:'Interface of '+model.name}));
  const names={EVENT_INPUT:'Event inputs',EVENT_OUTPUT:'Event outputs',VAR_INPUT:'Data inputs',VAR_OUTPUT:'Data outputs',VAR:'Internal variables'};
  for(const k in names){
    if(k==='VAR'&&model.kind!=='ecc')continue;
    const ev=k.startsWith('EVENT'),vars=model.pins[k==='EVENT_INPUT'?'VAR_INPUT':'VAR_OUTPUT'].map(v=>v.name);
    side.append(h('h2',{textContent:names[k]}));
    for(const p of model.pins[k]){
      const set=o=>edit({do:'setPin',section:k,name:p.name,type:p.type||'',value:p.init||'',with:p.with||[],...o});
      const f=ev?input((p.with||[]).join(', '),v=>set({with:v.split(/[\s,]+/).filter(Boolean)}),{placeholder:'WITH: '+(vars.slice(0,3).join(', ')||'no data'),title:'Data that travels with '+p.name})
        :input(p.type+(p.init?' := '+p.init:''),v=>{const [t,...r]=v.split(':=');set({type:t.trim(),value:r.join(':=').trim()})},{title:'Type, and := initial value'});
      side.append(h('div',{className:'line'},h('b',{textContent:p.name,title:p.name}),f,h('button',{textContent:'×',title:'Delete '+p.name,className:'edit',onclick:()=>edit({do:'delPin',section:k,name:p.name})})))}
    side.append(h('div',{className:'line edit'},input('',v=>{const [,n,t='',i='']=v.match(/^\s*(\w+)\s*(?::\s*([^:=]+?)\s*(?::=\s*(.*))?)?$/)||[,v];edit({do:'addPin',section:k,name:n,type:t,value:i,with:[]})},{placeholder:ev?'add: NAME':'add: NAME : TYPE'})))}
  help();
}
function help(){
  if(!can())return;
  side.append(h('h2',{textContent:'Editing'}),h('p',{textContent:net()?'Drag from a pin to another pin to connect them. Drag a block to move it. Double-click an empty spot to add a block, or a block to open its type.'
    :'Drag the dot on a state to another state to add a transition. Double-click an empty spot to add a state.'}),h('p',{textContent:'Delete removes, Ctrl/Cmd+Z undoes, Ctrl/Cmd+S saves. Shift-click or drag a box to select several.'}));
}

// ---- adding ----
let dropAt;
const centre=()=>{const r=host.getBoundingClientRect(),s=scene?.svg.getBoundingClientRect()||r;return[Math.max(10,(r.left+r.width/2-s.left)/zoom-D.W/2),Math.max(10,(r.top+r.height/3-s.top)/zoom)].map(Math.round)};
function palette(at){
  if(!can())return;
  dropAt=at||centre();const pal=$('pal'),q=h('input',{placeholder:'Find a block type','aria-label':'Find a block type'}),l=h('div');let i=0;
  const add=t=>{pal.hidden=true;const base=t.name.replace(/^E_/,'').replace(/^(READ|WRITE)_.*/,'$1').toLowerCase(),name=free(base,model.blocks.map(b=>b.name));
    edit([{do:'addBlock',name,type:t.name},place({[name]:dropAt})],[{kind:'part',id:name}])};
  const fill=()=>{const w=q.value.toLowerCase(),m=model.library.filter(t=>(t.name+' '+(t.comment||'')).toLowerCase().includes(w)).sort((a,b)=>a.lib-b.lib||!a.name.toLowerCase().startsWith(w)-!b.name.toLowerCase().startsWith(w));
    i=Math.min(i,Math.max(0,m.length-1));l.replaceChildren(...m.map((t,n)=>h('button',{className:n===i?'at':'',onclick:()=>add(t)},t.name,h('small',{textContent:t.comment||t.kind}))));l.querySelector('.at')?.scrollIntoView({block:'nearest'});return m};
  q.oninput=()=>{i=0;fill()};q.onkeydown=e=>{if(e.key==='ArrowDown'||e.key==='ArrowUp'){i=Math.max(0,i+(e.key==='ArrowDown'?1:-1));fill();e.preventDefault()}if(e.key==='Enter'){const m=fill();if(m[i])add(m[i])}if(e.key==='Escape')pal.hidden=true};
  pal.replaceChildren(q,l);pal.hidden=false;fill();q.focus();
}
function addState(at){const name=free('STATE',model.states.map(s=>s.name));edit([{do:'addState',name},place({[name]:at||centre()})],[{kind:'part',id:name}])}
function newType(){
  const pal=$('pal'),n=h('input',{placeholder:'Name of the new block type','aria-label':'Name of the new block type'}),go=kind=>{if(!n.value.trim())return n.focus();pal.hidden=true;api.postMessage({type:'edit',ops:[{do:'newType',name:n.value.trim(),type:kind}],open:n.value.trim()});busy++};
  n.onkeydown=e=>{if(e.key==='Enter')go('basic');if(e.key==='Escape')pal.hidden=true};
  pal.replaceChildren(n,h('div',{},h('button',{onclick:()=>go('basic')},'Basic',h('small',{textContent:'a state chart and ST algorithms'})),h('button',{onclick:()=>go('composite')},'Composite',h('small',{textContent:'a network of other blocks'}))));pal.hidden=false;n.focus();
}

// ---- pointer ----
const point=e=>{const r=scene.svg.getBoundingClientRect();return[(e.clientX-r.left)/zoom,(e.clientY-r.top)/zoom]};
const under=(e,q)=>document.elementsFromPoint(e.clientX,e.clientY).find(x=>x.matches?.(q));
host.addEventListener('pointerdown',e=>{
  $('pal').hidden=true;if(!scene||e.button)return;
  const r=host.getBoundingClientRect();if(e.clientX>r.left+host.clientWidth||e.clientY>r.top+host.clientHeight)return; // a scroll bar
  host.focus({preventScroll:true});e.preventDefault();
  const t=e.target,at=point(e),p=t.closest('[data-block],[data-state]'),name=p?.dataset.block??p?.dataset.state;
  if(can()&&(t.dataset?.pin||t.dataset?.grip)){
    const from=t.dataset.pin?scene.pins[t.dataset.pin]:null,line=D.el('path',{class:'rubber'});scene.svg.append(line);
    drag={kind:'wire',from,state:t.dataset.grip,line,at};
    if(from)scene.svg.querySelectorAll('[data-pin]').forEach(x=>{const q=scene.pins[x.dataset.pin];x.classList.toggle('can',q.side!==from.side&&q.ev===from.ev)});
    else scene.svg.querySelectorAll('.grip').forEach(x=>x.classList.add('on'));
  }else if(name){
    const s={kind:'part',id:name};
    if(e.shiftKey)select(has('part',name)?sel.filter(x=>x.id!==name):[...sel,s]);else if(!has('part',name))select([s]);
    drag={kind:'move',at,name,shift:e.shiftKey,start:Object.fromEntries(sel.filter(x=>x.kind==='part').map(x=>[x.id,posOf(x.id)]))};
  }else if(t.dataset?.wire!==undefined){const w=scene.wires[t.dataset.wire];pickOne({kind:'wire',id:w.s+'>'+w.d+w.ev},e)}
  else if(t.dataset?.trans!==undefined)pickOne({kind:'trans',id:scene.trans[t.dataset.trans].index},e);
  else{drag={kind:'box',at,rect:D.el('rect',{class:'marquee'}),keep:e.shiftKey?sel:[]};scene.svg.append(drag.rect)}
  if(drag)host.setPointerCapture(e.pointerId);
});
const pickOne=(s,e)=>select(e.shiftKey?[...sel,s]:[s]);
host.addEventListener('pointermove',e=>{
  if(!drag)return;const [x,y]=point(e),[ax,ay]=drag.at;
  if(drag.kind==='wire'){drag.line.setAttribute('d',`M${ax},${ay}L${x},${y}`);return}
  if(!drag.moved&&Math.hypot(x-ax,y-ay)*zoom<4)return;drag.moved=true;
  if(drag.kind==='move'){if(!can())return;for(const n in drag.start){const [sx,sy]=drag.start[n],g=e.altKey?1:10;scene.move(n,Math.max(0,Math.round((sx+x-ax)/g)*g),Math.max(0,Math.round((sy+y-ay)/g)*g))}scene.fit();resize()}
  if(drag.kind==='box'){const b={x:Math.min(x,ax),y:Math.min(y,ay),width:Math.abs(x-ax),height:Math.abs(y-ay)};for(const k in b)drag.rect.setAttribute(k,b[k]);drag.b=b}
});
const stop=()=>{const d=drag;drag=null;d?.line?.remove();d?.rect?.remove();scene?.svg.querySelectorAll('.can,.on').forEach(x=>x.classList.remove('can','on'));return d};
host.addEventListener('pointercancel',()=>{const d=stop();if(d?.kind==='move')for(const n in d.start)scene.move(n,...d.start[n]);flush()});
host.addEventListener('pointerup',e=>{
  const d=stop();if(!d)return;
  if(d.kind==='wire'&&d.from){const to=scene.pins[under(e,'[data-pin]')?.dataset.pin];
    if(to&&to!==d.from){
      if(to.side===d.from.side)say(d.from.side==='<'?'Connect an output to an input.':'Connect an input to an output.');
      else if(to.ev!==d.from.ev)say('An event pin connects only to an event pin, and data to data.');
      else{const [a,b]=d.from.side==='<'?[d.from,to]:[to,d.from];edit({do:'connect',src:a.id,dst:b.id,event:a.ev},[{kind:'wire',id:a.id+'>'+b.id+a.ev}])}}}
  if(d.kind==='wire'&&d.state){const to=under(e,'[data-state] *')?.closest('[data-state]')?.dataset.state;
    if(to&&(to!==d.state||Math.hypot(point(e)[0]-d.at[0],point(e)[1]-d.at[1])>8)){const on=model.pins.EVENT_INPUT[0]?.name||'';
      edit({do:'addTransition',from:d.state,to,on,guard:on?'':'FALSE'},[{kind:'trans',id:model.transitions.length}])}}
  if(d.kind==='move'){
    if(d.moved&&can())edit(place(Object.fromEntries(Object.keys(d.start).map(n=>[n,posOf(n)]))));
    else if(!d.moved){if(!d.shift&&sel.length>1)select([{kind:'part',id:d.name}]);const x=parts()[d.name];clearTimeout(openTimer);openTimer=setTimeout(()=>api.postMessage({type:'reveal',line:(x.s||x.b).line}),220)}}
  if(d.kind==='box'){const b=d.b,l=b?Object.keys(parts()).filter(n=>{const q=boxOf(n);return q.x<b.x+b.width&&q.x+q.w>b.x&&q.y<b.y+b.height&&q.y+q.h>b.y}).map(id=>({kind:'part',id})):[];select([...d.keep,...l.filter(x=>!d.keep.some(k=>k.id===x.id))])}
  flush();
});
host.addEventListener('dblclick',e=>{
  if(!scene)return;clearTimeout(openTimer);
  // The press captured the pointer, so the event's own target is the host.
  const p=under(e,'[data-block] *,[data-state] *')?.closest('[data-block],[data-state]');
  if(p?.dataset.block){const b=boxOf(p.dataset.block);if(b.kind!=='boundary')api.postMessage({type:'open',name:b.type})}
  else if(p){const a=scene.states[p.dataset.state].s.actions.map(a=>model.algorithms.find(x=>a.algorithm&&same(x.name,a.algorithm))).find(Boolean);if(a)api.postMessage({type:'goto',line:a.line+1})}
  else if(can()&&!under(e,'.hit,.tl'))net()?palette(point(e).map(Math.round)):addState(point(e).map(Math.round));
});
host.addEventListener('wheel',e=>{if(!e.ctrlKey&&!e.metaKey||!scene)return;e.preventDefault();setZoom(zoom*Math.exp(-e.deltaY*.004),e)},{passive:false});
function resize(){const v=scene.svg.viewBox.baseVal;scene.svg.setAttribute('width',v.width*zoom);scene.svg.setAttribute('height',v.height*zoom)}
function setZoom(z,e){
  const r=host.getBoundingClientRect(),x=(e?e.clientX:r.left+r.width/2)-r.left,y=(e?e.clientY:r.top+r.height/2)-r.top,a=(host.scrollLeft+x)/zoom,b=(host.scrollTop+y)/zoom;
  zoom=Math.min(2.5,Math.max(.15,z));resize();host.scrollLeft=a*zoom-x;host.scrollTop=b*zoom-y;$('zoom').textContent=Math.round(zoom*100)+'%';
}
const fitView=()=>{const v=scene.svg.viewBox.baseVal;setZoom(Math.min(1,(host.clientWidth-4)/v.width,(host.clientHeight-4)/v.height))};
addEventListener('keydown',e=>{
  const typing=e.target.matches('input,select'),mod=e.ctrlKey||e.metaKey;
  if(mod&&e.key.toLowerCase()==='s'){e.preventDefault();if(typing)e.target.blur();api.postMessage({type:'save'})}
  if(typing)return;
  if(mod&&e.key.toLowerCase()==='z'){e.preventDefault();api.postMessage({type:e.shiftKey?'redo':'undo'})}
  if(mod&&e.key.toLowerCase()==='y'){e.preventDefault();api.postMessage({type:'redo'})}
  if(mod&&e.key.toLowerCase()==='a'&&scene){e.preventDefault();select(Object.keys(parts()).map(id=>({kind:'part',id})))}
  if((e.key==='Delete'||e.key==='Backspace')&&can())remove();
  if(e.key==='Escape'){$('pal').hidden=true;if(scene){const d=stop();if(d?.kind==='move')for(const n in d.start)scene.move(n,...d.start[n]);select([])}}
});

// ---- toolbar ----
$('back').onclick=()=>api.postMessage({type:'back'});$('inst').onchange=()=>paint();
$('add').onclick=()=>net()?palette():addState();$('new').onclick=newType;
$('tidy').onclick=()=>edit({do:'clearLayout'});
$('zoom').onclick=()=>setZoom(1);$('fit').onclick=()=>scene&&fitView();
$('in').onclick=()=>scene&&setZoom(zoom*1.25);$('out').onclick=()=>scene&&setZoom(zoom/1.25);

// ---- drawing ----
function paint(){
  const at=$('inst').value;
  if(model.kind==='ecc')D.setState(data.find(i=>i.path===at)?.state);
  // Inside a composite, its blocks are at instance.block.
  if(net())D.update(model.app?data:at?data.filter(i=>i.path.startsWith(at+'.')&&!i.path.slice(at.length+1).includes('.')).map(i=>({...i,path:i.path.slice(at.length+1)})):[]);
}
let pending;
function draw(m,opened){
  const again=model&&model.name===m.name&&model.uri===m.uri,left=host.scrollLeft,topp=host.scrollTop,ids=sel.slice();
  model=m;$('name').textContent=m.name;$('back').hidden=!opened;$('note').textContent='';
  document.body.classList.toggle('locked',!can());
  $('add').textContent=net()?'Add block':'Add state';$('add').hidden=$('tidy').hidden=m.kind==='service';
  if(m.broken)$('note').textContent='The text has an error. Fix it there to go on editing here.';
  else if(!m.editable)$('note').textContent='Built in: read only.';
  const keep=$('inst').value;$('inst').replaceChildren(...m.instances.map(p=>new Option(p,p)));if(m.instances.includes(keep))$('inst').value=keep;
  $('inst').hidden=m.app||!m.instances.length;host.replaceChildren();scene=null;sel=[];
  if(net()){m.blocks??=[];scene=D.network(host,m)}
  else if(m.kind==='ecc'){m.transitions??=[];scene=D.ecc(host,m)}
  else{side.replaceChildren();$('note').textContent='A service block, implemented in Go: nothing inside to draw.';return}
  setZoom(again?zoom:1);
  if(again){host.scrollLeft=left;host.scrollTop=topp}else fitView(),zoom<.6&&(setZoom(.6),host.scrollLeft=host.scrollTop=0);
  const l=(want||(again?ids:[])).filter(s=>s.kind==='part'?parts()[s.id]:s.kind==='wire'?net()&&wireOf(s.id):!net()&&m.transitions[s.id]);want=null;
  select(l);paint();
}
// A redraw during a drag would pull the diagram from under the pointer.
const flush=()=>{if(pending&&!drag){const p=pending;pending=null;show(p)}};
function show(p){let error;try{draw(p.model,p.opened)}catch(x){error=String(x.stack||x);$('note').textContent=error}
  api.postMessage({type:'drawn',shapes:document.querySelectorAll('svg rect,svg path:not(.hit)').length,error})}
addEventListener('message',e=>{const m=e.data;
  if(m.type==='model'){if(!model)say('');pending=m;flush()}
  if(m.type==='none')say(m.text);
  if(m.type==='edited'){busy=Math.max(0,busy-1);if(m.error){say(m.error);want=null;if(model&&!drag)show({model,opened:!$('back').hidden})}}
  if(m.type==='say')say(m.text);
  if(m.type==='live'){data=m.instances;if(model&&scene)paint()}});
api.postMessage({type:'ready'});
})();
