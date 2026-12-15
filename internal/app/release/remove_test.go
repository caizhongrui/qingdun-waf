package release

import (
	"net/netip"
	"qingdun/internal/domain"
	"qingdun/internal/gateway"
	"qingdun/internal/storage/sqlite"
	"slices"
	"testing"
	"time"
)

func TestRemoveSite(t *testing.T) {
	db, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	opts := domain.Options{Bind: "127.0.0.1", Proxy: free(t)}
	start := func() *Service {
		bans, err := db.Bans()
		if err != nil {
			t.Fatal(err)
		}
		s := New(db, gateway.New(gateway.NewLimits(db, bans), nil), opts)
		if err := s.Recover(); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := start()
	defer func() { s.Bindings.Close() }()
	publish := func(c sqlite.Change) int64 {
		t.Helper()
		c.Base, c.Label, c.Reason = s.Gate.Rev(), "测试发布", "站点管理"
		check, err := s.Apply(c, "")
		if err != nil {
			t.Fatal(err)
		}
		c.Check = check.Check
		res, err := s.Apply(c, domain.ID())
		if err != nil || res.State != "confirmed" {
			t.Fatal(res, err)
		}
		return res.Rev
	}
	a := domain.Site{ID: "s1", Host: "a.example.test", Entry: "nginx", Proxy: "127.0.0.1",
		Kind: "普通网站", Mode: "observe", Rate: "off", Speed: 15, Burst: 30, Limit: 64,
		Methods: []string{"GET"}, Routes: []domain.Route{}, Builtin: []string{},
		IPPolicy: domain.IPPolicy{Allow: []domain.Allow{}, Auto: domain.Auto{Enabled: true, Hits: 1, Span: "1", Minutes: "15"}}}
	b := a
	b.ID, b.Host = "s2", "b.example.test"
	doc := domain.Document{Sites: []domain.Site{a, b}, Plans: []domain.Plan{
		{ID: "P1", Local: a.ID, Name: "本站", Bind: []string{a.ID}},
		{ID: "P2", Name: "共享", Bind: []string{a.ID, b.ID}, Paused: []string{a.ID, b.ID}},
	}}
	publish(sqlite.Change{Document: doc})
	doc.Sites = slices.Clone(doc.Sites)
	doc.Sites[0].Mode = "block"
	publish(sqlite.Change{Document: doc, Acknowledge: true})
	base := publish(sqlite.Change{Document: doc, Proposal: domain.Proposal{Site: a.ID, Kind: "observation", Minutes: 30}})
	for _, id := range []string{a.ID, b.ID} {
		if err := s.Ban(domain.Ban{ID: domain.ID(), Site: id, IP: "192.0.2.1", Minutes: "15"}, false); err != nil {
			t.Fatal(err)
		}
	}
	old := s.Gate.CurrentSite(a.Host)
	hash := domain.Hash(s.Doc)
	c := sqlite.Change{Base: base, RemoveSite: a.ID, Label: "删除站点 " + a.Host, Reason: "站点退役"}
	for _, invalid := range []sqlite.Change{
		{Base: base, RemoveSite: "missing", Label: "删除", Reason: "测试"},
		{Base: base, RemoveSite: a.ID, Document: doc, Label: "删除", Reason: "测试"},
		{Base: base, RemoveSite: a.ID, Source: 1, Label: "删除", Reason: "测试"},
	} {
		if _, err := s.Apply(invalid, ""); err == nil {
			t.Fatal("invalid removal accepted")
		}
	}
	check, err := s.Apply(c, "")
	if err != nil || hash != domain.Hash(s.Doc) {
		t.Fatal("preflight changed live state", err)
	}
	c.Check = check.Check
	if _, err := db.Config.Exec("create trigger reject_delete before insert on releases begin select raise(abort, 'test'); end"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(c, domain.ID()); err == nil {
		t.Fatal("release should have failed")
	}
	if bans, err := db.Bans(); err != nil || len(bans) != 2 || s.Gate.Rev() != base || domain.Hash(s.Doc) != hash {
		t.Fatal("failed deletion lost bans or edited the site", err)
	}
	if _, err := db.Config.Exec("drop trigger reject_delete"); err != nil {
		t.Fatal(err)
	}
	key := domain.ID()
	for range 2 {
		if r, err := s.Apply(c, key); err != nil || r.Rev != base+1 || r.State != "confirmed" {
			t.Fatal(r, err)
		}
	}
	if _, err := s.Apply(c, domain.ID()); err != Conflict {
		t.Fatal("stale removal", err)
	}
	s.Gate.Limits.Attack(old, netip.MustParseAddr("192.0.2.2"))
	if err := db.SaveBan(domain.Ban{ID: domain.ID(), Auto: true, Site: a.ID, Until: time.Now().Add(time.Hour).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	if bans, _ := s.Gate.Limits.List(); len(bans) != 1 || bans[0].Site != b.ID {
		t.Fatal("unexpected live bans", bans)
	}
	if prev, err := db.Load(base); err != nil || domain.Hash(prev) != hash {
		t.Fatal("historical snapshot changed", err)
	}
	if gs, err := db.Grants(base + 1); err != nil || len(gs) != 1 || gs[0].Included {
		t.Fatal("removed site's grant still active", gs, err)
	}
	s.Bindings.Close()
	s = start()
	if bans, _ := s.Gate.Limits.List(); len(bans) != 1 || bans[0].Site != b.ID {
		t.Fatal("bans after recovery", bans)
	}
	if len(s.Doc.Sites) != 1 || s.Doc.Sites[0].ID != b.ID || len(s.Doc.Plans) != 1 ||
		!slices.Equal(s.Doc.Plans[0].Bind, []string{b.ID}) || !slices.Equal(s.Doc.Plans[0].Paused, []string{b.ID}) {
		t.Fatal("shared plan changed", s.Doc)
	}
	publish(sqlite.Change{RemoveSite: b.ID})
	s.Bindings.Close()
	s = start()
	if s.Doc.Sites == nil || len(s.Doc.Sites) != 0 || len(s.Doc.Plans) != 1 || len(s.Doc.Plans[0].Bind) != 0 {
		t.Fatal("empty-site snapshot", s.Doc)
	}
	if bans, err := db.Bans(); err != nil || len(bans) != 0 {
		t.Fatal("unexpected bans", bans, err)
	}
}
