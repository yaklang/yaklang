// Package ssamachine carries the machine-level facts a source rewriter needs
// when the input SSA was built from machine code: which memory accesses the
// conversion removed, where the frame and stack pointer sit, and which
// functions the program defines.
//
// The conversion itself stays SSA. A load becomes a value and a store becomes a
// variable assignment, so the text renderer sees ordinary SSA. A C renderer,
// however, has to write the memory access back. This package is the
// side table that lets it do so without reaching for the original LowIR.
package ssamachine

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// EffectKind separates a read from a write.
type EffectKind int

const (
	Load EffectKind = iota
	Store
)

// ByteValue identifies bytes held between a load and one or more stores.
// A known zero value has no source load. A nil pointer denotes an ordinary
// scalar effect.
type ByteValue struct {
	Zero bool
}

// Effect is one memory access the SSA conversion folded into a variable or a
// value. Block and After place it after the last SSA value emitted at that
// point, and Sequence orders effects that share an anchor.
type Effect struct {
	Block    *ssa.BasicBlock
	After    ssa.Value
	Sequence int
	Kind     EffectKind
	Address  ssa.Value
	Value    ssa.Value
	Result   ssa.Value
	Width    uint16
	Signed   bool
	Bytes    *ByteValue
}

// Frame describes the call frame relative to the entry stack pointer. CFA is
// the call frame address used by DW_OP_call_frame_cfa, SP is the stack pointer
// after the prologue, and FP is the frame pointer when the prologue set one.
type Frame struct {
	CFA   int64
	SP    int64
	FP    int64
	FPSet bool
}

// Function is one machine function the program defines.
type Function struct {
	Name    string
	Address uint64
}

// EHDescriptor records the catch/cleanup table associated with a single
// `__reify_eh_push` SSA call so the C renderer emits the exact type-info filter
// table for Itanium C++ ABI unwinding.
type EHDescriptor struct {
	ID      int
	Actions []core.ExceptionAction
}

// Machine is the side table produced alongside an SSA program.
type Machine struct {
	Target    core.Target
	Facts     core.ArchFacts
	Functions []Function
	Effects   map[*ssa.Function][]Effect
	Frames    map[*ssa.Function]Frame
	// InstructionSource maps an SSA instruction ID to the LowIR instruction
	// that produced it. A source renderer joins it with its output lines to
	// build a source map back to machine bytes.
	InstructionSource map[int64]core.InstructionLocation
	// EHDescriptors lists Itanium C++ EH handler descriptors referenced by
	// `__reify_eh_push(descID)` calls.
	EHDescriptors []EHDescriptor
}

// New returns an empty machine model for the given architecture facts.
func New(target core.Target, facts core.ArchFacts) *Machine {
	return &Machine{
		Target:            target,
		Facts:             facts,
		Effects:           make(map[*ssa.Function][]Effect),
		Frames:            make(map[*ssa.Function]Frame),
		InstructionSource: make(map[int64]core.InstructionLocation),
	}
}

// Add appends one effect. The caller owns the sequence number.
func (m *Machine) Add(function *ssa.Function, effect Effect) {
	if m == nil || function == nil {
		return
	}
	m.Effects[function] = append(m.Effects[function], effect)
}

