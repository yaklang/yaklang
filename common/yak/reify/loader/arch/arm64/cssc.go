package arm64

import (
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type csscOp uint8

const (
	csscNone csscOp = iota
	csscAbs
	csscCnt
	csscCtz
	csscSMax
	csscUMax
	csscSMin
	csscUMin
)

type csscInst struct {
	op     csscOp
	bits   uint16
	rd     uint8
	rn     uint8
	rm     uint8
	hasImm bool
	imm    int64
}

func csscRegName(bits uint16, idx uint8) string {
	if idx == 31 {
		if bits == 64 {
			return "xzr"
		}
		return "wzr"
	}
	if bits == 64 {
		return fmt.Sprintf("x%d", idx)
	}
	return fmt.Sprintf("w%d", idx)
}

// decodeCSSC decodes ARMv8.9 FEAT_CSSC scalar instructions (ABS, CNT, CTZ,
// SMAX, UMAX, SMIN, UMIN register forms) that golang.org/x/arch does not know.
func decodeCSSC(raw uint32, address uint64) (instruction, bool) {
	sf := (raw >> 31) & 1
	bits := uint16(32)
	if sf == 1 {
		bits = 64
	}
	rd := uint8(raw & 0x1f)
	rn := uint8((raw >> 5) & 0x1f)
	rm := uint8((raw >> 16) & 0x1f)

	switch {
	case raw&0x7ffffc00 == 0x5ac02000:
		c := &csscInst{op: csscAbs, bits: bits, rd: rd, rn: rn}
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("abs %s, %s", csscRegName(bits, rd), csscRegName(bits, rn)), cssc: c}, true
	case raw&0x7ffffc00 == 0x5ac01c00:
		c := &csscInst{op: csscCnt, bits: bits, rd: rd, rn: rn}
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("cnt %s, %s", csscRegName(bits, rd), csscRegName(bits, rn)), cssc: c}, true
	case raw&0x7ffffc00 == 0x5ac01800:
		c := &csscInst{op: csscCtz, bits: bits, rd: rd, rn: rn}
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("ctz %s, %s", csscRegName(bits, rd), csscRegName(bits, rn)), cssc: c}, true
	case raw&0x7fe0f000 == 0x1ac06000:
		var op csscOp
		var mn string
		switch (raw >> 10) & 0x3 {
		case 0:
			op, mn = csscSMax, "smax"
		case 1:
			op, mn = csscUMax, "umax"
		case 2:
			op, mn = csscSMin, "smin"
		case 3:
			op, mn = csscUMin, "umin"
		}
		c := &csscInst{op: op, bits: bits, rd: rd, rn: rn, rm: rm}
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("%s %s, %s, %s", mn, csscRegName(bits, rd), csscRegName(bits, rn), csscRegName(bits, rm)), cssc: c}, true
	case raw&0x7ff00000 == 0x11c00000:
		imm8 := (raw >> 10) & 0xff
		var op csscOp
		var mn string
		var imm int64
		switch (raw >> 18) & 0x3 {
		case 0:
			op, mn, imm = csscSMax, "smax", int64(int8(imm8))
		case 1:
			op, mn, imm = csscUMax, "umax", int64(uint8(imm8))
		case 2:
			op, mn, imm = csscSMin, "smin", int64(int8(imm8))
		case 3:
			op, mn, imm = csscUMin, "umin", int64(uint8(imm8))
		}
		c := &csscInst{op: op, bits: bits, rd: rd, rn: rn, hasImm: true, imm: imm}
		return instruction{address: address, raw: raw, size: 4, text: fmt.Sprintf("%s %s, %s, #%d", mn, csscRegName(bits, rd), csscRegName(bits, rn), imm), cssc: c}, true
	}
	return instruction{}, false
}

func (l *lifter) liftCSSC(ins instruction) {
	c := ins.cssc
	bits := c.bits
	rdName := csscRegName(bits, c.rd)
	rnName := csscRegName(bits, c.rn)
	readGPR := func(name string, idx uint8) core.ValueID {
		if idx == 31 {
			return l.constant(ins.address, 0, bits)
		}
		return l.readRegister(ins.address, name, bits)
	}
	writeGPR := func(val core.ValueID) {
		if c.rd == 31 {
			return
		}
		l.writeRegister(ins.address, rdName, bits, val)
	}
	switch c.op {
	case csscAbs:
		v := readGPR(rnName, c.rn)
		zero := l.constant(ins.address, 0, bits)
		neg := l.operation(ins, core.OpNeg, []core.Operand{l.value(v)}, bits, core.EffectNone)
		cmp := l.operation(ins, core.OpSLess, []core.Operand{l.value(v), l.value(zero)}, 1, core.EffectNone)
		res := l.operation(ins, core.OpSelect, []core.Operand{l.value(cmp), l.value(neg), l.value(v)}, bits, core.EffectNone)
		writeGPR(res)
	case csscCnt:
		v := readGPR(rnName, c.rn)
		res := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("arm64.cnt"), l.value(v)}, bits, core.EffectNone)
		writeGPR(res)
	case csscCtz:
		v := readGPR(rnName, c.rn)
		res := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("arm64.ctz"), l.value(v)}, bits, core.EffectNone)
		writeGPR(res)
	case csscSMax, csscUMax, csscSMin, csscUMin:
		left := readGPR(rnName, c.rn)
		var right core.ValueID
		if c.hasImm {
			immVal := uint64(c.imm)
			if bits == 32 {
				immVal &= 0xffffffff
			}
			right = l.constant(ins.address, immVal, bits)
		} else {
			right = readGPR(csscRegName(bits, c.rm), c.rm)
		}
		cmpOp := core.OpSLess
		if c.op == csscUMax || c.op == csscUMin {
			cmpOp = core.OpULess
		}
		whenTrue, whenFalse := left, right
		if c.op == csscSMax || c.op == csscUMax {
			whenTrue, whenFalse = right, left
		}
		cmp := l.operation(ins, cmpOp, []core.Operand{l.value(left), l.value(right)}, 1, core.EffectNone)
		res := l.operation(ins, core.OpSelect, []core.Operand{l.value(cmp), l.value(whenTrue), l.value(whenFalse)}, bits, core.EffectNone)
		writeGPR(res)
	}
}
