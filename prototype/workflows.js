// Live console shortcuts use the same site editor and confirmation flows.
function updateInspection(s,ts){
 state.inspected[s.id]=ts
 for(const el of $$('[data-inspection]')){
  if(el.dataset.inspection===s.id)el.innerHTML=inspectionStatus(s,ts?0:dayRequests().get(s.id))
 }
}

function trafficSteps(s){
 if(pluginSite(s))return '确认 '+adapters[s.entry]+' 已加载本站插件。访问经过该代理的页面或接口，跳过浏览器缓存。'
 if(s.entry==='direct')return '确认该域名的 HTTPS 请求已转到轻盾的 '+state.options.HTTPS+' 端口。'
 return '确认代理已把本站请求转给轻盾的 '+state.options.Proxy+' 端口，并携带正确的域名和访客地址。'
}
handlers.verifyTraffic=id=>{
 const s=siteOf(id)
 if(!s)return
 const revision=rev
 const again=btn('verifyTraffic','重新验证','refresh-cw','bt primary',id)
 const config=btn('site','查看接入配置','sliders-horizontal','bt',id)
 panel('验证流量','<div class="verifyHost">'+icon('globe',18)+'<b>'+esc(s.host)+'</b>'+tag('R'+revision,'blue')+'</div>'+
  '<div id="trafficCheck" role="status">正在读取本站的最近请求…</div>',
  btn('close','关闭'),true)
 const box=$('#trafficCheck'),footer=sheet.querySelector('.sheetFoot')
 const current=()=>sheet.open&&box.isConnected
 let baseline,until
 const poll=async()=>{
  if(!current())return
  const controller=new AbortController()
  const timer=setTimeout(()=>controller.abort(),6000)
  try{
   const data=await request('traffic?siteId='+encodeURIComponent(id),null,'GET',{},controller.signal)
   if(!current())return
   if(data.runningRev!==revision||revision!==rev){
    box.innerHTML=note('配置版本已变化，请刷新站点列表，核对最新配置后再验证。','warn')
    footer.innerHTML=btn('close','关闭')+btn('reloadSites','刷新站点列表','refresh-cw','bt primary')
    return
   }
   updateInspection(s,data.lastSeen)
   if(baseline===undefined){
    baseline=data.lastSeen
    until=Date.now()+60000
    const link=/^[a-z0-9.-]+$/.test(s.host)?'<a class="bt sm" target="_blank" rel="noopener noreferrer" href="https://'+s.host+'/">打开 HTTPS 网站 '+icon('arrow-up-right',15)+'</a>':''
    box.innerHTML='<div class="stack">'+
     (baseline?good('当前版本最近收到请求的时间为 '+stamp(baseline,'full')):note('本次启动或切换配置后，尚未收到本站请求。'))+
     '<div>请在浏览器中刷新本站页面，或用平时的方式调用接口。轻盾会自动检查新请求。</div>'+
     '<div class="between wrap">'+link+'<span class="sub small" id="trafficWait"></span></div>'+
     '<div class="sub small">'+trafficSteps(s)+'</div></div>'
    footer.innerHTML=config+btn('close','关闭')
   }else if(data.lastSeen>baseline){
    box.innerHTML=note('<b>已收到本站新请求</b><br>'+stamp(data.lastSeen,'full')+' · '+esc(attachText[s.entry]),'ok')+
     '<p class="sub">普通放行请求会计入总请求量，通常没有单条安全事件。这里验证流量是否到达，其他访客的请求也会计入。</p>'
    footer.innerHTML=btn('close','完成')+btn('siteOverview','查看本站概览','activity','bt primary',id)
    return
   }
   const left=Math.ceil((until-Date.now())/1000)
   if(left<=0){
    box.innerHTML=note('这 60 秒内没有收到本站的新请求。','warn')+'<p>'+trafficSteps(s)+'</p>'
    footer.innerHTML=config+again
    return
   }
   $('#trafficWait').textContent='等待新请求 · 剩余 '+left+' 秒'
   setTimeout(poll,2000)
  }catch(e){
   if(!current())return
   box.innerHTML=note(esc(e.name==='AbortError'?'读取状态超时，请稍后重试。':e.message),'warn')
   footer.innerHTML=btn('close','关闭')+(e.status===404?btn('reloadSites','刷新站点列表','refresh-cw','bt primary'):again)
  }finally{clearTimeout(timer)}
 }
 poll()
}
handlers.reloadSites=()=>task(async()=>{await refreshData();go('sites')})
handlers.siteOverview=id=>task(async()=>{await refreshData();go(siteOf(id)?'overview':'sites',id)})

function dayRequests(){
 const until=Date.now(),from=until-24*hour,totals=new Map()
 for(const row of state.stats){
  if(row.Time>=from&&row.Time<until)totals.set(row.Site,(totals.get(row.Site)||0)+row.Counts[0])
 }
 return totals
}
function updateSiteRows(fresh){
 state.inspected=fresh.inspected
 state.stats=fresh.stats
 const volumes=dayRequests()
 for(const el of $$('[data-volume]'))el.textContent=num(volumes.get(el.dataset.volume)||0)
 for(const el of $$('[data-inspection]')){
  const s=siteOf(el.dataset.inspection)
  if(s)el.innerHTML=inspectionStatus(s,volumes.get(s.id))
 }
}

handlers.siteEvents=id=>task(async()=>{
 const fresh=await request('status')
 if(page!=='policy'||siteId!==id||sheet.open)return
 refill(fresh)
 go(siteOf(id)?'events':'sites',id)
})
handlers.sameSource=id=>{
 const e=eventOf(id)
 if(!e?.ip||!siteOf(e.site))return
 const prior=page==='events'||page==='overview'?range:'day'
 filter={...freshFilter(),query:e.ip}
 range=prior
 go('events',e.site,true)
}
handlers.siteRate=id=>{
 if(!siteOf(id))return
 sheet.close()
 if(page!=='policy'||siteId!==id)go('policy',id)
 expandAccess(true)
 const input=$('#advancedSite input[name=rate]:checked')
 input.focus({preventScroll:true})
 input.closest('.choices').scrollIntoView({block:'center'})
}
function siteTasks(s,guard){
 const row=(action,title,ic,hint='')=>btn(action,icon(ic,17,'stationIcon')+'<span class="stationName grow">'+title+'</span>'+hint+icon('chevron-right',15,'muted'),'','stationRow',s.id)
 if(guard)return row('siteRate','访问限流','gauge',tag(rateText[s.rate],s.rate==='off'?'':s.rate==='observe'?'blue':'green'))
 return row('siteEvents','本站安全事件','shield-alert',tag('近 24 小时'))+row('recommended','推荐配置','zap')
}

handlers.eventRate=id=>{
 const e=eventOf(id)
 if(!e||!siteOf(e.site))return
 const cc=e.raw.reason==='cc'||!e.raw.findings.some(f=>f.code==='rate')
 if(!cc)return handlers.siteRate(e.site)
 go('policy',e.site)
 handlers.hubOpen('cc')
}
