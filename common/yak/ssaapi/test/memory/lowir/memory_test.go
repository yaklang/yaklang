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
	lowirUninitRule     = `*<uninitializedRead()> as $hit`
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
		{lowirLeakRule, "error-cross-function-free-missing.lowir", "normal-cross-function-free.lowir"},
		{lowirOOBRule, "error-array-oob-read.lowir", "normal-array-oob.lowir"},
		{lowirOOBRule, "error-array-oob-write.lowir", "normal-string-buffer.lowir"},
		{lowirUAFRule, "error-heap-return-after-free.lowir", ""},
		{lowirUAFRule, "error-heap-use-after-free.lowir", "normal-heap-use-after-free.lowir"},
		{lowirDoubleFreeRule, "error-heap-double-free.lowir", "normal-heap-double-free.lowir"},
		{lowirUninitRule, "error-uninit-read.lowir", "normal-uninit-read.lowir"},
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
		{Name: "error-cross-function-free-missing.lowir", Why: "cross-function leak rule"},
		{Name: "error-heap-use-after-free.lowir", Why: "uaf rule"},
		{Name: "error-uninit-read.lowir", Why: "uninitializedRead rule"},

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
		{Name: "normal-cross-function-free.lowir", Why: "cross-function leak rule must stay clean"},
		{Name: "normal-gep-array.lowir", Why: "sample only: GEP on an array"},
		{Name: "normal-heap-malloc-free.lowir", Why: "sample only: heap malloc and free"},
		{Name: "normal-heap-new-delete.lowir", Why: "sample only: heap new and delete"},
		{Name: "normal-heap-return-after-free.lowir", Why: "sample only: object returned after free"},
		{Name: "normal-heap-use-after-free.lowir", Why: "uaf rule must stay clean"},
		{Name: "normal-phi-load.lowir", Why: "sample only: phi load"},
		{Name: "normal-pointer-array.lowir", Why: "sample only: array of pointers"},
		{Name: "normal-string-buffer.lowir", Why: "oob rule must stay clean for i8 byte loads"},
		{Name: "normal-struct-array.lowir", Why: "sample only: array of structs"},
		{Name: "normal-struct-field-read-write.lowir", Why: "sample only: struct field read and write"},
		{Name: "normal-struct-local-address.lowir", Why: "sample only: local struct address"},
		{Name: "normal-struct-pointer-pass.lowir", Why: "sample only: struct pointer passed to a callee"},
		{Name: "normal-uninit-read.lowir", Why: "uninitializedRead rule must stay clean"},
	})
}

func loadLowIRText(t *testing.T, text string) *ssaapi.Program {
	t.Helper()
	ir, err := lowirtext.Parse(text)
	require.NoError(t, err)
	result, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithLowIRPasses(pass.PassFoldConstants))
	require.NoError(t, err)
	require.Empty(t, result.Diagnostics)
	return ssaapi.NewProgram(result.Program, nil)
}

