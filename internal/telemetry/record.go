// Package telemetry keeps the request path independent of SQLite and raw request data.
package telemetry

import (
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"qingdun/internal/domain"
	"qingdun/internal/storage/sqlite"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

type key struct {
	minute, rev       int64
	site, route, hash string
}
type sample struct {
	site, route string
	dur, ins    int64
	ok          bool
}
type Recorder struct {
	db         *sql.DB
	sourceKey  cipher.AEAD
	writer     string
	queue      chan domain.Event
	stop, done chan struct{}
	lost       atomic.Int64
	mu         sync.Mutex
	counts     map[key]*[12]int
	ring       [8192]sample
	next       int
}

func New(db *sqlite.DB) *Recorder {
	ipKey, err := sourceCipher(db.Dir)
	if err != nil {
		log.Print("无法加载事件加密密钥，仅记录来源标识。请检查密钥目录。", err)
	}
	a := &Recorder{db: db.Events, sourceKey: ipKey, writer: domain.ID(), queue: make(chan domain.Event, 2048), stop: make(chan struct{}), done: make(chan struct{}), counts: make(map[key]*[12]int)}
	go a.run()
	return a
}
func (a *Recorder) Close() { close(a.stop); <-a.done }
func (a *Recorder) Record(e domain.Event) {
	a.mu.Lock()
	k := key{e.Time / 60000 * 60000, e.Rev, e.Site, e.Route, e.Hash}
	n := a.counts[k]
	if n == nil {
		n = &[12]int{}
		a.counts[k] = n
	}
	n[0]++
	n[1]++
	for i, b := range []bool{e.Coverage == "partial", e.Coverage == "not_run", e.Advice == "deny" && e.Action == "forward", e.Action == "block", e.RateResult == "would_limit", e.Action == "limit", e.Action == "reject", e.Action == "error", e.Action == "forward", e.Origin == 403} {
		if b {
			n[i+2]++
		}
	}
	a.ring[a.next] = sample{e.Site, e.Route, e.Duration, e.Inspect, e.Coverage == "complete"}
	a.next = (a.next + 1) % len(a.ring)
	a.mu.Unlock()
	if len(e.Findings) == 0 && e.Action == "forward" && (e.Outcome == "upstream" || e.Reason == "nginx_allow") && e.Origin < 400 && e.RateResult != "would_limit" && e.Advice == "allow" {
		return
	}
	select {
	case a.queue <- e:
	default:
		a.lost.Add(1)
	}
}

type Perf struct {
	Site, Route            string
	N, Checked             int
	P50, P95, P99, Total95 int64
}

func (a *Recorder) Performance() []Perf {
	a.mu.Lock()
	buf := a.ring
	a.mu.Unlock()
	type timings struct{ all, checked []int64 }
	groups := map[[2]string]*timings{}
	for _, v := range buf {
		if v.site == "" {
			continue
		}
		k := [2]string{v.site, v.route}
		t := groups[k]
		if t == nil {
			t = &timings{}
			groups[k] = t
		}
		t.all = append(t.all, v.dur)
		if v.ok {
			t.checked = append(t.checked, v.ins)
		}
	}
	result := []Perf{}
	for k, t := range groups {
		slices.Sort(t.all)
		slices.Sort(t.checked)
		pct := func(s []int64, q int) int64 {
			if len(s) == 0 {
				return 0
			}
			return s[(len(s)*q+99)/100-1]
		}
		result = append(result, Perf{k[0], k[1], len(t.all), len(t.checked), pct(t.checked, 50), pct(t.checked, 95), pct(t.checked, 99), pct(t.all, 95)})
	}
	slices.SortFunc(result, func(x, y Perf) int { return y.N - x.N })
	return result
}
func (a *Recorder) Lost() int64 { return a.lost.Load() }
func (a *Recorder) run() {
	defer close(a.done)
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	clean := time.NewTicker(time.Hour)
	defer clean.Stop()
	buf := make([]domain.Event, 0, 128)
	var prev int64
	flush := func(rollup bool) {
		var counters map[key]*[12]int
		if rollup {
			a.mu.Lock()
			counters = a.counts
			a.counts = map[key]*[12]int{}
			a.mu.Unlock()
		}
		lost := a.lost.Load()
		if len(buf)+len(counters) == 0 && prev == lost {
			return
		}
		if err := a.write(buf, counters, lost-prev); err != nil {
			log.Print("事件批次未保存，已标记缺口", err)
			a.lost.Add(int64(max(1, len(buf))))
		} else {
			prev = lost
		}
		buf = buf[:0]
	}
	for {
		select {
		case e := <-a.queue:
			buf = append(buf, e)
			if len(buf) == cap(buf) {
				flush(false)
			}
		case <-tick.C:
			flush(true)
		case <-clean.C:
			now := time.Now().UnixMilli()
			a.db.Exec("delete from decisions where request_id in (select request_id from decisions where started_ms<? limit 5000)", now-7*86400000)
			a.db.Exec("delete from minute_stats where minute_ms<?", now-14*86400000)
		case <-a.stop:
			for len(a.queue) > 0 {
				buf = append(buf, <-a.queue)
				if len(buf) == cap(buf) {
					flush(false)
				}
			}
			flush(true)
			return
		}
	}
}
func (a *Recorder) write(rows []domain.Event, counts map[key]*[12]int, lost int64) error {
	t, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer t.Rollback()
	exec := func(q string, v ...any) {
		if err == nil {
			_, err = t.Exec(q, v...)
		}
	}
	for _, e := range rows {
		exec("insert into decisions values(?,?,?,?,?,?,?,?,?,?,?,null,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", e.ID, e.Time, e.Duration, e.Rev, sqlite.Null(e.Site), sqlite.Null(e.Route), e.Method, e.Media, e.Client, sqlite.Null(a.sealSource(e)), sqlite.Null(e.Hash), sqlite.Null(e.Mode), sqlite.Null(e.Rate), e.Hard, e.RateResult, e.Coverage, e.Stage, e.Advice, sqlite.Null(e.Interrupt), e.Score, e.Action, sqlite.Null(e.Local), sqlite.Null(e.Origin), sqlite.Null(e.Sent), e.Outcome, e.Reason)
		for _, id := range e.Grants {
			exec("insert into decision_grants values(?,?,?)", e.ID, id, "selected")
		}
		exec("insert into timings values(?,?,?,?)", e.ID, e.Inspect, e.Body, sqlite.JSON(e.Findings))
		for i, f := range e.Findings {
			id, _ := strconv.Atoi(f.Rule)
			category := "other"
			if id == 911100 {
				category = "method"
			} else if id > 0 {
				category = "content"
			}
			exec("insert into findings values(?,?,?,?,?,?,?,?)", e.ID, i, category, f.Code, sqlite.Null(id), sqlite.Null(f.Phase), sqlite.Null(f.Source), sqlite.Null(f.Field))
		}
	}
	for k, n := range counts {
		exec(`INSERT INTO minute_stats VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
  ON CONFLICT DO UPDATE SET sample_no=sample_no+excluded.sample_no,total=total+excluded.total,partial=partial+excluded.partial,
  not_run=not_run+excluded.not_run,would_block=would_block+excluded.would_block,blocked=blocked+excluded.blocked,
  would_limit=would_limit+excluded.would_limit,limited=limited+excluded.limited,rejected=rejected+excluded.rejected,
  errors=errors+excluded.errors,forwarded=forwarded+excluded.forwarded,origin_403=origin_403+excluded.origin_403`,
			k.minute, a.writer, k.rev, k.site, k.route, k.hash, n[0], n[1], n[2], n[3], n[4], n[5], n[6], n[7], n[8], n[9], n[10], n[11])
	}
	if lost > 0 {
		ts := time.Now().UnixMilli()
		exec("insert into loss_windows values(?,?,?,'queue_or_storage',?,'both')", domain.ID(), ts, ts, lost)
	}
	if err != nil {
		return fmt.Errorf("保存事件 %w", err)
	}
	return t.Commit()
}
func (a *Recorder) Events(site, id string) ([]domain.Event, error) {
	rows, err := a.db.Query(`select request_id,started_ms,duration_us,rev,coalesce(site_id,''),coalesce(route_id,''),method,media_type,coalesce(client_tag,''),coalesce(edge_ref,''),coalesce(policy_hash,''),coalesce(rule_mode,''),coalesce(rate_mode,''),hard_check,rate_result,coverage,stage,advice,coalesce(interrupt_rule,0),score,action,coalesce(local_status,0),coalesce(origin_status,0),coalesce(sent_status,0),outcome,reason_code,inspect_us,body_bytes,findings_json,(select json_group_array(grant_id) from decision_grants g where g.request_id=decisions.request_id) from decisions join timings using(request_id) where (?='' or site_id=?) and (?='' or request_id=?) order by started_ms desc limit 200`, site, site, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Event{}
	for rows.Next() {
		var e domain.Event
		var raw, refs, edgeRef string
		if err = rows.Scan(&e.ID, &e.Time, &e.Duration, &e.Rev, &e.Site, &e.Route, &e.Method, &e.Media, &e.Client, &edgeRef, &e.Hash, &e.Mode, &e.Rate, &e.Hard, &e.RateResult, &e.Coverage, &e.Stage, &e.Advice, &e.Interrupt, &e.Score, &e.Action, &e.Local, &e.Origin, &e.Sent, &e.Outcome, &e.Reason, &e.Inspect, &e.Body, &raw, &refs); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(refs), &e.Grants); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &e.Findings); err != nil {
			return nil, err
		}
		e.SourceIP = a.openSource(e, edgeRef)
		out = append(out, e)
	}
	return out, rows.Err()
}

type Stat struct {
	Site                                                      string
	Time                                                      int64
	Counts                                                    [4]int64
	NotRun, Partial, Errors, Origin403, Forwarded, WouldLimit int64
}

func (a *Recorder) Stats(site string) ([]Stat, error) {
	rows, err := a.db.Query(`select site_id,minute_ms,sum(total),sum(blocked),sum(would_block),sum(limited),sum(not_run),sum(partial),sum(errors),sum(origin_403),sum(forwarded),sum(would_limit) from minute_stats where minute_ms>=? and (?='' or site_id=?) group by site_id,minute_ms order by minute_ms desc limit 30000`, time.Now().UnixMilli()-14*86400000, site, site)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Stat{}
	for rows.Next() {
		var s Stat
		if err = rows.Scan(&s.Site, &s.Time, &s.Counts[0], &s.Counts[1], &s.Counts[2], &s.Counts[3], &s.NotRun, &s.Partial, &s.Errors, &s.Origin403, &s.Forwarded, &s.WouldLimit); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
