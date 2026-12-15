// Package hexagon parses Qualcomm Hexagon (QDSP6) 32-bit VLIW instruction
// packets into LowIR with authentic parallel read-before-write commit
// semantics, .new predicate/store forwarding, and hardware loop0/endloop0 lowering.
package hexagon

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/irbuild"
)

// Parser implements core.Parser, core.Disassembler, and core.BoundaryDiscoverer
// for 32-bit Qualcomm Hexagon QDSP6 little-endian binaries and firmware.
type Parser struct{}

var (
	_ core.Parser                    = Parser{}
	_ core.Disassembler              = Parser{}
	_ core.BoundaryDiscoverer        = Parser{}
	_ core.ContextBoundaryDiscoverer = Parser{}
)

func (Parser) Kind() core.Architecture { return core.ArchHexagon }
func (Parser) Name() string            { return "hexagon" }
func (Parser) Available() bool         { return true }

// Facts describes the Hexagon EABI: r0..r5 arguments, r0 return value,
// r29 stack pointer, r30 frame pointer, r31 link register, r16..r27 callee-saved.
func (Parser) Facts() core.ArchFacts {
	return core.ArchFacts{
		Frame: core.FrameModel{
			StackPointer:  "r29",
			FramePointer:  "r30",
			ReturnAddress: "r31",
			CalleeSaved:   []string{"r16", "r17", "r18", "r19", "r20", "r21", "r22", "r23", "r24", "r25", "r26", "r27"},
			StackGrowth:   -1,
		},
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingPlain,
			Width:     32,
			Arguments: []string{"r0", "r1", "r2", "r3", "r4", "r5"},
			Return:    "r0",
		},
	}
}

func (Parser) Check(target core.Target) error {
	if target.Architecture != core.ArchHexagon {
		return fmt.Errorf("wanted architecture %s, got %s", core.ArchHexagon, target.Architecture)
	}
	if target.Bits != 0 && target.Bits != 32 {
		return fmt.Errorf("hexagon requires 32-bit addresses, got %d", target.Bits)
	}
	return nil
}

type slotKind int

const (
	slotInvalid slotKind = iota
	slotNop
	slotTfr
	slotALU
	slotALUI
	slotMovI
	slotCmp
	slotLoad
	slotStore
	slotLoop0
	slotJump
	slotJumpCond
	slotCall
	slotJumpr
)

type slotInsn struct {
	addr     uint64
	word     uint32
	kind     slotKind
	mnemonic string
	text     string
	rd       int
	rs       int
	rt       int
	pd       int
	pu       int
	pSense   bool
	pNew     bool
	imm      int64
	target   uint64
	opcode   core.Opcode
	cond     irbuild.CompareKind
	width    uint16
}

type packet struct {
	addr     uint64
	size     int
	raw      []byte
	slots    []slotInsn
	endloop0 bool
	endloop1 bool
}

func rName(r int) string { return fmt.Sprintf("r%d", r&31) }
func pName(p int) string { return fmt.Sprintf("p%d", p&3) }

