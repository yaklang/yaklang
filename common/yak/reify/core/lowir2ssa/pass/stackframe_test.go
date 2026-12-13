package pass

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

const stackFrameLowIR = `target: linux/amd64 (64-bit, little-endian)
function f1 @ 0x9000
block b1 @ 0x9000
  0x9000  v1:i64 = read_register %rsp
  0x9000  v2:i64 = constant 0x8
  0x9000  v3:i64 = sub v1, v2
  0x9000  write_register %rsp, v3
  0x9001  v4:i64 = constant 0x10
  0x9001  write_register %rdi, v4
  0x9002  v5:i64 = read_register %rsp
  0x9002  v6:i64 = constant 0x8
  0x9002  v7:i64 = add v5, v6
  0x9002  write_register %rsp, v7
  0x9003  return
`

func stackAllocationFunction(t *testing.T) core.Function {
	t.Helper()
	ir, err := lowirtext.Parse(stackFrameLowIR)
	if err != nil {
		t.Fatal(err)
	}
	return ir.Functions[0]
}

func TestRemoveStackFrameDropsSetupAndTeardown(t *testing.T) {
	function := stackAllocationFunction(t)
	if removed := RemoveStackFrame(&function, core.ArchFacts{Frame: amd64Frame}); removed == 0 {
		t.Fatal("stack frame pass removed nothing")
	}
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			if instruction.Kind != core.OpReadRegister && instruction.Kind != core.OpWriteRegister {
				continue
			}
			for _, operand := range instruction.Operands {
				if operand.Kind == core.OperandRegister && operand.Name == "rsp" {
					t.Fatalf("stack pointer instruction survived: %s", instruction.Kind)
				}
			}
		}
	}
}

