package ssa

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func TestMatchInstructionsByVariableUsesMemoryIndexesWhileDBWrite(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)

	vf := filesys.NewVirtualFs()
	prog := newProgramWithTTL(programName, 0, ProgramCacheDBWrite, vf)
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	inst := builder.EmitUndefined("needle")
	prog.Cache.AddVariable("needle", inst)

	var ids []int64
	err := ssadb.GetDB().Model(&ssadb.IrIndex{}).Where("program_name = ?", programName).Pluck("value_id", &ids).Error
	require.NoError(t, err)
	require.Empty(t, ids, "DB should stay empty so the test only passes through memory indexes")

	results := MatchInstructionsByVariableWithExcludeFiles(
		context.Background(),
		prog,
		ssadb.ExactCompare,
		ssadb.NameMatch,
		"needle",
		nil,
	)
	require.Len(t, results, 1)
	require.Equal(t, inst.GetId(), results[0].GetId())
}

func TestMatchInstructionsByVariableReloadsSpilledInstructionFromMemoryIDIndex(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)

	vf := filesys.NewVirtualFs()
	prog := newProgramWithTTL(programName, 20*time.Millisecond, ProgramCacheDBWrite, vf)
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))

	left := builder.EmitUndefined("left")
	right := builder.EmitUndefined("right")
	inst := builder.EmitBinOp(OpAdd, left, right)
	prog.Cache.AddVariable("needle", inst)

	builder.Finish()
	waitInstructionSpilledAfterFinish(t, prog, programName, inst.GetId(), 20*time.Millisecond)

	results := MatchInstructionsByVariableWithExcludeFiles(
		context.Background(),
		prog,
		ssadb.ExactCompare,
		ssadb.NameMatch,
		"needle",
		nil,
	)
	require.Len(t, results, 1)
	require.Equal(t, inst.GetId(), results[0].GetId())
}

func TestMatchInstructionsByVariableMemoryPathStillHonorsExcludeFiles(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)

	vf := filesys.NewVirtualFs()
	prog := newProgramWithTTL(programName, 0, ProgramCacheDBWrite, vf)
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	inst := builder.EmitUndefined("needle")

	editor := memedit.NewMemEditor("needle")
	editor.SetProgramName(programName)
	editor.SetFileName("demo.java")
	editor.SetFolderPath("/src/")
	inst.SetRange(editor.GetFullRange())
	prog.Cache.AddVariable("needle", inst)

	results := MatchInstructionsByVariableWithExcludeFiles(
		context.Background(),
		prog,
		ssadb.ExactCompare,
		ssadb.NameMatch,
		"needle",
		[]string{editor.GetUrl()},
	)
	require.Empty(t, results)
}

// TestFilterInstructionsByFilesMatchesPerInstructionFilter keeps the cached
// path-decision table equivalent to the previous per-instruction calls. Each
// instruction used to run the include and the exclude filter separately.
func TestFilterInstructionsByFilesMatchesPerInstructionFilter(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)

	// A short TTL makes the instruction cache spill to the database, which is
	// the state a rule sees after compilation finished.
	ttl := 20 * time.Millisecond
	prog := newProgramWithTTL(programName, ttl, ProgramCacheDBWrite, filesys.NewVirtualFs())
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))

	keepEditor := memedit.NewMemEditor("keep")
	keepEditor.SetProgramName(programName)
	keepEditor.SetFolderPath("/src/")
	keepEditor.SetFileName("keep.go")

	skipEditor := memedit.NewMemEditor("skip")
	skipEditor.SetProgramName(programName)
	skipEditor.SetFolderPath("/src/")
	skipEditor.SetFileName("skip.go")

	var keepInsts, skipInsts []Instruction
	for i := 0; i < 50; i++ {
		keep := builder.EmitUndefined(fmt.Sprintf("keep_%d", i))
		keep.SetRange(keepEditor.GetFullRange())
		keepInsts = append(keepInsts, keep)

		skip := builder.EmitUndefined(fmt.Sprintf("skip_%d", i))
		skip.SetRange(skipEditor.GetFullRange())
		skipInsts = append(skipInsts, skip)
	}
	noRange := builder.EmitUndefined("no_range")

	all := append(append([]Instruction{}, keepInsts...), skipInsts...)
	all = append(all, noRange)

	ids := func(insts []Instruction) map[int64]struct{} {
		out := make(map[int64]struct{}, len(insts))
		for _, inst := range insts {
			out[inst.GetId()] = struct{}{}
		}
		return out
	}
	requireSame := func(includeFiles, excludeFiles []string) {
		t.Helper()
		got := filterInstructionsByFiles(prog, all, includeFiles, excludeFiles)
		// Independent reference: the old per-instruction double filter.
		includeSet := ssadb.BuildFilePathSet(includeFiles, programName)
		excludeSet := ssadb.BuildFilePathSet(excludeFiles, programName)
		var want []Instruction
		for _, inst := range all {
			filePath := getInstructionFilePath(inst)
			if len(includeSet) > 0 && !ssadb.PathPassesFileFilter(filePath, includeSet, ssadb.FileFilterInclude, programName) {
				continue
			}
			if !ssadb.PathPassesFileFilter(filePath, excludeSet, ssadb.FileFilterExclude, programName) {
				continue
			}
			want = append(want, inst)
		}
		require.Equal(t, ids(want), ids(got))
	}

	requireSame([]string{"/src/keep.go"}, nil)
	requireSame(nil, []string{"/src/skip.go"})
	requireSame([]string{"/src/keep.go"}, []string{"/src/skip.go"})
	requireSame(nil, []string{"/src/keep.go", "/src/skip.go"})
	requireSame([]string{"/src/keep.go", "/src/skip.go"}, nil)
	requireSame(nil, nil)

	require.Len(t, filterInstructionsByFiles(prog, all, []string{"/src/keep.go"}, nil), len(keepInsts)+1,
		"include keeps the file plus range-less instructions")
	require.Equal(t, ids([]Instruction{noRange}), ids(filterInstructionsByFiles(prog, all, nil, []string{"/src/keep.go", "/src/skip.go"})),
		"range-less instructions survive exclude")
}

