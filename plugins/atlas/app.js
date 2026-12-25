"use strict";
const {view: v, report: r} = JSON.parse(document.querySelector('#dataset').textContent);
const $ = id => document.getElementById(id);
const list = value => value || [];
const declarations = (scope, events) => {
  const seen = new Set(list(events));
  return list(scope.required).filter(id=>seen.has(id)).length;
};
const esc = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;', '<':'&lt;', '>':'&gt;', '"':'&quot;', "'":'&#39;'}[c]));
const num = value => value == null ? '未知' : Number(value).toLocaleString('zh-CN');
const tag = (s, cls = '') => `<span class="tag ${cls}">${esc(s)}</span>`;
const muted = text => `<p class="muted">${esc(text)}</p>`;
const code = s => `<code>${esc(s)}</code>`;
const id = ref => (ref || '').split('@')[0];
const ver = ref => (ref || '').split('@')[1]?.slice(0,9) || '—';
const pin = ref => ref ? `<span class="pin" title="${esc(ref)}">${esc(ver(ref))}</span>` : '—';
const root = v.assets[v.root].id;
const positions = new Map(v.positions.map(p => [p.slot,p]));
const component = p => p.role === 'component';
const asset = slot => v.assets[positions.get(slot)?.ref] || {};
const pathName = slot => slot === '.' ? root : slot.startsWith('@') ? slot.replace(/^@([^@]+)@[a-f0-9]+/, '$1') : slot;
const name = slot => pathName(slot).split('/').pop();
const parentSlot = slot => slot.includes('/') ? slot.slice(0,slot.lastIndexOf('/')) : slot === '.' || slot.startsWith('@') ? '' : '.';
const order = (a,b) => a.localeCompare(b,'en');
const link = (slot, label=pathName(slot), port='') => positions.has(slot)
    ? `<button class="textlink" data-pos="${esc(slot)}" data-port="${esc(port)}">${esc(label)}</button>` : code(label);
const versions = new Map(), children = new Map();
for (const p of v.positions) {
  if (!versions.has(p.ref)) versions.set(p.ref,[]);
  versions.get(p.ref).push(p.slot);
  const key = parentSlot(p.slot);
  if (!children.has(key)) children.set(key,[]);
  children.get(key).push(p.slot);
}
const edges = v.facts.filter(f => f.kind === 'wire');
const packages = v.graph.packages;
const bindings = v.positions.flatMap(p => list(asset(p.slot).bindings).map(b => {
  const dot=b.target.lastIndexOf('.');
  const target=dot<0 ? 'self' : b.target.slice(0,dot);
  const at=target==='self' ? p.slot : (p.slot==='.'?'':p.slot+'/')+target;
  return {...b,holder:p.slot,at};
}));
const failures = list(v.architecture).filter(f => f.status !== 'pass');
const affected = new Set(list(v.affected));
const edits = new Map(list(v.changes).map(c => [c.slot,c]));
const kind = {added:'新增',removed:'移除',edited:'编辑',ancestor:'祖先引用',selection:'位置版本',
  production:'生产传递',test:'测试导入',testFile:'测试文件',direct:'直接输入',inputs:'共享输入或挂载'};
const role = {component:'组件',verifier:'验证器',observation:'观察者'};
const label = {architecture:'架构',test:'测试',run:'运行',adopt:'采用'};
const state = {slot:'.',port:'',expanded:new Set(['.']),tab:'tree',edge:''};
const expanded = state.expanded;
const title = (t,more='') => `<div class="section-title"><h2>${esc(t)}</h2>${more}</div>`;
const table = (headers,rows,empty='此处没有记录') => rows.length ?
  `<div class="tablewrap"><table><thead><tr>${headers.map(h => `<th>${esc(h)}</th>`).join('')}</tr></thead>
  <tbody>${rows.map(row=>`<tr>${row.map(c=>`<td>${c}</td>`).join('')}</tr>`).join('')}</tbody></table></div>` : muted(empty);
