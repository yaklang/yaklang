package reify

import (
	"context"
	"encoding/binary"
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
	// A global passed as a pointer argument exposes no frame address and no
	// absolute store inside the callee itself. The caller's constant argument is
	// the only sign that the callee writes the recovered object.
	globalTargets := make(map[string]bool)
	for _, name := range absoluteCallTargets(parsed.IR) {
		globalTargets[name] = true
	}
	// A reader contributes a trailing field, but expanding every reader of any
	// global pulls in unrelated callees. Track the address ranges some included
	// callee has written; a reader is only added when it observes one of them.
	var writtenRanges []addressRange
	writtenRanges = append(writtenRanges, storeRanges(artifact, parsed.IR)...)
	queue := callTargetNames(parsed.IR)
	retried := make(map[string]bool)
	parsedCallees := make(map[string]*asm2lowir.Result)
	for len(queue) > 0 && len(seen) < maxCalleeFunctions {
		name := queue[0]
		queue = queue[1:]
		if name == "" || seen[name] {
			continue
		}
		callee, ok := parsedCallees[name]
		if !ok {
			var err error
			callee, err = asm2lowir.Parse(ctx, artifact, asm2lowir.WithFunction(name))
			if err != nil || callee == nil || callee.IR == nil {
				seen[name] = true
				continue
			}
			parsedCallees[name] = callee
		}
		include := frameTargets[name] || globalTargets[name] || returnsPointer(callee.IR) || writesGlobal(callee.IR)
		if !include && readsRanges(callee.IR, writtenRanges) {
			include = true
		}
		if !include {
			if !retried[name] {
				retried[name] = true
				queue = append(queue, name)
			}
			continue
		}
		seen[name] = true
		level := depth[name]
		mergeLowIR(parsed.IR, callee.IR)
		writtenRanges = append(writtenRanges, storeRanges(artifact, callee.IR)...)
		for _, nested := range frameCallTargets(callee.IR) {
			frameTargets[nested] = true
		}
		for _, nested := range absoluteCallTargets(callee.IR) {
			globalTargets[nested] = true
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

// writesGlobal reports a store through an absolute address. A factory can
// publish a static global through an integer return value, so a pointer-typed
// return is not the only sign that the callee owns the recovered object. The
// address may travel through a register and a copy, as `mov $addr, %eax`
// followed by a store does.
func writesGlobal(ir *core.LowIR) bool {
	if ir == nil {
		return false
	}
	for _, function := range ir.Functions {
		if len(traceAbsoluteAddresses(function, core.OpStore)) > 0 {
			return true
		}
	}
	return false
}

// addressRange is the byte range of one global symbol.
type addressRange struct {
	start uint64
	end   uint64
}

// storeRanges resolves the absolute stores of a LowIR to symbol ranges. A
// stripped image has no size; the exact address is kept so a reader of the
// same slot still joins.
func storeRanges(artifact *core.Artifact, ir *core.LowIR) []addressRange {
	if ir == nil {
		return nil
	}
	var ranges []addressRange
	for _, function := range ir.Functions {
		for address := range traceAbsoluteAddresses(function, core.OpStore) {
			if artifact != nil && artifact.Image != nil {
				if entry, ok := artifact.Image.SymbolAt(address); ok && entry.Size > 0 {
					ranges = append(ranges, addressRange{start: entry.Address, end: entry.Address + entry.Size})
					continue
				}
			}
			ranges = append(ranges, addressRange{start: address, end: address + 1})
		}
	}
	return ranges
}

// readsRanges reports whether a LowIR loads from one of the tracked ranges.
func readsRanges(ir *core.LowIR, ranges []addressRange) bool {
	if ir == nil || len(ranges) == 0 {
		return false
	}
	for _, function := range ir.Functions {
		for address := range traceAbsoluteAddresses(function, core.OpLoad) {
			for _, candidate := range ranges {
				if address >= candidate.start && address < candidate.end {
					return true
				}
			}
		}
	}
	return false
}

// traceAbsoluteAddresses returns the absolute addresses one instruction kind
// accesses. A value is followed through constants, copies, width changes and
// register moves; small constants are not addresses.
func traceAbsoluteAddresses(function core.Function, kind core.Opcode) map[uint64]bool {
	known := make(map[core.ValueID]uint64)
	registers := make(map[string]uint64)
	found := make(map[uint64]bool)
	isAddress := func(value uint64) bool {
		return value >= 0x1000 && value <= 1<<40
	}
	valueOf := func(operand core.Operand) (uint64, bool) {
		switch operand.Kind {
		case core.OperandConstant:
			return uint64(literalInt64(operand.Literal)), true
		case core.OperandValue:
			value, ok := known[operand.Value]
			return value, ok
		}
		return 0, false
	}
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			switch instruction.Kind {
			case core.OpConstant:
				if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
					known[instruction.Results[0].ID] = uint64(literalInt64(instruction.Operands[0].Literal))
				}
			case core.OpCopy, core.OpZeroExtend, core.OpSignExtend, core.OpTruncate:
				if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
					if value, ok := valueOf(instruction.Operands[0]); ok {
						known[instruction.Results[0].ID] = value
					}
				}
			case core.OpAdd, core.OpSub:
				if len(instruction.Operands) == 2 && len(instruction.Results) == 1 {
					left, leftOK := valueOf(instruction.Operands[0])
					right, rightOK := valueOf(instruction.Operands[1])
					if leftOK && rightOK {
						if instruction.Kind == core.OpAdd {
							known[instruction.Results[0].ID] = left + right
						} else {
							known[instruction.Results[0].ID] = left - right
						}
					} else if leftOK && instruction.Kind == core.OpAdd {
						known[instruction.Results[0].ID] = left + right
					}
				}
			case core.OpReadRegister:
				if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
					if value, ok := registers[canonicalRegister(instruction.Operands[0].Name)]; ok {
						known[instruction.Results[0].ID] = value
					}
				}
			case core.OpWriteRegister:
				if len(instruction.Operands) == 2 && instruction.Operands[0].Kind == core.OperandRegister {
					name := canonicalRegister(instruction.Operands[0].Name)
					if value, ok := valueOf(instruction.Operands[1]); ok {
						registers[name] = value
					} else {
						delete(registers, name)
					}
				}
			case kind:
				if len(instruction.Operands) == 0 {
					continue
				}
				if value, ok := valueOf(instruction.Operands[0]); ok && isAddress(value) {
					found[value] = true
				}
			}
		}
	}
	return found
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
// canonicalRegister folds the width aliases of one x86 register into a single
// name. A value written to %eax is read back from %rax; without this step the
// absolute address is lost at the width change.
func canonicalRegister(name string) string {
	name = strings.ToLower(strings.TrimPrefix(name, "%"))
	switch name {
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
	case "ebp", "bp", "bpl":
		return "rbp"
	case "esp", "sp", "spl":
		return "rsp"
	}
	if len(name) >= 3 && name[0] == 'r' && name[1] >= '0' && name[1] <= '9' {
		switch name[len(name)-1] {
		case 'd', 'w', 'b':
			return name[:len(name)-1]
		}
	}
	return name
}

