package lowir2ssa

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func convertAndRender(t *testing.T, irText string) (string, string, *ssa.Program) {
	t.Helper()
	ir, err := lowirtext.Parse(irText)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Convert(context.Background(), ir)
	if err != nil {
		t.Fatal(err)
	}
	ssair := Text(res.Program)
	src, err := ssa2source.RenderText(context.Background(), res.Program)
	if err != nil {
		t.Fatal(err)
	}
	return ssair, src, res.Program
}

const x86Header = `target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp flags=rflags saved=rbp,rbx,r12,r13,r14,r15 growth=-1
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
`

const arm64Header = `target: linux/arm64 (64-bit, little-endian)
frame: sp=sp fp=x29 link=x30 flags=nzcv saved=x19,x20,x21,x22,x23,x24,x25,x26,x27,x28,x29,x30 growth=-1
registers: naming=aarch64 width=64 flags=nzcv flags_width=32 args=x0,x1,x2,x3,x4,x5,x6,x7 return=x0
`

func TestLowerX86RotateIntrinsics(t *testing.T) {
	irText := x86Header + `function rot_test @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i32 = read_register %edi
  0x1001  v2:i32 = read_register %esi
  0x1002  v3:i32 = intrinsic @x86.rol, v1, v2
  0x1003  v4:i32 = constant 0x12345678
  0x1004  v5:i32 = constant 0x8
  0x1005  v6:i32 = intrinsic @x86.ror, v4, v5
  0x1006  v7:i32 = add v3, v6
  0x1007  return v7`
	ssair, src, _ := convertAndRender(t, irText)
	if strings.Contains(ssair, "x86.rol") || strings.Contains(src, "x86.rol") {
		t.Fatalf("x86.rol remained opaque:\n%s\n%s", ssair, src)
	}
	if strings.Contains(ssair, "x86.ror") || strings.Contains(src, "x86.ror") {
		t.Fatalf("x86.ror remained opaque:\n%s\n%s", ssair, src)
	}
	// Constant ror(0x12345678, 8) == 0x78123456.
	if !strings.Contains(ssair, "2014458966") && !strings.Contains(src, "78123456") {
		t.Fatalf("constant x86.ror did not fold to 0x78123456:\n%s\n%s", ssair, src)
	}
}

func TestLowerX86DivAndIdivSoundness(t *testing.T) {
	irText := x86Header + `function div_ok @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i32 = constant 0x0
  0x1001  v2:i32 = read_register %eax
  0x1002  v3:i32 = read_register %ecx
  0x1003  v4:i32 = intrinsic @x86.div.rem, v1, v2, v3
  0x1004  return v4
function idiv_cdq @ 0x2000
block b1 @ 0x2000
  0x2000  v1:i32 = read_register %eax
  0x2001  v2:i32 = constant 0x1f
  0x2002  v3:i32 = ashr v1, v2
  0x2003  write_register %edx, v3
  0x2004  v4:i32 = read_register %edx
  0x2005  v5:i32 = read_register %eax
  0x2006  v6:i32 = read_register %ecx
  0x2007  v7:i32 = intrinsic @x86.idiv.rem, v4, v5, v6
  0x2008  return v7
function div_unknown_high @ 0x3000
block b1 @ 0x3000
  0x3000  v1:i32 = read_register %edx
  0x3001  v2:i32 = read_register %eax
  0x3002  v3:i32 = read_register %ecx
  0x3003  v4:i32 = intrinsic @x86.div.quot, v1, v2, v3
  0x3004  return v4`
	ssair, src, _ := convertAndRender(t, irText)
	if strings.Contains(ssair, "x86.div.rem") {
		t.Fatalf("zero-high x86.div.rem stayed opaque:\n%s", ssair)
	}
	if strings.Contains(ssair, "x86.idiv.rem") {
		t.Fatalf("CDQ x86.idiv.rem stayed opaque:\n%s", ssair)
	}
	if !strings.Contains(src, "%") {
		t.Fatalf("div/idiv remainder did not render '%%':\n%s", src)
	}
	// Unknown high must remain opaque for soundness.
	if !strings.Contains(ssair, "x86.div.quot") {
		t.Fatalf("div with unknown high word was unsoundly lowered:\n%s", ssair)
	}
}

