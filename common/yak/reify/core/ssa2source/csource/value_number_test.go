package csource

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestValueNumbersOnSharedExpressions(t *testing.T) {
	ir := &core.LowIR{Functions: []core.Function{{Name: "probe", Blocks: []core.Block{{ID: 1, Instructions: []core.Instruction{{Kind: core.OpReturn}}}}}}}
	result, err := lowir2ssa.Convert(context.Background(), ir)
	if err != nil {
		t.Fatal(err)
	}
	fn := result.Program.GetFunction("probe", "")
	block, ok := fn.GetBasicBlockByID(fn.Blocks[0])
	if !ok {
		t.Fatal("missing entry")
	}
	e := ssaEmitter{fn: fn, valueTypes: map[int64]*CType{}}
	register := func(v ssa.Value) ssa.Value {
		v.SetBlock(block)
		v.SetFunc(fn)
		result.Program.SetVirtualRegister(v)
		e.valueTypes[v.GetId()] = unsignedType(8)
		return v
	}
	x, y := register(ssa.NewUndefined("x")), register(ssa.NewUndefined("y"))
	add := func(a, b ssa.Value) ssa.Value { return register(ssa.NewBinOp(ssa.OpAdd, a, b)) }
	n := e.newValueNumbers()
	a, b := add(x, y), add(x, y)
	narrow := add(x, y)
	e.valueTypes[narrow.GetId()] = unsignedType(4)
	for _, other := range []ssa.Value{add(y, x), add(x, x), narrow, register(ssa.NewBinOp(ssa.OpSub, x, y))} {
		if n.number(a) == n.number(other) {
			t.Fatalf("merged distinct expression %d", other.GetId())
		}
	}
	// Each chain has a linear number of SSA nodes, but spelling every
	// operand tree in the key would require more than 2^64 copies.
	for i := 0; i < 64; i++ {
		a, b = add(a, a), add(b, b)
	}
	if first, second := n.number(a), n.number(b); first == 0 || second != first {
		t.Fatalf("equivalent shared expressions: %d, %d", first, second)
	}
	cycle := add(x, y).(*ssa.BinOp)
	cycle.X = cycle.GetId()
	if n.number(cycle) != 0 {
		t.Fatal("cyclic expression acquired a value number")
	}
}
