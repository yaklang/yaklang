package arm

import (
	"fmt"
	"strings"

	"golang.org/x/arch/arm/armasm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// lifter converts one function body into LowIR. Registers are explicit reads
// and writes, memory operations carry their own effects, and flags are the
// pseudo register cpsr, exactly like rflags on x86.
type lifter struct {
	// pcAddress is the instruction being lifted, and pcThumb records whether it
	// is a Thumb encoding. A read of the program counter uses both.
	pcAddress         uint64
	pcThumb           bool
	blockIDs          map[uint64]core.BlockID
	diagnostics       *diagnostics
	nextValue         core.ValueID
	values            map[core.ValueID]core.ValueType
	currentAddress    uint64
	currentSize       uint32
	nextBlockID       core.BlockID
	extraBlocks       []core.Block
	suppressPredicate bool
	pendingCond       string

	instructions []core.Instruction
}

func liftFunctions(target core.Target, functions []function, blockIDs map[uint64]core.BlockID, diagnostics *diagnostics) *core.LowIR {
	ir := &core.LowIR{Target: target, Frame: frame(), Registers: registers()}
	for index, body := range functions {
		ir.Functions = append(ir.Functions, liftFunction(body, core.FunctionID(index+1), blockIDs, diagnostics))
	}
	return ir
}

func (l *lifter) allocBlockID() core.BlockID {
	l.nextBlockID++
	return l.nextBlockID
}

// insPredicate returns the ARM condition code (e.g. "eq", "ne", "hi") when ins
// is conditionally predicated, or "" for unconditional instructions ("al", "nv",
// undefined, compareAndBranch, or plain B which handles its own condition).
func insPredicate(ins instruction) string {
	if ins.undefined || ins.compare != nil || ins.opaque != "" || ins.systemRegister != nil {
		return ""
	}
	if ins.vfp != nil {
		if ins.vfp.cond == "al" || ins.vfp.cond == "nv" {
			return ""
		}
		return ins.vfp.cond
	}
	if baseOp(ins.inst.Op) == armasm.B {
		return ""
	}
	code := condition(ins.inst.Op)
	if code == "" || code == "al" || code == "nv" {
		return ""
	}
	return code
}

// canUseSelectPredicate reports whether a conditionally predicated instruction
// is a pure non-flag-setting single-register write (not targeting PC) that can
// be lowered cleanly via OpSelect without splitting basic blocks.
func canUseSelectPredicate(ins instruction) bool {
	if setsFlags(ins) {
		return false
	}
	base := baseOp(ins.inst.Op)
	switch base {
	case armasm.MOV, armasm.MVN, armasm.MOVW, armasm.MOVT,
		armasm.ADD, armasm.ADC, armasm.SUB, armasm.SBC, armasm.RSB, armasm.RSC,
		armasm.AND, armasm.ORR, armasm.EOR, armasm.BIC,
		armasm.MUL, armasm.MLA, armasm.MLS,
		armasm.LSL, armasm.LSR, armasm.ASR, armasm.ROR,
		armasm.UXTB, armasm.UXTH, armasm.SXTB, armasm.SXTH:
	default:
		return false
	}
	a := args(ins)
	if len(a) == 0 {
		return false
	}
	dst, _, ok := argRegister(a[0])
	return ok && dst != "" && dst != "pc"
}

func modifiesPredicateFlags(ins instruction) bool {
	if ins.vfp != nil {
		return ins.vfp.op == vfpVMRS && ins.vfp.rt == 15
	}
	if setsFlags(ins) {
		return true
	}
	switch baseOp(ins.inst.Op) {
	case armasm.CMP, armasm.CMN, armasm.TST, armasm.TEQ, armasm.BL, armasm.BLX, armasm.BX:
		return true
	}
	return false
}

func isPredicateRunTerminator(ins instruction) bool {
	base := baseOp(ins.inst.Op)
	switch base {
	case armasm.B, armasm.BL, armasm.BLX, armasm.BX, armasm.SVC, armasm.BKPT, armasm.UNDEF:
		return true
	case armasm.POP:
		if a := args(ins); len(a) > 0 {
			if list, ok := a[0].(armasm.RegList); ok && list&(1<<15) != 0 {
				return true
			}
		}
	case armasm.LDM, armasm.LDMDA, armasm.LDMDB, armasm.LDMIB:
		if a := args(ins); len(a) >= 2 {
			if list, ok := a[1].(armasm.RegList); ok && list&(1<<15) != 0 {
				return true
			}
		}
	}
	if a := args(ins); len(a) > 0 {
		if dst, _, ok := argRegister(a[0]); ok && dst == "pc" {
			return true
		}
	}
	return false
}

func isThumbIT(ins instruction) bool {
	return ins.thumb && baseOp(ins.inst.Op) == armasm.NOP && strings.HasPrefix(ins.text, "it")
}

func liftFunction(body function, id core.FunctionID, blockIDs map[uint64]core.BlockID, diagnostics *diagnostics) core.Function {
	result := core.Function{
		ID:      id,
		Address: body.blocks[0].start,
		Blocks:  make([]core.Block, 0, len(body.blocks)),
	}
	lifter := &lifter{
		blockIDs:    blockIDs,
		diagnostics: diagnostics,
		values:      make(map[core.ValueID]core.ValueType),
		nextBlockID: core.BlockID(len(body.blocks)),
	}
	for index, current := range body.blocks {
		result.MachineInstructions += len(current.instructions)
		curID := core.BlockID(index + 1)
		curAddr := current.start
		lifter.instructions = make([]core.Instruction, 0, len(current.instructions)*2)
		for pos := 0; pos < len(current.instructions); pos++ {
			ins := current.instructions[pos]
			if code := insPredicate(ins); code != "" {
				// Group a contiguous run of same-predicate instructions whenever
				// the run ends in a non-select predicated instruction (such as
				// `moveq r0, #1; bxeq lr` or `movhi r0, #0; bxhi lr`) so that
				// early-return writes stay inside the taken arm and never merge
				// into the fallthrough path.
				runEnd := pos
				hasNonSelect := !canUseSelectPredicate(ins)
				if !isPredicateRunTerminator(ins) {
					prevNonIT := ins
					for nextPos := pos + 1; nextPos < len(current.instructions); nextPos++ {
						nextIns := current.instructions[nextPos]
						if isThumbIT(nextIns) {
							continue
						}
						if insPredicate(nextIns) != code {
							break
						}
						if modifiesPredicateFlags(prevNonIT) {
							break
						}
						runEnd = nextPos
						prevNonIT = nextIns
						if !canUseSelectPredicate(nextIns) {
							hasNonSelect = true
						}
						if isPredicateRunTerminator(nextIns) {
							break
						}
					}
				}
				if !hasNonSelect {
					lifter.pendingCond = code
					lifter.lift(ins)
					lifter.pendingCond = ""
					continue
				}
				// Single conditional BX lr at the end of a block is handled directly
				// by registerTransfer via a synthetic return block.
				if runEnd == pos && baseOp(ins.inst.Op) == armasm.BX && pos == len(current.instructions)-1 {
					lifter.lift(ins)
					continue
				}
				// General predicated run (e.g. `movhi r0, #0; bxhi lr`, LDRcc, STRcc,
				// ADDScc, POPcc, BLcc): emit one explicit diamond CFG split.
				lifter.currentAddress, lifter.currentSize = ins.address, uint32(ins.size)
				condVal := lifter.condition(ins, code)
				execID := lifter.allocBlockID()
				contID := lifter.allocBlockID()
				lifter.emit(core.OpBranch, []core.Operand{lifter.value(condVal)}, nil, []core.BlockID{execID, contID}, core.EffectNone, ins.address)
				result.Blocks = append(result.Blocks, core.Block{ID: curID, Address: curAddr, Instructions: lifter.instructions})

				lifter.instructions = make([]core.Instruction, 0, 8)
				lifter.suppressPredicate = true
				for k := pos; k <= runEnd; k++ {
					lifter.lift(current.instructions[k])
				}
				lifter.suppressPredicate = false
				lastInRun := current.instructions[runEnd]
				if len(lifter.instructions) == 0 || !controlTransfer(lifter.instructions[len(lifter.instructions)-1].Kind) {
					lifter.emit(core.OpJump, nil, nil, []core.BlockID{contID}, core.EffectNone, lastInRun.address+uint64(lastInRun.size))
				}
				result.Blocks = append(result.Blocks, core.Block{ID: execID, Address: ins.address, Instructions: lifter.instructions})

				curID = contID
				curAddr = lastInRun.address + uint64(lastInRun.size)
				lifter.instructions = make([]core.Instruction, 0, (len(current.instructions)-runEnd)*2)
				pos = runEnd
				continue
			}
			lifter.lift(ins)
		}
		if len(lifter.instructions) == 0 || !controlTransfer(lifter.instructions[len(lifter.instructions)-1].Kind) {
			end := curAddr
			if len(current.instructions) > 0 {
				last := current.instructions[len(current.instructions)-1]
				end = last.address + uint64(last.size)
			}
			if index+1 < len(body.blocks) {
				lifter.emit(core.OpJump, nil, nil, []core.BlockID{blockIDs[body.blocks[index+1].start]}, core.EffectNone, end)
			} else {
				lifter.emit(core.OpTrap, []core.Operand{symbolOperand("region-end")}, nil, nil, core.EffectMayTrap|core.EffectUnknown, end)
				diagnostics.add("block-falls-off-region", fmt.Sprintf("block at 0x%x reaches the end of the decoded region", current.start))
			}
		}
		result.Blocks = append(result.Blocks, core.Block{ID: curID, Address: curAddr, Instructions: lifter.instructions})
	}
	result.Blocks = append(result.Blocks, lifter.extraBlocks...)
	return result
}

func (l *lifter) lift(ins instruction) {
	l.currentAddress, l.currentSize = ins.address, uint32(ins.size)
	// The program counter holds the address of the instruction plus the pipeline
	// offset, so a read of it is a constant.
	l.pcAddress = ins.address
	l.pcThumb = ins.thumb
	if ins.undefined {
		l.emit(core.OpTrap, []core.Operand{symbolOperand("arm.data")}, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
		return
	}
	if ins.vfp != nil {
		l.liftVFP(ins)
		return
	}
	if ins.compare != nil {
		l.compareAndBranch(ins)
		return
	}
	if ins.opaque != "" {
		l.opaqueInstruction(ins)
		return
	}
	if ins.systemRegister != nil {
		l.systemRegisterTransfer(ins)
		return
	}
	if name := ins.inst.Op.String(); strings.HasSuffix(name, ".W") || strings.HasSuffix(name, ".N") {
		// Width hints do not change the operation.
	}
	base := baseOp(ins.inst.Op)
	switch base {
	case armasm.NOP, armasm.YIELD, armasm.WFE, armasm.WFI, armasm.SEV, armasm.DMB, armasm.DSB, armasm.ISB,
		armasm.PLD, armasm.PLD_W, armasm.PLI, armasm.DBG, armasm.CLREX:
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
	case armasm.BXJ:
		l.registerTransfer(ins)
	case armasm.SWP, armasm.SWP_B:
		a := args(ins)
		if len(a) == 3 {
			dstName, dstBits, okD := argRegister(a[0])
			srcName, srcBits, okS := argRegister(a[1])
			base, _, _, off, _, okM := memoryAddress(a[2])
			if okD && okS && okM {
				addr := l.addressFromBase(ins, base, off)
				if baseOp(ins.inst.Op) == armasm.SWP_B {
					oldByte := l.operation(ins, core.OpLoad, []core.Operand{l.value(addr)}, 8, core.EffectReadMemory)
					old := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(oldByte)}, dstBits, core.EffectNone)
					srcVal := l.readRegister(ins.address, srcName, srcBits)
					srcByte := l.operation(ins, core.OpTruncate, []core.Operand{l.value(srcVal)}, 8, core.EffectNone)
					l.emit(core.OpStore, []core.Operand{l.value(addr), l.value(srcByte)}, nil, nil, core.EffectWriteMemory, ins.address)
					l.writeRegister(ins.address, dstName, dstBits, old)
					return
				}
				old := l.operation(ins, core.OpLoad, []core.Operand{l.value(addr)}, dstBits, core.EffectReadMemory)
				srcVal := l.readRegister(ins.address, srcName, srcBits)
				l.emit(core.OpStore, []core.Operand{l.value(addr), l.value(srcVal)}, nil, nil, core.EffectWriteMemory, ins.address)
				l.writeRegister(ins.address, dstName, dstBits, old)
				return
			}
		}
		l.intrinsicValue(ins, "arm."+lower(base.String()))
	case armasm.QADD, armasm.QSUB, armasm.QDADD, armasm.QDSUB, armasm.SEL, armasm.USAD8, armasm.USADA8,
		armasm.SADD16, armasm.SADD8, armasm.SASX, armasm.SSAX, armasm.SSUB16, armasm.SSUB8,
		armasm.QADD16, armasm.QADD8, armasm.QASX, armasm.QSAX, armasm.QSUB16, armasm.QSUB8,
		armasm.SHADD16, armasm.SHADD8, armasm.SHASX, armasm.SHSAX, armasm.SHSUB16, armasm.SHSUB8,
		armasm.UADD16, armasm.UADD8, armasm.UASX, armasm.USAX, armasm.USUB16, armasm.USUB8,
		armasm.UQADD16, armasm.UQADD8, armasm.UQASX, armasm.UQSAX, armasm.UQSUB16, armasm.UQSUB8,
		armasm.UHADD16, armasm.UHADD8, armasm.UHASX, armasm.UHSAX, armasm.UHSUB16, armasm.UHSUB8:
		l.intrinsicValue(ins, "arm."+lower(base.String()))
	case armasm.UMAAL:
		a := args(ins)
		if len(a) == 4 {
			loName, _, ok0 := argRegister(a[0])
			hiName, _, ok1 := argRegister(a[1])
			rnVal, ok2 := l.source(ins, a[2], 32)
			rmVal, ok3 := l.source(ins, a[3], 32)
			if ok0 && ok1 && ok2 && ok3 {
				loIn := l.readRegister(ins.address, loName, 32)
				hiIn := l.readRegister(ins.address, hiName, 32)
				wide := l.operation(ins, core.OpIntrinsic, []core.Operand{
					symbolOperand("arm.umaal"), l.value(loIn), l.value(hiIn), l.value(rnVal), l.value(rmVal),
				}, 64, core.EffectNone)
				lo := l.operation(ins, core.OpTruncate, []core.Operand{l.value(wide)}, 32, core.EffectNone)
				hi := l.operation(ins, core.OpLShr, []core.Operand{l.value(wide), l.value(l.constant(ins.address, 32, 64))}, 64, core.EffectNone)
				hi32 := l.operation(ins, core.OpTruncate, []core.Operand{l.value(hi)}, 32, core.EffectNone)
				l.writeRegister(ins.address, loName, 32, lo)
				l.writeRegister(ins.address, hiName, 32, hi32)
				return
			}
		}
		l.unsupported(ins)
	case armasm.SETEND:
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("arm.setend")}, nil, nil, core.EffectWriteRegister|core.EffectUnknown, ins.address)
	case armasm.MOV, armasm.MVN:
		l.move(ins)
	case armasm.MOVW, armasm.MOVT:
		l.moveWide(ins)
	case armasm.ADD, armasm.ADC, armasm.SUB, armasm.SBC, armasm.RSB, armasm.RSC,
		armasm.AND, armasm.ORR, armasm.EOR, armasm.BIC:
		l.binary(ins)
	case armasm.PKHBT, armasm.PKHTB:
		a := args(ins)
		if len(a) >= 3 {
			dstReg, okD := a[0].(armasm.Reg)
			rnReg, okN := a[1].(armasm.Reg)
			var rmReg armasm.Reg
			var okM bool
			if r, ok := a[2].(armasm.Reg); ok {
				rmReg, okM = r, true
			} else if rs, ok := a[2].(armasm.RegShift); ok {
				rmReg, okM = rs.Reg, true
			}
			if okD && okN && okM {
				dstName, _, ok1 := registerName(dstReg)
				rnName, _, ok2 := registerName(rnReg)
				rmName, _, ok3 := registerName(rmReg)
				if ok1 && ok2 && ok3 {
					symName := "arm.pkhbt"
					if base == armasm.PKHTB {
						symName = "arm.pkhtb"
					}
					rn := l.readRegister(ins.address, rnName, 32)
					rm := l.readRegister(ins.address, rmName, 32)
					res := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand(symName), l.value(rn), l.value(rm)}, 32, core.EffectNone)
					l.writeRegister(ins.address, dstName, 32, res)
					return
				}
			}
		}
		l.opaqueInstruction(ins)
	case armasm.MUL, armasm.MLA, armasm.MLS:
		l.multiply(ins)
	case armasm.CMP, armasm.CMN, armasm.TST, armasm.TEQ:
		l.compare(ins)
	case armasm.LSL, armasm.LSR, armasm.ASR, armasm.ROR, armasm.RRX:
		l.shift(ins)
	case armasm.CLZ, armasm.REV, armasm.REV16, armasm.REVSH:
		l.intrinsicValue(ins, "arm."+lower(base.String()))
	case armasm.SDIV, armasm.UDIV:
		l.binary(ins)
	case armasm.UXTB, armasm.UXTH, armasm.SXTB, armasm.SXTH:
		l.extend(ins)
	case armasm.SXTB16, armasm.UXTB16, armasm.SXTAB, armasm.UXTAB, armasm.SXTAH, armasm.UXTAH, armasm.SXTAB16, armasm.UXTAB16:
		l.intrinsicValue(ins, "arm."+lower(base.String()))
	case armasm.UMULL, armasm.UMLAL, armasm.SMULL, armasm.SMLAL:
		l.longMultiply(ins)
	case armasm.UBFX, armasm.SBFX, armasm.BFC, armasm.BFI:
		l.bitfield(ins)
	case armasm.RBIT:
		l.intrinsicValue(ins, "arm.rbit")
	case armasm.SSAT, armasm.USAT, armasm.SSAT16, armasm.USAT16:
		l.saturate(ins)
	case armasm.SMLABB, armasm.SMLABT, armasm.SMLATB, armasm.SMLATT,
		armasm.SMLAWB, armasm.SMLAWT, armasm.SMLALBB, armasm.SMLALBT,
		armasm.SMLALTB, armasm.SMLALTT, armasm.SMLAD, armasm.SMLAD_X,
		armasm.SMLSD, armasm.SMLSD_X, armasm.SMLALD, armasm.SMLALD_X,
		armasm.SMLSLD, armasm.SMLSLD_X, armasm.SMMLA, armasm.SMMLA_R, armasm.SMMLS, armasm.SMMLS_R, armasm.SMMUL, armasm.SMMUL_R,
		armasm.SMULBB, armasm.SMULBT, armasm.SMULTB, armasm.SMULTT,
		armasm.SMULWB, armasm.SMULWT, armasm.SMUAD, armasm.SMUAD_X,
		armasm.SMUSD, armasm.SMUSD_X:
		l.multiplyLongSigned(ins)
	case armasm.MRS, armasm.MSR:
		l.statusRegister(ins)
	case armasm.B, armasm.BL:
		l.branchOrCall(ins)
	case armasm.BLX:
		// BLX takes either a register or an immediate target.
		if _, _, ok := argRegister(ins.inst.Args[0]); ok {
			l.registerTransfer(ins)
			return
		}
		l.branchOrCall(ins)
	case armasm.BX:
		l.registerTransfer(ins)
	case armasm.LDR, armasm.LDRB, armasm.LDRH, armasm.LDRSB, armasm.LDRSH:
		l.load(ins)
	case armasm.LDRD:
		l.loadPair(ins)
	case armasm.LDREXD:
		l.loadPair(ins)
	case armasm.LDREX, armasm.LDREXB, armasm.LDREXH,
		armasm.LDRT, armasm.LDRBT, armasm.LDRHT, armasm.LDRSBT, armasm.LDRSHT:
		// Exclusive and unprivileged loads read memory like LDR; the
		// exclusivity monitor is not modeled.
		l.load(ins)
	case armasm.STR, armasm.STRB, armasm.STRH:
		l.store(ins)
	case armasm.STRD:
		l.storePair(ins)
	case armasm.STREXD, armasm.STREXB, armasm.STREX, armasm.STREXH:
		l.exclusiveStore(ins)
	case armasm.STRT, armasm.STRBT, armasm.STRHT:
		l.store(ins)
	case armasm.LDM, armasm.LDMDA, armasm.LDMDB, armasm.LDMIB:
		l.loadMultiple(ins)
	case armasm.STM, armasm.STMDA, armasm.STMDB, armasm.STMIB:
		l.storeMultiple(ins)
	case armasm.PUSH:
		l.push(ins)
	case armasm.POP:
		l.pop(ins)
	case armasm.UNDEF:
		l.emit(core.OpTrap, []core.Operand{symbolOperand("arm.undef")}, nil, nil, core.EffectMayTrap|core.EffectUnknown, ins.address)
	case armasm.SVC:
		// Linux ARM EABI / Thumb-2 syscall ABI: r7 = syscall nr, r0..r5 = args, r0 = return.
		nr := l.readRegister(ins.address, "r7", 32)
		a0 := l.readRegister(ins.address, "r0", 32)
		a1 := l.readRegister(ins.address, "r1", 32)
		a2 := l.readRegister(ins.address, "r2", 32)
		a3 := l.readRegister(ins.address, "r3", 32)
		a4 := l.readRegister(ins.address, "r4", 32)
		a5 := l.readRegister(ins.address, "r5", 32)
		ret := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("arm.svc"),
			l.value(nr), l.value(a0), l.value(a1), l.value(a2),
			l.value(a3), l.value(a4), l.value(a5),
		}, 32, core.EffectCall|core.EffectReadMemory|core.EffectWriteMemory|core.EffectMayTrap|core.EffectUnknown)
		l.writeRegister(ins.address, "r0", 32, ret)
	case armasm.BKPT:
		l.emit(core.OpTrap, []core.Operand{symbolOperand("arm." + lower(base.String()))}, nil, nil, core.EffectMayTrap|core.EffectUnknown|core.EffectCall, ins.address)
	default:
		if isCoprocessor(ins.inst.Op) {
			l.coprocessor(ins)
			return
		}
		l.unsupported(ins)
	}
}

