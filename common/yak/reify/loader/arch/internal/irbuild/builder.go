// Package irbuild provides shared LowIR emission, disassembly formatting,
// basic-block partitioning, and function-boundary discovery helpers for
// machine-code architecture parsers.
package irbuild

import (
	"context"
	"encoding/binary"
	"fmt"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

const maxDiagnostics = 64

// CompareKind identifies a scalar comparison predicate emitted into LowIR.
type CompareKind uint8

const (
	CmpEQ CompareKind = iota
	CmpNE
	CmpSLT
	CmpSLE
	CmpSGT
	CmpSGE
	CmpULT
	CmpULE
	CmpUGT
	CmpUGE
)

// Builder emits LowIR instructions and diagnostics for one architecture parse.
type Builder struct {
	ArchName string
	Bits     uint16

	nextVal   core.ValueID
	nextInstr core.InstructionID
	curAddr   uint64
	curSize   uint32
	curBytes  []byte
	insns     []core.Instruction
	diags     []core.Diagnostic
	dropped   int
}

// New creates a LowIR builder for an architecture with the given default
// register/pointer width in bits (32 or 64).
func New(archName string, bits uint16) *Builder {
	if bits == 0 {
		bits = 32
	}
	return &Builder{ArchName: archName, Bits: bits}
}

// SetLoc sets the machine instruction address, length, and raw bytes attached
// to subsequent emitted LowIR instructions.
func (b *Builder) SetLoc(addr uint64, size uint32, raw []byte) {
	b.curAddr = addr
	b.curSize = size
	b.curBytes = raw
}

// Diag records a bounded parser diagnostic.
func (b *Builder) Diag(code, msg string) {
	if len(b.diags) < maxDiagnostics {
		b.diags = append(b.diags, core.Diagnostic{Code: code, Message: msg})
		return
	}
	b.dropped++
}

// FinishDiags returns all recorded diagnostics, appending a truncation marker
// when the cap was exceeded.
func (b *Builder) FinishDiags() []core.Diagnostic {
	if b.dropped == 0 {
		return b.diags
	}
	return append(b.diags, core.Diagnostic{
		Code:    "diagnostics-truncated",
		Message: fmt.Sprintf("further %s diagnostics were omitted", b.ArchName),
	})
}

// NewVal allocates a fresh integer LowIR SSA value of the given bit width.
func (b *Builder) NewVal(bits uint16) core.Value {
	if bits == 0 {
		bits = b.Bits
	}
	b.nextVal++
	return core.Value{
		ID:   b.nextVal,
		Type: core.ValueType{Kind: core.TypeInteger, Bits: bits},
	}
}

func (b *Builder) emit(kind core.Opcode, ops []core.Operand, res []core.Value, targets []core.BlockID, effects core.Effect, addr uint64) {
	b.nextInstr++
	size := uint32(0)
	var raw []byte
	if addr == b.curAddr {
		size = b.curSize
		raw = b.curBytes
	}
	b.insns = append(b.insns, core.Instruction{
		ID:       b.nextInstr,
		Kind:     kind,
		Operands: ops,
		Results:  res,
		Targets:  targets,
		Effects:  effects,
		Address:  addr,
		Size:     size,
		Bytes:    raw,
	})
}

// ValOp wraps a LowIR value as an instruction operand.
func ValOp(v core.Value) core.Operand {
	return core.Operand{Kind: core.OperandValue, Type: v.Type, Value: v.ID}
}

// RegOp wraps a machine register name as an instruction operand.
func RegOp(name string, bits uint16) core.Operand {
	return core.Operand{
		Kind: core.OperandRegister,
		Type: core.ValueType{Kind: core.TypeInteger, Bits: bits},
		Name: name,
	}
}

// LiteralBytes encodes an unsigned constant into little-endian bytes for bits.
func LiteralBytes(v uint64, bits uint16) []byte {
	n := int((bits + 7) / 8)
	if n <= 0 {
		n = 1
	}
	if n > 8 {
		n = 8
	}
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = byte(v >> (8 * i))
	}
	return out
}

// ConstOp wraps a constant integer literal operand.
func ConstOp(v uint64, bits uint16) core.Operand {
	return core.Operand{
		Kind:    core.OperandConstant,
		Type:    core.ValueType{Kind: core.TypeInteger, Bits: bits},
		Literal: LiteralBytes(v, bits),
	}
}