const card = (header,body,cls='') => `<section class="card ${cls}">${header}${body}</section>`;
const metric = (n,l,sub='',cls='')=>`<div class="metric ${cls}"><span>${esc(l)}</span><strong>${esc(n)}</strong><small>${esc(sub)}</small></div>`;
const stats = rows => `<div class="stats">${rows.map(a=>metric(...a)).join('')}</div>`;
const details = (text,body,opened=false) => `<details ${opened?'open':''}><summary>${esc(text)}</summary>${body}</details>`;
const issue = f => `<div class="alert"><span class="mark">!</span><div><b>${link(f.at,pathName(f.at)+(f.port?'.'+f.port:''),f.port)} · ${esc(f.rule)}</b>
  <p>${f.status==='reject'&&f.reason?.startsWith('missing ')?'缺少契约，候选受阻':esc(f.status)} · 持有者 ${link(f.owner)}</p>
  ${details('核对判断依据',code(f.reason))}</div></div>`;

function tree() {
  const query=$('search').value.trim().toLowerCase();
  function node(slot,depth) {
    const p=positions.get(slot), a=asset(slot), sub=list(children.get(slot)), ports=list(a.ports);
    const matches = s=>String(s).toLowerCase().includes(query);
    const here=matches(slot)||matches(p.ref)||matches(p.dir);
    const focus=ports.filter(port=>here||matches(port.id)||matches(port.sig));
    const open=query||expanded.has(slot);
    const inner=open ? sub.map(s=>node(s,depth+1)).join('') : '';
    if (!here&&!focus.length&&!inner) return '';
    const reuse=versions.get(p.ref).length, changed=edits.get(slot)?.kind;
    const bad=failures.some(f=>f.at===slot);
    return `<div class="branch" style="--depth:${depth}">
      <div class="treerow ${slot===state.slot?'selected':''}">
        ${sub.length||ports.length?`<button data-toggle="${esc(slot)}" aria-expanded="${!!open}" aria-label="展开或折叠 ${esc(name(slot))}">${open?'⌄':'›'}</button>`:'<i></i>'}
        <button data-pos="${esc(slot)}" title="${esc(slot+' • '+p.ref)}">
          <i class="symbol ${sub.length?'ring':''}"></i><span>${esc(name(slot))}</span>
          ${bad?'<b class="warn">!</b>':changed?`<i class="diff ${esc(changed)}" title="${esc(kind[changed])}"></i>`:''}
          ${reuse>1?`<small>×${reuse}</small>`:''}</button>
      </div>
      ${open?focus.map(port=>`<button class="portrow ${state.slot===slot&&state.port===port.id?'selected':''}" data-pos="${esc(slot)}" data-port="${esc(port.id)}"><b>${port.dir==='need'?'←':'→'}</b>${esc(port.id)}</button>`).join(''):''}
      ${inner}</div>`;
  }
  const base=node('.',0), checks=children.get('').filter(s=>s!=='.').map(s=>node(s,0)).join('');
  $('positions').innerHTML=base+(checks?'<div class="grouphead">固定验证依赖</div>'+checks:'')||muted('没有匹配的位置或端口');
  $('fold').textContent=expanded.size>1?'全部收起':'全部展开';
}
function select(slot,port=''){
  if (!positions.has(slot)) return;
  state.slot=slot; state.port=port; state.tab='tree'; state.edge='';
  for(let at=slot;at;at=parentSlot(at))expanded.add(at);
  $('search').value='';
  draw();
  document.querySelector('#positions .selected')?.scrollIntoView({block:'nearest'});
  if(port)document.querySelector('.focused')?.scrollIntoView({block:'center'});
  else if(matchMedia('(max-width:690px)').matches)$('content').scrollIntoView();
}

