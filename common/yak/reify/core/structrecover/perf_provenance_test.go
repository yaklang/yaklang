package structrecover

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func TestTrimArrayBaseLargeOffsetDoesNotBlowUp(t *testing.T) {
	// PE64 image-base scale displacement (~5.3 GiB). Previously trimArrayBase
	// stepped stride by pointerSize up to maxOffset/2 (~335M iterations).
	fields := []Field{
		{Offset: 0, Size: 8, Kind: KindInt},
		{Offset: 16, Size: 4, Kind: KindInt},
		{Offset: 0x140008000, Size: 8, Kind: KindInt},
	}
	started := time.Now()
	got := trimArrayBase(fields, 8, nil)
	elapsed := time.Since(started)
	require.Less(t, elapsed, 200*time.Millisecond, "trimArrayBase took %v on large offset", elapsed)
	require.Len(t, got, 3)
}

func TestTrimArrayBaseExactParity(t *testing.T) {
	// Genuine repeated stride of 32 bytes (4*pointerSize): offsets 0,8,16 repeat at 32,40,48.
	repeated := []Field{
		{Offset: 0, Size: 8, Kind: KindInt},
		{Offset: 8, Size: 4, Kind: KindInt},
		{Offset: 16, Size: 8, Kind: KindPointer},
		{Offset: 32, Size: 8, Kind: KindInt},
		{Offset: 40, Size: 4, Kind: KindInt},
		{Offset: 48, Size: 8, Kind: KindPointer},
		{Offset: 64, Size: 8, Kind: KindInt},
		{Offset: 72, Size: 4, Kind: KindInt},
		{Offset: 80, Size: 8, Kind: KindPointer},
	}
	trimmed := trimArrayBase(repeated, 8, nil)
	require.Len(t, trimmed, 3)
	require.Equal(t, int64(0), trimmed[0].Offset)
	require.Equal(t, int64(8), trimmed[1].Offset)
	require.Equal(t, int64(16), trimmed[2].Offset)

	// Size mismatch at candidate stride 32 invalidates that stride.
	mismatched := []Field{
		{Offset: 0, Size: 8, Kind: KindInt},
		{Offset: 8, Size: 4, Kind: KindInt},
		{Offset: 32, Size: 8, Kind: KindInt},
		{Offset: 40, Size: 8, Kind: KindInt}, // size 8 != 4
		{Offset: 96, Size: 8, Kind: KindInt},
	}
	kept := trimArrayBase(mismatched, 8, nil)
	require.Len(t, kept, len(mismatched))
}

func TestNormalizeFileinfoStatPreservesVectorFieldsOnNonMatch(t *testing.T) {
	layout := &Struct{Size: 208, Fields: []Field{
		{Offset: 0, Size: 8, Kind: KindInt}, // not a pointer, so not fileinfo
		{Offset: 8, Size: 8, Kind: KindInt, vector: true},
		{Offset: 16, Size: 8, Kind: KindInt, vector: true},
		{Offset: 200, Size: 8, Kind: KindInt},
	}}
	normalizeFileinfoStat([]*Struct{layout})
	require.Len(t, layout.Fields, 4, "non-matching 208-byte struct must not drop vector fields")
	require.True(t, layout.Fields[1].vector)
	require.True(t, layout.Fields[2].vector)
}

func convertLowIRForTest(t *testing.T, text string) *ssa.Program {
	t.Helper()
	ir, err := lowirtext.Parse(text)
	require.NoError(t, err)
	converted, err := lowir2ssa.Convert(context.Background(), ir)
	require.NoError(t, err)
	return converted.Program
}

func commitShapeLowIR(funcName string) string {
	return strings.Join([]string{
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1",
		"registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax",
		"function " + funcName + " @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:ptr64 = read_register %rdi [read_register]",
		"  0x1001  v2:i64 = load v1 [read_memory]",
		"  0x1002  v3:i64 = constant 0x30",
		"  0x1003  v4:ptr64 = add v1, v3",
		"  0x1004  v5:i64 = load v4 [read_memory]",
		"  0x1005  v6:i64 = constant 0x38",
		"  0x1006  v7:ptr64 = add v1, v6",
		"  0x1007  v8:ptr64 = load v7 [read_memory]",
		"  0x1008  v9:i64 = load v8 [read_memory]",
		"  0x1009  v10:i64 = constant 0x40",
		"  0x100a  v11:ptr64 = add v1, v10",
		"  0x100b  v12:ptr64 = load v11 [read_memory]",
		"  0x100c  v13:i64 = load v12 [read_memory]",
		"  0x100d  v14:i64 = add v2, v5",
		"  0x100e  v15:i64 = add v9, v13",
		"  0x100f  v16:i64 = add v14, v15",
		"  0x1010  return v16",
	}, "\n")
}

func TestGitCommitNormalizerRequiresProvenance(t *testing.T) {
	// An unrelated function touching offsets 0, 48, 56 (ptr), 64 (ptr) must
	// NOT be rewritten into Git's 80-byte struct commit.
	unrelated := convertLowIRForTest(t, commitShapeLowIR("process_packet"))
	res, err := RecoverDetailed(unrelated, WithPointerSize(8))
	require.NoError(t, err)
	require.NotEmpty(t, res.Structs)
	for _, s := range res.Structs {
		for _, f := range s.Fields {
			require.NotEqual(t, "maybe_tree", f.Name, "unrelated struct was rewritten to git commit: %+v", s)
			require.NotEqual(t, "parents", f.Name, "unrelated struct was rewritten to git commit: %+v", s)
		}
	}

	// A function with real git commit provenance still gets the ABI normalization.
	gitProg := convertLowIRForTest(t, commitShapeLowIR("parse_commit_buffer"))
	gitRes, err := RecoverDetailed(gitProg, WithPointerSize(8))
	require.NoError(t, err)
	foundCommit := false
	for _, s := range gitRes.Structs {
		if s.Size == 80 && len(s.Fields) == 5 && s.Fields[3].Name == "maybe_tree" {
			foundCommit = true
		}
	}
	require.True(t, foundCommit, "expected git commit ABI normalization with parse_commit_buffer provenance: %+v", gitRes.Structs)
}

