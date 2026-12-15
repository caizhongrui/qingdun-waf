package update

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"qingdun/internal/connect"
)

type containerInfo struct {
	ID, Image string
	Args      []string
	Config    struct {
		Image  string
		Labels map[string]string
	}
	HostConfig struct {
		PortBindings map[string][]struct{ HostIP, HostPort string }
	}
	Mounts          []struct{ Type, Name, Destination string }
	NetworkSettings struct{ Networks map[string]json.RawMessage }
}
type dockerHost struct {
	root    string
	cli     connect.Compose
	project string
}

func (h dockerHost) call(args ...string) (string, error) {
	return command(3*time.Minute, h.root, h.cli.Docker, args...)
}
func (h dockerHost) compose(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	args = append([]string{"-p", h.project, "-f", "compose.yaml"}, args...)
	return commandOutput(h.root, h.cli.Command(ctx, args...))
}
func (h dockerHost) inspect() (containerInfo, error) {
	var c containerInfo
	id, err := h.compose("ps", "--status", "running", "-q", "waf")
	if err != nil || !connect.ContainerID(id) {
		return c, errors.New("请先启动原来的轻盾 Docker 实例")
	}
	raw, err := h.call("inspect", "--format", "{{json .}}", id)
	if err != nil {
		return c, err
	}
	if json.Unmarshal([]byte(raw), &c) != nil || c.Config.Labels["com.docker.compose.project"] != h.project || c.Config.Labels["com.docker.compose.service"] != "waf" {
		return c, errors.New("未识别出原轻盾容器")
	}
	labels := c.Config.Labels
	dir, err := os.Stat(labels["com.docker.compose.project.working_dir"])
	root, e := os.Stat(h.root)
	if err != nil || e != nil || !os.SameFile(dir, root) {
		return c, errors.New("运行目录与当前部署不一致")
	}
	return c, nil
}

