package gateway

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"qingdun/internal/domain"
)

// Only explicit Docker targets can use a single service label. A fresh connection
// resolves the service again, checks every answer, then dials a checked literal.
var serviceLabel = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

func validService(name string) bool {
	return name != "localhost" && serviceLabel.MatchString(name) && strings.ContainsAny(name, "abcdefghijklmnopqrstuvwxyz")
}

var dockerDNS = &net.Resolver{
	PreferGo: true,
	Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.11:53")
	},
}

func serviceIPs(ctx context.Context, name string) ([]netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ips, err := dockerDNS.LookupNetIP(ctx, "ip", name+".")
	if err != nil {
		return nil, err
	}
	locals, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	var networks []netip.Prefix
	for _, address := range locals {
		if subnet, e := netip.ParsePrefix(address.String()); e == nil && subnet.Addr().IsPrivate() {
			networks = append(networks, subnet)
		}
	}
	if !validServiceIPs(ips, networks) {
		return nil, errors.New("Docker 服务未解析到共享网络中的应用地址")
	}
	return ips, nil
}

func validServiceIPs(ips []netip.Addr, networks []netip.Prefix) bool {
	for _, addr := range ips {
		ip := addr.Unmap()
		if !ip.IsPrivate() || ip.Zone() != "" || ip.String() == "fd00:ec2::254" {
			return false
		}
		shared := false
		for _, network := range networks {
			if ip == network.Addr() {
				return false
			}
			if network.Contains(ip) && ip != network.Masked().Addr() {
				shared = true
			}
		}
		if !shared {
			return false
		}
	}
	return len(ips) > 0
}

// The release service serializes changes and writes SQLite before exposing a
// new state. Reads on the request path never query the database.
func (g *Gateway) DockerAccess(name string) domain.DockerAccess {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.dockerAccess[name]
}

func (g *Gateway) SetDockerAccess(name string, access domain.DockerAccess) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.dockerAccess == nil {
		g.dockerAccess = make(map[string]domain.DockerAccess)
	}
	g.dockerAccess[name] = access
}

func (s *Site) CheckDockerTarget(ctx context.Context) error {
	if s.service == "" || s.probe == nil {
		return errors.New("请选择已接入的 Docker 应用")
	}
	return s.probe(ctx)
}
