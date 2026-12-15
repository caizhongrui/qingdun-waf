package gateway

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"qingdun/internal/domain"
	"qingdun/internal/storage/sqlite"
	"qingdun/internal/telemetry"
)

func TestNginxCheckOnly(t *testing.T) {
	db, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rec := telemetry.New(db)
	closed := false
	defer func() {
		if !closed {
			rec.Close()
		}
	}()
	limits := NewLimits(db, nil)
	defer limits.Close()
	g := New(limits, rec)
	defer g.Close()
	site := domain.Site{ID: "s1", Host: "shop.example.com", Entry: "nginx", Proxy: "127.0.0.1", Kind: "JSON API", Mode: "observe", Rate: "off", Speed: 30, Burst: 60, Limit: 1024, Methods: []string{"POST"}, Routes: []domain.Route{}, Builtin: []string{}, IPPolicy: domain.IPPolicy{Allow: []domain.Allow{}}}
	rule := domain.Rule{ID: "U1", Name: "颜色", Enabled: true, Action: "block", Method: "POST", PathOp: "eq", Path: "/save", Condition: domain.Condition{Source: "json", Key: "color", Op: "keywords", Value: "blue,green", Words: "any"}}
	doc := domain.Document{Sites: []domain.Site{site}, Plans: []domain.Plan{{ID: "P1", Name: "输入检查", Bind: []string{"s1"}, Enabled: true, Rules: []domain.Rule{rule}}}}
	install := func(rev int64) {
		x, err := Build(doc, domain.Options{}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		x.Rev = rev
		if x.Sites[site.Host].proxy != nil || x.Sites[site.Host].probe != nil {
			t.Fatal("unexpected upstream")
		}
		g.Install(x)
	}
	install(1)
	req := pluginRequest{Method: "POST", URI: "/save", IP: "192.0.2.1", Scheme: "https", Protocol: "HTTP/1.1", Headers: [][2]string{{"Content-Type", "application/json"}, {"X-Forwarded-For", "203.0.113.2"}}, Body: []byte(`{"color":"blue"}`)}
	send := func(peer, host string, want int, decision string) string {
		t.Helper()
		b, _ := json.Marshal(req)
		r := httptest.NewRequest("POST", pluginPath, bytes.NewReader(b))
		r.RemoteAddr = peer + ":1234"
		r.Host = pluginHost
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Qingdun-Site", host)
		w := httptest.NewRecorder()
		g.Handler("proxy").ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("X-Qingdun-Decision") != decision {
			t.Fatalf("%d %v %s", w.Code, w.Header(), w.Body)
		}
		return w.Header().Get("X-WAF-Request-ID")
	}
	send("127.0.0.2", site.Host, 403, "")
	send(site.Proxy, "unknown.example.com", 403, "")
	if g.LastInspection(site.Host) != 0 {
		t.Fatal("untrusted sender counted as inspection")
	}
	id := send(site.Proxy, site.Host, 204, "allow")
	if g.LastInspection(site.Host) == 0 {
		t.Fatal("missing live inspection time")
	}
	doc.Sites[0].Mode = "block"
	install(2)
	send(site.Proxy, site.Host, 403, "deny")
	req.Body = []byte(`{"color":"red"}`)
	send(site.Proxy, site.Host, 204, "allow")
	g.copies = make(chan struct{})
	send(site.Proxy, site.Host, 503, "")
	// Flush selected events before checking that no backend status was invented.
	rec.Close()
	closed = true
	var count int
	err = db.Events.QueryRow("SELECT count(*) FROM decisions WHERE request_id=? AND reason_code='nginx_allow' AND advice='deny' AND origin_status IS NULL AND local_status=204", id).Scan(&count)
	if err != nil || count != 1 || rec.Lost() != 0 {
		t.Fatal(err, count, rec.Lost())
	}
	events, err := rec.Events(site.ID, id)
	if err != nil || len(events) != 1 || events[0].SourceIP != req.IP || events[0].Client == "" {
		t.Fatal("event must identify the plugin's client, not its peer or the user-supplied forwarded header", err)
	}
}
