// Package connect prepares edits to a locally configured proxy. Paths and
// executable names are selected on the host, never taken from an HTTP request.
package connect

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type block struct {
	words    []string
	start    int // byte immediately after opening brace
	children []*block
	file     string
}

func (b *block) named(key string) []*block {
	var result []*block
	for _, d := range b.children {
		if len(d.words) > 0 && d.words[0] == key {
			result = append(result, d)
		}
	}
	return result
}

// Parse directives, retaining original byte offsets. No rewrite of unrelated
// lines, quoting, variables or comments. Refuse syntax we cannot delimit.
func parse(path, s string) (*block, error) {
	root := &block{file: path}
	stack := []*block{root}
	var words []string
	var token strings.Builder
	quote := byte(0)
	flush := func() {
		if token.Len() > 0 {
			words = append(words, token.String())
			token.Reset()
		}
	}
	bad := fmt.Errorf("无法安全解析 %s，保留原配置", path)
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\\' {
			i++
			if i >= len(s) {
				return nil, bad
			}
			token.WriteByte(ch)
			token.WriteByte(s[i])
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			} else {
				token.WriteByte(ch)
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case ' ', '\r', '\n', '\t':
			flush()
		case '#':
			flush()
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case '}':
			flush()
			if len(stack) == 1 || len(words) > 0 {
				return nil, bad
			}
			stack = stack[:len(stack)-1]
		case '{', ';':
			if ch == '{' && i > 0 && s[i-1] == '$' {
				j := strings.IndexByte(s[i:], '}')
				if j < 0 {
					return nil, bad
				}
				token.WriteString(s[i : i+j+1])
				i += j
				continue
			}
			flush()
			if len(words) == 0 {
				return nil, bad
			}
			parent := stack[len(stack)-1]
			b := &block{file: path, words: words}
			words = nil
			parent.children = append(parent.children, b)
			if ch == '{' {
				b.start = i + 1
				stack = append(stack, b)
			}
		default:
			token.WriteByte(ch)
		}
	}
	if quote != 0 || len(stack) != 1 || len(words) != 0 || token.Len() != 0 {
		return nil, bad
	}
	return root, nil
}

type layout struct {
	files                  map[string]string
	http, server, location *block
	others                 []*block
	site                   string
	loaded                 string
}

var validSite = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
var safePath = regexp.MustCompile(`^[/A-Za-z0-9_.:+ \p{L}-]+$`)

func nginxPath(path string) string {
	p := filepath.ToSlash(path)
	if strings.Contains(p, " ") {
		return `"` + p + `"`
	}
	return p
}
func readFile(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 4<<20 || !safePath.MatchString(filepath.ToSlash(path)) {
		return "", errors.New("自动接入只处理路径简单、无符号链接的普通配置文件")
	}
	data, err := os.ReadFile(path)
	return string(data), err
}

// Follow main-level module includes and includes under http. Resolve relative to the main
// configuration prefix, the same way Nginx resolves include directives.
func discover(path, host string) (layout, error) {
	return discoverWithPanel(path, host, "")
}

