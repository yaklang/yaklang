package csource

import (
	"context"
	"slices"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestAddressPhiRepeatedInputs(t *testing.T) {
	ctx := context.Background()
	ir := &core.LowIR{Functions: []core.Function{{Name: "join", Blocks: []core.Block{{
		ID: 1, Instructions: []core.Instruction{{Kind: core.OpReturn}},
	}}}}}
	result, err := lowir2ssa.Convert(ctx, ir)
	if err != nil {
		t.Fatal(err)
	}
	fn := result.Program.GetFunction("join", "")
	block, ok := fn.GetBasicBlockByID(fn.Blocks[0])
	if !ok {
		t.Fatal("missing entry")
	}
	aliases := make(map[int64]*ssaLocal)
	input := func(name string, typ *CType) int64 {
		v := ssa.NewUndefined(name)
		v.SetBlock(block)
		v.SetFunc(fn)
		result.Program.SetVirtualRegister(v)
		aliases[v.GetId()] = &ssaLocal{Name: name, Local: &Local{Type: typ}}
		return v.GetId()
	}
	first, second := unsignedType(8), unsignedType(4)
	a, b := input("slot", first), input("slot", second)
	other := input("other", first)
	phi := ssa.NewPhi(block, "merge")
	for _, tc := range []struct {
		name string
		ids  []int64
		want *CType
	}{
		{"same address", []int64{a, b, a, b}, first},
		{"reverse order", []int64{b, a, b, a}, second},
		{"different tail", []int64{a, a, other}, nil},
		{"loop back edge", []int64{a, a, phi.GetId()}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			phi.Edge = slices.Clone(tc.ids)
			// Only the phi and its two distinct inputs fit in this budget.
			e := ssaEmitter{ctx: ctx, fn: fn, pointerAlias: aliases, addrWalks: maxAddrWalks - 3}
			got := e.analyzeRaw(phi, 0)
			if e.partial || got.failed || !slices.Equal(phi.Edge, tc.ids) || len(e.activePhi) > 0 {
				t.Fatalf("lost address or changed incoming edges: %+v %v %v", got, phi.Edge, e.diags)
			}
			if tc.want != nil {
				if got.base != "slot" || got.baseType != tc.want {
					t.Fatalf("lost first input: %+v", got)
				}
			} else if got.base != "" || got.raw != e.valueName(phi.GetId()) {
				t.Fatalf("different or cyclic address needs its own name: %+v", got)
			}
		})
	}
}