// AddrOp wraps a pointer-typed address constant operand.
func AddrOp(addr uint64, bits uint16) core.Operand {
	return core.Operand{
		Kind:    core.OperandConstant,
		Type:    core.ValueType{Kind: core.TypePointer, Bits: bits},
		Literal: LiteralBytes(addr, bits),
	}
}

// SymOp wraps an opaque symbolic operand (intrinsic or external symbol name).
func SymOp(name string) core.Operand {
	return core.Operand{
		Kind: core.OperandSymbol,
		Type: core.ValueType{Kind: core.TypeOpaque},
		Name: name,
	}
}

// Const emits an integer constant value of the given bit width.
func (b *Builder) Const(v uint64, bits uint16) core.Value {
	if bits == 0 {
		bits = b.Bits
	}
	res := b.NewVal(bits)
	b.emit(core.OpConstant, []core.Operand{ConstOp(v, bits)}, []core.Value{res}, nil, core.EffectNone, b.curAddr)
	return res
}

// ConstInt emits a signed integer constant in the builder's default bit width.
func (b *Builder) ConstInt(v int64) core.Value {
	return b.Const(uint64(v), b.Bits)
}

// ReadReg emits OpReadRegister for name at bits (defaulting to b.Bits).
func (b *Builder) ReadReg(name string, bits uint16) core.Value {
	if bits == 0 {
		bits = b.Bits
	}
	res := b.NewVal(bits)
	b.emit(core.OpReadRegister, []core.Operand{RegOp(name, bits)}, []core.Value{res}, nil, core.EffectReadRegister, b.curAddr)
	return res
}

// WriteReg emits OpWriteRegister, resizing v to the register's width if needed.
func (b *Builder) WriteReg(name string, v core.Value) {
	bits := v.Type.Bits
	if bits == 0 {
		bits = b.Bits
	}
	b.emit(core.OpWriteRegister, []core.Operand{RegOp(name, bits), ValOp(v)}, nil, nil, core.EffectWriteRegister, b.curAddr)
}

// WriteRegWidth emits OpWriteRegister at an explicit width (zero-extending or truncating v).
func (b *Builder) WriteRegWidth(name string, v core.Value, bits uint16) {
	if bits == 0 {
		bits = b.Bits
	}
	v = b.Resize(v, bits, false)
	b.emit(core.OpWriteRegister, []core.Operand{RegOp(name, bits), ValOp(v)}, nil, nil, core.EffectWriteRegister, b.curAddr)
}

// Trunc narrows v to bits.
func (b *Builder) Trunc(v core.Value, bits uint16) core.Value {
	if v.Type.Bits == bits {
		return v
	}
	res := b.NewVal(bits)
	b.emit(core.OpTruncate, []core.Operand{ValOp(v)}, []core.Value{res}, nil, core.EffectNone, b.curAddr)
	return res
}

// ZExt zero-extends v to bits.
func (b *Builder) ZExt(v core.Value, bits uint16) core.Value {
	if v.Type.Bits == bits {
		return v
	}
	res := b.NewVal(bits)
	b.emit(core.OpZeroExtend, []core.Operand{ValOp(v)}, []core.Value{res}, nil, core.EffectNone, b.curAddr)
	return res
}

// SExt sign-extends v to bits.
func (b *Builder) SExt(v core.Value, bits uint16) core.Value {
	if v.Type.Bits == bits {
		return v
	}
	res := b.NewVal(bits)
	b.emit(core.OpSignExtend, []core.Operand{ValOp(v)}, []core.Value{res}, nil, core.EffectNone, b.curAddr)
	return res
}

// Resize converts v to bits via truncate, sign-extend, or zero-extend.
func (b *Builder) Resize(v core.Value, bits uint16, signed bool) core.Value {
	if bits == 0 || v.Type.Bits == bits {
		return v
	}
	if v.Type.Bits > bits {
		return b.Trunc(v, bits)
	}
	if signed {
		return b.SExt(v, bits)
	}
	return b.ZExt(v, bits)
}

// Bin emits a two-operand integer LowIR instruction matching lhs's width.
func (b *Builder) Bin(op core.Opcode, lhs, rhs core.Value) core.Value {
	bits := lhs.Type.Bits
	if bits == 0 {
		bits = b.Bits
	}
	rhs = b.Resize(rhs, bits, false)
	res := b.NewVal(bits)
	b.emit(op, []core.Operand{ValOp(lhs), ValOp(rhs)}, []core.Value{res}, nil, core.EffectNone, b.curAddr)
	return res
}

