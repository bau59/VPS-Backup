//go:build windows

package config

import (
	"fmt"
	"os"
	"golang.org/x/sys/windows"
)

func lockOperationFile(filename string) (func(), error) {
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil { return nil, err }
	handle := windows.Handle(file.Fd())
	var overlapped windows.Overlapped
	if err := windows.LockFileEx(handle, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &overlapped); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("another backup or restore operation may be running: %w", err)
	}
	return func() { _ = windows.UnlockFileEx(handle, 0, 1, 0, &overlapped); _ = file.Close() }, nil
}
