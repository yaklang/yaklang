package filesys

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type releasingSourceFS struct {
	*countingSourceFS
	releases int
}

func (f *releasingSourceFS) ReleasePreparationCaches() { f.releases++ }

func TestArchiveGroupKey(t *testing.T) {
	cases := map[string]string{
		"hotdeploy/ekp/WEB-INF/lib/a.jar/com/Foo.class": "hotdeploy/ekp/web-inf/lib/a.jar",
		"WEB-INF/lib/a.jar":                             "",
		"src/main/java/A.java":                          "",
		"x.war/WEB-INF/lib/y.jar/A.class":               "x.war/web-inf/lib/y.jar",
	}
	for path, want := range cases {
		require.Equal(t, want, ArchiveGroupKey(path), path)
	}
}

func TestPrefetchByArchiveReleasesPerWindow(t *testing.T) {
	paths := []string{
		"a.jar/x/A.class", "a.jar/x/B.class",
		"b.jar/y/C.class",
		"c.jar/z/D.class",
		"loose/E.class",
	}
	base := &releasingSourceFS{countingSourceFS: seedSourceFS(t, paths...)}
	s := NewFileCache()

	require.NoError(t, s.PrefetchByArchive(context.Background(), base, paths, 2, 1, ArchiveGroupKey, nil))
	for _, path := range paths {
		require.Equal(t, 1, base.readCount(path), path)
	}
	// 3 archive groups plus the shared loose group: one release per batch.
	require.Equal(t, 4, base.releases)

	base = &releasingSourceFS{countingSourceFS: seedSourceFS(t, paths...)}
	s = NewFileCache()
	require.NoError(t, s.PrefetchByArchive(context.Background(), base, paths, 2, 3, ArchiveGroupKey, nil))
	require.Equal(t, 2, base.releases)
}

func TestArchiveWindowDefaultAndOverride(t *testing.T) {
	t.Setenv("YAK_SSA_ARCHIVE_WINDOW", "")
	require.Equal(t, 16, ArchiveWindow())
	t.Setenv("YAK_SSA_ARCHIVE_WINDOW", "4")
	require.Equal(t, 4, ArchiveWindow())
	t.Setenv("YAK_SSA_ARCHIVE_WINDOW", "bad")
	require.Equal(t, 16, ArchiveWindow())
}
