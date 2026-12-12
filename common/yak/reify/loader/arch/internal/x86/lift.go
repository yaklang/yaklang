package x86

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"math/big"
	"slices"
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
	decodeErrors     map[uint64]string
	decodeConflicts  map[uint64]string
	noReturnTargets  map[uint64]bool
	readMem          func(uint64, int) ([]byte, bool)
	regionBytes      []byte
	regionStart      uint64
	regionEnd        uint64
	// jumpTables holds resolved indirect switch jumps for this function.
	jumpTables        map[uint64]resolvedJumpTable
	constRegJumps     map[uint64]uint64
	skipTableLoadAddr map[uint64]bool
	captureIndex      map[uint64]uint64
	capturedKeys      map[uint64]core.ValueID
	nextBlockID       core.BlockID
	currentBlockID    core.BlockID
	currentBlockAddr  uint64
	completedBlocks   []core.Block
	extraBlocks       []core.Block
	pendingMain       []core.Instruction
	blockInsts        []instruction
	blockPos          int
	relocations       []core.Relocation
	relocIdx          *relocIndex
	tracksDF          bool
	entryPushAlignRAX bool
	x87Depth          int
}

type place struct {
	reg     string
	bits    uint16
	memory  bool
	address core.ValueID
}

func liftFunctions(ctx context.Context, profile Profile, target core.Target, functions []function, blockIDs map[uint64]core.BlockID, prog *decodedProgram, request core.ParseRequest, diagnostics *diagnostics) (*core.LowIR, error) {
	return liftFunctionsWithScratch(ctx, nil, profile, target, functions, blockIDs, prog, request, diagnostics)
}

func liftFunctionsWithScratch(ctx context.Context, scratch *parseScratch, profile Profile, target core.Target, functions []function, blockIDs map[uint64]core.BlockID, prog *decodedProgram, request core.ParseRequest, diagnostics *diagnostics) (*core.LowIR, error) {
	ir := &core.LowIR{Target: target, Frame: profile.FrameFor(target), Registers: profile.RegistersFor(target), Canary: profile.Canary}
	var relocIdx *relocIndex
	if len(request.Relocations) > 0 && useRelocIndex.Load() {
		relocIdx = newRelocIndex(request.Relocations, activeRelocStats.Load())
	}
	for index, functionBody := range functions {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		fn, err := liftFunctionWithScratch(ctx, scratch, profile, target, functionBody, core.FunctionID(index+1), blockIDs, prog, request, relocIdx, diagnostics)
		if err != nil {
			return nil, err
		}
		ir.Functions = append(ir.Functions, fn)
	}
	return ir, nil
}

func (s *parseScratch) liftFunctions(profile Profile, target core.Target, functions []function, blockIDs map[uint64]core.BlockID, diagnostics *diagnostics) *core.LowIR {
	ir := &core.LowIR{Target: target, Frame: profile.FrameFor(target), Registers: profile.RegistersFor(target), Canary: profile.Canary}
	for index, functionBody := range functions {
		fn, _ := liftFunctionWithScratch(context.Background(), s, profile, target, functionBody, core.FunctionID(index+1), blockIDs, nil, core.ParseRequest{}, nil, diagnostics)
		ir.Functions = append(ir.Functions, fn)
	}
	return ir
}

func (s *parseScratch) liftFunction(profile Profile, target core.Target, functionBody function, id core.FunctionID, blockIDs map[uint64]core.BlockID, diagnostics *diagnostics) core.Function {
	fn, _ := liftFunctionWithScratch(context.Background(), s, profile, target, functionBody, id, blockIDs, nil, core.ParseRequest{}, nil, diagnostics)
	return fn
}

func liftFunction(ctx context.Context, profile Profile, target core.Target, functionBody function, id core.FunctionID, blockIDs map[uint64]core.BlockID, prog *decodedProgram, request core.ParseRequest, relocIdx *relocIndex, diagnostics *diagnostics) (core.Function, error) {
	return liftFunctionWithScratch(ctx, nil, profile, target, functionBody, id, blockIDs, prog, request, relocIdx, diagnostics)
}

