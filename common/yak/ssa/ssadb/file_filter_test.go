package ssadb

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFilePathMatcherMatchesPerPathFilter(t *testing.T) {
	files := []string{"/src/main.go", "src/util.go", "/prog/src/lib.go"}
	paths := []string{
		"",
		"/src/main.go",
		"src/main.go",
		"/src/util.go",
		"/src/other.go",
		"/prog/src/lib.go",
		"prog/src/lib.go",
		"/prog/src/lib.go/",
		"/other/main.go",
	}
	for _, mode := range []FileFilterMode{FileFilterNone, FileFilterInclude, FileFilterExclude} {
		t.Run(fmt.Sprintf("mode=%d", mode), func(t *testing.T) {
			set := BuildFilePathSet(files, "prog")
			matcher := NewFilePathMatcher(files, mode, "prog")
			for _, p := range paths {
				expected := PathPassesFileFilter(p, set, mode, "prog")
				require.Equal(t, expected, matcher.Allow(p), "path=%q", p)
			}
		})
	}
}

func TestFilePathMatcherEmptyFilterIsInactive(t *testing.T) {
	matcher := NewFilePathMatcher(nil, FileFilterInclude, "prog")
	require.False(t, matcher.Active())
	require.True(t, matcher.Allow("/src/main.go"), "an unused include list must not reject files")

	exclude := NewFilePathMatcher(nil, FileFilterExclude, "prog")
	require.False(t, exclude.Active())
	require.True(t, exclude.Allow("/src/main.go"))

	var nilMatcher *FilePathMatcher
	require.True(t, nilMatcher.Allow("/src/main.go"))
	require.Zero(t, nilMatcher.Evaluated())
}

func TestFilePathMatcherEvaluatesEachPathOnce(t *testing.T) {
	matcher := NewFilePathMatcher([]string{"/src/skip.go"}, FileFilterExclude, "prog")
	for i := 0; i < 1000; i++ {
		require.False(t, matcher.Allow("/src/skip.go"))
		require.True(t, matcher.Allow("/src/keep.go"))
		require.True(t, matcher.Allow(""))
	}
	require.Equal(t, 2, matcher.Evaluated(), "one full filter run per distinct path")
}

// TestFilePathMatcherPreservesIncludeAndExcludeSemantics pins the combined
// decision used by instruction filtering: include rejects files outside its
// list, exclude rejects files inside its own, and the empty path survives both.
func TestFilePathMatcherPreservesIncludeAndExcludeSemantics(t *testing.T) {
	include := NewFilePathMatcher([]string{"/pkg/a.go", "/pkg/b.go"}, FileFilterInclude, "prog")
	exclude := NewFilePathMatcher([]string{"/pkg/b.go"}, FileFilterExclude, "prog")
	keep := func(p string) bool { return include.Allow(p) && exclude.Allow(p) }

	require.True(t, keep("/pkg/a.go"))
	require.False(t, keep("/pkg/b.go"), "exclude wins over include")
	require.False(t, keep("/pkg/c.go"), "include drops files outside its list")
	require.True(t, keep(""), "extern/lib rows carry no file path and must be kept")
}

const benchPathCount = 64
const benchInstructionCount = 100000

func benchPaths() []string {
	paths := make([]string, benchPathCount)
	for i := range paths {
		paths[i] = fmt.Sprintf("/src/dir%d/file%d.go", i%8, i)
	}
	return paths
}

// BenchmarkFileFilterPerInstruction is the old shape: two full filter runs per
// instruction, repeated for instructions that share a file.
func BenchmarkFileFilterPerInstruction(b *testing.B) {
	paths := benchPaths()
	files := paths[:benchPathCount/2]
	set := BuildFilePathSet(files, "prog")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		kept := 0
		for j := 0; j < benchInstructionCount; j++ {
			p := paths[j%benchPathCount]
			if !PathPassesFileFilter(p, set, FileFilterInclude, "prog") {
				continue
			}
			if !PathPassesFileFilter(p, set, FileFilterExclude, "prog") {
				continue
			}
			kept++
		}
		_ = kept
	}
}

// BenchmarkFileFilterWithMatcher is the new shape: both decisions are computed
// once per distinct path and then read from the table.
func BenchmarkFileFilterWithMatcher(b *testing.B) {
	paths := benchPaths()
	files := paths[:benchPathCount/2]
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		include := NewFilePathMatcher(files, FileFilterInclude, "prog")
		exclude := NewFilePathMatcher(files, FileFilterExclude, "prog")
		kept := 0
		for j := 0; j < benchInstructionCount; j++ {
			p := paths[j%benchPathCount]
			if !include.Allow(p) {
				continue
			}
			if !exclude.Allow(p) {
				continue
			}
			kept++
		}
		_ = kept
	}
}
