package connect

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

// Work on a single, untemplated YAML document. Parse the result again and
// compare the entire value tree before it can replace the original.
func yamlTree(s string) (*yaml.Node, error) {
	bad := errors.New("仅支持单份普通 YAML 配置，无法安全合并模板、别名或重复字段")
	if strings.Contains(s, "{{") {
		return nil, bad
	}
	var root yaml.Node
	dec := yaml.NewDecoder(strings.NewReader(s))
	if dec.Decode(&root) != nil || len(root.Content) != 1 || dec.Decode(new(yaml.Node)) != io.EOF {
		return nil, bad
	}
	var valid func(*yaml.Node) bool
	valid = func(n *yaml.Node) bool {
		if n.Anchor != "" || n.Kind == yaml.AliasNode || n.Tag == "!!merge" || n.Style&yaml.TaggedStyle != 0 {
			return false
		}
		for i, c := range n.Content {
			if n.Kind == yaml.MappingNode && i%2 == 0 && c.Tag != "!!str" {
				return false
			}
			if !valid(c) {
				return false
			}
		}
		return true
	}
	var check any
	if !valid(&root) || root.Decode(&check) != nil {
		return nil, bad
	}
	return root.Content[0], nil
}
func get(n *yaml.Node, keys ...string) *yaml.Node {
	for _, key := range keys {
		if n == nil || n.Kind != yaml.MappingNode {
			return nil
		}
		var next *yaml.Node
		for i := 0; i < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				next = n.Content[i+1]
				break
			}
		}
		n = next
	}
	return n
}
func value(n *yaml.Node, keys ...string) string {
	if v := get(n, keys...); v != nil && v.Kind == yaml.ScalarNode {
		return v.Value
	}
	return ""
}
func list(n *yaml.Node, keys ...string) []*yaml.Node {
	if v := get(n, keys...); v != nil && v.Kind == yaml.SequenceNode {
		return v.Content
	}
	return nil
}
func same(a, b *yaml.Node) bool {
	var left, right any
	return a != nil && b != nil && a.Decode(&left) == nil && b.Decode(&right) == nil && reflect.DeepEqual(left, right)
}
func (p *Plan) saveYAML(path string, root *yaml.Node) error {
	var out strings.Builder
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return errors.New("无法生成代理配置")
	}
	if err := enc.Close(); err != nil {
		return err
	}
	result, err := yamlTree(out.String())
	if err != nil || !same(root, result) {
		return errors.New("无法保持代理配置内容，已停止写入")
	}
	p.updates[path] = out.String()
	return nil
}

func (p *Plan) envoy(raw string, files map[string]string) error {
	root, err := yamlTree(raw)
	if err != nil {
		return err
	}
	cluster, err := yamlTree(files["cluster.yaml"])
	if err != nil {
		return err
	}
	filter, err := yamlTree(files["filter.yaml"])
	if err != nil {
		return err
	}
	addCluster, addFilter := cluster.Content[0], filter.Content[0]
	o := p.o
	res := get(root, "static_resources")
	clusters := get(res, "clusters")
	if clusters == nil || clusters.Kind != yaml.SequenceNode || get(root, "dynamic_resources") != nil {
		return errors.New("仅支持由本机 YAML 管理的 Envoy 静态监听器和集群")
	}
	shared := false
	for _, c := range clusters.Content {
		if value(c, "name") != "qingdun" {
			continue
		}
		if shared || !same(c, addCluster) {
			return errors.New("Envoy 检测集群名称已占用或地址不同")
		}
		shared = true
	}
	var target *yaml.Node
	for _, listener := range list(res, "listeners") {
		for _, chain := range list(listener, "filter_chains") {
			for _, filter := range list(chain, "filters") {
				if value(filter, "name") != "envoy.filters.network.http_connection_manager" {
					continue
				}
				cfg := get(filter, "typed_config")
				for _, vh := range list(cfg, "route_config", "virtual_hosts") {
					for _, domain := range list(vh, "domains") {
						if !strings.EqualFold(domain.Value, o.Site) {
							continue
						}
						if target != nil {
							return errors.New("发现多个同域名的 Envoy 路由，请核对监听器")
						}
						target = cfg
					}
				}
			}
		}
	}
	filters := get(target, "http_filters")
	if filters == nil || filters.Kind != yaml.SequenceNode || len(filters.Content) == 0 {
		return errors.New("未找到与本站域名完全匹配的 Envoy HTTP 路由")
	}
	last := len(filters.Content) - 1
	if value(filters.Content[last], "name") != "envoy.filters.http.router" {
		return errors.New("无法确认 Envoy 路由过滤器顺序")
	}
	p.Summary = "在匹配本站域名的 HTTP 路由前加入检测，保留原有应用集群"
	for _, f := range filters.Content {
		if same(f, addFilter) && shared {
			p.Existing = true
			return nil
		}
		if value(f, "name") == "envoy.filters.http.lua" {
			if !shared || !strings.Contains(value(f, "typed_config", "default_source_code", "inline_string"), `h:httpCall("qingdun",`) || strings.Contains(value(f, "typed_config", "default_source_code", "inline_string"), `"`+o.Site+`"`) {
				return errors.New("已有 Lua 过滤器，无法确定是否重复检测")
			}
		}
	}
	if !shared {
		clusters.Content = append(clusters.Content, addCluster)
	}
	filters.Content = append(filters.Content[:last], addFilter, filters.Content[last])
	return p.saveYAML(o.Config, root)
}

