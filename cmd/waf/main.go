package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"qingdun/internal/bootstrap"
	"qingdun/internal/connect"
	"qingdun/internal/domain"
	"qingdun/internal/storage/sqlite"
	"qingdun/internal/update"
	"runtime"
	"strings"
	"syscall"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "轻盾 WAF", err)
		os.Exit(1)
	}
}
func run() error {
	args := os.Args[1:]
	verb := "console"
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		verb = args[0]
		args = args[1:]
	}
	if verb == "nginx-worker" {
		return connect.NginxWorker(args, os.Stdout)
	}
	if verb == "panel-helper" {
		return bootstrap.PanelHelper(args)
	}
	if verb == "docker-console" {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		return bootstrap.DockerConsole(ctx)
	}
	if verb == "upgrade" {
		return update.Run(args)
	}
	if verb == "update-schema" {
		fmt.Println(sqlite.Schema())
		return nil
	}
	if verb == "version" {
		fmt.Println("轻盾 WAF " + update.Version + " · Coraza 3.8.1 · OWASP CRS 4.25.2 LTS")
		return nil
	}
	def, err := os.UserConfigDir()
	arg := ""
	if verb == "panel-confirm" {
		if len(args) == 0 {
			return fmt.Errorf("请提供已发布的宝塔站点域名")
		}
		arg, args = args[0], args[1:]
	}
	if verb == "check" || verb == "apply" || verb == "rollback" {
		if len(args) == 0 {
			return fmt.Errorf("请指定草稿文件或版本号")
		}
		arg = args[0]
		args = args[1:]
	}
	o := domain.Options{}
	f := flag.NewFlagSet("waf "+verb, flag.ExitOnError)
	base := f.Int64("base", -1, "待替换的版本号")
	confirmed := f.Bool("confirm-block", false, "确认已验证正常业务及回退路径")
	reason := f.String("reason", "", "变更说明")
	home := ""
	if err == nil {
		home = filepath.Join(def, "qingdun")
	}
	exe, _ := os.Executable()
	installed := false
	if runtime.GOOS == "linux" && exe == "/usr/bin/waf" {
		home = "/var/lib/waf"
		installed = true
	}
	if runtime.GOOS == "windows" && strings.EqualFold(exe, filepath.Join(os.Getenv("ProgramFiles"), "WAF", "waf.exe")) {
		home = filepath.Join(os.Getenv("ProgramData"), "WAF")
		installed = true
	}
	dir := f.String("data", home, "专用数据目录")
	f.BoolVar(&o.Docker, "docker", false, "通过 Docker 共享网络访问应用服务名")
	f.StringVar(&o.Bind, "bind", "127.0.0.1", "业务监听 IP")
	var conn connect.Options
	var container string
	if verb == "connect" {
		f.StringVar(&container, "container", "", "在 Docker 宿主机接入 Nginx，填 auto 或容器名")
		f.StringVar(&conn.Site, "site", "", "已登记的站点域名")
		f.StringVar(&conn.Adapter, "adapter", "", "nginx、openresty、traefik、haproxy、envoy")
		f.StringVar(&conn.Detector, "detector", "", "检测服务 IP 和端口")
		f.StringVar(&conn.Config, "config", "", "代理主配置文件")
		f.StringVar(&conn.Binary, "bin", "", "代理可执行文件")
		f.BoolVar(&conn.InstallNJS, "install-njs", false, "接入 Nginx 时允许安装匹配的 njs 模块，无需升级代理")
		f.BoolVar(&conn.Apply, "apply", false, "备份并自动接入，默认只预览。Nginx 和 OpenResty 自动重载")
		f.BoolVar(&conn.External, "external", false, "在独立代理主机操作，需先在轻盾发布站点并指定检测地址")
		f.StringVar(&conn.Workdir, "workdir", "", "Traefik 或 Windows Nginx 的实际启动目录")
		f.BoolVar(&conn.Offline, "offline", false, "确认 Traefik 已停止，可准备文件热更新配置")
		f.StringVar(&conn.Output, "out", "", "生成适合现有代理的接入文件，指定一个新目录")
	}
	f.IntVar(&o.Proxy, "proxy-port", 9080, "插件检测与可信代理入口")
	f.IntVar(&o.HTTPS, "https-port", 443, "直接接入端口")
	f.IntVar(&o.Admin, "admin-port", 9090, "控制台端口")
	f.StringVar(&o.AdminBind, "admin-bind", "", "控制台监听 IP，默认监听所有网卡")
	f.StringVar(&o.AdminHost, "admin-host", "", "额外允许访问控制台的域名，不含端口")
	f.StringVar(&o.AdminCert, "admin-cert", "", "控制台 HTTPS 证书链（PEM）")
	f.StringVar(&o.AdminKey, "admin-key", "", "控制台 HTTPS 私钥（PEM）")
	allowLocal := f.Bool("allow-local", false, "为运行中的控制台白名单添加本机回环地址")
	if err = f.Parse(args); err != nil {
		return err
	}
	if *dir == "" {
		return fmt.Errorf("未找到用户目录，请通过 -data 指定专用目录")
	}
	path, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("无法解析参数")
	}
	if verb == "docker-link" || verb == "panel-link" {
		return bootstrap.RelayDocker(path, verb)
	}
	if verb == "panel-confirm" {
		return bootstrap.ConfirmPanel(path, arg)
	}
	if *allowLocal {
		if verb != "console" {
			return fmt.Errorf("-allow-local 仅适用于 console 命令")
		}
		return bootstrap.Client(path, "console-local")
	}
	if verb == "connect" {
		if container != "" {
			return connect.Docker(conn, container)
		}
		return bootstrap.Connect(path, conn, o.Proxy)
	}
	switch verb {
	case "status", "check", "apply", "rollback", "doctor", "export":
		return bootstrap.Command(path, verb, arg, *base, *reason, *confirmed)
	}
	if verb == "console" {
		if err = bootstrap.Client(path, "console"); err == nil {
			return nil
		}
		if installed && strings.EqualFold(path, home) {
			return fmt.Errorf("无法打开已安装服务的控制台，请检查服务状态和管理员权限。%w", err)
		}
	}
	if verb == "service" {
		return service(path, o)
	}
	if verb != "serve" && verb != "console" {
		return fmt.Errorf("用法 waf [console|serve|status|doctor|export|check|apply|rollback|connect|version|upgrade|panel-helper|panel-confirm]")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return bootstrap.Run(ctx, path, o, verb == "console", func() { fmt.Println("轻盾 WAF 已启动 · 数据目录", path) })
}
