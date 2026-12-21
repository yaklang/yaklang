// Package tricore parses Infineon TriCore (TC1.6 / TC1.8) 32-bit machine code
// into LowIR, modeling separate data (d0-d15) and address (a0-a15) register
// files, mixed 16/32-bit instructions, and upper-context call/return ABI.
package tricore

import (
	"context"
	"encoding/binary"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/irbuild"
)

// Parser implements core.Parser, core.Disassembler, and core.BoundaryDiscoverer
// for 32-bit TriCore TC1.6/TC1.8 little-endian binaries and firmware.
type Parser struct{}

var (
	_ core.Parser                    = Parser{}
	_ core.Disassembler              = Parser{}
	_ core.BoundaryDiscoverer        = Parser{}
	_ core.ContextBoundaryDiscoverer = Parser{}
)

func (Parser) Kind() core.Architecture { return core.ArchTriCore }
func (Parser) Name() string            { return "tricore" }
func (Parser) Available() bool         { return true }

// Facts describes the TriCore EABI: d4-d7 integer arguments, d2 return value,
// a10 stack pointer, a11 return address, and upper-context callee-saved registers.
func (Parser) Facts() core.ArchFacts {
	return core.ArchFacts{
		Frame: core.FrameModel{
			StackPointer:  "a10",
			ReturnAddress: "a11",
			CalleeSaved:   []string{"d8", "d9", "d10", "d11", "d12", "d13", "d14", "d15", "a12", "a13", "a14", "a15"},
			StackGrowth:   -1,
		},
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingPlain,
			Width:     32,
			Arguments: []string{"d4", "d5", "d6", "d7", "a4", "a5", "a6", "a7"},
			Return:    "d2",
		},
	}
}

func (Parser) Check(target core.Target) error {
	if target.Architecture != core.ArchTriCore {
		return fmt.Errorf("wanted architecture %s, got %s", core.ArchTriCore, target.Architecture)
	}
	if target.Bits != 0 && target.Bits != 32 {
		return fmt.Errorf("tricore requires 32-bit addresses, got %d", target.Bits)
	}
	return nil
}

type insnKind int

const (
	kindInvalid insnKind = iota
	kindNop
	kindRet
	kindMov
	kindMovI
	kindAdd
	kindAddI
	kindSub
	kindSubI
	kindMul
	kindAnd
	kindAndI
	kindCMov
	kindCMovI
	kindOr
	kindXor
	kindShift
	kindLoad
	kindStore
	kindLea
	kindJ
	kindJI
	kindCall
	kindCallI
	kindBranch
	kindIntrinsic
)

type decodedInsn struct {
	addr     uint64
	size     int
	raw      []byte
	kind     insnKind
	mnemonic string
	text     string
	dst      string
	src1     string
	src2     string
	imm      int64
	target   uint64
	cond     irbuild.CompareKind
	width    uint16
}

func dReg(i int) string { return fmt.Sprintf("d%d", i&15) }
func aReg(i int) string { return fmt.Sprintf("a%d", i&15) }

