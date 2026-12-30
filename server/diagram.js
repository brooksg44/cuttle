// Draws application networks and execution control charts. The dashboard and
// the VS Code extension both load this file; the extension's editor.js builds
// on the scene that network and ecc return.
const CuttleDiagram=(()=>{
const NS='http://www.w3.org/2000/svg';
const el=(t,a={},s)=>{const e=document.createElementNS(NS,t);for(const k in a)e.setAttribute(k,a[k]);if(s!=null)e.textContent=s;return e};
const fmt=v=>typeof v==='number'&&!Number.isInteger(v)?v.toFixed(2):v===true?'TRUE':v===false?'FALSE':v&&typeof v==='object'?Object.entries(v).map(([k,x])=>k+' '+fmt(x)).join(', '):String(v);
const cut=(s,n)=>s.length>n?s.slice(0,n-1)+'…':s;
const W=230,R=15,HEAD=38;let refs={},prev={},states={};
const place=b=>b.device?b.device+'.'+b.resource:'';
const size=(svg,parts)=>{let w=200,h=100;for(const p of parts){w=Math.max(w,p.x+p.w+60);h=Math.max(h,p.y+p.h+60)}svg.setAttribute('width',w);svg.setAttribute('height',h);svg.setAttribute('viewBox',`0 0 ${w} ${h}`)};

// Columns by longest event/data path; edges that close a loop are ignored.
function arrange(n){
  const by=Object.fromEntries(n.blocks.map(b=>[b.name,b])),out={};n.blocks.forEach(b=>out[b.name]=new Set());
  [...n.events,...n.data].forEach(([a,b])=>out[a.split('.')[0]].add(b.split('.')[0]));
  const mark={},topo=[],back=new Set();
  const visit=a=>{mark[a]=1;for(const b of out[a]){if(mark[b]===1)back.add(a+'>'+b);else if(!mark[b])visit(b)}mark[a]=2;topo.unshift(a)};
  n.blocks.forEach(b=>mark[b.name]||visit(b.name));
  const col={};topo.forEach(a=>{col[a]??=0;for(const b of out[a])if(!back.has(a+'>'+b))col[b]=Math.max(col[b]??0,col[a]+1)});
  // A block that only feeds others sits just before the first of them.
  const fed=new Set(topo.flatMap(a=>[...out[a]]));
  for(const a of topo)if(!fed.has(a)&&out[a].size)col[a]=Math.max(0,Math.min(...[...out[a]].map(b=>col[b]))-1);
  const frames=[];let top=10,width=0;
  for(const d of new Set(n.blocks.map(place))){
    const ys={};let bottom=top+30;
    for(const a of topo){const b=by[a];if(place(b)!==d)continue;
      const c=col[a],y=ys[c]??top+34;b.x=24+c*(W+90);b.y=y;ys[c]=y+b.h+22;bottom=Math.max(bottom,y+b.h);width=Math.max(width,b.x+W+30)}
    frames.push({d,y:top,h:bottom-top+14});top=bottom+32;
  }
  // Positions someone chose win. What has none goes below them.
  const saved=n.blocks.filter(b=>b.at);
  if(!saved.length)return{frames,width};
  let y=0;for(const b of saved){[b.x,b.y]=b.at;y=Math.max(y,b.y+b.h)}
  let x=24;for(const b of n.blocks)if(!b.at){b.x=x;b.y=y+40;x+=W+40}
  return{frames:[],width};
}

function network(host,n,onClick){
  refs={};prev={};
  for(const b of n.blocks){b.w=W;b.er=Math.max(b.ei.length,b.eo.length);b.h=HEAD+(b.er+Math.max(b.in.length,b.out.length))*R+10}
  const {frames,width}=arrange(n),svg=el('svg'),wires=[],pins={},blocks={};
  const many=new Set(n.blocks.map(place)).size>1,low=el('g'),mid=el('g'),high=el('g');svg.append(low,mid,high);
  for(const f of frames)low.append(el('rect',{class:'dev',x:8,y:f.y,width:width-14,height:f.h,rx:6}),el('text',{class:'d',x:18,y:f.y+18},f.d));
  for(const b of n.blocks){
    const g=el('g',{'data-block':b.name,transform:`translate(${b.x},${b.y})`}),r=el('rect',{class:'b',width:W,height:b.h,rx:4});
    g.append(r,el('title',{},b.name+': '+b.type+' ('+b.kind+')'+(b.comment?'\n'+b.comment:'')));
    g.append(el('text',{class:'n',x:8,y:15},b.name),el('text',{class:'d',x:8,y:29},b.type+(!frames.length&&many?'  @'+place(b):'')));
    const st=el('text',{class:'st',x:W-8,y:15,'text-anchor':'end'});g.append(st);const vals={};
    for(const [side,ps,ev] of [['>',b.ei,1],['<',b.eo,1],['>',b.in,0],['<',b.out,0]])ps.forEach((p,i)=>{
      const l=side==='>',x=l?0:W,y=HEAD+(ev?i:b.er+i)*R+8,fixed=b.params?.[p];
      const t=el('text',{x:x+(l?7:-7),y:y+4,'text-anchor':l?'start':'end'}),v=el('tspan',{class:ev||fixed!==undefined?'d':'v'});
      t.append(el('tspan',{},p+' '),v);if(fixed!==undefined)v.textContent=cut(fixed,24-p.length);
      const tip=el('title',{},b.name+'.'+p+(b.types?.[p]?' : '+b.types[p]:ev?' (event)':'')+(fixed!==undefined?' := '+fixed:''));t.append(tip);vals[p]={v,tip,base:tip.textContent,room:24-p.length};
      const dot=el('circle',{cx:x,cy:y,r:3,fill:ev?'var(--ev)':'var(--data)'}),grab=el('circle',{class:'pin',cx:x,cy:y,r:8,fill:'transparent','data-pin':side+b.name+'.'+p,'data-ev':ev});
      g.append(dot,t,grab);pins[side+b.name+'.'+p]={b,x,y,side,ev:!!ev,dot,id:b.name+'.'+p}});
    refs[b.name]={r,st,vals};blocks[b.name]={b,g,r};high.append(g);if(onClick)g.addEventListener('click',e=>onClick(b,e));
  }
  const route=w=>{const p=pins['<'+w.s],q=pins['>'+w.d],a=[p.b.x+p.x,p.b.y+p.y],b=[q.b.x+q.x,q.b.y+q.y],k=Math.max(40,Math.abs(b[0]-a[0])/3);
    const d=`M${a}C${a[0]+k},${a[1]} ${b[0]-k},${b[1]} ${b}`;w.path.setAttribute('d',d);w.hit.setAttribute('d',d)};
  const wire=(ev,[s,d])=>{if(!pins['<'+s]||!pins['>'+d])return;const w={s,d,ev,path:el('path',{class:ev?'e':'dt'}),hit:el('path',{class:'hit','data-wire':wires.length})};
    w.hit.append(el('title',{},s+' → '+d));mid.append(w.path,w.hit);wires.push(w);route(w)};
  n.data.forEach(c=>wire(false,c));n.events.forEach(c=>wire(true,c));
  const fit=()=>{size(svg,n.blocks);if(frames.length)svg.setAttribute('width',Math.max(width,+svg.getAttribute('width')))};
  fit();host.replaceChildren(svg);
  return{svg,blocks,pins,wires,fit,top:high,move(name,x,y){const {b,g}=blocks[name];b.x=x;b.y=y;g.setAttribute('transform',`translate(${x},${y})`);for(const w of wires)if(w.s.startsWith(name+'.')||w.d.startsWith(name+'.'))route(w)}};
}

// An execution control chart: states in columns by distance from the first.
const SW=190;
function ecc(host,m,onClick){
  states={};
  const depth={[m.states[0].name]:0},todo=[m.states[0].name];
  while(todo.length){const a=todo.shift();for(const t of m.transitions)if(t.from===a&&depth[t.to]===undefined){depth[t.to]=depth[a]+1;todo.push(t.to)}}
  const far=Math.max(...Object.values(depth)),col=[],high=s=>34+s.actions.length*R;
  for(const s of m.states)(col[depth[s.name]??far+1]??=[]).push(s);
  const svg=el('svg'),defs=el('defs'),mk=el('marker',{id:'arrow',viewBox:'0 0 8 8',refX:7,refY:4,markerWidth:7,markerHeight:7,orient:'auto-start-reverse'});
  mk.append(el('path',{d:'M0,0L8,4L0,8z',style:'fill:var(--dim);stroke:none'}));defs.append(mk);
  const lines=el('g'),boxes=el('g'),texts=el('g');svg.append(defs,lines,boxes,texts);
  const box={},GX=250,GY=110,stack=c=>(c||[]).reduce((h,s)=>h+high(s)+GY,0),tall=Math.max(...col.map(stack));
  col.forEach((c,x)=>{let y=60+(tall-stack(c))/2;for(const s of c){box[s.name]={x:30+x*(SW+GX),y,w:SW,h:high(s)};y+=high(s)+GY}});
  const saved=m.states.filter(s=>s.at);
  if(saved.length){let y=0,x=30;for(const s of saved){const b=box[s.name];[b.x,b.y]=s.at;y=Math.max(y,b.y+b.h)}
    for(const s of m.states)if(!s.at){const b=box[s.name];b.x=x;b.y=y+60;x+=SW+60}}
  const edge=(b,dx,dy)=>{const k=Math.min(b.w/2/Math.max(1e-6,Math.abs(dx)),b.h/2/Math.max(1e-6,Math.abs(dy)));return[b.x+b.w/2+dx*k,b.y+b.h/2+dy*k]};
  const trans=[],seen={};
  m.transitions.forEach((t,index)=>{if(!box[t.from]||!box[t.to])return;
    const n=seen[t.from+'>'+t.to]=(seen[t.from+'>'+t.to]||0)+1,full=(t.event+(t.guard?' ['+t.guard+']':'')).trim()||'1',id={'data-trans':trans.length};
    const x={t,index,n,path:el('path',{class:'tr','marker-end':'url(#arrow)'}),hit:el('path',{class:'hit',...id}),label:el('text',{class:'tl','text-anchor':'middle',...id},cut(full,34))};
    for(const e of [x.hit,x.label])e.append(el('title',{},t.from+' → '+t.to+': '+full));
    if(onClick)x.label.addEventListener('click',()=>onClick(t));lines.append(x.path,x.hit);texts.append(x.label);trans.push(x)});
  const route=()=>{for(const {t,n,path,hit,label} of trans){const a=box[t.from],b=box[t.to];let d,lx,ly;
    if(a===b){const x=a.x+a.w/2,k=34+n*18;d=`M${x-24},${a.y}C${x-40},${a.y-k} ${x+40},${a.y-k} ${x+24},${a.y}`;lx=x;ly=a.y-k*.78}
    else{const ax=a.x+a.w/2,ay=a.y+a.h/2,bx=b.x+b.w/2,by=b.y+b.h/2,L=Math.hypot(bx-ax,by-ay)||1,off=14+n*26;
      const cx=(ax+bx)/2+(by-ay)/L*off*2,cy=(ay+by)/2-(bx-ax)/L*off*2,p=edge(a,cx-ax,cy-ay),q=edge(b,cx-bx,cy-by);
      d=`M${p}Q${cx},${cy} ${q}`;lx=(p[0]+2*cx+q[0])/4;ly=(p[1]+2*cy+q[1])/4}
    path.setAttribute('d',d);hit.setAttribute('d',d);label.setAttribute('x',lx);label.setAttribute('y',ly+4)}};
  const parts={};
  m.states.forEach((s,i)=>{const b=box[s.name],g=el('g',{'data-state':s.name,transform:`translate(${b.x},${b.y})`}),r=el('rect',{class:'b',width:b.w,height:b.h,rx:4});g.append(r);
    if(i===0)g.append(el('rect',{x:3,y:3,width:b.w-6,height:b.h-6,rx:3,style:'fill:none;stroke:var(--line)'}));
    g.append(el('text',{class:'n',x:12,y:21},s.name));
    s.actions.forEach((a,j)=>{const t=el('text',{x:12,y:38+j*R});if(a.algorithm)t.append(el('tspan',{class:'v'},a.algorithm+' '));if(a.output)t.append(el('tspan',{style:'fill:var(--ev)'},'→ '+a.output));g.append(t)});
    g.append(el('circle',{class:'grip',cx:b.w,cy:b.h/2,r:6,'data-grip':s.name}));
    if(onClick)g.addEventListener('click',()=>onClick(s));states[s.name.toLowerCase()]=r;parts[s.name]={s,g,r,b};boxes.append(g)});
  const fit=()=>size(svg,Object.values(box));
  route();fit();host.replaceChildren(svg);
  return{svg,states:parts,trans,fit,top:texts,move(name,x,y){const {b,g}=parts[name];b.x=x;b.y=y;g.setAttribute('transform',`translate(${x},${y})`);route()}};
}
const setState=name=>{for(const k in states)states[k].classList.toggle('hot',!!name&&k===name.toLowerCase())};
function update(instances){
  for(const i of instances){const r=refs[i.path];if(!r)continue;r.st.textContent=i.state||'';let n=0;
    for(const k in i.vars){const c=r.vals[k];if(c){const s=fmt(i.vars[k]);c.v.textContent=cut(s,Math.max(6,Math.min(13,c.room)));c.v.setAttribute('class','v');c.tip.textContent=c.base+'\n'+s.split(', ').join('\n')}}
    for(const k in i.events){n+=i.events[k];if(r.vals[k])r.vals[k].v.textContent=i.events[k]||''}
    r.r.classList.toggle('hot',prev[i.path]!==undefined&&prev[i.path]!==n);prev[i.path]=n}
}
return{network,ecc,update,setState,fmt,el,W};
})();
