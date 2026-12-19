const select=s=>document.querySelector(s)
const drawer=select('#sidebar'),menu=select('#menu'),shade=select('.backdrop')
const mobile=matchMedia('(max-width: 820px)')
function toggle(open,restoreFocus=true){
 document.body.classList.toggle('expanded',open)
 menu.setAttribute('aria-expanded',String(open))
 shade.hidden=!open
 drawer.inert=mobile.matches&&!open
 select('.workspace').inert=open
 if(open)select('#close').focus()
 else if(restoreFocus&&mobile.matches)menu.focus()
}
drawer.inert=mobile.matches
mobile.onchange=()=>toggle(false,false)
menu.onclick=()=>toggle(true)
select('#close').onclick=shade.onclick=()=>toggle(false)
document.addEventListener('keydown',e=>{if(e.key==='Escape'&&!shade.hidden)toggle(false)})
for(const [input,items] of [['#route-search','#route-list details'],['#filterUsers','#users details'],['#filterAPI','#adminAPIs article']]){
 const el=select(input)
 if(!el)continue
 const stateSelect=select('#apiState')
 const rows=[...document.querySelectorAll(items)].map(row=>({
  el:row,
  state:row.dataset.state||'',
  text:[...row.querySelectorAll('small,p,h2,summary')].map(x=>x.textContent.toLowerCase()).join(' ')
 }))
 const counter=document.createElement('small')
 counter.setAttribute('role','status');el.after(counter)
 const runFilter=()=>{
  const q=el.value.trim().toLowerCase(),state=stateSelect?.value||''
  let n=0
  for(const row of rows){
   const match=(!state||state===row.state)&&(!q||row.text.includes(q))
   row.el.hidden=!match;if(match)n++
  }
  counter.textContent=n+' / '+rows.length
 }
 let filterTimer
 el.oninput=()=>{clearTimeout(filterTimer);filterTimer=setTimeout(runFilter,100)}
 if(stateSelect)stateSelect.onchange=()=>stateSelect.form?stateSelect.form.submit():runFilter()
 runFilter()
}
for(const d of document.querySelectorAll('#adminAPIs details'))d.name='edit'

select('#jsonFile')?.addEventListener('change',async e=>{
 const f=e.target.files[0]
 if(!f)return
 if(f.size>500000){alert('请拆分为更小的 JSON 文件');return}
 select('#jsonInput').value=await f.text()
})
if(select('#health')){
 const log=select('#alerts'),table=select('#health'),status=select('#syncStatus')
 function cell(tag,text){const el=document.createElement(tag);el.textContent=text;return el}
 let timer
 async function refresh(){
  clearTimeout(timer)
  if(document.hidden){timer=setTimeout(refresh,15000);return}
  try{
  const res=await fetch('/admin/health.json',{signal:AbortSignal.timeout(10000)})
  if(res.status===403){location.replace('/admin/login');return}
  if(!res.ok)throw Error()
  const {data}=await res.json()
  table.replaceChildren(...(data.health||[]).map(v=>{
  const row=cell('div','');row.className='healthrow';row.dataset.state=v.State
  row.append(cell('strong',v.Name),cell('span',v.State),cell('small',v.Status?v.Status+' · '+v.Millis+' ms · '+v.At:''))
  return row
  }))
  const alertList=data.alerts?.length?data.alerts:['暂无告警']
  log.replaceChildren(...alertList.map(s=>cell('p',s)))
  status.textContent='最近同步 '+new Date().toLocaleTimeString()
  }catch{status.textContent='同步失败，稍后重试'}
  timer=setTimeout(refresh,15000)
 }
 document.addEventListener('visibilitychange',()=>{if(!document.hidden)refresh()})
 timer=setTimeout(refresh,15000)
}

let dragged
for(const row of document.querySelectorAll('#modules>div')){
 const [up,down]=row.querySelectorAll('button')
 up.onclick=()=>{row.previousElementSibling?.before(row);up.focus()}
 down.onclick=()=>{row.nextElementSibling?.after(row);down.focus()}
 row.ondragstart=()=>dragged=row
 row.ondragend=()=>dragged=null
 row.ondragover=e=>e.preventDefault()
 row.ondrop=e=>{e.preventDefault();if(dragged&&dragged!==row){if(e.clientY<row.getBoundingClientRect().top+row.offsetHeight/2)row.before(dragged);else row.after(dragged)}}
}

