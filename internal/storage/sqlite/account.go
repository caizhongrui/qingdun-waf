package sqlite

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"errors"
	"time"

	"golang.org/x/crypto/argon2"
)

// v1 uses Argon2id with a unique 128-bit salt. Keep the parameters fixed per
// scheme so a damaged record cannot request arbitrary work on the gateway.
func passwordKey(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 32*1024, 1, 32)
}

func (d *DB) HasPassword() (bool, error) {
	var exists bool
	err := d.Config.QueryRow("select exists(select 1 from console_credential)").Scan(&exists)
	return exists, err
}
func (d *DB) VerifyPassword(password string) (bool, error) {
	var salt, key []byte
	var scheme string
	err := d.Config.QueryRow("select scheme,salt,verifier from console_credential where singleton=1").Scan(&scheme, &salt, &key)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if scheme != "argon2id-v1" || len(salt) != 16 || len(key) != 32 {
		return false, errors.New("无效的登录凭据")
	}
	return subtle.ConstantTimeCompare(key, passwordKey(password, salt)) == 1, nil
}

// Only the authenticated console may write this record. No credential or
// credential-derived value is included in commands, audit, or site snapshots.
func (d *DB) SavePassword(password, action string) error {
	salt := make([]byte, 16)
	rand.Read(salt)
	key := passwordKey(password, salt)
	tx, err := d.Config.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	_, err = tx.Exec(`insert into console_credential values(1,'argon2id-v1',?,?,?)
 on conflict(singleton) do update set scheme=excluded.scheme,salt=excluded.salt,verifier=excluded.verifier,updated_ms=excluded.updated_ms`, salt, key, now)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`insert into audit_log(actor,step,reason_code,summary,at_ms) values('local','accepted','password',?,?)`, action, now)
	if err != nil {
		return err
	}
	return tx.Commit()
}
