package ppc

import (
	"context"
	"encoding/binary"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/irbuild"
)

type vleKind int

const (
	vleInvalid vleKind = iota
	vleNop
	vleBlr
	vleBctr
	vleMov
	vleLi
	vleLis
	vleALU
	vleAndc
	vleALUI
	vleCmp
	vleCmpI
	vleLoad
	vleStore
	vleStwu
	vleB
	vleBL
	vleBC
)

type vleInsn struct {
	addr     uint64
	size     int
	raw      []byte
	kind     vleKind
	mnemonic string
	text     string
	rd, rs   int
	rt       int
	imm      int64
	target   uint64
	opcode   core.Opcode
	cond     irbuild.CompareKind
	width    uint16
}

func vleReg(r4 int) int {
	if r4 < 8 {
		return r4
	}
	return 16 + r4
}

func vleRegName(r int) string { return fmt.Sprintf("r%d", r&31) }

func vleCond(bo, bi uint32) (string, irbuild.CompareKind) {
	sense := (bo & 1) != 0
	switch bi & 3 {
	case 0:
		if sense {
			return "blt", irbuild.CmpSLT
		}
		return "bge", irbuild.CmpSGE
	case 1:
		if sense {
			return "bgt", irbuild.CmpSGT
		}
		return "ble", irbuild.CmpSLE
	case 2:
		if sense {
			return "beq", irbuild.CmpEQ
		}
		return "bne", irbuild.CmpNE
	}
	return "bne", irbuild.CmpNE
}

