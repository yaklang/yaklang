package reify

import (
	"context"
	"encoding/binary"
	"fmt"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
)

// JumpTable is one switch dispatch table recovered from a jump through memory.
// A table stores either absolute targets (position-dependent images) or signed
// offsets from Base (position-independent images); Relative states which one.
type JumpTable struct {
	Site         uint64   `json:"site"`
	Base         uint64   `json:"base"`
	EntrySize    int      `json:"entry_size"`
	Relative     bool     `json:"relative,omitempty"`
	Function     uint64   `json:"function"`
	FunctionName string   `json:"function_name,omitempty"`
	Entries      []uint64 `json:"entries"`
	Truncated    bool     `json:"truncated,omitempty"`
	Note         string   `json:"note,omitempty"`
}

// JumpTables recovers the switch dispatch tables of the named functions, or of
// every discovered function when no name is given. A name accepts a symbol, a
// sub_0xADDR pseudo-name or @0xADDR.
//
// The table base is read from the address computation that feeds the load, so
// the caller does not have to supply it. Only entries whose target lands in an
// executable range are kept; a table with fewer than two such targets is not a
// dispatch table and is not reported.
func JumpTables(ctx context.Context, artifact *core.Artifact, names ...string) ([]JumpTable, error) {
	if artifact == nil {
		return nil, fmt.Errorf("jump tables: nil artifact")
	}
	if artifact.Parser == nil {
		return nil, fmt.Errorf("jump tables: %w", core.ErrNoParser)
	}
	functions, registers, err := lowIRFunctions(ctx, artifact, names)
	if err != nil {
		return nil, err
	}
	var tables []JumpTable
	for _, function := range functions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		tables = append(tables, functionJumpTables(artifact, registers, function)...)
	}
	sort.SliceStable(tables, func(i, j int) bool { return tables[i].Site < tables[j].Site })
	return tables, nil
}

// lowIRFunctions decodes the requested functions. It is the shared entry point
// for the analyses that walk LowIR directly. The batch path keeps the
// memory ceiling low when the caller asks for every function.
func lowIRFunctions(ctx context.Context, artifact *core.Artifact, names []string) ([]core.Function, core.RegisterModel, error) {
	var functions []core.Function
	registers := core.RegisterModel{}
	if len(names) > 0 {
		for _, name := range names {
			parsed, err := asm2lowir.Parse(ctx, artifact, asm2lowir.WithFunction(name))
			if err != nil {
				return nil, registers, fmt.Errorf("lowir: %s: %w", name, err)
			}
			functions = append(functions, parsed.IR.Functions...)
			registers = parsed.IR.Registers
		}
		return functions, registers, nil
	}
	boundaries, _, err := asm2lowir.Discover(artifact, asm2lowir.WithAll())
	if err != nil {
		return nil, registers, err
	}
	const batch = 64
	for start := 0; start < len(boundaries); start += batch {
		end := start + batch
		if end > len(boundaries) {
			end = len(boundaries)
		}
		parsed, err := asm2lowir.ParseBatch(ctx, artifact, boundaries, start, end, core.FunctionID(start+1))
		if err != nil {
			return nil, registers, err
		}
		functions = append(functions, parsed.IR.Functions...)
		registers = parsed.IR.Registers
	}
	return functions, registers, nil
}

// functionJumpTables resolves every indirect jump of one function.
func functionJumpTables(artifact *core.Artifact, registers core.RegisterModel, function core.Function) []JumpTable {
	index := indexLowIR(registers, function)
	var tables []JumpTable
	for _, block := range function.Blocks {
		for position, instruction := range block.Instructions {
			if instruction.Kind != core.OpJump {
				continue
			}
			target, ok := singleValueOperand(instruction)
			if !ok {
				continue
			}
			probe := jumpTableProbe{}
			if !index.trace(target, position, &probe, 0) {
				continue
			}
			if probe.base == 0 || probe.entryBits == 0 {
				continue
			}
			table := JumpTable{
				Site:         instruction.Address,
				Base:         probe.base,
				EntrySize:    int(probe.entryBits) / 8,
				Relative:     probe.relative,
				Function:     function.Address,
				FunctionName: function.Name,
			}
			if table.EntrySize <= 0 {
				continue
			}
			limit := index.switchBound(probe.base)
			table.Entries, table.Truncated = readJumpEntries(artifact, table, limit)
			if len(table.Entries) < 2 {
				continue
			}
			tables = append(tables, table)
		}
	}
	return tables
}

