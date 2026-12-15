package bootstrap

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

const helperDir = "/etc/systemd/system"

func helperUnit(docker bool) (name, exe, text string) {
	name, exe, after, work, flags := "qingdun-panel.service", "/usr/bin/waf", "qingdun-waf.service", "/", ""
	if docker {
		name, after, work, flags = "qingdun-docker-panel.service", "docker.service", "/root/.qingdun-docker", " --docker"
		exe = work + "/artifacts/" + runtime.GOARCH + "/waf"
	}
	text = fmt.Sprintf(`[Unit]
Description=Qingdun Baota Nginx connector
After=%s

[Service]
Type=simple
WorkingDirectory=%s
ExecStart=%s panel-helper%s
Restart=always
RestartSec=5
PrivateTmp=yes
NoNewPrivileges=yes
Environment=HOME=/root

[Install]
WantedBy=multi-user.target
`, after, work, exe, flags)
	return
}

// A root unit must never follow an install path writable by another account.
func trustedHelper(path string) bool {
	for p := path; p != "/"; p = filepath.Dir(p) {
		info, e := os.Lstat(p)
		if e != nil || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 || info.Sys().(*syscall.Stat_t).Uid != 0 {
			return false
		}
		if p == path && (!info.Mode().IsRegular() || info.Mode().Perm()&0100 == 0) {
			return false
		}
	}
	return true
}

func setupPanelHelper(docker bool) error {
	name, exe, unit := helperUnit(docker)
	path := filepath.Join(helperDir, name)
	prev, err := os.ReadFile(path)
	present := err == nil
	if present && string(prev) != unit || err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("请检查已有的 %s，未覆盖原文件", path)
	}
	if !present {
		for _, p := range []string{"/www/server/nginx/sbin/nginx", "/www/server/nginx/conf/nginx.conf", "/www/server/panel/vhost/nginx"} {
			if _, e := os.Stat(p); os.IsNotExist(e) {
				return nil
			} else if e != nil {
				return e
			}
		}
	}
	if os.Geteuid() != 0 || !trustedHelper(exe) {
		return errors.New("请由 root 在标准安装目录启用宝塔助手")
	}
	actual, e := os.Executable()
	if e != nil || actual != exe {
		return fmt.Errorf("请使用已安装的 %s 启用宝塔助手", exe)
	}
	if _, err = os.Stat("/run/systemd/system"); err != nil {
		return errors.New("未找到 systemd，请保留启动窗口进行接入")
	}
	if !present {
		answer := os.Getenv("QD_PANEL_HELPER")
		if answer == "" {
			fmt.Fprintln(os.Stderr, "检测到宝塔 Nginx。宝塔助手随系统启动，用于识别代理 IP，并在管理员确认后备份和接入站点。")
			if tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0); err == nil {
				defer tty.Close()
				fmt.Fprint(tty, "启用本机宝塔助手？[y/N] ")
				answer, _ = bufio.NewReader(tty).ReadString('\n')
			}
		}
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "1", "y", "yes", "是":
		default:
			fmt.Println("未启用宝塔助手。需要时重新运行安装程序即可。")
			return nil
		}
		f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if e != nil {
			return e
		}
		_, e = f.WriteString(unit)
		if closeErr := f.Close(); e == nil {
			e = closeErr
		}
		if e != nil {
			os.Remove(path)
			return e
		}
	}
	control := func(args ...string) error {
		cmd := exec.Command("systemctl", args...)
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	if err = control("daemon-reload"); err != nil {
		return err
	}
	if !present || os.Getenv("QD_PANEL_HELPER") == "1" {
		if err = control("enable", name); err != nil {
			return err
		}
	} else if control("is-enabled", "--quiet", name) != nil {
		fmt.Println("宝塔助手已停用，保留原设置。")
		return nil
	}
	if err = control("restart", name); err != nil {
		return err
	}
	fmt.Println("宝塔助手已启动。关闭终端后仍可在站点管理中检测宝塔 Nginx。")
	return nil
}

func PanelHelper(args []string) error {
	fs := flag.NewFlagSet("waf panel-helper", flag.ContinueOnError)
	docker := fs.Bool("docker", false, "连接同机一键部署的轻盾容器")
	setup := fs.Bool("setup", false, "安装或更新本机宝塔助手")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("请检查宝塔助手参数")
	}
	if *setup {
		return setupPanelHelper(*docker)
	}
	return runPanelHelper(*docker)
}
