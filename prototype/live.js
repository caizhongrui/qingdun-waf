// The offline entry point is replaced by this adapter in the embedded application.
// Keep the same controls, dialogs, rule catalog, drafts and layout as index.html.
let state={options:{HTTPS:443,Proxy:9080},stats:[],perf:[]},csrf='',working=false,checkedSite=null
let accountState={passwordSet:false,canReset:false}
const endpoint='/api/v1/'
// getRandomValues also works when a remote console is reached over HTTP.
const commandID=()=>Array.from(crypto.getRandomValues(new Uint8Array(16)),b=>b.toString(16).padStart(2,'0')).join('')
async function request(path,data,method=data?'POST':'GET',headers={}){
 const response=await fetch(endpoint+path,{method,headers:{'Content-Type':'application/json','X-CSRF-Token':csrf,
  ...(data?{'Idempotency-Key':commandID()}:{}),...headers},body:data?JSON.stringify(data):undefined})
 if(response.status===401){location.reload();throw Error('登录已过期')}
 const json=await response.json()
 if(!response.ok)throw Object.assign(Error(json.error||'操作失败'),{field:json.field,site:json.site,status:response.status,backups:json.backups})
 if(response.status===202)throw Error('配置已提交，正在确认是否生效。请刷新查看当前版本。')
 return json
}
function warn(message){
 const target=$('#sheet[open] .formError')||$('#main .formError')
 if(target)fail(message)
 else panel('操作未完成',note(esc(message),'warn'),btn('close','知道了'))
}
async function task(f){
 if(working)return
 working=true
 const buttons=$$('#sheet button:not(:disabled)')
 buttons.forEach(b=>b.disabled=true)
 const submit=$('#sheet .sheetFoot .primary')
 const text=submit?.innerHTML
 if(submit)submit.textContent='正在处理…'
 try{await f()}catch(e){if(e.field&&document.getElementById(e.field))fail(e.message,e.field);else warn(e.message)}finally{
  buttons.forEach(b=>b.disabled=false)
  if(submit)submit.innerHTML=text
  working=false
 }
}
function realCount(id,j,offset=0){
 const end=Date.now()-offset*hours[range]*hour,from=end-hours[range]*hour
 return state.stats.reduce((n,t)=>n+(t.Site===id&&t.Time>=from&&t.Time<end?t.Counts[j]:0),0)
}
function realGrowth(j){
 const n=selected().reduce((v,s)=>v+realCount(s.id,j,1),0)
 return n?(total(j)-n)*100/n:0
}
function trend(j,offset){
 const out=Array(49).fill(0),span=hours[range]*hour,end=Date.now()-span*offset
 for(const t of state.stats)if((!siteId||siteId===t.Site)&&t.Time>=end-span&&t.Time<end)out[Math.round(48*(1-(end-t.Time)/span))]+=t.Counts[j]
 return out
}
function distributionData(){
 const mix=[0,0,0,0,0],rows=filtered(true).filter(e=>e.action==='block')
 for(const e of rows){const i=reasons.indexOf(e.kind);mix[i<0?4:i]++}
 return mix.map(n=>rows.length?Math.round(100*n/rows.length):0)
}
const manual={open:'待复核',needs_sample:'待补充材料',false_positive:'确认误报',upheld:'保留原判'}
engineLinkLabel='详情'
eventSearchHint='来源标识、编号或路径'
versionNumbers=()=>[state.targetRev,rev,state.stableRev]
const labels={nginx_allow:'检测通过，交给原代理处理',app_paused:'Docker 应用已暂停访问',host:'访问域名格式有误',method:'不支持的请求方法',cancel:'请求已取消',crs:'内置规则',custom:'自定义规则',ip_ban:'IP 封禁',rate:'访问限流',cc:'高频访问防护（CC）',rule_block:'触发拦截规则',input:'请求内容不符合要求',origin:'后端返回响应',ingress:'代理信息校验失败',path:'请求路径格式有误',query:'查询参数格式有误',unknown_site:'站点或接入方式不匹配',capacity:'处理能力已达上限',inspection:'检测异常',bad_gateway:'连接后端失败',timeout:'后端响应超时'}
const siteFor=(id,version)=>versions.find(v=>v.n===version)?.list.find(s=>s.id===id)||siteOf(id)
const pathFor=(id,version,route)=>siteFor(id,version)?.routes.find(r=>r.routeId===route)?.path||(route==='default'?'全站默认设置':'未匹配')
function caseEvent(c){
 const e=eventOf(c['event'])
 return {...e,rule:c.rule,field:c.field,registered:!!c.field}
}
function eventRow(d){
 const target=d.findings?.find(f=>f.rule),rule=target?.rule||''
 const action=d.reason==='app_paused'?'paused':d.reason==='ip_ban'?'ipBlock':d.action==='limit'?'rate':d.action==='block'?'block':d.action==='cancel'?'cancel':d.action==='error'?'failed':d.action!=='forward'?'reject':d.advice==='deny'?'would':d.reason==='nginx_allow'?'checked':d.origin>=400?'origin':d.local?'error':'pass'
 const kind=groupFor(rule)?.name||(rule?'自定义规则':labels[d.findings?.[0]?.code]||labels[d.reason]||'其他')
 return {...d,raw:d,field:target?.field||'',registered:!!target?.field,ip:d.client?'标识 '+d.client:'',action,rule,kind,host:siteFor(d.site,d.rev)?.host||'未匹配',
  path:pathFor(d.site,d.rev,d.route),code:d.reason==='nginx_allow'?'—':d.sent||'—',version:d.rev}
}
actions.checked=['检测通过','green']
actions.paused=['应用已暂停','amber']
actions.reject=['WAF 拒绝','red']
actions.error=['转发失败','red']
actions.cancel=['请求已取消','']
actions.failed=['处理失败','red']
function doc(list=sites){
 return {sites:list.map(({stats,copyRules,...s})=>({...s,routes:s.routes.map(({routeId,...r})=>r)})),plans:publishedPlans}
}
function refill(s,resetDrafts=false){
 state=s
 dockerAccess=s.dockerAccess||Object.create(null)
 rev=s.runningRev;epoch=s.authEpoch;os=s.os==='windows'?'Windows':'Linux'
 const dirty=resetDrafts?[]:plans.filter(p=>isDirty(p))
 sites=copy(s.document.sites)
 publishedPlans=copy(s.document.plans)
 plans=copy([...dirty,...publishedPlans.filter(p=>!dirty.some(d=>d.id===p.id))])
 if(!getPlan())planId=plans[0]?.id||''
 const maxId=(list,min)=>Math.max(min,...list.map(p=>parseInt(p.id.slice(1),10)||0))
 seq=maxId(sites,0);planSeq=maxId(plans,0);ruleSeq=maxId(plans.flatMap(p=>p.rules),100)
 versions=s.history.map(v=>({...v,list:v.doc.sites,policies:v.doc.plans,ids:v.ids||[],components:copy(updateNode().pair)}))
 for(const st of [...sites,...versions.flatMap(v=>v.list)]){
  st.stats=[0,1,2,3].map(j=>realCount(st.id,j))
  st.routes.forEach(r=>r.routeId=s.routeIDs[r.path])
 }
 ipBans=s.bans
 grants=s.grants.map(g=>({
  id:g.ID,site:g.Site,host:g.Host,type:g.Kind==='observation'?'临时观察':'字段例外',caseId:g.Case,reason:g.Reason,owner:g.Owner,method:g.Method,rule:g.Rule,path:g.Path,field:g.Field,
  start:g.Start,until:g.Until,included:g.Included,revoked:g.Revoked,key:keyOf({site:g.Site,path:g.Path,method:g.Method,field:g.Field,rule:g.Rule})
 }))
 events=s.events.map(eventRow)
 cases=s.cases.map(c=>({...c,status:manual[c.status]}))
 for(const c of cases)if(!events.some(e=>e.id===c.event))events.push({...eventRow({...c,id:c.event,rev:c.version,findings:[{rule:c.rule}]}),archived:true})
 if(siteId&&!siteOf(siteId))siteId=''
 if(page==='policy'&&!siteId)page='sites'
}
async function refreshData(clear=false){
 const result=await request('status')
 refill(result,clear)
}
function change(label,reason,list=sites,acknowledge=false){
 return {document:doc(list),baseRev:rev,authEpoch:epoch,label,reason,acknowledge}
}
async function publish(payload,dest,scope,preflight,message){
 const check=preflight||await request('checks',payload)
 const result=await request(payload.sourceRev?'rollbacks':'releases',{...payload,checkHash:check.checkHash})
 await refreshData()
 sheet.close()
 if(dest===page&&scope===siteId){const top=scrollY;render();scrollTo(0,top)}
 else go(dest,scope)
 toast(message||'R'+result.rev+' 已确认生效')
}
handlers.commit=()=>task(async()=>{
 if(!pending)return
 const {label,apply,dest,scope,opts}=pending,memo=opts.ask?val('reason'):opts.memo
 if(!memo)return fail('请填写变更原因。','reason')
 const ack=$('#ack')
 if(ack&&!ack.checked)return fail(opts.ackMessage||'请完成拦截前的业务确认。','ack')
 if(pending.opts.grant){
  const payload=change(label,memo)
  payload.proposal=pending.opts.grant
  await publish(payload,dest,scope)
  pending=null;return
 }
 const history=label.match(/^回滚至 R(\d+)/)
 // The prototype's closure assembles a candidate. A failed server check never
 // becomes the running revision. Restore the prior document before reporting it.
 const before=copy({sites,plans,publishedPlans,planId,planSeq,ruleSeq})
 const edits=[siteDrafts,builtinEdits,siteEdits].map(m=>new Map(m))
 try{
  apply(memo)
  const payload=change(label,memo,sites,!!ack?.checked||!!history)
  if(history){payload.sourceRev=+history[1];payload.authEpoch=state.authEpoch}
  await publish(payload,dest,scope)
  pending=null
 }catch(e){
  ;({sites,plans,publishedPlans,planId,planSeq,ruleSeq}=before)
  ;[siteDrafts,builtinEdits,siteEdits].forEach((m,i)=>{m.clear();edits[i].forEach((v,k)=>m.set(k,v))})
  pending=null
  sheet.close();render()
  throw e
 }
})
dockerAvailable=()=>!!state.options.Docker
handlers.confirmTraffic=id=>task(async()=>{
 const name=dockerName(siteOf(id)),old=appState(name)
 const next=await request('docker-access',{service:name,baseRev:rev,revision:old.revision,paused:!old.paused},'PUT')
 appTrafficSaved(name,next)
})
sitePorts=()=>[state.options.HTTPS,state.options.Proxy,state.options.Admin]
const baseWizard=wizardStep
wizardStep=k=>{
 baseWizard(k)
 if(k===2&&wizard.entry==='direct'){
  $('#cert').closest('label').outerHTML=field('HTTPS 证书',input('serverCrt','','type="file" accept=".crt,.pem"'),'上传与访问域名匹配的 PEM 证书链。')+
   field('证书私钥',input('serverKey','','type="file" accept=".key,.pem"'),'选择与上面证书配套的 PEM 私钥文件，仅保存在服务器受限目录。')+input('cert',wizard.cert||'','type="hidden"')
 }
}
handlers.add=()=>{wizardNginxEnv=state.dockerLinked?'docker':'';wizardContainer=null;wizard=baseSite('s'+(seq+1),'','普通网站','nginx','');wizard.docker=dockerAvailable();wizardStep(1)}
async function uploadPair(host,certInput,keyInput){
 const crt=document.getElementById(certInput).files[0],key=document.getElementById(keyInput).files[0]
 try{
  return await request('certificates',{host,cert:await crt.text(),key:await key.text()})
 }catch(e){
  if(e.status===422){
   const errors={[certInput]:e.message}
   if(e.message.includes('私钥'))errors[keyInput]='请检查私钥格式，并确认它与上方证书配套。'
   showIssues(errors)
   return null
  }
  throw e
 }
}
function pairIssues(crtId,keyId,existing=false){
 const crt=document.getElementById(crtId).files[0],key=document.getElementById(keyId).files[0]
 if(existing&&!crt&&!key)return {}
 const errs={}
 if(!crt?.size)errs[crtId]='请选择包含有效证书链的 PEM 文件。'
 if(!key?.size)errs[keyId]='请选择与证书对应的 PEM 私钥文件。'
 if(crt&&key&&crt.size+key.size>512000)errs[crt.size>=key.size?crtId:keyId]='证书和私钥合计不得超过 500 KiB。'
 return errs
}
async function checkSiteFields(payload,s){
 try{return await request('checks',payload)}
 catch(e){
  if(e.field&&e.site===s.id&&document.getElementById(e.field))fail(e.message,e.field)
  else warn(e.message)
  return null
 }
}
handlers.checkSite=()=>task(async()=>{
 if(!nginxSelectionValid())return
 readSite()
 const w=wizard,direct=w.entry==='direct'
 checkedSite=null
 const errors=direct?pairIssues('serverCrt','serverKey',!!w.cert):{}
 if(!validateOrigin(w,errors))return
 if(direct&&$('#serverCrt').files[0]){
  const pair=await uploadPair(w.host,'serverCrt','serverKey')
  if(!pair)return
  w.cert=pair.certId
  $('#cert').value=w.cert
 }else if(!direct)delete w.cert
 const payload=change('接入 '+w.host,'首次发布 · 只观察，限流关闭',[...sites,w])
 const check=await checkSiteFields(payload,w)
 if(!check)return
 checkedSite={payload,check}
 wizardStep(3)
})
handlers.publishSite=()=>task(async()=>{
 try{
  const site=wizard.id
  const env=$('#nginxEnv')?.value,container=env?.startsWith('docker')
  if(container&&wizard.proxy.startsWith('127.')){wizardNginxEnv=env;wizardStep(2);return fail('请填写轻盾看到的 Nginx 容器来源 IP。','proxy')}
  const ct=container?val('nginxContainer'):'',ip=container?val('detectorIP'):''
  await publish(checkedSite.payload,'policy',site,checkedSite.check,pluginSite(wizard)?'站点已保存，待接入代理':'')
  if(wizard.entry==='nginx'&&wizardContainer?.id){await checkProxy(site,wizardContainer.id)}else if(container){
   panel('站点已发布，接入 Nginx 容器',note('在 Docker 宿主机运行下方命令，随后访问站点核对检测记录。')+'<section class="pluginGuide">'+connectCommand(siteOf(site),true)+'</section>',btn('close','完成','check','bt primary'),true)
   $('#nginxEnv').value=env
   $('#nginxContainer').value=ct
   $('#detectorIP').value=ip
   updateDetector()
  }else if(localProxy(siteOf(site)))await checkProxy(site)
 }
 catch(e){
  if(e.site===wizard.id&&e.field)wizardStep(2)
  else e.field=''
  throw e
 }
})
let proxyPreview=null
handlers.joinNginxNetwork=()=>task(async()=>{
 const c=nginxInventory.find(row=>row.id===val('nginxTarget'))
 if(!c?.offer)return warn('请重新选择容器。')
 const id=$('#sheet [data-do=probeDocker]')?.dataset.id
 await request('nginx-network',{offer:c.offer})
 toast('轻盾已加入网络 '+c.network)
 if($('#siteNginxEnv'))return refreshNginxTargets()
 if(id)return showContainerPicker(id)
})
handlers.dockerAttach=id=>task(()=>showContainerPicker(id))
async function showContainerPicker(id){
 const s=siteOf(id)
 if(!s||s.entry!=='nginx')return
 if($('#proxy')&&val('proxy')!==s.proxy)return fail('请先保存代理 IP 修改。','proxy')
 const rows=await nginxContainers()
 nginxInventory=rows
 const ready=rows.filter(c=>!c.problem&&c.proxy===s.proxy)
 const selected=ready.length===1?ready[0]:rows.length===1?rows[0]:null
 panel('接入 Docker 容器',props([['站点',esc(s.host)],['代理 IP',esc(s.proxy)]],'lined')+
 (rows.length?containerSelect(rows,selected?.id||'')+'<div id="dockerTargetInfo">'+describeContainer(selected)+'</div>':note('没有找到运行中的 Nginx，请检查容器状态。','warn'))+
 note('先检查检测连接和 njs。确认前不会修改 Nginx 配置。'),btn('close','取消')+(rows.length?btn('probeDocker','检查接入','list-checks','bt primary',id):btn('dockerAttach','重新查找','refresh-cw','bt primary',id)),true)
}
handlers.probeDocker=id=>task(()=>{
 const c=nginxInventory.find(x=>x.id===val('nginxTarget'))
 if(!c||c.problem)return fail(c?.problem||'请选择容器。','nginxTarget')
 if(c.proxy!==siteOf(id).proxy)return fail('请先在站点设置中将代理 IP 更新为 '+c.proxy+'。','nginxTarget')
 return checkProxy(id,c.id)
})
async function checkProxy(id,container=''){
 const s=siteOf(id)
 proxyPreview=null
 try{
  const r=await request('proxy-connect',{site:id,revision:rev,container})
  if(r.state==='preview')proxyPreview={site:id,revision:rev,container,confirm:r.token,installNjs:!!r.installNjs}
  proxyDialog(s,r)
 }catch(e){
  panel('尚未接入代理',note('轻盾已保存本站策略，代理配置未改动。','warn')+
   props([['访问域名',esc(s.host)],['反向代理',adapters[s.entry]]],'lined')+note(esc(e.message))+
   '<details class="pluginGuide"><summary>在代理主机上自动接入</summary>'+connectCommand(s)+'</details>',
   btn('close','稍后处理')+btn(container?'dockerAttach':'checkProxy','重新检查','refresh-cw','bt primary',id),true)
 }
}
handlers.checkProxy=id=>task(()=>{
 if($('#proxy')&&val('proxy')!==siteOf(id).proxy)return fail('请先保存代理 IP 修改。','proxy')
 return checkProxy(id)
})
handlers.applyProxy=id=>task(async()=>{
 const plan=proxyPreview
 proxyPreview=null
 if(!plan||plan.site!==id||plan.revision!==rev)return plan?.container?showContainerPicker(id):checkProxy(id)
 try{
  if(plan.installNjs)$('#sheet .sheetFoot .primary').textContent='正在校验并安装 njs…'
  const r=await request('proxy-connect',plan)
  proxyDialog(siteOf(id),r)
 }catch(e){
  panel('自动接入未确认',note(esc(e.message),'warn')+
   (e.backups?'<div class="pluginGuide"><pre>'+esc(Object.values(e.backups).join('\n'))+'</pre></div>':'')+
   note('本站策略仍保留。请核对代理运行状态，重新检查后再接入。'),
   btn('close','关闭')+btn(plan.container?'dockerAttach':'checkProxy','重新检查','refresh-cw','bt primary',id),true)
 }
})
handlers.checkOrigin=id=>task(async()=>{
 const s=siteOf(id),w={...s,...targetValues(s),proxy:$('#proxy')?val('proxy'):s.proxy}
 if(!validateOrigin(w))return
 if(w.origin===s.origin&&w.proxy===s.proxy&&w.docker===!!s.docker)return fail('接入设置没有变化。')
 const payload=change('更新接入与转发','修改 '+s.host+' 的接入与转发',sites.map(v=>v.id===id?w:v))
 if(await checkSiteFields(payload,w))checkOrigin(id)
})
handlers.refresh=handlers.diagnose=()=>task(async()=>{await refreshData();render();toast('数据已刷新')})
const renderOriginal=render
const priorNav=nav
nav=()=>{
 priorNav()
 $('.demo')?.remove()
 const status=$('#top .live')
 if(status&&state.os&&(state.lost||state.banWarning||state.stableRev!==rev||state.targetRev!==rev))status.textContent='请检查系统诊断'
}
render=()=>{
 renderOriginal()
 $$('[data-do=restore],[data-do=simulate],[data-do=observe]').forEach(b=>b.remove())
 $$('[data-do=hubOpen]').forEach(b=>{
  if(b.dataset.id!=='cc'&&b.classList.contains('stationRow')){
   const t=b.querySelector('.tag')
   if(t&&b.dataset.id==='cert'){
    if(siteOf(siteId)?.entry!=='direct')b.title='证书由现有代理管理。'
    const expiry=state.expiry[siteId]
    t.textContent=expiry?(expiry<=Date.now()?'已过期':Math.ceil((expiry-Date.now())/86400000)+' 天到期'):'代理管理'
    if(expiry&&expiry-Date.now()<=30*86400000)t.classList.add('amber')
   }else if(t)t.textContent='暂未开放'
  }
 })
 if($('.charts'))$('.charts').insertAdjacentHTML('afterend',performancePanel())
}
function performancePanel(){
 const values=state.perf.filter(p=>!siteId||p.Site===siteId)
 const ms=x=>(x/1000).toFixed(2)
 const rows=values.map(p=>`<tr><td>${esc(siteOf(p.Site)?.host||p.Site)}</td><td>${esc(pathFor(p.Site,rev,p.Route))}</td><td>${p.Checked} / ${p.N}</td><td>${p.Checked?ms(p.P50):'—'}</td><td>${p.Checked?ms(p.P95):'—'}</td><td>${p.Checked?ms(p.P99):'—'}</td><td>${ms(p.Total95)}</td></tr>`).join('')
 return '<section class="card">'+head('性能监控',tag('本次启动 · 最近 8,192 次请求','blue'))+
  table(['站点','匹配路径','已完整检查 / 总请求','检测 P50','检测 P95','检测 P99','总耗时 P95'],rows,empty('暂无请求','接入真实流量后点刷新查看检测延迟。'))+
  '<div class="catalogFoot sub">耗时单位为毫秒。P50 是中位数，P95 表示 95% 的请求耗时不超过该值，P99 同理。总耗时还包括接收请求和等待后端响应的时间。</div></section>'
}
handlers.menu=(id,el)=>{
 const content=id==='account'?btn('managePassword',accountState.passwordSet?'修改密码':'设置密码','key-round')+btn('systemCard','控制台访问','globe','','accessList')+btn('go','系统诊断','activity','','diagnostics')+btn('logout','退出登录','log-out'):btn('go','误报复核','clipboard-check','','cases')+btn('go','配置版本','history','','versions')
 pop.innerHTML=content;pop.dataset.menu=id;const box=el.getBoundingClientRect();pop.style.right=Math.max(12,innerWidth-box.right)+'px';pop.style.top=box.bottom+10+'px'
}
handlers.logout=()=>task(async()=>{await request('session',null,'DELETE');location.reload()})
handlers.help=()=>panel('使用帮助',props([['内置代理插件','保留原有业务转发，在站点配置中查看插件安装步骤。检测不可用时继续转发，轻盾的拦截和暂停访问暂时失效。'],['由轻盾转发','访问域名是访客打开的网站，转发目标地址是处理请求的后端服务。使用现有代理时，代理应传递正确的 Host、X-Forwarded-For 和 X-Forwarded-Proto。'],['验证流量','在观察模式下用测试规则命中一次，确认应用收到请求，再到「安全事件」核对记录。'],['启用拦截','在「站点配置 → 防护、限流与路径」中切换，确认前先验证正常业务。'],['版本','已确认的配置在重启后自动恢复。未发布的编辑只留在本页。']]),btn('close','知道了'))
handlers.event=id=>{
 const e=eventOf(id),d=e.raw
 const match=d.findings||[]
 panel('安全事件详情',props([['请求编号',esc(id)],['站点',esc(e.host)],['请求方法与路径',pathTag(e)],['配置版本','R'+e.version],
 ['来源标识（脱敏）',esc(d.client||'—')],['检查状态',esc(({complete:'已完整检查',partial:'只完成部分检查',not_run:'未检查'})[d.coverage]||'历史记录')],
 ['防护模式',modeText[d.mode]||'—'],['处理结果',e.archived?'明细已过期':tag(...actions[e.action])],['WAF 状态码',d.local||'—'],['后端状态码',d.origin||'—'],['检测耗时',d.inspectUs?(d.inspectUs/1000).toFixed(2)+' ms':'—'],['处理原因',esc(labels[d.reason]||d.reason||'暂无记录')],['生效的例外',esc(d.grants?.join('、')||'无')],['请求风险分数',d.score??'未知']],'lined')+
 '<h3>触发的规则与检查项</h3>'+(match.length?'':'<p class="sub">没有触发具体规则</p>')+match.map(f=>`<p>${esc(f.rule?(ruleInfo[f.rule]?ruleName(f.rule):nameFor(f.rule)):(labels[f.code]||f.code))}</p>`).join(''),btn('close','关闭')+(!e.archived&&match.length&&e.site?btn('newCase','发起误报复核','clipboard-check','bt primary',id):''))
}
function nameFor(id){return (publishedPlans.flatMap(p=>p.rules).find(r=>r.id===id)?.name||'自定义规则')+' · '+id}
handlers.newCase=id=>{
 const e=eventOf(id)
 panel('发起误报复核',props([['站点',esc(e.host)],['请求',pathTag(e)]])+
 field('要复核的规则或检查项',select('ordinal',e.raw.findings.map((f,i)=>[String(i),f.rule?(ruleInfo[f.rule]?ruleName(f.rule):nameFor(f.rule)):(labels[f.code]||f.code)]),'0'))+
 field('负责人',input('owner','站点负责人','maxlength="32"'))+note('创建复核单不会自动改变防护策略。'),closeBtn+btn('makeCase','创建复核单','','bt primary',id),true)
}
handlers.makeCase=id=>task(async()=>{
 const cid=await request('cases',{requestID:id,ordinal:+val('ordinal'),owner:val('owner')})
 await refreshData();render();caseDetail(cid)
})
handlers.conclude=id=>task(async()=>{
 const c=findCase(id)
 await request('cases/'+id+'/conclusion',{status:Object.keys(manual).find(k=>manual[k]===val('conclusion')),comment:val('reason')},'POST',{'If-Match':'"'+c.editNo+'"'})
 await refreshData();render();caseDetail(id)
})