// compareAndBranch lifts CBZ and CBNZ: read the register, compare it with zero,
// then branch.
func (l *lifter) compareAndBranch(ins instruction) {
	register := registerText(ins.compare.register)
	value := l.readRegister(ins.address, register, 32)
	zero := l.constant(ins.address, 0, 32)
	// CBZ/CBNZ test the register directly and leave the flags untouched.
	conditionValue := l.operation(ins, core.OpEqual, []core.Operand{l.value(value), l.value(zero)}, 1, core.EffectNone)
	if ins.compare.mnemonic == "cbnz" {
		conditionValue = l.operation(ins, core.OpNot, []core.Operand{l.value(conditionValue)}, 1, core.EffectNone)
	}
	targets := make([]core.BlockID, 0, 2)
	var target uint64
	var hasTarget bool
	if ins.compare.target >= 0 {
		target = ins.address + 4 + uint64(ins.compare.target)
		if block, ok := l.blockIDs[target]; ok {
			targets = append(targets, block)
			hasTarget = true
		}
	}
	next := ins.address + uint64(ins.size)
	falseBlock, hasFalse := l.blockIDs[next]
	effects := core.EffectNone
	if !hasTarget && hasFalse && ins.compare.target >= 0 {
		tailID := l.allocBlockID()
		l.extraBlocks = append(l.extraBlocks, core.Block{
			ID:      tailID,
			Address: ins.address,
			Instructions: []core.Instruction{{
				Kind:     core.OpJump,
				Operands: []core.Operand{pointerOperand(target)},
				Effects:  core.EffectUnknown,
				Address:  ins.address,
				Size:     uint32(ins.size),
			}},
		})
		targets = []core.BlockID{tailID, falseBlock}
	} else {
		if hasFalse && !containsBlock(targets, falseBlock) {
			targets = append(targets, falseBlock)
		}
		if len(targets) == 0 {
			effects = core.EffectUnknown
		}
	}
	l.emit(core.OpBranch, []core.Operand{l.value(conditionValue)}, nil, targets, effects, ins.address)
}