func decodeSlot(w uint32, pktAddr, addr uint64) slotInsn {
	iclass := (w >> 28) & 0xf
	d := slotInsn{addr: addr, word: w, pu: -1}

	if w == 0x7f000000 || (w&0xffff3fff) == 0x7f000000 {
		d.kind, d.mnemonic, d.text = slotNop, "nop", "nop"
		return d
	}

	switch iclass {
	case 0x7:
		sub := (w >> 24) & 0xf
		switch sub {
		case 0x8: // Rd = #s16
			rd := int(w & 0x1f)
			imm16 := irbuild.SignExtend(uint64(((w>>5)&0x1ff)|(((w>>16)&0x7f)<<9)), 16)
			d.kind, d.mnemonic, d.rd, d.imm = slotMovI, "const", rd, imm16
			d.text = fmt.Sprintf("%s = #%d", rName(rd), imm16)
			return d
		case 0x0: // Rd = Rs
			rd := int(w & 0x1f)
			rs := int((w >> 16) & 0x1f)
			d.kind, d.mnemonic, d.rd, d.rs = slotTfr, "tfr", rd, rs
			d.text = fmt.Sprintf("%s = %s", rName(rd), rName(rs))
			return d
		}
	case 0xb: // Rd = add(Rs, #s16)
		rd := int(w & 0x1f)
		rs := int((w >> 16) & 0x1f)
		imm := irbuild.SignExtend(uint64(((w>>5)&0x1ff)|(((w>>21)&0x7f)<<9)), 16)
		d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = slotALUI, "add", core.OpAdd, rd, rs, imm
		d.text = fmt.Sprintf("%s = add(%s, #%d)", rName(rd), rName(rs), imm)
		return d
	case 0xf: // A-type 3-reg ALU & cmp
		op := (w >> 24) & 0xf
		min := (w >> 21) & 0x7
		rs := int((w >> 16) & 0x1f)
		rt := int((w >> 8) & 0x1f)
		rd := int(w & 0x1f)
		switch {
		case op == 0x3 && min == 0x0:
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = slotALU, "add", core.OpAdd, rd, rs, rt
			d.text = fmt.Sprintf("%s = add(%s, %s)", rName(rd), rName(rs), rName(rt))
			return d
		case op == 0x3 && min == 0x1:
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = slotALU, "sub", core.OpSub, rd, rs, rt
			d.text = fmt.Sprintf("%s = sub(%s, %s)", rName(rd), rName(rs), rName(rt))
			return d
		case op == 0x1 && min == 0x0:
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = slotALU, "and", core.OpAnd, rd, rs, rt
			d.text = fmt.Sprintf("%s = and(%s, %s)", rName(rd), rName(rs), rName(rt))
			return d
		case op == 0x1 && min == 0x1:
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = slotALU, "or", core.OpOr, rd, rs, rt
			d.text = fmt.Sprintf("%s = or(%s, %s)", rName(rd), rName(rs), rName(rt))
			return d
		case op == 0x1 && min == 0x3:
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = slotALU, "xor", core.OpXor, rd, rs, rt
			d.text = fmt.Sprintf("%s = xor(%s, %s)", rName(rd), rName(rs), rName(rt))
			return d
		case op == 0x2:
			pd := rd & 3
			switch min {
			case 0x0:
				d.kind, d.mnemonic, d.cond, d.pd, d.rs, d.rt = slotCmp, "cmp.eq", irbuild.CmpEQ, pd, rs, rt
				d.text = fmt.Sprintf("%s = cmp.eq(%s, %s)", pName(pd), rName(rs), rName(rt))
				return d
			case 0x2:
				d.kind, d.mnemonic, d.cond, d.pd, d.rs, d.rt = slotCmp, "cmp.gt", irbuild.CmpSGT, pd, rs, rt
				d.text = fmt.Sprintf("%s = cmp.gt(%s, %s)", pName(pd), rName(rs), rName(rt))
				return d
			case 0x3:
				d.kind, d.mnemonic, d.cond, d.pd, d.rs, d.rt = slotCmp, "cmp.gtu", irbuild.CmpUGT, pd, rs, rt
				d.text = fmt.Sprintf("%s = cmp.gtu(%s, %s)", pName(pd), rName(rs), rName(rt))
				return d
			}
		}
	case 0xe: // Rd = mpyi(Rs, Rt)
		if ((w >> 24) & 0xf) == 0xd {
			rs := int((w >> 16) & 0x1f)
			rt := int((w >> 8) & 0x1f)
			rd := int(w & 0x1f)
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = slotALU, "mpyi", core.OpMul, rd, rs, rt
			d.text = fmt.Sprintf("%s = mpyi(%s, %s)", rName(rd), rName(rs), rName(rt))
			return d
		}
	case 0x9: // Rd = memw(Rs + #u11:2)
		if ((w >> 21) & 0x7f) == 0x4c {
			rs := int((w >> 16) & 0x1f)
			rd := int(w & 0x1f)
			imm := int64(((w >> 5) & 0x1ff) * 4)
			d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width = slotLoad, "memw", rd, rs, imm, 32
			d.text = fmt.Sprintf("%s = memw(%s + #%d)", rName(rd), rName(rs), imm)
			return d
		}
	case 0xa: // memw(Rs + #u11:2) = Rt[.new]
		if ((w >> 22) & 0x3f) == 0x26 {
			rs := int((w >> 16) & 0x1f)
			rt := int((w >> 8) & 0x1f)
			imm := int64((w & 0x3f) * 4)
			d.pNew = ((w >> 21) & 1) != 0
			d.kind, d.mnemonic, d.rs, d.rt, d.imm, d.width = slotStore, "memw", rs, rt, imm, 32
			suffix := ""
			if d.pNew {
				suffix = ".new"
			}
			d.text = fmt.Sprintf("memw(%s + #%d) = %s%s", rName(rs), imm, rName(rt), suffix)
			return d
		}
	case 0x6: // loop0(start, Rs|#u8)
		sub := (w >> 24) & 0xf
		if sub == 0x0 || sub == 0x9 {
			off := irbuild.SignExtend(uint64(((w>>3)&0x7f)<<2), 9)
			d.target = uint64(int64(pktAddr) + off)
			d.kind, d.mnemonic = slotLoop0, "loop0"
			if sub == 0x0 {
				d.rs = int((w >> 16) & 0x1f)
				d.text = fmt.Sprintf("loop0(0x%x, %s)", d.target, rName(d.rs))
			} else {
				d.rs = -1
				d.imm = int64((w >> 16) & 0xff)
				d.text = fmt.Sprintf("loop0(0x%x, #%d)", d.target, d.imm)
			}
			return d
		}
	case 0x5:
		sub := (w >> 24) & 0xf
		switch sub {
		case 0x8:
			off := irbuild.SignExtend(uint64(((w>>16)&0x1ff)<<13|(w&0x1fff)), 22) << 2
			d.target = uint64(int64(pktAddr) + off)
			d.kind, d.mnemonic = slotJump, "jump"
			d.text = fmt.Sprintf("jump 0x%x", d.target)
			return d
		case 0xa:
			off := irbuild.SignExtend(uint64(((w>>16)&0x1ff)<<13|(w&0x1fff)), 22) << 2
			d.target = uint64(int64(pktAddr) + off)
			d.kind, d.mnemonic = slotCall, "call"
			d.text = fmt.Sprintf("call 0x%x", d.target)
			return d
		case 0xc:
			pu := int((w >> 8) & 3)
			neg := ((w >> 21) & 1) != 0
			isNew := ((w >> 11) & 1) != 0
			off := irbuild.SignExtend(uint64(((w>>16)&0x1f)<<8|(w&0xff)), 13) << 2
			d.target = uint64(int64(pktAddr) + off)
			d.kind, d.mnemonic, d.pu, d.pSense, d.pNew = slotJumpCond, "jump", pu, !neg, isNew
			bang, ns := "", ""
			if neg {
				bang = "!"
			}
			if isNew {
				ns = ".new"
			}
			d.text = fmt.Sprintf("if (%s%s%s) jump 0x%x", bang, pName(pu), ns, d.target)
			return d
		case 0x2:
			rs := int((w >> 16) & 0x1f)
			d.kind, d.mnemonic, d.rs = slotJumpr, "jumpr", rs
			d.text = fmt.Sprintf("jumpr %s", rName(rs))
			return d
		}
	}

	d.kind, d.mnemonic, d.text = slotInvalid, "unknown", fmt.Sprintf(".word 0x%08x", w)
	return d
}

