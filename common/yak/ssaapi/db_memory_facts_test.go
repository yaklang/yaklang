package ssaapi_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/lifetime"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestMemoryFactsSurviveDatabaseReload(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)

	fs := filesys.NewVirtualFs()
	fs.AddFile("/proj/main.c", `#include <stdlib.h>

int main(void) {
    int *p = (int *)malloc(sizeof(int));
    if (!p) return 1;
    *p = 7;
    return 0;
}`)

	compiled, err := ssaapi.ParseProjectWithFS(fs,
		ssaapi.WithLanguage(ssaconfig.C),
		ssaapi.WithProgramName(programName),
		ssaconfig.WithCompileConcurrency(1),
	)
	require.NoError(t, err)
	require.NotEmpty(t, compiled, "compile result")
	// Project compilation uses an isolated SQLite shard when the catalog is
	// file-backed. Query the program's writer, not the catalog.
	factDB := compiled[0].Program.Cache.DB()
	require.NotNil(t, factDB)
	var objectRows int64
	require.NoError(t, factDB.Model(&ssadb.IrMemObject{}).
		Where("program_name = ?", programName).Count(&objectRows).Error)
	require.Positive(t, objectRows, "memory objects must be stored in ir_mem_objects_v1")
	var edgeRows int64
	require.NoError(t, factDB.Model(&ssadb.IrAliasEdge{}).
		Where("program_name = ?", programName).Count(&edgeRows).Error)
	require.Positive(t, edgeRows, "alias edges must be stored in ir_alias_edges_v1")

	ssaapi.ProgramCache.Remove(programName)
	defer ssaapi.ProgramCache.Remove(programName)
	loaded, err := ssaapi.FromDatabase(programName)
	require.NoError(t, err)
	require.NotNil(t, loaded)
	require.NotEmpty(t, loaded.Program.MemFacts().ObjectsByKind(ssadb.MemObjectHeap),
		"heap allocation facts must survive reload")
	require.NotEmpty(t, loaded.Program.MemFacts().AllAliasEdges(), "alias edges must survive reload")

	result, err := loaded.SyntaxFlowWithError(`*<heapAlloc()> as $hit`)
	require.NoError(t, err)
	require.Positive(t, result.GetValues("hit").Len(), "heapAlloc must work after database reload")

	result, err = loaded.SyntaxFlowWithError(`p<pointsTo()> as $hit`)
	require.NoError(t, err)
	require.Positive(t, result.GetValues("hit").Len(), "pointsTo must work after database reload")
}

func TestLifetimeFindingSurvivesDatabaseReload(t *testing.T) {
	const source = `#include <stdlib.h>
int keep(void) { int *p = (int *)malloc(4); return 0; }
int release(void) { int *q = (int *)malloc(4); free(q); return 0; }`
	check := func(p *ssaapi.Program) []int64 {
		t.Helper()
		findings := lifetime.FindMemLeaks(p.Program)
		require.NotEmpty(t, findings)
		var allocs []int64
		allocsSeen := make(map[int64]struct{})
		for _, obj := range p.Program.MemFacts().ObjectsByKind(ssadb.MemObjectHeap) {
			if obj != nil {
				allocsSeen[obj.ObjectID] = struct{}{}
			}
		}
		for _, f := range findings {
			require.Equal(t, "keep", f.Use.GetFunc().GetName(), "released allocation must not be reported")
			_, ok := allocsSeen[f.Use.GetId()]
			require.True(t, ok, "leaked allocation must be a stored heap object")
			allocs = append(allocs, f.Use.GetId())
		}
		result, err := p.SyntaxFlowWithError(`*<memLeak()> as $hit`)
		require.NoError(t, err)
		var hits []int64
		for _, hit := range result.GetValues("hit") {
			hits = append(hits, hit.GetId())
		}
		require.ElementsMatch(t, allocs, hits)
		return allocs
	}
	p, err := ssaapi.Parse(source, ssaapi.WithLanguage(ssaconfig.C))
	require.NoError(t, err)
	check(p)
	name := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), name)
	defer ssaapi.ProgramCache.Remove(name)
	fs := filesys.NewVirtualFs()
	fs.AddFile("/proj/lifetime.c", source)
	compiled, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(ssaconfig.C), ssaapi.WithProgramName(name), ssaconfig.WithCompileConcurrency(1))
	require.NoError(t, err)
	require.NotEmpty(t, compiled)
	want := check(compiled[0])
	ssaapi.ProgramCache.Remove(name)
	loaded, err := ssaapi.FromDatabase(name)
	require.NoError(t, err)
	require.Equal(t, ssa.ProgramCacheDBRead, loaded.Program.DatabaseKind)
	require.NotSame(t, compiled[0].Program, loaded.Program)
	require.ElementsMatch(t, want, check(loaded))
}

