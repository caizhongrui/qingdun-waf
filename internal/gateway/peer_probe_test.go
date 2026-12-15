package gateway

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"qingdun/internal/domain"
)

func TestMeasureLauncherPeer(t *testing.T) {
	// Exercise an active listener with a translated TCP peer. Spoofed headers,
	// unknown challenges and a repeated token cannot change the result.
	g := New(nil, nil)
	g.Install(&Snapshot{Sites: map[string]*Site{"shop.test": {}}})
	b := g.Bindings(domain.Options{})
	b.active["proxy"] = &http.Server{}
	var used string
	check := func(nonce string, status int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodHead, pluginPath, nil)
		req.Host = pluginHost
		req.RemoteAddr = "[::ffff:172.27.0.1]:43871"
		req.Header.Set("X-Qingdun-Probe", nonce)
		req.Header.Set("X-Forwarded-For", "192.0.2.1")
		w := httptest.NewRecorder()
		g.Handler("proxy").ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("status %d, want %d", w.Code, status)
		}
	}
	peer, err := b.MeasurePeer(func(nonce string) error {
		used = nonce
		check("invalid", 403)
		check(nonce, 204)
		check(nonce, 409)
		return nil
	})
	if err != nil || peer != "172.27.0.1" || g.LastInspection("shop.test") != 0 {
		t.Fatal(peer, err)
	}
	check(used, 403)
	if _, err = b.MeasurePeer(func(string) error { return nil }); err == nil {
		t.Fatal("launcher did not reach this detector")
	}
}

func TestProbeReleasesPort(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	b := New(nil, nil).Bindings(domain.Options{Proxy: l.Addr().(*net.TCPAddr).Port})
	addr := l.Addr().String()
	l.Close()
	peer, err := b.MeasurePeer(func(nonce string) error {
		req, e := http.NewRequest(http.MethodHead, "http://"+addr+pluginPath, nil)
		if e != nil {
			return e
		}
		req.Host = pluginHost
		req.Header.Set("X-Qingdun-Probe", nonce)
		resp, e := http.DefaultClient.Do(req)
		if e == nil {
			resp.Body.Close()
		}
		return e
	})
	if err != nil || peer != "127.0.0.1" {
		t.Fatal(peer, err)
	}
	l, e = net.Listen("tcp4", addr)
	if e != nil {
		t.Fatal("temporary detector still bound", e)
	}
	l.Close()
}
