const search=document.querySelector('#search'),filters=document.querySelectorAll('.filters button')
if(search){
 let selected='全部'
 function filter(){
 let count=0
 for(const card of document.querySelectorAll('.card')){
 const match=selected==='全部'||card.dataset.group===selected||(selected==='会员专享'&&card.dataset.vip==='true')
 card.hidden=!(match&&card.textContent.toLowerCase().includes(search.value.trim().toLowerCase()))
 if(!card.hidden)count++
 }
 document.querySelector('#empty').hidden=count!==0
 }
 filters.forEach(button=>button.onclick=()=>{selected=button.textContent;filters.forEach(b=>b.setAttribute('aria-pressed',b===button));filter()})
 search.oninput=filter
}
document.querySelector('#debug')?.addEventListener('submit',async e=>{
 e.preventDefault()
 const form=e.target,out=form.nextElementSibling
 out.textContent='请求中…'
 try{const res=await fetch(form.action+'?'+new URLSearchParams(new FormData(form)))
 const {code,data}=await res.json()
 out.textContent=code+' · '+(typeof data==='string'?data:JSON.stringify(data,null,2))
 }catch{out.textContent='请求失败，请稍后重试'}
})
