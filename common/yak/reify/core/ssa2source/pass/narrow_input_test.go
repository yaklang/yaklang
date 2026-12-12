package pass

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestRegisterMergeKeepsNarrowParameter(t *testing.T) {
	for _, tc := range []struct {
		name, merge, use, want string
		store                  bool
	}{
		{"dead merge", "reg:rsi", "", "i8", false},
		{"dead wider read", "reg:rsi", "i32", "i8", false},
		{"stored wider read", "reg:rsi", "i32", "ptr64", true},
		{"address use", "reg:rsi", "ptr64", "ptr64", false},
		{"non-register merge", "value", "", "ptr64", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program := parseSSAForPass(t, `probe <any> (1) x, <ptr64> (2) p
type: (any, ptr64) -> i8
entry_0:
    <i8> t1 = type_cast[i8] <any> x
    ret <i8> t1`)
			fn := findFunctionForPass(t, program, "probe")
			arg, _ := fn.GetValueById(fn.Params[0])
			ptr, _ := fn.GetValueById(fn.Params[1])
			entry, _ := fn.GetBasicBlockByID(fn.Blocks[0])
			// The entry argument reaches a later pointer merge through
			// a register that is also carried around the loop.
			header := ssa.NewPhi(entry, tc.merge)
			merge := ssa.NewPhi(entry, tc.merge)
			header.Edge = []int64{arg.GetId(), merge.GetId()}
			merge.Edge = []int64{header.GetId(), ptr.GetId()}
			arg.AddUser(header)
			merge.AddUser(header)
			header.AddUser(merge)
			ptr.AddUser(merge)
			entry.Phis = append(entry.Phis, header.GetId(), merge.GetId())
			if tc.use != "" {
				cast := ssa.NewTypeCast(ssa.NewBasicType(ssa.NumberTypeKind, tc.use), merge)
				cast.SetBlock(entry)
				cast.SetFunc(fn)
				program.SetVirtualRegister(cast)
				merge.AddUser(cast)
				if tc.store {
					cast.AddVariable(ssa.NewVariable(1, "mem_1", true, nil).(*ssa.Variable))
				}
			}
			for range 2 {
				InferTypes(program)
				if got := arg.GetType().String(); got != tc.want {
					t.Fatalf("parameter type %s, want %s", got, tc.want)
				}
				if !isPointerType(ptr.GetType()) || !isPointerType(merge.GetType()) {
					t.Fatalf("pointer lost, edge %v merge %v", ptr.GetType(), merge.GetType())
				}
			}
		})
	}
}

func TestRegisterMergeKeepsZeroExtension(t *testing.T) {
	for _, tc := range []struct{ name, source, read, want string }{
		{"byte", "i8", "i8", "i64"},
		{"word", "i16", "i16", "i64"},
		{"narrow again", "i32", "i8", "i64"},
		{"wide source", "i64", "i8", "ptr64"},
		{"address use", "i32", "ptr64", "ptr64"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program := parseSSAForPass(t, `probe <`+tc.source+`> (1) x, <ptr64> (2) p
type: (`+tc.source+`, ptr64) -> void
entry_0:
    <i64> t1 = type_cast[i64] <`+tc.source+`> x
    <`+tc.read+`> t2 = type_cast[`+tc.read+`] <i64> t1
    ret`)
			fn := findFunctionForPass(t, program, "probe")
			arg, _ := fn.GetValueById(fn.Params[0])
			ptr, _ := fn.GetValueById(fn.Params[1])
			wide := arg.GetUsers()[0].(*ssa.TypeCast)
			// A lowered store records a memory variable on the low-bit
			// read. There is no separate SSA instruction for the store.
			read := wide.GetUsers()[0].(*ssa.TypeCast)
			read.AddVariable(ssa.NewVariable(1, "mem_1", true, nil).(*ssa.Variable))
			entry, _ := fn.GetBasicBlockByID(fn.Blocks[0])
			merge := ssa.NewPhi(entry, "reg:rcx")
			merge.Edge = []int64{wide.GetId(), ptr.GetId()}
			wide.AddUser(merge)
			ptr.AddUser(merge)
			entry.Phis = append(entry.Phis, merge.GetId())
			for range 2 {
				InferTypes(program)
				if got := wide.GetType().String(); got != tc.want {
					t.Fatalf("extension type %s, want %s", got, tc.want)
				}
				if tc.want == "i64" && arg.GetType().String() != tc.source {
					t.Fatalf("input type %s, want %s", arg.GetType(), tc.source)
				}
			}
		})
	}
}