// Only the host connector can opt into the fixed Baota vhost directory.
// Keep the normal include boundary for every other Nginx installation.
func discoverWithPanel(path, host, panel string) (layout, error) {
	l := layout{files: map[string]string{}}
	path, err := filepath.Abs(path)
	if err != nil {
		return l, err
	}
	base, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return l, err
	}
	var candidates, total int
	read := func(path string) (*block, error) {
		if _, ok := l.files[path]; ok || len(l.files) > 256 {
			return nil, errors.New("配置包含重复引用或文件过多，已停止自动接入")
		}
		s, err := readFile(path)
		if err != nil {
			return nil, err
		}
		total += len(s)
		if total > 16<<20 {
			return nil, errors.New("代理配置超过 16 MiB，已停止自动接入")
		}
		l.files[path] = s
		return parse(path, s)
	}
	root, err := read(path)
	if err != nil {
		return l, err
	}
	if len(root.named("http")) != 1 {
		return l, errors.New("需要包含单个 http 块的主配置")
	}
	// Main-level module includes (e.g. Debian modules-enabled) are inputs
	// only. Never treat them as writable virtual host configuration.
	modules := []*block{root}
	for i := 0; i < len(modules); i++ {
		for _, m := range modules[i].named("load_module") {
			if len(m.words) == 2 && (filepath.Base(m.words[1]) == njsFile || strings.EqualFold(filepath.Base(m.words[1]), "ngx_http_js_module.dll")) {
				if l.loaded != "" {
					return l, errors.New("发现多条 njs 加载指令，请检查原配置")
				}
				l.loaded = m.words[1]
			}
		}
		for _, inc := range modules[i].named("include") {
			if len(inc.words) != 2 {
				return l, errors.New("无法确认 Nginx 模块加载方式")
			}
			pattern := inc.words[1]
			if !filepath.IsAbs(pattern) {
				pattern = filepath.Join(base, pattern)
			}
			paths, err := filepath.Glob(pattern)
			if err != nil {
				return l, err
			}
			for _, item := range paths {
				real, err := filepath.EvalSymlinks(item)
				if err != nil {
					return l, err
				}
				sub, err := read(real)
				if err != nil {
					return l, err
				}
				modules = append(modules, sub)
			}
		}
	}
	l.http = root.named("http")[0]
	scopes := []*block{l.http}
	for i := 0; i < len(scopes); i++ {
		scope := scopes[i]
		for _, include := range scope.named("include") {
			if len(include.words) != 2 {
				return l, errors.New("配置包含复杂 include，已停止自动接入")
			}
			name := include.words[1]
			if !filepath.IsAbs(name) {
				name = filepath.Join(base, name)
			}
			// Debian sites-enabled entries usually link to sites-available.
			matches, e := filepath.Glob(name)
			if e != nil {
				return l, e
			}
			for _, item := range matches {
				real, e := filepath.EvalSymlinks(item)
				if e != nil {
					return l, e
				}
				insidePanel := panel != "" && filepath.Dir(real) == panel && item == real && filepath.Ext(real) == ".conf"
				if !insidePanel && !strings.HasPrefix(filepath.Clean(real), filepath.Clean(base)+string(os.PathSeparator)) {
					return l, errors.New("站点链接指向配置目录之外，请手动检查")
				}
				sub, e := read(real)
				if e != nil {
					return l, e
				}
				scopes = append(scopes, sub)
			}
		}
		for _, srv := range scope.named("server") {
			names := srv.named("server_name")
			if len(names) != 1 || len(names[0].words) != 2 {
				continue
			}
			site := strings.ToLower(names[0].words[1])
			if !validSite.MatchString(site) || host != "" && site != host {
				continue
			}
			if panel != "" {
				if filepath.Dir(srv.file) != panel {
					return l, errors.New("站点不在宝塔虚拟主机目录，请确认实际接入的 Nginx")
				}
				if err := checkPanelIncludes(srv, panel, base, l.files); err != nil {
					return l, err
				}
			}
			var root *block
			var more []*block
			simple, proxied := true, false
			for _, loc := range srv.named("location") {
				targets := loc.named("proxy_pass")
				if len(targets) > 0 {
					proxied = true
				}
				words := loc.words[1:]
				if panel != "" {
					if len(words) == 2 && words[0] == "^~" {
						words = words[1:]
					}
					// Leave certificate challenges and file-denial rules untouched.
					if len(targets) == 0 && len(loc.named("location")) == 0 && len(loc.named("include")) == 0 && !hasUpstream(loc) &&
						(len(loc.named("return")) != 0 || len(loc.named("deny")) != 0 ||
							len(words) == 1 && (words[0] == "/.well-known" || strings.HasPrefix(words[0], "/.well-known/"))) {
						continue
					}
				}
				if len(words) != 1 || !strings.HasPrefix(words[0], "/") || len(targets) != 1 || len(loc.named("location")) != 0 {
					simple = false
					continue
				}
				if words[0] == "/" {
					root = loc
				} else {
					more = append(more, loc)
				}
			}
			if proxied || panel != "" {
				candidates++
			}
			if simple && root != nil {
				l.site, l.server, l.location, l.others = site, srv, root, more
			}
		}
	}
	if candidates != 1 || l.location == nil {
		return l, errors.New("未找到唯一的单域名转发站点。请核对域名，需有根路径 / 且各路径都直接转发到应用。")
	}
	return l, nil
}

type insertion struct {
	pos  int
	text string
}

func insert(s string, edits []insertion) string {
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].pos > edits[j].pos })
	for _, e := range edits {
		s = s[:e.pos] + e.text + s[e.pos:]
	}
	return s
}
