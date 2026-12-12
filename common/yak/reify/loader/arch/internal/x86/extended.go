package x86

import (
	"fmt"
	"strings"

	"golang.org/x/arch/x86/x86asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// carryBinary lifts ADC and SBB. Both read the carry flag, so the carry input
// stays an explicit operand instead of being folded away.
func (l *lifter) carryBinary(ins instruction, kind core.Opcode, name string) {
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
	carry := l.carry(ins, bits)
	carryExt := carry
	if bits > 1 {
		carryExt = l.operation(ins, core.OpZeroExtend, []core.Operand{l.value(carry)}, bits, core.EffectNone)
	}
	partial := l.operation(ins, kind, []core.Operand{l.value(left), l.value(right)}, bits, core.EffectNone)
	result := l.operation(ins, kind, []core.Operand{l.value(partial), l.value(carryExt)}, bits, core.EffectNone)
	// The carry and overflow outputs depend on the carry input, so the flag
	// update carries left, right, carry-in, and result.
	l.setFlags(ins, name, left, right, carry, result)
	l.writePlace(ins, destination, result)
}

// carry reads the carry flag as a zero-extended bit.
func (l *lifter) carry(ins instruction, bits uint16) core.ValueID {
	flags := l.readRegister(ins.address, l.profile.Flags, l.profile.Bits)
	return l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("x86.flag.cf"), l.value(flags)}, 1, core.EffectReadRegister)
}

// rotate lifts ROL, ROR, RCL and RCR.
func (l *lifter) rotate(ins instruction, name string) {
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
	operands := []core.Operand{symbolOperand("x86." + name), l.value(value), l.value(count)}
	result := l.operation(ins, core.OpIntrinsic, operands, bits, core.EffectNone)
	l.writePlace(ins, destination, result)
	l.setFlags(ins, name, value, count, result)
}

// bitScan lifts BSF, BSR and BSWAP as one intrinsic each. The result depends on
// the bit layout of the source, so no shift sequence replaces it.
func (l *lifter) bitScan(ins instruction, name string) {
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
	source, ok := l.readSource(ins, args[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	result := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("x86." + name), l.value(source)}, bits, core.EffectNone)
	l.writePlace(ins, destination, result)
	if name != "bswap" {
		l.setFlags(ins, name, source, result)
	}
}

