package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func TestCallPreservesInlineLoadOrigin(t *testing.T) {
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx return=rax
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1000  v2:i64 = constant 0x8
  0x1000  v3:ptr64 = add v1, v2
  0x1001  v4:ptr64 = load v3 [read_memory]
  0x1002  call @free, v4 [call]
  0x1003  return`)
	if err != nil {
		t.Fatal(err)
	}
	inst := ir.Functions[0].Blocks[0].Instructions
	for i := range inst {
		ins := &inst[i]
		ins.ID, ins.Size, ins.Bytes = core.InstructionID(ins.Address), 1, []byte{0}
	}
	ctx := context.Background()
	r, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Program.Cache.CloseWithoutSave()
	result, err := RenderSSAWithOptions(ctx, r.Program, &core.Artifact{Format: core.FormatELF}, r.Machine, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range result.SourceMap {
		if strings.Contains(line.Text, "free((*") {
			ids := map[uint64]bool{}
			for _, ins := range line.Instructions {
				ids[ins.Address] = true
			}
			if ids[0x1000] || !ids[0x1001] || !ids[0x1002] {
				t.Fatalf("expected load and call origins: %+v", line)
			}
			return
		}
	}
	t.Fatalf("expected direct free call:\n%s", result.Text)
}
