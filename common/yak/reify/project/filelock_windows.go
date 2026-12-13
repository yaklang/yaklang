//go:build windows

package project

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func lockFile(file *os.File) error {
	if file == nil {
		return fmt.Errorf("reify project: lock file is nil")
	}
	var ol windows.Overlapped
	err := windows.LockFileEx(
		windows.Handle(file.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		1,
		0,
		&ol,
	)
	if err != nil {
		return fmt.Errorf("reify project: lock temp database: %w", err)
	}
	return nil
}

func unlockFile(file *os.File) {
	if file == nil {
		return
	}
	var ol windows.Overlapped
	_ = windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &ol)
}