// readModifyWrite lifts XADD and CMPXCHG with complete architectural register
// updates:
//   - XADD dst, src: tmp = dst + src; src = old_dst; dst = tmp; flags = add(old_dst, src)
//   - CMPXCHG dst, src: cmp(acc, old_dst); if equal { dst = src } else { acc = old_dst }
func (l *lifter) readModifyWrite(ins instruction, name string) {
	args := args(ins)
	if len(args) != 2 {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, args[0], l.profile.Bits)
	destination, ok := l.place(ins, args[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	sourcePlace, srcOK := l.place(ins, args[1], bits)
	source, ok := l.readSource(ins, args[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	current, ok := l.readPlace(ins, destination)
	if !ok {
		l.unsupported(ins)
		return
	}
	effects := core.EffectAtomic | core.EffectReadMemory | core.EffectWriteMemory
	if !destination.memory {
		effects = core.EffectAtomic
	}
	switch name {
	case "xadd":
		sum := l.operation(ins, core.OpAdd, []core.Operand{l.value(current), l.value(source)}, bits, effects)
		l.writePlace(ins, destination, sum)
		if srcOK && !sourcePlace.memory {
			l.writePlace(ins, sourcePlace, current)
		}
		l.setFlags(ins, "add", current, source, sum)
	case "cmpxchg":
		accName := l.accumulatorForBits(bits)
		acc := l.readRegister(ins.address, accName, bits)
		eq := l.operation(ins, core.OpEqual, []core.Operand{l.value(acc), l.value(current)}, 1, core.EffectNone)
		nextDst := l.operation(ins, core.OpSelect, []core.Operand{l.value(eq), l.value(source), l.value(current)}, bits, effects)
		l.writePlace(ins, destination, nextDst)
		nextAcc := l.operation(ins, core.OpSelect, []core.Operand{l.value(eq), l.value(acc), l.value(current)}, bits, core.EffectNone)
		l.writeRegister(ins.address, accName, bits, nextAcc)
		l.setFlags(ins, "cmp", acc, current)
	default:
		result := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("x86." + name), l.value(current), l.value(source),
		}, bits, effects)
		l.writePlace(ins, destination, result)
		l.setFlags(ins, name, current, source, result)
	}
}

func (l *lifter) accumulatorForBits(bits uint16) string {
	switch bits {
	case 8:
		return "al"
	case 16:
		return "ax"
	case 32:
		return "eax"
	default:
		if l.profile.Accumulator != "" {
			return l.profile.Accumulator
		}
		return "rax"
	}
}

func (l *lifter) allocBlockID() core.BlockID {
	id := l.nextBlockID
	l.nextBlockID++
	return id
}

func (l *lifter) switchCurrentBlock(nextID core.BlockID, nextAddr uint64) {
	l.completedBlocks = append(l.completedBlocks, core.Block{
		ID:           l.currentBlockID,
		Address:      l.currentBlockAddr,
		Instructions: l.instructions,
	})
	l.currentBlockID = nextID
	l.currentBlockAddr = nextAddr
	l.instructions = make([]core.Instruction, 0, 8)
}

func hasExplicitNonFlatSegmentPrefix(ins instruction) bool {
	for _, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		if mem, ok := arg.(x86asm.Mem); ok && mem.Segment != 0 {
			switch mem.Segment {
			case x86asm.FS, x86asm.GS, x86asm.CS, x86asm.SS:
				return true
			}
		}
	}
	for _, p := range ins.inst.Prefix {
		if p == 0 {
			break
		}
		if p&x86asm.PrefixIgnored != 0 {
			continue
		}
		switch p & 0xff {
		case x86asm.PrefixFS, x86asm.PrefixGS:
			return true
		case x86asm.PrefixES, x86asm.PrefixCS, x86asm.PrefixSS, x86asm.PrefixDS:
			if p&x86asm.PrefixImplicit == 0 {
				return true
			}
		}
	}
	return false
}

func hasActivePrefix(ins instruction, want x86asm.Prefix) bool {
	for _, p := range ins.inst.Prefix {
		if p == 0 {
			break
		}
		if p&x86asm.PrefixIgnored != 0 {
			continue
		}
		if p&0xff == want&0xff {
			return true
		}
	}
	return false
}

type stringOpSpec struct {
	kind     string // "movs", "stos", "lods", "cmps", "scas"
	elemBits uint16
}

func classifyStringOp(op x86asm.Op) (stringOpSpec, bool) {
	switch op {
	case x86asm.MOVSB:
		return stringOpSpec{"movs", 8}, true
	case x86asm.MOVSW:
		return stringOpSpec{"movs", 16}, true
	case x86asm.MOVSD:
		return stringOpSpec{"movs", 32}, true
	case x86asm.MOVSQ:
		return stringOpSpec{"movs", 64}, true
	case x86asm.STOSB:
		return stringOpSpec{"stos", 8}, true
	case x86asm.STOSW:
		return stringOpSpec{"stos", 16}, true
	case x86asm.STOSD:
		return stringOpSpec{"stos", 32}, true
	case x86asm.STOSQ:
		return stringOpSpec{"stos", 64}, true
	case x86asm.LODSB:
		return stringOpSpec{"lods", 8}, true
	case x86asm.LODSW:
		return stringOpSpec{"lods", 16}, true
	case x86asm.LODSD:
		return stringOpSpec{"lods", 32}, true
	case x86asm.LODSQ:
		return stringOpSpec{"lods", 64}, true
	case x86asm.CMPSB:
		return stringOpSpec{"cmps", 8}, true
	case x86asm.CMPSW:
		return stringOpSpec{"cmps", 16}, true
	case x86asm.CMPSD:
		return stringOpSpec{"cmps", 32}, true
	case x86asm.CMPSQ:
		return stringOpSpec{"cmps", 64}, true
	case x86asm.SCASB:
		return stringOpSpec{"scas", 8}, true
	case x86asm.SCASW:
		return stringOpSpec{"scas", 16}, true
	case x86asm.SCASD:
		return stringOpSpec{"scas", 32}, true
	case x86asm.SCASQ:
		return stringOpSpec{"scas", 64}, true
	default:
		return stringOpSpec{}, false
	}
}

func stringAddrRegisters(addrBits uint16) (src, dst, cnt string) {
	switch addrBits {
	case 16:
		return "si", "di", "cx"
	case 32:
		return "esi", "edi", "ecx"
	default:
		return "rsi", "rdi", "rcx"
	}
}

// stringOperation lifts MOVS/STOS/LODS/CMPS/SCAS (with or without REP/REPE/REPNE).
// In flat 32/64-bit modes without segment overrides or LOCK, it lowers into an
// exact step-by-step LowIR loop (load -> store -> advance pointers & count) so
// overlapping copies, DF direction, 0-trip count==0, and precise fault states
// match x86 hardware semantics. Segmented 16-bit mode and unmodeled prefixes
// preserve the side-effecting intrinsic event with a diagnostic.
func (l *lifter) stringOperation(ins instruction) {
	spec, okSpec := classifyStringOp(ins.inst.Op)
	hasRep := hasActivePrefix(ins, x86asm.PrefixREP)
	hasRepN := hasActivePrefix(ins, x86asm.PrefixREPN)
	if hasRep && (spec.kind == "movs" || spec.kind == "stos") {
		l.diagnostics.report(core.Diagnostic{
			Code:    "x86-rep-unmodeled",
			Message: fmt.Sprintf("REP %s at 0x%x is opaque: repeated memory writes depend on the runtime count and DF", ins.inst.Op, ins.address),
			Partial: true,
		})
	}

	emitOpaqueFallback := func(diagReason string) {
		name := "x86." + lowerOp(ins.inst.Op)
		operands := []core.Operand{symbolOperand(name)}
		if hasRep {
			operands = append(operands, symbolOperand("x86.rep"))
		} else if hasRepN {
			operands = append(operands, symbolOperand("x86.repne"))
		}
		effects := core.EffectReadMemory | core.EffectWriteMemory
		switch spec.kind {
		case "stos":
			effects = core.EffectWriteMemory
		case "lods":
			effects = core.EffectReadMemory | core.EffectWriteRegister
		case "cmps", "scas":
			effects = core.EffectReadMemory | core.EffectWriteRegister
		}
		l.emit(core.OpIntrinsic, operands, nil, nil, effects|core.EffectUnknown, ins.address)
		if diagReason != "" {
			l.diagnostics.add("string-op-unmodeled", fmt.Sprintf("%s at 0x%x: %s", name, ins.address, diagReason))
		}
	}

	if !okSpec {
		emitOpaqueFallback("unrecognized string opcode")
		return
	}
	// 16-bit segmented mode does not use flat addressing; preserve as opaque event.
	if l.profile.Mode == 16 {
		emitOpaqueFallback("")
		return
	}
	if hasExplicitNonFlatSegmentPrefix(ins) {
		emitOpaqueFallback("non-flat segment override prefix is not modeled")
		return
	}
	if hasActivePrefix(ins, x86asm.PrefixLOCK) {
		emitOpaqueFallback("LOCK prefix on string instruction is invalid/unmodeled")
		return
	}
	if hasRep && hasRepN {
		emitOpaqueFallback("conflicting REP and REPNE prefixes")
		return
	}

	addrBits := l.profile.Bits
	if ins.inst.AddrSize == 16 || ins.inst.AddrSize == 32 || ins.inst.AddrSize == 64 {
		addrBits = uint16(ins.inst.AddrSize)
	}
	if addrBits == 16 {
		emitOpaqueFallback("16-bit address-size override on string instruction is unmodeled")
		return
	}
	srcReg, dstReg, cntReg := stringAddrRegisters(addrBits)
	accReg := l.accumulatorForBits(spec.elemBits)
	elemBytes := uint64(spec.elemBits / 8)

	// computeStep emits (+elemBytes if DF==0 else -elemBytes) at addrBits width.
	computeStep := func() core.ValueID {
		pos := l.constant(ins.address, elemBytes, addrBits)
		if !l.tracksDF {
			return pos
		}
		df := l.readRegister(ins.address, "df", 1)
		neg := l.constant(ins.address, uint64(-int64(elemBytes)), addrBits)
		return l.operation(ins, core.OpSelect, []core.Operand{l.value(df), l.value(neg), l.value(pos)}, addrBits, core.EffectNone)
	}

	// emitOneStep performs a single element operation in strict hardware order:
	// memory load(s) -> memory store / flag update -> pointer & count commit.
	// Returns cmpEqual (i1) for cmps/scas when repeated.
	emitOneStep := func(withCount bool) core.ValueID {
		var cmpEq core.ValueID
		switch spec.kind {
		case "movs":
			src := l.readRegister(ins.address, srcReg, addrBits)
			dst := l.readRegister(ins.address, dstReg, addrBits)
			var cnt core.ValueID
			if withCount {
				cnt = l.readRegister(ins.address, cntReg, addrBits)
			}
			val := l.load(ins.address, l.pointerFrom(ins.address, src), spec.elemBits)
			l.store(ins.address, l.pointerFrom(ins.address, dst), val, spec.elemBits)
			step := computeStep()
			nextSrc := l.operation(ins, core.OpAdd, []core.Operand{l.value(src), l.value(step)}, addrBits, core.EffectNone)
			nextDst := l.operation(ins, core.OpAdd, []core.Operand{l.value(dst), l.value(step)}, addrBits, core.EffectNone)
			l.writeRegister(ins.address, srcReg, addrBits, nextSrc)
			l.writeRegister(ins.address, dstReg, addrBits, nextDst)
			if withCount {
				one := l.constant(ins.address, 1, addrBits)
				nextCnt := l.operation(ins, core.OpSub, []core.Operand{l.value(cnt), l.value(one)}, addrBits, core.EffectNone)
				l.writeRegister(ins.address, cntReg, addrBits, nextCnt)
			}
		case "stos":
			dst := l.readRegister(ins.address, dstReg, addrBits)
			acc := l.readRegister(ins.address, accReg, spec.elemBits)
			var cnt core.ValueID
			if withCount {
				cnt = l.readRegister(ins.address, cntReg, addrBits)
			}
			l.store(ins.address, l.pointerFrom(ins.address, dst), acc, spec.elemBits)
			step := computeStep()
			nextDst := l.operation(ins, core.OpAdd, []core.Operand{l.value(dst), l.value(step)}, addrBits, core.EffectNone)
			l.writeRegister(ins.address, dstReg, addrBits, nextDst)
			if withCount {
				one := l.constant(ins.address, 1, addrBits)
				nextCnt := l.operation(ins, core.OpSub, []core.Operand{l.value(cnt), l.value(one)}, addrBits, core.EffectNone)
				l.writeRegister(ins.address, cntReg, addrBits, nextCnt)
			}
		case "lods":
			src := l.readRegister(ins.address, srcReg, addrBits)
			var cnt core.ValueID
			if withCount {
				cnt = l.readRegister(ins.address, cntReg, addrBits)
			}
			val := l.load(ins.address, l.pointerFrom(ins.address, src), spec.elemBits)
			l.writeRegister(ins.address, accReg, spec.elemBits, val)
			step := computeStep()
			nextSrc := l.operation(ins, core.OpAdd, []core.Operand{l.value(src), l.value(step)}, addrBits, core.EffectNone)
			l.writeRegister(ins.address, srcReg, addrBits, nextSrc)
			if withCount {
				one := l.constant(ins.address, 1, addrBits)
				nextCnt := l.operation(ins, core.OpSub, []core.Operand{l.value(cnt), l.value(one)}, addrBits, core.EffectNone)
				l.writeRegister(ins.address, cntReg, addrBits, nextCnt)
			}
		case "cmps":
			src := l.readRegister(ins.address, srcReg, addrBits)
			dst := l.readRegister(ins.address, dstReg, addrBits)
			var cnt core.ValueID
			if withCount {
				cnt = l.readRegister(ins.address, cntReg, addrBits)
			}
			a := l.load(ins.address, l.pointerFrom(ins.address, src), spec.elemBits)
			b := l.load(ins.address, l.pointerFrom(ins.address, dst), spec.elemBits)
			l.setFlags(ins, "cmp", a, b)
			step := computeStep()
			nextSrc := l.operation(ins, core.OpAdd, []core.Operand{l.value(src), l.value(step)}, addrBits, core.EffectNone)
			nextDst := l.operation(ins, core.OpAdd, []core.Operand{l.value(dst), l.value(step)}, addrBits, core.EffectNone)
			l.writeRegister(ins.address, srcReg, addrBits, nextSrc)
			l.writeRegister(ins.address, dstReg, addrBits, nextDst)
			if withCount {
				one := l.constant(ins.address, 1, addrBits)
				nextCnt := l.operation(ins, core.OpSub, []core.Operand{l.value(cnt), l.value(one)}, addrBits, core.EffectNone)
				l.writeRegister(ins.address, cntReg, addrBits, nextCnt)
				cmpEq = l.operation(ins, core.OpEqual, []core.Operand{l.value(a), l.value(b)}, 1, core.EffectNone)
			}
		case "scas":
			dst := l.readRegister(ins.address, dstReg, addrBits)
			acc := l.readRegister(ins.address, accReg, spec.elemBits)
			var cnt core.ValueID
			if withCount {
				cnt = l.readRegister(ins.address, cntReg, addrBits)
			}
			b := l.load(ins.address, l.pointerFrom(ins.address, dst), spec.elemBits)
			l.setFlags(ins, "cmp", acc, b)
			step := computeStep()
			nextDst := l.operation(ins, core.OpAdd, []core.Operand{l.value(dst), l.value(step)}, addrBits, core.EffectNone)
			l.writeRegister(ins.address, dstReg, addrBits, nextDst)
			if withCount {
				one := l.constant(ins.address, 1, addrBits)
				nextCnt := l.operation(ins, core.OpSub, []core.Operand{l.value(cnt), l.value(one)}, addrBits, core.EffectNone)
				l.writeRegister(ins.address, cntReg, addrBits, nextCnt)
				cmpEq = l.operation(ins, core.OpEqual, []core.Operand{l.value(acc), l.value(b)}, 1, core.EffectNone)
			}
		}
		return cmpEq
	}

	if !hasRep && !hasRepN {
		emitOneStep(false)
		return
	}

	// REP / REPE / REPNE: split into header (cnt==0 guard) -> body -> header / cont.
	hdrID := l.allocBlockID()
	bodyID := l.allocBlockID()
	contID := l.allocBlockID()

	l.emit(core.OpJump, nil, nil, []core.BlockID{hdrID}, core.EffectNone, ins.address)
	l.switchCurrentBlock(hdrID, ins.address)

	cnt := l.readRegister(ins.address, cntReg, addrBits)
	zero := l.constant(ins.address, 0, addrBits)
	done := l.operation(ins, core.OpEqual, []core.Operand{l.value(cnt), l.value(zero)}, 1, core.EffectNone)
	hdrBranch := core.Instruction{
		Kind:     core.OpBranch,
		Operands: []core.Operand{l.value(done)},
		Address:  ins.address,
		Size:     l.currentSize,
	}
	hdrBranch.SetBranchSlots(core.LocalBranchSlot(contID), core.LocalBranchSlot(bodyID))
	l.instructions = append(l.instructions, hdrBranch)

	l.switchCurrentBlock(bodyID, ins.address)
	cmpEq := emitOneStep(true)
	if (spec.kind == "cmps" || spec.kind == "scas") && cmpEq != 0 {
		// REPE (PrefixREP) continues while ZF==1 (eq); REPNE (PrefixREPN) continues while ZF==0 (!eq).
		condBranch := core.Instruction{
			Kind:     core.OpBranch,
			Operands: []core.Operand{l.value(cmpEq)},
			Address:  ins.address,
			Size:     l.currentSize,
		}
		if hasRep {
			condBranch.SetBranchSlots(core.LocalBranchSlot(hdrID), core.LocalBranchSlot(contID))
		} else {
			condBranch.SetBranchSlots(core.LocalBranchSlot(contID), core.LocalBranchSlot(hdrID))
		}
		l.instructions = append(l.instructions, condBranch)
	} else {
		l.emit(core.OpJump, nil, nil, []core.BlockID{hdrID}, core.EffectNone, ins.address)
	}

	l.switchCurrentBlock(contID, ins.address+uint64(ins.size))
}

func lowerOp(op x86asm.Op) string {
	return x86OpName(op)
}

// x86OpName renders an opcode in lower case. x86asm spells string instructions
// with an operand suffix (MOVSD, MOVSQ), which would otherwise collide with the
// SSE MOVSD; the suffix is kept so both stay distinguishable.
func x86OpName(op x86asm.Op) string {
	name := op.String()
	result := make([]byte, 0, len(name))
	for index := 0; index < len(name); index++ {
		current := name[index]
		if current >= 'A' && current <= 'Z' {
			current += 'a' - 'A'
		}
		result = append(result, current)
	}
	return string(result)
}

var _ = fmt.Sprintf

// vectorRegisterPrefixes lists the register families that belong to the SSE and
// MMX files. x86asm names them X0..X15 and M0..M7, and the parser renders them
// as xmm0..xmm15 and mm0..mm7 so LowIR text matches the other architectures.
var vectorRegisterPrefixes = []string{"x", "m"}

// isVectorOpcode reports whether any operand is a vector register.
func isVectorOpcode(inst x86asm.Inst) bool {
	for _, arg := range inst.Args {
		if arg == nil {
			break
		}
		switch value := arg.(type) {
		case x86asm.Reg:
			if _, _, ok := vectorRegister(value); ok {
				return true
			}
		case x86asm.Mem:
			if value.Base != 0 {
				if _, _, ok := vectorRegister(value.Base); ok {
					return true
				}
			}
		}
	}
	return false
}

// vectorRegister returns the LowIR name and width of one SSE or MMX register.
// x86asm only knows the 128-bit XMM file and the 64-bit MMX file, so the width
// follows the file, not the mnemonic.
func vectorRegister(reg x86asm.Reg) (string, uint16, bool) {
	switch {
	case reg >= x86asm.X0 && reg <= x86asm.X15:
		return fmt.Sprintf("xmm%d", int(reg-x86asm.X0)), 128, true
	case reg >= x86asm.M0 && reg <= x86asm.M7:
		return fmt.Sprintf("mm%d", int(reg-x86asm.M0)), 64, true
	default:
		return "", 0, false
	}
}

func x86OpName2(reg x86asm.Reg) string {
	name := reg.String()
	result := make([]byte, 0, len(name))
	for index := 0; index < len(name); index++ {
		current := name[index]
		if current >= 'A' && current <= 'Z' {
			current += 'a' - 'A'
		}
		result = append(result, current)
	}
	return string(result)
}

// vectorOperation lifts one SSE or AVX instruction as an opaque register
// operation: the destination register receives a vector value, the sources are
// read, and the lane semantics stay unmodeled.
func (l *lifter) vectorOperation(ins instruction) {
	operands := []core.Operand{symbolOperand("x86." + lowerOp(ins.inst.Op))}
	arguments := args(ins)
	var results []core.Value
	effects := core.EffectNone
	for index, arg := range arguments {
		name, bits, ok := l.vectorRegisterOperand(arg)
		if ok {
			if index == 0 {
				value := l.newValue(core.TypeInteger, bits)
				results = append(results, value)
				operands = append(operands, core.Operand{Kind: core.OperandRegister, Type: value.Type, Name: name})
				effects |= core.EffectWriteRegister
				continue
			}
			operands = append(operands, core.Operand{
				Kind: core.OperandRegister,
				Type: core.ValueType{Kind: core.TypeInteger, Bits: bits},
				Name: name,
			})
			effects |= core.EffectReadRegister
			continue
		}
		if operand, ok := l.rawOperand(ins, arg); ok {
			operands = append(operands, operand)
			if arg != nil {
				effects |= core.EffectReadMemory
			}
		}
	}
	l.emit(core.OpIntrinsic, operands, results, nil, effects|core.EffectUnknown, ins.address)
}

// vectorRegisterOperand returns the name and width of a vector register operand.
func (l *lifter) vectorRegisterOperand(arg x86asm.Arg) (string, uint16, bool) {
	reg, ok := arg.(x86asm.Reg)
	if !ok {
		return "", 0, false
	}
	return vectorRegister(reg)
}

// bitModify lifts BTS, BTR and BTC: they test one bit and set, reset or
// complement it.
func (l *lifter) bitModify(ins instruction, name string) {
	arguments := args(ins)
	if len(arguments) != 2 || !isSource(arguments[0]) || !isSource(arguments[1]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, arguments[0], l.profile.Bits)
	value, ok := l.readSource(ins, arguments[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	index, ok := l.readSource(ins, arguments[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	result := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand("x86." + name), l.value(value), l.value(index),
	}, bits, core.EffectNone)
	l.setFlags(ins, name, value, index, result)
	if destination, ok := l.place(ins, arguments[0], bits); ok {
		l.writePlace(ins, destination, result)
	}
}

// timestamp lifts RDTSC, RDTSCP, RDPMC and CPUID. They read architectural
// state into registers; the values are not modeled, so the operation stays an
// intrinsic that writes all ABI-defined output registers.
func (l *lifter) timestamp(ins instruction) {
	name := "x86." + x86OpName(ins.inst.Op)
	var outputs []string
	var inputs []core.Operand
	inputs = append(inputs, symbolOperand(name))
	switch ins.inst.Op {
	case x86asm.CPUID:
		leaf := l.readRegister(ins.address, "eax", 32)
		subleaf := l.readRegister(ins.address, "ecx", 32)
		inputs = append(inputs, l.value(leaf), l.value(subleaf))
		outputs = []string{"eax", "ebx", "ecx", "edx"}
	case x86asm.RDTSCP:
		outputs = []string{"eax", "edx", "ecx"}
	default:
		outputs = []string{"eax", "edx"}
	}
	l.emit(core.OpIntrinsic, inputs, nil, nil, core.EffectUnknown|core.EffectReadRegister, ins.address)
	for _, register := range outputs {
		value := l.newValue(core.TypeInteger, 32)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand(name + "." + register)}, []core.Value{value}, nil, core.EffectWriteRegister|core.EffectUnknown, ins.address)
		l.writeRegister(ins.address, register, 32, value.ID)
	}
}

// bitCount lifts POPCNT, LZCNT and TZCNT. The count depends on the bit layout of
// the source, so one intrinsic carries it.
func (l *lifter) bitCount(ins instruction) {
	arguments := args(ins)
	if len(arguments) != 2 || !isGPRDestination(arguments[0]) || !isSource(arguments[1]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, arguments[0], l.profile.Bits)
	destination, ok := l.place(ins, arguments[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	source, ok := l.readSource(ins, arguments[1], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	result := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand("x86." + x86OpName(ins.inst.Op)), l.value(source),
	}, bits, core.EffectNone)
	l.writePlace(ins, destination, result)
	l.setFlags(ins, x86OpName(ins.inst.Op), source, result)
}

// byteSwap lifts BSWAP, which takes one register operand.
func (l *lifter) byteSwap(ins instruction) {
	arguments := args(ins)
	if len(arguments) != 1 || !isGPRDestination(arguments[0]) {
		l.unsupported(ins)
		return
	}
	bits := l.argBits(ins, arguments[0], l.profile.Bits)
	destination, ok := l.place(ins, arguments[0], bits)
	if !ok {
		l.unsupported(ins)
		return
	}
	value, ok := l.readPlace(ins, destination)
	if !ok {
		l.unsupported(ins)
		return
	}
	result := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("x86.bswap"), l.value(value)}, bits, core.EffectNone)
	l.writePlace(ins, destination, result)
}

