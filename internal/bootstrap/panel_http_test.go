package bootstrap

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"qingdun/internal/app/release"
	setup "qingdun/internal/connect"
	"qingdun/internal/domain"
	"qingdun/internal/gateway"
	"qingdun/internal/storage/sqlite"
	"qingdun/internal/update"
)

func TestPanelHTTPProbeOnly(t *testing.T) {
	db, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	opt := domain.Options{Admin: 19091, Proxy: ln.Addr().(*net.TCPAddr).Port, Docker: true, Bind: "127.0.0.1"}
	ln.Close()
	s := &release.Service{Options: opt, DB: db, Gate: gateway.New(nil, nil)}
	s.Bindings = s.Gate.Bindings(opt)
	a, err := NewAdmin(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	host := "192.0.2.21:19091"
	a.sid, a.csrf, a.sessionHost, a.session = "test", "csrf", host, time.Now().Add(time.Minute)
	call := func(endpoint, body, csrf string, want int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "http://"+host+"/api/v1/"+endpoint, strings.NewReader(body))
		r.Header.Set("Origin", "http://"+host)
		r.Header.Set("Idempotency-Key", "unique-key-123456")
		r.Header.Set("X-CSRF-Token", csrf)
		r.AddCookie(&http.Cookie{Name: "qd_session", Value: a.sid})
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %d: %s", endpoint, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	call("nginx-panel", "{}", "", 401)
	call("nginx-panel", `{"site":"foo.test"}`, "csrf", 400)
	call("proxy-connect", `{"panel":true,"confirm":"no"}`, "csrf", 403)
	call("nginx-containers", "{}", "csrf", 403)
	if !strings.Contains(call("nginx-panel", "{}", "csrf", 422), "宝塔助手") {
		t.Fatal("missing setup hint")
	}
	local, remote := net.Pipe()
	defer remote.Close()
	defer local.Close()
	remote.SetDeadline(time.Now().Add(3 * time.Second))
	go a.attachPanel(local)
	var hello panelHello
	dec := json.NewDecoder(remote)
	if err = dec.Decode(&hello); err != nil || hello.Port != opt.Proxy || !hello.Docker || a.code != "" {
		t.Fatal("bad handshake", err)
	}
	probe := make(chan error, 1)
	go func() {
		defer remote.Close()
		var q setup.DockerRequest
		if err := dec.Decode(&q); err != nil {
			probe <- err
			return
		}
		if !q.Panel || q.Challenge == "" || q != (setup.DockerRequest{Panel: true, Challenge: q.Challenge}) {
			probe <- fmt.Errorf("unexpected action")
			return
		}
		req, _ := http.NewRequest("HEAD", "http://"+addr+"/_qingdun/v1/check", nil)
		req.Host = "qingdun-detector.invalid"
		req.Header.Set("X-Qingdun-Probe", q.Challenge)
		res, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
		if err != nil {
			probe <- err
			return
		}
		res.Body.Close()
		if res.StatusCode != 204 {
			probe <- fmt.Errorf("probe returned %d", res.StatusCode)
			return
		}
		probe <- json.NewEncoder(remote).Encode(setup.DockerResult{Panel: true, Detector: addr})
	}()
	out := call("nginx-panel", "{}", "csrf", 200)
	if err := <-probe; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"localConfirm":true`) || !strings.Contains(out, `"proxy":"127.0.0.1"`) || a.proxy.code != "" {
		t.Fatal(out)
	}
}

func TestPanelLinkRejectsOtherCommands(t *testing.T) {
	for _, q := range []string{`{}`, `{"Container":"x","Install":true}`, `{"Join":"x"}`} {
		var in, out bytes.Buffer
		json.NewEncoder(&in).Encode(panelHello{Version: update.Version, Port: 9080})
		fmt.Fprintln(&in, q)
		if panelStream(&in, &out, "") == nil || out.Len() != 0 {
			t.Fatal("unexpected operation", q)
		}
	}
}
