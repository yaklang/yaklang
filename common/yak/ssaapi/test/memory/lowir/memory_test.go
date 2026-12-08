// Memory tests for LowIR: lifetime rules, place offsets, forward memory edges
// and the sample inventory.

package lowir

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

const (
	lowirLeakRule       = `*<memLeak()> as $hit`
	lowirOOBRule        = `*<oob()> as $hit`
	lowirUAFRule        = `*<uaf()> as $hit`
	lowirDoubleFreeRule = `*<doubleFree()> as $hit`
)

// loadLowIR parses one sample, dropping the `#` metadata lines.
func loadLowIR(t *testing.T, name string) *ssaapi.Program {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("samples", name))
	require.NoError(t, err)
	var lines []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") || strings.TrimSpace(line) == "" {
			continue
		}
		lines = append(lines, line)
	}
	ir, err := lowirtext.Parse(strings.Join(lines, "\n"))
	require.NoError(t, err)
	result, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithLowIRPasses(pass.PassFoldConstants))
	require.NoError(t, err)
	require.Empty(t, result.Diagnostics)
	return ssaapi.NewProgram(result.Program, nil)
}

func lowirHits(t *testing.T, name, rule string) int {
	t.Helper()
	res, err := loadLowIR(t, name).SyntaxFlowWithError(rule)
	require.NoError(t, err)
	return res.GetValues("hit").Len()
}

func TestLowIRMemoryRules(t *testing.T) {
	cases := []struct {
		rule   string
		error  string
		normal string
	}{
		{lowirLeakRule, "error-heap-leak.lowir", "normal-heap-leak.lowir"},
		{lowirOOBRule, "error-array-oob-read.lowir", "normal-array-oob.lowir"},
		{lowirUAFRule, "error-heap-return-after-free.lowir", ""},
		{lowirDoubleFreeRule, "error-heap-double-free.lowir", "normal-heap-double-free.lowir"},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.error, func(t *testing.T) {
			require.Positive(t, lowirHits(t, testCase.error, testCase.rule),
				"%s must be reported", testCase.error)
			if testCase.normal != "" {
				require.Zero(t, lowirHits(t, testCase.normal, testCase.rule),
					"%s must stay clean", testCase.normal)
			}
		})
	}
}

// TestLowIRFieldOffsets checks that a LowIR address keeps its byte offset.
// LowIR carries no field names, so the place key must stay an offset.
func TestLowIRFieldOffsets(t *testing.T) {
	p := loadLowIR(t, "normal-nested-struct.lowir")

	offsets := map[int64]bool{}
	named := map[string]bool{}
	p.Program.EachFunction(func(fn *ssa.Function) {
		for _, bid := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(bid)
			if !ok || block == nil {
				continue
			}
			for _, inst := range block.GetInstructionsByIDs(block.Insts) {
				bin, ok := ssa.ToBinOp(inst)
				if !ok || bin == nil || (bin.Op != ssa.OpAdd && bin.Op != ssa.OpSub) {
					continue
				}
				for _, place := range p.Program.ResolvePlaces(bin.GetId()) {
					offsets[place.Start] = true
					if place.Key != "" {
						named[place.Key] = true
					}
				}
			}
		}
	})
	require.True(t, offsets[4], "offset 4 must resolve: %v", offsets)
	require.True(t, offsets[8], "offset 8 must resolve: %v", offsets)
	require.True(t, offsets[12], "offset 12 must resolve: %v", offsets)
	require.Empty(t, named, "LowIR has no field names; keys must stay offsets: %v", named)
}

