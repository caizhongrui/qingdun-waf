package bootstrap

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"qingdun/internal/app/release"
	"qingdun/internal/domain"
	"qingdun/internal/storage/sqlite"
)

func TestConsoleAccess(t *testing.T) {
	dir := t.TempDir()
	open := func() *Admin {
		db, err := sqlite.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		a, err := NewAdmin(&release.Service{DB: db, Options: domain.Options{Admin: 9090, AdminHost: "console.example.test"}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := open()
	defer func() { a.Service.DB.Close() }()
	const host = "http://192.0.2.25:9090"
	const current = "192.0.2.45:1212"
	const other = "198.51.100.80:1212"
	const loopback = "127.0.0.1:2345"
	const session = "/api/v1/session"
	const access = "/api/v1/console-access"
	var cookie *http.Cookie
	var csrf string
	call := func(peer, method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, host+path, strings.NewReader(body))
		r.RemoteAddr = peer
		r.Header.Set("Origin", host)
		r.Header.Set("X-Forwarded-For", "192.0.2.45")
		r.Header.Set("X-Real-IP", "192.0.2.45")
		r.Header.Set("X-CSRF-Token", csrf)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d", method, path, w.Code, want)
		}
		return w
	}
	login := func() {
		a.Issue()
		res := call(current, "POST", session, sqlite.JSON(map[string]string{"code": a.code}), 200)
		cookie = res.Result().Cookies()[0]
		csrf = a.csrf
	}
	call(current, "GET", "/", "", 200)
	call("[2001:db8::1]:2000", "GET", "/", "", 200)
	call("invalid", "GET", "/", "", 403)
	call(current, "GET", access, "", 401)
	call(current, "PUT", access, "{}", 401)
	login()
	res := call(current, "GET", access, "", 200)
	for _, text := range []string{`"enabled":false`, `"entries":[]`, `"clientIP":"192.0.2.45"`, `"revision":0`} {
		if !strings.Contains(res.Body.String(), text) {
			t.Fatal("wrong default access state")
		}
	}
	const valid = `{"enabled":true,"revision":0,"entries":["192.0.2.0/24","2001:db8:1::/64","192.0.2.0/24","198.51.100.2/32"]}`
	csrf = ""
	call(current, "PUT", access, valid, 401)
	csrf = a.csrf
	for _, raw := range []string{`{}`, `{"entries":[],"enabled":false}`, `{"entries":[],"revision":0}`, `{"revision":0,"enabled":false}`} {
		call(current, "PUT", access, raw, 400)
	}
	for _, s := range []string{"", "not an address", "192.0.2.45/24", "0.0.0.0/0", "::/0", "2001:db8::1%zone", "198.51.100.80", "192.0.2.0/33"} {
		res := call(current, "PUT", access, fmt.Sprintf(`{"enabled":true,"entries":[%q],"revision":0}`, s), 422)
		if !strings.Contains(res.Body.String(), `"field":"consoleEntries"`) {
			t.Fatal("missing field error")
		}
	}
	res = call(current, "PUT", access, valid, 200)
	if !strings.Contains(res.Body.String(), `"entries":["192.0.2.0/24","2001:db8:1::/64","198.51.100.2"]`) {
		t.Fatal("entries not normalized")
	}
	call(current, "PUT", access, `{"enabled":false,"entries":[],"revision":0}`, 409)
	for _, ip := range []string{other, loopback, "[2001:db8:2::1]:1200", "[::ffff:198.51.100.80]:1200"} {
		call(ip, "GET", "/", "", 403)
		call(ip, "GET", session, "", 403)
		call(ip, "POST", session, "{}", 403)
		call(ip, "PUT", access, "{}", 403)
	}
	for _, ip := range []string{"[2001:db8:1::1]:1200", "[::ffff:192.0.2.45]:1000", "192.0.2.254:1234", "198.51.100.2:1234"} {
		call(ip, "GET", session, "", 200)
	}
	a.Service.DB.Close()
	a = open()
	cookie = nil
	call(other, "GET", "/", "", 403)
	call(current, "GET", "/", "", 200)
	call(loopback, "GET", "/", "", 403)
	if err := a.allowLocal(); err != nil {
		t.Fatal(err)
	}
	call(loopback, "GET", "/", "", 200)
	call("[::1]:9000", "GET", access, "", 401)
	call(other, "GET", "/", "", 403)
	if err := a.allowLocal(); err != nil {
		t.Fatal(err)
	}
	login()
	call(current, "PUT", access, `{"enabled":false,"revision":2,"entries":[]}`, 200)
	call(other, "GET", session, "", 200)
	var n int
	if err := a.Service.DB.Config.QueryRow("SELECT count(*) FROM audit_log WHERE reason_code='console_access'").Scan(&n); err != nil || n != 3 {
		t.Fatal("missing or duplicate access audit records", n, err)
	}
}

func TestAdminOriginsAndTLS(t *testing.T) {
	db, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a, err := NewAdmin(&release.Service{DB: db, Options: domain.Options{Admin: 9090, AdminHost: "console.example.test"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		origin string
		ok     bool
	}{
		{"http://localhost:9090", true}, {"http://192.0.2.1:9090", true}, {"http://[2001:db8::2]:9090", true}, {"https://console.example.test:9090", true},
		{"https://console.example.test:9091", false}, {"http://untrusted.example.test:9090", false}, {"http://192.0.2.1", false},
	} {
		r := httptest.NewRequest("POST", tc.origin+"/api/v1/session", nil)
		r.Header.Set("Origin", tc.origin)
		if a.validOrigin(r) != tc.ok {
			t.Errorf("unexpected origin verdict for %s", tc.origin)
		}
		r.Header.Add("Origin", tc.origin)
		if a.validOrigin(r) {
			t.Fatal("accepted multiple origins")
		}
		r.Header.Del("Origin")
		if a.validOrigin(r) {
			t.Fatal("accepted missing POST origin")
		}
	}
	a.Issue()
	const origin = "https://console.example.test:9090"
	r := httptest.NewRequest("POST", origin+"/api/v1/session", strings.NewReader(sqlite.JSON(map[string]string{"code": a.code})))
	r.Header.Set("Origin", origin)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 200 || !w.Result().Cookies()[0].Secure {
		t.Fatal("missing Secure cookie")
	}
	r = httptest.NewRequest("GET", "https://192.0.2.1:9090/api/v1/session", nil)
	r.AddCookie(w.Result().Cookies()[0])
	w = httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("session accepted on different host")
	}
	if _, err = db.Config.Exec(`UPDATE console_access SET enabled=1,entries='["bad"]'`); err != nil {
		t.Fatal(err)
	}
	if _, err = NewAdmin(a.Service, nil); err == nil {
		t.Fatal("invalid persisted list failed open")
	}
}
