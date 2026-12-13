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