// absoluteCallTargets returns the direct callees that receive an absolute
// address in an argument register. A caller passes `g_one` to a setter this
// way; the callee writes through the parameter, so it has no absolute store of
// its own.
func absoluteCallTargets(ir *core.LowIR) []string {
	if ir == nil {
		return nil
	}
	argumentRegisters := ir.Registers.Arguments
	if len(argumentRegisters) == 0 {
		argumentRegisters = []string{"rdi", "rsi", "rdx", "rcx", "r8", "r9", "x0", "x1", "x2", "x3", "x4", "x5", "x6", "x7"}
	}
	var names []string
	for _, function := range ir.Functions {
		known := make(map[core.ValueID]uint64)
		registers := make(map[string]uint64)
		valueOf := func(operand core.Operand) (uint64, bool) {
			switch operand.Kind {
			case core.OperandConstant:
				return uint64(literalInt64(operand.Literal)), true
			case core.OperandValue:
				value, ok := known[operand.Value]
				return value, ok
			}
			return 0, false
		}
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				switch instruction.Kind {
				case core.OpConstant:
					if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
						known[instruction.Results[0].ID] = uint64(literalInt64(instruction.Operands[0].Literal))
					}
				case core.OpCopy, core.OpZeroExtend, core.OpSignExtend, core.OpTruncate:
					if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
						if value, ok := valueOf(instruction.Operands[0]); ok {
							known[instruction.Results[0].ID] = value
						}
					}
				case core.OpReadRegister:
					if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
						if value, ok := registers[canonicalRegister(instruction.Operands[0].Name)]; ok {
							known[instruction.Results[0].ID] = value
						}
					}
				case core.OpWriteRegister:
					if len(instruction.Operands) == 2 && instruction.Operands[0].Kind == core.OperandRegister {
						name := canonicalRegister(instruction.Operands[0].Name)
						if value, ok := valueOf(instruction.Operands[1]); ok {
							registers[name] = value
						} else {
							delete(registers, name)
						}
					}
				case core.OpCall:
					frameArgument := false
					for _, register := range argumentRegisters {
						if value, ok := registers[canonicalRegister(register)]; ok && value >= 0x1000 && value <= 1<<40 {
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
						registerValues[canonicalRegister(instruction.Operands[0].Name)] = instruction.Operands[1].Value
					}
				case core.OpCall:
					frameArgument := false
					for _, register := range argumentRegisters {
						if value, ok := registerValues[canonicalRegister(register)]; ok && derived[value] {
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
	// slotOf names the frame offset an address value denotes. A spill writes a
	// frame pointer to a slot; a later load from the same slot recovers it.
	slotOf := make(map[core.ValueID]int64)
	constOf := make(map[core.ValueID]int64)
	derivedSlots := make(map[int64]bool)
	isFrameRegister := func(name string) bool {
		switch name {
		case "sp", "esp", "rsp", "bp", "ebp", "rbp", "fp", "s8", "x29", "r11", "r15", "x2", "x8", "r1", "r3", "r22":
			return true
		}
		return false
	}
	setSlot := func(instruction core.Instruction, slot int64) {
		for _, result := range instruction.Results {
			slotOf[result.ID] = slot
		}
	}
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			switch instruction.Kind {
			case core.OpConstant:
				if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
					constOf[instruction.Results[0].ID] = literalInt64(instruction.Operands[0].Literal)
				}
			case core.OpReadRegister:
				if len(instruction.Operands) == 0 {
					continue
				}
				name := canonicalRegister(instruction.Operands[0].Name)
				derivedRegister := isFrameRegister(name)
				if registerDerived[name] {
					derivedRegister = true
				}
				if derivedRegister {
					for _, result := range instruction.Results {
						derived[result.ID] = true
					}
					if isFrameRegister(name) {
						setSlot(instruction, 0)
					}
				}
			case core.OpWriteRegister:
				if len(instruction.Operands) < 2 || instruction.Operands[0].Kind != core.OperandRegister || instruction.Operands[1].Kind != core.OperandValue {
					continue
				}
				name := canonicalRegister(instruction.Operands[0].Name)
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
				if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
					value := instruction.Operands[0].Value
					if slot, ok := slotOf[value]; ok {
						setSlot(instruction, slot)
					}
					if constant, ok := constOf[value]; ok {
						constOf[instruction.Results[0].ID] = constant
					}
				}
				if (instruction.Kind == core.OpAdd || instruction.Kind == core.OpSub) && len(instruction.Operands) == 2 {
					left, right := instruction.Operands[0].Value, instruction.Operands[1].Value
					if slot, ok := slotOf[left]; ok {
						if constant, ok := constOf[right]; ok {
							if instruction.Kind == core.OpSub {
								constant = -constant
							}
							setSlot(instruction, slot+constant)
						}
					} else if instruction.Kind == core.OpAdd {
						if slot, ok := slotOf[right]; ok {
							if constant, ok := constOf[left]; ok {
								setSlot(instruction, slot+constant)
							}
						}
					}
				}
			case core.OpStore:
				if len(instruction.Operands) >= 2 && derived[instruction.Operands[1].Value] {
					if slot, ok := slotOf[instruction.Operands[0].Value]; ok {
						derivedSlots[slot] = true
					}
				}
			case core.OpLoad:
				if len(instruction.Operands) == 0 {
					continue
				}
				if slot, ok := slotOf[instruction.Operands[0].Value]; ok && derivedSlots[slot] {
					for _, result := range instruction.Results {
						derived[result.ID] = true
					}
				}
			}
		}
	}
	return derived
}

// literalInt64 reads a constant literal. The parser stores it as up to eight
// little-endian bytes, the same encoding the converter uses.
func literalInt64(literal []byte) int64 {
	var buffer [8]byte
	copy(buffer[:], literal)
	return int64(binary.LittleEndian.Uint64(buffer[:]))
}