// opaqueInstruction lifts a Thumb form the armasm opcode set cannot express.
func (l *lifter) opaqueInstruction(ins instruction) {
	switch ins.opaque {
	case "orn":
		if l.liftOrn(ins) {
			return
		}
	case "tbb", "tbh":
		if l.liftTableBranch(ins) {
			return
		}
	case "pld", "pldw", "pli":
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
		return
	case "smc":
		operands := []core.Operand{symbolOperand("arm.smc")}
		if len(ins.opaqueArgs) > 0 {
			if v, ok := ins.opaqueArgs[0].(armasm.Imm); ok {
				operands = append(operands, l.value(l.constant(ins.address, uint64(v), 32)))
			}
		}
		l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectCall|core.EffectMayTrap|core.EffectUnknown, ins.address)
		return
	case "cps", "cpsie", "cpsid", "cpsie.w", "cpsid.w":
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("arm." + ins.opaque)}, nil, nil, core.EffectWriteRegister|core.EffectUnknown, ins.address)
		return
	case "vld1", "vld2", "vld3", "vld4", "ldc", "fldmiax", "fldmdbx", "vldmia", "vldmdb", "vpop":
		ops := []core.Operand{symbolOperand("arm." + ins.opaque)}
		for _, arg := range ins.opaqueArgs {
			if name, _, ok := argRegister(arg); ok {
				ops = append(ops, l.value(l.readRegister(ins.address, name, 32)))
			}
		}
		l.emit(core.OpIntrinsic, ops, nil, nil, core.EffectReadMemory|core.EffectReadRegister|core.EffectWriteRegister, ins.address)
		return
	case "vst1", "vst2", "vst3", "vst4", "stc", "fstmiax", "fstmdbx", "vstmia", "vstmdb", "vpush", "srsda", "srsia", "srsdb", "srsib":
		ops := []core.Operand{symbolOperand("arm." + ins.opaque)}
		for _, arg := range ins.opaqueArgs {
			if name, _, ok := argRegister(arg); ok {
				ops = append(ops, l.value(l.readRegister(ins.address, name, 32)))
			}
		}
		l.emit(core.OpIntrinsic, ops, nil, nil, core.EffectWriteMemory|core.EffectReadRegister, ins.address)
		return
	case "rfeda", "rfeia", "rfedb", "rfeib":
		l.emit(core.OpReturn, nil, nil, nil, core.EffectReadMemory|core.EffectMayTrap|core.EffectUnknown, ins.address)
		return
	}
	if strings.HasPrefix(ins.opaque, "msr.") {
		operands := []core.Operand{symbolOperand("arm." + ins.opaque)}
		if len(ins.opaqueArgs) > 0 {
			if name, _, ok := argRegister(ins.opaqueArgs[0]); ok {
				operands = append(operands, l.value(l.readRegister(ins.address, name, 32)))
			}
		}
		l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectReadRegister|core.EffectWriteRegister|core.EffectUnknown, ins.address)
		return
	}
	if strings.HasPrefix(ins.opaque, "mrs.") {
		operands := []core.Operand{symbolOperand("arm." + ins.opaque)}
		if len(ins.opaqueArgs) > 0 {
			if name, _, ok := argRegister(ins.opaqueArgs[0]); ok {
				val := l.operation(ins, core.OpIntrinsic, operands, 32, core.EffectReadRegister|core.EffectUnknown)
				l.writeRegister(ins.address, name, 32, val)
				return
			}
		}
		l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectReadRegister|core.EffectUnknown, ins.address)
		return
	}
	operands := []core.Operand{symbolOperand("arm." + ins.opaque)}
	effects := core.EffectReadRegister
	for index, arg := range ins.opaqueArgs {
		name, _, ok := argRegister(arg)
		if !ok {
			continue
		}
		if index == 0 {
			value := l.newValue(core.TypeInteger, 32)
			operands = append(operands, core.Operand{Kind: core.OperandRegister, Type: value.Type, Name: name})
			l.emit(core.OpIntrinsic, operands, []core.Value{value}, nil, effects|core.EffectWriteRegister|core.EffectUnknown, ins.address)
			return
		}
		operands = append(operands, core.Operand{Kind: core.OperandRegister, Type: core.ValueType{Kind: core.TypeInteger, Bits: 32}, Name: name})
	}
	l.emit(core.OpIntrinsic, operands, nil, nil, effects|core.EffectUnknown, ins.address)
}

