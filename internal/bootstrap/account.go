package bootstrap

import (
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"qingdun/internal/domain"
)

func fieldError(w http.ResponseWriter, status int, field, text string) {
	send(w, status, map[string]string{"error": text, "field": field})
}

// Credential operations use the same lock as session rotation and consume at
// most one Argon2 working set. They do not hold gateway or release locks.
func (a *Admin) verifyPassword(w http.ResponseWriter, password, field string, status int) bool {
	if delay := time.Until(a.retryAt); delay > 0 {
		secs := int(delay.Seconds()) + 1
		w.Header().Set("Retry-After", fmt.Sprint(secs))
		fieldError(w, 429, field, fmt.Sprintf("密码尝试次数过多，请在 %d 秒后重试。", secs))
		return false
	}
	if password == "" || utf8.RuneCountInString(password) > 128 {
		fieldError(w, status, field, "请填写有效的登录密码。")
		return false
	}
	valid, err := a.Service.DB.VerifyPassword(password)
	if err != nil {
		bad(w, 503, "无法验证管理员账号，请检查配置库。")
		return false
	}
	if !valid {
		a.denied++
		if a.denied >= 5 {
			a.retryAt = time.Now().Add(time.Second * 30)
			a.denied = 0
		}
		fieldError(w, status, field, "密码不正确，请重新输入。")
		return false
	}
	a.denied = 0
	return true
}
func (a *Admin) login(w http.ResponseWriter, r *http.Request) {
	var req struct{ Code, Password string }
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if !read(w, r, &req) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if req.Password != "" && req.Code != "" {
		bad(w, 400, "请选择一种登录方式。")
		return
	}
	if req.Password != "" {
		if !a.verifyPassword(w, req.Password, "password", 401) {
			return
		}
		a.resetUntil = time.Time{}
	} else {
		if !time.Now().Before(a.until) || !equal(a.code, req.Code) {
			fieldError(w, 401, "code", "登录码无效或已过期，请重新运行上方命令，输入最新的登录码。")
			return
		}
		// An operator who proved local access may reset a forgotten password for
		// five minutes after login. Password sessions never carry this capability.
		a.resetUntil = time.Now().Add(5 * time.Minute)
		a.denied = 0
		a.retryAt = time.Time{}
	}
	a.code = ""
	a.until = time.Time{}
	a.sid = domain.ID()
	a.sessionHost = r.Host
	a.csrf = domain.ID()
	a.session = time.Now().Add(30 * time.Minute)
	http.SetCookie(w, &http.Cookie{Name: "qd_session", Value: a.sid, Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode})
	send(w, 200, map[string]string{"csrf": a.csrf})
}
func (a *Admin) signOut(w http.ResponseWriter, r *http.Request) {
	a.sid = ""
	a.csrf = ""
	a.session = time.Time{}
	a.resetUntil = time.Time{}
	a.code = ""
	a.sessionHost = ""
	a.until = time.Time{}
	http.SetCookie(w, &http.Cookie{Name: "qd_session", Path: "/", MaxAge: -1, HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode})
}
func (a *Admin) sessionState(w http.ResponseWriter, r *http.Request, token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !equal(a.csrf, token) {
		bad(w, 401, "请重新登录")
		return
	}
	switch r.Method {
	case "DELETE":
		a.signOut(w, r)
		send(w, 200, map[string]bool{"loggedOut": true})
	case "GET":
		enabled, err := a.Service.DB.HasPassword()
		if err != nil {
			bad(w, 503, "无法读取管理员账号设置。")
			return
		}
		send(w, 200, map[string]any{"csrf": token, "passwordSet": enabled, "canReset": time.Now().Before(a.resetUntil)})
	default:
		bad(w, 405, "不支持的会话操作")
	}
}
func (a *Admin) changePassword(w http.ResponseWriter, r *http.Request, token string) {
	var req struct {
		CurrentPassword, NewPassword, ConfirmPassword string
		Reset                                         bool
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if !read(w, r, &req) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !equal(a.csrf, token) || !time.Now().Before(a.session) {
		bad(w, 401, "请重新登录")
		return
	}
	db := a.Service.DB
	enabled, err := db.HasPassword()
	if err != nil {
		bad(w, 503, "无法读取管理员账号设置。")
		return
	}
	n := utf8.RuneCountInString(req.NewPassword)
	if n < 15 || n > 128 || strings.TrimSpace(req.NewPassword) == "" {
		fieldError(w, 422, "newPassword", "请输入 15 至 128 个字符，可使用多个词组成的长密码。")
		return
	}
	if req.ConfirmPassword != req.NewPassword {
		fieldError(w, 422, "confirmPassword", "两次输入的密码不一致。")
		return
	}
	action := "设置登录密码"
	if req.Reset {
		if !enabled || !time.Now().Before(a.resetUntil) {
			bad(w, 403, "重置授权已失效。请退出后选择「使用一次性登录码」，按登录页提示获取新码并重新登录。")
			return
		}
		action = "通过一次性登录码重置密码"
	} else if enabled {
		if !a.verifyPassword(w, req.CurrentPassword, "currentPassword", 422) {
			return
		}
		if equal(req.CurrentPassword, req.NewPassword) {
			fieldError(w, 422, "newPassword", "新密码不能与当前密码相同。")
			return
		}
		action = "修改登录密码"
	}
	if err = db.SavePassword(req.NewPassword, action); err != nil {
		bad(w, 503, "密码未保存，请检查配置库后重试。")
		return
	}
	a.denied = 0
	a.retryAt = time.Time{}
	a.signOut(w, r)
	send(w, 200, map[string]bool{"saved": true})
}
