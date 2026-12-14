package sqlite

import (
	"encoding/json"
	"errors"
	"time"
)

// Console access is local to this node. Never include it in a site export.
type ConsoleAccess struct {
	Enabled  bool     `json:"enabled"`
	Entries  []string `json:"entries"`
	Revision int64    `json:"revision"`
}

func (d *DB) ConsoleAccess() (ConsoleAccess, error) {
	var v ConsoleAccess
	var raw string
	err := d.Config.QueryRow("SELECT enabled,entries,revision FROM console_access WHERE singleton=1").Scan(&v.Enabled, &raw, &v.Revision)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &v.Entries)
	}
	return v, err
}

func (d *DB) SaveConsoleAccess(v ConsoleAccess, summary string) error {
	tx, err := d.Config.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec("UPDATE console_access SET enabled=?,entries=?,revision=revision+1 WHERE singleton=1 AND revision=?", v.Enabled, JSON(v.Entries), v.Revision)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("控制台访问设置已变化")
	}
	if _, err = tx.Exec("INSERT INTO audit_log(actor,step,reason_code,summary,at_ms) VALUES('local','accepted','console_access',?,?)", summary, time.Now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}
