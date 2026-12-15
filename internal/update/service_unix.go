//go:build !windows

package update

import (
	"errors"
	"os"
	"time"
)

func privileged() error {
	if os.Geteuid() != 0 {
		return errors.New("请用 sudo waf upgrade 更新系统服务")
	}
	return nil
}
func privateBackup(string) error { return nil }
func serviceAction(verb string) error {
	_, err := command(75*time.Second, "", "systemctl", verb, "qingdun-waf.service")
	return err
}
