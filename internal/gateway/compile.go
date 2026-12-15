package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"qingdun/internal/domain"
	"qingdun/internal/engine/coraza"
	"qingdun/internal/policy"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// SiteFieldError lets an editor locate a preflight error without parsing its message.
type SiteFieldError struct{ Site, Field, Message string }

func (e *SiteFieldError) Error() string { return e.Message }
func siteFault(s domain.Site, field, message string) error {
	return &SiteFieldError{Site: s.ID, Field: field, Message: message}
}

type CertStore interface {
	Certificate(id, host string) (*tls.Certificate, error)
}
type Site struct {
	lastInspection atomic.Int64
	observe        domain.Grant
	domain.Site
	routes  map[string]*route
	allow   []netip.Prefix
	match   []policy.Matcher
	proxy   *httputil.ReverseProxy
	service string
	probe   func(context.Context) error
	cert    *tls.Certificate
	peer    netip.Addr
	hash    string
	budget  chan struct{}
}
type route struct {
	exception *variant
	domain.Route
	inspect *coraza.Engine
	hash    string
}
type Snapshot struct {
	Rev     int64
	Sites   map[string]*Site
	Engines map[string]*coraza.Engine
	Doc     domain.Document
}

func (s *Snapshot) Close() {
	for _, e := range s.Engines {
		e.Close()
	}
	for _, site := range s.Sites {
		if site.proxy != nil {
			site.proxy.Transport.(*http.Transport).CloseIdleConnections()
		}
	}
}

var dnsName = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
var reserved = []string{"0.0.0.0/8", "127.0.0.0/8", "224.0.0.0/3", "::/128", "::1/128", "ff00::/8"}

func Network(raw string, peer netip.Addr) (netip.Prefix, error) {
	n, err := netip.ParsePrefix(raw)
	if err != nil {
		ip, er := netip.ParseAddr(raw)
		if er != nil || ip.Zone() != "" {
			return n, errors.New("IP 地址或网段无效")
		}
		ip = ip.Unmap()
		n = netip.PrefixFrom(ip, ip.BitLen())
	}
	if n.Bits() == 0 || n.Contains(peer) || n.Addr().Is4In6() || n != n.Masked() {
		return n, errors.New("网段过大、包含代理或未对齐")
	}
	for _, r := range reserved {
		if n.Overlaps(netip.MustParsePrefix(r)) {
			return n, errors.New("不能包含回环、组播或保留地址")
		}
	}
	return n, nil
}

var Durations = []string{"15", "60", "1440", "10080"}

