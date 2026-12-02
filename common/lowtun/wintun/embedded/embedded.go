// Package embedded materializes the Wintun DLL that is compiled into yak.exe.
//
// The DLL is only unpacked when a TUN device is actually created, not at process
// startup. Cached copies live under the per-user cache directory and are
// versioned by the SHA-256 of the compiled-in bytes, so a stale or tampered copy
// is never reused. This keeps yak.exe from behaving like a startup dropper,
// which is a common endpoint-security heuristic.
package embedded

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CacheRoot resolves the root directory used for extracted DLLs. Tests replace
// it with a temporary directory.
var CacheRoot = os.UserCacheDir

// CachePath returns the content-addressed cache path for name/data.
func CachePath(name string, data []byte) (string, error) {
	if name == "" {
		return "", fmt.Errorf("embedded dll name is empty")
	}
	if filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("embedded dll name %q must not contain path separators", name)
	}
	root, err := CacheRoot()
	if err != nil || strings.TrimSpace(root) == "" {
		root = os.TempDir()
	}
	sum := sha256.Sum256(data)
	return filepath.Join(root, "yaklang", "wintun", hex.EncodeToString(sum[:]), name), nil
}

// Ensure returns a path whose contents exactly match data, writing the file
// atomically when the cached copy is missing or corrupted.
func Ensure(name string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("embedded %s is empty", name)
	}
	path, err := CachePath(name, data)
	if err != nil {
		return "", err
	}
	if matches(path, data) {
		return path, nil
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create embedded dll cache directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "."+name+".tmp-*")
	if err != nil {
		return "", fmt.Errorf("create temporary embedded dll: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", fmt.Errorf("write temporary embedded dll: %w", err)
	}
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return "", fmt.Errorf("restrict temporary embedded dll: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close temporary embedded dll: %w", err)
	}

	if err := os.Rename(tmpPath, path); err != nil {
		// A concurrent process may have installed the same version first.
		if matches(path, data) {
			return path, nil
		}
		// Repair a corrupt cache entry when the destination can be replaced.
		if removeErr := os.Remove(path); removeErr == nil {
			if renameErr := os.Rename(tmpPath, path); renameErr == nil {
				return path, nil
			}
		}
		return "", fmt.Errorf("install embedded dll: %w", err)
	}
	return path, nil
}

func matches(path string, data []byte) bool {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) != len(data) {
		return false
	}
	return sha256.Sum256(raw) == sha256.Sum256(data)
}
