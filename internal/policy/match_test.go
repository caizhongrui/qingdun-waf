package policy

import (
	"net/http"
	"net/url"
	"qingdun/internal/domain"
	"testing"
)

func TestPreviewMatchesRuntime(t *testing.T) {
	for _, logic := range []string{"all", "any"} {
		r := domain.Rule{ID: "U1", Name: "查询", Enabled: true, Action: "observe", Method: "GET", PathOp: "prefix", Path: "/search", Logic: logic, Condition: domain.Condition{Source: "combined"}, Conditions: []domain.Condition{
			{Source: "query", Key: "q", Op: "keywords", Value: "蓝,蓝色", Words: "all"},
			{Source: "header", Key: "X-Client", Op: "regex", Value: "^web-[0-9]{3}$", Ignore: true},
		}}
		m, err := Compile(r)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{"/search", "/search/one", "/searches"} {
			for _, q := range []string{"蓝色", "黄色"} {
				for _, h := range []string{"WEB-001", "other"} {
					v := Input{Method: "GET", Path: p, Headers: http.Header{"X-Client": {h}}, Query: url.Values{"q": {q}}}
					yes, detail := m.Match(v)
					first, second := q == "蓝色", h == "WEB-001"
					want := p != "/searches" && (first && second || logic == "any" && (first || second))
					if yes != want || m.hit(v) != want || detail[0] != first || detail[1] != second {
						t.Errorf("%s %s %s %s: preview %v, runtime %v, want %v", logic, p, q, h, yes, m.hit(v), want)
					}
				}
			}
		}
	}
}