func TestStackFrameWithFramePointer(t *testing.T) {
	ir := &core.LowIR{Target: testTarget(), Functions: []core.Function{stackAllocationFunction(t)}}
	ir.Functions[0].Blocks[0].Instructions = []core.Instruction{
		{Kind: core.OpReadRegister, Results: []core.Value{{ID: 1, Type: integer(64)}}, Operands: []core.Operand{register("rbp", 64)}, Address: 0x9100},
		{Kind: core.OpReadRegister, Results: []core.Value{{ID: 2, Type: integer(64)}}, Operands: []core.Operand{register("rsp", 64)}, Address: 0x9100},
		{Kind: core.OpConstant, Results: []core.Value{{ID: 3, Type: integer(64)}}, Operands: []core.Operand{literal(0x8)}, Address: 0x9100},
		{Kind: core.OpSub, Results: []core.Value{{ID: 4, Type: integer(64)}}, Operands: []core.Operand{value(2, integer(64)), value(3, integer(64))}, Address: 0x9100},
		{Kind: core.OpWriteRegister, Operands: []core.Operand{register("rsp", 64), value(4, integer(64))}, Address: 0x9100},
		{Kind: core.OpCopy, Results: []core.Value{{ID: 5, Type: pointer()}}, Operands: []core.Operand{value(4, integer(64))}, Address: 0x9100},
		{Kind: core.OpStore, Operands: []core.Operand{value(5, pointer()), value(1, integer(64))}, Address: 0x9100},
		{Kind: core.OpReadRegister, Results: []core.Value{{ID: 6, Type: integer(64)}}, Operands: []core.Operand{register("rsp", 64)}, Address: 0x9101},
		{Kind: core.OpWriteRegister, Operands: []core.Operand{register("rbp", 64), value(6, integer(64))}, Address: 0x9101},
		{Kind: core.OpReadRegister, Results: []core.Value{{ID: 7, Type: integer(64)}}, Operands: []core.Operand{register("rsp", 64)}, Address: 0x9102},
		{Kind: core.OpConstant, Results: []core.Value{{ID: 8, Type: integer(64)}}, Operands: []core.Operand{literal(0x20)}, Address: 0x9102},
		{Kind: core.OpSub, Results: []core.Value{{ID: 9, Type: integer(64)}}, Operands: []core.Operand{value(7, integer(64)), value(8, integer(64))}, Address: 0x9102},
		{Kind: core.OpWriteRegister, Operands: []core.Operand{register("rsp", 64), value(9, integer(64))}, Address: 0x9102},
		{Kind: core.OpConstant, Results: []core.Value{{ID: 10, Type: integer(32)}}, Operands: []core.Operand{literal(0)}, Address: 0x9103},
		{Kind: core.OpReturn, Operands: []core.Operand{value(10, integer(32))}, Address: 0x9104},
		{Kind: core.OpReadRegister, Results: []core.Value{{ID: 11, Type: integer(64)}}, Operands: []core.Operand{register("rbp", 64)}, Address: 0x9105},
		{Kind: core.OpWriteRegister, Operands: []core.Operand{register("rsp", 64), value(11, integer(64))}, Address: 0x9105},
		{Kind: core.OpReadRegister, Results: []core.Value{{ID: 12, Type: integer(64)}}, Operands: []core.Operand{register("rsp", 64)}, Address: 0x9105},
		{Kind: core.OpCopy, Results: []core.Value{{ID: 13, Type: pointer()}}, Operands: []core.Operand{value(12, integer(64))}, Address: 0x9105},
		{Kind: core.OpLoad, Results: []core.Value{{ID: 14, Type: integer(64)}}, Operands: []core.Operand{value(13, pointer())}, Address: 0x9105},
		{Kind: core.OpWriteRegister, Operands: []core.Operand{register("rbp", 64), value(14, integer(64))}, Address: 0x9105},
		{Kind: core.OpConstant, Results: []core.Value{{ID: 15, Type: integer(64)}}, Operands: []core.Operand{literal(0x8)}, Address: 0x9105},
		{Kind: core.OpAdd, Results: []core.Value{{ID: 16, Type: integer(64)}}, Operands: []core.Operand{value(12, integer(64)), value(15, integer(64))}, Address: 0x9105},
		{Kind: core.OpWriteRegister, Operands: []core.Operand{register("rsp", 64), value(16, integer(64))}, Address: 0x9105},
	}
	function := ir.Functions[0]
	if removed := RemoveStackFrame(&function, core.ArchFacts{Frame: amd64Frame}); removed < 6 {
		t.Fatalf("removed %d frame instructions", removed)
	}
	for _, block := range ir.Functions[0].Blocks {
		for _, instruction := range block.Instructions {
			for _, operand := range instruction.Operands {
				if operand.Kind != core.OperandRegister {
					continue
				}
				if operand.Name == "rsp" || operand.Name == "rbp" {
					t.Fatalf("frame register %s remains in %s", operand.Name, instruction.Kind)
				}
			}
		}
	}
}

// amd64Frame is the frame model the amd64 parser produces. The pass reads the
// register names from it instead of hard-coding them, which is what lets the
// same implementation serve every architecture.
var amd64Canary = core.CanaryModel{Kind: core.CanarySegment, Register: "fs", Offset: 0x28}

// amd64Facts is the facts pair the amd64 parser produces.
var amd64Facts = core.ArchFacts{Frame: amd64Frame, Canary: amd64Canary}

var amd64Frame = core.FrameModel{
	StackPointer: "rsp",
	FramePointer: "rbp",
	Flags:        "rflags",
	CalleeSaved:  []string{"rbp", "rbx", "r12", "r13", "r14", "r15"},
	StackGrowth:  -1,
}