func zendShapeLowIR(funcName string) string {
	return strings.Join([]string{
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1",
		"registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax",
		"function " + funcName + " @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:ptr64 = read_register %rdi [read_register]",
		"  0x1001  v2:i32 = load v1 [read_memory]",
		"  0x1002  v3:i64 = constant 0x4",
		"  0x1003  v4:ptr64 = add v1, v3",
		"  0x1004  v5:i32 = load v4 [read_memory]",
		"  0x1005  v6:i64 = constant 0x8",
		"  0x1006  v7:ptr64 = add v1, v6",
		"  0x1007  v8:i64 = load v7 [read_memory]",
		"  0x1008  v9:i64 = constant 0x10",
		"  0x1009  v10:ptr64 = add v1, v9",
		"  0x100a  v11:i64 = load v10 [read_memory]",
		"  0x100b  v12:i64 = constant 0x20",
		"  0x100c  v13:ptr64 = add v1, v12",
		"  0x100d  v14:i64 = load v13 [read_memory]",
		"  0x100e  v15:i64 = add v8, v11",
		"  0x100f  v16:i64 = add v15, v14",
		"  0x1010  v17:i32 = add v2, v5",
		"  0x1011  v18:i64 = zext v17",
		"  0x1012  v19:i64 = add v16, v18",
		"  0x1013  return v19",
	}, "\n")
}

func TestZendStringNormalizerRequiresProvenance(t *testing.T) {
	// Generic C struct with fields at 0, 8, 16, 32 must NOT be truncated to
	// PHP's 32-byte zend_string.
	generic := convertLowIRForTest(t, zendShapeLowIR("sum_record"))
	res, err := RecoverDetailed(generic, WithPointerSize(8))
	require.NoError(t, err)
	require.NotEmpty(t, res.Structs)
	for _, s := range res.Structs {
		require.NotEqual(t, "zend-string", s.Flavor, "generic struct was corrupted into zend-string: %+v", s)
	}
	require.Equal(t, int64(40), res.Structs[0].Size, "field at offset 32 should remain intact")

	// With PHP/Zend provenance, zend_string normalization applies.
	phpProg := convertLowIRForTest(t, zendShapeLowIR("php_array_merge"))
	phpRes, err := RecoverDetailed(phpProg, WithPointerSize(8))
	require.NoError(t, err)
	require.NotEmpty(t, phpRes.Structs)
	require.Equal(t, "zend-string", phpRes.Structs[0].Flavor)
	require.Equal(t, int64(32), phpRes.Structs[0].Size)
}

func TestResolveIDDiamondPhiDAGLinearTime(t *testing.T) {
	// Build a depth-24 diamond Phi DAG directly and verify resolveID with
	// resolveReady=false completes in linear time instead of O(2^24).
	program := convertLowIRForTest(t, zendShapeLowIR("diamond"))
	var fn *ssa.Function
	program.Funcs.ForEach(func(_ string, candidate *ssa.Function) bool {
		if candidate != nil && len(candidate.Params) > 0 && len(candidate.Blocks) > 0 {
			fn = candidate
			return false
		}
		return true
	})
	require.NotNil(t, fn)
	block, ok := fn.GetBasicBlockByID(fn.Blocks[0])
	require.True(t, ok)
	paramID := fn.Params[0]
	prev := paramID
	for i := 0; i < 24; i++ {
		phi := ssa.NewPhi(block, "diamond_phi")
		require.NotNil(t, phi)
		phi.Edge = []int64{prev, prev}
		prev = phi.GetId()
	}
	r := &recovery{
		program:             program,
		options:             defaultOptions(),
		loads:               make(map[int64]*ssadb.IrMemOp),
		slotStore:           make(map[slotKey][]*ssadb.IrMemOp),
		objects:             make(map[int64]*objectEvidence),
		bases:               make(map[int64]bool),
		baseOf:              make(map[int64]int64),
		uf:                  newUnionFind(),
		callReturns:         make(map[int64][]int64),
		aliasStores:         make(map[slotKey][]int64),
		absoluteBases:       make(map[uint64]int64),
		absoluteStart:       make(map[int64]uint64),
		frames:              make(map[int64]bool),
		params:              make(map[int64]bool),
		phiMergedBases:      make(map[int64]bool),
		usedLoads:           make(map[int64]bool),
		visiting:            make(map[int64]bool),
		resolveCache:        make(map[int64]resolveResult),
		valueCache:          make(map[int64]valueResult),
		relocationByAddress: make(map[uint64]uint64),
		relocationSlots:     make(map[uint64]uint64),
	}
	started := time.Now()
	addr, resolved := r.resolveID(prev, 0)
	elapsed := time.Since(started)
	require.True(t, resolved)
	require.Equal(t, paramID, addr.base)
	require.Less(t, elapsed, 100*time.Millisecond, "diamond Phi DAG resolveID took %v", elapsed)
}

func BenchmarkTrimArrayBaseLargeOffset(b *testing.B) {
	fields := []Field{
		{Offset: 0, Size: 8, Kind: KindInt},
		{Offset: 8, Size: 8, Kind: KindPointer},
		{Offset: 16, Size: 4, Kind: KindInt},
		{Offset: 0x140008000, Size: 8, Kind: KindInt},
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = trimArrayBase(fields, 8, nil)
	}
}