async function changeIP(s,policy,label,tab){
 const list=sites.map(v=>v.id===s.id?{...v,ipPolicy:policy}:v)
 await publish(change(label,s.host+' · '+label,list),'policy',s.id)
 openBans(s.id,'',tab,label+'已发布')
}
handlers.confirmBan=handlers.confirmAllow=()=>task(async()=>{
 const f=ipForm,s=siteOf(f.site),white=f.tab==='allow'
 const {net,problem}=inspectTarget(s,f.ip,white)
 if(problem)throw Error(problem)
 if(white){
  const policy=copy(s.ipPolicy)
  policy.allow.unshift({ip:net.ip,reason:f.reason||''})
  return changeIP(s,policy,'添加白名单','allow')
 }
 await request('bans',{site:s.id,ip:net.ip,minutes:String(f.minutes),reason:f.reason||'手动封禁'})
 await refreshData();render();openBans(s.id,'','ban','已封禁 '+net.ip)
})
handlers.confirmRemoveAllow=ip=>task(async()=>{
 const s=siteOf(ipForm.site),policy=copy(s.ipPolicy)
 policy.allow=policy.allow.filter(a=>a.ip!==ip)
 await changeIP(s,policy,'移除白名单','allow')
})
handlers.confirmRelease=id=>task(async()=>{
 const site=ipForm.site
 await request('bans',{id,site},'DELETE')
 await refreshData();render();openBans(site,'','ban','已解封')
})
handlers.saveIPAuto=()=>task(async()=>{
 const s=siteOf(ipForm.site),a=readAuto()
 if(!autoValid(a))throw Error('请核对触发封禁的次数。')
 await changeIP(s,{...s.ipPolicy,auto:a},'更新自动封禁','auto')
})
handlers.runRange=text=>{
 const ip=canonicalIP(val('testAddress'))
 if(!ip||!covers(ipRange(text),ipRange(ip)))return fail('请填写网段内的单个地址。')
 const result=ipDecision(ipForm.site,ip)
 panel('IP 封禁测试',props([['来源地址',esc(ip)],['本站判定',result.allow?'免 IP 封禁':result.ban?'拒绝访问':'继续内容检查']])+note('只检查 IP 封禁和白名单，不会生成安全事件。'),btn('backBan','返回'))
}
handlers.runIPAuto=()=>panel('自动封禁条件',note('只统计防护规则实际拦截的请求。观察、限流和后端报错均不计入。')+props([['封禁条件',esc(autoText(siteOf(ipForm.site).ipPolicy.auto))]]),btn('backBan','返回'))
decideRules=async(rules,sample,done,onError)=>{
 cancelMatch()
 const generation=matchGeneration
 try{
  const refs=[...sample.refs].filter(id=>!sample.site||hasBuiltin(sample.site,id))
  const rows=await request('match',{rules,method:sample.method,path:sample.path,fields:Object.fromEntries(sample.fields),refs})
  if(generation!==matchGeneration)return
  done(rows.map((row,i)=>{
   const r=rules[i]
   return {hit:row.hit,method:!r.method||sample.method===r.method,path:r.pathOp==='all'||r.path===sample.path||r.pathOp==='prefix'&&sample.path.startsWith(r.path.endsWith('/')?r.path:r.path+'/'),
    conditions:row.items.map((hit,j)=>({hit,why:conditionsOf(r)[j].source==='crs'?'按所选内置规则的模拟结果测试':hit?'匹配成功':'未满足条件'}))}
  }))
 }catch(e){if(generation===matchGeneration)onError(e.message)}
}
const notReady=()=>panel('暂未开放',note('当前版本暂不支持此功能，站点设置不会改变。','warn'),btn('close','知道了'))
for(const key of ['observe','observeCheck','grant','testGrant','revoke','simulate','newDemo','restore','systemCard','startImport','applyPackage','onlineVersions','installPanel','noticeEdit','syncOne','editMember'])handlers[key]=notReady
handlers.updates=()=>panel('引擎和规则库',props([['检测引擎','Coraza v3.8.1'],['内置规则库','OWASP CRS v4.25.2 LTS'],['检测等级','基础（PL1）'],['拦截分数线','累计 5 分。观察模式下只记录。']])+note('当前版本随轻盾一起安装，暂不支持单独更新。'),btn('close','关闭'))
handlers.hubOpen=k=>k==='cc'?hubOpen(k):k==='cert'?certSettings(siteOf(siteId)):notReady()
function certSettings(s){
 if(!s)return
 if(s.entry!=='direct')return panel('HTTPS 证书',props([['当前站点',esc(s.host)],['证书管理','现有代理']])+note('请在现有代理上维护证书与私钥。'),btn('close','知道了'))
 const exp=state.expiry[s.id]
 panel('HTTPS 证书',props([['当前站点',esc(s.host)],['到期时间',esc(new Date(exp).toLocaleString())],['当前证书',esc(s.cert.slice(0,16))+'…']],'lined')+
  field('新证书链',input('replaceCrt','','type="file" accept=".crt,.pem"'))+field('对应私钥',input('replaceKey','','type="file" accept=".key,.pem"'))+
  note('请提供 PEM 文件。将检查证书、域名与有效期。发布成功后新连接使用新证书。本版需手动续期。'),
  closeBtn+btn('replaceCert','检查并预览修改','arrow-right','bt primary',s.id))
}
handlers.replaceCert=id=>task(async()=>{
 const s=siteOf(id),errors=pairIssues('replaceCrt','replaceKey')
 if(Object.keys(errors).length)return showIssues(errors)
 const data=await uploadPair(s.host,'replaceCrt','replaceKey')
 if(!data)return
 if(data.certId===s.cert)return fail('证书与当前版本相同。','replaceCrt')
 const label='替换 HTTPS 证书',memo='手动更新 '+s.host+' 的 HTTPS 证书'
 await request('checks',change(label,memo,sites.map(x=>x.id===id?{...x,cert:data.certId}:x)))
 preview(label,[['站点',esc(s.host)],['证书',esc(s.cert.slice(0,12)+' → '+data.certId.slice(0,12))],['到期时间',esc(new Date(data.until).toLocaleString())]],()=>{s.cert=data.certId},'policy',id,{memo})
})
handlers.recommended=id=>{
 const s=siteOf(id)
 panel('推荐配置',props([['站点',esc(s.host)],['防护模式','观察'],['访问限流','初次接入保持关闭'],['内置规则','PL1 · 152 条'],['自定义规则','先记录，再验证误报']])+note('建议先在观察模式下验证登录、提交和回调。'),btn('close','关闭')+btn('toggleAccessLive','调整模式和限流','sliders-horizontal','bt primary'))
}
handlers.toggleAccessLive=()=>{sheet.close();if(expandedSite!==siteId)expandAccess(true);scrollToSite('advancedSite')}
handlers.slice=id=>{if(id==='4')browseEvents('block');else browseEvents('block',reasons[+id])}
handlers.site=id=>{siteDetail(id);$('#sheet [data-do=simulate]')?.remove()}
handlers.localGrants=localGrants
handlers.observe=observe
handlers.observeCheck=id=>{
 const memo=val('reason'),minutes=+val('duration')*60
 if(!memo)return fail('请填写临时观察原因。')
 preview('开启临时观察',[['范围',esc(siteOf(id).host)+' · 全站'],['有效期',minutes+' 分钟'],['访问限流','保持不变']],()=>{},'grants',id,{memo,grant:{kind:'observation',site:id,minutes}})
}
handlers.revoke=id=>{
 const g=grantOf(id)
 preview('撤销例外 '+id,[['站点',esc(g.host)],['范围',esc(g.path)],['类型',g.type]],()=>{},'grants',g.site,{ask:true,destructive:true,grant:{revoke:id},extra:note('撤销后恢复完整检查。回滚配置也不会重新启用已撤销例外。','warn')})
}
handlers.grant=id=>{
 const c=findCase(id),e=eventOf(c.event)
 panel('为字段添加例外',caseSummary(c,e)+duration()+field('正常请求中的字段值（请先脱敏）','<textarea class="field" id="sample" rows="3" maxlength="2048"></textarea>','仅用于 WAF 规则测试，不转发到后端，不保存样本原文。')+
 note('只对当前路径、请求方法和字段设置例外。其他字段仍按原规则检查。'),btn('case','上一步','','bt',id)+btn('testGrant','验证样本','play','bt primary',id))
}
handlers.testGrant=id=>task(async()=>{
 const c=findCase(id),e=eventOf(c.event),memo=c.comment,minutes=+val('duration')*60
 const grant={kind:'exception',site:e.site,case:id,minutes,sample:val('sample')}
 if(!grant.sample)return fail('请填写脱敏字段值','sample')
 const label='发布字段例外'
 await request('checks',{...change(label,memo),proposal:grant})
 preview(label,[['站点',esc(e.host)],['指定路径',pathTag(e)],['规则与字段',esc(ruleName(e.rule)+' · '+e.field)],['有效期',minutes+' 分钟']],()=>{},'grants',e.site,{grant,memo,extra:good('样本已通过，其他字段仍正常检查。例外到期后自动失效，也可以提前撤销。')})
})
// Only expose actions the installed service actually provides.
Object.assign(featMeta,{
 notice:['告警通知','bell','选择接收安全告警的方式和联系人。'],
 fleet:['多节点管理','server-cog','统一查看多台 WAF 的运行状态和配置版本。'],
 staff:['账号与密码','key-round','设置、修改或重置控制台管理员的登录密码。'],
 upgrade:['引擎和规则库','package-check','查看当前的防护引擎、内置规则库和拦截分数线。'],
 install:['服务状态','monitor','查看 WAF 接收端口、配置版本和请求耗时。'],
 cert:['HTTPS 证书','badge-check','查看证书到期时间，上传新证书和私钥。'],
 audit:['操作记录','file-clock','查看发布、回滚、IP 封禁和账号变更等记录。']
})
const baseHubPage=hubPage
hubPage=()=>{
 const html=document.createElement('div')
 html.innerHTML=baseHubPage()
 html.querySelectorAll('[data-do=systemCard]').forEach(b=>{const t=b.querySelector('.tag');if(b.dataset.id==='staff'&&t)t.textContent=accountState.passwordSet?'已设置':'未设置';else if(t)t.textContent=({accessList:state.accessEnabled?'仅白名单':'允许所有 IP',upgrade:'查看版本',audit:'查看记录',install:'查看详情'})[b.dataset.id]||'暂未开放'})
 const foot=html.querySelector('.hubFoot');if(foot)foot.textContent='标有「暂未开放」的功能在当前版本中不可用。';return html.innerHTML
}
handlers.saveConsoleAccess=()=>task(async()=>{
 const saved=await request('console-access',accessDraft(),'PUT')
 state.accessEnabled=saved.enabled
 accessSaved(saved)
})
handlers.systemCard=k=>{
 if(k==='accessList')return task(async()=>openConsoleAccess(await request('console-access')))
 if(k==='staff')return handlers.managePassword()
 if(k==='upgrade')return handlers.updates()
 if(k==='install')return go('diagnostics')
 if(k!=='audit')return notReady()
 return task(async()=>{
  const log=await request('audit')
  const reason={proxy_connect:'代理自动接入',docker_access:'Docker 应用访问',console_access:'控制台访问',password:'账号与密码',runtime_verified:'确认生效',review:'误报复核',publish:'提交发布',rollback:'提交回滚',revoke:'撤销例外',ban:'IP 封禁',unban:'解除封禁'}
  const rows=log.map(r=>'<tr><td>'+esc(new Date(r.at).toLocaleString())+'</td><td>'+(r.actor==='local'?'控制台管理员':'系统')+'</td><td>'+esc(reason[r.reason]||r.reason)+'</td><td>'+(r.rev?'R'+r.rev+' · ':'')+esc(r.summary)+'</td></tr>').join('')
  panel('操作记录',table(['时间','操作人','操作','版本或记录'],rows,empty('暂无操作','发布站点或复核后可查看记录。'))+note('显示最近 200 条操作。'),btn('close','关闭'),true)
 })
}
handlers.stat=j=>j==='0'?panel('请求量明细',props(selected().map(s=>[esc(s.host),num(realCount(s.id,0))+' 次']))+note('统计来自事件库按分钟汇总的全部请求。'),btn('close','关闭')):statDetail(+j)
diagPage=()=>title('系统诊断',btn('diagnose','刷新','refresh-cw','bt'))+
 `<section class="card serviceStatus">${head('服务状态',tag(state.lost||state.banWarning?'部分记录未保存':'运行中',state.lost||state.banWarning?'amber':'green'))}
 ${props([['操作系统',esc(({darwin:'macOS',linux:'Linux',windows:'Windows'})[state.os]||state.os)],['配置版本','<div class="versionValues">'+versionNumbers().map((r,i)=>'<span><small>'+versionLabels[i]+'</small>' +versionText(r)+'</span>').join('')+'</div>'],['部署方式',state.options.Docker?'Docker':'主机'],['控制台地址',esc(location.origin)],['控制台访问',state.accessEnabled?'仅允许白名单':'允许所有 IP'],['WAF 接收地址',esc(state.options.Bind)],['HTTPS 直连端口',sites.some(s=>s.entry==='direct')?state.options.HTTPS:'未启用'],['插件与代理端口',sites.some(s=>s.entry!=='direct')?state.options.Proxy:'未启用'],['未保存的事件',num(state.lost)+' 条 · 本次运行'],['封禁记录保存状态',state.banWarning?'保存失败，请检查存储':'正常'],['防护引擎和规则库','Coraza 3.8.1 · OWASP CRS 4.25.2 LTS']], 'lined')}</section>`+performancePanel()
