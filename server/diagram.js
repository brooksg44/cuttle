// Draws application networks and execution control charts. The dashboard and
// the VS Code extension both load this file.
const CuttleDiagram=(()=>{
const NS='http://www.w3.org/2000/svg';
const el=(t,a={},s)=>{const e=document.createElementNS(NS,t);for(const k in a)e.setAttribute(k,a[k]);if(s!=null)e.textContent=s;return e};
const fmt=v=>typeof v==='number'&&!Number.isInteger(v)?v.toFixed(2):v===true?'TRUE':v===false?'FALSE':typeof v==='object'?JSON.stringify(v):String(v);
const cut=(s,n)=>s.length>n?s.slice(0,n-1)+'…':s;
const W=230,R=15,HEAD=38;let refs={},prev={},states={};
function network(host,n,onClick){
  refs={};prev={};
  // Columns by longest event/data path; edges that close a loop are ignored.
  const by=Object.fromEntries(n.blocks.map(b=>[b.name,b])),out={};n.blocks.forEach(b=>out[b.name]=new Set());
  [...n.events,...n.data].forEach(([a,b])=>out[a.split('.')[0]].add(b.split('.')[0]));
  const mark={},topo=[],back=new Set();
  const visit=a=>{mark[a]=1;for(const b of out[a]){if(mark[b]===1)back.add(a+'>'+b);else if(!mark[b])visit(b)}mark[a]=2;topo.unshift(a)};
  n.blocks.forEach(b=>mark[b.name]||visit(b.name));
  const col={};topo.forEach(a=>{col[a]??=0;for(const b of out[a])if(!back.has(a+'>'+b))col[b]=Math.max(col[b]??0,col[a]+1)});
  const place=b=>b.device?b.device+'.'+b.resource:'',devs=[...new Set(n.blocks.map(place))];let top=10,width=0;const svg=el('svg');
  const pin={};
  for(const d of devs){
    const ys={};let bottom=top+30;
    for(const a of topo){const b=by[a];if(place(b)!==d)continue;
      const c=col[a],y=ys[c]??top+34,rows=Math.max(b.ei.length,b.eo.length)+Math.max(b.in.length,b.out.length),h=HEAD+rows*R+10;
      b.x=24+c*(W+90);b.y=y;b.h=h;ys[c]=y+h+22;bottom=Math.max(bottom,y+h);width=Math.max(width,b.x+W+30);
      const er=Math.max(b.ei.length,b.eo.length);
      b.ei.forEach((p,i)=>pin['>'+a+'.'+p]=[b.x,y+HEAD+i*R+8]);b.eo.forEach((p,i)=>pin['<'+a+'.'+p]=[b.x+W,y+HEAD+i*R+8]);
      b.in.forEach((p,i)=>pin['>'+a+'.'+p]=[b.x,y+HEAD+(er+i)*R+8]);b.out.forEach((p,i)=>pin['<'+a+'.'+p]=[b.x+W,y+HEAD+(er+i)*R+8]);
    }
    svg.append(el('rect',{class:'dev',x:8,y:top,width:0,height:bottom-top+14,rx:6,'data-dev':1}),el('text',{class:'d',x:18,y:top+18},d));top=bottom+32;
  }
  svg.querySelectorAll('[data-dev]').forEach(r=>r.setAttribute('width',width-14));
  const wire=(c,[s,d])=>{const a=pin['<'+s],b=pin['>'+d];if(!a||!b)return;const k=Math.max(40,Math.abs(b[0]-a[0])/3),p=el('path',{class:c,d:`M${a}C${a[0]+k},${a[1]} ${b[0]-k},${b[1]} ${b}`});p.append(el('title',{},s+' → '+d));svg.append(p)};
  n.data.forEach(c=>wire('dt',c));n.events.forEach(c=>wire('e',c));
  for(const b of n.blocks){
    const g=el('g'),r=el('rect',{class:'b',x:b.x,y:b.y,width:W,height:b.h,rx:4});g.append(r,el('title',{},b.name+': '+b.type+' ('+b.kind+')'+(b.comment?'\n'+b.comment:'')));
    g.append(el('text',{class:'n',x:b.x+8,y:b.y+15},b.name),el('text',{class:'d',x:b.x+8,y:b.y+29},b.type));
    const st=el('text',{class:'st',x:b.x+W-8,y:b.y+15,'text-anchor':'end'});g.append(st);const vals={};
    for(const [side,ps,ev] of [['>',b.ei,1],['<',b.eo,1],['>',b.in,0],['<',b.out,0]])for(const p of ps){
      const [x,y]=pin[side+b.name+'.'+p],l=side==='>',t=el('text',{x:x+(l?7:-7),y:y+4,'text-anchor':l?'start':'end'});t.append(el('tspan',{},p+' '));const v=el('tspan',{class:ev?'d':'v'});t.append(v);vals[p]=v;
      g.append(el('circle',{cx:x,cy:y,r:3,fill:ev?'var(--ev)':'var(--data)'}),t)}
    refs[b.name]={r,st,vals};svg.append(g);if(onClick)g.addEventListener('click',e=>onClick(b,e));
  }
  svg.setAttribute('width',width);svg.setAttribute('height',top);host.replaceChildren(svg);
}
// An execution control chart: states in columns by distance from the first.
function ecc(host,m,onClick){
  states={};
  const depth={[m.states[0].name]:0},todo=[m.states[0].name];
  while(todo.length){const a=todo.shift();for(const t of m.transitions)if(t.from===a&&depth[t.to]===undefined){depth[t.to]=depth[a]+1;todo.push(t.to)}}
  const far=Math.max(...Object.values(depth)),col=[];
  for(const s of m.states)(col[depth[s.name]??far+1]??=[]).push(s);
  const svg=el('svg'),defs=el('defs'),mk=el('marker',{id:'arrow',viewBox:'0 0 8 8',refX:7,refY:4,markerWidth:7,markerHeight:7,orient:'auto-start-reverse'});
  mk.append(el('path',{d:'M0,0L8,4L0,8z',style:'fill:var(--dim);stroke:none'}));defs.append(mk);svg.append(defs);
  const box={},SW=190,GX=250,GY=110;let height=0;
  const tall=Math.max(...col.map(c=>(c||[]).reduce((h,s)=>h+34+s.actions.length*R+GY,0)));
  col.forEach((c,x)=>{const h=c.reduce((n,s)=>n+34+s.actions.length*R+GY,0);let y=60+(tall-h)/2;
    for(const s of c){const bh=34+s.actions.length*R;box[s.name]={x:30+x*(SW+GX),y,w:SW,h:bh};y+=bh+GY;height=Math.max(height,y)}});
  const edge=(b,dx,dy)=>{const k=Math.min(b.w/2/Math.max(1e-6,Math.abs(dx)),b.h/2/Math.max(1e-6,Math.abs(dy)));return[b.x+b.w/2+dx*k,b.y+b.h/2+dy*k]};
  const seen={},labels=[];
  for(const t of m.transitions){const a=box[t.from],b=box[t.to];if(!a||!b)continue;
    const n=seen[t.from+'>'+t.to]=(seen[t.from+'>'+t.to]||0)+1;let d,lx,ly;
    if(a===b){const x=a.x+a.w/2,k=34+n*18;d=`M${x-24},${a.y}C${x-40},${a.y-k} ${x+40},${a.y-k} ${x+24},${a.y}`;lx=x;ly=a.y-k*.78}
    else{const ax=a.x+a.w/2,ay=a.y+a.h/2,bx=b.x+b.w/2,by=b.y+b.h/2,L=Math.hypot(bx-ax,by-ay),off=14+n*26;
      const cx=(ax+bx)/2+(by-ay)/L*off*2,cy=(ay+by)/2-(bx-ax)/L*off*2,p=edge(a,cx-ax,cy-ay),q=edge(b,cx-bx,cy-by);
      d=`M${p}Q${cx},${cy} ${q}`;lx=(p[0]+2*cx+q[0])/4;ly=(p[1]+2*cy+q[1])/4}
    const e=el('path',{d,style:'stroke:var(--dim)','marker-end':'url(#arrow)'}),full=(t.event+(t.guard?' ['+t.guard+']':''))||'1';e.append(el('title',{},t.from+' → '+t.to+': '+full));svg.append(e);
    const l=el('text',{x:lx,y:ly+4,'text-anchor':'middle',style:'cursor:pointer;paint-order:stroke;stroke:var(--panel);stroke-width:5px'},cut(full,34));l.append(el('title',{},full));if(onClick)l.addEventListener('click',()=>onClick(t));labels.push(l)}
  svg.append(...labels);
  m.states.forEach((s,i)=>{const b=box[s.name],g=el('g',{style:'cursor:pointer'}),r=el('rect',{class:'b',x:b.x,y:b.y,width:b.w,height:b.h,rx:4});g.append(r);
    if(i===0)g.append(el('rect',{x:b.x+3,y:b.y+3,width:b.w-6,height:b.h-6,rx:3,style:'fill:none;stroke:var(--line)'}));
    g.append(el('text',{class:'n',x:b.x+12,y:b.y+21},s.name));
    s.actions.forEach((a,j)=>{const t=el('text',{x:b.x+12,y:b.y+38+j*R});if(a.algorithm)t.append(el('tspan',{class:'v'},a.algorithm+' '));if(a.output)t.append(el('tspan',{style:'fill:var(--ev)'},'→ '+a.output));g.append(t)});
    if(onClick)g.addEventListener('click',()=>onClick(s));states[s.name.toLowerCase()]=r;svg.append(g)});
  svg.setAttribute('width',60+col.length*(SW+GX)-GX+60);svg.setAttribute('height',height);host.replaceChildren(svg);
}
const setState=name=>{for(const k in states)states[k].classList.toggle('hot',!!name&&k===name.toLowerCase())};
function update(instances){
  for(const i of instances){const r=refs[i.path];if(!r)continue;r.st.textContent=i.state||'';let n=0;
    for(const k in i.vars)if(r.vals[k])r.vals[k].textContent=cut(fmt(i.vars[k]),13);
    for(const k in i.events){n+=i.events[k];if(r.vals[k])r.vals[k].textContent=i.events[k]||''}
    r.r.classList.toggle('hot',prev[i.path]!==undefined&&prev[i.path]!==n);prev[i.path]=n}
}
return{network,ecc,update,setState,fmt};
})();
