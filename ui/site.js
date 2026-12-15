const search=document.querySelector('#search'),filters=document.querySelectorAll('.filters button')
if(search){
 let selected='全部'
 function filter(){
 let count=0
 for(const card of document.querySelectorAll('.card')){
 const tile=card.closest('.tile'),star=tile.querySelector('.star')
 const match=selected==='全部'||card.dataset.group===selected||(selected==='会员专享'&&card.dataset.vip==='true')||(selected==='已收藏'&&star.getAttribute('aria-pressed')==='true')
 tile.hidden=!(match&&card.textContent.toLowerCase().includes(search.value.trim().toLowerCase()))
 if(!tile.hidden)count++
 }
 document.querySelector('#empty').hidden=count!==0
 }
 filters.forEach(button=>button.onclick=()=>{selected=button.textContent;filters.forEach(b=>b.setAttribute('aria-pressed',b===button));filter()})
 search.oninput=filter
 const lib=document.querySelector('#library'),tiles=[...lib.children]
 document.querySelector('#sort').onchange=e=>{
 const copy=tiles.slice()
 if(e.target.selectedIndex===1)copy.sort((a,b)=>b.dataset.calls-a.dataset.calls)
 if(e.target.selectedIndex===2)copy.sort((a,b)=>b.dataset.seq-a.dataset.seq)
 lib.append(...copy)
 }
 for(const b of lib.querySelectorAll('.star')){
 const key='star:'+b.dataset.id
 function mark(on){b.setAttribute('aria-pressed',on);b.textContent=on?'★':'☆'}
 try{mark(localStorage.getItem(key)==='1')}catch{mark(false)}
 b.onclick=()=>{const on=b.textContent==='☆';mark(on);try{localStorage.setItem(key,on?'1':'0')}catch{}filter()}
 }
}
document.querySelector('#debug')?.addEventListener('submit',async e=>{
 e.preventDefault()
 const form=e.target,out=document.querySelector('pre[aria-live]'),img=document.querySelector('#preview'),button=form.querySelector('button')
 button.disabled=true;img.hidden=true;out.textContent='请求中…'
 const start=performance.now(),fd=new FormData(form)
 try{
 const post=document.querySelector('#method')?.selectedIndex===1,file=fd.has('file')
 const res=await fetch(form.action+(post||file?'':'?'+new URLSearchParams(fd)),file?{method:'POST',body:fd}:post?{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({q:fd.get('q')})}:{})
 const {code,data}=await res.json()
 const image=typeof data==='string'&&/^data:image\/(png|jpeg);base64,/.test(data)
 if(image){img.src=data;img.hidden=false}
 out.textContent=code+' · '+Math.round(performance.now()-start)+' ms\n'+(image?'长按或右键保存图片':typeof data==='string'?data:JSON.stringify(data,null,2))
 }catch{out.textContent='请求失败，请稍后重试'}finally{button.disabled=false}
})
const dialog=document.querySelector('dialog')
if(dialog&&sessionStorage.getItem('notice')!==dialog.textContent){dialog.showModal();sessionStorage.setItem('notice',dialog.textContent)}

document.querySelector("#filterUsers")?.addEventListener("input",e=>{for(const u of document.querySelectorAll("#users details"))u.hidden=!u.querySelector("summary").textContent.includes(e.target.value)})

document.querySelector('#filterAPI')?.addEventListener('input',e=>{
 for(const a of document.querySelectorAll('#adminAPIs article')){
 a.hidden=![...a.querySelectorAll('h2,small,p')].some(x=>x.textContent.toLowerCase().includes(e.target.value.trim().toLowerCase()))
 }
})
