package gateway

import (
	"errors"
	"fmt"
	"net/netip"
	"qingdun/internal/domain"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type BanStore interface{ SaveBan(domain.Ban) error }
type bucket struct {
	tokens float64
	last   int64
	start  int64
	count  int
	hits   []int64
}
type entry struct {
	net netip.Prefix
	ban domain.Ban
}
type Limits struct {
	mu      sync.Mutex
	active  map[string]*Site
	buckets map[string]*bucket
	bans    map[string]entry
	next    int64
	pending chan domain.Ban
	done    chan struct{}
	db      BanStore
	failed  bool
}

func NewLimits(db BanStore, prior []domain.Ban) *Limits {
	l := &Limits{db: db, buckets: map[string]*bucket{}, bans: map[string]entry{}, pending: make(chan domain.Ban, 256), done: make(chan struct{})}
	for _, b := range prior {
		n, err := Network(b.IP, netip.Addr{})
		if err == nil {
			l.bans[b.ID] = entry{n, b}
		}
	}
	go func() {
		defer close(l.done)
		for b := range l.pending {
			if l.db.SaveBan(b) != nil {
				l.mu.Lock()
				l.failed = true
				l.mu.Unlock()
			}
		}
	}()
	return l
}
func (l *Limits) Close() { close(l.pending); <-l.done }

// Match in-memory bans and counters to the committed snapshot. Never
// discard them during preflight or when a service is simply shutting down.
func (l *Limits) install(sites map[string]*Site) {
	next := make(map[string]*Site, len(sites))
	for _, s := range sites {
		next[s.ID] = s
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for id, b := range l.bans {
		if next[b.ban.Site] == nil {
			delete(l.bans, id)
		}
	}
	for id := range l.active {
		if next[id] != nil {
			continue
		}
		for key := range l.buckets {
			_, rest, _ := strings.Cut(key, "/")
			site, _, _ := strings.Cut(rest, "/")
			if next[site] == nil {
				delete(l.buckets, key)
			}
		}
		break
	}
	l.active = next
}

func (l *Limits) List() ([]domain.Ban, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rows := []domain.Ban{}
	for _, b := range l.bans {
		if b.ban.Until > time.Now().UnixMilli() && b.ban.Ended == 0 {
			rows = append(rows, b.ban)
		}
	}
	slices.SortFunc(rows, func(a, b domain.Ban) int { return int(b.Start - a.Start) })
	return rows, l.failed
}

// Change is serialized with other management commands. Never hold the
// traffic lock while waiting for the configuration writer.
func (l *Limits) save(b domain.Ban) error { l.mu.Unlock(); defer l.mu.Lock(); return l.db.SaveBan(b) }
func (l *Limits) Change(s *Site, b domain.Ban, remove bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if remove {
		v, ok := l.bans[b.ID]
		if !ok || v.ban.Site != s.ID {
			return errors.New("未找到封禁")
		}
		b = v.ban
		b.Ended = time.Now().UnixMilli()
		if err := l.save(b); err != nil {
			return err
		}
		delete(l.bans, b.ID)
		return nil
	}
	n, err := Network(b.IP, s.peer)
	if err != nil {
		return err
	}
	if !slices.Contains(Durations, b.Minutes) || len(l.bans) >= 2048 || len(b.Reason) > 768 {
		return errors.New("请核对时长、原因和封禁数量")
	}
	for _, w := range s.allow {
		if w.Overlaps(n) {
			return errors.New("封禁与本站白名单重叠")
		}
	}
	for _, v := range l.bans {
		if v.ban.Site == s.ID && v.ban.Until > time.Now().UnixMilli() && v.net.Overlaps(n) {
			return errors.New("已有重叠的封禁范围")
		}
	}
	b.Start = time.Now().UnixMilli()
	m, _ := strconv.ParseInt(b.Minutes, 10, 64)
	b.Until = b.Start + 60000*m
	b.Site = s.ID
	b.Auto = false
	b.Ended = 0
	if err := l.save(b); err != nil {
		return err
	}
	l.bans[b.ID] = entry{n, b}
	return nil
}
func (l *Limits) get(key string, now int64) *bucket {
	if now >= l.next {
		l.next = now + 60000
		for id, b := range l.buckets {
			if now-b.last > 3600000 {
				delete(l.buckets, id)
			}
		}
		for id, b := range l.bans {
			if now >= b.ban.Until {
				delete(l.bans, id)
			}
		}
	}
	b := l.buckets[key]
	if b == nil {
		if len(l.buckets) >= 65536 {
			return nil
		}
		b = &bucket{start: now}
		l.buckets[key] = b
	}
	return b
}
func (s *Site) white(ip netip.Addr) bool {
	for _, p := range s.allow {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
func (l *Limits) Check(s *Site, ip netip.Addr, path, client string, d *domain.Event) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := d.Time
	if !s.white(ip) {
		for _, x := range l.bans {
			if x.ban.Site == s.ID && now < x.ban.Until && x.net.Contains(ip) {
				d.Reason = "ip_ban"
				return 403
			}
		}
	}
	d.RateResult = "off"
	addr := ip.String()
	over := func(mode, why string) int {
		d.Findings = append(d.Findings, domain.Finding{Code: why})
		if mode == "block" {
			d.Rate = mode
			d.RateResult = "limited"
			d.Reason = why
			return 429
		}
		d.Rate = mode
		d.RateResult = "would_limit"
		return 0
	}
	if s.Rate != "off" {
		k := fmt.Sprintf("rate/%s/%s/%d/%d/%s", s.ID, d.Route, s.Speed, s.Burst, addr)
		b := l.get(k, now)
		if b == nil {
			return 503
		}
		if b.last == 0 {
			b.tokens = float64(s.Burst)
		} else {
			b.tokens = min(float64(s.Burst), b.tokens+float64(max(0, now-b.last))*float64(s.Speed)/1000)
		}
		b.last = max(b.last, now)
		d.RateResult = "within"
		if b.tokens >= 1 {
			b.tokens--
		} else if code := over(s.Rate, "rate"); code != 0 {
			return code
		}
	}
	if c, ok := s.Extras["cc"]; ok && c.Mode != "off" && domain.Prefix(path, c.Path) {
		group := addr
		if c.Dimension == "path" {
			group += "/" + domain.Hash(path)
		}
		if c.Dimension == "client" && client != "" {
			group = domain.Hash(client)
		}
		b := l.get("cc/"+s.ID+"/"+domain.Hash(c)+"/"+group, now)
		if b == nil {
			return 503
		}
		if now-b.start >= int64(c.Secs)*1000 {
			b.start = now
			b.count = 0
		}
		b.last = now
		b.count++
		if b.count > c.Count {
			return over(c.Mode, "cc")
		}
	}
	return 0
}
func (l *Limits) Attack(s *Site, ip netip.Addr) {
	a := s.IPPolicy.Auto
	if !a.Enabled || s.white(ip) || ip == s.peer {
		return
	}
	n, err := Network(ip.String(), s.peer)
	if err != nil {
		return
	}
	now := time.Now().UnixMilli()
	l.mu.Lock()
	defer l.mu.Unlock()
	// An in-flight request can finish after its snapshot has retired.
	if l.active != nil && l.active[s.ID] != s {
		return
	}
	b := l.get("attack/"+s.ID+"/"+domain.Hash(a)+"/"+ip.String(), now)
	if b == nil {
		l.failed = true
		return
	}
	b.last = now
	span, _ := strconv.ParseInt(a.Span, 10, 64)
	for len(b.hits) > 0 && b.hits[0] <= now-span*60000 {
		b.hits = b.hits[1:]
	}
	b.hits = append(b.hits, now)
	if len(b.hits) < a.Hits {
		return
	}
	b.hits = nil
	for _, v := range l.bans {
		if v.ban.Site == s.ID && v.net.Contains(ip) && v.ban.Until > now {
			return
		}
	}
	if len(l.bans) >= 2048 {
		l.failed = true
		return
	}
	m, _ := strconv.ParseInt(a.Minutes, 10, 64)
	ban := domain.Ban{ID: domain.ID(), IP: ip.String(), Site: s.ID, Start: now, Minutes: a.Minutes, Until: now + m*60000, Auto: true, Reason: "高频攻击自动封禁"}
	l.bans[ban.ID] = entry{n, ban}
	select {
	case l.pending <- ban:
	default:
		l.failed = true
	}
}
func (l *Limits) Reset(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k := range l.buckets {
		if strings.HasPrefix(k, "attack/"+id+"/") {
			delete(l.buckets, k)
		}
	}
}
