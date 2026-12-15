package prototype

import (
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestLoginCommands(t *testing.T) {
	host := "./waf console"
	if runtime.GOOS == "windows" {
		host = `.\waf.exe console`
	}
	for _, tc := range []struct {
		docker, password      bool
		mode, method, command string
	}{
		{false, false, "off", "off", host},
		{false, true, "off", "on", host},
		{true, false, "on", "off", "docker exec -it qingdun-docker-waf-1 waf console"},
		{true, true, "on", "on", "docker exec -it qingdun-docker-waf-1 waf console"},
	} {
		w := httptest.NewRecorder()
		Page(w, false, tc.password, tc.docker)
		body := strings.ReplaceAll(w.Body.String(), "<span>qingdun-docker-waf-1</span>", "qingdun-docker-waf-1")
		for _, want := range []string{
			`data-password="` + tc.method + `"`,
			`data-docker="` + tc.mode + `"`,
			`<code id="command">` + tc.command + `</code>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("Docker=%t password=%t missing %s", tc.docker, tc.password, want)
			}
		}
		if strings.Contains(body, "docker compose exec") {
			t.Error("Login command must not require a Compose working directory")
		}
	}
}
