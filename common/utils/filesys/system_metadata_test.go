package filesys_test

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
)

// systemMetadataNames 与 userVisibleDotfiles 用来固定测试意图：
// 前者是 macOS 系统垃圾，后者是用户真实可见、绝对不能被隐藏的点文件。
var systemMetadataNames = []string{
	".DS_Store",
	"._main.go",
	".Spotlight-V100",
	".Trashes",
	".fseventsd",
	".TemporaryItems",
	".DocumentRevisions-V100",
	".apdisk",
	".VolumeIcon.icns",
}

var userVisibleDotfiles = []string{
	".git",
	".env",
	".gitignore",
	".github",
	".vscode",
}

func TestIsSystemMetadataName(t *testing.T) {
	for _, name := range systemMetadataNames {
		require.Truef(t, filesys.IsSystemMetadataName(name), "%s should be treated as macOS system metadata", name)
	}
	for _, name := range userVisibleDotfiles {
		require.Falsef(t, filesys.IsSystemMetadataName(name), "%s is a user dotfile and must stay visible", name)
	}
	for _, name := range []string{"", "main.go", "DS_Store", ".DS_Store.bak", "x.DS_Store", "_.x", ".envrc"} {
		require.Falsef(t, filesys.IsSystemMetadataName(name), "%s must not be hidden", name)
	}
}

func TestShouldHideSystemMetadataToggle(t *testing.T) {
	filesys.SetShowSystemMetadata(false)
	t.Cleanup(func() { filesys.SetShowSystemMetadata(false) })

	require.True(t, filesys.ShouldHideSystemMetadata(".DS_Store"))
	require.False(t, filesys.ShouldHideSystemMetadata(".git"))

	filesys.SetShowSystemMetadata(true)
	require.False(t, filesys.ShouldHideSystemMetadata(".DS_Store"))
	require.True(t, filesys.IsSystemMetadataName(".DS_Store"), "IsSystemMetadataName is a pure match and ignores the switch")
}

func TestFilterSystemMetadataEntries(t *testing.T) {
	root := seedMetadataDir(t)
	all := listNames(t, root)
	require.Contains(t, all, ".DS_Store")

	filesys.SetShowSystemMetadata(false)
	t.Cleanup(func() { filesys.SetShowSystemMetadata(false) })

	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	filtered := filesys.FilterSystemMetadataEntries(entries)
	names := make([]string, 0, len(filtered))
	for _, e := range filtered {
		names = append(names, e.Name())
	}
	sort.Strings(names)

	require.Equal(t, []string{".env", ".git", ".github", ".gitignore", ".vscode", "README.md", "main.go", "sub"}, names)
	require.Equal(t, all, listNames(t, root), "filtering must not touch the filesystem")
}

// seedMetadataDir 造一个真实目录：正常文件 + 用户点文件 + macOS 系统垃圾。
func seedMetadataDir(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, rel := range []string{
		"main.go", "README.md", "sub/helper.go",
		".git/config", ".env", ".gitignore", ".github/workflow.yml", ".vscode/settings.json",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte("x"), 0o644))
	}
	for _, rel := range []string{
		".DS_Store", "sub/.DS_Store", "._main.go", ".Spotlight-V100/store.db",
		".Trashes/501/x", ".fseventsd/0000000000", ".TemporaryItems/x",
		".DocumentRevisions-V100/x", ".apdisk", ".VolumeIcon.icns",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte("x"), 0o644))
	}
	return root
}

func listNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

// subBaseNames 列出 FileNode 直接子节点的基名（Children 的 key 是全路径）。
func subBaseNames(node *filesys.FileNode) []string {
	names := make([]string, 0, len(node.Children))
	for k := range node.Children {
		names = append(names, filepath.Base(k))
	}
	sort.Strings(names)
	return names
}

func hasSystemMetadata(name string) bool {
	for _, junk := range systemMetadataNames {
		if name == junk || filepath.Base(name) == junk {
			return true
		}
	}
	return false
}

// --- 目录列举链路（Recursive 是 yakurl/监控共用的遍历器） ---

