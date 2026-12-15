package ssa

import "github.com/yaklang/yaklang/common/utils"

// SetIntegerRange lowers an ascending, unit-step range whose bounds have
// already been evaluated in the enclosing scope. Increment the header value,
// not a shadowing binding or an assignment to the loop variable in the body.
func (lb *LoopBuilder) SetIntegerRange(name string, start, end Value, inclusive bool) {
	if utils.IsNil(start) || utils.IsNil(end) {
		lb.SetIterator(name, nil)
		return
	}
	b := lb.builder
	if name == "" || name == "_" {
		name = "@range.index"
	}
	var counter Value
	lb.SetFirst(func() []Value {
		b.AssignVariable(b.CreateLocalVariable(name), start)
		return []Value{start}
	})
	lb.SetCondition(func() Value {
		counter = b.ReadValue(name)
		if inclusive {
			return b.EmitBinOp(OpLtEq, counter, end)
		}
		return b.EmitBinOp(OpLt, counter, end)
	})
	lb.SetThird(func() []Value {
		next := b.EmitBinOp(OpAdd, counter, b.EmitConstInst(1))
		b.AssignVariable(b.CreateVariableForce(name), next)
		return []Value{next}
	})
}

// SetIterator binds the next element of a previously evaluated iterable.
// Destructuring frontends can omit the name and supply their own bindings.
func (lb *LoopBuilder) SetIterator(name string, iterable Value) {
	b := lb.builder
	lb.SetCondition(func() Value {
		var item, ok Value
		if !utils.IsNil(iterable) {
			_, item, ok = b.EmitNext(iterable, false)
		}
		if name != "" && name != "_" {
			if utils.IsNil(item) {
				item = b.EmitUndefined(name)
			}
			b.AssignVariable(b.CreateLocalVariable(name), item)
		}
		return ok
	})
}
