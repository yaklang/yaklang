package csource

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestRecoveredIDCyclicPhiAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ir := &core.LowIR{Functions: []core.Function{{Name: "loop", Blocks: []core.Block{{ID: 1, Instructions: []core.Instruction{{Kind: core.OpReturn}}}}}}}
	result, err := lowir2ssa.Convert(ctx, ir)
	if err != nil {
		t.Fatal(err)
	}
	fn := result.Program.GetFunction("loop", "")
	b, ok := fn.GetBasicBlockByID(fn.Blocks[0])
	if !ok {
		t.Fatal("missing entry")
	}
	cycle := ssa.NewPhi(b, "loop")
	target := ssa.NewPhi(b, "target")
	cycle.Edge = []int64{cycle.GetId(), cycle.GetId(), cycle.GetId(), target.GetId()}
	e := ssaEmitter{ctx: ctx, fn: fn, model: &Model{Recovered: map[int64]*CType{target.GetId(): {Kind: TypePointer}}}}
	if id := e.recoveredID(cycle, 0); id != target.GetId() {
		t.Fatalf("target behind back-edge: %d", id)
	}
	cancel()
	if id := e.recoveredID(cycle, 0); id != 0 {
		t.Fatalf("render continued after cancellation: %d", id)
	}
}
