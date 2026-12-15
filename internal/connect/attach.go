package connect

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"qingdun/internal/domain"
	"qingdun/packaging"
)

type Options struct {
	packaging.Connection
	Config, Binary, Output, Workdir string
	panelDir                        string
	Apply, External, Offline        bool
	InstallNJS                      bool `json:"-"`
}

type State struct {
	Port  int
	Bind  string
	Sites []Registered
}
type Registered struct{ Host, Entry, Proxy string }

var configs = map[string][]string{
	"nginx":     {"/etc/nginx/nginx.conf", "/opt/homebrew/etc/nginx/nginx.conf", "/usr/local/etc/nginx/nginx.conf"},
	"openresty": {"/usr/local/openresty/nginx/conf/nginx.conf", "/etc/openresty/nginx.conf"},
	"haproxy":   {"/etc/haproxy/haproxy.cfg", "/usr/local/etc/haproxy/haproxy.cfg"},
	"envoy":     {"/etc/envoy/envoy.yaml", "/etc/envoy/envoy.yml"},
	"traefik":   {"/etc/traefik/traefik.yml", "/etc/traefik/traefik.yaml"},
}

func (o *Options) defaults() error {
	if o.Adapter == "" {
		_, ng := exec.LookPath("nginx")
		_, or := exec.LookPath("openresty")
		if strings.Contains(strings.ToLower(o.Binary+o.Config), "openresty") || (o.Binary == "" && o.Config == "" && ng != nil && or == nil) {
			o.Adapter = "openresty"
		} else {
			o.Adapter = "nginx"
		}
	}
	if _, ok := configs[o.Adapter]; !ok {
		return errors.New("请选择支持的反向代理")
	}
	prefix := "QD_" + strings.ToUpper(o.Adapter)
	if o.Config == "" {
		o.Config = os.Getenv(prefix + "_CONFIG")
	}
	if err := platformDefaults(o); err != nil {
		return err
	}
	if o.Config == "" {
		for _, path := range configs[o.Adapter] {
			if _, err := os.Stat(path); err == nil {
				if o.Config != "" {
					return errors.New("存在多份主配置，请在代理主机上用 -config 指定正在使用的文件")
				}
				o.Config = path
			}
		}
	}
	if o.Config == "" {
		return fmt.Errorf("未找到 %s 主配置，请核对代理是否与轻盾同机，非标准路径可在代理主机上指定 -config", o.Adapter)
	}
	path, err := filepath.Abs(o.Config)
	if err != nil {
		return err
	}
	o.Config = path
	if o.Adapter == "traefik" {
		if o.Workdir == "" {
			o.Workdir = os.Getenv("QD_TRAEFIK_WORKDIR")
		}
		if o.Workdir == "" {
			return errors.New("需指定 Traefik 实际工作目录，请在代理主机上使用 -workdir")
		}
		o.Workdir, err = filepath.Abs(o.Workdir)
		return err
	}
	if o.Binary == "" {
		o.Binary = os.Getenv(prefix + "_BIN")
	}
	if o.Binary == "" {
		o.Binary = o.Adapter
	}
	path, err = exec.LookPath(o.Binary)
	if err != nil && o.Adapter == "openresty" && o.Binary == "openresty" {
		path, err = exec.LookPath("/usr/local/openresty/nginx/sbin/nginx")
	}
	if err != nil || !filepath.IsAbs(path) {
		return fmt.Errorf("未找到 %s 程序，请在代理主机上用 -bin 指定绝对路径", o.Adapter)
	}
	o.Binary = path
	return nil
}

func (o Options) test(reload bool) error {
	args := []string{"-t", "-c", filepath.ToSlash(o.Config)}
	switch o.Adapter {
	case "nginx", "openresty":
		if reload {
			args = []string{"-s", "reload", "-c", filepath.ToSlash(o.Config)}
		}
		if o.Adapter == "nginx" && runtime.GOOS == "windows" {
			args = append([]string{"-p", filepath.ToSlash(o.Workdir) + "/"}, args...)
		}
	case "haproxy":
		args = []string{"-c", "-f", o.Config}
	case "envoy":
		args = []string{"--mode", "validate", "-c", o.Config}
	case "traefik":
		return nil // File and router structure validated while planning.
	default:
		return errors.New("不支持此代理")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, o.Binary, args...)
	if runtime.GOOS == "windows" && o.Adapter == "nginx" {
		cmd.Dir = o.Workdir
	}
	if err := cmd.Run(); err != nil {
		if reload {
			return errors.New("重载请求失败，请检查代理进程和重载权限")
		}
		hint := "请检查代理配置和权限"
		switch o.Adapter {
		case "nginx":
			hint += "，并核对原有模块的加载指令"
		case "haproxy":
			hint += "，并确认已支持 Lua"
		case "openresty", "envoy":
			hint += "，并确认已启用 Lua"
		}
		return fmt.Errorf("%s 配置检查失败。%s", o.Adapter, hint)
	}
	return nil
}

