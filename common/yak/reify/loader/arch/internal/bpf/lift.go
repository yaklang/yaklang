package bpf

import (
	"context"
	"fmt"
	"sort"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// Facts returns the ABI register and stack frame model for eBPF or sBPF.
func Facts(dialect Dialect) core.ArchFacts {
	return core.ArchFacts{
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingPlain,
			Width:     64,
			Arguments: []string{"r1", "r2", "r3", "r4", "r5"},
			Return:    "r0",
		},
		Frame: core.FrameModel{
			StackPointer: "r10",
			FramePointer: "r10",
			CalleeSaved:  []string{"r6", "r7", "r8", "r9"},
			StackGrowth:  -1,
		},
	}
}

// CheckTarget validates that target matches the expected BPF dialect.
func CheckTarget(dialect Dialect, target core.Target) error {
	want := dialect.Arch()
	if target.Architecture != want {
		return fmt.Errorf("wanted architecture %s, got %s", want, target.Architecture)
	}
	if target.Bits != 64 {
		return fmt.Errorf("%s requires 64-bit addresses, got %d", dialect.Name(), target.Bits)
	}
	// Guard against accidentally decoding one BPF dialect under the other's ABI.
	if target.ABI != "" {
		if dialect == DialectEBPF && target.ABI == "sbpf" {
			return fmt.Errorf("refusing to lift sBPF ABI with eBPF parser")
		}
		if dialect == DialectSBPF && target.ABI == "ebpf" {
			return fmt.Errorf("refusing to lift eBPF ABI with sBPF parser")
		}
	}
	return nil
}

type basicBlock struct {
	start uint64
	insns []instruction
}

func buildBlocks(decoded []instruction, regionStart, regionEnd uint64) ([]basicBlock, map[uint64]core.BlockID) {
	if len(decoded) == 0 {
		return nil, nil
	}
	starts := map[uint64]bool{decoded[0].address: true}
	validAddr := make(map[uint64]bool, len(decoded))
	for _, ins := range decoded {
		validAddr[ins.address] = true
	}
	for i, ins := range decoded {
		nextAddr := ins.address + uint64(ins.size)
		if t, ok := branchTarget(ins); ok && validAddr[t] {
			starts[t] = true
		}
		if isBlockTerminator(ins) && i+1 < len(decoded) {
			starts[nextAddr] = true
		}
	}

	var startList []uint64
	for addr := range starts {
		if validAddr[addr] {
			startList = append(startList, addr)
		}
	}
	sort.Slice(startList, func(i, j int) bool { return startList[i] < startList[j] })

	blockIDs := make(map[uint64]core.BlockID, len(startList))
	for i, addr := range startList {
		blockIDs[addr] = core.BlockID(i + 1)
	}

	var blocks []basicBlock
	var cur *basicBlock
	for _, ins := range decoded {
		if starts[ins.address] || cur == nil {
			blocks = append(blocks, basicBlock{start: ins.address})
			cur = &blocks[len(blocks)-1]
		}
		cur.insns = append(cur.insns, ins)
	}
	return blocks, blockIDs
}

func branchTarget(ins instruction) (uint64, bool) {
	op := ins.opcode
	cls := op & 0x07
	code := op & 0xf0
	if cls != classJMP && cls != classJMP32 {
		return 0, false
	}
	if op == (classJMP|jmpEXIT) || code == jmpCALL {
		return 0, false
	}
	if op == (classJMP32 | jmpJA) {
		t := int64(ins.address+8) + int64(ins.imm)*8
		if t >= 0 {
			return uint64(t), true
		}
		return 0, false
	}
	t := int64(ins.address+8) + int64(ins.off)*8
	if t >= 0 {
		return uint64(t), true
	}
	return 0, false
}

func isBlockTerminator(ins instruction) bool {
	op := ins.opcode
	cls := op & 0x07
	code := op & 0xf0
	if cls != classJMP && cls != classJMP32 {
		return false
	}
	return code != jmpCALL
}

