// Package tms320c6x parses Texas Instruments TMS320C6x VLIW DSP execute
// packets into LowIR with authentic p-bit parallel read-before-write commit
// semantics, dual A/B register files, predicated execution, and SPLOOP/SPKERNEL
// hardware loops.
package tms320c6x

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/irbuild"
)

// Parser implements core.Parser, core.Disassembler, and core.BoundaryDiscoverer
// for 32-bit TI TMS320C6x little-endian binaries and firmware.
type Parser struct{}

var (
	_ core.Parser                    = Parser{}
	_ core.Disassembler              = Parser{}
	_ core.BoundaryDiscoverer        = Parser{}
	_ core.ContextBoundaryDiscoverer = Parser{}
)

func (Parser) Kind() core.Architecture { return core.ArchTMS320C6x }
func (Parser) Name() string            { return "tms320c6x" }
func (Parser) Available() bool         { return true }

// Facts describes the TI C6x EABI: A4, B4, A6, B6, A8, B8 arguments, A4 return
// value, B15 stack pointer, B3 return address, A10..A15 / B10..B14 callee-saved.
func (Parser) Facts() core.ArchFacts {
	return core.ArchFacts{
		Frame: core.FrameModel{
			StackPointer:  "B15",
			FramePointer:  "A15",
			ReturnAddress: "B3",
			CalleeSaved:   []string{"A10", "A11", "A12", "A13", "A14", "A15", "B10", "B11", "B12", "B13", "B14"},
			StackGrowth:   -1,
		},
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingPlain,
			Width:     32,
			Arguments: []string{"A4", "B4", "A6", "B6", "A8", "B8"},
			Return:    "A4",
		},
	}
}

func (Parser) Check(target core.Target) error {
	if target.Architecture != core.ArchTMS320C6x {
		return fmt.Errorf("wanted architecture %s, got %s", core.ArchTMS320C6x, target.Architecture)
	}
	if target.Bits != 0 && target.Bits != 32 {
		return fmt.Errorf("tms320c6x requires 32-bit addresses, got %d", target.Bits)
	}
	return nil
}

type slotKind int

const (
	slotInvalid slotKind = iota
	slotNop
	slotMVK
	slotMVKH
	slotMV
	slotALU
	slotALUI
	slotLoad
	slotStore
	slotBranchDisp
	slotBranchReg
	slotCallP
	slotSPLOOP
	slotSPKERNEL
)

type slotInsn struct {
	addr     uint64
	word     uint32
	parallel bool
	kind     slotKind
	mnemonic string
	text     string
	condReg  string
	condZero bool
	dst      string
	src1     string
	src2     string
	imm      int64
	target   uint64
	opcode   core.Opcode
	width    uint16
}

type execPacket struct {
	addr  uint64
	size  int
	raw   []byte
	slots []slotInsn
}

func sideReg(side int, r int) string {
	if side == 0 {
		return fmt.Sprintf("A%d", r&31)
	}
	return fmt.Sprintf("B%d", r&31)
}

func decodeCond(w uint32) (string, bool) {
	creg := (w >> 29) & 7
	z := ((w >> 28) & 1) != 0
	switch creg {
	case 0:
		return "", false
	case 1:
		return "B0", z
	case 2:
		return "B1", z
	case 3:
		return "B2", z
	case 4:
		return "A1", z
	case 5:
		return "A2", z
	case 6:
		return "A0", z
	default:
		return "", false
	}
}

func predPrefix(condReg string, condZero bool) string {
	if condReg == "" {
		return ""
	}
	if condZero {
		return fmt.Sprintf("[!%s] ", condReg)
	}
	return fmt.Sprintf("[%s] ", condReg)
}

