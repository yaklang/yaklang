package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func TestIntegerDivisionIntoPointerSlot(t *testing.T) {
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function divide @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = constant 0x0
  0x1001  v2:i64 = constant 0x80
  0x1002  v3:i64 = read_register %rdi
  0x1003  v4:ptr64 = intrinsic @x86.div.quot, v1, v2, v3
  0x1003  v5:i64 = intrinsic @x86.div.rem, v1, v2, v3
  0x1004  return v4`)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	src, err := RenderSSA(ctx, result.Program, &core.Artifact{}, result.Machine)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(src, "(void *)((0x80ULL / ") || !strings.Contains(src, "0x80ULL % ") {
		t.Fatalf("expected pointer conversion of quotient and C remainder operator:\n%s", src)
	}
}
