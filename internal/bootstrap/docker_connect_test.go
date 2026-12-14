package bootstrap

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"qingdun/internal/app/release"
	"qingdun/internal/domain"
)

func TestDockerConfirmationScope(t *testing.T) {
	id := strings.Repeat("a", 64)
	site := domain.Site{ID: "app", Entry: "nginx", Host: "app.example.test", Proxy: "172.20.0.7"}
	preview := proxyPreview{session: "session", site: "app", revision: 3, container: id, code: "code", until: time.Now().Add(time.Minute), install: true}
	req := proxyRequest{Site: "app", Container: id, Confirm: "code", InstallNJS: true, Revision: 3}
	for name, modify := range map[string]func(*proxyPreview){
		"expired":   func(p *proxyPreview) { p.until = time.Now().Add(-time.Minute) },
		"session":   func(p *proxyPreview) { p.session = "other" },
		"scope":     func(p *proxyPreview) { p.site = "other" },
		"container": func(p *proxyPreview) { p.container = strings.Repeat("b", 64) },
		"version":   func(p *proxyPreview) { p.revision++ },
		"consent":   func(p *proxyPreview) { p.install = false },
		"token":     func(p *proxyPreview) { p.code = "other" },
	} {
		a := Admin{proxy: preview}
		modify(&a.proxy)
		for i := 0; i < 2; i++ {
			if _, err := a.configureContainer("session", req, site); !errors.Is(err, release.Conflict) || a.proxy.code != "" {
				t.Fatal(name, err)
			}
		}
	}
}

func TestDockerLocalAccessAndNetworkOffer(t *testing.T) {
	a := Admin{Service: &release.Service{}, csrf: "valid", resetUntil: time.Now().Add(time.Minute)}
	r := httptest.NewRequest("POST", "http://127.0.0.1:9090/api/v1/nginx-network", nil)
	r.Header.Set("X-CSRF-Token", "valid")
	if a.canConnect(r, false) {
		t.Fatal("host mode")
	}
	a.Service.Options.Docker = true
	if !a.canConnect(r, false) {
		t.Fatal("translated local peer")
	}
	r.Host = "elsewhere.test:9090"
	if a.canConnect(r, false) {
		t.Fatal("remote http")
	}
	r.Host = "127.0.0.1:9090"
	r.Header.Set("X-CSRF-Token", "other")
	if a.canConnect(r, false) {
		t.Fatal("unrelated session")
	}
	r.Header.Set("X-CSRF-Token", "valid")
	a.resetUntil = time.Time{}
	if a.canConnect(r, false) {
		t.Fatal("expired")
	}
	a.offers = map[string]networkOffer{"other": {session: "other", until: time.Now().Add(time.Minute)}, "expired": {session: "valid"}}
	for _, v := range []string{"expired", "other", "other", "unknown"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/v1/nginx-network", strings.NewReader(`{"offer":"`+v+`"}`))
		a.joinNginxNetwork(w, req, true, "valid")
		if _, ok := a.offers[v]; w.Code != 409 || ok {
			t.Fatal(v, w.Code)
		}
	}
}
