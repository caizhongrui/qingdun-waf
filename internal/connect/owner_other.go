//go:build !unix

package connect

import "os"

func keepOwner(*os.File, os.FileInfo) error { return nil }
func trustedPanelPaths() error              { return os.ErrInvalid }
