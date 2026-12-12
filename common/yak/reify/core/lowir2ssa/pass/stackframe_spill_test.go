package pass

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func TestStackOffsetStoreIsNotATeardown(t *testing.T) {
	for _, source := range []string{"rdi", "rbx"} {
		ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
function write_slot @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rsp
  0x1000  v2:i64 = constant 0x28
  0x1000  v3:i64 = sub v1, v2
  0x1000  write_register %rsp, v3
  0x1001  v4:i64 = read_register %rsp
  0x1001  v5:i64 = constant 0x10
  0x1001  v6:ptr64 = add v4, v5
  0x1001  v7:i64 = read_register %` + source + `
  0x1001  store v6, v7 [write_memory]
  0x1002  return
`)
		if err != nil {
			t.Fatal(err)
		}
		if n := RemoveStackFrame(&ir.Functions[0], core.ArchFacts{Frame: amd64Frame}); n != 0 {
			t.Fatalf("%s: removed %d instructions for an ordinary stack store", source, n)
		}
	}
}

func TestLinkRegisterSpillPreservesLiveStackAccess(t *testing.T) {
	const code = `target: linux/ppc64 (64-bit, big-endian)
function save_link @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %lr
  0x1000  write_register %r0, v1
  0x1004  v2:i64 = read_register %r1
  0x1004  v3:i64 = constant 0x20
  0x1004  v4:i64 = sub v2, v3
  0x1004  write_register %r1, v4
  0x1008  v5:i64 = read_register %r1
  0x1008  v6:i64 = constant 0x10
  0x1008  v7:ptr64 = add v5, v6
  0x1008  v8:i64 = read_register %r0
  0x1008  store v7, v8 [write_memory]
  0x100c  nop
  0x1010  v9:i64 = read_register %r1
  0x1010  v10:i64 = constant 0x10
  0x1010  v11:ptr64 = add v9, v10
  0x1010  v12:i64 = load v11 [read_memory]
  0x1010  write_register %r0, v12
  0x1014  v13:i64 = read_register %r0
  0x1014  write_register %lr, v13
  0x1018  return
`
	frame := core.FrameModel{StackPointer: "r1", ReturnAddress: "lr"}
	for _, tc := range []struct {
		name, text string
		keep       bool
	}{
		{"spill", code, false},
		{"other register", strings.Replace(code, "write_register %lr, v13", "write_register %r5, v13", 1), true},
		{"different load", strings.Replace(code, "write_register %r0, v12", "write_register %r0, v10", 1), true},
		{"different offset", strings.Replace(code, "v10:i64 = constant 0x10", "v10:i64 = constant 0x18", 1), true},
		{"other source", strings.Replace(code, "v8:i64 = read_register %r0", "v8:i64 = read_register %r4", 1), true},
		{"live slot", strings.Replace(code, "nop", "v14:ptr64 = read_register %r1\n  0x100c  v15:i64 = load v14 [read_memory]\n  0x100c  write_register %r3, v15", 1), true},
	} {
		ir, err := lowirtext.Parse(tc.text)
		if err != nil {
			t.Fatal(err)
		}
		fn := &ir.Functions[0]
		RemoveStackFrame(fn, core.ArchFacts{Frame: frame})
		kept := false
		for _, ins := range fn.Blocks[0].Instructions {
			if ins.Kind == core.OpWriteRegister && ins.Operands[0].Name == "r1" {
				kept = true
			}
		}
		if kept != tc.keep {
			t.Errorf("%s: kept stack allocation = %t", tc.name, kept)
		}
	}
}
