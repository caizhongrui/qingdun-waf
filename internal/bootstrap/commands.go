package bootstrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	setup "qingdun/internal/connect"
	"qingdun/internal/domain"
	"qingdun/internal/gateway"
	"qingdun/internal/storage/sqlite"
	"strconv"
	"strings"
	"time"
)

// Read a document on the CLI side. The service never resolves a caller's file path.
type cliRequest struct {
	Verb          string
	Site, Adapter string
	Base          int64
	Source        int64
	Reason        string
	Confirm       bool
	Document      domain.Document
}

func Command(dir, verb, arg string, base int64, reason string, confirm bool) error {
	v := cliRequest{Verb: verb, Base: base, Reason: reason, Confirm: confirm}
	if verb == "apply" || verb == "check" {
		file, err := os.Open(arg)
		if err != nil {
			return err
		}
		defer file.Close()
		raw, err := io.ReadAll(io.LimitReader(file, (2<<20)+1))
		if err != nil || len(raw) > 2<<20 {
			return errors.New("配置读取失败或超过 2 MiB")
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err = dec.Decode(&v.Document); err != nil || dec.Decode(&struct{}{}) != io.EOF {
			return errors.New("请提供仅包含 sites 与 plans 的完整配置文档")
		}
	}
	if verb == "rollback" {
		n, e := strconv.ParseInt(strings.TrimPrefix(arg, "R"), 10, 64)
		if e != nil || n < 1 {
			return errors.New("请填写回滚版本")
		}
		v.Source = n
	}
	if (verb == "apply" || verb == "rollback") && base < 0 {
		return errors.New("请提供 --base 当前配置版本，首次使用 0")
	}
	return Client(dir, sqlite.JSON(v))
}
func Connect(dir string, o setup.Options, port int) error {
	var state setup.State
	if o.External || o.Output != "" && o.Adapter != "" && o.Site != "" {
		state.Port = port
	} else {
		raw, err := localReply(dir, sqlite.JSON(cliRequest{Verb: "connections"}))
		if err != nil {
			return fmt.Errorf("请先启动轻盾服务或指定正确的 -data 目录。%w", err)
		}
		if err = json.Unmarshal(raw, &state); err != nil {
			return err
		}
	}
	return setup.Run(o, state, func(site, adapter string) error {
		return Client(dir, sqlite.JSON(cliRequest{Verb: "enroll", Site: site, Adapter: adapter}))
	})
}

func (a *Admin) command(raw string) (string, error) {
	var v cliRequest
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return "", errors.New("命令格式错误")
	}
	s := a.Service
	if v.Verb == "panel-preview" || v.Verb == "panel-apply" {
		return a.panelCommand(v)
	}
	if v.Verb == "enroll" {
		s.Mu.Lock()
		n := 1
		for _, old := range s.Doc.Sites {
			if old.Host == v.Site {
				s.Mu.Unlock()
				return "", errors.New("站点已存在，请重新预览")
			}
			if id, err := strconv.Atoi(strings.TrimPrefix(old.ID, "s")); err == nil && id >= n {
				n = id + 1
			}
		}
		site := domain.Site{ID: fmt.Sprintf("s%d", n), Host: v.Site, Entry: v.Adapter, Kind: "普通网站", Mode: "observe", Rate: "off", Limit: 1024, Speed: 30, Burst: 60,
			Methods: []string{"GET", "HEAD", "POST", "OPTIONS"}, Builtin: domain.Catalog, Routes: []domain.Route{}, Proxy: "127.0.0.1", IPPolicy: domain.IPPolicy{Allow: []domain.Allow{}}}
		if !site.Plugin() {
			s.Mu.Unlock()
			return "", errors.New("接入方式无效")
		}
		v.Document = s.Doc
		v.Document.Sites = append(append([]domain.Site{}, s.Doc.Sites...), site)
		v.Base = s.Gate.Rev()
		s.Mu.Unlock()
		v.Verb = "apply"
		v.Reason = "自动接入 " + v.Site
	}
	switch v.Verb {
	case "connections":
		s.Mu.Lock()
		defer s.Mu.Unlock()
		status := setup.State{Port: s.Options.Proxy, Bind: s.Options.Bind}
		for _, site := range s.Doc.Sites {
			status.Sites = append(status.Sites, setup.Registered{Host: site.Host, Entry: site.Entry, Proxy: site.Proxy})
		}
		return sqlite.JSON(status) + "\n", nil
	case "doctor", "status", "export":
		s.Mu.Lock()
		defer s.Mu.Unlock()
		if v.Verb == "export" {
			return sqlite.JSON(s.Doc) + "\n", nil
		}
		rev, stable, err := s.DB.Head()
		if err != nil {
			return "", err
		}
		var text strings.Builder
		fmt.Fprintf(&text, "轻盾 WAF · 目标 R%d · 运行 R%d · 稳定 R%d · 事件缺口 %d\n", rev, s.Gate.Rev(), stable, a.Log.Lost())
		gs, err := s.DB.Grants(rev)
		if err != nil {
			return "", err
		}
		for _, site := range s.Doc.Sites {
			fmt.Fprintf(&text, "%s  %s  规则 %s  限流 %s  内置 %d 条\n", site.Host, site.Entry, site.Mode, site.Rate, len(site.Builtin))
			for _, g := range gs {
				if g.Site == site.ID && g.Active(time.Now().UnixMilli()) {
					fmt.Fprintf(&text, "  %s  %s  截止 %s\n", g.Kind, g.Path, time.UnixMilli(g.Until).Format(time.RFC3339))
				}
			}
		}
		if v.Verb == "doctor" {
			x, err := gateway.Build(s.Doc, s.Options, s.DB, nil)
			if err != nil {
				return "", err
			}
			x.Close()
			text.WriteString("已检查当前配置、证书、规则编译和转发目标连接。\n")
		}
		return text.String(), nil
	case "apply", "rollback", "check":
		epoch, err := s.DB.Epoch()
		if err != nil {
			return "", err
		}
		if v.Verb == "check" {
			v.Base = s.Gate.Rev()
		}
		if v.Verb == "rollback" && v.Source < 1 {
			return "", errors.New("缺少历史版本")
		}
		if v.Reason == "" {
			v.Reason = "本机 CLI " + v.Verb
		}
		c := sqlite.Change{Base: v.Base, Epoch: epoch, Source: v.Source, Reason: v.Reason, Label: "本机 CLI " + v.Verb, Document: v.Document, Acknowledge: v.Confirm}
		res, err := s.Apply(c, "")
		if err != nil {
			return "", err
		}
		if v.Verb == "check" {
			return fmt.Sprintf("预检通过 · %d 个站点 · %d 项自定义策略 · %s\n", len(v.Document.Sites), len(v.Document.Plans), res.Check), nil
		}
		c.Check = res.Check
		res, err = s.Apply(c, domain.ID())
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("R%d · %s\n", res.Rev, res.State), nil
	default:
		return "", errors.New("未知命令")
	}
}
