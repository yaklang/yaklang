package arm64

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestARM64ScalarFPLifting(t *testing.T) {
	code := []uint32{
		0x9e620020, // scvtf d0, w1
		0x1e6a1001, // fmov d1, #0.25
		0x1e610801, // fmul d1, d0, d1
		0x1f420400, // fmadd d0, d0, d2, d1
		0x9e58f800, // fcvtzs x0, d0, #2
		0x1e602008, // fcmp d0, #0.0
		0x1e624c20, // fcsel d0, d1, d2, mi
		0xd65f03c0, // ret
	}
	result := parseARM64At(t, 0x10000, words(code...))
	if diagnosticCount(result, "unsupported-instruction") != 0 {
		t.Fatalf("unexpected unsupported diagnostics: %+v", result.Diagnostics)
	}
	var sawFromSI, sawToSI, sawFCmp, sawFSel, sawFMul, sawFAdd bool
	for _, blk := range result.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpMul && len(ins.Results) == 1 && ins.Results[0].Type.Kind == core.TypeFloat {
				sawFMul = true
			}
			if ins.Kind == core.OpAdd && len(ins.Results) == 1 && ins.Results[0].Type.Kind == core.TypeFloat {
				sawFAdd = true
			}
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 {
				switch ins.Operands[0].Name {
				case "fp.cvt.from_si":
					sawFromSI = true
				case "fp.cvt.si":
					sawToSI = true
				case "flags.arm64_fcmp":
					sawFCmp = true
				case "fp.select":
					sawFSel = true
				}
			}
		}
	}
	if !sawFromSI || !sawToSI || !sawFCmp || !sawFSel || !sawFMul || !sawFAdd {
		t.Fatalf("missing ARM64 scalar FP ops: from_si=%v to_si=%v fcmp=%v fcsel=%v fmul=%v fadd=%v",
			sawFromSI, sawToSI, sawFCmp, sawFSel, sawFMul, sawFAdd)
	}
}