// Unary emits a single-operand integer LowIR instruction (OpNeg or OpNot).
func (b *Builder) Unary(op core.Opcode, v core.Value) core.Value {
	bits := v.Type.Bits
	if bits == 0 {
		bits = b.Bits
	}
	res := b.NewVal(bits)
	b.emit(op, []core.Operand{ValOp(v)}, []core.Value{res}, nil, core.EffectNone, b.curAddr)
	return res
}

// Compare emits a 1-bit comparison result using core.OpEqual, OpULess, OpSLess,
// and 1-bit XOR negation.
func (b *Builder) Compare(cond CompareKind, lhs, rhs core.Value) core.Value {
	bits := lhs.Type.Bits
	if bits == 0 {
		bits = b.Bits
	}
	rhs = b.Resize(rhs, bits, false)
	cmp := func(kind core.Opcode, x, y core.Value) core.Value {
		c := b.NewVal(1)
		b.emit(kind, []core.Operand{ValOp(x), ValOp(y)}, []core.Value{c}, nil, core.EffectNone, b.curAddr)
		return c
	}
	negate := func(c core.Value) core.Value {
		one := b.Const(1, 1)
		return b.Bin(core.OpXor, c, one)
	}
	switch cond {
	case CmpEQ:
		return cmp(core.OpEqual, lhs, rhs)
	case CmpNE:
		return negate(cmp(core.OpEqual, lhs, rhs))
	case CmpSLT:
		return cmp(core.OpSLess, lhs, rhs)
	case CmpSLE:
		return negate(cmp(core.OpSLess, rhs, lhs))
	case CmpSGT:
		return cmp(core.OpSLess, rhs, lhs)
	case CmpSGE:
		return negate(cmp(core.OpSLess, lhs, rhs))
	case CmpULT:
		return cmp(core.OpULess, lhs, rhs)
	case CmpULE:
		return negate(cmp(core.OpULess, rhs, lhs))
	case CmpUGT:
		return cmp(core.OpULess, rhs, lhs)
	case CmpUGE:
		return negate(cmp(core.OpULess, lhs, rhs))
	default:
		return cmp(core.OpEqual, lhs, rhs)
	}
}

// ToBool normalizes a value to a 1-bit predicate (val != 0 when wider than 1 bit).
func (b *Builder) ToBool(v core.Value) core.Value {
	if v.Type.Bits == 1 {
		return v
	}
	zero := b.Const(0, v.Type.Bits)
	return b.Compare(CmpNE, v, zero)
}

// Select emits OpSelect(cond, whenTrue, whenFalse).
func (b *Builder) Select(cond, whenTrue, whenFalse core.Value) core.Value {
	c := b.ToBool(cond)
	bits := whenTrue.Type.Bits
	if bits == 0 {
		bits = b.Bits
	}
	whenFalse = b.Resize(whenFalse, bits, false)
	res := b.NewVal(bits)
	b.emit(core.OpSelect, []core.Operand{ValOp(c), ValOp(whenTrue), ValOp(whenFalse)}, []core.Value{res}, nil, core.EffectNone, b.curAddr)
	return res
}

// Load emits a memory load of memBits from addr.
func (b *Builder) Load(addr core.Value, memBits uint16) core.Value {
	addr = b.Resize(addr, b.Bits, false)
	res := b.NewVal(memBits)
	b.emit(core.OpLoad, []core.Operand{ValOp(addr)}, []core.Value{res}, nil, core.EffectReadMemory, b.curAddr)
	return res
}

// LoadExt loads memBits from addr and sign- or zero-extends it to dstBits.
func (b *Builder) LoadExt(addr core.Value, memBits, dstBits uint16, signed bool) core.Value {
	v := b.Load(addr, memBits)
	return b.Resize(v, dstBits, signed)
}

// Store emits a memory store of val truncated to memBits at addr.
func (b *Builder) Store(addr, val core.Value, memBits uint16) {
	addr = b.Resize(addr, b.Bits, false)
	val = b.Resize(val, memBits, false)
	b.emit(core.OpStore, []core.Operand{ValOp(addr), ValOp(val)}, nil, nil, core.EffectWriteMemory, b.curAddr)
}