func TestLowerARM64BitfieldAndRotate(t *testing.T) {
	irText := arm64Header + `function bf_test @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i32 = read_register %w0
  0x1001  v2:i8 = constant 0x8
  0x1002  v3:i8 = constant 0x8
  0x1003  v4:i32 = intrinsic @arm64.ubfx, v1, v2, v3
  0x1004  v5:i32 = intrinsic @arm64.ubfiz, v4, v2, v3
  0x1005  v6:i32 = intrinsic @arm64.sbfx, v1, v2, v3
  0x1006  v7:i32 = intrinsic @arm64.sbfiz, v6, v2, v3
  0x1007  v8:i32 = constant 0x3
  0x1008  v9:i32 = intrinsic @arm64.ror, v5, v8
  0x1009  v10:i32 = add v7, v9
  0x100a  return v10`
	ssair, src, _ := convertAndRender(t, irText)
	for _, op := range []string{"arm64.ubfx", "arm64.ubfiz", "arm64.sbfx", "arm64.sbfiz", "arm64.ror"} {
		if strings.Contains(ssair, op) || strings.Contains(src, op) {
			t.Fatalf("%s remained opaque:\n%s\n%s", op, ssair, src)
		}
	}
}

func TestIndexedStackStoreNotElidedAndSingleBlockSelfLoop(t *testing.T) {
	irText := x86Header + `function indexed_loop @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = constant 0x0
  0x1001  write_register %rcx, v1
  0x1002  jump -> b2
block b2 @ 0x1010
  0x1010  v2:i64 = read_register %rcx
  0x1011  v3:i64 = read_register %rsp
  0x1012  v4:i64 = add v3, v2
  0x1013  v5:i64 = constant 0x18
  0x1014  v6:i64 = add v4, v5
  0x1015  store v6, v2
  0x1016  v7:i64 = constant 0x1
  0x1017  v8:i64 = add v2, v7
  0x1018  write_register %rcx, v8
  0x1019  v9:i64 = constant 0x100
  0x101a  v10:i1 = s_lt v8, v9
  0x101b  branch v10 -> b2, b3
block b3 @ 0x1030
  0x1030  v11:i64 = read_register %rcx
  0x1031  return v11`
	ssair, src, prog := convertAndRender(t, irText)
	stores := 0
	for _, op := range prog.MemFacts().AllOps() {
		if op != nil && op.OpKind == int64(ssadb.MemOpStore) {
			stores++
		}
	}
	if stores == 0 {
		t.Fatalf("indexed stack store was elided:\n%s", ssair)
	}
	if !strings.Contains(src, "while (") {
		t.Fatalf("single-block self-loop lost while:\n%s", src)
	}
}

const ppc64Header = `target: linux/ppc64 (64-bit, big-endian)
frame: sp=r1 fp=r31 flags=cr saved=r31 growth=-1
registers: naming=plain width=64 flags=cr flags_width=32 args=r3,r4,r5,r6,r7,r8 return=r3
`

func TestLowerPPCRotateIntrinsics(t *testing.T) {
	irText := ppc64Header + `function rot_test @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %r4
  0x1001  v2:i8 = constant 0x3
  0x1002  v3:i8 = constant 0x3c
  0x1003  v4:i64 = intrinsic @ppc.rldicr, v1, v2, v3
  0x1004  v5:i8 = constant 0x4
  0x1005  v6:i8 = constant 0x3b
  0x1006  v7:i64 = intrinsic @ppc.rldic, v1, v5, v6
  0x1007  v8:i64 = add v4, v7
  0x1008  return v8`
	ssair, src, _ := convertAndRender(t, irText)
	for _, opaque := range []string{"ppc.rldicr", "ppc.rldic"} {
		if strings.Contains(ssair, opaque) || strings.Contains(src, opaque) {
			t.Fatalf("%s remained opaque:\n%s\n%s", opaque, ssair, src)
		}
	}
	// rldicr(v, 3, 60) is v << 3; rldic(v, 4, 59) is (v << 4) & 0x...fff0.
	if !strings.Contains(src, "0x3") {
		t.Fatalf("rotate constants are missing:\n%s", src)
	}
}

