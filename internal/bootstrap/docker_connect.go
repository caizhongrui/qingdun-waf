package bootstrap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"qingdun/internal/app/release"
	setup "qingdun/internal/connect"
	"qingdun/internal/domain"
)

// The helper is run by the operator on the Docker host. stdin/stdout over
// docker exec is the only link. There is no public agent port or socket mount.
type linkHello struct {
	Port    int
	Message string
}

func DockerConsole(ctx context.Context) error {
	bin, err := setup.LocalDocker(ctx)
	if err != nil {
		return err
	}
	find := func() (string, error) {
		out, e := exec.CommandContext(ctx, bin, "compose", "ps", "--status", "running", "-q", "waf").Output()
		if e != nil {
			return "", errors.New("找不到轻盾 Compose 项目，请在解压包目录中启动。")
		}
		return strings.TrimSpace(string(out)), nil
	}
	id, err := find()
	if err != nil {
		return err
	}
	if id == "" {
		fmt.Println("正在启动轻盾 Docker 服务…")
		// A failed first start can leave a created container with stale port
		// bindings. Let Compose apply .env changes while keeping its data volume.
		start := exec.CommandContext(ctx, bin, "compose", "up", "-d", "--build", "waf")
		start.Stdout, start.Stderr = os.Stdout, os.Stderr
		if err = start.Run(); err != nil {
			return errors.New("轻盾启动失败，请查看上方 Docker 错误。若端口被占用，可在 .env 中设置管理端口 QD_ADMIN_PORT=19090 或本机检测端口 QD_CHECK_PORT=19080 后重试。")
		}
		id, err = find()
	}
	if err != nil || !setup.ContainerID(id) {
		return errors.New("未找到唯一的轻盾容器。")
	}
	cmd := exec.CommandContext(ctx, bin, "exec", "-i", id, "/usr/local/bin/waf", "docker-link")
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() { in.Close(); cmd.Wait() }()
	scan := bufio.NewScanner(out)
	scan.Buffer(make([]byte, 4096), 128<<10)
	var hello linkHello
	if !scan.Scan() || json.Unmarshal(scan.Bytes(), &hello) != nil || hello.Port < 1 || hello.Port > 65535 {
		return errors.New("无法连接轻盾容器，请确认已启动支持页面接入的版本。")
	}
	fmt.Print(hello.Message)
	fmt.Println("Docker 接入已就绪。请保留此窗口，关闭后已接入的站点仍可工作。")
	host := setup.DockerHost{WAF: id, Port: hello.Port}
	for scan.Scan() {
		var q setup.DockerRequest
		if json.Unmarshal(scan.Bytes(), &q) != nil {
			return errors.New("容器接入请求无效。")
		}
		attempt, cancel := context.WithTimeout(ctx, 105*time.Second)
		result, e := host.Run(attempt, q)
		cancel()
		if e != nil {
			result = setup.DockerResult{Error: e.Error()}
		}
		if err = json.NewEncoder(in).Encode(result); err != nil {
			return errors.New("Docker 接入连接已关闭。")
		}
	}
	return scan.Err()
}

