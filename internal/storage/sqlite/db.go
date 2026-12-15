package sqlite

import (
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	_ "modernc.org/sqlite"
	"net/url"
	"os"
	"path/filepath"
	"qingdun/internal/domain"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed migrations/*/*.sql
var migrations embed.FS

const Bundle = "coraza-3.8.1-crs-4.25.2-pl1"

type DB struct {
	Config, Events *sql.DB
	Dir            string
}

func Open(dir string) (*DB, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	keys := filepath.Join(dir, "keys")
	if dir == "/var/lib/waf" {
		keys = "/etc/waf/keys"
	}
	if err := os.MkdirAll(keys, 0700); err != nil {
		return nil, err
	}
	cfg, err := openDB(dir, "config", 1463895619)
	if err != nil {
		return nil, err
	}
	ev, err := openDB(dir, "events", 1463895621)
	if err != nil {
		cfg.Close()
		return nil, err
	}
	return &DB{cfg, ev, keys}, nil
}
func Schema() string {
	cfg, _ := migrations.ReadDir("migrations/config")
	ev, _ := migrations.ReadDir("migrations/events")
	return fmt.Sprintf("%d/%d", len(cfg), len(ev))
}
func openDB(dir, name string, id int) (*sql.DB, error) {
	path, err := filepath.Abs(filepath.Join(dir, name+".db"))
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	if !strings.HasPrefix(u.Path, "/") {
		u.Path = "/" + u.Path
	}
	db, err := sql.Open("sqlite", u.String()+"?_pragma=busy_timeout(3000)&_pragma=foreign_keys(1)&_pragma=recursive_triggers(1)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	ok := false
	defer func() {
		if !ok {
			db.Close()
		}
	}()
	var ver, app int
	if err = db.QueryRow("PRAGMA user_version").Scan(&ver); err != nil {
		return nil, err
	}
	if err = db.QueryRow("PRAGMA application_id").Scan(&app); err != nil {
		return nil, err
	}
	files := []string{"0001_init.sql", "0002_performance.sql", "0003_nginx.sql"}
	if name == "config" {
		files = []string{"0001_init.sql", "0002_runtime.sql", "0003_review.sql", "0004_account.sql", "0005_console_access.sql", "0006_docker_access.sql", "0007_nginx.sql"}
	}
	if ver < 0 || ver > len(files) || ver != 0 && app != id || ver == 0 && app != 0 {
		return nil, fmt.Errorf("%s 库类型或版本不匹配", name)
	}
	for _, file := range files[ver:] {
		raw, err := migrations.ReadFile("migrations/" + name + "/" + file)
		if err != nil {
			return nil, err
		}
		if _, err = db.Exec(string(raw)); err != nil {
			return nil, err
		}
	}
	if _, err = db.Exec("PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL"); err != nil {
		return nil, err
	}
	ok = true
	return db, nil
}
func (d *DB) Close() { d.Config.Close(); d.Events.Close() }
func JSON(v any) string {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return string(b)
}
func Null[T comparable](v T) any {
	var zero T
	if v == zero {
		return nil
	}
	return v
}
func (d *DB) Head() (target, stable int64, err error) {
	err = d.Config.QueryRow("select coalesce(target_rev,0),coalesce(stable_rev,0) from node_state").Scan(&target, &stable)
	return
}
func (d *DB) Load(rev int64) (doc domain.Document, err error) {
	if rev == 0 {
		return domain.Document{Sites: []domain.Site{}, Plans: []domain.Plan{}}, nil
	}
	var raw, hash string
	err = d.Config.QueryRow("select document,config_hash from documents join revisions using(rev) where rev=?", rev).Scan(&raw, &hash)
	if err != nil {
		return
	}
	err = json.Unmarshal([]byte(raw), &doc)
	if err == nil && domain.Hash(doc) != hash {
		err = errors.New("配置摘要不一致")
	}
	return
}
func (d *DB) Confirm(rev int64) error {
	res, err := d.Config.Exec("update node_state set stable_rev=? where target_rev=?", rev, rev)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("运行版本已变化")
	}
	return nil
}

type Change struct {
	Proposal    domain.Proposal `json:"proposal,omitempty"`
	PayloadHash string          `json:"-"`
	Grants      []domain.Grant  `json:"-"`
	Base        int64           `json:"baseRev"`
	Epoch       int64           `json:"authEpoch"`
	Source      int64           `json:"sourceRev,omitempty"`
	RemoveSite  string          `json:"removeSite,omitempty"`
	Document    domain.Document `json:"document"`
	Label       string          `json:"label"`
	Reason      string          `json:"reason"`
	Check       string          `json:"checkHash,omitempty"`
	Acknowledge bool            `json:"acknowledge"`
}

func (c Change) Digest() string { c.Check = ""; return domain.Hash(c) }
func (d *DB) Receipt(key, hash string) (int64, error) {
	var h, ref string
	err := d.Config.QueryRow("select payload_hash,result_ref from commands where command_id=?", key).Scan(&h, &ref)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if h != hash {
		return 0, errors.New("命令已用于不同操作")
	}
	return strconv.ParseInt(ref, 10, 64)
}
func (d *DB) Seal(c Change, key string, opts domain.Options) error {
	tx, err := d.Config.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	rev := c.Base + 1
	exec := func(q string, args ...any) {
		if err == nil {
			_, err = tx.Exec(q, args...)
		}
	}
	act := "publish"
	if c.Proposal.Revoke != "" {
		act = "revoke"
	}
	if c.Source > 0 {
		act = "rollback"
	}
	exec("insert into commands values(?,?,?,?,?,?)", key, "local", act, c.PayloadHash, strconv.FormatInt(rev, 10), now)
	if rev == 1 {
		exec("insert into rule_bundles values(?,?,?,?,?,?,?)", Bundle, "3.8.1", "4.25.2", "v0.2", domain.Hash(Bundle), domain.Hash(domain.Catalog), "embedded")
		for _, id := range domain.Catalog {
			role := "content"
			if id == "911100" {
				role = "method"
			}
			exec("insert into rule_catalog values(?,?,?,?)", Bundle, id, role, domain.Excludable(id))
		}
	}
	exec("insert into revisions values(?,?,?,?,?,?,?)", rev, Null(c.Base), act, Null(c.Source), Bundle, domain.Hash(c.Document), now)
	exec("insert into documents values(?,?,?,?)", rev, c.Label, c.Reason, JSON(c.Document))
	peers := map[string][]string{}
	for _, s := range c.Document.Sites {
		if s.Entry == "direct" {
			peers[s.Entry] = []string{}
		} else {
			peers[s.Listener()] = append(peers[s.Listener()], s.Proxy)
		}
	}
	for mode, ps := range peers {
		port := opts.Proxy
		if mode == "direct" {
			port = opts.HTTPS
		}
		exec("insert into listeners values(?,?,?,?,?,null,?)", rev, mode, opts.Bind, port, mode, JSON(ps))
	}
	for _, s := range c.Document.Sites {
		if s.Plugin() {
			exec("insert into sites values(?,?,?,?,null,null)", rev, s.ID, s.Listener(), s.Host)
		} else {
			u, _ := url.Parse(s.Origin)
			port := u.Port()
			var name any
			if u.Scheme == "https" {
				name = u.Hostname()
				if port == "" {
					port = "443"
				}
			} else if port == "" {
				port = "80"
			}
			exec("insert into origins values(?,?,?,?,?,null,?,null,null)", rev, s.ID, u.Scheme, u.Hostname(), port, name)
			exec("insert into sites values(?,?,?,?,?,?)", rev, s.ID, s.Entry, s.Host, s.ID, Null(s.Cert))
		}
		var speed, burst any
		if s.Rate != "off" {
			speed = s.Speed
			burst = s.Burst
		}
		exec("insert into policies values(?,?,?,?,?,?,?,?,?,?,?,?)", rev, s.ID, "v0.2", JSON(s.Methods), JSON(s.Media()), s.Limit*1024, s.Mode, s.Rate, speed, burst, s.Format(), domain.Hash(s))
		for _, r := range s.Routes {
			exec("insert or ignore into route_keys values(?,?,?)", s.ID, r.ID(), r.Path)
			exec("insert into routes values(?,?,?,?,?,null,?,null,null,null,null,null,?)", rev, s.ID, r.ID(), r.Path, JSON(r.Methods), r.Limit*1024, domain.Hash([]any{s, r}))
			for _, b := range [][4]string{{"GET", "none", "query", "q"}, {"POST", "application/json", "json", "body"}} {
				if slices.Contains(r.Methods, b[0]) {
					exec("insert into field_bindings values(?,?,?,?,?,?,?,?)", rev, s.ID, r.ID(), b[0], b[1], b[2], b[3], domain.Hash([]any{s.Host, r.Path, b, Bundle}))
				}
			}
		}
	}
	// End bans in the same transaction as the removal, including rollbacks
	// that drop a site. A failed release must leave its bans untouched.
	exec(`update bans set ended_ms=? where ended_ms=0 and until_ms>?
		and not exists (select 1 from sites where rev=? and site_id=bans.site_id)`, now, now, rev)
	epoch := recordGrants(exec, c, key, rev, now)
	exec("insert into releases values(?,?,?,?,?)", rev, key, epoch, c.Check, now)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Recovery can restore the control plane after expiry. The listener checks
// certificate validity on every new handshake. Publication always checks time.
type RecoveryCerts struct{ *DB }

func (d RecoveryCerts) Certificate(id, host string) (*tls.Certificate, error) {
	return d.loadCertificate(id, host, true)
}
func (d *DB) Certificate(id, host string) (*tls.Certificate, error) {
	return d.loadCertificate(id, host, false)
}
func (d *DB) loadCertificate(id, host string, recovering bool) (*tls.Certificate, error) {
	if len(id) != 64 || strings.Trim(id, "0123456789abcdef") != "" {
		return nil, errors.New("请导入有效证书")
	}
	path := filepath.Join(d.Dir, id)
	pair, err := tls.LoadX509KeyPair(path+".crt", path+".key")
	if err != nil {
		return nil, errors.New("无法加载证书")
	}
	if err = validCert(&pair, host, recovering); err != nil {
		return nil, err
	}
	if domain.Hash(pair.Certificate) != id {
		return nil, errors.New("证书指纹不一致")
	}
	return &pair, nil
}
func validCert(pair *tls.Certificate, host string, recovering bool) error {
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil || leaf.VerifyHostname(host) != nil || !recovering && (time.Now().Before(leaf.NotBefore) || !time.Now().Before(leaf.NotAfter)) {
		return errors.New("证书已过期、尚未生效或域名不符")
	}
	pair.Leaf = leaf
	return nil
}
func (d *DB) Import(cert, key []byte, host string) (string, error) {
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return "", errors.New("请上传匹配的 PEM 证书和私钥")
	}
	if err = validCert(&pair, host, false); err != nil {
		return "", err
	}
	id := domain.Hash(pair.Certificate)
	path := filepath.Join(d.Dir, id)
	for ext, data := range map[string][]byte{".crt": cert, ".key": key} {
		tmp, err := os.CreateTemp(d.Dir, ".cert-*")
		if err != nil {
			return "", err
		}
		defer os.Remove(tmp.Name())
		_, err = tmp.Write(data)
		closeErr := tmp.Close()
		if err != nil || closeErr != nil {
			return "", errors.New("证书写入失败")
		}
		if _, err = os.Stat(path + ext); os.IsNotExist(err) {
			if err = os.Rename(tmp.Name(), path+ext); err != nil {
				return "", err
			}
		}
	}
	_, err = d.Config.Exec("insert or ignore into certificates values(?,'server',?,?,?,?,?)", id, id, id+".crt", id+".key", pair.Leaf.NotBefore.UnixMilli(), pair.Leaf.NotAfter.UnixMilli())
	return id, err
}

func (d *DB) SaveBan(b domain.Ban) error {
	// An automatic ban may still be queued while the site is being removed.
	_, err := d.Config.Exec(`insert into bans select ?,?,?,?,?,?,?,?
		where exists (select 1 from sites join node_state on rev=target_rev where site_id=?)
		on conflict(id) do update set ended_ms=max(ended_ms,excluded.ended_ms)`, b.ID, b.Site, b.IP, b.Reason, b.Auto, b.Start, b.Until, b.Ended, b.Site)
	return err
}
func (d *DB) Bans() ([]domain.Ban, error) {
	rows, err := d.Config.Query("select * from bans where until_ms>? and ended_ms=0", time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var bans []domain.Ban
	for rows.Next() {
		var b domain.Ban
		if err = rows.Scan(&b.ID, &b.Site, &b.IP, &b.Reason, &b.Auto, &b.Start, &b.Until, &b.Ended); err != nil {
			return nil, err
		}
		b.Minutes = strconv.FormatInt((b.Until-b.Start)/60000, 10)
		bans = append(bans, b)
	}
	return bans, rows.Err()
}
