package csource

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestPhiAddressRequiresMatchingIncomingPointers(t *testing.T) {
	ctx := context.Background()
	ir := &core.LowIR{Functions: []core.Function{{Name: "walk", Blocks: []core.Block{{
		ID: 1, Instructions: []core.Instruction{{Kind: core.OpReturn}},
	}}}}}
	result, err := lowir2ssa.Convert(ctx, ir)
	if err != nil {
		t.Fatal(err)
	}
	fn := result.Program.GetFunction("walk", "")
	block, ok := fn.GetBasicBlockByID(fn.Blocks[0])
	if !ok {
		t.Fatal("missing entry block")
	}
	register := func(v ssa.Value) ssa.Value {
		v.SetBlock(block)
		v.SetFunc(fn)
		result.Program.SetVirtualRegister(v)
		return v
	}
	head := register(ssa.NewUndefined("head"))
	next := register(ssa.NewUndefined("next"))
	index := register(ssa.NewUndefined("index"))
	e := &ssaEmitter{
		ctx: ctx, fn: fn, activeExpr: make(map[int64]int),
		loadResultIDs: map[int64]bool{head.GetId(): true, next.GetId(): true, index.GetId(): true},
		valueNames:    map[int64]string{head.GetId(): "head", next.GetId(): "next", index.GetId(): "index"},
	}
	indexed := func(stride int) ssa.Value {
		offset := register(ssa.NewBinOp(ssa.OpMul, index, register(ssa.NewConst(stride))))
		return register(ssa.NewBinOp(ssa.OpAdd, head, offset))
	}
	for _, tc := range []struct {
		name        string
		left, right ssa.Value
		want        string
	}{
		{"loop carried load", head, next, "node"},
		{"different globals", register(ssa.NewConst(0x1000)), register(ssa.NewConst(0x2000)), "node"},
		{"different strides", indexed(4), indexed(8), "node"},
		{"same load", head, head, "head"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			phi := ssa.NewPhi(block, "node")
			phi.Edge = []int64{tc.left.GetId(), tc.right.GetId()}
			e.valueNames[phi.GetId()] = "node"
			got := e.analyzeRaw(phi, 0)
			if got.failed || got.raw != tc.want {
				t.Fatalf("got address %+v, want %s", got, tc.want)
			}
		})
	}
}