function network(slot) {
  const relevant=(a,b)=>slot==='.'||a===slot||b===slot||a.startsWith(slot+'/')||b.startsWith(slot+'/');
  const groups={wire:edges.filter(f=>relevant(f.at,f.to)),imports:[],tests:[]}, outside=[];
  for(const [pkg,u] of Object.entries(packages)){
    for (const [k,names] of [['imports',u.imports],['tests',u.testImports]]){
      for(const dep of list(names)){
        const to=packages[dep]?.owner;
        if(to && to!==u.owner && relevant(u.owner,to)) groups[k].push({at:u.owner,to});
        if(!to && (slot==='.'||u.owner===slot)) outside.push([link(u.owner),k==='tests'?'测试':'生产',code(dep)]);
      }
    }
  }
  const tabs={wire:'显式接线',imports:'Go 导入',tests:'测试导入'};
  const active=state.edge||Object.keys(groups).find(k=>groups[k].length)||'imports';
  const choices=Object.keys(groups).map(k=>`<button data-edge="${k}" aria-pressed="${active===k}">${tabs[k]} <b>${groups[k].length}</b></button>`).join('');
  const pairs=groups[active];
  // Put calls of the same explicit provider next to one another.
  if(active==='wire')pairs.sort((a,b)=>order(a.to+'.'+a.provider,b.to+'.'+b.provider));
  const left=new Map(),right=new Map();
  const key=(at,port)=>at+' '+(port||'');
  for(const e of pairs){
    left.set(key(e.at,e.port),{slot:e.at,port:e.port});
    right.set(key(e.to,e.provider),{slot:e.to,port:e.provider});
  }
  const height=Math.max(1,left.size,right.size)*76+22;
  function nodes(set,side){
    let i=0;
    return Array.from(set.values()).map(p=>{
      p.y=11+(height-22)*(i+++.5)/set.size;
      const obj=positions.get(p.slot),hot=edits.has(p.slot);
      const caption=p.port || obj?.dir || asset(p.slot).id;
      return `<button class="plot-node ${side} ${slot===p.slot?'highlight':''}" style="top:${p.y}px" data-side="${side}" data-end="${p.y}" data-pos="${esc(p.slot)}" data-port="${esc(p.port)}" title="${esc(pathName(p.slot)+' · '+caption)}">
        <i class="symbol"></i><span><strong>${esc(pathName(p.slot))}</strong><small>${esc(caption)}</small></span>${hot?'<i class="diff"></i>':''}${pin(obj?.ref)}</button>`;
    }).join('');
  }
  const blocks=nodes(left,'left')+nodes(right,'right');
  const curves=pairs.map(e=>{
    const a=left.get(key(e.at,e.port)).y,b=right.get(key(e.to,e.provider)).y;
    return `<path data-left="${a}" data-right="${b}" d="M385 ${a} C510 ${a} 490 ${b} 615 ${b}" vector-effect="non-scaling-stroke" />`;
  }).join('');
  const plot=pairs.length?`<div class="plot-head"><span>${active==='wire'?'调用端':'使用方'}</span><span>${active==='wire'?'实现端':'依赖方'}</span></div>
  <div class="plot-scroll"><div class="plot ${active}" style="height:${height}px">
  <svg width="100%" height="100%" viewBox="0 0 1000 ${height}" preserveAspectRatio="none" aria-hidden="true">${curves}</svg>${blocks}</div></div>`:muted('此范围没有对应的项目内关系。');
  const detail=pairs.length?details('逐条查看 · '+pairs.length,table(['使用位置','依赖位置'],pairs.map(e=>[link(e.at,pathName(e.at)+(e.port?'.'+e.port:''),e.port),link(e.to,pathName(e.to)+(e.provider?'.'+e.provider:''),e.provider)]))):'';
  const extra=outside.length?details('标准库与项目外导入 · '+outside.length,table(['使用位置','用途','导入路径'],outside)):'';
  return card(title('依赖路径',`<div class="pills">${choices}</div>`),plot+detail+extra,'network');
}