func RelayDocker(dir, mode string) error {
	var c net.Conn
	var err error
	for i := 0; i < 40; i++ {
		c, err = connect(dir)
		if err == nil {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err != nil {
		return errors.New("轻盾容器尚未就绪，请检查服务状态。")
	}
	defer c.Close()
	if _, err = io.WriteString(c, mode+"\n"); err != nil {
		return err
	}
	go func() { _, _ = io.Copy(c, os.Stdin); c.Close() }()
	_, err = io.Copy(os.Stdout, c)
	return err
}

func (a *Admin) attachDocker(c net.Conn) {
	a.dockerMu.Lock()
	defer a.dockerMu.Unlock()
	c.SetDeadline(time.Time{})
	if err := json.NewEncoder(c).Encode(linkHello{Port: a.Service.Options.Proxy, Message: a.Issue()}); err != nil {
		c.Close()
		return
	}
	if a.connector != nil {
		a.connector.Close()
	}
	a.connector = c
}

func (a *Admin) canConnect(r *http.Request, local bool) bool {
	if local || r.TLS != nil {
		return true
	}
	if !a.Service.Options.Docker {
		return false
	}
	// Docker Desktop may translate the TCP peer to the bridge gateway. In
	// that case require the short-lived local-console OTP privilege as well.
	host, _, _ := net.SplitHostPort(r.Host)
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Now().Before(a.resetUntil) && equal(a.csrf, r.Header.Get("X-CSRF-Token"))
}

func (a *Admin) dockerCall(q setup.DockerRequest) (setup.DockerResult, error) {
	var result setup.DockerResult
	a.dockerMu.Lock()
	defer a.dockerMu.Unlock()
	opts := a.Service.Options
	link := &a.connector
	if q.Panel && a.panelConnector != nil {
		link = &a.panelConnector
	}
	if *link == nil {
		if opts.Docker {
			if q.Panel {
				return result, errors.New("未连接宝塔助手。请在宝塔服务器上用原账号重新运行新版 Docker 一键安装程序，选择启用宝塔助手，再点「重新检测」。")
			}
			return result, errors.New("请在宿主机打开免安装包里的「启动 Docker 轻盾」，保持窗口开启后重试。")
		}
		if q.Panel && os.Geteuid() != 0 {
			if _, err := os.Stat("/www/server/nginx/sbin/nginx"); err == nil || os.IsPermission(err) {
				return result, errors.New("未连接宝塔助手。请在服务器上运行 sudo waf panel-helper --setup，启用后点「重新检测」。")
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 105*time.Second)
		defer cancel()
		return (setup.DockerHost{Port: opts.Proxy, Bind: opts.Bind}).Run(ctx, q)
	}
	c := *link
	c.SetDeadline(time.Now().Add(108 * time.Second))
	if json.NewEncoder(c).Encode(q) != nil || json.NewDecoder(io.LimitReader(c, 512<<10)).Decode(&result) != nil {
		c.Close()
		*link = nil
		if q.Panel {
			return result, errors.New("宝塔助手连接中断。请稍后点「重新检测」，若仍未恢复，请检查助手服务。")
		}
		return result, errors.New("宿主机连接中断，请重新打开「启动 Docker 轻盾」并检查接入状态。")
	}
	c.SetDeadline(time.Time{})
	if result.Error != "" {
		return result, errors.New(result.Error)
	}
	return result, nil
}

func (a *Admin) listNginx(w http.ResponseWriter, r *http.Request, local bool) {
	if !a.canConnect(r, local) {
		bad(w, 403, "请使用 HTTPS 或在宿主机通过一次性登录码登录本地控制台。")
		return
	}
	var empty struct{}
	if !read(w, r, &empty) {
		return
	}
	info, err := a.dockerCall(setup.DockerRequest{})
	if err != nil {
		bad(w, 422, err.Error())
		return
	}
	a.offersMu.Lock()
	a.offers = map[string]networkOffer{}
	for i, c := range info.Choices {
		if c.Offer == "" {
			continue
		}
		key := domain.ID()
		a.offers[key] = networkOffer{session: r.Header.Get("X-CSRF-Token"), id: c.ID, stamp: c.Offer, name: c.Network, until: time.Now().Add(5 * time.Minute)}
		info.Choices[i].Offer = key
	}
	a.offersMu.Unlock()
	send(w, 200, map[string]any{"containers": info.Choices})
}

// The caller holds the release mutex. A confirmation is consumed once and
// bound to one session, release, site, exact container and worker plan.
func (a *Admin) configureContainer(session string, req proxyRequest, site domain.Site) (proxyResult, error) {
	var result proxyResult
	if site.Entry != "nginx" || !setup.ContainerID(req.Container) {
		return result, errors.New("请选择可以接入的 Nginx 容器。")
	}
	q := setup.DockerRequest{Container: req.Container, Site: site.Host, Proxy: site.Proxy}
	audit := func(step, text string) error {
		_, e := a.Service.DB.Config.Exec("INSERT INTO audit_log(actor,step,reason_code,summary,at_ms) VALUES('local',?,'proxy_connect',?,?)", step, "Docker · "+site.Host+" · "+req.Container[:12]+" · "+text, time.Now().UnixMilli())
		return e
	}
	if req.Confirm != "" {
		last := a.proxy
		a.proxy = proxyPreview{}
		if !equal(last.code, req.Confirm) || !equal(session, last.session) || !time.Now().Before(last.until) || last.container != req.Container || last.site != req.Site || last.revision != req.Revision || last.install != req.InstallNJS {
			return result, release.Conflict
		}
		q.Expected, q.Install = last.digest, req.InstallNJS
		action := "已确认接入"
		if q.Install {
			action += "并安装 njs"
		}
		if audit("accepted", action) != nil {
			return result, errors.New("无法记录接入操作，未修改配置。")
		}
	} else {
		if req.InstallNJS {
			return result, release.Conflict
		}
		a.proxy = proxyPreview{}
	}
	info, err := a.dockerCall(q)
	if err != nil {
		if q.Expected != "" {
			_ = audit("failed", "接入未确认，请重新检查容器。")
		}
		return result, err
	}
	result = proxyResult{State: "preview", Scope: info.Scope, Count: info.Count, Reload: true, Nginx: info.Nginx, NJS: info.NJS, InstallNJS: info.Install, Container: info.Target.Name, Temporary: !info.Target.Persistent, Backups: info.Backups}
	if info.Existing {
		result.State = "present"
		return result, nil
	}
	if q.Expected == "" {
		result.Token = domain.ID()
		a.proxy = proxyPreview{digest: info.Digest, session: session, code: result.Token, until: time.Now().Add(5 * time.Minute), container: req.Container, site: req.Site, revision: req.Revision, install: result.InstallNJS}
		return result, nil
	}
	result.State = "reload_requested"
	if info.Install {
		result.NJS = "已安装并通过加载检查"
	}
	if audit("committed", "已通过检测连接检查并请求重载") != nil {
		result.State = "audit_incomplete"
	}
	return result, nil
}

type networkOffer struct {
	session, id, stamp, name string
	until                    time.Time
}

func (a *Admin) joinNginxNetwork(w http.ResponseWriter, r *http.Request, local bool, session string) {
	if !a.canConnect(r, local) || !a.Service.Options.Docker {
		bad(w, 403, "仅可在 Docker 轻盾控制台确认。")
		return
	}
	var req struct {
		Offer string `json:"offer"`
	}
	if !read(w, r, &req) {
		return
	}
	a.offersMu.Lock()
	o, exists := a.offers[req.Offer]
	delete(a.offers, req.Offer)
	a.offersMu.Unlock()
	if !exists || !equal(o.session, session) || time.Now().After(o.until) {
		bad(w, 409, "网络授权已失效，请重新查找。")
		return
	}
	audit := func(step string) error {
		_, e := a.Service.DB.Config.Exec("INSERT INTO audit_log(actor,step,reason_code,summary,at_ms) VALUES('local',?,'proxy_connect',?,?)", step, "轻盾加入 Docker 网络 · "+o.name, time.Now().UnixMilli())
		return e
	}
	if audit("accepted") != nil {
		bad(w, 500, "无法记录操作，未更改网络。")
		return
	}
	_, err := a.dockerCall(setup.DockerRequest{Container: o.id, Join: o.stamp})
	if err != nil {
		_ = audit("failed")
		bad(w, 422, err.Error())
		return
	}
	if audit("committed") != nil {
		bad(w, 500, "网络已连接，但无法记录完成状态。请刷新检查。")
		return
	}
	send(w, 200, map[string]bool{"joined": true})
}
