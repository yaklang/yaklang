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
	ir, err := lowirtext.Parse("target: linux/amd64 (64-bit, little-endian)\nregisters: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax\nfunction probe @ 0x1000\n" + blocks)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// Preserve the fixture edges, especially shared return blocks.
	result, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel(), lowir2ssa.WithLowIRPasses("reverse-postorder"))
	if err != nil {
		t.Fatal(err)
	}
	text, err := RenderSSA(ctx, result.Program, &core.Artifact{Format: core.FormatELF}, result.Machine)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestStructuredSelfLoop(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi [read_register]
  0x1001  jump -> b2
block b2 @ 0x1002
  0x1002  branch v1 -> b2, b3
block b3 @ 0x1003
  0x1003  return v1
`)
	if strings.Count(text, "while (1)") != 1 || strings.Contains(text, "goto ") || !strings.Contains(text, "return ") {
		t.Fatalf("expected a single loop with a return:\n%s", text)
	}
}

func TestStructuredLoopWithTwoLatches(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi [read_register]
  0x1001  v2:i64 = read_register %rsi [read_register]
  0x1002  jump -> b2
block b2 @ 0x1003
  0x1003  branch v1 -> b3, b5
block b3 @ 0x1004
  0x1004  branch v2 -> b2, b4
block b4 @ 0x1005
  0x1005  return v1
block b5 @ 0x1006
  0x1006  branch v2 -> b4, b2
`)
	if strings.Count(text, "while (1)") != 1 || strings.Contains(text, "goto ") || !strings.Contains(text, "return ") {
		t.Fatalf("both latches must stay inside the same loop:\n%s", text)
	}
	// Either an early continue or disjoint arms prevent fallthrough.
	if !strings.Contains(text, "continue;") && !strings.Contains(text, "} else {") {
		t.Fatalf("early latch fell through into the other arm:\n%s", text)
	}
}