// Parse lifts an eBPF or sBPF code region into LowIR.
func Parse(ctx context.Context, dialect Dialect, req core.ParseRequest) (*core.ParseResult, error) {
	diags := &diagCollector{}
	decoded, err := decodeInstructions(ctx, dialect, req, diags)
	if err != nil {
		return nil, err
	}
	if len(decoded) == 0 {
		return nil, fmt.Errorf("%s: no instructions decoded at 0x%x", dialect.Name(), req.Address)
	}
	regionEnd := req.Address + uint64(req.Reader.Size())
	blocks, blockIDs := buildBlocks(decoded, req.Address, regionEnd)
	facts := Facts(dialect)

	var relocs map[uint64]core.Relocation
	if len(req.Relocations) > 0 {
		relocs = make(map[uint64]core.Relocation, len(req.Relocations))
		for _, r := range req.Relocations {
			relocs[r.Address] = r
		}
	}
	l := &lifter{
		dialect:     dialect,
		regionStart: req.Address,
		regionEnd:   regionEnd,
		blockIDs:    blockIDs,
		relocs:      relocs,
		diags:       diags,
	}

	fn := core.Function{
		ID:      1,
		Address: decoded[0].address,
		Size:    uint64(req.Reader.Size()),
		Blocks:  make([]core.Block, 0, len(blocks)),
	}
	for i, blk := range blocks {
		fn.MachineInstructions += len(blk.insns)
		l.insns = make([]core.Instruction, 0, len(blk.insns)*3)
		for _, ins := range blk.insns {
			l.lift(ins)
		}
		if len(l.insns) == 0 || !isControlTransfer(l.insns[len(l.insns)-1].Kind) {
			endAddr := blk.start
			if len(blk.insns) > 0 {
				last := blk.insns[len(blk.insns)-1]
				endAddr = last.address + uint64(last.size)
			}
			if i+1 < len(blocks) {
				l.emit(core.OpJump, nil, nil, []core.BlockID{blockIDs[blocks[i+1].start]}, core.EffectNone, endAddr)
			} else {
				l.emit(core.OpTrap, []core.Operand{symOp(dialect.Name() + ".region-end")}, nil, nil, core.EffectMayTrap, endAddr)
				diags.add("block-falls-off-region", fmt.Sprintf("block at 0x%x reaches end of region", blk.start))
			}
		}
		fn.Blocks = append(fn.Blocks, core.Block{
			ID:           blockIDs[blk.start],
			Address:      blk.start,
			Instructions: l.insns,
		})
	}

	target := req.Target
	if target.ABI == "" {
		target.ABI = dialect.ABI()
	}
	ir := &core.LowIR{
		Target:    target,
		Frame:     facts.Frame,
		Registers: facts.Registers,
		Functions: []core.Function{fn},
	}
	res := &core.ParseResult{
		IR:          ir,
		Diagnostics: diags.finish(),
	}
	if req.WithAssembly {
		dis, _ := Disassemble(ctx, dialect, req)
		if dis != nil {
			res.Assembly = dis.Text
		}
	}
	return res, nil
}

type lifter struct {
	dialect     Dialect
	regionStart uint64
	regionEnd   uint64
	blockIDs    map[uint64]core.BlockID
	relocs      map[uint64]core.Relocation
	diags       *diagCollector
	nextVal     core.ValueID
	curAddr     uint64
	curSize     uint32
	curBytes    []byte
	insns       []core.Instruction
}

func (l *lifter) newVal(bits uint16) core.Value {
	l.nextVal++
	return core.Value{
		ID:   l.nextVal,
		Type: core.ValueType{Kind: core.TypeInteger, Bits: bits},
	}
}