// readJumpEntries maps each entry to an image address and stops at the first
// target that leaves an executable section: past the last case, a table is
// followed by unrelated data, and a stray value must not become a target.
func readJumpEntries(artifact *core.Artifact, table JumpTable, limit int) ([]uint64, bool) {
	if limit < 2 {
		limit = 4096
	}
	var order binary.ByteOrder = binary.LittleEndian
	if artifact.Target.ByteOrder == core.BigEndian {
		order = binary.BigEndian
	}
	entries := make([]uint64, 0, limit)
	for position := 0; position < limit; position++ {
		address := table.Base + uint64(position*table.EntrySize)
		region, err := artifact.RegionAt(address, uint64(table.EntrySize))
		if err != nil {
			return entries, position < limit-1
		}
		raw, err := artifact.Reader.Bytes(region.Offset, uint64(table.EntrySize))
		if err != nil || len(raw) < table.EntrySize {
			return entries, position < limit-1
		}
		var target uint64
		if table.Relative {
			if table.EntrySize == 4 {
				target = uint64(int64(int32(order.Uint32(raw))) + int64(table.Base))
			} else {
				target = uint64(int64(order.Uint64(raw)) + int64(table.Base))
			}
		} else if table.EntrySize == 4 {
			target = uint64(order.Uint32(raw))
		} else {
			target = order.Uint64(raw)
		}
		if _, err := artifact.ExecutableRegionAt(target, 1); err != nil {
			return entries, false
		}
		entries = append(entries, target)
	}
	return entries, true
}

// indexLowIR answers the two questions a table trace needs: which instruction
// defines a value, and which instruction last wrote a register in a block.
type lowIRIndex struct {
	function  core.Function
	registers core.RegisterModel
	defs      map[core.ValueID]valuePosition
	writers   map[core.BlockID]map[string][]int
	blockPos  map[core.BlockID]int
	preds     map[core.BlockID][]core.BlockID
}

type valuePosition struct {
	block    core.BlockID
	position int
}

func indexLowIR(registers core.RegisterModel, function core.Function) *lowIRIndex {
	index := &lowIRIndex{
		function:  function,
		registers: registers,
		defs:      map[core.ValueID]valuePosition{},
		writers:   map[core.BlockID]map[string][]int{},
		blockPos:  map[core.BlockID]int{},
		preds:     map[core.BlockID][]core.BlockID{},
	}
	for blockPosition, block := range function.Blocks {
		index.blockPos[block.ID] = blockPosition
		for position, instruction := range block.Instructions {
			for _, result := range instruction.Results {
				index.defs[result.ID] = valuePosition{block: block.ID, position: position}
			}
			for _, target := range instruction.Targets {
				index.addPredecessor(target, block.ID)
			}
			if instruction.Kind == core.OpWriteRegister {
				if name, ok := registerOperand(instruction); ok {
					name = index.canonical(name)
					registers := index.writers[block.ID]
					if registers == nil {
						registers = map[string][]int{}
						index.writers[block.ID] = registers
					}
					registers[name] = append(registers[name], position)
				}
			}
		}
	}
	return index
}

func (i *lowIRIndex) instruction(block core.BlockID, position int) (core.Instruction, bool) {
	blockPosition, ok := i.blockPos[block]
	if !ok {
		return core.Instruction{}, false
	}
	instructions := i.function.Blocks[blockPosition].Instructions
	if position < 0 || position >= len(instructions) {
		return core.Instruction{}, false
	}
	return instructions[position], true
}

// writer returns the last write of a register before position in the block.
// canonical folds a register alias (eax, edx, al) onto the 64-bit name the
// argument list uses, so a write and a read of the same register meet.
func (i *lowIRIndex) canonical(name string) string {
	if alias, ok := i.registers.AliasOf(name); ok {
		return alias.Name
	}
	return name
}

func (i *lowIRIndex) writer(block core.BlockID, register string, position int) (core.Instruction, bool) {
	positions := i.writers[block][i.canonical(register)]
	best := -1
	for _, candidate := range positions {
		if candidate < position && candidate > best {
			best = candidate
		}
	}
	if best < 0 {
		return core.Instruction{}, false
	}
	return i.instruction(block, best)
}

