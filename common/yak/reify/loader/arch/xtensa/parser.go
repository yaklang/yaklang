// Package xtensa parses 32-bit Xtensa (ESP8266, ESP32/S2/S3) machine code
// into LowIR, supporting mixed 16/24-bit Code Density instructions, windowed
// and Call0 ABIs, and PC-relative l32r literal pool loads.
package xtensa

import (
	"context"
	"encoding/binary"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/irbuild"
)

// Parser implements core.Parser, core.Disassembler, and core.BoundaryDiscoverer
// for 32-bit Xtensa little-endian binaries and firmware.
type Parser struct{}

var (
	_ core.Parser                    = Parser{}
	_ core.Disassembler              = Parser{}
	_ core.BoundaryDiscoverer        = Parser{}
	_ core.ContextBoundaryDiscoverer = Parser{}
)

func (Parser) Kind() core.Architecture { return core.ArchXtensa }
func (Parser) Name() string            { return "xtensa" }
func (Parser) Available() bool         { return true }

// Facts describes the Xtensa calling convention (callee view a2..a7 args,
// a2 return, a1 stack pointer, a0 return address).
func (Parser) Facts() core.ArchFacts {
	return core.ArchFacts{
		Frame: core.FrameModel{
			StackPointer:  "a1",
			ReturnAddress: "a0",
			CalleeSaved:   []string{"a12", "a13", "a14", "a15"},
			StackGrowth:   -1,
		},
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingPlain,
			Width:     32,
			Arguments: []string{"a2", "a3", "a4", "a5", "a6", "a7"},
			Return:    "a2",
		},
	}
}

func (Parser) Check(target core.Target) error {
	if target.Architecture != core.ArchXtensa {
		return fmt.Errorf("wanted architecture %s, got %s", core.ArchXtensa, target.Architecture)
	}
	if target.Bits != 0 && target.Bits != 32 {
		return fmt.Errorf("xtensa requires 32-bit addresses, got %d", target.Bits)
	}
	return nil
}

type insnKind int

const (
	kindInvalid insnKind = iota
	kindNop
	kindIll
	kindEntry
	kindRet
	kindRetw
	kindCall
	kindCallX
	kindJ
	kindJX
	kindBranch
	kindBranchZ
	kindMov
	kindMovI
	kindAdd
	kindAddI
	kindSub
	kindAddX
	kindSubX
	kindNeg
	kindAbs
	kindMul
	kindAnd
	kindOr
	kindXor
	kindSlli
	kindSrli
	kindSrai
	kindLoad
	kindStore
	kindL32R
	kindIntrinsic
)

type decodedInsn struct {
	addr     uint64
	size     int
	raw      []byte
	kind     insnKind
	mnemonic string
	text     string
	rd       int
	rs       int
	rt       int
	imm      int64
	target   uint64
	cond     irbuild.CompareKind
	width    uint16
	signed   bool
	winInc   int // 0, 4, 8, or 12 for call/callx
}

func regName(r int) string { return fmt.Sprintf("a%d", r&15) }