// systemRegisterTransfer lifts one MRC or MCR. A read writes the general
// register; a write reads it.
func (l *lifter) systemRegisterTransfer(ins instruction) {
	transfer := ins.systemRegister
	register := fmt.Sprintf("r%d", transfer.register)
	operands := []core.Operand{symbolOperand("arm." + transfer.mnemonic)}
	var results []core.Value
	effects := core.EffectUnknown
	if transfer.read {
		value := l.newValue(core.TypeInteger, 32)
		results = append(results, value)
		operands = append(operands, core.Operand{Kind: core.OperandRegister, Type: value.Type, Name: register})
		effects |= core.EffectWriteRegister
	} else {
		operands = append(operands, l.value(l.readRegister(ins.address, register, 32)))
		effects |= core.EffectReadRegister
	}
	l.emit(core.OpIntrinsic, operands, results, nil, effects, ins.address)
}

// isCoprocessor reports whether the mnemonic belongs to the VFP, NEON or
// coprocessor space. armasm names those ops as a family with a data-type suffix
// (VADD_F32, VLDR, VMOV, ...) instead of the sixteen-condition scheme the
// scalar instructions use, so the name is the reliable test.
func isCoprocessor(op armasm.Op) bool {
	name := op.String()
	return len(name) > 0 && name[0] == 'V'
}

