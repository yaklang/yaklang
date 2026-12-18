package filesys

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

type walkErrorRecord struct {
	path string
	err  error
}

func skipWalkPermissionTest(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("directory permission bits are not enforced on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root can read directories regardless of permission bits")
	}
}

func TestRecursiveOnErrorUnreadableSubdirectory(t *testing.T) {
	skipWalkPermissionTest(t)

	root := t.TempDir()
	unreadableDir := filepath.Join(root, "unreadable")
	require.NoError(t, os.Mkdir(unreadableDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(unreadableDir, "hidden.txt"), []byte("hidden"), 0o600))
	readableFile := filepath.Join(root, "readable.txt")
	require.NoError(t, os.WriteFile(readableFile, []byte("readable"), 0o600))
	require.NoError(t, os.Chmod(unreadableDir, 0o000))
	t.Cleanup(func() { _ = os.Chmod(unreadableDir, 0o755) })

	cases := []struct {
		name    string
		onError func(func(pathname string, err error)) Option
	}{
		{
			name: "WithOnError",
			onError: func(record func(pathname string, err error)) Option {
				return WithOnError(record)
			},
		},
		{
			name: "withYaklangOnError",
			onError: func(record func(pathname string, err error)) Option {
				return withYaklangOnError(record)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var walkErrors []walkErrorRecord
			var visited []string

			onError := tc.onError(func(pathname string, err error) {
				walkErrors = append(walkErrors, walkErrorRecord{path: pathname, err: err})
			})

			err := Recursive(root,
				onError,
				WithFileStat(func(pathname string, info fs.FileInfo) error {
					visited = append(visited, pathname)
					return nil
				}),
			)
			require.NoError(t, err)
			require.Contains(t, visited, readableFile)
			require.NotContains(t, visited, filepath.Join(unreadableDir, "hidden.txt"))
			require.Len(t, walkErrors, 1)
			require.Equal(t, unreadableDir, walkErrors[0].path)
			require.Error(t, walkErrors[0].err)
		})
	}
}

func TestRecursiveOnErrorUnreadableRoot(t *testing.T) {
	skipWalkPermissionTest(t)

	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o600))
	require.NoError(t, os.Chmod(root, 0o000))
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })

	var walkErrors []walkErrorRecord
	err := Recursive(root, WithOnError(func(pathname string, err error) {
		walkErrors = append(walkErrors, walkErrorRecord{path: pathname, err: err})
	}))

	require.Error(t, err)
	require.Len(t, walkErrors, 1)
	require.Equal(t, root, walkErrors[0].path)
	require.Error(t, walkErrors[0].err)
}

func TestRecursiveOnErrorBrokenSymlink(t *testing.T) {
	root := t.TempDir()
	readableFile := filepath.Join(root, "readable.txt")
	require.NoError(t, os.WriteFile(readableFile, []byte("readable"), 0o600))

	danglingFile := filepath.Join(root, "dangling.txt")
	err := os.Symlink(filepath.Join(root, "does-not-exist"), danglingFile)
	if err != nil {
		t.Skipf("symlink is not supported: %v", err)
	}

	var walkErrors []walkErrorRecord
	var visited []string
	err = Recursive(root,
		WithOnError(func(pathname string, err error) {
			walkErrors = append(walkErrors, walkErrorRecord{path: pathname, err: err})
		}),
		WithFileStat(func(pathname string, info fs.FileInfo) error {
			visited = append(visited, pathname)
			return nil
		}),
	)

	require.NoError(t, err)
	require.Contains(t, visited, readableFile)
	require.NotContains(t, visited, danglingFile)
	require.Len(t, walkErrors, 1)
	require.Equal(t, danglingFile, walkErrors[0].path)
	require.Error(t, walkErrors[0].err)
}

func TestRecursiveDirStatSkipDirDoesNotReadPrunedDirectory(t *testing.T) {
	skipWalkPermissionTest(t)

	root := t.TempDir()
	excludedDir := filepath.Join(root, "excluded_secret")
	require.NoError(t, os.Mkdir(excludedDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(excludedDir, "secret.txt"), []byte("secret"), 0o600))
	require.NoError(t, os.Chmod(excludedDir, 0o000))
	t.Cleanup(func() { _ = os.Chmod(excludedDir, 0o755) })

	okDir := filepath.Join(root, "ok")
	require.NoError(t, os.Mkdir(okDir, 0o755))
	visitedFile := filepath.Join(okDir, "a.txt")
	require.NoError(t, os.WriteFile(visitedFile, []byte("ok"), 0o600))

	cases := []struct {
		name string
		opt  Option
	}{
		{
			name: "withYaklangDirStatEx",
			opt: withYaklangDirStatEx(func(pathname string, info os.FileInfo, skipDir func(), stop func()) {
				if filepath.Base(pathname) == "excluded_secret" {
					skipDir()
				}
			}),
		},
		{
			name: "WithDirStat",
			opt: WithDirStat(func(pathname string, info fs.FileInfo) error {
				if filepath.Base(pathname) == "excluded_secret" {
					return SkipDir
				}
				return nil
			}),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var walkErrors []walkErrorRecord
			var visited []string

			err := Recursive(root,
				tc.opt,
				WithOnError(func(pathname string, err error) {
					walkErrors = append(walkErrors, walkErrorRecord{path: pathname, err: err})
				}),
				WithFileStat(func(pathname string, info fs.FileInfo) error {
					visited = append(visited, pathname)
					return nil
				}),
			)

			require.NoError(t, err)
			require.Contains(t, visited, visitedFile)
			require.NotContains(t, visited, filepath.Join(excludedDir, "secret.txt"))
			require.Empty(t, walkErrors)
		})
	}
}
