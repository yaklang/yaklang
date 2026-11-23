// Memory tests: error and normal LowIR memory samples.

package lowir

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

// The LowIR corpus states what each program means and what a complete memory
// model should report. Only part of that meaning is checked today: the tests
// assert the structure the converter preserves (calls, constants, address
// arithmetic and load markers). Every semantic expectation carries a
// TODO(模型) note naming the missing capability.

type sampleMeta struct {
	Name      string
	Kind      string // normal, error
	Class     string // leak, double-free, uaf, oob, uninit, ok
	Expect    string // hit, clean
	Supported string // structural, none
	Layout    string
	Note      string
}

type fnFacts struct {
	Calls       []string
	CallArgs    []int
	Consts      []int64
	LoadMarkers []string
	Adds        int
	Muls        int
	Returns     int
}

func (f fnFacts) countCall(name string) int {
	count := 0
	for _, call := range f.Calls {
		if call == name {
			count++
		}
	}
	return count
}

func (f fnFacts) hasConst(value int64) bool {
	for _, constant := range f.Consts {
		if constant == value {
			return true
		}
	}
	return false
}

func (f fnFacts) hasCallWithArgs(name string, args int) bool {
	for index, call := range f.Calls {
		if call == name && f.CallArgs[index] == args {
			return true
		}
	}
	return false
}

func sampleFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("samples/*.lowir")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	sort.Strings(files)
	return files
}

func readSample(t *testing.T, name string) sampleMeta {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("samples", name))
	require.NoError(t, err)
	return parseMeta(t, name, string(raw))
}

func parseMeta(t *testing.T, name, raw string) sampleMeta {
	t.Helper()
	meta := sampleMeta{Name: strings.TrimSuffix(name, ".lowir")}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimSpace(strings.TrimPrefix(line, "#")), ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "case":
			meta.Name = value
		case "kind":
			meta.Kind = value
		case "class":
			meta.Class = value
		case "expect":
			meta.Expect = value
		case "supported":
			meta.Supported = value
		case "layout":
			meta.Layout = value
		case "note":
			meta.Note = value
		}
	}
	return meta
}

func loadSample(t *testing.T, name string) (*ssa.Program, sampleMeta) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("samples", name))
	require.NoError(t, err)
	var kept []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") || strings.TrimSpace(line) == "" {
			continue
		}
		kept = append(kept, line)
	}
	ir, err := lowirtext.Parse(strings.Join(kept, "\n"))
	require.NoError(t, err)
	result, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithLowIRPasses(pass.PassFoldConstants))
	require.NoError(t, err)
	require.Empty(t, result.Diagnostics)
	return result.Program, parseMeta(t, name, string(raw))
}

func programFacts(program *ssa.Program, function string) fnFacts {
	var facts fnFacts
	program.Funcs.ForEach(func(name string, fn *ssa.Function) bool {
		if fn == nil || fn.IsExtern() || name != function {
			return true
		}
		for _, blockID := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instructionID := range block.Insts {
				instruction, ok := block.GetInstructionById(instructionID)
				if !ok || instruction == nil {
					continue
				}
				switch value := instruction.(type) {
				case *ssa.Call:
					facts.Calls = append(facts.Calls, calleeName(value))
					facts.CallArgs = append(facts.CallArgs, len(value.Args))
				case *ssa.BinOp:
					switch value.Op {
					case ssa.OpAdd:
						facts.Adds++
					case ssa.OpMul:
						facts.Muls++
					}
				case *ssa.ConstInst:
					text := value.String()
					if strings.HasPrefix(text, "load:") {
						facts.LoadMarkers = append(facts.LoadMarkers, text)
						continue
					}
					if number, err := strconv.ParseInt(strings.TrimSpace(text), 0, 64); err == nil {
						facts.Consts = append(facts.Consts, number)
					}
				case *ssa.Return:
					facts.Returns++
				}
			}
		}
		return true
	})
	return facts
}

func calleeName(call *ssa.Call) string {
	for _, value := range call.GetValues() {
		if fn, ok := ssa.ToFunction(value); ok && fn != nil {
			return fn.GetName()
		}
	}
	return ""
}

func functionNames(program *ssa.Program) []string {
	var names []string
	program.Funcs.ForEach(func(name string, fn *ssa.Function) bool {
		if fn != nil && !fn.IsExtern() {
			names = append(names, name)
		}
		return true
	})
	sort.Strings(names)
	return names
}

