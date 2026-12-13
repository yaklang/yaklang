package lowir2ssa_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/csource"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/amd64"
)

func TestScalarSSEFPDecompileToC(t *testing.T) {
	// Win64 clamp_f32(float x, float lo, float hi) using branchless SSE2.
	code := []byte{
		0xf3, 0x0f, 0x5d, 0xd0, // minss xmm2, xmm0
		0xf3, 0x0f, 0xc2, 0xc1, 0x01, // cmpss xmm0, xmm1, 1
		0x0f, 0x28, 0xd8, // movaps xmm3, xmm0
		0x0f, 0x55, 0xda, // andnps xmm3, xmm2
		0x0f, 0x54, 0xc1, // andps xmm0, xmm1
		0x0f, 0x56, 0xc3, // orps xmm0, xmm3
		0xc3, // ret
	}
	reader, err := core.NewByteReader("clamp_f32", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := (amd64.Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("amd64.Parse failed: %v", err)
	}
	parsed.IR.Functions[0].Name = "clamp_f32"
	res, err := lowir2ssa.Convert(context.Background(), parsed.IR, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("lowir2ssa.Convert failed: %v", err)
	}
	src, err := csource.RenderSSA(context.Background(), res.Program, nil, res.Machine)
	if err != nil {
		t.Fatalf("csource.RenderSSA failed: %v", err)
	}
	if !strings.Contains(src, "static float reify_clamp_f32(float p0, float p1, float p2)") {
		t.Fatalf("expected float signature with 3 float params, got:\n%s", src)
	}
	if strings.Contains(src, "__reify_fp_") {
		t.Fatalf("internal __reify_fp_* helper leaked into C source:\n%s", src)
	}
	if !strings.Contains(src, "?") || !strings.Contains(src, "<") {
		t.Fatalf("expected inlined min/select ternary expressions, got:\n%s", src)
	}
}

func TestDeadPartialWriteDoesNotFabricateParam(t *testing.T) {
	// Win64 function using `mov dl, 1` as a local byte flag, never reading upper rdx:
	//   mov dl, 1; movzx eax, dl; add rax, rcx; ret
	code := []byte{
		0xb2, 0x01, // mov dl, 1
		0x0f, 0xb6, 0xc2, // movzx eax, dl
		0x48, 0x01, 0xc8, // add rax, rcx
		0xc3, // ret
	}
	reader, err := core.NewByteReader("inc_one", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := (amd64.Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001200,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("amd64.Parse failed: %v", err)
	}
	parsed.IR.Functions[0].Name = "inc_one"
	res, err := lowir2ssa.Convert(context.Background(), parsed.IR, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("lowir2ssa.Convert failed: %v", err)
	}
	src, err := csource.RenderSSA(context.Background(), res.Program, nil, res.Machine)
	if err != nil {
		t.Fatalf("csource.RenderSSA failed: %v", err)
	}
	if !strings.Contains(src, "reify_inc_one(uint64_t p0)") {
		t.Fatalf("expected 1-param signature reify_inc_one(uint64_t p0), got:\n%s", src)
	}
}

func TestX86ConstantPoolFloatAndXorpdDecompileToC(t *testing.T) {
	// Win64 negate_and_half(double x):
	//   movapd xmm1, xmm0
	//   xorpd  xmm1, [rip+0x100]   ; sign-bit mask 0x8000000000000000 (-0.0)
	//   mulsd  xmm1, [rip+0x110]   ; 0.5 (0x3fe0000000000000)
	//   movapd xmm0, xmm1
	//   ret
	code := []byte{
		0x66, 0x0f, 0x28, 0xc8, // movapd xmm1, xmm0       @ 0x140001000 (len 4)
		0x66, 0x0f, 0x57, 0x0d, 0xf4, 0x0f, 0x00, 0x00, // xorpd xmm1, [rip+0xff4] -> 0x140002000 (len 8)
		0xf2, 0x0f, 0x59, 0x0d, 0xfc, 0x0f, 0x00, 0x00, // mulsd xmm1, [rip+0xffc] -> 0x140002010 (len 8)
		0x66, 0x0f, 0x28, 0xc1, // movapd xmm0, xmm1
		0xc3, // ret
	}
	reader, err := core.NewByteReader("neg_half", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := (amd64.Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("amd64.Parse failed: %v", err)
	}
	parsed.IR.Functions[0].Name = "neg_half"
	consts := map[uint64]uint64{
		0x140002000: 0x8000000000000000,
		0x140002010: 0x3fe0000000000000, // 0.5
	}
	res, err := lowir2ssa.Convert(
		context.Background(),
		parsed.IR,
		lowir2ssa.WithMachineModel(),
		lowir2ssa.WithPointerReader(func(addr uint64, size uint16) (uint64, bool) {
			v, ok := consts[addr]
			return v, ok
		}),
	)
	if err != nil {
		t.Fatalf("lowir2ssa.Convert failed: %v", err)
	}
	src, err := csource.RenderSSA(context.Background(), res.Program, nil, res.Machine)
	if err != nil {
		t.Fatalf("csource.RenderSSA failed: %v", err)
	}
	if strings.Contains(src, "0x3fe0000000000000") {
		t.Fatalf("double constant 0.5 rendered as raw IEEE-754 integer bits:\n%s", src)
	}
	if !strings.Contains(src, "0.5") {
		t.Fatalf("expected double literal 0.5 in C source:\n%s", src)
	}
	if !strings.Contains(src, "0x8000000000000000ULL") || !strings.Contains(src, "^") {
		t.Fatalf("expected exact IEEE-754 sign-bit xor mask in C source:\n%s", src)
	}
}

func TestX86Test32BitSignedConditionPreservesWidth(t *testing.T) {
	// Win64: int is_neg(int32_t x):
	//   test ecx, ecx
	//   js   neg
	//   xor  eax, eax
	//   ret
	// neg:
	//   mov  eax, 1
	//   ret
	code := []byte{
		0x85, 0xc9, // test ecx, ecx
		0x78, 0x03, // js +3 -> offset 7
		0x31, 0xc0, // xor eax, eax
		0xc3,                         // ret
		0xb8, 0x01, 0x00, 0x00, 0x00, // mov eax, 1
		0xc3, // ret
	}
	reader, err := core.NewByteReader("is_neg32", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := (amd64.Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("amd64.Parse failed: %v", err)
	}
	parsed.IR.Functions[0].Name = "is_neg32"
	res, err := lowir2ssa.Convert(context.Background(), parsed.IR, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("lowir2ssa.Convert failed: %v", err)
	}
	src, err := csource.RenderSSA(context.Background(), res.Program, nil, res.Machine)
	if err != nil {
		t.Fatalf("csource.RenderSSA failed: %v", err)
	}
	if !strings.Contains(src, "int32_t") {
		t.Fatalf("32-bit `test ecx, ecx; js` widened to 64-bit signed comparison (always false for u32):\n%s", src)
	}
}

func TestX86BitTestFlagCondition(t *testing.T) {
	// Win64: int bit_is_set(uint32_t mask, uint32_t bit):
	//   bt  ecx, edx
	//   jb  yes
	//   xor eax, eax
	//   ret
	// yes:
	//   mov eax, 1
	//   ret
	code := []byte{
		0x0f, 0xa3, 0xd1, // bt ecx, edx
		0x72, 0x03, // jb +3
		0x31, 0xc0, // xor eax, eax
		0xc3,                         // ret
		0xb8, 0x01, 0x00, 0x00, 0x00, // mov eax, 1
		0xc3, // ret
	}
	reader, err := core.NewByteReader("bit_is_set", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := (amd64.Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001100,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("amd64.Parse failed: %v", err)
	}
	parsed.IR.Functions[0].Name = "bit_is_set"
	res, err := lowir2ssa.Convert(context.Background(), parsed.IR, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("lowir2ssa.Convert failed: %v", err)
	}
	src, err := csource.RenderSSA(context.Background(), res.Program, nil, res.Machine)
	if err != nil {
		t.Fatalf("csource.RenderSSA failed: %v", err)
	}
	if strings.Contains(src, "flags") || strings.Contains(src, "x86.bt") {
		t.Fatalf("bt carry check left opaque flags in C output:\n%s", src)
	}
	if !strings.Contains(src, ">>") || (!strings.Contains(src, "& 1") && !strings.Contains(src, "0x1ULL")) {
		t.Fatalf("expected lowered bit-test shift-and-mask expression, got:\n%s", src)
	}
}

func TestX86MovqGprXmmBitcastNegationAndIntMovdNoFalseFP(t *testing.T) {
	// Clang -O0 double negation via movq rax, xmm0; btc/xor rax, sign; movq xmm0, rax; ret.
	code := []byte{
		0x66, 0x48, 0x0f, 0x7e, 0xc0, // movq rax, xmm0
		0x48, 0xb9, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x80, // movabs rcx, 0x8000000000000000
		0x48, 0x31, 0xc8, // xor rax, rcx
		0x66, 0x48, 0x0f, 0x6e, 0xc0, // movq xmm0, rax
		0xc3, // ret
	}
	reader, err := core.NewByteReader("neg_f64_movq", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := (amd64.Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001200,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("amd64.Parse failed: %v", err)
	}
	parsed.IR.Functions[0].Name = "neg_f64_movq"
	res, err := lowir2ssa.Convert(context.Background(), parsed.IR, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("lowir2ssa.Convert failed: %v", err)
	}
	src, err := csource.RenderSSA(context.Background(), res.Program, nil, res.Machine)
	if err != nil {
		t.Fatalf("csource.RenderSSA failed: %v", err)
	}
	if strings.Contains(src, "__reify_fp_to_bits") || strings.Contains(src, "__reify_fp_from_bits") {
		t.Fatalf("internal __reify_fp_to/from_bits leaked into C source:\n%s", src)
	}
	if !strings.Contains(src, "union { double d; uint64_t u; }") {
		t.Fatalf("expected IEEE-754 union bitcast in C source:\n%s", src)
	}

	// Integer function using `movd xmm2, edx` must NOT fabricate a double parameter.
	intCode := []byte{
		0x66, 0x0f, 0x6e, 0xd2, // movd xmm2, edx
		0x66, 0x0f, 0x7e, 0xd0, // movd eax, xmm2
		0x01, 0xc8, // add eax, ecx
		0xc3, // ret
	}
	intReader, err := core.NewByteReader("int_movd", bytes.NewReader(intCode), int64(len(intCode)))
	if err != nil {
		t.Fatal(err)
	}
	intParsed, err := (amd64.Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001300,
		Reader:  intReader,
	})
	if err != nil {
		t.Fatalf("amd64.Parse failed: %v", err)
	}
	intParsed.IR.Functions[0].Name = "int_movd"
	intRes, err := lowir2ssa.Convert(context.Background(), intParsed.IR, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("lowir2ssa.Convert failed: %v", err)
	}
	intSrc, err := csource.RenderSSA(context.Background(), intRes.Program, nil, intRes.Machine)
	if err != nil {
		t.Fatalf("csource.RenderSSA failed: %v", err)
	}
	if strings.Contains(intSrc, "double p") || strings.Contains(intSrc, "float p") {
		t.Fatalf("integer movd falsely triggered float parameter signature:\n%s", intSrc)
	}
}

func TestWin64StackArgumentRecoveryAndSiblingLoopIsolation(t *testing.T) {
	// Win64 5-argument sum: p0..p3 in rcx,rdx,r8,r9 + p4 at [rsp+0x28].
	//   mov eax, ecx
	//   add eax, edx
	//   add eax, r8d
	//   add eax, r9d
	//   add eax, [rsp+0x28]
	//   ret
	code := []byte{
		0x89, 0xc8, // mov eax, ecx
		0x01, 0xd0, // add eax, edx
		0x44, 0x01, 0xc0, // add eax, r8d
		0x44, 0x01, 0xc8, // add eax, r9d
		0x03, 0x44, 0x24, 0x28, // add eax, [rsp+0x28]
		0xc3, // ret
	}
	reader, err := core.NewByteReader("sum5", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := (amd64.Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001400,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("amd64.Parse failed: %v", err)
	}
	parsed.IR.Functions[0].Name = "sum5"
	res, err := lowir2ssa.Convert(context.Background(), parsed.IR, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("lowir2ssa.Convert failed: %v", err)
	}
	src, err := csource.RenderSSA(context.Background(), res.Program, nil, res.Machine)
	if err != nil {
		t.Fatalf("csource.RenderSSA failed: %v", err)
	}
	if !strings.Contains(src, "uint32_t p4)") || !strings.Contains(src, "+ p4)") {
		t.Fatalf("expected 5th Win64 stack argument p4 to be recovered and added, got:\n%s", src)
	}

	// Two sibling loops both updating eax must not leak loop1's backedge value
	// into loop2's phi backedge (fillLoopCarried outgoingRegisterValue isolation).
	//   xor eax, eax       ; acc = 0
	// loop1:
	//   add eax, 1
	//   dec ecx
	//   jne loop1
	// loop2:
	//   add eax, 2
	//   dec edx
	//   jne loop2
	//   ret
	loopCode := []byte{
		0x31, 0xc0, // xor eax, eax
		0x83, 0xc0, 0x01, // loop1: add eax, 1
		0xff, 0xc9, // dec ecx
		0x75, 0xf9, // jne loop1 (-7)
		0x83, 0xc0, 0x02, // loop2: add eax, 2
		0xff, 0xca, // dec edx
		0x75, 0xf9, // jne loop2 (-7)
		0xc3, // ret
	}
	loopReader, err := core.NewByteReader("two_loops", bytes.NewReader(loopCode), int64(len(loopCode)))
	if err != nil {
		t.Fatal(err)
	}
	loopParsed, err := (amd64.Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001500,
		Reader:  loopReader,
	})
	if err != nil {
		t.Fatalf("amd64.Parse failed: %v", err)
	}
	loopParsed.IR.Functions[0].Name = "two_loops"
	loopRes, err := lowir2ssa.Convert(context.Background(), loopParsed.IR, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("lowir2ssa.Convert failed: %v", err)
	}
	loopSrc, err := csource.RenderSSA(context.Background(), loopRes.Program, nil, loopRes.Machine)
	if err != nil {
		t.Fatalf("csource.RenderSSA failed: %v", err)
	}
	if (!strings.Contains(loopSrc, "+ 1") && !strings.Contains(loopSrc, "+ 0x1ULL")) ||
		(!strings.Contains(loopSrc, "+ 2") && !strings.Contains(loopSrc, "+ 0x2ULL")) {
		t.Fatalf("sibling loops lost independent increments (+ 1 / + 2):\n%s", loopSrc)
	}
}
