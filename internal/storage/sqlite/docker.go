package sqlite

import (
	"errors"
	"time"

	"qingdun/internal/domain"
)

func (db *DB) DockerAccess() (map[string]domain.DockerAccess, error) {
	rows, err := db.Config.Query("SELECT service,paused,revision FROM docker_access")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]domain.DockerAccess)
	for rows.Next() {
		var name string
		var entry domain.DockerAccess
		if err = rows.Scan(&name, &entry.Paused, &entry.Revision); err != nil {
			return nil, err
		}
		result[name] = entry
	}
	return result, rows.Err()
}

func (db *DB) SaveDockerAccess(name string, next domain.DockerAccess, summary string) error {
	tx, err := db.Config.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO docker_access(service,paused,revision) VALUES(?,?,?)
 ON CONFLICT(service) DO UPDATE SET paused=excluded.paused, revision=excluded.revision
 WHERE docker_access.revision=excluded.revision-1`, name, next.Paused, next.Revision)
	if err != nil {
		return err
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return errors.New("应用访问状态已变化，请刷新后重试")
	}
	if _, err = tx.Exec("INSERT INTO audit_log(actor,step,reason_code,summary,at_ms) VALUES('local','accepted','docker_access',?,?)", summary, time.Now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}