func decodeWord(w uint32, pktAddr, addr uint64) slotInsn {
	creg, cz := decodeCond(w)
	side := int((w >> 1) & 1)
	pbit := (w & 1) != 0
	d := slotInsn{addr: addr, word: w, parallel: pbit, condReg: creg, condZero: cz}
	pfx := predPrefix(creg, cz)

	if (w & 0x0ffffffe) == 0 {
		d.kind, d.mnemonic, d.text = slotNop, "NOP", pfx+"NOP"
		return d
	}

	if (w & 0x0f80fffe) == 0x00003800 {
		cnt := int64((w >> 18) & 0x1f)
		d.kind, d.mnemonic, d.imm = slotSPLOOP, "SPLOOP", cnt
		d.text = fmt.Sprintf("%sSPLOOP %d", pfx, cnt)
		return d
	}
	if (w & 0x0ffffffe) == 0x00003820 {
		d.kind, d.mnemonic, d.text = slotSPKERNEL, "SPKERNEL", pfx+"SPKERNEL"
		return d
	}

	if ((w >> 2) & 0x1f) == 0x0a {
		dst := sideReg(side, int((w>>23)&0x1f))
		imm := irbuild.SignExtend(uint64((w>>7)&0xffff), 16)
		d.kind, d.mnemonic, d.dst, d.imm = slotMVK, "MVK", dst, imm
		d.text = fmt.Sprintf("%sMVK %d, %s", pfx, imm, dst)
		return d
	}

	if ((w >> 2) & 0x1f) == 0x1a {
		dst := sideReg(side, int((w>>23)&0x1f))
		imm := int64((w >> 7) & 0xffff)
		d.kind, d.mnemonic, d.dst, d.imm = slotMVKH, "MVKH", dst, imm
		d.text = fmt.Sprintf("%sMVKH 0x%x, %s", pfx, imm, dst)
		return d
	}

	if ((w >> 2) & 0x1f) == 0x04 {
		disp := irbuild.SignExtend(uint64((w>>7)&0x1fffff), 21) * 4
		d.target = uint64(int64(pktAddr) + disp)
		d.kind, d.mnemonic = slotBranchDisp, "B"
		d.text = fmt.Sprintf("%sB 0x%x", pfx, d.target)
		return d
	}

	if ((w >> 2) & 0x1f) == 0x05 {
		disp := irbuild.SignExtend(uint64((w>>7)&0x1fffff), 21) * 4
		d.target = uint64(int64(pktAddr) + disp)
		d.kind, d.mnemonic = slotCallP, "CALLP"
		d.text = fmt.Sprintf("%sCALLP 0x%x", pfx, d.target)
		return d
	}

	if ((w >> 2) & 0x7ff) == 0x0d8 {
		src2 := sideReg(side, int((w>>18)&0x1f))
		d.kind, d.mnemonic, d.src1 = slotBranchReg, "B", src2
		d.text = fmt.Sprintf("%sB %s", pfx, src2)
		return d
	}

	unitD := (w >> 2) & 0x1f
	if unitD == 0x19 || unitD == 0x1b {
		baseSide := int((w >> 7) & 1)
		base := sideReg(baseSide, int((w>>18)&0x1f))
		off := int64(((w >> 13) & 0x1f) * 4)
		reg := sideReg(side, int((w>>23)&0x1f))
		if unitD == 0x19 {
			d.kind, d.mnemonic, d.dst, d.src1, d.imm, d.width = slotLoad, "LDW", reg, base, off, 32
			d.text = fmt.Sprintf("%sLDW *+%s(%d), %s", pfx, base, off, reg)
		} else {
			d.kind, d.mnemonic, d.src1, d.src2, d.imm, d.width = slotStore, "STW", base, reg, off, 32
			d.text = fmt.Sprintf("%sSTW %s, *+%s(%d)", pfx, reg, base, off)
		}
		return d
	}

	dst := sideReg(side, int((w>>23)&0x1f))
	xbit := int((w >> 12) & 1)
	src2Side := side ^ xbit
	src2 := sideReg(src2Side, int((w>>18)&0x1f))
	src1 := sideReg(side, int((w>>13)&0x1f))
	scst5 := irbuild.SignExtend(uint64((w>>13)&0x1f), 5)

	if ((w >> 2) & 0x7) == 0x6 {
		op7 := (w >> 5) & 0x7f
		switch op7 {
		case 0x03:
			d.kind, d.mnemonic, d.opcode, d.dst, d.src1, d.src2 = slotALU, "ADD", core.OpAdd, dst, src1, src2
			d.text = fmt.Sprintf("%sADD %s, %s, %s", pfx, src1, src2, dst)
			return d
		case 0x02:
			if scst5 == 0 {
				d.kind, d.mnemonic, d.dst, d.src1 = slotMV, "MV", dst, src2
				d.text = fmt.Sprintf("%sMV %s, %s", pfx, src2, dst)
			} else {
				d.kind, d.mnemonic, d.opcode, d.dst, d.src1, d.imm = slotALUI, "ADD", core.OpAdd, dst, src2, scst5
				d.text = fmt.Sprintf("%sADD %d, %s, %s", pfx, scst5, src2, dst)
			}
			return d
		case 0x07:
			d.kind, d.mnemonic, d.opcode, d.dst, d.src1, d.src2 = slotALU, "SUB", core.OpSub, dst, src1, src2
			d.text = fmt.Sprintf("%sSUB %s, %s, %s", pfx, src1, src2, dst)
			return d
		case 0x7b:
			d.kind, d.mnemonic, d.opcode, d.dst, d.src1, d.src2 = slotALU, "AND", core.OpAnd, dst, src1, src2
			d.text = fmt.Sprintf("%sAND %s, %s, %s", pfx, src1, src2, dst)
			return d
		case 0x7f:
			d.kind, d.mnemonic, d.opcode, d.dst, d.src1, d.src2 = slotALU, "OR", core.OpOr, dst, src1, src2
			d.text = fmt.Sprintf("%sOR %s, %s, %s", pfx, src1, src2, dst)
			return d
		case 0x6f:
			d.kind, d.mnemonic, d.opcode, d.dst, d.src1, d.src2 = slotALU, "XOR", core.OpXor, dst, src1, src2
			d.text = fmt.Sprintf("%sXOR %s, %s, %s", pfx, src1, src2, dst)
			return d
		}
	}

	if ((w>>2)&0x1f) == 0x10 && ((w>>7)&0x1f) == 0x08 {
		d.kind, d.mnemonic, d.opcode, d.dst, d.src1, d.src2 = slotALU, "MPY32", core.OpMul, dst, src1, src2
		d.text = fmt.Sprintf("%sMPY32 %s, %s, %s", pfx, src1, src2, dst)
		return d
	}

	// .D unit ADD (add.D1/D2): bits [6:2] == 0x00, bits [11:7] == 0x10 or 0x18.
	if ((w>>2)&0x1f) == 0x00 && (((w>>7)&0x1f) == 0x10 || ((w>>7)&0x1f) == 0x18) {
		unit := fmt.Sprintf(".D%d", side+1)
		d.kind, d.mnemonic, d.opcode, d.dst, d.src1, d.src2 = slotALU, "ADD"+unit, core.OpAdd, dst, src2, src1
		d.text = fmt.Sprintf("%sADD%s %s, %s, %s", pfx, unit, dst, src2, src1)
		return d
	}

	// .D unit loads/stores (ldbu/ldhu/ldw/lddw/ldndw/stb/sth/stw) across D1T1/D1T2/D2T1/D2T2.
	if op5 := (w >> 2) & 0x1f; op5 == 0x00 || op5 == 0x01 || op5 == 0x02 {
		baseSide := int((w >> 7) & 1)
		base := sideReg(baseSide, int((w>>18)&0x1f))
		reg := sideReg(side, int((w>>23)&0x1f))
		off := int64((w >> 13) & 0x1f)
		mn := "LDBU"
		width := uint16(8)
		switch op5 {
		case 0x00:
			mn, width = "LDBU", 8
		case 0x01:
			mn, width = "LDDW", 64
		case 0x02:
			mn, width = "LDNDW", 64
		}
		if width > 32 {
			width = 32
		}
		d.kind, d.mnemonic, d.dst, d.src1, d.imm, d.width = slotLoad, mn, reg, base, off, width
		d.text = fmt.Sprintf("%s%s *+%s[%d], %s", pfx, mn, base, off, reg)
		return d
	}

	// .L unit CMPEQ (cmpeq.L1/L2/L1X/L2X).
	if ((w>>2)&0x7) == 0x06 && ((w>>5)&0x3f) == 0x2a {
		unit := fmt.Sprintf(".L%d", side+1)
		if xbit != 0 {
			unit += "X"
		}
		d.kind, d.mnemonic, d.dst, d.src1, d.src2 = slotALU, "CMPEQ"+unit, dst, src1, src2
		d.opcode = core.OpEqual
		d.text = fmt.Sprintf("%sCMPEQ%s %s, %s, %s", pfx, unit, src1, src2, dst)
		return d
	}

	d.kind, d.mnemonic, d.text = slotInvalid, "unknown", fmt.Sprintf(".word 0x%08x", w)
	return d
}

