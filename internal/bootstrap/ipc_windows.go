//go:build windows

package bootstrap

import (
	"fmt"
	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"net"
	"os"
	"path/filepath"
	"qingdun/internal/domain"
	"strings"
	"time"
)

func pipe(dir string) string { return `\\.\pipe\qingdun-` + domain.Hash(strings.ToLower(dir))[:24] }
func listen(dir string) (net.Listener, error) {
	return winio.ListenPipe(pipe(dir), &winio.PipeConfig{SecurityDescriptor: "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;OW)"})
}
func connect(dir string) (net.Conn, error) {
	d := 2 * time.Second
	return winio.DialPipe(pipe(dir), &d)
}
func secureDir(dir string) error {
	st, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("请指定专用数据目录")
	}
	if strings.EqualFold(dir, filepath.Join(os.Getenv("ProgramData"), "WAF")) && isServiceIdentity() {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		if _, e := os.Stat(filepath.Join(dir, "waf.lock")); e != nil {
			return fmt.Errorf("请指定空的专用数据目录")
		}
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;OW)")
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

func isServiceIdentity() bool {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	return err == nil && user.User.Sid.IsWellKnown(windows.WinLocalServiceSid)
}