func decodePackets(ctx context.Context, request core.ParseRequest, b *irbuild.Builder) ([]packet, error) {
	buf, err := irbuild.ReadAll(request.Reader)
	if err != nil {
		return nil, fmt.Errorf("hexagon: %w", err)
	}
	if len(buf) == 0 {
		return nil, nil
	}
	var pkts []packet
	for off := 0; off < len(buf); {
		if ctx != nil && (len(pkts)&255) == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		pktAddr := request.Address + uint64(off)
		var words []uint32
		endloop0, endloop1 := false, false
		terminated := false
		for len(words) < 4 && off+len(words)*4+4 <= len(buf) {
			w := binary.LittleEndian.Uint32(buf[off+len(words)*4 : off+len(words)*4+4])
			pp := (w >> 14) & 3
			idx := len(words)
			words = append(words, w)
			if pp == 3 {
				terminated = true
				break
			}
			if idx == 0 && pp == 2 {
				endloop0 = true
			} else if idx == 1 && pp == 2 {
				endloop1 = true
			}
		}
		if len(words) == 0 {
			b.Diag("hexagon-decode-error", fmt.Sprintf("truncated hexagon word at 0x%x", pktAddr))
			break
		}
		if !terminated {
			b.Diag("hexagon-packet-unterminated", fmt.Sprintf("hexagon packet at 0x%x exceeded 4 words or reached EOF without pp=11", pktAddr))
		}
		pktSize := len(words) * 4
		slots := make([]slotInsn, 0, len(words))
		for i, w := range words {
			s := decodeSlot(w, pktAddr, pktAddr+uint64(i*4))
			if s.kind == slotInvalid {
				b.Diag("hexagon-unsupported-opcode", fmt.Sprintf("unsupported hexagon word at 0x%x: %s", s.addr, s.text))
			}
			slots = append(slots, s)
		}
		pkts = append(pkts, packet{
			addr:     pktAddr,
			size:     pktSize,
			raw:      append([]byte(nil), buf[off:off+pktSize]...),
			slots:    slots,
			endloop0: endloop0,
			endloop1: endloop1,
		})
		off += pktSize
	}
	return pkts, nil
}

