//go:build unix

package connect

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// Do not quietly replace a service account's configuration with a file
// owned by the user who invoked the local installer.
func keepOwner(f *os.File, orig os.FileInfo) error {
	current, err := f.Stat()
	if err != nil {
		return err
	}
	want := orig.Sys().(*syscall.Stat_t)
	got := current.Sys().(*syscall.Stat_t)
	if want.Uid == got.Uid && want.Gid == got.Gid {
		return nil
	}
	return f.Chown(int(want.Uid), int(want.Gid))
}

// The Docker helper can run with administrative privileges. Do not execute
// a panel binary or load a main configuration replaceable by another user.
func trustedPanelPaths() error {
	for _, path := range []string{panelBinary, panelConfig, panelSites} {
		for p := path; p != "/"; p = filepath.Dir(p) {
			info, e := os.Lstat(p)
			if e != nil || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 || info.Sys().(*syscall.Stat_t).Uid != 0 {
				return errors.New("宝塔程序或配置目录权限不安全，请检查所有者和写入权限。")
			}
		}
	}
	return nil
}
