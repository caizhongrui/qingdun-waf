package update

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/gofrs/flock"
)

// The service account can opt in, but cannot supply commands, paths or a feed.
func locations() (exe, data string) {
	switch runtime.GOOS {
	case "linux":
		return "/usr/bin/waf", "/var/lib/waf"
	case "windows":
		return filepath.Join(os.Getenv("ProgramFiles"), "WAF", "waf.exe"), filepath.Join(os.Getenv("ProgramData"), "WAF")
	}
	return "", ""
}
func marker() string {
	_, data := locations()
	if data == "" {
		return ""
	}
	return filepath.Join(data, "auto-update.enabled")
}
func Enabled() bool {
	fi, err := os.Lstat(marker())
	return err == nil && fi.Mode().IsRegular()
}
func Managed() bool {
	exe, _ := locations()
	self, err := os.Executable()
	if err != nil || exe == "" || !strings.EqualFold(exe, self) {
		return false
	}
	task := "/etc/systemd/system/qingdun-update.timer"
	if runtime.GOOS == "windows" {
		task = filepath.Join(filepath.Dir(exe), "update.ps1")
	}
	info, err := os.Stat(task)
	return err == nil && info.Mode().IsRegular()
}
func SetEnabled(on bool) error {
	if !Managed() {
		return errors.New("仅系统服务安装版支持此开关，请在宿主机升级")
	}
	if on == Enabled() {
		return nil
	}
	if !on {
		return os.Remove(marker())
	}
	f, err := os.OpenFile(marker(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return f.Close()
}

func writeNew(path string, r io.Reader, mode os.FileMode, limit int64) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(r, limit+1))
	if err == nil && n > limit {
		err = errors.New("升级文件过大")
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}
func copyFile(src, dst string, mode os.FileMode) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	return writeNew(dst, f, mode, 1<<50)
}

type replacement struct {
	dest, src string
	mode      os.FileMode
}

