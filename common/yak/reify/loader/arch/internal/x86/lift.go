package x86

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"golang.org/x/arch/x86/x86asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type lifter struct {
	profile        Profile
	blockIDs       map[uint64]core.BlockID
	diagnostics    *diagnostics
	nextValue      core.ValueID
	values         []core.ValueType
	currentAddress uint64
	currentSize    uint32

	instructions []core.Instruction
	variadic     bool
	// pushedPC is the address a call-to-next-instruction pushed, and
	// hasPushedPC says whether a pop may still read it.
	pushedPC    uint64
	hasPushedPC bool
	// pcThunks marks the addresses of the call/pop idiom that reads the program
	// counter. A call to the next instruction alone is not enough: the following
	// instruction has to be the pop that consumes it.
	pcThunks         map[uint64]bool
	jumpOverThunks   map[uint64]pcThunkInfo
	pushedPCByTarget map[uint64]uint64
	skipStackPopAt   map[uint64]bool
	forcedJumps      map[uint64]uint64
	noReturnTargets  map[uint64]bool
	readMem          func(uint64, int) ([]byte, bool)
	regionBytes      []byte
	regionStart      uint64
	// jumpTables holds resolved indirect switch jumps for this function.
	jumpTables   map[uint64]resolvedJumpTable
	captureIndex map[uint64]uint64
	capturedKeys map[uint64]core.ValueID
	nextBlockID  core.BlockID
	extraBlocks  []core.Block
	pendingMain  []core.Instruction
	blockInsts   []instruction
	blockPos     int
	relocations  []core.Relocation
}

type place struct {
	reg     string
	bits    uint16
	memory  bool
	address core.ValueID
}

func liftFunctions(ctx context.Context, profile Profile, target core.Target, functions []function, blockIDs map[uint64]core.BlockID, prog *decodedProgram, request core.ParseRequest, diagnostics *diagnostics) (*core.LowIR, error) {
	ir := &core.LowIR{Target: target, Frame: profile.FrameFor(target), Registers: profile.RegistersFor(target), Canary: profile.Canary}
	for index, functionBody := range functions {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		fn, err := liftFunction(ctx, profile, target, functionBody, core.FunctionID(index+1), blockIDs, prog, request, diagnostics)
		if err != nil {
			return nil, err
		}
		ir.Functions = append(ir.Functions, fn)
	}
	return ir, nil
}

func liftFunction(ctx context.Context, profile Profile, target core.Target, functionBody function, id core.FunctionID, blockIDs map[uint64]core.BlockID, prog *decodedProgram, request core.ParseRequest, diagnostics *diagnostics) (core.Function, error) {
	blocks := functionBody.blocks
	function := core.Function{
		ID:      id,
		Address: blocks[0].start,
		Blocks:  make([]core.Block, 0, len(blocks)),
	}
	totalInsts := 0
	for i := range blocks {
		totalInsts += len(blocks[i].instructions)
	}
	function.MachineInstructions = totalInsts
	valCap := totalInsts*3 + 1
	if valCap < 16 {
		valCap = 16
	}
	var jumpTables map[uint64]resolvedJumpTable
	if prog != nil {
		jumpTables = prog.jumpTables
	}
	var captureIndex map[uint64]uint64
	var capturedKeys map[uint64]core.ValueID
	if len(jumpTables) > 0 {
		captureIndex = make(map[uint64]uint64, len(jumpTables))
		capturedKeys = make(map[uint64]core.ValueID, len(jumpTables))
		for jmpAddr, jt := range jumpTables {
			captureIndex[jt.captureAddr] = jmpAddr
		}
	}
	var forcedJumps map[uint64]uint64
	var jumpOverThunks map[uint64]pcThunkInfo
	var pushedPCByTarget map[uint64]uint64
	var regionBytes []byte
	var regionStart uint64
	if prog != nil {
		forcedJumps = prog.forcedJumps
		jumpOverThunks = prog.jumpOverThunks
		regionBytes = prog.regionBytes
		regionStart = prog.regionStart
		if len(jumpOverThunks) > 0 {
			pushedPCByTarget = make(map[uint64]uint64, len(jumpOverThunks))
			for _, info := range jumpOverThunks {
				pushedPCByTarget[info.target] = info.returnAddr
			}
		}
	}
	lifter := &lifter{
		profile:          profile,
		blockIDs:         blockIDs,
		diagnostics:      diagnostics,
		values:           make([]core.ValueType, 1, valCap),
		jumpTables:       jumpTables,
		captureIndex:     captureIndex,
		capturedKeys:     capturedKeys,
		nextBlockID:      core.BlockID(len(blocks) + 1),
		relocations:      request.Relocations,
		forcedJumps:      forcedJumps,
		jumpOverThunks:   jumpOverThunks,
		pushedPCByTarget: pushedPCByTarget,
		noReturnTargets:  request.NoReturnTargets,
		readMem:          request.ReadMemory,
		regionBytes:      regionBytes,
		regionStart:      regionStart,
	}
	lifter.pcThunks = findPCThunks(blocks, request.Relocations)
	for index, block := range blocks {
		if index&255 == 0 && ctx != nil {
			if err := ctx.Err(); err != nil {
				return core.Function{}, err
			}
		}
		lifter.instructions = make([]core.Instruction, 0, len(block.instructions)*2)
		lifter.extraBlocks = nil
		lifter.pendingMain = nil
		lifter.blockInsts = block.instructions
		for pos, instruction := range block.instructions {
			lifter.blockPos = pos
			lifter.lift(instruction)
		}
		if len(lifter.instructions) == 0 || !controlTransfer(lifter.instructions[len(lifter.instructions)-1].Kind) {
			end := block.start
			endsWithNoReturn := false
			if len(block.instructions) > 0 {
				last := block.instructions[len(block.instructions)-1]
				end = last.address + uint64(last.size)
				if last.inst.Op == x86asm.CALL {
					if t, okT := directTarget(last); okT && lifter.noReturnTargets[t] {
						endsWithNoReturn = true
					}
				}
			}
			if endsWithNoReturn {
				lifter.emit(core.OpTrap, []core.Operand{symbolOperand("noreturn")}, nil, nil, core.EffectMayTrap|core.EffectUnknown, end)
			} else if next, ok := blockIDs[end]; ok {
				lifter.emit(core.OpJump, nil, nil, []core.BlockID{next}, core.EffectNone, end)
			} else {
				lifter.emit(core.OpTrap, []core.Operand{symbolOperand("region-end")}, nil, nil, core.EffectMayTrap|core.EffectUnknown, end)
				diagnostics.add("block-falls-off-region", fmt.Sprintf("block at 0x%x reaches the end of the decoded region", block.start))
			}
		}
		function.Blocks = append(function.Blocks, core.Block{ID: core.BlockID(index + 1), Address: block.start, Instructions: lifter.instructions})
		if len(lifter.extraBlocks) > 0 {
			function.Blocks = append(function.Blocks, lifter.extraBlocks...)
		}
	}
	return function, nil
}

func variadicSetup(ins instruction) bool {
	args := args(ins)
	if len(args) != 2 {
		return false
	}
	destination, ok := args[0].(x86asm.Reg)
	if !ok || (destination != x86asm.AL && destination != x86asm.EAX && destination != x86asm.RAX) {
		return false
	}
	if source, ok := args[1].(x86asm.Reg); ok {
		return source == destination && ins.inst.Op == x86asm.XOR
	}
	if source, ok := args[1].(x86asm.Imm); ok {
		return source >= 0 && source <= 8
	}
	return false
}

