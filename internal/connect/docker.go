package connect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Resolve names once, then use the immutable ID. The page integration in
// docker_ui.go uses the same platform helpers and a narrower target policy.
var dockerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
var containerID = regexp.MustCompile(`^[a-f0-9]{64}$`)
var nginxImage = regexp.MustCompile(`^(?:(?:docker\.io/)?library/|docker\.io/)?nginx(?:[:@]|$)`)

func chooseContainer(list string) (string, error) {
	var id string
	var choices []string
	for line := range strings.Lines(list) {
		f := strings.Fields(line)
		if len(f) != 3 || !containerID.MatchString(f[0]) || !nginxImage.MatchString(f[1]) || !dockerName.MatchString(f[2]) {
			continue
		}
		id = f[0]
		choices = append(choices, f[2])
	}
	if len(choices) == 0 {
		return "", errors.New("没有找到运行中的官方 Nginx 镜像。自定义镜像请把 -container auto 换为 -container 容器名。")
	}
	if len(choices) > 1 {
		return "", fmt.Errorf("检测到多个 Nginx（%s），请用 -container 指定其中一个容器名。", strings.Join(choices, "、"))
	}
	return id, nil
}

type dockerMount struct {
	Type, Destination string
	RW                bool
}

func persistentConfig(mounts []dockerMount) (bool, error) {
	persistent, partial := false, false
	for _, m := range mounts {
		switch {
		case m.Destination == "/etc/nginx" || m.Destination == "/etc":
			if !m.RW || m.Type != "bind" && m.Type != "volume" {
				return false, errors.New("Nginx 配置目录需要可写的目录挂载。")
			}
			persistent = true
		case strings.HasPrefix(m.Destination, "/etc/nginx/"):
			if !m.RW || m.Type != "bind" && m.Type != "volume" || strings.HasSuffix(m.Destination, ".conf") {
				return false, errors.New("发现只读或单文件配置挂载，无法原子备份和恢复。请挂载可写的 /etc/nginx 目录。")
			}
			partial = true
		}
	}
	if partial && !persistent {
		return false, errors.New("仅挂载了部分配置，重建容器会丢失模块或引用。请整体挂载可写的 /etc/nginx 目录。")
	}
	return persistent, nil
}

func helperPath(exe, arch string) (string, error) {
	if arch != "amd64" && arch != "arm64" {
		return "", errors.New("仅支持 Linux x86-64 或 ARM64 的 Nginx 容器。")
	}
	if runtime.GOOS == "linux" && runtime.GOARCH == arch {
		return exe, nil
	}
	dir := filepath.Dir(exe)
	if filepath.Base(filepath.Dir(dir)) == "artifacts" {
		dir = filepath.Dir(filepath.Dir(dir))
	}
	return filepath.Join(dir, "artifacts", arch, "waf"), nil
}

// The script is constant. All values travel as distinct arguments. No
// daemon, published port, bind mount or persistent helper is added.
const runHelper = `set -eu
original=$(umask)
umask 077
d=$(mktemp -d /tmp/qd-connect.XXXXXXXX)
trap 'rm -f "$d/waf"; rmdir "$d"' EXIT
cat > "$d/waf"
chmod 700 "$d/waf"
umask "$original"
export HOME="$d" XDG_CONFIG_HOME="$d"
"$d/waf" "$@"
`

func Docker(o Options, target string) error {
	if o.Adapter != "" && o.Adapter != "nginx" || o.Config != "" || o.Binary != "" || o.Output != "" || o.Workdir != "" || o.Offline || !dockerName.MatchString(target) {
		return errors.New("容器接入仅支持默认 Nginx 目录，请使用 -container auto 或指定容器名。")
	}
	o.Adapter = "nginx"
	if _, err := o.Files(); err != nil {
		return err
	}
	bin, err := exec.LookPath("docker")
	if err != nil {
		return errors.New("未找到 Docker 命令，请在可管理该容器的主机执行。")
	}
	query := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		data, err := exec.CommandContext(ctx, bin, args...).Output()
		if err != nil {
			return "", errors.New("无法查询 Docker，请检查当前 Docker 环境、容器名和访问权限。")
		}
		return strings.TrimSpace(string(data)), nil
	}
	if target == "auto" {
		rows, e := query("ps", "--no-trunc", "--format", "{{.ID}}\t{{.Image}}\t{{.Names}}")
		if e != nil {
			return e
		}
		target, e = chooseContainer(rows)
		if e != nil {
			return e
		}
	}
	raw, err := query("container", "inspect", "--format", "{{.Id}}\t{{.Name}}\t{{.Image}}\t{{.State.Running}}\t{{.HostConfig.NetworkMode}}\t{{json .Mounts}}", target)
	if err != nil {
		return err
	}
	fields := strings.Split(raw, "\t")
	var mounts []dockerMount
	if len(fields) != 6 || !containerID.MatchString(fields[0]) || fields[3] != "true" || json.Unmarshal([]byte(fields[5]), &mounts) != nil {
		return errors.New("无法确认运行中的目标容器，已停止接入。")
	}
	persistent, err := persistentConfig(mounts)
	if err != nil {
		return err
	}
	detector, _ := netip.ParseAddrPort(o.Detector)
	if detector.Addr().IsLoopback() && fields[4] != "host" {
		return errors.New("容器中的 127.0.0.1 指向自身，请填写容器能访问的轻盾内网地址。")
	}
	platform, err := query("image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", fields[2])
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	helper, err := helperPath(exe, strings.TrimPrefix(platform, "linux/"))
	if err != nil {
		return err
	}
	f, err := os.Open(helper)
	if err != nil {
		return errors.New("找不到匹配容器架构的接入工具，请完整解压轻盾免安装包并保留 artifacts 目录。")
	}
	defer f.Close()
	fmt.Printf("Nginx 容器 %s · %s\n", strings.TrimPrefix(fields[1], "/"), platform)
	args := []string{"exec", "-i"}
	if persistent {
		args = append(args, "-e", "QD_PERSISTENT_NGINX=1")
	} else {
		fmt.Println("未挂载 /etc/nginx，配置和备份仅在本容器内保留，重建后需重新接入。")
	}
	args = append(args, fields[0], "sh", "-c", runHelper, "qd-connect", "connect", "-external", "-adapter", "nginx", "-config", "/etc/nginx/nginx.conf", "-site", o.Site, "-detector", o.Detector)
	if o.Apply {
		args = append(args, "-apply")
	}
	if o.InstallNJS {
		args = append(args, "-install-njs")
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdin = f
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err = cmd.Run(); err != nil {
		return errors.New("容器接入未完成，请查看上方提示。")
	}
	return nil
}
