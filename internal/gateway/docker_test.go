package gateway

import (
	"net/netip"
	"strings"
	"testing"
)

func TestDockerServiceLabel(t *testing.T) {
	for _, name := range []string{"app", "api-v2", "shop_api", "v3", "2nd"} {
		if !validService(name) {
			t.Errorf("rejected service %q", name)
		}
	}
	for _, name := range []string{"", "123", "localhost", "127.0.0.1", "::1", "app.other", "-api", "foo:80", "a/b", "a b", strings.Repeat("x", 64)} {
		if validService(name) {
			t.Errorf("accepted invalid service %q", name)
		}
	}
}

func TestDockerServiceAddresses(t *testing.T) {
	networks := []netip.Prefix{netip.MustParsePrefix("172.25.0.3/16"), netip.MustParsePrefix("fd01:abcd::3/64")}
	backend := netip.MustParseAddr("172.25.0.8")
	if !validServiceIPs([]netip.Addr{backend, netip.MustParseAddr("fd01:abcd::10")}, networks) {
		t.Fatal("rejected shared private networks")
	}
	if validServiceIPs(nil, networks) || validServiceIPs([]netip.Addr{backend}, nil) {
		t.Fatal("accepted missing answers or interfaces")
	}
	for _, s := range []string{"172.25.0.3", "172.25.0.0", "fd01:abcd::3", "127.0.0.1", "169.254.169.254", "::1", "fd00:ec2::254", "192.0.2.10", "10.0.0.2", "172.26.0.1", "ff02::1"} {
		if validServiceIPs([]netip.Addr{backend, netip.MustParseAddr(s)}, networks) {
			t.Errorf("accepted mixed answers with %s", s)
		}
	}
}