func Build(doc domain.Document, o domain.Options, certs CertStore, skipProbe func(domain.Site) bool) (*Snapshot, error) {
	x := &Snapshot{Sites: map[string]*Site{}, Engines: map[string]*coraza.Engine{}, Doc: doc}
	done := false
	defer func() {
		if !done {
			x.Close()
		}
	}()
	if len(doc.Sites) > 100 || len(doc.Plans) > 256 {
		return nil, errors.New("单机最多支持 100 个站点和 256 个策略")
	}
	byID := map[string]*Site{}
	for _, s := range doc.Sites {
		if !policy.Key.MatchString(s.ID) || byID[s.ID] != nil || !dnsName.MatchString(s.Host) || len(s.Host) > 253 || s.Host == pluginHost || x.Sites[s.Host] != nil {
			return nil, siteFault(s, "host", "站点 ID 或域名无效或重复")
		}
		if (s.Kind != "JSON API" && s.Kind != "普通网站") || (s.Mode != "observe" && s.Mode != "block") || !slices.Contains([]string{"observe", "off", "block"}, s.Rate) || s.Limit <= 0 || s.Limit > 1024 || s.Speed < 1 || s.Burst < 1 || s.Speed > 999999 || s.Burst > 999999 || len(s.Routes) > 128 {
			return nil, errors.New("请检查站点类型、防护模式、访问限流、请求体大小和路径数量")
		}
		st := &Site{Site: s, routes: map[string]*route{}, hash: domain.Hash(s), budget: make(chan struct{}, 32)}
		byID[s.ID] = st
		x.Sites[s.Host] = st
		var err error
		switch {
		case s.Entry == "direct":
			st.cert, err = certs.Certificate(s.Cert, s.Host)
			if err != nil {
				return nil, siteFault(s, "serverCrt", err.Error())
			}
		case s.Listener() == "proxy":
			st.peer, err = netip.ParseAddr(s.Proxy)
			if err != nil || !st.peer.Is4() || st.peer.IsUnspecified() || st.peer.IsMulticast() || s.Cert != "" {
				return nil, siteFault(s, "proxy", "请填写一台可信代理的 IPv4 地址")
			}
		default:
			return nil, errors.New("接入方式无效")
		}
		if len(s.IPPolicy.Allow) > 512 {
			return nil, errors.New("白名单数量超过上限")
		}
		for _, a := range s.IPPolicy.Allow {
			n, err := Network(a.IP, st.peer)
			if err != nil {
				return nil, err
			}
			st.allow = append(st.allow, n)
		}
		a := s.IPPolicy.Auto
		if a.Enabled && (!slices.Contains([]string{"1", "5", "10", "30", "60"}, a.Span) || !slices.Contains(Durations, a.Minutes) || a.Hits < 1 || a.Hits > 1000) {
			return nil, errors.New("自动封禁参数无效")
		}
		for name, c := range s.Extras {
			if c.Mode == "off" {
				continue
			}
			if name != "cc" || !slices.Contains([]string{"ip", "path", "client"}, c.Dimension) || !policy.ValidPath(c.Path) || c.Count < 1 || c.Count > 100000 || c.Secs < 1 || c.Secs > 3600 || c.Mode != "block" && c.Mode != "observe" {
				return nil, errors.New("请检查高频访问防护（CC）的模式、路径、统计时间和次数上限")
			}
		}
		seen := map[string]bool{}
		for _, id := range s.Builtin {
			if seen[id] || !slices.Contains(domain.Catalog, id) {
				return nil, errors.New("内置规则编号重复或无效")
			}
			seen[id] = true
		}
		if s.Builtin == nil || s.Routes == nil || s.IPPolicy.Allow == nil {
			return nil, errors.New("请提供本站的内置规则、路径设置和 IP 白名单")
		}
		for i, r := range append([]domain.Route{{Limit: s.Limit, Methods: s.Methods}}, s.Routes...) {
			if i != 0 && !policy.ValidPath(r.Path) || st.routes[r.Path] != nil || r.Limit < 1 || r.Limit > s.Limit || len(r.Methods) == 0 {
				return nil, errors.New("请检查请求路径是否重复、格式是否正确，以及请求体大小和请求方法是否有效")
			}
			for j, m := range r.Methods {
				if !slices.Contains(policy.Methods, m) || slices.Contains(r.Methods[:j], m) {
					return nil, errors.New("不支持或重复的请求方法")
				}
			}
			k := domain.Hash([]any{r.Methods, s.Builtin})
			if x.Engines[k] == nil {
				if len(x.Engines) >= 32 {
					return nil, errors.New("规则组合数量已达上限，请减少不同的规则和请求方法组合")
				}
				e, err := coraza.New(r.Methods, s.Builtin)
				if err != nil {
					return nil, err
				}
				x.Engines[k] = e
			}
			hash := st.hash
			if i > 0 {
				hash = domain.Hash([]any{s, r})
			}
			st.routes[r.Path] = &route{Route: r, inspect: x.Engines[k], hash: hash}
		}
	}
	planIDs := map[string]bool{}
	ruleIDs := map[string]bool{}
	for _, p := range doc.Plans {
		if planIDs[p.ID] || !policy.Key.MatchString(p.ID) || strings.TrimSpace(p.Name) == "" || len(p.Name) > 256 || len(p.Rules) > 200 || len(p.Bind) > len(doc.Sites) {
			return nil, errors.New("自定义策略名称、编号或数量无效")
		}
		planIDs[p.ID] = true
		for i, id := range p.Bind {
			if byID[id] == nil || slices.Contains(p.Bind[:i], id) || p.Local != "" && id != p.Local {
				return nil, errors.New("站点分配无效")
			}
		}
		for _, r := range p.Rules {
			if ruleIDs[r.ID] || !strings.HasPrefix(r.ID, "U") || len(ruleIDs) >= 1000 {
				return nil, errors.New("自定义规则编号无效、重复或超限")
			}
			ruleIDs[r.ID] = true
			m, err := policy.Compile(r)
			if err != nil {
				return nil, err
			}
			if !r.Enabled || !p.Enabled {
				continue
			}
			for _, id := range p.Bind {
				if slices.Contains(p.Paused, id) {
					continue
				}
				byID[id].match = append(byID[id].match, m)
			}
		}
	}
	for _, s := range x.Sites {
		// The existing proxy owns the upstream. A Docker association names an app for
		// pause/resume, never an address for this process to contact.
		if s.Plugin() && !s.Docker {
			if s.Origin != "" {
				return nil, siteFault(s.Site, "origin", "插件模式由现有代理负责转发，请留空转发目标。")
			}
			continue
		}
		u, err := url.Parse(s.Origin)
		if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" && u.Path != "/" || u.Hostname() == "" || x.Sites[strings.ToLower(u.Hostname())] != nil {
			return nil, siteFault(s.Site, "origin", "转发目标地址格式有误或指向已接入的站点。请填写独立的后端服务地址。")
		}
		if s.Docker {
			if !o.Docker {
				return nil, siteFault(s.Site, "origin", "请在轻盾 Docker 部署中使用服务名，或改用后端 IP 地址。")
			}
			s.service = s.DockerService()
			if !validService(s.service) {
				return nil, siteFault(s.Site, "origin", "请填写 Docker 服务名和容器端口，例如 http://orders-api:8080。")
			}
		}
		port := u.Port()
		if port == "" {
			port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
		}
		p, _ := strconv.Atoi(port)
		if p < 1 || p > 65535 || p == o.Admin {
			return nil, siteFault(s.Site, "origin", "转发目标端口必须在 1 至 65535 之间，且不能使用控制台端口。")
		}
		if s.Plugin() {
			continue
		}
		dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
			var ips []netip.Addr
			var err error
			if s.Docker {
				ips, err = serviceIPs(ctx, s.service)
			} else {
				ips, err = net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
			}
			if err != nil {
				return nil, err
			}
			var last error = errors.New("无法连接后端服务")
			for _, addr := range ips {
				ip := addr.Unmap()
				if p == o.Proxy || p == o.HTTPS {
					if ip.IsLoopback() {
						return nil, errors.New("转发目标不能指向 WAF 自己的接收端口")
					}
					locals, err := net.InterfaceAddrs()
					if err != nil {
						return nil, err
					}
					for _, local := range locals {
						if prefix, e := netip.ParsePrefix(local.String()); e == nil && prefix.Addr().Unmap() == ip {
							return nil, errors.New("转发目标不能指向 WAF 自己的接收端口")
						}
					}
				}
				if ip.Zone() != "" || !ip.IsGlobalUnicast() && !ip.IsLoopback() || ip.String() == "100.100.100.200" || ip.String() == "168.63.129.16" || ip.String() == "fd00:ec2::254" || ip.IsLinkLocalUnicast() {
					return nil, errors.New("不支持该转发目标地址")
				}
				if !s.Docker && (ip.IsPrivate() || ip.IsLoopback()) && u.Hostname() != ip.String() && u.Hostname() != "localhost" {
					return nil, errors.New("内网后端服务请填写具体 IP")
				}
				conn, e := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
				if e == nil {
					return conn, nil
				}
				last = e
			}
			return nil, last
		}
		s.probe = func(parent context.Context) error {
			ctx, cancel := context.WithTimeout(parent, 3*time.Second)
			conn, err := dial(ctx, "tcp", "")
			cancel()
			if err != nil {
				if s.Docker {
					return siteFault(s.Site, "origin", fmt.Sprintf("无法连接 Docker 应用 %s。请检查服务名、容器内部端口，以及轻盾和应用是否加入同一 Docker 网络。", u.Host))
				}
				return siteFault(s.Site, "origin", fmt.Sprintf("站点 %s 无法连接转发目标 %s，请确认后端服务已启动，地址和端口正确。", s.Host, u.Host))
			}
			defer conn.Close()
			if u.Scheme == "https" {
				t := tls.Client(conn, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12})
				ctx, cancel := context.WithTimeout(parent, 4*time.Second)
				defer cancel()
				if t.HandshakeContext(ctx) != nil {
					return siteFault(s.Site, "origin", "转发目标的 HTTPS 证书验证失败，请检查后端协议、证书链和域名。")
				}
			}
			return nil
		}
		if skipProbe == nil || !skipProbe(s.Site) {
			if err := s.probe(context.Background()); err != nil {
				return nil, err
			}
		}
		tr := &http.Transport{DialContext: dial, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 15 * time.Second, MaxIdleConnsPerHost: 32, IdleConnTimeout: 60 * time.Second, DisableCompression: true}
		s.proxy = &httputil.ReverseProxy{Transport: tr, Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = u.Scheme
			pr.Out.URL.Host = u.Host
			pr.Out.Host = pr.In.Host
			pr.Out.URL.RawQuery = pr.In.URL.RawQuery
			pr.Out.Header.Set("X-Forwarded-For", pr.In.Header.Get("X-Forwarded-For"))
			pr.Out.Header.Set("X-Forwarded-Proto", pr.In.Header.Get("X-Forwarded-Proto"))
			pr.Out.Header.Set("X-Forwarded-Host", pr.In.Host)
		}}
	}
	done = true
	return x, nil
}

// LastInspection is scoped to the running revision. Readiness probes do not count.
func (g *Gateway) LastInspection(host string) int64 {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.current != nil {
		if s := g.current.snap.Sites[host]; s != nil {
			return s.lastInspection.Load()
		}
	}
	return 0
}

func (g *Gateway) CurrentSite(host string) *Site {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.current.snap.Sites[host]
}
