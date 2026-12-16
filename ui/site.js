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
  for(const name of new Set(tiles.map(t=>t.querySelector(".star")).filter(b=>b.getAttribute("aria-pressed")==="true").map(b=>groups[b.dataset.id]||'默认收藏')))folder.add(new Option(name,name))
 }
 const more=document.querySelector('#more')
 let batch=[],cursor=0
 function reveal(){
 const end=Math.min(cursor+36,batch.length)
 if(cursor>=end){more.hidden=true;return}
 const chunk=document.createElement('div')
 chunk.className='page-chunk'
 for(;cursor<end;cursor++){batch[cursor].hidden=false;chunk.append(batch[cursor])}
 lib.append(chunk)
 more.hidden=cursor>=batch.length
 }
 function paginate(){
 batch=ordered.filter(t=>t.dataset.match==='1')
 const suggestions=document.querySelector('#suggestions')
 suggestions.replaceChildren()
 suggestions.hidden=!search.value.trim()
 if(!suggestions.hidden){
 const query=search.value.trim().toLowerCase()
 const score=t=>{
 const names=index.get(t.querySelector('.card')).names
 return names.includes(query)?0:names.some(n=>n.startsWith(query))?1:2
 }
 const best=batch.map(tile=>({tile,rank:score(tile)})).sort((a,b)=>a.rank-b.rank)
 for(const {tile:t} of best.slice(0,4)){
 const link=document.createElement('a')
 link.href=t.querySelector('.card').href
 link.textContent=t.querySelector('h2').firstChild.textContent.trim()
 suggestions.append(link)
 }
 if(!batch.length){
 const letters=new Set(query.slice(0,64))
 const ranked=cards.map(card=>{
 let rank=matchesCard(card,query)?3:0
 for(const name of index.get(card).names){
 if(name.length<2)continue
 const shared=[...letters].filter(x=>name.includes(x)).length
 rank=Math.max(rank,2*shared/(letters.size+new Set(name).size))
 }
 return {card,rank,calls:Number(card.closest('.tile').dataset.calls)}
 }).sort((a,b)=>b.rank-a.rank||b.calls-a.calls)
 const related=ranked.filter(x=>x.rank>=.45)
 suggestions.textContent=related.length?'试试这些相关接口':'试试站内热门接口'
 for(const {card} of (related.length?related:ranked.sort((a,b)=>b.calls-a.calls)).slice(0,4)){
 const link=document.createElement('a')
 link.href=card.href
 link.textContent=card.querySelector('h2').firstChild.textContent.trim()
 suggestions.append(link)
 }
 }
 }
 lib.replaceChildren()

 for(const t of batch)t.hidden=true
 cursor=0;reveal()
 }
 more.onclick=reveal
 if('IntersectionObserver' in window)new IntersectionObserver(entries=>{if(entries.some(e=>e.isIntersecting))reveal()},{rootMargin:'320px'}).observe(more)
 document.addEventListener('keydown',e=>{if(e.key==='/'&&!e.ctrlKey&&!e.metaKey&&!e.target.matches('input,textarea,select')){e.preventDefault();search.focus()}})
 let recentOrder=false
 const forget=document.querySelector('#forget')
 forget.onclick=()=>{document.querySelector("#personal")?.remove();recent=[];saveLocal('recent',recent);filter()}
 function filter(){
 forget.hidden=selected!=='最近访问'||!recent.length
 folders.hidden=selected!=='已收藏'

 let count=0
 const terms=search.value.toLowerCase().trim().split(/\s+/)
 for(const card of cards){
 const tile=card.closest('.tile'),star=tile.querySelector('.star')
 const match=selected==='全部'||(selected==='免费'&&card.dataset.vip==='false'&&card.dataset.fee==='0'||selected==='按次付费'&&Number(card.dataset.fee)>0)||card.dataset.group===selected||(selected==='会员专享'&&card.dataset.vip==='true')||(selected==='最近访问'&&recent.includes(star.dataset.id))||(selected==='已收藏'&&star.getAttribute('aria-pressed')==='true'&&(!folder.value||(groups[star.dataset.id]||'默认收藏')===folder.value))
 tile.hidden=!(match&&terms.every(term=>matchesCard(card,term)))
 tile.dataset.match=tile.hidden?"0":"1";if(!tile.hidden)count++
 }
 document.querySelector('#empty').hidden=count!==0
 document.querySelector('#matches').textContent='共 '+count+' 项'
 random.disabled=count===0
 const url=new URL(location)
 if(selected==='全部')url.searchParams.delete('group');else url.searchParams.set('group',selected)
 if(search.value.trim())url.searchParams.set('q',search.value.trim());else url.searchParams.delete('q')
 history.replaceState(null,'',url)
 if(selected==='最近访问')ordered=tiles.slice().sort((a,b)=>recent.indexOf(a.querySelector('.star').dataset.id)-recent.indexOf(b.querySelector('.star').dataset.id))
 else if(recentOrder)sortTiles()
 paginate();recentOrder=selected==='最近访问'
 }
 filters.forEach(button=>button.onclick=()=>{selected=button.textContent;filters.forEach(b=>b.setAttribute('aria-pressed',b===button));filter()})
 search.oninput=filter
 const recorded=new Set()
 document.addEventListener('click',event=>{
 const link=event.target.closest('#suggestions a, #library .card')
 if(!link||!search.value.trim())return
 const id=link.pathname.split('/').pop()
 if(!id||recorded.has(id))return
 recorded.add(id)
 const card=cards.find(c=>c.dataset.api===id)
 if(!card)return
 const term=[card.dataset.api,card.querySelector('h2').firstChild.textContent.trim(),card.dataset.group,...card.dataset.alias.split(/\s+/).filter(Boolean)].findIndex(s=>s.toLowerCase()===search.value.trim().toLowerCase())
 fetch('/search-hit/'+id,{method:'POST',headers:{'X-Search':'result','X-Term':String(term)},keepalive:true,referrerPolicy:'no-referrer'}).catch(()=>{})
 })
 search.addEventListener('keydown',e=>{
 if(e.key==='Enter'&&!e.isComposing&&search.value.trim())document.querySelector('#suggestions a')?.click()
 })
 const lib=document.querySelector('#library'),tiles=[...lib.children]
 lib.classList.add('paged')
 const cards=tiles.map(t=>t.querySelector('.card'))
 const index=new Map(cards.map(c=>[c,{text:c.textContent.toLowerCase(),names:[c.dataset.api,c.querySelector('h2').firstChild.textContent.trim().toLowerCase(),...c.dataset.alias.split(' ')]}]))
 function matchesCard(card,term){
 const {text,names}=index.get(card)
 if(text.includes(term)||names.some(n=>n.includes(term)))return true
 if(term.length<2||term.length>48)return false
 return names.some(n=>{
 let cursor=0
 for(const letter of term){const at=n.indexOf(letter,cursor);if(at<0||cursor&&at-cursor>3)return false;cursor=at+1}
 return true
 })
 }
 let ordered=tiles
 const interests=new Map()
 for(const t of tiles){if(recent.includes(t.querySelector('.star').dataset.id)){const g=t.querySelector('.card').dataset.group;interests.set(g,(interests.get(g)||0)+1)}}
 if(interests.size){
 const list=document.createElement('div');list.id='personal';list.className='quick'
 const label=document.createElement('strong');label.textContent='根据最近访问';list.append(label)
 for(const t of tiles.filter(t=>interests.has(t.querySelector('.card').dataset.group)&&!recent.includes(t.querySelector('.star').dataset.id)).sort((a,b)=>interests.get(b.querySelector('.card').dataset.group)-interests.get(a.querySelector('.card').dataset.group)||b.dataset.calls-a.dataset.calls).slice(0,4)){
 const link=document.createElement('a');link.href=t.querySelector('a').href;link.textContent=t.querySelector('h2').firstChild.textContent;list.append(link)
 }
 if(list.children.length>1)document.querySelector('.explore').append(list)
 }
 const top=tiles.slice().sort((a,b)=>b.dataset.calls-a.dataset.calls).slice(0,6)
 for(const t of top){const trend=t.querySelector('[data-trend]');if(trend)trend.hidden=false}
 for(const t of tiles){t.style.setProperty('--tile-hue',String((Number(t.dataset.seq)*137+160)%360))}
 const ordering=document.querySelector('#sort');ordering.onchange=()=>{sortTiles();paginate()}
 function sortTiles(){
 const copy=tiles.slice()
 if(ordering.selectedIndex===1)copy.sort((a,b)=>b.dataset.calls-a.dataset.calls)
 if(ordering.selectedIndex===2)copy.sort((a,b)=>b.dataset.seq-a.dataset.seq)
 ordered=copy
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
 const visible=batch
 if(!visible.length){alert('请先收藏接口，或调整搜索条件');return}
 const name=prompt('将当前显示的 '+visible.length+' 项移入哪个收藏夹？可以先通过搜索缩小范围。')
 if(!name?.trim())return
 const label=name.trim().slice(0,20)
 for(const t of visible)groups[t.querySelector('.star').dataset.id]=label
 saveLocal('groups',groups);rebuild();folder.value=label;filter()
 }
 random.onclick=()=>{
 const choices=batch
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
document.querySelector('#debug')?.addEventListener('reset',()=>{
 const out=document.querySelector('#result')
 out.textContent=''
 delete out.copyText
 document.querySelector('#preview').hidden=true
 document.querySelector('[data-copy="result"]').hidden=true
 })
document.querySelector('#debug')?.addEventListener('submit',async e=>{
 e.preventDefault()
 const form=e.target,out=document.querySelector('pre[aria-live]'),img=document.querySelector('#preview'),button=form.querySelector('button')
 const paid=Number(form.dataset.fee)>0;if(paid&&!confirm('成功后将扣除 1 次已购额度，继续吗？'))return;const headers=paid?{'X-Use-Pack':'1'}:{}
 const copy=document.querySelector('[data-copy="result"]');copy.hidden=true;button.disabled=true;form.querySelector('button[type=reset]').disabled=true;img.hidden=true;out.textContent='请求中…'
 const start=performance.now(),fd=new FormData(form)
 const remember=document.querySelector('#keep-q').checked,epoch=traceEpoch
 const method=document.querySelector('#method')?.selectedIndex===1?'POST JSON':fd.has('file')?'POST 文件':'GET'
 let status='请求失败'
 try{
 const post=document.querySelector('#method')?.selectedIndex===1,file=fd.has('file')
 const res=await fetch(form.action+(post||file?'':'?'+new URLSearchParams(fd)),file?{method:'POST',headers,body:fd}:post?{method:'POST',headers:{...headers,'Content-Type':'application/json'},body:JSON.stringify({q:fd.get('q')})}:{headers})
 const {code,data}=await res.json();status=String(code)
 const image=typeof data==='string'&&/^data:image\/(png|jpeg);base64,/.test(data)
 if(image){img.src=data;img.hidden=false}else{out.copyText=JSON.stringify({code,data},null,2);copy.hidden=false}
 out.textContent=code+' · '+Math.round(performance.now()-start)+' ms\n'+(image?'长按或右键保存图片':typeof data==='string'?data:JSON.stringify(data,null,2))
 }catch{out.textContent='请求失败，请稍后重试'}finally{button.disabled=false;form.querySelector('button[type=reset]').disabled=false
 if(epoch===traceEpoch)addTrace(method,status,Math.round(performance.now()-start),remember&&document.querySelector('#keep-q').checked?fd.get('q'):null)
 }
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

const tone=document.querySelector('#tone')
function setTone(mode){
 document.body.dataset.tone=mode
 if(tone)tone.textContent=mode==='dark'?'深色':mode==='light'?'浅色':'自动'
}
setTone(loadLocal('tone','auto'))
if(tone)tone.onclick=()=>{const next={auto:'light',light:'dark',dark:'auto'}[document.body.dataset.tone]||'auto';setTone(next);saveLocal('tone',next)}

let traceEpoch=0
const traceBox=document.querySelector('#traces')
function addTrace(method,status,elapsed,q){
 const list=traceBox.querySelector('ol'),line=document.createElement('li')
 const summary=document.createElement('span')
 summary.textContent=new Date().toLocaleTimeString('zh-CN')+' · '+method+' · '+status+' · '+elapsed+' ms'
 line.append(summary)
 if(q!==null){
 const restore=document.createElement('button')
 restore.type='button';restore.textContent='回填'
 restore.onclick=()=>{
 const field=document.querySelector('#debug textarea')
 field.value=q
 const choice=document.querySelector('#method')
 if(choice)choice.selectedIndex=method==='GET'?0:1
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
 topicQuery.oninput=()=>{
  const term=topicQuery.value.trim().toLowerCase()
  let count=0
  for(const row of rows){
   row.hidden=!row.textContent.toLowerCase().includes(term)
   if(!row.hidden)count++
  }
  document.querySelector('#topic-count').textContent=count?'共 '+count+' 项':'未找到接口，试试其他关键词'
 }
}