func decodeVLEOne(buf []byte, addr uint64) (vleInsn, error) {
	if len(buf) < 2 {
		return vleInsn{}, fmt.Errorf("truncated ppc vle instruction at 0x%x", addr)
	}
	h0 := binary.BigEndian.Uint16(buf[:2])
	op6 := (h0 >> 10) & 0x3f

	// 32-bit VLE instructions use primary opcodes 6, 7, 12..15, 28, 30, 31.
	// Opcodes 20..27 (0x5000..0x6fff) are 16-bit `se_*` forms (se_li, se_srawi, se_srwi, se_slwi, etc.).
	is32 := op6 == 6 || op6 == 7 || (op6 >= 12 && op6 <= 15) || op6 == 28 || op6 == 30 || op6 == 31
	if is32 {
		if len(buf) < 4 {
			return vleInsn{}, fmt.Errorf("truncated 32-bit ppc vle instruction at 0x%x", addr)
		}
		w := binary.BigEndian.Uint32(buf[:4])
		raw := append([]byte(nil), buf[:4]...)
		d := vleInsn{addr: addr, size: 4, raw: raw}
		switch op6 {
		case 6:
			sub := (w >> 11) & 0x1f
			rd := int((w >> 21) & 0x1f)
			ra := int((w >> 16) & 0x1f)
			if ((w>>11)&0x1) == 0 && (w&0x7c00) == 0 {
				imm20 := irbuild.SignExtend(uint64(((w>>16)&0x1f)<<15|((w>>11)&0xf)<<11|(w&0x7ff)), 20)
				d.kind, d.mnemonic, d.rd, d.imm = vleLi, "e_li", rd, imm20
				d.text = fmt.Sprintf("e_li %s, %d", vleRegName(rd), imm20)
				return d, nil
			}
			if sub == 0x1c {
				imm16 := int64((w&0x7ff)|(((w>>16)&0x1f)<<11)) << 16
				d.kind, d.mnemonic, d.rd, d.imm = vleLis, "e_lis", rd, imm16
				d.text = fmt.Sprintf("e_lis %s, 0x%x", vleRegName(rd), uint32(imm16)>>16)
				return d, nil
			}
			imm16 := irbuild.SignExtend(uint64(w&0xffff), 16)
			if sub == 0x10 {
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = vleALUI, "e_addi", core.OpAdd, rd, ra, imm16
				d.text = fmt.Sprintf("e_addi %s, %s, %d", vleRegName(rd), vleRegName(ra), imm16)
				return d, nil
			}
		case 7:
			rd := int((w >> 21) & 0x1f)
			ra := int((w >> 16) & 0x1f)
			si16 := irbuild.SignExtend(uint64(w&0xffff), 16)
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = vleALUI, "e_add16i", core.OpAdd, rd, ra, si16
			d.text = fmt.Sprintf("e_add16i %s, %s, %d", vleRegName(rd), vleRegName(ra), si16)
			return d, nil
		case 12:
			rd := int((w >> 21) & 0x1f)
			ra := int((w >> 16) & 0x1f)
			disp := irbuild.SignExtend(uint64(w&0xffff), 16)
			d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width = vleLoad, "e_lwz", rd, ra, disp, 32
			d.text = fmt.Sprintf("e_lwz %s, %d(%s)", vleRegName(rd), disp, vleRegName(ra))
			return d, nil
		case 13:
			rs := int((w >> 21) & 0x1f)
			ra := int((w >> 16) & 0x1f)
			disp := irbuild.SignExtend(uint64(w&0xffff), 16)
			d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = vleStore, "e_stw", rs, ra, disp, 32
			d.text = fmt.Sprintf("e_stw %s, %d(%s)", vleRegName(rs), disp, vleRegName(ra))
			return d, nil
		case 14:
			rs := int((w >> 21) & 0x1f)
			ra := int((w >> 16) & 0x1f)
			disp := irbuild.SignExtend(uint64(w&0xffff), 16)
			d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = vleStwu, "e_stwu", rs, ra, disp, 32
			d.text = fmt.Sprintf("e_stwu %s, %d(%s)", vleRegName(rs), disp, vleRegName(ra))
			return d, nil
		case 28:
			rd := int((w >> 21) & 0x1f)
			sub := (w >> 16) & 0x1f
			u16 := int64(w & 0xffff)
			switch sub {
			case 0x11:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = vleALUI, "e_or2i", core.OpOr, rd, rd, u16
				d.text = fmt.Sprintf("e_or2i %s, 0x%x", vleRegName(rd), u16)
				return d, nil
			case 0x19:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = vleALUI, "e_and2i", core.OpAnd, rd, rd, u16
				d.text = fmt.Sprintf("e_and2i %s, 0x%x", vleRegName(rd), u16)
				return d, nil
			case 0x15:
				d.kind, d.mnemonic, d.rs, d.imm = vleCmpI, "e_cmpi", rd, irbuild.SignExtend(uint64(w&0xffff), 16)
				d.text = fmt.Sprintf("e_cmpi %s, %d", vleRegName(rd), d.imm)
				return d, nil
			}
		case 30:
			if ((w >> 25) & 1) == 0 {
				bd24 := irbuild.SignExtend(uint64((w>>1)&0xffffff), 24) * 2
				d.target = uint64(int64(addr) + bd24)
				if (w & 1) != 0 {
					d.kind, d.mnemonic = vleBL, "e_bl"
				} else {
					d.kind, d.mnemonic = vleB, "e_b"
				}
				d.text = fmt.Sprintf("%s 0x%x", d.mnemonic, d.target)
				return d, nil
			}
			bo := (w >> 23) & 3
			bi := (w >> 16) & 0x1f
			bd15 := irbuild.SignExtend(uint64((w>>1)&0x7fff), 15) * 2
			d.target = uint64(int64(addr) + bd15)
			cn, cc := vleCond(bo, bi)
			d.kind, d.mnemonic, d.cond = vleBC, "e_"+cn, cc
			d.text = fmt.Sprintf("e_%s 0x%x", cn, d.target)
			return d, nil
		}
		return vleInsn{addr: addr, size: 4, raw: raw, kind: vleInvalid, mnemonic: "unknown32", text: fmt.Sprintf(".word 0x%08x", w)}, nil
	}

	// 16-bit PowerPC VLE instructions (`se_*`).
	raw := append([]byte(nil), buf[:2]...)
	d := vleInsn{addr: addr, size: 2, raw: raw}
	switch {
	case h0 == 0x4400:
		d.kind, d.mnemonic, d.text = vleNop, "se_nop", "se_nop"
		return d, nil
	case (h0 & 0xff00) == 0x4400:
		ry := vleReg(int((h0 >> 4) & 0xf))
		rx := vleReg(int(h0 & 0xf))
		d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = vleALU, "se_or", core.OpOr, rx, rx, ry
		d.text = fmt.Sprintf("se_or %s, %s", vleRegName(rx), vleRegName(ry))
		return d, nil
	case (h0 & 0xff00) == 0x4500:
		ry := vleReg(int((h0 >> 4) & 0xf))
		rx := vleReg(int(h0 & 0xf))
		d.kind, d.mnemonic, d.rd, d.rs, d.rt = vleAndc, "se_andc", rx, rx, ry
		d.text = fmt.Sprintf("se_andc %s, %s", vleRegName(rx), vleRegName(ry))
		return d, nil
	case (h0 & 0xff00) == 0x4600, (h0 & 0xff00) == 0x4700:
		ry := vleReg(int((h0 >> 4) & 0xf))
		rx := vleReg(int(h0 & 0xf))
		mn := "se_and"
		if (h0 & 0xff00) == 0x4700 {
			mn = "se_and."
		}
		d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = vleALU, mn, core.OpAnd, rx, rx, ry
		d.text = fmt.Sprintf("%s %s, %s", mn, vleRegName(rx), vleRegName(ry))
		return d, nil
	case (h0 & 0xfe00) == 0x2600:
		rx := vleReg(int(h0 & 0xf))
		oim5 := int64(((h0 >> 4) & 0x1f) + 1)
		d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = vleALUI, "se_subi.", core.OpSub, rx, rx, oim5
		d.text = fmt.Sprintf("se_subi. %s, %d", vleRegName(rx), oim5)
		return d, nil
	case (h0 & 0xfc00) == 0x6400:
		rx := vleReg(int(h0 & 0xf))
		ui5 := int64((h0 >> 4) & 0x1f)
		d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = vleALUI, "se_srawi", core.OpAShr, rx, rx, ui5
		d.text = fmt.Sprintf("se_srawi %s, %d", vleRegName(rx), ui5)
		return d, nil
	case (h0 & 0xfc00) == 0x6800:
		rx := vleReg(int(h0 & 0xf))
		ui5 := int64((h0 >> 4) & 0x1f)
		d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = vleALUI, "se_srwi", core.OpLShr, rx, rx, ui5
		d.text = fmt.Sprintf("se_srwi %s, %d", vleRegName(rx), ui5)
		return d, nil
	case (h0 & 0xfc00) == 0x6c00:
		rx := vleReg(int(h0 & 0xf))
		ui5 := int64((h0 >> 4) & 0x1f)
		d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = vleALUI, "se_slwi", core.OpShl, rx, rx, ui5
		d.text = fmt.Sprintf("se_slwi %s, %d", vleRegName(rx), ui5)
		return d, nil
	case h0 == 0x0004:
		d.kind, d.mnemonic, d.text = vleBlr, "se_blr", "se_blr"
		return d, nil
	case h0 == 0x0006:
		d.kind, d.mnemonic, d.text = vleBctr, "se_bctr", "se_bctr"
		return d, nil
	case (h0 & 0xff00) == 0x0100:
		ry := vleReg(int((h0 >> 4) & 0xf))
		rx := vleReg(int(h0 & 0xf))
		d.kind, d.mnemonic, d.rd, d.rs = vleMov, "se_mr", rx, ry
		d.text = fmt.Sprintf("se_mr %s, %s", vleRegName(rx), vleRegName(ry))
		return d, nil
	case (h0 & 0xff00) == 0x0400:
		ry := vleReg(int((h0 >> 4) & 0xf))
		rx := vleReg(int(h0 & 0xf))
		d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = vleALU, "se_add", core.OpAdd, rx, rx, ry
		d.text = fmt.Sprintf("se_add %s, %s", vleRegName(rx), vleRegName(ry))
		return d, nil
	case (h0 & 0xff00) == 0x0500:
		ry := vleReg(int((h0 >> 4) & 0xf))
		rx := vleReg(int(h0 & 0xf))
		d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = vleALU, "se_mullw", core.OpMul, rx, rx, ry
		d.text = fmt.Sprintf("se_mullw %s, %s", vleRegName(rx), vleRegName(ry))
		return d, nil
	case (h0 & 0xff00) == 0x0600:
		ry := vleReg(int((h0 >> 4) & 0xf))
		rx := vleReg(int(h0 & 0xf))
		d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = vleALU, "se_sub", core.OpSub, rx, rx, ry
		d.text = fmt.Sprintf("se_sub %s, %s", vleRegName(rx), vleRegName(ry))
		return d, nil
	case (h0 & 0xff00) == 0x0c00:
		ry := vleReg(int((h0 >> 4) & 0xf))
		rx := vleReg(int(h0 & 0xf))
		d.kind, d.mnemonic, d.rs, d.rt = vleCmp, "se_cmp", rx, ry
		d.text = fmt.Sprintf("se_cmp %s, %s", vleRegName(rx), vleRegName(ry))
		return d, nil
	case (h0 & 0xfe00) == 0x2000:
		rx := vleReg(int(h0 & 0xf))
		oim5 := int64(((h0 >> 4) & 0x1f) + 1)
		d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = vleALUI, "se_addi", core.OpAdd, rx, rx, oim5
		d.text = fmt.Sprintf("se_addi %s, %d", vleRegName(rx), oim5)
		return d, nil
	case (h0 & 0xfe00) == 0x2400:
		rx := vleReg(int(h0 & 0xf))
		oim5 := int64(((h0 >> 4) & 0x1f) + 1)
		d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = vleALUI, "se_subi", core.OpSub, rx, rx, oim5
		d.text = fmt.Sprintf("se_subi %s, %d", vleRegName(rx), oim5)
		return d, nil
	case (h0 & 0xfe00) == 0x2a00:
		rx := vleReg(int(h0 & 0xf))
		ui5 := int64((h0 >> 4) & 0x1f)
		d.kind, d.mnemonic, d.rs, d.imm = vleCmpI, "se_cmpi", rx, ui5
		d.text = fmt.Sprintf("se_cmpi %s, %d", vleRegName(rx), ui5)
		return d, nil
	case (h0 & 0xf800) == 0x4800:
		rx := vleReg(int(h0 & 0xf))
		ui7 := int64((h0 >> 4) & 0x7f)
		d.kind, d.mnemonic, d.rd, d.imm = vleLi, "se_li", rx, ui7
		d.text = fmt.Sprintf("se_li %s, %d", vleRegName(rx), ui7)
		return d, nil
	case (h0 & 0xf000) == 0xc000:
		sd4 := int64(((h0 >> 8) & 0xf) * 4)
		rx := vleReg(int((h0 >> 4) & 0xf))
		rz := vleReg(int(h0 & 0xf))
		d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width = vleLoad, "se_lwz", rz, rx, sd4, 32
		d.text = fmt.Sprintf("se_lwz %s, %d(%s)", vleRegName(rz), sd4, vleRegName(rx))
		return d, nil
	case (h0 & 0xf000) == 0xd000:
		sd4 := int64(((h0 >> 8) & 0xf) * 4)
		rx := vleReg(int((h0 >> 4) & 0xf))
		rz := vleReg(int(h0 & 0xf))
		d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = vleStore, "se_stw", rz, rx, sd4, 32
		d.text = fmt.Sprintf("se_stw %s, %d(%s)", vleRegName(rz), sd4, vleRegName(rx))
		return d, nil
	case (h0 & 0xfc00) == 0xe800:
		bd8 := irbuild.SignExtend(uint64(h0&0xff), 8) * 2
		d.target = uint64(int64(addr) + bd8)
		if (h0 & 0x0100) != 0 {
			d.kind, d.mnemonic = vleBL, "se_bl"
		} else {
			d.kind, d.mnemonic = vleB, "se_b"
		}
		d.text = fmt.Sprintf("%s 0x%x", d.mnemonic, d.target)
		return d, nil
	case (h0 & 0xf800) == 0xe000:
		bo := uint32((h0 >> 10) & 1)
		bi := uint32((h0 >> 8) & 3)
		bd8 := irbuild.SignExtend(uint64(h0&0xff), 8) * 2
		d.target = uint64(int64(addr) + bd8)
		cn, cc := vleCond(bo, bi)
		d.kind, d.mnemonic, d.cond = vleBC, "se_"+cn, cc
		d.text = fmt.Sprintf("se_%s 0x%x", cn, d.target)
		return d, nil
	}
	return vleInsn{addr: addr, size: 2, raw: raw, kind: vleInvalid, mnemonic: "unknown16", text: fmt.Sprintf(".short 0x%04x", h0)}, nil
}

