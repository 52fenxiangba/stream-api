const scope=document.body.dataset.user?'member:'+document.body.dataset.user+':':''
const docID=document.body.dataset.doc
function loadLocal(key,fallback){try{return JSON.parse(localStorage.getItem(scope+key))??fallback}catch{return fallback}}
function saveLocal(key,value){try{localStorage.setItem(scope+key,JSON.stringify(value))}catch{}}
let recent=loadLocal('recent',[])
if(!Array.isArray(recent))recent=[]
if(docID)saveLocal('recent',[docID,...recent.filter(id=>id!==docID)].slice(0,24))
const search=document.querySelector('#search'),filters=document.querySelectorAll('.filters button:not(#forget)')
if(search){
 const params=new URLSearchParams(location.search);let selected=params.get('group')||'全部';search.value=params.get('q')||'';const random=document.querySelector('#random')
 const folder=document.querySelector('#folder'),folders=document.querySelector('#folders')
 const groups=Object.assign(Object.create(null),loadLocal('groups',{}))
 const rebuild=()=>{
  folder.length=1
  for(const name of new Set([...document.querySelectorAll('.star[aria-pressed=true]')].map(b=>groups[b.dataset.id]||'默认收藏')))folder.add(new Option(name,name))
 }
 let recentOrder=false
 const forget=document.querySelector('#forget')
 forget.onclick=()=>{recent=[];saveLocal('recent',recent);filter()}
 function filter(){
 forget.hidden=selected!=='最近访问'||!recent.length
 folders.hidden=selected!=='已收藏'

 let count=0
 for(const card of document.querySelectorAll('.card')){
 const tile=card.closest('.tile'),star=tile.querySelector('.star')
 const match=selected==='全部'||(selected==='免费'&&card.dataset.vip==='false'&&card.dataset.fee==='0'||selected==='按次付费'&&Number(card.dataset.fee)>0)||card.dataset.group===selected||(selected==='会员专享'&&card.dataset.vip==='true')||(selected==='最近访问'&&recent.includes(star.dataset.id))||(selected==='已收藏'&&star.getAttribute('aria-pressed')==='true'&&(!folder.value||(groups[star.dataset.id]||'默认收藏')===folder.value))
 tile.hidden=!(match&&card.textContent.toLowerCase().includes(search.value.trim().toLowerCase()))
 if(!tile.hidden)count++
 }
 document.querySelector('#empty').hidden=count!==0
 document.querySelector('#matches').textContent='共 '+count+' 项'
 random.disabled=count===0
 const url=new URL(location)
 if(selected==='全部')url.searchParams.delete('group');else url.searchParams.set('group',selected)
 if(search.value.trim())url.searchParams.set('q',search.value.trim());else url.searchParams.delete('q')
 history.replaceState(null,'',url)
 if(selected==='最近访问')lib.append(...tiles.filter(t=>!t.hidden).sort((a,b)=>recent.indexOf(a.querySelector('.star').dataset.id)-recent.indexOf(b.querySelector('.star').dataset.id)))
 else if(recentOrder)sortTiles()
 recentOrder=selected==='最近访问'
 }
 filters.forEach(button=>button.onclick=()=>{selected=button.textContent;filters.forEach(b=>b.setAttribute('aria-pressed',b===button));filter()})
 search.oninput=filter
 const lib=document.querySelector('#library'),tiles=[...lib.children]
 const ordering=document.querySelector('#sort');ordering.onchange=sortTiles
 function sortTiles(){
 const copy=tiles.slice()
 if(ordering.selectedIndex===1)copy.sort((a,b)=>b.dataset.calls-a.dataset.calls)
 if(ordering.selectedIndex===2)copy.sort((a,b)=>b.dataset.seq-a.dataset.seq)
 lib.append(...copy)
 }
 for(const b of lib.querySelectorAll('.star')){
 const key=scope+'star:'+b.dataset.id
 function mark(on){b.setAttribute('aria-pressed',on);b.textContent=on?'★':'☆'}
 const modal=document.getElementById('favoriteDialog')
 if(modal){
 mark(b.getAttribute('aria-pressed')==='true')
 b.onclick=()=>{modal.querySelector('input[name=id]').value=b.dataset.id;modal.querySelector('h2').textContent=(b.textContent==='☆'?'收藏到账号 · ':'取消账号收藏 · ')+b.dataset.id;modal.showModal()}
 continue
 }
 try{mark(localStorage.getItem(key)==='1')}catch{mark(false)}
 b.onclick=()=>{const on=b.textContent==='☆';mark(on);try{localStorage.setItem(key,on?'1':'0')}catch{}const prev=folder.value;rebuild();folder.value=prev;if(folder.selectedIndex<0)folder.selectedIndex=0;filter()}
 }
 rebuild()
 folder.onchange=filter
 document.querySelector('#assign').onclick=()=>{
 const visible=tiles.filter(t=>!t.hidden)
 if(!visible.length){alert('请先收藏接口，或调整搜索条件');return}
 const name=prompt('将当前显示的 '+visible.length+' 项移入哪个收藏夹？可以先通过搜索缩小范围。')
 if(!name?.trim())return
 const label=name.trim().slice(0,20)
 for(const t of visible)groups[t.querySelector('.star').dataset.id]=label
 saveLocal('groups',groups);rebuild();folder.value=label;filter()
 }
 random.onclick=()=>{
 const choices=tiles.filter(t=>!t.hidden)
 if(choices.length)location.assign(choices[Math.floor(Math.random()*choices.length)].querySelector('a').href)
 }
 if(![...filters].some(b=>b.textContent===selected))selected='全部'
 filters.forEach(b=>b.setAttribute('aria-pressed',b.textContent===selected))
 filter()
}
for(const btn of document.querySelectorAll('[data-copy]'))btn.onclick=async()=>{
 const el=document.getElementById(btn.dataset.copy),initial=btn.textContent
 try{await navigator.clipboard.writeText(el.copyText??el.textContent);btn.textContent='已复制'}catch{const range=document.createRange();range.selectNodeContents(el);getSelection().removeAllRanges();getSelection().addRange(range);btn.textContent='已选中，请手动复制'}
 setTimeout(()=>btn.textContent=initial,1600)
}
document.querySelector('#debug')?.addEventListener('submit',async e=>{
 e.preventDefault()
 const form=e.target,out=document.querySelector('pre[aria-live]'),img=document.querySelector('#preview'),button=form.querySelector('button')
 const paid=Number(form.dataset.fee)>0;if(paid&&!confirm('成功后将扣除 1 次已购额度，继续吗？'))return;const headers=paid?{'X-Use-Pack':'1'}:{}
 const copy=document.querySelector('[data-copy="result"]');copy.hidden=true;button.disabled=true;img.hidden=true;out.textContent='请求中…'
 const start=performance.now(),fd=new FormData(form)
 try{
 const post=document.querySelector('#method')?.selectedIndex===1,file=fd.has('file')
 const res=await fetch(form.action+(post||file?'':'?'+new URLSearchParams(fd)),file?{method:'POST',headers,body:fd}:post?{method:'POST',headers:{...headers,'Content-Type':'application/json'},body:JSON.stringify({q:fd.get('q')})}:{headers})
 const {code,data}=await res.json()
 const image=typeof data==='string'&&/^data:image\/(png|jpeg);base64,/.test(data)
 if(image){img.src=data;img.hidden=false}else{out.copyText=JSON.stringify({code,data},null,2);copy.hidden=false}
 out.textContent=code+' · '+Math.round(performance.now()-start)+' ms\n'+(image?'长按或右键保存图片':typeof data==='string'?data:JSON.stringify(data,null,2))
 }catch{out.textContent='请求失败，请稍后重试'}finally{button.disabled=false}
})
const dialog=document.querySelector('dialog:not(#favoriteDialog)')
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
 if(value)for(const el of document.querySelectorAll('.verifySteps input[name="'+field+'"],#email input[name="'+field+'"],#email + article input[name="'+field+'"]'))el.value=value
 }catch{}
 }
 }
}
