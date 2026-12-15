// Package v850 parses Renesas V850 / RH850 32-bit variable-length (16/32/48-bit)
// machine code into LowIR.
package v850

import (
	"context"
	"encoding/binary"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/irbuild"
)

// Parser implements core.Parser, core.Disassembler, and core.BoundaryDiscoverer
// for 32-bit Renesas V850 / RH850 little-endian binaries and firmware.
type Parser struct{}

var (
	_ core.Parser                    = Parser{}
	_ core.Disassembler              = Parser{}
	_ core.BoundaryDiscoverer        = Parser{}
	_ core.ContextBoundaryDiscoverer = Parser{}
)

func (Parser) Kind() core.Architecture { return core.ArchV850 }
func (Parser) Name() string            { return "v850" }
func (Parser) Available() bool         { return true }

// Facts describes the V850 / RH850 ABI: r6..r9 arguments, r10 return value,
// r3 stack pointer, r31 link pointer (lp), r20..r29 callee-saved.
func (Parser) Facts() core.ArchFacts {
	return core.ArchFacts{
		Frame: core.FrameModel{
			StackPointer:  "r3",
			FramePointer:  "r29",
			ReturnAddress: "r31",
			CalleeSaved:   []string{"r20", "r21", "r22", "r23", "r24", "r25", "r26", "r27", "r28", "r29"},
			StackGrowth:   -1,
		},
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingPlain,
			Width:     32,
			Arguments: []string{"r6", "r7", "r8", "r9"},
			Return:    "r10",
		},
	}
}

func (Parser) Check(target core.Target) error {
	if target.Architecture != core.ArchV850 {
		return fmt.Errorf("wanted architecture %s, got %s", core.ArchV850, target.Architecture)
	}
	if target.Bits != 0 && target.Bits != 32 {
		return fmt.Errorf("v850 requires 32-bit addresses, got %d", target.Bits)
	}
	return nil
}

type insnKind int

const (
	kindInvalid insnKind = iota
	kindNop
	kindMov
	kindMovI
	kindALU
	kindALUI
	kindCmp
	kindCmpI
	kindLoad
	kindStore
	kindJmp
	kindJr
	kindJarl
	kindBcond
)

type decodedInsn struct {
	addr     uint64
	size     int
	raw      []byte
	kind     insnKind
	mnemonic string
	text     string
	rd, rs   int
	imm      int64
	target   uint64
	opcode   core.Opcode
	condCode uint8
	width    uint16
}

func rName(r int) string { return fmt.Sprintf("r%d", r&31) }

func condName(cc uint8) string {
	switch cc & 0xf {
	case 0x0:
		return "bv"
	case 0x1:
		return "bl"
	case 0x2:
		return "bz"
	case 0x3:
		return "bnh"
	case 0x4:
		return "bn"
	case 0x5:
		return "br"
	case 0x6:
		return "blt"
	case 0x7:
		return "ble"
	case 0x8:
		return "bnv"
	case 0x9:
		return "bnl"
	case 0xa:
		return "bnz"
	case 0xb:
		return "bh"
	case 0xc:
		return "bp"
	case 0xd:
		return "bsa"
	case 0xe:
		return "bge"
	case 0xf:
		return "bgt"
	}
	return "bcond"
}