func decodeVLERegion(ctx context.Context, request core.ParseRequest, b *irbuild.Builder) ([]vleInsn, error) {
	buf, err := irbuild.ReadAll(request.Reader)
	if err != nil {
		return nil, fmt.Errorf("ppc-vle: %w", err)
	}
	if len(buf) == 0 {
		return nil, nil
	}
	var insns []vleInsn
	for off := 0; off < len(buf); {
		if ctx != nil && (len(insns)&255) == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		addr := request.Address + uint64(off)
		ins, derr := decodeVLEOne(buf[off:], addr)
		if derr != nil {
			b.Diag("ppc-vle-decode-error", derr.Error())
			break
		}
		if ins.kind == vleInvalid {
			b.Diag("ppc-vle-unsupported-opcode", fmt.Sprintf("unsupported ppc-vle opcode at 0x%x: %s", addr, ins.text))
		}
		insns = append(insns, ins)
		off += ins.size
	}
	return insns, nil
}

func disassembleVLE(ctx context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	b := irbuild.New("ppc-vle", 32)
	insns, err := decodeVLERegion(ctx, request, b)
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

func parseVLE(ctx context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	b := irbuild.New("ppc-vle", 32)
	insns, err := decodeVLERegion(ctx, request, b)
	if err != nil {
		return nil, err
	}
	if len(insns) == 0 {
		return nil, fmt.Errorf("ppc-vle: no instructions decoded at 0x%x", request.Address)
	}

	addrs := make([]uint64, len(insns))
	targets := make([][]uint64, len(insns))
	terms := make([]bool, len(insns))
	for i, ins := range insns {
		addrs[i] = ins.addr
		switch ins.kind {
		case vleB, vleBC:
			targets[i] = []uint64{ins.target}
			terms[i] = true
		case vleBlr, vleBctr:
			terms[i] = true
		}
	}
	spans, blockIDs := irbuild.PartitionBlocks(addrs, targets, terms)

	prof := Profile32()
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
			case vleNop:
				b.Nop()
			case vleBlr:
				b.Return("r3")
			case vleBctr:
				b.Trap("ppc-vle.indirect-jump")
			case vleMov:
				b.WriteReg(vleRegName(ins.rd), b.ReadReg(vleRegName(ins.rs), 32))
			case vleLi, vleLis:
				b.WriteReg(vleRegName(ins.rd), b.ConstInt(ins.imm))
			case vleALU:
				b.WriteReg(vleRegName(ins.rd), b.Bin(ins.opcode, b.ReadReg(vleRegName(ins.rs), 32), b.ReadReg(vleRegName(ins.rt), 32)))
			case vleAndc:
				notRT := b.Bin(core.OpXor, b.ReadReg(vleRegName(ins.rt), 32), b.ConstInt(0xffffffff))
				b.WriteReg(vleRegName(ins.rd), b.Bin(core.OpAnd, b.ReadReg(vleRegName(ins.rs), 32), notRT))
			case vleALUI:
				b.WriteReg(vleRegName(ins.rd), b.Bin(ins.opcode, b.ReadReg(vleRegName(ins.rs), 32), b.ConstInt(ins.imm)))
			case vleCmp:
				b.WriteReg("cr0_lhs", b.ReadReg(vleRegName(ins.rs), 32))
				b.WriteReg("cr0_rhs", b.ReadReg(vleRegName(ins.rt), 32))
			case vleCmpI:
				b.WriteReg("cr0_lhs", b.ReadReg(vleRegName(ins.rs), 32))
				b.WriteReg("cr0_rhs", b.ConstInt(ins.imm))
			case vleLoad:
				ea := b.Bin(core.OpAdd, b.ReadReg(vleRegName(ins.rs), 32), b.ConstInt(ins.imm))
				b.WriteReg(vleRegName(ins.rd), b.Load(ea, ins.width))
			case vleStore:
				ea := b.Bin(core.OpAdd, b.ReadReg(vleRegName(ins.rs), 32), b.ConstInt(ins.imm))
				b.Store(ea, b.ReadReg(vleRegName(ins.rt), 32), ins.width)
			case vleStwu:
				ea := b.Bin(core.OpAdd, b.ReadReg(vleRegName(ins.rs), 32), b.ConstInt(ins.imm))
				b.Store(ea, b.ReadReg(vleRegName(ins.rt), 32), ins.width)
				b.WriteReg(vleRegName(ins.rs), ea)
			case vleBL:
				if rel, ok := irbuild.RelocAt(request.Relocations, ins.addr, uint32(ins.size)); ok && rel.Symbol != "" {
					b.CallSym(rel.Symbol)
				} else {
					b.CallAddr(ins.target)
				}
			case vleB:
				if dstBID, ok := blockIDs[ins.target]; ok {
					b.Jump(dstBID)
				} else {
					b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", ins.target))
					b.Trap("ppc-vle.bad-jump")
				}
			case vleBC:
				c := b.Compare(ins.cond, b.ReadReg("cr0_lhs", 32), b.ReadReg("cr0_rhs", 32))
				trueID, hasTrue := blockIDs[ins.target]
				falseID, hasFalse := blockIDs[nextAddr]
				if hasTrue && hasFalse {
					b.Branch(c, trueID, falseID)
				} else if hasFalse {
					b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", ins.target))
					b.Jump(falseID)
				} else {
					b.Trap("ppc-vle.bad-branch")
				}
			default:
				b.Trap("ppc-vle.unsupported")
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
			Frame:     prof.Frame(),
			Registers: prof.Registers(),
			Functions: []core.Function{fn},
		},
		Diagnostics: b.FinishDiags(),
	}
	if request.WithAssembly {
		if dis, derr := disassembleVLE(ctx, request); derr == nil && dis != nil {
			res.Assembly = dis.Text
		}
	}
	return res, nil
}

func discoverVLEBoundaries(reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	res, err := irbuild.DiscoverBoundaries(reader, hints, image, func(ctx context.Context, reg core.Region, data []byte) ([]uint64, []uint64) {
		var calls, prologues []uint64
		for off := 0; off < len(data); {
			if ctx != nil && (off&4095) == 0 && ctx.Err() != nil {
				return calls, prologues
			}
			addr := reg.Address + uint64(off)
			ins, derr := decodeVLEOne(data[off:], addr)
			if derr != nil {
				off += 2
				continue
			}
			if (ins.kind == vleStwu && ins.rs == 1 && ins.imm < 0) ||
				(ins.kind == vleALUI && ins.opcode == core.OpSub && ins.rd == 1 && ins.rs == 1 && ins.imm > 0) {
				prologues = append(prologues, addr)
			} else if ins.kind == vleBL {
				calls = append(calls, ins.target)
			}
			off += ins.size
		}
		return calls, prologues
	})
	if err != nil {
		return core.BoundaryResult{}, err
	}
	for i := range res.Functions {
		res.Functions[i].Mode = "vle"
	}
	return res, nil
}
