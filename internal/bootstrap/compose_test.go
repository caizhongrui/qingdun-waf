//go:build !windows

package bootstrap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"qingdun/internal/update"
)

// Run the real console and read-only panel helper against an isolated PATH.
// Only the selected frontend can locate the container; exec must stay on Docker.
func TestComposeSelection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "unix:///var/run/docker.sock")
	t.Setenv("CONTAINER", strings.Repeat("a", 64))
	t.Setenv("WAF_VERSION", update.Version)
	const stub = `#!/bin/sh
if [ "${0##*/}" = docker ]; then
    case "$*" in
        "compose version --short") echo "$PLUGIN"; exit 0 ;;
        "exec -i $CONTAINER /usr/local/bin/waf docker-link") echo '{"Port":9080}'; exit 0 ;;
        "exec -i $CONTAINER /usr/local/bin/waf panel-link") printf '{"Port":9080,"Version":"%s","Docker":true}\n' "$WAF_VERSION"; exit 0 ;;
    esac
    [ "$1" = compose ] && [ "$EXPECTED" = plugin ] || exit 1
    shift
else
    if [ "$*" = "version --short" ]; then echo "$STANDALONE"; exit 0; fi
    [ "$EXPECTED" = standalone ] || exit 1
fi
case "$*" in
    "ps --status running -q waf"|"-p qingdun-docker -f compose.yaml ps --status running -q waf") echo "$CONTAINER" ;;
    *) exit 1 ;;
esac
`
	for _, file := range []string{"docker", "docker-compose"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(stub), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ plugin, standalone, want string }{
		{"2.40.2-desktop.1", "2.27.1", "plugin"},
		{"", "2.27.1", "standalone"},
		{"1.29.2", "v2.27.1", "standalone"},
		{"5.0.0", "", "plugin"},
		{"1.29.2", "1.29.2", ""},
		{"", "unknown", ""},
	} {
		t.Run(tc.plugin+"_"+tc.standalone, func(t *testing.T) {
			t.Setenv("PLUGIN", tc.plugin)
			t.Setenv("STANDALONE", tc.standalone)
			t.Setenv("EXPECTED", tc.want)
			for _, err := range []error{DockerConsole(t.Context()), runPanelHelper(true)} {
				if tc.want == "" {
					if err == nil || !strings.Contains(err.Error(), "Compose v2") {
						t.Fatalf("missing version error: %v", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	t.Setenv("DOCKER_HOST", "tcp://remote.invalid:2375")
	t.Setenv("STANDALONE", "2.27.1")
	if err := DockerConsole(t.Context()); err == nil || !strings.Contains(err.Error(), "本机 Docker") {
		t.Fatalf("remote endpoint: %v", err)
	}
}
