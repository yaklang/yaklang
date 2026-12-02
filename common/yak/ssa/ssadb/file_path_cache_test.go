package ssadb

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/memedit"
)

// seedProgramSources inserts one IrSource row per source under prog and
// returns codes that point at those hashes.
func seedProgramSources(t testing.TB, prog string, count int) []*IrCode {
	t.Helper()
	db := GetDB()
	require.NoError(t, db.AutoMigrate(&IrSource{}).Error)

	codes := make([]*IrCode, 0, count)
	for i := 0; i < count; i++ {
		editor := memedit.NewMemEditor(fmt.Sprintf("// unique content %s %d", prog, i))
		editor.SetProgramName(prog)
		editor.SetFolderPath("/src/")
		editor.SetFileName(fmt.Sprintf("f%d.go", i))
		source := MarshalFile(editor)
		require.NoError(t, source.Save(db))
		codes = append(codes, &IrCode{
			CodeID:         int64(i + 1),
			ProgramName:    prog,
			Opcode:         1,
			SourceCodeHash: source.SourceCodeHash,
		})
	}
	return codes
}

func runFileFilter(t testing.TB, codes []*IrCode, prog string, includeFiles []string, cache *FilePathCacheMemo) []*IrCode {
	t.Helper()
	in := make(chan *IrCode, len(codes))
	for _, code := range codes {
		in <- code
	}
	close(in)
	out := FilterIrCodeChanWithCache(context.Background(), in, includeFiles, FileFilterInclude, prog, cache)
	var kept []*IrCode
	for ir := range out {
		kept = append(kept, ir)
	}
	return kept
}

// TestFilePathCacheReusedAcrossFilterRuns proves the program-scoped memo pays
// for each hash once. Before it was hoisted, every filter run built its own
// table, so rule N resolved the same hashes again.
func TestFilePathCacheReusedAcrossFilterRuns(t *testing.T) {
	setupA2LoaderDB(t)
	prog := "path-cache-prog"
	codes := seedProgramSources(t, prog, 12)

	cache := NewFilePathCacheMemo()
	first := runFileFilter(t, codes, prog, []string{"/src/f3.go"}, cache)
	require.Len(t, first, 1, "include keeps exactly the requested file")
	require.Equal(t, len(codes), cache.Len())
	_, missesAfterFirst := cache.Stats()
	require.EqualValues(t, len(codes), int(missesAfterFirst), "every hash is resolved once")

	second := runFileFilter(t, codes, prog, []string{"/src/f7.go"}, cache)
	require.Len(t, second, 1)
	_, missesAfterSecond := cache.Stats()
	require.EqualValues(t, len(codes), int(missesAfterSecond),
		"a second rule must not resolve any hash again")

	hits, _ := cache.Stats()
	require.EqualValues(t, len(codes), int(hits))
}

func TestFilePathCacheForgetDropsStaleEntry(t *testing.T) {
	cache := NewFilePathCacheMemo()
	cache.Store("hash-a", "")
	path, ok := cache.Lookup("hash-a")
	require.True(t, ok, "a cached miss must be reported as a hit")
	require.Empty(t, path)

	cache.Forget("hash-a")
	_, ok = cache.Lookup("hash-a")
	require.False(t, ok, "Forget must force a reload for that hash")
	require.Zero(t, cache.Len(), "the forgotten hash is the only entry")
}

func TestFilePathCacheWithoutMemoStillFilters(t *testing.T) {
	setupA2LoaderDB(t)
	prog := "path-cache-nil-prog"
	codes := seedProgramSources(t, prog, 3)

	kept := runFileFilter(t, codes, prog, []string{"/src/f1.go"}, nil)
	require.Len(t, kept, 1, "a nil cache must not disable filtering")
}

// BenchmarkFilePathResolutionPerRule compares a fresh hash→path table per rule
// (the previous shape) with one program-scoped table shared by every rule.
func BenchmarkFilePathResolutionPerRule(b *testing.B) {
	setupA2LoaderDB(b)
	prog := "path-cache-bench"
	codes := seedProgramSources(b, prog, 200)
	files := []string{"/src/f0.go"}

	b.Run("fresh-cache-per-rule", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			runFileFilter(b, codes, prog, files, NewFilePathCacheMemo())
		}
	})
	b.Run("program-cache", func(b *testing.B) {
		cache := NewFilePathCacheMemo()
		runFileFilter(b, codes, prog, files, cache) // warm
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			runFileFilter(b, codes, prog, files, cache)
		}
	})
}
