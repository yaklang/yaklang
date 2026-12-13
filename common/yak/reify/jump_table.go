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
	if ctx == nil {
		ctx = context.Background()
	}
	if artifact == nil {
		return nil, fmt.Errorf("jump tables: nil artifact")
	}
	if artifact.Parser == nil {
		return nil, fmt.Errorf("jump tables: %w", core.ErrNoParser)
	}
	var tables []JumpTable
	err := forEachLowIRBatch(ctx, artifact, names, []asm2lowir.Option{asm2lowir.WithRawIndirectJumps()}, func(functions []core.Function, registers core.RegisterModel) error {
		for _, function := range functions {
			if err := ctx.Err(); err != nil {
				return err
			}
			tables = append(tables, functionJumpTables(artifact, registers, function)...)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(tables, func(i, j int) bool { return tables[i].Site < tables[j].Site })
	return tables, nil
}

// forEachLowIRBatch decodes functions in bounded 64-function batches and invokes
// fn on each batch immediately so full-binary analyses never retain every
// decoded LowIR function in memory simultaneously.
func forEachLowIRBatch(ctx context.Context, artifact *core.Artifact, names []string, extra []asm2lowir.Option, fn func([]core.Function, core.RegisterModel) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(names) > 0 {
		for _, name := range names {
			if err := ctx.Err(); err != nil {
				return err
			}
			opts := append([]asm2lowir.Option{asm2lowir.WithFunction(name)}, extra...)
			parsed, err := asm2lowir.Parse(ctx, artifact, opts...)
			if err != nil {
				return fmt.Errorf("lowir: %s: %w", name, err)
			}
			if err := fn(parsed.IR.Functions, parsed.IR.Registers); err != nil {
				return err
			}
		}
		return nil
	}
	boundaries, _, err := asm2lowir.DiscoverContext(ctx, artifact, asm2lowir.WithAll())
	if err != nil {
		return err
	}
	const batch = 64
	for start := 0; start < len(boundaries); start += batch {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := start + batch
		if end > len(boundaries) {
			end = len(boundaries)
		}
		parsed, err := asm2lowir.ParseBatch(ctx, artifact, boundaries, start, end, core.FunctionID(start+1), extra...)
		if err != nil {
			return err
		}
		if err := fn(parsed.IR.Functions, parsed.IR.Registers); err != nil {
			return err
		}
	}
	return nil
}

// lowIRFunctions decodes the requested functions. It is the shared entry point
// for the analyses that walk LowIR directly.
func lowIRFunctions(ctx context.Context, artifact *core.Artifact, names []string) ([]core.Function, core.RegisterModel, error) {
	return lowIRFunctionsWithOptions(ctx, artifact, names)
}

func lowIRFunctionsWithOptions(ctx context.Context, artifact *core.Artifact, names []string, extra ...asm2lowir.Option) ([]core.Function, core.RegisterModel, error) {
	var functions []core.Function
	registers := core.RegisterModel{}
	err := forEachLowIRBatch(ctx, artifact, names, extra, func(batchFuncs []core.Function, batchRegs core.RegisterModel) error {
		functions = append(functions, batchFuncs...)
		registers = batchRegs
		return nil
	})
	if err != nil {
		return nil, registers, err
	}
	return functions, registers, nil
}

// functionJumpTables resolves every indirect jump of one function.
func functionJumpTables(artifact *core.Artifact, registers core.RegisterModel, function core.Function) []JumpTable {
	index := indexLowIRWithArtifact(artifact, registers, function)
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
			if probe.entryBits == 0 {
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
			limit := index.switchBound(block.ID, position)
			if table.Base == 0 {
				entries, base, ok := index.chooseJumpTableBase(artifact, probe.baseRegister, table, limit)
				if !ok {
					continue
				}
				table.Base, table.Entries = base, entries
			} else {
				table.Entries, table.Truncated = readJumpEntries(artifact, table, limit)
			}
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
		switch table.EntrySize {
		case 1:
			if table.Relative {
				target = uint64(int64(int8(raw[0])) + int64(table.Base))
			} else {
				target = uint64(raw[0])
			}
		case 2:
			v := order.Uint16(raw)
			if table.Relative {
				target = uint64(int64(int16(v)) + int64(table.Base))
			} else {
				target = uint64(v)
			}
		case 4:
			v := order.Uint32(raw)
			if table.Relative {
				target = uint64(int64(int32(v)) + int64(table.Base))
			} else {
				target = uint64(v)
			}
		case 8:
			v := order.Uint64(raw)
			if table.Relative {
				target = uint64(int64(v) + int64(table.Base))
			} else {
				target = v
			}
		default:
			return entries, false
		}
		if _, err := artifact.ExecutableRegionAt(target, 1); err != nil {
			return entries, false
		}
		entries = append(entries, target)
	}
	return entries, false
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
	flows     map[string]map[core.BlockID]definitionState
}

type valuePosition struct {
	block    core.BlockID
	position int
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

// canonical folds a register alias (eax, edx, al) onto the 64-bit name the
// argument list uses, so a write and a read of the same register meet.
func (i *lowIRIndex) canonical(name string) string {
	if alias, ok := i.registers.AliasOf(name); ok {
		return alias.Name
	}
	return name
}

func indexLowIR(registers core.RegisterModel, function core.Function) *lowIRIndex {
	return indexLowIRWithArtifact(nil, registers, function)
}

// indexLowIRWithArtifact also drops the successor edges of a block that holds a
// call which never returns. Dead code after an error or fatal call otherwise
// looks like a normal path and makes a must-reaching analysis report a conflict
// for a register that is stable on every executable path.
func indexLowIRWithArtifact(artifact *core.Artifact, registers core.RegisterModel, function core.Function) *lowIRIndex {
	index := &lowIRIndex{
		function:  function,
		registers: registers,
		defs:      map[core.ValueID]valuePosition{},
		writers:   map[core.BlockID]map[string][]int{},
		blockPos:  map[core.BlockID]int{},
		preds:     map[core.BlockID][]core.BlockID{},
		flows:     map[string]map[core.BlockID]definitionState{},
	}
	for blockPosition, block := range function.Blocks {
		index.blockPos[block.ID] = blockPosition
		noreturn := false
		for position, instruction := range block.Instructions {
			for _, result := range instruction.Results {
				index.defs[result.ID] = valuePosition{block: block.ID, position: position}
			}
			if instruction.Kind == core.OpWriteRegister {
				if name, ok := registerOperand(instruction); ok {
					name = index.canonical(name)
					written := index.writers[block.ID]
					if written == nil {
						written = map[string][]int{}
						index.writers[block.ID] = written
					}
					written[name] = append(written[name], position)
				}
			}
			if instruction.Kind == core.OpCall && index.noreturnCall(artifact, block.ID, position, instruction) {
				noreturn = true
			}
		}
		if noreturn {
			continue
		}
		for _, instruction := range block.Instructions {
			for _, target := range instruction.Targets {
				index.addPredecessor(target, block.ID)
			}
		}
	}
	return index
}

// noreturnSymbols are libc and common project entry points that do not return.
// A name is only evidence, not proof: the table read still validates any base
// that this pruning makes reachable.
var noreturnSymbols = map[string]bool{
	"abort": true, "__assert_fail": true, "__fortify_fail": true,
	"__stack_chk_fail": true, "exit": true, "_exit": true, "_Exit": true,
	"err": true, "errx": true, "fatal": true, "fatalx": true, "die": true, "diex": true,
}

// noreturnCall reports whether one call ends the block. error() is conditional:
// glibc exits when its status argument is non-zero.
func (i *lowIRIndex) noreturnCall(artifact *core.Artifact, block core.BlockID, position int, instruction core.Instruction) bool {
	if artifact == nil || len(instruction.Operands) == 0 {
		return false
	}
	_, name, ok := directCallTarget(artifact, instruction)
	if !ok {
		return false
	}
	name = importName(name)
	if noreturnSymbols[name] {
		return true
	}
	if name != "error" {
		return false
	}
	// The first argument is the exit status.
	arguments := i.registers.Arguments
	if len(arguments) == 0 {
		arguments = defaultArgumentRegisters
	}
	best := -1
	for _, candidate := range i.writers[block][i.canonical(arguments[0])] {
		if candidate < position && candidate > best {
			best = candidate
		}
	}
	if best < 0 {
		return false
	}
	writer, ok := i.instruction(block, best)
	if !ok {
		return false
	}
	value, ok := valueOperand(writer, 1)
	if !ok {
		return false
	}
	status, ok := i.blockConstant(value, 0)
	return ok && status != 0
}

// blockConstant folds a value defined in the current block before the index has
// built reaching definitions. It does not follow registers from other blocks.
func (i *lowIRIndex) blockConstant(value core.ValueID, depth int) (uint64, bool) {
	if depth > 8 {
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
			return i.blockConstant(operand, depth+1)
		}
	case core.OpAdd, core.OpSub:
		left, leftOK := valueOperand(instruction, 0)
		right, rightOK := valueOperand(instruction, 1)
		if leftOK && rightOK {
			leftValue, leftDone := i.blockConstant(left, depth+1)
			rightValue, rightDone := i.blockConstant(right, depth+1)
			if leftDone && rightDone {
				if instruction.Kind == core.OpAdd {
					return leftValue + rightValue, true
				}
				return leftValue - rightValue, true
			}
		}
	}
	return 0, false
}

// definitionState is the answer to "which write of a register reaches this
// point" at a block boundary. definitionTop is the neutral element of the
// meet. definitionConflict means the join has no single reaching write, so the
// value is ambiguous.
type definitionState struct {
	kind uint8
	def  valuePosition
}

const (
	definitionTop uint8 = iota
	definitionOne
	definitionConflict
)

func meetDefinition(left, right definitionState) definitionState {
	if left.kind == definitionTop {
		return right
	}
	if right.kind == definitionTop {
		return left
	}
	if left.kind == definitionConflict || right.kind == definitionConflict {
		return definitionState{kind: definitionConflict}
	}
	if left.def == right.def {
		return left
	}
	return definitionState{kind: definitionConflict}
}

// reachingWriter returns the write of a register that reaches one point. The
// last local write wins; otherwise the must-reaching state of the block is
// used. A conflict means a back edge can supply another value, and the caller
// must leave the base unresolved.
func (i *lowIRIndex) reachingWriter(block core.BlockID, position int, register string) (core.Instruction, bool) {
	name := i.canonical(register)
	best := -1
	for _, candidate := range i.writers[block][name] {
		if candidate < position && candidate > best {
			best = candidate
		}
	}
	if best >= 0 {
		return i.instruction(block, best)
	}
	state := i.registerFlow(name)[block]
	if state.kind != definitionOne {
		return core.Instruction{}, false
	}
	return i.instruction(state.def.block, state.def.position)
}

// registerFlow runs a must-reaching-definition dataflow for one register. The
// transfer keeps the last write of a block, or the incoming state when the
// block does not write the register. Meet is intersection: one definition is
// kept only when every predecessor agrees on it.
func (i *lowIRIndex) registerFlow(register string) map[core.BlockID]definitionState {
	if flow, ok := i.flows[register]; ok {
		return flow
	}
	flow := make(map[core.BlockID]definitionState, len(i.function.Blocks))
	for _, block := range i.function.Blocks {
		flow[block.ID] = definitionState{kind: definitionTop}
	}
	if len(i.function.Blocks) > 0 {
		flow[i.function.Blocks[0].ID] = definitionState{kind: definitionConflict}
	}
	for pass := 0; pass <= len(i.function.Blocks); pass++ {
		changed := false
		for _, block := range i.function.Blocks {
			if block.ID == i.function.Blocks[0].ID {
				continue
			}
			predecessors := i.preds[block.ID]
			if len(predecessors) == 0 {
				continue
			}
			state := definitionState{kind: definitionTop}
			for _, predecessor := range predecessors {
				state = meetDefinition(state, i.blockOut(predecessor, flow[predecessor], register))
			}
			if state.kind == definitionTop || state == flow[block.ID] {
				continue
			}
			flow[block.ID] = state
			changed = true
		}
		if !changed {
			break
		}
	}
	i.flows[register] = flow
	return flow
}

func (i *lowIRIndex) blockOut(block core.BlockID, in definitionState, register string) definitionState {
	positions := i.writers[block][register]
	if len(positions) == 0 {
		return in
	}
	return definitionState{kind: definitionOne, def: valuePosition{block: block, position: positions[len(positions)-1]}}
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
	case core.OpAdd, core.OpSub:
		left, leftOK := valueOperand(instruction, 0)
		right, rightOK := valueOperand(instruction, 1)
		if !leftOK || !rightOK {
			return 0, false
		}
		leftValue, leftDone := i.constant(left, depth+1)
		rightValue, rightDone := i.constant(right, depth+1)
		if !leftDone || !rightDone {
			return 0, false
		}
		if instruction.Kind == core.OpAdd {
			return leftValue + rightValue, true
		}
		return leftValue - rightValue, true
	case core.OpReadRegister:
		if name, ok := registerOperand(instruction); ok {
			writer, ok := i.reachingWriter(position.block, position.position, name)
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
	// baseRegister records the base when its value is a register that the
	// trace cannot fold. The caller then tries every constant write to it and
	// keeps the one that forms a valid dispatch table.
	baseRegister string
}

// trace walks from a jump operand to the table base. The path is short: a copy
// of a load, or a load added to the base. relative must be decided above the
// load, because below it every add is an address computation.
func (i *lowIRIndex) trace(value core.ValueID, position int, probe *jumpTableProbe, depth int) bool {
	if depth > 48 {
		return false
	}
	// The base and the entry width are the only facts a table needs. Stop as
	// soon as both are known so the index computation of the load address is
	// not mistaken for a second, smaller base.
	if probe.base != 0 && probe.entryBits != 0 {
		return true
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
			writer, ok := i.reachingWriter(def.block, def.position, name)
			if !ok {
				// The index is a parameter or a value from another block. The
				// base and the entry width are already known, so the trace
				// ends here instead of failing.
				return probe.entryBits != 0 && (probe.base != 0 || probe.baseRegister != "")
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
				// The base is a register whose value is not a constant here.
				// Keep its name and let the caller try its definitions.
				if i.reachesLoad(leftValue, 0) {
					probe.baseRegister, probe.relative = i.registerName(rightValue), true
					return i.trace(leftValue, position, probe, depth+1)
				}
				if i.reachesLoad(rightValue, 0) {
					probe.baseRegister, probe.relative = i.registerName(leftValue), true
					return i.trace(rightValue, position, probe, depth+1)
				}
			}
		}
		if value, ok := i.numeric(left); ok {
			if probe.base == 0 {
				probe.base = value
			}
			if rightOK {
				return i.trace(rightValue, position, probe, depth+1)
			}
			return true
		}
		if value, ok := i.numeric(right); ok {
			if probe.base == 0 {
				probe.base = value
			}
			if leftOK {
				return i.trace(leftValue, position, probe, depth+1)
			}
			return true
		}
		if leftOK {
			return i.trace(leftValue, position, probe, depth+1)
		}
	}
	return probe.entryBits != 0 && (probe.base != 0 || probe.baseRegister != "")
}

// registerName follows copies and extensions back to the register a value
// reads. A base computed by other arithmetic stays unnamed.
func (i *lowIRIndex) registerName(value core.ValueID) string {
	for depth := 0; depth < 8; depth++ {
		position, ok := i.defs[value]
		if !ok {
			return ""
		}
		instruction, ok := i.instruction(position.block, position.position)
		if !ok {
			return ""
		}
		switch instruction.Kind {
		case core.OpReadRegister:
			name, _ := registerOperand(instruction)
			return name
		case core.OpCopy, core.OpSignExtend, core.OpZeroExtend, core.OpTruncate:
			operand, ok := valueOperand(instruction, 0)
			if !ok {
				return ""
			}
			value = operand
		default:
			return ""
		}
	}
	return ""
}

// chooseJumpTableBase tries every constant write to the base register and
// keeps the one whose bytes form a dispatch table. A register can carry many
// unrelated constants in one function (an option table, the environment); the
// stored entries distinguish the switch table. When the guard gives an entry
// count, only a base that yields that many executable entries is accepted.
// Candidates are tried in address order so the result is stable.
func (i *lowIRIndex) chooseJumpTableBase(artifact *core.Artifact, register string, template JumpTable, limit int) ([]uint64, uint64, bool) {
	if register == "" {
		return nil, 0, false
	}
	name := i.canonical(register)
	var candidates []uint64
	seen := map[uint64]bool{}
	for _, block := range i.function.Blocks {
		for _, position := range i.writers[block.ID][name] {
			instruction, ok := i.instruction(block.ID, position)
			if !ok {
				continue
			}
			value, ok := valueOperand(instruction, 1)
			if !ok {
				continue
			}
			constant, ok := i.constant(value, 0)
			if !ok || constant == 0 || seen[constant] {
				continue
			}
			seen[constant] = true
			candidates = append(candidates, constant)
		}
	}
	sort.Slice(candidates, func(a, b int) bool { return candidates[a] < candidates[b] })
	var best []uint64
	var bestBase uint64
	for _, base := range candidates {
		table := template
		table.Base = base
		entries, truncated := readJumpEntries(artifact, table, limit)
		if limit > 0 {
			if truncated || len(entries) != limit {
				continue
			}
			return entries, base, true
		}
		if len(entries) > len(best) {
			best, bestBase = entries, base
		}
	}
	if len(best) < 2 {
		return nil, 0, false
	}
	return best, bestBase, true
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
// cmp index, K followed by ja default means K+1 entries. The compare usually
// sits at the end of the predecessor block, so the search starts in the jump
// block and then follows a single-predecessor chain. Without a usable compare
// the reader falls back to a function-wide compare and then to the
// executable-range stop.
func (i *lowIRIndex) switchBound(block core.BlockID, position int) int {
	seen := map[core.BlockID]bool{}
	current, currentPosition := block, position
	for depth := 0; depth < 8; depth++ {
		if count, ok := i.blockBound(current, currentPosition); ok {
			return count
		}
		seen[current] = true
		predecessors := i.preds[current]
		if len(predecessors) != 1 || seen[predecessors[0]] {
			break
		}
		current = predecessors[0]
		blockPosition, ok := i.blockPos[current]
		if !ok {
			break
		}
		currentPosition = len(i.function.Blocks[blockPosition].Instructions)
	}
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
	if best < 2 {
		return 0
	}
	return best
}

// blockBound scans one block backwards for a compare against an immediate.
func (i *lowIRIndex) blockBound(block core.BlockID, position int) (int, bool) {
	blockPosition, ok := i.blockPos[block]
	if !ok {
		return 0, false
	}
	instructions := i.function.Blocks[blockPosition].Instructions
	if position > len(instructions) {
		position = len(instructions)
	}
	for index := position - 1; index >= 0; index-- {
		instruction := instructions[index]
		if instruction.Kind != core.OpIntrinsic || len(instruction.Operands) < 2 {
			continue
		}
		if !strings.Contains(instruction.Operands[0].Name, "cmp") {
			continue
		}
		for operand := 1; operand < len(instruction.Operands); operand++ {
			value, ok := i.operandConstant(instruction, operand)
			if !ok {
				continue
			}
			if value < 1 || value > 1<<20 {
				continue
			}
			return int(value) + 1, true
		}
	}
	return 0, false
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
