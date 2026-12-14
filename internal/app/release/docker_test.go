package release

import (
	"context"
	"errors"
	"testing"

	"qingdun/internal/domain"
	"qingdun/internal/gateway"
	"qingdun/internal/storage/sqlite"
)

func TestDockerMaintenance(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlite.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := domain.Site{ID: "shop", Host: "shop.example.test", Origin: "http://orders-api:8080", Docker: true}
	b := domain.Site{ID: "api", Host: "api.example.test", Origin: "https://orders-api:8443", Docker: true}
	c := domain.Site{ID: "docs", Host: "docs.example.test", Origin: "http://docs:8080", Docker: true}
	g := gateway.New(nil, nil)
	defer g.Close()
	g.Install(&gateway.Snapshot{Rev: 5})
	svc := New(db, g, domain.Options{Docker: true})
	svc.Doc = domain.Document{Sites: []domain.Site{a, b, c}}
	pause := true
	rev := int64(0)
	req := DockerChange{Service: "orders-api", Paused: &pause, Revision: &rev, BaseRev: 5}
	change := func() (domain.DockerAccess, error) { return svc.ChangeDockerAccess(context.Background(), req) }
	req.Service = "unregistered"
	if _, err = change(); err == nil {
		t.Fatal("affected an unpublished service")
	}
	req.Service = "orders-api"
	req.BaseRev--
	if _, err = change(); !errors.Is(err, Conflict) {
		t.Fatal("accepted stale site list")
	}
	req.BaseRev++
	next, err := change()
	if err != nil || !next.Paused || next.Revision != 1 {
		t.Fatal(next, err)
	}
	if _, err = change(); !errors.Is(err, Conflict) {
		t.Fatal("accepted stale access revision")
	}
	if !svc.pausedUnchangedTarget(a) || !svc.pausedUnchangedTarget(b) || svc.pausedUnchangedTarget(c) {
		t.Fatal("wrong application scope")
	}
	changed := a
	changed.Origin = "http://orders-api:8081"
	if svc.pausedUnchangedTarget(changed) {
		t.Fatal("new port must be checked")
	}
	if apps := svc.DockerApplications(); len(apps) != 2 || apps["orders-api"] != next || apps["docs"].Paused {
		t.Fatal(apps)
	}
	saved, err := db.DockerAccess()
	if err != nil || saved["orders-api"] != next {
		t.Fatal(saved, err)
	}
	// Roll back both the write and the in-memory state on failed audit.
	if _, err = db.Config.Exec(`CREATE TRIGGER reject_audit BEFORE INSERT ON audit_log BEGIN SELECT RAISE(ABORT,'audit failure'); END;`); err != nil {
		t.Fatal(err)
	}
	req.Service = "docs"
	if _, err = change(); err == nil {
		t.Fatal("audit failure accepted")
	}
	saved, err = db.DockerAccess()
	if err != nil || saved["docs"].Paused || g.DockerAccess("docs").Paused {
		t.Fatal("partial change", err)
	}
}