// TestSIMDStoreRecordsMemoryOp checks that a 16-byte SIMD move to memory is a
// store, not an opaque intrinsic: the layout needs the written byte ranges.
func TestSIMDStoreRecordsMemoryOp(t *testing.T) {
	irText := x86Header + `function _ZN5PanelC1Ev @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i64 = constant 0x10
  0x1002  v3:ptr64 = add v1, v2
  0x1003  v4:i128 = read_register %xmm0
  0x1004  intrinsic @x86.movups, v3, %xmm0
`
	_, _, program := convertAndRender(t, irText)
	widths := make(map[int64]int)
	for _, op := range program.MemFacts().AllOps() {
		if op == nil || ssadb.MemOpKind(op.OpKind) != ssadb.MemOpStore {
			continue
		}
		widths[op.ByteWidth]++
	}
	if widths[8] != 2 {
		t.Fatalf("SIMD store recorded widths %v, want two 8-byte stores", widths)
	}
}

func TestLowerByteSwapIntrinsics(t *testing.T) {
	irText := x86Header + `function bswap_test @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i32 = read_register %edi
  0x1001  v2:i32 = intrinsic @x86.bswap, v1
  0x1002  v3:i64 = read_register %rsi
  0x1003  v4:i64 = intrinsic @x86.bswap, v3
  0x1004  v5:i32 = constant 0x12345678
  0x1005  v6:i32 = intrinsic @x86.bswap, v5
  0x1006  v7:i64 = zext v2
  0x1007  v8:i64 = add v7, v4
  0x1008  v9:i64 = zext v6
  0x1009  v10:i64 = add v8, v9
  0x100a  return v10`
	ssair, src, _ := convertAndRender(t, irText)
	if strings.Contains(ssair, "x86.bswap") || strings.Contains(src, "x86.bswap") {
		t.Fatalf("x86.bswap remained opaque:\n%s\n%s", ssair, src)
	}
	// Constant bswap32(0x12345678) == 0x78563412 (2018915346).
	if !strings.Contains(ssair, "2018915346") && !strings.Contains(src, "78563412") {
		t.Fatalf("constant x86.bswap did not fold to 0x78563412:\n%s\n%s", ssair, src)
	}

	armText := arm64Header + `function rev_test @ 0x2000
block b1 @ 0x2000
  0x2000  v1:i64 = read_register %x0
  0x2001  v2:i64 = intrinsic @arm64.rev, v1
  0x2002  v3:i32 = read_register %w1
  0x2003  v4:i32 = intrinsic @arm64.rev32, v3
  0x2004  v5:i32 = intrinsic @arm64.rev16, v4
  0x2005  v6:i64 = zext v5
  0x2006  v7:i64 = add v2, v6
  0x2007  return v7`
	armSSA, armSrc, _ := convertAndRender(t, armText)
	for _, op := range []string{"arm64.rev", "arm64.rev32", "arm64.rev16"} {
		if strings.Contains(armSSA, op) || strings.Contains(armSrc, op) {
			t.Fatalf("%s remained opaque:\n%s\n%s", op, armSSA, armSrc)
		}
	}
}

func TestCaptureArgumentsKnownArityFallback(t *testing.T) {
	// Entry parameter rdi is forwarded directly to strlen without any local
	// write to rdi in the caller. captureArguments must still capture rdi.
	irText := x86Header + `function pass_to_strlen @ 0x1000
block b1 @ 0x1000
  0x1000  call @strlen
  0x1005  v1:i64 = read_register %rax
  0x1006  return v1`
	_, src, _ := convertAndRender(t, irText)
	if !strings.Contains(src, "strlen(arg0)") && !strings.Contains(src, "strlen(p0)") {
		t.Fatalf("expected strlen call to forward entry argument arg0/p0, got:\n%s", src)
	}
}

