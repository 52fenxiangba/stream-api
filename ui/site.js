const scope=document.body.dataset.user?'member:'+document.body.dataset.user+':':''
const docID=document.body.dataset.doc
function loadLocal(key,fallback){try{return JSON.parse(localStorage.getItem(scope+key))??fallback}catch{return fallback}}
function saveLocal(key,value){try{localStorage.setItem(scope+key,JSON.stringify(value))}catch{}}
let recent=loadLocal('recent',[])
if(!Array.isArray(recent))recent=[]
if(docID)saveLocal('recent',[docID,...recent.filter(id=>id!==docID)].slice(0,24))
const search=document.querySelector('#search'),filters=document.querySelectorAll('.filters button:not(#forget)')
if(search){
 const $=id=>document.getElementById(id)
 const lib=$('library'),more=$('more'),pages=$('directory-pages'),suggestions=$('suggestions')
 const folder=$('folder'),folders=$('folders'),modal=$('favoriteDialog'),ordering=$('sort'),forget=$('forget')
 const params=new URLSearchParams(location.search)
 const size=36
 const items=JSON.parse($('directory-data').textContent)||[]
 const groups=Object.assign(Object.create(null),loadLocal('groups',{}))
 const saved=new Set(JSON.parse($('directory-stars').textContent)||[])
 const stars=new Set()
 const recorded=new Set(),missed=new Set(),topics=JSON.parse($('search-topics').textContent)
 let missTimer
 const cached=new Map([...lib.children].map(t=>[t.querySelector('.card').dataset.api,t]))
 const byID=new Map()
 for(const a of items){
  a.names=[a.ID,a.Name.toLowerCase(),...a.Alias.split(/\s+/).filter(Boolean),...a.Tail.toLowerCase().split('\n').filter(Boolean)]
  a.text=(a.Name+' '+a.Group+' '+a.Desc+' /v1/'+a.ID).toLowerCase()
  byID.set(a.ID,a)
  if(modal?saved.has(a.ID):loadLocal('star:'+a.ID,0)===1)stars.add(a.ID)
 }
 const top=items.slice().sort((a,b)=>b.Calls-a.Calls).slice(0,6)
 const interests=new Set(recent.map(id=>byID.get(id)?.Group))
 function link(a){
  const el=document.createElement('a')
  el.href='/docs/'+encodeURIComponent(a.ID)
  el.textContent=a.Name
  return el
 }
 const used=loadLocal('tested',[])
 if(Array.isArray(used)){
  const known=used.map(id=>byID.get(id)).filter(Boolean).slice(0,5)
  if(known.length){
   const panel=document.createElement('div'),clear=document.createElement('button')
   panel.className='quick tested'
   clear.textContent='清除'
   clear.onclick=()=>{saveLocal('tested',[]);panel.remove()}
   panel.append('最近调试成功',...known.map(link),clear)
   $('pulse').after(panel)
  }
 }
 const picks=items.filter(a=>interests.has(a.Group)&&!recent.includes(a.ID)).sort((a,b)=>b.Calls-a.Calls).slice(0,4)
 if(picks.length){
  const panel=document.createElement('div')
  panel.id='personal';panel.className='quick'
  panel.append('根据最近访问',...picks.map(link))
  document.querySelector('.explore').append(panel)
 }
 function rebuild(){
  folder.length=1
  for(const name of new Set([...stars].map(id=>groups[id]||'默认收藏')))folder.add(new Option(name,name))
 }
 function matches(a,q){
  if(a.text.includes(q)||a.names.some(n=>n.includes(q)))return true
  if(q.length<2||q.length>48)return false
  return a.names.some(n=>{
   let pos=0
   for(const ch of q){const at=n.indexOf(ch,pos);if(at<0||pos&&at-pos>3)return false;pos=at+1}
   return true
  })
 }
 let selected=params.get('group')||'全部'
 if(![...filters].some(b=>b.textContent===selected))selected='全部'
 search.value=params.get('q')||''
 let batch=[],cursor=0,pending,delay
 function paintStar(b){
  const on=stars.has(b.dataset.id)
  b.setAttribute('aria-pressed',String(on));b.textContent=on?'★':'☆'
 }
 async function reveal(){
  if(pending||cursor>=batch.length)return
  const chunk=batch.slice(cursor,cursor+size)
  const missing=chunk.filter(a=>!cached.has(a.ID))
  const ctrl=new AbortController()
  pending=ctrl;more.disabled=true;more.textContent='加载中…'
  try{
   if(missing.length){
    const res=await fetch('/directory?ids='+encodeURIComponent(missing.map(a=>a.ID).join(',')),{signal:ctrl.signal})
    if(!res.ok)throw Error()
    const doc=new DOMParser().parseFromString(await res.text(),'text/html')
    if(ctrl.signal.aborted)return
    for(const t of doc.querySelectorAll('.tile'))cached.set(t.querySelector('.card').dataset.api,t)
   }
   const div=document.createElement('div');div.className='page-chunk'
   for(const a of chunk){
    const t=cached.get(a.ID)
    if(!t)continue
    t.style.setProperty('--tile-hue',String((a.Seq*137+160)%360))
    if(top.includes(a)&&t.querySelector('[data-trend]'))t.querySelector('[data-trend]').hidden=false
    paintStar(t.querySelector('.star'));div.append(t)
   }
   lib.append(div);cursor+=chunk.length
   more.hidden=cursor>=batch.length;more.textContent='加载更多接口'
  }catch{
   if(!ctrl.signal.aborted){more.hidden=false;more.textContent='加载失败，点击重试'}
  }finally{
   if(pending===ctrl){pending=null;more.disabled=false}
  }
 }
 function suggest(q){
  suggestions.hidden=!q;suggestions.replaceChildren()
  if(!q)return
  if(batch.length){
   const rank=a=>a.names.includes(q)?0:a.names.some(n=>n.startsWith(q))?1:2
   suggestions.append(...batch.slice().sort((a,b)=>rank(a)-rank(b)).slice(0,4).map(link))
   return
  }
  const letters=new Set(q.slice(0,64))
  const ranked=items.map(a=>{
   let score=matches(a,q)?3:0
   for(const n of a.names){
    if(n.length<2)continue
    score=Math.max(score,2*[...letters].filter(x=>n.includes(x)).length/(letters.size+new Set(n).size))
   }
   return {a,score}
  }).filter(x=>x.score>=.45).sort((a,b)=>b.score-a.score||b.a.Calls-a.a.Calls)
  suggestions.append(ranked.length?'试试这些相关接口':'试试站内热门接口',...(ranked.length?ranked.map(x=>x.a):top).slice(0,4).map(link))
 }
 function filter(initial=false){
  clearTimeout(delay);pending?.abort();pending=null
  const q=search.value.trim().toLowerCase(),terms=q.split(/\s+/)
  filters.forEach(b=>b.setAttribute('aria-pressed',String(b.textContent===selected)))
  forget.hidden=selected!=='最近访问'||!recent.length
  folders.hidden=selected!=='已收藏'
  batch=items.filter(a=>{
   const match=selected==='全部'||selected===a.Group||selected==='免费'&&!a.VIP&&!a.Fee||selected==='按次付费'&&a.Fee||selected==='会员专享'&&a.VIP||selected==='最近访问'&&recent.includes(a.ID)||selected==='已收藏'&&stars.has(a.ID)&&(!folder.value||(groups[a.ID]||'默认收藏')===folder.value)
   return match&&terms.every(term=>matches(a,term))
  })
  if(selected==='最近访问')batch.sort((a,b)=>recent.indexOf(a.ID)-recent.indexOf(b.ID))
  else if(ordering.selectedIndex===1)batch.sort((a,b)=>b.Calls-a.Calls)
  else if(ordering.selectedIndex===2)batch.sort((a,b)=>b.Seq-a.Seq)
  $('empty').hidden=!!batch.length
  $('matches').textContent='共 '+batch.length+' 项'
  $('random').disabled=!batch.length
  const url=new URL(location)
  if(!initial)url.searchParams.delete('page')
  if(selected==='全部')url.searchParams.delete('group');else url.searchParams.set('group',selected)
  if(q)url.searchParams.set('q',search.value.trim());else url.searchParams.delete('q')
  try{history.replaceState(null,'',url)}catch{}
  suggest(q)
  cursor=initial&&!q&&selected==='全部'?(Number(pages.dataset.page)-1)*size:0
  pages.hidden=cursor===0
  lib.replaceChildren();more.hidden=!batch.length;more.disabled=false
  if(q&&batch.length&&!cached.has(batch[0].ID))delay=setTimeout(reveal,140)
  else reveal()
 }
 lib.classList.add('paged')
 more.onclick=reveal
 if('IntersectionObserver' in window)new IntersectionObserver(entries=>{if(entries.some(e=>e.isIntersecting)&&more.textContent==='加载更多接口')reveal()},{rootMargin:'320px'}).observe(more)
 const historyBox=$('recent-searches')
 let queries=loadLocal('queries',[])
 if(!Array.isArray(queries))queries=[]
 function showHistory(){
  historyBox.replaceChildren()
  historyBox.hidden=!queries.length||!!search.value.trim()
  if(historyBox.hidden)return
  for(const value of queries){
   const b=document.createElement('button');b.type='button';b.textContent=value
   b.onclick=()=>{search.value=value;historyBox.hidden=true;filter()}
   historyBox.append(b)
  }
  const clear=document.createElement('button');clear.textContent='清空搜索记录'
  clear.onclick=()=>{queries=[];saveLocal('queries',queries);showHistory()}
  historyBox.append(clear)
 }
 let filterTimer
 search.onfocus=showHistory
 search.oninput=e=>{
  clearTimeout(missTimer);clearTimeout(filterTimer);showHistory()
  filterTimer=setTimeout(()=>filter(),120)
  const q=search.value.trim().toLowerCase()
  if(e.isComposing||selected!=='全部'||q.length<2||q.length>48)return
  missTimer=setTimeout(()=>{
   if(selected!=='全部'||batch.length||search.value.trim().toLowerCase()!==q||missed.has(q))return
   missed.add(q)
   const n=topics.findIndex((word,i)=>i>0&&q.includes(word.toLowerCase()))
   fetch('/search-hit/miss/'+Math.max(0,n),{method:'POST',headers:{'X-Search':'miss'},referrerPolicy:'no-referrer',keepalive:true}).catch(()=>{})
  },900)
 }
 document.addEventListener('click',e=>{if(!historyBox.hidden&&!e.target.closest('.search,#recent-searches'))historyBox.hidden=true})
 document.addEventListener('keydown',e=>{if(e.key==='Escape'&&!historyBox.hidden)historyBox.hidden=true})
 search.onkeydown=e=>{if(e.key==='Enter'&&!e.isComposing&&search.value.trim()&&batch.length)suggestions.querySelector('a')?.click()}
 document.addEventListener('keydown',e=>{if(e.key==='/'&&!e.ctrlKey&&!e.metaKey&&!e.target.matches('input,textarea,select')){e.preventDefault();search.focus()}})
 document.addEventListener('click',event=>{
  const target=event.target.closest('#suggestions a, #library .card')
  const q=search.value.trim()
  if(!target||!q)return
  const id=decodeURIComponent(target.pathname.split('/').pop()),a=byID.get(id)
  if(!a||recorded.has(id))return
  recorded.add(id)
  if(q.length<=60){queries=[q,...queries.filter(v=>v!==q)].slice(0,8);saveLocal('queries',queries)}
  const term=[a.ID,a.Name,a.Group,...a.names.slice(2)].findIndex(s=>s.toLowerCase()===q.toLowerCase())
  fetch('/search-hit/'+encodeURIComponent(id),{method:'POST',headers:{'X-Search':'result','X-Term':String(term)},keepalive:true,referrerPolicy:'no-referrer'}).catch(()=>{})
 })
 let lastStar
 if(modal)modal.addEventListener('close',()=>{lastStar?.focus();lastStar=null})
 lib.onclick=e=>{
  const b=e.target.closest('.star')
  if(!b)return
  const id=b.dataset.id
  if(modal){
   lastStar=b
   modal.querySelector('input[name=id]').value=id
   modal.querySelector('h2').textContent=(stars.has(id)?'取消账号收藏 · ':'收藏到账号 · ')+b.getAttribute('aria-label').slice(2)
   modal.showModal();return
  }
  if(stars.has(id))stars.delete(id);else stars.add(id)
  paintStar(b);saveLocal('star:'+id,stars.has(id)?1:0)
  const prev=folder.value;rebuild();folder.value=prev;if(folder.selectedIndex<0)folder.selectedIndex=0
  if(selected==='已收藏')filter()
 }
 rebuild()
 folder.onchange=ordering.onchange=()=>filter()
 function changeFolder(remove){
  const old=folder.value
  if(!old||old==='默认收藏'){alert('请先选择一个自定义收藏夹');return}
  if(remove&&!confirm('解散“'+old+'”并保留全部收藏？'))return
  const next=remove?'默认收藏':prompt('新的收藏夹名称',old)?.trim().slice(0,20)
  if(!next||next===old)return
  if(!remove&&[...folder.options].some(o=>o.value===next)){alert('该名称已存在');return}
  for(const id of Object.keys(groups))if(groups[id]===old)groups[id]=next
  saveLocal('groups',groups);rebuild();folder.value=next;filter()
 }
 $('rename-folder').onclick=()=>changeFolder(false)
 $('delete-folder').onclick=()=>changeFolder(true)
 $('assign').onclick=()=>{
  if(!batch.length)return
  const label=prompt('将当前筛选的 '+batch.length+' 项移入哪个收藏夹？')?.trim().slice(0,20)
  if(!label)return
  for(const a of batch)groups[a.ID]=label
  saveLocal('groups',groups);rebuild();folder.value=label;filter()
 }
 $('random').onclick=()=>{if(batch.length)location.assign(link(batch[Math.floor(Math.random()*batch.length)]).href)}
 forget.onclick=()=>{$('personal')?.remove();recent=[];saveLocal('recent',recent);filter()}
 filters.forEach(b=>b.onclick=()=>{selected=b.textContent;filter()})
 filter(true)
}
for(const btn of document.querySelectorAll('[data-copy]')){
 const initial=btn.textContent
 let copyTimer
 btn.onclick=async()=>{
  clearTimeout(copyTimer)
  const el=document.getElementById(btn.dataset.copy)
  try{await navigator.clipboard.writeText(el.copyText??el.textContent);btn.textContent='已复制'}catch{const range=document.createRange();range.selectNodeContents(el);getSelection().removeAllRanges();getSelection().addRange(range);btn.textContent='已选中，请手动复制'}
  copyTimer=setTimeout(()=>btn.textContent=initial,1600)
 }
}
document.querySelector('#debug')?.addEventListener('reset',()=>{
 const out=document.querySelector('#result'),img=document.querySelector('#preview')
 const tools=document.querySelector('#result-tools'),tree=document.querySelector('#result-tree'),diff=document.querySelector('#result-diff'),meta=document.querySelector('#result-meta')
 out.textContent=''
 delete out.copyText
 img.hidden=true
 img.removeAttribute('src')
 document.querySelector('[data-copy="result"]').hidden=true
 if(tools)tools.hidden=true
 if(tree){tree.hidden=true;tree.replaceChildren()}
 if(diff){diff.hidden=true;diff.replaceChildren()}
 if(meta)meta.textContent=''
 out.hidden=false
})
let lastDebugText='',currentDebugView='raw',currentDebugData=null,currentDebugMeta=''
function buildJSONTree(val,path,depth){
 const box=document.createElement('div')
 box.className='tree-node'
 let nodeBudget=0
 function appendNode(parent,label,v,p,d){
  if(nodeBudget>=500){
   if(nodeBudget===500){nodeBudget++;const m=document.createElement('small');m.textContent='节点过多（已限制 500 项，请查看原始 JSON）';parent.append(m)}
   return
  }
  nodeBudget++
  const isArr=Array.isArray(v),isObj=v!==null&&typeof v==='object'
  if(isObj){
   const det=document.createElement('details')
   det.open=d<2
   const sum=document.createElement('summary')
   const keyBtn=document.createElement('button')
   keyBtn.type='button';keyBtn.className='tree-path';keyBtn.dataset.path=p
   keyBtn.textContent=(label!==null?label+': ':'')+(isArr?'['+v.length+']':'{'+Object.keys(v).length+'}')
   sum.append(keyBtn)
   det.append(sum)
   const entries=isArr?v.map((item,idx)=>[String(idx),item,p+'['+idx+']']):Object.entries(v).map(([k,val2])=>[k,val2,/^[a-zA-Z_$][a-zA-Z0-9_$]*$/.test(k)?p+'.'+k:p+'['+JSON.stringify(k)+']'])
   for(const [k2,v2,p2] of entries)appendNode(det,k2,v2,p2,d+1)
   parent.append(det)
  }else{
   const row=document.createElement('div')
   row.className='tree-leaf'
   const btn=document.createElement('button')
   btn.type='button';btn.className='tree-path';btn.dataset.path=p
   btn.textContent=(label!==null?label+': ':'')+JSON.stringify(v)
   row.append(btn)
   parent.append(row)
  }
 }
 appendNode(box,null,val,path,depth)
 return box
}
function renderLineDiff(prevText,nextText){
 const box=document.createElement('div')
 if(!prevText){const p=document.createElement('small');p.textContent='再发送一次请求即可对比两次返回差异。';box.append(p);return box}
 if(prevText===nextText){const p=document.createElement('small');p.textContent='与上次返回内容完全一致。';box.append(p);return box}
 const a=prevText.split('\n').slice(0,200),b=nextText.split('\n').slice(0,200)
 const m=a.length,n=b.length
 const dp=Array.from({length:m+1},()=>new Int32Array(n+1))
 for(let i=m-1;i>=0;i--)for(let j=n-1;j>=0;j--)dp[i][j]=a[i]===b[j]?dp[i+1][j+1]+1:Math.max(dp[i+1][j],dp[i][j+1])
 let i=0,j=0
 while(i<m||j<n){
  const line=document.createElement('div')
  if(i<m&&j<n&&a[i]===b[j]){line.textContent='  '+a[i];i++;j++}
  else if(j<n&&(i===m||dp[i][j+1]>=dp[i+1][j])){line.className='diff-add';line.textContent='+ '+b[j];j++}
  else{line.className='diff-del';line.textContent='- '+a[i];i++}
  box.append(line)
 }
 return box
}
function switchDebugView(view){
 currentDebugView=view
 const out=document.querySelector('#result'),tree=document.querySelector('#result-tree'),diff=document.querySelector('#result-diff')
 for(const btn of document.querySelectorAll('#result-tools button[data-view]'))btn.setAttribute('aria-pressed',String(btn.dataset.view===view))
 if(!out||!tree||!diff)return
 out.hidden=view!=='raw'
 tree.hidden=view!=='tree'
 diff.hidden=view!=='diff'
}
document.querySelector('#result-tools')?.addEventListener('click',e=>{
 const btn=e.target.closest('button[data-view]')
 if(btn)switchDebugView(btn.dataset.view)
})
document.querySelector('#result-tree')?.addEventListener('click',async e=>{
 const btn=e.target.closest('button[data-path]')
 if(!btn)return
 const path=btn.dataset.path,meta=document.querySelector('#result-meta')
 try{await navigator.clipboard.writeText(path);if(meta)meta.textContent='已复制路径 '+path+(currentDebugMeta?' · '+currentDebugMeta:'')}catch{}
})
document.querySelector('#debug')?.addEventListener('submit',async e=>{
 e.preventDefault()
 const form=e.target,out=document.querySelector('pre[aria-live]'),img=document.querySelector('#preview'),button=form.querySelector('button')
 const tools=document.querySelector('#result-tools'),tree=document.querySelector('#result-tree'),diff=document.querySelector('#result-diff'),meta=document.querySelector('#result-meta')
 const fee=Number(form.dataset.fee),paid=fee>0,mode=form.querySelector('#billing-mode')?.value||'Pack'
 const customKey=form.querySelector('#debug-key')?.value.trim()||''
 if(paid&&mode!=='Pass'&&!confirm(mode==='Auto'?'成功后将按「独立授权 → 免费试用 → 次数包 → 主密钥余额」自动结算，继续吗？':mode==='Trial'?'成功后将扣除 1 次试用额度，继续吗？':mode==='Balance'?'成功后将按量扣除余额 ¥'+(fee/100).toFixed(2)+'（需填写主密钥），继续吗？':'成功后将扣除 1 次已购额度，继续吗？'))return
 const headers=customKey?{'X-API-Key':customKey}:{'X-Debug':'1'}
 if(paid){
  headers['X-Use-'+mode]='1'
  if(mode==='Balance'||mode==='Auto')headers['X-Max-Fee']=String(fee)
 }
 const copy=document.querySelector('[data-copy="result"]');copy.hidden=true;button.disabled=true;form.querySelector('button[type=reset]').disabled=true;img.hidden=true;out.textContent='请求中…';out.hidden=false
 if(tools)tools.hidden=true;if(tree){tree.hidden=true;tree.replaceChildren()}if(diff){diff.hidden=true;diff.replaceChildren()}
 const controller=new AbortController(),cancel=document.querySelector('#cancel-debug')
 cancel.hidden=false
 cancel.onclick=()=>controller.abort()
 const start=performance.now(),fd=new FormData(form)
 const remember=document.querySelector('#keep-q').checked,epoch=traceEpoch
 const method=document.querySelector('#method')?.selectedIndex===1?'POST JSON':fd.has('file')?'POST 文件':'GET'
 let status='请求失败'
 try{
 const post=document.querySelector('#method')?.selectedIndex===1,file=fd.has('file')
 const options=file?{method:'POST',headers,body:fd}:post?{method:'POST',headers:{...headers,'Content-Type':'application/json'},body:JSON.stringify({q:fd.get('q')})}:{headers}
 const res=await fetch(form.action+(post||file?'':'?'+new URLSearchParams(fd)),{...options,signal:controller.signal})
 status=String(res.status)
 const reqId=res.headers.get('X-Request-Id'),rlRem=res.headers.get('X-RateLimit-Remaining'),rlLim=res.headers.get('X-RateLimit-Limit'),billMode=res.headers.get('X-Billing-Mode')
 const metaParts=[]
 if(reqId)metaParts.push(reqId)
 if(rlRem!==null&&rlLim)metaParts.push('剩余 '+rlRem+'/'+rlLim)
 if(billMode)metaParts.push('计费 '+billMode)
 currentDebugMeta=metaParts.join(' · ')
 if(meta)meta.textContent=currentDebugMeta
 const raw=await res.text()
 let parsed
 try{parsed=JSON.parse(raw)}catch{}
 if(parsed&&typeof parsed==='object'&&'data'in parsed){
  const code=parsed.code??res.status,data=parsed.data
  status=String(code)
  const image=typeof data==='string'&&/^data:image\/(png|jpeg);base64,/.test(data)
  if(image){img.src=data;img.hidden=false}else{
   const pretty=JSON.stringify({code,data},null,2)
   out.copyText=pretty;copy.hidden=false
   if(tools&&tree&&diff){
    tools.hidden=false
    tree.replaceChildren(buildJSONTree({code,data},'$',0))
    diff.replaceChildren(renderLineDiff(lastDebugText,pretty))
    lastDebugText=pretty
    currentDebugData={code,data}
    switchDebugView(currentDebugView)
   }
  }
  out.textContent=code+' · '+Math.round(performance.now()-start)+' ms\n'+(image?'长按或右键保存图片':typeof data==='string'?data:JSON.stringify(data,null,2))
 }else{
  const snippet=raw.slice(0,500)||res.statusText||'响应异常'
  out.copyText=snippet;copy.hidden=false
  out.textContent='HTTP '+res.status+' · '+Math.round(performance.now()-start)+' ms\n'+snippet
 }
 }catch{if(controller.signal.aborted){status='已停止等待';out.textContent='已停止等待，服务端可能仍在处理请求。'}else out.textContent='请求失败，请稍后重试'}finally{cancel.hidden=true;cancel.onclick=null;button.disabled=false;form.querySelector('button[type=reset]').disabled=false
 if(epoch===traceEpoch)addTrace(method,status,Math.round(performance.now()-start),remember&&document.querySelector('#keep-q').checked?fd.get('q'):null)
 }
})
const expandConsole=document.querySelector('#expand-console')
if(expandConsole){
 const pane=document.querySelector('#console')
 const full=document.createElement('dialog')
 full.className='console-dialog'
 pane.after(full)
 full.addEventListener('click',e=>{if(e.target===full)full.close()})
 full.onclose=()=>{
  full.before(pane)
  expandConsole.textContent='展开调试'
  expandConsole.setAttribute('aria-pressed','false')
  expandConsole.focus()
 }
 expandConsole.onclick=()=>{
  if(full.open){full.close();return}
  full.append(pane)
  expandConsole.textContent='返回文档'
  expandConsole.setAttribute('aria-pressed','true')
  full.showModal()
 }
}
const dialog=document.querySelector('dialog:not(#favoriteDialog):not(.console-dialog)')
if(dialog&&sessionStorage.getItem('notice')!==dialog.textContent){dialog.showModal();sessionStorage.setItem('notice',dialog.textContent)}


