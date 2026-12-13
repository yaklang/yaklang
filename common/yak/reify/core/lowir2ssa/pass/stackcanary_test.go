package pass

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

const canaryLowIR = `target: linux/amd64 (64-bit, little-endian)
function f1 @ 0x7000
block b1 @ 0x7000
  0x7000  v1:i64 = constant 0x28
  0x7000  v2:ptr64 = copy v1
  0x7000  v3:i64 = intrinsic @tls.base, v2 [read_register, unknown]
  0x7000  v4:i64 = load v3 [read_memory]
  0x7000  write_register %rsi, v4 [write_register]
  0x7009  v6:i64 = read_register %rbp [read_register]
  0x7009  v7:ptr64 = copy v6
  0x7009  v8:i64 = constant 0xfffffffffffffff8
  0x7009  v9:ptr64 = add v7, v8
  0x7009  v10:i64 = read_register %rsi [read_register]
  0x7009  store v9, v10 [write_memory]
  0x7010  v12:i64 = read_register %rbp [read_register]
  0x7010  v13:ptr64 = copy v12
  0x7010  v14:i64 = constant 0xfffffffffffffff8
  0x7010  v15:ptr64 = add v13, v14
  0x7010  v16:i64 = load v15 [read_memory]
  0x7010  write_register %rax, v16 [write_register]
  0x7014  v18:i64 = read_register %rax [read_register]
  0x7014  v19:i64 = constant 0x28
  0x7014  v20:ptr64 = copy v19
  0x7014  v21:i64 = intrinsic @tls.base, v20 [read_register, unknown]
  0x7014  v22:i64 = load v21 [read_memory]
  0x7014  v23:i64 = sub v18, v22
  0x7014  write_register %rax, v23 [write_register]
  0x7014  v25:i64 = intrinsic @flags.sub, v18, v22, v23 [write_register]
  0x7014  write_register %rflags, v25 [write_register]
  0x701a  v27:i64 = read_register %rflags [read_register]
  0x701a  v28:i1 = intrinsic @cond.e, v27 [read_register]
  0x701a  branch v28 -> b3, b2
block b2 @ 0x701c
  0x701c  v30:ptr64 = constant 0x9ef8
  0x701c  v31:i64 = load v30 [read_memory]
  0x701c  v32:ptr64 = copy v31
  0x701c  call v32 [call, may_trap, unknown]
  0x7022  jump -> b3
block b3 @ 0x7022
  0x7022  return [may_trap, unknown]
`

func canaryFunction(t *testing.T) core.Function {
	t.Helper()
	ir, err := lowirtext.Parse(canaryLowIR)
	if err != nil {
		t.Fatal(err)
	}
	return ir.Functions[0]
}

func TestRemoveStackCanaryDropsFailurePath(t *testing.T) {
	function := canaryFunction(t)
	if removed := RemoveStackCanary(&function, amd64Facts); removed == 0 {
		t.Fatal("stack canary pass removed nothing")
	}
	if len(function.Blocks) != 2 {
		t.Fatalf("failure block survived: %d blocks", len(function.Blocks))
	}
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			for _, operand := range instruction.Operands {
				if operand.Kind != core.OperandSymbol {
					continue
				}
				switch operand.Name {
				case "tls.base", "cond.e":
					t.Fatalf("canary instruction survived: %s", operand.Name)
				}
			}
			if instruction.Kind == core.OpCall {
				t.Fatal("guarded failure call survived")
			}
		}
	}
}

func TestRemoveStackCanaryLeavesUnrelatedFunctionsUntouched(t *testing.T) {
	function := functionWithBlocks(core.Block{
		ID:      1,
		Address: 0x1000,
		Instructions: []core.Instruction{
			{Kind: core.OpReturn, Address: 0x1000},
		},
	})
	before := len(function.Blocks)
	if removed := RemoveStackCanary(&function, amd64Facts); removed != 0 {
		t.Fatalf("unrelated function changed: %d", removed)
	}
	if len(function.Blocks) != before {
		t.Fatal("unrelated function lost blocks")
	}
}

func TestRemoveStackCanaryRedirectsCheckBranch(t *testing.T) {
	function := canaryFunction(t)
	RemoveStackCanary(&function, amd64Facts)
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			if instruction.Kind != core.OpBranch {
				continue
			}
			if len(instruction.Targets) != 1 {
				t.Fatalf("check branch keeps %d targets", len(instruction.Targets))
			}
		}
	}
}