// x87Opcodes lists the floating-point unit mnemonics. The FPU stack is a
// separate register file, so the operations stay opaque instead of guessing a
// data flow.
var x87Opcodes = []string{
	"FLD", "FST", "FSTP", "FILD", "FIST", "FISTP", "FISTTP", "FLDZ", "FLD1",
	"FLDCW", "FNSTCW", "FSTCW", "FNSTSW", "FSTSW", "FCLEX", "FNCLEX", "FINIT",
	"FNINIT", "FCOMI", "FCOMIP", "FUCOMI", "FUCOMIP", "FCOM", "FCOMP", "FCOMPP",
	"FUCOM", "FUCOMP", "FUCOMPP", "FADD", "FADDP", "FIADD", "FSUB", "FSUBP", "FSUBR",
	"FSUBRP", "FISUB", "FISUBR", "FMUL", "FMULP", "FIMUL", "FDIV", "FDIVP", "FDIVR", "FDIVRP", "FIDIV", "FIDIVR", "FICOM", "FICOMP", "FSQRT",
	"FABS", "FCHS", "FSIN", "FCOS", "FPTAN", "FPATAN", "FSCALE", "FXCH",
	"FFREE", "FFREEP", "FNOP", "FDECSTP", "FINCSTP", "FPREM", "FPREM1",
	"FRNDINT", "FXAM", "FTST", "FLDL2E", "FLDL2T", "FLDLG2", "FLDLN2",
	"FLDPI", "FYL2X", "FYL2XP1", "F2XM1", "FWAIT", "FSTENV", "FNSTENV",
	"FLDENV", "FSAVE", "FNSAVE", "FRSTOR", "FBLD", "FBSTP", "FCMOVB",
	"FCMOVE", "FCMOVBE", "FCMOVU", "FCMOVNB", "FCMOVNE", "FCMOVNBE",
	"FCMOVNU",
}

