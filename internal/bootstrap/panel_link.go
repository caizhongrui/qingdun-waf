package bootstrap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	setup "qingdun/internal/connect"
	"qingdun/internal/storage/sqlite"
	"qingdun/internal/update"
)

// A persistent helper has its own channel. It never mints a login code, and
// opening or closing a regular Docker console does not replace this link.
type panelHello struct {
	Version string
	Port    int
	Docker  bool
}

func (a *Admin) attachPanel(c net.Conn) {
	a.dockerMu.Lock()
	defer a.dockerMu.Unlock()
	opts := a.Service.Options
	if json.NewEncoder(c).Encode(panelHello{update.Version, opts.Proxy, opts.Docker}) != nil {
		c.Close()
		return
	}
	c.SetDeadline(time.Time{})
	if a.panelConnector != nil {
		a.panelConnector.Close()
	}
	a.panelConnector = c
}

func panelStream(in io.Reader, out io.Writer, id string) error {
	scan := bufio.NewScanner(in)
	var hello panelHello
	if !scan.Scan() || json.Unmarshal(scan.Bytes(), &hello) != nil || hello.Version != update.Version ||
		hello.Docker != (id != "") || hello.Port != 9080 {
		return errors.New("请核对轻盾和宝塔助手的版本、部署方式及容器内部检测端口")
	}
	host := setup.DockerHost{WAF: id, Port: hello.Port, Bind: "127.0.0.1"}
	for scan.Scan() {
		var q setup.DockerRequest
		// Never enable Docker operations, package installs, custom endpoints or
		// command execution on the persistent channel.
		if json.Unmarshal(scan.Bytes(), &q) != nil || !q.Panel {
			return errors.New("此连接只支持宝塔 Nginx")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		result, err := host.Run(ctx, q)
		cancel()
		if err != nil {
			result = setup.DockerResult{Error: err.Error()}
		}
		if err = json.NewEncoder(out).Encode(result); err != nil {
			return err
		}
	}
	return scan.Err()
}

// Do not start, rebuild or change a stopped WAF. systemd reconnects after
// Docker replaces the container or the native service is restarted.
func runPanelHelper(docker bool) error {
	if !docker {
		c, err := connect("/var/lib/waf")
		if err != nil {
			return err
		}
		defer c.Close()
		if _, err = io.WriteString(c, "panel-link\n"); err != nil {
			return err
		}
		return panelStream(c, c, "")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	bin, err := setup.LocalDocker(ctx)
	if err != nil {
		return err
	}
	raw, err := exec.CommandContext(ctx, bin, "compose", "-p", "qingdun-docker", "-f", "compose.yaml", "ps", "--status", "running", "-q", "waf").Output()
	id := strings.TrimSpace(string(raw))
	if err != nil || !setup.ContainerID(id) {
		return errors.New("正在等待本机轻盾容器启动")
	}
	cmd := exec.Command(bin, "exec", "-i", id, "/usr/local/bin/waf", "panel-link")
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
	err = panelStream(out, in, id)
	in.Close()
	out.Close()
	if err != nil {
		_ = cmd.Process.Kill()
	}
	return errors.Join(err, cmd.Wait())
}

// The terminal fetches a fresh plan directly over the local control socket.
// It never executes a browser-supplied plan, digest, or site path.
func ConfirmPanel(dir, host string) error {
	if !setup.PanelDomain(host) {
		return errors.New("请填写已发布站点的完整域名")
	}
	request := cliRequest{Verb: "panel-preview", Site: host}
	raw, err := localReply(dir, sqlite.JSON(request))
	if err != nil {
		return err
	}
	var plan struct {
		Preview  proxyResult
		Revision int64
	}
	if json.Unmarshal(raw, &plan) != nil || plan.Preview.Token == "" || !plan.Preview.Panel {
		return errors.New("宝塔接入预览无效")
	}
	r := plan.Preview
	fmt.Printf("站点 %s · R%d · Nginx %s · %s\n可信代理 %s · 检测地址 %s\n%s\n", host, plan.Revision, r.Nginx, r.Module, r.Peer, r.Detector, r.Scope)
	if r.Reload {
		fmt.Printf("将备份并更新 %d 个文件，检查通过后平滑重载 Nginx。\n", r.Count)
	}
	fmt.Print("确认接入本站？[y/N] ")
	v, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil || !strings.EqualFold(strings.TrimSpace(v), "y") {
		return errors.New("已取消，未修改配置")
	}
	request.Verb = "panel-apply"
	request.Base = plan.Revision
	request.Reason = r.Token
	return Client(dir, sqlite.JSON(request))
}

func (a *Admin) panelCommand(v cliRequest) (string, error) {
	s := a.Service
	s.Mu.Lock()
	defer s.Mu.Unlock()
	rev := s.Gate.Rev()
	for _, site := range s.Doc.Sites {
		if site.Host != v.Site || site.Entry != "nginx" {
			continue
		}
		q := proxyRequest{Panel: true, Site: site.ID, Revision: rev}
		if v.Verb == "panel-apply" {
			if v.Base != rev || v.Reason == "" {
				return "", errors.New("配置已变化，请重新预览")
			}
			q.Confirm = v.Reason
		}
		r, err := a.configurePanel("terminal:"+site.Host, q, site)
		if err != nil {
			return "", err
		}
		if q.Confirm == "" {
			return sqlite.JSON(map[string]any{"preview": r, "revision": rev}), nil
		}
		if r.State == "audit_incomplete" {
			return "", errors.New("接入已完成，但操作记录写入失败，请检查存储")
		}
		return "检测连接已验证。请访问本站，再到轻盾查看检测记录。\n", nil
	}
	return "", errors.New("未找到对应的 Nginx 站点，请先在轻盾发布本站")
}
