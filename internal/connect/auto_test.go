package connect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"qingdun/packaging"
)

func tempProxy(t *testing.T, adapter, raw string) Options {
	t.Helper()
	dir := t.TempDir()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Connection: packaging.Connection{Adapter: adapter, Site: "shop.example.test", Detector: "127.0.0.1:9080"}, Config: filepath.Join(dir, "proxy.cfg"), Workdir: dir, Binary: bin}
	if err = os.WriteFile(o.Config, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return o
}

func TestNoUnsafeProxyEdits(t *testing.T) {
	for _, c := range []struct{ k, raw string }{
		{"nginx", "http {server { server_name shop.example.test; location / { proxy_pass http://app; } location /auth { auth_basic off; } }}"},
		{"openresty", "http {server { server_name shop.example.test; location / { access_by_lua_file guard.lua; proxy_pass http://app; } }}"},
		{"haproxy", "global\n    lua-load /existing.lua\ndefaults\n mode http\nfrontend www\n bind :8080\n"},
		{"haproxy", "global\ndefaults\n mode http\nfrontend www\n bind :8080\nfrontend api\n bind :8081\n"},
		{"envoy", "static_resources: {clusters: [], listeners: []}\n"},
		{"envoy", "static_resources: &r {clusters: []}\nsecond: *r\n"},
		{"envoy", "static_resources: {}\nstatic_resources: {}\n"},
		{"envoy", "static_resources: {}\n---\nextra: document\n"},
	} {
		t.Run(c.k, func(t *testing.T) {
			o := tempProxy(t, c.k, c.raw)
			if _, err := Prepare(o); err == nil {
				t.Fatal("ambiguous config accepted")
			}
			if text, err := os.ReadFile(o.Config); err != nil || string(text) != c.raw {
				t.Fatal("unexpected mutation")
			}
		})
	}
}

func TestTraefikOfflineAndFreshCheck(t *testing.T) {
	raw := "providers:\n  file:\n    filename: routes.yml\n"
	o := tempProxy(t, "traefik", raw)
	route := filepath.Join(o.Workdir, "routes.yml")
	rules := "http:\n  routers:\n    store:\n      rule: Host(\x60shop.example.test\x60)\n      service: shop\n      middlewares: [login]\n"
	if err := os.WriteFile(route, []byte(rules), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(o); err == nil || !strings.Contains(err.Error(), "-offline") {
		t.Fatal("hot reload not protected", err)
	}
	o.Offline = true
	p, err := Prepare(o)
	if err != nil {
		t.Fatal(err)
	}
	if p.Count() != 2 || p.Reloads() || p.Existing {
		t.Fatal("invalid preview")
	}
	if err = os.WriteFile(route, []byte(rules+"# new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Apply(nil); err == nil {
		t.Fatal("stale preview accepted")
	}
	if _, err = os.Stat(p.dir); !os.IsNotExist(err) {
		t.Fatal("unexpected plugin installation")
	}
	p, err = Prepare(o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Apply(func(string, string) error { return os.ErrPermission }); err == nil {
		t.Fatal("registration failure ignored")
	}
	for file, want := range map[string]string{o.Config: raw, route: rules + "# new\n"} {
		if got, e := os.ReadFile(file); e != nil || string(got) != want {
			t.Fatal("failed to restore", file)
		}
	}
	if _, err = p.Apply(nil); err != nil {
		t.Fatal(err)
	}
	saved, err := readFile(route)
	if err != nil {
		t.Fatal(err)
	}
	d, err := yamlTree(saved)
	if err != nil {
		t.Fatal(err)
	}
	refs := list(d, "http", "routers", "store", "middlewares")
	if len(refs) != 2 || refs[0].Value != "login" || !strings.HasPrefix(refs[1].Value, "qingdun-") {
		t.Fatal("middleware order changed")
	}
	done, err := Prepare(o)
	if err != nil || !done.Existing {
		t.Fatal("not idempotent", err)
	}
}