func (l *lifter) lift(ins instruction) {
	l.currentAddress, l.currentSize = ins.address, uint32(ins.size)
	if jmpAddr, ok := l.captureIndex[ins.address]; ok {
		if jt, hasJT := l.jumpTables[jmpAddr]; hasJT {
			if name, bits, okReg := l.profile.register(jt.indexReg); okReg {
				l.capturedKeys[jmpAddr] = l.readRegister(ins.address, name, bits)
			}
		}
	}
	if variadicSetup(ins) {
		l.variadic = true
	}
	if ins.endbr != "" {
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86." + ins.endbr)}, nil, nil, core.EffectNone, ins.address)
		return
	}
	if ins.vector != nil {
		l.liftVector(ins)
		return
	}
	if hasPrefix(ins, x86asm.PrefixLOCK) {
		l.diagnostics.add("atomic-prefix-unmodeled", fmt.Sprintf("LOCK prefix at 0x%x is not modeled as an atomic effect", ins.address))
	}
	if ins.inst.Op == x86asm.MOV && len(l.pushedPCByTarget) > 0 {
		if pc, ok := l.pushedPCByTarget[ins.address]; ok && isStackTopMem(l.profile, ins.inst.Args[1]) {
			if dst, okReg := ins.inst.Args[0].(x86asm.Reg); okReg {
				if name, bits, okName := l.profile.register(dst); okName {
					nextAddr := ins.address + uint64(ins.size)
					if l.blockPos+1 < len(l.blockInsts) && l.blockInsts[l.blockPos+1].address == nextAddr && isStackPopAdjust(l.profile, l.blockInsts[l.blockPos+1]) {
						val := l.pointerConstant(ins.address, pc)
						l.writeRegister(ins.address, name, bits, val)
						if l.skipStackPopAt == nil {
							l.skipStackPopAt = make(map[uint64]bool)
						}
						l.skipStackPopAt[nextAddr] = true
						return
					}
				}
			}
		}
	}
	if len(l.skipStackPopAt) > 0 && l.skipStackPopAt[ins.address] {
		delete(l.skipStackPopAt, ins.address)
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
		return
	}
	switch ins.inst.Op {
	case x86asm.NOP:
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
	case x86asm.MOV, x86asm.MOVAPS, x86asm.MOVUPS, x86asm.MOVDQA, x86asm.MOVDQU, x86asm.MOVAPD, x86asm.MOVUPD, x86asm.MOVD, x86asm.MOVQ:
		// MOVSD and MOVQ are also the names of the string and MMX moves. The
		// operand shape decides which one this is.
		if isStringMove(ins) {
			l.stringOperation(ins)
			return
		}
		if (ins.inst.Op == x86asm.MOVAPS || ins.inst.Op == x86asm.MOVAPD || ins.inst.Op == x86asm.MOVUPS || ins.inst.Op == x86asm.MOVUPD) && l.liftXMMRegMove(ins) {
			return
		}
		if (ins.inst.Op == x86asm.MOVQ || ins.inst.Op == x86asm.MOVD) && l.liftXMMGPRBitcast(ins) {
			return
		}
		if l.liftIntSIMD(ins) {
			return
		}
		if isVectorOpcode(ins.inst) {
			l.vectorOperation(ins)
			return
		}
		l.move(ins)
	case x86asm.MOVSS:
		if l.liftScalarFP(ins) {
			return
		}
		l.vectorOperation(ins)
	case x86asm.MOVZX:
		l.extend(ins, core.OpZeroExtend)
	case x86asm.MOVSX, x86asm.MOVSXD:
		l.extend(ins, core.OpSignExtend)
	case x86asm.LEA:
		l.lea(ins)
	case x86asm.ADD:
		l.binary(ins, core.OpAdd, "add")
	case x86asm.ADC:
		l.carryBinary(ins, core.OpAdd, "adc")
	case x86asm.SUB:
		l.binary(ins, core.OpSub, "sub")
	case x86asm.SBB:
		l.carryBinary(ins, core.OpSub, "sbb")
	case x86asm.INC:
		l.increment(ins, core.OpAdd, "inc")
	case x86asm.DEC:
		l.increment(ins, core.OpSub, "dec")
	case x86asm.ROL:
		l.rotate(ins, "rol")
	case x86asm.ROR:
		l.rotate(ins, "ror")
	case x86asm.RCL:
		l.rotate(ins, "rcl")
	case x86asm.RCR:
		l.rotate(ins, "rcr")
	case x86asm.BSF:
		l.bitScan(ins, "bsf")
	case x86asm.BSR:
		l.bitScan(ins, "bsr")
	case x86asm.BSWAP:
		l.byteSwap(ins)
	case x86asm.XADD:
		l.readModifyWrite(ins, "xadd")
	case x86asm.CMPXCHG:
		l.readModifyWrite(ins, "cmpxchg")
	case x86asm.MOVSB, x86asm.MOVSW, x86asm.MOVSD, x86asm.MOVSQ,
		x86asm.STOSB, x86asm.STOSW, x86asm.STOSQ,
		x86asm.LODSB, x86asm.LODSW, x86asm.LODSQ,
		x86asm.SCASB, x86asm.SCASW, x86asm.SCASQ,
		x86asm.CMPSB, x86asm.CMPSW, x86asm.CMPSQ:
		if ins.inst.Op == x86asm.MOVSD && l.liftScalarFP(ins) {
			return
		}
		l.stringOperation(ins)
	case x86asm.STOSD, x86asm.SCASD, x86asm.CMPSD:
		if ins.inst.Op == x86asm.CMPSD && l.liftScalarFP(ins) {
			return
		}
		l.stringOperation(ins)
	case x86asm.AND:
		l.binary(ins, core.OpAnd, "and")
	case x86asm.OR:
		l.binary(ins, core.OpOr, "or")
	case x86asm.XOR:
		l.binary(ins, core.OpXor, "xor")
	case x86asm.PXOR, x86asm.XORPS, x86asm.XORPD, x86asm.ANDPS, x86asm.ANDPD, x86asm.ORPS, x86asm.ORPD:
		if ins.inst.Op == x86asm.PXOR && l.liftIntSIMD(ins) {
			return
		}
		if (ins.inst.Op == x86asm.XORPS || ins.inst.Op == x86asm.XORPD) && l.liftXMMZeroIdiom(ins) {
			return
		}
		if ins.inst.Op != x86asm.PXOR && l.liftXMMRIPBitwise(ins) {
			return
		}
		l.vectorBinary(ins)
	case x86asm.CMP:
		l.compare(ins, "cmp")
	case x86asm.TEST:
		l.compare(ins, "test")
	case x86asm.BT:
		l.bitTest(ins)
	case x86asm.BTS:
		l.bitModify(ins, "bts")
	case x86asm.BTR:
		l.bitModify(ins, "btr")
	case x86asm.BTC:
		l.bitModify(ins, "btc")
	case x86asm.RDTSC, x86asm.RDTSCP, x86asm.RDPMC, x86asm.CPUID:
		l.timestamp(ins)
	case x86asm.MFENCE, x86asm.LFENCE, x86asm.SFENCE, x86asm.PAUSE:
	case x86asm.MUL:
		l.multiply(ins)
	case x86asm.DIV:
		l.divide(ins, "div")
	case x86asm.IDIV:
		l.divide(ins, "idiv")
	case x86asm.PUNPCKLQDQ:
		if l.liftIntSIMD(ins) {
			return
		}
		l.vectorIntrinsic(ins, "x86.punpcklqdq")
	case x86asm.NEG:
		l.unary(ins, core.OpNeg, "neg")
	case x86asm.NOT:
		l.unary(ins, core.OpNot, "")
	case x86asm.IMUL:
		l.imul(ins)
	case x86asm.SHL:
		l.shift(ins, core.OpShl, "shl")
	case x86asm.SHR:
		l.shift(ins, core.OpLShr, "shr")
	case x86asm.SAR:
		l.shift(ins, core.OpAShr, "sar")
	case x86asm.SHLD:
		l.doubleShift(ins, true)
	case x86asm.SHRD:
		l.doubleShift(ins, false)
	case x86asm.PUSH:
		l.push(ins)
	case x86asm.POP:
		l.pop(ins)
	case x86asm.PUSHFQ, x86asm.PUSHF, x86asm.PUSHFD:
		width := l.profile.Bits
		if ins.inst.Op == x86asm.PUSHFQ {
			width = 64
		}
		l.pushValue(ins, l.readRegister(ins.address, l.profile.Flags, width))
	case x86asm.POPFQ, x86asm.POPF, x86asm.POPFD:
		width := l.profile.Bits
		if ins.inst.Op == x86asm.POPFQ {
			width = 64
		}
		l.popIntoRegister(ins, l.profile.Flags, width)
	case x86asm.CLD, x86asm.STD, x86asm.CLI, x86asm.STI, x86asm.CLC, x86asm.STC, x86asm.CMC:
		// Direction, interrupt and carry control. They change no register the
		// decompiler tracks, so the flag write stays visible as an intrinsic.
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86." + x86OpName(ins.inst.Op))}, nil, nil,
			core.EffectWriteRegister|core.EffectUnknown, ins.address)
	case x86asm.POPCNT, x86asm.LZCNT, x86asm.TZCNT:
		l.bitCount(ins)
	case x86asm.PUSHAD:
		l.pushAll(ins)
	case x86asm.POPAD:
		l.popAll(ins)
	case x86asm.CMPXCHG8B, x86asm.CMPXCHG16B:
		l.compareExchange(ins)
	case x86asm.EMMS:
		// Empty MMX state: a no-op for the modeled registers.
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
	case x86asm.OUT, x86asm.OUTSB, x86asm.OUTSW, x86asm.OUTSD,
		x86asm.IN, x86asm.INSB, x86asm.INSW, x86asm.INSD,
		x86asm.XGETBV, x86asm.XSETBV, x86asm.RDRAND,
		x86asm.LGDT, x86asm.LIDT, x86asm.SGDT, x86asm.SIDT, x86asm.LLDT,
		x86asm.SLDT, x86asm.LTR, x86asm.STR, x86asm.LMSW, x86asm.SMSW,
		x86asm.LAR, x86asm.LSL, x86asm.VERR, x86asm.VERW, x86asm.CLTS,
		x86asm.INVD, x86asm.WBINVD, x86asm.SWAPGS, x86asm.SYSRET,
		x86asm.SYSEXIT, x86asm.INVLPG:
		// Privileged or architectural-register access: keep the mnemonic, the
		// registers it touches stay unknown.
		l.architectural(ins)
	case x86asm.VZEROUPPER:
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86." + x86OpName(ins.inst.Op))}, nil, nil,
			core.EffectWriteRegister|core.EffectUnknown, ins.address)
	case x86asm.PREFETCHNTA, x86asm.PREFETCHT0, x86asm.PREFETCHT1, x86asm.PREFETCHT2,
		x86asm.CLFLUSH:
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86." + x86OpName(ins.inst.Op))}, nil, nil,
			core.EffectReadMemory|core.EffectUnknown, ins.address)
	case x86asm.XLATB:
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86.xlatb")}, nil, nil,
			core.EffectReadMemory|core.EffectUnknown, ins.address)
	case x86asm.LEAVE:
		l.leave(ins)
	case x86asm.XCHG:
		l.xchg(ins)
	case x86asm.CDQ:
		l.signExtendAccumulator(ins, "eax", "edx", 32)
	case x86asm.CQO:
		l.signExtendAccumulator(ins, l.profile.Accumulator, l.profile.AccumulatorHigh, 64)
	case x86asm.CWD:
		l.signExtendAccumulator(ins, "ax", "dx", 16)
	case x86asm.CDQE:
		l.extendFixed(ins, "eax", 32, l.profile.Accumulator, 64, core.OpSignExtend)
	case x86asm.CWDE:
		l.extendFixed(ins, "ax", 16, "eax", 32, core.OpSignExtend)
	case x86asm.JMP:
		l.jump(ins)
	case x86asm.CALL:
		l.call(ins)
	case x86asm.RET:
		l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
	case x86asm.SYSCALL:
		if l.profile.Bits == 64 {
			nr := l.readRegister(ins.address, "rax", 64)
			a0 := l.readRegister(ins.address, "rdi", 64)
			a1 := l.readRegister(ins.address, "rsi", 64)
			a2 := l.readRegister(ins.address, "rdx", 64)
			a3 := l.readRegister(ins.address, "r10", 64)
			a4 := l.readRegister(ins.address, "r8", 64)
			a5 := l.readRegister(ins.address, "r9", 64)
			ret := l.operation(ins, core.OpIntrinsic, []core.Operand{
				symbolOperand("x86.syscall"),
				l.value(nr), l.value(a0), l.value(a1), l.value(a2),
				l.value(a3), l.value(a4), l.value(a5),
			}, 64, core.EffectCall|core.EffectReadMemory|core.EffectWriteMemory|core.EffectMayTrap|core.EffectUnknown)
			l.writeRegister(ins.address, "rax", 64, ret)
			return
		}
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86.syscall")}, nil, nil, core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
	case x86asm.SYSENTER:
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86." + strings.ToLower(ins.inst.Op.String()))}, nil, nil, core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
	case x86asm.INT:
		if immediate, ok := ins.inst.Args[0].(x86asm.Imm); ok && immediate == 0x80 && l.profile.Bits == 32 {
			// Linux i386 int 0x80 syscall ABI: eax = nr, ebx/ecx/edx/esi/edi/ebp = args, eax = return.
			nr := l.readRegister(ins.address, "eax", 32)
			a0 := l.readRegister(ins.address, "ebx", 32)
			a1 := l.readRegister(ins.address, "ecx", 32)
			a2 := l.readRegister(ins.address, "edx", 32)
			a3 := l.readRegister(ins.address, "esi", 32)
			a4 := l.readRegister(ins.address, "edi", 32)
			a5 := l.readRegister(ins.address, "ebp", 32)
			ret := l.operation(ins, core.OpIntrinsic, []core.Operand{
				symbolOperand("x86.int80"),
				l.value(nr), l.value(a0), l.value(a1), l.value(a2),
				l.value(a3), l.value(a4), l.value(a5),
			}, 32, core.EffectCall|core.EffectReadMemory|core.EffectWriteMemory|core.EffectMayTrap|core.EffectUnknown)
			l.writeRegister(ins.address, "eax", 32, ret)
			return
		}
		// Every other INT is a trap; vector 3 is the breakpoint, others are
		// firmware/BIOS entries and carry the vector in the symbol.
		trap := "int3"
		if immediate, ok := ins.inst.Args[0].(x86asm.Imm); ok && immediate != 3 {
			trap = fmt.Sprintf("int %#x", uint64(immediate))
		}
		l.trap(ins, trap)
	case x86asm.UD2, x86asm.HLT:
		l.trap(ins, strings.ToLower(ins.inst.Op.String()))
	case x86asm.IRET, x86asm.IRETD, x86asm.IRETQ:
		l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
	default:
		name := ins.inst.Op.String()
		switch {
		case isX87Opcode(ins.inst):
			l.x87Operation(ins)
		case l.liftScalarFP(ins):
			return
		case l.liftIntSIMD(ins):
			return
		case isVectorOpcode(ins.inst):
			l.vectorOperation(ins)
		case strings.HasPrefix(name, "J") && name != "JMP":
			l.branch(ins)
		case strings.HasPrefix(name, "SET"):
			l.setCondition(ins)
		case strings.HasPrefix(name, "CMOV"):
			l.conditionalMove(ins)
		default:
			l.unsupported(ins)
		}
	}
}

