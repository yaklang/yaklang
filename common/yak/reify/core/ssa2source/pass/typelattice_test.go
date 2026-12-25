package pass

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestInferTypeLatticePropagatesCastsAndCalls(t *testing.T) {
	program := parseSSAForPass(t, `callee <any> (1) arg
type: (any) -> any
entry_0:
    <i32> t1 = type_cast[i32] <any> arg
    ret <i32> t1

caller
type: () -> void
entry_0:
    <i32> t2 = <i32> 7
    <any> t3 = call <any> callee (<i32> t2) binding[] member[]
    ret`)
	callee := findFunctionForPass(t, program, "callee")
	arg, _ := callee.GetValueById(callee.Params[0])
	InferTypeLattice(program)
	if got := arg.GetType().String(); got != "i32" {
		t.Fatalf("callee parameter type = %q, want i32", got)
	}
}

func TestInferTypeLatticeKeepsConflictingSignednessUnknown(t *testing.T) {
	program := parseSSAForPass(t, `probe <any> (1) arg
type: (any) -> void
entry_0:
    <int32> t1 = type_cast[int32] <any> arg
    <i32> t2 = type_cast[i32] <any> arg
    ret`)
	probe := findFunctionForPass(t, program, "probe")
	arg, _ := probe.GetValueById(probe.Params[0])
	InferTypeLattice(program)
	if got := arg.GetType().String(); got != "any" {
		t.Fatalf("conflicting parameter type = %q, want any", got)
	}
}

func TestSolveTypeLatticeJoinsPhiEdgesAndReturn(t *testing.T) {
	program := parseSSAForPass(t, `choose
type: () -> any
entry_0:
    <i32> t1 = <i32> 1
    <i32> t2 = <i32> 2
    ret`)
	choose := findFunctionForPass(t, program, "choose")
	block, _ := choose.GetBasicBlockByID(choose.Blocks[0])
	var left, right ssa.Value
	for _, id := range block.Insts {
		value, ok := choose.GetValueById(id)
		if !ok || value == nil || value.GetType().String() != "i32" {
			continue
		}
		if left == nil {
			left = value
		} else if right == nil {
			right = value
		}
	}
	if left == nil || right == nil {
		t.Fatal("integer operands missing")
	}
	join := ssa.NewPhi(block, "merge")
	join.Edge = []int64{left.GetId(), right.GetId()}
	block.Phis = append(block.Phis, join.GetId())
	program.SetVirtualRegister(join)
	lattice := SolveTypeLattice(program)
	got := lattice[join.GetId()]
	if got.Kind != LatticeInt || got.Bits != 32 || got.Signed {
		t.Fatalf("phi lattice = %+v, want unsigned i32", got)
	}
}

func TestRefineReturnTypesKeepsNarrowIntegerLattice(t *testing.T) {
	program := parseSSAForPass(t, `returns_i32
type: () -> any
entry_0:
    <i32> t1 = type_cast[i32] <i64> 7
    ret <i32> t1`)
	RefineReturnTypes(program)
	if got := functionType(findFunctionForPass(t, program, "returns_i32")).ReturnType.String(); got != "i32" {
		t.Fatalf("return type = %q, want i32", got)
	}
}
