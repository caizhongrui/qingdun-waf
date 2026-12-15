package release

import (
	"errors"
	"qingdun/internal/domain"
	"qingdun/internal/gateway"
	"qingdun/internal/storage/sqlite"
	"slices"
	"strings"
	"sync"
)

type Service struct {
	Mu       sync.Mutex
	DB       *sqlite.DB
	Gate     *gateway.Gateway
	Bindings *gateway.Bindings
	Options  domain.Options
	Doc      domain.Document
}

func New(db *sqlite.DB, g *gateway.Gateway, o domain.Options) *Service {
	return &Service{DB: db, Gate: g, Options: o, Bindings: g.Bindings(o), Doc: domain.Document{Sites: []domain.Site{}, Plans: []domain.Plan{}}}
}
func (s *Service) Recover() error {
	access, err := s.DB.DockerAccess()
	if err != nil {
		return err
	}
	for name, entry := range access {
		s.Gate.SetDockerAccess(name, entry)
	}
	rev, stable, err := s.DB.Head()
	if err != nil || rev == 0 {
		return err
	}
	doc, err := s.DB.Load(rev)
	if err != nil {
		return err
	}
	x, err := gateway.Build(doc, s.Options, sqlite.RecoveryCerts{DB: s.DB}, func(domain.Site) bool { return true })
	if err != nil {
		return err
	}
	grants, err := s.DB.Select(sqlite.Change{Base: rev})
	if err != nil {
		x.Close()
		return err
	}
	if err = x.Attach(grants, "", -1); err != nil {
		x.Close()
		return err
	}
	x.Rev = rev
	deploy, err := s.Bindings.Prepare(x)
	if err != nil {
		x.Close()
		return err
	}
	deploy(true)
	s.Doc = doc
	if stable != rev {
		return s.DB.Confirm(rev)
	}
	return nil
}

type Result struct {
	Rev   int64  `json:"rev"`
	Check string `json:"checkHash"`
	State string `json:"state"`
}

var Conflict = errors.New("当前配置已变化，请刷新页面后重新检查")

func (s *Service) Apply(c sqlite.Change, key string) (Result, error) {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	return s.applyLocked(c, key)
}

// SetNginxPeerLocked changes just the existing site's proxy using the usual
// version checks, validation, audit history and binding swap. Caller holds Mu.
func (s *Service) SetNginxPeerLocked(id, peer string) error {
	doc := s.Doc
	doc.Sites = append([]domain.Site(nil), s.Doc.Sites...)
	for i, site := range doc.Sites {
		if site.ID != id || site.Entry != "nginx" {
			continue
		}
		if peer == site.Proxy {
			return nil
		}
		doc.Sites[i].Proxy = peer
		epoch, err := s.DB.Epoch()
		if err != nil {
			return err
		}
		c := sqlite.Change{Document: doc, Base: s.Gate.Rev(), Epoch: epoch, Label: "宝塔 Nginx · " + site.Host, Reason: "更新本站可信代理 IP"}
		c.Check = c.Digest()
		result, err := s.applyLocked(c, domain.ID())
		if err == nil && result.State != "confirmed" {
			return errors.New("可信代理已提交，等待确认。请刷新后重新检查。")
		}
		return err
	}
	return Conflict
}

// Derive a single-site deletion from the locked published document, never
// from browser drafts. Checks must not mutate the running slices.
func withoutSite(doc domain.Document, id string) (domain.Document, error) {
	sites := slices.DeleteFunc(slices.Clone(doc.Sites), func(s domain.Site) bool { return s.ID == id })
	if len(sites) == len(doc.Sites) {
		return domain.Document{}, errors.New("站点不存在，请刷新站点列表")
	}
	plans := make([]domain.Plan, 0, len(doc.Plans))
	match := func(v string) bool { return v == id }
	for _, p := range doc.Plans {
		if p.Local == id {
			continue
		}
		p.Bind = slices.DeleteFunc(slices.Clone(p.Bind), match)
		p.Paused = slices.DeleteFunc(slices.Clone(p.Paused), match)
		plans = append(plans, p)
	}
	return domain.Document{Sites: sites, Plans: plans}, nil
}