func liftFunctionWithScratch(ctx context.Context, scratch *parseScratch, profile Profile, target core.Target, functionBody function, id core.FunctionID, blockIDs map[uint64]core.BlockID, prog *decodedProgram, request core.ParseRequest, relocIdx *relocIndex, diagnostics *diagnostics) (core.Function, error) {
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
	var constRegJumps map[uint64]uint64
	if prog != nil {
		jumpTables = prog.jumpTables
		constRegJumps = prog.constRegJumps
	}
	var captureIndex map[uint64]uint64
	var capturedKeys map[uint64]core.ValueID
	var skipTableLoadAddr map[uint64]bool
	if len(jumpTables) > 0 {
		captureIndex = make(map[uint64]uint64, len(jumpTables))
		capturedKeys = make(map[uint64]core.ValueID, len(jumpTables))
		for jmpAddr, jt := range jumpTables {
			captureIndex[jt.captureAddr] = jmpAddr
			if jt.loadAddr != 0 && jt.loadAddr != jt.jmpAddr && jt.loadDst != 0 {
				if !isX86RegLiveAtTargets(blocks, jt.loadDst, jt.targets, jt.defaultTarget) {
					if skipTableLoadAddr == nil {
						skipTableLoadAddr = make(map[uint64]bool, len(jumpTables))
					}
					skipTableLoadAddr[jt.loadAddr] = true
				}
			}
		}
	}
	var decodeErrors map[uint64]string
	var decodeConflicts map[uint64]string
	var jumpOverThunks map[uint64]pcThunkInfo
	var pushedPCByTarget map[uint64]uint64
	var regionBytes []byte
	var regionStart uint64
	var regionEnd uint64
	if prog != nil {
		decodeErrors = prog.decodeErrors
		decodeConflicts = prog.decodeConflicts
		jumpOverThunks = prog.jumpOverThunks
		regionBytes = prog.regionBytes
		regionStart = prog.regionStart
		regionEnd = prog.regionEnd
		if regionEnd == 0 && len(regionBytes) > 0 {
			regionEnd = regionStart + uint64(len(regionBytes))
		}
		if len(jumpOverThunks) > 0 {
			pushedPCByTarget = make(map[uint64]uint64, len(jumpOverThunks))
			for _, info := range jumpOverThunks {
				pushedPCByTarget[info.target] = info.returnAddr
			}
		}
	}
	hasStringOp := false
	hasNonZeroDF := false
	for i := range blocks {
		for _, ins := range blocks[i].instructions {
			switch ins.inst.Op {
			case x86asm.STD, x86asm.POPF, x86asm.POPFD, x86asm.POPFQ:
				hasNonZeroDF = true
			case x86asm.MOVSB, x86asm.MOVSW, x86asm.MOVSD, x86asm.MOVSQ,
				x86asm.STOSB, x86asm.STOSW, x86asm.STOSD, x86asm.STOSQ,
				x86asm.LODSB, x86asm.LODSW, x86asm.LODSD, x86asm.LODSQ,
				x86asm.SCASB, x86asm.SCASW, x86asm.SCASD, x86asm.SCASQ,
				x86asm.CMPSB, x86asm.CMPSW, x86asm.CMPSD, x86asm.CMPSQ:
				hasStringOp = true
			}
		}
	}
	entryPushAlignRAX := false
	if profile.Bits == 64 && len(blocks) > 0 && len(blocks[0].instructions) > 0 {
		first := blocks[0].instructions[0]
		if first.inst.Op == x86asm.PUSH {
			if fa := args(first); len(fa) == 1 && fa[0] == x86asm.RAX {
				entryPushAlignRAX = true
			}
		}
	}
	values := make([]core.ValueType, 1, valCap)
	var scratchInstructions []core.Instruction
	if scratch != nil {
		if cap(scratch.values) < valCap {
			scratch.values = make([]core.ValueType, 1, valCap)
		}
		values = scratch.values[:1]
		scratchInstructions = scratch.expanded
	}
	lifter := &lifter{
		profile:           profile,
		blockIDs:          blockIDs,
		diagnostics:       diagnostics,
		values:            values,
		instructions:      scratchInstructions,
		jumpTables:        jumpTables,
		constRegJumps:     constRegJumps,
		skipTableLoadAddr: skipTableLoadAddr,
		captureIndex:      captureIndex,
		capturedKeys:      capturedKeys,
		nextBlockID:       core.BlockID(len(blocks) + 1),
		relocations:       request.Relocations,
		relocIdx:          relocIdx,
		decodeErrors:      decodeErrors,
		decodeConflicts:   decodeConflicts,
		jumpOverThunks:    jumpOverThunks,
		pushedPCByTarget:  pushedPCByTarget,
		noReturnTargets:   request.NoReturnTargets,
		readMem:           request.ReadMemory,
		regionBytes:       regionBytes,
		regionStart:       regionStart,
		regionEnd:         regionEnd,
		tracksDF:          hasStringOp && hasNonZeroDF,
		entryPushAlignRAX: entryPushAlignRAX,
	}
	lifter.pcThunks = findPCThunks(blocks, request.Relocations, relocIdx)
	for index, block := range blocks {
		if index&255 == 0 && ctx != nil {
			if err := ctx.Err(); err != nil {
				return core.Function{}, err
			}
		}
		lifter.instructions = lifter.instructions[:0]
		if len(blocks) == 1 {
			lifter.instructions = make([]core.Instruction, 0, len(block.instructions)*2)
		} else if cap(lifter.instructions) < len(block.instructions)*2 {
			lifter.instructions = make([]core.Instruction, 0, len(block.instructions)*4)
		}
		lifter.currentBlockID = core.BlockID(index + 1)
		lifter.currentBlockAddr = block.start
		lifter.completedBlocks = nil
		lifter.extraBlocks = nil
		lifter.pendingMain = nil
		lifter.blockInsts = block.instructions
		lifter.x87Depth = 0
		if index == 0 && lifter.tracksDF {
			// ABI entry guarantee: DF == 0 at function entry.
			lifter.currentAddress, lifter.currentSize = block.start, 0
			dfZero := lifter.constant(block.start, 0, 1)
			lifter.writeRegister(block.start, "df", 1, dfZero)
		}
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
		if len(lifter.completedBlocks) > 0 {
			function.Blocks = append(function.Blocks, lifter.completedBlocks...)
		}
		insts := lifter.instructions
		if len(blocks) > 1 {
			// The last block must not retain the largest block's scratch buffer.
			insts = slices.Clone(insts)
		}
		function.Blocks = append(function.Blocks, core.Block{ID: lifter.currentBlockID, Address: lifter.currentBlockAddr, Instructions: insts})
		if len(lifter.extraBlocks) > 0 {
			function.Blocks = append(function.Blocks, lifter.extraBlocks...)
		}
	}
	if scratch != nil {
		if len(blocks) > 1 {
			scratch.expanded = lifter.instructions
		}
		scratch.values = lifter.values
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
	if l.skipTableLoadAddr[ins.address] {
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
		return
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
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86.lock.barrier")}, nil, nil,
			core.EffectReadMemory|core.EffectWriteMemory|core.EffectAtomic, ins.address)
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
	case x86asm.STOSD, x86asm.LODSD, x86asm.SCASD, x86asm.CMPSD:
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
	case x86asm.MFENCE, x86asm.LFENCE, x86asm.SFENCE:
		// Memory fences are resultless observable ordering barriers and must be preserved.
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86." + x86OpName(ins.inst.Op))}, nil, nil,
			core.EffectReadMemory|core.EffectWriteMemory|core.EffectVolatile|core.EffectAtomic, ins.address)
	case x86asm.PAUSE:
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86.pause")}, nil, nil,
			core.EffectVolatile, ins.address)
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
	case x86asm.CLC, x86asm.STC, x86asm.CMC:
		// Carry flag control updates only CF in %rflags (preserving all other bits).
		l.setFlags(ins, x86OpName(ins.inst.Op))
	case x86asm.CLD, x86asm.STD:
		// Direction flag control updates DF (0 for CLD, 1 for STD) without touching
		// arithmetic flags, and preserves the explicit side-effect intrinsic.
		if l.tracksDF {
			dfVal := l.constant(ins.address, 0, 1)
			if ins.inst.Op == x86asm.STD {
				dfVal = l.constant(ins.address, 1, 1)
			}
			l.writeRegister(ins.address, "df", 1, dfVal)
		}
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86." + x86OpName(ins.inst.Op))}, nil, nil,
			core.EffectWriteRegister, ins.address)
	case x86asm.CLI, x86asm.STI:
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86." + x86OpName(ins.inst.Op))}, nil, nil,
			core.EffectWriteRegister|core.EffectUnknown, ins.address)
	case x86asm.POPCNT, x86asm.LZCNT, x86asm.TZCNT:
		l.bitCount(ins)
	case x86asm.XTEST:
		l.xtest(ins)
	case x86asm.CVTSD2SI, x86asm.CVTSS2SI, x86asm.CVTTSD2SI, x86asm.CVTTSS2SI:
		l.convertToInteger(ins)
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
		x86asm.SYSEXIT, x86asm.INVLPG,
		x86asm.XSAVEC, x86asm.XSAVES, x86asm.XRSTORS,
		x86asm.STMXCSR, x86asm.LDMXCSR:
		// Privileged or architectural-register access: keep the mnemonic, the
		// registers it touches stay unknown.
		l.architectural(ins)
	case x86asm.VZEROUPPER:
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86." + x86OpName(ins.inst.Op))}, nil, nil,
			core.EffectWriteRegister|core.EffectUnknown, ins.address)
	case x86asm.PREFETCHNTA, x86asm.PREFETCHT0, x86asm.PREFETCHT1, x86asm.PREFETCHT2,
		x86asm.PREFETCHW, x86asm.CLFLUSH:
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86." + x86OpName(ins.inst.Op))}, nil, nil,
			core.EffectReadMemory|core.EffectUnknown, ins.address)
	case x86asm.FXSAVE, x86asm.FXRSTOR, x86asm.XSAVE, x86asm.XSAVEOPT, x86asm.XRSTOR:
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86." + x86OpName(ins.inst.Op))}, nil, nil,
			core.EffectReadMemory|core.EffectWriteMemory|core.EffectReadRegister|core.EffectWriteRegister, ins.address)
	case x86asm.RDFSBASE, x86asm.RDGSBASE, x86asm.WRFSBASE, x86asm.WRGSBASE:
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86." + x86OpName(ins.inst.Op))}, nil, nil,
			core.EffectReadRegister|core.EffectWriteRegister, ins.address)
	case x86asm.AESENC, x86asm.AESENCLAST, x86asm.AESDEC, x86asm.AESDECLAST,
		x86asm.AESIMC, x86asm.AESKEYGENASSIST, x86asm.PCLMULQDQ:
		l.vectorIntrinsic(ins, "x86."+x86OpName(ins.inst.Op))
	case x86asm.LJMP:
		operands := []core.Operand{symbolOperand("x86.ljmp")}
		for _, arg := range args(ins) {
			if op, ok := l.rawOperand(ins, arg); ok {
				operands = append(operands, op)
			}
		}
		l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectCall|core.EffectUnknown, ins.address)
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
	case x86asm.CBW:
		l.extendFixed(ins, "al", 8, "ax", 16, core.OpSignExtend)
	case x86asm.ENTER:
		operands := []core.Operand{symbolOperand("x86.enter")}
		for _, arg := range args(ins) {
			if op, ok := l.rawOperand(ins, arg); ok {
				operands = append(operands, op)
			}
		}
		l.emit(core.OpIntrinsic, operands, nil, nil,
			core.EffectReadRegister|core.EffectWriteRegister|core.EffectWriteMemory, ins.address)
	case x86asm.JMP:
		l.jump(ins)
	case x86asm.CALL:
		l.call(ins)
	case x86asm.LCALL:
		operands := []core.Operand{symbolOperand("x86.lcall")}
		for _, arg := range args(ins) {
			if op, ok := l.rawOperand(ins, arg); ok {
				operands = append(operands, op)
			}
		}
		l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
	case x86asm.RET, x86asm.LRET:
		l.emit(core.OpReturn, nil, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
	case x86asm.BOUND:
		operands := []core.Operand{symbolOperand("x86.bound")}
		for _, arg := range args(ins) {
			if op, ok := l.rawOperand(ins, arg); ok {
				operands = append(operands, op)
			}
		}
		l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectMayTrap, ins.address)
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
	case x86asm.UD0, x86asm.UD1, x86asm.UD2, x86asm.HLT, x86asm.INTO, x86asm.ICEBP:
		l.trap(ins, strings.ToLower(ins.inst.Op.String()))
	case x86asm.MOVBE:
		l.liftMovbe(ins)
		return
	case x86asm.CRC32:
		l.liftCRC32(ins)
		return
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
	if len(args) == 2 && (isControlOrDebugRegister(args[0]) || isControlOrDebugRegister(args[1])) {
		dstName, dstIsReg := specialRegName(args[0])
		srcName, srcIsReg := specialRegName(args[1])
		bits := l.profile.Bits
		if dstIsReg {
			if val, ok := l.readSource(ins, args[1], bits); ok {
				l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86.mov." + dstName), l.value(val)}, nil, nil, core.EffectWriteRegister|core.EffectUnknown, ins.address)
				return
			}
		} else if srcIsReg {
			res := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("x86.mov." + srcName)}, bits, core.EffectReadRegister|core.EffectUnknown)
			if dst, ok := l.place(ins, args[0], bits); ok {
				l.writePlace(ins, dst, res)
				return
			}
		}
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86.mov.sys")}, nil, nil, core.EffectReadRegister|core.EffectWriteRegister|core.EffectUnknown, ins.address)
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
	// LEA computes the effective address offset only; a segment override
	// (the cs-prefixed multi-byte NOP `lea esi, cs:[esi+0]`) has no effect.
	memory.Segment = 0
	destinationBits := l.argBits(ins, args[0], l.profile.Bits)
	destination, ok := l.place(ins, args[0], destinationBits)
	if !ok {
		l.unsupported(ins)
		return
	}
	// A narrow LEA keeps only the low bits of the sum. Computing that
	// sum does not dereference the base or prove it is a pointer.
	// An address-size override can still make the whole address fit.
	addrBits := uint16(ins.inst.AddrSize)
	if addrBits == 0 {
		addrBits = l.profile.Bits
	}
	asPointer := destinationBits >= addrBits || (memory.Base == 0 && memory.Index == 0)
	address := l.effectiveAddress(ins, memory, asPointer)
	// Address-size overrides wrap the entire sum. A wider destination
	// receives the zero-extended address, never the carry from that sum.
	lowBits := min(destinationBits, addrBits)
	address = l.coerce(ins, address, l.profile.Bits, lowBits, false)
	address = l.coerce(ins, address, lowBits, destinationBits, false)
	l.writePlace(ins, destination, address)
}

