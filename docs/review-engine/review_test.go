// Package review contains isolated, in-memory compatibility checks only.
// Test rule IDs 10001, 10002 and 10003 have no production meaning.
package review

import (
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"testing"

	conf "github.com/corazawaf/coraza-coreruleset/coraza/v3"
	"github.com/corazawaf/coraza/v3"
	"github.com/corazawaf/coraza/v3/types"
)

const (
	// This applies only to a separate WAF instance representing an approved route.
	routeMethods = `SecAction "id:10001,phase:1,pass,nolog,setvar:'tx.allowed_methods=%s',setvar:'tx.allowed_http_versions=%s'"`
	markerRule   = `SecRule ARGS "@streq review-marker" "id:10002,phase:2,t:none,log,deny,status:403"`
	oneField     = `SecAction "id:10001,phase:1,pass,nolog,ctl:ruleRemoveTargetById=10002;ARGS:json.body"`
)

func engine(t *testing.T, mode, pre, post string) coraza.WAF {
	t.Helper()
	return reviewRules(t).engine(t, mode, pre, post)
}

func (b reviewBundle) engine(t *testing.T, mode, pre, post string) coraza.WAF {
	t.Helper()
	recommended, err := fs.ReadFile(conf.FS, "@coraza.conf-recommended")
	if err != nil {
		t.Fatal(err)
	}
	// Keep the engine request checks, omit the platform-specific data directory.
	base := strings.ReplaceAll(string(recommended), "SecDataDir /tmp/", "")
	config := strings.Join([]string{base, "SecRuleEngine " + mode, "SecResponseBodyAccess Off", "SecAuditEngine Off", b.setup, pre, b.rules, post}, "\n")
	w, err := coraza.NewWAF(coraza.NewWAFConfig().WithRootFS(b.root).WithDirectives(config))
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := w.(io.Closer); ok {
		t.Cleanup(func() {
			if err := c.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	return w
}

type result struct {
	phase       int
	status      int
	interruptID int
	blockScore  string // Captured only when the inbound blocking evaluation matches.
	matches     []int
	fields      []string
}

// All input is synthetic. No socket, proxy, service or real user data is involved.
func check(t *testing.T, w coraza.WAF, method, path, media, body string) result {
	t.Helper()
	tx := w.NewTransaction()
	defer func() {
		if err := tx.Close(); err != nil {
			t.Error(err)
		}
	}()
	tx.ProcessConnection("192.0.2.21", 11223, "192.0.2.22", 443)
	tx.ProcessURI(path, method, "HTTP/1.1")
	tx.SetServerName("app.example.org")
	tx.AddRequestHeader("Host", "app.example.org")
	tx.AddRequestHeader("User-Agent", "SampleClient/1.0")
	tx.AddRequestHeader("Accept", "application/json")
	if media != "" {
		tx.AddRequestHeader("Content-Type", media)
	}
	if body != "" {
		tx.AddRequestHeader("Content-Length", strconv.Itoa(len(body)))
	}
	r := result{phase: 1}
	var it *types.Interruption
	it = tx.ProcessRequestHeaders()
	if it == nil && body != "" {
		if !tx.IsRequestBodyAccessible() {
			t.Fatal("body access missing")
		}
		var n int
		var err error
		it, n, err = tx.WriteRequestBody([]byte(body))
		if err != nil || n != len(body) {
			t.Fatalf("write=%d/%d error=%v", n, len(body), err)
		}
	}
	if it == nil {
		r.phase = 2
		var err error
		it, err = tx.ProcessRequestBody()
		if err != nil {
			t.Fatalf("phase 2: %v", err)
		}
	}
	if it != nil {
		r.status = it.Status
		r.interruptID = it.RuleID
	}
	for _, m := range tx.MatchedRules() {
		id := m.Rule().ID()
		r.matches = append(r.matches, id)
		if id == 949110 {
			for _, md := range m.MatchedDatas() {
				if strings.EqualFold(md.Key(), "blocking_inbound_anomaly_score") {
					r.blockScore = md.Value()
				}
			}
		}
		if id == 10002 {
			for _, md := range m.MatchedDatas() {
				r.fields = append(r.fields, md.Key())
			}
		}
	}
	tx.ProcessLogging()
	t.Logf("%s %s %s phase=%d status=%d interruption=%d methodRule=%t matches=%d testFields=%v", method, path, media, r.phase, r.status, r.interruptID, slices.Contains(r.matches, 911100), len(r.matches), r.fields)
	return r
}

// These fixed documentation searches back the Java rule examples in the offline UI.
// No class is loaded. A class name in documentation can trigger several findings.
func TestJavaDocumentationSearch(t *testing.T) {
	w := engine(t, "On", "", "")
	for _, tc := range []struct {
		q     string
		rules []int
		score string
	}{
		{"java.lang.Runtime", []int{944100, 944110, 944130}, "15"},
		{"java.lang.ProcessBuilder", []int{944100, 944110, 944130}, "15"},
		{"java.lang.String", []int{944130}, "5"},
		{"JavaGuide", nil, ""},
	} {
		t.Run(tc.q, func(t *testing.T) {
			r := check(t, w, "GET", "/docs?q="+tc.q, "", "")
			var hits []int
			for _, id := range r.matches {
				if id >= 944100 && id < 945000 {
					hits = append(hits, id)
				}
			}
			blocked := tc.score != ""
			if !slices.Equal(hits, tc.rules) || r.blockScore != tc.score ||
				(blocked && (r.phase != 2 || r.interruptID != 949110 || r.status != 403)) ||
				(!blocked && (r.interruptID != 0 || r.status != 0)) {
				t.Fatalf("Java rules=%v evaluation score=%q status=%d interruption=%d", hits, r.blockScore, r.status, r.interruptID)
			}
		})
	}
}

// Version-specific assertions on these samples only. Production classification
// must use a manifest bound to the actual engine and rule bundle.
func decisionOK(r result, expectMethodDeny bool) bool {
	if expectMethodDeny {
		return r.phase == 2 && r.status == 403 && r.interruptID == 949110 && slices.Contains(r.matches, 911100)
	}
	return r.phase == 2 && r.status == 0 && r.interruptID == 0 && !slices.Contains(r.matches, 911100)
}

func TestRouteMethods(t *testing.T) {
	bundle := reviewRules(t)
	standard := bundle.engine(t, "On", "", "")
	route := fmt.Sprintf(routeMethods, bundle.list("GET", "HEAD", "POST", "OPTIONS", "PATCH"), bundle.list("HTTP/1.1", "HTTP/2"))
	custom := bundle.engine(t, "On", route, "")
	for _, m := range []string{"POST", "PATCH", "PUT", "DELETE"} {
		b, ct := `{"title":"draft"}`, "application/json"
		if m == "DELETE" {
			b, ct = "", ""
		}
		t.Log("CRS default methods")
		a := check(t, standard, m, "/articles/1", ct, b)
		t.Log("approved policy with PATCH")
		c := check(t, custom, m, "/articles/1", ct, b)
		if !decisionOK(a, m != "POST") || !decisionOK(c, m == "PUT" || m == "DELETE") {
			t.Errorf("unexpected method decision for %s", m)
		}
	}
}

func TestObservationSignal(t *testing.T) {
	for _, mode := range []string{"On", "DetectionOnly"} {
		t.Log(mode)
		w := engine(t, mode, "", "")
		r := check(t, w, "PATCH", "/articles/1", "application/json", `{"title":"draft"}`)
		if !slices.Contains(r.matches, 911100) || (mode == "On" && !decisionOK(r, true)) || (mode == "DetectionOnly" && (r.status != 0 || r.interruptID != 0)) {
			t.Errorf("unexpected %s result", mode)
		}
	}
}

func TestBodyProcessing(t *testing.T) {
	w := engine(t, "On", "", markerRule)
	for _, ct := range []string{"application/json", "application/merge-patch+json"} {
		r := check(t, w, "POST", "/articles", ct, `{"body":"review-marker"}`)
		if r.interruptID != 10002 || r.status != 403 || !slices.Contains(r.fields, "json.body") {
			t.Errorf("missing field marker for %s", ct)
		}
	}
	r := check(t, w, "POST", "/articles", "application/json", `{"body":`)
	if r.status != 400 || r.interruptID != 200002 {
		t.Errorf("unexpected parse error classification")
	}
}

func TestFieldScope(t *testing.T) {
	plain := engine(t, "On", "", markerRule)
	scoped := engine(t, "On", oneField, markerRule)
	for _, tc := range []struct {
		w    coraza.WAF
		body string
		want int
	}{
		{plain, `{"body":"review-marker"}`, 403},
		{scoped, `{"body":"review-marker"}`, 0},
		{scoped, `{"title":"review-marker"}`, 403},
		{scoped, `{"nested":{"body":"review-marker"}}`, 403},
		{scoped, `{"items":[{"body":"review-marker"}]}`, 403},
		{plain, `{"body":"review-marker"}`, 403},
	} {
		t.Logf("expect engine interruption status %d", tc.want)
		if r := check(t, tc.w, "POST", "/articles", "application/json", tc.body); r.status != tc.want || (tc.want == 403 && r.interruptID != 10002) || (tc.want == 0 && r.interruptID != 0) {
			t.Errorf("wanted %d, got %d", tc.want, r.status)
		}
	}
}

func TestIndependentRuleAndMetadata(t *testing.T) {
	const additional = `SecRule ARGS "@streq review-second" "id:10003,phase:2,t:none,log,deny,status:403"`
	w := engine(t, "On", oneField, markerRule+"\n"+additional)
	r := check(t, w, "POST", "/articles", "application/json", `{"body":"review-second"}`)
	if r.status != 403 || r.interruptID != 10003 {
		t.Error("second rule should remain active")
	}
	normal := check(t, w, "POST", "/articles", "application/json", `{"title":"draft"}`)
	if len(normal.matches) == 0 || normal.status != 0 || normal.interruptID != 0 {
		t.Error("expected recorded rule activity on an allowed request")
	}
}
