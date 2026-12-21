//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

func acquireWorkerLock(storeDir string) (*os.File, error) {
	if err := os.MkdirAll(storeDir, 0o700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(storeDir, workerLockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	ol := new(windows.Overlapped)
	if err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func releaseWorkerLock(file *os.File) {
	if file == nil {
		return
	}
	ol := new(windows.Overlapped)
	_ = windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, ol)
	_ = file.Close()
}

func workerRunning(storeDir string) (bool, int) {
	file, err := os.OpenFile(filepath.Join(storeDir, workerLockName), os.O_RDWR, 0o600)
	if err != nil {
		return false, 0
	}
	defer file.Close()
	ol := new(windows.Overlapped)
	if err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol); err == nil {
		_ = windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, ol)
		return false, 0
	}
	pid := 0
	if data, err := os.ReadFile(filepath.Join(storeDir, workerPIDName)); err == nil {
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
	}
	return true, pid
}

func detachWorkerCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
}

func workerStopSignals() []os.Signal {
	return []os.Signal{os.Interrupt}
}

func terminateWorkerProcess(process *os.Process) error {
	return process.Kill()
}