const topics=document.querySelector('#categories')
if(topics){
 document.addEventListener('click',e=>{if(!topics.contains(e.target))topics.open=false})
 document.addEventListener('keydown',e=>{if(e.key==='Escape'&&topics.open){topics.open=false;topics.querySelector('summary').focus()}})
}

const choices=document.querySelectorAll('.choices button')
choices.forEach((button,index)=>button.onclick=()=>{
 choices.forEach(b=>b.setAttribute('aria-pressed',String(b===button)))
 document.querySelectorAll('.picklist').forEach((panel,i)=>panel.hidden=i!==index)
})

const mailForm=document.querySelector('#email form')
if(mailForm){
 for(const field of ['name','phone','email']){
 const input=mailForm.elements.namedItem(field)
 if(!input)continue
 const key='verify:'+location.pathname+':'+field
 mailForm.addEventListener('submit',()=>{try{sessionStorage.setItem(key,input.value)}catch{}})
 if(new URLSearchParams(location.search).get('sent')==='1'){
 try{
 const value=sessionStorage.getItem(key)
 sessionStorage.removeItem(key)
 if(value)for(const el of document.querySelectorAll('.verifySteps input[name="'+field+'"],#email input[name="'+field+'"],#email + article input[name="'+field+'"]')){el.value=value;const d=el.closest('details');if(d)d.open=true}
 }catch{}
 }
 }
}