function contractTable(slot) {
  const rows=bindings.filter(b=>slot==='.'||b.holder===slot||b.at===slot||slot==='@'+b.check||slot==='@'+b.probe);
  const ref=s=>positions.has('@'+s)?link('@'+s,id(s))+' '+pin(s):s?.includes('@')?code(id(s))+' '+pin(s):code(s);
  return card(title('契约归属',tag(rows.length)),table(['时机','持有者与声明','目标','检查与参数'],rows.map(b=>{
    const a=v.assets[b.check], architecture=b.timing==='architecture';
    const claim=list(v.claims).find(c=>c.owner===b.holder&&c.binding.id===b.id);
    const target=b.timing==='adopt'?code(b.target):link(b.at,b.target,b.target.split('.').pop());
    const more=details('版本与内容',code(JSON.stringify({binding:b,assertions:a?.assertions,test:claim?.test},null,2)));
    const params=architecture?Object.entries(b.with||{}).map(([k,x])=>esc(k)+' = '+ref(x)).join('<br>'):
      (b.timing==='test'?'输入 '+esc(b.input||0)+' · 期望 '+esc(b.want||0):b.timing==='run'?'阈值 '+esc(b.want||0):'');
    return [tag(label[b.timing]||b.timing,architecture?'blue':'')+(b.phase?`<small>${esc(b.phase)}</small>`:''),
      link(b.holder)+`<small>${esc(b.id)}${b.group?' · '+esc(b.group):''}</small>`,target,
      ref(b.check)+`<small>${params}</small>`+(b.probe?'观察 '+ref(b.probe):'')+more];
  })));
}

function checkout(){
  const c=r.checkout;
  if(!c)return '';
  const states={missing:'缺失',modified:'字节不同',type:'路径类型不同'};
  const details=list(c.drift);
  const heading=title('签出文件核对',tag(c.matched+' / '+c.total+' 一致',details.length?'red':'green'));
  const extra='额外普通文件 '+c.extra+' 个，额外特殊项 '+c.special+' 个。仅比对受管路径的字节，附加文件仍可能影响构建。';
  const rows=details.map(d=>[code(d.path),link(d.owner),d.generated?'生成':'手写',tag(states[d.kind]||d.kind,'red')]);
  return card(heading,muted(extra)+(rows.length?table(['文件','持有位置','来源','差异'],rows):''));
}
function overview(){
  const s=state.slot,p=positions.get(s),a=asset(s),same=versions.get(p.ref);
  let trail=[];
  for(let at=parentSlot(s);at;at=parentSlot(at)) trail.unshift(link(at,name(at)));
  const badge=slot=>edits.has(slot)?tag(kind[edits.get(slot).kind],'blue'):'';
  const chain=trail.length?`<div class="crumb">${trail.join(' / ')} / ${esc(name(s))}</div>`:'';
  const heading=`${chain}<div class="headline"><div><h1>${esc(name(s))} ${pin(p.ref)} ${badge(s)}</h1>
   <p>${esc(s==='.'?v.module:a.id+' · '+p.dir)} ${esc(a.doc?'  /  '+a.doc:'')}</p></div>
   <button class="secondary" data-copy="${esc(p.ref)}">复制固定引用</button></div>`;
  const notices=failures.filter(f=>s==='.'||s===f.at||s===f.owner).map(issue).join('');
  const places=v.positions.filter(component), nPorts=places.reduce((n,x)=>n+list(asset(x.slot).ports).length,0);
  const checks=bindings.filter(b=>b.timing==='architecture').length;
  const forecast=v.forecast, counts=s==='.'?stats([
    [num(places.length),'项目位置',new Set(places.map(x=>x.ref)).size+' 个固定版本'],
    [num(nPorts),'架构端口',edges.length+' 条显式连线'],
    [num(bindings.length),'契约声明',checks+' 项架构监督'],
    [forecast?num(list(forecast.wouldRun).length):'未知','预计实跑',forecast?declarations(forecast,forecast.reusable)+' 项可复用 · 顶层':'快照没有证据','accent']
  ]):'';
  const reuse=same.length>1?`<div class="reuse">同版共用 ${same.map(x=>link(x)).join(' · ')}</div>`:'';
  const ports=list(a.ports);
  const portTable=ports.length?card(title('端口',tag(ports.length)),`<div class="ports">${ports.map(port=>`<div class="port ${state.port===port.id?'focused':''}">
    ${tag(({give:'提供',need:'需要',verify:'判定'})[port.dir]||port.dir,port.dir==='give'?'blue':'')}
    <div><b>${esc(port.id)}</b> ${code(port.sig)}${port.impl?`<small>实现 ${esc(port.impl)}</small>`:''}
    ${Object.entries(port.imports||{}).map(([k,value])=>`<small>${esc(k)} → ${code(value)}</small>`).join('')}</div></div>`).join('')}</div>`):'';
  const e=v.graph.effects?.[s];
  const effect=e?card(title('行为能力',tag(e.declared||'未声明')),
   `<div class="facts">${[['静态核对',e.static],['执行限制',e.enforced],['实际观测',e.observed]].map(([k,x])=>`<div>${k}<strong>${esc(x)}</strong></div>`).join('')}</div>`+
   table(['可能需要','路径'],list(e.needs).map(n=>[code(n.kind+(n.read?' '+n.read:'')),n.via.map(x=>link(x)).join(' → ')]),'本层没有列出的能力需求。')):'';
  const files=Object.entries(v.files).filter(([,f])=>f.owner===s);
  const dirs=files.length?details('直接管理的原生文件 · '+files.length,table(['文件','来源','行'],files.map(([k,f])=>[code(k),f.generated?'生成':'手写',num(f.lines)]))):'';
  return heading+notices+checkout()+counts+reuse+portTable+network(s)+contractTable(s)+effect+
    card(title('固定版本'),code(p.ref)+dirs);
}