func decodeOne(buf []byte, addr uint64) (decodedInsn, error) {
	if len(buf) == 0 {
		return decodedInsn{}, fmt.Errorf("empty input at 0x%x", addr)
	}
	op1 := buf[0]
	// TriCore bit 0 distinguishes 16-bit (even) vs 32-bit (odd) instructions.
	if (op1 & 1) == 0 {
		if len(buf) < 2 {
			return decodedInsn{}, fmt.Errorf("truncated 16-bit tricore instruction at 0x%x", addr)
		}
		b1 := buf[1]
		lo := int(b1 & 0xf)
		hi := int((b1 >> 4) & 0xf)
		raw := append([]byte(nil), buf[:2]...)
		d := decodedInsn{addr: addr, size: 2, raw: raw}
		switch op1 {
		case 0x00:
			switch b1 {
			case 0x00:
				d.kind, d.mnemonic, d.text = kindNop, "nop", "nop"
				return d, nil
			case 0x90:
				d.kind, d.mnemonic, d.text = kindRet, "ret", "ret"
				return d, nil
			case 0x80:
				d.kind, d.mnemonic, d.text = kindRet, "rfe", "rfe"
				return d, nil
			}
		case 0x02:
			d.kind, d.mnemonic, d.dst, d.src1 = kindMov, "mov", dReg(lo), dReg(hi)
			d.text = fmt.Sprintf("mov %s, %s", d.dst, d.src1)
			return d, nil
		case 0x82:
			d.kind, d.mnemonic, d.dst, d.imm = kindMovI, "mov", dReg(lo), irbuild.SignExtend(uint64(hi), 4)
			d.text = fmt.Sprintf("mov %s, %d", d.dst, d.imm)
			return d, nil
		case 0xda:
			d.kind, d.mnemonic, d.dst, d.imm = kindMovI, "mov", "d15", int64(b1)
			d.text = fmt.Sprintf("mov d15, %d", d.imm)
			return d, nil
		case 0x40:
			d.kind, d.mnemonic, d.dst, d.src1 = kindMov, "mov.aa", aReg(lo), aReg(hi)
			d.text = fmt.Sprintf("mov.aa %s, %s", d.dst, d.src1)
			return d, nil
		case 0x60:
			d.kind, d.mnemonic, d.dst, d.src1 = kindMov, "mov.a", aReg(lo), dReg(hi)
			d.text = fmt.Sprintf("mov.a %s, %s", d.dst, d.src1)
			return d, nil
		case 0x80:
			d.kind, d.mnemonic, d.dst, d.src1 = kindMov, "mov.d", dReg(lo), aReg(hi)
			d.text = fmt.Sprintf("mov.d %s, %s", d.dst, d.src1)
			return d, nil
		case 0x42:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindAdd, "add", dReg(lo), dReg(lo), dReg(hi)
			d.text = fmt.Sprintf("add %s, %s", d.dst, d.src2)
			return d, nil
		case 0xc2:
			d.kind, d.mnemonic, d.dst, d.src1, d.imm = kindAddI, "add", dReg(lo), dReg(lo), irbuild.SignExtend(uint64(hi), 4)
			d.text = fmt.Sprintf("add %s, %d", d.dst, d.imm)
			return d, nil
		case 0xa2:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindSub, "sub", dReg(lo), dReg(lo), dReg(hi)
			d.text = fmt.Sprintf("sub %s, %s", d.dst, d.src2)
			return d, nil
		case 0xe2:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindMul, "mul", dReg(lo), dReg(lo), dReg(hi)
			d.text = fmt.Sprintf("mul %s, %s", d.dst, d.src2)
			return d, nil
		case 0x26:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindAnd, "and", dReg(lo), dReg(lo), dReg(hi)
			d.text = fmt.Sprintf("and %s, %s", d.dst, d.src2)
			return d, nil
		case 0x16:
			d.kind, d.mnemonic, d.dst, d.src1, d.imm = kindAndI, "and", "d15", "d15", int64(b1)
			d.text = fmt.Sprintf("and d15, %d", d.imm)
			return d, nil
		case 0x12:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindAdd, "add", dReg(lo), "d15", dReg(hi)
			d.text = fmt.Sprintf("add %s, d15, %s", d.dst, d.src2)
			return d, nil
		case 0x1a:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindAdd, "add", "d15", dReg(lo), dReg(hi)
			d.text = fmt.Sprintf("add d15, %s, %s", d.src1, d.src2)
			return d, nil
		case 0x2a:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindCMov, "cmov", dReg(lo), "d15", dReg(hi)
			d.text = fmt.Sprintf("cmov %s, d15, %s", d.dst, d.src2)
			return d, nil
		case 0xaa:
			d.kind, d.mnemonic, d.dst, d.src1, d.imm = kindCMovI, "cmov", dReg(lo), "d15", irbuild.SignExtend(uint64(hi), 4)
			d.text = fmt.Sprintf("cmov %s, d15, %d", d.dst, d.imm)
			return d, nil
		case 0xa6:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindOr, "or", dReg(lo), dReg(lo), dReg(hi)
			d.text = fmt.Sprintf("or %s, %s", d.dst, d.src2)
			return d, nil
		case 0xc6:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindXor, "xor", dReg(lo), dReg(lo), dReg(hi)
			d.text = fmt.Sprintf("xor %s, %s", d.dst, d.src2)
			return d, nil
		case 0x06:
			d.kind, d.mnemonic, d.dst, d.src1, d.imm = kindShift, "sh", dReg(lo), dReg(lo), irbuild.SignExtend(uint64(hi), 4)
			d.text = fmt.Sprintf("sh %s, %d", d.dst, d.imm)
			return d, nil
		case 0x30:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindAdd, "add.a", aReg(lo), aReg(lo), aReg(hi)
			d.text = fmt.Sprintf("add.a %s, %s", d.dst, d.src2)
			return d, nil
		case 0xb0:
			d.kind, d.mnemonic, d.dst, d.src1, d.imm = kindAddI, "add.a", aReg(lo), aReg(lo), irbuild.SignExtend(uint64(hi), 4)
			d.text = fmt.Sprintf("add.a %s, %d", d.dst, d.imm)
			return d, nil
		case 0x20:
			d.kind, d.mnemonic, d.dst, d.src1, d.imm = kindSubI, "sub.a", "a10", "a10", int64(b1)
			d.text = fmt.Sprintf("sub.a a10, %d", d.imm)
			return d, nil
		case 0x44:
			d.kind, d.mnemonic, d.dst, d.src1, d.width = kindLoad, "ld.w", dReg(lo), aReg(hi), 32
			d.text = fmt.Sprintf("ld.w %s, [%s]", d.dst, d.src1)
			return d, nil
		case 0x64:
			d.kind, d.mnemonic, d.src1, d.src2, d.width = kindStore, "st.w", aReg(hi), dReg(lo), 32
			d.text = fmt.Sprintf("st.w [%s], %s", d.src1, d.src2)
			return d, nil
		case 0xc4:
			d.kind, d.mnemonic, d.dst, d.src1, d.width = kindLoad, "ld.a", aReg(lo), aReg(hi), 32
			d.text = fmt.Sprintf("ld.a %s, [%s]", d.dst, d.src1)
			return d, nil
		case 0xe4:
			d.kind, d.mnemonic, d.src1, d.src2, d.width = kindStore, "st.a", aReg(hi), aReg(lo), 32
			d.text = fmt.Sprintf("st.a [%s], %s", d.src1, d.src2)
			return d, nil
		case 0x3c:
			target := uint64(int64(addr) + irbuild.SignExtend(uint64(b1), 8)*2)
			d.kind, d.mnemonic, d.target = kindJ, "j", target
			d.text = fmt.Sprintf("j 0x%x", target)
			return d, nil
		case 0xdc:
			d.kind, d.mnemonic, d.src1 = kindJI, "ji", aReg(lo)
			d.text = fmt.Sprintf("ji %s", d.src1)
			return d, nil
		case 0x10: // addsc.a a[lo], a[hi], d15, #0
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindIntrinsic, "addsc.a", aReg(lo), aReg(hi), "d15"
			d.text = fmt.Sprintf("addsc.a %s, %s, d15, 0", d.dst, d.src1)
			return d, nil
		case 0x90: // addsc.a a[lo], a[hi], d15, #2
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindIntrinsic, "addsc.a", aReg(lo), aReg(hi), "d15"
			d.text = fmt.Sprintf("addsc.a %s, %s, d15, 2", d.dst, d.src1)
			return d, nil
		case 0x96: // or d15, #u8
			d.kind, d.mnemonic, d.dst, d.src1, d.imm = kindIntrinsic, "or", "d15", "d15", int64(b1)
			d.text = fmt.Sprintf("or d15, %d", d.imm)
			return d, nil
		case 0xa0: // mov.a a[lo], #hi
			d.kind, d.mnemonic, d.dst, d.imm = kindMovI, "mov.a", aReg(lo), int64(hi)
			d.text = fmt.Sprintf("mov.a %s, %d", d.dst, d.imm)
			return d, nil
		case 0x3e: // jeq d15, d[hi], lo*2
			target := addr + uint64(lo)*2
			d.kind, d.mnemonic, d.src1, d.src2, d.cond, d.target = kindBranch, "jeq", "d15", dReg(hi), irbuild.CmpEQ, target
			d.text = fmt.Sprintf("jeq d15, %s, 0x%x", d.src2, target)
			return d, nil
		case 0x5e: // jne d15, #hi, lo*2
			target := addr + uint64(lo)*2
			d.kind, d.mnemonic, d.src1, d.imm, d.cond, d.target = kindBranch, "jne", "d15", int64(hi), irbuild.CmpNE, target
			d.text = fmt.Sprintf("jne d15, %d, 0x%x", hi, target)
			return d, nil
		case 0x7e: // jne d15, d[hi], lo*2
			target := addr + uint64(lo)*2
			d.kind, d.mnemonic, d.src1, d.src2, d.cond, d.target = kindBranch, "jne", "d15", dReg(hi), irbuild.CmpNE, target
			d.text = fmt.Sprintf("jne d15, %s, 0x%x", d.src2, target)
			return d, nil
		case 0x76: // jz d[hi], lo*2
			target := addr + uint64(lo)*2
			d.kind, d.mnemonic, d.src1, d.cond, d.target = kindBranch, "jz", dReg(hi), irbuild.CmpEQ, target
			d.text = fmt.Sprintf("jz %s, 0x%x", d.src1, target)
			return d, nil
		case 0xf6: // jnz d[hi], lo*2
			target := addr + uint64(lo)*2
			d.kind, d.mnemonic, d.src1, d.cond, d.target = kindBranch, "jnz", dReg(hi), irbuild.CmpNE, target
			d.text = fmt.Sprintf("jnz %s, 0x%x", d.src1, target)
			return d, nil
		case 0xfc: // loop a[hi], disp4n
			off := int64(lo-16) * 2
			target := uint64(int64(addr) + off)
			d.kind, d.mnemonic, d.src1, d.cond, d.target = kindBranch, "loop", aReg(hi), irbuild.CmpNE, target
			d.text = fmt.Sprintf("loop %s, 0x%x", d.src1, target)
			return d, nil
		case 0x6e: // jz d15, disp8 (SB)
			target := uint64(int64(addr) + irbuild.SignExtend(uint64(b1), 8)*2)
			d.kind, d.mnemonic, d.src1, d.cond, d.target = kindBranch, "jz", "d15", irbuild.CmpEQ, target
			d.text = fmt.Sprintf("jz d15, 0x%x", target)
			return d, nil
		case 0xee: // jnz d15, disp8 (SB)
			target := uint64(int64(addr) + irbuild.SignExtend(uint64(b1), 8)*2)
			d.kind, d.mnemonic, d.src1, d.cond, d.target = kindBranch, "jnz", "d15", irbuild.CmpNE, target
			d.text = fmt.Sprintf("jnz d15, 0x%x", target)
			return d, nil
		}
		return decodedInsn{addr: addr, size: 2, raw: raw, kind: kindInvalid, mnemonic: "unknown16", text: fmt.Sprintf(".short 0x%04x", binary.LittleEndian.Uint16(raw))}, nil
	}

	// 32-bit instruction (op1 & 1 == 1).
	if len(buf) < 4 {
		return decodedInsn{}, fmt.Errorf("truncated 32-bit tricore instruction at 0x%x", addr)
	}
	w := binary.LittleEndian.Uint32(buf[:4])
	raw := append([]byte(nil), buf[:4]...)
	s1 := int((w >> 8) & 0xf)
	s2 := int((w >> 12) & 0xf)
	dst := int((w >> 28) & 0xf)
	d := decodedInsn{addr: addr, size: 4, raw: raw}

	switch op1 {
	case 0x0d:
		d.kind, d.mnemonic, d.text = kindNop, "nop", "nop"
		return d, nil
	case 0x0b:
		op2 := (w >> 20) & 0xff
		switch op2 {
		case 0x00:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindAdd, "add", dReg(dst), dReg(s1), dReg(s2)
			d.text = fmt.Sprintf("add %s, %s, %s", d.dst, d.src1, d.src2)
			return d, nil
		case 0x08:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindSub, "sub", dReg(dst), dReg(s1), dReg(s2)
			d.text = fmt.Sprintf("sub %s, %s, %s", d.dst, d.src1, d.src2)
			return d, nil
		}
	case 0x01:
		op2 := (w >> 20) & 0xff
		if op2 == 0x01 {
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindAdd, "add.a", aReg(dst), aReg(s1), aReg(s2)
			d.text = fmt.Sprintf("add.a %s, %s, %s", d.dst, d.src1, d.src2)
			return d, nil
		}
		if op2 == 0x02 {
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindSub, "sub.a", aReg(dst), aReg(s1), aReg(s2)
			d.text = fmt.Sprintf("sub.a %s, %s, %s", d.dst, d.src1, d.src2)
			return d, nil
		}
	case 0x0f:
		op2 := (w >> 20) & 0xff
		switch op2 {
		case 0x00:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindIntrinsic, "sh", dReg(dst), dReg(s1), dReg(s2)
			d.text = fmt.Sprintf("sh %s, %s, %s", d.dst, d.src1, d.src2)
			return d, nil
		case 0x01:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindIntrinsic, "sha", dReg(dst), dReg(s1), dReg(s2)
			d.text = fmt.Sprintf("sha %s, %s, %s", d.dst, d.src1, d.src2)
			return d, nil
		case 0x08:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindAnd, "and", dReg(dst), dReg(s1), dReg(s2)
			d.text = fmt.Sprintf("and %s, %s, %s", d.dst, d.src1, d.src2)
			return d, nil
		case 0x0a:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindOr, "or", dReg(dst), dReg(s1), dReg(s2)
			d.text = fmt.Sprintf("or %s, %s, %s", d.dst, d.src1, d.src2)
			return d, nil
		case 0x0c:
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindXor, "xor", dReg(dst), dReg(s1), dReg(s2)
			d.text = fmt.Sprintf("xor %s, %s, %s", d.dst, d.src1, d.src2)
			return d, nil
		}
	case 0x8f: // RC format: sh/sha/and/or/xor dC, dA, const9
		op2 := (w >> 21) & 0x7f
		const9 := int64((w >> 12) & 0x1ff)
		var mn string
		switch op2 {
		case 0x00:
			mn, const9 = "sh", irbuild.SignExtend(uint64(const9), 9)
		case 0x01:
			mn, const9 = "sha", irbuild.SignExtend(uint64(const9), 9)
		case 0x08:
			mn = "and"
		case 0x0a:
			mn = "or"
		case 0x0c:
			mn = "xor"
		}
		if mn != "" {
			d.kind, d.mnemonic, d.dst, d.src1, d.imm = kindIntrinsic, mn, dReg(dst), dReg(s1), const9
			d.text = fmt.Sprintf("%s %s, %s, %d", mn, d.dst, d.src1, const9)
			return d, nil
		}
	case 0x53: // RC format: mul dC, dA, const9
		const9 := irbuild.SignExtend(uint64((w>>12)&0x1ff), 9)
		d.kind, d.mnemonic, d.dst, d.src1, d.imm = kindIntrinsic, "mul", dReg(dst), dReg(s1), const9
		d.text = fmt.Sprintf("mul %s, %s, %d", d.dst, d.src1, const9)
		return d, nil
	case 0x37, 0xb7: // extr / extr.u / insert
		op2 := (w >> 21) & 0x3
		mn := "insert"
		if op1 == 0x37 {
			switch op2 {
			case 0x1:
				mn = "extr.u"
			case 0x2:
				mn = "extr"
			}
		}
		d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindIntrinsic, mn, dReg(dst), dReg(s1), dReg(s2)
		d.text = fmt.Sprintf("%s %s, %s, %s", mn, d.dst, d.src1, d.src2)
		return d, nil
	case 0x4b: // FPU conversions/arith (itof/ftoi/etc.)
		op2 := (w >> 20) & 0xff
		mn := "itof"
		switch op2 {
		case 0x10:
			mn = "ftoi"
		case 0x14:
			mn = "itof"
		case 0x16:
			mn = "utof"
		}
		d.kind, d.mnemonic, d.dst, d.src1 = kindIntrinsic, mn, dReg(dst), dReg(s1)
		d.text = fmt.Sprintf("%s %s, %s", mn, d.dst, d.src1)
		return d, nil
	case 0x9b: // addih dC, dA, const16
		imm16 := int64(((w >> 12) & 0xffff) << 16)
		d.kind, d.mnemonic, d.dst, d.src1, d.imm = kindAddI, "addih", dReg(dst), dReg(s1), imm16
		d.text = fmt.Sprintf("addih %s, %s, 0x%x", d.dst, d.src1, (w>>12)&0xffff)
		return d, nil
	case 0x73:
		if ((w >> 20) & 0xff) == 0x0a {
			d.kind, d.mnemonic, d.dst, d.src1, d.src2 = kindMul, "mul", dReg(dst), dReg(s1), dReg(s2)
			d.text = fmt.Sprintf("mul %s, %s, %s", d.dst, d.src1, d.src2)
			return d, nil
		}
	case 0x8b:
		imm9 := irbuild.SignExtend(uint64((w>>12)&0x1ff), 9)
		if ((w >> 21) & 0x7f) == 0x00 {
			d.kind, d.mnemonic, d.dst, d.src1, d.imm = kindAddI, "add", dReg(dst), dReg(s1), imm9
			d.text = fmt.Sprintf("add %s, %s, %d", d.dst, d.src1, imm9)
			return d, nil
		}
	case 0x3b:
		imm16 := irbuild.SignExtend(uint64((w>>12)&0xffff), 16)
		d.kind, d.mnemonic, d.dst, d.imm = kindMovI, "mov", dReg(dst), imm16
		d.text = fmt.Sprintf("mov %s, %d", d.dst, imm16)
		return d, nil
	case 0xbb:
		imm16 := int64((w >> 12) & 0xffff)
		d.kind, d.mnemonic, d.dst, d.imm = kindMovI, "mov.u", dReg(dst), imm16
		d.text = fmt.Sprintf("mov.u %s, 0x%x", d.dst, imm16)
		return d, nil
	case 0x7b:
		imm16 := int64(((w >> 12) & 0xffff) << 16)
		d.kind, d.mnemonic, d.dst, d.imm = kindMovI, "movh", dReg(dst), imm16
		d.text = fmt.Sprintf("movh %s, 0x%x", d.dst, (w>>12)&0xffff)
		return d, nil
	case 0x91:
		imm16 := int64(((w >> 12) & 0xffff) << 16)
		d.kind, d.mnemonic, d.dst, d.imm = kindMovI, "movh.a", aReg(dst), imm16
		d.text = fmt.Sprintf("movh.a %s, 0x%x", d.dst, (w>>12)&0xffff)
		return d, nil
	case 0xc5, 0xd9: // lea aC, [aB]off16 (ABS/BOL)
		off16 := decodeBOLOff16(w)
		if op1 == 0xc5 {
			off16 = irbuild.SignExtend(uint64((w>>12)&0xffff), 16)
		}
		d.kind, d.mnemonic, d.dst, d.src1, d.imm = kindLea, "lea", aReg(s1), aReg(s2), off16
		if op1 == 0xc5 {
			d.dst, d.src1 = aReg(dst), aReg(s1)
		}
		d.text = fmt.Sprintf("lea %s, [%s]%d", d.dst, d.src1, off16)
		return d, nil
	case 0x49: // lea BO
		off10 := irbuild.SignExtend(uint64(((w>>16)&0x3f)|(((w>>28)&0xf)<<6)), 10)
		d.kind, d.mnemonic, d.dst, d.src1, d.imm = kindLea, "lea", aReg(s1), aReg(s2), off10
		d.text = fmt.Sprintf("lea %s, [%s]%d", d.dst, d.src1, off10)
		return d, nil
	case 0x09: // BO loads: ld.b/bu/h/hu/w/a
		off10 := irbuild.SignExtend(uint64(((w>>16)&0x3f)|(((w>>28)&0xf)<<6)), 10)
		op2 := (w >> 22) & 0x3f
		mn, width := "ld.w", uint16(32)
		regDst := dReg(s1)
		switch op2 {
		case 0x00:
			mn, width = "ld.b", 8
		case 0x01:
			mn, width = "ld.bu", 8
		case 0x02:
			mn, width = "ld.h", 16
		case 0x03:
			mn, width = "ld.hu", 16
		case 0x04:
			mn, width = "ld.w", 32
		case 0x06:
			mn, width, regDst = "ld.a", 32, aReg(s1)
		}
		d.kind, d.mnemonic, d.dst, d.src1, d.imm, d.width = kindLoad, mn, regDst, aReg(s2), off10, width
		d.text = fmt.Sprintf("%s %s, [%s]%d", mn, d.dst, d.src1, off10)
		return d, nil
	case 0x89: // BO stores: st.b/h/w/a
		off10 := irbuild.SignExtend(uint64(((w>>16)&0x3f)|(((w>>28)&0xf)<<6)), 10)
		op2 := (w >> 22) & 0x3f
		mn, width := "st.w", uint16(32)
		regSrc := dReg(s1)
		switch op2 {
		case 0x00:
			mn, width = "st.b", 8
		case 0x02:
			mn, width = "st.h", 16
		case 0x04:
			mn, width = "st.w", 32
		case 0x06:
			mn, width, regSrc = "st.a", 32, aReg(s1)
		}
		d.kind, d.mnemonic, d.src1, d.src2, d.imm, d.width = kindStore, mn, aReg(s2), regSrc, off10, width
		d.text = fmt.Sprintf("%s [%s]%d, %s", mn, d.src1, off10, d.src2)
		return d, nil
	case 0x39: // ld.bu BOL
		off16 := decodeBOLOff16(w)
		d.kind, d.mnemonic, d.dst, d.src1, d.imm, d.width = kindLoad, "ld.bu", dReg(s1), aReg(s2), off16, 8
		d.text = fmt.Sprintf("ld.bu %s, [%s]%d", d.dst, d.src1, off16)
		return d, nil
	case 0x85: // ABS load ld.a/ld.w
		addr18 := uint64(((w >> 16) & 0x3f) | (((w >> 28) & 0xf) << 6) | (((w >> 22) & 0x3) << 10) | (((w >> 12) & 0xf) << 14))
		op2 := (w >> 26) & 3
		mn, regDst := "ld.w", dReg(s1)
		if op2 == 0 && ((w>>24)&3) == 0 {
			mn, regDst = "ld.a", aReg(s1)
		}
		d.kind, d.mnemonic, d.dst, d.imm, d.width = kindIntrinsic, mn, regDst, int64(addr18), 32
		d.text = fmt.Sprintf("%s %s, 0x%x", mn, regDst, addr18)
		return d, nil
	case 0x19: // ld.w dA, [aB]off16 (BOL)
		off16 := decodeBOLOff16(w)
		d.kind, d.mnemonic, d.dst, d.src1, d.imm, d.width = kindLoad, "ld.w", dReg(s1), aReg(s2), off16, 32
		d.text = fmt.Sprintf("ld.w %s, [%s]%d", d.dst, d.src1, off16)
		return d, nil
	case 0x59: // st.w [aB]off16, dA (BOL)
		off16 := decodeBOLOff16(w)
		d.kind, d.mnemonic, d.src1, d.src2, d.imm, d.width = kindStore, "st.w", aReg(s2), dReg(s1), off16, 32
		d.text = fmt.Sprintf("st.w [%s]%d, %s", d.src1, off16, d.src2)
		return d, nil
	case 0x99: // ld.a aA, [aB]off16 (BOL)
		off16 := decodeBOLOff16(w)
		d.kind, d.mnemonic, d.dst, d.src1, d.imm, d.width = kindLoad, "ld.a", aReg(s1), aReg(s2), off16, 32
		d.text = fmt.Sprintf("ld.a %s, [%s]%d", d.dst, d.src1, off16)
		return d, nil
	case 0xb5: // st.a [aB]off16, aA (BOL)
		off16 := decodeBOLOff16(w)
		d.kind, d.mnemonic, d.src1, d.src2, d.imm, d.width = kindStore, "st.a", aReg(s2), aReg(s1), off16, 32
		d.text = fmt.Sprintf("st.a [%s]%d, %s", d.src1, off16, d.src2)
		return d, nil
	case 0x1d: // j disp24
		disp := decodeDisp24(w)
		target := uint64(int64(addr) + disp*2)
		d.kind, d.mnemonic, d.target = kindJ, "j", target
		d.text = fmt.Sprintf("j 0x%x", target)
		return d, nil
	case 0x6d: // call disp24
		disp := decodeDisp24(w)
		target := uint64(int64(addr) + disp*2)
		d.kind, d.mnemonic, d.target = kindCall, "call", target
		d.text = fmt.Sprintf("call 0x%x", target)
		return d, nil
	case 0x2d: // calli aA
		d.kind, d.mnemonic, d.src1 = kindCallI, "calli", aReg(s1)
		d.text = fmt.Sprintf("calli %s", d.src1)
		return d, nil
	case 0x5f: // jeq / jne dA, dB, disp15
		disp := irbuild.SignExtend(uint64((w>>16)&0x7fff), 15)
		target := uint64(int64(addr) + disp*2)
		d.kind, d.src1, d.src2, d.target = kindBranch, dReg(s1), dReg(s2), target
		if (w >> 31) == 0 {
			d.mnemonic, d.cond = "jeq", irbuild.CmpEQ
		} else {
			d.mnemonic, d.cond = "jne", irbuild.CmpNE
		}
		d.text = fmt.Sprintf("%s %s, %s, 0x%x", d.mnemonic, d.src1, d.src2, target)
		return d, nil
	case 0x3f: // jlt / jlt.u dA, dB, disp15
		disp := irbuild.SignExtend(uint64((w>>16)&0x7fff), 15)
		target := uint64(int64(addr) + disp*2)
		d.kind, d.src1, d.src2, d.target = kindBranch, dReg(s1), dReg(s2), target
		if (w >> 31) == 0 {
			d.mnemonic, d.cond = "jlt", irbuild.CmpSLT
		} else {
			d.mnemonic, d.cond = "jlt.u", irbuild.CmpULT
		}
		d.text = fmt.Sprintf("%s %s, %s, 0x%x", d.mnemonic, d.src1, d.src2, target)
		return d, nil
	case 0x7f: // jge / jge.u dA, dB, disp15
		disp := irbuild.SignExtend(uint64((w>>16)&0x7fff), 15)
		target := uint64(int64(addr) + disp*2)
		d.kind, d.src1, d.src2, d.target = kindBranch, dReg(s1), dReg(s2), target
		if (w >> 31) == 0 {
			d.mnemonic, d.cond = "jge", irbuild.CmpSGE
		} else {
			d.mnemonic, d.cond = "jge.u", irbuild.CmpUGE
		}
		d.text = fmt.Sprintf("%s %s, %s, 0x%x", d.mnemonic, d.src1, d.src2, target)
		return d, nil
	case 0xdf: // jeq / jne dA, const4, disp15
		disp := irbuild.SignExtend(uint64((w>>16)&0x7fff), 15)
		target := uint64(int64(addr) + disp*2)
		d.kind, d.src1, d.imm, d.target = kindBranch, dReg(s1), irbuild.SignExtend(uint64(s2), 4), target
		if (w >> 31) == 0 {
			d.mnemonic, d.cond = "jeq", irbuild.CmpEQ
		} else {
			d.mnemonic, d.cond = "jne", irbuild.CmpNE
		}
		d.text = fmt.Sprintf("%s %s, %d, 0x%x", d.mnemonic, d.src1, d.imm, target)
		return d, nil
	case 0xbf: // jlt.u / jge.u dA, const4, disp15
		disp := irbuild.SignExtend(uint64((w>>16)&0x7fff), 15)
		target := uint64(int64(addr) + disp*2)
		d.kind, d.src1, d.imm, d.target = kindBranch, dReg(s1), int64(s2), target
		if (w >> 31) == 0 {
			d.mnemonic, d.cond = "jlt.u", irbuild.CmpULT
		} else {
			d.mnemonic, d.cond = "jge.u", irbuild.CmpUGE
		}
		d.text = fmt.Sprintf("%s %s, %d, 0x%x", d.mnemonic, d.src1, d.imm, target)
		return d, nil
	case 0x6f: // jz.t / jnz.t dA, bit, disp15
		disp := irbuild.SignExtend(uint64((w>>16)&0x7fff), 15)
		target := uint64(int64(addr) + disp*2)
		bit := ((w >> 11) & 1) | ((w >> 12) & 0x1e)
		d.kind, d.src1, d.imm, d.target = kindBranch, dReg(s1), int64(bit), target
		if (w >> 31) == 0 {
			d.mnemonic, d.cond = "jz.t", irbuild.CmpEQ
		} else {
			d.mnemonic, d.cond = "jnz.t", irbuild.CmpNE
		}
		d.text = fmt.Sprintf("%s %s, %d, 0x%x", d.mnemonic, d.src1, bit, target)
		return d, nil
	case 0xfd: // loop aB, disp15
		disp := irbuild.SignExtend(uint64((w>>16)&0x7fff), 15)
		target := uint64(int64(addr) + disp*2)
		d.kind, d.mnemonic, d.src1, d.cond, d.target = kindBranch, "loop", aReg(s2), irbuild.CmpNE, target
		d.text = fmt.Sprintf("loop %s, 0x%x", d.src1, target)
		return d, nil
	}
	return decodedInsn{addr: addr, size: 4, raw: raw, kind: kindInvalid, mnemonic: "unknown32", text: fmt.Sprintf(".word 0x%08x", w)}, nil
}

