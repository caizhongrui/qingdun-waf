package connect

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"qingdun/internal/domain"
	"qingdun/packaging"
)

// The host owns all three paths. No path, program or URL can be supplied
// by a browser or by the container attached to the launcher.
const (
	panelConfig = "/www/server/nginx/conf/nginx.conf"
	panelBinary = "/www/server/nginx/sbin/nginx"
	panelSites  = "/www/server/panel/vhost/nginx"
)

var panelVersion = regexp.MustCompile(`(?:nginx|openresty)/([0-9]+\.[0-9]+\.[0-9]+(?:\.[0-9]+)?)`)

var challengeID = regexp.MustCompile(`^[A-Z2-7]{26}$`)

func PanelDomain(site string) bool { return len(site) <= 253 && validSite.MatchString(site) }

func hasUpstream(b *block) bool {
	for _, d := range b.children {
		if strings.HasSuffix(d.words[0], "_pass") || hasUpstream(d) {
			return true
		}
	}
	return false
}

// Site names and parent directories may themselves contain "qingdun".
// Only these two Baota snippet directories are exempt from the name check
// after the file has been read and validated by checkPanelIncludes.
func panelSnippet(path, panel string) bool {
	if panel == "" || !filepath.IsAbs(path) || filepath.Ext(path) != ".conf" {
		return false
	}
	dir := filepath.Dir(path)
	return dir == filepath.Join(panel, "well-known") || dir == filepath.Join(filepath.Dir(panel), "rewrite")
}

// A Baota certificate or rewrite snippet can live outside nginx/conf.
// Treat it as read-only input to the preview, never as an edit target.
func checkPanelIncludes(server *block, panel, base string, files map[string]string) error {
	bad := errors.New("发现额外的转发路径、访问处理器或复杂引用，已保留宝塔配置。")
	for _, b := range append([]*block{server}, server.named("location")...) {
		if strings.Contains(strings.Join(b.words, " "), "/_qingdun_internal") {
			return bad
		}
		for _, inc := range b.named("include") {
			if len(inc.words) != 2 {
				return bad
			}
			path := inc.words[1]
			if strings.Contains(path, "qingdun-") && !panelSnippet(path, panel) {
				continue
			} // verified against managed files in Plan.nginx
			if !filepath.IsAbs(path) {
				path = filepath.Join(base, path)
			}
			paths, e := filepath.Glob(path)
			if e != nil {
				return bad
			}
			for _, name := range paths {
				real, e := filepath.EvalSymlinks(name)
				if e != nil || real != name || len(files) > 256 || !(strings.HasPrefix(real, base+"/") || strings.HasPrefix(real, panel+"/") || filepath.Dir(real) == filepath.Join(filepath.Dir(panel), "rewrite")) {
					return bad
				}
				text, e := readFile(real)
				if e != nil || len(text) > 256<<10 {
					return bad
				}
				sub, e := parse(real, text)
				if e != nil || hasUpstream(sub) {
					return bad
				}
				for _, d := range sub.children {
					k := d.words[0]
					if k == "include" || k == "satisfy" || strings.Contains(k, "access_by_lua") || k == "js_access" || k == "server_name" ||
						k == "location" && !strings.Contains(strings.Join(d.words, " "), "/.well-known") {
						return bad
					}
				}
				files[real] = text
			}
		}
	}
	return nil
}

// Docker's host port can differ from both the console port and the container port.
func loopbackMapping(raw string) (string, error) {
	var address string
	for _, line := range strings.Fields(raw) {
		a, e := netip.ParseAddrPort(line)
		if e == nil && a.Addr().String() == "127.0.0.1" && a.Port() != 0 && address == "" {
			address = a.String()
		} else {
			return "", errors.New("检测端口需要唯一的 127.0.0.1 映射，未更改配置。")
		}
	}
	if address == "" {
		return "", errors.New("未找到轻盾检测端口的本机映射。")
	}
	return address, nil
}

func (h DockerHost) panelDetector(ctx context.Context) (string, error) {
	if h.Port < 1 || h.Port > 65535 {
		return "", errors.New("轻盾检测端口无效")
	}
	if h.WAF == "" {
		if h.Bind != "127.0.0.1" && h.Bind != "0.0.0.0" {
			return "", errors.New("请先确认轻盾的本机检测地址可用。")
		}
		return fmt.Sprintf("127.0.0.1:%d", h.Port), nil
	}
	if !ContainerID(h.WAF) {
		return "", errors.New("轻盾容器已变化，请重新打开启动窗口。")
	}
	bin, e := LocalDocker(ctx)
	if e != nil {
		return "", e
	}
	raw, e := dockerQuery(ctx, bin, "port", h.WAF, fmt.Sprintf("%d/tcp", h.Port))
	if e != nil {
		return "", e
	}
	return loopbackMapping(raw)
}

func panelHead(ctx context.Context, addr, site, challenge string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "http://"+addr+"/_qingdun/v1/check", nil)
	if err != nil {
		return err
	}
	req.Host = "qingdun-detector.invalid"
	if challenge != "" {
		req.Header.Set("X-Qingdun-Probe", challenge)
	} else {
		req.Header.Set("X-Qingdun-Site", site)
	}
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return errors.New("宿主机无法连接轻盾检测端口，请检查轻盾容器和端口映射。")
	}
	res.Body.Close()
	if res.StatusCode != 204 || res.Header.Get("X-Qingdun-Decision") != "ready" {
		return errors.New("轻盾没有确认检测连接，请重新识别代理。")
	}
	return nil
}