// CallAddr emits a direct call to an absolute target address.
func (b *Builder) CallAddr(target uint64) {
	b.emit(core.OpCall, []core.Operand{AddrOp(target, b.Bits)}, nil, nil, core.EffectCall, b.curAddr)
}

// CallSym emits a call to a named symbol.
func (b *Builder) CallSym(name string) {
	b.emit(core.OpCall, []core.Operand{SymOp(name)}, nil, nil, core.EffectCall, b.curAddr)
}

// CallVal emits an indirect call through a value.
func (b *Builder) CallVal(fnPtr core.Value) {
	b.emit(core.OpCall, []core.Operand{ValOp(fnPtr)}, nil, nil, core.EffectCall, b.curAddr)
}

// Intrinsic emits OpIntrinsic with optional result width (0 for no result).
func (b *Builder) Intrinsic(name string, args []core.Value, resBits uint16, effects core.Effect) core.Value {
	ops := make([]core.Operand, 0, len(args)+1)
	ops = append(ops, SymOp(name))
	for _, a := range args {
		ops = append(ops, ValOp(a))
	}
	if resBits > 0 {
		res := b.NewVal(resBits)
		b.emit(core.OpIntrinsic, ops, []core.Value{res}, nil, effects, b.curAddr)
		return res
	}
	b.emit(core.OpIntrinsic, ops, nil, nil, effects, b.curAddr)
	return core.Value{}
}

// Jump emits an unconditional CFG jump to target block.
func (b *Builder) Jump(target core.BlockID) {
	b.emit(core.OpJump, nil, nil, []core.BlockID{target}, core.EffectNone, b.curAddr)
}

// JumpAddr emits an unconditional jump to an address outside the current region.
func (b *Builder) JumpAddr(target uint64) {
	b.emit(core.OpJump, []core.Operand{AddrOp(target, b.Bits)}, nil, nil, core.EffectUnknown, b.curAddr)
}

// JumpIndirect emits an indirect CFG jump (resolved by jump-table recovery).
func (b *Builder) JumpIndirect(target core.Value) {
	b.emit(core.OpJump, []core.Operand{ValOp(target)}, nil, nil, core.EffectNone, b.curAddr)
}

// Branch emits a conditional CFG branch on cond (trueID if non-zero, else falseID).
func (b *Builder) Branch(cond core.Value, trueID, falseID core.BlockID) {
	c := b.ToBool(cond)
	b.emit(core.OpBranch, []core.Operand{ValOp(c)}, nil, []core.BlockID{trueID, falseID}, core.EffectNone, b.curAddr)
}

// BranchExternal emits a conditional branch whose target lies outside the current region.
func (b *Builder) BranchExternal(cond core.Value, target uint64) {
	c := b.ToBool(cond)
	b.emit(core.OpBranch, []core.Operand{ValOp(c), AddrOp(target, b.Bits)}, nil, nil, core.EffectUnknown, b.curAddr)
}

// Return emits OpReturn, optionally returning the current value of retReg.
func (b *Builder) Return(retReg string) {
	if retReg != "" {
		v := b.ReadReg(retReg, b.Bits)
		b.emit(core.OpReturn, []core.Operand{ValOp(v)}, nil, nil, core.EffectNone, b.curAddr)
		return
	}
	b.emit(core.OpReturn, nil, nil, nil, core.EffectNone, b.curAddr)
}

// Trap emits OpTrap with a diagnostic tag symbol.
func (b *Builder) Trap(tag string) {
	b.emit(core.OpTrap, []core.Operand{SymOp(tag)}, nil, nil, core.EffectMayTrap, b.curAddr)
}

// Nop emits OpNop.
func (b *Builder) Nop() {
	b.emit(core.OpNop, nil, nil, nil, core.EffectNone, b.curAddr)
}

// IsControlTransfer reports whether kind terminates a LowIR basic block.
func IsControlTransfer(kind core.Opcode) bool {
	switch kind {
	case core.OpJump, core.OpBranch, core.OpSwitch, core.OpReturn, core.OpTrap:
		return true
	}
	return false
}

// EndedWithControl reports whether the current block already ends in a CFG terminator.
func (b *Builder) EndedWithControl() bool {
	return len(b.insns) > 0 && IsControlTransfer(b.insns[len(b.insns)-1].Kind)
}