func decodeOne(buf []byte, addr uint64) (decodedInsn, error) {
	if len(buf) == 0 {
		return decodedInsn{}, fmt.Errorf("empty input at 0x%x", addr)
	}
	b0 := buf[0]
	op0 := b0 & 0x0f

	// Code Density 16-bit narrow instructions: op0 in [0x8..0xd].
	if op0 >= 0x8 && op0 <= 0xd {
		if len(buf) < 2 {
			return decodedInsn{}, fmt.Errorf("truncated 16-bit xtensa instruction at 0x%x", addr)
		}
		b1 := buf[1]
		t := int((b0 >> 4) & 0x0f)
		s := int(b1 & 0x0f)
		r := int((b1 >> 4) & 0x0f)
		raw := append([]byte(nil), buf[:2]...)
		d := decodedInsn{addr: addr, size: 2, raw: raw}
		switch op0 {
		case 0x8: // l32i.n aT, aS, r*4
			imm := int64(r * 4)
			d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width = kindLoad, "l32i.n", t, s, imm, 32
			d.text = fmt.Sprintf("l32i.n %s, %s, %d", regName(t), regName(s), imm)
			return d, nil
		case 0x9: // s32i.n aT, aS, r*4
			imm := int64(r * 4)
			d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = kindStore, "s32i.n", t, s, imm, 32
			d.text = fmt.Sprintf("s32i.n %s, %s, %d", regName(t), regName(s), imm)
			return d, nil
		case 0xa: // add.n aR, aS, aT
			d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindAdd, "add.n", r, s, t
			d.text = fmt.Sprintf("add.n %s, %s, %s", regName(r), regName(s), regName(t))
			return d, nil
		case 0xb: // addi.n aR, aS, imm (0 -> -1)
			imm := int64(t)
			if t == 0 {
				imm = -1
			}
			d.kind, d.mnemonic, d.rd, d.rs, d.imm = kindAddI, "addi.n", r, s, imm
			d.text = fmt.Sprintf("addi.n %s, %s, %d", regName(r), regName(s), imm)
			return d, nil
		case 0xc:
			if t < 8 {
				imm := int64(((t & 7) << 4) | r)
				if imm >= 96 {
					imm -= 128
				}
				d.kind, d.mnemonic, d.rd, d.imm = kindMovI, "movi.n", s, imm
				d.text = fmt.Sprintf("movi.n %s, %d", regName(s), imm)
				return d, nil
			}
			off := uint64(((t & 3) << 4) | r)
			target := addr + 4 + off
			d.kind, d.rs, d.target = kindBranchZ, s, target
			if t < 12 {
				d.mnemonic, d.cond = "beqz.n", irbuild.CmpEQ
			} else {
				d.mnemonic, d.cond = "bnez.n", irbuild.CmpNE
			}
			d.text = fmt.Sprintf("%s %s, 0x%x", d.mnemonic, regName(s), target)
			return d, nil
		case 0xd:
			if r == 0 {
				d.kind, d.mnemonic, d.rd, d.rs = kindMov, "mov.n", t, s
				d.text = fmt.Sprintf("mov.n %s, %s", regName(t), regName(s))
				return d, nil
			}
			if r == 15 {
				switch t {
				case 0:
					d.kind, d.mnemonic, d.text = kindRet, "ret.n", "ret.n"
					return d, nil
				case 1:
					d.kind, d.mnemonic, d.text = kindRetw, "retw.n", "retw.n"
					return d, nil
				case 3:
					d.kind, d.mnemonic, d.text = kindNop, "nop.n", "nop.n"
					return d, nil
				case 6:
					d.kind, d.mnemonic, d.text = kindIll, "ill.n", "ill.n"
					return d, nil
				}
			}
		}
		return decodedInsn{addr: addr, size: 2, raw: raw, kind: kindInvalid, mnemonic: "unknown.n", text: fmt.Sprintf(".short 0x%04x", binary.LittleEndian.Uint16(raw))}, nil
	}

	// Standard 24-bit instructions: op0 in [0x0..0x7]; reserved op0 in [0xe..0xf].
	if op0 > 0x7 {
		return decodedInsn{
			addr: addr, size: 1, raw: []byte{b0},
			kind: kindInvalid, mnemonic: "reserved", text: fmt.Sprintf(".byte 0x%02x", b0),
		}, nil
	}
	if len(buf) < 3 {
		return decodedInsn{}, fmt.Errorf("truncated 24-bit xtensa instruction at 0x%x", addr)
	}
	w := uint32(buf[0]) | uint32(buf[1])<<8 | uint32(buf[2])<<16
	t := int((w >> 4) & 0xf)
	s := int((w >> 8) & 0xf)
	r := int((w >> 12) & 0xf)
	op1 := int((w >> 16) & 0xf)
	op2 := int((w >> 20) & 0xf)
	raw := append([]byte(nil), buf[:3]...)
	d := decodedInsn{addr: addr, size: 3, raw: raw}

	switch op0 {
	case 0x0:
		if op2 == 0x0 && op1 == 0x0 && r == 0x0 {
			m := (t >> 2) & 3
			n := t & 3
			if m == 0 && n == 0 && s == 0 {
				d.kind, d.mnemonic, d.text = kindIll, "ill", "ill"
				return d, nil
			}
			if m == 2 {
				switch n {
				case 0:
					d.kind, d.mnemonic, d.text = kindRet, "ret", "ret"
					return d, nil
				case 1:
					d.kind, d.mnemonic, d.text = kindRetw, "retw", "retw"
					return d, nil
				case 2:
					d.kind, d.mnemonic, d.rs = kindJX, "jx", s
					d.text = fmt.Sprintf("jx %s", regName(s))
					return d, nil
				}
			}
			if m == 3 {
				d.kind, d.rs, d.winInc = kindCallX, s, n*4
				d.mnemonic = fmt.Sprintf("callx%d", d.winInc)
				d.text = fmt.Sprintf("%s %s", d.mnemonic, regName(s))
				return d, nil
			}
		}
		if op2 == 0x0 {
			if op1 == 0x2 && r == 0x0 && s == 0x0 {
				var mn string
				switch t {
				case 0x0:
					mn = "isync"
				case 0x1:
					mn = "rsync"
				case 0x2:
					mn = "esync"
				case 0x3:
					mn = "dsync"
				case 0xc:
					mn = "memw"
				case 0xd:
					mn = "extw"
				case 0xf:
					d.kind, d.mnemonic, d.text = kindNop, "nop", "nop"
					return d, nil
				}
				if mn != "" {
					d.kind, d.mnemonic, d.text = kindIntrinsic, mn, mn
					return d, nil
				}
			}
		}
		if op1 == 0x0 {
			switch op2 {
			case 0x1:
				d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindAnd, "and", r, s, t
				d.text = fmt.Sprintf("and %s, %s, %s", regName(r), regName(s), regName(t))
				return d, nil
			case 0x2:
				d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindOr, "or", r, s, t
				d.text = fmt.Sprintf("or %s, %s, %s", regName(r), regName(s), regName(t))
				return d, nil
			case 0x3:
				d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindXor, "xor", r, s, t
				d.text = fmt.Sprintf("xor %s, %s, %s", regName(r), regName(s), regName(t))
				return d, nil
			case 0x6:
				if s == 0 {
					d.kind, d.mnemonic, d.rd, d.rs = kindNeg, "neg", r, t
					d.text = fmt.Sprintf("neg %s, %s", regName(r), regName(t))
					return d, nil
				}
				if s == 1 {
					d.kind, d.mnemonic, d.rd, d.rs = kindAbs, "abs", r, t
					d.text = fmt.Sprintf("abs %s, %s", regName(r), regName(t))
					return d, nil
				}
			case 0x8:
				d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindAdd, "add", r, s, t
				d.text = fmt.Sprintf("add %s, %s, %s", regName(r), regName(s), regName(t))
				return d, nil
			case 0x9, 0xa, 0xb:
				sh := int64(op2 - 0x8)
				mn := fmt.Sprintf("addx%d", 1<<sh)
				d.kind, d.mnemonic, d.rd, d.rs, d.rt, d.imm = kindAddX, mn, r, s, t, sh
				d.text = fmt.Sprintf("%s %s, %s, %s", mn, regName(r), regName(s), regName(t))
				return d, nil
			case 0xc:
				d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindSub, "sub", r, s, t
				d.text = fmt.Sprintf("sub %s, %s, %s", regName(r), regName(s), regName(t))
				return d, nil
			case 0xd, 0xe, 0xf:
				sh := int64(op2 - 0xc)
				mn := fmt.Sprintf("subx%d", 1<<sh)
				d.kind, d.mnemonic, d.rd, d.rs, d.rt, d.imm = kindSubX, mn, r, s, t, sh
				d.text = fmt.Sprintf("%s %s, %s, %s", mn, regName(r), regName(s), regName(t))
				return d, nil
			}
		}
		if op1 == 0x2 && op2 == 0x8 {
			d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindMul, "mull", r, s, t
			d.text = fmt.Sprintf("mull %s, %s, %s", regName(r), regName(s), regName(t))
			return d, nil
		}
		if op1 == 0x1 {
			switch op2 {
			case 0x6: // xsr aT, sr
				sr := (r << 4) | s
				d.kind, d.mnemonic, d.rd, d.imm = kindIntrinsic, "xsr", t, int64(sr)
				d.text = fmt.Sprintf("xsr %s, %d", regName(t), sr)
				return d, nil
			case 0x8: // src aR, aS, aT
				d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindIntrinsic, "src", r, s, t
				d.text = fmt.Sprintf("src %s, %s, %s", regName(r), regName(s), regName(t))
				return d, nil
			case 0x9: // srl aR, aT
				d.kind, d.mnemonic, d.rd, d.rs = kindIntrinsic, "srl", r, t
				d.text = fmt.Sprintf("srl %s, %s", regName(r), regName(t))
				return d, nil
			case 0xa: // sll aR, aS
				d.kind, d.mnemonic, d.rd, d.rs = kindIntrinsic, "sll", r, s
				d.text = fmt.Sprintf("sll %s, %s", regName(r), regName(s))
				return d, nil
			case 0xb: // sra aR, aT
				d.kind, d.mnemonic, d.rd, d.rs = kindIntrinsic, "sra", r, t
				d.text = fmt.Sprintf("sra %s, %s", regName(r), regName(t))
				return d, nil
			}
			switch op2 & 0xe {
			case 0x0: // slli aR, aS, sa
				sa := int64(32 - (((op2 & 1) << 4) | t))
				d.kind, d.mnemonic, d.rd, d.rs, d.imm = kindSlli, "slli", r, s, sa
				d.text = fmt.Sprintf("slli %s, %s, %d", regName(r), regName(s), sa)
				return d, nil
			case 0x2: // srai aR, aT, sa
				sa := int64(((op2 & 1) << 4) | s)
				d.kind, d.mnemonic, d.rd, d.rs, d.imm = kindSrai, "srai", r, t, sa
				d.text = fmt.Sprintf("srai %s, %s, %d", regName(r), regName(t), sa)
				return d, nil
			case 0x4: // srli aR, aT, s
				if op2 == 0x4 {
					d.kind, d.mnemonic, d.rd, d.rs, d.imm = kindSrli, "srli", r, t, int64(s)
					d.text = fmt.Sprintf("srli %s, %s, %d", regName(r), regName(t), s)
					return d, nil
				}
			}
		}
		if op1 == 0x3 {
			switch op2 {
			case 0x0: // rsr aT, sr
				sr := (r << 4) | s
				d.kind, d.mnemonic, d.rd, d.imm = kindIntrinsic, "rsr", t, int64(sr)
				d.text = fmt.Sprintf("rsr %s, %d", regName(t), sr)
				return d, nil
			case 0x1: // wsr aT, sr
				sr := (r << 4) | s
				d.kind, d.mnemonic, d.rs, d.imm = kindIntrinsic, "wsr", t, int64(sr)
				d.text = fmt.Sprintf("wsr %s, %d", regName(t), sr)
				return d, nil
			case 0x8, 0x9, 0xa, 0xb:
				names := [4]string{"moveqz", "movnez", "movltz", "movgez"}
				mn := names[op2-0x8]
				d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindIntrinsic, mn, r, s, t
				d.text = fmt.Sprintf("%s %s, %s, %s", mn, regName(r), regName(s), regName(t))
				return d, nil
			}
		}
		if op1 == 0x4 || op1 == 0x5 {
			if op1 == 0x4 && r == 0x0 && op2 <= 0x4 {
				// Shift-amount setup: ssr, ssl, ssa8l, ssai
				switch op2 {
				case 0x0:
					d.kind, d.mnemonic, d.rs = kindIntrinsic, "ssr", s
					d.text = fmt.Sprintf("ssr %s", regName(s))
					return d, nil
				case 0x1:
					d.kind, d.mnemonic, d.rs = kindIntrinsic, "ssl", s
					d.text = fmt.Sprintf("ssl %s", regName(s))
					return d, nil
				case 0x2:
					d.kind, d.mnemonic, d.rs = kindIntrinsic, "ssa8l", s
					d.text = fmt.Sprintf("ssa8l %s", regName(s))
					return d, nil
				case 0x4:
					sa := ((t & 1) << 4) | s
					d.kind, d.mnemonic, d.imm = kindIntrinsic, "ssai", int64(sa)
					d.text = fmt.Sprintf("ssai %d", sa)
					return d, nil
				}
			}
			// extui aR, aT, shiftimm, maskimm
			sh := ((op1 & 1) << 4) | s
			mask := op2 + 1
			d.kind, d.mnemonic, d.rd, d.rs, d.imm = kindIntrinsic, "extui", r, t, int64(sh|(mask<<8))
			d.text = fmt.Sprintf("extui %s, %s, %d, %d", regName(r), regName(t), sh, mask)
			return d, nil
		}
	case 0x1: // l32r aT, literal_addr
		imm16 := (w >> 8) & 0xffff
		off := int64(int32(imm16|0xffff0000)) << 2
		base := (addr + 3) & ^uint64(3)
		target := uint64(int64(base) + off)
		d.kind, d.mnemonic, d.rd, d.target = kindL32R, "l32r", t, target
		d.text = fmt.Sprintf("l32r %s, 0x%x", regName(t), target)
		return d, nil
	case 0x2:
		imm8 := (w >> 16) & 0xff
		switch r {
		case 0x0:
			d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width = kindLoad, "l8ui", t, s, int64(imm8), 8
			d.text = fmt.Sprintf("l8ui %s, %s, %d", regName(t), regName(s), d.imm)
			return d, nil
		case 0x1:
			d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width = kindLoad, "l16ui", t, s, int64(imm8*2), 16
			d.text = fmt.Sprintf("l16ui %s, %s, %d", regName(t), regName(s), d.imm)
			return d, nil
		case 0x2:
			d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width = kindLoad, "l32i", t, s, int64(imm8*4), 32
			d.text = fmt.Sprintf("l32i %s, %s, %d", regName(t), regName(s), d.imm)
			return d, nil
		case 0x4:
			d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = kindStore, "s8i", t, s, int64(imm8), 8
			d.text = fmt.Sprintf("s8i %s, %s, %d", regName(t), regName(s), d.imm)
			return d, nil
		case 0x5:
			d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = kindStore, "s16i", t, s, int64(imm8*2), 16
			d.text = fmt.Sprintf("s16i %s, %s, %d", regName(t), regName(s), d.imm)
			return d, nil
		case 0x6:
			d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = kindStore, "s32i", t, s, int64(imm8*4), 32
			d.text = fmt.Sprintf("s32i %s, %s, %d", regName(t), regName(s), d.imm)
			return d, nil
		case 0x9:
			d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width, d.signed = kindLoad, "l16si", t, s, int64(imm8*2), 16, true
			d.text = fmt.Sprintf("l16si %s, %s, %d", regName(t), regName(s), d.imm)
			return d, nil
		case 0xa: // movi aT, imm12
			imm12 := irbuild.SignExtend(uint64((uint32(s)<<8)|imm8), 12)
			d.kind, d.mnemonic, d.rd, d.imm = kindMovI, "movi", t, imm12
			d.text = fmt.Sprintf("movi %s, %d", regName(t), imm12)
			return d, nil
		case 0xc: // addi aT, aS, simm8
			simm8 := irbuild.SignExtend(uint64(imm8), 8)
			d.kind, d.mnemonic, d.rd, d.rs, d.imm = kindAddI, "addi", t, s, simm8
			d.text = fmt.Sprintf("addi %s, %s, %d", regName(t), regName(s), simm8)
			return d, nil
		case 0xd: // addmi aT, aS, simm8*256
			simm := irbuild.SignExtend(uint64(imm8), 8) * 256
			d.kind, d.mnemonic, d.rd, d.rs, d.imm = kindAddI, "addmi", t, s, simm
			d.text = fmt.Sprintf("addmi %s, %s, %d", regName(t), regName(s), simm)
			return d, nil
		}
	case 0x4: // MAC16 (mul / mula / muls / ldinc / lddec)
		opClass := (op1 >> 2) & 3
		half := [4]string{"ll", "hl", "lh", "hh"}[op1&3]
		var prefix, form, ldSfx string
		switch opClass {
		case 0:
			prefix = "umul"
		case 1:
			prefix = "mul"
		case 2:
			prefix = "mula"
		case 3:
			prefix = "muls"
		}
		switch op2 {
		case 2:
			form = "dd"
		case 3:
			form = "ad"
		case 4:
			form, ldSfx = "da", ".ldinc"
		case 5:
			form, ldSfx = "da", ".lddec"
		case 6:
			form = "da"
		case 7:
			form = "aa"
		case 8:
			form, ldSfx = "dd", ".ldinc"
		case 9:
			form, ldSfx = "dd", ".lddec"
		}
		if form != "" {
			mn := fmt.Sprintf("%s.%s.%s%s", prefix, form, half, ldSfx)
			d.kind, d.mnemonic, d.rs, d.rt = kindIntrinsic, mn, s, t
			d.text = fmt.Sprintf("%s %s, %s", mn, regName(s), regName(t))
			return d, nil
		}
	case 0x5: // CALL0/4/8/12
		n := (w >> 4) & 3
		off := irbuild.SignExtend(uint64((w>>6)&0x3ffff), 18) << 2
		target := uint64(int64((addr&^uint64(3))+4) + off)
		d.kind, d.target, d.winInc = kindCall, target, int(n*4)
		d.mnemonic = fmt.Sprintf("call%d", d.winInc)
		d.text = fmt.Sprintf("%s 0x%x", d.mnemonic, target)
		return d, nil
	case 0x6:
		n := (w >> 4) & 3
		m := (w >> 6) & 3
		switch n {
		case 0: // j label
			off := irbuild.SignExtend(uint64((w>>6)&0x3ffff), 18)
			target := uint64(int64(addr+4) + off)
			d.kind, d.mnemonic, d.target = kindJ, "j", target
			d.text = fmt.Sprintf("j 0x%x", target)
			return d, nil
		case 1: // beqz/bnez/bltz/bgez
			off := irbuild.SignExtend(uint64((w>>12)&0xfff), 12)
			target := uint64(int64(addr+4) + off)
			d.kind, d.rs, d.target = kindBranchZ, s, target
			switch m {
			case 0:
				d.mnemonic, d.cond = "beqz", irbuild.CmpEQ
			case 1:
				d.mnemonic, d.cond = "bnez", irbuild.CmpNE
			case 2:
				d.mnemonic, d.cond = "bltz", irbuild.CmpSLT
			case 3:
				d.mnemonic, d.cond = "bgez", irbuild.CmpSGE
			}
			d.text = fmt.Sprintf("%s %s, 0x%x", d.mnemonic, regName(s), target)
			return d, nil
		case 2: // beqi/bnei/blti/bgei (B4CONST)
			b4const := [16]int64{-1, 1, 2, 3, 4, 5, 6, 7, 8, 10, 12, 16, 32, 64, 128, 256}
			off := irbuild.SignExtend(uint64((w>>16)&0xff), 8)
			target := uint64(int64(addr+4) + off)
			d.kind, d.rs, d.imm, d.target = kindBranchZ, s, b4const[r], target
			switch m {
			case 0:
				d.mnemonic, d.cond = "beqi", irbuild.CmpEQ
			case 1:
				d.mnemonic, d.cond = "bnei", irbuild.CmpNE
			case 2:
				d.mnemonic, d.cond = "blti", irbuild.CmpSLT
			case 3:
				d.mnemonic, d.cond = "bgei", irbuild.CmpSGE
			}
			d.text = fmt.Sprintf("%s %s, %d, 0x%x", d.mnemonic, regName(s), d.imm, target)
			return d, nil
		case 3:
			if m == 0 { // entry aS, imm12*8
				frame := int64((w>>12)&0xfff) * 8
				d.kind, d.mnemonic, d.rs, d.imm = kindEntry, "entry", s, frame
				d.text = fmt.Sprintf("entry %s, %d", regName(s), frame)
				return d, nil
			}
			if m == 2 || m == 3 { // bltui/bgeui (B4CONSTU)
				b4constu := [16]int64{32768, 65536, 2, 3, 4, 5, 6, 7, 8, 10, 12, 16, 32, 64, 128, 256}
				off := irbuild.SignExtend(uint64((w>>16)&0xff), 8)
				target := uint64(int64(addr+4) + off)
				d.kind, d.rs, d.imm, d.target = kindBranchZ, s, b4constu[r], target
				if m == 2 {
					d.mnemonic, d.cond = "bltui", irbuild.CmpULT
				} else {
					d.mnemonic, d.cond = "bgeui", irbuild.CmpUGE
				}
				d.text = fmt.Sprintf("%s %s, %d, 0x%x", d.mnemonic, regName(s), d.imm, target)
				return d, nil
			}
		}
	case 0x7:
		off := irbuild.SignExtend(uint64((w>>16)&0xff), 8)
		target := uint64(int64(addr+4) + off)
		var cond irbuild.CompareKind
		var name string
		switch r {
		case 0:
			name, cond = "bnone", irbuild.CmpEQ
		case 1:
			name, cond = "beq", irbuild.CmpEQ
		case 2:
			name, cond = "blt", irbuild.CmpSLT
		case 3:
			name, cond = "bltu", irbuild.CmpULT
		case 4:
			name, cond = "ball", irbuild.CmpEQ
		case 5:
			name, cond = "bbc", irbuild.CmpEQ
		case 6, 7:
			bit := ((r & 1) << 4) | t
			d.kind, d.mnemonic, d.rs, d.imm, d.cond, d.target = kindBranchZ, "bbci", s, int64(bit), irbuild.CmpEQ, target
			d.text = fmt.Sprintf("bbci %s, %d, 0x%x", regName(s), bit, target)
			return d, nil
		case 8:
			name, cond = "bany", irbuild.CmpNE
		case 9:
			name, cond = "bne", irbuild.CmpNE
		case 10:
			name, cond = "bge", irbuild.CmpSGE
		case 11:
			name, cond = "bgeu", irbuild.CmpUGE
		case 12:
			name, cond = "bnall", irbuild.CmpNE
		case 13:
			name, cond = "bbs", irbuild.CmpNE
		case 14, 15:
			bit := ((r & 1) << 4) | t
			d.kind, d.mnemonic, d.rs, d.imm, d.cond, d.target = kindBranchZ, "bbsi", s, int64(bit), irbuild.CmpNE, target
			d.text = fmt.Sprintf("bbsi %s, %d, 0x%x", regName(s), bit, target)
			return d, nil
		}
		if name != "" {
			d.kind, d.mnemonic, d.rs, d.rt, d.cond, d.target = kindBranch, name, s, t, cond, target
			d.text = fmt.Sprintf("%s %s, %s, 0x%x", name, regName(s), regName(t), target)
			return d, nil
		}
	}
	return decodedInsn{addr: addr, size: 3, raw: raw, kind: kindInvalid, mnemonic: "unknown", text: fmt.Sprintf(".byte 0x%02x, 0x%02x, 0x%02x", raw[0], raw[1], raw[2])}, nil
}