func (l *lifter) move(ins instruction) {
	args := args(ins)
	if len(args) == 2 && (isSegmentRegister(args[0]) || isSegmentRegister(args[1])) {
		l.segmentMove(ins, args)
		return
	}
	if len(args) != 2 || !isMovable(args[0]) || !isSource(args[1]) {
		l.unsupported(ins)
		return
	}
	destinationBits := l.argBits(ins, args[0], l.profile.Bits)
	sourceBits := l.argBits(ins, args[1], destinationBits)
	destination, ok := l.place(ins, args[0], destinationBits)
	if !ok {
		l.unsupported(ins)
		return
	}
	value, ok := l.readSource(ins, args[1], sourceBits)
	if !ok {
		l.unsupported(ins)
		return
	}
	if sourceBits != destinationBits {
		_, immediate := args[1].(x86asm.Imm)
		value = l.coerce(ins, value, sourceBits, destinationBits, immediate)
	}
	l.writePlace(ins, destination, value)
}

func (l *lifter) extend(ins instruction, kind core.Opcode) {
	args := args(ins)
	if len(args) != 2 || !isGPRDestination(args[0]) || !isSource(args[1]) {
		l.unsupported(ins)
		return
	}
	destinationBits := l.argBits(ins, args[0], l.profile.Bits)
	sourceBits := l.argBits(ins, args[1], destinationBits)
	destination, ok := l.place(ins, args[0], destinationBits)
	if !ok {
		l.unsupported(ins)
		return
	}
	value, ok := l.readSource(ins, args[1], sourceBits)
	if !ok {
		l.unsupported(ins)
		return
	}
	extended := l.operation(ins, kind, []core.Operand{l.value(value)}, destinationBits, core.EffectNone)
	l.writePlace(ins, destination, extended)
}

