package lowir2ssa

import (
	"fmt"
	"hash/fnv"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

const maxValueKeyLen = 256

// valueKey builds a stable structural key for a value. Memory loads and stores
// use it to share one variable when they address the same constant, register or
// address expression.
func valueKey(defs map[core.ValueID]core.Instruction, id core.ValueID) string {
	ptrDefs := make(map[core.ValueID]*core.Instruction, len(defs))
	for k, v := range defs {
		inst := v
		ptrDefs[k] = &inst
	}
	return newValueKeyerPtr(ptrDefs, nil).key(id)
}

type valueKeyer struct {
	defs     map[core.ValueID]*core.Instruction
	defSlots []*core.Instruction
	memo     map[core.ValueID]string
}

func newValueKeyerPtr(defs map[core.ValueID]*core.Instruction, defSlots []*core.Instruction) *valueKeyer {
	return &valueKeyer{defs: defs, defSlots: defSlots, memo: make(map[core.ValueID]string)}
}

func (k *valueKeyer) defOf(id core.ValueID) (*core.Instruction, bool) {
	if int(id) >= 0 && int(id) < len(k.defSlots) {
		inst := k.defSlots[id]
		return inst, inst != nil
	}
	inst, ok := k.defs[id]
	return inst, ok && inst != nil
}

func (k *valueKeyer) key(id core.ValueID) string {
	if cached, ok := k.memo[id]; ok {
		return cached
	}
	return k.keyDepth(id, 0, make(map[core.ValueID]bool))
}

func (k *valueKeyer) operandKey(op core.Operand, depth int, visiting map[core.ValueID]bool) string {
	switch op.Kind {
	case core.OperandConstant:
		return fmt.Sprintf("const:%x", literalUint64(op.Literal))
	case core.OperandRegister:
		return "reg:" + op.Name
	case core.OperandSymbol:
		return "sym:" + op.Name
	case core.OperandValue:
		return k.keyDepth(op.Value, depth+1, visiting)
	default:
		return fmt.Sprintf("v%d", op.Value)
	}
}

func foldLongKey(s string) string {
	if len(s) <= maxValueKeyLen {
		return s
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return fmt.Sprintf("h:%016x", h.Sum64())
}

func (k *valueKeyer) keyDepth(id core.ValueID, depth int, visiting map[core.ValueID]bool) string {
	if cached, ok := k.memo[id]; ok {
		return cached
	}
	if depth > 16 || visiting[id] {
		return fmt.Sprintf("v%d", id)
	}
	instruction, ok := k.defOf(id)
	if !ok {
		return fmt.Sprintf("v%d", id)
	}
	visiting[id] = true
	defer delete(visiting, id)
	var out string
	switch instruction.Kind {
	case core.OpConstant:
		if len(instruction.Operands) == 0 {
			out = ""
		} else {
			out = fmt.Sprintf("const:%x", literalUint64(instruction.Operands[0].Literal))
		}
	case core.OpCopy:
		if len(instruction.Operands) == 0 {
			out = ""
		} else {
			out = k.operandKey(instruction.Operands[0], depth, visiting)
		}
	case core.OpAdd:
		if len(instruction.Operands) < 2 {
			out = ""
		} else {
			out = foldLongKey(fmt.Sprintf("add(%s,%s)",
				k.operandKey(instruction.Operands[0], depth, visiting),
				k.operandKey(instruction.Operands[1], depth, visiting)))
		}
	case core.OpSub:
		// A frame-relative address is built by subtracting the offset from the base,
		// and a memory slot is identified by the expression that produces it. Without
		// this case two accesses to the same slot look unrelated.
		if len(instruction.Operands) < 2 {
			out = ""
		} else {
			out = foldLongKey(fmt.Sprintf("sub(%s,%s)",
				k.operandKey(instruction.Operands[0], depth, visiting),
				k.operandKey(instruction.Operands[1], depth, visiting)))
		}
	case core.OpReadRegister:
		if len(instruction.Operands) == 0 {
			out = ""
		} else {
			out = "reg:" + instruction.Operands[0].Name
		}
	case core.OpIntrinsic:
		if len(instruction.Operands) == 0 {
			out = ""
		} else {
			key := "intrinsic:" + instruction.Operands[0].Name
			for _, operand := range instruction.Operands[1:] {
				if operand.Kind == core.OperandValue || operand.Kind == core.OperandConstant {
					key += "(" + k.operandKey(operand, depth, visiting) + ")"
				}
			}
			out = foldLongKey(key)
		}
	default:
		out = fmt.Sprintf("v%d", id)
	}
	k.memo[id] = out
	return out
}
