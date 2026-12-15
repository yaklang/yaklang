// Package csky parses 32-bit C-SKY V2 (CK807/CK810/CK860) mixed 16/32-bit
// machine code into LowIR.
package csky

import (
	"context"
	"encoding/binary"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/irbuild"
)

// Parser implements core.Parser, core.Disassembler, and core.BoundaryDiscoverer
// for 32-bit C-SKY V2 little-endian binaries and firmware.
type Parser struct{}

var (
	_ core.Parser                    = Parser{}
	_ core.Disassembler              = Parser{}
	_ core.BoundaryDiscoverer        = Parser{}
	_ core.ContextBoundaryDiscoverer = Parser{}
)

func (Parser) Kind() core.Architecture { return core.ArchCSKY }
func (Parser) Name() string            { return "csky" }
func (Parser) Available() bool         { return true }

// Facts describes the C-SKY V2 ABI: r0..r3 arguments, r0 return value,
// r14 stack pointer, r15 link register, r4..r11 callee-saved.
func (Parser) Facts() core.ArchFacts {
	return core.ArchFacts{
		Frame: core.FrameModel{
			StackPointer:  "r14",
			ReturnAddress: "r15",
			CalleeSaved:   []string{"r4", "r5", "r6", "r7", "r8", "r9", "r10", "r11"},
			StackGrowth:   -1,
		},
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingPlain,
			Width:     32,
			Arguments: []string{"r0", "r1", "r2", "r3"},
			Return:    "r0",
		},
	}
}