func decodeRegion(ctx context.Context, request core.ParseRequest, b *irbuild.Builder) ([]decodedInsn, error) {
	buf, err := irbuild.ReadAll(request.Reader)
	if err != nil {
		return nil, fmt.Errorf("xtensa: %w", err)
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
			b.Diag("xtensa-decode-error", derr.Error())
			break
		}
		if ins.kind == kindInvalid {
			b.Diag("xtensa-unsupported-opcode", fmt.Sprintf("unsupported xtensa opcode at 0x%x: %s", addr, ins.text))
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
	b := irbuild.New("xtensa", 32)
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
	b := irbuild.New("xtensa", 32)
	insns, err := decodeRegion(ctx, request, b)
	if err != nil {
		return nil, err
	}
	if len(insns) == 0 {
		return nil, fmt.Errorf("xtensa: no instructions decoded at 0x%x", request.Address)
	}

	addrs := make([]uint64, len(insns))
	targets := make([][]uint64, len(insns))
	terms := make([]bool, len(insns))
	for i, ins := range insns {
		addrs[i] = ins.addr
		switch ins.kind {
		case kindJ, kindBranch, kindBranchZ:
			targets[i] = []uint64{ins.target}
			terms[i] = true
		case kindRet, kindRetw, kindJX, kindIll:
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
			case kindIll:
				b.Trap("xtensa.ill")
			case kindEntry:
				spVal := b.ReadReg(regName(ins.rs), 32)
				newSP := b.Bin(core.OpSub, spVal, b.ConstInt(ins.imm))
				b.WriteReg(regName(ins.rs), newSP)
			case kindRet, kindRetw:
				b.Return("a2")
			case kindMov:
				b.WriteReg(regName(ins.rd), b.ReadReg(regName(ins.rs), 32))
			case kindMovI:
				b.WriteReg(regName(ins.rd), b.ConstInt(ins.imm))
			case kindAdd:
				b.WriteReg(regName(ins.rd), b.Bin(core.OpAdd, b.ReadReg(regName(ins.rs), 32), b.ReadReg(regName(ins.rt), 32)))
			case kindAddI:
				b.WriteReg(regName(ins.rd), b.Bin(core.OpAdd, b.ReadReg(regName(ins.rs), 32), b.ConstInt(ins.imm)))
			case kindSub:
				b.WriteReg(regName(ins.rd), b.Bin(core.OpSub, b.ReadReg(regName(ins.rs), 32), b.ReadReg(regName(ins.rt), 32)))
			case kindAddX:
				scaled := b.Bin(core.OpShl, b.ReadReg(regName(ins.rs), 32), b.ConstInt(ins.imm))
				b.WriteReg(regName(ins.rd), b.Bin(core.OpAdd, scaled, b.ReadReg(regName(ins.rt), 32)))
			case kindSubX:
				scaled := b.Bin(core.OpShl, b.ReadReg(regName(ins.rs), 32), b.ConstInt(ins.imm))
				b.WriteReg(regName(ins.rd), b.Bin(core.OpSub, scaled, b.ReadReg(regName(ins.rt), 32)))
			case kindNeg:
				b.WriteReg(regName(ins.rd), b.Unary(core.OpNeg, b.ReadReg(regName(ins.rs), 32)))
			case kindAbs:
				v := b.ReadReg(regName(ins.rs), 32)
				neg := b.Unary(core.OpNeg, v)
				isNeg := b.Compare(irbuild.CmpSLT, v, b.Const(0, 32))
				b.WriteReg(regName(ins.rd), b.Select(isNeg, neg, v))
			case kindMul:
				b.WriteReg(regName(ins.rd), b.Bin(core.OpMul, b.ReadReg(regName(ins.rs), 32), b.ReadReg(regName(ins.rt), 32)))
			case kindAnd:
				b.WriteReg(regName(ins.rd), b.Bin(core.OpAnd, b.ReadReg(regName(ins.rs), 32), b.ReadReg(regName(ins.rt), 32)))
			case kindOr:
				b.WriteReg(regName(ins.rd), b.Bin(core.OpOr, b.ReadReg(regName(ins.rs), 32), b.ReadReg(regName(ins.rt), 32)))
			case kindXor:
				b.WriteReg(regName(ins.rd), b.Bin(core.OpXor, b.ReadReg(regName(ins.rs), 32), b.ReadReg(regName(ins.rt), 32)))
			case kindSlli:
				b.WriteReg(regName(ins.rd), b.Bin(core.OpShl, b.ReadReg(regName(ins.rs), 32), b.ConstInt(ins.imm)))
			case kindSrli:
				b.WriteReg(regName(ins.rd), b.Bin(core.OpLShr, b.ReadReg(regName(ins.rs), 32), b.ConstInt(ins.imm)))
			case kindSrai:
				b.WriteReg(regName(ins.rd), b.Bin(core.OpAShr, b.ReadReg(regName(ins.rs), 32), b.ConstInt(ins.imm)))
			case kindL32R:
				if word, ok := irbuild.ReadMem32(request, ins.target, false); ok {
					b.WriteReg(regName(ins.rd), b.Const(uint64(word), 32))
				} else {
					ea := b.Const(ins.target, 32)
					b.WriteReg(regName(ins.rd), b.Load(ea, 32))
				}
			case kindLoad:
				ea := b.Bin(core.OpAdd, b.ReadReg(regName(ins.rs), 32), b.ConstInt(ins.imm))
				b.WriteReg(regName(ins.rd), b.LoadExt(ea, ins.width, 32, ins.signed))
			case kindStore:
				ea := b.Bin(core.OpAdd, b.ReadReg(regName(ins.rs), 32), b.ConstInt(ins.imm))
				b.Store(ea, b.ReadReg(regName(ins.rt), 32), ins.width)
			case kindCall, kindCallX:
				// Xtensa windowed ABI: callN passes caller's a(N+2)..a15 as
				// callee's a2.. and receives callee's a2 return into a(N+2).
				var saved []core.Value
				if ins.winInc > 0 {
					for i := 0; i < 6 && ins.winInc+2+i < 16; i++ {
						saved = append(saved, b.ReadReg(regName(2+i), 32))
					}
					for i := 0; i < len(saved); i++ {
						b.WriteReg(regName(2+i), b.ReadReg(regName(ins.winInc+2+i), 32))
					}
				}
				if ins.kind == kindCall {
					if rel, ok := irbuild.RelocAt(request.Relocations, ins.addr, uint32(ins.size)); ok && rel.Symbol != "" {
						b.CallSym(rel.Symbol)
					} else {
						b.CallAddr(ins.target)
					}
				} else {
					b.CallVal(b.ReadReg(regName(ins.rs), 32))
				}
				if ins.winInc > 0 {
					b.WriteReg(regName(ins.winInc+2), b.ReadReg("a2", 32))
					for i, sv := range saved {
						b.WriteReg(regName(2+i), sv)
					}
				}
			case kindJ:
				if dstBID, ok := blockIDs[ins.target]; ok {
					b.Jump(dstBID)
				} else {
					b.Diag("branch-target-outside-region", fmt.Sprintf("jump target 0x%x outside region", ins.target))
					b.JumpAddr(ins.target)
				}
			case kindJX:
				b.JumpIndirect(b.ReadReg(regName(ins.rs), 32))
			case kindBranch, kindBranchZ:
				lhs := b.ReadReg(regName(ins.rs), 32)
				rhs := b.ConstInt(ins.imm)
				if ins.kind == kindBranch {
					rhs = b.ReadReg(regName(ins.rt), 32)
				}
				switch ins.mnemonic {
				case "bnone", "bany":
					lhs = b.Bin(core.OpAnd, lhs, rhs)
					rhs = b.Const(0, 32)
				case "ball", "bnall":
					masked := b.Bin(core.OpAnd, lhs, rhs)
					lhs = masked
				case "bbc", "bbs":
					sh := b.Bin(core.OpAnd, rhs, b.Const(31, 32))
					lhs = b.Bin(core.OpAnd, b.Bin(core.OpLShr, lhs, sh), b.Const(1, 32))
					rhs = b.Const(0, 32)
				case "bbci", "bbsi":
					lhs = b.Bin(core.OpAnd, b.Bin(core.OpLShr, lhs, b.ConstInt(ins.imm&31)), b.Const(1, 32))
					rhs = b.Const(0, 32)
				}
				cond := b.Compare(ins.cond, lhs, rhs)
				trueID, hasTrue := blockIDs[ins.target]
				falseID, hasFalse := blockIDs[nextAddr]
				if hasTrue && hasFalse {
					b.Branch(cond, trueID, falseID)
				} else if hasFalse {
					b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", ins.target))
					b.Jump(falseID)
				} else {
					b.BranchExternal(cond, ins.target)
				}
			case kindIntrinsic:
				var args []core.Value
				if ins.rs != 0 || ins.mnemonic == "wsr" {
					args = append(args, b.ReadReg(regName(ins.rs), 32))
				}
				if ins.rt != 0 {
					args = append(args, b.ReadReg(regName(ins.rt), 32))
				}
				eff := core.EffectNone
				switch ins.mnemonic {
				case "memw", "extw", "isync", "dsync", "esync", "rsync":
					eff = core.EffectReadMemory | core.EffectWriteMemory
				case "rsr", "wsr", "xsr", "ssr", "ssl", "ssa8l", "ssai":
					eff = core.EffectReadRegister | core.EffectWriteRegister
				}
				if ins.rd != 0 || ins.mnemonic == "rsr" || ins.mnemonic == "xsr" {
					b.WriteReg(regName(ins.rd), b.Intrinsic("xtensa."+ins.mnemonic, args, 32, eff))
				} else {
					_ = b.Intrinsic("xtensa."+ins.mnemonic, args, 0, eff)
				}
			default:
				b.Trap("xtensa.unsupported")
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
				off++
				continue
			}
			if ins.kind == kindEntry && ins.rs == 1 && ins.imm > 0 {
				prologues = append(prologues, addr)
			} else if ins.kind == kindCall {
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
