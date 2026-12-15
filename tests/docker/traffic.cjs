// Use a separate disposable project created by run.sh. No Docker APIs in the WAF.
const {chromium}=require('playwright-core')
const {execFileSync}=require('node:child_process')
const https=require('node:https'),fs=require('node:fs')
const assert=require('node:assert/strict')
const {QD_TEST_DIR:tmp,COMPOSE_PROJECT_NAME:project,QD_NETWORK:network,QD_FIXTURE:image,QD_ADMIN_PORT:port,QD_HTTPS_PORT:tlsPort}=process.env
assert(tmp.startsWith('/tmp/qd-docker.')&&/^qdtest[a-z0-9]+$/.test(project)&&network===project+'-net')
const docker=(...args)=>execFileSync('docker',args,{encoding:'utf8',timeout:40000}).trim()
const name=id=>project+'-'+id
function runApp(id,alias){
 docker('run','--rm','-d','--name',name(id),'--network',network,'--network-alias',alias,'--cap-drop=ALL','--read-only',image,alias)
 return docker('inspect','-f','{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}',name(id))
}
const otp=()=>docker('exec',docker('compose','ps','-q','waf'),'waf','console').split('\n')[1].split(' ').pop()
const key=tmp+'/key.pem',cert=tmp+'/cert.pem'
execFileSync('openssl',['req','-x509','-newkey','rsa:2048','-nodes','-days','2','-subj','/CN=*.example.test',
 '-addext','subjectAltName=DNS:shop.example.test,DNS:api.example.test,DNS:docs.example.test','-out',cert,'-keyout',key],{stdio:'ignore'})
