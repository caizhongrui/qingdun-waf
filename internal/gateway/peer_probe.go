package gateway

import (
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"

	"qingdun/internal/domain"
)

// One measurement is active per release lock. Only the trusted launcher
// receives the nonce. The browser never supplies an address or a probe token.
type peerProbe struct {
	nonce string
	seen  chan string
}

func (p *peerProbe) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	ip := remote.Addr().Unmap()
	if err != nil || !ip.Is4() || ip.IsUnspecified() || ip.IsMulticast() || r.Method != http.MethodHead ||
		r.Host != pluginHost || r.URL.Path != pluginPath || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Qingdun-Probe")), []byte(p.nonce)) != 1 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	select {
	case p.seen <- ip.String():
		w.Header().Set("X-Qingdun-Decision", "ready")
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusConflict)
	}
}

// MeasurePeer uses the real detector path, including Docker NAT. Before the
// first site exists the temporary listener serves only the one-time HEAD.
// Caller holds Service.Mu so a deployment cannot race with the listener.
func (b *Bindings) MeasurePeer(send func(string) error) (string, error) {
	p := &peerProbe{nonce: domain.ID(), seen: make(chan string, 1)}
	if b.active["proxy"] == nil {
		bind := b.opts.Bind
		if !b.opts.Docker {
			bind = "127.0.0.1"
		}
		addr := (domain.Site{Entry: "proxy"}).Addr(bind, 0, b.opts.Proxy)
		ln, err := net.Listen("tcp4", addr)
		if err != nil {
			return "", errors.New("检测端口已被占用，无法验证代理来源。")
		}
		srv := &http.Server{Handler: p, ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second, MaxHeaderBytes: 8192}
		srv.SetKeepAlivesEnabled(false)
		defer ln.Close()
		defer srv.Close()
		go srv.Serve(ln)
	} else {
		b.g.measuring.Store(p)
		defer b.g.measuring.Store(nil)
	}
	if err := send(p.nonce); err != nil {
		return "", err
	}
	select {
	case address := <-p.seen:
		return address, nil
	default:
		return "", errors.New("未收到本次宿主机探测，未修改可信代理。")
	}
}
