package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"qingdun/internal/domain"
	"strings"
	"sync"
	"time"
)

type Bindings struct {
	g      *Gateway
	opts   domain.Options
	active map[string]*http.Server
	wg     sync.WaitGroup
}

func (g *Gateway) Bindings(o domain.Options) *Bindings {
	return &Bindings{g: g, opts: o, active: map[string]*http.Server{}}
}
func (b *Bindings) Prepare(x *Snapshot) (func(bool), error) {
	sockets := map[string]net.Listener{}
	wanted := map[string]bool{}
	abort := func() {
		for _, sock := range sockets {
			sock.Close()
		}
	}
	for _, s := range x.Sites {
		k := s.Listener()
		wanted[k] = true
		if b.active[k] != nil || sockets[k] != nil {
			continue
		}
		addr := s.Addr(b.opts.Bind, b.opts.HTTPS, b.opts.Proxy)
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			abort()
			return nil, errors.New("无法绑定 " + addr + "，请核对监听地址、端口占用和权限")
		}
		if k == "direct" {
			ln = tls.NewListener(ln, &tls.Config{MinVersion: tls.VersionTLS12, SessionTicketsDisabled: true, NextProtos: []string{"http/1.1"}, GetCertificate: b.g.certificate})
		}
		sockets[k] = ln
	}
	return func(commit bool) {
		if !commit {
			abort()
			return
		}
		b.g.Install(x)
		for k, ln := range sockets {
			srv := &http.Server{Handler: b.g.Handler(k), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10, ErrorLog: log.New(io.Discard, "", 0)}
			b.active[k] = srv
			go func() {
				if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
					log.Print("业务监听已停止 ", k)
				}
			}()
		}
		for k, srv := range b.active {
			if !wanted[k] {
				b.retire(srv)
				delete(b.active, k)
			}
		}
	}, nil
}
func (g *Gateway) certificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.current != nil {
		if s := g.current.snap.Sites[strings.ToLower(hello.ServerName)]; s != nil && s.cert != nil && !time.Now().Before(s.cert.Leaf.NotBefore) && time.Now().Before(s.cert.Leaf.NotAfter) {
			return s.cert, nil
		}
	}
	return nil, errors.New("未知 SNI 或证书已失效")
}
func (b *Bindings) retire(s *http.Server) {
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if s.Shutdown(ctx) != nil {
			s.Close()
		}
	}()
}
func (b *Bindings) Close() {
	for _, s := range b.active {
		b.retire(s)
	}
	b.wg.Wait()
	b.g.Close()
	b.g.Limits.Close()
}