// TestMatchInstructionByOpcodesFiltersFilesInDatabase covers the DB branch of
// MatchInstructionByOpcodesWithFileFilter: include/exclude run while the code
// ids are plucked, so an excluded file is never loaded.
func TestMatchInstructionByOpcodesFiltersFilesInDatabase(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)

	// A short TTL makes the instruction cache spill to the database, which is
	// the state a rule sees after compilation finished.
	ttl := 20 * time.Millisecond
	prog := newProgramWithTTL(programName, ttl, ProgramCacheDBWrite, filesys.NewVirtualFs())
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))

	keepEditor := memedit.NewMemEditor("keep")
	keepEditor.SetProgramName(programName)
	keepEditor.SetFolderPath("/src/")
	keepEditor.SetFileName("keep.go")

	skipEditor := memedit.NewMemEditor("skip")
	skipEditor.SetProgramName(programName)
	skipEditor.SetFolderPath("/src/")
	skipEditor.SetFileName("skip.go")
	prog.SaveEditor(keepEditor)
	prog.SaveEditor(skipEditor)

	var keepIDs, skipIDs []int64
	for i := 0; i < 4; i++ {
		keep := builder.EmitUndefined(fmt.Sprintf("keep_%d", i))
		keep.SetRange(keepEditor.GetFullRange())
		keepIDs = append(keepIDs, keep.GetId())

		skip := builder.EmitUndefined(fmt.Sprintf("skip_%d", i))
		skip.SetRange(skipEditor.GetFullRange())
		skipIDs = append(skipIDs, skip.GetId())
	}

	builder.Finish()
	for _, id := range append(append([]int64{}, keepIDs...), skipIDs...) {
		waitInstructionPersisted(t, programName, id, ttl)
	}
	require.NoError(t, prog.Cache.sources.Flush())
	require.Greater(t, prog.Cache.sources.PersistedCount(), 0, "source rows must reach the database")

	collect := func(includeFiles, excludeFiles []string) map[int64]struct{} {
		insts := MatchInstructionByOpcodesWithFileFilter(context.Background(), prog, includeFiles, excludeFiles, SSAOpcodeUndefined)
		ids := make(map[int64]struct{}, len(insts))
		for _, inst := range insts {
			ids[inst.GetId()] = struct{}{}
		}
		return ids
	}
	requireOnlyKeep := func(includeFiles, excludeFiles []string) {
		t.Helper()
		ids := collect(includeFiles, excludeFiles)
		for _, id := range keepIDs {
			require.Contains(t, ids, id, "kept file instruction %d must be returned", id)
		}
		for _, id := range skipIDs {
			require.NotContains(t, ids, id, "excluded instruction %d must not be returned", id)
		}
	}

	requireOnlyKeep(nil, []string{"/src/skip.go"})
	requireOnlyKeep([]string{"/src/keep.go"}, nil)
	requireOnlyKeep([]string{"/src/keep.go"}, []string{"/src/skip.go"})
}