func (s *Service) applyLocked(c sqlite.Change, key string) (Result, error) {
	digest := c.Digest()
	c.PayloadHash = digest
	if key != "" {
		if rev, err := s.DB.Receipt(key, digest); err != nil || rev > 0 {
			if err != nil {
				return Result{}, err
			}
			_, st, e := s.DB.Head()
			if e != nil {
				return Result{}, e
			}
			if rev > st {
				return Result{rev, digest, "pending"}, nil
			}
			return Result{rev, digest, "confirmed"}, nil
		}
	}
	base, stable, err := s.DB.Head()
	if err != nil {
		return Result{}, err
	}
	epoch, err := s.DB.Epoch()
	if err != nil {
		return Result{}, err
	}
	if base != c.Base || base != stable || base != s.Gate.Rev() || c.Epoch != epoch {
		return Result{}, Conflict
	}
	if c.RemoveSite != "" {
		if c.Source != 0 || c.Proposal != (domain.Proposal{}) || c.Document.Sites != nil || c.Document.Plans != nil {
			return Result{}, errors.New("删除站点需要单独发布")
		}
		c.Document, err = withoutSite(s.Doc, c.RemoveSite)
		if err != nil {
			return Result{}, err
		}
	}
	if c.Proposal.Kind != "" || c.Proposal.Revoke != "" {
		if domain.Hash(c.Document) != domain.Hash(s.Doc) {
			return Result{}, errors.New("防护例外需要单独发布，请先完成其他策略修改")
		}
	}
	if c.Source > 0 {
		old, err := s.DB.Load(c.Source)
		if err != nil {
			return Result{}, errors.New("历史版本不存在")
		}
		c.Document = old
	}
	if c.Source < 0 || strings.TrimSpace(c.Label) == "" || strings.TrimSpace(c.Reason) == "" || len(c.Label) > 600 || len(c.Reason) > 1024 || c.Document.Sites == nil || c.Document.Plans == nil {
		return Result{}, errors.New("请提供完整配置并填写发布原因")
	}
	for _, site := range c.Document.Sites {
		var old *domain.Site
		for i := range s.Doc.Sites {
			if s.Doc.Sites[i].ID == site.ID {
				old = &s.Doc.Sites[i]
			}
		}
		if old == nil || old.Host != site.Host {
			if site.Mode != "observe" || site.Rate != "off" {
				return Result{}, errors.New("首次发布时请选择观察模式并关闭访问限流")
			}
		} else if site.Mode == "block" && old.Mode != "block" {
			if !c.Acknowledge {
				return Result{}, errors.New("请先核对正常请求并勾选确认，再切换到拦截模式")
			}
			var count int
			if e := s.DB.Config.QueryRow("select count(*) from review_cases where site_id=? and status in ('open','needs_sample')", site.ID).Scan(&count); e != nil || count > 0 {
				return Result{}, errors.New("请先处理待复核记录")
			}
		}
	}
	if key != "" && c.Check != digest {
		return Result{}, errors.New("当前配置与刚才检查的内容不一致，请重新检查后发布")
	}
	c.Grants, err = s.DB.Select(c)
	if err != nil {
		return Result{}, err
	}
	// Grants cease to be members of the new revision when their site
	// disappears. Membership cannot be regained by restoring an older version.
	c.Grants = slices.DeleteFunc(c.Grants, func(g domain.Grant) bool {
		return !slices.ContainsFunc(c.Document.Sites, func(st domain.Site) bool { return st.ID == g.Site })
	})
	x, err := gateway.Build(c.Document, s.Options, s.DB, func(st domain.Site) bool {
		// A deletion cannot change any remaining upstream. An unrelated
		// backend outage should not prevent removing a site.
		return c.RemoveSite != "" || s.pausedUnchangedTarget(st)
	})
	if err != nil {
		return Result{}, err
	}
	if err = x.Attach(c.Grants, c.Proposal.Sample, c.Base); err != nil {
		x.Close()
		return Result{}, err
	}
	x.Rev = base + 1
	deploy, err := s.Bindings.Prepare(x)
	if err != nil {
		x.Close()
		return Result{}, err
	}
	if key == "" {
		deploy(false)
		x.Close()
		return Result{x.Rev, digest, "checked"}, nil
	}
	if err = s.DB.Seal(c, key, s.Options); err != nil {
		deploy(false)
		x.Close()
		return Result{}, err
	}
	for _, st := range s.Doc.Sites {
		n := x.Sites[st.Host]
		if n == nil || domain.Hash(st.IPPolicy) != domain.Hash(n.IPPolicy) {
			s.Gate.Limits.Reset(st.ID)
		}
	}
	deploy(true)
	s.Doc = c.Document
	if s.Gate.Rev() != x.Rev || s.DB.Confirm(x.Rev) != nil {
		return Result{x.Rev, digest, "pending"}, nil
	}
	return Result{x.Rev, digest, "confirmed"}, nil
}
func (s *Service) Ban(b domain.Ban, remove bool) error {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	for _, v := range s.Doc.Sites {
		if v.ID == b.Site {
			return s.Gate.Limits.Change(s.Gate.CurrentSite(v.Host), b, remove)
		}
	}
	return errors.New("站点不存在")
}
