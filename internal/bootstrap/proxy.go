package bootstrap

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"qingdun/internal/app/release"
	setup "qingdun/internal/connect"
	"qingdun/internal/domain"
	"qingdun/packaging"
)

// The UI can only confirm a locally computed plan for an already published
// site. File locations, detector address and process arguments are host-owned.
type proxyRequest struct {
	Panel      bool   `json:"panel,omitempty"`
	Container  string `json:"container"`
	Site       string `json:"site"`
	Revision   int64  `json:"revision"`
	Confirm    string `json:"confirm"`
	InstallNJS bool   `json:"installNjs"`
}
type proxyPreview struct {
	panel                 bool
	peer                  string
	container, site       string
	revision              int64
	install               bool
	digest, session, code string
	until                 time.Time
}
type proxyResult struct {
	Panel      bool              `json:"panel,omitempty"`
	Peer       string            `json:"peer,omitempty"`
	Detector   string            `json:"detector,omitempty"`
	Module     string            `json:"module,omitempty"`
	Container  string            `json:"container,omitempty"`
	Temporary  bool              `json:"temporary,omitempty"`
	State      string            `json:"state"`
	Nginx      string            `json:"nginx,omitempty"`
	NJS        string            `json:"njs,omitempty"`
	InstallNJS bool              `json:"installNjs,omitempty"`
	Scope      string            `json:"scope"`
	Count      int               `json:"count"`
	Reload     bool              `json:"reload"`
	Token      string            `json:"token,omitempty"`
	Backups    map[string]string `json:"backups,omitempty"`
}

func (a *Admin) proxyConnect(w http.ResponseWriter, r *http.Request, session string, local bool) {
	if !a.canConnect(r, local) {
		bad(w, 403, "请通过 HTTPS 或在轻盾主机上打开控制台，再操作本机代理。")
		return
	}
	var req proxyRequest
	if !read(w, r, &req) {
		return
	}
	result, err := a.configureProxy(session, req)
	if err != nil {
		var path *os.PathError
		switch {
		case errors.Is(err, release.Conflict):
			bad(w, 409, "预览已失效或配置已变化，请重新检查后再接入。")
		case errors.As(err, &path):
			if len(result.Backups) > 0 {
				send(w, 500, map[string]any{"error": "恢复原配置失败，请检查代理目录中的备份。", "backups": result.Backups})
			} else {
				bad(w, 422, "无法读写本机代理配置，请核对配置路径和目录权限。")
			}
		default:
			bad(w, 422, err.Error())
		}
		return
	}
	send(w, 200, result)
}

func (a *Admin) configureProxy(session string, req proxyRequest) (proxyResult, error) {
	var result proxyResult
	s := a.Service
	s.Mu.Lock()
	defer s.Mu.Unlock()
	if req.Revision != s.Gate.Rev() || req.Revision < 1 {
		return result, release.Conflict
	}
	var site domain.Site
	for _, item := range s.Doc.Sites {
		if item.ID == req.Site {
			site = item
			break
		}
	}
	if !site.Plugin() {
		return result, errors.New("请先发布使用已有反向代理的站点")
	}
	if req.Panel {
		return a.configurePanel(session, req, site)
	}
	if req.Container != "" {
		return a.configureContainer(session, req, site)
	}
	if s.Options.Docker || site.Proxy != "127.0.0.1" || (s.Options.Bind != "127.0.0.1" && s.Options.Bind != "0.0.0.0") {
		return result, errors.New("代理与轻盾不共用本机检测地址，请在代理主机运行独立接入命令")
	}
	if req.Confirm != "" && (!equal(session, a.proxy.session) || !equal(req.Confirm, a.proxy.code) || !time.Now().Before(a.proxy.until)) {
		return result, release.Conflict
	}
	opts := setup.Options{Connection: packaging.Connection{Site: site.Host, Adapter: site.Entry, Detector: fmt.Sprintf("127.0.0.1:%d", s.Options.Proxy)}}
	opts.InstallNJS = req.InstallNJS
	p, err := setup.Prepare(opts)
	if err != nil {
		return result, err
	}
	digest := domain.Hash([]any{p.Digest(), req.Revision, site.ID})
	result = proxyResult{State: "preview", Scope: p.Summary, Count: p.Count(), Reload: p.Reloads(), Nginx: p.Nginx, NJS: p.NJS, InstallNJS: p.NeedsNJS()}
	if req.Confirm == "" {
		a.proxy = proxyPreview{}
		if p.Existing {
			result.State = "present"
			return result, nil
		}
		result.Token = domain.ID()
		a.proxy = proxyPreview{digest: digest, session: session, code: result.Token, until: time.Now().Add(5 * time.Minute)}
		return result, nil
	}
	last := a.proxy
	a.proxy = proxyPreview{}
	if !equal(last.digest, digest) || p.Existing || req.InstallNJS != p.NeedsNJS() {
		return result, release.Conflict
	}
	audit := func(step, msg string) error {
		_, e := s.DB.Config.Exec("INSERT INTO audit_log(actor,step,reason_code,summary,at_ms) VALUES('local',?,'proxy_connect',?,?)", step, site.Entry+" · "+site.Host+" · "+msg, time.Now().UnixMilli())
		return e
	}
	action := "已确认自动接入"
	if p.NeedsNJS() {
		action += " · " + p.NJS
	}
	if audit("accepted", action) != nil {
		return result, errors.New("无法记录接入操作，未修改代理配置")
	}
	result.Backups, err = p.Apply(nil)
	if err != nil {
		_ = audit("failed", "接入失败，请检查代理配置和备份")
		return result, err
	}
	result.State = "prepared"
	msg := "配置已写入，等待代理重新加载"
	if p.Reloads() {
		result.State = "reload_requested"
		msg = "已请求代理重载，请核对检测记录"
	}
	if p.NeedsNJS() {
		result.NJS = "已安装并通过加载检查"
		msg += " · 已安装 njs"
	}
	if audit("committed", msg) != nil {
		result.State = "audit_incomplete"
	}
	return result, nil
}
