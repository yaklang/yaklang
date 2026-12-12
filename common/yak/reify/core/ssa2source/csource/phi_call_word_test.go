package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

const wordCallPhiIR = `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  branch v1 -> b2, b3
block b2 @ 0x1002
  0x1002  v2:i64 = call @lookup, v1 [call]
  0x1003  write_register %rax, v2
  0x1004  jump -> b4
block b3 @ 0x1005
  0x1005  v3:ptr64 = call @fallback, v1 [call]
  0x1006  write_register %rax, v3
  0x1007  jump -> b4
block b4 @ 0x1008
  0x1008  v4:i64 = read_register %rax
  0x1009  v5:i64 = call @use, v4 [call]
  0x100a  return v5`

func TestWordCallFeedsIntegerPhi(t *testing.T) {
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function probe @ 0x1000
` + wordCallPhiIR)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range ir.Functions[0].Blocks {
		for i := range b.Instructions {
			ins := &b.Instructions[i]
			ins.ID, ins.Size, ins.Bytes = core.InstructionID(ins.Address), 1, []byte{0}
		}
	}
	ctx := context.Background()
	r, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Program.Cache.CloseWithoutSave()
	got, err := RenderSSAWithOptions(ctx, r.Program, &core.Artifact{Format: core.FormatELF}, r.Machine, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range got.SourceMap {
		if strings.Contains(line.Text, " = fallback(p0);") {
			if len(line.Instructions) != 2 || line.Instructions[0].Address != 0x1005 || line.Instructions[1].Address != 0x1007 {
				t.Fatalf("call and edge origins: %+v", line)
			}
			return
		}
	}
	t.Fatalf("expected direct assignment of the word call:\n%s", got.Text)
}

func TestWordCallKeepsPointerUse(t *testing.T) {
	for _, ir := range []string{
		strings.Replace(wordCallPhiIR, "0x1006  write_register", "0x1005  store v3, v1 [write_memory]\n  0x1006  write_register", 1),
		strings.Replace(wordCallPhiIR, "@fallback", "@malloc", 1),
	} {
		got := renderControlFlow(t, ir)
		if !strings.Contains(got, "(uint64_t)(") {
			t.Fatalf("missing pointer conversion:\n%s", got)
		}
	}
}