func TestLowerWideMulIntrinsicsAndConstFold(t *testing.T) {
	// Verify x86.mul.hi, x86.imul.hi, arm64.umulh, arm64.smulh, riscv.mulhu/mulh
	// lower into overflow-free arithmetic (no opaque intrinsics left) and fold constants.
	x86Text := x86Header + `function wide_mul_x86 @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:i64 = intrinsic @x86.mul.hi, v1, v2
  0x1003  v4:i64 = intrinsic @x86.imul.hi, v1, v2
  0x1004  v5:i64 = constant 0x100000000
  0x1005  v6:i64 = constant 0x300000000
  0x1006  v7:i64 = intrinsic @x86.mul.hi, v5, v6
  0x1007  v8:i64 = add v3, v4
  0x1008  v9:i64 = add v8, v7
  0x1009  return v9`
	ssair, src, _ := convertAndRender(t, x86Text)
	for _, op := range []string{"x86.mul.hi", "x86.imul.hi"} {
		if strings.Contains(ssair, op) || strings.Contains(src, op) {
			t.Fatalf("%s remained opaque:\n%s\n%s", op, ssair, src)
		}
	}
	// Constant hi64(0x100000000 * 0x300000000) == 3.
	if !strings.Contains(src, "0x3") && !strings.Contains(src, "+ 3") && !strings.Contains(ssair, "const(3)") {
		t.Fatalf("constant x86.mul.hi did not fold to 3:\n%s\n%s", ssair, src)
	}

	armText := arm64Header + `function wide_mul_arm64 @ 0x2000
block b1 @ 0x2000
  0x2000  v1:i64 = read_register %x0
  0x2001  v2:i64 = read_register %x1
  0x2002  v3:i64 = intrinsic @arm64.umulh, v1, v2
  0x2003  v4:i64 = intrinsic @arm64.smulh, v1, v2
  0x2004  v5:i64 = add v3, v4
  0x2005  return v5`
	armSSA, armSrc, _ := convertAndRender(t, armText)
	for _, op := range []string{"arm64.umulh", "arm64.smulh"} {
		if strings.Contains(armSSA, op) || strings.Contains(armSrc, op) {
			t.Fatalf("%s remained opaque:\n%s\n%s", op, armSSA, armSrc)
		}
	}

	rvText := `target: linux/riscv64 (64-bit, little-endian)
frame: sp=x2 fp=x8 link=x1 saved=x8,x9 growth=-1
registers: naming=plain width=64 args=x10,x11,x12,x13 return=x10
function wide_mul_rv @ 0x3000
block b1 @ 0x3000
  0x3000  v1:i64 = read_register %x10
  0x3001  v2:i64 = read_register %x11
  0x3002  v3:i64 = intrinsic @riscv.mulhu, v1, v2
  0x3003  v4:i64 = intrinsic @riscv.mulh, v1, v2
  0x3004  v5:i64 = add v3, v4
  0x3005  return v5`
	rvSSA, rvSrc, _ := convertAndRender(t, rvText)
	for _, op := range []string{"riscv.mulhu", "riscv.mulh"} {
		if strings.Contains(rvSSA, op) || strings.Contains(rvSrc, op) {
			t.Fatalf("%s remained opaque:\n%s\n%s", op, rvSSA, rvSrc)
		}
	}
}

func TestLowerX86IdivConstantNonNegativeDividend(t *testing.T) {
	// Compiler idiom from ffmpeg.dll::av_samples_get_buffer_size:
	//   mov eax, 0x7fffffff; xor edx, edx; idiv ecx
	irText := x86Header + `function idiv_const_pos @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i32 = constant 0x0
  0x1001  v2:i32 = constant 0x7fffffff
  0x1002  v3:i32 = read_register %ecx
  0x1003  v4:i32 = intrinsic @x86.idiv.quot, v1, v2, v3
  0x1004  return v4`
	ssair, src, _ := convertAndRender(t, irText)
	if strings.Contains(ssair, "x86.idiv.quot") || strings.Contains(src, "x86.idiv.quot") {
		t.Fatalf("constant non-negative x86.idiv.quot stayed opaque:\n%s\n%s", ssair, src)
	}
	if !strings.Contains(src, "/") {
		t.Fatalf("expected division operator in C output:\n%s", src)
	}
}
