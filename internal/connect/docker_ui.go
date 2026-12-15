package connect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"qingdun/internal/domain"
	"qingdun/packaging"
)

// These are the only operations understood by the host connector. All target
// paths, binaries and detector endpoints are determined outside the browser.
type DockerRequest struct {
	Panel     bool
	Challenge string
	Container string
	Join      string
	Site      string
	Proxy     string
	Expected  string
	Install   bool
}
type DockerChoice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Image      string `json:"image"`
	Proxy      string `json:"proxy"`
	Persistent bool   `json:"persistent"`
	Problem    string `json:"problem,omitempty"`
	Network    string `json:"network,omitempty"`
	Offer      string `json:"offer,omitempty"`
}
type DockerResult struct {
	Panel                     bool
	Detector, Module          string
	Choices                   []DockerChoice
	Target                    DockerChoice
	Nginx, NJS, Scope, Digest string
	Install, Existing         bool
	Count                     int
	Backups                   map[string]string
	Error                     string
}
type DockerHost struct {
	WAF  string // immutable ID when the console itself runs in Docker
	Port int
	Bind string
}

type dockerNetwork struct{ NetworkID, IPAddress, Gateway string }
type dockerInfo struct {
	ID, Name, Image string
	State           struct {
		Running   bool
		StartedAt string
	}
	Config     struct{ Image, OptIn string }
	HostConfig struct {
		NetworkMode    string
		Privileged     bool
		ReadonlyRootfs bool
	}
	NetworkSettings struct{ Networks map[string]dockerNetwork }
	Mounts          []dockerMount
}

func ContainerID(v string) bool { return containerID.MatchString(v) }