// Prepare reads only local files. The caller must confirm the plan before Apply.
// No config text, binary flags or secrets are returned to the browser.
type Plan struct {
	o                             Options
	original, updates, assets     map[string]string
	dir                           string
	Summary                       string
	Existing                      bool
	NJS, Nginx                    string
	loadModule, moduleFingerprint string
	pkg                           *modulePackage
}

func (p *Plan) NeedsNJS() bool { return p.pkg != nil }
func (p *Plan) Reloads() bool  { return p.o.Adapter == "nginx" || p.o.Adapter == "openresty" }
func (p *Plan) Digest() string {
	return domain.Hash([]any{p.o, p.original, p.updates, p.assets, p.NJS, p.Nginx, p.moduleFingerprint, p.pkg})
}
func (p *Plan) Count() int { return len(p.updates) }

func Prepare(o Options) (*Plan, error) {
	if err := o.defaults(); err != nil {
		return nil, err
	}
	p := &Plan{o: o, updates: map[string]string{}, original: map[string]string{}, assets: map[string]string{}}
	if o.Adapter == "nginx" || o.Adapter == "openresty" {
		if err := p.nginx(); err != nil {
			return nil, err
		}
	} else {
		files, err := o.Files()
		if err != nil {
			return nil, err
		}
		raw, err := readFile(o.Config)
		if err != nil {
			return nil, err
		}
		p.original[o.Config] = raw
		switch o.Adapter {
		case "haproxy":
			err = p.haproxy(raw, files)
		case "envoy":
			err = p.envoy(raw, files)
		case "traefik":
			err = p.traefik(raw, files)
		}
		if err != nil {
			return nil, err
		}
	}
	if p.dir != "" {
		if _, err := os.Lstat(p.dir); !os.IsNotExist(err) {
			return nil, errors.New("接入目录已存在或不可写，无法安全覆盖")
		}
	}
	return p, nil
}

func (p *Plan) nginx() error {
	o := &p.o
	l, err := discoverWithPanel(o.Config, o.Site, o.panelDir)
	if err != nil {
		return err
	}
	o.Site = l.site
	files, err := o.Files()
	if err != nil {
		return err
	}
	dir := filepath.Join(filepath.Dir(o.Config), "qingdun-"+domain.Hash(o.Connection)[:16])
	include := func(file string) string { return "include " + nginxPath(filepath.Join(dir, file)) + ";" }
	if o.Adapter == "nginx" {
		if err = p.detectNJS(l.loaded, dir); err != nil {
			return err
		}
	}
	p.original = l.files
	locations := append([]*block{l.location}, l.others...)
	p.Summary = fmt.Sprintf("检查 %d 个转发路径，保留原有应用地址与证书", len(locations))
	found := 0
	serverLinked := false
	for _, b := range append([]*block{l.http, l.server}, locations...) {
		for _, k := range []string{"js_access", "access_by_lua", "access_by_lua_file", "access_by_lua_block", "satisfy"} {
			if len(b.named(k)) > 0 {
				return fmt.Errorf("发现已有 %s，为保留原有访问控制已停止接入", k)
			}
		}
		if b == l.http {
			continue
		}
		linked := false
		for _, v := range b.named("include") {
			line := strings.Join(v.words, " ") + ";"
			if len(v.words) == 2 {
				line = "include " + nginxPath(v.words[1]) + ";"
			}
			if b != l.server && line == include("access.conf") {
				if linked {
					return errors.New("同一路径重复引用轻盾配置")
				}
				linked = true
				found++
				continue
			}
			if b == l.server && line == include("server.conf") {
				serverLinked = true
				continue
			}
			if strings.Contains(line, "qingdun") {
				if len(v.words) == 2 && panelSnippet(v.words[1], o.panelDir) {
					if _, checked := l.files[v.words[1]]; checked {
						continue
					}
				}
				return errors.New("发现不同的轻盾接入配置，已停止重复写入")
			}
		}
	}
	if found > 0 || serverLinked {
		if found != len(locations) || (o.Adapter == "openresty" && !serverLinked) {
			return errors.New("部分路径已有接入配置，已停止重复写入")
		}
		if o.Adapter == "openresty" {
			if s, e := readFile(filepath.Join(dir, "server.conf")); e != nil || s != files["server.conf"] {
				return errors.New("原有内部检测配置已变化，请核对备份")
			}
		}
		access := filepath.Join(dir, "access.conf")
		old, e := readFile(access)
		if e != nil {
			return errors.New("已有接入文件缺失，请核对备份")
		}
		if old != files["access.conf"] {
			// Only replace the exact, unmodified capture-only version shipped
			// through v0.2-dev.3. Leave custom Lua and other adapters alone.
			const legacy = "6b824a573181c6125e89ae45dcc88a4f7c5125ade4740336a8bc0b6523737bb8"
			if o.Adapter != "openresty" || fmt.Sprintf("%x", sha256.Sum256([]byte(old))) != legacy {
				return errors.New("已有接入文件发生变化，请核对备份")
			}
			if real, err := filepath.EvalSymlinks(dir); err != nil || real != dir {
				return errors.New("接入目录路径已变化，未更新插件")
			}
			p.original[access] = old
			p.updates[access] = files["access.conf"]
			p.Summary = "更新本站 Lua 检测插件以支持 HTTP/2，保留原转发地址与证书"
			return nil
		}
		if p.loadModule != "" {
			return errors.New("已有轻盾接入记录但 njs 加载配置缺失，请先核对原配置与备份。")
		}
		p.Existing = true
		return nil
	}
	edits := map[string][]insertion{}
	add := func(b *block, code string) {
		edits[b.file] = append(edits[b.file], insertion{b.start, "\n    " + code + "\n"})
	}
	for _, loc := range locations {
		target := loc.named("proxy_pass")[0]
		if len(target.words) != 2 || strings.Contains(target.words[1], o.Detector) {
			return errors.New("请确认现有代理直接转发到应用，不能指向检测端口")
		}
		add(loc, include("access.conf"))
	}
	if o.Adapter == "nginx" {
		if p.loadModule != "" {
			edits[o.Config] = append(edits[o.Config], insertion{0, "load_module " + nginxPath(p.loadModule) + ";\n"})
		}
		if !strings.Contains(l.files[l.http.file], "# qingdun shared njs") {
			add(l.http, include("http.conf")+" # qingdun shared njs")
		}
		files["http.conf"] = strings.ReplaceAll(files["http.conf"], "/etc/nginx/qingdun/qingdun.js", nginxPath(filepath.Join(dir, "qingdun.js")))
	} else {
		add(l.server, include("server.conf"))
	}
	p.dir, p.assets = dir, files
	for path, ops := range edits {
		p.updates[path] = insert(l.files[path], ops)
	}
	return nil
}