func (c containerInfo) bindings() []string {
	var out []string
	for name, rows := range c.HostConfig.PortBindings {
		for _, p := range rows {
			out = append(out, binding(name, p.HostIP, p.HostPort))
		}
	}
	sort.Strings(out)
	return out
}
func binding(key, ip, port string) string {
	if ip == "" {
		ip = "0.0.0.0"
	}
	return key + "@" + ip + ":" + port
}
func (h dockerHost) check(c containerInfo, tag string) error {
	var cfg struct {
		Services map[string]struct {
			Image   string
			Command []string
			Ports   []struct {
				HostIP    string `json:"host_ip"`
				Target    int
				Published string
			}
		}
		Volumes, Networks map[string]struct{ Name string }
	}
	raw, err := h.compose("config", "--format", "json")
	if err != nil || json.Unmarshal([]byte(raw), &cfg) != nil {
		return errors.New("无法读取 Docker Compose 配置")
	}
	s := cfg.Services["waf"]
	var want []string
	detector := false
	for _, p := range s.Ports {
		want = append(want, binding(fmt.Sprint(p.Target)+"/tcp", p.HostIP, p.Published))
		if p.Target == 9080 && p.HostIP == "127.0.0.1" {
			detector = true
		}
	}
	sort.Strings(want)
	v := h.project + "_data"
	if tag != s.Image || tag != c.Config.Image || !strings.HasPrefix(tag, h.project+":") ||
		len(c.Mounts) != 1 || c.Mounts[0].Type != "volume" || c.Mounts[0].Name != v || c.Mounts[0].Destination != "/data" || cfg.Volumes["data"].Name != v ||
		len(c.NetworkSettings.Networks) != 1 || c.NetworkSettings.Networks[cfg.Networks["apps"].Name] == nil ||
		!reflect.DeepEqual(s.Command, c.Args) || !detector || len(want) != 2 || !reflect.DeepEqual(c.bindings(), want) {
		return errors.New("现有容器和一键部署配置不一致，或包含额外网络和挂载，请核对后升级")
	}
	actual, err := h.call("image", "inspect", "-f", "{{.Id}}", tag)
	if err != nil || actual != c.Image {
		return errors.New("镜像标签已变更，无法保证回退")
	}
	return nil
}
func (h dockerHost) backup(id, dst string) error {
	path := filepath.Join(dst, "data.tar")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, h.cli.Docker, "cp", id+":/data/.", "-")
	cmd.Dir = h.root
	cmd.Stdout = f
	if err = cmd.Run(); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if _, err = f.Seek(0, 0); err != nil {
		return err
	}
	tr := tar.NewReader(f)
	found := false
	for {
		hd, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if strings.TrimPrefix(hd.Name, "./") == "qingdun/config.db" && hd.Size > 0 {
			found = true
		}
	}
	if !found {
		return errors.New("未找到数据库备份")
	}
	return nil
}
func (h dockerHost) client(id string) runner {
	return func(args ...string) (string, error) {
		return command(10*time.Second, h.root, h.cli.Docker, append([]string{"exec", id, "waf"}, args...)...)
	}
}
func upgradeDocker(root, stage, candidate, bundle, hash, current, next string) error {
	// Ignore settings inherited from the directory that launched the installer.
	for _, v := range os.Environ() {
		k, _, _ := strings.Cut(v, "=")
		if strings.HasPrefix(k, "QD_") || strings.HasPrefix(k, "COMPOSE_") {
			os.Unsetenv(k)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cli, err := connect.LocalCompose(ctx)
	if err != nil {
		return err
	}
	// The offline Dockerfile uses TARGETARCH and COPY --chmod. Older Docker
	// engines default to the legacy builder even with --platform supplied.
	if err := os.Setenv("DOCKER_BUILDKIT", "1"); err != nil {
		return err
	}
	return (dockerHost{root, cli, "qingdun-docker"}).upgrade(stage, candidate, bundle, hash, current, next)
}

func (h dockerHost) upgrade(stage, candidate, bundle, hash, current, next string) error {
	old, err := h.inspect()
	if err != nil {
		return err
	}
	tag := old.Config.Image
	if err = h.check(old, tag); err != nil {
		return err
	}
	client := h.client(old.ID)
	v, err := version(client)
	if err != nil || v != current {
		return errors.New("宿主机与容器的轻盾版本不一致")
	}
	before, err := readState(client)
	if err != nil {
		return err
	}
	arch, err := h.call("image", "inspect", "-f", "{{.Architecture}}", old.Image)
	if err != nil || arch != "amd64" && arch != "arm64" {
		return errors.New("不支持该容器架构")
	}
	newTag := h.project + ":" + strings.TrimPrefix(next, "v") + "-" + hash[:12]
	if newTag == tag {
		return errors.New("新旧镜像标签相同")
	}
	envPath := filepath.Join(h.root, ".env")
	raw, err := os.ReadFile(envPath)
	if err != nil {
		return err
	}
	lines := strings.Split(string(raw), "\n")
	count := 0
	for i, line := range lines {
		if strings.TrimSuffix(line, "\r") == "QD_IMAGE="+tag {
			lines[i] = strings.Replace(line, tag, newTag, 1)
			count++
		}
	}
	if count != 1 {
		return errors.New("未找到标准的 QD_IMAGE 设置，已停止")
	}
	env := filepath.Join(stage, "env")
	if err = os.WriteFile(env, []byte(strings.Join(lines, "\n")), 0600); err != nil {
		return err
	}
	digest := filepath.Join(stage, "digest")
	if err = os.WriteFile(digest, []byte(hash+"\n"), 0600); err != nil {
		return err
	}
	build := filepath.Join(stage, "build")
	linux := member("linux", arch)
	for _, name := range []string{"artifacts/" + arch, "artifacts/data/qingdun"} {
		if err = os.MkdirAll(filepath.Join(build, name), 0700); err != nil {
			return err
		}
	}
	entries := map[string]string{}
	for _, name := range []string{linux, "artifacts/ca-certificates.crt", "Dockerfile"} {
		entries[name] = filepath.Join(build, name)
	}
	if err = extract(bundle, entries); err != nil {
		return err
	}
	// The installer runs under umask 077. The image runs as UID 65532,
	// so explicitly restore executable/read access in the private build tree.
	if err = os.Chmod(entries[linux], 0755); err != nil {
		return err
	}
	if err = os.Chmod(entries["artifacts/ca-certificates.crt"], 0644); err != nil {
		return err
	}
	if _, err = h.call("build", "--network=none", "--platform=linux/"+arch, "-q", "-t", newTag, build); err != nil {
		return fmt.Errorf("构建升级镜像失败，请检查 Docker BuildKit 和磁盘空间。%w", err)
	}
	image, err := h.call("image", "inspect", "-f", "{{.Id}}", newTag)
	if err != nil {
		return err
	}
	chk := func(args ...string) (string, error) {
		return h.call(append([]string{"run", "--rm", "--network", "none", image}, args...)...)
	}
	if ver, e := version(chk); e != nil || ver != next {
		return errors.New("容器版本校验失败")
	}
	if schema, e := chk("update-schema"); e != nil || schema != "7/3" {
		return errors.New("容器数据库版本不兼容")
	}
	files := []replacement{
		{filepath.Join(h.root, hostMember()), candidate, 0755},
		{envPath, env, 0600},
		{filepath.Join(h.root, ".bundle-sha256"), digest, 0600},
		{filepath.Join(h.root, "artifacts/ca-certificates.crt"), entries["artifacts/ca-certificates.crt"], 0644},
	}
	if linux != hostMember() {
		files = append(files, replacement{filepath.Join(h.root, linux), entries[linux], 0755})
	}
	fresh, err := h.inspect()
	if err != nil || fresh.ID != old.ID || h.check(fresh, tag) != nil {
		return errors.New("容器在升级过程中发生变化，请重新检查")
	}
	if snap, e := readState(client); e != nil || snap != before {
		return errors.New("配置已变化，请重新升级")
	}
	backup, err := os.MkdirTemp(h.root, ".qingdun-backup-")
	if err != nil {
		return err
	}
	if err = privateBackup(backup); err != nil {
		return err
	}
	plan := switchPlan{
		files:  files,
		stop:   func() error { _, err := h.compose("stop", "-t", "35", "waf"); return err },
		backup: func(dst string) error { return h.backup(old.ID, dst) },
		start: func(updated bool) error {
			if _, err := h.compose("up", "-d", "--no-build", "--no-deps", "waf"); err != nil {
				return err
			}
			c, err := h.inspect()
			if err != nil {
				return err
			}
			target, id := tag, old.Image
			if updated {
				target, id = newTag, image
			}
			if c.Image != id || !reflect.DeepEqual(c.bindings(), old.bindings()) {
				return errors.New("镜像或端口不符")
			}
			if err = h.check(c, target); err != nil {
				return err
			}
			return verifyStarted(h.client(c.ID), before)
		},
	}
	return plan.apply(backup)
}
