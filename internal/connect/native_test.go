package connect

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func TestNativeCatalog(t *testing.T) {
	pattern := regexp.MustCompile(`^(centos|alpine)\t(8|9|10|v3\.2[2-5])\t(aarch64|x86_64)\t(stable|mainline)\t(1\.3[01]\.\d+)\+(\d+\.\d+\.\d+)-\d+$`)
	seen := map[string]bool{}
	for row := range strings.Lines(nativeCatalog) {
		m := pattern.FindStringSubmatch(strings.TrimSpace(row))
		if m == nil || (m[1] == "alpine") != strings.HasPrefix(m[2], "v") {
			t.Fatal(row)
		}
		key := m[1] + "/" + m[2] + "/" + m[3] + "/" + m[5]
		p, e := nativePackage(m[1], m[2], m[3], m[5])
		if e != nil || seen[key] || p.version() != m[6] || !strings.HasPrefix(p.url(), "https://nginx.org/packages/") {
			t.Fatal(key, e)
		}
		seen[key] = true
	}
	for key, want := range map[string]string{"rpm": "55385da31d198fa6a5012d40ae98ecb272a6c4e8fffffba94719ffd3e87de37a", "apk": "ff7cf138acc09f2a5029300ab713fe6a1440605fca72e2bab76a4da9206fec87"} {
		data := nginxAPKKey
		if key == "rpm" {
			data = nginxRPMKey
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != want {
			t.Fatalf("review %s key rotation %s", key, got)
		}
	}
}

func TestVendorABI(t *testing.T) {
	arch := nativeArch()
	if arch == "" {
		t.Skip("unsupported arch")
	}
	for _, el := range []string{"8", "9", "10"} {
		rpm := "nginx 1.30.8 1.el" + el + ".ngx " + arch + " webserver nginx-r1.30.8"
		p, err := matchRPM("1.30.8", rpm)
		if err != nil || p.url() != "https://nginx.org/packages/centos/"+el+"/"+arch+"/RPMS/nginx-module-njs-1.30.8+1.0.2-1.el"+el+".ngx."+arch+".rpm" {
			t.Fatal(p, err)
		}
		for _, bad := range []string{strings.Replace(rpm, arch, "i386", 1), strings.Replace(rpm, ".ngx", "", 1), strings.Replace(rpm, "nginx-r", "nginx-abi", 1), strings.Replace(rpm, "1.30.8", "1.30.7", 1)} {
			if _, err = matchRPM("1.30.8", bad); err == nil {
				t.Fatal("incompatible", bad)
			}
		}
	}
	db := "P:nginx\nV:1.30.8-r1\nA:" + arch + "\no:nginx\np:nginx-r1.30.8 cmd:nginx=1.30.8-r1\n"
	p, e := matchAPK("1.30.8", "3.24.4", db)
	if e != nil || p.url() != "https://nginx.org/packages/alpine/v3.24/main/"+arch+"/nginx-module-njs-1.30.8.1.0.2-r1.apk" {
		t.Fatal(p, e)
	}
	for _, bad := range []string{strings.Replace(db, "nginx-r", "other", 1), strings.Replace(db, arch, "other", 1), strings.Replace(db, "o:nginx", "o:openresty", 1)} {
		if _, e = matchAPK("1.30.8", "3.24.4", bad); e == nil {
			t.Fatal("wrong apk", bad)
		}
	}
	if _, e = matchAPK("1.30.8", "3.10.4", db); e == nil {
		t.Fatal("wrong Alpine version")
	}
}

func TestNativeArchive(t *testing.T) {
	pkg := modulePackage{System: "alpine", Version: "1.30.8+1.0.2-1", Arch: "x86_64"}
	for _, version := range []string{"1.30.8.1.0.2-r1", "1.30.7.1.0.2-r1"} {
		var data bytes.Buffer
		z := gzip.NewWriter(&data)
		w := tar.NewWriter(z)
		for _, entry := range []struct{ key, value string }{
			{".PKGINFO", "pkgname = nginx-module-njs\npkgver = " + version + "\narch = x86_64\n"},
			{"usr/bin/njs", "skip"},
			{"usr/lib/nginx/modules/" + njsFile, "only module"},
		} {
			if err := w.WriteHeader(&tar.Header{Name: entry.key, Mode: 0644, Size: int64(len(entry.value))}); err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(entry.value)); err != nil {
				t.Fatal(err)
			}
		}
		if w.Close() != nil || z.Close() != nil {
			t.Fatal("compress")
		}
		b, err := pkg.untar(&data, true)
		if version == pkg.apkVersion() {
			if err != nil || string(b) != "only module" {
				t.Fatal(err)
			}
		} else if err == nil {
			t.Fatal("version swap")
		}
	}
	if !rpmSignature.MatchString("Header V4 RSA/SHA256 Signature, key ID b49f6b46: OK\n") || rpmSignature.MatchString("Header SHA256 digest: OK") || rpmSignature.MatchString("V4 RSA/SHA256 Signature, key ID b49f6b46: NOKEY") {
		t.Fatal("signature requirement")
	}
	plan := "(1/2) Installing xz-libs (5.8.5-r0)\n(2/2) Installing libxml2 (2.13.9-r5)\nOK: 12 MiB"
	if pins, err := apkAdditions(plan); err != nil || strings.Join(pins, ",") != "xz-libs=5.8.5-r0,libxml2=2.13.9-r5" {
		t.Fatal(pins, err)
	}
	for _, bad := range []string{strings.Replace(plan, "Installing", "Upgrading", 1), strings.Replace(plan, "xz-libs", "nginx", 1), "OK: 0"} {
		if _, err := apkAdditions(bad); err == nil {
			t.Fatal("unrelated mutation", bad)
		}
	}
}

