package policy

import (
	"fmt"
	ac "github.com/petar-dambovaliev/aho-corasick"
	"net/http"
	"net/url"
	"qingdun/internal/domain"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var Key = regexp.MustCompile("^[A-Za-z0-9_-]{1,100}$")
var Path = regexp.MustCompile(`^/[A-Za-z0-9_./-]*$`)

func ValidPath(v string) bool {
	return Path.MatchString(v) && len(v) <= 1024 && !strings.Contains(v, "//") && !slices.Contains(strings.Split(v, "/"), "..") && !slices.Contains(strings.Split(v, "/"), ".")
}

var Methods = []string{"GET", "HEAD", "POST", "OPTIONS", "PATCH", "PUT", "DELETE"}

type Input struct {
	Method, Path string
	Query        url.Values
	Headers      http.Header
	JSON         map[string]string
	Refs         map[string]bool
}
type check func(Input) bool
type Matcher struct {
	rule  domain.Rule
	tests []check
}

func Compile(r domain.Rule) (Matcher, error) {
	m := Matcher{rule: r}
	if !Key.MatchString(r.ID) || strings.TrimSpace(r.Name) == "" || len(r.Name) > 256 || r.Action != "block" && r.Action != "observe" || r.Method != "" && !slices.Contains(Methods, r.Method) || !slices.Contains([]string{"eq", "all", "prefix"}, r.PathOp) || r.PathOp != "all" && !ValidPath(r.Path) {
		return m, fmt.Errorf("请检查规则名称、匹配范围和处理方式")
	}
	cs := r.Conditions
	if r.Source != "combined" {
		if len(cs) > 0 {
			return m, fmt.Errorf("请使用组合检测")
		}
		if r.Source != "none" {
			cs = []domain.Condition{r.Condition}
		}
	} else if len(cs) < 2 || len(cs) > 8 || r.Logic != "any" && r.Logic != "all" {
		return m, fmt.Errorf("组合检测条件无效")
	}
	if len(cs) == 0 && r.Method == "" && (r.PathOp == "all" || r.PathOp == "prefix" && r.Path == "/") {
		return m, fmt.Errorf("请至少设置一项请求方法、路径或检测条件")
	}
	for i, c := range cs {
		f, err := compile(c)
		if err != nil {
			return m, fmt.Errorf("第 %d 条条件 %w", i+1, err)
		}
		m.tests = append(m.tests, f)
	}
	return m, nil
}
func compile(c domain.Condition) (check, error) {
	if c.Source == "crs" {
		ids := []string{}
		for _, id := range domain.Catalog {
			if id[:3] == c.Group && (c.Rule == "" || id == c.Rule) {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return nil, fmt.Errorf("内置规则不存在")
		}
		return func(v Input) bool {
			for _, id := range ids {
				if v.Refs[id] {
					return true
				}
			}
			return false
		}, nil
	}
	if !slices.Contains([]string{"json", "header", "query"}, c.Source) || !Key.MatchString(c.Key) {
		return nil, fmt.Errorf("请检查检测位置和字段名")
	}
	var match func(string) bool
	norm := func(s string) string {
		if c.Ignore {
			return strings.ToLower(s)
		}
		return s
	}
	value := norm(c.Value)
	if c.Op != "exists" && c.Op != "missing" && (strings.TrimSpace(value) == "" || utf8.RuneCountInString(value) > 2048 || c.Op != "keywords" && utf8.RuneCountInString(value) > 256) {
		return nil, fmt.Errorf("匹配内容长度无效")
	}
	switch c.Op {
	case "eq":
		match = func(s string) bool { return norm(s) == value }
	case "prefix":
		match = func(s string) bool { return strings.HasPrefix(norm(s), value) }
	case "contains":
		match = func(s string) bool { return strings.Contains(norm(s), value) }
	case "exists", "missing":
	case "regex":
		pattern := c.Value
		if c.Ignore {
			pattern = "(?i)" + pattern
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("正则表达式无效，请检查格式并使用 RE2 支持的写法")
		}
		match = re.MatchString
	case "keywords":
		words := []string{}
		for _, part := range strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune("，,\r\n", r) }) {
			w := strings.TrimSpace(part)
			if w != "" && !slices.Contains(words, w) {
				words = append(words, w)
			}
		}
		if len(words) < 1 || len(words) > 50 || c.Words != "any" && c.Words != "all" {
			return nil, fmt.Errorf("请设置 1 至 50 个关键字及匹配方式")
		}
		builder := ac.NewAhoCorasickBuilder(ac.Opts{MatchKind: ac.StandardMatch})
		machine := builder.Build(words)
		match = func(s string) bool {
			iter := machine.IterOverlapping(norm(s))
			var seen uint64
			for hit := iter.Next(); hit != nil; hit = iter.Next() {
				seen |= 1 << hit.Pattern()
				if c.Words == "any" || seen == (uint64(1)<<len(words))-1 {
					return true
				}
			}
			return false
		}
	default:
		return nil, fmt.Errorf("无效匹配方式")
	}
	return func(v Input) bool {
		var values []string
		switch c.Source {
		case "header":
			values = v.Headers.Values(c.Key)
		case "query":
			values = v.Query[c.Key]
		case "json":
			values = []string{v.JSON[c.Key]}
		}
		for _, s := range values {
			if s == "" {
				continue
			}
			if c.Op == "missing" {
				return false
			}
			if c.Op == "exists" || match(s) {
				return true
			}
		}
		return c.Op == "missing"
	}, nil
}
func (m Matcher) inScope(v Input) bool {
	r := m.rule
	return (r.Method == "" || v.Method == r.Method) && (r.PathOp == "all" || r.Path == v.Path || r.PathOp == "prefix" && domain.Prefix(v.Path, r.Path))
}

// Full condition traces are useful for previews. On a live request, finish
// as soon as this rule's result is known, then continue to the next rule.
func (m Matcher) hit(v Input) bool {
	if !m.inScope(v) {
		return false
	}
	anyOf := m.rule.Logic == "any" && len(m.tests) > 0
	for _, f := range m.tests {
		if f(v) == anyOf {
			return anyOf
		}
	}
	return !anyOf
}
func (m Matcher) Match(v Input) (bool, []bool) {
	r := m.rule
	scope := m.inScope(v)
	hits := make([]bool, len(m.tests))
	for i, f := range m.tests {
		hits[i] = f(v)
	}
	ok := !slices.Contains(hits, false)
	if r.Logic == "any" && len(hits) > 0 {
		ok = slices.Contains(hits, true)
	}
	return scope && ok, hits
}
func Apply(ms []Matcher, v Input, d *domain.Event) {
	if len(ms) == 0 {
		return
	}
	v.Refs = map[string]bool{}
	for _, f := range d.Findings {
		v.Refs[f.Rule] = true
	}
	for _, m := range ms {
		if m.hit(v) {
			d.Findings = append(d.Findings, domain.Finding{Rule: m.rule.ID, Code: "custom", Phase: 2})
			if m.rule.Action == "block" {
				d.Advice = "deny"
			}
		}
	}
}