func Run(o Options, state State, register func(string, string) error) error {
	if o.Output != "" && o.Apply {
		return errors.New("导出和自动接入只能选择一种操作")
	}
	if o.External && (o.Output != "" || o.Adapter == "" || o.Site == "" || o.Detector == "") {
		return errors.New("独立接入需指定 -adapter、-site 和 -detector，并先在轻盾中发布站点")
	}
	if o.Detector == "" {
		o.Detector = fmt.Sprintf("127.0.0.1:%d", state.Port)
	}
	for _, s := range state.Sites {
		if s.Host == o.Site && o.Adapter == "" && (domain.Site{Entry: s.Entry}).Plugin() {
			o.Adapter = s.Entry
		}
	}
	if o.Output != "" {
		if err := o.Export(o.Output); err != nil {
			return err
		}
		fmt.Println("已从轻盾内置资源生成", o.Adapter, o.Site, o.Output)
		return nil
	}
	if !o.External && ((state.Bind != "127.0.0.1" && state.Bind != "0.0.0.0") || o.Detector != fmt.Sprintf("127.0.0.1:%d", state.Port)) {
		return errors.New("跨机器或容器请在代理主机使用 -external 并指定轻盾内网检测地址")
	}
	p, err := Prepare(o)
	if err != nil {
		return err
	}
	o = p.o
	known := o.External
	for _, s := range state.Sites {
		if s.Host != o.Site {
			continue
		}
		if s.Entry != o.Adapter || s.Proxy != "127.0.0.1" {
			return errors.New("站点接入方式或代理 IP 不同，请在控制台核对")
		}
		known = true
	}
	if p.Existing {
		if !known {
			return errors.New("已有接入配置但站点未登记，请核对原站点")
		}
		if err = o.test(false); err != nil {
			return err
		}
		fmt.Println("已存在此站点的接入配置，未重复写入", o.Site)
		return nil
	}
	fmt.Printf("%s · %s · 检测 %s\n%s\n", o.Adapter, o.Site, o.Detector, p.Summary)
	if p.NJS != "" {
		fmt.Println("Nginx", p.Nginx, "· njs ·", p.NJS)
	}
	if !known {
		fmt.Println("将在轻盾登记网站，默认只观察规则命中。")
	}
	if !p.Reloads() {
		fmt.Println("仅准备配置，不会重启业务。请按原运维方式重载或重启代理。")
	}
	if !o.Apply {
		flags := "-apply"
		if p.NeedsNJS() {
			flags += " -install-njs"
		}
		fmt.Printf("预览完成，尚未修改文件。确认后在原命令追加 %s。\n", flags)
		return nil
	}
	if known {
		register = nil
	}
	backups, err := p.Apply(register)
	if err != nil {
		return err
	}
	for _, b := range backups {
		fmt.Println("原配置备份", b)
	}
	if p.Reloads() {
		fmt.Println("已通过配置检查并发送平滑重载命令。请用测试请求核对站点收到检测记录。")
	} else {
		fmt.Println("配置已生成并写入，等待代理重新加载。")
	}
	return nil
}

