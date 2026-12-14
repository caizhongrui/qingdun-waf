package connect

import (
	"errors"
	"path/filepath"
	"strings"
)

// Only one HTTP frontend is supported. Preserve ordering of existing
// http-request authorization checks; insert before backend selection.
func (p *Plan) haproxy(raw string, files map[string]string) error {
	o := p.o
	dir := filepath.Join(filepath.Dir(o.Config), "qingdun-haproxy")
	global := strings.ReplaceAll(files["global.cfg"], "/etc/haproxy/", filepath.ToSlash(dir)+"/")
	var rule string
	for _, s := range strings.Split(files["site.cfg"], "\n") {
		if strings.HasPrefix(s, "http-request ") {
			rule = s
		}
	}
	var section, def, mode string
	var globals, fronts, defaults int
	globalPos, frontPos := -1, -1
	buffered, match, shared, custom := false, false, false, false
	offset := 0
	for _, line := range strings.SplitAfter(raw, "\n") {
		start := offset
		offset += len(line)
		content, _, _ := strings.Cut(line, "#")
		content = strings.TrimSpace(content)
		words := strings.Fields(content)
		if len(words) == 0 {
			continue
		}
		if strings.HasSuffix(content, "\\") || strings.HasPrefix(content, ".") || strings.HasPrefix(content, "[") {
			return errors.New("HAProxy 使用条件或多段配置，无法确定检查范围")
		}
		tok := words[0]
		switch tok {
		case "listen":
			return errors.New("自动接入需要独立的 HTTP frontend")
		case "global", "frontend", "backend", "defaults", "resolvers", "userlist", "peers", "mailers", "program", "cache", "ring", "log-forward", "http-errors", "fcgi-app", "crt-store", "traces":
			if section == "frontend" && frontPos < 0 {
				frontPos = start
			}
			section = tok
			switch tok {
			case "global":
				globals++
				globalPos = offset
			case "frontend":
				fronts++
				mode = def
			case "defaults":
				defaults++
			}
			continue
		}
		if section == "global" && (strings.HasPrefix(tok, "lua-load") || strings.HasPrefix(tok, "httpclient.") || tok == "tune.lua.bool-sample-conversion") {
			if content == "lua-load "+filepath.ToSlash(filepath.Join(dir, "qingdun.lua")) {
				shared = true
			} else if !strings.Contains("\n"+global, "\n"+content+"\n") {
				custom = true
			}
		}
		if tok == "mode" && len(words) == 2 {
			if section == "defaults" {
				def = words[1]
			}
			if section == "frontend" {
				mode = words[1]
			}
		}
		if section != "frontend" {
			continue
		}
		if tok == "use_backend" || tok == "default_backend" {
			if frontPos < 0 {
				frontPos = start
			}
		}
		if content == "option http-buffer-request" {
			buffered = true
		}
		if strings.HasPrefix(content, "http-request lua.qingdun "+o.Site+" ") {
			if content != rule || match {
				return errors.New("此域名已有不同或重复的接入配置")
			}
			match = true
		}
	}
	if fronts != 1 || globals != 1 || defaults > 1 || mode != "http" || rule == "" {
		return errors.New("自动接入需要一个 global 和唯一的 HTTP frontend")
	}
	if custom {
		return errors.New("检测到其他 Lua 或 HTTP 客户端设置，停止自动合并以免影响已有功能")
	}
	p.Summary = "仅在 HTTP 入口检查本站域名。将启用请求缓冲并配置内置 Lua 客户端"
	var edits []insertion
	if shared {
		if s, e := readFile(filepath.Join(dir, "qingdun.lua")); e != nil || s != files["qingdun.lua"] {
			return errors.New("代理使用的 Lua 文件与当前版本不一致")
		}
	} else {
		if match {
			return errors.New("已有接入规则缺少对应 Lua 文件")
		}
		p.dir = dir
		p.assets["qingdun.lua"] = files["qingdun.lua"]
		edits = append(edits, insertion{globalPos, "\n" + indent(global, 4) + "\n"})
	}
	if match {
		p.Existing = true
		return nil
	}
	if frontPos < 0 {
		frontPos = len(raw)
	}
	if !buffered {
		rule = "option http-buffer-request\n" + rule
	}
	edits = append(edits, insertion{frontPos, "\n" + indent(rule, 4) + "\n"})
	p.updates[o.Config] = insert(raw, edits)
	return nil
}

func indent(s string, n int) string {
	spaces := strings.Repeat(" ", n)
	return spaces + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n"+spaces)
}