// unsupported keeps one instruction in the IR as an intrinsic with the raw
// operands, then reports it once.
func (l *lifter) unsupported(ins instruction) {
	operands := []core.Operand{symbolOperand("arm." + lower((baseOp(ins.inst.Op)).String()))}
	for index, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		if operand, ok := l.rawOperand(ins, index, arg); ok {
			operands = append(operands, operand)
		}
	}
	l.emit(core.OpIntrinsic, operands, nil, nil, core.EffectUnknown, ins.address)
	l.diagnostics.add("unsupported-instruction", fmt.Sprintf("unsupported arm instruction %s at 0x%x", ins.inst.Op, ins.address))
}

func (l *lifter) rawOperand(ins instruction, index int, arg armasm.Arg) (core.Operand, bool) {
	if name, bits, ok := argRegister(arg); ok {
		return l.value(l.readRegister(ins.address, name, bits)), true
	}
	if value, ok := immediateValue(arg); ok {
		return l.value(l.constant(ins.address, value, 32)), true
	}
	if base, _, _, offset, _, ok := memoryAddress(arg); ok {
		return l.value(l.addressFromBase(ins, base, offset)), true
	}
	if offset, ok := pcRelative(arg); ok {
		pcBias := uint64(8)
		if ins.thumb {
			pcBias = 4
		}
		return l.value(l.pointerConstant(ins.address, ins.address+pcBias+uint64(offset))), true
	}
	return core.Operand{}, false
}

