package ssa2source_test

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
)

func renderBranch(t *testing.T, blocks string) string {
	t.Helper()
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp flags=rflags saved=rbp,rbx,r12,r13,r14,r15 growth=-1
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function probe @ 0x1000
block b1 @ 0x1000
` + blocks)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	r, err := lowir2ssa.Convert(ctx, ir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Program.Cache.CloseWithoutSave()
	src, err := ssa2source.RenderText(ctx, r.Program)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func TestLoopConditionFeedsBackEdgeAndReturn(t *testing.T) {
	src := renderBranch(t, `  0x1000  v1:i64 = read_register %rdi
  0x1001  write_register %r12, v1
  0x1002  jump -> b2
block b2 @ 0x1010
  0x1010  v2:i64 = read_register %rdx
  0x1011  call @consume, v2 [call]
  0x1014  v4:i64 = read_register %r12
  0x1015  v5:i64 = constant 0x1
  0x1016  v6:i64 = sub v4, v5
  0x1017  write_register %r12, v6
  0x1018  branch v6 -> b2, b3
block b3 @ 0x1020
  0x1020  return v6`)
	_, ret, ok := strings.Cut(src, "return ")
	name, _, _ := strings.Cut(ret, ";")
	if !ok || !strings.Contains(src, name+" = ") || !strings.Contains(src, " = "+name+";") ||
		strings.Count(src, "- 0x1") != 1 || !strings.Contains(src, "arg2") {
		t.Fatalf("loop input or shared condition lost:\n%s", src)
	}
}

func TestStreamCallConditionRunsOnce(t *testing.T) {
	src := renderBranch(t, `  0x1000  v1:i64 = call @check [call]
  0x1001  branch v1 -> b2, b3
block b2 @ 0x1002
  0x1002  return v1
block b3 @ 0x1003
  0x1003  v2:i64 = constant 0x0
  0x1004  return v2`)
	if strings.Count(src, "check(") != 1 {
		t.Fatalf("branch must evaluate its call once:\n%s", src)
	}
}
