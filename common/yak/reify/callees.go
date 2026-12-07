package reify

import (
	"context"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
)

// maxCalleeFunctions bounds the one-level call expansion so a recursive or
// heavily connected program does not turn a focused struct scan into a whole-
// binary lift.
const maxCalleeFunctions = 64

// maxCalleeDepth bounds the recursive call expansion. Two or three levels
// cover the common factory and helper chains; deeper expansion adds parse cost
// and unrelated heap types without a focused benefit.
const maxCalleeDepth = 4

// expandCallees appends the bodies of direct callees to a function-scoped
// LowIR. Struct recovery needs a callee body to see a parameter that points at
// the caller's frame aggregate.
func expandCallees(ctx context.Context, artifact *core.Artifact, parsed *asm2lowir.Result) error {
	if parsed == nil || parsed.IR == nil {
		return nil
	}
	seen := make(map[string]bool)
	depth := make(map[string]int)
	// Frame-addressed callees expose a caller aggregate through a parameter.
	// A pointer can also come back as a return value, so candidates are checked
	// after parsing; the LowIR call node does not carry the callee return type.
	frameTargets := make(map[string]bool)
	for _, name := range frameCallTargets(parsed.IR) {
		frameTargets[name] = true
	}
	queue := callTargetNames(parsed.IR)
	for len(queue) > 0 && len(seen) < maxCalleeFunctions {
		name := queue[0]
		queue = queue[1:]
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		level := depth[name]
		callee, err := asm2lowir.Parse(ctx, artifact, asm2lowir.WithFunction(name))
		if err != nil || callee == nil || callee.IR == nil {
			continue
		}
		if !frameTargets[name] && !returnsPointer(callee.IR) && !writesGlobal(callee.IR) {
			continue
		}
		mergeLowIR(parsed.IR, callee.IR)
		for _, nested := range frameCallTargets(callee.IR) {
			frameTargets[nested] = true
		}
		// Follow the callee's direct calls too. A pointer may be returned
		// through more than one helper; maxCalleeFunctions still bounds the
		// expansion, so this stays a focused scan rather than a whole binary.
		if level < maxCalleeDepth {
			for _, nested := range callTargetNames(callee.IR) {
				if _, ok := depth[nested]; !ok {
					depth[nested] = level + 1
				}
				queue = append(queue, nested)
			}
		}
	}
	return nil
}

// returnsPointer reports whether a callee publishes a pointer through its
// return register or a return instruction. The check is local to the callee
// LowIR, so a focused scan does not need a full type or call-graph pass.
func returnsPointer(ir *core.LowIR) bool {
	if ir == nil {
		return false
	}
	returnRegister := strings.ToLower(ir.Registers.Return)
	for _, function := range ir.Functions {
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				switch instruction.Kind {
				case core.OpWriteRegister:
					if len(instruction.Operands) < 2 || instruction.Operands[0].Kind != core.OperandRegister {
						continue
					}
					if strings.ToLower(instruction.Operands[0].Name) == returnRegister && instruction.Operands[1].Type.Kind == core.TypePointer {
						return true
					}
				case core.OpReturn:
					for _, operand := range instruction.Operands {
						if operand.Type.Kind == core.TypePointer {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// writesGlobal reports a store to an absolute address. A factory can publish a
// static global through an integer return value, so a pointer-typed return is
// not the only sign that the callee owns the recovered object.
func writesGlobal(ir *core.LowIR) bool {
	if ir == nil {
		return false
	}
	for _, function := range ir.Functions {
		defs := make(map[core.ValueID]core.Operand)
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				if len(instruction.Results) == 1 && len(instruction.Operands) == 1 {
					defs[instruction.Results[0].ID] = instruction.Operands[0]
				}
			}
		}
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				if instruction.Kind != core.OpStore || len(instruction.Operands) == 0 {
					continue
				}
				address := instruction.Operands[0]
				if address.Kind == core.OperandConstant && address.Type.Kind == core.TypePointer {
					return true
				}
				if address.Kind == core.OperandValue {
					if constant, ok := defs[address.Value]; ok && constant.Kind == core.OperandConstant && constant.Type.Kind == core.TypePointer {
						return true
					}
				}
			}
		}
	}
	return false
}

func callTargetNames(ir *core.LowIR) []string {
	var names []string
	for _, function := range ir.Functions {
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				if instruction.Kind != core.OpCall {
					continue
				}
				for _, operand := range instruction.Operands {
					if operand.Kind == core.OperandSymbol && operand.Name != "" {
						names = append(names, operand.Name)
					}
				}
			}
		}
	}
	return names
}