func TestRemoveStackFramePreservesPrologueWhenBodyReadsSP(t *testing.T) {
	// Win64 function allocates 0x28 bytes and reads a stack argument at [rsp+0x50].
	// Removing `sub rsp, 0x28` would corrupt the stack-arg offset, so prologue
	// setup MUST be preserved.
	const irText = `target: windows/amd64 (64-bit, little-endian)
function stack_arg_reader @ 0x9200
block b1 @ 0x9200
  0x9200  v1:i64 = read_register %rsp
  0x9200  v2:i64 = constant 0x28
  0x9200  v3:i64 = sub v1, v2
  0x9200  write_register %rsp, v3
  0x9204  v4:i64 = read_register %rsp
  0x9204  v5:i64 = constant 0x50
  0x9204  v6:i64 = add v4, v5
  0x9204  v7:ptr64 = copy v6
  0x9204  v8:i64 = load v7
  0x9204  write_register %rax, v8
  0x920c  v9:i64 = read_register %rsp
  0x920c  v10:i64 = constant 0x28
  0x920c  v11:i64 = add v9, v10
  0x920c  write_register %rsp, v11
  0x9210  return
`
	ir, err := lowirtext.Parse(irText)
	if err != nil {
		t.Fatal(err)
	}
	fn := ir.Functions[0]
	RemoveStackFrame(&fn, core.ArchFacts{Frame: amd64Frame})
	hasPrologueSub := false
	for _, ins := range fn.Blocks[0].Instructions {
		if ins.Address == 0x9200 && ins.Kind == core.OpSub {
			hasPrologueSub = true
		}
	}
	if !hasPrologueSub {
		t.Fatal("prologue `sub rsp, 0x28` was stripped even though body reads [rsp+0x50]")
	}
}

func TestRemoveStackFrameStripsPPCLinkRegisterSpill(t *testing.T) {
	// PowerPC prologue saves lr via r0 (`mflr r0; stw r0, 16(r1); stwu r1, -32(r1)`)
	// and restores it in the epilogue (`addi r1, r1, 32; lwz r0, 16(r1); mtlr r0`).
	// Those LR spills must not trick checkSP into keeping the whole frame.
	ppcFrame := core.FrameModel{
		StackPointer:  "r1",
		FramePointer:  "r31",
		ReturnAddress: "lr",
		CalleeSaved:   []string{"r31"},
		StackGrowth:   -1,
	}
	const irText = `target: linux/ppc (32-bit, big-endian)
function ppc_lr_spill @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i32 = read_register %lr
  0x1000  write_register %r0, v1
  0x1004  v2:i32 = read_register %r1
  0x1004  v3:i32 = constant 0x10
  0x1004  v4:i32 = add v2, v3
  0x1004  v5:ptr32 = copy v4
  0x1004  v6:i32 = read_register %r0
  0x1004  store v5, v6
  0x1008  v7:i32 = read_register %r1
  0x1008  v8:i32 = constant 0x20
  0x1008  v9:i32 = sub v7, v8
  0x1008  write_register %r1, v9
  0x100c  v10:i32 = constant 0x2a
  0x100c  write_register %r3, v10
  0x1010  v11:i32 = read_register %r1
  0x1010  v12:i32 = constant 0x20
  0x1010  v13:i32 = add v11, v12
  0x1010  write_register %r1, v13
  0x1014  v14:i32 = read_register %r1
  0x1014  v15:i32 = constant 0x10
  0x1014  v16:i32 = add v14, v15
  0x1014  v17:ptr32 = copy v16
  0x1014  v18:i32 = load v17
  0x1014  write_register %r0, v18
  0x1018  v19:i32 = read_register %r0
  0x1018  write_register %lr, v19
  0x101c  return
`
	ir, err := lowirtext.Parse(irText)
	if err != nil {
		t.Fatal(err)
	}
	fn := ir.Functions[0]
	if removed := RemoveStackFrame(&fn, core.ArchFacts{Frame: ppcFrame}); removed < 4 {
		t.Fatalf("PowerPC frame with LR spill removed only %d instructions, want >= 4", removed)
	}
}

func TestRemoveStackFramePreservesSharedInstructions(t *testing.T) {
	fn := stackAllocationFunction(t)
	original := fn.Blocks[0].Instructions
	// The read in the teardown group is also used by another block.
	fn.Blocks = append(fn.Blocks, core.Block{ID: 2, Instructions: original[6:7:7]})
	if removed := RemoveStackFrame(&fn, core.ArchFacts{Frame: amd64Frame}); removed != 4 {
		t.Fatalf("removed %d instructions, want 4", removed)
	}
	if len(fn.Blocks[1].Instructions) != 1 || fn.Blocks[1].Instructions[0].Kind != core.OpReadRegister {
		t.Fatal("lost shared register read")
	}
	for i, inst := range original {
		if inst.Effects&core.EffectFrameRestore != 0 {
			t.Fatalf("wrote frame-restore flag to shared instruction %d", i)
		}
	}
}
