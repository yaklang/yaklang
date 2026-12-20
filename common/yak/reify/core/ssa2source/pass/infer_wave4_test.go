package pass_test

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	. "github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/pass"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestWave4InferDoesNotPromoteScalarParamThroughPHI(t *testing.T) {
	// Parameter rdi is shifted (scalar int user) and merges via PHI with pointer
	// parameter rsi across a conditional branch, then passes to free().
	// InferTypes must NOT promote rdi to ptr64/ptr32.
	const src = `target: linux/amd64 (64-bit, little-endian)
function scalar_phi @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi [read_register]
  0x1000  v2:i64 = read_register %rsi [read_register]
  0x1000  v3:i64 = constant 0x2
  0x1000  v4:i64 = shl v1, v3
  0x1000  v5:i64 = constant 0x0
  0x1000  v6:i1 = eq v4, v5
  0x1000  branch v6 -> b2, b3
block b2 @ 0x1010
  0x1010  write_register %rax, v2 [write_register]
  0x1010  jump -> b4
block b3 @ 0x1020
  0x1020  write_register %rax, v1 [write_register]
  0x1020  jump -> b4
block b4 @ 0x1030
  0x1030  v7:i64 = read_register %rax [read_register]
  0x1030  v8:i64 = call @free, v7 [call]
  0x1030  return [may_trap, unknown]
`
	ir, err := lowirtext.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	ir.Registers = core.RegisterModel{
		Naming:    core.RegisterNamingPlain,
		Width:     64,
		Arguments: []string{"rdi", "rsi"},
		Return:    "rax",
	}
	ir.Frame = core.FrameModel{StackPointer: "rsp", FramePointer: "rbp"}
	res, err := lowir2ssa.Convert(context.Background(), ir)
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	ApplyFunctionDefine(res.Program)
	InferTypes(res.Program)

	var fn *ssa.Function
	res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
		if f != nil && !f.IsExtern() {
			fn = f
			return false
		}
		return true
	})
	if fn == nil || len(fn.Params) == 0 {
		t.Fatal("function or params not found")
	}
	p0Val, ok := fn.GetValueById(fn.Params[0])
	if !ok || p0Val == nil {
		t.Fatal("parameter rdi not found")
	}
	if p0Val.GetType() != nil && (p0Val.GetType().String() == "ptr64" || p0Val.GetType().String() == "ptr32") {
		t.Fatalf("scalar parameter rdi was incorrectly promoted to pointer type %s", p0Val.GetType())
	}
}

func TestWave4DDeadLoopPhiDoesNotTaintScalarParam(t *testing.T) {
	// Parameter r3 is truncated to i32 (scalar), while loop body merges r3 with
	// a frame-derived ptr64 in a dead loop-carried phi (ppc64le_O0_k12 pattern).
	const src = `target: linux/ppc64 (64-bit, little-endian)
function dead_phi @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %r3 [read_register]
  0x1000  v2:i32 = trunc v1
  0x1000  v3:i64 = constant 0x0
  0x1000  write_register %r4, v3 [write_register]
  0x1000  jump -> b2
block b2 @ 0x1010
  0x1010  v4:i64 = read_register %r4 [read_register]
  0x1010  v5:i64 = constant 0x4
  0x1010  v6:i1 = ult v4, v5
  0x1010  branch v6 -> b3, b4
block b3 @ 0x1020
  0x1020  v7:i64 = read_register %r1 [read_register]
  0x1020  v8:ptr64 = copy v7
  0x1020  v9:i64 = constant 0x10
  0x1020  v10:ptr64 = sub v8, v9
  0x1020  write_register %r3, v10 [write_register]
  0x1020  v11:i64 = constant 0x1
  0x1020  v12:i64 = add v4, v11
  0x1020  write_register %r4, v12 [write_register]
  0x1020  jump -> b2
block b4 @ 0x1030
  0x1030  v13:i64 = zext v2
  0x1030  write_register %r3, v13 [write_register]
  0x1030  return [may_trap, unknown]
`
	ir, err := lowirtext.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	ir.Registers = core.RegisterModel{
		Naming:    core.RegisterNamingPlain,
		Width:     64,
		Arguments: []string{"r3", "r4"},
		Return:    "r3",
	}
	ir.Frame = core.FrameModel{StackPointer: "r1"}
	res, err := lowir2ssa.Convert(context.Background(), ir)
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	ApplyFunctionDefine(res.Program)
	InferTypes(res.Program)

	var fn *ssa.Function
	res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
		if f != nil && !f.IsExtern() {
			fn = f
			return false
		}
		return true
	})
	if fn == nil || len(fn.Params) == 0 {
		t.Fatal("function or params not found")
	}
	p0, ok := fn.GetValueById(fn.Params[0])
	if !ok || p0 == nil {
		t.Fatal("parameter r3 not found")
	}
	if p0.GetType() != nil && (p0.GetType().String() == "ptr64" || p0.GetType().String() == "ptr32") {
		t.Fatalf("scalar parameter r3 tainted via dead loop phi to %s", p0.GetType())
	}
}