// isX87Opcode reports whether the mnemonic belongs to the FPU.
func isX87Opcode(inst x86asm.Inst) bool {
	name := inst.Op.String()
	for _, candidate := range x87Opcodes {
		if name == candidate {
			return true
		}
	}
	for _, arg := range inst.Args {
		if arg == nil {
			break
		}
		switch value := arg.(type) {
		case x86asm.Reg:
			if value >= x86asm.F0 && value <= x86asm.F7 {
				return true
			}
		case x86asm.Mem:
			if value.Base != 0 && value.Base >= x86asm.F0 && value.Base <= x86asm.F7 {
				return true
			}
		}
	}
	return false
}

// x87Operation lifts one FPU instruction as an opaque operation: the register
// file is separate, so the operation keeps its mnemonic and its memory operand
// but no lane semantics.
func (l *lifter) x87Operation(ins instruction) {
	if l.liftX87(ins) {
		return
	}
	operands := []core.Operand{symbolOperand("x86." + x86OpName(ins.inst.Op))}
	effects := core.EffectReadRegister | core.EffectWriteRegister | core.EffectUnknown
	var results []core.Value
	for index, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		switch value := arg.(type) {
		case x86asm.Reg:
			name, bits, ok := l.profile.register(value)
			if !ok {
				continue
			}
			if index == 0 {
				result := l.newValue(core.TypeFloat, 80)
				results = append(results, result)
				operands = append(operands, core.Operand{Kind: core.OperandRegister, Type: result.Type, Name: name})
				continue
			}
			operands = append(operands, core.Operand{
				Kind: core.OperandRegister,
				Type: core.ValueType{Kind: core.TypeFloat, Bits: bits},
				Name: name,
			})
		case x86asm.Mem:
			address := l.address(ins, value)
			operands = append(operands, l.value(address))
			effects |= core.EffectReadMemory | core.EffectWriteMemory
		case x86asm.Imm:
			operands = append(operands, l.value(l.constant(ins.address, uint64(int64(value)), l.profile.Bits)))
		}
	}
	if len(results) == 0 {
		// Most FPU instructions leave their result on the stack, which has no
		// register name in LowIR.
		results = append(results, l.newValue(core.TypeFloat, 80))
	}
	l.emit(core.OpIntrinsic, operands, results, nil, effects, ins.address)
}