func keyNode(k string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k} }
func put(parent *yaml.Node, k string, n *yaml.Node) {
	parent.Content = append(parent.Content, keyNode(k), n)
}
func ensureMap(parent *yaml.Node, key string) (*yaml.Node, error) {
	n := get(parent, key)
	if n == nil {
		n = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		put(parent, key, n)
	}
	if n.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("无法安全合并 %s 配置", key)
	}
	return n, nil
}

func (p *Plan) traefik(raw string, files map[string]string) error {
	o := p.o
	root, err := yamlTree(raw)
	if err != nil {
		return err
	}
	provider := get(root, "providers", "file")
	routePath := value(provider, "filename")
	if routePath == "" || get(provider, "directory") != nil {
		return errors.New("Traefik 自动接入需要使用一个本地 YAML 路由文件")
	}
	if !o.Offline && value(provider, "watch") != "false" {
		return errors.New("Traefik 正在监听路由文件。请在维护时段停止该代理，再用轻盾接入命令加 -offline，避免插件加载前路由失效")
	}
	if !filepath.IsAbs(routePath) {
		routePath = filepath.Join(o.Workdir, routePath)
	}
	routePath = filepath.Clean(routePath)
	base := filepath.Dir(o.Config)
	real, e := filepath.EvalSymlinks(routePath)
	realBase, be := filepath.EvalSymlinks(base)
	if e != nil || be != nil || !strings.HasPrefix(real, realBase+string(os.PathSeparator)) || routePath == o.Config {
		return errors.New("路由文件必须位于主配置目录内")
	}
	data, err := readFile(routePath)
	if err != nil {
		return err
	}
	p.original[routePath] = data
	dyn, err := yamlTree(data)
	if err != nil {
		return err
	}
	http := get(dyn, "http")
	routers := get(http, "routers")
	if routers == nil || routers.Kind != yaml.MappingNode {
		return errors.New("未找到 Traefik HTTP 路由")
	}
	var target *yaml.Node
	for i := 1; i < len(routers.Content); i += 2 {
		r := routers.Content[i]
		rule := strings.TrimSpace(value(r, "rule"))
		if rule != "Host(\x60"+o.Site+"\x60)" && rule != "Host(\""+o.Site+"\")" {
			continue
		}
		if target != nil {
			return errors.New("多个 Traefik 路由匹配同一域名，已停止接入")
		}
		target = r
	}
	if target == nil {
		return errors.New("未找到与本站域名完全匹配的 Host 路由")
	}
	static, err := yamlTree(files["static.yaml"])
	if err != nil {
		return err
	}
	dynamic, err := yamlTree(files["dynamic.yaml"])
	if err != nil {
		return err
	}
	label := "qingdun-" + strings.ReplaceAll(o.Site, ".", "-")
	want := get(dynamic, "http", "middlewares", label)
	plugin := get(static, "experimental", "localPlugins", "qingdun")
	exp, err := ensureMap(root, "experimental")
	if err != nil {
		return err
	}
	locals, err := ensureMap(exp, "localPlugins")
	if err != nil {
		return err
	}
	mids, err := ensureMap(http, "middlewares")
	if err != nil {
		return err
	}
	refs := get(target, "middlewares")
	if refs == nil {
		refs = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		put(target, "middlewares", refs)
	}
	if refs.Kind != yaml.SequenceNode {
		return errors.New("路由中间件必须是列表")
	}
	dir := filepath.Join(o.Workdir, "plugins-local")
	if old := get(locals, "qingdun"); old != nil {
		src := filepath.Join(dir, "src/local/qingdun/middleware.go")
		if code, e := readFile(src); e != nil || code != files["plugins-local/src/local/qingdun/middleware.go"] || !same(old, plugin) {
			return errors.New("本地插件名称已被占用，停止接入")
		}
	} else {
		if get(root, "experimental", "plugins", "qingdun") != nil {
			return errors.New("同名插件已被占用")
		}
		if st, e := os.Stat(o.Workdir); e != nil || !st.IsDir() {
			return errors.New("未找到 Traefik 实际工作目录")
		}
		p.dir = dir
		for name, s := range files {
			if part, ok := strings.CutPrefix(name, "plugins-local/"); ok {
				p.assets[part] = s
			}
		}
		put(locals, "qingdun", plugin)
		if err = p.saveYAML(o.Config, root); err != nil {
			return err
		}
	}
	p.Summary = "为匹配本站的 Host 路由追加本地中间件，保留原有服务与鉴权顺序。仅检查 YAML 结构"
	for _, ref := range refs.Content {
		if ref.Value != label && ref.Value != label+"@file" {
			continue
		}
		if p.dir == "" && same(get(mids, label), want) {
			p.Existing = true
			return nil
		}
		return errors.New("本站的中间件配置不一致，请检查原有配置")
	}
	if get(mids, label) != nil {
		return errors.New("Traefik 中间件名称已被占用")
	}
	put(mids, label, want)
	refs.Content = append(refs.Content, keyNode(label))
	return p.saveYAML(routePath, dyn)
}