func TestRecursiveFilterSystemMetadata(t *testing.T) {
	root := seedMetadataDir(t)

	var without []string
	require.NoError(t, filesys.Recursive(root, filesys.WithStat(func(isDir bool, path string, info os.FileInfo) error {
		if !isDir {
			rel, err := filepath.Rel(root, path)
			require.NoError(t, err)
			without = append(without, rel)
		}
		return nil
	})))
	// 未开启过滤时沿用老行为：全部可见。
	require.Contains(t, without, ".DS_Store")

	var with []string
	require.NoError(t, filesys.Recursive(root,
		filesys.WithFilterSystemMetadata(),
		filesys.WithStat(func(isDir bool, path string, info os.FileInfo) error {
			rel, err := filepath.Rel(root, path)
			require.NoError(t, err)
			with = append(with, rel)
			return nil
		}),
	))
	for _, p := range with {
		require.Falsef(t, hasSystemMetadata(p), "system metadata leaked into recursive walk: %s", p)
	}
	for _, kept := range []string{".env", ".gitignore", "main.go", "README.md"} {
		require.Contains(t, with, kept)
	}
	require.Contains(t, with, filepath.Join(".git", "config"))
}

// --- 文件监控链路 ---

func TestGetCurrentFileTreeHidesSystemMetadata(t *testing.T) {
	root := seedMetadataDir(t)

	tree, err := filesys.GetCurrentFileTree(root)
	require.NoError(t, err)

	require.Equal(t, []string{
		".env", ".git", ".github", ".gitignore", ".vscode", "README.md", "main.go", "sub",
	}, subBaseNames(tree))

	// 子目录里的 .DS_Store 也必须过滤。
	sub := tree.Children[filepath.Join(root, "sub")]
	require.NotNil(t, sub)
	require.Equal(t, []string{"helper.go"}, subBaseNames(sub))
}

func TestGetCurrentFileTreeShowsSystemMetadataWhenEnabled(t *testing.T) {
	root := seedMetadataDir(t)
	filesys.SetShowSystemMetadata(true)
	t.Cleanup(func() { filesys.SetShowSystemMetadata(false) })

	tree, err := filesys.GetCurrentFileTree(root)
	require.NoError(t, err)
	require.Contains(t, subBaseNames(tree), ".DS_Store")
	require.Contains(t, subBaseNames(tree), "._main.go")
}

func TestWatchPathHidesSystemMetadataEvents(t *testing.T) {
	root := seedMetadataDir(t)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	events := make(chan *filesys.EventSet, 32)
	monitor, err := filesys.WatchPath(ctx, root, func(set *filesys.EventSet) {
		select {
		case events <- set:
		default:
		}
	}, filesys.WithPollInterval(150*time.Millisecond))
	require.NoError(t, err)
	defer monitor.CancelFunc()

	// 先制造垃圾文件，给它足够时间被轮询到。
	require.NoError(t, os.WriteFile(filepath.Join(root, ".DS_Store"), []byte("junk"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "._new.go"), []byte("junk"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".Trashes"), 0o755))
	time.Sleep(700 * time.Millisecond)

	// 再制造一个真实文件，等它的事件，顺带验证前面的垃圾从未产生事件。
	require.NoError(t, os.WriteFile(filepath.Join(root, "appeared.go"), []byte("package main\n"), 0o644))

	var created []string
	deadline := time.After(8 * time.Second)
	for {
		select {
		case set := <-events:
			for _, e := range set.CreateEvents {
				created = append(created, e.Path)
			}
			sort.Strings(created)
			found := false
			for _, p := range created {
				if filepath.Base(p) == "appeared.go" {
					found = true
				}
			}
			if found {
				for _, p := range created {
					require.Falsef(t, hasSystemMetadata(p), "system metadata leaked into monitor events: %s", p)
				}
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for monitor events, got %v", created)
		}
	}
}

func TestWatchPathShowsSystemMetadataEventsWhenEnabled(t *testing.T) {
	root := seedMetadataDir(t)
	filesys.SetShowSystemMetadata(true)
	t.Cleanup(func() { filesys.SetShowSystemMetadata(false) })

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	events := make(chan *filesys.EventSet, 32)
	monitor, err := filesys.WatchPath(ctx, root, func(set *filesys.EventSet) {
		select {
		case events <- set:
		default:
		}
	}, filesys.WithPollInterval(150*time.Millisecond))
	require.NoError(t, err)
	defer monitor.CancelFunc()

	require.NoError(t, os.WriteFile(filepath.Join(root, "._brand_new.go"), []byte("junk"), 0o644))

	deadline := time.After(8 * time.Second)
	for {
		select {
		case set := <-events:
			for _, e := range set.CreateEvents {
				if filepath.Base(e.Path) == "._brand_new.go" {
					return
				}
			}
		case <-deadline:
			t.Fatal("timed out waiting for ._ event while system metadata is enabled")
		}
	}
}