async function boot(){
 reset(true)
 try{
  accountState=await request('session');csrf=accountState.csrf
  await refreshData(true)
  go('overview')
  const hash=location.hash.slice(1)
  if(pages.some(([p])=>p===hash))go(hash)
  if(hash==='policy'&&sites.length)go('policy',sites[0].id)
 }catch(e){warn(e.message)}
}
boot()
let lastInteraction=Date.now()
for(const name of ['pointerdown','keydown','wheel'])document.addEventListener(name,()=>{lastInteraction=Date.now()},{passive:true})
setInterval(async()=>{
 if(Date.now()-lastInteraction>120000||document.hidden||working||sheet.open||!['overview','events','diagnostics'].includes(page)||$('#search')===document.activeElement)return
 try{
  const fresh=await request('status')
  if(working||sheet.open||document.activeElement===document.querySelector("#search")||fresh.runningRev!==rev||!['overview','events','diagnostics'].includes(page))return
  refill(fresh);render()
 }catch(e){warn(e.message)}
},15000)


function passwordPanel(reset=false){
 const existing=accountState.passwordSet,ask=existing&&!reset
 const title=reset?'重置登录密码':existing?'修改登录密码':'设置登录密码'
 function box(id,placeholder,mode){
  return '<input class="field" id="'+id+'" type="password" autocomplete="'+mode+'" placeholder="'+placeholder+'">'
 }
 panel(title,
  '<form id="passwordForm" class="stack" novalidate data-reset="'+reset+'">'+
  '<input type="hidden" autocomplete="username" value="控制台管理员">'+
  '<div class="passwordBar"><b>控制台管理员</b>'+tag(existing?'已设置密码':'首次设置',existing?'green':'blue')+'</div>'+
  (ask?field('当前密码',box('currentPassword','输入当前登录密码','current-password')):'')+
  (reset?note('本次已通过一次性登录码验证身份。请在登录后 5 分钟内完成重置。','warn'):'')+
  field('新密码',box('newPassword','输入 15 至 128 个字符','new-password'),'建议使用多个不相关的词组成长密码，支持中文和空格。')+
  field('确认新密码',box('confirmPassword','再次输入新密码','new-password'))+
  '<div class="passwordBar"><label><input id="showPasswords" type="checkbox">显示密码</label>'+
  (ask?btn('forgotPassword','忘记当前密码？','','link'):reset?btn('useCurrentPassword','使用当前密码','','link'):'')+'</div>'+
  '<button hidden type="submit">保存</button></form>'+
  note('保存后需用新密码重新登录。终端一次性登录码仍可用于找回账号。'),
  closeBtn+btn('savePassword',reset?'确认重置':'保存密码','check','bt primary'),true)
 const form=$('#passwordForm')
 form.onsubmit=ev=>{ev.preventDefault();handlers.savePassword()}
 $('#showPasswords').onchange=e=>form.querySelectorAll('input[autocomplete$=password]').forEach(input=>input.type=e.target.checked?'text':'password')
 $(ask?'#currentPassword':'#newPassword').focus()
}
handlers.managePassword=()=>task(async()=>{
 accountState=await request('session')
 passwordPanel()
})
handlers.useCurrentPassword=()=>passwordPanel()
handlers.forgotPassword=()=>task(async()=>{
 accountState=await request('session')
 if(accountState.canReset)return passwordPanel(true)
 panel('找回登录密码',note('请先退出登录。在 WAF 服务器终端运行 '+(dockerAvailable()?'docker compose exec waf waf console':'waf console')+' 获取新的登录码，选择「使用一次性登录码」登录。5 分钟内回到「修改密码 → 忘记当前密码」即可重置。'),
 btn('managePassword','返回')+btn('logout','退出登录','log-out','bt primary'),true)
})
handlers.savePassword=()=>task(async()=>{
 const form=$('#passwordForm')
 if(!form||!sheet.open)return
 const currentPassword=$('#currentPassword')?.value||'',newPassword=$('#newPassword').value,confirmPassword=$('#confirmPassword').value
 const issues={}
 if($('#currentPassword')&&!currentPassword)issues.currentPassword='请输入当前密码。'
 if(!newPassword.trim()||[...newPassword].length<15||[...newPassword].length>128)issues.newPassword='新密码长度应为 15 至 128 个字符，不能全为空格。'
 else if(currentPassword===newPassword)issues.newPassword='新密码不能与当前密码相同。'
 if(!confirmPassword||newPassword!==confirmPassword)issues.confirmPassword='请再次输入相同的新密码。'
 if(Object.keys(issues).length)return showIssues(issues)
 await request('password',{currentPassword,newPassword,confirmPassword,reset:form.dataset.reset==='true'})
 form.reset()
 history.replaceState(null,'','/#password-saved')
 location.reload()
})
sheet.addEventListener('close',()=>{if(!sheet.open)$('#passwordForm')?.reset()})
