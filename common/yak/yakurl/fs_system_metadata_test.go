package yakurl

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func newFileListParams(path string, query ...*ypb.KVPair) *ypb.RequestYakURLParams {
	return &ypb.RequestYakURLParams{
		Method: "GET",
		Url: &ypb.YakURL{
			Schema: "file",
			Path:   path,
			Query: append([]*ypb.KVPair{
				{Key: "op", Value: "list"},
			}, query...),
		},
	}
}

// seedYakURLMetadataDir 造一个真实目录：正常文件 + 用户点文件 + macOS 系统垃圾。
func seedYakURLMetadataDir(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, rel := range []string{
		"main.go", "README.md", "sub/helper.go", "sub/deep/x.go",
		".git/config", ".env", ".gitignore",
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

func resourceBaseNames(resources []*ypb.YakURLResource) []string {
	names := make([]string, 0, len(resources))
	for _, r := range resources {
		names = append(names, filepath.Base(r.GetPath()))
	}
	sort.Strings(names)
	return names
}

func TestFileSystemActionListHidesMacOSSystemMetadata(t *testing.T) {
	root := seedYakURLMetadataDir(t)
	filesys.SetShowSystemMetadata(false)
	t.Cleanup(func() { filesys.SetShowSystemMetadata(false) })

	action := &fileSystemAction{fs: filesys.NewLocalFs()}
	resp, err := action.Get(newFileListParams(root))
	require.NoError(t, err)

	require.Equal(t, []string{".env", ".git", ".gitignore", "README.md", "main.go", "sub"}, resourceBaseNames(resp.GetResources()))
	require.Equal(t, int64(6), resp.GetTotal())
}

func TestFileSystemActionListSubdirHidesSystemMetadata(t *testing.T) {
	root := seedYakURLMetadataDir(t)
	filesys.SetShowSystemMetadata(false)
	t.Cleanup(func() { filesys.SetShowSystemMetadata(false) })

	action := &fileSystemAction{fs: filesys.NewLocalFs()}
	resp, err := action.Get(newFileListParams(filepath.Join(root, "sub")))
	require.NoError(t, err)
	require.Equal(t, []string{"deep", "helper.go"}, resourceBaseNames(resp.GetResources()))
}

// op=search 走的是另一条遍历：系统垃圾文件里的内容不该出现在搜索结果里。
func TestFileSystemActionSearchSkipsSystemMetadata(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("needle\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".DS_Store"), []byte("needle\n"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".Trashes", "501"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".Trashes", "501", "x"), []byte("needle\n"), 0o644))

	filesys.SetShowSystemMetadata(false)
	t.Cleanup(func() { filesys.SetShowSystemMetadata(false) })

	action := &fileSystemAction{fs: filesys.NewLocalFs()}
	params := &ypb.RequestYakURLParams{
		Method: "GET",
		Url: &ypb.YakURL{
			Schema: "file",
			Path:   root,
			Query: []*ypb.KVPair{
				{Key: "op", Value: "search"},
				{Key: "keyword", Value: "needle"},
				{Key: "global", Value: "true"},
			},
		},
	}
	resp, err := action.Get(params)
	require.NoError(t, err)
	require.Equal(t, []string{"main.go"}, resourceBaseNames(resp.GetResources()))

	// 同一个请求加上 showSystemMetadata 后，垃圾文件重新参与搜索。
	params.Url.Query = append(params.Url.Query, &ypb.KVPair{Key: "showSystemMetadata", Value: "true"})
	resp, err = action.Get(params)
	require.NoError(t, err)
	require.Equal(t, []string{".DS_Store", "main.go", "x"}, resourceBaseNames(resp.GetResources()))
}

// HaveChildrenNodes 必须与同一 query 下列举出来的子节点一致：只剩 .DS_Store 的
// 目录在 UI 上应该显示为「没有子节点」，否则前端展开后会得到一个空列表。
func TestFileSystemActionHaveChildrenNodesMatchesFilteredListing(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "only_junk"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "only_junk", ".DS_Store"), []byte("x"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "has_real"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "has_real", ".DS_Store"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "has_real", "a.go"), []byte("x"), 0o644))

	filesys.SetShowSystemMetadata(false)
	t.Cleanup(func() { filesys.SetShowSystemMetadata(false) })

	action := &fileSystemAction{fs: filesys.NewLocalFs()}
	resp, err := action.Get(newFileListParams(root))
	require.NoError(t, err)

	byName := make(map[string]*ypb.YakURLResource, len(resp.GetResources()))
	for _, r := range resp.GetResources() {
		byName[filepath.Base(r.GetPath())] = r
	}
	require.False(t, byName["only_junk"].GetHaveChildrenNodes(), "a dir whose only child is .DS_Store must report no children")
	require.True(t, byName["has_real"].GetHaveChildrenNodes())
}

func TestFileSystemActionListShowSystemMetadataQuery(t *testing.T) {
	root := seedYakURLMetadataDir(t)
	filesys.SetShowSystemMetadata(false)
	t.Cleanup(func() { filesys.SetShowSystemMetadata(false) })

	action := &fileSystemAction{fs: filesys.NewLocalFs()}
	for _, key := range []string{"showSystemMetadata", "includeHidden"} {
		resp, err := action.Get(newFileListParams(root, &ypb.KVPair{Key: key, Value: "true"}))
		require.NoErrorf(t, err, "query %s", key)
		names := resourceBaseNames(resp.GetResources())
		require.Containsf(t, names, ".DS_Store", "query %s must bypass the default hiding", key)
		require.Containsf(t, names, "._main.go", "query %s must bypass the default hiding", key)
	}
}

func TestFileSystemActionListEnvSwitchShowsSystemMetadata(t *testing.T) {
	root := seedYakURLMetadataDir(t)
	filesys.SetShowSystemMetadata(true)
	t.Cleanup(func() { filesys.SetShowSystemMetadata(false) })

	action := &fileSystemAction{fs: filesys.NewLocalFs()}
	resp, err := action.Get(newFileListParams(root))
	require.NoError(t, err)
	names := resourceBaseNames(resp.GetResources())
	require.Contains(t, names, ".DS_Store")
	require.Contains(t, names, ".apdisk")
}