func TestWindowsHostPin(t *testing.T) {
	const noExports = 1 // test-only fixture flag
	fixture := func(machine, flags uint16) []byte {
		var raw bytes.Buffer
		opt := pe.OptionalHeader32{Magic: 0x10b, NumberOfRvaAndSizes: 16}
		opt.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT] = pe.DataDirectory{VirtualAddress: 4096, Size: 256}
		if flags == noExports {
			flags = 0
			opt.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT] = pe.DataDirectory{}
		}
		if err := binary.Write(&raw, binary.LittleEndian, pe.FileHeader{Machine: machine, Characteristics: flags, SizeOfOptionalHeader: uint16(binary.Size(opt))}); err != nil {
			t.Fatal(err)
		}
		if err := binary.Write(&raw, binary.LittleEndian, opt); err != nil {
			t.Fatal(err)
		}
		return raw.Bytes()
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "nginx.exe")
	if err := os.WriteFile(exe, fixture(pe.IMAGE_FILE_MACHINE_I386, 0), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("QD_NJS_CACHE", dir)
	t.Setenv("QD_NJS_WINDOWS_URL", "https://modules.example.test/windows.dll")
	t.Setenv("QD_NJS_WINDOWS_SHA256", "")
	if _, err := windowsPackage(exe, "1.30.8"); err == nil {
		t.Fatal("unpinned download")
	}
	dll := fixture(pe.IMAGE_FILE_MACHINE_I386, pe.IMAGE_FILE_DLL)
	t.Setenv("QD_NJS_WINDOWS_SHA256", fmt.Sprintf("%x", sha256.Sum256(dll)))
	pkg, err := windowsPackage(exe, "1.30.8")
	if err != nil || pkg.Arch != "386" || pkg.url() != os.Getenv("QD_NJS_WINDOWS_URL") {
		t.Fatal(pkg, err)
	}
	t.Setenv("QD_NJS_WINDOWS_URL", "http://modules.example.test/windows.dll")
	if _, err = windowsPackage(exe, "1.30.8"); err == nil {
		t.Fatal("untrusted transport")
	}
	path := filepath.Join(dir, "ngx_http_js_module.dll")
	if err = os.WriteFile(path, dll, 0600); err != nil {
		t.Fatal(err)
	}
	pkg, err = windowsPackage(exe, "1.30.8")
	if err != nil || pkg.Cache != path {
		t.Fatal(err)
	}
	if _, err = pkg.extract(); err != nil {
		t.Fatal(err)
	}
	if err = pkg.checkDLL(fixture(pe.IMAGE_FILE_MACHINE_AMD64, pe.IMAGE_FILE_DLL)); err == nil {
		t.Fatal("wrong machine")
	}
	if err = pkg.checkDLL(fixture(pe.IMAGE_FILE_MACHINE_I386, 0)); err == nil {
		t.Fatal("not DLL")
	}
	stock := filepath.Join(dir, "stock.exe")
	if err = os.WriteFile(stock, fixture(pe.IMAGE_FILE_MACHINE_I386, noExports), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = windowsPackage(stock, "1.30.8"); err == nil || !strings.Contains(err.Error(), "未导出") {
		t.Fatal("host without exports", err)
	}
	if err = os.WriteFile(path, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = pkg.extract(); err == nil {
		t.Fatal("digest")
	}

	// No environment pin or network is required for a reviewed pair. Files
	// here exercise lookup and validation only, not actual Nginx loading.
	t.Setenv("QD_NJS_WINDOWS_SHA256", "")
	prev := windowsAssets
	t.Cleanup(func() { windowsAssets = prev })
	host := fixture(pe.IMAGE_FILE_MACHINE_I386, 0)
	key := fmt.Sprintf("win_njs/%x.%x.dll", sha256.Sum256(host), sha256.Sum256(dll))
	assets := fstest.MapFS{key: {Data: dll}}
	windowsAssets = assets
	pkg, err = windowsPackage(exe, "1.30.8")
	if err != nil || pkg.Embedded != key || pkg.Cache != "" || pkg.Source != "" {
		t.Fatal(pkg, err)
	}
	if got, err := pkg.extract(); err != nil || !bytes.Equal(got, dll) {
		t.Fatal("embedded pair", err)
	}
	assets[key].Data = append(dll, 0)
	if _, err := pkg.extract(); err == nil {
		t.Fatal("corrupted embedded DLL")
	}
	assets[key].Data = dll
	if err = os.WriteFile(exe, append(host, 1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = windowsPackage(exe, "1.30.8"); err == nil {
		t.Fatal("same release but different executable")
	}
}

func TestDockerSelection(t *testing.T) {
	id := strings.Repeat("b", 64)
	list := id + " nginx:1.30.8 front\n" + strings.Repeat("a", 64) + " example/nginx:1 another"
	if got, err := chooseContainer(list); err != nil || got != id {
		t.Fatal(err)
	}
	if _, err := chooseContainer(list + "\n" + id + " docker.io/library/nginx:alpine other"); err == nil {
		t.Fatal("ambiguous selection")
	}
	if _, err := chooseContainer(id + " nginx-test:latest unknown"); err == nil {
		t.Fatal("ambiguous source")
	}
	if dockerName.MatchString("-i") || dockerName.MatchString("id another") || dockerName.MatchString("a;b") {
		t.Fatal("unsafe name")
	}
	for _, m := range []dockerMount{{"bind", "/etc/nginx/nginx.conf", true}, {"bind", "/etc/nginx", false}, {"bind", "/etc/nginx/conf.d", true}, {"tmpfs", "/etc/nginx", true}} {
		if _, e := persistentConfig([]dockerMount{m}); e == nil {
			t.Fatal("unsafe mount", m)
		}
	}
	if ok, e := persistentConfig([]dockerMount{{"volume", "/etc/nginx", true}}); e != nil || !ok {
		t.Fatal(e)
	}
	if ok, e := persistentConfig(nil); e != nil || ok {
		t.Fatal(e)
	}
}

type transientStatus struct{ status, calls int }

func (r *transientStatus) RoundTrip(*http.Request) (*http.Response, error) {
	r.calls++
	code := r.status
	if r.calls > 1 {
		code = 200
	}
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader("example"))}, nil
}
func TestModuleDownloadRetry(t *testing.T) {
	for _, code := range []int{503, 404, 301} {
		transport := &transientStatus{status: code}
		data, err := downloadPackage(t.Context(), "https://example.test/asset", transport)
		if code == 503 {
			if err != nil || string(data) != "example" || transport.calls != 2 {
				t.Fatal("missing retry", err)
			}
		} else if err == nil || transport.calls != 1 {
			t.Fatal("unexpected retry", code)
		}
	}
}
