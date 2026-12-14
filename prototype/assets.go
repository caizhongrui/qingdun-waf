// Package prototype embeds the original offline console. The running service switches
// the data provider before boot so that it can never start with sample sites.
package prototype

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync"
)

//go:embed index.html
var src string

//go:embed live.js
var live string

//go:embed login.html
var loginTemplate string

//go:embed login-art.svg
var loginIllustration []byte

// Serve the same offline illustration as the HTML preview, with no subrequests.
var login = func() string {
	page := strings.Replace(loginTemplate, `src="login-art.svg"`, `src="data:image/svg+xml;base64,`+base64.StdEncoding.EncodeToString(loginIllustration)+`"`, 1)
	if runtime.GOOS == "windows" {
		page = strings.ReplaceAll(page, `./waf console`, `.\waf.exe console`)
	}
	return page
}()

var render = sync.OnceValues(func() (string, string) {
	const prefix = "\nreset();\n"
	a, b, found := strings.Cut(src, prefix)
	if !found {
		panic("missing console entrypoint")
	}
	_, tail, ok := strings.Cut(b, "</script>")
	if !ok {
		panic("missing console scripts")
	}
	page := a + "\n" + live + "\n</script>"
	for _, change := range [][2]string{
		{"eventOf(c.event)", "caseEvent(c)"},
		{"const ruleName=id=>ruleInfo[id]?ruleInfo[id].title+' · '+id:id;", "const ruleName=id=>ruleInfo[id]?ruleInfo[id].title+' · '+id:id?.startsWith('U')?esc(nameFor(id)):esc(id||'其他检查');"},
		{"依赖版本请在「防护引擎更新」单独回退。", "引擎和规则库版本随程序更新。"},
		{"connect-src 'none'", "connect-src 'self'"},
		{"const now=()=>nowBase+(Date.now()-started);", "const now=()=>Date.now();"},
		{"const ingress=s=>s.entry==='direct'?'HTTPS · 443':'HTTP · 9080';", "const ingress=s=>s.entry==='direct'?'HTTPS · '+state.options.HTTPS:'HTTP · '+state.options.Proxy;"},
		{"const metricCount=(s,j)=>", "const metricCount=(s,j)=>realCount(s.id,j);const exampleCount=(s,j)=>"},
		{"const growth=j=>", "const growth=j=>realGrowth(j);const demoGrowth=j=>"},
		{"const cur=series(signal,count),prev=series(reference,count/(1+growth(metric)/100));", "const cur=trend(metric,0),prev=trend(metric,1);"},
		{"const timeAt=i=>nowBase-18000", "const timeAt=i=>now()"},
		{"const d=curve(wave[j].map((v,i,a)=>[2+i*96/(a.length-1),n?39-v:38]));", "const values=trend(j,0);const d=curve(values.map((v,i)=>[2+i*2,38-32*v/Math.max(1,...values)]));"},
		{"prior=selected().some(s=>s.stats[j])", "prior=selected().some(s=>realCount(s.id,j,1))"},
		{"const n=total(1),mix=siteId", "const n=total(1),mix=distributionData(),exampleMix=siteId"},
		{"mix[0]+=adjust;mix[1]-=adjust;", ""},
		{"const reasons=['SQL 注入','跨站脚本','路径异常','方法异常','命令注入']", "const reasons=['SQL 注入','跨站脚本','路径遍历与文件访问','请求方法检查','其他']"},
		{"规则拦截分布", "规则拦截分布 · 近期明细"},
		{"原型仅保留少量脱敏记录，图表展示模拟全量统计。", "仅保存必要的安全明细。正常转发计入请求总量。"},
		{"条示例记录", "条近期记录"},
		{"模拟检查通过，确认后将创建配置", "检查通过，确认后将创建配置"},
		{"示例证书 · 有效", "已校验证书与域名"},
		{"示例规则包和业务兼容性样本检查通过", "已加载所选内置规则。请用正常请求验证是否误报"},
		{"演示发布仅更新本页数据，不会修改 DNS、端口或代理配置。", "发布后 WAF 会开始接收请求。请先验证网站能正常访问，再调整 DNS 或代理设置。"},
		{"模拟检查通过 · ", "发布前将再次检查 · "},
		{"拦截前确认 · 模拟证据", "拦截前确认"},
		{"关键样本与回调通过，已覆盖高峰场景", "请核对关键样本、回调及高峰流量"},
		{"无待处理复核、检查缺口或日志丢失", "请检查待复核项、检查缺口和日志丢失"},
		{"演示不会改变真实流量，可从「配置版本」回滚。", "发布会影响真实流量，可从「配置版本」回滚。"},
		{"['941100','942100'].includes(e.rule)", "['941100','942100','944130'].includes(e.rule)"},
		{"if(k==='bot'||k==='cc'&&s.kind!=='JSON API')", "if(k==='bot')"},
		{"按示例事件的主规则计数", "按近期事件的主规则计数"},
		{"仅展示脱敏事件样本", "仅展示脱敏事件"},
		{"输入样本，留空表示未提供", "输入脱敏样本，留空表示未提供"},
		{"${v-.55} ${100.55-v}", "${Math.max(0,v-.55)} ${100.55-v}"},
		{"path+=` C${x+(u-a[0])/6},${y+(v-a[1])/6} ${u-(b[0]-x)/6},${v-(b[1]-y)/6} ${u},${v}`", "path+=` L${u},${v}`"},
		{"样本取自本站近 24 小时的演示事件", "样本取自本站近期安全事件"},
		{"样本只在当前页面内存中处理", "样本交由 WAF 服务处理"},
		{"图表采用模拟汇总值，安全事件列表仅展示脱敏样本。", "图表按分钟汇总，明细仅保存需关注的事件。"},
		{"防护依赖由演示包维护", "使用随程序发布的固定规则包"},
		{"<span>演示模式</span>", ""},
		{"'edge-01'", "'当前节点'"},
		{"['941100','942100','944130'].includes(e.rule)", "e.version===rev&&['941100','942100','944130'].includes(e.rule)"},
		{"内置规则命中排行", "规则命中排行"},
		{"仅在当前演示内有效，不会发送消息或连接设备。", "暂未开放的功能不会影响运行配置。"},
	} {
		page = strings.ReplaceAll(page, change[0], change[1])
	}
	_, script, _ := strings.Cut(page, "<script>")
	script, _, _ = strings.Cut(script, "</script>")
	sum := sha256.Sum256([]byte(script))
	return page + tail, "default-src 'none'; script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "' 'wasm-unsafe-eval'; style-src 'unsafe-inline'; img-src data:; worker-src blob:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"
})

var dockerLogin = func() string {
	page := strings.ReplaceAll(login, "./waf console", "docker compose exec waf waf console")
	page = strings.ReplaceAll(page, "在 WAF 服务器上运行下方命令获取登录码。", "在轻盾的 Compose 目录运行下方命令。")
	page = strings.ReplaceAll(page, `id="hostHelp"`, `id="hostHelp" hidden`)
	page = strings.ReplaceAll(page, "请在 WAF 服务器的程序目录中运行", "请在轻盾的 Compose 目录中运行")
	return strings.ReplaceAll(page, "在 WAF 服务器上查看轻盾的启动窗口，或在程序所在目录运行", "在服务器上进入轻盾的 Compose 目录，运行")
}()

func Page(w http.ResponseWriter, authenticated, passwordSet, docker bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if !authenticated {
		page := login
		if docker {
			page = dockerLogin
		}
		if passwordSet {
			page = strings.Replace(login, `data-password="off"`, `data-password="on"`, 1)
		}
		io.WriteString(w, page)
		return
	}
	page, csp := render()
	w.Header().Set("Content-Security-Policy", csp)
	io.WriteString(w, page)
}