if(select('#live')){
 let liveTimer
 async function updateLive(){
 clearTimeout(liveTimer)
 if(document.hidden){liveTimer=setTimeout(updateLive,10000);return}
 try{
 const res=await fetch('/admin/live.json',{signal:AbortSignal.timeout(10000)})
 if(res.status===403){location.replace('/admin/login');return}
 if(!res.ok)throw Error()
 const {data}=await res.json()
 select('#liveStamp').textContent=data.At+' · 每 10 秒刷新'
 select('#liveCount').textContent=data.Today.Calls
 select('#liveFail').textContent=data.Today.Errors
 data.Minutes.forEach((m,i)=>{
 const bar=select('#minutes').children[i]
 bar.title=m.Time+' · '+m.Errors+' 次失败'
 bar.firstChild.textContent=m.Calls
 bar.querySelector('small').textContent=m.Time
 bar.querySelector('b').style.height=(100*m.Calls/data.Peak)+'%'
 })
 const regions=select('#regions')
 regions.replaceChildren(...(data.Regions||[]).map(v=>{const p=document.createElement('p');p.textContent=v.Region+' · '+v.Calls+' 次';return p}))
 if(!data.Regions?.length)regions.textContent='暂无调用'
 }catch{select('#liveStamp').textContent='刷新失败，稍后重试'}
 liveTimer=setTimeout(updateLive,10000)
 }
 document.addEventListener('visibilitychange',()=>{if(!document.hidden)updateLive()})
 liveTimer=setTimeout(updateLive,10000)
}
const frame=select('#previewTheme')
if(frame){
 const form=select('#appearance'),fields=form.elements,viewport=select('#viewport')
 const note=select('#preview-note')
 if(mobile.matches)viewport.value='390'
 function fit(){
  const width=Number(viewport.value),scale=Math.min(1,frame.parentElement.clientWidth/width)
  if(!scale)return
  frame.style.width=width+'px'
  frame.style.height=Math.ceil(frame.parentElement.clientHeight/scale)+'px'
  frame.style.transform='scale('+scale+')'
 }
 function paint(){
  const body=frame.contentDocument?.body
  if(!body?.querySelector('.hero'))return
  const theme=fields.theme.value
  body.querySelector(".hero h1").textContent=fields.heroTitle.value.trim()||"查找接口，在线调试"
  body.dataset.theme=theme
  const choice=body.querySelector('#dock-choice')
  if(choice){choice.href='/'+fields.shortcut.value;choice.querySelector('span').textContent=fields.shortcut.selectedOptions[0].textContent}
  body.dataset.tone=['aurora','orbit','violet'].includes(theme)?'dark':'auto'
  body.className=theme
  body.dataset.font=fields.font.value
  body.dataset.radius=fields.radius.value
  body.style.setProperty('--brand-color',fields.custom.checked?fields.accent.value:'')
  const modules=new Map([...body.querySelectorAll('[data-module]')].map(row=>[row.dataset.module,row]))
  for(const input of form.querySelectorAll('[name=module]')){
   const row=modules.get(input.value)
   if(row){row.hidden=input.parentElement.querySelector("[name=hideModule]").checked;row.parentElement.append(row)}
  }
  note.textContent=fields.theme.selectedOptions[0].textContent
  fit()
 }
 new ResizeObserver(fit).observe(frame.parentElement)
 new MutationObserver(paint).observe(select('#modules'),{childList:true})
 form.addEventListener('input',paint)
 viewport.onchange=fit
 frame.onload=paint
 fetch('/',{credentials:'omit'}).then(async response=>{
  if(!response.ok)throw Error()
  const doc=new DOMParser().parseFromString(await response.text(),'text/html')
  if(!doc.querySelector('.hero'))throw Error()
  doc.querySelectorAll('script,iframe,object,embed,dialog,base,meta[http-equiv]').forEach(el=>el.remove())
  for(const el of doc.querySelectorAll('*')){
   for(const attr of [...el.attributes])if(attr.name.toLowerCase().startsWith('on'))el.removeAttribute(attr.name)
  }
  doc.body.inert=true
  frame.srcdoc='<!doctype html>'+doc.documentElement.outerHTML
 }).catch(()=>{note.textContent='预览暂不可用，请刷新重试'})
}

