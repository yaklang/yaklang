package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func TestDivisionKeepsBothMachineOrigins(t *testing.T) {
	const text = `target: linux/amd64 (64-bit, little-endian)
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function divide @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = constant 0x0
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:i64 = read_register %rdi
  0x1003  v4:i64 = intrinsic @x86.div.quot, v1, v2, v3
  0x1003  v5:i64 = intrinsic @x86.div.rem, v1, v2, v3
  0x1006  return v4`
	ir, err := lowirtext.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	inst := ir.Functions[0].Blocks[0].Instructions
	for i := range inst {
		inst[i].ID, inst[i].Size, inst[i].Bytes = core.InstructionID(i+1), 2, []byte{0xf7, 0xf1}
	}
	ctx := context.Background()
	r, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Program.Cache.CloseWithoutSave()
	result, err := RenderSSAWithOptions(ctx, r.Program, &core.Artifact{}, r.Machine, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	paired := false
	for _, line := range result.SourceMap {
		if !strings.Contains(line.Text, " / ") {
			continue
		}
		seen := map[core.InstructionID]bool{}
		for _, loc := range line.Instructions {
			seen[loc.ID] = true
		}
		paired = paired || (seen[4] && seen[5])
	}
	if !paired || strings.Contains(result.Text, " % ") {
		t.Fatalf("expected both origins on one division: %+v", result.SourceMap)
	}
}
