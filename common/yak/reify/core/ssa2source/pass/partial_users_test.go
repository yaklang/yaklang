package pass

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestPartialRegisterConsumers(t *testing.T) {
	for _, tc := range []struct {
		name, old, width string
		want             ssa.BinaryOpcode
	}{
		{"wide", "0x1234", "i64", ssa.OpOr},
		{"word", "0x1234", "i16", ssa.OpOr},
		{"byte", "0x1234", "i8", ssa.OpAnd},
		{"zero high", "0x34", "i64", ssa.OpAnd},
	} {
		for _, mode := range []string{"program", "batch"} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				program := parseSSAForPass(t, `partial <i64> (1) low
type: (i64) -> `+tc.width+`
entry_0:
    <i64> t1 = <i64> `+tc.old+`
    <i64> t2 = <i64> t1 and-not <i64> 0xff
    <i64> t3 = <i64> low and <i64> 0xff
    <i64> t4 = <i64> t3 or <i64> t2
    <`+tc.width+`> t5 = type_cast[`+tc.width+`] <i64> t4
    ret <`+tc.width+`> t5`)
				fn := findFunctionForPass(t, program, "partial")
				if mode == "batch" {
					var summary *ProgramSummary
					if err := summary.ApplyFunctions([]*ssa.Function{fn}, nil, "simplify-partial-writes"); err != nil {
						t.Fatal(err)
					}
				} else {
					SimplifyPartialWrites(program)
				}
				got := functionReturns(fn)[0].GetValues()[0]
				if cast, ok := got.(*ssa.TypeCast); ok {
					got, _ = fn.GetValueById(cast.Value)
				}
				if op, ok := got.(*ssa.BinOp); !ok || op.Op != tc.want {
					t.Fatalf("returned %v, want %s", got, tc.want)
				}
			})
		}
	}
}

func TestPartialRegisterMixedReads(t *testing.T) {
	program := parseSSAForPass(t, `partial <i64> (1) low
type: (i64) -> i64
entry_0:
    <i64> t1 = <i64> 0x1234
    <i64> t2 = <i64> t1 and-not <i64> 0xff
    <i64> t3 = <i64> low and <i64> 0xff
    <i64> t4 = <i64> t2 or <i64> t3
    <i8> t5 = type_cast[i8] <i64> t4
    <i64> t6 = type_cast[i64] <i8> t5
    <i64> t7 = <i64> t4 add <i64> t6
    ret <i64> t7`)
	if SimplifyPartialWrites(program) != 1 || SimplifyPartialWrites(program) != 0 {
		t.Fatal("expected one stable rewrite")
	}
	fn := findFunctionForPass(t, program, "partial")
	sum := functionReturns(fn)[0].GetValues()[0].(*ssa.BinOp)
	wide := orBinOpValue(sum, sum.X)
	narrow := sum.GetValues()[1].(*ssa.TypeCast).GetValues()[0].(*ssa.TypeCast)
	if wide == nil || wide.Op != ssa.OpOr || narrow.Value != wide.Y {
		t.Fatalf("expected full merge plus masked byte, got %v", sum)
	}
}
