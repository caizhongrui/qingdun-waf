package connect

import (
	"errors"
	"strings"
	"testing"
)

func TestDockerSharedNetwork(t *testing.T) {
	h := DockerHost{WAF: strings.Repeat("f", 64)}
	var proxy, waf dockerInfo
	proxy.NetworkSettings.Networks = map[string]dockerNetwork{"front": {NetworkID: "one", IPAddress: "172.20.0.5"}}
	waf.NetworkSettings.Networks = map[string]dockerNetwork{"front": {NetworkID: "two", IPAddress: "172.21.0.2"}}
	if _, _, err := h.network(proxy, waf); !errors.Is(err, networkMissing) {
		t.Fatal("name collision", err)
	}
	waf.NetworkSettings.Networks["joined"] = dockerNetwork{NetworkID: "one", IPAddress: "172.20.0.6"}
	peer, address, err := h.network(proxy, waf)
	if err != nil || peer != "172.20.0.5" || address != "172.20.0.6" {
		t.Fatal(peer, address, err)
	}
	proxy.NetworkSettings.Networks["back"] = dockerNetwork{NetworkID: "two", IPAddress: "172.21.0.7"}
	if _, _, err := h.network(proxy, waf); err == nil || errors.Is(err, networkMissing) {
		t.Fatal("ambiguous routes")
	}
	proxy.HostConfig.NetworkMode = "none"
	if _, _, err := h.network(proxy, waf); err == nil {
		t.Fatal("isolated")
	}
}

func TestDockerMountOrder(t *testing.T) {
	h := DockerHost{Port: 9080}
	nginx := dockerMount{Destination: "/etc/nginx", Type: "bind", RW: true}
	other := dockerMount{Destination: "/var/cache/apt/archives", Type: "volume", RW: true}
	stamp := func(mounts ...dockerMount) string {
		return h.snapshot(dockerInfo{Mounts: mounts}, DockerChoice{}, "172.20.0.5")
	}
	a := stamp(nginx, other)
	if a != stamp(other, nginx) {
		t.Fatal("the same mount list in a different order invalidated confirmation")
	}
	nginx.RW = false
	if a == stamp(nginx, other) {
		t.Fatal("changed mount permission")
	}
}

func TestDockerInvalidRequest(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	id := strings.Repeat("a", 64)
	h := DockerHost{WAF: strings.Repeat("f", 64)}
	for _, q := range []DockerRequest{
		{Container: "nginx", Site: "app.example.test", Proxy: "127.0.0.1"},
		{Container: id, Site: "app.example.test", Proxy: "127.0.0.1", Install: true},
		{Container: id, Site: "../app", Proxy: "127.0.0.1"},
		{Container: id, Site: "app.example.test", Proxy: "0.0.0.0"},
		{Container: id, Join: "bridge"},
		{Container: id, Join: id, Install: true},
		{Install: true},
	} {
		if _, err := h.Run(t.Context(), q); err == nil || strings.Contains(err.Error(), "Docker 客户端") {
			t.Fatal(q, err)
		}
	}
	for _, image := range []string{"nginx:1.30.8", "docker.io/library/nginx:alpine", "nginx@sha256:" + id} {
		if !approvedImage.MatchString(image) {
			t.Fatal(image)
		}
	}
	for _, image := range []string{"nginx-custom", "private/nginx:latest", "example.com/library/nginx"} {
		if approvedImage.MatchString(image) {
			t.Fatal(image)
		}
	}
}
