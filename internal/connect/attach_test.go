package connect

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"qingdun/packaging"
)

func TestSafeDiscovery(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "nginx.conf")
	put := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("nginx.conf", "events {} http { include *.inc; }")
	server := `server { # } proxy_pass
    server_name shop.example.test;
    location / { set $x "a{b}"; proxy_pass http://app; }
 }`
	put("shop.inc", server)
	found, err := discover(conf, "")
	if err != nil || found.site != "shop.example.test" {
		t.Fatal(found.site, err)
	}
	put("api.inc", strings.Replace(server, "shop.", "api.", 1))
	if _, err := discover(conf, ""); err == nil {
		t.Fatal("ambiguous domain accepted")
	}
	if _, err := discover(conf, "shop.example.test"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{strings.Replace(server, "location /", "location /api", 1), strings.Replace(server, "location /", "location /static {} location /", 1), server + server, strings.Replace(server, "shop.", "*.", 1)} {
		put("shop.inc", bad)
		if _, err := discover(conf, "shop.example.test"); err == nil {
			t.Fatal("unsafe location accepted")
		}
	}
}

func TestRestoreOnFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	for _, why := range []string{"syntax", "enroll", "reload"} {
		t.Run(why, func(t *testing.T) {
			dir := t.TempDir()
			conf, bin := filepath.Join(dir, "nginx.conf"), filepath.Join(dir, "nginx")
			original := "events {} http { server { server_name shop.example.test; location / {proxy_pass http://app;} } }"
			script := "#!/bin/sh\nif [ \"$1\" = -V ]; then echo 'nginx version: nginx/1.30.8'; exit 0; fi\n"
			if why == "syntax" {
				script += "if grep -q 'qingdun' \"$3\"; then exit 1; fi\n"
			}
			if why == "reload" {
				script += "if [ \"$1\" = -s ]; then exit 1; fi\n"
			}
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(conf, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			opts := Options{Binary: bin, Config: conf, Apply: true, Connection: packaging.Connection{Adapter: "nginx"}}
			called := false
			err := Run(opts, State{Port: 9080, Bind: "127.0.0.1"}, func(string, string) error {
				called = true
				if why == "enroll" {
					return errors.New("declined")
				}
				return nil
			})
			if err == nil || called != (why != "syntax") {
				t.Fatal(err, called)
			}
			data, err := os.ReadFile(conf)
			if err != nil || string(data) != original {
				t.Fatal("not restored", err)
			}
			if matches, _ := filepath.Glob(filepath.Join(dir, "qingdun-*")); len(matches) > 0 {
				t.Fatal(matches)
			}
		})
	}
}