func TestLowIRSamplesHaveMetadata(t *testing.T) {
	for _, file := range sampleFiles(t) {
		name := filepath.Base(file)
		meta := readSample(t, name)
		require.NotEmpty(t, meta.Name, "%s: missing case", name)
		require.Contains(t, []string{"normal", "error"}, meta.Kind, "%s", name)
		if strings.HasPrefix(name, "normal-") {
			require.Equal(t, "normal", meta.Kind, "%s: normal- prefix needs kind normal", name)
		}
		if strings.HasPrefix(name, "error-") {
			require.Equal(t, "error", meta.Kind, "%s: error- prefix needs kind error", name)
		}
		require.Contains(t, []string{"leak", "double-free", "uaf", "oob", "uninit", "ok"}, meta.Class, "%s", name)
		require.Contains(t, []string{"hit", "clean"}, meta.Expect, "%s", name)
		require.Contains(t, []string{"structural", "none"}, meta.Supported, "%s", name)
		require.NotEmpty(t, meta.Note, "%s: missing note", name)
	}
}

func TestLowIRSamplesConvert(t *testing.T) {
	for _, file := range sampleFiles(t) {
		name := filepath.Base(file)
		program, meta := loadSample(t, name)
		require.NotEmpty(t, functionNames(program), "%s: no non-extern function", name)
		require.NotEmpty(t, meta.Name)
	}
}

func TestLowIRStructFieldAccess(t *testing.T) {
	program, meta := loadSample(t, "normal-struct-field-read-write.lowir")
	require.Equal(t, "ok", meta.Class)
	facts := programFacts(program, "struct_field")
	require.Equal(t, 1, facts.countCall("malloc"))
	require.Equal(t, 1, facts.countCall("free"))
	require.True(t, facts.hasConst(8), "field read offset must survive: %v", facts.Consts)
	require.True(t, facts.hasConst(16), "field write offset must survive: %v", facts.Consts)
	require.NotEmpty(t, facts.LoadMarkers)
	// TODO(模型): no field projection. The offsets are plain add constants, and
	// the two fields share one memory slot family instead of one object.
}

func TestLowIRStructPointerPass(t *testing.T) {
	program, meta := loadSample(t, "normal-struct-pointer-pass.lowir")
	require.Equal(t, "ok", meta.Class)
	callee := programFacts(program, "init_node")
	require.True(t, callee.hasConst(8), "callee field offset missing: %v", callee.Consts)
	require.Equal(t, 1, callee.Adds)
	caller := programFacts(program, "main")
	require.True(t, caller.hasCallWithArgs("malloc", 1))
	require.True(t, caller.hasCallWithArgs("init_node", 1))
	require.Equal(t, 1, caller.countCall("free"))
	require.Empty(t, caller.LoadMarkers, "callee stores must be visible through the caller pointer")
	// The callee parameter is an object; direct stores are summarized onto the
	// caller's heap object at the call site.
}

func TestLowIRArrayAccess(t *testing.T) {
	readProgram, readMeta := loadSample(t, "normal-array-index-read.lowir")
	require.Equal(t, "ok", readMeta.Class)
	read := programFacts(readProgram, "array_read")
	require.True(t, read.hasConst(4), "element size missing: %v", read.Consts)
	require.Equal(t, 1, read.Muls)
	require.Equal(t, 1, read.Adds)
	require.NotEmpty(t, read.LoadMarkers)

	writeProgram, writeMeta := loadSample(t, "normal-array-index-write.lowir")
	require.Equal(t, "ok", writeMeta.Class)
	write := programFacts(writeProgram, "array_write")
	require.True(t, write.hasConst(4))
	require.Equal(t, 1, write.Muls)
	require.Equal(t, 1, write.Adds)
	// The store is a variable assignment, so no load marker exists.
	require.Empty(t, write.LoadMarkers)
	// TODO(模型): the index and the element size are not attached to a place;
	// bounds and element type are lost.
}

func TestLowIRPointerArithmetic(t *testing.T) {
	program, meta := loadSample(t, "normal-array-pointer-arith.lowir")
	require.Equal(t, "ok", meta.Class)
	facts := programFacts(program, "pointer_arith")
	require.True(t, facts.hasConst(4), "p+1 must keep the 4-byte step: %v", facts.Consts)
	require.Equal(t, 1, facts.Adds)
	require.NotEmpty(t, facts.LoadMarkers)
	// TODO(模型): p+1 is a plain integer add; the element type and the array
	// base are not recorded.
}