func (l *lifter) lea(ins instruction) {
	args := args(ins)
	if len(args) != 2 || !isGPRDestination(args[0]) {
		l.unsupported(ins)
		return
	}
	memory, ok := args[1].(x86asm.Mem)
	if !ok {
		l.unsupported(ins)
		return
	}
	destinationBits := l.argBits(ins, args[0], l.profile.Bits)
	destination, ok := l.place(ins, args[0], destinationBits)
	if !ok {
		l.unsupported(ins)
		return
	}
	address := l.address(ins, memory)
	if destinationBits != l.profile.Bits {
		address = l.operation(ins, core.OpTruncate, []core.Operand{l.value(address)}, destinationBits, core.EffectNone)
	}
	l.writePlace(ins, destination, address)
}

func (l *lifter) binary(ins instruction, kind core.Opcode, flag string) {
	args := args(ins)
	if len(args) != 2 || !isGPRDestination(args[0]) || !isSource(args[1]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	destination, ok := l.place(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	left, ok := l.readPlace(ins, destination)
	if !ok {
		l.unsupported(ins)
		return
	}
	right, ok := l.readSource(ins, args[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
	l.writePlace(ins, destination, result)
	if flag != "" {
		l.setFlags(ins, flag, left, right, result)
	}
}

func (l *lifter) vectorBinary(ins instruction) {
	args := args(ins)
	if len(args) != 2 || !isMovable(args[0]) || !isSource(args[1]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], 128)
	destination, ok := l.place(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	left, ok := l.readPlace(ins, destination)
	if !ok {
		l.unsupported(ins)
		return
	}
	right, ok := l.readSource(ins, args[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	kind := core.OpXor
	if ins.inst.Op == x86asm.MOV && len(l.pushedPCByTarget) > 0 {
		if pc, ok := l.pushedPCByTarget[ins.address]; ok && isStackTopMem(l.profile, ins.inst.Args[1]) {
			if dst, okReg := ins.inst.Args[0].(x86asm.Reg); okReg {
				if name, bits, okName := l.profile.register(dst); okName {
					nextAddr := ins.address + uint64(ins.size)
					if l.blockPos+1 < len(l.blockInsts) && l.blockInsts[l.blockPos+1].address == nextAddr && isStackPopAdjust(l.profile, l.blockInsts[l.blockPos+1]) {
						val := l.pointerConstant(ins.address, pc)
						l.writeRegister(ins.address, name, bits, val)
						if l.skipStackPopAt == nil {
							l.skipStackPopAt = make(map[uint64]bool)
						}
						l.skipStackPopAt[nextAddr] = true
						return
					}
				}
			}
		}
	}
	if len(l.skipStackPopAt) > 0 && l.skipStackPopAt[ins.address] {
		delete(l.skipStackPopAt, ins.address)
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
		return
	}
	switch ins.inst.Op {
	case x86asm.ANDPS, x86asm.ANDPD:
		kind = core.OpAnd
	case x86asm.ORPS, x86asm.ORPD:
		kind = core.OpOr
	}
	result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
	l.writePlace(ins, destination, result)
}

func (l *lifter) compare(ins instruction, flag string) {
	args := args(ins)
	if len(args) != 2 || !isGPRDestination(args[0]) || !isSource(args[1]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	left, ok := l.readSource(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	right, ok := l.readSource(ins, args[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	l.setFlags(ins, flag, left, right)
}

func (l *lifter) bitTest(ins instruction) {
	args := args(ins)
	if len(args) != 2 || !isSource(args[0]) || !isSource(args[1]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	value, ok := l.readSource(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	index, ok := l.readSource(ins, args[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	l.setFlags(ins, "bt", value, index)
}

func (l *lifter) multiply(ins instruction) {
	args := args(ins)
	if len(args) != 1 || !isSource(args[0]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	accumulator, high := l.profile.accumulatorNames(bits)
	left := l.readRegister(ins.address, accumulator, bits)
	right, ok := l.readSource(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	low := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("x86.mul.lo"), l.value(left), l.value(right)}, bits, core.EffectNone)
	upper := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("x86.mul.hi"), l.value(left), l.value(right)}, bits, core.EffectNone)
	l.writeRegister(ins.address, accumulator, bits, low)
	l.writeRegister(ins.address, high, bits, upper)
	l.setFlags(ins, "mul", low, upper)
}

func (l *lifter) divide(ins instruction, name string) {
	args := args(ins)
	if len(args) != 1 || !isSource(args[0]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	quotient, remainder := l.profile.accumulatorNames(bits)
	low := l.readRegister(ins.address, quotient, bits)
	high := l.readRegister(ins.address, remainder, bits)
	divisor, ok := l.readSource(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	operands := []core.Operand{l.value(high), l.value(low), l.value(divisor)}
	quot := l.operation(ins, core.OpIntrinsic, append([]core.Operand{symbolOperand("x86." + name + ".quot")}, operands...), bits, core.EffectMayTrap)
	rem := l.operation(ins, core.OpIntrinsic, append([]core.Operand{symbolOperand("x86." + name + ".rem")}, operands...), bits, core.EffectMayTrap)
	l.writeRegister(ins.address, quotient, bits, quot)
	l.writeRegister(ins.address, remainder, bits, rem)
}

func (l *lifter) vectorIntrinsic(ins instruction, symbol string) {
	args := args(ins)
	if len(args) != 2 || !isMovable(args[0]) || !isSource(args[1]) {
		l.unsupported(ins)
		return
	}
	destination, ok := l.place(ins, args[0], 128)
	if !ok {
		l.unsupported(ins)
		return
	}
	current, ok := l.readPlace(ins, destination)
	if !ok {
		l.unsupported(ins)
		return
	}
	source, ok := l.readSource(ins, args[1], 128)
	if !ok {
		l.unsupported(ins)
		return
	}
	result := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand(symbol), l.value(current), l.value(source)}, 128, core.EffectNone)
	l.writePlace(ins, destination, result)
}

func (l *lifter) increment(ins instruction, kind core.Opcode, flag string) {
	args := args(ins)
	if len(args) != 1 || !isGPRDestination(args[0]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	destination, ok := l.place(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	left, ok := l.readPlace(ins, destination)
	if !ok {
		l.unsupported(ins)
		return
	}
	one := l.constant(ins.address, 1, bits)
	result := l.operation(ins, kind, []core.Operand{l.value(left), l.value(one)}, bits, core.EffectNone)
	l.writePlace(ins, destination, result)
	l.setFlags(ins, flag, left, one, result)
}

func (l *lifter) unary(ins instruction, kind core.Opcode, flag string) {
	args := args(ins)
	if len(args) != 1 || !isGPRDestination(args[0]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	destination, ok := l.place(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	value, ok := l.readPlace(ins, destination)
	if !ok {
		l.unsupported(ins)
		return
	}
	result := l.operation(ins, kind, []core.Operand{l.value(value)}, bits, core.EffectNone)
	l.writePlace(ins, destination, result)
	if flag != "" {
		l.setFlags(ins, flag, value)
	}
}

func (l *lifter) imul(ins instruction) {
	args := args(ins)
	if len(args) == 1 {
		// One-operand IMUL multiplies the accumulator and writes the full
		// product to the accumulator pair, exactly like MUL but signed.
		if !isSource(args[0]) {
			l.unsupported(ins)
			return
		}
		bits := l.argBits(ins, args[0], l.profile.Bits)
		accumulator, high := l.profile.accumulatorNames(bits)
		left := l.readRegister(ins.address, accumulator, bits)
		right, ok := l.readSource(ins, args[0], bits)
		if !ok {
			l.unsupported(ins)
			return
		}
		low := l.operation(ins, core.OpMul, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
		upper := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("x86.imul.hi"), l.value(left), l.value(right),
		}, bits, core.EffectNone)
		l.writeRegister(ins.address, accumulator, bits, low)
		l.writeRegister(ins.address, high, bits, upper)
		l.setFlags(ins, "imul", low, upper)
		return
	}
	if len(args) != 2 && len(args) != 3 {
		l.unsupported(ins)
		return
	}
	if !isGPRDestination(args[0]) || !isSource(args[1]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	destination, ok := l.place(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	left, ok := l.readSource(ins, args[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	right := left
	if len(args) == 3 {
		multiplier, ok := l.readSource(ins, args[2], bits)
		if !ok {
			l.unsupported(ins)
			return
		}
		right = multiplier
	} else {
		current, ok := l.readPlace(ins, destination)
		if !ok {
			l.unsupported(ins)
			return
		}
		left = current
	}
	result := l.operation(ins, core.OpMul, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
	l.writePlace(ins, destination, result)
	l.setFlags(ins, "imul", left, right, result)
}

func (l *lifter) shift(ins instruction, kind core.Opcode, flag string) {
	args := args(ins)
	if len(args) != 2 || !isGPRDestination(args[0]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	destination, ok := l.place(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	value, ok := l.readPlace(ins, destination)
	if !ok {
		l.unsupported(ins)
		return
	}
	count, ok := l.readSource(ins, args[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	result := l.operation(ins, kind, []core.Operand{l.value(value), l.value(count)}, bits, core.EffectNone)
	l.writePlace(ins, destination, result)
	l.setFlags(ins, flag, value, count, result)
}

func (l *lifter) doubleShift(ins instruction, left bool) {
	args := args(ins)
	if len(args) != 3 || !isGPRDestination(args[0]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	if bits != 16 && bits != 32 && bits != 64 {
		l.unsupported(ins)
		return
	}
	destination, ok := l.place(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	dst, ok := l.readPlace(ins, destination)
	if !ok {
		l.unsupported(ins)
		return
	}
	src, ok := l.readSource(ins, args[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	count, ok := l.readSource(ins, args[2], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	maskVal := uint64(31)
	if bits == 64 {
		maskVal = 63
	}
	var mainOp, fillOp core.Opcode
	flagName := "shrd"
	if left {
		mainOp, fillOp = core.OpShl, core.OpLShr
		flagName = "shld"
	} else {
		mainOp, fillOp = core.OpLShr, core.OpShl
	}
	if imm, okImm := args[2].(x86asm.Imm); okImm {
		c := uint64(imm) & maskVal
		if c == 0 {
			l.writePlace(ins, destination, dst)
			l.setFlags(ins, flagName, dst, count, dst)
			return
		}
		if c < uint64(bits) {
			cVal := l.constant(ins.address, c, bits)
			rVal := l.constant(ins.address, uint64(bits)-c, bits)
			hi := l.operation(ins, mainOp, []core.Operand{l.value(dst), l.value(cVal)}, bits, core.EffectNone)
			lo := l.operation(ins, fillOp, []core.Operand{l.value(src), l.value(rVal)}, bits, core.EffectNone)
			result := l.operation(ins, core.OpOr, []core.Operand{l.value(hi), l.value(lo)}, bits, core.EffectNone)
			l.writePlace(ins, destination, result)
			l.setFlags(ins, flagName, dst, count, result)
			return
		}
	}
	mask := l.constant(ins.address, maskVal, bits)
	cnt := l.operation(ins, core.OpAnd, []core.Operand{l.value(count), l.value(mask)}, bits, core.EffectNone)
	one := l.constant(ins.address, 1, bits)
	wMinus1 := l.constant(ins.address, uint64(bits-1), bits)
	rem := l.operation(ins, core.OpSub, []core.Operand{l.value(wMinus1), l.value(cnt)}, bits, core.EffectNone)
	// Compute (dst OP cnt) | ((src FILL 1) FILL (bits - 1 - cnt)) so fill shifts
	// stay strictly in [0, bits-1] when cnt != 0, then select dst when cnt == 0.
	hi := l.operation(ins, mainOp, []core.Operand{l.value(dst), l.value(cnt)}, bits, core.EffectNone)
	src1 := l.operation(ins, fillOp, []core.Operand{l.value(src), l.value(one)}, bits, core.EffectNone)
	lo := l.operation(ins, fillOp, []core.Operand{l.value(src1), l.value(rem)}, bits, core.EffectNone)
	combined := l.operation(ins, core.OpOr, []core.Operand{l.value(hi), l.value(lo)}, bits, core.EffectNone)
	zero := l.constant(ins.address, 0, bits)
	isZero := l.operation(ins, core.OpEqual, []core.Operand{l.value(cnt), l.value(zero)}, 1, core.EffectNone)
	result := l.operation(ins, core.OpSelect, []core.Operand{l.value(isZero), l.value(dst), l.value(combined)}, bits, core.EffectNone)
	l.writePlace(ins, destination, result)
	l.setFlags(ins, flagName, dst, count, result)
}

func (l *lifter) push(ins instruction) {
	args := args(ins)
	if len(args) != 1 || !isSource(args[0]) {
		l.unsupported(ins)
		return
	}
	value, ok := l.readSource(ins, args[0], l.profile.Bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	l.pushValue(ins, value)
}

func (l *lifter) pushValue(ins instruction, value core.ValueID) {
	bits := l.profile.Bits
	slot := l.profile.stackSlot()
	rsp := l.readRegister(ins.address, l.profile.StackPointer, bits)
	distance := l.constant(ins.address, slot, bits)
	next := l.operation(ins, core.OpSub, []core.Operand{l.value(rsp), l.value(distance)}, bits, core.EffectNone)
	l.writeRegister(ins.address, l.profile.StackPointer, bits, next)
	l.store(ins.address, l.pointerFrom(ins.address, next), value, bits)
}

// takePushedPC consumes a pending call-to-next-instruction idiom. A position-
// independent 32-bit program obtains its own address that way: the call pushes the
// address of the following instruction, and the pop reads it back.
func (l *lifter) takePushedPC(ins instruction, destination place) bool {
	if pc, ok := l.pushedPCByTarget[ins.address]; ok {
		if destination.memory {
			return false
		}
		l.hasPushedPC = false
		value := l.pointerConstant(ins.address, pc)
		l.writePlace(ins, destination, value)
		return true
	}
	if !l.hasPushedPC {
		return false
	}
	if destination.memory {
		l.hasPushedPC = false
		return false
	}
	l.hasPushedPC = false
	value := l.pointerConstant(ins.address, l.pushedPC)
	l.writePlace(ins, destination, value)
	return true
}

func (l *lifter) pop(ins instruction) {
	args := args(ins)
	if len(args) != 1 || (!isGPRDestination(args[0]) && !isMemory(args[0])) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	destination, ok := l.place(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	if l.takePushedPC(ins, destination) {
		return
	}
	pointerBits := l.profile.Bits
	rsp := l.readRegister(ins.address, l.profile.StackPointer, pointerBits)
	value := l.load(ins.address, l.pointerFrom(ins.address, rsp), bits)
	l.writePlace(ins, destination, value)
	if destination.memory || destination.reg != l.profile.StackPointer {
		distance := l.constant(ins.address, l.profile.stackSlot(), pointerBits)
		next := l.operation(ins, core.OpAdd, []core.Operand{l.value(rsp), l.value(distance)}, pointerBits, core.EffectNone)
		l.writeRegister(ins.address, l.profile.StackPointer, pointerBits, next)
	}
}

func (l *lifter) popIntoRegister(ins instruction, name string, bits uint16) {
	pointerBits := l.profile.Bits
	rsp := l.readRegister(ins.address, l.profile.StackPointer, pointerBits)
	value := l.load(ins.address, l.pointerFrom(ins.address, rsp), bits)
	l.writeRegister(ins.address, name, bits, value)
	distance := l.constant(ins.address, l.profile.stackSlot(), pointerBits)
	next := l.operation(ins, core.OpAdd, []core.Operand{l.value(rsp), l.value(distance)}, pointerBits, core.EffectNone)
	l.writeRegister(ins.address, l.profile.StackPointer, pointerBits, next)
}

func (l *lifter) leave(ins instruction) {
	bits := l.profile.Bits
	frame := l.readRegister(ins.address, l.profile.StackFrame, bits)
	l.writeRegister(ins.address, l.profile.StackPointer, bits, frame)
	l.popIntoRegister(ins, l.profile.StackFrame, bits)
}

func (l *lifter) xchg(ins instruction) {
	args := args(ins)
	if len(args) != 2 || (!isGPRDestination(args[0]) && !isMemory(args[0])) || (!isGPRDestination(args[1]) && !isMemory(args[1])) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	leftPlace, ok := l.place(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	rightPlace, ok := l.place(ins, args[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	left, ok := l.readPlace(ins, leftPlace)
	if !ok {
		l.unsupported(ins)
		return
	}
	right, ok := l.readPlace(ins, rightPlace)
	if !ok {
		l.unsupported(ins)
		return
	}
	l.writePlace(ins, leftPlace, right)
	l.writePlace(ins, rightPlace, left)
}

func (l *lifter) signExtendAccumulator(ins instruction, source, destination string, bits uint16) {
	value := l.readRegister(ins.address, source, bits)
	shift := l.constant(ins.address, uint64(bits-1), bits)
	sign := l.operation(ins, core.OpAShr, []core.Operand{l.value(value), l.value(shift)}, bits, core.EffectNone)
	l.writeRegister(ins.address, destination, bits, sign)
}

func (l *lifter) extendFixed(ins instruction, source string, sourceBits uint16, destination string, destinationBits uint16, kind core.Opcode) {
	value := l.readRegister(ins.address, source, sourceBits)
	extended := l.operation(ins, kind, []core.Operand{l.value(value)}, destinationBits, core.EffectNone)
	l.writeRegister(ins.address, destination, destinationBits, extended)
}

func (l *lifter) jump(ins instruction) {
	if target, ok := directTarget(ins); ok {
		if block, ok := l.blockIDs[target]; ok {
			l.emit(core.OpJump, nil, nil, []core.BlockID{block}, core.EffectNone, ins.address)
			return
		}
		l.emit(core.OpJump, []core.Operand{l.pointerOperand(target)}, nil, nil, core.EffectUnknown, ins.address)
		return
	}
	if jt, ok := l.jumpTables[ins.address]; ok {
		if l.emitJumpTableDispatch(ins, jt) {
			return
		}
	}
	args := args(ins)
	if len(args) != 1 {
		l.unsupported(ins)
		return
	}
	value, ok := l.readSource(ins, args[0], l.profile.Bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	value = l.pointerFrom(ins.address, value)
	l.emit(core.OpJump, []core.Operand{l.value(value)}, nil, nil, core.EffectUnknown, ins.address)
}

func (l *lifter) branch(ins instruction) {
	if forcedTarget, ok := l.forcedJumps[ins.address]; ok {
		if bid, okBlock := l.blockIDs[forcedTarget]; okBlock {
			l.emit(core.OpJump, nil, nil, []core.BlockID{bid}, core.EffectNone, ins.address)
			return
		}
		l.emit(core.OpJump, []core.Operand{l.pointerOperand(forcedTarget)}, nil, nil, core.EffectUnknown, ins.address)
		return
	}
	condition := l.condition(ins)
	if condition == 0 {
		return
	}
	operands := []core.Operand{l.value(condition)}
	var targets []core.BlockID
	if target, ok := directTarget(ins); ok {
		if block, ok := l.blockIDs[target]; ok {
			targets = append(targets, block)
		} else {
			operands = append(operands, l.pointerOperand(target))
		}
	}
	next := ins.address + uint64(ins.size)
	if block, ok := l.blockIDs[next]; ok && !containsBlock(targets, block) {
		targets = append(targets, block)
	}
	effects := core.EffectNone
	if len(targets) == 0 {
		effects = core.EffectUnknown
	}
	l.emit(core.OpBranch, operands, nil, targets, effects, ins.address)
}

func (l *lifter) call(ins instruction) {
	var operand core.Operand
	if target, ok := directTarget(ins); ok {
		next := ins.address + uint64(ins.size)
		if info, isJumpOver := l.jumpOverThunks[ins.address]; isJumpOver {
			// Intra-function call/pop (either `call $+5; pop reg` or `call over_data; <data>; over_data: pop reg`).
			// Jump directly to target where pop/mov consumes the pushed return address.
			l.pushedPC = info.returnAddr
			l.hasPushedPC = true
			if bid, okBlock := l.blockIDs[info.target]; okBlock {
				l.emit(core.OpJump, nil, nil, []core.BlockID{bid}, core.EffectNone, ins.address)
				return
			}
		}
		if target == next && l.pcThunks[ins.address] {
			// A call to the next instruction is how position-independent code
			// reads its own address: the pushed return address is the value the
			// following pop wants. Record it and emit no call.
			l.pushedPC = target
			l.hasPushedPC = true
			return
		}
		if len(l.relocations) == 0 || !hasRelocInRange(l.relocations, ins.address, next) {
			if regName, bits, isThunk := detectGetPCThunk(l.profile, target, l.readMem, l.regionBytes, l.regionStart); isThunk {
				val := l.pointerConstant(ins.address, next)
				l.writeRegister(ins.address, regName, bits, val)
				return
			}
		}
		operand = l.pointerOperand(target)
	} else {
		args := args(ins)
		if len(args) != 1 {
			l.unsupported(ins)
			return
		}
		value, ok := l.readSource(ins, args[0], l.profile.Bits)
		if !ok {
			l.unsupported(ins)
			return
		}
		operand = l.value(l.pointerFrom(ins.address, value))
	}
	l.emit(core.OpCall, []core.Operand{operand}, nil, nil, core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
	l.instructions[len(l.instructions)-1].Variadic = l.variadic
	l.variadic = false
}

func (l *lifter) setCondition(ins instruction) {
	condition := l.condition(ins)
	if condition == 0 {
		return
	}
	args := args(ins)
	if len(args) != 1 || (!isGPRDestination(args[0]) && !isMemory(args[0])) {
		l.unsupported(ins)
		return
	}
	destination, ok := l.place(ins, args[0], 8)
	if !ok {
		l.unsupported(ins)
		return
	}
	value := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(condition)}, 8, core.EffectNone)
	l.writePlace(ins, destination, value)
}

func (l *lifter) conditionalMove(ins instruction) {
	condition := l.condition(ins)
	if condition == 0 {
		return
	}
	args := args(ins)
	if len(args) != 2 || !isGPRDestination(args[0]) || !isSource(args[1]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	destination, ok := l.place(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	current, ok := l.readPlace(ins, destination)
	if !ok {
		l.unsupported(ins)
		return
	}
	candidate, ok := l.readSource(ins, args[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	result := l.operation(ins, core.OpSelect, []core.Operand{l.value(condition), l.value(candidate), l.value(current)}, bits, core.EffectNone)
	l.writePlace(ins, destination, result)
}

func (l *lifter) condition(ins instruction) core.ValueID {
	code := conditionName(ins.inst.Op)
	if code == "" {
		return 0
	}
	if code == "rcxz" || code == "ecxz" || code == "cxz" {
		name := l.profile.CountRegister
		bits := l.profile.Bits
		switch code {
		case "ecxz":
			name, bits = "ecx", 32
		case "cxz":
			name, bits = "cx", 16
		}
		value := l.readRegister(ins.address, name, bits)
		zero := l.constant(ins.address, 0, bits)
		return l.operation(ins, core.OpEqual, []core.Operand{l.value(value), l.value(zero)}, 1, core.EffectNone)
	}
	flags := l.readRegister(ins.address, l.profile.Flags, l.profile.Bits)
	return l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("cond." + code), l.value(flags)}, 1, core.EffectReadRegister)
}

func (l *lifter) setFlags(ins instruction, name string, values ...core.ValueID) {
	operands := make([]core.Operand, 0, len(values)+1)
	operands = append(operands, symbolOperand("flags."+name))
	for _, value := range values {
		operands = append(operands, l.value(value))
	}
	flags := l.operation(ins, core.OpIntrinsic, operands, l.profile.Bits, core.EffectWriteRegister)
	l.writeRegister(ins.address, l.profile.Flags, l.profile.Bits, flags)
}

func (l *lifter) trap(ins instruction, name string) {
	l.emit(core.OpTrap, []core.Operand{symbolOperand("x86." + name)}, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
}

func (l *lifter) unsupported(ins instruction) {
	operands := make([]core.Operand, 0, 4)
	for _, arg := range args(ins) {
		if arg == nil {
			continue
		}
		operand, ok := l.rawOperand(ins, arg)
		if ok {
			operands = append(operands, operand)
		}
	}
	l.emit(core.OpIntrinsic, append([]core.Operand{symbolOperand("x86." + strings.ToLower(ins.inst.Op.String()))}, operands...), nil, nil, core.EffectUnknown, ins.address)
	l.diagnostics.add("unsupported-instruction", fmt.Sprintf("unsupported x86 instruction %s at 0x%x", ins.inst.Op, ins.address))
}

func (l *lifter) rawOperand(ins instruction, arg x86asm.Arg) (core.Operand, bool) {
	switch value := arg.(type) {
	case x86asm.Reg:
		valueID, ok := l.readRegisterOperand(ins.address, value)
		if !ok {
			return core.Operand{}, false
		}
		return l.value(valueID), true
	case x86asm.Imm:
		valueID := l.constant(ins.address, uint64(int64(value)), 64)
		return l.value(valueID), true
	case x86asm.Mem:
		return l.value(l.address(ins, value)), true
	case x86asm.Rel:
		return l.pointerOperand(ins.address + uint64(ins.size) + uint64(int64(value))), true
	default:
		return core.Operand{}, false
	}
}

func (l *lifter) place(ins instruction, arg x86asm.Arg, bits uint16) (place, bool) {
	switch value := arg.(type) {
	case x86asm.Reg:
		name, registerBits, ok := l.profile.register(value)
		if !ok {
			return place{}, false
		}
		if bits == 0 {
			bits = registerBits
		}
		return place{reg: name, bits: bits}, true
	case x86asm.Mem:
		if bits == 0 {
			bits = l.argBits(ins, value, l.profile.Bits)
		}
		return place{memory: true, bits: bits, address: l.address(ins, value)}, true
	default:
		return place{}, false
	}
}

func (l *lifter) readPlace(ins instruction, place place) (core.ValueID, bool) {
	if place.memory {
		return l.load(ins.address, place.address, place.bits), true
	}
	return l.readRegister(ins.address, place.reg, place.bits), true
}

func (l *lifter) writePlace(ins instruction, place place, value core.ValueID) {
	if place.memory {
		l.store(ins.address, place.address, value, place.bits)
		return
	}
	l.writeRegister(ins.address, place.reg, place.bits, value)
}

func (l *lifter) readSource(ins instruction, arg x86asm.Arg, bits uint16) (core.ValueID, bool) {
	switch value := arg.(type) {
	case x86asm.Imm:
		return l.constant(ins.address, uint64(int64(value)), bits), true
	case x86asm.Reg:
		return l.readRegisterOperand(ins.address, value)
	case x86asm.Mem:
		if bits == 0 {
			bits = l.argBits(ins, value, l.profile.Bits)
		}
		return l.load(ins.address, l.address(ins, value), bits), true
	case x86asm.Rel:
		return l.constant(ins.address, ins.address+uint64(ins.size)+uint64(int64(value)), 64), true
	default:
		return 0, false
	}
}

func (l *lifter) resolveRIPReloc(ins instruction) (uint64, bool) {
	start := ins.address
	end := ins.address + uint64(ins.size)
	for _, rel := range l.relocations {
		if rel.Address < start || rel.Address >= end || rel.Value == 0 {
			continue
		}
		switch rel.Type {
		case "R_X86_64_PC32", "R_X86_64_PLT32", "R_X86_64_GOTPCREL", "R_X86_64_GOTPCRELX", "R_X86_64_REX_GOTPCRELX":
			return uint64(int64(rel.Value) + int64(end-rel.Address)), true
		}
	}
	return 0, false
}

// signedDisp sign-extends one displacement according to address mode width.
// In 16-bit real mode a negative displacement such as [bp-4] arrives as 0xfffc
// and must sign-extend from 16 bits rather than 32 bits.
func (l *lifter) signedDisp(disp int64) int64 {
	if l.profile.Mode == 16 {
		return int64(int16(uint16(disp)))
	}
	return int64(int32(uint32(disp)))
}

// RIP-relative displacements are relative to the end of the instruction.
func (l *lifter) address(ins instruction, memory x86asm.Mem) core.ValueID {
	var result core.ValueID
	if memory.Base == x86asm.RIP {
		target := ins.address + uint64(ins.size) + uint64(l.signedDisp(memory.Disp))
		if memory.Disp == 0 && len(l.relocations) > 0 {
			if resolved, ok := l.resolveRIPReloc(ins); ok {
				target = resolved
			}
		}
		result = l.pointerConstant(ins.address, target)
	} else if memory.Base != 0 {
		base, ok := l.readAddressRegister(ins, memory.Base)
		if ok {
			result = l.pointerFrom(ins.address, base)
		}
	}
	if memory.Index != 0 && memory.Scale != 0 {
		index, ok := l.readAddressRegister(ins, memory.Index)
		if ok {
			if memory.Scale > 1 {
				scale := l.constant(ins.address, uint64(memory.Scale), 64)
				index = l.operation(ins, core.OpMul, []core.Operand{l.value(index), l.value(scale)}, 64, core.EffectNone)
			}
			result = l.addAddress(ins, result, index)
		}
	}
	if memory.Base != x86asm.RIP && memory.Disp != 0 {
		displacement := l.constant(ins.address, uint64(l.signedDisp(memory.Disp)), 64)
		result = l.addAddress(ins, result, displacement)
	}
	if result == 0 {
		result = l.pointerConstant(ins.address, 0)
	}
	if memory.Segment != 0 {
		segment := strings.ToLower(memory.Segment.String())
		name := "x86.segment." + segment
		if canary := l.profile.Canary; canary.Kind == core.CanarySegment && canary.Register == segment {
			// The guard lives behind this segment base. Mark the base so the
			// canary pass does not need to know the segment spelling.
			name = core.TLSBaseIntrinsic
		}
		result = l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand(name), l.value(result)}, 64, core.EffectReadRegister|core.EffectUnknown)
	}
	return result
}

func (l *lifter) addAddress(ins instruction, left, right core.ValueID) core.ValueID {
	if left == 0 {
		return l.pointerFrom(ins.address, right)
	}
	result := l.newValue(core.TypePointer, l.profile.Bits)
	l.emit(core.OpAdd, []core.Operand{l.value(left), l.value(right)}, []core.Value{result}, nil, core.EffectNone, ins.address)
	return result.ID
}

func (l *lifter) readAddressRegister(ins instruction, reg x86asm.Reg) (core.ValueID, bool) {
	name, bits, ok := l.profile.register(reg)
	if !ok {
		return 0, false
	}
	value := l.readRegister(ins.address, name, bits)
	if bits < l.profile.Bits {
		value = l.coerce(ins, value, bits, l.profile.Bits, false)
	}
	return value, true
}

func (l *lifter) pointerFrom(address uint64, value core.ValueID) core.ValueID {
	if int(value) > 0 && int(value) < len(l.values) && l.values[value].Kind == core.TypePointer {
		return value
	}
	result := l.newValue(core.TypePointer, l.profile.Bits)
	l.emit(core.OpCopy, []core.Operand{l.value(value)}, []core.Value{result}, nil, core.EffectNone, address)
	return result.ID
}

func (l *lifter) readRegisterOperand(address uint64, reg x86asm.Reg) (core.ValueID, bool) {
	name, bits, ok := l.profile.register(reg)
	if !ok {
		return 0, false
	}
	return l.readRegister(address, name, bits), true
}

func (l *lifter) coerce(ins instruction, value core.ValueID, from, to uint16, signed bool) core.ValueID {
	if from == 0 || to == 0 || from == to {
		return value
	}
	if from > to {
		return l.operation(ins, core.OpTruncate, []core.Operand{l.value(value)}, to, core.EffectNone)
	}
	kind := core.OpZeroExtend
	if signed {
		kind = core.OpSignExtend
	}
	return l.operation(ins, kind, []core.Operand{l.value(value)}, to, core.EffectNone)
}

func (l *lifter) argBits(ins instruction, arg x86asm.Arg, fallback uint16) uint16 {
	switch value := arg.(type) {
	case x86asm.Reg:
		if _, bits, ok := l.profile.register(value); ok {
			return bits
		}
	case x86asm.Mem:
		if ins.inst.MemBytes > 0 {
			return uint16(ins.inst.MemBytes * 8)
		}
	case x86asm.Imm:
		if ins.inst.DataSize > 0 {
			return uint16(ins.inst.DataSize)
		}
	}
	return fallback
}

func (l *lifter) constant(address uint64, value uint64, bits uint16) core.ValueID {
	if bits == 0 {
		bits = 64
	}
	result := l.newValue(core.TypeInteger, bits)
	l.emit(core.OpConstant, []core.Operand{{
		Kind:    core.OperandConstant,
		Type:    result.Type,
		Literal: literal(value, bits),
	}}, []core.Value{result}, nil, core.EffectNone, address)
	return result.ID
}

func (l *lifter) pointerConstant(address, value uint64) core.ValueID {
	result := l.newValue(core.TypePointer, l.profile.Bits)
	l.emit(core.OpConstant, []core.Operand{{
		Kind:    core.OperandConstant,
		Type:    result.Type,
		Literal: literal(value, l.profile.Bits),
	}}, []core.Value{result}, nil, core.EffectNone, address)
	return result.ID
}

func (l *lifter) readRegister(address uint64, name string, bits uint16) core.ValueID {
	result := l.newValue(core.TypeInteger, bits)
	l.emit(core.OpReadRegister, []core.Operand{registerOperand(name, bits)}, []core.Value{result}, nil, core.EffectReadRegister, address)
	return result.ID
}

func (l *lifter) writeRegister(address uint64, name string, bits uint16, value core.ValueID) {
	l.emit(core.OpWriteRegister, []core.Operand{registerOperand(name, bits), l.value(value)}, nil, nil, core.EffectWriteRegister, address)
}

func (l *lifter) load(address uint64, pointer core.ValueID, bits uint16) core.ValueID {
	result := l.newValue(core.TypeInteger, bits)
	l.emit(core.OpLoad, []core.Operand{l.value(pointer)}, []core.Value{result}, nil, core.EffectReadMemory, address)
	return result.ID
}

func (l *lifter) store(address uint64, pointer, value core.ValueID, bits uint16) {
	l.emit(core.OpStore, []core.Operand{l.value(pointer), l.value(value)}, nil, nil, core.EffectWriteMemory, address)
}

func (l *lifter) operation(ins instruction, kind core.Opcode, operands []core.Operand, bits uint16, effects core.Effect) core.ValueID {
	result := l.newValue(core.TypeInteger, bits)
	l.emit(kind, operands, []core.Value{result}, nil, effects, ins.address)
	return result.ID
}

func (l *lifter) newValue(kind core.TypeKind, bits uint16) core.Value {
	if bits == 0 {
		bits = 64
	}
	l.nextValue++
	value := core.Value{ID: l.nextValue, Type: core.ValueType{Kind: kind, Bits: bits}}
	l.values = append(l.values, value.Type)
	return value
}

func (l *lifter) emit(kind core.Opcode, operands []core.Operand, results []core.Value, targets []core.BlockID, effects core.Effect, address uint64) {
	size := uint32(0)
	if address == l.currentAddress {
		size = l.currentSize
	}
	l.instructions = append(l.instructions, core.Instruction{
		Kind:     kind,
		Operands: operands,
		Results:  results,
		Targets:  targets,
		Effects:  effects,
		Address:  address,
		Size:     size,
	})
}

func args(ins instruction) []x86asm.Arg {
	args := make([]x86asm.Arg, 0, 4)
	for _, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		args = append(args, arg)
	}
	return args
}

func isMovable(arg x86asm.Arg) bool {
	switch value := arg.(type) {
	case x86asm.Reg:
		return isGPR(value) || (value >= x86asm.X0 && value <= x86asm.X15)
	case x86asm.Mem:
		return true
	default:
		return false
	}
}

func isSource(arg x86asm.Arg) bool {
	switch value := arg.(type) {
	case x86asm.Imm:
		return true
	case x86asm.Reg:
		return isGPR(value) || (value >= x86asm.X0 && value <= x86asm.X15)
	case x86asm.Mem:
		return true
	default:
		return false
	}
}

func isGPRDestination(arg x86asm.Arg) bool {
	switch value := arg.(type) {
	case x86asm.Reg:
		return isGPR(value)
	case x86asm.Mem:
		return true
	default:
		return false
	}
}

func isMemory(arg x86asm.Arg) bool {
	_, ok := arg.(x86asm.Mem)
	return ok
}

func registerOperand(name string, bits uint16) core.Operand {
	return core.Operand{Kind: core.OperandRegister, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}, Name: name}
}

func (l *lifter) value(id core.ValueID) core.Operand {
	var typ core.ValueType
	if int(id) > 0 && int(id) < len(l.values) {
		typ = l.values[id]
	}
	if typ.Bits == 0 {
		typ = core.ValueType{Kind: core.TypeInteger, Bits: 64}
	}
	return core.Operand{Kind: core.OperandValue, Type: typ, Value: id}
}

func (l *lifter) pointerOperand(value uint64) core.Operand {
	return core.Operand{
		Kind:    core.OperandConstant,
		Type:    core.ValueType{Kind: core.TypePointer, Bits: l.profile.Bits},
		Literal: literal(value, l.profile.Bits),
	}
}

func accumulatorNames(bits uint16) (string, string) {
	switch bits {
	case 8:
		return "al", "ah"
	case 16:
		return "ax", "dx"
	case 32:
		return "eax", "edx"
	default:
		return "rax", "rdx"
	}
}

func symbolOperand(name string) core.Operand {
	return core.Operand{Kind: core.OperandSymbol, Name: name}
}

func literal(value uint64, bits uint16) []byte {
	size := int(bits / 8)
	if size == 0 {
		size = 1
	}
	literal := make([]byte, size)
	for index := range literal {
		literal[index] = byte(value >> (8 * index))
	}
	return literal
}

func containsBlock(blocks []core.BlockID, target core.BlockID) bool {
	for _, block := range blocks {
		if block == target {
			return true
		}
	}
	return false
}

func opAtAddress(blocks []block, target uint64) x86asm.Op {
	bIdx := sort.Search(len(blocks), func(i int) bool { return blocks[i].start > target }) - 1
	if bIdx < 0 {
		return 0
	}
	insts := blocks[bIdx].instructions
	iIdx := sort.Search(len(insts), func(i int) bool { return insts[i].address >= target })
	if iIdx < len(insts) && insts[iIdx].address == target {
		return insts[iIdx].inst.Op
	}
	return 0
}

// findPCThunks marks every call that pushes the address of the instruction after
// it when that instruction pops the value back. Relocated calls inside unlinked
// object files (.o/.obj) have raw encoding `E8 00 00 00 00` plus a relocation
// record at ins.address+1 and must never be mistaken for a PIC PC thunk.
func findPCThunks(blocks []block, relocations []core.Relocation) map[uint64]bool {
	hasRelocIn := func(start, end uint64) bool {
		for _, rel := range relocations {
			if rel.Address >= start && rel.Address < end {
				return true
			}
		}
		return false
	}
	var result map[uint64]bool
	for _, current := range blocks {
		for _, ins := range current.instructions {
			if ins.inst.Op != x86asm.CALL {
				continue
			}
			target, ok := directTarget(ins)
			if !ok || target != ins.address+uint64(ins.size) {
				continue
			}
			if len(relocations) > 0 && hasRelocIn(ins.address, ins.address+uint64(ins.size)) {
				continue
			}
			if opAtAddress(blocks, target) == x86asm.POP {
				if result == nil {
					result = make(map[uint64]bool)
				}
				result[ins.address] = true
			}
		}
	}
	return result
}