// --- emission helpers -------------------------------------------------------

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

func (l *lifter) newValue(kind core.TypeKind, bits uint16) core.Value {
	if bits == 0 {
		bits = 32
	}
	l.nextValue++
	value := core.Value{ID: l.nextValue, Type: core.ValueType{Kind: kind, Bits: bits}}
	l.values[value.ID] = value.Type
	return value
}

func (l *lifter) value(id core.ValueID) core.Operand {
	typ, ok := l.values[id]
	if !ok {
		typ = core.ValueType{Kind: core.TypeInteger, Bits: 32}
	}
	return core.Operand{Kind: core.OperandValue, Type: typ, Value: id}
}

func (l *lifter) operation(ins instruction, kind core.Opcode, operands []core.Operand, bits uint16, effects core.Effect) core.ValueID {
	result := l.newValue(core.TypeInteger, bits)
	l.emit(kind, operands, []core.Value{result}, nil, effects, ins.address)
	return result.ID
}

func (l *lifter) constant(address uint64, value uint64, bits uint16) core.ValueID {
	if bits == 0 {
		bits = 32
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
	result := l.newValue(core.TypePointer, 32)
	l.emit(core.OpConstant, []core.Operand{{
		Kind:    core.OperandConstant,
		Type:    result.Type,
		Literal: literal(value, 32),
	}}, []core.Value{result}, nil, core.EffectNone, address)
	return result.ID
}

// pcValue returns the word-aligned address a PC-relative load or ADR reads.
// A Thumb instruction is two or four bytes wide and the base is word aligned.
func (l *lifter) pcValue(address uint64) uint64 {
	if l.pcThumb {
		return (l.pcAddress + 4) &^ 3
	}
	return l.pcAddress + 8
}

// pcUnalignedValue returns the unaligned architectural PC read by non-literal
// Thumb instructions such as ADD Rd, PC, ADD Rd, Rn, PC, and MOV Rd, PC.
func (l *lifter) pcUnalignedValue() uint64 {
	if l.pcThumb {
		return l.pcAddress + 4
	}
	return l.pcAddress + 8
}

func (l *lifter) readRegister(address uint64, name string, bits uint16) core.ValueID {
	if name == "pc" {
		return l.pointerConstant(address, l.pcUnalignedValue())
	}
	result := l.newValue(core.TypeInteger, bits)
	l.emit(core.OpReadRegister, []core.Operand{registerOperand(name, bits)}, []core.Value{result}, nil, core.EffectReadRegister, address)
	return result.ID
}

func (l *lifter) writeRegister(address uint64, name string, bits uint16, value core.ValueID) {
	l.emit(core.OpWriteRegister, []core.Operand{registerOperand(name, bits), l.value(value)}, nil, nil, core.EffectWriteRegister, address)
}

// writeResult commits a lifted result to destination. If destination is "pc",
// it emits a control-flow transfer (OpJump). If a select-predicate is active,
// it blends the new value with the previous register value via OpSelect.
func (l *lifter) writeResult(ins instruction, name string, bits uint16, value core.ValueID) {
	if name == "pc" {
		target := l.pointerFrom(ins.address, value)
		l.emit(core.OpJump, []core.Operand{l.value(target)}, nil, nil, core.EffectUnknown, ins.address)
		return
	}
	if l.pendingCond != "" {
		oldVal := l.readRegister(ins.address, name, bits)
		condVal := l.condition(ins, l.pendingCond)
		value = l.operation(ins, core.OpSelect, []core.Operand{l.value(condVal), l.value(value), l.value(oldVal)}, bits, core.EffectNone)
	}
	l.writeRegister(ins.address, name, bits, value)
}

func (l *lifter) loadValue(address uint64, pointer core.ValueID, bits uint16) core.ValueID {
	result := l.newValue(core.TypeInteger, bits)
	l.emit(core.OpLoad, []core.Operand{l.value(pointer)}, []core.Value{result}, nil, core.EffectReadMemory, address)
	return result.ID
}

func (l *lifter) storeValue(address uint64, pointer, value core.ValueID) {
	l.emit(core.OpStore, []core.Operand{l.value(pointer), l.value(value)}, nil, nil, core.EffectWriteMemory, address)
}

func registerOperand(name string, bits uint16) core.Operand {
	return core.Operand{Kind: core.OperandRegister, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}, Name: name}
}