// threadPointerLowIR is the arm64 guard shape: the marker is the bare thread
// pointer, the offset is added afterwards, and the condition read is a separate
// intrinsic.
const threadPointerLowIR = `target: linux/arm64 (64-bit, little-endian)
function f1 @ 0x7000
block b1 @ 0x7000
  0x7000  v1:ptr64 = intrinsic @tls.base
  0x7000  write_register %x8, v1 [write_register]
  0x7004  v3:i64 = read_register %x8 [read_register]
  0x7004  v4:ptr64 = copy v3
  0x7004  v5:i64 = constant 0x28
  0x7004  v6:i64 = add v4, v5
  0x7004  v7:i64 = load v6 [read_memory]
  0x7004  write_register %x8, v7 [write_register]
  0x7008  v9:i64 = read_register %sp [read_register]
  0x7008  v10:ptr64 = copy v9
  0x7008  v11:i64 = constant 0x18
  0x7008  v12:ptr64 = add v10, v11
  0x7008  v13:i64 = read_register %x8 [read_register]
  0x7008  store v12, v13 [write_memory]
  0x700c  v15:i64 = read_register %sp [read_register]
  0x700c  v16:ptr64 = copy v15
  0x700c  v17:i64 = constant 0x18
  0x700c  v18:ptr64 = add v16, v17
  0x700c  v19:i64 = load v18 [read_memory]
  0x700c  write_register %x9, v19 [write_register]
  0x7010  v21:i64 = read_register %x9 [read_register]
  0x7010  v22:i64 = read_register %x8 [read_register]
  0x7010  v23:i4 = intrinsic @flags.cmp, v21, v22 [write_register]
  0x7010  write_register %nzcv, v23 [write_register]
  0x7014  v25:i4 = read_register %nzcv [read_register]
  0x7014  v26:i1 = intrinsic @cond.ne, v25 [read_register]
  0x7014  branch v26 -> b3, b2
block b2 @ 0x7018
  0x7018  v27:ptr64 = constant 0x9ef8
  0x7018  v28:i64 = load v27 [read_memory]
  0x7018  v29:ptr64 = copy v28
  0x7018  call v29 [call, may_trap, unknown]
  0x701c  jump -> b3
block b3 @ 0x7020
  0x7020  return [may_trap, unknown]
`

// TestRemoveStackCanaryThreadPointer checks the thread-pointer shape, which is
// what arm64 emits. The pass reaches it through the same neutral markers, so no
// architecture name appears in the pass.
func TestRemoveStackCanaryThreadPointer(t *testing.T) {
	ir, err := lowirtext.Parse(threadPointerLowIR)
	if err != nil {
		t.Fatal(err)
	}
	frame := core.FrameModel{
		StackPointer: "sp", FramePointer: "x29", ReturnAddress: "x30", Flags: "nzcv",
		CalleeSaved: []string{"x19", "x29"}, StackGrowth: -1,
	}
	canary := core.CanaryModel{Kind: core.CanaryTLS, Register: "tpidr_el0", Offset: 0x28}
	function := ir.Functions[0]
	if removed := RemoveStackCanary(&function, core.ArchFacts{Frame: frame, Canary: canary}); removed == 0 {
		t.Fatal("canary pass removed nothing")
	}
	if len(function.Blocks) != 2 {
		t.Fatalf("failure block survived: %d blocks", len(function.Blocks))
	}
}

// TestRemoveStackCanaryWithoutModel checks that a target with no canary model is
// left untouched instead of being guessed at.
func TestRemoveStackCanaryWithoutModel(t *testing.T) {
	function := canaryFunction(t)
	if removed := RemoveStackCanary(&function, core.ArchFacts{Frame: amd64Frame}); removed != 0 {
		t.Fatalf("removed %d instructions without a canary model", removed)
	}
}

const globalCanaryLowIR = `target: linux/riscv64 (64-bit, little-endian)
function f1 @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = constant 0x404000
  0x1000  v2:i64 = load v1 [read_memory]
  0x1004  v3:i64 = read_register %sp [read_register]
  0x1004  v4:ptr64 = copy v3
  0x1004  v5:i64 = constant 0x18
  0x1004  v6:ptr64 = add v4, v5
  0x1004  store v6, v2 [write_memory]
  0x1008  v7:i64 = read_register %sp [read_register]
  0x1008  v8:ptr64 = copy v7
  0x1008  v9:i64 = constant 0x18
  0x1008  v10:ptr64 = add v8, v9
  0x1008  v11:i64 = load v10 [read_memory]
  0x100c  v12:ptr64 = constant 0x404000
  0x100c  v13:i64 = load v12 [read_memory]
  0x1010  v14:i1 = eq v11, v13
  0x1010  v15:i1 = not v14
  0x1010  branch v15 -> b2, b3
block b2 @ 0x1014
  0x1014  v16:ptr64 = constant 0x2000
  0x1014  call v16 [call, may_trap, unknown]
  0x1018  trap [may_trap]
block b3 @ 0x101c
  0x101c  return [may_trap, unknown]
`

