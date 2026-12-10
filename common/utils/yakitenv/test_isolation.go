// Package yakitenv prepares the Yakit environment before packages which cache
// paths or open databases are initialized. Keep this package dependency-free
// apart from the standard library: common/utils imports it before its own init.
package yakitenv

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var testRoot string

// TestRoot returns the private root allocated at process startup. Unlike
// YAKIT_HOME it cannot be redirected by a later environment change.
func TestRoot() string { return testRoot }

// DefaultHome returns the production fallback home ("~/yakit-projects"). It
// mirrors consts.GetDefaultYakitBaseDir without importing it, so test guards
// can detect a process that would otherwise touch the developer's real data.
// It returns "" when the user home directory cannot be determined.
func DefaultHome() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, "yakit-projects")
}

// SamePath reports whether two cleaned absolute paths point at the same file or
// directory. Symlinks are not resolved: databases may not exist yet.
func SamePath(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	if absA == absB {
		return true
	}
	// Case-insensitive filesystems (Windows/macOS) compare equal here.
	return strings.EqualFold(absA, absB)
}

// IsolatedHome reports whether home is safe to use from a test process, i.e. it
// is set and does not point at the production fallback home. A process whose
// home cannot be determined is not considered isolated.
func IsolatedHome(home string) bool {
	home = strings.TrimSpace(home)
	if home == "" {
		return false
	}
	defaultHome := DefaultHome()
	if defaultHome == "" {
		return false
	}
	return !SamePath(home, defaultHome)
}

// EnsureIsolatedHome guarantees that YAKIT_HOME does not point at the real
// "~/yakit-projects" directory. When it does (or when it is unset), a fresh
// temporary home is allocated, exported and returned together with relocated
// set to true. The caller must also reset any cached home state (for example
// consts.ResetYakitHomeOnce) before touching databases.
//
// It is intended for test entry points only and never mutates production paths.
func EnsureIsolatedHome() (home string, relocated bool) {
	current := os.Getenv("YAKIT_HOME")
	if IsolatedHome(current) {
		return current, false
	}
	root, err := os.MkdirTemp("", "yaklang-test-home-*")
	if err != nil {
		// Fall back to the process-wide isolated root; it is always private.
		if testRoot != "" {
			home = filepath.Join(testRoot, "yakit-projects")
			_ = os.MkdirAll(home, 0o700)
			_ = os.Setenv("YAKIT_HOME", home)
			return home, true
		}
		return current, false
	}
	home = filepath.Join(root, "yakit-projects")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return current, false
	}
	if err := os.Setenv("YAKIT_HOME", home); err != nil {
		return current, false
	}
	return home, true
}

// InTest reports whether this process was started as a Go test binary. Unlike
// testing.Testing, it also works during package initialization.
func InTest() bool {
	return isTestProcess(os.Args)
}

func isTestProcess(args []string) bool {
	if len(args) == 0 {
		return false
	}
	name := strings.ToLower(args[0])
	if strings.HasSuffix(name, ".test") || strings.HasSuffix(name, ".test.exe") {
		return true
	}
	// go test -c -o and IDE runners may rename the binary. They still pass
	// testing flags, including -test.paniconexit0 even without -v or -run.
	for _, arg := range args[1:] {
		if strings.HasPrefix(arg, "-test.") || strings.HasPrefix(arg, "--test.") {
			return true
		}
	}
	return false
}

func init() {
	if !InTest() {
		return
	}
	// Never trust an inherited YAKIT_HOME: developers and CI can have it set
	// to a real installation. Each test binary (including subprocesses) gets a
	// fresh root, so packages run by go test ./... cannot share state either.
	root, err := os.MkdirTemp("", "yaklang-test-*")
	if err != nil {
		panic(fmt.Errorf("create isolated Yakit test environment: %w", err))
	}
	home := filepath.Join(root, "yakit-projects")
	if err := os.Mkdir(home, 0o700); err != nil {
		panic(fmt.Errorf("create isolated Yakit test home: %w", err))
	}
	if err := os.Setenv("YAKIT_HOME", home); err != nil {
		panic(fmt.Errorf("set isolated Yakit test home: %w", err))
	}
	testRoot = root
	// Absolute paths and remote DSNs bypass YAKIT_HOME. Only discard inherited
	// values here; tests may subsequently set their own fixture paths explicitly.
	for _, key := range []string{
		"YAK_DEFAULT_PROJECT_DATABASE_NAME",
		"YAK_DEFAULT_PROFILE_DATABASE_NAME",
		"SSA_DATABASE_RAW",
	} {
		if err := os.Unsetenv(key); err != nil {
			panic(fmt.Errorf("clear inherited Yakit database setting %s: %w", key, err))
		}
	}
	// Keep the root for the process lifetime: async database writers and child
	// engines may still use it after a test returns. The OS temp directory also
	// keeps failed-test artifacts separate from the user's persisted data.
}