func literal(value uint64, bits uint16) []byte {
	size := int(bits / 8)
	if size == 0 {
		size = 1
	}
	result := make([]byte, size)
	for index := range result {
		result[index] = byte(value >> (8 * index))
	}
	return result
}

func (l *lifter) pointerFrom(address uint64, value core.ValueID) core.ValueID {
	if l.values[value].Kind == core.TypePointer {
		return value
	}
	result := l.newValue(core.TypePointer, 32)
	l.emit(core.OpCopy, []core.Operand{l.value(value)}, []core.Value{result}, nil, core.EffectNone, address)
	return result.ID
}

func (l *lifter) addAddress(ins instruction, left, right core.ValueID) core.ValueID {
	result := l.newValue(core.TypePointer, 32)
	l.emit(core.OpAdd, []core.Operand{l.value(left), l.value(right)}, []core.Value{result}, nil, core.EffectNone, ins.address)
	return result.ID
}

func (l *lifter) addressFromBase(ins instruction, base string, displacement int64) core.ValueID {
	var address core.ValueID
	if base == "pc" {
		// PC-relative memory base (e.g. LDR [pc, #imm]) is word-aligned in Thumb.
		address = l.pointerConstant(ins.address, l.pcValue(ins.address))
	} else {
		address = l.pointerFrom(ins.address, l.readRegister(ins.address, base, 32))
	}
	if displacement == 0 {
		return address
	}
	kind := core.OpAdd
	amount := uint64(displacement)
	if displacement < 0 {
		kind = core.OpSub
		amount = uint64(-displacement)
	}
	offset := l.constant(ins.address, amount, 32)
	return l.operation(ins, kind, []core.Operand{l.value(address), l.value(offset)}, 32, core.EffectNone)
}