// TestRemoveStackCanaryGlobalGuard verifies the stripped global-data
// __stack_chk_guard fallback (e.g. ARM64/RISC-V without CanaryTLS).
func TestRemoveStackCanaryGlobalGuard(t *testing.T) {
	ir, err := lowirtext.Parse(globalCanaryLowIR)
	if err != nil {
		t.Fatal(err)
	}
	frame := core.FrameModel{
		StackPointer: "sp", FramePointer: "s0", ReturnAddress: "ra",
		CalleeSaved: []string{"s0"}, StackGrowth: -1,
	}
	fn := ir.Functions[0]
	if removed := RemoveStackCanary(&fn, core.ArchFacts{Frame: frame}); removed == 0 {
		t.Fatal("global canary pass removed nothing")
	}
	if len(fn.Blocks) != 2 {
		t.Fatalf("failure block survived: %d blocks", len(fn.Blocks))
	}
	for _, b := range fn.Blocks {
		for _, ins := range b.Instructions {
			if ins.Kind == core.OpCall || ins.Kind == core.OpTrap {
				t.Fatalf("canary failure instruction survived: %s", ins.Kind)
			}
		}
	}
}

// A shared epilogue must observe the register written by the check.
func TestCanaryComparisonRegisterOnSuccess(t *testing.T) {
	for _, tc := range []struct {
		name    string
		zero    bool
		replace []string
	}{
		{"taken", true, nil},
		{"fallthrough", true, []string{"cond.e", "cond.ne", "b3, b2", "b2, b3"}},
		{"xor", true, []string{"sub v18", "xor v18", "flags.sub", "flags.xor"}},
		{"nonzero", false, []string{"cond.e", "cond.ne"}},
		{"ordered", false, []string{"cond.e", "cond.l"}},
		{"other-result", false, []string{"v18, v22, v23", "v18, v23, v22"}},
		{"different-register", false, []string{"write_register %rax, v23", "write_register %rcx, v23"}},
		{"explicit-return", false, []string{"return [", "return %rdi ["}},
		{"later-write", false, []string{"return [", "write_register %eax, v1 [write_register]\n  0x7022  return ["}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.NewReplacer(tc.replace...).Replace(canaryLowIR)
			if len(tc.replace) > 0 && src == canaryLowIR {
				t.Fatal("fixture unchanged")
			}
			ir, err := lowirtext.Parse(src)
			if err != nil {
				t.Fatal(err)
			}
			fn := ir.Functions[0]
			facts := amd64Facts
			facts.Registers = x86Facts().Registers
			RemoveStackCanary(&fn, facts)
			zeros := map[core.ValueID]bool{}
			wroteZero := false
			for _, inst := range fn.Blocks[0].Instructions {
				if inst.Kind == core.OpConstant {
					op := inst.Operands[0]
					zeros[inst.Results[0].ID] = op.Kind == core.OperandConstant && len(op.Literal) == 8 && literalUint64(op.Literal) == 0
				}
				if inst.Kind == core.OpWriteRegister && inst.Operands[0].Name == "rax" {
					wroteZero = zeros[inst.Operands[1].Value]
				}
			}
			if wroteZero != tc.zero {
				t.Fatalf("wrote zero = %v, want %v", wroteZero, tc.zero)
			}
		})
	}
}

// Keep instruction identities and effects even for sparse IDs, repeated
// operands, cycles and a producer later in the block list than its user.
func TestCanaryDeadCodeDependencies(t *testing.T) {
	const high core.ValueID = 1 << 60
	inst := func(id core.InstructionID, result core.ValueID, uses ...core.ValueID) core.Instruction {
		x := core.Instruction{ID: id, Kind: core.OpCopy, Results: []core.Value{{ID: result}}}
		for _, v := range uses {
			x.Operands = append(x.Operands, value(v, integer(64)))
		}
		return x
	}
	live := inst(2, high)
	live.Results = append(live.Results, core.Value{ID: 3})
	call := inst(4, 6, 3)
	call.Kind = core.OpCall
	call.Effects = core.EffectCall
	fn := functionWithBlocks(
		core.Block{ID: 1, Instructions: []core.Instruction{inst(1, 1, high+2, high+2), live, inst(3, 5, high), call}},
		core.Block{ID: 2, Instructions: []core.Instruction{inst(5, high+1), inst(6, high+2, high+1)}},
		core.Block{ID: 3, Instructions: []core.Instruction{inst(7, 7, 8), inst(8, 8, 7)}},
	)
	state := newCanaryState(&fn, amd64Facts)
	original := fn.Blocks[0].Instructions
	state.deadCodeElimination(make([]bool, len(fn.Blocks)))
	for i, inst := range original {
		if inst.ID != core.InstructionID(i+1) {
			t.Fatalf("rewrote shared instruction %d as %d", i, inst.ID)
		}
	}
	for i, want := range [][]core.InstructionID{{2, 4}, {}, {7, 8}} {
		got := fn.Blocks[i].Instructions
		if len(got) != len(want) {
			t.Fatalf("block %d has %d instructions, want %d", i, len(got), len(want))
		}
		for j, id := range want {
			if got[j].ID != id {
				t.Fatalf("block %d instruction %d got %d, want %d", i, j, got[j].ID, id)
			}
		}
	}
}