func isPointerLikeLEAMem(memory x86asm.Mem) bool {
	if memory.Segment != 0 {
		return true
	}
	switch memory.Base {
	case x86asm.RIP, x86asm.RSP, x86asm.RBP, x86asm.ESP, x86asm.EBP, x86asm.SP, x86asm.BP:
		return true
	}
	return memory.Base == 0 && memory.Index == 0
}

// leaArithmetic computes non-frame/non-RIP LEA expressions (e.g. `lea eax, [ecx+edx+1]`,
// `lea eax, [edx+edx*2]`) as integer arithmetic rather than tainting general integer
// operands as pointers. If the result is later dereferenced by a memory load/store,
// downstream pointer recovery still propagates pointer width through OpAdd.
func (l *lifter) leaArithmetic(ins instruction, memory x86asm.Mem) core.ValueID {
	bits := l.profile.Bits
	var result core.ValueID
	if memory.Base != 0 {
		if base, ok := l.readAddressRegister(ins, memory.Base); ok {
			result = base
		}
	}
	if memory.Index != 0 && memory.Scale != 0 {
		if index, ok := l.readAddressRegister(ins, memory.Index); ok {
			if memory.Scale > 1 {
				scale := l.constant(ins.address, uint64(memory.Scale), bits)
				index = l.operation(ins, core.OpMul, []core.Operand{l.value(index), l.value(scale)}, bits, core.EffectNone)
			}
			if result == 0 {
				result = index
			} else {
				result = l.operation(ins, core.OpAdd, []core.Operand{l.value(result), l.value(index)}, bits, core.EffectNone)
			}
		}
	}
	if memory.Disp != 0 {
		disp := l.constant(ins.address, uint64(l.signedDisp(memory.Disp)), bits)
		if result == 0 {
			result = disp
		} else {
			result = l.operation(ins, core.OpAdd, []core.Operand{l.value(result), l.value(disp)}, bits, core.EffectNone)
		}
	}
	if result == 0 {
		result = l.constant(ins.address, 0, bits)
	}
	return result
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
	// Evaluate divisor once before division so memory-operand faults precede #DE
	// and never re-read memory.
	if bits == 8 {
		// 8-bit DIV/IDIV reads 16-bit AX (AH:AL) and commits AH:AL atomically
		// back into AX, preserving bits [63:16] of RAX.
		ax := l.readRegister(ins.address, "ax", 16)
		low := l.operation(ins, core.OpTruncate, []core.Operand{l.value(ax)}, 8, core.EffectNone)
		sh8 := l.constant(ins.address, 8, 16)
		hi16 := l.operation(ins, core.OpLShr, []core.Operand{l.value(ax), l.value(sh8)}, 16, core.EffectNone)
		high := l.operation(ins, core.OpTruncate, []core.Operand{l.value(hi16)}, 8, core.EffectNone)
		divisor, ok := l.readSource(ins, args[0], 8)
		if !ok {
			l.unsupported(ins)
			return
		}
		operands := []core.Operand{l.value(high), l.value(low), l.value(divisor)}
		quot := l.operation(ins, core.OpIntrinsic, append([]core.Operand{symbolOperand("x86." + name + ".quot")}, operands...), 8, core.EffectMayTrap)
		rem := l.operation(ins, core.OpIntrinsic, append([]core.Operand{symbolOperand("x86." + name + ".rem")}, operands...), 8, core.EffectMayTrap)
		quot16 := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(quot)}, 16, core.EffectNone)
		rem16 := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(rem)}, 16, core.EffectNone)
		remHi := l.operation(ins, core.OpShl, []core.Operand{l.value(rem16), l.value(sh8)}, 16, core.EffectNone)
		packedAX := l.operation(ins, core.OpOr, []core.Operand{l.value(remHi), l.value(quot16)}, 16, core.EffectNone)
		l.writeRegister(ins.address, "ax", 16, packedAX)
		return
	}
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
		l.setFlags(ins, flag, value, result)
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
	maskVal := uint64(31)
	if bits == 64 {
		maskVal = 63
	}
	// Constant immediate shift count: apply x86 count mask, preserve flags on
	// effective count 0, and clamp out-of-width 8/16-bit shifts without UB.
	if imm, okImm := args[1].(x86asm.Imm); okImm {
		c := uint64(imm) & maskVal
		if c == 0 {
			// Effective count 0: result bits unchanged, flags preserved. Writing
			// destination preserves 32-bit zero-extension semantics on x86-64.
			l.writePlace(ins, destination, value)
			return
		}
		if c < uint64(bits) {
			countVal := l.constant(ins.address, c, bits)
			result := l.operation(ins, kind, []core.Operand{l.value(value), l.value(countVal)}, bits, core.EffectNone)
			l.writePlace(ins, destination, result)
			l.setFlags(ins, flag, value, countVal, result)
			return
		}
		// 8-bit or 16-bit shift with masked count c in [bits, 31]:
		// SAR fills with sign bit; SHL/SHR produce 0.
		countVal := l.constant(ins.address, c, bits)
		var result core.ValueID
		if kind == core.OpAShr {
			maxShift := l.constant(ins.address, uint64(bits-1), bits)
			result = l.operation(ins, core.OpAShr, []core.Operand{l.value(value), l.value(maxShift)}, bits, core.EffectNone)
		} else {
			result = l.constant(ins.address, 0, bits)
		}
		l.writePlace(ins, destination, result)
		l.setFlags(ins, flag, value, countVal, result)
		return
	}
	// Dynamic shift count (CL): mask to &31 (8/16/32-bit) or &63 (64-bit),
	// guard 8/16-bit counts >= bits, and preserve previous flags when c == 0.
	rawCount, ok := l.readSource(ins, args[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	count := rawCount
	if int(rawCount) > 0 && int(rawCount) < len(l.values) && l.values[rawCount].Bits != bits {
		count = l.coerce(ins, rawCount, l.values[rawCount].Bits, bits, false)
	}
	mask := l.constant(ins.address, maskVal, bits)
	c := l.operation(ins, core.OpAnd, []core.Operand{l.value(count), l.value(mask)}, bits, core.EffectNone)
	var result core.ValueID
	if bits < 32 {
		safeMask := l.constant(ins.address, uint64(bits-1), bits)
		safeC := l.operation(ins, core.OpAnd, []core.Operand{l.value(c), l.value(safeMask)}, bits, core.EffectNone)
		inRange := l.operation(ins, kind, []core.Operand{l.value(value), l.value(safeC)}, bits, core.EffectNone)
		limit := l.constant(ins.address, uint64(bits), bits)
		isInRange := l.operation(ins, core.OpULess, []core.Operand{l.value(c), l.value(limit)}, 1, core.EffectNone)
		var over core.ValueID
		if kind == core.OpAShr {
			maxShift := l.constant(ins.address, uint64(bits-1), bits)
			over = l.operation(ins, core.OpAShr, []core.Operand{l.value(value), l.value(maxShift)}, bits, core.EffectNone)
		} else {
			over = l.constant(ins.address, 0, bits)
		}
		result = l.operation(ins, core.OpSelect, []core.Operand{l.value(isInRange), l.value(inRange), l.value(over)}, bits, core.EffectNone)
	} else {
		result = l.operation(ins, kind, []core.Operand{l.value(value), l.value(c)}, bits, core.EffectNone)
	}
	l.writePlace(ins, destination, result)
	oldFlags := l.readRegister(ins.address, l.profile.Flags, l.profile.Bits)
	newFlags := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand("flags." + flag), l.value(value), l.value(c), l.value(result),
	}, l.profile.Bits, core.EffectWriteRegister)
	zero := l.constant(ins.address, 0, bits)
	isZero := l.operation(ins, core.OpEqual, []core.Operand{l.value(c), l.value(zero)}, 1, core.EffectNone)
	mergedFlags := l.operation(ins, core.OpSelect, []core.Operand{l.value(isZero), l.value(oldFlags), l.value(newFlags)}, l.profile.Bits, core.EffectNone)
	l.writeRegister(ins.address, l.profile.Flags, l.profile.Bits, mergedFlags)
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