func decodePackets(ctx context.Context, request core.ParseRequest, b *irbuild.Builder) ([]execPacket, error) {
	buf, err := irbuild.ReadAll(request.Reader)
	if err != nil {
		return nil, fmt.Errorf("tms320c6x: %w", err)
	}
	if len(buf) == 0 {
		return nil, nil
	}
	var pkts []execPacket
	for off := 0; off < len(buf); {
		if ctx != nil && (len(pkts)&255) == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		pktAddr := request.Address + uint64(off)
		var slots []slotInsn
		terminated := false
		for len(slots) < 8 && off+len(slots)*4+4 <= len(buf) {
			var w uint32
			if request.Target.ByteOrder == core.BigEndian {
				w = binary.BigEndian.Uint32(buf[off+len(slots)*4 : off+len(slots)*4+4])
			} else {
				w = binary.LittleEndian.Uint32(buf[off+len(slots)*4 : off+len(slots)*4+4])
			}
			s := decodeWord(w, pktAddr, pktAddr+uint64(len(slots)*4))
			if s.kind == slotInvalid {
				b.Diag("c6x-unsupported-opcode", fmt.Sprintf("unsupported tms320c6x word at 0x%x: %s", s.addr, s.text))
			}
			slots = append(slots, s)
			if !s.parallel {
				terminated = true
				break
			}
		}
		if len(slots) == 0 {
			b.Diag("c6x-decode-error", fmt.Sprintf("truncated tms320c6x word at 0x%x", pktAddr))
			break
		}
		if !terminated {
			b.Diag("c6x-packet-unterminated", fmt.Sprintf("tms320c6x execute packet at 0x%x exceeded 8 slots or reached EOF with p=1", pktAddr))
		}
		pktSize := len(slots) * 4
		pkts = append(pkts, execPacket{
			addr:  pktAddr,
			size:  pktSize,
			raw:   append([]byte(nil), buf[off:off+pktSize]...),
			slots: slots,
		})
		off += pktSize
	}
	return pkts, nil
}