// constant resolves a value to a constant through copies, extension and a
// register write in the same block. It returns false as soon as the chain
// reaches something the trace cannot fold.
func (i *lowIRIndex) constant(value core.ValueID, depth int) (uint64, bool) {
	if depth > 32 {
		return 0, false
	}
	position, ok := i.defs[value]
	if !ok {
		return 0, false
	}
	instruction, ok := i.instruction(position.block, position.position)
	if !ok {
		return 0, false
	}
	switch instruction.Kind {
	case core.OpConstant:
		return literalValue(instruction)
	case core.OpCopy, core.OpSignExtend, core.OpZeroExtend, core.OpTruncate:
		if operand, ok := valueOperand(instruction, 0); ok {
			return i.constant(operand, depth+1)
		}
	case core.OpReadRegister:
		if name, ok := registerOperand(instruction); ok {
			writer, ok := i.writer(position.block, name, position.position)
			if !ok {
				return 0, false
			}
			if written, ok := valueOperand(writer, 1); ok {
				return i.constant(written, depth+1)
			}
		}
	}
	return 0, false
}

// numeric resolves a value to a number: either a constant or an address whose
// bytes the image already holds. Only the constant form is needed by a table
// trace, so this is the same fold with a clearer name at the call site.
func (i *lowIRIndex) numeric(operand core.Operand) (uint64, bool) {
	if operand.Kind == core.OperandConstant {
		return literalOperand(operand), true
	}
	if operand.Kind != core.OperandValue {
		return 0, false
	}
	return i.constant(operand.Value, 0)
}

// jumpTableProbe accumulates the facts one trace discovers.
type jumpTableProbe struct {
	base      uint64
	stride    uint64
	entryBits uint16
	relative  bool
	seenLoad  bool
}

// trace walks from a jump operand to the table base. The path is short: a copy
// of a load, or a load added to the base. relative must be decided above the
// load, because below it every add is an address computation.
func (i *lowIRIndex) trace(value core.ValueID, position int, probe *jumpTableProbe, depth int) bool {
	if depth > 48 {
		return false
	}
	def, ok := i.defs[value]
	if !ok {
		return false
	}
	instruction, ok := i.instruction(def.block, def.position)
	if !ok {
		return false
	}
	switch instruction.Kind {
	case core.OpConstant:
		if literal, ok := literalValue(instruction); ok && probe.base == 0 {
			probe.base = literal
		}
		return true
	case core.OpCopy, core.OpSignExtend, core.OpZeroExtend, core.OpTruncate:
		if operand, ok := valueOperand(instruction, 0); ok {
			return i.trace(operand, position, probe, depth+1)
		}
	case core.OpReadRegister:
		if name, ok := registerOperand(instruction); ok {
			writer, ok := i.writer(def.block, name, def.position)
			if !ok {
				// The index is a parameter or a value from another block. The
				// base and the entry width are already known, so the trace
				// ends here instead of failing.
				return probe.base != 0 && probe.entryBits != 0
			}
			if written, ok := valueOperand(writer, 1); ok {
				return i.trace(written, def.position, probe, depth+1)
			}
		}
	case core.OpLoad:
		if len(instruction.Results) > 0 && probe.entryBits == 0 {
			probe.entryBits = instruction.Results[0].Type.Bits
		}
		probe.seenLoad = true
		if operand, ok := valueOperand(instruction, 0); ok {
			return i.trace(operand, position, probe, depth+1)
		}
	case core.OpMul:
		left, leftOK := valueOperand(instruction, 0)
		right, rightOK := valueOperand(instruction, 1)
		if leftOK && rightOK {
			if constant, ok := i.operandConstant(instruction, 1); ok {
				probe.stride = constant
				return i.trace(left, position, probe, depth+1)
			}
			if constant, ok := i.operandConstant(instruction, 0); ok {
				probe.stride = constant
				return i.trace(right, position, probe, depth+1)
			}
		}
	case core.OpAdd:
		left, right := instruction.Operands[0], instruction.Operands[len(instruction.Operands)-1]
		leftValue, leftOK := left.Value, left.Kind == core.OperandValue
		rightValue, rightOK := right.Value, right.Kind == core.OperandValue
		if !probe.seenLoad {
			// Above the load this add either combines a loaded entry with the
			// table base (relative table) or is already the address sum.
			if leftOK && rightOK {
				if value, ok := i.numeric(right); ok && i.reachesLoad(leftValue, 0) {
					probe.base, probe.relative = value, true
					return i.trace(leftValue, position, probe, depth+1)
				}
				if value, ok := i.numeric(left); ok && i.reachesLoad(rightValue, 0) {
					probe.base, probe.relative = value, true
					return i.trace(rightValue, position, probe, depth+1)
				}
			}
		}
		if value, ok := i.numeric(left); ok {
			probe.base = value
			if rightOK {
				return i.trace(rightValue, position, probe, depth+1)
			}
			return true
		}
		if value, ok := i.numeric(right); ok {
			probe.base = value
			if leftOK {
				return i.trace(leftValue, position, probe, depth+1)
			}
			return true
		}
		if leftOK {
			return i.trace(leftValue, position, probe, depth+1)
		}
	}
	return probe.base != 0 && probe.entryBits != 0
}