// TestLegacyProgramMemoryFactsCoverage covers the upgrade path for programs
// persisted before ir_mem_* tables and their schema version existed. A direct
// rescan must report the program as uncovered, while recompiling the same
// source must produce facts and findings.
func TestLegacyProgramMemoryFactsCoverage(t *testing.T) {
	const source = `void f(void) {
    int values[3] = {0, 0, 0};
    values[4] = 9;
}`
	compile := func(name string) *ssaapi.Program {
		t.Helper()
		fs := filesys.NewVirtualFs()
		fs.AddFile("/proj/legacy-oob.c", source)
		progs, err := ssaapi.ParseProjectWithFS(fs,
			ssaapi.WithLanguage(ssaconfig.C),
			ssaapi.WithProgramName(name),
			ssaconfig.WithCompileConcurrency(1),
		)
		require.NoError(t, err)
		require.NotEmpty(t, progs)
		return progs[0]
	}

	legacyName := uuid.NewString()
	recompiledName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), legacyName)
	defer ssadb.DeleteProgram(ssadb.GetDB(), recompiledName)
	defer ssaapi.ProgramCache.Remove(legacyName)
	defer ssaapi.ProgramCache.Remove(recompiledName)

	legacy := compile(legacyName)
	ok, reason := legacy.MemoryFactsCoverage()
	require.True(t, ok, reason)
	var marker ssadb.IrProgram
	require.NoError(t, ssadb.GetDB().Where("program_name = ?", legacyName).First(&marker).Error)
	require.Equal(t, ssadb.MemFactsSchemaVersion, marker.MemFactsVersion)

	// Simulate a program written by an older engine: the IR remains, but the
	// fact tables and version marker do not exist.
	db := ssadb.GetDB()
	require.NoError(t, db.Model(&ssadb.IrProgram{}).
		Where("program_name = ?", legacyName).
		Update("mem_facts_version", 0).Error)
	for _, model := range []any{
		&ssadb.IrMemObject{},
		&ssadb.IrMemOp{},
		&ssadb.IrAliasEdge{},
	} {
		require.NoError(t, db.Where("program_name = ?", legacyName).Delete(model).Error)
	}
	ssaapi.ProgramCache.Remove(legacyName)

	loaded, err := ssaapi.FromDatabase(legacyName)
	require.NoError(t, err)
	require.NotNil(t, loaded)
	ok, reason = loaded.MemoryFactsCoverage()
	require.False(t, ok, "legacy program without facts must be reported as uncovered")
	require.Contains(t, reason, "recompile")
	_, err = loaded.SyntaxFlowWithError(`*<oob()> as $hit`)
	require.Error(t, err, "a fact-dependent rule must not silently return an empty result")
	require.Contains(t, err.Error(), "recompile")

	recompiled := compile(recompiledName)
	ok, reason = recompiled.MemoryFactsCoverage()
	require.True(t, ok, reason)
	result, err := recompiled.SyntaxFlowWithError(`*<oob()> as $hit`)
	require.NoError(t, err)
	require.Positive(t, result.GetValues("hit").Len(), "recompiled program must produce the OOB finding")
}
