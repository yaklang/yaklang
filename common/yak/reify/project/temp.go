package project

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var liveTemps sync.Map // map[string]struct{} of in-process active temp DB paths

// OpenTemp imports a binary into a disposable project under <store>/tmp. The
// caller must call CloseAndRemove when done. A lock file keeps a cleanup pass in
// another process from deleting a live temporary project.
func (s *Store) OpenTemp(ctx context.Context, binaryPath string, opts ...Option) (*Project, error) {
	cfg := newOptions(opts...)
	abs, err := filepath.Abs(binaryPath)
	if err != nil {
		return nil, fmt.Errorf("reify project: resolve binary path: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("reify project: stat binary: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("reify project: %s is not a regular file", abs)
	}
	digest, size, err := HashFile(abs)
	if err != nil {
		return nil, err
	}
	tmpDir := filepath.Join(s.dir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return nil, fmt.Errorf("reify project: create temp directory: %w", err)
	}
	s.removeStaleTemps()
	name := fmt.Sprintf("%d-%d-%d-%s.sqlite", os.Getpid(), time.Now().UnixNano(), stagingSeq.Add(1), digest[:16])
	dbPath := filepath.Join(tmpDir, name)
	liveTemps.Store(dbPath, struct{}{})
	lockPath := dbPath + ".lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		liveTemps.Delete(dbPath)
		return nil, fmt.Errorf("reify project: create temp lock: %w", err)
	}
	if err := lockFile(lock); err != nil {
		lock.Close()
		_ = os.Remove(lockPath)
		liveTemps.Delete(dbPath)
		return nil, err
	}
	cleanup := func() {
		removeDatabaseFiles(dbPath)
		_ = os.Remove(lockPath)
		liveTemps.Delete(dbPath)
	}
	writer, err := createDatabase(dbPath, false)
	if err != nil {
		unlockFile(lock)
		lock.Close()
		cleanup()
		return nil, err
	}
	// Temporary projects do not need crash durability. One connection means
	// these pragmas apply to every write on this handle.
	_, _ = writer.Exec(`PRAGMA synchronous = OFF`)
	_, _ = writer.Exec(`PRAGMA temp_store = MEMORY`)
	if err := s.importWithWriter(ctx, writer, abs, digest, size, cfg, false); err != nil {
		writer.Close()
		unlockFile(lock)
		lock.Close()
		cleanup()
		return nil, err
	}
	project, err := s.openProjectWithWriter(ctx, writer, dbPath, digest, cfg)
	if err != nil {
		unlockFile(lock)
		lock.Close()
		cleanup()
		return nil, err
	}
	project.temp = true
	project.tempLock = lock
	project.tempDir = tmpDir
	return project, nil
}

// Temp reports whether this project is disposable.
func (p *Project) Temp() bool { return p.temp }

// CloseAndRemove closes a temporary project and deletes its database, WAL,
// shared-memory and lock files. A persistent project is only closed.
func (p *Project) CloseAndRemove() error {
	first := p.Close()
	if !p.temp {
		return first
	}
	removeDatabaseFiles(p.dbPath)
	if p.tempLock != nil {
		unlockFile(p.tempLock)
		_ = p.tempLock.Close()
		p.tempLock = nil
	}
	_ = os.Remove(p.dbPath + ".lock")
	liveTemps.Delete(p.dbPath)
	if p.tempDir != "" {
		_ = os.Remove(p.tempDir) // only succeeds when no other temp project is live
	}
	return first
}

// removeStaleTemps sweeps abandoned disposable project databases left under
// <store>/tmp after an unclean exit. Live temporary projects hold an OS file
// lock on <dbPath>.lock and are skipped.
func (s *Store) removeStaleTemps() {
	tmpDir := filepath.Join(s.dir, "tmp")
	matches, err := filepath.Glob(filepath.Join(tmpDir, "*.sqlite"))
	if err != nil {
		return
	}
	for _, match := range matches {
		if _, active := liveTemps.Load(match); active {
			continue
		}
		lockPath := match + ".lock"
		lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			continue
		}
		if err := lockFile(lock); err != nil {
			_ = lock.Close()
			continue
		}
		removeDatabaseFiles(match)
		unlockFile(lock)
		_ = lock.Close()
		_ = os.Remove(lockPath)
	}
}
