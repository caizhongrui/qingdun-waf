package telemetry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"qingdun/internal/domain"
	"qingdun/internal/storage/sqlite"
)

func TestRetainedSourceIP(t *testing.T) {
	dir := t.TempDir()
	open := func() *sqlite.DB {
		t.Helper()
		db, err := sqlite.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	rec := New(db)
	makeEvent := func(id, ip string) domain.Event {
		return domain.Event{ID: id, Site: "s1", Time: 1234, Rev: 5, Method: "GET",
			SourceIP: ip, Client: "0123456789abcdef", Stage: "rate", Coverage: "not_run",
			Rate: "block", RateResult: "limited", Action: "limit", Mode: "observe",
			Advice: "none", Reason: "rate", Hard: "not_run", Local: 429, Sent: 429, Outcome: "local"}
	}
	rec.Record(makeEvent("v4", "192.0.2.14"))
	rec.Record(makeEvent("v6", "2001:db8::1234"))
	rec.Record(makeEvent("legacy", ""))
	rec.Record(makeEvent("other", "192.0.2.14"))
	rec.Close()
	db.Close()
	if rec.Lost() != 0 {
		t.Fatal("lost event")
	}

	db = open()
	defer db.Close()
	rec = New(db)
	rec.Close()
	read := func(id, want string) {
		t.Helper()
		rows, err := rec.Events("s1", id)
		if err != nil || len(rows) != 1 || rows[0].SourceIP != want || rows[0].Client != "0123456789abcdef" {
			t.Fatalf("unexpected source or client for %s: %v", id, err)
		}
	}
	read("v4", "192.0.2.14")
	read("v6", "2001:db8::1234")
	read("legacy", "")
	ref := func(id string) string {
		t.Helper()
		var s string
		if err := db.Events.QueryRow("select edge_ref from decisions where request_id=?", id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	v4 := ref("v4")
	if !strings.HasPrefix(v4, sourcePrefix) || strings.Contains(v4, "192.0.2.14") || v4 == ref("other") {
		t.Fatal("expected distinct encrypted references")
	}
	if _, err := db.Events.Exec("update decisions set edge_ref=? where request_id='v6'", v4); err != nil {
		t.Fatal(err)
	}
	read("v6", "") // A different request's ciphertext cannot be replayed.
	read("v4", "192.0.2.14")
	key := filepath.Join(db.Dir, sourceKeyFile)
	if err := os.WriteFile(key, []byte("incomplete"), 0600); err != nil {
		t.Fatal(err)
	}
	rec = New(db)
	rec.Record(makeEvent("fallback", "192.0.2.10"))
	rec.Close()
	read("v4", "")
	read("fallback", "")
	var n int
	if err := db.Events.QueryRow("select count(*) from decisions where request_id='fallback' and edge_ref is null").Scan(&n); err != nil || n != 1 {
		t.Fatal("no plaintext fallback", err)
	}
}