func decodeBOLOff16(w uint32) int64 {
	lo6 := (w >> 16) & 0x3f
	mid4 := (w >> 28) & 0xf
	hi6 := (w >> 22) & 0x3f
	return irbuild.SignExtend(uint64(lo6|(mid4<<6)|(hi6<<10)), 16)
}

func decodeDisp24(w uint32) int64 {
	lo16 := (w >> 16) & 0xffff
	hi8 := (w >> 8) & 0xff
	return irbuild.SignExtend(uint64(lo16|(hi8<<16)), 24)
}

func decodeRegion(ctx context.Context, request core.ParseRequest, b *irbuild.Builder) ([]decodedInsn, error) {
	buf, err := irbuild.ReadAll(request.Reader)
	if err != nil {
		return nil, fmt.Errorf("tricore: %w", err)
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
			b.Diag("tricore-decode-error", derr.Error())
			break
		}
		if ins.kind == kindInvalid {
			b.Diag("tricore-unsupported-opcode", fmt.Sprintf("unsupported tricore opcode at 0x%x: %s", addr, ins.text))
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
	b := irbuild.New("tricore", 32)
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
	b := irbuild.New("tricore", 32)
	insns, err := decodeRegion(ctx, request, b)
	if err != nil {
		return nil, err
	}
	if len(insns) == 0 {
		return nil, fmt.Errorf("tricore: no instructions decoded at 0x%x", request.Address)
	}

	addrs := make([]uint64, len(insns))
	targets := make([][]uint64, len(insns))
	terms := make([]bool, len(insns))
	for i, ins := range insns {
		addrs[i] = ins.addr
		switch ins.kind {
		case kindJ, kindBranch:
			targets[i] = []uint64{ins.target}
			terms[i] = true
		case kindRet, kindJI:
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
			case kindRet:
				b.Return("d2")
			case kindJI:
				if ins.src1 == "a11" {
					b.Return("d2")
				} else {
					b.Trap("tricore.indirect-jump")
				}
			case kindMov:
				b.WriteReg(ins.dst, b.ReadReg(ins.src1, 32))
			case kindMovI:
				b.WriteReg(ins.dst, b.ConstInt(ins.imm))
			case kindAdd:
				b.WriteReg(ins.dst, b.Bin(core.OpAdd, b.ReadReg(ins.src1, 32), b.ReadReg(ins.src2, 32)))
			case kindAddI, kindLea:
				b.WriteReg(ins.dst, b.Bin(core.OpAdd, b.ReadReg(ins.src1, 32), b.ConstInt(ins.imm)))
			case kindSub:
				b.WriteReg(ins.dst, b.Bin(core.OpSub, b.ReadReg(ins.src1, 32), b.ReadReg(ins.src2, 32)))
			case kindSubI:
				b.WriteReg(ins.dst, b.Bin(core.OpSub, b.ReadReg(ins.src1, 32), b.ConstInt(ins.imm)))
			case kindMul:
				b.WriteReg(ins.dst, b.Bin(core.OpMul, b.ReadReg(ins.src1, 32), b.ReadReg(ins.src2, 32)))
			case kindAnd:
				b.WriteReg(ins.dst, b.Bin(core.OpAnd, b.ReadReg(ins.src1, 32), b.ReadReg(ins.src2, 32)))
			case kindAndI:
				b.WriteReg(ins.dst, b.Bin(core.OpAnd, b.ReadReg(ins.src1, 32), b.ConstInt(ins.imm)))
			case kindCMov:
				cond := b.Compare(irbuild.CmpNE, b.ReadReg(ins.src1, 32), b.Const(0, 32))
				b.WriteReg(ins.dst, b.Select(cond, b.ReadReg(ins.src2, 32), b.ReadReg(ins.dst, 32)))
			case kindCMovI:
				cond := b.Compare(irbuild.CmpNE, b.ReadReg(ins.src1, 32), b.Const(0, 32))
				b.WriteReg(ins.dst, b.Select(cond, b.ConstInt(ins.imm), b.ReadReg(ins.dst, 32)))
			case kindOr:
				b.WriteReg(ins.dst, b.Bin(core.OpOr, b.ReadReg(ins.src1, 32), b.ReadReg(ins.src2, 32)))
			case kindXor:
				b.WriteReg(ins.dst, b.Bin(core.OpXor, b.ReadReg(ins.src1, 32), b.ReadReg(ins.src2, 32)))
			case kindShift:
				if ins.imm >= 0 {
					b.WriteReg(ins.dst, b.Bin(core.OpShl, b.ReadReg(ins.src1, 32), b.ConstInt(ins.imm)))
				} else {
					b.WriteReg(ins.dst, b.Bin(core.OpAShr, b.ReadReg(ins.src1, 32), b.ConstInt(-ins.imm)))
				}
			case kindLoad:
				ea := b.Bin(core.OpAdd, b.ReadReg(ins.src1, 32), b.ConstInt(ins.imm))
				b.WriteReg(ins.dst, b.Load(ea, ins.width))
			case kindStore:
				ea := b.Bin(core.OpAdd, b.ReadReg(ins.src1, 32), b.ConstInt(ins.imm))
				b.Store(ea, b.ReadReg(ins.src2, 32), ins.width)
			case kindCall:
				if rel, ok := irbuild.RelocAt(request.Relocations, ins.addr, uint32(ins.size)); ok && rel.Symbol != "" {
					b.CallSym(rel.Symbol)
				} else {
					b.CallAddr(ins.target)
				}
			case kindCallI:
				b.CallVal(b.ReadReg(ins.src1, 32))
			case kindJ:
				if dstBID, ok := blockIDs[ins.target]; ok {
					b.Jump(dstBID)
				} else {
					b.Diag("branch-target-outside-region", fmt.Sprintf("jump target 0x%x outside region", ins.target))
					b.JumpAddr(ins.target)
				}
			case kindBranch:
				lhs := b.ReadReg(ins.src1, 32)
				rhs := b.ConstInt(ins.imm)
				if ins.src2 != "" {
					rhs = b.ReadReg(ins.src2, 32)
				}
				if ins.mnemonic == "jz.t" || ins.mnemonic == "jnz.t" {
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
				if ins.src1 != "" {
					args = append(args, b.ReadReg(ins.src1, 32))
				}
				if ins.src2 != "" {
					args = append(args, b.ReadReg(ins.src2, 32))
				} else if ins.imm != 0 {
					args = append(args, b.ConstInt(ins.imm))
				}
				eff := core.EffectNone
				if ins.src1 == "" && (ins.mnemonic == "ld.a" || ins.mnemonic == "ld.w") {
					eff = core.EffectReadMemory
				}
				if ins.dst != "" {
					b.WriteReg(ins.dst, b.Intrinsic("tricore."+ins.mnemonic, args, 32, eff))
				} else {
					_ = b.Intrinsic("tricore."+ins.mnemonic, args, 0, eff)
				}
			default:
				b.Trap("tricore.unsupported")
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
			if ins.kind == kindSubI && ins.dst == "a10" && ins.imm >= 4 && ins.imm%4 == 0 {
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
