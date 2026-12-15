//go:build !linux

package bootstrap

import "errors"

func PanelHelper(args []string) error {
	return errors.New("宝塔助手适用于 Linux 宿主机")
}
