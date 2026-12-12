package csource

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestScalarExpressionPreservesAddressBudget(t *testing.T) {
	ctx := context.Background()
	ir := &core.LowIR{Functions: []core.Function{{Name: "probe", Blocks: []core.Block{{ID: 1, Instructions: []core.Instruction{{Kind: core.OpReturn}}}}}}}
	result, err := lowir2ssa.Convert(ctx, ir)
	if err != nil {
		t.Fatal(err)
	}
	fn := result.Program.GetFunction("probe", "")
	block, ok := fn.GetBasicBlockByID(fn.Blocks[0])
	if !ok {
		t.Fatal("missing entry")
	}
	register := func(value ssa.Value) ssa.Value {
		value.SetBlock(block)
		value.SetFunc(fn)
		result.Program.SetVirtualRegister(value)
		return value
	}
	input := register(ssa.NewUndefined("input"))
	scalar := register(ssa.NewBinOp(ssa.OpXor, input, input))
	address := register(ssa.NewConst(0x4000))
	e := ssaEmitter{ctx: ctx, fn: fn, activeExpr: make(map[int64]int), addrWalks: maxAddrWalks - 1}
	if text := e.expression(scalar); text != "0" {
		t.Fatalf("unexpected scalar expression: %s", text)
	}
	// The final walk must remain available to the next memory effect.
	if info := e.analyzeRaw(address, 0); info.failed || !info.isAbsolute || info.absolute != 0x4000 || e.partial {
		t.Fatalf("scalar evaluation used the last address walk: %+v, %v", info, e.diags)
	}
}