const batch=select('#bulkForm')
if(batch){
 const boxItems=[...batch.querySelectorAll('[name=ids]')].map(box=>({box,row:box.parentNode,text:box.parentNode.textContent.toLowerCase()}))
 function refreshBatch(){select('#selectedCount').textContent=boxItems.filter(x=>x.box.checked).length}
 batch.onchange=refreshBatch
 select('#bulkQuery').oninput=e=>{const q=e.target.value.trim().toLowerCase();for(const item of boxItems)item.row.hidden=!item.text.includes(q)}
 select('#bulkAll').onclick=()=>{for(const item of boxItems)if(!item.row.hidden)item.box.checked=true;refreshBatch()}
 select('#bulkClear').onclick=()=>{for(const item of boxItems)item.box.checked=false;refreshBatch()}
 batch.onsubmit=()=>confirm('对已选的 '+select('#selectedCount').textContent+' 项执行'+batch.elements.mode.selectedOptions[0].textContent+'？包含已选但被筛选隐藏的项目。')
}

for(const btn of document.querySelectorAll('[data-mark]')){
 btn.onclick=()=>{
 const text=select('#writer'),m=btn.dataset.mark
 let start=text.selectionStart,end=text.selectionEnd
 if(m==='code'){
 const prefix=start&&text.value[start-1]!=='\n'?'\n':''
 const block=prefix+'```\n'+(text.value.slice(start,end)||'在这里粘贴代码')+'\n```\n'
 text.setRangeText(block,start,end,'start')
 text.setSelectionRange(start+prefix.length+4,start+block.length-5)
 text.focus()
 return
 }
 const bold=m==='**'
 if(!bold)start=text.value.slice(0,start).lastIndexOf('\n')+1
 const value=text.value.slice(start,end)||btn.textContent
 text.setRangeText(bold?'**'+value+'**':value.split('\n').map(s=>m+s).join('\n'),start,end,'select')
 text.focus()
 }
}

const navlinks=[...drawer.querySelectorAll('nav a')]
const navfind=select('#navfind')
navfind.oninput=()=>{
 const q=navfind.value.trim().toLowerCase()
 for(const link of navlinks)link.hidden=!((link.textContent+' '+link.pathname).toLowerCase().includes(q))
 for(const label of drawer.querySelectorAll('nav small'))label.hidden=!!q
}
navfind.onkeydown=e=>{if(e.key==='Enter'&&!e.isComposing)navlinks.find(a=>!a.hidden)?.click()}
for(const label of drawer.querySelectorAll('nav small')){
 const btn=document.createElement('button')
 btn.textContent=label.textContent;btn.type='button';btn.setAttribute('aria-expanded','true')
 btn.onclick=()=>{
 const fold=btn.getAttribute('aria-expanded')==='true'
 btn.setAttribute('aria-expanded',String(!fold))
 for(let el=label.nextElementSibling;el?.matches('a');el=el.nextElementSibling)el.hidden=fold
 }
 label.replaceChildren(btn)
}
navfind.addEventListener('input',()=>drawer.querySelectorAll('nav small button').forEach(b=>b.setAttribute('aria-expanded','true')))
try{
 const current=navlinks.find(a=>a.hasAttribute('aria-current'))
 const recent=JSON.parse(sessionStorage.getItem('admin-tabs')||'[]')
 let pages=[current.pathname,...recent.filter(s=>s!==current.pathname)].slice(0,6)
 const save=()=>sessionStorage.setItem('admin-tabs',JSON.stringify(pages))
 save()
 for(const path of pages){
 const link=navlinks.find(a=>a.pathname===path);if(!link)continue
 const tab=document.createElement('span'),a=document.createElement('a')
 a.href=link.href;a.textContent=link.textContent;tab.append(a)
 if(link===current)a.setAttribute('aria-current','page')
 else{const close=document.createElement('button');close.textContent='×';close.setAttribute('aria-label','关闭'+link.textContent);close.onclick=()=>{pages=pages.filter(p=>p!==path);save();tab.remove()};tab.append(close)}
 select('#worktabs').append(tab)
 }
}catch{}