func (l *lifter) liftMovbe(ins instruction) {
	a := args(ins)
	if len(a) != 2 {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, a[0], l.profile.Bits)
	if bits != 16 && bits != 32 && bits != 64 {
		bits = l.argBits(ins, a[1], l.profile.Bits)
	}
	src, okS := l.readSource(ins, a[1], bits)
	dst, okD := l.place(ins, a[0], bits)
	if !okS || !okD {
		l.unsupported(ins)
		return
	}
	swapped := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("x86.bswap"), l.value(src)}, bits, core.EffectNone)
	l.writePlace(ins, dst, swapped)
}

func (l *lifter) liftCRC32(ins instruction) {
	a := args(ins)
	if len(a) != 2 {
		l.unsupported(ins)
		return
	}
	dstBits := l.argBits(ins, a[0], 32)
	srcBits := l.argBits(ins, a[1], 32)
	dstVal, okL := l.readSource(ins, a[0], dstBits)
	srcVal, okR := l.readSource(ins, a[1], srcBits)
	dst, okD := l.place(ins, a[0], dstBits)
	if !okL || !okR || !okD {
		l.unsupported(ins)
		return
	}
	res := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("x86.crc32"), l.value(dstVal), l.value(srcVal)}, dstBits, core.EffectNone)
	l.writePlace(ins, dst, res)
}

