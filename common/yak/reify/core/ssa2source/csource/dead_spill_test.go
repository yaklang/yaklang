package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func TestDeadFrameConstantStoreIsRemoved(t *testing.T) {
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp flags=rflags saved=rbp,r12 growth=-1
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rsp
  0x1000  write_register %rbp, v1
  0x1001  jump -> b2
block b2 @ 0x1002
  0x1002  v2:i64 = read_register %rbp
  0x1002  v3:i64 = constant 0x10
  0x1002  v4:ptr64 = sub v2, v3
  0x1003  v5:i64 = read_register %rsi
  0x1004  store v4, v5 [write_memory]
  0x1005  call @opaque [call]
  0x1007  v7:i64 = read_register %rdi
  0x1008  return v7`)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel(), lowir2ssa.WithLowIRPasses(pass.DefaultNames()...))
	if err != nil {
		t.Fatal(err)
	}
	text, err := RenderSSA(ctx, result.Program, &core.Artifact{Format: core.FormatELF}, result.Machine)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "__reify_store_u64") || strings.Contains(text, "frame_data.u64") {
		t.Fatalf("dead frame store survived:\n%s", text)
	}
}
