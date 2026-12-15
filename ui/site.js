document.querySelector('#debug')?.addEventListener('submit',async e=>{
 e.preventDefault()
 const form=e.target,out=document.querySelector('pre')
 out.textContent='请求中…'
 try{const res=await fetch(form.action+'?'+new URLSearchParams(new FormData(form)))
 const {code,data}=await res.json()
 out.textContent=code+' · '+(typeof data==='string'?data:JSON.stringify(data,null,2))
 }catch{out.textContent='请求失败，请稍后重试'}
})
