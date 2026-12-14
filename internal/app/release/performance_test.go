package release

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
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

// TestLoopbackLatency exercises three local HTTP paths with the same client,
// same body, keep-alive and an origin with no application delay. No remote targets.
func TestLoopbackLatency(t *testing.T) {
	if os.Getenv("QD_LOCAL_LATENCY") != "1" {
		t.Skip("set QD_LOCAL_LATENCY=1 for the optional loopback run")
	}
	const warm, n = 100, 1000
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Error(err)
		}
		w.WriteHeader(204)
	}))
	defer backend.Close()
	u, _ := url.Parse(backend.URL)
	proxy := httptest.NewServer(httputil.NewSingleHostReverseProxy(u))
	defer proxy.Close()
	db, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rec := telemetry.New(db.Events)
	defer rec.Close()
	opts := domain.Options{Bind: "127.0.0.1", HTTPS: free(t), Proxy: free(t), Admin: free(t)}
	s := New(db, gateway.New(gateway.NewLimits(db, nil), rec), opts)
	defer s.Bindings.Close()
	site := domain.Site{ID: "s1", Host: "bench.example.com", Origin: backend.URL, Entry: "proxy", Proxy: "127.0.0.1", Kind: "JSON API", Mode: "observe", Rate: "off", Speed: 30, Burst: 60, Limit: 1024, Methods: []string{"GET", "POST"}, Routes: []domain.Route{}, IPPolicy: domain.IPPolicy{Allow: []domain.Allow{}}, Builtin: domain.Catalog}
	for i, mode := range []string{"observe", "block"} {
		site.Mode = mode
		change := sqlite.Change{Document: domain.Document{Sites: []domain.Site{site}, Plans: []domain.Plan{}}, Base: int64(i), Label: "回环基线", Reason: "本地测试", Acknowledge: true}
		checked, err := s.Apply(change, "")
		if err != nil {
			t.Fatal(err)
		}
		change.Check = checked.Check
		if res, err := s.Apply(change, domain.ID()); err != nil || res.State != "confirmed" {
			t.Fatal(res, err)
		}
	}
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableCompression: true}}
	defer client.CloseIdleConnections()
	for _, method := range []string{"GET", "POST"} {
		body := ""
		if method == "POST" {
			body = `{"text":"` + strings.Repeat("a", 4085) + `"}`
		}
		for i, base := range []string{backend.URL, proxy.URL, "http://127.0.0.1:" + strconv.Itoa(opts.Proxy)} {
			times := make([]int64, 0, n)
			for j := -warm; j < n; j++ {
				r, err := http.NewRequest(method, base+"/items?page=1", strings.NewReader(body))
				if err != nil {
					t.Fatal(err)
				}
				r.Host = site.Host
				r.Header.Set("X-Forwarded-For", "192.0.2.8")
				r.Header.Set("X-Forwarded-Proto", "http")
				r.Header.Set("Accept", "application/json")
				if body != "" {
					r.Header.Set("Content-Type", "application/json")
				}
				start := time.Now()
				resp, err := client.Do(r)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != 204 {
					t.Fatal(method, resp.StatusCode)
				}
				if j >= 0 {
					times = append(times, time.Since(start).Microseconds())
				}
			}
			slices.Sort(times)
			t.Logf("%s %d bytes %s n=%d p50=%d us p95=%d us p99=%d us", method, len(body), []string{"direct", "proxy", "waf"}[i], n, times[n/2-1], times[n*95/100-1], times[n*99/100-1])
		}
	}
	if rec.Lost() > 0 {
		t.Fatal("telemetry gap")
	}
}