// FlushBlock completes the current basic block, adding a fallthrough OpJump or
// end-of-region OpTrap if needed, and resets the builder's block instruction buffer.
func (b *Builder) FlushBlock(id core.BlockID, addr uint64, nextID core.BlockID, hasNext bool, endAddr uint64) core.Block {
	if !b.EndedWithControl() {
		if hasNext {
			b.emit(core.OpJump, nil, nil, []core.BlockID{nextID}, core.EffectNone, endAddr)
		} else {
			b.emit(core.OpTrap, []core.Operand{SymOp(b.ArchName + ".region-end")}, nil, nil, core.EffectMayTrap, endAddr)
			b.Diag("block-falls-off-region", fmt.Sprintf("block at 0x%x reaches end of region", addr))
		}
	}
	blk := core.Block{
		ID:           id,
		Address:      addr,
		Instructions: b.insns,
	}
	b.insns = nil
	return blk
}

// BlockSpan identifies one contiguous basic block in a slice of decoded items
// (instructions or VLIW packets).
type BlockSpan struct {
	ID    core.BlockID
	Start uint64
	First int // inclusive index into decoded slice
	Last  int // exclusive index into decoded slice
}

// PartitionBlocks groups a slice of decoded items (instructions or packets)
// into basic blocks given each item's start address, branch targets, and
// whether the item terminates a basic block.
func PartitionBlocks(addrs []uint64, targets [][]uint64, terminators []bool) ([]BlockSpan, map[uint64]core.BlockID) {
	n := len(addrs)
	if n == 0 {
		return nil, nil
	}
	valid := make(map[uint64]bool, n)
	for _, a := range addrs {
		valid[a] = true
	}
	starts := map[uint64]bool{addrs[0]: true}
	for i := 0; i < n; i++ {
		for _, t := range targets[i] {
			if valid[t] {
				starts[t] = true
			}
		}
		if terminators[i] && i+1 < n {
			starts[addrs[i+1]] = true
		}
	}
	startList := make([]uint64, 0, len(starts))
	for a := range starts {
		if valid[a] {
			startList = append(startList, a)
		}
	}
	sort.Slice(startList, func(i, j int) bool { return startList[i] < startList[j] })
	blockIDs := make(map[uint64]core.BlockID, len(startList))
	for i, a := range startList {
		blockIDs[a] = core.BlockID(i + 1)
	}

	var spans []BlockSpan
	for i := 0; i < n; i++ {
		if starts[addrs[i]] || len(spans) == 0 {
			spans = append(spans, BlockSpan{
				ID:    blockIDs[addrs[i]],
				Start: addrs[i],
				First: i,
				Last:  i + 1,
			})
		} else {
			spans[len(spans)-1].Last = i + 1
		}
	}
	return spans, blockIDs
}

// FormatDisassembly builds a core.Disassembly from structured lines.
func FormatDisassembly(lines []core.DisassemblyLine, diags []core.Diagnostic) *core.Disassembly {
	var sb strings.Builder
	for _, line := range lines {
		fmt.Fprintf(&sb, "0x%x: %s\n", line.Address, line.Text)
	}
	return &core.Disassembly{
		Text:         sb.String(),
		Instructions: len(lines),
		Diagnostics:  diags,
		Lines:        lines,
	}
}

// ReadAll reads all bytes from a ByteReader.
func ReadAll(reader *core.ByteReader) ([]byte, error) {
	if reader == nil {
		return nil, fmt.Errorf("nil byte reader")
	}
	sz := reader.Size()
	if sz <= 0 {
		return nil, nil
	}
	return reader.Bytes(0, uint64(sz))
}

// ReadMem32 reads a 32-bit word from req.ReadMemory if available.
func ReadMem32(req core.ParseRequest, addr uint64, bigEndian bool) (uint32, bool) {
	if req.ReadMemory == nil {
		return 0, false
	}
	raw, ok := req.ReadMemory(addr, 4)
	if !ok || len(raw) < 4 {
		return 0, false
	}
	if bigEndian {
		return binary.BigEndian.Uint32(raw[:4]), true
	}
	return binary.LittleEndian.Uint32(raw[:4]), true
}

// RelocAt returns the relocation targeting an instruction at [addr, addr+size), if any.
func RelocAt(relocs []core.Relocation, addr uint64, size uint32) (core.Relocation, bool) {
	end := addr + uint64(size)
	for _, r := range relocs {
		if r.Address >= addr && r.Address < end {
			return r, true
		}
	}
	return core.Relocation{}, false
}

