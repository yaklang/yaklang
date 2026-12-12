package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/pass"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestSSASizeType(t *testing.T) {
	for _, width := range []int64{2, 4, 8} {
		e := &ssaEmitter{p: &platform{pointerSize: width}}
		got := e.cType(ssa.NewBasicType(ssa.NumberTypeKind, "size_t"))
		if !sameCType(got, unsignedType(width)) || got.Size != width || CTypeName(got) != "size_t" {
			t.Errorf("pointer size %d, size_t = %+v", width, got)
		}
	}
}

func renderSizeCall(t *testing.T, source string) string {
	t.Helper()
	ir, err := lowirtext.Parse(source)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	pass.ApplyDefault(result.Program, nil)
	text, err := RenderSSA(ctx, result.Program, &core.Artifact{Target: ir.Target, Format: core.FormatELF}, result.Machine)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestSSASizeTypeCallResult(t *testing.T) {
	text := renderSizeCall(t, `target: linux/amd64 (64-bit, little-endian)
registers: naming=x86 width=64 args=rdi return=rax
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = call @strlen, v1 [call]
  0x1002  call @observe [call]
  0x1003  return v2`)
	if !strings.Contains(text, "#include <stddef.h>") || !strings.Contains(text, "size_t v") || !strings.Contains(text, " = strlen(") {
		t.Fatalf("expected strlen result stored in a size_t without a redundant cast:\n%s", text)
	}
}

func TestSSASizeTypeDoesNotNarrowStrtoull(t *testing.T) {
	text := renderSizeCall(t, `target: linux/arm (32-bit, little-endian)
registers: naming=plain width=32 args=r0,r1,r2,r3 return=r0
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i32 = read_register %r0
  0x1001  v2:i32 = constant 0x0
  0x1002  v3:i32 = constant 0xa
  0x1003  v4:i64 = call @strtoull, v1, v2, v3 [call]
  0x1004  return v4`)
	if !strings.Contains(text, "uint64_t reify_probe(") {
		t.Fatalf("strtoull must preserve all 64 result bits on a 32-bit target:\n%s", text)
	}
}
