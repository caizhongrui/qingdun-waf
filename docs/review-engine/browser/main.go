//go:build js && wasm

// In-memory browser test utility. No HTTP client, listener or user-supplied directives.
package main

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"syscall/js"

	conf "github.com/corazawaf/coraza-coreruleset/coraza/v3"
	"github.com/corazawaf/coraza/v3"
)

//go:embed releases/*.zip
var releases embed.FS

type request struct {
	Version, Method, Path, Body string
	Methods                     []string
	Disabled                    []int
	Headers                     map[string]string
}

type decision struct {
	IDs   []int `json:"ids"`
	Rule  int   `json:"rule"`
	Score int   `json:"score"`
}

var cache coraza.WAF
var cacheKey string

func compile(q request) (coraza.WAF, error) {
	var methods []string
	for _, m := range q.Methods {
		switch m {
		case "HEAD", "GET", "POST", "PUT", "OPTIONS", "DELETE", "PATCH":
			if q.Version == "4.31.0" {
				m = "|" + m + "|"
			}
			methods = append(methods, m)
		default:
			return nil, fmt.Errorf("invalid method")
		}
	}
	if len(methods) == 0 {
		return nil, fmt.Errorf("empty methods")
	}
	pre := `SecAction "id:10001,phase:1,pass,nolog,setvar:'tx.allowed_methods=` + strings.Join(methods, " ") + `'"`
	post := ""
	for _, id := range q.Disabled {
		if id < 911100 || id > 944999 {
			return nil, fmt.Errorf("invalid id")
		}
		post += "SecRuleRemoveById " + strconv.Itoa(id) + "\n"
	}
	key := q.Version + pre + post
	if cache != nil && cacheKey == key {
		return cache, nil
	}
	b, err := releases.ReadFile("releases/coreruleset-" + q.Version + "-minimal.zip")
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, err
	}
	root, err := fs.Sub(z, "coreruleset-"+q.Version)
	if err != nil {
		return nil, err
	}
	base, err := fs.ReadFile(conf.FS, "@coraza.conf-recommended")
	if err != nil {
		return nil, err
	}
	config := strings.Join([]string{strings.ReplaceAll(string(base), "SecDataDir /tmp/", ""), "SecRuleEngine On", "SecResponseBodyAccess Off", "SecAuditEngine Off", "Include crs-setup.conf.example", pre, "Include rules/*.conf", post}, "\n")
	w, err := coraza.NewWAF(coraza.NewWAFConfig().WithRootFS(root).WithDirectives(config))
	if err != nil {
		return nil, err
	}
	if old, ok := cache.(io.Closer); ok {
		old.Close()
	}
	cache = w
	cacheKey = key
	return w, nil
}

func inspect(q request) (decision, error) {
	r := decision{IDs: []int{}}
	w, err := compile(q)
	if err != nil {
		return r, err
	}
	tx := w.NewTransaction()
	defer tx.Close()
	tx.ProcessConnection("192.0.2.10", 12345, "192.0.2.11", 443)
	tx.ProcessURI(q.Path, q.Method, "HTTP/1.1")
	tx.SetServerName("test.example.org")
	tx.AddRequestHeader("Host", "test.example.org")
	tx.AddRequestHeader("Accept", "application/json")
	tx.AddRequestHeader("User-Agent", "LocalReview/1.0")
	for k, v := range q.Headers {
		if strings.HasPrefix(strings.ToLower(k), "x-") {
			tx.AddRequestHeader(k, v)
		}
	}
	if q.Body != "" {
		tx.AddRequestHeader("Content-Type", "application/json")
		tx.AddRequestHeader("Content-Length", strconv.Itoa(len(q.Body)))
	}
	it := tx.ProcessRequestHeaders()
	if it == nil && q.Body != "" {
		var n int
		it, n, err = tx.WriteRequestBody([]byte(q.Body))
		if err != nil || n != len(q.Body) {
			return r, fmt.Errorf("body")
		}
	}
	if it == nil {
		it, err = tx.ProcessRequestBody()
		if err != nil {
			return r, err
		}
	}
	if it != nil {
		r.Rule = it.RuleID
	}
	seen := map[int]bool{}
	for _, match := range tx.MatchedRules() {
		id := match.Rule().ID()
		// Exclude internal PL control rules from the displayed detection list.
		if id >= 911100 && id <= 944999 && id%1000 >= 100 && !seen[id] {
			r.IDs = append(r.IDs, id)
			seen[id] = true
		}
		if id == 949110 {
			for _, md := range match.MatchedDatas() {
				if strings.EqualFold(md.Key(), "blocking_inbound_anomaly_score") {
					r.Score, _ = strconv.Atoi(md.Value())
				}
			}
		}
	}
	return r, nil
}

func main() {
	js.Global().Set("inspectLocal", js.FuncOf(func(_ js.Value, args []js.Value) (out any) {
		defer func() {
			if recover() != nil {
				out = ""
			}
		}()
		var q request
		if json.Unmarshal([]byte(args[0].String()), &q) != nil {
			return ""
		}
		r, err := inspect(q)
		if err != nil {
			return ""
		}
		b, _ := json.Marshal(r)
		return string(b)
	}))
	select {}
}
