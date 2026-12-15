const select=s=>document.querySelector(s)
const drawer=select('#sidebar'),menu=select('#menu'),shade=select('.backdrop')
const mobile=matchMedia('(max-width: 820px)')
function toggle(open){
 document.body.classList.toggle('expanded',open)
 menu.setAttribute('aria-expanded',String(open))
 shade.hidden=!open
 drawer.inert=mobile.matches&&!open
 select('.workspace').inert=open
 if(open)select('#close').focus()
 else if(mobile.matches)menu.focus()
}
drawer.inert=mobile.matches
mobile.onchange=()=>toggle(false)
menu.onclick=()=>toggle(true)
select('#close').onclick=shade.onclick=()=>toggle(false)
document.addEventListener('keydown',e=>{if(e.key==='Escape'&&!shade.hidden)toggle(false)})
for(const [input,items] of [['#filterUsers','#users details'],['#filterAPI','#adminAPIs article']]){
 const el=select(input)
 if(!el)continue
 const rows=[...document.querySelectorAll(items)]
 const counter=document.createElement('small')
 counter.setAttribute('role','status');el.after(counter)
 el.oninput=()=>{
 let n=0
 for(const row of rows){
 const state=select("#apiState")?.value;const match=(!state||state===row.dataset.state)&&[...row.querySelectorAll('small,p,h2,summary')].some(x=>x.textContent.toLowerCase().includes(el.value.trim().toLowerCase()))
 row.hidden=!match;if(match)n++
 }
 counter.textContent=n+' / '+rows.length
 }
 if(select("#apiState"))select("#apiState").onchange=el.oninput
 el.oninput()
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
 async function refresh(){
 try{
 const res=await fetch('/admin/health.json')
 if(res.status===403){location.replace('/admin/login');return}
 const {data}=await res.json()
 table.replaceChildren(...data.health.map(v=>{
 const row=cell('div','');row.className='healthrow';row.dataset.state=v.State
 row.append(cell('strong',v.Name),cell('span',v.State),cell('small',v.Status?v.Status+' · '+v.Millis+' ms · '+v.At:''))
 return row
 }))
 log.replaceChildren(...(data.alerts||['暂无告警']).map(s=>cell('p',s)))
 status.textContent='最近同步 '+new Date().toLocaleTimeString()
 }catch{status.textContent='同步失败，稍后重试'}
 setTimeout(refresh,15000)
 }
 setTimeout(refresh,15000)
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
 async function updateLive(){
 try{
 const res=await fetch('/admin/live.json')
 if(res.status===403){location.replace('/admin/login');return}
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
 setTimeout(updateLive,10000)
 }
 setTimeout(updateLive,10000)
}
if(select('#previewTheme')){
 const preview=select('#previewTheme'),form=preview.closest('form')
 function paint(){
 const scheme={stream:'#006d69',journal:'#334a86',forest:'#216042',sunset:'#994022'}
 const color=form.elements.custom.checked?form.elements.accent.value:scheme[form.elements.theme.value]
 preview.style.background='linear-gradient(115deg,#0b1c2a 15%,'+color+')';preview.querySelector('small').style.textShadow='0 1px 3px #142332'
 preview.querySelector('small').textContent=form.elements.theme.selectedOptions[0].textContent+' · '+color
 }
 form.oninput=paint;paint()
}

const batch=select('#bulkForm')
if(batch){
 const boxes=[...batch.querySelectorAll('[name=ids]')]
 function refreshBatch(){select('#selectedCount').textContent=boxes.filter(x=>x.checked).length}
 batch.onchange=refreshBatch
 select('#bulkQuery').oninput=e=>{for(const box of boxes)box.parentNode.hidden=!box.parentNode.textContent.toLowerCase().includes(e.target.value.trim().toLowerCase())}
 select('#bulkAll').onclick=()=>{for(const box of boxes)if(!box.parentNode.hidden)box.checked=true;refreshBatch()}
 select('#bulkClear').onclick=()=>{for(const box of boxes)box.checked=false;refreshBatch()}
 batch.onsubmit=()=>confirm('对已选的 '+select('#selectedCount').textContent+' 项执行'+batch.elements.mode.selectedOptions[0].textContent+'？包含已选但被筛选隐藏的项目。')
}

for(const btn of document.querySelectorAll('[data-mark]')){
 btn.onclick=()=>{
 const text=select('#writer'),m=btn.dataset.mark
 let start=text.selectionStart,end=text.selectionEnd
 const bold=m==='**'
 if(!bold)start=text.value.slice(0,start).lastIndexOf('\n')+1
 const value=text.value.slice(start,end)||btn.textContent
 text.setRangeText(bold?'**'+value+'**':value.split('\n').map(s=>m+s).join('\n'),start,end,'select')
 text.focus()
 }
}
