package pass

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestInferPointerThroughIntegerCast(t *testing.T) {
	for _, typ := range []string{"i1", "i8", "i16", "i32", "int8", "int16", "int32", "uint32", "i64"} {
		t.Run(typ, func(t *testing.T) {
			program := parseSSAForPass(t, `extern free
caller <i64> (1) x
type: (i64) -> void
entry_0:
    <`+typ+`> t1 = type_cast[`+typ+`] <i64> x
    <ptr64> t2 = type_cast[ptr64] <`+typ+`> t1
    <any> t3 = call <any> free (<ptr64> t2) binding[] member[]
    ret`)
			call := findCallForPass(t, program, "free")
			outer, _ := call.GetValueById(call.Args[0])
			inner, _ := call.GetValueById(outer.(*ssa.TypeCast).Value)
			if got := inner.GetType().String(); got != typ {
				t.Fatalf("input cast = %s, want %s", got, typ)
			}
			want := typ
			if typ == "i64" {
				want = "ptr64"
			}
			for range 2 {
				InferTypes(program)
				if got := inner.GetType().String(); got != want {
					t.Fatalf("inner cast = %s, want %s", got, want)
				}
			}
		})
	}
}

func TestInferDirectNarrowArgument(t *testing.T) {
	for _, target := range []string{"free", "puts", "malloc"} {
		for _, mode := range []string{"infer", "program", "batch"} {
			t.Run(mode+"/"+target, func(t *testing.T) {
				program := parseSSAForPass(t, `extern `+target+`
caller <i64> (1) x
type: (i64) -> i8
entry_0:
    <i8> t1 = type_cast[i8] <i64> x
    <any> t2 = call <any> `+target+` (<i8> t1) binding[] member[]
    ret <i8> t1`)
				call := findCallForPass(t, program, target)
				cast, _ := call.GetValueById(call.Args[0])
				switch mode {
				case "infer":
					InferTypes(program)
				case "program":
					ApplyFunctionDefine(program)
					InferTypes(program)
				case "batch":
					fn := findFunctionForPass(t, program, "caller")
					var s *ProgramSummary
					if err := s.ApplyFunctions([]*ssa.Function{fn}, nil, "apply-function-define", "infer-types"); err != nil {
						t.Fatal(err)
					}
				}
				if got := cast.GetType().String(); got != "i8" {
					t.Fatalf("shared cast = %s, want i8", got)
				}
			})
		}
	}
}

func TestIntegerTruncationRegisterRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		typ  string
		want bool
	}{
		{"i8", true},
		{"i16", true},
		{"i32", false},
	} {
		t.Run(tc.typ, func(t *testing.T) {
			program := parseSSAForPass(t, `extern free
caller <i32> (1) x
type: (i32) -> void
entry_0:
    <i64> t1 = type_cast[i64] <i32> x
    <`+tc.typ+`> t2 = type_cast[`+tc.typ+`] <i64> t1
    <any> t3 = call <any> free (<`+tc.typ+`> t2) binding[] member[]
    ret`)
			call := findCallForPass(t, program, "free")
			cast, _ := call.GetValueById(call.Args[0])
			InferTypes(program)
			if got := cast.GetType().String(); (got == tc.typ) != tc.want {
				t.Fatalf("cast after inference = %s, preserve truncation = %t", got, tc.want)
			}
		})
	}
}

func TestInferMergedPointerInputs(t *testing.T) {
	for _, mode := range []string{"known join", "last input", "integers only"} {
		t.Run(mode, func(t *testing.T) {
			p := parseSSAForPass(t, `probe <i64> (1) x, <i64> (2) y
type: (i64, i64) -> void
entry_0:
    ret`)
			fn := findFunctionForPass(t, p, "probe")
			block, _ := fn.GetBasicBlockByID(fn.Blocks[0])
			x, _ := fn.GetValueById(fn.Params[0])
			y, _ := fn.GetValueById(fn.Params[1])
			join := ssa.NewPhi(block, "merge")
			join.Edge = []int64{x.GetId(), y.GetId()}
			x.AddUser(join)
			y.AddUser(join)
			block.Phis = append(block.Phis, join.GetId())
			ptr := ssa.NewBasicType(ssa.NumberTypeKind, "ptr64")
			if mode == "known join" {
				join.SetType(ptr)
			} else if mode == "last input" {
				y.SetType(ptr)
			}
			want := mode != "integers only"
			if n := InferTypes(p); (n > 0) != want {
				t.Fatalf("unexpected change count %d", n)
			}
			for _, v := range []ssa.Value{join, x, y} {
				if isPointerType(v.GetType()) != want {
					t.Fatalf("value %d type %v, want pointer %v", v.GetId(), v.GetType(), want)
				}
			}
			if n := InferTypes(p); n != 0 {
				t.Fatalf("second pass changed %d values", n)
			}
		})
	}
}

func TestInferRetriesPointerCastWithNonRetypableInput(t *testing.T) {
	p := parseSSAForPass(t, `probe
type: () -> void
entry_0:
    ret`)
	fn := findFunctionForPass(t, p, "probe")
	entry, _ := fn.GetBasicBlockByID(fn.Blocks[0])
	// A block address is an SSA value, but BasicBlock.SetType is a no-op.
	// The cast must not be considered resolved after the first attempt.
	ptr := ssa.NewBasicType(ssa.NumberTypeKind, "ptr64")
	cast := ssa.NewTypeCast(ptr, entry)
	cast.SetBlock(entry)
	cast.SetFunc(fn)
	p.SetVirtualRegister(cast)
	cast.SetType(ptr)
	entry.Insts = append([]int64{cast.GetId()}, entry.Insts...)
	if n := InferTypes(p); n < 2 {
		t.Fatalf("unresolved cast was visited only %d times", n)
	}
}
