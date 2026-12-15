package bootstrap

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"qingdun/internal/app/release"
	"qingdun/internal/domain"
	"qingdun/internal/gateway"
	"qingdun/internal/policy"
	"qingdun/internal/storage/sqlite"
	"qingdun/internal/telemetry"
	"qingdun/internal/update"
	"qingdun/prototype"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Admin struct {
	offersMu                              sync.Mutex
	offers                                map[string]networkOffer
	dockerMu                              sync.Mutex
	connector, panelConnector             net.Conn
	proxy                                 proxyPreview // protected by Service.Mu
	Service                               *release.Service
	Log                                   *telemetry.Recorder
	mu                                    sync.Mutex
	code, sid, csrf, sessionHost, machine string
	access                                atomic.Pointer[consolePolicy]
	until, session, resetUntil, retryAt   time.Time
	denied                                int
}

func NewAdmin(s *release.Service, l *telemetry.Recorder) (*Admin, error) {
	a := &Admin{Service: s, Log: l}
	if err := a.initAccess(); err != nil {
		return nil, fmt.Errorf("无法加载控制台访问设置 %w", err)
	}
	return a, nil
}
func (a *Admin) Issue() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.until = time.Now().Add(5 * time.Minute)
	a.code = domain.ID()
	msg := "轻盾 WAF · " + consoleURL(a.Service.Options) + "\n一次性登录码（5 分钟内有效） " + a.code + "\n"
	if a.Service.Options.AdminBind == "" && a.Service.Options.AdminHost == "" {
		msg += fmt.Sprintf("远程访问时，将 127.0.0.1 换成服务器 IP，保留管理端口 %d。", a.Service.Options.Admin)
	}
	if a.Service.Options.AdminCert == "" {
		msg += "当前为 HTTP，请在不可信网络访问前配置 HTTPS。"
	}
	return msg + "\n"
}
func equal(x, y string) bool { return x != "" && subtle.ConstantTimeCompare([]byte(x), []byte(y)) == 1 }
func (a *Admin) auth(r *http.Request) (string, bool) {
	c, err := r.Cookie("qd_session")
	if err != nil {
		return "", false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !strings.EqualFold(a.sessionHost, r.Host) || time.Now().After(a.session) || !equal(a.sid, c.Value) || r.Method != "GET" && !equal(a.csrf, r.Header.Get("X-CSRF-Token")) {
		return "", false
	}
	a.session = time.Now().Add(30 * time.Minute)
	return a.csrf, true
}
func send(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func bad(w http.ResponseWriter, code int, msg string) { send(w, code, map[string]string{"error": msg}) }
func read(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(&struct{}{}) != io.EOF {
		bad(w, 400, "数据格式错误，请核对参数")
		return false
	}
	return true
}
func (a *Admin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	peer, peerErr := netip.ParseAddrPort(r.RemoteAddr)
	ip := peer.Addr().WithZone("").Unmap()
	if peerErr != nil || !a.access.Load().allows(ip) {
		const denied = "当前 IP 无权访问控制台，请联系管理员检查控制台白名单。"
		if r.Method == "GET" && r.URL.Path == "/" {
			http.Error(w, denied, http.StatusForbidden)
			return
		}
		bad(w, http.StatusForbidden, denied)
		return
	}
	if !a.validOrigin(r) {
		bad(w, 403, "控制台地址或请求来源不匹配，请使用服务器 IP 或已配置的控制台域名。")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if r.Method == "POST" && r.URL.Path == "/api/v1/session" {
		a.login(w, r)
		return
	}
	token, ok := a.auth(r)
	if r.Method == "GET" && r.URL.Path == "/" {
		enabled, err := a.Service.DB.HasPassword()
		if err != nil {
			bad(w, 503, "无法读取管理员账号设置")
			return
		}
		prototype.Page(w, ok, enabled, a.Service.Options.Docker)
		return
	}
	if !ok {
		bad(w, 401, "请重新登录")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	if path == r.URL.Path {
		http.NotFound(w, r)
		return
	}
	if path == "session" {
		a.sessionState(w, r, token)
		return
	}
	if path == "console-access" {
		a.consoleAccess(w, r, token, ip)
		return
	}
	if path == "password" && r.Method == "POST" {
		a.changePassword(w, r, token)
		return
	}
	s := a.Service
	write := r.Method != "GET"
	key := r.Header.Get("Idempotency-Key")
	if write && path != "checks" && path != "match" && (!policy.Key.MatchString(key) || len(key) < 12) {
		bad(w, 400, "缺少命令号")
		return
	}
	var out any
	var err error
	code := 200
	switch r.Method + " " + path {
	case "GET updates":
		latest, e := update.Latest(r.Context())
		if e != nil {
			bad(w, 502, e.Error())
			return
		}
		out = map[string]any{"version": latest.Version, "available": update.Newer(latest.Version, update.Version), "compatible": latest.Compatible()}
	case "PUT auto-update":
		if !a.canConnect(r, ip.IsLoopback()) {
			bad(w, 403, "请通过 HTTPS 或本机控制台设置自动升级")
			return
		}
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		if !read(w, r, &req) {
			return
		}
		if req.Enabled == nil {
			bad(w, 400, "请选择是否开启自动升级")
			return
		}
		s.Mu.Lock()
		prior := update.Enabled()
		err = update.SetEnabled(*req.Enabled)
		if err == nil {
			detail := "关闭自动升级"
			if *req.Enabled {
				detail = "开启自动升级"
			}
			_, err = s.DB.Config.Exec("INSERT INTO audit_log(actor,step,reason_code,summary,at_ms) VALUES('local','accepted','auto_update',?,?)", detail, time.Now().UnixMilli())
			if err != nil {
				if restoreErr := update.SetEnabled(prior); restoreErr != nil {
					err = errors.New("保存操作记录和恢复升级设置失败，请刷新核对开关状态")
				}
			}
		}
		out = map[string]bool{"enabled": update.Enabled()}
		s.Mu.Unlock()
	case "POST nginx-panel":
		a.detectPanel(w, r, ip.IsLoopback())
		return
	case "POST nginx-network":
		a.joinNginxNetwork(w, r, ip.IsLoopback(), token)
		return
	case "POST nginx-containers":
		a.listNginx(w, r, ip.IsLoopback())
		return
	case "POST proxy-connect":
		a.proxyConnect(w, r, token, ip.IsLoopback())
		return
	case "GET traffic":
		// Verification polls only the selected site's timestamp, not events or IPs.
		id := r.URL.Query().Get("siteId")
		s.Mu.Lock()
		for _, site := range s.Doc.Sites {
			if site.ID == id {
				out = map[string]int64{"runningRev": s.Gate.Rev(), "lastSeen": s.Gate.LastInspection(site.Host)}
				break
			}
		}
		s.Mu.Unlock()
		if out == nil {
			bad(w, 404, "找不到该站点，请刷新站点列表")
			return
		}
	case "GET status", "GET diagnostics":
		out, err = a.status(path == "status")
	case "PUT docker-access":
		var req release.DockerChange
		if !read(w, r, &req) {
			return
		}
		out, err = s.ChangeDockerAccess(r.Context(), req)
	case "GET stats":
		out, err = a.Log.Stats(r.URL.Query().Get("siteId"))
	case "GET events":
		out, err = a.Log.Events(r.URL.Query().Get("siteId"), "")
	case "GET audit":
		out, err = a.audit()
	case "GET cases":
		out, err = a.cases()
	case "POST cases":
		out, err = a.caseAction(w, r, key, "")
		if out == nil && err == nil {
			return
		}
	case "POST certificates":
		var req struct{ Host, Cert, Key string }
		if !read(w, r, &req) {
			return
		}
		var id string
		id, err = s.DB.Import([]byte(req.Cert), []byte(req.Key), req.Host)
		if err == nil {
			pair, e := s.DB.Certificate(id, req.Host)
			if e != nil {
				err = e
			} else {
				out = map[string]any{"certId": id, "until": pair.Leaf.NotAfter.UnixMilli()}
			}
		}
	case "POST bans", "DELETE bans":
		var b domain.Ban
		if !read(w, r, &b) {
			return
		}
		if r.Method == "POST" {
			b.ID = key
		}
		err = s.Ban(b, r.Method == "DELETE")
		out = map[string]string{"id": b.ID}
	case "POST checks", "POST releases", "POST rollbacks":
		var req sqlite.Change
		if !read(w, r, &req) {
			return
		}
		if path == "checks" {
			key = ""
		} else if (path == "rollbacks") != (req.Source > 0) {
			bad(w, 400, "版本来源不符")
			return
		}
		var result release.Result
		result, err = s.Apply(req, key)
		out = result
		if result.State == "pending" {
			code = 202
		}
	case "POST match":
		var req struct {
			Rules        []domain.Rule
			Method, Path string
			Fields       map[string]string
			Refs         []string
		}
		if !read(w, r, &req) {
			return
		}
		if len(req.Rules) > 200 || len(req.Fields) > 1000 {
			bad(w, 400, "测试规模过大")
			return
		}
		v := policy.Input{Method: req.Method, Path: req.Path, Headers: http.Header{}, Query: url.Values{}, JSON: map[string]string{}, Refs: map[string]bool{}}
		for k, val := range req.Fields {
			src, name, _ := strings.Cut(k, ":")
			switch src {
			case "header":
				v.Headers.Set(name, val)
			case "query":
				v.Query.Set(name, val)
			case "json":
				v.JSON[name] = val
			}
		}
		for _, id := range req.Refs {
			v.Refs[id] = true
		}
		rows := []map[string]any{}
		for _, rule := range req.Rules {
			rule.ID = "Utest"
			rule.Name = "测试"
			if rule.Action == "" {
				rule.Action = "observe"
			}
			m, e := policy.Compile(rule)
			if e != nil {
				bad(w, 400, e.Error())
				return
			}
			hit, items := m.Match(v)
			rows = append(rows, map[string]any{"hit": hit, "items": items})
		}
		out = rows
	default:
		if r.Method == "GET" && strings.HasPrefix(path, "revisions/") {
			rev, _ := strconv.ParseInt(strings.TrimPrefix(path, "revisions/"), 10, 64)
			out, err = s.DB.Load(rev)
		} else if r.Method == "GET" && strings.HasPrefix(path, "events/") {
			out, err = a.Log.Events("", strings.TrimPrefix(path, "events/"))
		} else if r.Method == "POST" && strings.HasPrefix(path, "cases/") && strings.HasSuffix(path, "/conclusion") {
			out, err = a.caseAction(w, r, key, strings.TrimSuffix(strings.TrimPrefix(path, "cases/"), "/conclusion"))
			if out == nil && err == nil {
				return
			}
		} else {
			bad(w, 404, "管理操作不存在")
			return
		}
	}
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "SQL") || strings.Contains(msg, "constraint") || strings.Contains(msg, "sql:") {
			msg = "存储校验失败，未提交修改"
		}
		var fault *gateway.SiteFieldError
		if errors.As(err, &fault) {
			send(w, 422, map[string]string{"field": fault.Field, "site": fault.Site, "error": msg})
			return
		}
		if errors.Is(err, release.Conflict) {
			bad(w, 409, msg)
		} else {
			bad(w, 422, msg)
		}
		return
	}
	send(w, code, out)
}
func (a *Admin) status(showSourceIP bool) (any, error) {
	s := a.Service
	s.Mu.Lock()
	defer s.Mu.Unlock()
	rev, stable, err := s.DB.Head()
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Config.Query("select rev,label,reason,created_ms,document,(select json_group_array(grant_id) from revision_grants m where m.rev=documents.rev) from documents join revisions using(rev) order by rev desc limit 25")
	if err != nil {
		return nil, err
	}
	history := []map[string]any{}
	for rows.Next() {
		var n, at int64
		var label, reason, doc, refs string
		if err = rows.Scan(&n, &label, &reason, &at, &doc, &refs); err != nil {
			rows.Close()
			return nil, err
		}
		history = append(history, map[string]any{"n": n, "ids": json.RawMessage(refs), "label": label, "reason": reason, "time": at, "doc": json.RawMessage(doc)})
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	bans, unhealthy := s.Gate.Limits.List()
	events, err := a.Log.Events("", "")
	if err != nil {
		return nil, err
	}
	if !showSourceIP {
		for i := range events {
			events[i].SourceIP = ""
		}
	}
	stats, err := a.Log.Stats("")
	if err != nil {
		return nil, err
	}
	cases, err := a.cases()
	if err != nil {
		return nil, err
	}
	epoch, err := s.DB.Epoch()
	if err != nil {
		return nil, err
	}
	gs, err := s.DB.Grants(rev)
	if err != nil {
		return nil, err
	}
	ids := map[string]string{}
	keys, err := s.DB.Config.Query("SELECT DISTINCT path,route_id FROM routes WHERE rev IN (SELECT rev FROM revisions ORDER BY rev DESC LIMIT 25)")
	if err != nil {
		return nil, err
	}
	defer keys.Close()
	for keys.Next() {
		var path, id string
		if err = keys.Scan(&path, &id); err != nil {
			return nil, err
		}
		ids[path] = id
	}
	if err = keys.Err(); err != nil {
		return nil, err
	}
	expires := map[string]int64{}
	inspected := map[string]int64{}
	for _, site := range s.Doc.Sites {
		inspected[site.ID] = s.Gate.LastInspection(site.Host)
		if site.Entry != "direct" {
			continue
		}
		var until int64
		if err = s.DB.Config.QueryRow("select not_after_ms from certificates where cert_id=?", site.Cert).Scan(&until); err != nil {
			return nil, err
		}
		expires[site.ID] = until
	}
	// Only default to the container picker if the host launcher is linked.
	// Avoid waiting for a Docker operation just to refresh the dashboard.
	linked := false
	if s.Options.Docker && a.dockerMu.TryLock() {
		linked = a.connector != nil
		a.dockerMu.Unlock()
	}
	return map[string]any{"version": update.Version, "managedUpdates": update.Managed(), "autoUpdate": update.Managed() && update.Enabled(), "inspected": inspected, "dockerLinked": linked, "expiry": expires, "routeIDs": ids, "document": s.Doc, "history": history, "targetRev": rev, "stableRev": stable, "runningRev": s.Gate.Rev(), "grants": gs, "authEpoch": epoch, "events": events, "stats": stats, "perf": a.Log.Performance(), "lost": a.Log.Lost(), "bans": bans, "banWarning": unhealthy, "cases": cases, "os": runtime.GOOS, "detectorHint": detectorHint(s.Options), "dockerAccess": s.DockerApplications(), "accessEnabled": a.access.Load().Enabled, "options": s.Options}, nil
}
func (a *Admin) cases() ([]map[string]any, error) {
	rows, err := a.Service.DB.Config.Query(`select case_id,request_id,owner,status,evidence,edit_no,site_id,method,rev,coalesce(t.rule_key,cast(rule_id as text),''),first_ms,coalesce(route_id,'default'),coalesce(field_alias,''),coalesce(t.reason_code,''),hits from review_cases left join review_targets t using(case_id) order by status in ('open','needs_sample') desc, last_ms desc limit 500`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []map[string]any{}
	for rows.Next() {
		var id, event, owner, status, evidence, site, method, route, rule, field, reason string
		var edit, rev, hits, ts int64
		if err = rows.Scan(&id, &event, &owner, &status, &evidence, &edit, &site, &method, &rev, &rule, &ts, &route, &field, &reason, &hits); err != nil {
			return nil, err
		}
		result = append(result, map[string]any{"id": id, "event": event, "owner": owner, "status": status, "comment": evidence, "editNo": edit, "site": site, "method": method, "version": rev, "rule": rule, "field": field, "reason": reason, "hits": hits, "time": ts, "route": route})
	}
	return result, rows.Err()
}
func (a *Admin) caseAction(w http.ResponseWriter, r *http.Request, key, id string) (any, error) {
	var v struct {
		RequestID, Owner, Status, Comment string
		Ordinal                           int
	}
	if !read(w, r, &v) {
		return nil, nil
	}
	s := a.Service
	s.Mu.Lock()
	defer s.Mu.Unlock()
	db := s.DB.Config
	now := time.Now().UnixMilli()
	var e domain.Event
	if id == "" {
		ev, err := a.Log.Events("", v.RequestID)
		if err != nil || len(ev) != 1 || len(v.Owner) == 0 || len(v.Owner) > 128 || v.Ordinal < 0 || v.Ordinal >= len(ev[0].Findings) {
			return nil, fmt.Errorf("请选择要复核的规则或检查项，并填写负责人")
		}
		e = ev[0]
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	hash := domain.Hash([]any{id, v, r.Header.Get("If-Match")})
	var prev, ref string
	if tx.QueryRow("select payload_hash,result_ref from commands where command_id=?", key).Scan(&prev, &ref) == nil {
		if prev != hash {
			return nil, release.Conflict
		}
		return ref, nil
	}
	if id == "" {
		f := e.Findings[v.Ordinal]
		rule, _ := strconv.Atoi(f.Rule)
		cat := "other"
		if rule > 0 {
			cat = "content"
		}
		if rule == 911100 {
			cat = "method"
		}
		group := domain.Hash([]any{e.Site, e.Rev, e.Route, e.Method, e.Media, f.Rule, f.Code, f.Field, f.Source})
		if tx.QueryRow("select case_id from review_cases where group_hash=? and status in ('open','needs_sample')", group).Scan(&id) == nil {
			_, err = tx.Exec("update review_cases set hits=hits+1,last_ms=?,edit_no=edit_no+1 where case_id=?", now, id)
		} else {
			id = domain.ID()
			route := e.Route
			if route == "default" {
				route = ""
			}
			_, err = tx.Exec(`insert into review_cases values(?,?,?,?,?,?,?,?,?,?,?,?,?,'open','',1,?,?,1)`, id, e.Rev, e.Site, sqlite.Null(route), e.Method, e.Media, e.ID, cat, sqlite.Null(rule), sqlite.Null(f.Source), sqlite.Null(f.Field), group, v.Owner, now, now)
			if err == nil {
				_, err = tx.Exec("insert into review_targets values(?,?,?)", id, f.Rule, f.Code)
			}
		}
	} else {
		if v.Comment == "" || len(v.Comment) > 512 || v.Status != "false_positive" && v.Status != "upheld" && v.Status != "needs_sample" {
			return nil, errors.New("请选择复核结论，并填写已隐藏敏感信息的判断依据")
		}
		edit, _ := strconv.Atoi(strings.Trim(r.Header.Get("If-Match"), "\""))
		res, e := tx.Exec("update review_cases set status=?,evidence=?,edit_no=edit_no+1,last_ms=? where case_id=? and edit_no=? and status in ('open','needs_sample')", v.Status, v.Comment, now, id, edit)
		if e != nil {
			return nil, e
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil, release.Conflict
		}
	}
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec("insert into commands values(?,'local','review',?,?,?)", key, hash, id, now); err != nil {
		return nil, err
	}
	if _, err = tx.Exec("insert into audit_log(command_id,actor,step,reason_code,summary,at_ms) values(?,'local','accepted','review',?,?)", key, id, now); err != nil {
		return nil, err
	}
	return id, tx.Commit()
}

func (a *Admin) audit() ([]map[string]any, error) {
	rows, err := a.Service.DB.Config.Query(`select actor, step,reason_code,coalesce(to_rev,0),coalesce(d.label,summary),at_ms from audit_log a left join documents d on d.rev=a.to_rev order by audit_id desc limit 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var actor, step, reason, summary string
		var rev, at int64
		if err = rows.Scan(&actor, &step, &reason, &rev, &summary, &at); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"actor": actor, "step": step, "reason": reason, "rev": rev, "summary": summary, "at": at})
	}
	return out, rows.Err()
}

// The fallback host command can suggest an address only on a single private network.
func detectorHint(o domain.Options) string {
	if !o.Docker {
		return ""
	}
	if o.Bind != "0.0.0.0" {
		if a, e := netip.ParseAddr(o.Bind); e == nil && a.Is4() && a.IsPrivate() {
			return o.Bind
		}
		return ""
	}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	hint := ""
	for _, address := range addresses {
		prefix, e := netip.ParsePrefix(address.String())
		if e == nil && prefix.Addr().Is4() && prefix.Addr().IsPrivate() {
			if hint != "" {
				return ""
			}
			hint = prefix.Addr().String()
		}
	}
	return hint
}
