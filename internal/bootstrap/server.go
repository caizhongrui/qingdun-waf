package bootstrap

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"github.com/gofrs/flock"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"qingdun/internal/app/release"
	"qingdun/internal/domain"
	"qingdun/internal/gateway"
	"qingdun/internal/storage/sqlite"
	"qingdun/internal/telemetry"
	"strconv"
	"strings"
	"time"
)

func Client(dir, verb string) error {
	reply, err := localReply(dir, verb)
	if err == nil {
		fmt.Print(string(reply))
	}
	return err
}
func localReply(dir, verb string) ([]byte, error) {
	c, err := connect(dir)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(120 * time.Second))
	if _, err = c.Write([]byte(verb + "\n")); err != nil {
		return nil, err
	}
	reply, err := io.ReadAll(io.LimitReader(c, 4<<20))
	if err != nil || len(reply) == 0 {
		return nil, errors.New("本机服务没有响应")
	}
	if strings.HasPrefix(string(reply), "ERROR ") {
		return nil, errors.New(string(reply))
	}
	return reply, nil
}
func Run(ctx context.Context, dir string, o domain.Options, console bool, ready func()) error {
	if net.ParseIP(o.Bind) == nil || o.Admin < 1 || o.Admin > 65535 || o.Proxy < 1 || o.Proxy > 65535 || o.HTTPS < 1 || o.HTTPS > 65535 || o.Admin == o.HTTPS || o.Admin == o.Proxy || o.Proxy == o.HTTPS {
		return errors.New("请指定有效的业务监听 IP 和三个独立端口")
	}
	if o.AdminBind != "" && net.ParseIP(o.AdminBind) == nil {
		return errors.New("请用 -admin-bind 指定控制台监听 IP")
	}
	if o.AdminHost != "" && !validAdminName(o.AdminHost) {
		return errors.New("请用 -admin-host 指定控制台域名，不含协议、端口或路径")
	}
	var tlsConfig *tls.Config
	if o.AdminCert != "" || o.AdminKey != "" {
		if o.AdminCert == "" || o.AdminKey == "" {
			return errors.New("请同时指定 -admin-cert 和 -admin-key")
		}
		cert, err := tls.LoadX509KeyPair(o.AdminCert, o.AdminKey)
		if err != nil {
			return fmt.Errorf("读取控制台 HTTPS 证书或私钥失败 %w", err)
		}
		tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := secureDir(dir); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(dir, "waf.lock"))
	held, err := lock.TryLock()
	if err != nil || !held {
		return errors.New("数据目录已被另一实例占用或权限不足")
	}
	defer lock.Unlock()
	db, err := sqlite.Open(dir)
	if err != nil {
		return err
	}
	defer db.Close()
	bans, err := db.Bans()
	if err != nil {
		return err
	}
	rec := telemetry.New(db)
	defer rec.Close()
	gw := gateway.New(gateway.NewLimits(db, bans), rec)
	srv := release.New(db, gw, o)
	defer srv.Bindings.Close()
	if err = srv.Recover(); err != nil {
		return fmt.Errorf("恢复目标配置失败 %w", err)
	}
	a, err := NewAdmin(srv, rec)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(o.AdminBind, strconv.Itoa(o.Admin)))
	if err != nil {
		return fmt.Errorf("控制台端口无法监听 %w", err)
	}
	defer ln.Close()
	if tlsConfig != nil {
		ln = tls.NewListener(ln, tlsConfig)
	}
	ipc, err := listen(dir)
	if err != nil {
		return err
	}
	defer ipc.Close()
	admin := &http.Server{Handler: a, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	webDone := make(chan error, 1)
	go func() { webDone <- admin.Serve(ln) }()
	defer func() {
		deadline, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := admin.Shutdown(deadline); err != nil {
			_ = admin.Close()
		}
	}()
	if console {
		fmt.Print(a.Issue())
	}
	ready()
	done := make(chan error, 1)
	go func() {
		for {
			c, err := ipc.Accept()
			if err != nil {
				done <- err
				return
			}
			c.SetDeadline(time.Now().Add(3 * time.Second))
			raw, err := bufio.NewReader(io.LimitReader(c, 4<<20)).ReadString('\n')
			if err != nil {
				c.Close()
				continue
			}
			c.SetDeadline(time.Now().Add(120 * time.Second))
			switch strings.TrimSpace(raw) {
			case "panel-link":
				a.attachPanel(c)
				continue
			case "docker-link":
				if o.Docker {
					a.attachDocker(c)
					continue
				}
				io.WriteString(c, "ERROR 此模式仅供轻盾容器使用")
			case "console-local":
				if e := a.allowLocal(); e != nil {
					io.WriteString(c, "ERROR "+e.Error())
					break
				}
				fallthrough
			case "console":
				io.WriteString(c, a.Issue())
			default:
				msg, err := a.command(raw)
				if err != nil {
					msg = "ERROR " + err.Error()
				}
				io.WriteString(c, msg)
			}
			c.Close()
		}
	}()
	select {
	case <-ctx.Done():
	case err = <-webDone:
	case err = <-done:
		return err
	}
	ipc.Close()
	<-done
	return err
}