const probeFilter=select('#probe-filter')
if(probeFilter){
 const rows=[...document.querySelectorAll('.probe-list label')].map(row=>({row,input:row.querySelector('input'),text:row.textContent.toLowerCase()}))
 function refreshProbes(){
  const query=probeFilter.value.trim().toLowerCase()
  let count=0,matchesCount=0,extra=0
  for(const item of rows){
   const hidden=!item.text.includes(query)
   item.row.hidden=hidden
   if(item.input.checked)count++
   if(!hidden){matchesCount++;if(!item.input.checked)extra++}
  }
  const tooMany=count+extra>100
  select('#probe-add').disabled=tooMany||!extra
  select('#probe-remove').disabled=matchesCount===extra
  select('#probe-count').textContent='匹配 '+matchesCount+' 项 · 已选 '+count+' / 100'+(tooMany?' · 请缩小范围':'')
 }
 for(const id of ['probe-add','probe-remove']){
  select('#'+id).onclick=()=>{
   for(const item of rows)if(!item.row.hidden)item.input.checked=id==='probe-add'
   refreshProbes()
  }
 }
 probeFilter.oninput=refreshProbes
 select('.probe-list').onchange=refreshProbes
 refreshProbes()
}

const drafts=select('#draft-list')
if(drafts){
 if(location.hash==='#tutorials'&&select('#tutorials'))select('#tutorials').open=true
 const button=drafts.closest('form').querySelector('[value=drafts],[value=generate]')
 function countDrafts(){
  const count=drafts.querySelectorAll(':checked').length
  select('#draft-count').textContent='已选 '+count+' / 20 个'
  button.disabled=button.hasAttribute('data-locked')||count<1||count>20
 }
 select('#draft-filter').oninput=e=>{
  const q=e.target.value.trim().toLowerCase()
  for(const row of drafts.children)row.hidden=!row.textContent.toLowerCase().includes(q)
 }
 drafts.onchange=countDrafts
 countDrafts()
}

document.addEventListener('click',event=>{
 const button=event.target.closest('button[data-tail]')
 if(!button)return
 const box=button.form.elements.longtail
 const terms=box.value.split(/\r?\n/).map(v=>v.trim()).filter(Boolean)
 const word=button.textContent.trim()
 if(!terms.includes(word)&&terms.length<12){
  box.value+=(box.value&&!box.value.endsWith('\n')?'\n':'')+word
  box.dispatchEvent(new Event('input',{bubbles:true}))
 }
 box.focus()
})

const findQuery=select('#find-query')
if(findQuery){
 const results=select('#find-results')
 let pending,request
 findQuery.oninput=()=>{
  clearTimeout(pending)
  request?.abort()
  const q=findQuery.value.trim()
  results.replaceChildren()
  if(!q)return
  pending=setTimeout(async()=>{
   const controller=request=new AbortController()
   try{
    const res=await fetch('/admin/find.json?'+new URLSearchParams({q}),{signal:controller.signal})
    if(!res.ok)throw Error()
    const rows=await res.json()
    if(controller.signal.aborted)return
    const safeRows=Array.isArray(rows)?rows.filter(row=>typeof row?.URL==='string'&&row.URL.startsWith('/')):[]
    results.replaceChildren(...safeRows.map(row=>{
     const a=document.createElement('a')
     a.href=row.URL
     a.textContent=row.Label
     return a
    }))
    if(!safeRows.length)results.textContent='没有匹配内容'
   }catch{if(!controller.signal.aborted)results.textContent='搜索失败，请检查登录状态'}
  },220)
 }
}
async function reloadAdminCaptcha(focusInput){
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
 reloadAdminCaptcha(form?.querySelector('input[name="answer"]'))
})
document.addEventListener('submit',e=>{
 const op=e.submitter?.value||e.target.querySelector('button[name="op"]')?.value
 if(['cards','backup','export'].includes(op))setTimeout(()=>reloadAdminCaptcha(null),1200)
})
const adminBrandImg=document.querySelector('.brand img')
if(adminBrandImg){
 const useFallback=()=>{
  const fb=adminBrandImg.dataset.fallback
  if(fb&&adminBrandImg.getAttribute('src')!==fb)adminBrandImg.src=fb
 }
 adminBrandImg.addEventListener('error',useFallback,{once:true})
 if(adminBrandImg.complete&&adminBrandImg.naturalWidth===0)useFallback()
}