// architectureRegisterNames lists the control, debug, performance and
// model-specific registers the architectural instructions touch.
var architectureRegisterNames = []string{"eax", "edx", "ecx", "ebx"}

// architectural lifts privileged and architectural-register instructions. They
// do not contribute to the integer data flow, so only the mnemonic and the
// ABI-defined outputs are kept.
func (l *lifter) architectural(ins instruction) {
	operands := []core.Operand{symbolOperand("x86." + x86OpName(ins.inst.Op))}
	for _, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		if operand, ok := l.rawOperand(ins, arg); ok {
			operands = append(operands, operand)
		}
	}
	effects := core.EffectReadRegister | core.EffectWriteRegister | core.EffectUnknown
	switch ins.inst.Op {
	case x86asm.OUTSB, x86asm.OUTSW, x86asm.OUTSD:
		// String output reads memory and writes the port.
		effects |= core.EffectReadMemory
	case x86asm.INSB, x86asm.INSW, x86asm.INSD:
		// String input reads the port and writes memory.
		effects |= core.EffectWriteMemory
	case x86asm.OUT, x86asm.IN:
		// Port access does not touch memory in the register forms.
	}
	l.emit(core.OpIntrinsic, operands, nil, nil, effects, ins.address)
	switch ins.inst.Op {
	case x86asm.XGETBV, x86asm.RDRAND, x86asm.SMSW:
		for _, register := range architectureRegisterNames {
			value := l.newValue(core.TypeInteger, 32)
			l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("x86." + x86OpName(ins.inst.Op) + "." + register)}, []core.Value{value}, nil, core.EffectWriteRegister|core.EffectUnknown, ins.address)
			l.writeRegister(ins.address, register, 32, value.ID)
		}
	}
}

