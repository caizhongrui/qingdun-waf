package sqlite

import (
	"errors"
	"qingdun/internal/domain"
	"slices"
	"strconv"
	"time"
)

func (d *DB) Epoch() (int64, error) {
	var n int64
	e := d.Config.QueryRow("select coalesce(max(epoch),0) from grant_revocations").Scan(&n)
	return n, e
}
func (d *DB) Grants(rev int64) ([]domain.Grant, error) {
	rows, e := d.Config.Query(`select g.grant_id,g.kind,g.basis_rev,g.site_id,s.host,coalesce(g.route_id,''),coalesce(r.path,'全站'),g.reason,g.owner,g.starts_ms,g.expires_ms,coalesce(g.case_id,''),coalesce(g.method,''),coalesce(g.media_type,''),coalesce(g.field_alias,''),coalesce(g.field_source,''),coalesce(cast(g.rule_id as text),''),coalesce(g.validation_hash,''),m.rev is not null,z.epoch is not null from grants g join sites s on s.rev=g.basis_rev and s.site_id=g.site_id left join routes r on r.rev=g.basis_rev and r.site_id=g.site_id and r.route_id=g.route_id left join revision_grants m on m.grant_id=g.grant_id and m.rev=? left join grant_revocations z on z.grant_id=g.grant_id order by g.starts_ms desc`, rev)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.Grant{}
	for rows.Next() {
		var g domain.Grant
		if e = rows.Scan(&g.ID, &g.Kind, &g.Basis, &g.Site, &g.Host, &g.Route, &g.Path, &g.Reason, &g.Owner, &g.Start, &g.Until, &g.Case, &g.Method, &g.Media, &g.Field, &g.Source, &g.Rule, &g.Validation, &g.Included, &g.Revoked); e != nil {
			return nil, e
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
func (d *DB) Select(c Change) ([]domain.Grant, error) {
	all, e := d.Grants(c.Base)
	if e != nil {
		return nil, e
	}
	at := time.Now().UnixMilli()
	keep := map[string]bool{}
	if c.Source != 0 {
		prior, e := d.Grants(c.Source)
		if e != nil {
			return nil, e
		}
		for _, g := range prior {
			if g.Included {
				keep[g.ID] = true
			}
		}
	}
	out := []domain.Grant{}
	a := c.Proposal
	removed := false
	for _, g := range all {
		if g.ID == a.Revoke && g.Included && !g.Revoked {
			removed = true
			continue
		}
		if g.Active(at) && (c.Source == 0 || keep[g.ID]) {
			out = append(out, g)
		}
	}
	if a.Kind == "" && a.Revoke == "" {
		return out, nil
	}
	if c.Source != 0 || c.Base == 0 || len([]rune(c.Reason)) > 256 {
		return nil, errors.New("防护例外需要单独发布，请填写原因")
	}
	if a.Revoke != "" {
		if !removed || a.Kind != "" {
			return nil, errors.New("该例外已失效")
		}
		return out, nil
	}
	if !slices.Contains([]int{30, 60, 120, 1440}, a.Minutes) {
		return nil, errors.New("例外有效期超出允许范围")
	}
	g := domain.Grant{Kind: a.Kind, Site: a.Site, ID: domain.ID(), Basis: c.Base, Reason: c.Reason, Owner: "控制台管理员", Included: true, Start: at, Until: at + int64(a.Minutes)*60000, Path: "全站"}
	if e = d.Config.QueryRow("select host from sites where rev=? and site_id=?", c.Base, g.Site).Scan(&g.Host); e != nil {
		return nil, errors.New("当前站点不存在")
	}
	switch a.Kind {
	case "observation":
	case "exception":
		g.Case = a.Case
		var id int
		e = d.Config.QueryRow(`select c.route_id,r.path,c.method,c.media_type,c.field_alias,c.field_source,c.rule_id,c.owner from review_cases c join routes r using(rev,site_id,route_id) where c.case_id=? and c.rev=? and c.site_id=? and c.status='false_positive' and c.category='content'`, g.Case, g.Basis, g.Site).Scan(&g.Route, &g.Path, &g.Method, &g.Media, &g.Field, &g.Source, &id, &g.Owner)
		if e != nil || len(a.Sample) < 1 || len(a.Sample) > 2048 {
			return nil, errors.New("请确认误报来自当前版本，已单独设置该路径，并填写脱敏样本")
		}
		g.Rule = strconv.Itoa(id)
		g.Validation = domain.Hash([]any{c.Digest(), Bundle, g.Case})
	default:
		return nil, errors.New("暂不支持这种防护例外")
	}
	for _, old := range out {
		if old.Site == g.Site && old.Route == g.Route && old.Kind == g.Kind {
			return nil, errors.New("请先撤销同一范围内生效的例外")
		}
	}
	return append(out, g), nil
}
func recordGrants(exec func(string, ...any), c Change, key string, rev, now int64) int64 {
	epoch := c.Epoch
	if c.Proposal.Revoke != "" {
		epoch++
		exec("insert into grant_revocations values(?,?,?,?,?)", epoch, c.Proposal.Revoke, key, now, c.Reason)
	}
	for _, g := range c.Grants {
		if g.Basis == c.Base {
			var bundle any
			if g.Kind == "exception" {
				bundle = Bundle
			}
			exec("insert into grants values(?,?,?,?,?,?,?, ?,?,?, ?,?,?, ?,?,?,?,?)", g.ID, g.Kind, g.Basis, g.Site, Null(g.Route), g.Owner, "local", g.Reason, g.Start, g.Until, Null(g.Case), bundle, Null(g.Rule), Null(g.Method), Null(g.Media), Null(g.Source), Null(g.Field), Null(g.Validation))
		}
		exec("insert into revision_grants values(?,?)", rev, g.ID)
	}
	return epoch
}
