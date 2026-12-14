package bootstrap

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"qingdun/internal/domain"
	"qingdun/internal/storage/sqlite"
)

// Access is checked on every request, including the login page and previously
// authenticated keep-alive connections. Only the TCP peer is authoritative.
type consolePolicy struct {
	sqlite.ConsoleAccess
	prefixes []netip.Prefix
}

func (p *consolePolicy) allows(addr netip.Addr) bool {
	if p == nil || !addr.IsValid() {
		return false
	}
	if !p.Enabled {
		return true
	}
	for _, prefix := range p.prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func consolePrefix(s string) (netip.Prefix, error) {
	if ip, err := netip.ParseAddr(s); err == nil && ip.Zone() == "" {
		ip = ip.Unmap()
		return netip.PrefixFrom(ip, ip.BitLen()), nil
	}
	p, err := netip.ParsePrefix(s)
	if err != nil || p.Addr().Is4In6() {
		return netip.Prefix{}, errors.New("请填写 IPv4、IPv6 地址或 CIDR 网段，例如 192.168.1.0/24")
	}
	if p.Bits() == 0 {
		return netip.Prefix{}, errors.New("不能填写 /0 网段。如需开放访问，请选择「允许所有 IP」")
	}
	if p.Masked() != p {
		return netip.Prefix{}, fmt.Errorf("请填写网段的起始地址，例如 %s", p.Masked())
	}
	return p, nil
}

func parseConsoleAccess(v sqlite.ConsoleAccess) (*consolePolicy, error) {
	p := &consolePolicy{ConsoleAccess: v}
	p.Entries = []string{}
	seen := make(map[netip.Prefix]bool)
	for i, line := range v.Entries {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		prefix, err := consolePrefix(s)
		if err != nil {
			return nil, fmt.Errorf("第 %d 行有误。%w", i+1, err)
		}
		if seen[prefix] {
			continue
		}
		seen[prefix] = true
		if prefix.Bits() == prefix.Addr().BitLen() {
			s = prefix.Addr().String()
		} else {
			s = prefix.String()
		}
		p.Entries = append(p.Entries, s)
		p.prefixes = append(p.prefixes, prefix)
	}
	if v.Enabled && len(p.prefixes) == 0 {
		return nil, errors.New("请至少添加一个 IP 或网段。")
	}
	return p, nil
}

// Callers serialize updates with the session lock. Publish the immutable
// snapshot only after the setting and its audit entry are committed.
func (a *Admin) storeAccess(next *consolePolicy, summary string) error {
	if err := a.Service.DB.SaveConsoleAccess(next.ConsoleAccess, summary); err != nil {
		return err
	}
	next.Revision++
	a.access.Store(next)
	return nil
}

func (a *Admin) consoleAccess(w http.ResponseWriter, r *http.Request, token string, ip netip.Addr) {
	respond := func(p *consolePolicy) {
		send(w, 200, struct {
			sqlite.ConsoleAccess
			ClientIP string `json:"clientIP"`
		}{p.ConsoleAccess, ip.String()})
	}
	switch r.Method {
	case "GET":
		respond(a.access.Load())
		return
	case "PUT":
	default:
		bad(w, 405, "不支持的控制台访问操作")
		return
	}
	var req struct {
		Enabled  *bool
		Entries  []string
		Revision *int64
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if !read(w, r, &req) {
		return
	}
	if req.Enabled == nil || req.Entries == nil || req.Revision == nil {
		bad(w, 400, "请完整提交访问方式、白名单和设置版本。")
		return
	}
	next, err := parseConsoleAccess(sqlite.ConsoleAccess{Enabled: *req.Enabled, Entries: req.Entries, Revision: *req.Revision})
	if err != nil {
		fieldError(w, 422, "consoleEntries", err.Error())
		return
	}
	// Reserve the loopback addresses for local recovery, even on a full list.
	count := len(next.Entries)
	for _, entry := range next.Entries {
		if entry == "127.0.0.1" || entry == "::1" {
			count--
		}
	}
	if count > 256 {
		fieldError(w, 422, "consoleEntries", "白名单最多支持 256 个 IP 或网段（本机回环地址除外）。")
		return
	}
	if !next.allows(ip) {
		fieldError(w, 422, "consoleEntries", "当前 IP "+ip.String()+" 不在白名单内。请先加入当前 IP 或包含它的网段，以免无法再次访问。")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !equal(a.csrf, token) {
		bad(w, 401, "请重新登录")
		return
	}
	if next.Revision != a.access.Load().Revision {
		bad(w, 409, "访问设置已更新，请重新打开后再修改。")
		return
	}
	summary := "控制台允许所有 IP 访问，仍需登录"
	if next.Enabled {
		summary = fmt.Sprintf("控制台仅允许白名单访问，共 %d 条", len(next.Entries))
	}
	if err = a.storeAccess(next, summary); err != nil {
		bad(w, 503, "无法保存控制台访问设置，请检查配置库后重试。")
		return
	}
	respond(next)
}

// Only the local, access-controlled service socket exposes this recovery
// command. It never disables filtering or bypasses login.
func (a *Admin) allowLocal() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.access.Load()
	v := p.ConsoleAccess
	v.Entries = append([]string{}, v.Entries...)
	for _, s := range []string{"127.0.0.1", "::1"} {
		if !p.allows(netip.MustParseAddr(s)) {
			v.Entries = append(v.Entries, s)
		}
	}
	if len(v.Entries) == len(p.Entries) {
		return nil
	}
	next, err := parseConsoleAccess(v)
	if err != nil {
		return err
	}
	return a.storeAccess(next, "通过服务器命令将本机回环地址加入控制台白名单")
}

func validAdminName(host string) bool {
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

func consoleURL(o domain.Options) string {
	scheme, host := "http", o.AdminBind
	if o.AdminCert != "" {
		scheme = "https"
	}
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	} else if host == "::" {
		host = "::1"
	}
	if o.AdminHost != "" && o.AdminCert != "" {
		host = o.AdminHost
	}
	return scheme + "://" + net.JoinHostPort(host, strconv.Itoa(o.Admin)) + "/"
}

// Limit DNS names to the machine name and the configured alias. Requiring
// same-origin alone would still allow untrusted names after DNS rebinding.
func (a *Admin) validOrigin(r *http.Request) bool {
	scheme, defaultPort := "http", "80"
	if r.TLS != nil {
		scheme, defaultPort = "https", "443"
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		if strings.Contains(r.Host, ":") && !(strings.HasPrefix(r.Host, "[") && strings.HasSuffix(r.Host, "]")) {
			return false
		}
		host, port = strings.TrimSuffix(strings.TrimPrefix(r.Host, "["), "]"), defaultPort
	}
	if host == "" || port != strconv.Itoa(a.Service.Options.Admin) {
		return false
	}
	if ip, err := netip.ParseAddr(host); err != nil || ip.Zone() != "" {
		if !validAdminName(host) || !(strings.EqualFold(host, "localhost") || strings.EqualFold(host, a.machine) || strings.EqualFold(host, a.Service.Options.AdminHost)) {
			return false
		}
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	origins := r.Header.Values("Origin")
	return len(origins) == 0 && r.Method == "GET" || len(origins) == 1 && strings.EqualFold(origins[0], scheme+"://"+r.Host)
}

func (a *Admin) initAccess() error {
	a.machine, _ = os.Hostname()
	v, err := a.Service.DB.ConsoleAccess()
	if err != nil {
		return err
	}
	p, err := parseConsoleAccess(v)
	if err != nil {
		return err
	}
	a.access.Store(p)
	return nil
}
