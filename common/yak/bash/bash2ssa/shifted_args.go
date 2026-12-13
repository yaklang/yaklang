package bash2ssa

import (
	"fmt"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A read like 'shift 2; echo "$1"' depends on the caller's arity. A failed
// shift leaves the current vector unchanged. Record the projection as a
// parameter member, then materialize it on each concrete argument vector.
// This keeps the original call arguments and the ordinary variadic ABI.
type shiftedField struct {
	key    ssa.Value
	shifts []int64 // from the innermost read back to the original vector
	index  uint64
}

func (f shiftedField) bind(vec ssa.Value, args []ssa.Value) {
	for i := len(f.shifts) - 1; i >= 0; i-- {
		if n := f.shifts[i]; n <= int64(len(args)) {
			args = args[n:]
		}
	}
	if f.index < uint64(len(args)) {
		vec.AddMember(f.key, args[f.index])
	}
	// Omitted positions already use the call's VariadicDefaultBinding.
}

func (ab *astBuilder) shiftedPositional(vec ssa.Value, index uint64) ssa.Value {
	intrinsic := ab.callees[ab.FunctionBuilder]["@bash.shift"]
	if intrinsic == nil {
		return nil
	}
	var shifts []int64
	base := vec
	for {
		call, ok := ssa.ToCall(base)
		if !ok || call.Method != intrinsic.GetId() || len(call.Args) != 2 {
			break
		}
		count, _ := call.GetValueById(call.Args[1])
		c, ok := ssa.ToConstInst(count)
		if !ok {
			return nil
		}
		n, ok := c.Int64()
		if !ok || n < 0 || len(shifts) == 32 {
			return nil
		}
		shifts = append(shifts, n)
		base, _ = call.GetValueById(call.Args[0])
	}
	param, ok := ssa.ToParameter(base)
	if len(shifts) == 0 || !ok || param.IsFreeValue || param.GetName() != "$@" {
		return nil
	}
	owner := param.GetFunc()
	if owner == nil {
		return nil
	}
	name := fmt.Sprintf("@shift%v.%d", shifts, index)
	for _, field := range ab.shiftReads[owner] {
		if field.key.String() == name {
			return ab.ReadMemberCallValue(param, field.key)
		}
	}
	field := shiftedField{ab.EmitConstInst(name), shifts, index}
	ab.shiftReads[owner] = append(ab.shiftReads[owner], field)
	// A function body may have emitted a call before this declaration.
	for _, user := range owner.GetUsers() {
		call, ok := ssa.ToCall(user)
		if !ok || call.Method != owner.GetId() {
			continue
		}
		id := call.Binding[ssa.VariadicArgsBinding]
		if args, ok := ab.argvFrames[id]; ok {
			if packed, ok := call.GetValueById(id); ok {
				field.bind(packed, args)
			}
		}
	}
	return ab.ReadMemberCallValue(param, field.key)
}
