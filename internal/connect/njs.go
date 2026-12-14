package connect

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Only release maintainers regenerate this index. packaging/njs_catalog.py
// authenticates the signed Release and the digest of each Packages file.
// No URL, package, version or filesystem path is supplied by an HTTP client.
//
//go:embed njs_catalog.tsv
var moduleCatalog string

const njsFile = "ngx_http_js_module.so"

type modulePackage struct {
	System, Channel, Arch, Version, SHA256, Cache, Suite, Source, Embedded string
	NeedsXML                                                               bool
}

func (pkg modulePackage) name() string {
	switch pkg.System {
	case "centos":
		return "nginx-module-njs-" + pkg.Version + ".el" + pkg.Suite + ".ngx." + pkg.Arch + ".rpm"
	case "alpine":
		return "nginx-module-njs-" + pkg.apkVersion() + ".apk"
	case "windows":
		return "ngx_http_js_module.dll"
	}
	return "nginx-module-njs_" + pkg.Version + "_" + pkg.Arch + ".deb"
}
func (pkg modulePackage) url() string {
	if pkg.System == "windows" {
		return pkg.Source
	}
	base := "https://nginx.org/packages/"
	if pkg.Channel == "mainline" {
		base += "mainline/"
	}
	switch pkg.System {
	case "centos":
		return base + "centos/" + pkg.Suite + "/" + pkg.Arch + "/RPMS/" + pkg.name()
	case "alpine":
		return base + "alpine/" + pkg.Suite + "/main/" + pkg.Arch + "/" + pkg.name()
	}
	return base + pkg.System + "/pool/nginx/n/nginx-module-njs/" + pkg.name()
}
func (pkg modulePackage) version() string {
	_, s, _ := strings.Cut(pkg.Version, "+")
	v, _, _ := strings.Cut(s, "-")
	return v
}

func lookupPackage(version, arch, suite string) (modulePackage, bool) {
	for _, row := range strings.Split(moduleCatalog, "\n") {
		v := strings.Split(row, "\t")
		if len(v) == 5 && v[2] == arch && strings.HasPrefix(v[3], version+"+") && strings.HasSuffix(v[3], "~"+suite) {
			return modulePackage{System: v[0], Channel: v[1], Arch: v[2], Version: v[3], SHA256: v[4]}, true
		}
	}
	return modulePackage{}, false
}

// Require the native package's exact nginx-rX.Y.Z ABI, suite and architecture.
// An upstream version string alone is insufficient for vendor/custom builds.
func matchPackage(version, meta string) (modulePackage, error) {
	unsupported := fmt.Errorf("未找到适配 Nginx %s 的 njs。请确认使用的是清单内的 nginx.org 软件包。请使用匹配的模块或更新轻盾。代理配置未改动。", version)
	v := strings.Split(strings.TrimSpace(meta), "\t")
	if len(v) != 4 || v[0] != "install ok installed" || v[2] != runtime.GOARCH {
		return modulePackage{}, unsupported
	}
	base, suite, ok := strings.Cut(v[1], "~")
	if !ok || !strings.HasPrefix(base, version+"-") {
		return modulePackage{}, unsupported
	}
	provides := false
	for _, name := range strings.Split(v[3], ",") {
		if strings.TrimSpace(name) == "nginx-r"+version {
			provides = true
		}
	}
	pkg, ok := lookupPackage(version, v[2], suite)
	if !provides || !ok {
		return modulePackage{}, unsupported
	}
	return pkg, nil
}