func (p replacement) install(src string) error {
	// Stage on the destination volume so even /usr on a separate partition
	// receives a complete binary in one rename.
	tmp, err := os.MkdirTemp(filepath.Dir(p.dest), ".qd-swap-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	next := filepath.Join(tmp, filepath.Base(p.dest))
	if err = copyFile(src, next, p.mode); err != nil {
		return err
	}
	if err = os.Chmod(next, p.mode); err != nil {
		return err
	}
	return os.Rename(next, p.dest)
}

type switchPlan struct {
	files  []replacement
	stop   func() error
	backup func(string) error
	start  func(bool) error
}

func (p switchPlan) apply(backup string) error {
	// Copy previous program files before stopping anything. A successful
	// rollback keeps both the old program and the matching data backup.
	for i, f := range p.files {
		info, err := os.Lstat(f.dest)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("原安装文件不存在或不是普通文件 %s", f.dest)
		}
		if err = copyFile(f.dest, filepath.Join(backup, fmt.Sprintf("old-%d-%s", i, filepath.Base(f.dest))), 0600); err != nil {
			return err
		}
	}
	fmt.Println("本次备份目录", backup)
	signal.Ignore(os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Reset(os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	n := 0
	err := p.stop()
	if err == nil {
		err = p.backup(backup)
	}
	if err == nil {
		for _, f := range p.files {
			if err = f.install(f.src); err != nil {
				break
			}
			n++
		}
	}
	if err == nil {
		err = p.start(true)
		if err == nil {
			return nil
		}
		if e := p.stop(); e != nil {
			return fmt.Errorf("新版启动校验失败 %v，无法停止新版，请检查备份 %s，%w", err, backup, e)
		}
	}
	for i := n - 1; i >= 0; i-- {
		f := p.files[i]
		if e := f.install(filepath.Join(backup, fmt.Sprintf("old-%d-%s", i, filepath.Base(f.dest)))); e != nil {
			return fmt.Errorf("升级失败 %v，恢复 %s 失败 %w", err, f.dest, e)
		}
	}
	if e := p.start(false); e != nil {
		return fmt.Errorf("升级失败 %v，旧版启动校验失败 %w", err, e)
	}
	return fmt.Errorf("升级失败，已恢复旧版。%w", err)
}

type runner func(...string) (string, error)

func command(timeout time.Duration, dir, bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return commandOutput(dir, exec.CommandContext(ctx, bin, args...))
}

func commandOutput(dir string, cmd *exec.Cmd) (string, error) {
	cmd.Dir = dir
	data, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s 执行失败 %w", filepath.Base(cmd.Path), err)
	}
	return strings.TrimSpace(string(data)), nil
}
func binary(exe string) runner {
	return func(args ...string) (string, error) { return command(15*time.Second, "", exe, args...) }
}
func version(run runner) (string, error) {
	out, err := run("version")
	if err != nil {
		return "", err
	}
	fields := strings.Fields(out)
	if len(fields) < 3 || fields[0] != "轻盾" || fields[1] != "WAF" {
		return "", errors.New("无法识别已安装的轻盾程序")
	}
	v, _, _ := strings.Cut(fields[2], "-baota.")
	if !tagRE.MatchString(v) {
		return "", errors.New("无法识别轻盾版本号")
	}
	return v, nil
}

var revisions = regexp.MustCompile(`目标 R([0-9]+) · 运行 R([0-9]+) · 稳定 R([0-9]+)`)

type snapshot struct {
	rev  string
	hash [32]byte
}

func readState(run runner) (snapshot, error) {
	raw, err := run("status")
	if err != nil {
		return snapshot{}, err
	}
	m := revisions.FindStringSubmatch(raw)
	if m == nil || m[1] != m[2] || m[2] != m[3] {
		return snapshot{}, errors.New("轻盾配置尚未稳定，请稍后重试")
	}
	data, err := run("export")
	if err != nil || data == "" {
		return snapshot{}, errors.New("无法读取已发布站点")
	}
	return snapshot{m[1], sha256.Sum256([]byte(data))}, nil
}
func verifyStarted(run runner, want snapshot) error {
	until := time.Now().Add(35 * time.Second)
	for {
		got, err := readState(run)
		if err == nil {
			if got != want {
				return errors.New("配置版本或站点配置与更新前不一致")
			}
			return nil
		}
		if time.Now().After(until) {
			return fmt.Errorf("未能确认轻盾启动 %w", err)
		}
		time.Sleep(time.Second)
	}
}

func Run(args []string) error {
	fs := flag.NewFlagSet("waf upgrade", flag.ContinueOnError)
	check := fs.Bool("check", false, "仅检查是否有更新")
	scheduled := fs.Bool("scheduled", false, "由系统服务的定时任务调用")
	docker := fs.Bool("docker", false, "升级当前用户官网一键部署的 Docker 实例")
	local := fs.Bool("from-installer", false, "使用当前解压的服务安装包原地升级")
	zipPath := fs.String("bundle", "", "指定已下载的官方免安装 ZIP")
	hash := fs.String("sha256", "", "官方免安装 ZIP 的 SHA-256")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || (*hash == "") != (*zipPath == "") || *local && (*docker || *zipPath != "") || *scheduled && (*check || *docker || *local || *zipPath != "") {
		return errors.New("请检查升级命令参数")
	}
	exe, data := locations()
	if *scheduled && !Enabled() {
		return nil
	}
	root := filepath.Dir(exe)
	if *docker {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		root = filepath.Join(home, ".qingdun-docker")
		exe = filepath.Join(root, hostMember())
	}
	if *check {
		r, err := Latest(context.Background())
		if err != nil {
			return err
		}
		fmt.Println("当前版本", Version, "发布版本", r.Version)
		if !Newer(r.Version, Version) {
			fmt.Println("没有可用更新")
		} else if !r.Compatible() {
			fmt.Println("需要按发行说明手动升级数据库")
		} else {
			fmt.Println("可原地升级")
		}
		return nil
	}
	if exe == "" {
		return errors.New("当前平台只支持使用 -docker 升级官网一键部署")
	}
	if fi, err := os.Lstat(exe); err != nil || !fi.Mode().IsRegular() {
		return errors.New("未找到标准安装，请使用原来的安装账号和部署方式")
	}
	if !*docker {
		if err := privileged(); err != nil {
			return err
		}
	}
	lock := flock.New(filepath.Join(root, ".qingdun-update.lock"))
	ok, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("已有升级正在执行")
	}
	defer lock.Close()
	current, err := version(binary(exe))
	if err != nil {
		return err
	}
	target := Version
	var r Release
	if !*local && *zipPath == "" {
		r, err = Latest(context.Background())
		if err != nil {
			return err
		}
		target = r.Version
		if !Newer(target, current) {
			fmt.Println("当前版本", current, "没有可用更新")
			return nil
		}
		if !r.Compatible() {
			return errors.New("目标版本需要迁移数据库，请按发行说明手动升级")
		}
		*hash = r.SHA
	}
	stage, err := os.MkdirTemp(root, ".qd-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if !*local {
		if *zipPath == "" {
			fmt.Printf("准备下载 %s，原服务继续运行…\n", target)
			*zipPath, err = r.download(context.Background(), stage)
		} else {
			err = verify(*zipPath, *hash, 0)
		}
		if err != nil {
			return err
		}
	}
	candidate := filepath.Join(stage, filepath.Base(exe))
	if *local {
		src, e := os.Executable()
		if e != nil {
			return e
		}
		err = copyFile(src, candidate, 0755)
	} else {
		err = extract(*zipPath, map[string]string{hostMember(): candidate})
	}
	if err != nil {
		return err
	}
	next, err := version(binary(candidate))
	if err != nil {
		return err
	}
	info, err := binary(candidate)("update-schema")
	if err != nil || info != "7/3" {
		return errors.New("升级包与当前数据库不兼容，已停止")
	}
	if r.Version != "" && next != r.Version {
		return errors.New("升级包版本与清单不一致")
	}
	if !Newer(next, current) {
		if next == current {
			fmt.Println("已安装当前版本", current)
			return nil
		}
		return errors.New("禁止通过升级命令降级")
	}
	if *scheduled && !Enabled() {
		return nil
	}
	// Don't switch a scheduled job outside the maintenance hour after a slow download.
	if *scheduled && time.Now().Hour() != 3 {
		return errors.New("已过凌晨 3 点维护时段，暂不重启")
	}
	fmt.Println("准备升级", current, "→", next)
	if *docker {
		err = upgradeDocker(root, stage, candidate, *zipPath, *hash, current, next)
	} else {
		err = upgradeService(exe, data, candidate)
	}
	if err != nil {
		return err
	}
	fmt.Println("升级完成", next, "已核对原配置和运行状态")
	return nil
}
