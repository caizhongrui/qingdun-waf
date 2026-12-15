package bootstrap

import (
	"errors"
	"net/http"
	"qingdun/internal/app/release"
	setup "qingdun/internal/connect"
	"qingdun/internal/domain"
	"time"
)

var noPanel = errors.New("未找到宝塔 Nginx。请确认轻盾启动器与宝塔在同一台 Linux 主机上。")

// Caller holds the release lock. The address is read from the receiving
// socket. Neither the API client nor the launcher can propose a trusted IP.
func (a *Admin) panelPeer() (peer, addr string, err error) {
	peer, err = a.Service.Bindings.MeasurePeer(func(nonce string) error {
		r, e := a.dockerCall(setup.DockerRequest{Panel: true, Challenge: nonce})
		if e != nil {
			return e
		}
		if !r.Panel {
			return noPanel
		}
		addr = r.Detector
		return nil
	})
	return
}

func (a *Admin) detectPanel(w http.ResponseWriter, r *http.Request, local bool) {
	// This authenticated endpoint accepts no site, destination or action.
	// The HTTP client may measure the fixed detector but cannot apply a plan.
	localConfirm := !a.canConnect(r, local)
	var empty struct{}
	if !read(w, r, &empty) {
		return
	}
	a.Service.Mu.Lock()
	defer a.Service.Mu.Unlock()
	peer, addr, err := a.panelPeer()
	if errors.Is(err, noPanel) {
		send(w, 200, map[string]bool{"available": false})
		return
	}
	if err != nil {
		bad(w, 422, err.Error())
		return
	}
	send(w, 200, map[string]any{"available": true, "proxy": peer, "detector": addr, "localConfirm": localConfirm})
}

// A one-use preview covers the measured source, mapping, exact site, config
// files, engine and running release. Recheck all of them before writing.
func (a *Admin) configurePanel(session string, req proxyRequest, site domain.Site) (proxyResult, error) {
	s := a.Service
	var out proxyResult
	if site.Entry != "nginx" || req.Container != "" || req.InstallNJS {
		return out, errors.New("请为宝塔选择 Nginx 插件接入。")
	}
	last := a.proxy
	a.proxy = proxyPreview{}
	apply := req.Confirm != ""
	if apply && (!last.panel || !equal(req.Confirm, last.code) || !equal(last.session, session) || last.site != site.ID || last.revision != req.Revision || !time.Now().Before(last.until)) {
		return out, release.Conflict
	}
	peer, addr, err := a.panelPeer()
	if err != nil {
		return out, err
	}
	if apply && peer != last.peer {
		return out, release.Conflict
	}
	q := setup.DockerRequest{Panel: true, Site: site.Host}
	info, err := a.dockerCall(q)
	if err != nil {
		return out, err
	}
	if !info.Panel || info.Detector != addr || info.Digest == "" {
		return out, release.Conflict
	}
	out = proxyResult{State: "preview", Panel: true, Peer: peer, Detector: addr, Module: info.Module, Nginx: info.Nginx, Scope: info.Scope, Count: info.Count, Reload: !info.Existing}
	if !apply {
		out.Token = domain.ID()
		a.proxy = proxyPreview{panel: true, peer: peer, digest: info.Digest, session: session, code: out.Token, until: time.Now().Add(5 * time.Minute), site: site.ID, revision: req.Revision}
		return out, nil
	}
	if !equal(last.digest, info.Digest) {
		return out, release.Conflict
	}
	audit := func(step, text string) error {
		_, e := s.DB.Config.Exec("INSERT INTO audit_log(actor,step,reason_code,summary,at_ms) VALUES('local',?,'proxy_connect',?,?)", step, "宝塔 Nginx · "+site.Host+" · "+text, time.Now().UnixMilli())
		return e
	}
	if audit("accepted", "已确认自动识别的代理来源和站点配置") != nil {
		return out, errors.New("无法记录操作，未修改配置。")
	}
	if err = s.SetNginxPeerLocked(site.ID, peer); err != nil {
		_ = audit("failed", "未能确认可信代理配置")
		return out, err
	}
	q.Expected = info.Digest
	result, err := a.dockerCall(q)
	if err == nil && (!result.Panel || result.Digest != info.Digest) {
		err = release.Conflict
	}
	if err != nil {
		_ = audit("failed", "接入未确认，请重新检查宝塔配置")
		if peer != site.Proxy {
			if rollback := s.SetNginxPeerLocked(site.ID, site.Proxy); rollback != nil {
				return out, errors.New("接入未确认，可信代理未能自动恢复。请检查本站配置版本和宝塔备份。")
			}
		}
		return out, err
	}
	out.State = "reload_requested"
	if result.Existing {
		out.State = "present"
	}
	out.Backups = result.Backups
	if audit("committed", "检测连接已验证 · "+info.Module) != nil {
		out.State = "audit_incomplete"
	}
	return out, nil
}
