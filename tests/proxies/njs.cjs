const {chromium}=require('playwright-core')
const {execFileSync,spawnSync}=require('node:child_process')
const assert=require('node:assert/strict')
const fs=require('node:fs')
const {QD_NJS_CT:ct,QD_NJS_TEST:dir,QD_NJS_ARCHIVE:archive,QD_NJS_PORT:port,QD_NJS_APP:app}=process.env
assert.match(ct,/^qd-njs\.[a-z0-9]+$/)
const host='shop.example.test'
const cmd=(...args)=>execFileSync('docker',['exec',ct,'/waf',...args,'-data','/tmp/qddata'],{encoding:'utf8'}).trim()
const get=async()=>assert.equal(await (await fetch('http://'+app+'/')).text(),'works')
function unchanged(){
 assert.equal(fs.readFileSync(dir+'/before','utf8'),fs.readFileSync(dir+'/nginx.conf','utf8'))
 assert(!fs.readdirSync(dir).some(f=>f.startsWith('qingdun-')||f.endsWith('.bak')))
}
async function test(){
 const browser=await chromium.launch({headless:true,executablePath:process.env.CHROME||'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'})
 const page=await browser.newPage({viewport:{width:1366,height:825},ignoreHTTPSErrors:true})
 page.setDefaultTimeout(10000)
 const click=op=>page.locator('[data-do="'+op+'"]:visible').first().click()
 const wait=async(text,timeout=12000)=>{
  await page.waitForFunction(str=>!working&&document.querySelector('#sheet')?.innerText.includes(str),text,{timeout})
 }
 const snap=async name=>{if(process.env.QD_CAPTURE)await page.screenshot({path:process.env.QD_CAPTURE+'/'+name+'.png'})}
 try{
  await get()
  await page.goto('https://127.0.0.1:'+port)
  await page.fill('#code',cmd('console').split('\n')[1].split(' ').pop())
  await page.click('#login .submit')
  await page.waitForSelector('.topbar .user')
  await page.waitForFunction(()=>typeof state!=='undefined'&&!!state.document&&!working)
  await click('add');await click('step2')
  await page.fill('#host',host);await click('checkSite');await click('publishSite')
  await wait('安装 njs 并接入')
  assert.match(await page.innerText('#sheet'),/本机缓存安装 njs 1\.0\.2/)
  unchanged()
  const unapproved=spawnSync('docker',['exec',ct,'/waf','connect','-site',host,'-apply','-data','/tmp/qddata'],{encoding:'utf8'})
  assert.equal(unapproved.status,1)
  assert.match(unapproved.stderr,/-install-njs/)
  assert.equal(await page.evaluate(async()=>{
    try{await request('proxy-connect',{...proxyPreview,installNjs:false});return 0}catch(e){return e.status}
  }),409)
  unchanged()
  await click('applyProxy');await wait('预览已失效')
  await click('checkProxy');await wait('安装 njs 并接入')
  await click('applyProxy');await wait('完整性校验失败')
  unchanged();await get()
  console.log('Read-only preview, consent, integrity failure, unchanged origin OK')
  assert.match(archive,/^\/tmp\/qd-cache\/nginx-module-njs_[\w.\x7e+-]+\.deb$/)
  execFileSync('docker',['exec',ct,'rm',archive])
  if(process.env.QD_TEST_NJS_DEB)execFileSync('docker',['cp',process.env.QD_TEST_NJS_DEB,ct+':'+archive])
  await click('checkProxy');await wait('安装 njs 并接入')
  assert.match(await page.innerText('#sheet'),process.env.QD_TEST_NJS_DEB?/本机缓存安装/:/nginx\.org 安装/)
  await snap('njs-install')
  await click('applyProxy');await page.waitForFunction(()=>!working && document.querySelector('#sheet')?.innerText.match(/已安装并通过加载检查|自动接入未确认/),null,{timeout:55000});assert.match(await page.innerText('#sheet'),/已安装并通过加载检查/)
  await snap('njs-result')
  await page.waitForTimeout(550)
  await get()
  const response=await fetch('http://'+app+'/hello',{method:'POST',headers:{'Content-Type':'application/json'},body:'{'})
  assert.equal(response.status,400)
  assert(response.headers.get('X-WAF-Request-ID'))
  assert.match(cmd('connect','-site',host,'-apply'),/已存在/)
  assert.equal(fs.readFileSync(dir+'/nginx.conf','utf8').match(/load_module /g).length,1)
  execFileSync('docker',['exec',ct,'sh','-c','kill -TERM $(cat /tmp/qd/waf.pid)'])
  await page.waitForTimeout(500)
  await get()
  assert.equal((await fetch('http://'+app+'/hello',{method:'POST',headers:{'Content-Type':'application/json'},body:'{'})).status,200)
  console.log('Nginx + real UI: install, reload, active inspection, reuse and fail-open OK')
 }catch(e){
   console.error((await page.locator('body').innerText()).slice(-550))
   throw e
 }finally{await browser.close()}
}
test().catch(e=>{console.error(e.message.slice(0,260));process.exitCode=1})
