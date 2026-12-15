package gateway

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"qingdun/internal/domain"
	"qingdun/internal/policy"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Recorder interface{ Record(domain.Event) }
type lease struct {
	snap *Snapshot
	refs sync.WaitGroup
}
type Gateway struct {
	mu           sync.RWMutex
	current      *lease
	dockerAccess map[string]domain.DockerAccess
	Limits       *Limits
	Record       Recorder
	key          []byte
	budget       chan struct{}
	copies       chan struct{}
	drain        sync.WaitGroup
	rev          atomic.Int64
	measuring    atomic.Pointer[peerProbe]
}

func New(l *Limits, a Recorder) *Gateway {
	return &Gateway{Limits: l, Record: a, key: []byte(domain.ID()), budget: make(chan struct{}, 64), copies: make(chan struct{}, 32)}
}
func (g *Gateway) Install(x *Snapshot) {
	g.mu.Lock()
	old := g.current
	g.current = nil
	g.rev.Store(0)
	if x != nil {
		if g.Limits != nil {
			g.Limits.install(x.Sites)
		}
		g.current = &lease{snap: x}
		g.rev.Store(x.Rev)
	}
	g.mu.Unlock()
	if old != nil {
		g.drain.Add(1)
		go func() { defer g.drain.Done(); old.refs.Wait(); old.snap.Close() }()
	}
}
func (g *Gateway) Rev() int64 { return g.rev.Load() }
func (g *Gateway) Close()     { g.Install(nil); g.drain.Wait() }
func (g *Gateway) Handler(entry string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.RLock()
		l := g.current
		if l != nil {
			l.refs.Add(1)
		}
		g.mu.RUnlock()
		if l == nil {
			http.Error(w, "Unavailable", 503)
			return
		}
		defer l.refs.Done()
		if entry == "proxy" && r.Host == pluginHost && (r.URL.Path == pluginPath || r.URL.Path == rawPluginPath) {
			if r.Method == http.MethodHead && r.Header.Get("X-Qingdun-Probe") != "" {
				if p := g.measuring.Load(); p != nil {
					p.ServeHTTP(w, r)
				} else {
					w.WriteHeader(http.StatusForbidden)
				}
				return
			}
			g.checkProxy(l.snap, w, r)
			return
		}
		g.serve(l.snap, entry, w, r)
	})
}
func identity(s *Site, r *http.Request) (netip.Addr, string, int) {
	a, err := netip.ParseAddrPort(r.RemoteAddr)
	ip := a.Addr().Unmap()
	if err != nil {
		return ip, "", 403
	}
	scheme := "https"
	if s.Listener() == "proxy" {
		if ip != s.peer {
			return ip, "", 403
		}
		xf, xp := r.Header.Values("X-Forwarded-For"), r.Header.Values("X-Forwarded-Proto")
		if len(xf) != 1 || len(xp) != 1 || xp[0] != "https" && xp[0] != "http" {
			return ip, "", 400
		}
		ip, err = netip.ParseAddr(xf[0])
		if err != nil || ip.IsUnspecified() || ip.Zone() != "" || ip.IsMulticast() {
			return ip, "", 400
		}
		scheme = xp[0]
	} else if r.TLS == nil || !strings.EqualFold(r.TLS.ServerName, s.Host) {
		return ip, "", 421
	}
	for k := range r.Header {
		low := strings.ToLower(k)
		if strings.HasPrefix(low, "x-forwarded-") || slices.Contains([]string{"forwarded", "x-real-ip", "x-request-id", "x-waf-request-id", "true-client-ip", "cf-connecting-ip", "x-original-url", "x-rewrite-url"}, low) {
			r.Header.Del(k)
		}
	}
	return ip.Unmap(), scheme, 0
}
func (g *Gateway) serve(x *Snapshot, entry string, w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	d := domain.Event{ID: domain.ID(), Rev: x.Rev, Time: start.UnixMilli(), Method: r.Method, Stage: "ingress", Hard: "not_run", RateResult: "not_run", Coverage: "not_run", Advice: "none", Outcome: "local"}
	w.Header().Set("X-WAF-Request-ID", d.ID)
	defer func() { d.Duration = time.Since(start).Microseconds(); g.Record.Record(d) }()
	var site *Site
	fail := func(code int, reason string) {
		d.Sent = code
		d.Local = code
		d.Reason = reason
		switch {
		case code == 503:
			d.Action = "error"
			d.Hard = "failed"
			d.Coverage = "partial"
			if reason == "app_paused" {
				d.Coverage = "not_run"
			}
			d.Advice = "none"
		case code == 429:
			d.Action = "limit"
		case code == 403 && d.Advice == "deny":
			d.Action = "block"
		default:
			d.Action = "reject"
			d.Hard = "rejected"
		}
		if entry == checkOnly && (code < 500 || reason == "app_paused") && reason != "ingress" && reason != "unknown_site" {
			w.Header().Set("X-Qingdun-Decision", "deny")
		}
		w.Header().Set("Cache-Control", "no-store")
		if site != nil && site.Kind == "普通网站" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(code)
			title := "请求未能完成"
			if reason == "app_paused" {
				title = "应用暂时停止访问，请稍后再试"
			}
			fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><title>轻盾 WAF</title><h1>%s · %d</h1><p>请求编号 %s</p>", title, code, d.ID)
		} else {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			fmt.Fprintf(w, `{"code":"%s","requestId":"%s"}`, reason, d.ID)
		}
	}
	host := strings.ToLower(r.Host)
	if strings.Contains(host, ":") {
		h, p, err := net.SplitHostPort(host)
		port, _ := strconv.Atoi(p)
		if err != nil || port < 1 || port > 65535 {
			fail(400, "host")
			return
		}
		host = h
	}
	site = x.Sites[host]
	// During migration the same trusted proxy can test the plugin against
	// an existing proxy site's rules before retiring the old forwarding path.
	if site == nil || (site.Entry != entry && !(entry == checkOnly && site.Listener() == "proxy")) {
		fail(421, "unknown_site")
		return
	}
	d.Site = site.ID
	d.Mode = site.Mode
	if site.observe.Active(d.Time) {
		d.Mode = "observe"
		d.Grants = append(d.Grants, site.observe.ID)
	}
	d.Rate = site.Rate
	ip, scheme, code := identity(site, r)
	if code != 0 {
		fail(code, "ingress")
		return
	}
	// Only real requests with a verified client count. Includes early IP
	// denials and rate limits, which happen before rule evaluation.
	site.lastInspection.Store(start.UnixMilli())
	// Record the same verified address used for rate limiting and IP bans.
	d.SourceIP = ip.String()
	h := hmac.New(sha256.New, g.key)
	h.Write([]byte(site.ID + "/" + d.SourceIP))
	d.Client = hex.EncodeToString(h.Sum(nil)[:8])
	if site.service != "" && g.DockerAccess(site.service).Paused {
		fail(http.StatusServiceUnavailable, "app_paused")
		return
	}
	if !slices.Contains(policy.Methods, r.Method) {
		d.Method = "OTHER"
		if entry == checkOnly {
			fail(405, "method")
		} else {
			fail(501, "method")
		}
		return
	}
	path := r.URL.Path
	if r.URL.IsAbs() || r.URL.Host != "" || r.URL.RawPath != "" || strings.ContainsAny(path, "\\%#;\x00") || !strings.HasPrefix(path, "/") || strings.Contains(path, "//") || slices.Contains(strings.Split(path, "/"), "..") || slices.Contains(strings.Split(path, "/"), ".") || len(path) > 8192 {
		fail(400, "path")
		return
	}
	q, ok := validPairs(r.URL.RawQuery)
	if !ok {
		fail(400, "query")
		return
	}
	rt := site.routes[path]
	if rt == nil {
		rt = site.routes[""]
	}
	d.Route = rt.ID()
	d.Hash = rt.hash
	select {
	case g.budget <- struct{}{}:
		defer func() { <-g.budget }()
	default:
		fail(503, "capacity")
		return
	}
	select {
	case site.budget <- struct{}{}:
		defer func() { <-site.budget }()
	default:
		fail(503, "capacity")
		return
	}
	d.Stage = "rate"
	if n := g.Limits.Check(site, ip, path, r.Header.Get("X-Client-ID"), &d); n != 0 {
		if d.Reason == "" {
			d.Reason = "capacity"
		}
		fail(n, d.Reason)
		return
	}
	d.Stage = "input"
	v := policy.Input{Method: r.Method, Path: path, Query: q, Headers: r.Header.Clone()}
	v.Headers.Set("Host", r.Host)
	body, media, code := readBody(r, site, rt, &v)
	d.Body = len(body)
	d.Media = media
	if code != 0 {
		fail(code, "input")
		return
	}
	r.ContentLength = int64(len(body))
	r.TransferEncoding = nil
	r.Header.Del("Transfer-Encoding")
	if len(body) > 0 {
		r.Header.Set("Content-Length", strconv.Itoa(len(body)))
	}
	d.Hard = "passed"
	before := time.Now()
	status := rt.selectEngine(&d, v).Inspect(r, ip, site.Host, body, &d)
	if status == 0 {
		policy.Apply(site.match, v, &d)
	}
	d.Inspect = time.Since(before).Microseconds()
	if status != 0 {
		fail(status, "inspection")
		return
	}
	if r.Context().Err() != nil {
		d.Action = "cancel"
		d.Outcome = "aborted"
		d.Reason = "cancel"
		return
	}
	if d.Advice == "deny" && d.Mode == "block" {
		g.Limits.Attack(site, ip)
		fail(403, "rule_block")
		return
	}
	if entry == checkOnly {
		// Existing events schema uses nginx_allow for all check-only decisions.
		d.Action, d.Reason, d.Local, d.Sent = "forward", "nginx_allow", 204, 204
		w.Header().Set("X-Qingdun-Decision", "allow")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	d.Stage = "upstream"
	d.Action = "forward"
	d.Outcome = "aborted"
	d.Reason = "origin"
	if len(body) > 0 {
		r.Body = io.NopCloser(bytes.NewReader(body))
	} else {
		r.Body = http.NoBody
	}
	r.Header.Set("X-WAF-Request-ID", d.ID)
	r.Header.Set("X-Forwarded-For", ip.String())
	r.Header.Set("X-Forwarded-Proto", scheme)
	forward(site.proxy, w, r, &d)
}
func forward(proxy *httputil.ReverseProxy, w http.ResponseWriter, r *http.Request, d *domain.Event) {
	p := *proxy
	p.ModifyResponse = func(resp *http.Response) error {
		if resp.StatusCode == 101 {
			return fmt.Errorf("upgrade unsupported")
		}
		resp.Header.Del("X-WAF-Request-ID")
		d.Origin = resp.StatusCode
		d.Sent = resp.StatusCode
		return nil
	}
	p.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		if r.Context().Err() != nil {
			return
		}
		d.Local = 502
		d.Outcome = "bad_gateway"
		if ne, ok := err.(net.Error); ok && ne.Timeout() || err == context.DeadlineExceeded {
			d.Local = 504
			d.Outcome = "timeout"
		}
		d.Sent = d.Local
		d.Reason = d.Outcome
		http.Error(w, http.StatusText(d.Local)+" "+d.ID, d.Local)
	}
	p.ServeHTTP(w, r)
	if d.Origin != 0 {
		d.Outcome = "upstream"
	}
}
