//go:build unix

package connect

import (
	"os"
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
