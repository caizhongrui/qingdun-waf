//go:build !windows

package bootstrap

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

func listen(dir string) (net.Listener, error) {
	path := filepath.Join(dir, "waf.sock")
	if info, e := os.Lstat(path); e == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("控制通道被占用")
		}
		if e = os.Remove(path); e != nil {
			return nil, e
		}
	}
	return net.Listen("unix", path)
}
func connect(dir string) (net.Conn, error) {
	return net.DialTimeout("unix", filepath.Join(dir, "waf.sock"), 2*time.Second)
}
func secureDir(dir string) error {
	st, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("请使用仅本机服务账号可读写的数据目录（权限 0700）")
	}
	return nil
}
