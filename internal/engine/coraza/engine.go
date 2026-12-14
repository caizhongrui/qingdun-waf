// Package coraza runs only the pinned, embedded request rules.
package coraza

import (
	"fmt"
	conf "github.com/corazawaf/coraza-coreruleset/coraza/v3"
	lts "github.com/corazawaf/coraza-coreruleset/lts/v4"
	crz "github.com/corazawaf/coraza/v3"
	"github.com/corazawaf/coraza/v3/types/variables"
	"io/fs"
	"net/http"
	"net/netip"
	"qingdun/internal/domain"
	"slices"
	"strconv"
	"strings"
)

type Engine struct {
	w       crz.WAF
	allowed map[int]bool
}

func New(methods, ids []string) (*Engine, error) { return build(methods, ids, "") }
func WithField(methods, ids []string, g domain.Grant) (*Engine, error) {
	if !domain.Excludable(g.Rule) || !slices.Contains(ids, g.Rule) {
		return nil, fmt.Errorf("目标规则未启用或不支持例外")
	}
	target := ""
	if g.Method == "GET" && g.Media == "none" && g.Source == "query" && g.Field == "q" {
		target = "q"
	}
	if g.Method == "POST" && g.Media == "application/json" && g.Source == "json" && g.Field == "body" {
		target = "json.body"
	}
	if target == "" {
		return nil, fmt.Errorf("字段未登记")
	}
	return build(methods, ids, fmt.Sprintf(`SecAction "id:10002,phase:1,pass,nolog,ctl:ruleRemoveTargetById=%s;ARGS:%s"`, g.Rule, target))
}
func build(methods, ids []string, extra string) (*Engine, error) {
	base, err := fs.ReadFile(conf.FS, "@coraza.conf-recommended")
	if err != nil {
		return nil, err
	}
	for _, m := range methods {
		if !slices.Contains([]string{"GET", "HEAD", "POST", "OPTIONS", "PUT", "PATCH", "DELETE"}, m) {
			return nil, fmt.Errorf("不支持的请求方法")
		}
	}
	pre := fmt.Sprintf(`SecAction "id:10001,phase:1,pass,nolog,setvar:'tx.allowed_methods=%s',setvar:'tx.allowed_http_versions=HTTP/1.1 HTTP/2.0'"`, strings.Join(methods, " "))
	cfg := []string{strings.ReplaceAll(string(base), "SecDataDir /tmp/", ""), "SecRuleEngine On", "SecResponseBodyAccess Off", "SecAuditEngine Off", "Include @crs-setup-lts.conf.example", pre, extra, "Include @owasp_crs_lts/*.conf"}
	allow := map[int]bool{}
	for _, id := range domain.Catalog {
		if !slices.Contains(ids, id) {
			cfg = append(cfg, "SecRuleRemoveById "+id)
		} else {
			n, _ := strconv.Atoi(id)
			allow[n] = true
		}
	}
	w, err := crz.NewWAF(crz.NewWAFConfig().WithRootFS(lts.FS).WithDirectives(strings.Join(cfg, "\n")))
	if err != nil {
		return nil, fmt.Errorf("规则包无法编译 %w", err)
	}
	return &Engine{w, allow}, nil
}

// The caller treats a nonzero return as a hard failure, even in observe mode.
func (e *Engine) Inspect(r *http.Request, ip netip.Addr, host string, b []byte, d *domain.Event) (status int) {
	d.Stage = "headers"
	d.Coverage = "partial"
	defer func() {
		if recover() != nil {
			status = 503
		}
	}()
	tx := e.w.NewTransaction()
	defer tx.Close()
	defer tx.ProcessLogging()
	tx.ProcessConnection(ip.String(), 0, "127.0.0.1", 443)
	tx.ProcessURI(r.URL.RequestURI(), r.Method, r.Proto)
	tx.SetServerName(host)
	tx.AddRequestHeader("Host", r.Host)
	for k, vs := range r.Header {
		for _, v := range vs {
			tx.AddRequestHeader(k, v)
		}
	}
	if it := tx.ProcessRequestHeaders(); it != nil {
		if it.Status == 400 || it.Status == 413 {
			return it.Status
		}
		return 503
	}
	d.Stage = "body"
	if len(b) > 0 {
		if !tx.IsRequestBodyAccessible() {
			return 503
		}
		it, n, err := tx.WriteRequestBody(b)
		if it != nil && it.Status == 413 {
			return 413
		}
		if err != nil || it != nil || n != len(b) {
			return 503
		}
	}
	it, err := tx.ProcessRequestBody()
	if err != nil {
		return 503
	}
	if it != nil {
		d.Interrupt = it.RuleID
		if it.RuleID == 200002 && it.Status == 400 {
			return 400
		}
		if it.RuleID != 949110 || it.Status != 403 {
			return 503
		}
	}
	d.Stage = "evaluation"
	for _, m := range tx.MatchedRules() {
		id := m.Rule().ID()
		if id == 949110 {
			for _, v := range m.MatchedDatas() {
				if strings.EqualFold(v.Key(), "blocking_inbound_anomaly_score") {
					if n, err := strconv.Atoi(v.Value()); err == nil && n >= 0 {
						d.Score = &n
					}
				}
			}
		}
		if e.allowed[id] {
			f := domain.Finding{Code: "crs", Rule: strconv.Itoa(id), Phase: int(m.Rule().Phase())}
			if d.Route != "default" && domain.Excludable(f.Rule) {
				for _, data := range m.MatchedDatas() {
					if data.Variable() != variables.Args {
						continue
					}
					if d.Method == "POST" && d.Media == "application/json" && data.Key() == "json.body" && r.URL.RawQuery == "" {
						f.Field = "body"
						f.Source = "json"
					}
					if d.Method == "GET" && d.Media == "none" && data.Key() == "q" {
						f.Field = "q"
						f.Source = "query"
					}
				}
			}
			d.Findings = append(d.Findings, f)
		}
	}
	d.Advice = "allow"
	if it != nil {
		d.Advice = "deny"
	}
	d.Coverage = "complete"
	return 0
}

func (e *Engine) Close() {
	if c, ok := e.w.(interface{ Close() error }); ok {
		_ = c.Close()
	}
}
