package arm

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestCI02ARMFixesRegression(t *testing.T) {
	t.Run("ror_lowers_to_shifts_and_or_no_intrinsic", func(t *testing.T) {
		// eor r0, r2, r1, ror #21; bx lr
		result := parseAt(t, 0x20000, words(0xe0220ae1, 0xe12fff1e))
		for _, ins := range allInstructions(result.IR) {
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Name == "arm.ror" {
				t.Fatalf("ror must lower to pure shifts/or, got opaque arm.ror intrinsic")
			}
		}
		if _, ok := findInstruction(result.IR, core.OpLShr, nil); !ok {
			t.Fatal("expected OpLShr in lowered ROR")
		}
		if _, ok := findInstruction(result.IR, core.OpShl, nil); !ok {
			t.Fatal("expected OpShl in lowered ROR")
		}
		if _, ok := findInstruction(result.IR, core.OpOr, nil); !ok {
			t.Fatal("expected OpOr in lowered ROR")
		}
	})

	t.Run("predicated_early_return_and_select", func(t *testing.T) {
		// cmp r0, #31; movhi r0, #0; bxhi lr; add r0, r1, r2; bx lr
		result := parseAt(t, 0x20100, words(0xe350001f, 0x83a00000, 0x812fff1e, 0xe0810002, 0xe12fff1e))
		if _, ok := findInstruction(result.IR, core.OpBranch, nil); !ok {
			t.Fatal("predicated movhi+bxhi must emit conditional OpBranch, not unconditional return")
		}
		if _, ok := findInstruction(result.IR, core.OpAdd, nil); !ok {
			t.Fatal("fallthrough block after bxhi must remain reachable and lift add")
		}

		// tst r7, #8; eorne r6, r6, lr; bx lr
		selRes := parseAt(t, 0x20120, words(0xe3170008, 0x1026600e, 0xe12fff1e))
		if _, ok := findInstruction(selRes.IR, core.OpSelect, nil); !ok {
			t.Fatal("predicated eorne must emit OpSelect instead of unconditional write")
		}
	})

	t.Run("post_index_ldrb_loads_before_increment", func(t *testing.T) {
		// ldrb r7, [r0], #1; bx lr
		result := parseAt(t, 0x20200, words(0xe4d07001, 0xe12fff1e))
		insns := allInstructions(result.IR)
		loadIdx, addIdx := -1, -1
		for i, ins := range insns {
			if ins.Kind == core.OpLoad && loadIdx < 0 {
				loadIdx = i
			}
			if ins.Kind == core.OpAdd && addIdx < 0 {
				addIdx = i
			}
		}
		if loadIdx < 0 || addIdx < 0 || loadIdx > addIdx {
			t.Fatalf("post-index ldrb must load from base before adding #1 (loadIdx=%d addIdx=%d)", loadIdx, addIdx)
		}
	})

	t.Run("ldr_pc_with_r0_index_emits_indirect_jump_using_r0", func(t *testing.T) {
		// add r3, pc, #0; ldr pc, [r3, r0, lsl #2]
		result := parseAt(t, 0x20218, words(0xe28f3000, 0xe793f100))
		sawR0Read := false
		sawShl := false
		sawIndirectJump := false
		for _, ins := range allInstructions(result.IR) {
			if ins.Kind == core.OpReadRegister && len(ins.Operands) > 0 && ins.Operands[0].Name == "r0" {
				sawR0Read = true
			}
			if ins.Kind == core.OpShl {
				sawShl = true
			}
			if ins.Kind == core.OpJump && len(ins.Operands) == 1 && ins.Operands[0].Kind == core.OperandValue {
				sawIndirectJump = true
			}
		}
		if !sawR0Read || !sawShl || !sawIndirectJump {
			t.Fatalf("ldr pc, [r3, r0, lsl #2] broken: r0=%v shl=%v jump=%v", sawR0Read, sawShl, sawIndirectJump)
		}
	})

	t.Run("rsb_bic_uxtb_umull_semantics", func(t *testing.T) {
		// bic r0, r1, r2; uxtb r1, r1; umull r4, r5, r3, r12; rsb r0, r2, #0; bx lr
		result := parseAt(t, 0x20300, words(0xe1c10002, 0xe6ef1071, 0xe0854c93, 0xe2620000, 0xe12fff1e))
		if _, ok := findInstruction(result.IR, core.OpNot, nil); !ok {
			t.Fatal("bic must emit OpNot on second operand")
		}
		if _, ok := findInstruction(result.IR, core.OpTruncate, func(ins core.Instruction) bool {
			return len(ins.Results) == 1 && ins.Results[0].Type.Bits == 8
		}); !ok {
			t.Fatal("uxtb must truncate to 8 bits before zero-extending")
		}
		if _, ok := findInstruction(result.IR, core.OpMul, func(ins core.Instruction) bool {
			return len(ins.Results) == 1 && ins.Results[0].Type.Bits == 64
		}); !ok {
			t.Fatal("umull must emit 64-bit OpMul")
		}
	})
}
