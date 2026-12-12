package pass

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestRegisterMergeMaskedArithmetic(t *testing.T) {
	for _, tc := range []struct {
		name, mask, read, want string
		store                  bool
	}{
		{"low bits", "255", "i8", "i8", false},
		{"wider mask", "256", "i8", "ptr64", false},
		{"wider read", "255", "i16", "ptr64", false},
		{"address", "255", "ptr64", "ptr64", false},
		{"full store", "255", "i8", "ptr64", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program := parseSSAForPass(t, `probe <any> (1) x, <ptr64> (2) p
type: (any, ptr64) -> i8
entry_0:
    <i8> t1 = type_cast[i8] <any> x
    <i64> t2 = <i64> `+tc.mask+`
    <i64> t3 = <any> x and <i64> t2
    <i64> t4 = <i64> 1
    <i64> t5 = <any> x add <i64> t4
    <`+tc.read+`> t6 = type_cast[`+tc.read+`] <i64> t5
    ret <i8> t1`)
			fn := findFunctionForPass(t, program, "probe")
			arg, _ := fn.GetValueById(fn.Params[0])
			ptr, _ := fn.GetValueById(fn.Params[1])
			entry, _ := fn.GetBasicBlockByID(fn.Blocks[0])
			merge := ssa.NewPhi(entry, "reg:rsi")
			merge.Edge = []int64{arg.GetId(), ptr.GetId()}
			if tc.store {
				for _, u := range arg.GetUsers() {
					if op, ok := u.(*ssa.BinOp); ok && op.Op == ssa.OpAdd {
						op.AddVariable(ssa.NewVariable(1, "mem_1", true, nil).(*ssa.Variable))
					}
				}
			}
			arg.AddUser(merge)
			ptr.AddUser(merge)
			entry.Phis = append(entry.Phis, merge.GetId())
			for range 2 {
				InferTypes(program)
				if got := arg.GetType().String(); got != tc.want {
					t.Fatalf("parameter type %s, want %s", got, tc.want)
				}
			}
		})
	}
}
