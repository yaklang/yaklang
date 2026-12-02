package embedded

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withCacheRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	original := CacheRoot
	CacheRoot = func() (string, error) { return root, nil }
	t.Cleanup(func() { CacheRoot = original })
	return root
}

func TestEnsureWritesAndReuses(t *testing.T) {
	root := withCacheRoot(t)
	data := []byte("MZ-test-wintun-payload")

	path, err := Ensure("wintun.dll", data)
	if err != nil {
		t.Fatalf("ensure embedded dll: %v", err)
	}
	if !strings.HasPrefix(path, root) {
		t.Fatalf("cache path %q is outside %q", path, root)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read extracted dll: %v", err)
	}
	if string(raw) != string(data) {
		t.Fatalf("extracted dll contents differ")
	}

	again, err := Ensure("wintun.dll", data)
	if err != nil {
		t.Fatalf("ensure embedded dll again: %v", err)
	}
	if again != path {
		t.Fatalf("cache path changed: %q != %q", again, path)
	}
}

func TestEnsureRepairsCorruption(t *testing.T) {
	withCacheRoot(t)
	data := []byte("MZ-good-payload")

	path, err := Ensure("wintun.dll", data)
	if err != nil {
		t.Fatalf("ensure embedded dll: %v", err)
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatalf("corrupt cached dll: %v", err)
	}

	repaired, err := Ensure("wintun.dll", data)
	if err != nil {
		t.Fatalf("repair embedded dll: %v", err)
	}
	if repaired != path {
		t.Fatalf("repair moved cache path: %q != %q", repaired, path)
	}
	raw, err := os.ReadFile(repaired)
	if err != nil {
		t.Fatalf("read repaired dll: %v", err)
	}
	if string(raw) != string(data) {
		t.Fatalf("repaired dll contents differ")
	}
}

func TestCachePathRejectsPathTraversal(t *testing.T) {
	withCacheRoot(t)
	for _, name := range []string{"../wintun.dll", `..\wintun.dll`, "/tmp/wintun.dll"} {
		if _, err := CachePath(name, []byte("x")); err == nil {
			t.Fatalf("expected %q to be rejected", name)
		}
	}
}

func TestCachePathIsVersionedByContent(t *testing.T) {
	root := withCacheRoot(t)
	first, err := CachePath("wintun.dll", []byte("version-one"))
	if err != nil {
		t.Fatalf("first cache path: %v", err)
	}
	second, err := CachePath("wintun.dll", []byte("version-two"))
	if err != nil {
		t.Fatalf("second cache path: %v", err)
	}
	if first == second {
		t.Fatalf("cache paths for different contents are identical: %q", first)
	}
	if filepath.Dir(filepath.Dir(first)) != filepath.Join(root, "yaklang", "wintun") {
		t.Fatalf("unexpected cache layout: %q", first)
	}
}