func decodeOne(buf []byte, addr uint64) (decodedInsn, error) {
	if len(buf) < 2 {
		return decodedInsn{}, fmt.Errorf("truncated v850 instruction at 0x%x", addr)
	}
	h0 := binary.LittleEndian.Uint16(buf[:2])
	r1 := int(h0 & 0x1f)
	r2 := int((h0 >> 11) & 0x1f)
	op6 := (h0 >> 5) & 0x3f

	// 48-bit Format VI extended `mov imm32, reg1`: h0 == (0x0620 | r1).
	if (h0 & 0xffe0) == 0x0620 {
		if len(buf) < 6 {
			return decodedInsn{}, fmt.Errorf("truncated 48-bit v850 mov imm32 at 0x%x", addr)
		}
		imm32 := int64(int32(binary.LittleEndian.Uint32(buf[2:6])))
		raw := append([]byte(nil), buf[:6]...)
		return decodedInsn{
			addr: addr, size: 6, raw: raw, kind: kindMovI, mnemonic: "mov",
			rd: r1, imm: imm32, text: fmt.Sprintf("mov 0x%x, %s", uint32(imm32), rName(r1)),
		}, nil
	}

	// Format V (`jr` / `jarl`): op6 in {0x3c, 0x3d, 0x3e, 0x3f}
	if op6 >= 0x3c {
		if len(buf) < 4 {
			return decodedInsn{}, fmt.Errorf("truncated 32-bit v850 jr/jarl at 0x%x", addr)
		}
		h1 := binary.LittleEndian.Uint16(buf[2:4])
		raw := append([]byte(nil), buf[:4]...)
		disp22 := irbuild.SignExtend(uint64((uint32(h0&0x3f)<<16)|uint32(h1)), 22)
		disp22 &= ^int64(1)
		target := uint64(int64(addr) + disp22)
		if r2 == 0 {
			return decodedInsn{
				addr: addr, size: 4, raw: raw, kind: kindJr, mnemonic: "jr",
				target: target, text: fmt.Sprintf("jr 0x%x", target),
			}, nil
		}
		return decodedInsn{
			addr: addr, size: 4, raw: raw, kind: kindJarl, mnemonic: "jarl",
			rd: r2, target: target, text: fmt.Sprintf("jarl 0x%x, %s", target, rName(r2)),
		}, nil
	}

	// Format VI (32-bit immediate ALU / load / store): op6 in [0x30..0x3b].
	if op6 >= 0x30 && op6 <= 0x3b {
		if len(buf) < 4 {
			return decodedInsn{}, fmt.Errorf("truncated 32-bit v850 format VI/VII instruction at 0x%x", addr)
		}
		h1 := binary.LittleEndian.Uint16(buf[2:4])
		raw := append([]byte(nil), buf[:4]...)
		imm16 := irbuild.SignExtend(uint64(h1), 16)
		d := decodedInsn{addr: addr, size: 4, raw: raw, rd: r2, rs: r1, imm: imm16}
		switch op6 {
		case 0x30:
			d.kind, d.mnemonic, d.opcode = kindALUI, "addi", core.OpAdd
			d.text = fmt.Sprintf("addi %d, %s, %s", imm16, rName(r1), rName(r2))
			return d, nil
		case 0x31:
			d.kind, d.mnemonic, d.opcode = kindALUI, "movea", core.OpAdd
			d.text = fmt.Sprintf("movea %d, %s, %s", imm16, rName(r1), rName(r2))
			return d, nil
		case 0x32:
			d.kind, d.mnemonic, d.opcode, d.imm = kindALUI, "movhi", core.OpAdd, imm16<<16
			d.text = fmt.Sprintf("movhi 0x%x, %s, %s", h1, rName(r1), rName(r2))
			return d, nil
		case 0x34:
			d.kind, d.mnemonic, d.opcode, d.imm = kindALUI, "ori", core.OpOr, int64(h1)
			d.text = fmt.Sprintf("ori 0x%x, %s, %s", h1, rName(r1), rName(r2))
			return d, nil
		case 0x35:
			d.kind, d.mnemonic, d.opcode, d.imm = kindALUI, "xori", core.OpXor, int64(h1)
			d.text = fmt.Sprintf("xori 0x%x, %s, %s", h1, rName(r1), rName(r2))
			return d, nil
		case 0x36:
			d.kind, d.mnemonic, d.opcode, d.imm = kindALUI, "andi", core.OpAnd, int64(h1)
			d.text = fmt.Sprintf("andi 0x%x, %s, %s", h1, rName(r1), rName(r2))
			return d, nil
		case 0x37:
			d.kind, d.mnemonic, d.opcode = kindALUI, "mulhi", core.OpMul
			d.text = fmt.Sprintf("mulhi %d, %s, %s", imm16, rName(r1), rName(r2))
			return d, nil
		case 0x38:
			d.kind, d.mnemonic, d.width = kindLoad, "ld.b", 8
			d.text = fmt.Sprintf("ld.b %d[%s], %s", imm16, rName(r1), rName(r2))
			return d, nil
		case 0x39:
			if (h1 & 1) == 1 {
				d.imm = irbuild.SignExtend(uint64(h1&^uint16(1)), 16)
				d.kind, d.mnemonic, d.width = kindLoad, "ld.w", 32
				d.text = fmt.Sprintf("ld.w %d[%s], %s", d.imm, rName(r1), rName(r2))
			} else {
				d.kind, d.mnemonic, d.width = kindLoad, "ld.h", 16
				d.text = fmt.Sprintf("ld.h %d[%s], %s", d.imm, rName(r1), rName(r2))
			}
			return d, nil
		case 0x3a:
			d.kind, d.mnemonic, d.width = kindStore, "st.b", 8
			d.text = fmt.Sprintf("st.b %s, %d[%s]", rName(r2), imm16, rName(r1))
			return d, nil
		case 0x3b:
			if (h1 & 1) == 1 {
				d.imm = irbuild.SignExtend(uint64(h1&^uint16(1)), 16)
				d.kind, d.mnemonic, d.width = kindStore, "st.w", 32
				d.text = fmt.Sprintf("st.w %s, %d[%s]", rName(r2), d.imm, rName(r1))
			} else {
				d.kind, d.mnemonic, d.width = kindStore, "st.h", 16
				d.text = fmt.Sprintf("st.h %s, %d[%s]", rName(r2), d.imm, rName(r1))
			}
			return d, nil
		}
		return decodedInsn{addr: addr, size: 4, raw: raw, kind: kindInvalid, mnemonic: "unknown32", text: fmt.Sprintf(".short 0x%04x, 0x%04x", h0, h1)}, nil
	}

	// 16-bit instructions (Format I, II, III).
	raw := append([]byte(nil), buf[:2]...)
	d := decodedInsn{addr: addr, size: 2, raw: raw, rd: r2, rs: r1}

	if h0 == 0x0000 {
		d.kind, d.mnemonic, d.text = kindNop, "nop", "nop"
		return d, nil
	}
	// Format III: Bcond disp9: bits [10:7] == 0b1011 (`(h0 & 0x0780) == 0x0580`).
	if (h0 & 0x0780) == 0x0580 {
		cc := uint8(h0 & 0xf)
		dispBits := (uint32((h0>>11)&0x1f) << 4) | (uint32((h0>>4)&0x7) << 1)
		disp9 := irbuild.SignExtend(uint64(dispBits), 9)
		d.target = uint64(int64(addr) + disp9)
		d.kind, d.condCode, d.mnemonic = kindBcond, cc, condName(cc)
		d.text = fmt.Sprintf("%s 0x%x", d.mnemonic, d.target)
		return d, nil
	}
	if op6 == 0x03 && r2 == 0 {
		d.kind, d.mnemonic = kindJmp, "jmp"
		d.text = fmt.Sprintf("jmp [%s]", rName(r1))
		return d, nil
	}
	switch op6 {
	case 0x00:
		d.kind, d.mnemonic = kindMov, "mov"
		d.text = fmt.Sprintf("mov %s, %s", rName(r1), rName(r2))
		return d, nil
	case 0x08:
		d.kind, d.mnemonic, d.opcode = kindALU, "or", core.OpOr
		d.text = fmt.Sprintf("or %s, %s", rName(r1), rName(r2))
		return d, nil
	case 0x09:
		d.kind, d.mnemonic, d.opcode = kindALU, "xor", core.OpXor
		d.text = fmt.Sprintf("xor %s, %s", rName(r1), rName(r2))
		return d, nil
	case 0x0a:
		d.kind, d.mnemonic, d.opcode = kindALU, "and", core.OpAnd
		d.text = fmt.Sprintf("and %s, %s", rName(r1), rName(r2))
		return d, nil
	case 0x0d:
		d.kind, d.mnemonic, d.opcode = kindALU, "sub", core.OpSub
		d.text = fmt.Sprintf("sub %s, %s", rName(r1), rName(r2))
		return d, nil
	case 0x0e:
		d.kind, d.mnemonic, d.opcode = kindALU, "add", core.OpAdd
		d.text = fmt.Sprintf("add %s, %s", rName(r1), rName(r2))
		return d, nil
	case 0x0f:
		d.kind, d.mnemonic = kindCmp, "cmp"
		d.text = fmt.Sprintf("cmp %s, %s", rName(r1), rName(r2))
		return d, nil
	case 0x10:
		d.kind, d.mnemonic, d.imm = kindMovI, "mov", irbuild.SignExtend(uint64(r1), 5)
		d.text = fmt.Sprintf("mov %d, %s", d.imm, rName(r2))
		return d, nil
	case 0x12:
		d.kind, d.mnemonic, d.opcode, d.rs, d.imm = kindALUI, "add", core.OpAdd, r2, irbuild.SignExtend(uint64(r1), 5)
		d.text = fmt.Sprintf("add %d, %s", d.imm, rName(r2))
		return d, nil
	case 0x13:
		d.kind, d.mnemonic, d.imm = kindCmpI, "cmp", irbuild.SignExtend(uint64(r1), 5)
		d.text = fmt.Sprintf("cmp %d, %s", d.imm, rName(r2))
		return d, nil
	case 0x14:
		d.kind, d.mnemonic, d.opcode, d.rs, d.imm = kindALUI, "shr", core.OpLShr, r2, int64(r1)
		d.text = fmt.Sprintf("shr %d, %s", d.imm, rName(r2))
		return d, nil
	case 0x15:
		d.kind, d.mnemonic, d.opcode, d.rs, d.imm = kindALUI, "sar", core.OpAShr, r2, int64(r1)
		d.text = fmt.Sprintf("sar %d, %s", d.imm, rName(r2))
		return d, nil
	case 0x16:
		d.kind, d.mnemonic, d.opcode, d.rs, d.imm = kindALUI, "shl", core.OpShl, r2, int64(r1)
		d.text = fmt.Sprintf("shl %d, %s", d.imm, rName(r2))
		return d, nil
	case 0x17:
		d.kind, d.mnemonic, d.opcode, d.rs, d.imm = kindALUI, "mulh", core.OpMul, r2, irbuild.SignExtend(uint64(r1), 5)
		d.text = fmt.Sprintf("mulh %d, %s", d.imm, rName(r2))
		return d, nil
	}
	return decodedInsn{addr: addr, size: 2, raw: raw, kind: kindInvalid, mnemonic: "unknown16", text: fmt.Sprintf(".short 0x%04x", h0)}, nil
}