func LocalDocker(ctx context.Context) (string, error) {
	bin, err := exec.LookPath("docker")
	if err != nil {
		return "", errors.New("未找到 Docker 客户端，请在 Docker 宿主机上打开轻盾。")
	}
	endpoint := os.Getenv("DOCKER_HOST")
	if endpoint == "" || os.Getenv("DOCKER_CONTEXT") != "" {
		raw, e := dockerQuery(ctx, bin, "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
		if e != nil {
			return "", e
		}
		endpoint = raw
	}
	if !strings.HasPrefix(endpoint, "unix:///") && !strings.HasPrefix(endpoint, "npipe:////./pipe/") {
		return "", errors.New("页面只连接本机 Docker，请检查当前 Docker 环境。")
	}
	return bin, nil
}
func dockerQuery(ctx context.Context, bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil {
		return "", errors.New("无法查询本机 Docker，请检查 Docker 是否运行及当前账户的权限。")
	}
	return strings.TrimSpace(string(out)), nil
}
func inspectContainers(ctx context.Context, bin string, ids []string) ([]dockerInfo, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	// No environment variables or labels are returned to the web console.
	const format = `{"ID":{{json .Id}},"Name":{{json .Name}},"Image":{{json .Image}},"Config":{"Image":{{json .Config.Image}},"OptIn":{{if .Config.Labels}}{{json (index .Config.Labels "qingdun.nginx")}}{{else}}""{{end}}},"State":{"Running":{{.State.Running}},"StartedAt":{{json .State.StartedAt}}},"HostConfig":{"NetworkMode":{{json .HostConfig.NetworkMode}},"Privileged":{{.HostConfig.Privileged}},"ReadonlyRootfs":{{.HostConfig.ReadonlyRootfs}}},"NetworkSettings":{"Networks":{{json .NetworkSettings.Networks}}},"Mounts":{{json .Mounts}}}`
	out, e := dockerQuery(ctx, bin, append([]string{"container", "inspect", "--format", format}, ids...)...)
	if e != nil {
		return nil, e
	}
	var rows []dockerInfo
	dec := json.NewDecoder(strings.NewReader(out))
	for _, id := range ids {
		var row dockerInfo
		if dec.Decode(&row) != nil || row.ID != id || !row.State.Running {
			return nil, errors.New("容器状态已变化，请刷新后再试。")
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func validIPv4(raw string) bool {
	a, e := netip.ParseAddr(raw)
	return e == nil && a.Is4() && !a.IsUnspecified() && !a.IsMulticast()
}

func (h DockerHost) network(target, console dockerInfo) (peer, address string, err error) {
	mode := target.HostConfig.NetworkMode
	if h.WAF == "" && mode == "host" {
		if h.Bind == "127.0.0.1" || h.Bind == "0.0.0.0" {
			return "127.0.0.1", "127.0.0.1", nil
		}
		return h.Bind, h.Bind, nil
	}
	if mode == "none" || strings.HasPrefix(mode, "container:") {
		return "", "", errors.New("此容器没有独立的可用网络。")
	}
	if h.WAF == "" && (runtime.GOOS == "darwin" || runtime.GOOS == "windows") {
		// Resolve Docker Desktop's host alias inside the target network only.
		return "127.0.0.1", "host.docker.internal", nil
	}
	for _, n := range target.NetworkSettings.Networks {
		if !validIPv4(n.IPAddress) || n.NetworkID == "" {
			continue
		}
		addr := ""
		if h.WAF != "" {
			for _, cn := range console.NetworkSettings.Networks {
				if cn.NetworkID == n.NetworkID {
					addr = cn.IPAddress
				}
			}
		} else if h.Bind == "0.0.0.0" || h.Bind == n.Gateway {
			addr = n.Gateway
		}
		if !validIPv4(addr) {
			continue
		}
		if peer != "" {
			return "", "", errors.New("有多个可用网络，无法唯一确定检测地址。")
		}
		peer, address = n.IPAddress, addr
	}
	if peer == "" {
		if h.WAF != "" {
			return "", "", networkMissing
		}
		return "", "", errors.New("轻盾当前监听地址无法从容器访问，请将业务监听地址设为 Docker 网桥地址。")
	}
	return peer, address, nil
}

var networkMissing = errors.New("轻盾和 Nginx 没有共同的 Docker 网络。请选择可信网络。")

var approvedImage = regexp.MustCompile(`^(?:(?:docker\.io/)?library/|docker\.io/)?nginx(?:[:@][a-zA-Z0-9_.:@-]+)?$`)

func (h DockerHost) choices(ctx context.Context, bin string, selected string) ([]DockerChoice, dockerInfo, string, error) {
	var empty dockerInfo
	list, e := dockerQuery(ctx, bin, "ps", "--no-trunc", "--format", "{{.ID}}\t{{.Image}}\t{{.Names}}\t{{.Label \"qingdun.nginx\"}}")
	if e != nil {
		return nil, empty, "", e
	}
	var ids []string
	for row := range strings.Lines(list) {
		f := strings.Fields(row)
		if len(f) < 3 || !containerID.MatchString(f[0]) || !dockerName.MatchString(f[2]) || f[0] == h.WAF {
			continue
		}
		if !approvedImage.MatchString(f[1]) && !(len(f) == 4 && f[3] == "true") {
			continue
		}
		if selected == "" || selected == f[0] {
			ids = append(ids, f[0])
		}
	}
	if selected != "" && len(ids) != 1 {
		return nil, empty, "", errors.New("选中的 Nginx 已停止或重建，请重新选择容器。")
	}
	if len(ids) > 128 {
		return nil, empty, "", errors.New("符合条件的容器过多，请改用宿主机接入。")
	}
	if h.WAF != "" {
		ids = append(ids, h.WAF)
	}
	rows, e := inspectContainers(ctx, bin, ids)
	if e != nil {
		return nil, empty, "", e
	}
	var console dockerInfo
	if h.WAF != "" {
		console = rows[len(rows)-1]
		rows = rows[:len(rows)-1]
	}
	choices := []DockerChoice{}
	for _, r := range rows {
		if !approvedImage.MatchString(r.Config.Image) && r.Config.OptIn != "true" {
			if selected != "" {
				return nil, empty, "", errors.New("容器镜像未获准接入。")
			}
			continue
		}
		c := DockerChoice{ID: r.ID, Name: strings.TrimPrefix(r.Name, "/"), Image: r.Config.Image}
		persistent, err := persistentConfig(r.Mounts)
		c.Persistent = persistent
		if r.HostConfig.Privileged {
			err = errors.New("不支持从页面修改特权容器。")
		}
		if r.HostConfig.ReadonlyRootfs && !persistent {
			err = errors.New("容器文件系统只读，请挂载可写的 /etc/nginx 目录。")
		}
		var addr string
		if err == nil {
			c.Proxy, addr, err = h.network(r, console)
			if errors.Is(err, networkMissing) && len(r.NetworkSettings.Networks) == 1 {
				for name, network := range r.NetworkSettings.Networks {
					if containerID.MatchString(network.NetworkID) && validIPv4(network.IPAddress) && dockerName.MatchString(name) {
						c.Network = name
						c.Offer = domain.Hash([]any{h.WAF, console.State.StartedAt, r.ID, r.State.StartedAt, name, network.NetworkID})
					}
				}
			}
		}
		if err != nil {
			c.Problem = err.Error()
		}
		if selected != "" {
			return []DockerChoice{c}, r, addr, err
		}
		choices = append(choices, c)
	}
	sort.Slice(choices, func(i, j int) bool { return choices[i].Name < choices[j].Name })
	return choices, empty, "", nil
}

func (h DockerHost) Run(ctx context.Context, q DockerRequest) (DockerResult, error) {
	var result DockerResult
	if q.Panel {
		return h.runPanel(ctx, q)
	}
	if q.Challenge != "" {
		return result, errors.New("无效的接入请求")
	}
	if q.Join != "" {
		if !containerID.MatchString(q.Join) || !containerID.MatchString(q.Container) || !containerID.MatchString(h.WAF) || q.Site != "" || q.Install || q.Expected != "" || q.Proxy != "" {
			return result, errors.New("网络授权已失效，请重新查找容器。")
		}
		return h.joinNetwork(ctx, q)
	}
	if q.Container == "" && q != (DockerRequest{}) {
		return result, errors.New("请先选择 Nginx 容器。")
	}
	if q.Container != "" && (!containerID.MatchString(q.Container) || !validSite.MatchString(q.Site) || len(q.Site) > 253 || !validIPv4(q.Proxy) || q.Expected != "" && !containerID.MatchString(q.Expected) || q.Expected == "" && q.Install) {
		return result, errors.New("无效的容器接入参数。")
	}
	bin, e := LocalDocker(ctx)
	if e != nil {
		return result, e
	}
	choices, target, addr, e := h.choices(ctx, bin, q.Container)
	if e != nil {
		return result, e
	}
	if q.Container == "" {
		result.Choices = choices
		return result, nil
	}
	choice := choices[0]
	if choice.Proxy != q.Proxy {
		return result, fmt.Errorf("站点的代理 IP 与所选容器不符，请先保存代理 IP %s。", choice.Proxy)
	}
	platform, e := dockerQuery(ctx, bin, "image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", target.Image)
	if e != nil {
		return result, e
	}
	exe, e := os.Executable()
	if e != nil {
		return result, e
	}
	helper, e := helperPath(exe, strings.TrimPrefix(platform, "linux/"))
	if e != nil {
		return result, e
	}
	file, e := os.Open(helper)
	if e != nil {
		return result, errors.New("缺少对应架构的工具，请完整解压轻盾免安装包。")
	}
	defer file.Close()
	// Bind the plan inside the worker, so a file changed between confirmation
	// and docker exec is rejected by the process doing the write.
	snapshot := h.snapshot(target, choice, addr)
	args := []string{"exec", "-i"}
	if choice.Persistent {
		args = append(args, "-e", "QD_PERSISTENT_NGINX=1")
	}
	args = append(args, target.ID, "sh", "-c", runHelper, "qd-connect", "nginx-worker", q.Site, addr, strconv.Itoa(h.Port), snapshot, q.Expected, strconv.FormatBool(q.Install))
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = file
	var out bytes.Buffer
	cmd.Stdout = &boundedOutput{buf: &out}
	if err := cmd.Run(); err != nil || json.Unmarshal(out.Bytes(), &result) != nil {
		return DockerResult{}, errors.New("容器检查未完成，请核对容器是否可运行 sh、是否允许执行临时文件，再重新检查。")
	}
	if result.Error != "" {
		return DockerResult{}, errors.New(result.Error)
	}
	if !containerID.MatchString(result.Digest) || q.Expected != "" && result.Digest != q.Expected {
		return DockerResult{}, errors.New("容器检查结果无效，请刷新重试。")
	}
	result.Target = choice
	result.Choices = nil
	return result, nil
}

func (h DockerHost) snapshot(target dockerInfo, choice DockerChoice, addr string) string {
	// Docker returns mount points in arbitrary order, including between
	// consecutive inspections. A container has one mount per destination.
	sort.Slice(target.Mounts, func(i, j int) bool { return target.Mounts[i].Destination < target.Mounts[j].Destination })
	return domain.Hash([]any{target.ID, target.Image, target.State.StartedAt, target.Mounts, choice, h.WAF, addr, h.Port})
}

// An untrusted container must not be able to cause unlimited buffering.
type boundedOutput struct{ buf *bytes.Buffer }

func (w *boundedOutput) Write(p []byte) (int, error) {
	if len(p)+w.buf.Len() > 64<<10 {
		return 0, errors.New("容器返回的数据过大")
	}
	return w.buf.Write(p)
}

// Worker runs only in the selected Linux container. Probe using HEAD without
// replaying a user's request, before touching the on-disk Nginx configuration.
func NginxWorker(args []string, output io.Writer) error {
	r, err := runNginxWorker(args)
	if err != nil {
		r = DockerResult{Error: err.Error()}
	}
	return json.NewEncoder(output).Encode(r)
}

func runNginxWorker(args []string) (DockerResult, error) {
	var result DockerResult
	if len(args) != 6 || !containerID.MatchString(args[3]) {
		return result, errors.New("容器接入参数错误。")
	}
	host, ip, port, stamp, expected := args[0], args[1], args[2], args[3], args[4]
	if ip == "host.docker.internal" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", ip)
		if err != nil || len(ips) == 0 {
			return result, errors.New("容器无法解析 Docker Desktop 宿主机地址。")
		}
		ip = ips[0].String()
	}
	o := Options{Config: "/etc/nginx/nginx.conf", Binary: "/usr/sbin/nginx", InstallNJS: args[5] == "true", Connection: packaging.Connection{Adapter: "nginx", Site: host, Detector: net.JoinHostPort(ip, port)}}
	if _, err := o.Files(); err != nil {
		return result, err
	}
	req, _ := http.NewRequest(http.MethodHead, "http://"+o.Detector+"/_qingdun/v1/check", nil)
	req.Host = "qingdun-detector.invalid"
	req.Header.Set("X-Qingdun-Site", host)
	transport := &http.Transport{DisableKeepAlives: true}
	client := http.Client{Transport: transport, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return result, errors.New("Nginx 容器无法连接轻盾检测端口，请核对网络和业务监听地址。")
	}
	resp.Body.Close()
	if resp.StatusCode != 204 || resp.Header.Get("X-Qingdun-Decision") != "ready" {
		return result, errors.New("轻盾未确认此站点的检测请求，请核对代理来源 IP 和站点状态。")
	}
	plan, err := Prepare(o)
	if err != nil {
		return result, err
	}
	result = DockerResult{Digest: domain.Hash([]string{stamp, plan.Digest()}), Nginx: plan.Nginx, NJS: plan.NJS, Scope: plan.Summary, Count: plan.Count(), Install: plan.NeedsNJS(), Existing: plan.Existing}
	if expected == "" {
		return result, o.test(false)
	}
	if plan.Existing || result.Digest != expected || o.InstallNJS != plan.NeedsNJS() {
		return result, errors.New("容器或配置已变化，请重新检查。")
	}
	result.Backups, err = plan.Apply(nil)
	return result, err
}

// Only join this launcher’s WAF to the single bridge already used by the
// selected proxy. Never connect a proxy to a different network, and never
// accept a network identifier or arbitrary Docker argument from the browser.
func (h DockerHost) joinNetwork(ctx context.Context, q DockerRequest) (DockerResult, error) {
	var result DockerResult
	bin, e := LocalDocker(ctx)
	if e != nil {
		return result, e
	}
	choices, proxy, _, err := h.choices(ctx, bin, q.Container)
	if !errors.Is(err, networkMissing) || len(choices) != 1 || choices[0].Offer != q.Join {
		return result, errors.New("容器网络已变化，请刷新并重新确认。")
	}
	netID := proxy.NetworkSettings.Networks[choices[0].Network].NetworkID
	driver, e := dockerQuery(ctx, bin, "network", "inspect", "--format", "{{.Driver}}", netID)
	if e != nil || driver != "bridge" {
		return result, errors.New("仅支持本机 Docker 网桥网络。")
	}
	if _, e = dockerQuery(ctx, bin, "network", "connect", "--gw-priority", "-1", netID, h.WAF); e != nil {
		return result, errors.New("轻盾未能加入网桥，请检查 Docker 权限和网关优先级支持，再刷新网络状态。")
	}
	return result, nil
}