// TestLowIRIndirectStoreBottomUse checks the forward memory edge: a value
// stored through an address must reach the load that reads that address.
func TestLowIRIndirectStoreBottomUse(t *testing.T) {
	p := loadLowIR(t, "normal-indirect-store-bottom.lowir")

	var seed ssa.Value
	loadSites := map[int64]bool{}
	for _, op := range p.Program.MemFacts().AllOps() {
		if op == nil {
			continue
		}
		switch ssadb.MemOpKind(op.OpKind) {
		case ssadb.MemOpStore:
			if seed == nil {
				seed, _ = ssa.GetEx[ssa.Value](p.Program.Cache, ssa.ToValue, op.AuxValueID)
			}
		case ssadb.MemOpLoad:
			loadSites[op.SiteID] = true
		}
	}
	require.NotNil(t, seed, "the stored value must exist")
	require.NotEmpty(t, loadSites, "the may-alias store must keep the load")

	seedValue, err := p.NewValue(seed)
	require.NoError(t, err)
	foundLoad := false
	for _, value := range seedValue.GetBottomUses(ssaapi.WithMemoryAlias()) {
		if loadSites[value.GetId()] {
			foundLoad = true
			break
		}
	}
	require.True(t, foundLoad, "the indirect store must reach the load")
}

func TestLowIRSampleCoverage(t *testing.T) {
	memorytest.RequireSampleCoverage(t, []memorytest.SampleUse{
		{Name: "error-heap-leak.lowir", Why: "leak rule"},
		{Name: "error-array-oob-read.lowir", Why: "oob rule"},
		{Name: "error-array-oob-write.lowir", Why: "oob rule, error only"},
		{Name: "error-heap-double-free.lowir", Why: "uaf and doubleFree rules"},
		{Name: "error-heap-return-after-free.lowir", Why: "uaf rule"},
		{Name: "error-cross-function-free-missing.lowir", Why: "gap: free in an unmodeled callee, only leak is reported"},
		{Name: "error-heap-use-after-free.lowir", Why: "gap: the use after free is not reported by the uaf rule"},
		{Name: "error-uninit-read.lowir", Why: "gap: LowIR uninitialized frames are not reported"},

		{Name: "normal-heap-leak.lowir", Why: "leak rule must stay clean"},
		{Name: "normal-array-oob.lowir", Why: "oob rule must stay clean"},
		{Name: "normal-heap-double-free.lowir", Why: "uaf and doubleFree rules must stay clean"},
		{Name: "normal-nested-struct.lowir", Why: "place offset test"},
		{Name: "normal-indirect-store-bottom.lowir", Why: "forward memory edge test"},

		{Name: "normal-alias.lowir", Why: "sample only: pointer alias"},
		{Name: "normal-alloca-load-store.lowir", Why: "sample only: stack slot load and store"},
		{Name: "normal-array-index-read.lowir", Why: "sample only: array index read"},
		{Name: "normal-array-index-write.lowir", Why: "sample only: array index write"},
		{Name: "normal-array-multidim.lowir", Why: "sample only: multi-dimensional array"},
		{Name: "normal-array-pointer-arith.lowir", Why: "sample only: pointer arithmetic"},
		{Name: "normal-call-memory.lowir", Why: "sample only: call memory effects"},
		{Name: "normal-cross-function-free.lowir", Why: "sample only: free inside a callee"},
		{Name: "normal-gep-array.lowir", Why: "sample only: GEP on an array"},
		{Name: "normal-heap-malloc-free.lowir", Why: "sample only: heap malloc and free"},
		{Name: "normal-heap-new-delete.lowir", Why: "sample only: heap new and delete"},
		{Name: "normal-heap-return-after-free.lowir", Why: "sample only: object returned after free"},
		{Name: "normal-heap-use-after-free.lowir", Why: "sample only: use after free shape"},
		{Name: "normal-phi-load.lowir", Why: "sample only: phi load"},
		{Name: "normal-pointer-array.lowir", Why: "sample only: array of pointers"},
		{Name: "normal-string-buffer.lowir", Why: "gap: string buffer is reported by the oob rule"},
		{Name: "normal-struct-array.lowir", Why: "sample only: array of structs"},
		{Name: "normal-struct-field-read-write.lowir", Why: "sample only: struct field read and write"},
		{Name: "normal-struct-local-address.lowir", Why: "sample only: local struct address"},
		{Name: "normal-struct-pointer-pass.lowir", Why: "sample only: struct pointer passed to a callee"},
		{Name: "normal-uninit-read.lowir", Why: "sample only: uninitialized frame read"},
	})
}