// pushAll lifts PUSHAD and PUSHAL: the eight general registers are pushed in
// order, so the stack pointer moves by 32 bytes.
func (l *lifter) pushAll(ins instruction) {
	registers := []string{"eax", "ecx", "edx", "ebx", "esp", "ebp", "esi", "edi"}
	if l.profile.Bits == 64 {
		registers = []string{"rax", "rcx", "rdx", "rbx", "rsp", "rbp", "rsi", "rdi"}
	}
	width := l.profile.Bits
	sp := l.readRegister(ins.address, l.profile.StackPointer, width)
	count := l.constant(ins.address, 4*uint64(len(registers)), width)
	pointer := l.operation(ins, core.OpSub, []core.Operand{l.value(sp), l.value(count)}, width, core.EffectNone)
	l.writeRegister(ins.address, l.profile.StackPointer, width, pointer)
	cursor := pointer
	for index, register := range registers {
		if index > 0 {
			offset := l.constant(ins.address, 4, width)
			cursor = l.addAddress(ins, cursor, offset)
		}
		value := l.readRegister(ins.address, register, width)
		l.store(ins.address, cursor, value, width)
	}
}

// popAll lifts POPAD and POPAL.
func (l *lifter) popAll(ins instruction) {
	registers := []string{"edi", "esi", "ebp", "esp", "ebx", "edx", "ecx", "eax"}
	if l.profile.Bits == 64 {
		registers = []string{"rdi", "rsi", "rbp", "rsp", "rbx", "rdx", "rcx", "rax"}
	}
	width := l.profile.Bits
	cursor := l.readRegister(ins.address, l.profile.StackPointer, width)
	for index, register := range registers {
		if index > 0 {
			offset := l.constant(ins.address, 4, width)
			cursor = l.addAddress(ins, cursor, offset)
		}
		value := l.load(ins.address, cursor, width)
		l.writeRegister(ins.address, register, width, value)
	}
	sp := l.readRegister(ins.address, l.profile.StackPointer, width)
	count := l.constant(ins.address, 4*uint64(len(registers)), width)
	next := l.operation(ins, core.OpAdd, []core.Operand{l.value(sp), l.value(count)}, width, core.EffectNone)
	l.writeRegister(ins.address, l.profile.StackPointer, width, next)
}