func selectPackage(o Options, version string) (modulePackage, error) {
	if runtime.GOOS == "windows" {
		return windowsPackage(o.Binary, version)
	}
	binary, e1 := os.Stat(o.Binary)
	native, e2 := os.Stat("/usr/sbin/nginx")
	if runtime.GOOS != "linux" || e1 != nil || e2 != nil || !os.SameFile(binary, native) {
		return modulePackage{}, errors.New("未检测到可用的 njs。此 Nginx 安装来源暂不支持自动安装，已保留原配置。")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	pkg, err := linuxPackage(ctx, version)
	if err != nil {
		return modulePackage{}, err
	}
	cache := os.Getenv("QD_NJS_CACHE")
	if cache == "" {
		cache = "/var/cache/apt/archives"
		if pkg.System == "centos" || pkg.System == "alpine" {
			cache = "/var/cache/qingdun"
		}
	}
	path := filepath.Join(cache, pkg.name())
	if _, err = os.Lstat(path); err == nil {
		pkg.Cache = path
	} else if !os.IsNotExist(err) {
		return modulePackage{}, errors.New("无法检查 njs 离线缓存目录，请核对权限。")
	}
	return pkg, nil
}

// Return a fingerprint for confirmation binding. These are the two features
// required by the adapter, including the asynchronous request body API.
func moduleID(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<20 {
		return "", errors.New("无法检查 njs 模块文件")
	}
	data, err := io.ReadAll(io.LimitReader(f, 64<<20))
	if err != nil {
		return "", err
	}
	if !bytes.Contains(data, []byte("js_access")) || !bytes.Contains(data, []byte("readRequestArrayBuffer")) {
		return "", errors.New("现有 njs 缺少请求检查能力，需 0.9.9 或以上版本。轻盾不会覆盖已安装的模块。")
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

// A disposable nginx -t checks js_access, without reading the active sites,
// opening a listener or sending a signal to the master process.
func (o Options) probe(module string) error {
	dir, err := os.MkdirTemp("", "qd-njs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	load := ""
	if module != "" {
		if !filepath.IsAbs(module) || !safePath.MatchString(filepath.ToSlash(module)) {
			return errors.New("njs 模块路径无法安全使用")
		}
		load = "load_module " + nginxPath(module) + ";\n"
	}
	config := load + `error_log stderr;
pid probe.pid;
events {}
http {
 access_log off;
 client_body_temp_path body;
 proxy_temp_path proxy;
 fastcgi_temp_path fastcgi;
 uwsgi_temp_path uwsgi;
 scgi_temp_path scgi;
 js_import qd from probe.js;
 js_shared_dict_zone zone=qingdun_check:128k timeout=2s;
 server { listen 127.0.0.1:19090; location / { js_access qd.check; } }
}`
	if err = os.WriteFile(filepath.Join(dir, "probe.js"), []byte("function check(r){} export default {check};"), 0600); err != nil {
		return err
	}
	conf := filepath.Join(dir, "test.conf")
	if err = os.WriteFile(conf, []byte(config), 0600); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, o.Binary, "-p", filepath.ToSlash(dir)+"/", "-e", "stderr", "-t", "-c", filepath.ToSlash(conf)).Run()
}

var nginxVersion = regexp.MustCompile(`nginx/([0-9]+\.[0-9]+\.[0-9]+)`)

func (p *Plan) detectNJS(loaded, dir string) error {
	o := p.o
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, o.Binary, "-V").CombinedOutput()
	if err != nil {
		return errors.New("无法读取 Nginx 版本，请核对程序和执行权限。")
	}
	info := string(out)
	hit := nginxVersion.FindStringSubmatch(info)
	if len(hit) != 2 {
		return errors.New("无法确认 Nginx 版本，已停止自动接入。")
	}
	p.Nginx = hit[1]
	prefix, modules := "/usr/local/nginx", "modules"
	for _, part := range strings.Fields(info) {
		if v, ok := strings.CutPrefix(part, "--prefix="); ok {
			prefix = v
		}
		if v, ok := strings.CutPrefix(part, "--modules-path="); ok {
			modules = v
		}
	}
	if runtime.GOOS == "windows" {
		prefix = o.Workdir
	}
	resolve := func(path string) string {
		if !filepath.IsAbs(path) {
			return filepath.Join(prefix, path)
		}
		return path
	}
	if loaded == "" && o.probe("") == nil {
		p.NJS = "已内置，直接使用"
		return nil
	}
	paths := []string{resolve(filepath.Join(modules, njsFile)), resolve(filepath.Join("modules", njsFile))}
	if runtime.GOOS == "windows" {
		paths = append(paths, resolve(filepath.Join(modules, "ngx_http_js_module.dll")), resolve("ngx_http_js_module.dll"))
	}
	if loaded != "" {
		paths = []string{resolve(loaded)}
	}
	for _, path := range paths {
		st, e := os.Stat(path)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil || !st.Mode().IsRegular() {
			return errors.New("无法读取已有 njs 模块，请检查文件和权限。")
		}
		id, e := moduleID(path)
		if e != nil {
			return e
		}
		if o.probe(path) != nil {
			return errors.New("已有 njs 无法与当前 Nginx 一起加载，请核对模块版本及依赖。未修改代理配置。")
		}
		p.moduleFingerprint = id
		if loaded != "" {
			p.NJS = "已加载，复用现有模块"
		} else {
			p.NJS = "已安装，接入时自动启用"
			p.loadModule = path
		}
		return nil
	}
	if loaded != "" {
		return errors.New("原配置引用的 njs 文件不存在，请先恢复原模块。轻盾不会覆盖已有加载指令。")
	}
	pkg, e := selectPackage(o, p.Nginx)
	if e != nil {
		return e
	}
	p.pkg = &pkg
	p.loadModule = filepath.Join(dir, njsFile)
	if pkg.System == "windows" {
		p.loadModule = filepath.Join(dir, pkg.name())
	}
	p.NJS = "缺少模块，将从 nginx.org 安装 njs " + pkg.version()
	if pkg.Cache != "" {
		p.NJS = "缺少模块，将从本机缓存安装 njs " + pkg.version()
	}
	if pkg.System == "windows" {
		p.NJS = "将从管理员指定的来源获取 Windows njs，校验 SHA-256 并试加载"
	}
	if pkg.Embedded != "" {
		p.NJS = "将安装随轻盾提供的匹配模块，校验并试加载"
	}
	if pkg.NeedsXML {
		p.NJS += "，并通过 apk 补齐 libxml2 及依赖（保留在容器中）"
	}
	return nil
}

const packageLimit = 16 << 20

// Retry only network reads and transient HTTP responses. A failed identity,
// digest or signature check never falls back to another package or source.
func downloadPackage(ctx context.Context, source string, transport http.RoundTripper) ([]byte, error) {
	client := &http.Client{Timeout: 12 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	failure := errors.New("无法从指定来源下载 njs，请检查网络或使用离线缓存。未修改代理配置。")
	for i := 0; i < 3; i++ {
		if i != 0 {
			select {
			case <-ctx.Done():
				return nil, failure
			case <-time.After(time.Duration(i) * 400 * time.Millisecond):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
		if err != nil || req.URL.Scheme != "https" {
			return nil, errors.New("njs 下载地址需要有效的 HTTPS 网址。")
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			switch resp.StatusCode {
			case 408, 502, 503, 504:
				if i < 2 {
					continue
				}
			}
			return nil, fmt.Errorf("下载 njs 失败（HTTP %d），请更新轻盾或检查离线缓存。", resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, packageLimit+1))
		resp.Body.Close()
		if err == nil {
			return data, nil
		}
	}
	return nil, failure
}

func (pkg modulePackage) read(ctx context.Context) ([]byte, error) {
	var data []byte
	var err error
	if pkg.Embedded != "" {
		data, err = fs.ReadFile(windowsAssets, pkg.Embedded)
	} else if pkg.Cache != "" {
		info, e := os.Lstat(pkg.Cache)
		if e != nil || !info.Mode().IsRegular() {
			return nil, errors.New("njs 离线包不可用，请检查缓存后重新预览。")
		}
		f, e := os.Open(pkg.Cache)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		data, err = io.ReadAll(io.LimitReader(f, packageLimit+1))
	} else {
		data, err = downloadPackage(ctx, pkg.url(), nil)
	}
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > packageLimit {
		return nil, errors.New("njs 安装包为空或过大。")
	}
	if pkg.System == "centos" || pkg.System == "alpine" {
		if err = pkg.verifyNative(ctx, data); err != nil {
			return nil, err
		}
	} else if fmt.Sprintf("%x", sha256.Sum256(data)) != pkg.SHA256 {
		return nil, errors.New("njs 安装包完整性校验失败。已取消安装，代理配置未改动。")
	}
	return data, nil
}

// Extract only the pinned HTTP module from the verified archive. Never run
// maintainer scripts, install a daemon, replace nginx or change system repos.
func (pkg modulePackage) extract() (data []byte, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 32*time.Second)
	defer cancel()
	archive, err := pkg.read(ctx)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/dpkg-deb", "--fsys-tarfile", "-")
	switch pkg.System {
	case "windows":
		return archive, pkg.checkDLL(archive)
	case "alpine":
		return pkg.untar(bytes.NewReader(archive), true)
	case "centos":
		cmd = exec.CommandContext(ctx, "/usr/bin/rpm2archive", "-")
	}
	cmd.Stdin = bytes.NewReader(archive)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			cancel()
		} else {
			_, err = io.Copy(io.Discard, pipe)
		}
		if wait := cmd.Wait(); wait != nil && err == nil {
			err = errors.New("无法解开 njs 安装包。")
		}
	}()
	return pkg.untar(pipe, pkg.System == "centos")
}