const ca=fs.readFileSync(cert)
function visit(app,path='/'){
 const host=app+'.example.test'
 return new Promise((resolve,reject)=>{
  https.get({hostname:'127.0.0.1',port:tlsPort,servername:host,ca,agent:false,path,
   headers:{Host:host,Accept:'text/html','User-Agent':'Client/1.0'}},res=>{
    let text=''
    res.on('data',chunk=>text+=chunk).on('end',()=>resolve([res.statusCode,text]))
  }).on('error',reject)
 })
}
async function run(){
 const initialIP=runApp('orders','orders-api')
 runApp('catalog','catalog')
 const browser=await chromium.launch({headless:true,executablePath:process.env.CHROME||'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'})
 const p=await browser.newPage({viewport:{width:1440,height:1000},reducedMotion:'reduce'})
 const errors=[]
 p.on('pageerror',e=>errors.push(e.message))
 p.setDefaultTimeout(10000)
 const click=(op,id)=>p.locator('[data-do="'+op+'"]'+(id?'[data-id="'+id+'"]':'')+':visible').first().click()
 const shot=n=>p.screenshot({path:tmp+'/docker-'+n+'.png'})
 const ready=()=>p.waitForFunction(()=>typeof state!=='undefined'&&state.options.Docker&&!working)
 const dialogClosed=()=>p.waitForSelector('#sheet',{state:'hidden'})
 async function login(){
  await p.goto('about:blank')
  for(let i=0;i<60;i++){
   const response=await p.request.get('http://127.0.0.1:'+port+'/',{timeout:1500}).catch(()=>null)
   if(response?.ok())break
   if(i===59)throw Error('console not ready')
   await new Promise(resolve=>setTimeout(resolve,150))
  }
  await p.goto('http://127.0.0.1:'+port+'/')
  const command='docker exec -it qingdun-docker-waf-1 waf console'
  assert.equal(await p.textContent('#command'),command)
  assert.match(await p.textContent('#help'),/任意目录/)
  await p.evaluate(()=>Object.defineProperty(navigator,'clipboard',{configurable:true,value:{
   writeText:async text=>{window.copiedCommand=text}
  }}))
  await p.click('#copy')
  assert.equal(await p.evaluate(()=>window.copiedCommand),command)
  await p.setViewportSize({width:360,height:740})
  assert(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth))
  await p.click('#guide')
  assert.equal(await p.textContent('#helpCommand'),command)
  assert.equal(await p.textContent('#adminPort'),port)
  assert(await p.isVisible('#dockerHelp')&&!await p.isVisible('#hostHelp'))
  assert(await p.locator('#loginHelp').evaluate(el=>el.scrollWidth<=el.clientWidth))
  await p.click('#close')
  await p.setViewportSize({width:1440,height:1000})
  await p.fill('#code',otp())
  await p.click('#login .submit')
  await ready()
 }
 async function add(app,service,n){
  await click('go','sites');await click('add');await p.check('[name=entry][value=direct]');await click('step2')
  assert(await p.isChecked('[name=targetType][value=docker]'))
  await p.fill('#host',app+'.example.test')
  await p.setInputFiles('#serverCrt',cert);await p.setInputFiles('#serverKey',key)
  if(!n){
   await p.fill('#origin','127.0.0.1:8080');await click('checkSite')
   await p.waitForSelector('#origin[aria-invalid=true]')
   await p.fill('#origin','orders-api:18089');await click('checkSite')
   await p.waitForSelector('#origin[aria-invalid=true]')
  }
  await p.fill('#origin',service+':8080')
  if(!n)await shot('setup')
  await click('checkSite');await click('publishSite')
  await dialogClosed();await ready()
  assert.match(await p.innerText('.dockerTraffic'),/允许访问/)
 }
 try{
  await login()
  await add('shop','orders-api',0)
  assert.deepEqual(await visit('shop'),[200,'orders-api 1'])
  await click('addSiteRule');await click('fillExample','login')
  await p.check('[name=customAction][value=block]');await click('reviewSiteRule');await click('commit')
  await dialogClosed();await ready()
  await click('toggleAccess');await p.check('input[name=mode][value=block]');await click('policyCheck');await p.check('#ack');await click('commit')
  await dialogClosed();await ready()
  assert.equal((await visit('shop','/login'))[0],403)
  await add('api','orders-api',1)
  await add('docs','catalog',2)
  assert.deepEqual(await visit('api'),[200,'orders-api 2'])
  await p.waitForSelector('#toast:empty',{state:'attached'})
  await click('go','sites');await click('appTraffic','s1')
  assert.match(await p.innerText('#sheet'),/影响 2 个站点/)
  await shot('confirm')
  await p.setViewportSize({width:375,height:812})
  assert(await p.evaluate(()=>document.querySelector('.sheetBody').scrollWidth<=document.querySelector('.sheetBody').clientWidth))
  await p.setViewportSize({width:1440,height:1000})
  await click('confirmTraffic');await dialogClosed();await ready()
  await p.waitForSelector('#toast:empty',{state:'attached'})
  await shot('apps')
  assert.equal((await visit('shop'))[0],503)
  assert.equal((await visit('api'))[0],503)
  assert.deepEqual(await visit('docs'),[200,'catalog 1'])
  assert.equal(docker('inspect','-f','{{.State.Running}}',name('orders')),'true')
  const stale=await p.evaluate(async()=>{
   try{await request('docker-access',{service:'orders-api',paused:false,revision:0,baseRev:rev},'PUT')}catch(e){return e.status}
  })
  assert.equal(stale,409)
  console.log('service name forwarding, site rules, two domains paused, separate app unaffected, stale changes rejected')
  docker('rm','-f',name('orders'))
  const maintenance=await p.evaluate(async()=>{
   const original=rev
   const update=change('维护期间修改限流','检查暂停的应用不需要在线')
   update.document.sites[0].speed++
   await publish(update,'sites','')
   const restore=change('回滚维护期间的修改','验证暂停状态')
   restore.sourceRev=original
   await publish(restore,'sites','')
   return state.dockerAccess['orders-api'].paused
  })
  assert.equal(maintenance,true)
  assert.equal((await visit('shop'))[0],503)
  console.log('rule publish and rollback while backend offline did not reopen access')
  docker('compose','up','--force-recreate','--no-build','-d','waf')

  await login();await click('go','sites');await click('policy','s1')
  assert.match(await p.innerText('.dockerTraffic'),/已暂停访问/)
  await shot('paused')
  assert.equal((await visit('shop'))[0],503)
  await click('appTraffic');await click('confirmTraffic')
  await p.waitForSelector('#sheet .formError:not(:empty)')
  assert.equal((await visit('api'))[0],503)
  runApp('holder','holder')
  const replacement=runApp('orders','orders-api')
  assert.notEqual(initialIP,replacement)
  await click('confirmTraffic');await dialogClosed();await ready()
  assert.deepEqual(await visit('shop'),[200,'orders-api 1'])
  assert.equal((await visit('shop','/login'))[0],403)
  assert.equal((await visit('docs'))[0],200)
  await shot('active')
  docker('rm','-f',name('orders'))
  runApp('holder2','holder2')
  const liveIP=runApp('orders','orders-api')
  assert.notEqual(liveIP,replacement)
  await p.waitForFunction(async()=>{const status=await request('status');return status.events.some(e=>e.reason==='app_paused'&&e.local===503)})
  assert.deepEqual(await visit('api'),[200,'orders-api 1'])
  const log=await p.evaluate(async()=> (await request('audit')).filter(r=>r.reason==='docker_access'))
  assert.equal(log.length,2)
  console.log('live DNS re-resolution, maintenance event and access audit OK')
  assert.equal(await p.evaluate(()=>state.lost),0)
  assert.deepEqual(errors,[])
  console.log('WAF recreated, pause persisted, unavailable resume refused, backend IP changed, rules retained')
 } catch(e){
  console.error(docker('compose','logs','--tail','4','waf'))
  console.error((await p.innerText('body').catch(()=>'' )).slice(-320),errors)
  throw e
 } finally {await browser.close()}
}
run().catch(e=>{console.error(e.message.slice(0,300),e.stack.split('\n').filter(l=>l.includes('traffic.cjs')).join('\n'));process.exitCode=1})
