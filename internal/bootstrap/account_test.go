package bootstrap

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"qingdun/internal/app/release"
	"qingdun/internal/domain"
	"qingdun/internal/storage/sqlite"
)

func TestAccountLifecycle(t *testing.T) {
	dir := t.TempDir()
	open := func() *Admin {
		db, e := sqlite.Open(dir)
		if e != nil {
			t.Fatal(e)
		}
		a, err := NewAdmin(&release.Service{DB: db, Options: domain.Options{Admin: 9090}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := open()
	defer func() { a.Service.DB.Close() }()
	const origin = "http://127.0.0.1:9090"
	first, second, third := domain.ID(), domain.ID(), domain.ID()
	var session *http.Cookie
	var token string
	call := func(endpoint string, payload any, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", origin+"/api/v1/"+endpoint, strings.NewReader(sqlite.JSON(payload)))
		if session != nil {
			req.AddCookie(session)
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("X-CSRF-Token", token)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s returned %d, expected %d", endpoint, w.Code, want)
		}
		if endpoint == "session" && want == 200 {
			session = w.Result().Cookies()[0]
			token = a.csrf
		}
		return w
	}
	change := func(prev, next, confirm string, reset bool, want int) {
		t.Helper()
		call("password", map[string]any{"currentPassword": prev, "newPassword": next, "confirmPassword": confirm, "reset": reset}, want)
	}
	login := func(pass string, want int) { t.Helper(); call("session", map[string]string{"password": pass}, want) }
	change("", first, first, false, 401)
	a.Issue()
	call("session", map[string]string{"code": a.code}, 200)
	token = ""
	change("", first, first, false, 401)
	token = a.csrf
	change("", "short", "short", false, 422)
	change("", first, second, false, 422)
	change("", first, first, false, 200)
	change(first, second, second, false, 401) // old cookie & CSRF
	a.Service.DB.Close()
	a = open()
	login(first, 200)
	change("", second, second, true, 403)
	change(third, second, second, false, 422)
	change(first, second, second, false, 200)
	for range 5 {
		login(first, 401)
	}
	throttled := call("session", map[string]string{"password": second}, 429)
	if throttled.Header().Get("Retry-After") == "" {
		t.Fatal("missing retry hint")
	}
	a.Issue()
	call("session", map[string]string{"code": a.code}, 200)
	a.resetUntil = time.Now().Add(-time.Second)
	change("", third, third, true, 403)
	a.Issue()
	call("session", map[string]string{"code": a.code}, 200)
	change("", third, third, true, 200)
	login(second, 401)
	login(third, 200)
	var entries int
	if err := a.Service.DB.Config.QueryRow("select count(*) from audit_log where reason_code='password'").Scan(&entries); err != nil || entries != 3 {
		t.Fatal(entries, err)
	}
	audit, err := a.audit()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{first, second, third} {
		if strings.Contains(sqlite.JSON(audit), p) {
			t.Fatal("sensitive data in audit")
		}
	}
}