// compareExchange lifts CMPXCHG8B and CMPXCHG16B. The operation compares a
// register pair with memory and swaps on equality, so it stays one atomic
// intrinsic with an explicit comparison result.
func (l *lifter) compareExchange(ins instruction) {
	arguments := args(ins)
	if len(arguments) != 1 || !isMemory(arguments[0]) {
		l.unsupported(ins)
		return
	}
	memory, ok := arguments[0].(x86asm.Mem)
	if !ok {
		l.unsupported(ins)
		return
	}
	address := l.address(ins, memory)
	width := uint16(64)
	if ins.inst.Op == x86asm.CMPXCHG16B {
		width = 128
	}
	result := l.operation(ins, core.OpIntrinsic, []core.Operand{
		symbolOperand("x86." + x86OpName(ins.inst.Op)),
		l.value(address),
	}, width, core.EffectAtomic|core.EffectReadMemory|core.EffectWriteMemory|core.EffectUnknown)
	l.setFlags(ins, x86OpName(ins.inst.Op), result)
}

// isStringMove reports whether a MOVS-family opcode has the two memory operands
// of the string form. In 32-bit mode the string move and the SSE move share the
// MOVSD mnemonic, so the operand shape is the only reliable test.
func isStringMove(ins instruction) bool {
	if ins.inst.Op != x86asm.MOVSD && ins.inst.Op != x86asm.MOVSQ {
		return false
	}
	for _, arg := range ins.inst.Args[:2] {
		if arg == nil {
			return false
		}
		if _, ok := arg.(x86asm.Mem); !ok {
			return false
		}
	}
	return true
}

