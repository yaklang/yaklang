// Package hexagon parses Qualcomm Hexagon (QDSP6) 32-bit VLIW instruction
// packets (including duplex containers and A4_ext constant extenders) into
// LowIR with authentic parallel read-before-write commit semantics, .new
// predicate/store forwarding, and hardware loop0/endloop0 lowering.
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
	slotExt
	slotNop
	slotTfr
	slotALU
	slotALUI
	slotSpecialALU
	slotExtend
	slotCombine
	slotMovI
	slotAddIPC
	slotPredALU
	slotPredALUI
	slotPredMovI
	slotCmp
	slotCmpI
	slotBitsClr
	slotTstBitI
	slotLoad
	slotLoadRR
	slotStore
	slotStoreImm
	slotStoreRR
	slotAllocFrame
	slotLoop0
	slotJump
	slotJumpCond
	slotJumpSetR
	slotCmpJump
	slotCall
	slotJumpr
	slotJumprCond
	slotDeallocReturn
)

type slotInsn struct {
	addr     uint64
	word     uint32
	op       opID
	kind     slotKind
	mnemonic string
	text     string
	rd       int
	rs       int
	rt       int
	pd       int
	pu       int
	nt       int
	pSense   bool
	pNew     bool
	pairDst  bool
	hasExt   bool
	extAddr  uint64
	imm      int64
	imm2     int64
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
			if pp == 3 || pp == 0 {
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
			b.Diag("hexagon-packet-unterminated", fmt.Sprintf("hexagon packet at 0x%x exceeded 4 words or reached EOF without pp=11/00", pktAddr))
		}
		pktSize := len(words) * 4
		slots := make([]slotInsn, 0, len(words)+1)
		hasExt := false
		var extVal uint32
		var extAddr uint64
		for i, w := range words {
			sAddr := pktAddr + uint64(i*4)
			pp := (w >> 14) & 3
			if pp == 0 {
				s1, s0 := decodeDuplex(w, pktAddr, sAddr, hasExt, extVal, extAddr)
				hasExt = false
				for _, s := range []slotInsn{s1, s0} {
					if s.kind == slotInvalid {
						b.Diag("hexagon-unsupported-opcode", fmt.Sprintf("unsupported hexagon duplex slot at 0x%x: %s", s.addr, s.text))
					}
					slots = append(slots, s)
				}
				continue
			}
			s := decodeSlot32(w, pktAddr, sAddr, hasExt, extVal, extAddr)
			if s.kind == slotExt {
				hasExt = true
				extVal = uint32(s.imm) << 6
				extAddr = sAddr
				slots = append(slots, s)
				continue
			}
			hasExt = false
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

func resolveNewStoreReg(slots []slotInsn, slotDest []int, storeIdx, nt int) (int, bool) {
	offset := nt >> 1
	if offset <= 0 {
		return 0, false
	}
	seen := 0
	for i := storeIdx - 1; i >= 0; i-- {
		if slots[i].kind == slotExt {
			continue
		}
		seen++
		if seen == offset {
			if slotDest[i] >= 0 {
				return (slotDest[i] + (nt & 1)) & 31, true
			}
			return 0, false
		}
	}
	return 0, false
}

func relocForSlot(relocs []core.Relocation, s slotInsn) (core.Relocation, bool) {
	if s.hasExt {
		if rel, ok := irbuild.RelocAt(relocs, s.extAddr, 4); ok {
			return rel, true
		}
	}
	return irbuild.RelocAt(relocs, s.addr, 4)
}

func makeSynthReturnBlock(b *irbuild.Builder, id core.BlockID, addr uint64) core.Block {
	rv := b.NewVal(32)
	return core.Block{
		ID:      id,
		Address: addr,
		Instructions: []core.Instruction{
			{
				Kind:     core.OpReadRegister,
				Operands: []core.Operand{irbuild.RegOp("r0", 32)},
				Results:  []core.Value{rv},
				Effects:  core.EffectReadRegister,
				Address:  addr,
			},
			{
				Kind:     core.OpReturn,
				Operands: []core.Operand{irbuild.ValOp(rv)},
				Address:  addr,
			},
		},
	}
}

func makeSynthTailCallBlock(b *irbuild.Builder, id core.BlockID, addr uint64, sym string, target uint64) core.Block {
	rv := b.NewVal(32)
	var callOp core.Operand
	if sym != "" {
		callOp = irbuild.SymOp(sym)
	} else {
		callOp = irbuild.ConstOp(target, 32)
	}
	return core.Block{
		ID:      id,
		Address: addr,
		Instructions: []core.Instruction{
			{
				Kind:     core.OpCall,
				Operands: []core.Operand{callOp},
				Effects:  core.EffectCall | core.EffectMayTrap | core.EffectUnknown,
				Address:  addr,
			},
			{
				Kind:     core.OpReadRegister,
				Operands: []core.Operand{irbuild.RegOp("r0", 32)},
				Results:  []core.Value{rv},
				Effects:  core.EffectReadRegister,
				Address:  addr,
			},
			{
				Kind:     core.OpReturn,
				Operands: []core.Operand{irbuild.ValOp(rv)},
				Address:  addr,
			},
		},
	}
}

func emitSxt7(b *irbuild.Builder, v core.Value) core.Value {
	return b.Bin(core.OpAShr, b.Bin(core.OpShl, v, b.Const(25, 32)), b.Const(25, 32))
}

func emitRotl32(b *irbuild.Builder, v core.Value, imm uint64) core.Value {
	k := imm & 31
	if k == 0 {
		return v
	}
	return b.Bin(core.OpOr, b.Bin(core.OpShl, v, b.Const(k, 32)), b.Bin(core.OpLShr, v, b.Const(32-k, 32)))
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
			case slotJump, slotJumpCond, slotJumpSetR, slotCmpJump:
				targets[i] = append(targets[i], s.target)
				terms[i] = true
			case slotJumpr, slotJumprCond, slotDeallocReturn:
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
	nextSynthID := core.BlockID(len(spans) + 1)
	var synthBlocks []core.Block

	type pendingCommit struct {
		reg string
		val core.Value
	}
	type pendingRawStore struct {
		addr uint64
		ea   core.Value
		val  core.Value
		bits uint16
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
			// Phase 1a: Evaluate all unconditional non-control expressions reading pre-packet state.
			var commits []pendingCommit
			newRegVal := make(map[int]core.Value)
			newPredVal := make(map[int]core.Value)
			slotDest := make([]int, len(pkt.slots))
			for si := range slotDest {
				slotDest[si] = -1
			}
			var predSlots []int
			var storeSlots []int
			var rawStores []pendingRawStore
			var ctrlSlots []slotInsn

			for si, s := range pkt.slots {
				b.SetLoc(s.addr, 4, pkt.raw)
				switch s.kind {
				case slotNop, slotExt, slotInvalid:
				case slotMovI:
					v := b.ConstInt(s.imm)
					commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
					newRegVal[s.rd] = v
					slotDest[si] = s.rd
				case slotAddIPC:
					var v core.Value
					if rel, ok := relocForSlot(request.Relocations, s); ok && rel.Value != 0 {
						v = b.ConstInt(int64(rel.Value))
					} else {
						v = b.ConstInt(int64(pkt.addr) + s.imm)
					}
					commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
					newRegVal[s.rd] = v
					slotDest[si] = s.rd
				case slotTfr:
					v := b.ReadReg(rName(s.rs), 32)
					commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
					newRegVal[s.rd] = v
					slotDest[si] = s.rd
				case slotExtend:
					src := b.ReadReg(rName(s.rs), 32)
					var v core.Value
					switch s.op {
					case opSxtB:
						v = b.SExt(b.Trunc(src, 8), 32)
					case opSxtH:
						v = b.SExt(b.Trunc(src, 16), 32)
					case opZxtB:
						v = b.ZExt(b.Trunc(src, 8), 32)
					case opZxtH:
						v = b.ZExt(b.Trunc(src, 16), 32)
					}
					commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
					newRegVal[s.rd] = v
					slotDest[si] = s.rd
				case slotCombine:
					lo := b.ReadReg(rName(s.rt), 32)
					hi := b.ReadReg(rName(s.rs), 32)
					commits = append(commits,
						pendingCommit{reg: rName(s.rd), val: lo},
						pendingCommit{reg: rName(s.rd + 1), val: hi},
					)
					newRegVal[s.rd] = lo
					newRegVal[(s.rd+1)&31] = hi
					slotDest[si] = s.rd
				case slotALU:
					var lhs, rhs core.Value
					if s.op == opSub {
						// True Qualcomm Hexagon ISA: Rd = sub(Rt, Rs) = Rt - Rs
						lhs = b.ReadReg(rName(s.rt), 32)
						rhs = b.ReadReg(rName(s.rs), 32)
					} else {
						lhs = b.ReadReg(rName(s.rs), 32)
						rhs = b.ReadReg(rName(s.rt), 32)
					}
					v := b.Bin(s.opcode, lhs, rhs)
					commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
					newRegVal[s.rd] = v
					slotDest[si] = s.rd
				case slotALUI:
					v := b.Bin(s.opcode, b.ReadReg(rName(s.rs), 32), b.ConstInt(s.imm))
					commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
					newRegVal[s.rd] = v
					slotDest[si] = s.rd
				case slotSpecialALU:
					switch s.op {
					case opMpySIP:
						v := b.Bin(core.OpMul, b.ReadReg(rName(s.rs), 32), b.ConstInt(s.imm))
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opMacSIP:
						prod := b.Bin(core.OpMul, b.ReadReg(rName(s.rs), 32), b.ConstInt(s.imm))
						v := b.Bin(core.OpAdd, b.ReadReg(rName(s.rd), 32), prod)
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opAccI:
						sum := b.Bin(core.OpAdd, b.ReadReg(rName(s.rs), 32), b.ReadReg(rName(s.rt), 32))
						v := b.Bin(core.OpAdd, b.ReadReg(rName(s.rd), 32), sum)
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opXorXAcc:
						xv := b.Bin(core.OpXor, b.ReadReg(rName(s.rs), 32), b.ReadReg(rName(s.rt), 32))
						v := b.Bin(core.OpXor, b.ReadReg(rName(s.rd), 32), xv)
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opMpyRIAddI:
						prod := b.Bin(core.OpMul, b.ReadReg(rName(s.rs), 32), b.ConstInt(s.imm2))
						v := b.Bin(core.OpAdd, b.ConstInt(s.imm), prod)
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opAddAslRRRI:
						sh := b.Bin(core.OpShl, b.ReadReg(rName(s.rs), 32), b.Const(uint64(s.imm)&31, 32))
						v := b.Bin(core.OpAdd, b.ReadReg(rName(s.rt), 32), sh)
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opAsrIR:
						v := b.Bin(core.OpAShr, b.ReadReg(rName(s.rs), 32), b.Const(uint64(s.imm)&31, 32))
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opLsrIRAcc:
						sh := b.Bin(core.OpLShr, b.ReadReg(rName(s.rs), 32), b.Const(uint64(s.imm)&31, 32))
						v := b.Bin(core.OpAdd, b.ReadReg(rName(s.rd), 32), sh)
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opLsrIRXAcc:
						sh := b.Bin(core.OpLShr, b.ReadReg(rName(s.rs), 32), b.Const(uint64(s.imm)&31, 32))
						v := b.Bin(core.OpXor, b.ReadReg(rName(s.rd), 32), sh)
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opAslIRXAcc:
						sh := b.Bin(core.OpShl, b.ReadReg(rName(s.rs), 32), b.Const(uint64(s.imm)&31, 32))
						v := b.Bin(core.OpXor, b.ReadReg(rName(s.rd), 32), sh)
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opRolIR:
						v := emitRotl32(b, b.ReadReg(rName(s.rs), 32), uint64(s.imm))
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opRolIRXAcc:
						rot := emitRotl32(b, b.ReadReg(rName(s.rs), 32), uint64(s.imm))
						v := b.Bin(core.OpXor, b.ReadReg(rName(s.rd), 32), rot)
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opAslRP:
						lo := b.ReadReg(rName(s.rs), 32)
						hi := b.ReadReg(rName(s.rs+1), 32)
						val64 := b.Bin(core.OpOr, b.ZExt(lo, 64), b.Bin(core.OpShl, b.ZExt(hi, 64), b.Const(32, 64)))
						sh := emitSxt7(b, b.ReadReg(rName(s.rt), 32))
						isNeg := b.Compare(irbuild.CmpSLT, sh, b.Const(0, 32))
						negSh := b.Bin(core.OpSub, b.Const(0, 32), sh)
						posSh64 := b.ZExt(b.Select(b.Compare(irbuild.CmpUGE, sh, b.Const(64, 32)), b.Const(0, 32), sh), 64)
						negSh64 := b.ZExt(b.Select(b.Compare(irbuild.CmpUGE, negSh, b.Const(64, 32)), b.Const(63, 32), negSh), 64)
						posRes := b.Select(b.Compare(irbuild.CmpUGE, sh, b.Const(64, 32)), b.Const(0, 64), b.Bin(core.OpShl, val64, posSh64))
						negRes := b.Bin(core.OpAShr, val64, negSh64)
						res64 := b.Select(isNeg, negRes, posRes)
						rLo := b.Trunc(res64, 32)
						rHi := b.Trunc(b.Bin(core.OpLShr, res64, b.Const(32, 64)), 32)
						commits = append(commits,
							pendingCommit{reg: rName(s.rd), val: rLo},
							pendingCommit{reg: rName(s.rd + 1), val: rHi},
						)
						newRegVal[s.rd] = rLo
						newRegVal[(s.rd+1)&31] = rHi
						slotDest[si] = s.rd
					case opLsrRRAnd:
						rs := b.ReadReg(rName(s.rs), 32)
						sh := emitSxt7(b, b.ReadReg(rName(s.rt), 32))
						isNeg := b.Compare(irbuild.CmpSLT, sh, b.Const(0, 32))
						negSh := b.Bin(core.OpSub, b.Const(0, 32), sh)
						posAmt := b.Select(b.Compare(irbuild.CmpUGE, sh, b.Const(32, 32)), b.Const(0, 32), sh)
						negAmt := b.Select(b.Compare(irbuild.CmpUGE, negSh, b.Const(32, 32)), b.Const(0, 32), negSh)
						posRes := b.Select(b.Compare(irbuild.CmpUGE, sh, b.Const(32, 32)), b.Const(0, 32), b.Bin(core.OpLShr, rs, posAmt))
						negRes := b.Select(b.Compare(irbuild.CmpUGE, negSh, b.Const(32, 32)), b.Const(0, 32), b.Bin(core.OpShl, rs, negAmt))
						shifted := b.Select(isNeg, negRes, posRes)
						v := b.Bin(core.OpAnd, b.ReadReg(rName(s.rd), 32), shifted)
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opAddIAslRI:
						sh := b.Bin(core.OpShl, b.ReadReg(rName(s.rd), 32), b.Const(uint64(s.imm2)&31, 32))
						v := b.Bin(core.OpAdd, b.ConstInt(s.imm), sh)
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					case opAddILsrRI:
						sh := b.Bin(core.OpLShr, b.ReadReg(rName(s.rd), 32), b.Const(uint64(s.imm2)&31, 32))
						v := b.Bin(core.OpAdd, b.ConstInt(s.imm), sh)
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
						slotDest[si] = s.rd
					}
				case slotPredALU, slotPredALUI, slotPredMovI:
					predSlots = append(predSlots, si)
				case slotCmp:
					c := b.Compare(s.cond, b.ReadReg(rName(s.rs), 32), b.ReadReg(rName(s.rt), 32))
					v := b.ZExt(c, 32)
					commits = append(commits, pendingCommit{reg: pName(s.pd), val: v})
					newPredVal[s.pd] = v
				case slotCmpI:
					c := b.Compare(s.cond, b.ReadReg(rName(s.rs), 32), b.ConstInt(s.imm))
					v := b.ZExt(c, 32)
					commits = append(commits, pendingCommit{reg: pName(s.pd), val: v})
					newPredVal[s.pd] = v
				case slotBitsClr:
					m := b.Bin(core.OpAnd, b.ReadReg(rName(s.rs), 32), b.ReadReg(rName(s.rt), 32))
					c := b.Compare(irbuild.CmpEQ, m, b.Const(0, 32))
					v := b.ZExt(c, 32)
					commits = append(commits, pendingCommit{reg: pName(s.pd), val: v})
					newPredVal[s.pd] = v
				case slotTstBitI:
					m := b.Bin(core.OpAnd, b.ReadReg(rName(s.rs), 32), b.Const(uint64(1)<<(uint64(s.imm)&31), 32))
					c := b.Compare(irbuild.CmpNE, m, b.Const(0, 32))
					v := b.ZExt(c, 32)
					commits = append(commits, pendingCommit{reg: pName(s.pd), val: v})
					newPredVal[s.pd] = v
				case slotLoad:
					ea := b.Bin(core.OpAdd, b.ReadReg(rName(s.rs), 32), b.ConstInt(s.imm))
					if s.width == 64 {
						lo := b.Load(ea, 32)
						eaHi := b.Bin(core.OpAdd, ea, b.Const(4, 32))
						hi := b.Load(eaHi, 32)
						commits = append(commits,
							pendingCommit{reg: rName(s.rd), val: lo},
							pendingCommit{reg: rName(s.rd + 1), val: hi},
						)
						newRegVal[s.rd] = lo
						newRegVal[(s.rd+1)&31] = hi
					} else {
						v := b.Load(ea, s.width)
						commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
						newRegVal[s.rd] = v
					}
					slotDest[si] = s.rd
				case slotLoadRR:
					idxVal := b.Bin(core.OpShl, b.ReadReg(rName(s.rt), 32), b.Const(uint64(s.imm)&3, 32))
					ea := b.Bin(core.OpAdd, b.ReadReg(rName(s.rs), 32), idxVal)
					v := b.Load(ea, s.width)
					commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
					newRegVal[s.rd] = v
					slotDest[si] = s.rd
				case slotStore, slotStoreImm, slotStoreRR:
					storeSlots = append(storeSlots, si)
				case slotAllocFrame:
					oldSP := b.ReadReg("r29", 32)
					oldFP := b.ReadReg("r30", 32)
					oldLR := b.ReadReg("r31", 32)
					ea := b.Bin(core.OpSub, oldSP, b.Const(8, 32))
					eaLR := b.Bin(core.OpAdd, ea, b.Const(4, 32))
					rawStores = append(rawStores,
						pendingRawStore{addr: s.addr, ea: ea, val: oldFP, bits: 32},
						pendingRawStore{addr: s.addr, ea: eaLR, val: oldLR, bits: 32},
					)
					newSP := b.Bin(core.OpSub, ea, b.ConstInt(s.imm))
					commits = append(commits,
						pendingCommit{reg: "r30", val: ea},
						pendingCommit{reg: "r29", val: newSP},
					)
					newRegVal[30] = ea
					newRegVal[29] = newSP
				case slotLoop0:
					var cnt core.Value
					if s.rs >= 0 {
						cnt = b.ReadReg(rName(s.rs), 32)
					} else {
						cnt = b.ConstInt(s.imm)
					}
					commits = append(commits, pendingCommit{reg: "lc0", val: cnt})
				case slotCmpJump:
					var rhs core.Value
					if s.op == opJ4CmpGtUJump {
						rhs = b.ReadReg(rName(s.rt), 32)
					} else {
						rhs = b.ConstInt(s.imm2)
					}
					c := b.Compare(s.cond, b.ReadReg(rName(s.rs), 32), rhs)
					pv := b.ZExt(c, 32)
					commits = append(commits, pendingCommit{reg: "p0", val: pv})
					newPredVal[0] = pv
					ctrlSlots = append(ctrlSlots, s)
				case slotJumpSetR:
					v := b.ReadReg(rName(s.rs), 32)
					commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
					newRegVal[s.rd] = v
					slotDest[si] = s.rd
					ctrlSlots = append(ctrlSlots, s)
				case slotJump, slotJumpCond, slotCall, slotJumpr, slotJumprCond, slotDeallocReturn:
					ctrlSlots = append(ctrlSlots, s)
				}
			}

			// Phase 1b: Evaluate predicated register writes after all unconditional/predicate producers.
			for _, si := range predSlots {
				s := pkt.slots[si]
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
				cond := b.Compare(cc, pSrc, b.Const(0, 32))
				var trueVal core.Value
				switch s.kind {
				case slotPredALU:
					trueVal = b.Bin(s.opcode, b.ReadReg(rName(s.rs), 32), b.ReadReg(rName(s.rt), 32))
				case slotPredALUI:
					trueVal = b.Bin(s.opcode, b.ReadReg(rName(s.rs), 32), b.ConstInt(s.imm))
				case slotPredMovI:
					trueVal = b.ConstInt(s.imm)
				}
				v := b.Select(cond, trueVal, b.ReadReg(rName(s.rd), 32))
				commits = append(commits, pendingCommit{reg: rName(s.rd), val: v})
				newRegVal[s.rd] = v
				slotDest[si] = s.rd
			}

			// Phase 2: Execute memory stores (using pre-packet base regs and .new value forwarding).
			for _, rs := range rawStores {
				b.SetLoc(rs.addr, 4, pkt.raw)
				b.Store(rs.ea, rs.val, rs.bits)
			}
			for _, si := range storeSlots {
				s := pkt.slots[si]
				b.SetLoc(s.addr, 4, pkt.raw)
				switch s.kind {
				case slotStore:
					ea := b.Bin(core.OpAdd, b.ReadReg(rName(s.rs), 32), b.ConstInt(s.imm))
					if s.width == 64 {
						lo := b.ReadReg(rName(s.rt), 32)
						hi := b.ReadReg(rName(s.rt+1), 32)
						b.Store(ea, lo, 32)
						eaHi := b.Bin(core.OpAdd, ea, b.Const(4, 32))
						b.Store(eaHi, hi, 32)
					} else {
						var val core.Value
						if s.pNew {
							if s.op == opStoreWNew {
								if reg, ok := resolveNewStoreReg(pkt.slots, slotDest, si, s.nt); ok {
									if fwd, okF := newRegVal[reg]; okF {
										val = fwd
									} else {
										val = b.ReadReg(rName(reg), 32)
									}
								} else {
									val = b.ReadReg(rName(s.rt), 32)
								}
							} else if fwd, ok := newRegVal[s.rt]; ok {
								val = fwd
							} else {
								val = b.ReadReg(rName(s.rt), 32)
							}
						} else {
							val = b.ReadReg(rName(s.rt), 32)
						}
						b.Store(ea, val, s.width)
					}
				case slotStoreImm:
					ea := b.Bin(core.OpAdd, b.ReadReg(rName(s.rs), 32), b.ConstInt(s.imm))
					b.Store(ea, b.ConstInt(s.imm2), s.width)
				case slotStoreRR:
					idxVal := b.Bin(core.OpShl, b.ReadReg(rName(s.rt), 32), b.Const(uint64(s.imm)&3, 32))
					ea := b.Bin(core.OpAdd, b.ReadReg(rName(s.rs), 32), idxVal)
					var val core.Value
					if reg, ok := resolveNewStoreReg(pkt.slots, slotDest, si, s.nt); ok {
						if fwd, okF := newRegVal[reg]; okF {
							val = fwd
						} else {
							val = b.ReadReg(rName(reg), 32)
						}
					} else {
						val = b.ReadReg("r0", 32)
					}
					b.Store(ea, val, s.width)
				}
			}

			// Snapshot pre-commit condition for conditional jumps/returns (forwarding .new predicates).
			condVals := make([]core.Value, len(ctrlSlots))
			for ci, s := range ctrlSlots {
				if s.kind == slotJumpCond || s.kind == slotCmpJump || s.kind == slotJumprCond {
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
					if rel, ok := relocForSlot(request.Relocations, s); ok && rel.Symbol != "" {
						switch rel.Symbol {
						case "__hexagon_divsi3":
							v := b.Bin(core.OpSDiv, b.ReadReg("r0", 32), b.ReadReg("r1", 32))
							b.WriteReg("r0", v)
						case "__hexagon_udivsi3":
							v := b.Bin(core.OpUDiv, b.ReadReg("r0", 32), b.ReadReg("r1", 32))
							b.WriteReg("r0", v)
						case "__hexagon_modsi3":
							a := b.ReadReg("r0", 32)
							d := b.ReadReg("r1", 32)
							q := b.Bin(core.OpSDiv, a, d)
							v := b.Bin(core.OpSub, a, b.Bin(core.OpMul, q, d))
							b.WriteReg("r0", v)
						case "__hexagon_umodsi3":
							a := b.ReadReg("r0", 32)
							d := b.ReadReg("r1", 32)
							q := b.Bin(core.OpUDiv, a, d)
							v := b.Bin(core.OpSub, a, b.Bin(core.OpMul, q, d))
							b.WriteReg("r0", v)
						default:
							b.CallSym(rel.Symbol)
						}
					} else {
						b.CallAddr(s.target)
					}
				case slotDeallocReturn:
					fp := b.ReadReg(rName(s.rs), 32)
					savedFP := b.Load(fp, 32)
					savedLR := b.Load(b.Bin(core.OpAdd, fp, b.Const(4, 32)), 32)
					b.WriteReg("r30", savedFP)
					b.WriteReg("r31", savedLR)
					b.WriteReg("r29", b.Bin(core.OpAdd, fp, b.Const(8, 32)))
					b.Return("r0")
				case slotJumpr:
					if s.rs == 31 {
						b.Return("r0")
					} else {
						b.JumpIndirect(b.ReadReg(rName(s.rs), 32))
					}
				case slotJumprCond:
					falseID, hasFalse := blockIDs[nextAddr]
					synthID := nextSynthID
					nextSynthID++
					synthBlocks = append(synthBlocks, makeSynthReturnBlock(b, synthID, s.addr))
					if hasFalse {
						b.Branch(condVals[ci], synthID, falseID)
					} else {
						b.Branch(condVals[ci], synthID, synthID)
					}
				case slotJump, slotJumpSetR:
					if rel, ok := relocForSlot(request.Relocations, s); ok && rel.Symbol != "" {
						if dstBID, okD := blockIDs[s.target]; okD && rel.Value == s.target {
							b.Jump(dstBID)
						} else {
							b.CallSym(rel.Symbol)
							b.Return("r0")
						}
					} else if dstBID, ok := blockIDs[s.target]; ok {
						b.Jump(dstBID)
					} else if s.target != 0 {
						b.CallAddr(s.target)
						b.Return("r0")
					} else {
						b.Diag("branch-target-outside-region", fmt.Sprintf("jump target 0x%x outside region", s.target))
						b.Trap("hexagon.bad-jump")
					}
				case slotJumpCond, slotCmpJump:
					trueID, hasTrue := blockIDs[s.target]
					falseID, hasFalse := blockIDs[nextAddr]
					if !hasTrue {
						if rel, ok := relocForSlot(request.Relocations, s); ok && rel.Symbol != "" {
							trueID = nextSynthID
							nextSynthID++
							synthBlocks = append(synthBlocks, makeSynthTailCallBlock(b, trueID, s.addr, rel.Symbol, s.target))
							hasTrue = true
						}
					}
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
	fn.Blocks = append(fn.Blocks, synthBlocks...)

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
			hasExt := false
			var extVal uint32
			var extAddr uint64
			for nWords < 4 && off+nWords*4+4 <= len(data) {
				sAddr := pktAddr + uint64(nWords*4)
				w := binary.LittleEndian.Uint32(data[off+nWords*4 : off+nWords*4+4])
				pp := (w >> 14) & 3
				if pp != 0 {
					s := decodeSlot32(w, pktAddr, sAddr, hasExt, extVal, extAddr)
					if s.kind == slotExt {
						hasExt = true
						extVal = uint32(s.imm) << 6
						extAddr = sAddr
					} else {
						hasExt = false
						if s.kind == slotCall {
							calls = append(calls, s.target)
						}
					}
				} else {
					hasExt = false
				}
				nWords++
				if pp == 3 || pp == 0 {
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
