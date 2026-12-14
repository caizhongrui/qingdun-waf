package sqlite

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestUpgradeFromConfigV3(t *testing.T) {
	dir := t.TempDir()
	old, err := sql.Open("sqlite", filepath.Join(dir, "config.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"0001_init.sql", "0002_runtime.sql", "0003_review.sql"} {
		migration, err := migrations.ReadFile("migrations/config/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = old.Exec(string(migration)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = old.Exec("insert into audit_log(actor,step,reason_code,summary,at_ms) values('local','accepted','review','before-upgrade',1)"); err != nil {
		t.Fatal(err)
	}
	if err = old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	set, err := db.HasPassword()
	if set || err != nil {
		t.Fatalf("credential created during upgrade or migration failed: %v", err)
	}
	var count int
	if err = db.Config.QueryRow("select count(*) from audit_log where summary='before-upgrade'").Scan(&count); err != nil || count != 1 {
		t.Fatal("existing audit data not retained", err)
	}
}
