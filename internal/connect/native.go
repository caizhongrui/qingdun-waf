package connect

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Only filename components are taken from the release index. Authenticity
// comes from the package signature and the signed, exact identity below.
//
//go:embed njs_native.tsv
var nativeCatalog string

//go:embed keys/nginx_signing.key
var nginxRPMKey []byte

//go:embed keys/nginx_signing.rsa.pub
var nginxAPKKey []byte

func nativeArch() string {
	return map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
}
func nativePackage(family, suite, arch, version string) (modulePackage, error) {
	for row := range strings.Lines(nativeCatalog) {
		v := strings.Fields(row)
		if len(v) == 5 && family == v[0] && suite == v[1] && arch == v[2] && strings.HasPrefix(v[4], version+"+") {
			return modulePackage{System: family, Suite: suite, Arch: arch, Channel: v[3], Version: v[4]}, nil
		}
	}
	return modulePackage{}, fmt.Errorf("未找到与 Nginx %s、系统版本和架构匹配的 njs，已保留原配置。", version)
}

var rpmRelease = regexp.MustCompile(`^[0-9]+\.el(8|9|10)\.ngx$`)
var wrongSource = errors.New("无法确认 nginx.org 官方安装包、版本或架构，已保留原配置。已有兼容 njs 可直接复用。")

func matchRPM(version, meta string) (modulePackage, error) {
	fields := strings.Fields(meta)
	if len(fields) < 5 || fields[0] != "nginx" || fields[1] != version || fields[3] != nativeArch() || !slices.Contains(fields[4:], "nginx-r"+version) {
		return modulePackage{}, wrongSource
	}
	hit := rpmRelease.FindStringSubmatch(fields[2])
	if hit == nil {
		return modulePackage{}, wrongSource
	}
	return nativePackage("centos", hit[1], fields[3], version)
}

func matchAPK(version, release, db string) (modulePackage, error) {
	parts := strings.Split(strings.TrimSpace(release), ".")
	if len(parts) < 2 {
		return modulePackage{}, wrongSource
	}
	for entry := range strings.SplitSeq(db, "\n\n") {
		var name, ver, arch, provides, origin string
		for line := range strings.SplitSeq(entry, "\n") {
			key, v, _ := strings.Cut(line, ":")
			switch key {
			case "P":
				name = v
			case "V":
				ver = v
			case "A":
				arch = v
			case "p":
				provides = v
			case "o":
				origin = v
			}
		}
		if name == "nginx" && origin == "nginx" && arch == nativeArch() && strings.HasPrefix(ver, version+"-r") && slices.Contains(strings.Fields(provides), "nginx-r"+version) {
			return nativePackage("alpine", "v"+parts[0]+"."+parts[1], arch, version)
		}
	}
	return modulePackage{}, wrongSource
}

func linuxPackage(ctx context.Context, version string) (modulePackage, error) {
	if data, e := os.ReadFile("/etc/alpine-release"); e == nil {
		db, e := os.ReadFile("/lib/apk/db/installed")
		if e != nil {
			return modulePackage{}, wrongSource
		}
		pkg, e := matchAPK(version, string(data), string(db))
		if e != nil {
			return modulePackage{}, e
		}
		if _, e = exec.LookPath("/sbin/apk"); e != nil {
			return modulePackage{}, errors.New("精简镜像缺少 apk，无法核验模块签名。")
		}
		_, e = os.Stat("/usr/lib/libxml2.so.2")
		pkg.NeedsXML = os.IsNotExist(e)
		if pkg.NeedsXML && os.Getenv("QD_PERSISTENT_NGINX") == "1" {
			return modulePackage{}, errors.New("容器重建后会丢失 libxml2，持久配置将无法启动。请使用带 libxml2 的完整镜像。")
		}
		return pkg, nil
	}
	if _, err := os.Stat("/etc/redhat-release"); err == nil {
		meta, err := exec.CommandContext(ctx, "/usr/bin/rpm", "-qf", "--qf", "%{NAME} %{VERSION} %{RELEASE} %{ARCH} [%{PROVIDENAME} ]", "/usr/sbin/nginx").Output()
		if err != nil {
			return modulePackage{}, wrongSource
		}
		pkg, err := matchRPM(version, string(meta))
		if err != nil {
			return modulePackage{}, err
		}
		for _, tool := range []string{"/usr/bin/rpmkeys", "/usr/bin/rpm2archive"} {
			if _, e := exec.LookPath(tool); e != nil {
				return modulePackage{}, fmt.Errorf("缺少 %s，无法安全解包 njs。", filepath.Base(tool))
			}
		}
		return pkg, nil
	}
	meta, err := exec.CommandContext(ctx, "/usr/bin/dpkg-query", "-W", "-f=${Status}\t${Version}\t${Architecture}\t${Provides}", "nginx").Output()
	if err != nil {
		return modulePackage{}, wrongSource
	}
	pkg, err := matchPackage(version, string(meta))
	if err != nil {
		return modulePackage{}, err
	}
	if _, err = exec.LookPath("/usr/bin/dpkg-deb"); err != nil {
		return modulePackage{}, errors.New("缺少解包工具 dpkg-deb，已停止自动安装。")
	}
	return pkg, nil
}

func (pkg modulePackage) apkVersion() string {
	return strings.NewReplacer("+", ".", "-", "-r").Replace(pkg.Version)
}

var rpmSignature = regexp.MustCompile(`(?im)^\s*(?:Header )?V[0-9]+ RSA/SHA(?:256|384|512) Signature, key ID [a-f0-9]+: OK\s*$`)
var invalidSignature = errors.New("njs 安装包签名或版本校验失败，原配置未改动。")