func TestLowIRMultidimArray(t *testing.T) {
	program, meta := loadSample(t, "normal-array-multidim.lowir")
	require.Equal(t, "ok", meta.Class)
	facts := programFacts(program, "matrix_read")
	require.True(t, facts.hasConst(16), "row stride missing: %v", facts.Consts)
	require.True(t, facts.hasConst(4), "cell size missing: %v", facts.Consts)
	require.Equal(t, 2, facts.Muls)
	require.Equal(t, 2, facts.Adds)
	require.NotEmpty(t, facts.LoadMarkers)
	// TODO(模型): the two multiplications are not recognized as row/column
	// projections, so the matrix shape cannot be recovered.
}

func TestLowIRHeapLifecycle(t *testing.T) {
	cases := []struct {
		file     string
		class    string
		function string
		mallocs  int
		frees    int
		loads    int
		returns  int
	}{
		{"normal-heap-malloc-free.lowir", "ok", "heap_ok", 1, 1, 0, 1},
		{"error-heap-leak.lowir", "leak", "heap_leak", 1, 0, 0, 1},
		{"normal-heap-leak.lowir", "ok", "heap_no_leak", 1, 1, 0, 1},
		{"error-heap-double-free.lowir", "double-free", "heap_double_free", 1, 2, 0, 1},
		{"normal-heap-double-free.lowir", "ok", "heap_single_free", 1, 1, 0, 1},
		{"error-heap-use-after-free.lowir", "uaf", "heap_uaf", 1, 1, 0, 1},
		{"normal-heap-use-after-free.lowir", "ok", "heap_no_uaf", 1, 1, 0, 1},
		{"error-heap-return-after-free.lowir", "uaf", "heap_return_after_free", 1, 1, 0, 1},
		{"normal-heap-return-after-free.lowir", "ok", "return_value_after_release", 1, 1, 0, 1},
	}
	for _, testCase := range cases {
		t.Run(testCase.file, func(t *testing.T) {
			program, meta := loadSample(t, testCase.file)
			require.Equal(t, testCase.class, meta.Class)
			facts := programFacts(program, testCase.function)
			require.Equal(t, testCase.mallocs, facts.countCall("malloc"))
			require.Equal(t, testCase.frees, facts.countCall("free"))
			require.Len(t, facts.LoadMarkers, testCase.loads)
			require.Equal(t, testCase.returns, facts.Returns)
			// TODO(模型): no free effect, no lifetime state and no cross-function
			// summary. The corpus records the intended hit/clean result; the
			// structural counts above are the only assertions available now.
		})
	}

	program, meta := loadSample(t, "normal-heap-new-delete.lowir")
	require.Equal(t, "ok", meta.Class)
	facts := programFacts(program, "heap_new_delete")
	require.Equal(t, 1, facts.countCall("_Znwm"))
	require.Equal(t, 1, facts.countCall("_ZdlPv"))
}

func TestLowIROutOfBounds(t *testing.T) {
	cases := []struct {
		file     string
		class    string
		function string
		loads    int
		offset   int64
	}{
		{"error-array-oob-read.lowir", "oob", "array_oob_read", 1, 32},
		{"error-array-oob-write.lowir", "oob", "array_oob_write", 0, 32},
		{"normal-array-oob.lowir", "ok", "array_in_bounds", 1, 8},
	}
	for _, testCase := range cases {
		t.Run(testCase.file, func(t *testing.T) {
			program, meta := loadSample(t, testCase.file)
			require.Equal(t, testCase.class, meta.Class)
			facts := programFacts(program, testCase.function)
			require.Equal(t, 1, facts.countCall("malloc"))
			require.True(t, facts.hasConst(16), "allocation size missing: %v", facts.Consts)
			require.True(t, facts.hasConst(testCase.offset), "access byte offset missing: %v", facts.Consts)
			require.Len(t, facts.LoadMarkers, testCase.loads)
			// TODO(模型): the allocation size and the byte offset are separate
			// constants. No array length, no bounds check and no access kind
			// are attached to the address.
		})
	}
}