// Apply locks before re-reading all inputs, including files not directly
// edited. A stale preview, even in a different site file, needs a new check.
func (p *Plan) Apply(register func(string, string) error) (map[string]string, error) {
	if p.Existing || len(p.updates) == 0 {
		return nil, errors.New("未发现需要写入的内容")
	}
	if p.NeedsNJS() && !p.o.InstallNJS {
		return nil, errors.New("缺少 njs。请在轻盾确认安装，或在命令中追加 -install-njs 授权自动安装。未修改代理配置。")
	}
	o := p.o
	lock := flock.New(o.Config + ".qingdun.lock")
	ok, err := lock.TryLock()
	if err != nil || !ok {
		return nil, errors.New("无法锁定配置目录，请确认写入权限或等待其他接入操作结束")
	}
	defer lock.Unlock()
	check, err := Prepare(o)
	if err != nil || check.Digest() != p.Digest() {
		return nil, errors.New("代理配置已变化，请重新检查")
	}
	if err = o.test(false); err != nil {
		return nil, err
	}
	var module []byte
	if p.NeedsNJS() {
		module, err = p.pkg.extract()
		if err != nil {
			return nil, err
		}
		current, e := Prepare(o)
		if e != nil || current.Digest() != p.Digest() {
			return nil, errors.New("获取 njs 期间代理配置或模块发生变化，请重新检查")
		}
	}
	backups := map[string]string{}
	if p.dir != "" {
		if err = os.Mkdir(p.dir, 0755); err != nil {
			return nil, errors.New("无法建立接入目录，请确认配置目录写入权限")
		}
		defer func() {
			if len(backups) == 0 {
				os.RemoveAll(p.dir)
			}
		}()
		if module != nil {
			if err = os.WriteFile(p.loadModule, module, 0644); err != nil {
				return nil, err
			}
			if _, err = moduleID(p.loadModule); err != nil {
				return nil, err
			}
			if p.pkg.NeedsXML {
				ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel()
				if err = installXML(ctx); err != nil {
					return nil, err
				}
			}
			if o.probe(p.loadModule) != nil {
				return nil, errors.New("njs 试加载失败，请核对 Nginx 编译版本和系统依赖。已撤销本次安装，原配置未改动。")
			}
		}
		for name, s := range p.assets {
			file := filepath.Join(p.dir, name)
			if err = os.MkdirAll(filepath.Dir(file), 0755); err != nil {
				return nil, err
			}
			if err = os.WriteFile(file, []byte(s), 0644); err != nil {
				return nil, err
			}
		}
	}
	undo := func(reason error) (map[string]string, error) {
		var failed []error
		for path, backup := range backups {
			if e := os.Rename(backup, path); e != nil {
				failed = append(failed, e)
			} else {
				delete(backups, path)
			}
		}
		if len(failed) > 0 {
			return backups, errors.Join(reason, errors.New("恢复代理配置失败，请检查备份"), errors.Join(failed...))
		}
		return nil, fmt.Errorf("已恢复代理原配置。%w", reason)
	}
	paths := make([]string, 0, len(p.updates))
	for path := range p.updates {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		if s, e := readFile(path); e != nil || s != p.original[path] {
			return undo(errors.New("原配置发生变化，请重新预览"))
		}
		backup, e := replace(path, p.updates[path])
		if e != nil {
			return undo(e)
		}
		backups[path] = backup
	}
	if err = o.test(false); err != nil {
		return undo(err)
	}
	if register != nil {
		if err = register(o.Site, o.Adapter); err != nil {
			return undo(err)
		}
		fmt.Println("已登记观察站点", o.Site)
	}
	if p.Reloads() {
		if err = o.test(true); err != nil {
			return undo(err)
		}
	}
	return backups, nil
}

// Stage the file alongside the original and retain its original inode as a
// backup. Refuse cross-filesystem operations instead of truncating in place.
func replace(path, text string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".qingdun-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if _, err = f.WriteString(text); err == nil {
		err = keepOwner(f, info)
	}
	if err == nil {
		err = f.Chmod(info.Mode().Perm())
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return "", errors.Join(err, closeErr)
	}
	backup := f.Name() + ".bak"
	if err = os.Link(path, backup); err != nil {
		return "", err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		os.Remove(backup)
		return "", err
	}
	return backup, nil
}
