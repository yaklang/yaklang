//go:build windows

package project

import "os"

// Windows has no flock. M1 keeps the temp database single-process; M2 adds a
// LockFileEx implementation. The lock file still exists so cleanup logic can
// find orphaned temp projects.
func lockFile(file *os.File) error { return nil }

func unlockFile(file *os.File) {}
