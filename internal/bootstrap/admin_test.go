package bootstrap

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"qingdun/internal/app/release"
	"qingdun/internal/domain"
	"qingdun/internal/gateway"
	"qingdun/internal/storage/sqlite"
	"qingdun/internal/telemetry"
	"strings"
	"testing"
	"time"
)

func TestLocalAdmin(t *testing.T) {
	db, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rec := telemetry.New(db)
	defer rec.Close()
	srv := release.New(db, gateway.New(gateway.NewLimits(db, nil), rec), domain.Options{Admin: 9090, HTTPS: 443, Proxy: 9080})
	defer srv.Bindings.Close()
	a, err := NewAdmin(srv, rec)
	if err != nil {
		t.Fatal(err)
	}
	a.Issue()
	const origin = "http://127.0.0.1:9090"
	call := func(method, path, body, csrf string, cookie *http.Cookie, host, from string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+"/api/v1/"+path, strings.NewReader(body))
		if host != "" {
			r.Host = host
		}
		r.Header.Set("Origin", from)
		r.Header.Set("X-CSRF-Token", csrf)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s status=%d want=%d", method, path, w.Code, want)
		}
		return w
	}
	call("GET", "status", "", "", nil, "", origin, 401)
	body := fmt.Sprintf(`{"code":"%s"}`, a.code)
	call("POST", "session", body, "", nil, "example.com", origin, 403)
	call("POST", "session", body, "", nil, "", "https://other.example", 403)
	resp := call("POST", "session", body, "", nil, "", origin, 200)
	cookie := resp.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Value == "" {
		t.Fatal("unsafe cookie")
	}
	call("POST", "session", body, "", nil, "", origin, 401)
	call("GET", "events", "", "", nil, "", origin, 401)
	call("GET", "traffic?siteId=unknown", "", "", nil, "", origin, 401)
	call("GET", "traffic?siteId=unknown", "", "", cookie, "", origin, 404)
	rec.Record(domain.Event{
		ID: "source-test", Site: "s1", Time: time.Now().UnixMilli(), Rev: 1, Method: "GET",
		SourceIP: "2001:db8::77", Stage: "rate", Coverage: "not_run",
		Rate: "block", RateResult: "limited", Action: "limit", Mode: "observe",
		Advice: "none", Reason: "rate", Hard: "not_run", Local: 429, Sent: 429, Outcome: "local",
	})
	for deadline := time.Now().Add(3 * time.Second); ; {
		events, err := rec.Events("s1", "source-test")
		if err != nil || time.Now().After(deadline) {
			t.Fatalf("event write failed: %v", err)
		}
		if len(events) == 1 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	for _, path := range []string{"status", "events", "events/source-test", "diagnostics", "audit", "stats"} {
		response := call("GET", path, "", "", cookie, "", origin, 200)
		visible := path == "status" || strings.HasPrefix(path, "events")
		if strings.Contains(response.Body.String(), "2001:db8::77") != visible || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected address visibility or caching for %s", path)
		}
	}
	call("POST", "match", "{}", "", cookie, "", origin, 401)
	req := `{"Rules":[{"source":"query","pathOp":"all","key":"q","op":"keywords","words":"all","value":"蓝,蓝色"}],"Fields":{"query:q":"蓝色"},"Method":"GET","Path":"/"}`
	match := call("POST", "match", req, a.csrf, cookie, "", origin, 200)
	raw, _ := io.ReadAll(match.Result().Body)
	if !strings.Contains(string(raw), `"hit":true`) {
		t.Fatal("overlapping keywords")
	}
	call("POST", "checks", `{"extra":1}`, a.csrf, cookie, "", origin, 400)
	call("POST", "releases", "{}", a.csrf, cookie, "", origin, 400)
	call("POST", "proxy-connect", "{}", "", cookie, "", origin, 401)
	call("POST", "proxy-connect", "{}", a.csrf, cookie, "", origin, 400)
	for _, tc := range []struct {
		peer, body string
		want       int
	}{
		{"192.0.2.2:5101", "{}", 403},
		{"127.0.0.1:5101", `{"site":"s1","config":"not-accepted"}`, 400},
		{"127.0.0.1:5101", `{"site":"s1","binary":"not-accepted"}`, 400},
		{"127.0.0.1:5101", `{"site":"s1","detector":"not-accepted"}`, 400},
		{"127.0.0.1:5101", `{"site":"s1","revision":1}`, 409},
	} {
		r := httptest.NewRequest("POST", origin+"/api/v1/proxy-connect", strings.NewReader(tc.body))
		r.RemoteAddr = tc.peer
		r.Header.Set("Origin", origin)
		r.Header.Set("X-CSRF-Token", a.csrf)
		r.Header.Set("Idempotency-Key", domain.ID())
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("proxy-connect %s got %d want %d", tc.body, w.Code, tc.want)
		}
	}
	call("DELETE", "session", "", a.csrf, cookie, "", origin, 200)
	call("GET", "status", "", "", cookie, "", origin, 401)
	a.Issue()
	a.until = time.Now().Add(-time.Minute)
	call("POST", "session", fmt.Sprintf(`{"code":"%s"}`, a.code), "", nil, "", origin, 401)
}