func (Parser) Check(target core.Target) error {
	if target.Architecture != core.ArchCSKY {
		return fmt.Errorf("wanted architecture %s, got %s", core.ArchCSKY, target.Architecture)
	}
	if target.Bits != 0 && target.Bits != 32 {
		return fmt.Errorf("csky requires 32-bit addresses, got %d", target.Bits)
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
	kindLrw
	kindBr
	kindBsr
	kindCondBr
	kindJmp
	kindJsr
	kindRts
)

type decodedInsn struct {
	addr     uint64
	size     int
	raw      []byte
	kind     insnKind
	mnemonic string
	text     string
	rd, rs   int
	rt       int
	imm      int64
	target   uint64
	opcode   core.Opcode
	cond     irbuild.CompareKind
	branchOn bool // true -> bt (c!=0), false -> bf (c==0)
	width    uint16
}

func rName(r int) string { return fmt.Sprintf("r%d", r&31) }

func decodeOne(buf []byte, addr uint64) (decodedInsn, error) {
	if len(buf) < 2 {
		return decodedInsn{}, fmt.Errorf("truncated csky instruction at 0x%x", addr)
	}
	h0 := binary.LittleEndian.Uint16(buf[:2])
	// C-SKY V2 encoding rule: top 2 bits == 11 indicates a 32-bit instruction.
	if (h0 & 0xc000) != 0xc000 {
		raw := append([]byte(nil), buf[:2]...)
		d := decodedInsn{addr: addr, size: 2, raw: raw}
		switch {
		case h0 == 0x6c03:
			d.kind, d.mnemonic, d.text = kindNop, "nop16", "nop16"
			return d, nil
		case h0 == 0x783c:
			d.kind, d.mnemonic, d.text = kindRts, "rts16", "rts16"
			return d, nil
		case (h0 & 0xffc3) == 0x7800:
			rs := int((h0 >> 2) & 0xf)
			d.kind, d.mnemonic, d.rs = kindJmp, "jmp16", rs
			d.text = fmt.Sprintf("jmp16 %s", rName(rs))
			return d, nil
		case (h0 & 0xffc3) == 0x7801:
			rs := int((h0 >> 2) & 0xf)
			d.kind, d.mnemonic, d.rs = kindJsr, "jsr16", rs
			d.text = fmt.Sprintf("jsr16 %s", rName(rs))
			return d, nil
		case (h0 & 0xfc03) == 0x6c00:
			rd := int((h0 >> 6) & 0xf)
			rs := int((h0 >> 2) & 0xf)
			d.kind, d.mnemonic, d.rd, d.rs = kindMov, "mov16", rd, rs
			d.text = fmt.Sprintf("mov16 %s, %s", rName(rd), rName(rs))
			return d, nil
		case (h0 & 0xf800) == 0x3000:
			rd := int((h0 >> 8) & 7)
			imm := int64(h0 & 0xff)
			d.kind, d.mnemonic, d.rd, d.imm = kindMovI, "movi16", rd, imm
			d.text = fmt.Sprintf("movi16 %s, %d", rName(rd), imm)
			return d, nil
		case (h0 & 0xf800) == 0x2000:
			rd := int((h0 >> 8) & 7)
			imm := int64(h0&0xff) + 1
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "addi16", core.OpAdd, rd, rd, imm
			d.text = fmt.Sprintf("addi16 %s, %d", rName(rd), imm)
			return d, nil
		case (h0 & 0xf800) == 0x2800:
			rd := int((h0 >> 8) & 7)
			imm := int64(h0&0xff) + 1
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "subi16", core.OpSub, rd, rd, imm
			d.text = fmt.Sprintf("subi16 %s, %d", rName(rd), imm)
			return d, nil
		case (h0 & 0xfe03) == 0x1400: // subi16 sp, imm*4
			imm := int64(((h0 >> 2) & 0x7f) * 4)
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "subi16", core.OpSub, 14, 14, imm
			d.text = fmt.Sprintf("subi16 r14, %d", imm)
			return d, nil
		case (h0 & 0xfe03) == 0x1401: // addi16 sp, imm*4
			imm := int64(((h0 >> 2) & 0x7f) * 4)
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "addi16", core.OpAdd, 14, 14, imm
			d.text = fmt.Sprintf("addi16 r14, %d", imm)
			return d, nil
		case (h0 & 0xfc00) == 0x6000:
			rd := int((h0 >> 6) & 0xf)
			rs := int((h0 >> 2) & 0xf)
			if (h0 & 3) == 0 {
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "addu16", core.OpAdd, rd, rd, rs
				d.text = fmt.Sprintf("addu16 %s, %s", rName(rd), rName(rs))
				return d, nil
			}
			if (h0 & 3) == 2 {
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "subu16", core.OpSub, rd, rd, rs
				d.text = fmt.Sprintf("subu16 %s, %s", rName(rd), rName(rs))
				return d, nil
			}
		case (h0 & 0xfc00) == 0x6400:
			rd := int((h0 >> 6) & 0xf)
			rs := int((h0 >> 2) & 0xf)
			switch h0 & 3 {
			case 0:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "and16", core.OpAnd, rd, rd, rs
			case 2:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "or16", core.OpOr, rd, rd, rs
			case 3:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "xor16", core.OpXor, rd, rd, rs
			}
			if d.kind != kindInvalid {
				d.text = fmt.Sprintf("%s %s, %s", d.mnemonic, rName(rd), rName(rs))
				return d, nil
			}
		case (h0 & 0xfc03) == 0x7c01:
			rd := int((h0 >> 6) & 0xf)
			rs := int((h0 >> 2) & 0xf)
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "mult16", core.OpMul, rd, rd, rs
			d.text = fmt.Sprintf("mult16 %s, %s", rName(rd), rName(rs))
			return d, nil
		case (h0 & 0xf800) == 0x4000:
			rd := int((h0 >> 8) & 7)
			rs := int((h0 >> 5) & 7)
			imm := int64(h0 & 0x1f)
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "lsli16", core.OpShl, rd, rs, imm
			d.text = fmt.Sprintf("lsli16 %s, %s, %d", rName(rd), rName(rs), imm)
			return d, nil
		case (h0 & 0xf800) == 0x4800:
			rd := int((h0 >> 8) & 7)
			rs := int((h0 >> 5) & 7)
			imm := int64(h0 & 0x1f)
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "lsri16", core.OpLShr, rd, rs, imm
			d.text = fmt.Sprintf("lsri16 %s, %s, %d", rName(rd), rName(rs), imm)
			return d, nil
		case (h0 & 0xfc00) == 0x6800:
			rx := int((h0 >> 6) & 0xf)
			ry := int((h0 >> 2) & 0xf)
			switch h0 & 3 {
			case 0:
				d.kind, d.mnemonic, d.cond, d.rs, d.rt = kindCmp, "cmpne16", irbuild.CmpNE, rx, ry
			case 1:
				d.kind, d.mnemonic, d.cond, d.rs, d.rt = kindCmp, "cmplt16", irbuild.CmpSLT, rx, ry
			case 2:
				d.kind, d.mnemonic, d.cond, d.rs, d.rt = kindCmp, "cmphs16", irbuild.CmpUGE, rx, ry
			}
			if d.kind != kindInvalid {
				d.text = fmt.Sprintf("%s %s, %s", d.mnemonic, rName(rx), rName(ry))
				return d, nil
			}
		case (h0 & 0xf000) == 0x8000:
			rx := int((h0 >> 8) & 7)
			rz := int((h0 >> 5) & 7)
			disp := int64((h0 & 0x1f) * 4)
			d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width = kindLoad, "ld16.w", rz, rx, disp, 32
			d.text = fmt.Sprintf("ld16.w %s, (%s, %d)", rName(rz), rName(rx), disp)
			return d, nil
		case (h0 & 0xf000) == 0xa000:
			rx := int((h0 >> 8) & 7)
			rz := int((h0 >> 5) & 7)
			disp := int64((h0 & 0x1f) * 4)
			d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = kindStore, "st16.w", rz, rx, disp, 32
			d.text = fmt.Sprintf("st16.w %s, (%s, %d)", rName(rz), rName(rx), disp)
			return d, nil
		case (h0 & 0xfc00) == 0x0400:
			d.target = uint64(int64(addr) + irbuild.SignExtend(uint64(h0&0x3ff), 10)*2)
			d.kind, d.mnemonic = kindBr, "br16"
			d.text = fmt.Sprintf("br16 0x%x", d.target)
			return d, nil
		case (h0 & 0xfc00) == 0x0800:
			d.target = uint64(int64(addr) + irbuild.SignExtend(uint64(h0&0x3ff), 10)*2)
			d.kind, d.mnemonic, d.branchOn = kindCondBr, "bt16", true
			d.text = fmt.Sprintf("bt16 0x%x", d.target)
			return d, nil
		case (h0 & 0xfc00) == 0x0c00:
			d.target = uint64(int64(addr) + irbuild.SignExtend(uint64(h0&0x3ff), 10)*2)
			d.kind, d.mnemonic, d.branchOn = kindCondBr, "bf16", false
			d.text = fmt.Sprintf("bf16 0x%x", d.target)
			return d, nil
		}
		return decodedInsn{addr: addr, size: 2, raw: raw, kind: kindInvalid, mnemonic: "unknown16", text: fmt.Sprintf(".short 0x%04x", h0)}, nil
	}

	// 32-bit C-SKY V2 instruction: high halfword first in memory.
	if len(buf) < 4 {
		return decodedInsn{}, fmt.Errorf("truncated 32-bit csky instruction at 0x%x", addr)
	}
	h1 := binary.LittleEndian.Uint16(buf[2:4])
	w := (uint32(h0) << 16) | uint32(h1)
	raw := append([]byte(nil), buf[:4]...)
	d := decodedInsn{addr: addr, size: 4, raw: raw}
	op6 := (w >> 26) & 0x3f

	switch op6 {
	case 0x3a:
		sub := (w >> 16) & 0x3ff
		switch sub {
		case 0x000:
			d.target = uint64(int64(addr) + irbuild.SignExtend(uint64(w&0xffff), 16)*2)
			d.kind, d.mnemonic = kindBr, "br32"
			d.text = fmt.Sprintf("br32 0x%x", d.target)
			return d, nil
		case 0x200:
			d.target = uint64(int64(addr) + irbuild.SignExtend(uint64(w&0xffff), 16)*2)
			d.kind, d.mnemonic, d.branchOn = kindCondBr, "bt32", true
			d.text = fmt.Sprintf("bt32 0x%x", d.target)
			return d, nil
		case 0x280:
			d.target = uint64(int64(addr) + irbuild.SignExtend(uint64(w&0xffff), 16)*2)
			d.kind, d.mnemonic, d.branchOn = kindCondBr, "bf32", false
			d.text = fmt.Sprintf("bf32 0x%x", d.target)
			return d, nil
		}
		if ((w >> 21) & 0x1f) == 0x1e {
			d.target = uint64(int64(addr) + irbuild.SignExtend(uint64(w&0x1fffff), 21)*2)
			d.kind, d.mnemonic = kindBsr, "bsr32"
			d.text = fmt.Sprintf("bsr32 0x%x", d.target)
			return d, nil
		}
		if ((w >> 21) & 0x1f) == 0x1f {
			rs := int((w >> 16) & 0x1f)
			switch (w >> 10) & 0x3f {
			case 0x00:
				d.kind, d.mnemonic, d.rs = kindJmp, "jmp32", rs
				d.text = fmt.Sprintf("jmp32 %s", rName(rs))
				return d, nil
			case 0x01:
				d.kind, d.mnemonic, d.rs = kindJsr, "jsr32", rs
				d.text = fmt.Sprintf("jsr32 %s", rName(rs))
				return d, nil
			}
		}
	case 0x3b:
		sub := (w >> 21) & 0x1f
		rd := int((w >> 16) & 0x1f)
		imm16 := int64(w & 0xffff)
		switch sub {
		case 0x00:
			d.kind, d.mnemonic, d.rd, d.imm = kindMovI, "movi32", rd, imm16
			d.text = fmt.Sprintf("movi32 %s, 0x%x", rName(rd), imm16)
			return d, nil
		case 0x01:
			d.kind, d.mnemonic, d.rd, d.imm = kindMovI, "movih32", rd, imm16<<16
			d.text = fmt.Sprintf("movih32 %s, 0x%x", rName(rd), imm16)
			return d, nil
		case 0x04: // lrw32 rD, [pc + imm16*4]
			d.target = (addr & ^uint64(3)) + uint64(imm16*4)
			d.kind, d.mnemonic, d.rd = kindLrw, "lrw32", rd
			d.text = fmt.Sprintf("lrw32 %s, 0x%x", rName(rd), d.target)
			return d, nil
		}
	case 0x39:
		rd := int((w >> 21) & 0x1f)
		rs := int((w >> 16) & 0x1f)
		sub := (w >> 12) & 0xf
		imm := int64(w&0xfff) + 1
		switch sub {
		case 0:
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "addi32", core.OpAdd, rd, rs, imm
			d.text = fmt.Sprintf("addi32 %s, %s, %d", rName(rd), rName(rs), imm)
			return d, nil
		case 1:
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "subi32", core.OpSub, rd, rs, imm
			d.text = fmt.Sprintf("subi32 %s, %s, %d", rName(rd), rName(rs), imm)
			return d, nil
		case 4:
			d.kind, d.mnemonic, d.cond, d.rs, d.imm = kindCmpI, "cmpnei32", irbuild.CmpNE, rs, int64(w&0xfff)
			d.text = fmt.Sprintf("cmpnei32 %s, %d", rName(rs), d.imm)
			return d, nil
		case 5:
			d.kind, d.mnemonic, d.cond, d.rs, d.imm = kindCmpI, "cmplti32", irbuild.CmpSLT, rs, int64(w&0xfff)
			d.text = fmt.Sprintf("cmplti32 %s, %d", rName(rs), d.imm)
			return d, nil
		}
	case 0x31:
		rs1 := int((w >> 16) & 0x1f)
		rs2 := int((w >> 21) & 0x1f)
		rd := int(w & 0x1f)
		fn := (w >> 5) & 0x3ff
		switch fn {
		case 0x001:
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "addu32", core.OpAdd, rd, rs1, rs2
		case 0x004:
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "subu32", core.OpSub, rd, rs1, rs2
		case 0x021:
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "mult32", core.OpMul, rd, rs1, rs2
		case 0x081:
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "and32", core.OpAnd, rd, rs1, rs2
		case 0x084:
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "or32", core.OpOr, rd, rs1, rs2
		case 0x085:
			d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "xor32", core.OpXor, rd, rs1, rs2
		case 0x0c1:
			d.kind, d.mnemonic, d.cond, d.rs, d.rt = kindCmp, "cmpne32", irbuild.CmpNE, rs1, rs2
		case 0x0c2:
			d.kind, d.mnemonic, d.cond, d.rs, d.rt = kindCmp, "cmplt32", irbuild.CmpSLT, rs1, rs2
		}
		if d.kind != kindInvalid {
			if d.kind == kindCmp {
				d.text = fmt.Sprintf("%s %s, %s", d.mnemonic, rName(rs1), rName(rs2))
			} else {
				d.text = fmt.Sprintf("%s %s, %s, %s", d.mnemonic, rName(rd), rName(rs1), rName(rs2))
			}
			return d, nil
		}
	case 0x36:
		if ((w >> 12) & 0xf) == 2 {
			rd := int((w >> 21) & 0x1f)
			rs := int((w >> 16) & 0x1f)
			disp := int64((w & 0xfff) * 4)
			d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width = kindLoad, "ld32.w", rd, rs, disp, 32
			d.text = fmt.Sprintf("ld32.w %s, (%s, %d)", rName(rd), rName(rs), disp)
			return d, nil
		}
	case 0x37:
		if ((w >> 12) & 0xf) == 2 {
			rt := int((w >> 21) & 0x1f)
			rs := int((w >> 16) & 0x1f)
			disp := int64((w & 0xfff) * 4)
			d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = kindStore, "st32.w", rt, rs, disp, 32
			d.text = fmt.Sprintf("st32.w %s, (%s, %d)", rName(rt), rName(rs), disp)
			return d, nil
		}
	}
	return decodedInsn{addr: addr, size: 4, raw: raw, kind: kindInvalid, mnemonic: "unknown32", text: fmt.Sprintf(".word 0x%08x", w)}, nil
}

func decodeRegion(ctx context.Context, request core.ParseRequest, b *irbuild.Builder) ([]decodedInsn, error) {
	buf, err := irbuild.ReadAll(request.Reader)
	if err != nil {
		return nil, fmt.Errorf("csky: %w", err)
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
			b.Diag("csky-decode-error", derr.Error())
			break
		}
		if ins.kind == kindInvalid {
			b.Diag("csky-unsupported-opcode", fmt.Sprintf("unsupported csky opcode at 0x%x: %s", addr, ins.text))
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
	b := irbuild.New("csky", 32)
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
	b := irbuild.New("csky", 32)
	insns, err := decodeRegion(ctx, request, b)
	if err != nil {
		return nil, err
	}
	if len(insns) == 0 {
		return nil, fmt.Errorf("csky: no instructions decoded at 0x%x", request.Address)
	}

	addrs := make([]uint64, len(insns))
	targets := make([][]uint64, len(insns))
	terms := make([]bool, len(insns))
	for i, ins := range insns {
		addrs[i] = ins.addr
		switch ins.kind {
		case kindBr, kindCondBr:
			targets[i] = []uint64{ins.target}
			terms[i] = true
		case kindRts, kindJmp:
			terms[i] = true
		}
	}
	spans, blockIDs := irbuild.PartitionBlocks(addrs, targets, terms)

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
			case kindRts:
				b.Return("r0")
			case kindJmp:
				if ins.rs == 15 {
					b.Return("r0")
				} else {
					b.Trap("csky.indirect-jump")
				}
			case kindJsr:
				b.CallVal(b.ReadReg(rName(ins.rs), 32))
			case kindBsr:
				if rel, ok := irbuild.RelocAt(request.Relocations, ins.addr, uint32(ins.size)); ok && rel.Symbol != "" {
					b.CallSym(rel.Symbol)
				} else {
					b.CallAddr(ins.target)
				}
			case kindMov:
				b.WriteReg(rName(ins.rd), b.ReadReg(rName(ins.rs), 32))
			case kindMovI:
				b.WriteReg(rName(ins.rd), b.ConstInt(ins.imm))
			case kindALU:
				b.WriteReg(rName(ins.rd), b.Bin(ins.opcode, b.ReadReg(rName(ins.rs), 32), b.ReadReg(rName(ins.rt), 32)))
			case kindALUI:
				b.WriteReg(rName(ins.rd), b.Bin(ins.opcode, b.ReadReg(rName(ins.rs), 32), b.ConstInt(ins.imm)))
			case kindCmp, kindCmpI:
				rhs := b.ConstInt(ins.imm)
				if ins.kind == kindCmp {
					rhs = b.ReadReg(rName(ins.rt), 32)
				}
				c := b.Compare(ins.cond, b.ReadReg(rName(ins.rs), 32), rhs)
				b.WriteReg("c", b.ZExt(c, 32))
			case kindLrw:
				if rel, ok := irbuild.RelocAt(request.Relocations, ins.addr, uint32(ins.size)); ok && rel.Value != 0 {
					b.WriteReg(rName(ins.rd), b.Const(rel.Value, 32))
				} else if word, ok := irbuild.ReadMem32(request, ins.target, false); ok {
					b.WriteReg(rName(ins.rd), b.Const(uint64(word), 32))
				} else {
					b.WriteReg(rName(ins.rd), b.Load(b.Const(ins.target, 32), 32))
				}
			case kindLoad:
				ea := b.Bin(core.OpAdd, b.ReadReg(rName(ins.rs), 32), b.ConstInt(ins.imm))
				b.WriteReg(rName(ins.rd), b.Load(ea, ins.width))
			case kindStore:
				ea := b.Bin(core.OpAdd, b.ReadReg(rName(ins.rs), 32), b.ConstInt(ins.imm))
				b.Store(ea, b.ReadReg(rName(ins.rt), 32), ins.width)
			case kindBr:
				if dstBID, ok := blockIDs[ins.target]; ok {
					b.Jump(dstBID)
				} else {
					b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", ins.target))
					b.Trap("csky.bad-jump")
				}
			case kindCondBr:
				cVal := b.ReadReg("c", 32)
				cmpKind := irbuild.CmpNE
				if !ins.branchOn {
					cmpKind = irbuild.CmpEQ
				}
				cond := b.Compare(cmpKind, cVal, b.Const(0, 32))
				trueID, hasTrue := blockIDs[ins.target]
				falseID, hasFalse := blockIDs[nextAddr]
				if hasTrue && hasFalse {
					b.Branch(cond, trueID, falseID)
				} else if hasFalse {
					b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", ins.target))
					b.Jump(falseID)
				} else {
					b.Trap("csky.bad-branch")
				}
			default:
				b.Trap("csky.unsupported")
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
			if ins.kind == kindALUI && ins.opcode == core.OpSub && ins.rd == 14 && ins.rs == 14 && ins.imm > 0 {
				prologues = append(prologues, addr)
			} else if ins.kind == kindBsr {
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
