package connect

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func TestPinnedNJSIndex(t *testing.T) {
	pattern := regexp.MustCompile(`^(debian|ubuntu)\t(stable|mainline)\t(amd64|arm64)\t(\d+\.\d+\.\d+)\+\d+\.\d+\.\d+-\d+~([a-z]+)\t[a-f0-9]{64}$`)
	seen := map[string]bool{}
	for _, row := range strings.Split(strings.TrimSpace(moduleCatalog), "\n") {
		m := pattern.FindStringSubmatch(row)
		if len(m) == 0 {
			t.Fatalf("bad row %q", row)
		}
		key := m[3] + " " + m[4] + " " + m[5]
		if seen[key] {
			t.Fatal("duplicate", key)
		}
		seen[key] = true
	}
	if len(seen) == 0 {
		t.Fatal("empty module index")
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("unsupported arch")
	}
	meta := "install ok installed\t1.30.8-1~trixie\t" + runtime.GOARCH + "\thttpd, nginx, nginx-r1.30.8"
	pkg, err := matchPackage("1.30.8", meta)
	if err != nil || pkg.url() != "https://nginx.org/packages/debian/pool/nginx/n/nginx-module-njs/nginx-module-njs_1.30.8+1.0.2-1~trixie_"+runtime.GOARCH+".deb" {
		t.Fatal(pkg, err)
	}
	for _, s := range []string{
		strings.Replace(meta, "trixie", "unknown", 1),
		strings.Replace(meta, "nginx-r", "nginx-abi-", 1),
		strings.Replace(meta, runtime.GOARCH, "unknown", 1),
		strings.Replace(meta, "1.30.8", "1.30.7", 1),
		strings.Replace(meta, "installed", "unpacked", 1),
	} {
		if _, err = matchPackage("1.30.8", s); err == nil {
			t.Fatal("wrong version or origin matched", s)
		}
	}
	if _, ok := lookupPackage("1.30.0", "arm64", "trixie"); ok {
		t.Fatal("old request API accepted")
	}
}

func TestNJSCacheAndConsent(t *testing.T) {
	data := []byte("local test fixture")
	pkg := modulePackage{Cache: filepath.Join(t.TempDir(), "package.deb"), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	if err := os.WriteFile(pkg.Cache, data, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := pkg.read(context.Background()); err != nil || string(got) != string(data) {
		t.Fatal(err)
	}
	p := Plan{pkg: &pkg, updates: map[string]string{"config": "test"}}
	if _, err := p.Apply(nil); err == nil || !strings.Contains(err.Error(), "-install-njs") {
		t.Fatal("missing consent", err)
	}
	if err := os.WriteFile(pkg.Cache, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := pkg.read(context.Background()); err == nil {
		t.Fatal("cache digest ignored")
	}
	if _, err := moduleID(pkg.Cache); err == nil {
		t.Fatal("missing njs body API")
	}
}

func TestModuleIncludeDiscovery(t *testing.T) {
	o := tempProxy(t, "nginx", "include modules/*.conf;\nhttp {server {server_name shop.example.test; location / {proxy_pass http://app;} }}")
	dir := filepath.Join(o.Workdir, "modules")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "10-njs.conf")
	if err := os.WriteFile(file, []byte("load_module modules/ngx_http_js_module.so;"), 0600); err != nil {
		t.Fatal(err)
	}
	l, err := discover(o.Config, o.Site)
	if err != nil || l.loaded != "modules/ngx_http_js_module.so" {
		t.Fatal(l.loaded, err)
	}
	if err = os.WriteFile(filepath.Join(dir, "20-njs.conf"), []byte("load_module modules/ngx_http_js_module.so;"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = discover(o.Config, o.Site); err == nil {
		t.Fatal("duplicate njs import accepted")
	}
}