func TestLowIRUninitializedRead(t *testing.T) {
	program, meta := loadSample(t, "error-uninit-read.lowir")
	require.Equal(t, "uninit", meta.Class)
	facts := programFacts(program, "uninit_read")
	require.NotEmpty(t, facts.LoadMarkers, "load from an unset stack slot must stay visible")
	require.Equal(t, 1, facts.Returns)
	// TODO(模型): the converter has no store-before-load check, and the stack
	// slot is not an object with an initialization state.

	safeProgram, safeMeta := loadSample(t, "normal-uninit-read.lowir")
	require.Equal(t, "ok", safeMeta.Class)
	safeFacts := programFacts(safeProgram, "initialized_read")
	require.Empty(t, safeFacts.LoadMarkers, "store before load must resolve the value")
	require.Equal(t, 1, safeFacts.Returns)
	// TODO(模型): the safe case passes for the wrong reason. The store resolves
	// the value before the load, so the absence of a marker is not an
	// initialization proof.
}

func TestLowIRStructAndPointerArrays(t *testing.T) {
	structProgram, structMeta := loadSample(t, "normal-struct-array.lowir")
	require.Equal(t, "ok", structMeta.Class)
	structFacts := programFacts(structProgram, "struct_array")
	require.True(t, structFacts.hasConst(16), "element size missing: %v", structFacts.Consts)
	require.True(t, structFacts.hasConst(48), "allocation size missing: %v", structFacts.Consts)
	require.Equal(t, 1, structFacts.Muls)
	require.Equal(t, 1, structFacts.Adds)
	require.Empty(t, structFacts.LoadMarkers, "store before load must resolve the value")

	pointerProgram, pointerMeta := loadSample(t, "normal-pointer-array.lowir")
	require.Equal(t, "ok", pointerMeta.Class)
	pointerFacts := programFacts(pointerProgram, "pointer_array")
	require.True(t, pointerFacts.hasConst(24), "pointer array size missing: %v", pointerFacts.Consts)
	require.True(t, pointerFacts.hasConst(8), "pointer slot offset missing: %v", pointerFacts.Consts)
	require.Equal(t, 2, pointerFacts.countCall("malloc"))
	require.Equal(t, 2, pointerFacts.countCall("free"))
	// TODO(模型): the element address and the loaded pointer are not related,
	// so the second load is not known to dereference the loaded pointer.
	// TODO(模型): the element address and the loaded pointer are not related,
	// so the second load is not known to dereference the loaded pointer.
}

func TestLowIRCrossFunctionFree(t *testing.T) {
	program, meta := loadSample(t, "normal-cross-function-free.lowir")
	require.Equal(t, "ok", meta.Class)
	callee := programFacts(program, "release_owner")
	require.Equal(t, 1, callee.countCall("free"))
	caller := programFacts(program, "main")
	require.Equal(t, 1, caller.countCall("malloc"))
	require.True(t, caller.hasCallWithArgs("release_owner", 1))
	require.Equal(t, 0, caller.countCall("free"))
	// TODO(模型): the callee's free is not propagated to the caller's object.

	missingProgram, missingMeta := loadSample(t, "error-cross-function-free-missing.lowir")
	require.Equal(t, "leak", missingMeta.Class)
	missingCallee := programFacts(missingProgram, "observe_owner")
	require.Equal(t, 0, missingCallee.countCall("free"))
	missingCaller := programFacts(missingProgram, "main")
	require.Equal(t, 1, missingCaller.countCall("malloc"))
	require.Equal(t, 0, missingCaller.countCall("free"))
	// TODO(模型): the missing free is a leak only after a cross-function
	// summary proves that neither function releases the object.
}

func TestLowIRSyntaxFlow(t *testing.T) {
	program, _ := loadSample(t, "error-array-oob-read.lowir")
	wrapped := ssaapi.NewProgram(program, nil)

	result, err := wrapped.SyntaxFlowWithError(`*?{opcode:const && have:'32'} as $index`)
	require.NoError(t, err)
	indexes, ok := result.GetSFResult().SymbolTable.Get("index")
	require.True(t, ok)
	require.Len(t, indexes, 1)

	result, err = wrapped.SyntaxFlowWithError(`*?{opcode:call && have:'Function-malloc('} as $call`)
	require.NoError(t, err)
	calls, ok := result.GetSFResult().SymbolTable.Get("call")
	require.True(t, ok)
	require.GreaterOrEqual(t, len(calls), 1)

	// TODO(模型): SyntaxFlow can select the constant and the call, but there is
	// no native call that relates the constant to an allocation or a field.
}