func (l *lifter) emit(kind core.Opcode, ops []core.Operand, res []core.Value, targets []core.BlockID, effects core.Effect, addr uint64) {
	size := uint32(0)
	var raw []byte
	if addr == l.curAddr {
		size = l.curSize
		raw = l.curBytes
	}
	l.insns = append(l.insns, core.Instruction{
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

func regOp(name string) core.Operand {
	return core.Operand{
		Kind: core.OperandRegister,
		Type: core.ValueType{Kind: core.TypeInteger, Bits: 64},
		Name: name,
	}
}

func valOp(v core.Value) core.Operand {
	return core.Operand{Kind: core.OperandValue, Type: v.Type, Value: v.ID}
}

func literalBytes(v uint64, bits uint16) []byte {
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

func constOp(v uint64, bits uint16) core.Operand {
	return core.Operand{
		Kind:    core.OperandConstant,
		Type:    core.ValueType{Kind: core.TypeInteger, Bits: bits},
		Literal: literalBytes(v, bits),
	}
}

func addrOp(addr uint64) core.Operand {
	return core.Operand{
		Kind:    core.OperandConstant,
		Type:    core.ValueType{Kind: core.TypePointer, Bits: 64},
		Literal: literalBytes(addr, 64),
	}
}

func symOp(name string) core.Operand {
	return core.Operand{
		Kind: core.OperandSymbol,
		Type: core.ValueType{Kind: core.TypeOpaque},
		Name: name,
	}
}

func (l *lifter) constVal(v uint64, bits uint16) core.Value {
	res := l.newVal(bits)
	l.emit(core.OpConstant, []core.Operand{constOp(v, bits)}, []core.Value{res}, nil, core.EffectNone, l.curAddr)
	return res
}

func (l *lifter) readReg(r byte) core.Value {
	res := l.newVal(64)
	l.emit(core.OpReadRegister, []core.Operand{regOp(regName(r))}, []core.Value{res}, nil, core.EffectReadRegister, l.curAddr)
	return res
}

func (l *lifter) writeReg(r byte, v core.Value) {
	l.emit(core.OpWriteRegister, []core.Operand{regOp(regName(r)), valOp(v)}, nil, nil, core.EffectWriteRegister, l.curAddr)
}

func (l *lifter) truncTo(v core.Value, bits uint16) core.Value {
	if v.Type.Bits == bits {
		return v
	}
	res := l.newVal(bits)
	l.emit(core.OpTruncate, []core.Operand{valOp(v)}, []core.Value{res}, nil, core.EffectNone, l.curAddr)
	return res
}

func (l *lifter) zextTo(v core.Value, bits uint16) core.Value {
	if v.Type.Bits == bits {
		return v
	}
	res := l.newVal(bits)
	l.emit(core.OpZeroExtend, []core.Operand{valOp(v)}, []core.Value{res}, nil, core.EffectNone, l.curAddr)
	return res
}

func (l *lifter) sextTo(v core.Value, bits uint16) core.Value {
	if v.Type.Bits == bits {
		return v
	}
	res := l.newVal(bits)
	l.emit(core.OpSignExtend, []core.Operand{valOp(v)}, []core.Value{res}, nil, core.EffectNone, l.curAddr)
	return res
}

func (l *lifter) binOp(kind core.Opcode, lhs, rhs core.Value, bits uint16) core.Value {
	res := l.newVal(bits)
	l.emit(kind, []core.Operand{valOp(lhs), valOp(rhs)}, []core.Value{res}, nil, core.EffectNone, l.curAddr)
	return res
}

func (l *lifter) addrWithOffset(baseReg byte, off int16) core.Value {
	base := l.readReg(baseReg)
	if off == 0 {
		return base
	}
	disp := l.constVal(uint64(int64(off)), 64)
	return l.binOp(core.OpAdd, base, disp, 64)
}

func (l *lifter) lift(ins instruction) {
	l.curAddr = ins.address
	l.curSize = uint32(ins.size)
	l.curBytes = ins.raw

	if ins.invalid {
		l.emit(core.OpTrap, []core.Operand{symOp(l.dialect.Name() + ".invalid")}, nil, nil, core.EffectMayTrap, l.curAddr)
		return
	}

	op := ins.opcode
	cls := op & 0x07

	switch cls {
	case classLD:
		if op == (classLD | sizeDW | modeIMM) {
			imm := ins.imm64
			if rel, ok := l.relocs[ins.address]; ok && rel.IsResolved() {
				imm = rel.Value
			}
			v := l.constVal(imm, 64)
			l.writeReg(ins.dst, v)
			return
		}
		if suf, bits, ok := memSizeSuffix(op); ok {
			switch op & 0xe0 {
			case modeABS:
				ctx := l.readReg(6)
				off := l.constVal(uint64(int64(ins.imm)), 64)
				res := l.newVal(bits)
				l.emit(core.OpIntrinsic, []core.Operand{symOp("bpf.ldabs." + suf), valOp(ctx), valOp(off)}, []core.Value{res}, nil, core.EffectReadMemory, l.curAddr)
				l.writeReg(0, l.zextTo(res, 64))
				return
			case modeIND:
				ctx := l.readReg(6)
				src := l.readReg(ins.src)
				off := l.constVal(uint64(int64(ins.imm)), 64)
				res := l.newVal(bits)
				l.emit(core.OpIntrinsic, []core.Operand{symOp("bpf.ldind." + suf), valOp(ctx), valOp(src), valOp(off)}, []core.Value{res}, nil, core.EffectReadMemory, l.curAddr)
				l.writeReg(0, l.zextTo(res, 64))
				return
			}
		}
		l.unsupported(ins)

	case classLDX:
		_, bits, ok := memSizeSuffix(op)
		if !ok {
			l.unsupported(ins)
			return
		}
		mode := op & 0xe0
		if mode != modeMEM && mode != modeMEMSX {
			l.unsupported(ins)
			return
		}
		addr := l.addrWithOffset(ins.src, ins.off)
		loaded := l.newVal(bits)
		l.emit(core.OpLoad, []core.Operand{valOp(addr)}, []core.Value{loaded}, nil, core.EffectReadMemory, l.curAddr)
		var out core.Value
		if mode == modeMEMSX {
			out = l.sextTo(loaded, 64)
		} else {
			out = l.zextTo(loaded, 64)
		}
		l.writeReg(ins.dst, out)

	case classST:
		_, bits, ok := memSizeSuffix(op)
		if !ok || (op&0xe0) != modeMEM {
			l.unsupported(ins)
			return
		}
		addr := l.addrWithOffset(ins.dst, ins.off)
		val := l.constVal(uint64(int64(ins.imm)), bits)
		l.emit(core.OpStore, []core.Operand{valOp(addr), valOp(val)}, nil, nil, core.EffectWriteMemory, l.curAddr)

	case classSTX:
		_, bits, ok := memSizeSuffix(op)
		if !ok {
			l.unsupported(ins)
			return
		}
		addr := l.addrWithOffset(ins.dst, ins.off)
		srcVal := l.truncTo(l.readReg(ins.src), bits)
		switch op & 0xe0 {
		case modeMEM:
			l.emit(core.OpStore, []core.Operand{valOp(addr), valOp(srcVal)}, nil, nil, core.EffectWriteMemory, l.curAddr)
		case modeATOMIC:
			res := l.newVal(bits)
			l.emit(core.OpIntrinsic, []core.Operand{symOp(fmt.Sprintf("bpf.atomic.%d.0x%x", bits, uint32(ins.imm))), valOp(addr), valOp(srcVal)}, []core.Value{res}, nil, core.EffectReadMemory|core.EffectWriteMemory, l.curAddr)
			if ins.imm&0x01 != 0 { // BPF_FETCH
				l.writeReg(ins.src, l.zextTo(res, 64))
			}
		default:
			l.unsupported(ins)
		}

	case classALU, classALU64:
		l.liftALU(ins, cls == classALU)

	case classJMP, classJMP32:
		l.liftJMP(ins, cls == classJMP32)

	default:
		l.unsupported(ins)
	}
}

func (l *lifter) liftALU(ins instruction, is32 bool) {
	op := ins.opcode
	code := op & 0xf0
	useReg := (op & srcX) != 0
	bits := uint16(64)
	if is32 {
		bits = 32
	}

	readDst := func() core.Value {
		v := l.readReg(ins.dst)
		if is32 {
			return l.truncTo(v, 32)
		}
		return v
	}
	readRHS := func() core.Value {
		if useReg {
			v := l.readReg(ins.src)
			if is32 {
				return l.truncTo(v, 32)
			}
			return v
		}
		if is32 {
			return l.constVal(uint64(uint32(ins.imm)), 32)
		}
		return l.constVal(uint64(int64(ins.imm)), 64)
	}
	storeResult := func(v core.Value) {
		if is32 {
			// BPF ALU32 always zero-extends the 32-bit result into the 64-bit register.
			v = l.zextTo(v, 64)
		}
		l.writeReg(ins.dst, v)
	}

	switch code {
	case aluADD:
		storeResult(l.binOp(core.OpAdd, readDst(), readRHS(), bits))
	case aluSUB:
		storeResult(l.binOp(core.OpSub, readDst(), readRHS(), bits))
	case aluMUL:
		storeResult(l.binOp(core.OpMul, readDst(), readRHS(), bits))
	case aluOR:
		storeResult(l.binOp(core.OpOr, readDst(), readRHS(), bits))
	case aluAND:
		storeResult(l.binOp(core.OpAnd, readDst(), readRHS(), bits))
	case aluXOR:
		storeResult(l.binOp(core.OpXor, readDst(), readRHS(), bits))
	case aluLSH:
		mask := uint64(63)
		if is32 {
			mask = 31
		}
		sh := l.binOp(core.OpAnd, readRHS(), l.constVal(mask, bits), bits)
		storeResult(l.binOp(core.OpShl, readDst(), sh, bits))
	case aluRSH:
		mask := uint64(63)
		if is32 {
			mask = 31
		}
		sh := l.binOp(core.OpAnd, readRHS(), l.constVal(mask, bits), bits)
		storeResult(l.binOp(core.OpLShr, readDst(), sh, bits))
	case aluARSH:
		mask := uint64(63)
		if is32 {
			mask = 31
		}
		sh := l.binOp(core.OpAnd, readRHS(), l.constVal(mask, bits), bits)
		storeResult(l.binOp(core.OpAShr, readDst(), sh, bits))
	case aluNEG:
		res := l.newVal(bits)
		l.emit(core.OpNeg, []core.Operand{valOp(readDst())}, []core.Value{res}, nil, core.EffectNone, l.curAddr)
		storeResult(res)
	case aluMOV:
		rhs := readRHS()
		if useReg && (ins.off == 8 || ins.off == 16 || ins.off == 32) {
			narrow := l.truncTo(rhs, uint16(ins.off))
			rhs = l.sextTo(narrow, bits)
		}
		storeResult(rhs)
	case aluDIV, aluMOD:
		lhs := readDst()
		rhs := readRHS()
		divOp := core.OpUDiv
		if ins.off == 1 {
			divOp = core.OpSDiv
		}
		if l.dialect == DialectEBPF {
			// RFC 9669 eBPF: division/modulo by zero produces 0 (never traps).
			// Branchless UBSan-safe guarding: divisor = (rhs == 0 ? 1 : rhs).
			zero := l.constVal(0, bits)
			one := l.constVal(1, bits)
			isZero := l.newVal(1)
			l.emit(core.OpEqual, []core.Operand{valOp(rhs), valOp(zero)}, []core.Value{isZero}, nil, core.EffectNone, l.curAddr)
			safeDiv := l.newVal(bits)
			l.emit(core.OpSelect, []core.Operand{valOp(isZero), valOp(one), valOp(rhs)}, []core.Value{safeDiv}, nil, core.EffectNone, l.curAddr)
			q := l.binOp(divOp, lhs, safeDiv, bits)
			var rawRes core.Value
			if code == aluDIV {
				rawRes = q
			} else {
				prod := l.binOp(core.OpMul, q, safeDiv, bits)
				rawRes = l.binOp(core.OpSub, lhs, prod, bits)
			}
			guarded := l.newVal(bits)
			l.emit(core.OpSelect, []core.Operand{valOp(isZero), valOp(zero), valOp(rawRes)}, []core.Value{guarded}, nil, core.EffectNone, l.curAddr)
			storeResult(guarded)
		} else {
			// Solana sBPF: division/modulo by zero faults (distinct from eBPF).
			q := l.binOp(divOp, lhs, rhs, bits)
			if code == aluDIV {
				storeResult(q)
			} else {
				prod := l.binOp(core.OpMul, q, rhs, bits)
				storeResult(l.binOp(core.OpSub, lhs, prod, bits))
			}
		}
	case aluEND:
		dstVal := l.readReg(ins.dst)
		intrinsic := fmt.Sprintf("bpf.bswap.%d", ins.imm)
		if !useReg {
			intrinsic = fmt.Sprintf("bpf.tole.%d", ins.imm)
		} else if !is32 {
			intrinsic = fmt.Sprintf("bpf.bswap.%d", ins.imm)
		} else {
			intrinsic = fmt.Sprintf("bpf.tobe.%d", ins.imm)
		}
		res := l.newVal(64)
		l.emit(core.OpIntrinsic, []core.Operand{symOp(intrinsic), valOp(dstVal)}, []core.Value{res}, nil, core.EffectNone, l.curAddr)
		l.writeReg(ins.dst, res)
	default:
		l.unsupported(ins)
	}
}

func (l *lifter) liftJMP(ins instruction, is32 bool) {
	op := ins.opcode
	code := op & 0xf0
	useReg := (op & srcX) != 0
	nextAddr := ins.address + uint64(ins.size)

	// EXIT
	if op == (classJMP | jmpEXIT) {
		retVal := l.readReg(0)
		l.emit(core.OpReturn, []core.Operand{valOp(retVal)}, nil, nil, core.EffectNone, l.curAddr)
		return
	}

	// Unconditional jump (JA / JA32)
	if op == (classJMP|jmpJA) || op == (classJMP32|jmpJA) {
		if target, ok := branchTarget(ins); ok {
			if bid, ok := l.blockIDs[target]; ok {
				l.emit(core.OpJump, nil, nil, []core.BlockID{bid}, core.EffectNone, l.curAddr)
				return
			}
			l.diags.add("branch-target-outside-region", fmt.Sprintf("jump target 0x%x outside region", target))
			l.emit(core.OpJump, []core.Operand{addrOp(target)}, nil, nil, core.EffectUnknown, l.curAddr)
			return
		}
		l.emit(core.OpTrap, []core.Operand{symOp(l.dialect.Name() + ".bad-jump")}, nil, nil, core.EffectMayTrap, l.curAddr)
		return
	}

	// CALL / CALLX
	if code == jmpCALL {
		if !useReg {
			if rel, ok := l.relocs[ins.address]; ok {
				if rel.IsResolved() {
					l.emit(core.OpCall, []core.Operand{addrOp(rel.Value)}, nil, nil, core.EffectCall, l.curAddr)
					return
				}
				if rel.Symbol != "" {
					l.emit(core.OpCall, []core.Operand{symOp(rel.Symbol)}, nil, nil, core.EffectCall, l.curAddr)
					return
				}
			}
			if target, ok := internalCallTarget(l.dialect, ins, l.regionStart, l.regionEnd); ok {
				l.emit(core.OpCall, []core.Operand{addrOp(target)}, nil, nil, core.EffectCall, l.curAddr)
				return
			}
			var symName string
			if l.dialect == DialectSBPF {
				symName = fmt.Sprintf("sol_syscall_0x%08x", uint32(ins.imm))
			} else {
				symName = fmt.Sprintf("bpf_helper_%d", ins.imm)
			}
			l.emit(core.OpCall, []core.Operand{symOp(symName)}, nil, nil, core.EffectCall, l.curAddr)
			return
		}
		// CALLX (0x8d) is valid ONLY in sBPF, never in standard RFC 9669 eBPF.
		if l.dialect == DialectSBPF {
			fnPtr := l.readReg(callxRegister(ins))
			l.emit(core.OpCall, []core.Operand{valOp(fnPtr)}, nil, nil, core.EffectCall, l.curAddr)
			return
		}
		l.diags.add("ebpf-unsupported-callx", fmt.Sprintf("register-indirect callx (0x8d) at 0x%x is an sBPF instruction, not valid in RFC 9669 eBPF", l.curAddr))
		l.emit(core.OpTrap, []core.Operand{symOp("ebpf.invalid-callx")}, nil, nil, core.EffectMayTrap, l.curAddr)
		return
	}

	// Conditional branches (64-bit JMP or 32-bit JMP32)
	bits := uint16(64)
	if is32 {
		bits = 32
	}
	lhs := l.readReg(ins.dst)
	if is32 {
		lhs = l.truncTo(lhs, 32)
	}
	var rhs core.Value
	if useReg {
		rhs = l.readReg(ins.src)
		if is32 {
			rhs = l.truncTo(rhs, 32)
		}
	} else if is32 {
		rhs = l.constVal(uint64(uint32(ins.imm)), 32)
	} else {
		rhs = l.constVal(uint64(int64(ins.imm)), 64)
	}

	var cond core.Value
	negate := func(c core.Value) core.Value {
		one := l.constVal(1, 1)
		return l.binOp(core.OpXor, c, one, 1)
	}
	cmp := func(kind core.Opcode, a, b core.Value) core.Value {
		c := l.newVal(1)
		l.emit(kind, []core.Operand{valOp(a), valOp(b)}, []core.Value{c}, nil, core.EffectNone, l.curAddr)
		return c
	}

	switch code {
	case jmpJEQ:
		cond = cmp(core.OpEqual, lhs, rhs)
	case jmpJNE:
		cond = negate(cmp(core.OpEqual, lhs, rhs))
	case jmpJGT:
		cond = cmp(core.OpULess, rhs, lhs)
	case jmpJGE:
		cond = negate(cmp(core.OpULess, lhs, rhs))
	case jmpJLT:
		cond = cmp(core.OpULess, lhs, rhs)
	case jmpJLE:
		cond = negate(cmp(core.OpULess, rhs, lhs))
	case jmpJSGT:
		cond = cmp(core.OpSLess, rhs, lhs)
	case jmpJSGE:
		cond = negate(cmp(core.OpSLess, lhs, rhs))
	case jmpJSLT:
		cond = cmp(core.OpSLess, lhs, rhs)
	case jmpJSLE:
		cond = negate(cmp(core.OpSLess, rhs, lhs))
	case jmpJSET:
		masked := l.binOp(core.OpAnd, lhs, rhs, bits)
		zero := l.constVal(0, bits)
		cond = negate(cmp(core.OpEqual, masked, zero))
	default:
		l.unsupported(ins)
		return
	}

	target, hasTarget := branchTarget(ins)
	trueID, hasTrue := l.blockIDs[target]
	falseID, hasFalse := l.blockIDs[nextAddr]
	if hasTarget && hasTrue && hasFalse {
		l.emit(core.OpBranch, []core.Operand{valOp(cond)}, nil, []core.BlockID{trueID, falseID}, core.EffectNone, l.curAddr)
		return
	}
	if !hasTrue {
		l.diags.add("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", target))
	}
	if hasFalse {
		l.emit(core.OpJump, nil, nil, []core.BlockID{falseID}, core.EffectNone, l.curAddr)
		return
	}
	if hasTarget {
		l.emit(core.OpBranch, []core.Operand{valOp(cond), addrOp(target)}, nil, nil, core.EffectUnknown, l.curAddr)
		return
	}
	l.emit(core.OpTrap, []core.Operand{symOp(l.dialect.Name() + ".bad-branch")}, nil, nil, core.EffectMayTrap, l.curAddr)
}

func (l *lifter) unsupported(ins instruction) {
	l.diags.add("bpf-unsupported-opcode", fmt.Sprintf("unsupported %s opcode 0x%02x at 0x%x", l.dialect.Name(), ins.opcode, ins.address))
	l.emit(core.OpTrap, []core.Operand{symOp(fmt.Sprintf("%s.op_0x%02x", l.dialect.Name(), ins.opcode))}, nil, nil, core.EffectMayTrap, l.curAddr)
}

func isControlTransfer(k core.Opcode) bool {
	switch k {
	case core.OpJump, core.OpBranch, core.OpSwitch, core.OpReturn, core.OpTrap:
		return true
	}
	return false
}
