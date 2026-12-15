package release

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"qingdun/internal/domain"
	"qingdun/internal/gateway"
	"qingdun/internal/storage/sqlite"
	"qingdun/internal/telemetry"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDirectTLSAndGrantLifecycle(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Forwarded-For") != "127.0.0.1" {
			t.Error("direct identity")
		}
		w.WriteHeader(200)
	}))
	defer origin.Close()
	db, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ca := httptest.NewTLSServer(http.NotFoundHandler())
	defer ca.Close()
	pair := ca.TLS.Certificates[0]
	der, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	crt := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]})
	key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if _, err = db.Import(crt, key, "unrelated.invalid"); err == nil {
		t.Fatal("wrong hostname")
	}
	id, err := db.Import(crt, key, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	o := domain.Options{Bind: "127.0.0.1", Proxy: free(t), HTTPS: free(t), Admin: free(t)}
	l := telemetry.New(db)
	defer l.Close()
	srv := New(db, gateway.New(gateway.NewLimits(db, nil), l), o)
	defer srv.Bindings.Close()
	s := domain.Site{ID: "s1", Host: "example.com", Cert: id, Entry: "direct", Kind: "JSON API", Mode: "observe", Origin: origin.URL, Methods: []string{"GET", "POST"}, Limit: 64, Rate: "off", Speed: 30, Burst: 60, IPPolicy: domain.IPPolicy{Allow: []domain.Allow{}}, Routes: []domain.Route{{Path: "/docs", Methods: []string{"GET", "POST"}, Limit: 32}}, Builtin: domain.Catalog}
	root := x509.NewCertPool()
	root.AppendCertsFromPEM(crt)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: root}, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", "127.0.0.1:"+strconv.Itoa(o.HTTPS))
	}}}
	defer client.CloseIdleConnections()
	apply := func(p domain.Proposal, source int64) {
		epoch, e := db.Epoch()
		if e != nil {
			t.Fatal(e)
		}
		c := sqlite.Change{Base: srv.Gate.Rev(), Epoch: epoch, Source: source, Reason: "授权测试", Label: "测试", Acknowledge: true, Document: domain.Document{Sites: []domain.Site{s}, Plans: []domain.Plan{}}, Proposal: p}
		check, e := srv.Apply(c, "")
		if e != nil {
			t.Fatal("check", p.Kind, e)
		}
		c.Check = check.Check
		if result, e := srv.Apply(c, domain.ID()); e != nil || result.State != "confirmed" {
			t.Fatal("apply", p.Kind, result, e)
		}
	}
	send := func(host, path, body string, want int) string {
		r, _ := http.NewRequest("POST", "https://example.com"+path, strings.NewReader(body))
		r.Host = host
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Forwarded-For", "192.0.2.4")
		res, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		io.Copy(io.Discard, res.Body)
		if res.StatusCode != want {
			t.Fatalf("R%d %s %s got %d want %d", srv.Gate.Rev(), path, body, res.StatusCode, want)
		}
		return res.Header.Get("X-WAF-Request-ID")
	}
	const normal = `{"body":"java.lang.String"}`
	apply(domain.Proposal{}, 0)
	send(s.Host, "/docs", normal, 200)
	if srv.Gate.LastInspection(s.Host) == 0 {
		t.Fatal("direct HTTPS traffic missing from site verification")
	}
	s.Mode = "block"
	apply(domain.Proposal{}, 0)
	request := send(s.Host, "/docs", normal, 403)
	send("unknown.test", "/docs", normal, 421)
	time.Sleep(600 * time.Millisecond)
	events, err := l.Events(s.ID, request)
	if err != nil || len(events) != 1 {
		t.Fatalf("no events %v", err)
	}
	ev := events[0]
	if ev.SourceIP != "127.0.0.1" {
		t.Fatalf("direct source IP %q", ev.SourceIP)
	}
	if !slices.ContainsFunc(ev.Findings, func(f domain.Finding) bool { return f.Rule == "944130" && f.Field == "body" }) {
		t.Fatalf("missing registered field %+v", ev.Findings)
	}
	_, err = db.Config.Exec(`insert into review_cases values('case1',2,'s1',?,'POST','application/json',?,'content',944130,'json','body',?,'tester','false_positive','文档描述',1,1,1,1)`, s.Routes[0].ID(), request, domain.Hash("review"))
	if err != nil {
		t.Fatal(err)
	}
	apply(domain.Proposal{Site: s.ID, Kind: "exception", Case: "case1", Minutes: 30, Sample: "java.lang.String"}, 0)
	send(s.Host, "/docs", normal, 200)
	send(s.Host, "/docs", `{"title":"java.lang.String"}`, 403)
	send(s.Host, "/other", normal, 403)
	send(s.Host, "/docs?json.body=java.lang.String", `{"body":"ok"}`, 403)
	revoke := func() {
		gs, e := db.Grants(srv.Gate.Rev())
		if e != nil || len(gs) == 0 {
			t.Fatal(e)
		}
		g := gs[0]
		if g.Active(g.Until) || !g.Active(g.Start) || g.Active(g.Start-1) {
			t.Error("time boundary")
		}
		apply(domain.Proposal{Revoke: g.ID}, 0)
	}
	revoke()
	send(s.Host, "/docs", normal, 403)
	apply(domain.Proposal{}, 3)
	send(s.Host, "/docs", normal, 403)
	apply(domain.Proposal{Kind: "observation", Site: s.ID, Minutes: 30}, 0)
	send(s.Host, "/docs", normal, 200)
	send(s.Host, "/docs", "{", 400)
	revoke()
	send(s.Host, "/docs", normal, 403)
}