// SignExtend sign-extends the lower `bits` bits of v into an int64.
func SignExtend(v uint64, bits uint) int64 {
	if bits == 0 || bits >= 64 {
		return int64(v)
	}
	shift := 64 - bits
	return int64(v<<shift) >> shift
}

// ScanFunc scans one executable section and returns discovered internal direct
// call targets and prologue function entry addresses.
type ScanFunc func(ctx context.Context, reg core.Region, data []byte) (callTargets []uint64, prologueStarts []uint64)

// DiscoverBoundaries implements a reusable boundary discoverer honoring context
// cancellation, executable sections, symbols, entry points, FunctionStarts, and
// an optional architecture-specific call/prologue scanner.
func DiscoverBoundaries(reader *core.ByteReader, hints core.BoundaryHints, image *core.Image, scan ScanFunc) (core.BoundaryResult, error) {
	if hints.Context != nil {
		if err := hints.Context.Err(); err != nil {
			return core.BoundaryResult{}, err
		}
	}
	if reader == nil || image == nil || len(hints.ExecSections) == 0 {
		return core.BoundaryResult{}, nil
	}
	inExec := func(addr uint64) (core.Region, bool) {
		for _, r := range hints.ExecSections {
			if addr >= r.Address && addr-r.Address < r.Size {
				return r, true
			}
		}
		return core.Region{}, false
	}

	entries := make(map[uint64]core.FunctionBoundary)
	var stats core.BoundaryStats

	add := func(addr, size uint64, name string, src core.BoundarySource) {
		if _, ok := inExec(addr); !ok {
			return
		}
		if existing, exists := entries[addr]; exists {
			stats.Duplicates++
			if existing.Name == "" && name != "" {
				existing.Name = name
			}
			if existing.Size == 0 && size > 0 {
				existing.Size = size
			}
			entries[addr] = existing
			return
		}
		entries[addr] = core.FunctionBoundary{
			Address: addr,
			Size:    size,
			Name:    name,
			Source:  src,
		}
		switch src {
		case core.BoundarySymbol:
			stats.Symbol++
		case core.BoundaryEntry:
			stats.Entry++
		case core.BoundaryCall:
			stats.Call++
		case core.BoundaryScan:
			stats.Scan++
		}
	}

	for _, s := range image.Symbols {
		if s.Imported || s.Name == "" {
			continue
		}
		if s.Kind == sym.SymbolFunction || s.Kind == sym.SymbolUnknown {
			add(s.Address, s.Size, s.Name, core.BoundarySymbol)
		}
	}

	if image.Entry != nil && *image.Entry != 0 {
		add(*image.Entry, 0, "", core.BoundaryEntry)
	}
	for _, start := range hints.FunctionStarts {
		add(start, 0, "", core.BoundarySymbol)
	}

	for _, reg := range hints.ExecSections {
		if hints.Context != nil {
			if err := hints.Context.Err(); err != nil {
				return core.BoundaryResult{}, err
			}
		}
		if scan != nil && reg.Size > 0 {
			if data, err := reader.Bytes(reg.Offset, reg.Size); err == nil && len(data) > 0 {
				calls, prologues := scan(hints.Context, reg, data)
				if hints.Context != nil {
					if err := hints.Context.Err(); err != nil {
						return core.BoundaryResult{}, err
					}
				}
				for _, target := range calls {
					add(target, 0, "", core.BoundaryCall)
				}
				for _, start := range prologues {
					add(start, 0, "", core.BoundaryScan)
				}
			}
		}
		hasInReg := false
		for addr := range entries {
			if addr >= reg.Address && addr < reg.Address+reg.Size {
				hasInReg = true
				break
			}
		}
		if !hasInReg {
			add(reg.Address, reg.Size, "", core.BoundaryScan)
		}
	}

	out := make([]core.FunctionBoundary, 0, len(entries))
	for _, b := range entries {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Address < out[j].Address })

	for i := range out {
		if out[i].Size > 0 {
			continue
		}
		reg, ok := inExec(out[i].Address)
		if !ok {
			continue
		}
		end := reg.Address + reg.Size
		if i+1 < len(out) && out[i+1].Address > out[i].Address && out[i+1].Address < end {
			end = out[i+1].Address
		}
		out[i].Size = end - out[i].Address
	}

	return core.BoundaryResult{Functions: out, Stats: stats}, nil
}