function changes(){
 const before=v.previous;
 let html='<h1>架构变更</h1>';
 if(!before)return html+card(title('选择两个版本'),muted('当前只有一份选择。用 be view --from REF 或 --snapshot FILE --before FILE 生成比较。'));
 const rows=list(v.changes), anc=rows.filter(x=>x.kind==='ancestor'), paths=list(r.impact);
 html+=`<p class="subtitle">${pin(before.root)} → ${pin(v.root)} · ${esc(v.module)}</p>`+
   stats([[rows.length-anc.length,'直接变化','含新增、移除'],[anc.length,'祖先引用','跟随子位置更新'],
   [paths.length,'受影响包','按两侧输入核对'],[list(r.files).length,'物理文件变化',list(r.files).filter(x=>x.generated).length+' 个自动生成']]);
 for(const loss of list(v.withdrawals))html+=`<div class="alert">待显式撤回 ${code(loss)}</div>`;
 html+=card(title('固定选择'),table(['位置','变更','原版本','目标版本'],rows.map(c=>[
   link(c.slot),tag(kind[c.kind]||c.kind,c.kind!=='ancestor'?'blue':''),pin(c.before),pin(c.after)])));
 html+=card(title('影响路径',tag(paths.length)),muted('从受影响的包沿导入关系回溯到变化输入。显示一条可见路径，测试导入只取第一跳。')+
  table(['包','依据','使用方 → 输入'],paths.map(p=>[code(p.package),tag(kind[p.kind]||p.kind)+(p.side==='before'?'<small>原选择</small>':''),list(p.path).map(at=>link(at)).join(' → ')])));
 const diffs=[];
 const rel=s=>Object.entries(s.graph.packages).flatMap(([pkg,u])=>['imports','testImports'].flatMap(k=>
   list(u[k]).map(dep=>JSON.stringify([pkg,k,dep]))));
 const prev=new Set(rel(before)),now=new Set(rel(v));
 for(const k of new Set([...prev,...now])){
  if(now.has(k)===prev.has(k))continue;
  const [pkg,mode,dep]=JSON.parse(k);
  diffs.push([tag(now.has(k)?'新增':'移除'),code(pkg),mode==='imports'?'生产':'测试',code(dep)]);
 }
 const values=s=>new Map(s.positions.flatMap(p=>list(s.assets[p.ref].bindings).map(b=>[p.slot+'/'+b.id,b])));
 const a=values(before),b=values(v),detail=[];
 for(const k of new Set([...a.keys(),...b.keys()])){
   const old=a.get(k), next=b.get(k);
   if(JSON.stringify(old)===JSON.stringify(next))continue;
   detail.push([code(k),tag(!old?'新增':!next?'移除':'变更'),details('逐项比较',code(JSON.stringify({before:old,after:next},null,2)))]);
 }
 html+=card(title('声明变化',tag(detail.length)),table(['持有者 / 名称','动作','前后值'],detail));
 html+=card(title('直接导入变化',tag(diffs.length)),table(['动作','使用方','用途','导入'],diffs));
 html+=card(title('原生文件变化'),table(['文件','位置','来源','变化'],list(r.files).map(f=>[
   code(f.path),link(f.owner),f.generated?'生成':'手写',tag(kind[f.kind])])));
 return html;
}
function proof(){
 const f=v.forecast, a=r.actual, issues=list(v.architecture);
 let out='<h1>验证成本</h1><p class="subtitle">架构判断、重验预测与运行回执分别展示。预测基于读取视图时的本地环境。</p>';
 if(f)out+=stats([[list(f.required).length,'必验声明',f.build==='reused'?'可复用构建':'需要构建'],
  [list(f.wouldRun).length,'预计实跑','按顶层声明计'],[declarations(f,f.reusable),'可复用',list(f.reusable).length+' 个事件，含子测试'],
  [list(f.notRun).length,'范围外','不等于通过']]);
 else out+=muted('预计重验未知。固定快照不携带历史证据。');
 if(issues.length)out+=card(title('架构测试',tag(issues.length)),table(['要求','持有者','目标','结果'],issues.map(x=>[code(x.rule)+' '+pin(x.version),link(x.owner),link(x.at,pathName(x.at)+(x.port?'.'+x.port:''),x.port),
   tag(x.status,x.status==='pass'?'green':'red')+(x.reason?details('依据',code(x.reason)):'')])));
 if(r.refused){
  out+=card(title('采用被拒',tag('无实跑回执','red')),muted('没有取得验证结果。下次预测不能证明本次已执行。'));
 }else if(a){
  const n=k=>list(a[k]).length;
  const same=f?.environment===a.environment;
  out+=card(title('所附回执',tag(a.success?'操作成功':'操作失败',a.success?'green':'red')),
   muted('必验 '+n('required')+' 项 · 事件通过 '+n('passed')+' 个 · 范围 '+a.scope.join(', ')+' · '+a.mode+' · '+list(a.processes).length+' 个进程 · '+list(a.processes).reduce((n,p)=>n+p.ms,0)+' ms 进程累计 · '+(f?(same?'与预测环境一致':'与预测环境不同'):'无环境对照'))+
   stats([[declarations(a,a.ran),'顶层实跑',n('ran')+' 个事件，含子测试'],[declarations(a,a.reused),'顶层复用',n('reused')+' 个事件，含子测试'],
   [n('failed'),'失败',n('blocked')+' 受阻，'+n('skipped')+' 跳过'],[n('unconfigured'),'未配置',n('notRun')+' 在范围外']])+
   ['failed','blocked','skipped','ran','reused','unconfigured','notRun'].filter(k=>n(k)).map(k=>details(k+' · '+n(k),code(a[k].join('\n')))).join(''));
 }else out+=card(title('实跑结果',tag('未知')),muted('没有附带该版本的验证回执。可使用 --receipt 读取 be test 或已验证变更的 JSON 输出。'));
 if(f||a){
  const all=[...new Set([...Object.keys(f?.units||{}),...Object.keys(a?.units||{})])];
  out+=card(title('按包核对'),table(['位置','影响','预测依据','实跑依据'],all.map(pkg=>{
   const u=packages[pkg];
   return [u?link(u.owner):code(pkg),v.previous?(affected.has(pkg)?tag('输入变更','blue'):'相同'):'—',
    esc(f?.units?.[pkg]?.reason||'未知'),esc(a?.units?.[pkg]?.reason||'未知')];
  })));
 }
 return out;
}
function scale(){
 const s=r.size;
 const names={test:'Go 测试',go:'Go 源码',web:'网页资源',generated:'自动生成',fixture:'夹具',doc:'文档',binary:'二进制',other:'其他文件'};
 const cols=['unique','expanded','physical'];
 const stat=(c,i)=>num(c.lines)+' 行'+`<small>${num(c.files)} 文件 · ${num(c.bytes)} B</small>`;
 const rows=Object.entries(s.categories).map(([key,a])=>[esc(names[key]||key),...a.map(stat)]);
 const comparison=r.before?cols.map(k=>{const d=s[k].lines-r.before[k].lines;return(d>0?'+':'')+num(d)}):[];
 if(comparison.length)rows.push(['与原版行数差',...comparison]);
 const shared=Array.from(versions.entries()).filter(([,slots])=>slots.length>1);
 return '<h1>维护规模</h1><p class="subtitle">按固定版本去重，按实际使用位置展开，再与原生交付核对。文本含空行与注释，二进制只计字节。</p>'+
  stats([[num(s.unique.lines),'有效维护行',s.definitions+' 个固定资产'],[num(s.expanded.lines),'展开行','含验证与观察依赖'],
  [num(s.physical.lines),'原生物理行',s.physical.files+' 个文件'],[num(s.declarations),'架构声明','端口、槽位、连线、挂载与断言']])+
  card(title('来源分布'),table(['来源','去重维护','位置展开','物理交付'],[...rows,['合计',...cols.map(k=>stat(s[k]))]]))+
  card(title('同版复用'),table(['版本','位置数','出现位置'],shared.map(([ref,slots])=>[code(id(ref))+' '+pin(ref),slots.length,slots.map(x=>link(x)).join(' · ')]),'每个展开位置都使用独立版本。'));
}
function draw(){
 tree();
 for(const tab of document.querySelectorAll('[data-tab]')){
  tab.setAttribute('aria-pressed',tab.dataset.tab===state.tab);
 }
 $('content').innerHTML=({tree:overview,changes,proof,scale})[state.tab]();
 $('content').scrollTop=0;
}
// On dense package graphs, keep the selected node's neighbors readable.
function trace(node,active){
  if(!node)return;
  const block=node.closest('.plot'), side=node.dataset.side, end=node.dataset.end;
  const other=side==='left'?'right':'left', keep=new Set();
  for(const line of block.querySelectorAll('path')){
    const connected=line.dataset[side]===end;
    line.classList.toggle('faint',active&&!connected);
    if(connected)keep.add(line.dataset[other]);
  }
  for(const peer of block.querySelectorAll('button')){
    peer.classList.toggle('faint',active&&peer!==node&&!(peer.dataset.side===other&&keep.has(peer.dataset.end)));
  }
}
for(const event of ['mouseover','focusin','mouseout','focusout']){
  document.addEventListener(event,e=>trace(e.target.closest?.('.plot-node'),event==='mouseover'||event==='focusin'));
}
$('search').oninput=tree;
$('fold').onclick=()=>{
 if(expanded.size>1)expanded.clear();
 else for(const p of v.positions)expanded.add(p.slot);
 tree();
};
document.addEventListener('keydown',e=>{
 if(e.key==='/'&&e.target!==$('search')&&!e.metaKey&&!e.ctrlKey){e.preventDefault();$('search').focus();}
 if(e.key==='Escape'&&e.target===$('search')){$('search').value='';tree();$('search').blur();}
});
document.addEventListener('click',async e=>{
 const el=e.target.closest('button');
 if(!el)return;
 const a=el.dataset;
 if(a.tab){state.tab=a.tab;draw();}
 if(a.pos)select(a.pos,a.port||'');
 if(a.toggle){expanded.has(a.toggle)?expanded.delete(a.toggle):expanded.add(a.toggle);tree();}
 if(a.edge){
   state.edge=a.edge;
   document.querySelector('.network').outerHTML=network(state.slot);
 }
 if(a.copy){
   try {await navigator.clipboard.writeText(a.copy);el.textContent='已复制';}
   catch {el.outerHTML=code(a.copy);}
 }
});
document.title=root+' · Atlas';
$('source').innerHTML=`<i class="dot"></i>${r.refused?'采用被拒':v.proposalSHA256?(r.actual?'提案 · 附回执':'提案预览'):v.forecast?'工作库视图':'固定快照'} ${pin(v.root)}`;
draw();
