package ssa

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// TestProgramFilePathCacheInvalidatesOnNewSources covers the DBWrite hazard of
// a program-scoped path cache: a source registered or persisted while rules
// were already reading would otherwise keep the cached miss forever.
func TestProgramFilePathCacheInvalidatesOnNewSources(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)

	prog := newProgramWithTTL(programName, 0, ProgramCacheDBWrite, filesys.NewVirtualFs())
	cache := prog.FilePathCache()
	require.NotNil(t, cache)

	editor := memedit.NewMemEditor("package demo")
	editor.SetProgramName(programName)
	editor.SetFolderPath("/src/")
	editor.SetFileName("demo.go")
	hash := editor.GetIrSourceHash()
	require.NotEmpty(t, hash)

	cache.Store(hash, "")
	prog.SaveEditor(editor)
	_, ok := cache.Lookup(hash)
	require.False(t, ok, "registering a source must drop a path cached before it existed")

	cache.Store(hash, "")
	require.NotNil(t, prog.Cache.sources)
	prog.Cache.sources.markPersisted(hash)
	_, ok = cache.Lookup(hash)
	require.False(t, ok, "persisting a source must drop a path cached before the write")
}

// TestProgramFilePathCacheIsLazy keeps the memo off the per-program cost list:
// a program that never filters by file must not allocate a table.
func TestProgramFilePathCacheIsLazy(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)

	prog := newProgramWithTTL(programName, 0, ProgramCacheDBWrite, filesys.NewVirtualFs())
	prog.invalidateFilePathCache("missing-hash")
	require.Nil(t, prog.filePathCache, "invalidation must not create the cache")

	require.NotNil(t, prog.FilePathCache())
	require.Same(t, prog.FilePathCache(), prog.FilePathCache(), "the memo is program-scoped, not per call")
}