func TestLowIRWriteAfterFreeAndStackBufferOOB(t *testing.T) {
	t.Run("write-after-free hits uaf", func(t *testing.T) {
		p := loadLowIRText(t, `
target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function waf @ 0x4000
block b1 @ 0x4000
  0x4000  v1:ptr64 = call @malloc, 0x10 [call, may_trap]
  0x4001  call @free, v1 [call, may_trap]
  0x4002  store v1, 0x42 [write_memory]
  0x4003  return
`)
		res, err := p.SyntaxFlowWithError(lowirUAFRule)
		require.NoError(t, err)
		require.Positive(t, res.GetValues("hit").Len(), "write-after-free must be reported by uaf")
	})

	t.Run("stack buffer OOB hit vs in-bounds clean", func(t *testing.T) {
		oobProg := loadLowIRText(t, `
target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function stack_oob @ 0x4100
block b1 @ 0x4100
  0x4100  v1:ptr64 = read_register %rsp [read_register]
  0x4101  v2:ptr64 = sub v1, 0x20
  0x4102  v3:ptr64 = sub v1, 0x10
  0x4103  store v3, 0x0 [write_memory]
  0x4104  v4:ptr64 = add v2, 0x14
  0x4105  store v4, 0x41 [write_memory]
  0x4106  return
`)
		res, err := oobProg.SyntaxFlowWithError(lowirOOBRule)
		require.NoError(t, err)
		require.Positive(t, res.GetValues("hit").Len(), "stack buffer overflow past neighbor slot must hit oob")

		cleanProg := loadLowIRText(t, `
target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function stack_ok @ 0x4200
block b1 @ 0x4200
  0x4200  v1:ptr64 = read_register %rsp [read_register]
  0x4201  v2:ptr64 = sub v1, 0x20
  0x4202  v3:ptr64 = sub v1, 0x10
  0x4203  store v3, 0x0 [write_memory]
  0x4204  v4:ptr64 = add v2, 0x8
  0x4205  store v4, 0x41 [write_memory]
  0x4206  return
`)
		res, err = cleanProg.SyntaxFlowWithError(lowirOOBRule)
		require.NoError(t, err)
		require.Zero(t, res.GetValues("hit").Len(), "in-bounds stack buffer write must stay clean")
	})

	t.Run("uninit read excludes stack arg offset>=0 and call-initialized slot", func(t *testing.T) {
		stackArgProg := loadLowIRText(t, `
target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function stack_arg @ 0x4300
block b1 @ 0x4300
  0x4300  v1:ptr64 = read_register %rsp [read_register]
  0x4301  v2:ptr64 = add v1, 0x8
  0x4302  v3:i32 = load v2 [read_memory]
  0x4303  return v3
`)
		res, err := stackArgProg.SyntaxFlowWithError(lowirUninitRule)
		require.NoError(t, err)
		require.Zero(t, res.GetValues("hit").Len(), "stack argument at offset>=0 must not be flagged uninitialized")

		callInitProg := loadLowIRText(t, `
target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function call_init @ 0x4400
block b1 @ 0x4400
  0x4400  v1:ptr64 = read_register %rsp [read_register]
  0x4401  v2:ptr64 = sub v1, 0x10
  0x4402  call @memset, v2, 0x0, 0x10 [call, may_trap]
  0x4403  v3:i32 = load v2 [read_memory]
  0x4404  return v3
`)
		res, err = callInitProg.SyntaxFlowWithError(lowirUninitRule)
		require.NoError(t, err)
		require.Zero(t, res.GetValues("hit").Len(), "call-initialized stack slot must not be flagged uninitialized")
	})

	t.Run("O0 heap write preserves private frame slot for UAF and leak", func(t *testing.T) {
		p := loadLowIRText(t, `
target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function o0_uaf @ 0x4500
block b1 @ 0x4500
  0x4500  v1:ptr64 = read_register %rsp [read_register]
  0x4501  v2:ptr64 = sub v1, 0x10
  0x4502  v3:ptr64 = call @malloc, 0x10 [call, may_trap]
  0x4503  store v2, v3 [write_memory]
  0x4504  v4:ptr64 = load v2 [read_memory]
  0x4505  store v4, 0x41 [write_memory]
  0x4506  v5:ptr64 = load v2 [read_memory]
  0x4507  call @free, v5 [call, may_trap]
  0x4508  v6:ptr64 = load v2 [read_memory]
  0x4509  v7:i8 = load v6 [read_memory]
  0x450a  return v7
`)
		uafRes, err := p.SyntaxFlowWithError(lowirUAFRule)
		require.NoError(t, err)
		require.Positive(t, uafRes.GetValues("hit").Len(), "-O0 heap write must not break frame pointer forwarding for UAF")

		leakRes, err := p.SyntaxFlowWithError(lowirLeakRule)
		require.NoError(t, err)
		require.Zero(t, leakRes.GetValues("hit").Len(), "-O0 freed heap pointer must not false-positive as memLeak")
	})
}

