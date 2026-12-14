// Package packaging builds proxy configuration from the same offline resources
// that ship in the WAF executable. No downloads or package manager are needed.
package packaging

import (
	"embed"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"qingdun/internal/domain"
	"regexp"
	"strconv"
	"strings"
)

//go:embed nginx/* openresty/* haproxy/* traefik/* envoy/*
var assets embed.FS

var hostname = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

type Connection struct {
	Site, Adapter, Detector string
}

func (c Connection) Files() (map[string]string, error) {
	if !(domain.Site{Entry: c.Adapter}).Plugin() || !hostname.MatchString(c.Site) || len(c.Site) > 253 || c.Site == "qingdun-detector.invalid" {
		return nil, errors.New("请选择支持的代理并指定完整的站点域名")
	}
	addr, err := netip.ParseAddrPort(c.Detector)
	if err != nil || !addr.Addr().Is4() || addr.Port() == 0 || addr.Addr().IsUnspecified() || addr.Addr().IsMulticast() {
		return nil, errors.New("请使用检测服务的 IPv4 地址和端口")
	}
	sub := strings.NewReplacer("__SITE__", c.Site, "__DETECTOR__", c.Detector, "__ADDRESS__", addr.Addr().String(), "__PORT__", strconv.Itoa(int(addr.Port())), "__LABEL__", strings.ReplaceAll(c.Site, ".", "-"))
	files := map[string]string{}
	entries, err := assets.ReadDir(c.Adapter)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		name := e.Name()
		b, err := assets.ReadFile(c.Adapter + "/" + name)
		if err != nil {
			return nil, err
		}
		data := sub.Replace(string(b))
		if name == "middleware.go.tmpl" {
			name = "plugins-local/src/local/qingdun/middleware.go"
		}
		files[name] = data
	}
	switch c.Adapter {
	case "nginx":
		files["access.conf"] = "set $qingdun_site " + c.Site + ";\n" + strings.ReplaceAll(files["access.conf"], "127.0.0.1:9080", c.Detector)
	case "traefik":
		files["plugins-local/src/local/qingdun/.traefik.yml"] = "displayName: Qingdun\ntype: middleware\nimport: local/qingdun\nsummary: Local WAF check\ntestData:\n  site: " + c.Site + "\n"
	}
	return files, nil
}

// Export never merges files with an existing directory or follows old symlinks.
func (c Connection) Export(dir string) error {
	files, err := c.Files()
	if err != nil {
		return err
	}
	if err = os.Mkdir(dir, 0755); err != nil {
		return fmt.Errorf("请指定新的输出目录，原文件不会被覆盖。%w", err)
	}
	for name, s := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err = os.WriteFile(path, []byte(s), 0644); err != nil {
			return err
		}
	}
	return nil
}