func (l *lifter) pop(ins instruction) {
	args := args(ins)
	if len(args) == 1 && isSegmentRegister(args[0]) {
		pointerBits := l.profile.Bits
		rsp := l.readRegister(ins.address, l.profile.StackPointer, pointerBits)
		distance := l.constant(ins.address, l.profile.stackSlot(), pointerBits)
		next := l.operation(ins, core.OpAdd, []core.Operand{l.value(rsp), l.value(distance)}, pointerBits, core.EffectNone)
		l.writeRegister(ins.address, l.profile.StackPointer, pointerBits, next)
		return
	}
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
	if l.entryPushAlignRAX && !destination.memory && destination.reg == "rax" &&
		l.blockPos+1 < len(l.blockInsts) && l.blockInsts[l.blockPos+1].inst.Op == x86asm.RET {
		// Win64 stack-alignment epilogue `pop rax; ret` paired with entry `push rax`:
		// adjust RSP only so a live FP return in xmm0 is not clobbered.
		rsp := l.readRegister(ins.address, l.profile.StackPointer, pointerBits)
		distance := l.constant(ins.address, l.profile.stackSlot(), pointerBits)
		next := l.operation(ins, core.OpAdd, []core.Operand{l.value(rsp), l.value(distance)}, pointerBits, core.EffectNone)
		l.writeRegister(ins.address, l.profile.StackPointer, pointerBits, next)
		return
	}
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
	if target, ok := l.constRegJumps[ins.address]; ok {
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

func (l *lifter) resolveBranchSlot(addr uint64, selfStart, selfEnd uint64) core.BranchSlot {
	if bid, ok := l.blockIDs[addr]; ok {
		return core.LocalBranchSlot(bid)
	}
	if reason := l.decodeConflicts[addr]; reason != "" {
		return core.UnresolvedBranchSlot("decode-conflict:"+reason, addr)
	}
	if reason := l.decodeErrors[addr]; reason != "" {
		return core.UnresolvedBranchSlot("decode-error:"+reason, addr)
	}
	if addr > selfStart && addr < selfEnd {
		return core.UnresolvedBranchSlot("mid-instruction-self", addr)
	}
	if l.regionEnd > l.regionStart && addr >= l.regionStart && addr < l.regionEnd {
		return core.UnresolvedBranchSlot("undecoded-local", addr)
	}
	return core.ExternalBranchSlot(addr, "")
}

func (l *lifter) branch(ins instruction) {
	condition := l.condition(ins)
	if condition == 0 {
		return
	}
	selfEnd := ins.address + uint64(ins.size)
	takenSlot := core.UnresolvedBranchSlot("indirect-or-missing-target", 0)
	if target, ok := directTarget(ins); ok {
		takenSlot = l.resolveBranchSlot(target, ins.address, selfEnd)
	}
	fallSlot := l.resolveBranchSlot(selfEnd, ins.address, selfEnd)
	operands := []core.Operand{l.value(condition)}
	if takenSlot.Kind != core.BranchSlotLocal && takenSlot.Address != 0 {
		operands = append(operands, l.pointerOperand(takenSlot.Address))
	}
	inst := core.Instruction{
		Kind:     core.OpBranch,
		Operands: operands,
		Address:  ins.address,
		Size:     l.currentSize,
	}
	inst.SetBranchSlots(takenSlot, fallSlot)
	l.instructions = append(l.instructions, inst)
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
		if len(l.relocations) == 0 || !l.hasRelocIn(ins.address, next) {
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
	if l.x87Depth < 1 {
		l.x87Depth = 1
	}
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

type ripRelocKind uint8

const (
	ripRelocNone ripRelocKind = iota
	ripRelocConcrete
	ripRelocSymbolic
)

type ripRelocResult struct {
	kind   ripRelocKind
	addr   uint64
	symbol string
}

// ripDisp32Address computes the virtual address P of the 4-byte RIP-relative
// disp32 field inside ins, accounting for any trailing immediate operand bytes
// (such as `cmp byte ptr [rip+disp32], imm8` where end-P == 5).
func (l *lifter) ripDisp32Address(ins instruction, memory x86asm.Mem) (uint64, bool) {
	if ins.size < 6 {
		return 0, false
	}
	end := ins.address + uint64(ins.size)
	immBytes := l.ripTrailingImmBytes(ins)
	if uint64(4+immBytes) >= uint64(ins.size) {
		return 0, false
	}
	p := end - 4 - uint64(immBytes)
	if p < ins.address+2 || p+4 > end {
		return 0, false
	}
	if l.regionEnd > l.regionStart && ins.address >= l.regionStart && end <= l.regionEnd {
		off := int(p - l.regionStart)
		if off >= 0 && off+4 <= len(l.regionBytes) {
			encoded := int32(binary.LittleEndian.Uint32(l.regionBytes[off : off+4]))
			if encoded != int32(memory.Disp) {
				// Fallback scan in raw bytes if an exotic prefix/opcode had different imm width.
				for _, candImm := range []uint64{0, 1, 2, 4} {
					if 4+candImm >= uint64(ins.size) {
						continue
					}
					cp := end - 4 - candImm
					if cp < ins.address+2 {
						continue
					}
					coff := int(cp - l.regionStart)
					if coff >= 0 && coff+4 <= len(l.regionBytes) && int32(binary.LittleEndian.Uint32(l.regionBytes[coff:coff+4])) == int32(memory.Disp) {
						return cp, true
					}
				}
			}
		}
	}
	return p, true
}

func (l *lifter) ripTrailingImmBytes(ins instruction) uint64 {
	hasImm := false
	for _, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		if _, ok := arg.(x86asm.Imm); ok {
			hasImm = true
			break
		}
	}
	if !hasImm {
		return 0
	}
	end := ins.address + uint64(ins.size)
	if l.regionEnd > l.regionStart && ins.address >= l.regionStart && end <= l.regionEnd {
		raw := l.regionBytes[ins.address-l.regionStart : end-l.regionStart]
		idx := 0
		has66 := false
		hasRexW := false
		for idx < len(raw) {
			b := raw[idx]
			switch b {
			case 0x66:
				has66 = true
				idx++
			case 0x67, 0x26, 0x2e, 0x36, 0x3e, 0x64, 0x65, 0xf0, 0xf2, 0xf3:
				idx++
			default:
				if b >= 0x40 && b <= 0x4f {
					if b&0x08 != 0 {
						hasRexW = true
					}
					idx++
					continue
				}
				goto donePrefix
			}
		}
	donePrefix:
		if idx < len(raw) {
			op := raw[idx]
			switch op {
			case 0xd0, 0xd1:
				return 0
			case 0x80, 0x83, 0xc0, 0xc1, 0xc6, 0xf6, 0x6b:
				return 1
			case 0x81, 0xc7, 0xf7, 0x69:
				if has66 && !hasRexW {
					return 2
				}
				return 4
			case 0x0f:
				return 1
			}
		}
	}
	switch ins.inst.MemBytes {
	case 1:
		return 1
	case 2:
		return 2
	default:
		if ins.inst.DataSize == 8 {
			return 1
		}
		if ins.inst.DataSize == 16 {
			return 2
		}
		return 4
	}
}

func (l *lifter) hasRelocIn(start, end uint64) bool {
	if l.relocIdx != nil {
		return l.relocIdx.hasInRange(start, end)
	}
	return hasRelocInRange(l.relocations, start, end)
}

func (l *lifter) resolveRIPReloc(ins instruction, memory x86asm.Mem) ripRelocResult {
	start := ins.address
	end := ins.address + uint64(ins.size)
	dispAddr, hasDispAddr := l.ripDisp32Address(ins, memory)
	var candidates []core.Relocation
	if l.relocIdx != nil {
		candidates = l.relocIdx.rangeForInstruction(start, end, dispAddr, hasDispAddr)
	} else {
		candidates = l.relocations
		if s := activeRelocStats.Load(); s != nil {
			s.Queries++
		}
	}
	var firstMatch core.Relocation
	matchCount := 0
	var stats *RelocLookupStats
	if l.relocIdx != nil {
		stats = l.relocIdx.stats
	} else {
		stats = activeRelocStats.Load()
	}
	for _, rel := range candidates {
		if stats != nil {
			stats.CandidateVisits++
		}
		if rel.Address < start || rel.Address >= end {
			if stats != nil {
				stats.FilteredItems++
			}
			continue
		}
		fieldWidth := uint64(rel.EffectiveWidth())
		if fieldWidth == 0 {
			fieldWidth = 4
		}
		if rel.Address+fieldWidth > end {
			l.diagnostics.add("reloc-out-of-bounds", fmt.Sprintf("relocation at 0x%x (width %d) exceeds instruction [0x%x,0x%x)", rel.Address, fieldWidth, start, end))
			if !hasDispAddr || (rel.Address < dispAddr+4 && rel.Address+fieldWidth > dispAddr) {
				return ripRelocResult{kind: ripRelocSymbolic, symbol: rel.Symbol}
			}
			if stats != nil {
				stats.FilteredItems++
			}
			continue
		}
		if hasDispAddr {
			if rel.Address != dispAddr {
				// Relocation targets another operand field (e.g., trailing immediate).
				if stats != nil {
					stats.FilteredItems++
				}
				continue
			}
			if fieldWidth != 4 {
				l.diagnostics.add("reloc-width-mismatch", fmt.Sprintf("relocation at 0x%x has width %d for 4-byte RIP disp32", rel.Address, fieldWidth))
				return ripRelocResult{kind: ripRelocSymbolic, symbol: rel.Symbol}
			}
		}
		if matchCount == 0 {
			firstMatch = rel
		}
		matchCount++
	}
	if matchCount == 0 {
		return ripRelocResult{kind: ripRelocNone}
	}
	if matchCount > 1 {
		l.diagnostics.add("reloc-conflict", fmt.Sprintf("multiple conflicting relocations (%d) at 0x%x", matchCount, firstMatch.Address))
		return ripRelocResult{kind: ripRelocSymbolic, symbol: firstMatch.Symbol}
	}
	rel := firstMatch
	switch rel.Type {
	case "R_X86_64_PC32", "R_X86_64_PLT32":
	case "R_X86_64_GOTPCREL", "R_X86_64_GOTPCRELX", "R_X86_64_REX_GOTPCRELX":
		if rel.State != core.RelocStateResolved {
			l.diagnostics.add("reloc-unresolved", fmt.Sprintf("unresolved GOT relocation %s for %q at 0x%x", rel.Type, rel.Symbol, rel.Address))
			return ripRelocResult{kind: ripRelocSymbolic, symbol: rel.Symbol}
		}
	default:
		l.diagnostics.add("reloc-unsupported", fmt.Sprintf("unsupported RIP relocation type %q at 0x%x", rel.Type, rel.Address))
		return ripRelocResult{kind: ripRelocSymbolic, symbol: rel.Symbol}
	}
	if !rel.IsResolved() {
		l.diagnostics.add("reloc-unresolved", fmt.Sprintf("unresolved relocation %s for %q at 0x%x", rel.Type, rel.Symbol, rel.Address))
		return ripRelocResult{kind: ripRelocSymbolic, symbol: rel.Symbol}
	}
	// Fast path: exact integer arithmetic with zero heap allocations when S+A
	// does not represent a wrapped negative value. Falls back to big.Int for
	// negative-addend wraparound near MaxUint64.
	if !(rel.HasAddend && rel.Addend < 0 && rel.Value > math.MaxUint64-uint64(-rel.Addend)) {
		if rel.Value >= rel.Address {
			diff := rel.Value - rel.Address
			if diff > math.MaxInt32 {
				l.diagnostics.add("reloc-overflow", fmt.Sprintf("PC32 relocation displacement overflow at 0x%x: disp=%d outside int32", rel.Address, diff))
				return ripRelocResult{kind: ripRelocSymbolic, symbol: rel.Symbol}
			}
			if end > math.MaxUint64-diff {
				l.diagnostics.add("reloc-overflow", fmt.Sprintf("PC32 relocation target address overflow at 0x%x", rel.Address))
				return ripRelocResult{kind: ripRelocSymbolic, symbol: rel.Symbol}
			}
			return ripRelocResult{kind: ripRelocConcrete, addr: end + diff, symbol: rel.Symbol}
		}
		diff := rel.Address - rel.Value
		if diff > uint64(1)<<31 {
			l.diagnostics.add("reloc-overflow", fmt.Sprintf("PC32 relocation displacement overflow at 0x%x: disp=-%d outside int32", rel.Address, diff))
			return ripRelocResult{kind: ripRelocSymbolic, symbol: rel.Symbol}
		}
		if end < diff {
			l.diagnostics.add("reloc-overflow", fmt.Sprintf("PC32 relocation target address overflow at 0x%x", rel.Address))
			return ripRelocResult{kind: ripRelocSymbolic, symbol: rel.Symbol}
		}
		return ripRelocResult{kind: ripRelocConcrete, addr: end - diff, symbol: rel.Symbol}
	}
	// Exact big-int fallback for signed-underflow wraparound around 0 / MaxUint64.
	sPlusA := big.NewInt(int64(rel.Value))
	pBig := new(big.Int).SetUint64(rel.Address)
	disp := new(big.Int).Sub(sPlusA, pBig)
	min32 := big.NewInt(math.MinInt32)
	max32 := big.NewInt(math.MaxInt32)
	if disp.Cmp(min32) < 0 || disp.Cmp(max32) > 0 {
		l.diagnostics.add("reloc-overflow", fmt.Sprintf("PC32 relocation displacement overflow at 0x%x: disp=%s outside int32", rel.Address, disp.String()))
		return ripRelocResult{kind: ripRelocSymbolic, symbol: rel.Symbol}
	}
	endBig := new(big.Int).SetUint64(end)
	target := new(big.Int).Add(endBig, disp)
	max64 := new(big.Int).SetUint64(math.MaxUint64)
	if target.Sign() < 0 || target.Cmp(max64) > 0 {
		l.diagnostics.add("reloc-overflow", fmt.Sprintf("PC32 relocation target address overflow at 0x%x: target=%s", rel.Address, target.String()))
		return ripRelocResult{kind: ripRelocSymbolic, symbol: rel.Symbol}
	}
	return ripRelocResult{kind: ripRelocConcrete, addr: target.Uint64(), symbol: rel.Symbol}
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

func (l *lifter) address(ins instruction, memory x86asm.Mem) core.ValueID {
	return l.effectiveAddress(ins, memory, true)
}

// RIP-relative displacements are relative to the end of the instruction.
func (l *lifter) effectiveAddress(ins instruction, memory x86asm.Mem, pointer bool) core.ValueID {
	add := func(left, right core.ValueID) core.ValueID {
		if pointer {
			return l.addAddress(ins, left, right)
		}
		if left == 0 {
			return right
		}
		return l.operation(ins, core.OpAdd, []core.Operand{l.value(left), l.value(right)}, l.profile.Bits, core.EffectNone)
	}
	var result core.ValueID
	if memory.Base == x86asm.RIP {
		if len(l.relocations) > 0 {
			resolved := l.resolveRIPReloc(ins, memory)
			switch resolved.kind {
			case ripRelocConcrete:
				result = l.pointerConstant(ins.address, resolved.addr)
			case ripRelocSymbolic:
				symName := resolved.symbol
				if symName == "" {
					symName = fmt.Sprintf("reloc_0x%x", ins.address)
				}
				ptr := l.newValue(core.TypePointer, l.profile.Bits)
				l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86.reloc." + symName)}, []core.Value{ptr}, nil, core.EffectUnknown, ins.address)
				result = ptr.ID
			}
		}
		if result == 0 {
			target := ins.address + uint64(ins.size) + uint64(l.signedDisp(memory.Disp))
			result = l.pointerConstant(ins.address, target)
		}
	} else if memory.Base != 0 {
		base, ok := l.readAddressRegister(ins, memory.Base)
		if ok {
			result = add(0, base)
		}
	}
	if memory.Index != 0 && memory.Scale != 0 {
		index, ok := l.readAddressRegister(ins, memory.Index)
		if ok {
			if memory.Scale > 1 {
				scale := l.constant(ins.address, uint64(memory.Scale), 64)
				index = l.operation(ins, core.OpMul, []core.Operand{l.value(index), l.value(scale)}, 64, core.EffectNone)
			}
			result = add(result, index)
		}
	}
	if memory.Base != x86asm.RIP && memory.Disp != 0 {
		displacement := l.constant(ins.address, uint64(l.signedDisp(memory.Disp)), 64)
		result = add(result, displacement)
	}
	if result == 0 {
		result = l.pointerConstant(ins.address, 0)
	}
	if memory.Segment != 0 && !(l.profile.Mode != 16 && isFlatSegment(memory.Segment)) {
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
func findPCThunks(blocks []block, relocations []core.Relocation, relocIdx *relocIndex) map[uint64]bool {
	hasRelocIn := func(start, end uint64) bool {
		if relocIdx != nil {
			return relocIdx.hasInRange(start, end)
		}
		return hasRelocInRange(relocations, start, end)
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

// isFlatSegment reports whether a segment register has a zero base in the
// 32-bit and 64-bit flat memory model used by Linux, macOS and Windows.
// Only FS and GS carry a real base (thread-local storage).
func isFlatSegment(segment x86asm.Reg) bool {
	switch segment {
	case x86asm.CS, x86asm.DS, x86asm.ES, x86asm.SS:
		return true
	}
	return false
}