func (Parser) Disassemble(ctx context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	b := irbuild.New("tms320c6x", 32)
	pkts, err := decodePackets(ctx, request, b)
	if err != nil {
		return nil, err
	}
	lines := make([]core.DisassemblyLine, 0, len(pkts))
	for _, p := range pkts {
		parts := make([]string, 0, len(p.slots))
		for _, s := range p.slots {
			parts = append(parts, s.text)
		}
		lines = append(lines, core.DisassemblyLine{
			Address: p.addr,
			Size:    uint32(p.size),
			Bytes:   p.raw,
			Text:    strings.Join(parts, " || "),
		})
	}
	return irbuild.FormatDisassembly(lines, b.FinishDiags()), nil
}

func (Parser) Parse(ctx context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	b := irbuild.New("tms320c6x", 32)
	pkts, err := decodePackets(ctx, request, b)
	if err != nil {
		return nil, err
	}
	if len(pkts) == 0 {
		return nil, fmt.Errorf("tms320c6x: no execute packets decoded at 0x%x", request.Address)
	}

	addrs := make([]uint64, len(pkts))
	targets := make([][]uint64, len(pkts))
	terms := make([]bool, len(pkts))
	spkernelTarget := make(map[uint64]uint64)
	var activeSPLOOPStart uint64

	for i, p := range pkts {
		addrs[i] = p.addr
		next := p.addr + uint64(p.size)
		for _, s := range p.slots {
			switch s.kind {
			case slotSPLOOP:
				activeSPLOOPStart = next
				targets[i] = append(targets[i], next)
			case slotSPKERNEL:
				if activeSPLOOPStart != 0 {
					spkernelTarget[p.addr] = activeSPLOOPStart
					targets[i] = append(targets[i], activeSPLOOPStart)
				}
				terms[i] = true
			case slotBranchDisp:
				targets[i] = append(targets[i], s.target)
				terms[i] = true
			case slotBranchReg:
				terms[i] = true
			}
		}
	}
	spans, blockIDs := irbuild.PartitionBlocks(addrs, targets, terms)

	type pendingWrite struct {
		reg string
		val core.Value
	}

	facts := (Parser{}).Facts()
	fn := core.Function{
		ID:                  1,
		Address:             pkts[0].addr,
		Size:                uint64(request.Reader.Size()),
		MachineInstructions: len(pkts),
		Blocks:              make([]core.Block, 0, len(spans)),
	}

	for bi, sp := range spans {
		for idx := sp.First; idx < sp.Last; idx++ {
			pkt := pkts[idx]
			nextAddr := pkt.addr + uint64(pkt.size)

			// TRUE VLIW EXECUTE PACKET COMMIT:
			// Phase 1: Evaluate all slots using pre-packet A/B register values
			// (predicated `[reg]` / `[!reg]` lowered via OpSelect against old dst).
			var commits []pendingWrite
			var stores []slotInsn
			var ctrl []slotInsn
			hasSPKernel := false

			applyPred := func(s slotInsn, computed core.Value) core.Value {
				if s.condReg == "" {
					return computed
				}
				cc := irbuild.CmpNE
				if s.condZero {
					cc = irbuild.CmpEQ
				}
				cond := b.Compare(cc, b.ReadReg(s.condReg, 32), b.Const(0, 32))
				return b.Select(cond, computed, b.ReadReg(s.dst, 32))
			}

			for _, s := range pkt.slots {
				b.SetLoc(s.addr, 4, pkt.raw)
				switch s.kind {
				case slotNop, slotInvalid:
				case slotMVK:
					v := b.ConstInt(s.imm)
					commits = append(commits, pendingWrite{reg: s.dst, val: applyPred(s, v)})
				case slotMVKH:
					lo := b.Bin(core.OpAnd, b.ReadReg(s.dst, 32), b.ConstInt(0xffff))
					hi := b.ConstInt((s.imm & 0xffff) << 16)
					v := b.Bin(core.OpOr, lo, hi)
					commits = append(commits, pendingWrite{reg: s.dst, val: applyPred(s, v)})
				case slotMV:
					v := b.ReadReg(s.src1, 32)
					commits = append(commits, pendingWrite{reg: s.dst, val: applyPred(s, v)})
				case slotALU:
					var v core.Value
					if s.opcode == core.OpEqual {
						v = b.ZExt(b.Compare(irbuild.CmpEQ, b.ReadReg(s.src1, 32), b.ReadReg(s.src2, 32)), 32)
					} else {
						v = b.Bin(s.opcode, b.ReadReg(s.src1, 32), b.ReadReg(s.src2, 32))
					}
					commits = append(commits, pendingWrite{reg: s.dst, val: applyPred(s, v)})
				case slotALUI:
					v := b.Bin(s.opcode, b.ReadReg(s.src1, 32), b.ConstInt(s.imm))
					commits = append(commits, pendingWrite{reg: s.dst, val: applyPred(s, v)})
				case slotLoad:
					ea := b.Bin(core.OpAdd, b.ReadReg(s.src1, 32), b.ConstInt(s.imm))
					v := b.LoadExt(ea, s.width, 32, false)
					commits = append(commits, pendingWrite{reg: s.dst, val: applyPred(s, v)})
				case slotStore:
					stores = append(stores, s)
				case slotSPLOOP:
					if s.imm > 0 {
						commits = append(commits, pendingWrite{reg: "ILC", val: b.ConstInt(s.imm)})
					}
				case slotSPKERNEL:
					hasSPKernel = true
				case slotBranchDisp, slotBranchReg, slotCallP:
					ctrl = append(ctrl, s)
				}
			}

			// Snapshot branch predicates before commits overwrite registers.
			brConds := make([]core.Value, len(ctrl))
			for ci, s := range ctrl {
				if s.condReg != "" {
					b.SetLoc(s.addr, 4, pkt.raw)
					cc := irbuild.CmpNE
					if s.condZero {
						cc = irbuild.CmpEQ
					}
					brConds[ci] = b.Compare(cc, b.ReadReg(s.condReg, 32), b.Const(0, 32))
				}
			}

			// Phase 2: Execute memory stores using pre-packet register state.
			for _, s := range stores {
				b.SetLoc(s.addr, 4, pkt.raw)
				ea := b.Bin(core.OpAdd, b.ReadReg(s.src1, 32), b.ConstInt(s.imm))
				b.Store(ea, b.ReadReg(s.src2, 32), s.width)
			}

			// Phase 3: Commit all parallel A/B register writes simultaneously.
			b.SetLoc(pkt.addr, uint32(pkt.size), pkt.raw)
			for _, w := range commits {
				b.WriteReg(w.reg, w.val)
			}

			// Phase 4: Execute packet control flow & SPKERNEL hardware loop decrement/branch.
			for ci, s := range ctrl {
				b.SetLoc(s.addr, 4, pkt.raw)
				switch s.kind {
				case slotCallP:
					if rel, ok := irbuild.RelocAt(request.Relocations, s.addr, 4); ok && rel.Symbol != "" {
						b.CallSym(rel.Symbol)
					} else {
						b.CallAddr(s.target)
					}
				case slotBranchReg:
					if s.src1 == "B3" && s.condReg == "" {
						b.Return("A4")
					} else {
						b.Trap("c6x.indirect-branch")
					}
				case slotBranchDisp:
					trueID, hasTrue := blockIDs[s.target]
					falseID, hasFalse := blockIDs[nextAddr]
					if s.condReg == "" {
						if hasTrue {
							b.Jump(trueID)
						} else {
							b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", s.target))
							b.Trap("c6x.bad-branch")
						}
					} else if hasTrue && hasFalse {
						b.Branch(brConds[ci], trueID, falseID)
					} else if hasFalse {
						b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", s.target))
						b.Jump(falseID)
					} else {
						b.Trap("c6x.bad-branch")
					}
				}
			}

			if !b.EndedWithControl() && hasSPKernel {
				b.SetLoc(pkt.addr, uint32(pkt.size), pkt.raw)
				curILC := b.ReadReg("ILC", 32)
				newILC := b.Bin(core.OpSub, curILC, b.Const(1, 32))
				b.WriteReg("ILC", newILC)
				cond := b.Compare(irbuild.CmpNE, newILC, b.Const(0, 32))
				loopTarget := spkernelTarget[pkt.addr]
				trueID, hasTrue := blockIDs[loopTarget]
				falseID, hasFalse := blockIDs[nextAddr]
				if hasTrue && hasFalse {
					b.Branch(cond, trueID, falseID)
				} else if hasFalse {
					b.Jump(falseID)
				} else {
					b.Trap("c6x.bad-spkernel")
				}
			}

			if b.EndedWithControl() {
				break
			}
		}
		lastPkt := pkts[sp.Last-1]
		endAddr := lastPkt.addr + uint64(lastPkt.size)
		var nextID core.BlockID
		hasNext := bi+1 < len(spans)
		if hasNext {
			nextID = spans[bi+1].ID
		}
		fn.Blocks = append(fn.Blocks, b.FlushBlock(sp.ID, sp.Start, nextID, hasNext, endAddr))
	}

	res := &core.ParseResult{
		IR: &core.LowIR{
			Target:    request.Target,
			Frame:     facts.Frame,
			Registers: facts.Registers,
			Functions: []core.Function{fn},
		},
		Diagnostics: b.FinishDiags(),
	}
	if request.WithAssembly {
		if dis, derr := (Parser{}).Disassemble(ctx, request); derr == nil && dis != nil {
			res.Assembly = dis.Text
		}
	}
	return res, nil
}

func (Parser) DiscoverBoundaries(reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	return irbuild.DiscoverBoundaries(reader, hints, image, func(ctx context.Context, reg core.Region, data []byte) ([]uint64, []uint64) {
		var calls []uint64
		for off := 0; off+4 <= len(data); {
			if ctx != nil && (off&4095) == 0 && ctx.Err() != nil {
				return calls, nil
			}
			pktAddr := reg.Address + uint64(off)
			nSlots := 0
			for nSlots < 8 && off+nSlots*4+4 <= len(data) {
				w := binary.LittleEndian.Uint32(data[off+nSlots*4 : off+nSlots*4+4])
				s := decodeWord(w, pktAddr, pktAddr+uint64(nSlots*4))
				if s.kind == slotCallP {
					calls = append(calls, s.target)
				}
				nSlots++
				if !s.parallel {
					break
				}
			}
			if nSlots == 0 {
				break
			}
			off += nSlots * 4
		}
		return calls, nil
	})
}

func (p Parser) DiscoverBoundariesWithContext(ctx context.Context, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	hints.Context = ctx
	return p.DiscoverBoundaries(reader, hints, image)
}