// AnalyzeFrame measures the prologue of one function. It mirrors the machine
// layout a C renderer has to reproduce: the frame pointer offset, the settled
// stack pointer, and the call frame address.
func AnalyzeFrame(function core.Function, facts core.ArchFacts, pointerSize int64) Frame {
	frame := Frame{}
	if pointerSize <= 0 {
		pointerSize = int64(facts.Registers.Width / 8)
	}
	if pointerSize <= 0 {
		pointerSize = 8
	}
	returnAddress := int64(0)
	if facts.Frame.ReturnAddress == "" {
		returnAddress = pointerSize
	}
	if len(function.Blocks) == 0 {
		frame.CFA = returnAddress + 2*pointerSize
		return frame
	}

	defs := make(map[core.ValueID]*core.Instruction, 64)
	offsets := make(map[core.ValueID]int64, 32)
	sp := int64(0)
	minSP := int64(0)
	blockIndex := make(map[core.BlockID]int, min(len(function.Blocks), 64))
	findBlockIdx := func(id core.BlockID) (int, bool) {
		if idx, ok := blockIndex[id]; ok {
			return idx, true
		}
		for i := range function.Blocks {
			if function.Blocks[i].ID == id {
				blockIndex[id] = i
				return i, true
			}
		}
		return -1, false
	}
	visitedBlocks := make(map[core.BlockID]bool, 4)
	curIdx := 0
	for curIdx >= 0 && curIdx < len(function.Blocks) && len(visitedBlocks) < 4 {
		blk := &function.Blocks[curIdx]
		if visitedBlocks[blk.ID] {
			break
		}
		visitedBlocks[blk.ID] = true
		for i := range blk.Instructions {
			inst := &blk.Instructions[i]
			for _, result := range inst.Results {
				defs[result.ID] = inst
			}
		}
		nextIdx := -1
		for _, instruction := range blk.Instructions {
			switch instruction.Kind {
			case core.OpCall:
				// Continue past stack probe calls (___chkstk_ms / __chkstk / _chkstk)
				// so the subsequent stack-pointer decrement is accounted for.
				isProbe := false
				if len(instruction.Operands) > 0 {
					cname := strings.ToLower(instruction.Operands[0].Name)
					if strings.Contains(cname, "chkstk") || strings.Contains(cname, "probestack") {
						isProbe = true
					}
				}
				if !isProbe {
					goto done
				}
			case core.OpBranch, core.OpSwitch, core.OpReturn, core.OpTrap:
				goto done
			case core.OpJump:
				if len(instruction.Targets) == 1 {
					if idx, ok := findBlockIdx(instruction.Targets[0]); ok {
						nextIdx = idx
					}
				}
				break
			case core.OpReadRegister:
				if len(instruction.Operands) == 0 || !sameRegister(instruction.Operands[0].Name, facts.Frame.StackPointer, facts) {
					continue
				}
				for _, result := range instruction.Results {
					offsets[result.ID] = sp
				}
			case core.OpCopy:
				if len(instruction.Operands) == 0 {
					continue
				}
				if offset, ok := offsets[instruction.Operands[0].Value]; ok {
					for _, result := range instruction.Results {
						offsets[result.ID] = offset
					}
				}
			case core.OpAdd, core.OpSub:
				if len(instruction.Operands) < 2 || len(instruction.Results) == 0 {
					continue
				}
				offset, ok := offsets[instruction.Operands[0].Value]
				if !ok {
					continue
				}
				constant, ok := constantOf(defs, instruction.Operands[1].Value)
				if !ok {
					continue
				}
				value := signedConstant(constant, int(instruction.Results[0].Type.Bits))
				if instruction.Kind == core.OpSub {
					offset -= value
				} else {
					offset += value
				}
				offsets[instruction.Results[0].ID] = offset
			case core.OpOr, core.OpAnd, core.OpXor:
				// A move is an or, and or xor with zero on some targets.
				if len(instruction.Operands) < 2 || len(instruction.Results) == 0 {
					continue
				}
				offset, ok := offsets[instruction.Operands[0].Value]
				if !ok {
					continue
				}
				if constant, ok := constantOf(defs, instruction.Operands[1].Value); ok && constant == 0 {
					offsets[instruction.Results[0].ID] = offset
				}
			case core.OpWriteRegister:
				if len(instruction.Operands) < 2 {
					continue
				}
				offset, ok := offsets[instruction.Operands[1].Value]
				if !ok {
					continue
				}
				switch {
				case sameRegister(instruction.Operands[0].Name, facts.Frame.StackPointer, facts):
					sp = offset
					if sp < minSP {
						minSP = sp
					}
				case sameRegister(instruction.Operands[0].Name, facts.Frame.FramePointer, facts):
					frame.FP = offset
					frame.FPSet = true
				}
			}
		}
		curIdx = nextIdx
	}
done:
	if minSP < sp {
		sp = minSP
	}
	frame.SP = sp
	if frame.FPSet {
		frame.CFA = returnAddress - frame.FP
	} else {
		frame.CFA = returnAddress + 2*pointerSize
	}
	return frame
}

// RegisterOffset resolves a DWARF location base to the offset from the entry
// stack pointer. It returns false for a register this frame does not describe.
func RegisterOffset(frame Frame, base string, facts core.ArchFacts) (int64, bool) {
	switch {
	case base == "":
		return frame.CFA, true
	case sameRegister(base, facts.Frame.FramePointer, facts):
		if !frame.FPSet {
			return 0, false
		}
		return frame.FP, true
	case sameRegister(base, facts.Frame.StackPointer, facts):
		return frame.SP, true
	}
	return 0, false
}

func sameRegister(left, right string, facts core.ArchFacts) bool {
	return canonicalRegister(left, facts) == canonicalRegister(right, facts)
}

// canonicalRegister folds the names a parser may use for one physical
// register. Only the stack and frame registers matter here, so the table is
// small.
func canonicalRegister(name string, facts core.ArchFacts) string {
	name = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "%"))
	if name == "" {
		return ""
	}
	switch facts.Registers.Naming {
	case core.RegisterNamingX86:
		switch name {
		case "esp":
			return "rsp"
		case "ebp":
			return "rbp"
		case "eax", "ax", "al", "ah":
			return "rax"
		case "ebx", "bx", "bl", "bh":
			return "rbx"
		case "ecx", "cx", "cl", "ch":
			return "rcx"
		case "edx", "dx", "dl", "dh":
			return "rdx"
		case "esi", "si", "sil":
			return "rsi"
		case "edi", "di", "dil":
			return "rdi"
		}
	case core.RegisterNamingAArch64:
		switch name {
		case "wsp":
			return "sp"
		case "fp":
			return "x29"
		case "lr":
			return "x30"
		}
	}
	return name
}

func constantOf(defs map[core.ValueID]*core.Instruction, id core.ValueID) (uint64, bool) {
	instruction, ok := defs[id]
	if !ok || instruction == nil || instruction.Kind != core.OpConstant || len(instruction.Operands) == 0 {
		return 0, false
	}
	return literalUint64(instruction.Operands[0].Literal), true
}

func literalUint64(data []byte) uint64 {
	switch len(data) {
	case 1:
		return uint64(data[0])
	case 2:
		return uint64(data[0]) | uint64(data[1])<<8
	case 4:
		return uint64(data[0]) | uint64(data[1])<<8 | uint64(data[2])<<16 | uint64(data[3])<<24
	case 8:
		return uint64(data[0]) | uint64(data[1])<<8 | uint64(data[2])<<16 | uint64(data[3])<<24 |
			uint64(data[4])<<32 | uint64(data[5])<<40 | uint64(data[6])<<48 | uint64(data[7])<<56
	}
	return 0
}

func signedConstant(value uint64, bits int) int64 {
	if bits <= 0 || bits >= 64 {
		return int64(value)
	}
	shift := 64 - bits
	return int64(value<<uint(shift)) >> uint(shift)
}
