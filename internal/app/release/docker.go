package release

import (
	"context"
	"errors"
	"fmt"
	"time"

	"qingdun/internal/domain"
)

// During maintenance, still allow edits to rules. A new or changed target must
// always pass its normal connection checks, even when its service is paused.
func (s *Service) pausedUnchangedTarget(site domain.Site) bool {
	if !site.Docker || !s.Gate.DockerAccess(site.DockerService()).Paused {
		return false
	}
	for _, old := range s.Doc.Sites {
		if old.ID == site.ID && old.Host == site.Host && old.Docker && old.Entry == site.Entry && old.Origin == site.Origin {
			return true
		}
	}
	return false
}

// Called with Mu held while building the same status snapshot as the sites.
func (s *Service) DockerApplications() map[string]domain.DockerAccess {
	apps := make(map[string]domain.DockerAccess)
	for _, site := range s.Doc.Sites {
		if name := site.DockerService(); name != "" {
			apps[name] = s.Gate.DockerAccess(name)
		}
	}
	return apps
}

type DockerChange struct {
	Service  string `json:"service"`
	Paused   *bool  `json:"paused"`
	Revision *int64 `json:"revision"`
	BaseRev  int64  `json:"baseRev"`
}

// One service can back multiple domains and ports. Only probe destinations
// already in the running snapshot. The client cannot supply a URL to dial.
func (s *Service) ChangeDockerAccess(ctx context.Context, req DockerChange) (domain.DockerAccess, error) {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	var empty domain.DockerAccess
	if !s.Options.Docker || req.Service == "" || req.Paused == nil || req.Revision == nil {
		return empty, errors.New("请指定已接入的 Docker 应用及访问状态")
	}
	current, exists := s.DockerApplications()[req.Service]
	if !exists {
		return empty, errors.New("未找到已接入的 Docker 应用")
	}
	if req.BaseRev != s.Gate.Rev() || *req.Revision != current.Revision {
		return empty, Conflict
	}
	if current.Paused == *req.Paused {
		return current, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	count := 0
	checked := map[string]bool{}
	for _, site := range s.Doc.Sites {
		if site.DockerService() != req.Service {
			continue
		}
		count++
		if *req.Paused || site.Plugin() || checked[site.Origin] {
			continue
		}
		target := s.Gate.CurrentSite(site.Host)
		if target == nil {
			return empty, Conflict
		}
		if err := target.CheckDockerTarget(ctx); err != nil {
			return empty, err
		}
		checked[site.Origin] = true
	}
	if err := ctx.Err(); err != nil {
		return empty, errors.New("操作未完成，应用访问状态保持不变，请重试")
	}
	action := "恢复"
	if *req.Paused {
		action = "暂停"
	}
	next := domain.DockerAccess{Paused: *req.Paused, Revision: current.Revision + 1}
	summary := fmt.Sprintf("%s Docker 应用 %s 的访问，涉及 %d 个站点", action, req.Service, count)
	if err := s.DB.SaveDockerAccess(req.Service, next, summary); err != nil {
		return empty, err
	}
	s.Gate.SetDockerAccess(req.Service, next)
	return next, nil
}
