package test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

// go2ssaLoopHeaderPhi reports whether fn carries a loop variable through a
// PHI in a block ending with the Loop opcode. Go <= 1.21 `for ... := range`
// shares one loop-scoped variable and needs that PHI; Go >= 1.22 creates a
// fresh body-local variable and does not.
func go2ssaLoopHeaderPhi(fn *ssa.Function) bool {
	for _, bid := range fn.Blocks {
		blk, _ := fn.GetBasicBlockByID(bid)
		if blk == nil || len(blk.Insts) == 0 {
			continue
		}
		last := blk.LastInst()
		if last == nil || last.GetOpcode() != ssa.SSAOpcodeLoop {
			continue
		}
		for _, iid := range append(append([]int64{}, blk.Phis...), blk.Insts...) {
			inst, _ := fn.GetValueById(iid)
			if phi, ok := ssa.ToPhi(inst); ok && phi != nil && len(phi.Edge) >= 2 {
				return true
			}
		}
	}
	return false
}

// TestForRangePerFileGoVersion checks that a //go:build go1.22 line pins the
// range-loop binding for that file only, while another file in the same
// go 1.21 module keeps the shared variable, and that `for x = range` keeps
// sharing a predeclared variable regardless of the file version.
func TestForRangePerFileGoVersion(t *testing.T) {
	const sharedSrc = `package main

func takePtr(p *int) {}

func shared(src []int) {
	for _, x := range src {
		takePtr(&x)
	}
}
`
	const perIterSrc = `//go:build go1.22

package main

func perIter(src []int) {
	for _, x := range src {
		takePtr(&x)
	}
}

func assigned(src []int) {
	var x int
	for _, x = range src {
		takePtr(&x)
	}
}
`
	ssa05CheckGoProject(t, map[string]string{
		"go.mod":     "module example.com/perfile\n\ngo 1.21\n",
		"shared.go":  sharedSrc,
		"periter.go": perIterSrc,
	}, func(prog *ssaapi.Program) {
		if !go2ssaLoopHeaderPhi(ssa05FindFunc(t, prog, "shared")) {
			t.Errorf("go 1.21 file: expected shared loop variable with a header PHI")
		}
		if go2ssaLoopHeaderPhi(ssa05FindFunc(t, prog, "perIter")) {
			t.Errorf("//go:build go1.22 file: expected per-iteration body-local variable")
		}
		if !go2ssaLoopHeaderPhi(ssa05FindFunc(t, prog, "assigned")) {
			t.Errorf("for x = range: expected the predeclared variable to stay shared")
		}
	})
}