// liftOrn lifts Thumb-2 ORN: Rd = Rn | ~operand.
func (l *lifter) liftOrn(ins instruction) bool {
	if len(ins.opaqueArgs) != 3 {
		return false
	}
	destination, _, ok := argRegister(ins.opaqueArgs[0])
	if !ok {
		return false
	}
	left, ok := l.source(ins, ins.opaqueArgs[1], 32)
	if !ok {
		return false
	}
	right, ok := l.source(ins, ins.opaqueArgs[2], 32)
	if !ok {
		return false
	}
	inverted := l.operation(ins, core.OpNot, []core.Operand{l.value(right)}, 32, core.EffectNone)
	result := l.operation(ins, core.OpOr, []core.Operand{l.value(left), l.value(inverted)}, 32, core.EffectNone)
	l.writeResult(ins, destination, 32, result)
	return true
}

// liftTableBranch lifts TBB [Rn, Rm] and TBH [Rn, Rm, lsl #1]. The table holds
// unsigned forward halfword counts: target = base + 2 * entry, where base is
// Rn, or the address of the instruction plus four when Rn is pc.
func (l *lifter) liftTableBranch(ins instruction) bool {
	if len(ins.opaqueArgs) != 2 {
		return false
	}
	baseName, _, ok := argRegister(ins.opaqueArgs[0])
	if !ok {
		return false
	}
	indexName, _, ok := argRegister(ins.opaqueArgs[1])
	if !ok {
		return false
	}
	var base core.ValueID
	if baseName == "pc" {
		base = l.pointerConstant(ins.address, ins.address+4)
	} else {
		base = l.pointerFrom(ins.address, l.readRegister(ins.address, baseName, 32))
	}
	index := l.readRegister(ins.address, indexName, 32)
	width := uint16(8)
	if ins.opaque == "tbh" {
		width = 16
		index = l.operation(ins, core.OpShl, []core.Operand{l.value(index), l.value(l.constant(ins.address, 1, 32))}, 32, core.EffectNone)
	}
	slot := l.addAddress(ins, base, index)
	entry := l.loadValue(ins.address, slot, width)
	wide := l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(entry)}, 32, core.EffectNone)
	offset := l.operation(ins, core.OpShl, []core.Operand{l.value(wide), l.value(l.constant(ins.address, 1, 32))}, 32, core.EffectNone)
	target := l.addAddress(ins, base, offset)
	l.emit(core.OpJump, []core.Operand{l.value(target)}, nil, nil, core.EffectUnknown, ins.address)
	return true
}
