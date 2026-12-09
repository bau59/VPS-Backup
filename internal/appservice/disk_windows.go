//go:build windows

package appservice

import "fmt"

func diskFreeBytes(path string) (uint64, error) {
	return 0, fmt.Errorf("free disk space query is not implemented on Windows")
}
