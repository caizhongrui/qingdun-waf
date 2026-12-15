package connect

import (
	"context"
	"os"
	"path/filepath"
	"qingdun/internal/domain"
	"qingdun/packaging"
	"runtime"
	"strings"
	"testing"
)

// Opt-in host smoke test. Never send an apply digest or change live files.
func TestPanelPreviewOnly(t *testing.T) {
	site := os.Getenv("QD_TEST_PANEL_SITE")
	if site == "" {
		t.Skip("requires a Baota host")
	}
	result, err := (DockerHost{Port: 9080, Bind: "127.0.0.1"}).Run(context.Background(), DockerRequest{Panel: true, Site: site})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Panel || result.Digest == "" {
		t.Fatal("no panel plan")
	}
	t.Log("preview only", result.Nginx, result.Module, result.Scope, "existing", result.Existing)
}

func TestPanelBoundaries(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux layout")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	confDir, sites := filepath.Join(root, "conf"), filepath.Join(root, "nginx")
	for _, p := range []string{confDir, sites, filepath.Join(sites, "well-known")} {
		if err = os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, text string) {
		t.Helper()
		if e := os.WriteFile(path, []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
	}
	main := filepath.Join(confDir, "nginx.conf")
	vh := filepath.Join(sites, "portal.conf")
	// A certificate include with the product name must still be checked as
	// read-only input, including the stale and hidden-upstream cases below.
	common := filepath.Join(sites, "well-known", "qingdun-portal.conf")
	bin := filepath.Join(root, "nginx-test")
	write(bin, "#!/bin/sh\nexit 0\n")
	if err = os.Chmod(bin, 0700); err != nil {
		t.Fatal(err)
	}
	write(main, "events {} http { include "+sites+"/*.conf; }")
	write(common, "# certificate validation")
	orig := `server { listen 443 ssl; server_name panel.example.test;
 include ` + common + `;
 location ^~ / { proxy_pass http://127.0.0.1:9000; }
 location ~ ^/(\.git|\.env) { return 404; }
 location /.well-known { }
 }`
	write(vh, orig)
	o := Options{Config: main, Binary: bin, panelDir: sites, Connection: packaging.Connection{Adapter: "openresty", Site: "panel.example.test", Detector: "127.0.0.1:19080"}}
	if _, err := discover(main, o.Site); err == nil {
		t.Fatal("panel directories enabled for ordinary nginx")
	}
	p, e := Prepare(o)
	if e != nil {
		t.Fatal(e)
	}
	if p.Count() != 1 || !strings.Contains(p.updates[vh], "proxy_pass http://127.0.0.1:9000;") || strings.Count(p.updates[vh], "access.conf;") != 1 {
		t.Fatal("unexpected writes")
	}
	write(common, "# changed since preview")
	if _, e := p.Apply(nil); e == nil {
		t.Fatal("stale include accepted")
	}
	write(common, "location /api {proxy_pass http://api;}")
	if _, e := Prepare(o); e == nil {
		t.Fatal("hidden upstream accepted")
	}
	write(common, "")
	for _, text := range []string{orig + orig, strings.Replace(orig, "location ^~ /", "location ~ /", 1), strings.Replace(orig, "proxy_pass", "access_by_lua_file /a; proxy_pass", 1), strings.Replace(orig, "location /.well-known", "location /_qingdun_internal", 1)} {
		write(vh, text)
		if _, e := Prepare(o); e == nil {
			t.Fatal("ambiguous or conflicting configuration accepted")
		}
	}
	write(vh, orig)
	p, e = Prepare(o)
	if e != nil {
		t.Fatal(e)
	}
	backups, e := p.Apply(nil)
	if e != nil {
		t.Fatal(e)
	}
	if old, e := os.ReadFile(backups[vh]); e != nil || string(old) != orig {
		t.Fatal("missing backup")
	}
	if next, e := Prepare(o); e != nil || !next.Existing || next.Count() != 0 {
		t.Fatal("repeat", e)
	}
	access := filepath.Join(p.dir, "access.conf")
	current, e := os.ReadFile(access)
	if e != nil || !strings.Contains(string(current), `sock:connect("127.0.0.1", 19080)`) ||
		!strings.Contains(string(current), "X-Qingdun-Site: panel.example.test") {
		t.Fatal("detector not filled", e)
	}
	legacy, e := os.ReadFile("testdata/openresty-legacy.conf")
	if e != nil {
		t.Fatal(e)
	}
	write(access, string(legacy))
	upgrade, e := Prepare(o)
	if e != nil || upgrade.Existing || upgrade.Count() != 1 || upgrade.updates[access] != string(current) {
		t.Fatal("expected plugin-only update", e)
	}
	write(access, string(legacy)+"\n# user addition\n")
	if _, e := Prepare(o); e == nil {
		t.Fatal("custom plugin accepted for overwrite")
	}
	if _, e := upgrade.Apply(nil); e == nil {
		t.Fatal("stale upgrade")
	}
	write(access, string(legacy))
	saved, e := upgrade.Apply(nil)
	if e != nil || len(saved) != 1 {
		t.Fatal("upgrade", e)
	}
	if before, e := os.ReadFile(saved[access]); e != nil || string(before) != string(legacy) {
		t.Fatal("previous plugin not backed up")
	}
	if next, e := Prepare(o); e != nil || !next.Existing || next.Count() != 0 {
		t.Fatal("after upgrade", e)
	}
}

func TestPanelMappingAndRequests(t *testing.T) {
	if v, e := loopbackMapping("127.0.0.1:19080\n"); e != nil || v != "127.0.0.1:19080" {
		t.Fatal(v, e)
	}
	for _, v := range []string{"", "0.0.0.0:19080", "127.0.0.1:0", "127.0.0.1:9080\n127.0.0.1:9081", "127.0.0.1:19080\n[::]:9080"} {
		if _, e := loopbackMapping(v); e == nil {
			t.Fatal("ambiguous port", v)
		}
	}
	for _, q := range []DockerRequest{
		{Panel: true, Site: "portal.example.test", Proxy: "127.0.0.1"},
		{Panel: true, Site: "portal.example.test", Challenge: domain.ID()},
		{Panel: true, Site: "portal.example.test", Install: true},
		{Panel: true, Site: "portal.example.test", Container: strings.Repeat("a", 64)},
		{Panel: true, Challenge: "invalid"},
	} {
		if _, e := (DockerHost{}).Run(context.Background(), q); e == nil {
			t.Fatal("invalid host request accepted")
		}
	}
}
