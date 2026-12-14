package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"qingdun/internal/domain"
	"qingdun/internal/engine/coraza"
	"qingdun/internal/policy"
	"slices"
	"strings"
)

type variant struct {
	grant  domain.Grant
	engine *coraza.Engine
}

func (x *Snapshot) Attach(grants []domain.Grant, sample string, base int64) error {
	for _, g := range grants {
		s := x.Sites[g.Host]
		if s == nil || s.ID != g.Site {
			return errors.New("站点或域名已变化，请先撤销原站点的防护例外")
		}
		if g.Kind == "observation" {
			if s.Mode != "block" {
				return errors.New("请先结束临时观察")
			}
			s.observe = g
			continue
		}
		rt := s.routes[g.Path]
		if rt == nil || g.Route == "default" || rt.ID() != g.Route || !slices.Contains(rt.Methods, g.Method) || rt.exception != nil || len(x.Engines) >= 32 {
			return errors.New("请核对指定路径、请求方法和例外数量。每条路径只能有一项字段例外")
		}
		e, err := coraza.WithField(rt.Methods, s.Builtin, g)
		if err != nil {
			return err
		}
		x.Engines["grant-"+g.ID] = e
		rt.exception = &variant{g, e}
		if g.Basis == base {
			if err = validate(rt, s, g, sample); err != nil {
				return err
			}
		}
	}
	return nil
}

// A field is eligible only if we can prove the source is unambiguous. Any
// ambiguity retains the normal engine, even during a valid authorization.
func (rt *route) selectEngine(d *domain.Event, v policy.Input) *coraza.Engine {
	if rt.exception != nil {
		g := rt.exception.grant
		if g.Active(d.Time) && d.Method == g.Method && d.Media == g.Media {
			valid := false
			if g.Source == "query" {
				valid = v.Query.Has("q")
				for key := range v.Query {
					if key != "q" && strings.EqualFold(key, "q") {
						valid = false
					}
				}
			}
			if g.Source == "json" && len(v.Query) == 0 {
				_, valid = v.JSON["body"]
				for key := range v.JSON {
					if key != "body" && strings.EqualFold(key, "body") {
						valid = false
					}
				}
			}
			if valid {
				d.Grants = append(d.Grants, g.ID)
				return rt.exception.engine
			}
		}
	}
	return rt.inspect
}

// Replay only in memory. Compare the matched rule IDs before and after the
// exception, including same-name query, sibling, array and nested controls.
func validate(rt *route, s *Site, g domain.Grant, sample string) error {
	type probe struct {
		target   string
		doc      any
		positive bool
	}
	tests := []probe{}
	if g.Source == "query" {
		tests = append(tests, probe{"q=" + url.QueryEscape(sample), nil, true}, probe{"other=" + url.QueryEscape(sample), nil, false})
	} else {
		for i, v := range []any{map[string]any{"body": sample}, map[string]any{"body": "ok", "title": sample}, map[string]any{"body": "ok", "nested": map[string]string{"body": sample}}, map[string]any{"body": "ok", "items": []any{map[string]string{"body": sample}}}} {
			tests = append(tests, probe{"", v, i == 0})
		}
		tests = append(tests, probe{"json.body=" + url.QueryEscape(sample), map[string]string{"body": "ok"}, false})
	}
	for _, test := range tests {
		var b []byte
		if test.doc != nil {
			b, _ = json.Marshal(test.doc)
		}
		if len(b) > rt.Limit*1024 {
			return errors.New("测试样本超过该路径的请求体大小上限")
		}
		req, _ := http.NewRequest(g.Method, "https://"+g.Host+g.Path, bytes.NewReader(b))
		req.URL.RawQuery = test.target
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "Review/1.0")
		v := policy.Input{Method: g.Method, Path: g.Path, Query: req.URL.Query(), Headers: req.Header}
		if len(b) != 0 {
			req.Header.Set("Content-Type", g.Media)
			req.Header.Set("Content-Length", fmt.Sprint(len(b)))
			v.JSON, _ = parseJSON(b)
		}
		before := domain.Event{Time: g.Start, Method: g.Method, Media: g.Media, Route: g.Route}
		after := before
		ip := netip.MustParseAddr("192.0.2.2")
		if rt.inspect.Inspect(req, ip, g.Host, b, &before) != 0 || rt.selectEngine(&after, v).Inspect(req, ip, g.Host, b, &after) != 0 {
			return errors.New("验证未完成")
		}
		policy.Apply(s.match, v, &before)
		policy.Apply(s.match, v, &after)
		var expect, got []string
		matched := false
		for _, f := range before.Findings {
			if f.Rule == g.Rule {
				matched = true
				if test.positive {
					continue
				}
			}
			expect = append(expect, f.Rule)
		}
		for _, f := range after.Findings {
			got = append(got, f.Rule)
		}
		slices.Sort(expect)
		slices.Sort(got)
		if !matched || !slices.Equal(expect, got) || test.positive && (after.Advice != "allow" || len(after.Grants) == 0) {
			return errors.New("验证失败。样本应能触发原规则，添加例外后应只有选中字段的检测结果发生变化")
		}
	}
	return nil
}
