package sqlite

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// Upgrade existing, populated databases. Rebuilding parent tables must not
// cascade-delete their children or lose immutability triggers.
func TestNginxUpgrade(t *testing.T) {
	dir := t.TempDir()
	initOld := func(name string, n int, seed string) {
		t.Helper()
		db, err := sql.Open("sqlite", filepath.Join(dir, name+".db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		names, err := migrations.ReadDir("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range names[:n] {
			b, err := migrations.ReadFile("migrations/" + name + "/" + file.Name())
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(string(b)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err = db.Exec(seed); err != nil {
			t.Fatal(err)
		}
	}
	initOld("config", 6, `
 INSERT INTO rule_bundles VALUES('test','eng','crs','v',hex(zeroblob(32)),hex(zeroblob(32)),'test');
 INSERT INTO revisions VALUES(1,NULL,'publish',NULL,'test',hex(zeroblob(32)),0);
 INSERT INTO listeners VALUES(1,'proxy','127.0.0.1',9080,'proxy',NULL,'["127.0.0.1"]');
 INSERT INTO origins VALUES(1,'s1','http','127.0.0.1',8080,NULL,NULL,NULL,NULL);
 INSERT INTO sites VALUES(1,'s1','proxy','test.example.com','s1',NULL);
 INSERT INTO policies VALUES(1,'s1','v0.2','["GET"]','["application/json"]',1024,'observe','off',NULL,NULL,'json',hex(zeroblob(32)));
 `)
	initOld("events", 2, `
 INSERT INTO decisions(request_id,started_ms,duration_us,rev,method,hard_check,rate_result,coverage,stage,advice,action,local_status,sent_status,outcome,reason_code)
 VALUES('req',1,0,1,'GET','rejected','not_run','not_run','ingress','none','reject',400,400,'local','query');
 INSERT INTO timings VALUES('req',0,0,'[]');
 `)
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for handle, query := range map[*sql.DB]string{
		db.Config: "SELECT count(*) FROM sites JOIN policies USING (rev,site_id) JOIN origins USING(rev,origin_id)",
		db.Events: "SELECT count(*) FROM decisions JOIN timings USING(request_id)",
	} {
		for _, q := range []string{query, "PRAGMA foreign_keys"} {
			var n int
			if err := handle.QueryRow(q).Scan(&n); err != nil || n != 1 {
				t.Fatal(q, n, err)
			}
		}
	}
	if _, err = db.Config.Exec("DELETE FROM sites"); err == nil {
		t.Fatal("immutable site was deleted")
	}
}
