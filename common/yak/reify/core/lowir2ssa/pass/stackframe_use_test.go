package pass

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func TestFramePointerBaseUsedInSuccessor(t *testing.T) {
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
function read_slot @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rsp
  0x1000  write_register %rbp, v1
  0x1001  jump -> b2
block b2 @ 0x1002
  0x1002  v2:i64 = read_register %rbp
  0x1002  v3:i64 = constant 0x8
  0x1002  v4:ptr64 = sub v2, v3
  0x1002  v5:i64 = load v4 [read_memory]
  0x1003  return v5
`)
	if err != nil {
		t.Fatal(err)
	}
	fn := ir.Functions[0]
	RemoveStackFrame(&fn, core.ArchFacts{Frame: amd64Frame})
	for _, ins := range fn.Blocks[0].Instructions {
		if ins.Kind == core.OpWriteRegister && ins.Operands[0].Name == "rbp" {
			return
		}
	}
	t.Fatal("frame pointer setup was removed despite a later load through that register")
}

func TestFramePointerBaseUsedAfterMixedPush(t *testing.T) {
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
function mixed_push @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rbp
  0x1000  v2:i64 = read_register %rdi
  0x1000  v3:i64 = read_register %rsp
  0x1000  v4:i64 = constant 0x8
  0x1000  v5:ptr64 = sub v3, v4
  0x1000  v6:ptr64 = sub v5, v4
  0x1000  write_register %rsp, v6
  0x1000  store v5, v1 [write_memory]
  0x1000  store v6, v2 [write_memory]
  0x1001  v7:i64 = read_register %rsp
  0x1001  write_register %rbp, v7
  0x1002  jump -> b2
block b2 @ 0x1003
  0x1003  v8:i64 = read_register %rbp
  0x1003  v9:i64 = load v8 [read_memory]
  0x1004  return v9
`)
	if err != nil {
		t.Fatal(err)
	}
	fn := ir.Functions[0]
	if count := RemoveStackFrame(&fn, core.ArchFacts{Frame: amd64Frame}); count != 1 {
		t.Fatalf("removed %d instructions, want only the saved register spill", count)
	}
	for _, ins := range fn.Blocks[0].Instructions {
		if ins.Kind == core.OpStore && ins.Operands[1].Value == 2 {
			return
		}
	}
	t.Fatal("missing argument store consumed through the frame pointer")
}

func TestStackFramePreservesStackPointerBase(t *testing.T) {
	for _, fp := range []string{"", "rbp"} {
		frame := amd64Frame
		frame.FramePointer = fp
		ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
function stack_copy @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rsp
  0x1000  v2:i64 = constant 0x28
  0x1000  v3:i64 = sub v1, v2
  0x1000  write_register %rsp, v3
  0x1001  v4:ptr64 = read_register %rsp
  0x1001  intrinsic @x86.movaps, v4, %xmm0
  0x1002  v5:i64 = read_register %rsp
  0x1002  v6:i64 = constant 0x28
  0x1002  v7:i64 = add v5, v6
  0x1002  write_register %rsp, v7
  0x1003  return
`)
		if err != nil {
			t.Fatal(err)
		}
		fn := ir.Functions[0]
		RemoveStackFrame(&fn, core.ArchFacts{Frame: frame})
		var setup, teardown bool
		for _, ins := range fn.Blocks[0].Instructions {
			if ins.Kind == core.OpWriteRegister && ins.Operands[0].Name == "rsp" {
				setup = setup || ins.Address == 0x1000
				teardown = teardown || ins.Address == 0x1002
			}
		}
		if !setup || teardown {
			t.Fatalf("frame pointer %q: setup = %v, teardown = %v", fp, setup, teardown)
		}
	}
}