const tone=document.querySelector('#tone')
function setTone(mode){
 document.body.dataset.preference=mode
 document.body.dataset.tone=mode==='auto'&&['orbit','aurora','violet'].includes(document.body.dataset.theme)?'dark':mode
 document.documentElement.style.colorScheme=mode==='auto'?'light dark':mode
 if(tone)tone.textContent=mode==='dark'?'深色':mode==='light'?'浅色':'自动'
}
setTone(loadLocal('tone','auto'))
if(tone)tone.onclick=()=>{const next={auto:'light',light:'dark',dark:'auto'}[document.body.dataset.preference]||'auto';setTone(next);saveLocal('tone',next)}

let traceEpoch=0
const traceBox=document.querySelector('#traces')
function addTrace(method,status,elapsed,q){
 if(status==='200'&&docID){
  const used=loadLocal('tested',[])
  saveLocal('tested',[docID,...(Array.isArray(used)?used:[]).filter(id=>id!==docID)].slice(0,5))
 }
 const list=traceBox.querySelector('ol'),line=document.createElement('li')
 const summary=document.createElement('span')
 summary.textContent=new Date().toLocaleTimeString('zh-CN')+' · '+method+' · '+status+' · '+elapsed+' ms'
 line.append(summary)
 line.dataset.trace=JSON.stringify({time:new Date().toISOString(),method,status,elapsedMs:elapsed})
 if(q!==null){
 const restore=document.createElement('button')
 restore.type='button';restore.textContent='回填'
 restore.onclick=()=>{
 const field=document.querySelector('#debug textarea')
 field.value=q
 const choice=document.querySelector('#method')
 if(choice)choice.selectedIndex=method==='GET'?0:1
 field.dispatchEvent(new Event('input',{bubbles:true}))
 field.focus()
 }
 line.append(restore)
 }
 list.prepend(line)
 if(list.children.length>10)list.lastChild.remove()
 traceBox.querySelector('summary span').textContent=list.children.length
}
if(traceBox){
 const clear=()=>{traceEpoch++;traceBox.querySelector('ol').replaceChildren();traceBox.querySelector('summary span').textContent=0}

 document.querySelector('#export-traces').onclick=()=>{
 const rows=Array.from(traceBox.querySelectorAll('[data-trace]'),el=>JSON.parse(el.dataset.trace))
 if(!rows.length){traceBox.querySelector('summary span').textContent='0 · 暂无记录';return}
 const link=document.createElement('a')
 link.href=URL.createObjectURL(new Blob([JSON.stringify(rows,null,2)],{type:'application/json'}))
 link.download='debug-'+docID+'.json'
 link.click()
 setTimeout(()=>URL.revokeObjectURL(link.href),1000)
 }
 const keep=document.querySelector('#keep-q')
 keep.checked=false
 keep.onchange=()=>{if(!keep.checked)clear()}
 document.querySelector('#clear-traces').onclick=clear
 window.addEventListener('pagehide',clear)
 const openHistory=()=>{if(location.hash==='#traces')traceBox.open=true}
 window.addEventListener('hashchange',openHistory);openHistory()
}
for(const a of document.querySelectorAll('.dock a:not([href^="#"])')){
 const path=location.pathname
 if(path===a.pathname||a.pathname==='/'&&/^\/(docs|category)\//.test(path)||a.pathname==='/member'&&['/login','/register','/developer'].includes(path))a.setAttribute('aria-current','page')
}

const postQuery=document.querySelector('#post-query')
if(postQuery){
 postQuery.closest(".post-tools").hidden=false
 const kind=document.querySelector('#post-kind')
 const posts=[...document.querySelectorAll('.newsfeed article')].map(el=>({el,text:(el.dataset.api+' '+el.textContent).toLowerCase()}))
 function filterPosts(){
  const q=postQuery.value.trim().toLowerCase()
  let count=0
  for(const {el,text} of posts){
   el.hidden=!!(kind.value&&kind.value!==el.dataset.kind)||!text.includes(q)
   if(!el.hidden)count++
  }
  document.querySelector('#post-count').textContent=count?'共 '+count+' 篇':'没有匹配文章，请更换关键词或栏目'
 }
 postQuery.oninput=kind.onchange=filterPosts
 filterPosts()
}

const topicQuery=document.querySelector('#topic-query')
if(topicQuery){
 const rows=[...document.querySelectorAll('.topic-grid a')]
 const free=document.querySelector("#topic-free")
 free.onchange=topicQuery.oninput=()=>{
  const term=topicQuery.value.trim().toLowerCase()
  let count=0
  for(const row of rows){
   row.hidden=(free.checked&&row.dataset.free!=="true")||!row.textContent.toLowerCase().includes(term)
   if(!row.hidden)count++
  }
  document.querySelector('#topic-count').textContent=count?'共 '+count+' 项':'未找到接口，试试其他关键词'
 }
}

const serviceFilter=document.querySelector('#service-filter')
if(serviceFilter){
 const services=[...document.querySelectorAll('[data-service]')]
 const moreBtn=document.querySelector('#service-more')
 const tabs=[...document.querySelectorAll('.status-tabs button[data-status-filter]')]
 let activeState='',expanded=false
 const applyServiceFilter=()=>{
  const q=serviceFilter.value.trim().toLowerCase()
  const matched=[]
  for(const row of services){
   const st=row.dataset.health||''
   const stateOK=!activeState||(activeState==='故障'?st!=='正常'&&st!=='暂无样本':st===activeState)
   const textOK=!q||(row.dataset.service+' '+row.textContent).toLowerCase().includes(q)
   if(stateOK&&textOK)matched.push(row)
   row.hidden=true
  }
  const showAll=expanded||!!q||!!activeState
  const limit=showAll?matched.length:36
  for(let i=0;i<Math.min(limit,matched.length);i++)matched[i].hidden=false
  const hiddenCount=matched.length-Math.min(limit,matched.length)
  if(moreBtn){
   moreBtn.hidden=hiddenCount<=0
   moreBtn.textContent='展开全部接口（剩余 '+hiddenCount+' 项）'
  }
  document.querySelector('#service-count').textContent=hiddenCount>0?'共 '+matched.length+' 个接口（默认展示前 36 项）':'共 '+matched.length+' 个接口'
 }
 serviceFilter.oninput=()=>{expanded=false;applyServiceFilter()}
 if(moreBtn)moreBtn.onclick=()=>{expanded=true;applyServiceFilter()}
 for(const tab of tabs)tab.onclick=()=>{
  activeState=tab.dataset.statusFilter||''
  for(const b of tabs)b.setAttribute('aria-pressed',String(b===tab))
  expanded=false
  applyServiceFilter()
 }
 applyServiceFilter()
}

const pulsePanel=document.querySelector('#pulse')
if(pulsePanel){
 let loading=false,lastFetch=0
 async function refreshPulse(){
  if(document.hidden||loading||Date.now()-lastFetch<15000)return
  loading=true
  try{
   const res=await fetch('/pulse.json',{credentials:'omit',signal:AbortSignal.timeout(10000)})
   if(!res.ok)return
   const {data}=await res.json()
   lastFetch=Date.now()
   pulsePanel.querySelectorAll('b').forEach((el,i)=>el.textContent=[data.Today,data.Success,data.Quarter][i])
   pulsePanel.querySelector('small').textContent='更新于 '+data.At
  }catch{}finally{loading=false}
 }
 setInterval(refreshPulse,30000)
 document.addEventListener('visibilitychange',()=>{if(!document.hidden)refreshPulse()})
}

const readingIndex=document.querySelector('.reading #reading-index')
if(readingIndex){
 const links=[...readingIndex.querySelectorAll('a')]
 const headings=links.map(link=>document.getElementById(link.hash.slice(1)))
 for(const h of headings.slice(1)){
  const back=document.createElement('a')
  back.href='#reading-index'
  back.textContent='↑ 返回目录'
  back.className='back-index'
  back.onclick=()=>{readingIndex.open=true}
  h.before(back)
 }
 let active,pending=false
 function markChapter(){
  pending=false
  if(!headings.length||!headings[0]||headings[0].getBoundingClientRect().height===0)return
  let next=0
  for(let i=0;i<headings.length&&headings[i].getBoundingClientRect().top<=120;i++)next=i
  if(scrollY+innerHeight>=document.documentElement.scrollHeight-2)next=headings.length-1
  if(active===links[next])return
  active?.removeAttribute('aria-current')
  active=links[next]
  active.setAttribute('aria-current','location')
 }
 addEventListener('scroll',()=>{if(!pending){pending=true;requestAnimationFrame(markChapter)}},{passive:true})
 markChapter()
}

const memberFolder=document.querySelector('#member-folder')
if(memberFolder){
 const rows=[...document.querySelectorAll('[data-saved]')]
 const groups=Object.assign(Object.create(null),loadLocal('groups',{}))
 const group=row=>groups[row.dataset.saved]||'默认收藏'
 for(const name of new Set(rows.map(group)))memberFolder.add(new Option(name,name))
 memberFolder.onchange=()=>{for(const row of rows)row.hidden=!!memberFolder.value&&group(row)!==memberFolder.value}
}
const unreadOnly=document.querySelector('#unread-only')
if(unreadOnly)unreadOnly.onchange=()=>{for(const row of document.querySelectorAll('[data-message]'))row.hidden=unreadOnly.checked&&!row.hasAttribute('data-new')}
const previewForm=document.querySelector('#debug')
if(previewForm){
 let liveLang='curl'
 const buildLiveCode=()=>{
  const q=previewForm.elements.q.value,method=document.querySelector('#method')
  const target=previewForm.getAttribute('action'),fullUrl=location.origin+target
  const billing=document.querySelector('#billing-mode'),fee=Number(previewForm.dataset.fee)
  const isUpload=!method,isPost=method&&method.selectedIndex===1
  const headers=[]
  if(fee>0||previewForm.querySelector('#debug-key')?.value.trim())headers.push(['X-API-Key','YOUR_KEY'])
  if(billing){
   headers.push(['X-Use-'+billing.value,'1'])
   if((billing.value==='Balance'||billing.value==='Auto')&&fee>0)headers.push(['X-Max-Fee',String(fee)])
  }
  const el=document.querySelector('#live-code')
  if(!el)return
  if(liveLang==='curl'){
   const h=headers.map(([k,v])=>` -H '${k}: ${v}'`).join('')
   el.textContent=isUpload?`curl${h} -F file=@image.png -F 'q=${q}' '${fullUrl}'`:isPost?`curl${h} -H 'Content-Type: application/json' -d ${JSON.stringify(JSON.stringify({q}))} '${fullUrl}'`:`curl -G '${fullUrl}'${h} --data-urlencode ${JSON.stringify('q='+q)}`
  }else if(liveLang==='node'){
   if(isUpload){
    const hObj=Object.fromEntries(headers)
    el.textContent=`const form = new FormData();\nform.append("file", new Blob([bytes]), "image.png");\nform.append("q", ${JSON.stringify(q)});\nconst res = await fetch(${JSON.stringify(fullUrl)}, { method: "POST", headers: ${JSON.stringify(hObj)}, body: form });\nconsole.log(await res.json());`
   }else{
    const modeArg=billing?`, ${JSON.stringify(billing.value)}`:''
    const optArg=billing&&(billing.value==='Balance'||billing.value==='Auto')&&fee>0?`, { maxFee: ${fee} }`:''
    el.textContent=`import { stream } from "./stream.mjs";\nconst call = stream(${JSON.stringify(location.origin)}, process.env.STREAM_KEY || "YOUR_KEY");\nconsole.log(await call(${JSON.stringify(docID)}, ${JSON.stringify(q)}${modeArg}${optArg}));`
   }
  }else if(liveLang==='python'){
   if(isUpload){
    el.textContent=`import requests\nres = requests.post(${JSON.stringify(fullUrl)}, headers=${JSON.stringify(Object.fromEntries(headers))}, files={"file": open("image.png", "rb")}, data={"q": ${JSON.stringify(q)}})\nprint(res.json())`
   }else{
    const modeArg=billing?`, mode=${JSON.stringify(billing.value)}`:''
    const feeArg=billing&&(billing.value==='Balance'||billing.value==='Auto')&&fee>0?`, max_fee=${fee}`:''
    el.textContent=`from stream_api import stream\ncall = stream(${JSON.stringify(location.origin)}, "YOUR_KEY")\nprint(call(${JSON.stringify(docID)}, ${JSON.stringify(q)}${modeArg}${feeArg}))`
   }
  }else if(liveLang==='go'){
   const modeOpt=billing?`, streamapi.WithMode(${JSON.stringify(billing.value)})`:''
   const feeOpt=billing&&(billing.value==='Balance'||billing.value==='Auto')&&fee>0?`, streamapi.WithMaxFee(${fee})`:''
   el.textContent=`cli, _ := streamapi.New(${JSON.stringify(location.origin)}, os.Getenv("STREAM_KEY"))\ndata, err := cli.Call(ctx, ${JSON.stringify(docID)}, ${JSON.stringify(q)}${modeOpt}${feeOpt})`
  }else if(liveLang==='php'){
   const hArr=headers.map(([k,v])=>`  "${k}: ${v}"`)
   if(!isUpload&&isPost)hArr.push('  "Content-Type: application/json"')
   const urlExpr=isUpload||isPost?JSON.stringify(fullUrl):`${JSON.stringify(fullUrl+'?q=')}.urlencode(${JSON.stringify(q)})`
   el.textContent=`$ch = curl_init(${urlExpr});\ncurl_setopt($ch, CURLOPT_RETURNTRANSFER, true);\n${hArr.length?`curl_setopt($ch, CURLOPT_HTTPHEADER, [\n${hArr.join(',\n')}\n]);\n`:''}${isPost?`curl_setopt($ch, CURLOPT_POST, true);\ncurl_setopt($ch, CURLOPT_POSTFIELDS, ${JSON.stringify(JSON.stringify({q}))});\n`:''}echo curl_exec($ch);`
  }else{
   const hCalls=headers.map(([k,v])=>`  .header(${JSON.stringify(k)}, ${JSON.stringify(v)})`).join('\n')
   el.textContent=`var req = HttpRequest.newBuilder(URI.create(${JSON.stringify(fullUrl+(isPost||isUpload?'':'?q='+encodeURIComponent(q)))}))\n${hCalls}${isPost?`\n  .header("Content-Type", "application/json")\n  .POST(HttpRequest.BodyPublishers.ofString(${JSON.stringify(JSON.stringify({q}))}))`:'\n  .GET()'}\n  .build();\nvar res = HttpClient.newHttpClient().send(req, HttpResponse.BodyHandlers.ofString());`
  }
 }
 document.querySelector('.code-tabs')?.addEventListener('click',e=>{
  const btn=e.target.closest('button[data-lang]')
  if(!btn)return
  liveLang=btn.dataset.lang
  for(const b of document.querySelectorAll('.code-tabs button'))b.setAttribute('aria-selected',String(b===btn))
  buildLiveCode()
 })
 const renderPreview=()=>{
  const q=previewForm.elements.q.value,method=document.querySelector('#method')
  const target=previewForm.getAttribute('action')
  const billing=document.querySelector('#billing-mode')
  const fee=Number(previewForm.dataset.fee)
  const customKey=previewForm.querySelector('#debug-key')?.value.trim()||''
  let header=''
  if(customKey)header+='\nX-API-Key: ****'
  if(billing){
   header+='\nX-Use-'+billing.value+': 1'
   if((billing.value==='Balance'||billing.value==='Auto')&&fee>0)header+='\nX-Max-Fee: '+fee
  }
  document.querySelector('#param-size').textContent='参数 q · '+new TextEncoder().encode(q).length+' 字节'
  document.querySelector('#request-view').textContent=!method?'POST '+target+header+'\nmultipart/form-data\nfile: '+(previewForm.elements.file.files[0]?.name||'未选择')+'\nq: '+q:method.selectedIndex===1?'POST '+target+header+'\nContent-Type: application/json\n\n'+JSON.stringify({q},null,2):'GET '+target+'?'+new URLSearchParams({q})+header
  buildLiveCode()
 }
 previewForm.addEventListener('input',renderPreview)
 previewForm.addEventListener('reset',()=>queueMicrotask(renderPreview))
 renderPreview()
}
async function reloadCaptcha(focusInput){
 try{
  const res=await fetch('/captcha/new',{credentials:'omit',signal:AbortSignal.timeout(8000)})
  if(!res.ok)return
  const {token,question}=await res.json()
  for(const el of document.querySelectorAll('input[name="token"]'))el.value=token
  for(const img of document.querySelectorAll('img[src^="/captcha/"]'))img.src='/captcha/'+question+'.png'
  for(const a of document.querySelectorAll('a[href^="/captcha/"]'))a.href='/captcha/'+question+'.wav'
  for(const ans of document.querySelectorAll('input[name="answer"]'))ans.value=''
  focusInput?.focus()
 }catch{}
}
document.addEventListener('click',e=>{
 const btn=e.target.closest('[data-refresh-captcha]')
 const img=e.target.closest('img[src^="/captcha/"]')
 if(!btn&&!img)return
 const form=e.target.closest('form')
 reloadCaptcha(form?.querySelector('input[name="answer"]'))
})
function showMemberAnchor(){
 if(location.hash==='#saved-tools'){
  const saved=document.querySelector('#saved-tools')
  if(saved)saved.open=true
 }
}
addEventListener('hashchange',showMemberAnchor)
showMemberAnchor()
const brandImg=document.querySelector('.brand img')
if(brandImg){
 const useFallback=()=>{
  brandImg.hidden=true
  const fb=brandImg.parentElement?.querySelector('.brand-fallback')
  if(fb)fb.hidden=false
 }
 brandImg.addEventListener('error',useFallback,{once:true})
 if(brandImg.complete&&brandImg.naturalWidth===0)useFallback()
}
