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