// mergeLowIR renumbers the appended function, block and value IDs so the
// resulting program has one global ID space.
func mergeLowIR(dst, src *core.LowIR) {
	if dst == nil || src == nil {
		return
	}
	var functionBase, blockBase, valueBase uint64
	for _, function := range dst.Functions {
		if uint64(function.ID) > functionBase {
			functionBase = uint64(function.ID)
		}
		for _, block := range function.Blocks {
			if uint64(block.ID) > blockBase {
				blockBase = uint64(block.ID)
			}
			for _, instruction := range block.Instructions {
				for _, result := range instruction.Results {
					if uint64(result.ID) > valueBase {
						valueBase = uint64(result.ID)
					}
				}
				for _, operand := range instruction.Operands {
					if operand.Kind == core.OperandValue && uint64(operand.Value) > valueBase {
						valueBase = uint64(operand.Value)
					}
				}
			}
		}
	}
	for index := range src.Functions {
		function := src.Functions[index]
		function.ID += core.FunctionID(functionBase)
		for blockIndex := range function.Blocks {
			block := &function.Blocks[blockIndex]
			block.ID += core.BlockID(blockBase)
			for instructionIndex := range block.Instructions {
				instruction := &block.Instructions[instructionIndex]
				for targetIndex := range instruction.Targets {
					instruction.Targets[targetIndex] += core.BlockID(blockBase)
				}
				for operandIndex := range instruction.Operands {
					if instruction.Operands[operandIndex].Kind == core.OperandValue {
						instruction.Operands[operandIndex].Value += core.ValueID(valueBase)
					}
				}
				for resultIndex := range instruction.Results {
					instruction.Results[resultIndex].ID += core.ValueID(valueBase)
				}
			}
		}
		dst.Functions = append(dst.Functions, function)
	}
}

// frameCallTargets lists callees that receive a frame-derived argument. The
// callee can then expose the caller's stack aggregate through its parameter;
// heap-only callees add unrelated types and are left out of a focused scan.
func frameCallTargets(ir *core.LowIR) []string {
	argumentRegisters := ir.Registers.Arguments
	if len(argumentRegisters) == 0 {
		argumentRegisters = []string{"rdi", "rsi", "rdx", "rcx", "r8", "r9", "x0", "x1", "x2", "x3", "x4", "x5", "x6", "x7"}
	}
	var names []string
	for _, function := range ir.Functions {
		derived := frameDerivedValues(function)
		registerValues := make(map[string]core.ValueID)
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				switch instruction.Kind {
				case core.OpWriteRegister:
					if len(instruction.Operands) >= 2 && instruction.Operands[0].Kind == core.OperandRegister && instruction.Operands[1].Kind == core.OperandValue {
						registerValues[strings.ToLower(instruction.Operands[0].Name)] = instruction.Operands[1].Value
					}
				case core.OpCall:
					frameArgument := false
					for _, register := range argumentRegisters {
						if value, ok := registerValues[strings.ToLower(register)]; ok && derived[value] {
							frameArgument = true
							break
						}
					}
					if !frameArgument {
						continue
					}
					for _, operand := range instruction.Operands {
						if operand.Kind == core.OperandSymbol && operand.Name != "" {
							names = append(names, operand.Name)
						}
					}
				}
			}
		}
	}
	return names
}

func frameDerivedValues(function core.Function) map[core.ValueID]bool {
	derived := make(map[core.ValueID]bool)
	registerDerived := make(map[string]bool)
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			switch instruction.Kind {
			case core.OpReadRegister:
				if len(instruction.Operands) == 0 {
					continue
				}
				name := strings.ToLower(strings.TrimPrefix(instruction.Operands[0].Name, "%"))
				derivedRegister := false
				switch name {
				case "sp", "esp", "rsp", "bp", "ebp", "rbp", "fp", "s8", "x29", "r11", "r15", "x2", "x8", "r1", "r3", "r22":
					derivedRegister = true
				}
				if registerDerived[name] {
					derivedRegister = true
				}
				if derivedRegister {
					for _, result := range instruction.Results {
						derived[result.ID] = true
					}
				}
			case core.OpWriteRegister:
				if len(instruction.Operands) < 2 || instruction.Operands[0].Kind != core.OperandRegister || instruction.Operands[1].Kind != core.OperandValue {
					continue
				}
				name := strings.ToLower(strings.TrimPrefix(instruction.Operands[0].Name, "%"))
				registerDerived[name] = derived[instruction.Operands[1].Value]
			case core.OpAdd, core.OpSub, core.OpCopy, core.OpZeroExtend, core.OpSignExtend, core.OpTruncate:
				hasDerived := false
				for _, operand := range instruction.Operands {
					if operand.Kind == core.OperandValue && derived[operand.Value] {
						hasDerived = true
						break
					}
				}
				if hasDerived {
					for _, result := range instruction.Results {
						derived[result.ID] = true
					}
				}
			}
		}
	}
	return derived
}
