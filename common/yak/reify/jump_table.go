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
	RelBase      uint64   `json:"rel_base,omitempty"`
	EntrySize    int      `json:"entry_size"`
	EntryShift   uint     `json:"entry_shift,omitempty"`
	Relative     bool     `json:"relative,omitempty"`
	Function     uint64   `json:"function"`
	FunctionName string   `json:"function_name,omitempty"`
	Entries      []uint64 `json:"entries"`
	Truncated    bool     `json:"truncated,omitempty"`
	Note         string   `json:"note,omitempty"`
	// Internal fields populated during LowIR recovery for CFG materialization.
	indexValue core.ValueID
	indexBits  uint16
	blockID    core.BlockID
	instPos    int
	// unsignedEntries marks Thumb-2 TBB/TBH tables, whose relative entries
	// are unsigned forward halfword counts.
	unsignedEntries bool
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
				RelBase:      probe.relBase,
				EntrySize:    int(probe.entryBits) / 8,
				EntryShift:   probe.entryShift,
				Relative:     probe.relative,
				Function:     function.Address,
				FunctionName: function.Name,
				indexValue:   probe.indexValue,
				indexBits:    probe.indexBits,
				blockID:      block.ID,
				instPos:      position,
			}
			if table.Base == 0 && table.RelBase != 0 {
				table.Base = table.RelBase
			}
			if artifact != nil && artifact.Target.Architecture == core.ArchARM && table.Relative &&
				(table.EntrySize == 1 || table.EntrySize == 2) && table.EntryShift == 1 {
				table.unsignedEntries = true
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
		limit = 65536
	}
	if limit > 65536 {
		limit = 65536
	}
	var order binary.ByteOrder = binary.LittleEndian
	if artifact.Target.ByteOrder == core.BigEndian {
		order = binary.BigEndian
	}
	relBase := table.RelBase
	if relBase == 0 {
		relBase = table.Base
	}
	var relocByAddr map[uint64]core.Relocation
	if artifact.Image != nil && len(artifact.Image.Relocations) > 0 {
		tableEnd := table.Base + uint64(limit*table.EntrySize)
		for _, r := range artifact.Image.RelocationsInRange(table.Base, tableEnd) {
			if r.Value != 0 {
				if relocByAddr == nil {
					relocByAddr = make(map[uint64]core.Relocation, 16)
				}
				relocByAddr[r.Address] = r
			}
		}
	}
	entries := make([]uint64, 0, min(limit, 1024))
	for position := 0; position < limit; position++ {
		address := table.Base + uint64(position*table.EntrySize)
		if rel, ok := relocByAddr[address]; ok {
			relTarget := rel.Value
			if table.Relative && isPCRelativeJumpReloc(rel.Type) {
				// In an unlinked ET_REL table, a PC-relative relocation at
				// address P = relBase + delta encodes S + A - P, so at runtime
				// relBase + (S + A - P) == (S + A) - (P - relBase).
				relTarget = uint64(int64(rel.Value) - int64(address-relBase))
			}
			if _, err := artifact.ExecutableRegionAt(relTarget, 1); err == nil {
				entries = append(entries, relTarget)
				continue
			}
		}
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
			if table.Relative && table.unsignedEntries {
				target = uint64(raw[0])<<table.EntryShift + relBase
			} else if table.Relative {
				target = uint64((int64(int8(raw[0])) << table.EntryShift) + int64(relBase))
			} else {
				target = uint64(raw[0])
			}
		case 2:
			v := order.Uint16(raw)
			if table.Relative && table.unsignedEntries {
				target = uint64(v)<<table.EntryShift + relBase
			} else if table.Relative {
				target = uint64((int64(int16(v)) << table.EntryShift) + int64(relBase))
			} else {
				target = uint64(v)
			}
		case 4:
			v := order.Uint32(raw)
			if table.Relative {
				target = uint64((int64(int32(v)) << table.EntryShift) + int64(relBase))
			} else {
				target = uint64(v)
			}
		case 8:
			v := order.Uint64(raw)
			if table.Relative {
				target = uint64((int64(v) << table.EntryShift) + int64(relBase))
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

func isPCRelativeJumpReloc(relType string) bool {
	switch relType {
	case "R_X86_64_PC32", "R_X86_64_PC64", "R_386_PC32",
		"R_AARCH64_PREL32", "R_AARCH64_PREL64", "R_ARM_REL32",
		"R_RISCV_32_PCREL", "R_LARCH_32_PCREL", "R_LARCH_64_PCREL",
		"R_PPC64_REL32", "R_PPC_REL32", "R_390_PC32":
		return true
	default:
		return strings.Contains(relType, "PC32") || strings.Contains(relType, "PCREL") || strings.Contains(relType, "PREL32")
	}
}

// indexLowIR answers the two questions a table trace needs: which instruction
// defines a value, and which instruction last wrote a register in a block.
type lowIRIndex struct {
	artifact  *core.Artifact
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
		artifact:  artifact,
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
	"abort": true, "_abort": true, "__assert_fail": true, "__assert_rtn": true,
	"__assert_perror_fail": true, "_assert": true, "_wassert": true,
	"__fortify_fail": true, "__chk_fail": true,
	"__stack_chk_fail": true, "__stack_chk_fail_local": true,
	"exit": true, "_exit": true, "_Exit": true, "quick_exit": true,
	"ExitProcess": true, "ExitThread": true, "FatalAppExitA": true, "FatalAppExitW": true,
	"_amsg_exit": true, "__fastfail": true, "__report_gsfailure": true,
	"thrd_exit": true, "pthread_exit": true,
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
	case core.OpShl, core.OpLShr, core.OpOr, core.OpAnd, core.OpXor:
		// RISC targets build addresses from immediate halves: lis/addis on
		// PowerPC and lui on MIPS shift a constant into the high bits.
		leftValue, leftDone := i.operandConstantDepth(instruction, 0, depth+1)
		rightValue, rightDone := i.operandConstantDepth(instruction, 1, depth+1)
		if !leftDone || !rightDone {
			return 0, false
		}
		var result uint64
		switch instruction.Kind {
		case core.OpShl:
			if rightValue >= 64 {
				return 0, false
			}
			result = leftValue << rightValue
		case core.OpLShr:
			if rightValue >= 64 {
				return 0, false
			}
			result = leftValue >> rightValue
		case core.OpOr:
			result = leftValue | rightValue
		case core.OpAnd:
			result = leftValue & rightValue
		default:
			result = leftValue ^ rightValue
		}
		return truncateToResult(instruction, result), true
	case core.OpLoad:
		// A load from a constant address in a read-only or GOT section folds
		// to the stored word (MIPS reaches the jump table through the GOT).
		if i.artifact == nil || len(instruction.Results) == 0 {
			return 0, false
		}
		address, ok := valueOperand(instruction, 0)
		if !ok {
			return 0, false
		}
		pointer, ok := i.constant(address, depth+1)
		if !ok {
			return 0, false
		}
		return readConstantWord(i.artifact, pointer, instruction.Results[0].Type.Bits)
	case core.OpReadRegister:
		if name, ok := registerOperand(instruction); ok {
			writer, ok := i.reachingWriter(position.block, position.position, name)
			if !ok {
				// SVR4 MIPS PIC code enters a function with t9 holding the
				// function's own address and derives gp from it.
				if i.isMIPSEntryT9(position, name) {
					return i.function.Address, true
				}
				return 0, false
			}
			if written, ok := valueOperand(writer, 1); ok {
				return i.constant(written, depth+1)
			}
		}
	}
	return 0, false
}

// operandConstantDepth folds one operand while carrying the recursion depth,
// so a register cycle cannot recurse without bound.
func (i *lowIRIndex) operandConstantDepth(instruction core.Instruction, index, depth int) (uint64, bool) {
	if index < 0 || index >= len(instruction.Operands) {
		return 0, false
	}
	operand := instruction.Operands[index]
	switch operand.Kind {
	case core.OperandConstant:
		return literalOperand(operand), true
	case core.OperandValue:
		return i.constant(operand.Value, depth)
	}
	return 0, false
}

// truncateToResult keeps the bits the instruction's result type can hold.
func truncateToResult(instruction core.Instruction, value uint64) uint64 {
	if len(instruction.Results) == 0 {
		return value
	}
	if bits := instruction.Results[0].Type.Bits; bits > 0 && bits < 64 {
		return value & (uint64(1)<<bits - 1)
	}
	return value
}

// readConstantWord reads one pointer-sized or narrower word from a mapped,
// non-executable section. A dynamic relocation at the address wins over the
// file bytes.
func readConstantWord(artifact *core.Artifact, address uint64, bits uint16) (uint64, bool) {
	if artifact == nil || artifact.Reader == nil || address == 0 {
		return 0, false
	}
	size := uint64(bits / 8)
	if size != 4 && size != 8 {
		return 0, false
	}
	if _, err := artifact.ExecutableRegionAt(address, size); err == nil {
		return 0, false
	}
	if artifact.Image != nil {
		for _, r := range artifact.Image.RelocationsInRange(address, address+size) {
			if r.Address == address && r.Value != 0 {
				return r.Value, true
			}
		}
	}
	region, err := artifact.RegionAt(address, size)
	if err != nil {
		return 0, false
	}
	raw, err := artifact.Reader.Bytes(region.Offset, size)
	if err != nil || uint64(len(raw)) < size {
		return 0, false
	}
	var order binary.ByteOrder = binary.LittleEndian
	if artifact.Target.ByteOrder == core.BigEndian {
		order = binary.BigEndian
	}
	if size == 8 {
		return order.Uint64(raw), true
	}
	return uint64(order.Uint32(raw)), true
}

// isMIPSEntryT9 reports whether a read of t9 sees the value the caller put
// there: the address of the called function (SVR4 MIPS PIC convention). It
// holds only when no write of t9 can reach the read.
func (i *lowIRIndex) isMIPSEntryT9(position valuePosition, register string) bool {
	if i.artifact == nil || i.function.Address == 0 {
		return false
	}
	switch i.artifact.Target.Architecture {
	case core.ArchMIPS, core.ArchMIPS64:
	default:
		return false
	}
	name := i.canonical(register)
	if name != "t9" && name != "r25" && name != "$25" {
		return false
	}
	for _, block := range i.function.Blocks {
		if len(i.writers[block.ID][name]) > 0 {
			return false
		}
	}
	return true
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
	base       uint64
	relBase    uint64
	stride     uint64
	entryBits  uint16
	entryShift uint
	relative   bool
	seenLoad   bool
	indexValue core.ValueID
	indexBits  uint16
	// baseRegister records the base when its value is a register that the
	// trace cannot fold. The caller then tries every constant write to it and
	// keeps the one that forms a valid dispatch table.
	baseRegister string
}

func (i *lowIRIndex) valueBits(id core.ValueID) uint16 {
	if def, ok := i.defs[id]; ok {
		if inst, ok := i.instruction(def.block, def.position); ok {
			for _, res := range inst.Results {
				if res.ID == id && res.Type.Bits > 0 {
					return res.Type.Bits
				}
			}
		}
	}
	return 64
}

func (i *lowIRIndex) recordIndex(probe *jumpTableProbe, id core.ValueID) {
	if probe.indexValue == 0 && id != 0 {
		probe.indexValue = id
		probe.indexBits = i.valueBits(id)
	}
}

func (i *lowIRIndex) setIndex(probe *jumpTableProbe, id core.ValueID) {
	if id != 0 {
		probe.indexValue = id
		probe.indexBits = i.valueBits(id)
	}
}

// trace walks from a jump operand to the table base. The path is short: a copy
// of a load, or a load added to the base. relative must be decided above the
// load, because below it every add is an address computation.
func (i *lowIRIndex) trace(value core.ValueID, position int, probe *jumpTableProbe, depth int) bool {
	if depth > 48 {
		return false
	}
	// Stop early only once base, entryBits, stride, AND unscaled indexValue are known.
	if probe.base != 0 && probe.entryBits != 0 && probe.seenLoad && probe.stride != 0 && probe.indexValue != 0 {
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
				if probe.seenLoad {
					i.setIndex(probe, left)
				}
				return i.trace(left, position, probe, depth+1)
			}
			if constant, ok := i.operandConstant(instruction, 0); ok {
				probe.stride = constant
				if probe.seenLoad {
					i.setIndex(probe, right)
				}
				return i.trace(right, position, probe, depth+1)
			}
		}
	case core.OpShl:
		left, leftOK := valueOperand(instruction, 0)
		if leftOK {
			if shift, ok := i.operandConstant(instruction, 1); ok && shift <= 8 {
				if !probe.seenLoad {
					probe.entryShift = uint(shift)
				} else {
					probe.stride = 1 << shift
					i.setIndex(probe, left)
				}
				return i.trace(left, position, probe, depth+1)
			}
		}
	case core.OpAdd:
		left, right := instruction.Operands[0], instruction.Operands[len(instruction.Operands)-1]
		leftValue, leftOK := left.Value, left.Kind == core.OperandValue
		rightValue, rightOK := right.Value, right.Kind == core.OperandValue
		if !probe.seenLoad {
			// Above the load this add combines a loaded entry (possibly shifted)
			// with the relative base (which may differ from the table address,
			// e.g. ARM64 adr xB + ldrsw [xT, xI, lsl #2]).
			if leftOK && rightOK {
				if value, ok := i.numeric(right); ok && i.reachesLoad(leftValue, 0) {
					probe.relBase, probe.relative = value, true
					return i.trace(leftValue, position, probe, depth+1)
				}
				if value, ok := i.numeric(left); ok && i.reachesLoad(rightValue, 0) {
					probe.relBase, probe.relative = value, true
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
				res := i.trace(rightValue, position, probe, depth+1)
				if probe.seenLoad && probe.indexValue == 0 {
					i.recordIndex(probe, rightValue)
				}
				return res
			}
			return true
		}
		if value, ok := i.numeric(right); ok {
			if probe.base == 0 {
				probe.base = value
			}
			if leftOK {
				res := i.trace(leftValue, position, probe, depth+1)
				if probe.seenLoad && probe.indexValue == 0 {
					i.recordIndex(probe, leftValue)
				}
				return res
			}
			return true
		}
		if leftOK {
			if probe.seenLoad && rightOK {
				// One side may be a shifted/scaled index and the other the base.
				if ok := i.trace(leftValue, position, probe, depth+1); ok {
					_ = i.trace(rightValue, position, probe, depth+1)
					return true
				}
				return i.trace(rightValue, position, probe, depth+1)
			}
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
	case core.OpCopy, core.OpSignExtend, core.OpZeroExtend, core.OpTruncate, core.OpShl:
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
			if !ok || value < 2 || value > 255 {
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
		if instruction.Kind == core.OpULess || instruction.Kind == core.OpSLess {
			for operand := 0; operand < len(instruction.Operands); operand++ {
				value, ok := i.operandConstant(instruction, operand)
				if !ok || value < 2 || value > 65536 {
					continue
				}
				// index < K admits K entries; K < index (bltu K, index to the
				// default) means K is the last valid index.
				if operand == 0 {
					return int(value) + 1, true
				}
				return int(value), true
			}
			continue
		}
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

// materializeLowIRJumpTables resolves remaining indirect switch jumps across
// all architectures (ARM64, ARM/Thumb-2, RISC-V, MIPS, PPC, Loong64, s390x,
// and any x86 forms not handled at decode time) and rewrites each indirect
// OpJump into explicit LowIR CFG branches so lowir2ssa and csource recover
// every switch case arm instead of truncating at EmitReturn(nil).
func materializeLowIRJumpTables(artifact *core.Artifact, ir *core.LowIR) {
	if artifact == nil || ir == nil {
		return
	}
	for fi := range ir.Functions {
		fn := &ir.Functions[fi]
		if !hasUnresolvedIndirectJump(*fn) {
			continue
		}
		tables := functionJumpTables(artifact, ir.Registers, *fn)
		if len(tables) == 0 {
			continue
		}
		var maxBlockID core.BlockID
		var maxValueID core.ValueID
		for _, blk := range fn.Blocks {
			if blk.ID > maxBlockID {
				maxBlockID = blk.ID
			}
			for _, inst := range blk.Instructions {
				for _, res := range inst.Results {
					if res.ID > maxValueID {
						maxValueID = res.ID
					}
				}
			}
		}
		fnStart := fn.Address
		fnEnd := fn.Address + fn.Size
		for _, tbl := range tables {
			if tbl.indexValue == 0 || len(tbl.Entries) < 2 {
				continue
			}
			// Require every target to stay inside this function's decoded body.
			allInside := true
			for _, addr := range tbl.Entries {
				if fnEnd > fnStart && (addr < fnStart || addr >= fnEnd) {
					allInside = false
					break
				}
			}
			if !allInside {
				continue
			}
			targetBlocks := make([]core.BlockID, len(tbl.Entries))
			freq := make(map[core.BlockID]int, len(tbl.Entries))
			okAll := true
			for i, addr := range tbl.Entries {
				bid, ok := ensureLowIRBlockAt(fn, addr, &maxBlockID)
				if !ok {
					okAll = false
					break
				}
				targetBlocks[i] = bid
				freq[bid]++
			}
			if !okAll {
				continue
			}
			// Locate the indirect jump instruction (block index may shift after splits).
			jmpBlkIdx, jmpInstIdx := -1, -1
			for bi := range fn.Blocks {
				blk := &fn.Blocks[bi]
				if len(blk.Instructions) == 0 {
					continue
				}
				last := blk.Instructions[len(blk.Instructions)-1]
				if last.Kind == core.OpJump && len(last.Targets) == 0 && last.Address == tbl.Site {
					jmpBlkIdx = bi
					jmpInstIdx = len(blk.Instructions) - 1
					break
				}
			}
			if jmpBlkIdx < 0 {
				continue
			}
			// Choose most frequent target as fallback arm.
			var fallback core.BlockID
			bestCount := -1
			for i, bid := range targetBlocks {
				if freq[bid] > bestCount || (freq[bid] == bestCount && i == len(targetBlocks)-1) {
					bestCount = freq[bid]
					fallback = bid
				}
			}
			type caseArm struct {
				index  uint64
				target core.BlockID
			}
			arms := make([]caseArm, 0, len(targetBlocks))
			for i, bid := range targetBlocks {
				if bid != fallback {
					arms = append(arms, caseArm{index: uint64(i), target: bid})
				}
			}
			siteAddr := tbl.Site
			if len(arms) == 0 {
				fn.Blocks[jmpBlkIdx].Instructions[jmpInstIdx] = core.Instruction{
					Kind:    core.OpJump,
					Targets: []core.BlockID{fallback},
					Address: siteAddr,
				}
				continue
			}
			keyBits := tbl.indexBits
			if keyBits == 0 {
				keyBits = 64
			}
			keyType := core.ValueType{Kind: core.TypeInteger, Bits: keyBits}
			boolType := core.ValueType{Kind: core.TypeInteger, Bits: 1}
			litBytes := func(v uint64) []byte {
				n := int((keyBits + 7) / 8)
				if n < 1 {
					n = 8
				}
				var buf [8]byte
				binary.LittleEndian.PutUint64(buf[:], v)
				out := make([]byte, n)
				copy(out, buf[:n])
				return out
			}
			nextVal := func() core.ValueID {
				maxValueID++
				return maxValueID
			}
			nextBlk := func() core.BlockID {
				maxBlockID++
				return maxBlockID
			}
			// Strip the old indirect OpJump from the dispatch block.
			fn.Blocks[jmpBlkIdx].Instructions = fn.Blocks[jmpBlkIdx].Instructions[:jmpInstIdx]
			if len(arms) > 16 {
				type treeNode struct {
					blkIdx int
					lo, hi int
				}
				q := []treeNode{{blkIdx: jmpBlkIdx, lo: 0, hi: len(arms)}}
				for len(q) > 0 {
					nd := q[0]
					q = q[1:]
					sub := arms[nd.lo:nd.hi]
					if len(sub) == 1 {
						cID := nextVal()
						condID := nextVal()
						fn.Blocks[nd.blkIdx].Instructions = append(fn.Blocks[nd.blkIdx].Instructions,
							core.Instruction{
								Kind:     core.OpConstant,
								Operands: []core.Operand{{Kind: core.OperandConstant, Type: keyType, Literal: litBytes(sub[0].index)}},
								Results:  []core.Value{{ID: cID, Type: keyType}},
								Address:  siteAddr,
							},
							core.Instruction{
								Kind: core.OpEqual,
								Operands: []core.Operand{
									{Kind: core.OperandValue, Type: keyType, Value: tbl.indexValue},
									{Kind: core.OperandValue, Type: keyType, Value: cID},
								},
								Results: []core.Value{{ID: condID, Type: boolType}},
								Address: siteAddr,
							},
							core.Instruction{
								Kind:     core.OpBranch,
								Operands: []core.Operand{{Kind: core.OperandValue, Type: boolType, Value: condID}},
								Targets:  []core.BlockID{sub[0].target, fallback},
								Address:  siteAddr,
							},
						)
					} else {
						mid := len(sub) / 2
						cID := nextVal()
						condID := nextVal()
						leftID := nextBlk()
						rightID := nextBlk()
						fn.Blocks = append(fn.Blocks,
							core.Block{ID: leftID, Address: siteAddr},
							core.Block{ID: rightID, Address: siteAddr},
						)
						leftIdx := len(fn.Blocks) - 2
						rightIdx := len(fn.Blocks) - 1
						fn.Blocks[nd.blkIdx].Instructions = append(fn.Blocks[nd.blkIdx].Instructions,
							core.Instruction{
								Kind:     core.OpConstant,
								Operands: []core.Operand{{Kind: core.OperandConstant, Type: keyType, Literal: litBytes(sub[mid].index)}},
								Results:  []core.Value{{ID: cID, Type: keyType}},
								Address:  siteAddr,
							},
							core.Instruction{
								Kind: core.OpULess,
								Operands: []core.Operand{
									{Kind: core.OperandValue, Type: keyType, Value: tbl.indexValue},
									{Kind: core.OperandValue, Type: keyType, Value: cID},
								},
								Results: []core.Value{{ID: condID, Type: boolType}},
								Address: siteAddr,
							},
							core.Instruction{
								Kind:     core.OpBranch,
								Operands: []core.Operand{{Kind: core.OperandValue, Type: boolType, Value: condID}},
								Targets:  []core.BlockID{leftID, rightID},
								Address:  siteAddr,
							},
						)
						q = append(q,
							treeNode{blkIdx: leftIdx, lo: nd.lo, hi: nd.lo + mid},
							treeNode{blkIdx: rightIdx, lo: nd.lo + mid, hi: nd.hi},
						)
					}
				}
			} else {
				curIdx := jmpBlkIdx
				for i, arm := range arms {
					cID := nextVal()
					condID := nextVal()
					falseTarget := fallback
					var nextIdx int
					if i < len(arms)-1 {
						nextID := nextBlk()
						fn.Blocks = append(fn.Blocks, core.Block{ID: nextID, Address: siteAddr})
						nextIdx = len(fn.Blocks) - 1
						falseTarget = nextID
					}
					fn.Blocks[curIdx].Instructions = append(fn.Blocks[curIdx].Instructions,
						core.Instruction{
							Kind:     core.OpConstant,
							Operands: []core.Operand{{Kind: core.OperandConstant, Type: keyType, Literal: litBytes(arm.index)}},
							Results:  []core.Value{{ID: cID, Type: keyType}},
							Address:  siteAddr,
						},
						core.Instruction{
							Kind: core.OpEqual,
							Operands: []core.Operand{
								{Kind: core.OperandValue, Type: keyType, Value: tbl.indexValue},
								{Kind: core.OperandValue, Type: keyType, Value: cID},
							},
							Results: []core.Value{{ID: condID, Type: boolType}},
							Address: siteAddr,
						},
						core.Instruction{
							Kind:     core.OpBranch,
							Operands: []core.Operand{{Kind: core.OperandValue, Type: boolType, Value: condID}},
							Targets:  []core.BlockID{arm.target, falseTarget},
							Address:  siteAddr,
						},
					)
					curIdx = nextIdx
				}
			}
		}
		if maxBlockID > ir.MaxBlockID {
			ir.MaxBlockID = maxBlockID
		}
		if maxValueID > ir.MaxValueID {
			ir.MaxValueID = maxValueID
		}
	}
}

func hasUnresolvedIndirectJump(fn core.Function) bool {
	for _, blk := range fn.Blocks {
		if len(blk.Instructions) == 0 {
			continue
		}
		last := blk.Instructions[len(blk.Instructions)-1]
		if last.Kind == core.OpJump && len(last.Targets) == 0 && len(last.Operands) > 0 && last.Operands[0].Kind == core.OperandValue {
			return true
		}
	}
	return false
}

func ensureLowIRBlockAt(fn *core.Function, addr uint64, maxBlockID *core.BlockID) (core.BlockID, bool) {
	for _, blk := range fn.Blocks {
		if blk.Address == addr {
			return blk.ID, true
		}
	}
	for bi := range fn.Blocks {
		blk := &fn.Blocks[bi]
		for ii := 1; ii < len(blk.Instructions); ii++ {
			if blk.Instructions[ii].Address == addr {
				*maxBlockID++
				newID := *maxBlockID
				tail := append([]core.Instruction(nil), blk.Instructions[ii:]...)
				head := append([]core.Instruction(nil), blk.Instructions[:ii]...)
				head = append(head, core.Instruction{
					Kind:    core.OpJump,
					Targets: []core.BlockID{newID},
					Address: blk.Instructions[ii-1].Address,
				})
				blk.Instructions = head
				fn.Blocks = append(fn.Blocks, core.Block{
					ID:           newID,
					Address:      addr,
					Instructions: tail,
				})
				return newID, true
			}
		}
	}
	return 0, false
}
