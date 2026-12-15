package update

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Read service-owned files through a rooted filesystem. Backups never follow
// links, copy sockets or overwrite an existing backup directory.
func backupTree(src, dst string) error {
	st, err := os.Lstat(src)
	if err != nil || !st.IsDir() {
		return fmt.Errorf("无法备份数据目录 %s", src)
	}
	root, err := os.OpenRoot(src)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		dest := filepath.Join(dst, filepath.FromSlash(path))
		if d.IsDir() {
			return os.Mkdir(dest, 0700)
		}
		if path == "waf.sock" || path == "waf.lock" {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("数据目录中发现非常规文件 %s，请先手动备份", path)
		}
		f, e := root.Open(filepath.FromSlash(path))
		if e != nil {
			return e
		}
		defer f.Close()
		return writeNew(dest, f, 0600, 1<<50)
	})
}

func upgradeService(exe, data, candidate string) error {
	return servicePlan(exe, data, candidate, binary(exe), serviceAction)
}
func servicePlan(exe, data, candidate string, run runner, action func(string) error) error {
	before, err := readState(run)
	if err != nil {
		return fmt.Errorf("请确认原轻盾服务正在运行。%w", err)
	}
	dir := filepath.Dir(exe)
	if runtime.GOOS == "linux" && data == "/var/lib/waf" {
		dir = "/var/backups/qingdun"
		if err = os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	backup, err := os.MkdirTemp(dir, ".qingdun-backup-"+time.Now().Format("20060102-150405")+"-")
	if err != nil {
		return err
	}
	if err = privateBackup(backup); err != nil {
		return err
	}
	plan := switchPlan{
		files: []replacement{{exe, candidate, 0755}},
		stop:  func() error { return action("stop") },
		backup: func(dst string) error {
			if err := backupTree(data, filepath.Join(dst, "data")); err != nil {
				return err
			}
			if runtime.GOOS == "linux" && data == "/var/lib/waf" {
				return backupTree("/etc/waf", filepath.Join(dst, "etc-waf"))
			}
			return nil
		},
		start: func(updated bool) error {
			if err := action("start"); err != nil {
				return err
			}
			if err := verifyStarted(run, before); err != nil {
				return err
			}
			if updated {
				v, err := version(run)
				if err != nil {
					return err
				}
				expected, err := version(binary(candidate))
				if err != nil || v != expected {
					return errors.New("已安装的程序版本与升级包不一致")
				}
			}
			return nil
		},
	}
	return plan.apply(backup)
}
