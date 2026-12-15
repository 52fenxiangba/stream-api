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
