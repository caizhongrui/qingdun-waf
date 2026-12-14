const {chromium}=require('playwright-core'),http=require('http'),{execFileSync}=require('child_process'),assert=require('assert');
(async()=>{
 const base=process.env.QD_TEST_HOME,app=base+'/waf',path=base+'/data';
 assert(base&&base.endsWith('/browser-test'))
 const key=execFileSync(app,['console','-data',path],{timeout:3000}).toString().split('\n')[1].split(' ').pop()
 let seen=0
 const origin=http.createServer((req,res)=>{seen++;res.end('ok')});origin.listen(19881,'127.0.0.1')
 const browser=await chromium.launch({headless:true,executablePath:process.env.CHROME||'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'})
 const p=await browser.newPage({viewport:{width:1440,height:960},reducedMotion:'reduce'})
 p.setDefaultTimeout(4200)
 const errors=[]
 p.on('pageerror',e=>{console.log('error',e.message,e.stack.slice(0,250));errors.push(e.message)})
 p.on('console',msg=>{if(msg.type()==='error')console.log(msg.text().slice(0,240))})
 p.on('response',async r=>{if(r.status()>=400)console.log(r.url(),(await r.text()).slice(0,200))})
 const action=(op,id)=>p.locator('[data-do="'+op+'"]'+(id?'[data-id="'+id+'"]':'')+':visible').first().click()
 const waitFor=v=>p.waitForFunction(v)
 const gateway=()=>new Promise((resolve,reject)=>http.get('http://127.0.0.1:19880/login',{headers:{Host:'portal.example.com','X-Forwarded-For':'192.0.2.10','X-Forwarded-Proto':'https','User-Agent':'Client/1.0','Accept':'text/html'}},res=>{res.resume();resolve(res.statusCode)}).on('error',reject))
 try{
 await p.goto('http://127.0.0.1:19890/')
 await p.fill('#code',key);await p.click('#login .submit');await waitFor(()=>typeof csrf==='string'&&csrf&&state.os)
 const rev=await p.evaluate(()=>state.runningRev);console.log('start',rev)
 if(rev===0){
 await action('add');await p.check('[name=entry][value=proxy]');await action('step2')
 await p.fill('#host','portal.example.com');await p.fill('#origin','http://127.0.0.1:19881');await action('checkSite')
 await p.waitForSelector('[data-do=publishSite]')
 assert.match(await p.innerText('#sheet'),/转发目标地址/)
 await action('publishSite')
 await waitFor(()=>state.runningRev===1)
 }
 if(rev>0){await action('go','sites');await action('policy')}
 if(rev<2){
 await action('addSiteRule');await action('fillExample','combo');await action('openRuleTest');await waitFor(()=>document.querySelector('.labResult'))
 console.log((await p.locator('#liveResult').innerText()).slice(0,180))
 await action('backEditor');await action('fillExample','login')
 await p.check('input[name=customAction][value=block]');await action('reviewSiteRule');await action('commit');await waitFor(()=>state.runningRev===2)
 }
 if(rev<3){
 assert.equal(await gateway(),200);assert.equal(seen,1)
 await action('toggleAccess');await p.check('input[name=mode][value=block]');await action('policyCheck');await p.check('#ack');await action('commit');await waitFor(()=>state.runningRev===3)
 }
 const before=seen;assert.equal(await gateway(),403);assert.equal(seen,before)
 await p.waitForTimeout(600);await p.reload();await waitFor(()=>state.runningRev>=3)
 await p.screenshot({path:base+'/dashboard.png'})
 await action('go','events');await action('event');await action('newCase');await action('makeCase');await p.fill('#reason','已核对业务样本');await p.selectOption('#conclusion','保留原判');await action('conclude');await waitFor(()=>!working)
 await p.keyboard.press('Escape')
 await action('go','sites');await action('policy')
 await p.screenshot({path:base+'/policy.png'})
 console.log('site gateway events case OK')
 await action('openBans');await p.fill('#blockIP','192.0.2.10');await action('reviewBan');await action('confirmBan');await waitFor(()=>state.bans.length)
 console.log('ban OK')
 await p.keyboard.press('Escape')
 await action('go','versions');await action('rollback','2');await p.fill('#reason','验收回滚');await action('commit')
 await waitFor(()=>state.runningRev>3);console.log('rollback OK')
 const result=await p.evaluate(async()=>({audit:await request('audit'),cases:await request('cases')}))
 assert(result.audit.some(x=>x.reason==='review')&&result.audit.some(x=>x.reason==='ban')&&result.audit.some(x=>x.reason==='rollback'))
 assert(result.cases[0].rule.startsWith('U'))
 await action('go','hub');await action('systemCard','audit')
 await p.waitForSelector('#sheet[open] table')
 console.log('audit and case target OK')
 const cli=(...args)=>execFileSync(app,[...args,'-data',path],{timeout:20000}).toString()
 const file=base+'/check.json'
 require('fs').writeFileSync(file,cli('export'))
 assert.match(cli('doctor'),/连接/)
 assert.match(cli('check',file),/预检通过/)
 assert.match(cli('apply',file,'--base','4'),/R5.*confirmed/)
 assert.match(cli('rollback','R2','--base','5'),/R6.*confirmed/)
 assert.match(cli('status'),/运行 R6/)
 console.log('CLI OK')
 await p.reload(); await waitFor(()=>state.runningRev===6)
 await action('go','sites');await action('policy');await action('pickSiteRule','944')
 await action('publishSiteRules');await action('commit');await waitFor(()=>state.runningRev===7)
 assert.equal(await p.evaluate(()=>sites[0].builtinIds.length),146)
 await action('hubOpen','cc')
 await p.check('[name=hubMode][value=observe]')
 await action('saveFeature');await action('commit');await waitFor(()=>state.runningRev===8)
 console.log('site builtin selection and CC OK')
 await action('addSiteRule');await action('fillExample','combo');await action('reviewSiteRule');await action('commit')
 await waitFor(()=>state.runningRev===9)
 console.log('combined custom publish OK')
 const makeCert=n=>{
  const crt=base+'/cert'+n+'.pem',key=base+'/key'+n+'.pem'
  execFileSync('openssl',['req','-x509','-newkey','rsa:2048','-nodes','-keyout',key,'-out',crt,'-days','3','-subj','/CN=test.example.com','-addext','subjectAltName=DNS:test.example.com'],{stdio:'ignore'})
  return {crt,key}
 }
 const tlsCheck=cert=>new Promise((resolve,reject)=>{
  const ca=require('fs').readFileSync(cert.crt)
  const expected=new (require('crypto').X509Certificate)(ca).fingerprint256
  require('https').get({hostname:'127.0.0.1',port:19843,servername:'test.example.com',ca,agent:false,headers:{Host:'test.example.com',Accept:'text/html','User-Agent':'Client/1.0'}},res=>{
   const fp=res.socket.getPeerCertificate().fingerprint256
   res.resume()
   if(res.statusCode!==200||fp!==expected)return reject(Error('TLS certificate mismatch'))
   resolve()
  }).on('error',reject)
 })
 const first=makeCert(1),second=makeCert(2)
 await action('go','sites'); await action('add');await p.check('[name=entry][value=direct]');await action('step2')
 await p.fill('#host','test.example.com');await p.fill('#origin','http://127.0.0.1:19881')
 await p.setInputFiles('#serverCrt',first.crt);await p.setInputFiles('#serverKey',first.key)
 await action('checkSite');await action('publishSite');await waitFor(()=>state.runningRev===10)
 await tlsCheck(first)
 await action('hubOpen','cert')
 await p.setInputFiles('#replaceCrt',second.crt);await p.setInputFiles('#replaceKey',second.key)
 await action('replaceCert');await action('commit');await waitFor(()=>state.runningRev===11)
 await tlsCheck(second)
 console.log('HTTPS onboarding and live certificate replacement OK')
 assert(!errors.length)
 }catch(err){console.log((await p.locator('body').innerText()).slice(-450),err.message.slice(0,360));process.exitCode=1}
 finally{await browser.close();origin.close()}
})()