func decodeRegion(ctx context.Context, request core.ParseRequest, b *irbuild.Builder) ([]decodedInsn, error) {
	buf, err := irbuild.ReadAll(request.Reader)
	if err != nil {
		return nil, fmt.Errorf("v850: %w", err)
	}
	if len(buf) == 0 {
		return nil, nil
	}
	var insns []decodedInsn
	for off := 0; off < len(buf); {
		if ctx != nil && (len(insns)&255) == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		addr := request.Address + uint64(off)
		ins, derr := decodeOne(buf[off:], addr)
		if derr != nil {
			b.Diag("v850-decode-error", derr.Error())
			break
		}
		if ins.kind == kindInvalid {
			b.Diag("v850-unsupported-opcode", fmt.Sprintf("unsupported v850 opcode at 0x%x: %s", addr, ins.text))
		}
		insns = append(insns, ins)
		off += ins.size
	}
	return insns, nil
}

func (Parser) Disassemble(ctx context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	b := irbuild.New("v850", 32)
	insns, err := decodeRegion(ctx, request, b)
	if err != nil {
		return nil, err
	}
	lines := make([]core.DisassemblyLine, 0, len(insns))
	for _, ins := range insns {
		lines = append(lines, core.DisassemblyLine{
			Address: ins.addr,
			Size:    uint32(ins.size),
			Bytes:   ins.raw,
			Text:    ins.text,
		})
	}
	return irbuild.FormatDisassembly(lines, b.FinishDiags()), nil
}

