package release

import (
	"errors"
	"qingdun/internal/domain"
	"qingdun/internal/gateway"
	"qingdun/internal/storage/sqlite"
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
	x, err := gateway.Build(c.Document, s.Options, s.DB, s.pausedUnchangedTarget)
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
