package release

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"qingdun/internal/domain"
	"qingdun/internal/gateway"
	"qingdun/internal/storage/sqlite"
	"qingdun/internal/telemetry"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func free(t *testing.T) int {
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}
func TestGateway(t *testing.T) {
	dir := t.TempDir()
	opts := domain.Options{Bind: "127.0.0.1", HTTPS: free(t), Proxy: free(t), Admin: free(t)}
	var count atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		if r.Header.Get("X-WAF-Request-ID") == "" || r.Header.Get("X-Forwarded-For") == "" {
			t.Error("missing identity")
		}
		if r.URL.Path == "/status" {
			w.WriteHeader(403)
		}
		// Consume the complete request before writing an HTTP/1.1 response.
		body, err := io.ReadAll(r.Body)
		if err != nil || r.ContentLength >= 0 && int64(len(body)) != r.ContentLength {
			t.Error("incomplete request", err)
		}
		_, _ = w.Write(body)
	}))
	defer origin.Close()
	var db *sqlite.DB
	var log *telemetry.Recorder
	var srv *Service
	start := func() {
		var err error
		db, err = sqlite.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		log = telemetry.New(db)
		bs, err := db.Bans()
		if err != nil {
			t.Fatal(err)
		}
		srv = New(db, gateway.New(gateway.NewLimits(db, bs), log), opts)
		if err = srv.Recover(); err != nil {
			t.Fatal(err)
		}
	}
	stop := func() { srv.Bindings.Close(); log.Close(); db.Close() }
	start()
	defer stop()
	a := domain.Site{ID: "s1", Host: "a.example.com", Origin: origin.URL, Entry: "proxy", Kind: "JSON API", Mode: "observe", Rate: "off", Speed: 30, Burst: 60, Methods: []string{"GET", "POST"}, Limit: 1024, Proxy: "127.0.0.1", Routes: []domain.Route{{Path: "/save", Methods: []string{"POST"}, Limit: 1}}, IPPolicy: domain.IPPolicy{Allow: []domain.Allow{}}, Builtin: domain.Catalog}
	b := a
	b.ID = "s2"
	b.Host = "b.example.com"
	b.Builtin = []string{}
	p := domain.Plan{ID: "P1", Name: "输入复核", Enabled: true, Bind: []string{"s1"}, Rules: []domain.Rule{{ID: "U1", Name: "颜色与编号", Enabled: true, Path: "/save", PathOp: "eq", Method: "POST", Action: "block", Logic: "all", Condition: domain.Condition{Source: "combined"}, Conditions: []domain.Condition{{Source: "json", Key: "color", Op: "keywords", Value: "blue,green", Words: "any"}, {Source: "header", Key: "X-Client", Op: "regex", Value: "^web-[0-9]{3}$"}}}}}
	var rev int64
	publish := func() {
		change := sqlite.Change{Document: domain.Document{Sites: []domain.Site{a, b}, Plans: []domain.Plan{p}}, Base: rev, Label: "配置样本", Reason: "测试", Acknowledge: true}
		test, err := srv.Apply(change, "")
		if err != nil {
			t.Fatal(err)
		}
		change.Check = test.Check
		key := domain.ID()
		result, err := srv.Apply(change, key)
		if err != nil || result.State != "confirmed" {
			t.Fatal(err, result)
		}
		rev = result.Rev
		again, err := srv.Apply(change, key)
		if err != nil || again.Rev != rev {
			t.Fatal("duplicate", err)
		}
		if _, err = srv.Apply(change, domain.ID()); err != Conflict {
			t.Error("stale base", err)
		}
	}
	publish()
	post := func(site, path, body, ip string, want int) {
		method := "POST"
		if body == "" {
			method = "GET"
		}
		req, _ := http.NewRequest(method, "http://127.0.0.1:"+strconv.Itoa(opts.Proxy)+path, strings.NewReader(body))
		req.Host = site
		req.Header.Set("X-Client", "web-001")
		req.Header.Set("X-Forwarded-Proto", "https")
		if ip != "" {
			req.Header.Set("X-Forwarded-For", ip)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want || want == 200 && string(raw) != body || resp.Header.Get("X-WAF-Request-ID") == "" {
			t.Fatalf("%s %s expected %d got %d %s", site, path, want, resp.StatusCode, raw)
		}
	}
	const ip = "192.0.2.7"
	const marker = `{ "color":"green" }`
	post(a.Host, "/save", `{"color":"red"}`, ip, 200)
	if srv.Gate.LastInspection(a.Host) == 0 || srv.Gate.LastInspection(b.Host) != 0 {
		t.Fatal("proxy traffic must be scoped to the receiving site")
	}
	post(a.Host, "/save", marker, ip, 200)
	a.Mode = "block"
	b.Mode = "block"
	publish()
	post(a.Host, "/save", marker, ip, 403)
	if count.Load() != 2 {
		t.Fatal("blocked request reached origin")
	}
	post(b.Host, "/save", marker, ip, 200)
	post(a.Host, "/docs?q=java.lang.String", "", ip, 403)
	post(b.Host, "/docs?q=java.lang.String", "", ip, 200)
	post(a.Host, "/status", "", ip, 403)
	post(a.Host, "/save", `{"color":1,"color":2}`, ip, 400)
	post(a.Host, "/save", strings.Repeat("x", 1025), ip, 413)
	post(a.Host, "/save", marker, "", 400)
	post("unknown.example.com", "/", "", "", 421)
	if e := srv.Ban(domain.Ban{ID: "B1", Site: a.ID, IP: "192.0.2.0/24", Minutes: "60"}, false); e != nil {
		t.Fatal(e)
	}
	post(a.Host, "/", "", ip, 403)
	post(b.Host, "/", "", ip, 200)
	stop()
	start()
	post(a.Host, "/", "", ip, 403)
	if err := srv.Ban(domain.Ban{Site: a.ID, ID: "B1"}, true); err != nil {
		t.Fatal(err)
	}
	a.IPPolicy.Auto = domain.Auto{Enabled: true, Hits: 2, Span: "1", Minutes: "60"}
	publish()
	post(a.Host, "/save", marker, ip, 403)
	post(a.Host, "/save", marker, ip, 403)
	post(a.Host, "/", "", ip, 403)
	a.IPPolicy.Allow = []domain.Allow{{IP: ip}}
	a.Rate = "block"
	a.Speed = 1
	a.Burst = 1
	a.Mode = "observe"
	publish()
	post(a.Host, "/save", marker, ip, 200)
	post(a.Host, "/save", marker, ip, 429)
	time.Sleep(700 * time.Millisecond)
	events, err := log.Events("", "")
	if err != nil || len(events) < 10 {
		t.Fatalf("events=%d %v lost=%d", len(events), err, log.Lost())
	}
	var would, originReject, blocked, rate bool
	for _, e := range events {
		if e.Advice == "deny" && e.Action == "forward" {
			would = true
		}
		if e.Origin == 403 && e.Action == "forward" {
			originReject = true
		}
		if e.Action == "block" {
			blocked = true
		}
		if e.Action == "limit" {
			rate = true
			if e.SourceIP != ip {
				t.Errorf("limited IP got %q, want %q", e.SourceIP, ip)
			}
		}
		if e.Reason == "ingress" && e.SourceIP != "" {
			t.Error("untrusted ingress must not be attributed to a client IP")
		}
	}
	if !would || !blocked || !originReject || !rate {
		t.Error("missing classifications", would, blocked, originReject, rate)
	}
	stats, e := log.Stats("")
	if e != nil || len(stats) == 0 {
		t.Error(e)
	}
	// Delivery T12. Changing a method on an exact route must not change
	// the site default or the same path on a different site.
	a.Rate = "off"
	a.Mode = "block"
	a.IPPolicy.Auto = domain.Auto{}
	a.Routes = []domain.Route{{Path: "/articles/1", Methods: []string{"GET", "POST", "PATCH"}, Limit: 1}}
	b.Builtin = domain.Catalog
	publish()
	exercise := func(host, method, path, body, ctype string, want int) {
		t.Helper()
		before := count.Load()
		req, _ := http.NewRequest(method, "http://127.0.0.1:"+strconv.Itoa(opts.Proxy)+path, strings.NewReader(body))
		req.Host = host
		req.Header.Set("Content-Type", ctype)
		req.Header.Set("X-Forwarded-For", ip)
		req.Header.Set("X-Forwarded-Proto", "https")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want || want == 200 && (string(out) != body || count.Load() != before+1) || want != 200 && count.Load() != before {
			t.Fatalf("%s %s %s status %d, want %d. Upstream delta %d", host, method, path, resp.StatusCode, want, count.Load()-before)
		}
	}
	const article = "/articles/1"
	const media = "application/json"
	exercise(a.Host, "PATCH", article, marker, media, 200)
	exercise(a.Host, "PATCH", "/articles/2", marker, media, 403)
	exercise(b.Host, "PATCH", article, marker, media, 403)
	exercise(a.Host, "PUT", article, marker, media, 403)
	exercise(a.Host, "POST", article, marker, "text/plain", 415)
	exercise(a.Host, "POST", article, marker+strings.Repeat(" ", 1024-len(marker)), media, 200)
	exercise(a.Host, "POST", article, marker+strings.Repeat(" ", 1025-len(marker)), media, 413)
	bad := a
	bad.Routes = append([]domain.Route{}, a.Routes[0], a.Routes[0])
	if _, err = srv.Apply(sqlite.Change{Base: rev, Document: domain.Document{Sites: []domain.Site{bad, b}, Plans: []domain.Plan{p}}, Label: "重复路由", Reason: "预检"}, ""); err == nil || srv.Gate.Rev() != rev {
		t.Fatal("duplicate route accepted")
	}
	exercise(a.Host, "PATCH", article, marker, media, 200)
}