func (Parser) Parse(ctx context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	b := irbuild.New("v850", 32)
	insns, err := decodeRegion(ctx, request, b)
	if err != nil {
		return nil, err
	}
	if len(insns) == 0 {
		return nil, fmt.Errorf("v850: no instructions decoded at 0x%x", request.Address)
	}

	addrs := make([]uint64, len(insns))
	targets := make([][]uint64, len(insns))
	terms := make([]bool, len(insns))
	for i, ins := range insns {
		addrs[i] = ins.addr
		switch ins.kind {
		case kindJr, kindBcond:
			targets[i] = []uint64{ins.target}
			terms[i] = true
		case kindJmp:
			terms[i] = true
		}
	}
	spans, blockIDs := irbuild.PartitionBlocks(addrs, targets, terms)

	readR := func(r int) core.Value {
		if r == 0 {
			return b.Const(0, 32)
		}
		return b.ReadReg(rName(r), 32)
	}
	writeR := func(r int, v core.Value) {
		if r == 0 {
			return
		}
		b.WriteReg(rName(r), v)
	}

	facts := (Parser{}).Facts()
	fn := core.Function{
		ID:                  1,
		Address:             insns[0].addr,
		Size:                uint64(request.Reader.Size()),
		MachineInstructions: len(insns),
		Blocks:              make([]core.Block, 0, len(spans)),
	}

	for bi, sp := range spans {
		for idx := sp.First; idx < sp.Last; idx++ {
			ins := insns[idx]
			nextAddr := ins.addr + uint64(ins.size)
			b.SetLoc(ins.addr, uint32(ins.size), ins.raw)

			switch ins.kind {
			case kindNop:
				b.Nop()
			case kindMov:
				writeR(ins.rd, readR(ins.rs))
			case kindMovI:
				writeR(ins.rd, b.ConstInt(ins.imm))
			case kindALU:
				writeR(ins.rd, b.Bin(ins.opcode, readR(ins.rd), readR(ins.rs)))
			case kindALUI:
				writeR(ins.rd, b.Bin(ins.opcode, readR(ins.rs), b.ConstInt(ins.imm)))
			case kindCmp:
				b.WriteReg("psw_lhs", readR(ins.rd))
				b.WriteReg("psw_rhs", readR(ins.rs))
			case kindCmpI:
				b.WriteReg("psw_lhs", readR(ins.rd))
				b.WriteReg("psw_rhs", b.ConstInt(ins.imm))
			case kindLoad:
				ea := b.Bin(core.OpAdd, readR(ins.rs), b.ConstInt(ins.imm))
				writeR(ins.rd, b.LoadExt(ea, ins.width, 32, true))
			case kindStore:
				ea := b.Bin(core.OpAdd, readR(ins.rs), b.ConstInt(ins.imm))
				b.Store(ea, readR(ins.rd), ins.width)
			case kindJarl:
				if rel, ok := irbuild.RelocAt(request.Relocations, ins.addr, uint32(ins.size)); ok && rel.Symbol != "" {
					b.CallSym(rel.Symbol)
				} else {
					b.CallAddr(ins.target)
				}
			case kindJmp:
				if ins.rs == 31 {
					b.Return("r10")
				} else {
					b.Trap("v850.indirect-jump")
				}
			case kindJr:
				if dstBID, ok := blockIDs[ins.target]; ok {
					b.Jump(dstBID)
				} else {
					b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", ins.target))
					b.Trap("v850.bad-jump")
				}
			case kindBcond:
				if ins.condCode == 0x5 {
					if dstBID, ok := blockIDs[ins.target]; ok {
						b.Jump(dstBID)
					} else {
						b.Trap("v850.bad-jump")
					}
					break
				}
				cond := irbuild.CmpNE
				switch ins.condCode {
				case 0x2:
					cond = irbuild.CmpEQ
				case 0xa:
					cond = irbuild.CmpNE
				case 0x6:
					cond = irbuild.CmpSLT
				case 0x7:
					cond = irbuild.CmpSLE
				case 0xe:
					cond = irbuild.CmpSGE
				case 0xf:
					cond = irbuild.CmpSGT
				case 0x1:
					cond = irbuild.CmpULT
				case 0x3:
					cond = irbuild.CmpULE
				case 0x9:
					cond = irbuild.CmpUGE
				case 0xb:
					cond = irbuild.CmpUGT
				}
				c := b.Compare(cond, b.ReadReg("psw_lhs", 32), b.ReadReg("psw_rhs", 32))
				trueID, hasTrue := blockIDs[ins.target]
				falseID, hasFalse := blockIDs[nextAddr]
				if hasTrue && hasFalse {
					b.Branch(c, trueID, falseID)
				} else if hasFalse {
					b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", ins.target))
					b.Jump(falseID)
				} else {
					b.Trap("v850.bad-branch")
				}
			default:
				b.Trap("v850.unsupported")
			}
			if b.EndedWithControl() {
				break
			}
		}
		lastIns := insns[sp.Last-1]
		endAddr := lastIns.addr + uint64(lastIns.size)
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
		var calls, prologues []uint64
		for off := 0; off < len(data); {
			if ctx != nil && (off&4095) == 0 && ctx.Err() != nil {
				return calls, prologues
			}
			addr := reg.Address + uint64(off)
			ins, err := decodeOne(data[off:], addr)
			if err != nil {
				off += 2
				continue
			}
			if ins.kind == kindALUI && ins.opcode == core.OpAdd && ins.rd == 3 && ins.rs == 3 && ins.imm < 0 {
				prologues = append(prologues, addr)
			} else if ins.kind == kindJarl {
				calls = append(calls, ins.target)
			}
			off += ins.size
		}
		return calls, prologues
	})
}

func (p Parser) DiscoverBoundariesWithContext(ctx context.Context, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	hints.Context = ctx
	return p.DiscoverBoundaries(reader, hints, image)
}
