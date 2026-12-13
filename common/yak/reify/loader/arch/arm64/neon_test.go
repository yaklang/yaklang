package arm64

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestARM64NEONIntSIMDLifting(t *testing.T) {
	cases := []struct {
		name   string
		code   []uint32
		symbol string
	}{
		{"movi_zero", []uint32{0x6f00e400, 0xd65f03c0}, "vec.zero"},
		{"movi_splat32", []uint32{0x4f000421, 0xd65f03c0}, "vec.splat.u32"},
		{"ldr_q16", []uint32{0x3dc02550, 0xd65f03c0}, "vec.load128"},
		{"ldp_q17_q19", []uint32{0xad7fcd91, 0xd65f03c0}, "vec.load128"},
		{"str_q0", []uint32{0x3d800000, 0xd65f03c0}, "vec.store128"},
		{"cmeq_16b", []uint32{0x6e328e31, 0xd65f03c0}, "vec.cmpeq.i8"},
		{"mvn_16b", []uint32{0x6e205a31, 0xd65f03c0}, "vec.not"},
		{"uxtl_8h", []uint32{0x2f08a631, 0xd65f03c0}, "vec.zext_lo.8_16"},
		{"uxtl2_8h", []uint32{0x6f08a633, 0xd65f03c0}, "vec.zext_hi.8_16"},
		{"uxtl_4s", []uint32{0x2f10a675, 0xd65f03c0}, "vec.zext_lo.16_32"},
		{"uxtl2_4s", []uint32{0x6f10a673, 0xd65f03c0}, "vec.zext_hi.16_32"},
		{"and_16b", []uint32{0x4e211eb5, 0xd65f03c0}, "vec.and"},
		{"add_4s", []uint32{0x4eb38463, 0xd65f03c0}, "vec.add.i32"},
		{"addv_4s", []uint32{0x4eb1b800, 0xd65f03c0}, "vec.addv.i32"},
		{"fmov_from_s0", []uint32{0x4eb1b800, 0x1e26000c, 0xd65f03c0}, "vec.to_u32"},
		{"ins_s0", []uint32{0x4e041d80, 0xd65f03c0}, "vec.pinsr.i32"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := parseARM64At(t, 0x10000, words(tc.code...))
			if diagnosticCount(result, "unsupported-instruction") != 0 {
				t.Fatalf("%s produced unsupported diagnostics: %+v", tc.name, result.Diagnostics)
			}
			if _, ok := findInstruction(result.IR, core.OpIntrinsic, func(instruction core.Instruction) bool {
				return len(instruction.Operands) > 0 && instruction.Operands[0].Name == tc.symbol
			}); !ok {
				t.Fatalf("%s did not emit %s", tc.name, tc.symbol)
			}
		})
	}
}