// reachesLoad reports whether a value is the loaded table entry, possibly
// behind a copy or a sign extension.
func (i *lowIRIndex) reachesLoad(value core.ValueID, depth int) bool {
	if depth > 8 {
		return false
	}
	def, ok := i.defs[value]
	if !ok {
		return false
	}
	instruction, ok := i.instruction(def.block, def.position)
	if !ok {
		return false
	}
	switch instruction.Kind {
	case core.OpLoad:
		return true
	case core.OpCopy, core.OpSignExtend, core.OpZeroExtend, core.OpTruncate:
		if operand, ok := valueOperand(instruction, 0); ok {
			return i.reachesLoad(operand, depth+1)
		}
	case core.OpReadRegister:
		if name, ok := registerOperand(instruction); ok {
			writer, ok := i.writer(def.block, name, def.position)
			if !ok {
				return false
			}
			if written, ok := valueOperand(writer, 1); ok {
				return i.reachesLoad(written, depth+1)
			}
		}
	}
	return false
}

// switchBound recovers the entry count from the compare that guards the jump:
// cmp index, K followed by ja default means K+1 entries. Without a usable
// compare the reader falls back to the executable-range stop.
func (i *lowIRIndex) switchBound(base uint64) int {
	best := 0
	for _, block := range i.function.Blocks {
		for _, instruction := range block.Instructions {
			if instruction.Kind != core.OpIntrinsic || len(instruction.Operands) < 3 {
				continue
			}
			name := instruction.Operands[0].Name
			if !strings.Contains(name, "cmp") {
				continue
			}
			value, ok := i.operandConstant(instruction, 2)
			if !ok || value < 1 || value > 255 {
				continue
			}
			count := int(value) + 1
			if best == 0 || count < best {
				best = count
			}
		}
	}
	if best < 2 || base == 0 {
		return 0
	}
	return best
}

func (i *lowIRIndex) operandConstant(instruction core.Instruction, index int) (uint64, bool) {
	if index < 0 || index >= len(instruction.Operands) {
		return 0, false
	}
	return i.numeric(instruction.Operands[index])
}

func singleValueOperand(instruction core.Instruction) (core.ValueID, bool) {
	for _, operand := range instruction.Operands {
		if operand.Kind == core.OperandValue {
			return operand.Value, true
		}
	}
	return 0, false
}

func valueOperand(instruction core.Instruction, index int) (core.ValueID, bool) {
	if index < 0 || index >= len(instruction.Operands) {
		return 0, false
	}
	operand := instruction.Operands[index]
	if operand.Kind != core.OperandValue {
		return 0, false
	}
	return operand.Value, true
}

func registerOperand(instruction core.Instruction) (string, bool) {
	if len(instruction.Operands) == 0 {
		return "", false
	}
	operand := instruction.Operands[0]
	if operand.Kind != core.OperandRegister || operand.Name == "" {
		return "", false
	}
	return operand.Name, true
}

func literalValue(instruction core.Instruction) (uint64, bool) {
	if len(instruction.Operands) == 0 {
		return 0, false
	}
	return literalOperand(instruction.Operands[0]), true
}

func literalOperand(operand core.Operand) uint64 {
	if len(operand.Literal) == 0 {
		return 0
	}
	var value uint64
	for shift := len(operand.Literal) - 1; shift >= 0; shift-- {
		value = value<<8 | uint64(operand.Literal[shift])
	}
	return value
}

func (i *lowIRIndex) addPredecessor(block, predecessor core.BlockID) {
	for _, existing := range i.preds[block] {
		if existing == predecessor {
			return
		}
	}
	i.preds[block] = append(i.preds[block], predecessor)
}

// registerAt resolves the value a register holds at one point. Arguments are
// often materialized in a predecessor block, so a miss in this block walks the
// single predecessor; a block with several predecessors is left unresolved
// because the value would depend on which edge was taken.
func (i *lowIRIndex) registerAt(block core.BlockID, position int, register string, depth int) (core.ValueID, bool) {
	if writer, ok := i.writer(block, register, position); ok {
		return valueOperand(writer, 1)
	}
	if depth >= 4 {
		return 0, false
	}
	predecessors := i.preds[block]
	if len(predecessors) != 1 {
		return 0, false
	}
	previous := predecessors[0]
	blockPosition, ok := i.blockPos[previous]
	if !ok {
		return 0, false
	}
	return i.registerAt(previous, len(i.function.Blocks[blockPosition].Instructions), register, depth+1)
}