// isSegmentRegister reports whether the operand is one of the six x86 segment
// registers.
func isSegmentRegister(arg x86asm.Arg) bool {
	reg, ok := arg.(x86asm.Reg)
	if !ok {
		return false
	}
	return reg >= x86asm.ES && reg <= x86asm.GS
}

func isControlOrDebugRegister(arg x86asm.Arg) bool {
	reg, ok := arg.(x86asm.Reg)
	if !ok {
		return false
	}
	return (reg >= x86asm.CR0 && reg <= x86asm.TR7)
}

func specialRegName(arg x86asm.Arg) (string, bool) {
	reg, ok := arg.(x86asm.Reg)
	if !ok || reg < x86asm.CR0 || reg > x86asm.TR7 {
		return "", false
	}
	return strings.ToLower(reg.String()), true
}

// segmentMove lifts MOV to or from a segment register. The selector value is
// kept as a register or memory read; the segment base itself is not modeled.
func (l *lifter) segmentMove(ins instruction, arguments []x86asm.Arg) {
	segments := map[x86asm.Reg]string{
		x86asm.ES: "es", x86asm.CS: "cs", x86asm.SS: "ss",
		x86asm.DS: "ds", x86asm.FS: "fs", x86asm.GS: "gs",
	}
	effects := core.EffectReadRegister | core.EffectWriteRegister | core.EffectUnknown
	var operands []core.Operand
	for _, arg := range arguments {
		if reg, ok := arg.(x86asm.Reg); ok && reg >= x86asm.ES && reg <= x86asm.GS {
			operands = append(operands, registerOperand(segments[reg], 16))
			continue
		}
		if operand, ok := l.rawOperand(ins, arg); ok {
			operands = append(operands, operand)
		}
	}
	operands = append([]core.Operand{symbolOperand("x86.segment.move")}, operands...)
	l.emit(core.OpIntrinsic, operands, nil, nil, effects, ins.address)
}

// xtest lifts the transactional-memory probe. It reads the flags and publishes
// the zero flag, so the compare state downstream stays visible.
func (l *lifter) xtest(ins instruction) {
	flags := l.readRegister(ins.address, l.profile.Flags, l.profile.Bits)
	l.setFlags(ins, "xtest", flags)
}

// convertToInteger lifts the scalar float-to-int conversions. The source keeps
// its own width; only the destination register is written.
func (l *lifter) convertToInteger(ins instruction) {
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
	source, ok := l.readSource(ins, args[1], 0)
	if !ok {
		l.unsupported(ins)
		return
	}
	name := "x86." + x86OpName(ins.inst.Op)
	result := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand(name), l.value(source)}, bits, core.EffectNone)
	l.writePlace(ins, destination, result)
}