func TestLowIRCppOperatorDelete(t *testing.T) {
	t.Run("normal-heap-new-delete stays clean", func(t *testing.T) {
		require.Zero(t, lowirHits(t, "normal-heap-new-delete.lowir", lowirLeakRule), "new+delete must not leak")
		require.Zero(t, lowirHits(t, "normal-heap-new-delete.lowir", lowirUAFRule), "new+delete must not hit uaf")
		require.Zero(t, lowirHits(t, "normal-heap-new-delete.lowir", lowirDoubleFreeRule), "new+delete must not hit doubleFree")
	})

	t.Run("itanium double delete and UAF", func(t *testing.T) {
		p := loadLowIRText(t, `
target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function cpp_double_delete @ 0x4600
block b1 @ 0x4600
  0x4600  v1:ptr64 = call @_Znwm, 0x10 [call, may_trap]
  0x4601  call @_ZdlPv, v1 [call, may_trap]
  0x4602  call @_ZdlPv, v1 [call, may_trap]
  0x4603  return
`)
		dfRes, err := p.SyntaxFlowWithError(lowirDoubleFreeRule)
		require.NoError(t, err)
		require.Positive(t, dfRes.GetValues("hit").Len(), "double _ZdlPv must trigger doubleFree")

		uafRes, err := p.SyntaxFlowWithError(lowirUAFRule)
		require.NoError(t, err)
		require.Positive(t, uafRes.GetValues("hit").Len(), "double _ZdlPv must trigger uaf")

		leakRes, err := p.SyntaxFlowWithError(lowirLeakRule)
		require.NoError(t, err)
		require.Zero(t, leakRes.GetValues("hit").Len(), "deleted _Znwm allocation must not leak")

		uafReadProg := loadLowIRText(t, `
target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function cpp_uaf_read @ 0x4620
block b1 @ 0x4620
  0x4620  v1:ptr64 = call @_Znam, 0x10 [call, may_trap]
  0x4621  call @_ZdaPv, v1 [call, may_trap]
  0x4622  v2:i32 = load v1 [read_memory]
  0x4623  return v2
`)
		uafReadRes, err := uafReadProg.SyntaxFlowWithError(lowirUAFRule)
		require.NoError(t, err)
		require.Positive(t, uafReadRes.GetValues("hit").Len(), "load after _ZdaPv must trigger uaf")
	})

	t.Run("sized delete of two distinct objects with same size does not false doubleFree", func(t *testing.T) {
		p := loadLowIRText(t, `
target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function cpp_sized_delete_two @ 0x4640
block b1 @ 0x4640
  0x4640  v1:ptr64 = call @_Znwm, 0x8 [call, may_trap]
  0x4641  v2:ptr64 = call @_Znwm, 0x8 [call, may_trap]
  0x4642  call @_ZdlPvm, v1, 0x8 [call, may_trap]
  0x4643  call @_ZdlPvm, v2, 0x8 [call, may_trap]
  0x4644  return
`)
		dfRes, err := p.SyntaxFlowWithError(lowirDoubleFreeRule)
		require.NoError(t, err)
		require.Zero(t, dfRes.GetValues("hit").Len(), "sized delete of distinct pointers with same size must not hit doubleFree")

		leakRes, err := p.SyntaxFlowWithError(lowirLeakRule)
		require.NoError(t, err)
		require.Zero(t, leakRes.GetValues("hit").Len(), "both sized-deleted pointers must not leak")
	})

	t.Run("msvc operator delete double free", func(t *testing.T) {
		p := loadLowIRText(t, `
target: windows/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rcx,rdx,r8,r9 return=rax
function msvc_double_delete @ 0x4660
block b1 @ 0x4660
  0x4660  v1:ptr64 = call @??2@YAPEAX_K@Z, 0x10 [call, may_trap]
  0x4661  call @??3@YAXPEAX@Z, v1 [call, may_trap]
  0x4662  call @??3@YAXPEAX@Z, v1 [call, may_trap]
  0x4663  return
`)
		dfRes, err := p.SyntaxFlowWithError(lowirDoubleFreeRule)
		require.NoError(t, err)
		require.Positive(t, dfRes.GetValues("hit").Len(), "MSVC double delete must trigger doubleFree")
	})
}
