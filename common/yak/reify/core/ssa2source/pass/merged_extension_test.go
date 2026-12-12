package pass

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestRegisterMergeOfZeroExtensions(t *testing.T) {
	for _, tc := range []struct {
		name, second, read, want string
		nested                   bool
		use                      string
	}{
		{"two narrow inputs", "i32", "i32", "i64", false, ""},
		{"full input", "i64", "i32", "ptr64", false, ""},
		{"address read", "i32", "ptr64", "ptr64", false, ""},
		{"unused nested merge", "i32", "i8", "i64", true, ""},
		{"mixed nested merge", "i64", "i8", "ptr64", true, ""},
		{"stored exit", "i32", "i8", "ptr64", true, "exit"},
		{"stored merge", "i32", "i8", "ptr64", true, "later"},
		{"address at exit", "i32", "i8", "ptr64", true, "exit address"},
		{"address after merge", "i32", "i8", "ptr64", true, "later address"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program := parseSSAForPass(t, `probe <i32> (1) x, <`+tc.second+`> (2) y, <ptr64> (3) p
type: (i32, `+tc.second+`, ptr64) -> void
entry_0:
    <i64> t1 = type_cast[i64] <i32> x
    <i64> t2 = type_cast[i64] <`+tc.second+`> y
    ret`)
			fn := findFunctionForPass(t, program, "probe")
			entry, _ := fn.GetBasicBlockByID(fn.Blocks[0])
			param := func(index int) ssa.Value {
				arg, _ := fn.GetValueById(fn.Params[index])
				return arg
			}
			join := func(x, y ssa.Value) *ssa.Phi {
				p := ssa.NewPhi(entry, "reg:rbx")
				p.SetType(x.GetType())
				p.Edge = []int64{x.GetId(), y.GetId()}
				x.AddUser(p)
				y.AddUser(p)
				entry.Phis = append(entry.Phis, p.GetId())
				return p
			}
			a := param(0).GetUsers()[0].(*ssa.TypeCast)
			b := param(1).GetUsers()[0].(*ssa.TypeCast)
			merged := join(a, b)
			// A narrow store observes this join before the register is
			// reused for an unrelated pointer at a second join.
			readFrom := func(merged *ssa.Phi, typ string) {
				read := ssa.NewTypeCast(ssa.NewBasicType(ssa.NumberTypeKind, typ), merged)
				read.SetBlock(entry)
				read.SetFunc(fn)
				program.SetVirtualRegister(read)
				read.AddVariable(ssa.NewVariable(1, "mem_1", true, nil).(*ssa.Variable))
				merged.AddUser(read)
			}
			readFrom(merged, tc.read)
			// A second exit can merge the earlier loop value with
			// another narrow load before the final pointer merge.
			if tc.nested {
				merged = join(merged, a)
			}
			later := join(merged, param(2))
			switch tc.use {
			case "exit":
				merged.AddVariable(ssa.NewVariable(2, "mem_2", true, nil).(*ssa.Variable))
			case "later":
				later.AddVariable(ssa.NewVariable(2, "mem_2", true, nil).(*ssa.Variable))
			case "exit address":
				readFrom(merged, "ptr64")
			case "later address":
				readFrom(later, "ptr64")
			}
			for range 2 {
				InferTypes(program)
				if got := merged.GetType().String(); got != tc.want {
					t.Fatalf("early merge %s, want %s", got, tc.want)
				}
				if tc.want == "i64" && (a.GetType().String() != "i64" || b.GetType().String() != "i64") {
					t.Fatalf("extension types %s and %s", a.GetType(), b.GetType())
				}
				if !isPointerType(later.GetType()) || !isPointerType(param(2).GetType()) {
					t.Fatal("later merge lost the pointer")
				}
			}
		})
	}
}
