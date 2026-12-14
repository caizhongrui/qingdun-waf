package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

const (
	checkOnly     = "_check"
	rawPluginPath = "/_qingdun/v1/inspect"
	pluginHost    = "qingdun-detector.invalid"
	pluginPath    = "/_qingdun/v1/check"
)

// The envelope carries a copy only. The web server owns the original request.
// []byte decodes the base64 body without interpreting it as Unicode.
type pluginRequest struct {
	Method, URI, IP, Scheme, Protocol string
	Headers                           [][2]string
	Body                              []byte
}

func (g *Gateway) checkProxy(x *Snapshot, w http.ResponseWriter, envelope *http.Request) {
	host := strings.ToLower(envelope.Header.Get("X-Qingdun-Site"))
	site := x.Sites[host]
	addr, err := netip.ParseAddrPort(envelope.RemoteAddr)
	if site == nil || site.Listener() != "proxy" || err != nil || addr.Addr().Unmap() != site.peer {
		http.Error(w, "Untrusted plugin", 403)
		return
	}
	// A fast, payload-free probe lets the plugin distinguish one slow
	// inspection from an unavailable process. It never contacts the app.
	if envelope.Method == http.MethodHead {
		w.Header().Set("X-Qingdun-Decision", "ready")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if envelope.Method != "POST" || (envelope.URL.Path == pluginPath && envelope.Header.Get("Content-Type") != "application/json") {
		http.Error(w, "Invalid envelope", 400)
		return
	}
	// Bound memory before base64 decoding. The gateway applies per-site limits
	// again to the decoded body. Busy detectors never issue a deny decision.
	select {
	case g.copies <- struct{}{}:
		defer func() { <-g.copies }()
	default:
		http.Error(w, "Busy", 503)
		return
	}
	if envelope.URL.Path == rawPluginPath {
		g.inspectCopy(x, w, envelope, host)
		return
	}
	var sample pluginRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, envelope.Body, 2<<20))
	if dec.Decode(&sample) != nil || dec.Decode(new(any)) != io.EOF || sample.Method == "" || sample.Protocol == "" || len(sample.Headers) > 512 {
		http.Error(w, "Invalid envelope", 400)
		return
	}
	uri, err := url.ParseRequestURI(sample.URI)
	if err != nil {
		// Keep malformed client paths in the normal input validation path.
		uri = &url.URL{}
	}
	r := (&http.Request{
		Host: host, Method: sample.Method, URL: uri, RequestURI: sample.URI, Proto: sample.Protocol,
		RemoteAddr: envelope.RemoteAddr, Header: make(http.Header),
		ContentLength: int64(len(sample.Body)), Body: io.NopCloser(bytes.NewReader(sample.Body)),
	}).WithContext(envelope.Context())
	for _, h := range sample.Headers {
		switch strings.ToLower(h[0]) {
		case "host", "content-length", "transfer-encoding", "x-forwarded-for", "x-forwarded-proto":
			continue
		}
		r.Header.Add(h[0], h[1])
	}
	if len(sample.Body) > 0 {
		r.Header.Set("Content-Length", strconv.Itoa(len(sample.Body)))
	}
	r.Header.Set("X-Forwarded-For", sample.IP)
	r.Header.Set("X-Forwarded-Proto", sample.Scheme)
	g.serve(x, checkOnly, w, r)
}

// Proxies that can clone an HTTP request send its unmodified body directly.
// Metadata is assigned by the trusted adapter, never by a forwarding client.
func (g *Gateway) inspectCopy(x *Snapshot, w http.ResponseWriter, in *http.Request, host string) {
	h := in.Header
	for _, key := range []string{"Site", "Method", "Uri", "Ip", "Scheme"} {
		vals := h.Values("X-Qingdun-" + key)
		if len(vals) != 1 || vals[0] == "" {
			http.Error(w, "Invalid proxy metadata", 400)
			return
		}
	}
	r := in.Clone(in.Context())
	r.Host = host
	r.Method = h.Get("X-Qingdun-Method")
	r.RequestURI = h.Get("X-Qingdun-Uri")
	if protocol := h.Get("X-Qingdun-Protocol"); protocol != "" {
		r.Proto = protocol
	}
	uri, err := url.ParseRequestURI(r.RequestURI)
	if err != nil {
		uri = &url.URL{}
	}
	r.URL = uri
	for k := range r.Header {
		if strings.HasPrefix(strings.ToLower(k), "x-qingdun-") {
			r.Header.Del(k)
		}
	}
	r.Header.Set("X-Forwarded-For", h.Get("X-Qingdun-Ip"))
	r.Header.Set("X-Forwarded-Proto", h.Get("X-Qingdun-Scheme"))
	g.serve(x, checkOnly, w, r)
}
