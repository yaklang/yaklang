package arch_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch"
)

func parseArchCode(t *testing.T, target core.Target, addr uint64, code []byte) string {
	t.Helper()
	var parser core.Parser
	for _, p := range arch.All() {
		if p.Check(target) == nil {
			parser = p
			break
		}
	}
	if parser == nil {
		t.Fatalf("no parser supports %+v", target)
	}
	reader, err := core.NewByteReader("isa-test", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := parser.Parse(context.Background(), core.ParseRequest{
		Target:  target,
		Address: addr,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("%s parse failed: %v", target.Architecture, err)
	}
	return lowirtext.Format(res.IR)
}

func u32LE(words ...uint32) []byte {
	out := make([]byte, len(words)*4)
	for i, w := range words {
		binary.LittleEndian.PutUint32(out[i*4:], w)
	}
	return out
}

func u32BE(words ...uint32) []byte {
	out := make([]byte, len(words)*4)
	for i, w := range words {
		binary.BigEndian.PutUint32(out[i*4:], w)
	}
	return out
}

// TestAuditISAMatrixRegressions guards Batch A & Batch B multi-architecture
// ISA lifter fixes across ARM64, AMD64, RISC-V, MIPS, PowerPC, LoongArch64, and s390x.
func TestAuditISAMatrixRegressions(t *testing.T) {
	t.Run("arm64_memextend_and_bic", func(t *testing.T) {
		// ldr x0, [x1, x2, lsl #3] = 0xf8627820
		// bic x0, x0, x3           = 0x8a230000
		// ret                      = 0xd65f03c0
		ir := parseArchCode(t,
			core.Target{OS: "linux", Architecture: core.ArchARM64, Bits: 64, ByteOrder: core.LittleEndian},
			0x1000, u32LE(0xf8627820, 0x8a230000, 0xd65f03c0))
		if !strings.Contains(ir, "read_register %x2") || !strings.Contains(ir, "shl ") {
			t.Fatalf("ARM64 MemExtend dropped index/shift:\n%s", ir)
		}
		if !strings.Contains(ir, "= not ") || !strings.Contains(ir, "= and ") {
			t.Fatalf("ARM64 BIC missing OpNot + OpAnd:\n%s", ir)
		}
	})

	t.Run("amd64_bmi2_shlx_and_cpuid", func(t *testing.T) {
		// shlx rax, rdi, rsi = c4 e2 c9 f7 c7
		// cpuid              = 0f a2
		// ret                = c3
		code := []byte{0xc4, 0xe2, 0xc9, 0xf7, 0xc7, 0x0f, 0xa2, 0xc3}
		ir := parseArchCode(t,
			core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
			0x1000, code)
		if strings.Contains(ir, "xmm") {
			t.Fatalf("AMD64 BMI2 SHLX misdecoded GPR as XMM:\n%s", ir)
		}
		if !strings.Contains(ir, "write_register %ebx") || !strings.Contains(ir, "write_register %edx") {
			t.Fatalf("AMD64 CPUID missing output register writes:\n%s", ir)
		}
	})

	t.Run("riscv64_c_jalr_divu_addw", func(t *testing.T) {
		// c.jalr a0     = 0x9502 (2 bytes) — previously panicked on arguments[1]
		// divu a0,a1,a2 = 0x02c5d533
		// addw a0,a1,a2 = 0x00c5853b
		// ret           = 0x00008067
		code := []byte{
			0x02, 0x95,
			0x33, 0xd5, 0xc5, 0x02,
			0x3b, 0x85, 0xc5, 0x00,
			0x67, 0x80, 0x00, 0x00,
		}
		ir := parseArchCode(t,
			core.Target{OS: "linux", Architecture: core.ArchRISCV64, Bits: 64, ByteOrder: core.LittleEndian},
			0x1000, code)
		if !strings.Contains(ir, "call ") {
			t.Fatalf("RISC-V c.jalr missing OpCall:\n%s", ir)
		}
		if !strings.Contains(ir, "udiv ") {
			t.Fatalf("RISC-V divu did not lift to udiv:\n%s", ir)
		}
		if !strings.Contains(ir, "sext ") {
			t.Fatalf("RISC-V addw missing 32->64 sign extension:\n%s", ir)
		}
	})

	t.Run("mips_jr_t9_and_blez", func(t *testing.T) {
		// blez $a0, +8 = 0x18800002; nop = 0; jr $t9 = 0x03200008; nop = 0
		ir := parseArchCode(t,
			core.Target{OS: "linux", Architecture: core.ArchMIPS, Bits: 32, ByteOrder: core.BigEndian},
			0x1000, u32BE(0x18800002, 0x00000000, 0x03200008, 0x00000000))
		if strings.Contains(ir, "return ") {
			t.Fatalf("MIPS jr $t9 was misclassified as OpReturn:\n%s", ir)
		}
		if !strings.Contains(ir, "jump ") {
			t.Fatalf("MIPS jr $t9 missing indirect OpJump:\n%s", ir)
		}
		if !strings.Contains(ir, "= not ") {
			t.Fatalf("MIPS blez missing negation for !(0 < a0):\n%s", ir)
		}
	})

	t.Run("ppc64_subf_neg_lwzx_beqlr", func(t *testing.T) {
		// neg r3, r4        = 0x7c6400d0
		// lwzx r3, r4, r5   = 0x7c64282e
		// beqlr             = 0x4d820020 (bclr 12, cr0_eq)
		// addi r3, r0, 7    = 0x38600007 (r0=literal 0)
		// blr               = 0x4e800020
		ir := parseArchCode(t,
			core.Target{OS: "linux", Architecture: core.ArchPPC64, Bits: 64, ByteOrder: core.BigEndian},
			0x1000, u32BE(0x7c6400d0, 0x7c64282e, 0x4d820020, 0x38600007, 0x4e800020))
		if !strings.Contains(ir, "= neg ") {
			t.Fatalf("PPC64 neg did not lift to OpNeg:\n%s", ir)
		}
		if !strings.Contains(ir, "read_register %r5") {
			t.Fatalf("PPC64 lwzx dropped index register r5:\n%s", ir)
		}
		if !strings.Contains(ir, "branch ") {
			t.Fatalf("PPC64 conditional beqlr collapsed into unconditional return:\n%s", ir)
		}
		if strings.Contains(ir, "read_register %r0") {
			t.Fatalf("PPC64 addi r3, r0, 7 read register r0 instead of literal 0:\n%s", ir)
		}
	})

	t.Run("loong64_ldx_mod", func(t *testing.T) {
		// ldx.d $a0, $a1, $a2 = 0x380c18a4
		// mod.d $a0, $a1, $a2 = 0x002298a4
		// jirl $zero, $ra, 0  = 0x4c000020
		ir := parseArchCode(t,
			core.Target{OS: "linux", Architecture: core.ArchLOONG64, Bits: 64, ByteOrder: core.LittleEndian},
			0x1000, u32LE(0x380c18a4, 0x002298a4, 0x4c000020))
		if !strings.Contains(ir, "read_register %r6") {
			t.Fatalf("Loong64 ldx.d dropped index register r6:\n%s", ir)
		}
		if strings.Contains(ir, "udiv ") || !strings.Contains(ir, "loong64.mod.d") {
			t.Fatalf("Loong64 mod.d mislifted as udiv instead of loong64.mod.d intrinsic:\n%s", ir)
		}
	})

	t.Run("s390x_basr_bcr_lgrl_jg", func(t *testing.T) {
		// basr %r14, %r2         = 0d e2
		// lgrl %r2, +0x20        = c4 28 00 00 00 10
		// bcr 8, %r14 (ber %r14) = 07 8e
		// jg +0x200              = c0 f4 00 00 01 00
		code := []byte{
			0x0d, 0xe2,
			0xc4, 0x28, 0x00, 0x00, 0x00, 0x10,
			0x07, 0x8e,
			0xc0, 0xf4, 0x00, 0x00, 0x01, 0x00,
		}
		ir := parseArchCode(t,
			core.Target{OS: "linux", Architecture: core.ArchS390X, Bits: 64, ByteOrder: core.BigEndian},
			0x1000, code)
		if !strings.Contains(ir, "read_register %r2") || !strings.Contains(ir, "call ") {
			t.Fatalf("s390x basr %%r14, %%r2 did not call %%r2:\n%s", ir)
		}
		if !strings.Contains(ir, "load ") {
			t.Fatalf("s390x lgrl did not emit OpLoad:\n%s", ir)
		}
		if !strings.Contains(ir, "branch ") {
			t.Fatalf("s390x conditional bcr 8, %%r14 did not emit conditional branch:\n%s", ir)
		}
		if !strings.Contains(ir, "jump 0x120a") {
			t.Fatalf("s390x out-of-region jg did not emit OpJump:\n%s", ir)
		}
	})

	t.Run("ppc64_bctrl_blrl_indirect_calls", func(t *testing.T) {
		// bctrl = 0x4e800421
		// blrl  = 0x4e800021
		// blr   = 0x4e800020
		ir := parseArchCode(t,
			core.Target{OS: "linux", Architecture: core.ArchPPC64, Bits: 64, ByteOrder: core.BigEndian},
			0x1000, u32BE(0x4e800421, 0x4e800021, 0x4e800020))
		if strings.Contains(ir, "ppc.link-register") || strings.Contains(ir, "ppc.bcctrl") || strings.Contains(ir, "ppc.bclrl") {
			t.Fatalf("PPC64 bctrl/blrl leaked fallback intrinsics:\n%s", ir)
		}
		if !strings.Contains(ir, "read_register %ctr") {
			t.Fatalf("PPC64 bctrl missing read_register %%ctr:\n%s", ir)
		}
		if !strings.Contains(ir, "read_register %lr") {
			t.Fatalf("PPC64 blrl missing read_register %%lr:\n%s", ir)
		}
		if strings.Count(ir, "call ") < 2 {
			t.Fatalf("PPC64 bctrl/blrl expected at least 2 OpCall instructions:\n%s", ir)
		}
	})
}