func (Parser) Disassemble(ctx context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	b := irbuild.New("hexagon", 32)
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
		text := "{ " + strings.Join(parts, "; ") + " }"
		if p.endloop0 {
			text += ":endloop0"
		}
		if p.endloop1 {
			text += ":endloop1"
		}
		lines = append(lines, core.DisassemblyLine{
			Address: p.addr,
			Size:    uint32(p.size),
			Bytes:   p.raw,
			Text:    text,
		})
	}
	return irbuild.FormatDisassembly(lines, b.FinishDiags()), nil
}

func (Parser) Parse(ctx context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	b := irbuild.New("hexagon", 32)
	pkts, err := decodePackets(ctx, request, b)
	if err != nil {
		return nil, err
	}
	if len(pkts) == 0 {
		return nil, fmt.Errorf("hexagon: no packets decoded at 0x%x", request.Address)
	}

	addrs := make([]uint64, len(pkts))
	targets := make([][]uint64, len(pkts))
	terms := make([]bool, len(pkts))
	loop0TargetByPkt := make(map[uint64]uint64)
	var lastLoop0Start uint64

	for i, p := range pkts {
		addrs[i] = p.addr
		for _, s := range p.slots {
			switch s.kind {
			case slotLoop0:
				lastLoop0Start = s.target
				targets[i] = append(targets[i], s.target)
			case slotJump, slotJumpCond:
				targets[i] = append(targets[i], s.target)
				terms[i] = true
			case slotJumpr:
				terms[i] = true
			}
		}
		if p.endloop0 {
			if lastLoop0Start != 0 {
				loop0TargetByPkt[p.addr] = lastLoop0Start
				targets[i] = append(targets[i], lastLoop0Start)
			}
			terms[i] = true
		}
	}
	spans, blockIDs := irbuild.PartitionBlocks(addrs, targets, terms)

	type pendingCommit struct {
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

			// TRUE VLIW PARALLEL COMMIT:
			// Phase 1: Evaluate all non-control slot expressions reading pre-packet
			// register state into fresh LowIR SSA values.
			var commits []pendingCommit
			newRegVal := make(map[int]core.Value)
			newPredVal := make(map[int]core.Value)
			var stores []slotInsn
			var ctrlSlots []slotInsn

			for _, s := range pkt.slots {
				b.SetLoc(s.addr, 4, pkt.raw)
				switch s.kind {
				case slotNop, slotInvalid:
				case slotMovI:
					v := b.ConstInt(s.imm)
					commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
					newRegVal[s.rd] = v
				case slotTfr:
					v := b.ReadReg(rName(s.rs), 32)
					commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
					newRegVal[s.rd] = v
				case slotALU:
					v := b.Bin(s.opcode, b.ReadReg(rName(s.rs), 32), b.ReadReg(rName(s.rt), 32))
					commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
					newRegVal[s.rd] = v
				case slotALUI:
					v := b.Bin(s.opcode, b.ReadReg(rName(s.rs), 32), b.ConstInt(s.imm))
					commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
					newRegVal[s.rd] = v
				case slotCmp:
					c := b.Compare(s.cond, b.ReadReg(rName(s.rs), 32), b.ReadReg(rName(s.rt), 32))
					v := b.ZExt(c, 32)
					commits = append(commits, pendingCommit{reg: pName(s.pd), val: v})
					newPredVal[s.pd] = v
				case slotLoad:
					ea := b.Bin(core.OpAdd, b.ReadReg(rName(s.rs), 32), b.ConstInt(s.imm))
					v := b.Load(ea, s.width)
					commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
					newRegVal[s.rd] = v
				case slotStore:
					stores = append(stores, s)
				case slotLoop0:
					var cnt core.Value
					if s.rs >= 0 {
						cnt = b.ReadReg(rName(s.rs), 32)
					} else {
						cnt = b.ConstInt(s.imm)
					}
					commits = append(commits, pendingCommit{reg: "lc0", val: cnt})
				case slotJump, slotJumpCond, slotCall, slotJumpr:
					ctrlSlots = append(ctrlSlots, s)
				}
			}

			// Phase 2: Execute memory stores (supporting .new register forwarding from Phase 1).
			for _, s := range stores {
				b.SetLoc(s.addr, 4, pkt.raw)
				ea := b.Bin(core.OpAdd, b.ReadReg(rName(s.rs), 32), b.ConstInt(s.imm))
				var val core.Value
				if s.pNew {
					if fwd, ok := newRegVal[s.rt]; ok {
						val = fwd
					} else {
						val = b.ReadReg(rName(s.rt), 32)
					}
				} else {
					val = b.ReadReg(rName(s.rt), 32)
				}
				b.Store(ea, val, s.width)
			}

			// Snapshot pre-commit condition for conditional jumps (forwarding .new predicates).
			condVals := make([]core.Value, len(ctrlSlots))
			for ci, s := range ctrlSlots {
				if s.kind == slotJumpCond {
					b.SetLoc(s.addr, 4, pkt.raw)
					var pSrc core.Value
					if s.pNew {
						if fwd, ok := newPredVal[s.pu]; ok {
							pSrc = fwd
						} else {
							pSrc = b.ReadReg(pName(s.pu), 32)
						}
					} else {
						pSrc = b.ReadReg(pName(s.pu), 32)
					}
					cc := irbuild.CmpNE
					if !s.pSense {
						cc = irbuild.CmpEQ
					}
					condVals[ci] = b.Compare(cc, pSrc, b.Const(0, 32))
				}
			}

			// Phase 3: Commit all parallel register & predicate writes simultaneously.
			b.SetLoc(pkt.addr, uint32(pkt.size), pkt.raw)
			for _, c := range commits {
				b.WriteReg(c.reg, c.val)
			}

			// Phase 4: Execute packet control flow (calls, jumps, returns, or endloop0).
			for ci, s := range ctrlSlots {
				b.SetLoc(s.addr, 4, pkt.raw)
				switch s.kind {
				case slotCall:
					if rel, ok := irbuild.RelocAt(request.Relocations, s.addr, 4); ok && rel.Symbol != "" {
						b.CallSym(rel.Symbol)
					} else {
						b.CallAddr(s.target)
					}
				case slotJumpr:
					if s.rs == 31 {
						b.Return("r0")
					} else {
						b.Trap("hexagon.indirect-jump")
					}
				case slotJump:
					if dstBID, ok := blockIDs[s.target]; ok {
						b.Jump(dstBID)
					} else {
						b.Diag("branch-target-outside-region", fmt.Sprintf("jump target 0x%x outside region", s.target))
						b.Trap("hexagon.bad-jump")
					}
				case slotJumpCond:
					trueID, hasTrue := blockIDs[s.target]
					falseID, hasFalse := blockIDs[nextAddr]
					if hasTrue && hasFalse {
						b.Branch(condVals[ci], trueID, falseID)
					} else if hasFalse {
						b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", s.target))
						b.Jump(falseID)
					} else {
						b.Trap("hexagon.bad-branch")
					}
				}
			}

			if !b.EndedWithControl() && pkt.endloop0 {
				b.SetLoc(pkt.addr, uint32(pkt.size), pkt.raw)
				curLC := b.ReadReg("lc0", 32)
				newLC := b.Bin(core.OpSub, curLC, b.Const(1, 32))
				b.WriteReg("lc0", newLC)
				cond := b.Compare(irbuild.CmpNE, newLC, b.Const(0, 32))
				loopTarget := loop0TargetByPkt[pkt.addr]
				trueID, hasTrue := blockIDs[loopTarget]
				falseID, hasFalse := blockIDs[nextAddr]
				if hasTrue && hasFalse {
					b.Branch(cond, trueID, falseID)
				} else if hasFalse {
					b.Jump(falseID)
				} else {
					b.Trap("hexagon.bad-endloop0")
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
			nWords := 0
			for nWords < 4 && off+nWords*4+4 <= len(data) {
				w := binary.LittleEndian.Uint32(data[off+nWords*4 : off+nWords*4+4])
				s := decodeSlot(w, pktAddr, pktAddr+uint64(nWords*4))
				if s.kind == slotCall {
					calls = append(calls, s.target)
				}
				nWords++
				if ((w >> 14) & 3) == 3 {
					break
				}
			}
			if nWords == 0 {
				break
			}
			off += nWords * 4
		}
		return calls, nil
	})
}

func (p Parser) DiscoverBoundariesWithContext(ctx context.Context, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	hints.Context = ctx
	return p.DiscoverBoundaries(reader, hints, image)
}