// Use only the pinned nginx.org keys in a private directory. Never import into
// the system RPM database or use extra keys supplied by an image or its user.
func (pkg modulePackage) verifyNative(ctx context.Context, data []byte) error {
	dir, err := os.MkdirTemp("", "qd-sign-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, pkg.name())
	if err = os.WriteFile(file, data, 0600); err != nil {
		return err
	}
	run := func(bin string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		output, err := cmd.Output()
		return strings.TrimSpace(string(output)), err
	}
	db := filepath.Join(dir, "keys")
	if err = os.Mkdir(db, 0700); err != nil {
		return err
	}
	if pkg.System == "alpine" {
		if err = os.WriteFile(filepath.Join(db, "nginx_signing.rsa.pub"), nginxAPKKey, 0600); err != nil {
			return err
		}
		if _, err = run("/sbin/apk", "--keys-dir", db, "verify", file); err != nil {
			return invalidSignature
		}
		return nil
	}
	key := filepath.Join(dir, "nginx.asc")
	if err = os.WriteFile(key, nginxRPMKey, 0600); err != nil {
		return err
	}
	if _, err = run("/usr/bin/rpm", "--dbpath", db, "--import", key); err != nil {
		return errors.New("无法初始化临时 RPM 验签目录，未修改系统密钥。")
	}
	result, err := run("/usr/bin/rpmkeys", "--dbpath", db, "-Kv", file)
	if err != nil || !rpmSignature.MatchString(result) || !strings.Contains(result, "Payload SHA256 digest: OK") {
		return invalidSignature
	}
	meta, err := run("/usr/bin/rpm", "--dbpath", db, "-qp", "--qf", "%{NAME}-%{VERSION}-%{RELEASE}.%{ARCH}.rpm", file)
	if err != nil || meta != pkg.name() {
		return invalidSignature
	}
	return nil
}

func (pkg modulePackage) untar(input io.Reader, compressed bool) ([]byte, error) {
	if compressed {
		gz, err := gzip.NewReader(input)
		if err != nil {
			return nil, errors.New("njs 压缩包格式错误。")
		}
		defer gz.Close()
		input = gz
	}
	stream := io.LimitReader(input, 64<<20)
	reader := tar.NewReader(stream)
	name := "usr/lib/nginx/modules/" + njsFile
	if pkg.System == "centos" {
		name = "usr/lib64/nginx/modules/" + njsFile
	}
	var module []byte
	verified := pkg.System != "alpine"
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("无法读取 njs 安装包。")
		}
		path := strings.TrimPrefix(header.Name, "./")
		if path == ".PKGINFO" && pkg.System == "alpine" {
			if verified || header.Typeflag != tar.TypeReg || header.Size > 65536 {
				return nil, invalidSignature
			}
			info, err := io.ReadAll(reader)
			if err != nil {
				return nil, err
			}
			lines := strings.Split(string(info), "\n")
			for _, v := range []string{"pkgname = nginx-module-njs", "pkgver = " + pkg.apkVersion(), "arch = " + pkg.Arch} {
				if !slices.Contains(lines, v) {
					return nil, invalidSignature
				}
			}
			verified = true
		}
		if path != name {
			continue
		}
		if module != nil || header.Typeflag != tar.TypeReg || header.Size <= 0 || header.Size > 32<<20 {
			return nil, errors.New("njs 模块文件异常。")
		}
		module, err = io.ReadAll(reader)
		if err != nil {
			return nil, err
		}
	}
	if !verified {
		return nil, invalidSignature
	}
	if len(module) == 0 {
		return nil, errors.New("安装包缺少 HTTP njs 模块。")
	}
	return module, nil
}

// Alpine slim omits the XML runtime required by the HTTP module. Permit
// additions only. Pin the simulated versions so the result cannot drift.
var apkInstall = regexp.MustCompile(`^\(\d+/\d+\) Installing (libxml2|xz-libs|liblzma|zstd-libs) \(([0-9a-zA-Z_.+-]+)\)$`)

func apkAdditions(out string) ([]string, error) {
	var pins []string
	xml := false
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "OK:") || strings.HasPrefix(line, "fetch ") || line == "" {
			continue
		}
		hit := apkInstall.FindStringSubmatch(line)
		if hit == nil {
			return nil, errors.New("依赖安装可能改动现有软件，已停止。请使用包含 libxml2 的镜像。")
		}
		pins = append(pins, hit[1]+"="+hit[2])
		xml = xml || hit[1] == "libxml2"
	}
	if !xml {
		return nil, errors.New("无法确认 libxml2 安装计划。")
	}
	return pins, nil
}
func installXML(ctx context.Context) error {
	args := []string{"add", "--no-cache", "--no-scripts", "--no-progress"}
	var out []byte
	var err error
	for attempt := 0; attempt < 2 && ctx.Err() == nil; attempt++ {
		request, stop := context.WithTimeout(ctx, 12*time.Second)
		out, err = exec.CommandContext(request, "/sbin/apk", append(args, "--simulate", "libxml2")...).Output()
		stop()
		if err == nil {
			break
		}
	}
	if ctx.Err() != nil {
		return errors.New("获取 libxml2 依赖超时，原配置未改动。")
	}
	if err != nil {
		return errors.New("镜像缺少 libxml2，无法从容器软件源获取依赖，原配置未改动。")
	}
	pins, err := apkAdditions(string(bytes.TrimSpace(out)))
	if err != nil {
		return err
	}
	if err = exec.CommandContext(ctx, "/sbin/apk", append(args, pins...)...).Run(); err != nil {
		return errors.New("无法补齐 libxml2，请检查容器软件源及写入权限。")
	}
	return nil
}