// Do not treat an old panel directory or a different Nginx master as
// the live proxy. Use the configured absolute pid file and the kernel's exe.
func panelMaster() (int, error) {
	bad := errors.New("没有找到使用宝塔主配置的 Nginx 主进程，请检查宝塔服务状态。")
	text, err := readFile(panelConfig)
	if err != nil {
		return 0, bad
	}
	root, err := parse(panelConfig, text)
	if err != nil {
		return 0, bad
	}
	pidPath := "/www/server/nginx/logs/nginx.pid"
	if list := root.named("pid"); len(list) > 0 {
		if len(list) != 1 || len(list[0].words) != 2 || !filepath.IsAbs(list[0].words[1]) {
			return 0, bad
		}
		pidPath = list[0].words[1]
	}
	b, e := readFile(pidPath)
	if e != nil {
		return 0, bad
	}
	pid, e := strconv.Atoi(strings.TrimSpace(b))
	if e != nil || pid <= 1 {
		return 0, bad
	}
	proc := fmt.Sprintf("/proc/%d/", pid)
	binary, e := os.Readlink(proc + "exe")
	if e != nil || binary != panelBinary {
		return 0, bad
	}
	cmd, e := os.ReadFile(proc + "cmdline")
	if e != nil || !strings.HasPrefix(string(cmd), "nginx: master process ") {
		return 0, bad
	}
	args := strings.Fields(strings.TrimRight(string(cmd), "\x00"))
	for i, arg := range args {
		if arg == "-c" && (i+1 == len(args) || args[i+1] != panelConfig) {
			return 0, bad
		}
		if arg != "-c" && strings.HasPrefix(arg, "-c") && arg != "-c"+panelConfig {
			return 0, bad
		}
	}
	return pid, nil
}

// Test the actual binary, including custom builds with statically linked Lua.
// -t parses the directive without starting a second server.
func probeLua(ctx context.Context, bin string) bool {
	dir, e := os.MkdirTemp("", "qd-panel-")
	if e != nil {
		return false
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "probe.conf")
	const probe = `error_log stderr; pid nginx.pid; events {} http { access_log off;
 server { listen 127.0.0.1:19090; location / { access_by_lua_block { return } } } }`
	if os.WriteFile(file, []byte(probe), 0600) != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, bin, "-p", dir+"/", "-t", "-c", file).Run() == nil
}

func (h DockerHost) runPanel(ctx context.Context, q DockerRequest) (DockerResult, error) {
	var r DockerResult
	if q.Container != "" || q.Join != "" || q.Proxy != "" || q.Install || q.Challenge != "" && (!challengeID.MatchString(q.Challenge) || q.Site != "" || q.Expected != "") ||
		q.Challenge == "" && (!PanelDomain(q.Site) || q.Expected != "" && !containerID.MatchString(q.Expected)) {
		return r, errors.New("无效的宝塔接入请求")
	}
	if runtime.GOOS != "linux" {
		return r, nil
	}
	for _, path := range []string{panelConfig, panelBinary, panelSites} {
		real, e := filepath.EvalSymlinks(path)
		if os.IsNotExist(e) {
			return r, nil
		}
		if e != nil || real != path {
			return r, errors.New("宝塔目录存在重定向或无法读取，已停止自动接入。")
		}
	}
	if e := trustedPanelPaths(); e != nil {
		return r, e
	}
	master, e := panelMaster()
	if e != nil {
		return r, e
	}
	addr, e := h.panelDetector(ctx)
	if e != nil {
		return r, e
	}
	r.Panel = true
	r.Detector = addr
	if q.Challenge != "" {
		return r, panelHead(ctx, addr, "", q.Challenge)
	}
	o := Options{Config: panelConfig, Binary: panelBinary, panelDir: panelSites, Connection: packaging.Connection{Adapter: "nginx", Site: q.Site, Detector: addr}}
	vctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, e := exec.CommandContext(vctx, panelBinary, "-V").CombinedOutput()
	if e != nil {
		return r, errors.New("无法读取宝塔 Nginx 版本，请检查程序权限。")
	}
	if hit := panelVersion.FindStringSubmatch(string(out)); len(hit) == 2 {
		r.Nginx = hit[1]
	}
	r.Module = "njs"
	if probeLua(ctx, panelBinary) {
		o.Adapter = "openresty"
		r.Module = "Lua"
	}
	p, e := Prepare(o)
	if e != nil {
		return r, e
	}
	if p.NeedsNJS() {
		return r, errors.New("宝塔 Nginx 缺少可用的 Lua 或 njs 模块，已保留原配置。")
	}
	if e = o.test(false); e != nil {
		return r, errors.New("宝塔 Nginx 原配置检查未通过，未修改配置。")
	}
	r.Digest = domain.Hash([]string{h.WAF, addr, strconv.Itoa(master), r.Nginx, r.Module, p.Digest()})
	r.Scope, r.Existing, r.Count = p.Summary, p.Existing, p.Count()
	if q.Expected == "" {
		return r, nil
	}
	if q.Expected != r.Digest {
		return r, errors.New("宝塔配置或检测端口已变化，请重新检查。")
	}
	if e = panelHead(ctx, addr, q.Site, ""); e != nil {
		return r, e
	}
	if current, err := panelMaster(); err != nil || current != master {
		return r, errors.New("宝塔进程已变化，请重新检测。")
	}
	if !p.Existing {
		r.Backups, e = p.Apply(nil)
	}
	return r, e
}
