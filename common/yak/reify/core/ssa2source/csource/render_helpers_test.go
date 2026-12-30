package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func renderControlFlow(t *testing.T, blocks string) string {
	t.Helper()
	return renderControlFlowIn(t, &core.Artifact{Format: core.FormatELF}, blocks)
}

func renderControlFlowIn(t *testing.T, artifact *core.Artifact, blocks string) string {
	t.Helper()
	ir, err := lowirtext.Parse("target: linux/amd64 (64-bit, little-endian)\nregisters: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax\nfunction probe @ 0x1000\n" + blocks)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	text, err := RenderSSA(ctx, result.Program, artifact, result.Machine)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func renderCallOrder(t *testing.T, insts string) string {
	t.Helper()
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = call @produce [call]
` + insts)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	text, err := RenderSSA(ctx, result.Program, &core.Artifact{Format: core.FormatELF}, result.Machine)
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(text, "{\n")
	return body
}
