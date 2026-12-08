package reify

import (
	"encoding/binary"
	"sort"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// ctorSubobjects returns the subobjects a constructor body constructs. A call
// to another class's constructor with a this pointer derived from arg0 names a
// subobject at that offset. A base subobject and a member object use the same
// pattern; both cover real bytes of the derived object, so only the offset is
// needed.
//
// The trace covers the forms the -O0 and -O1 lifters emit: a this pointer read
// from the argument register, copied, spilled to a frame slot, reloaded, and
// advanced by a constant. Anything else yields no evidence.
func ctorSubobjects(artifact *core.Artifact, function *core.Function) []core.ClassBase {
	const (
		baseNone int64 = iota
		baseArg0
		baseFrame
		baseConstant
	)
	type value struct {
		base   int64
		offset int64
		ok     bool
	}
	values := make(map[core.ValueID]value)
	slots := make(map[int64]value)
	registers := make(map[string]value)
	// offsetsByClass records every offset one callee class is constructed at.
	// C++ cannot inherit one direct base twice, so two distinct offsets prove
	// the class is a repeated member, not a base.
	offsetsByClass := make(map[string]map[int64]bool)
	var bases []core.ClassBase
	width := int64(artifact.Target.Bits) / 8
	if width == 0 {
		return nil
	}
	class := symbol.ClassScope(function.Name)
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			var result core.ValueID
			if len(instruction.Results) > 0 {
				result = instruction.Results[0].ID
			}
			switch instruction.Kind {
			case core.OpReadRegister:
				if len(instruction.Operands) == 0 {
					break
				}
				name := instruction.Operands[0].Name
				switch name {
				case "rdi", "edi":
					values[result] = value{base: baseArg0, ok: true}
				case "rbp", "ebp", "rsp", "esp":
					values[result] = value{base: baseFrame, ok: true}
				default:
					// A register read returns the value last written to it. The
					// constructor prologue copies the this pointer through rax.
					if stored, ok := registers[name]; ok {
						values[result] = stored
					}
				}
			case core.OpCopy, core.OpZeroExtend, core.OpSignExtend, core.OpTruncate:
				if len(instruction.Operands) > 0 && instruction.Operands[0].Kind == core.OperandValue {
					values[result] = values[instruction.Operands[0].Value]
				}
			case core.OpConstant:
				if len(instruction.Operands) == 0 {
					break
				}
				if literal, ok := operandConstant(instruction.Operands[0]); ok {
					values[result] = value{base: baseConstant, offset: literal, ok: true}
				}
			case core.OpAdd, core.OpSub:
				if len(instruction.Operands) < 2 || instruction.Operands[0].Kind != core.OperandValue {
					break
				}
				left := values[instruction.Operands[0].Value]
				var right value
				if instruction.Operands[1].Kind == core.OperandValue {
					right = values[instruction.Operands[1].Value]
				} else if delta, ok := operandConstant(instruction.Operands[1]); ok {
					right = value{base: baseConstant, offset: delta, ok: true}
				}
				base := left
				delta := right.offset
				if left.base == baseConstant && right.base != baseConstant && instruction.Kind == core.OpAdd {
					base, delta = right, left.offset
				} else if right.base != baseConstant {
					break
				}
				if instruction.Kind == core.OpSub {
					delta = -delta
				}
				base.offset += delta
				values[result] = base
			case core.OpStore:
				if len(instruction.Operands) < 2 ||
					instruction.Operands[0].Kind != core.OperandValue ||
					instruction.Operands[1].Kind != core.OperandValue {
					break
				}
				address := values[instruction.Operands[0].Value]
				if address.base != baseFrame {
					break
				}
				slots[address.offset] = values[instruction.Operands[1].Value]
			case core.OpLoad:
				if len(instruction.Operands) == 0 || instruction.Operands[0].Kind != core.OperandValue {
					break
				}
				address := values[instruction.Operands[0].Value]
				if address.base != baseFrame {
					break
				}
				if stored, ok := slots[address.offset]; ok {
					values[result] = stored
				}
			case core.OpWriteRegister:
				if len(instruction.Operands) < 2 || instruction.Operands[1].Kind != core.OperandValue {
					break
				}
				name := instruction.Operands[0].Name
				if name == "edi" {
					name = "rdi"
				}
				registers[name] = values[instruction.Operands[1].Value]
			case core.OpCall:
				rdi := registers["rdi"]
				if !rdi.ok || rdi.base != baseArg0 || rdi.offset%width != 0 || rdi.offset < 0 {
					break
				}
				if len(instruction.Operands) == 0 || instruction.Operands[0].Kind != core.OperandSymbol {
					break
				}
				callee := instruction.Operands[0].Name
				calleeClass := symbol.ClassScope(callee)
				if calleeClass == "" || calleeClass == class || !symbol.IsCtorOrDtor(callee) {
					break
				}
				if offsetsByClass[calleeClass] == nil {
					offsetsByClass[calleeClass] = make(map[int64]bool)
				}
				offsetsByClass[calleeClass][rdi.offset] = true
			}
		}
	}
	for calleeClass, offsets := range offsetsByClass {
		if len(offsets) != 1 {
			continue
		}
		for offset := range offsets {
			bases = append(bases, core.ClassBase{Class: calleeClass, Offset: offset})
		}
	}
	sort.Slice(bases, func(i, j int) bool {
		if bases[i].Offset != bases[j].Offset {
			return bases[i].Offset < bases[j].Offset
		}
		return bases[i].Class < bases[j].Class
	})
	return bases
}

// operandConstant decodes a constant operand. The IR stores literals
// little-endian regardless of the target byte order.
func operandConstant(operand core.Operand) (int64, bool) {
	if operand.Kind != core.OperandConstant {
		return 0, false
	}
	switch len(operand.Literal) {
	case 8:
		return int64(binary.LittleEndian.Uint64(operand.Literal)), true
	case 4:
		return int64(int32(binary.LittleEndian.Uint32(operand.Literal))), true
	case 2:
		return int64(int16(binary.LittleEndian.Uint16(operand.Literal))), true
	case 1:
		return int64(int8(operand.Literal[0])), true
	}
	return 0, false
}
