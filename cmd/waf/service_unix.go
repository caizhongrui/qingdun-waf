//go:build !windows

package main

import (
	"fmt"
	"qingdun/internal/domain"
)

func service(path string, o domain.Options) error {
	return fmt.Errorf("请通过 systemd 启动 waf serve")
}
