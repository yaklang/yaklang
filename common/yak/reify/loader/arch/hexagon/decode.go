package hexagon

import (
	"fmt"
	"sort"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/irbuild"
)

type opID uint8

const (
	opInvalid opID = iota
	opExt
	opNop
	opAdd
	opSub
	opAnd
	opOr
	opXor
	opCombineW
	opPXorT
	opPXorF
	opAddI
	opAndI
	opTfr
	opSxtB
	opSxtH
	opZxtB
	opZxtH
	opTfrSI
	opPAddITNew
	opCMovEIT
	opCMovENewIT
	opCmpEqI
	opCmpGtUI
	opCmpEq
	opCmpGt
	opCmpGtU
	opBitsClr
	opAddIPC
	opLoop0Reg
	opLoop0Imm
	opCall
	opJump
	opJumpCond
	opJumpr
	opJumprCond
	opJ4CmpEqIJump
	opJ4CmpGtUIJump
	opJ4CmpGtUJump
	opJ4JumpSetR
	opLoadW
	opLoadD
	opLoadWRR
	opDeallocReturn
	opStoreW
	opStoreD
	opStoreWNew
	opStoreWIImm
	opStoreWNewRR
	opMpyI
	opMpySIP
	opMacSIP
	opAccI
	opXorXAcc
	opMpyRIAddI
	opAddAslRRRI
	opAsrIR
	opLsrIRAcc
	opLsrIRXAcc
	opAslIRXAcc
	opRolIR
	opRolIRXAcc
	opTstBitI
	opAslRP
	opLsrRRAnd
	opAddIAslRI
	opAddILsrRI
	opAddSP
	opAllocFrame
	opStoreWSP
	opStoreDSP
	opLoadWSP
	opLoadDSP
	opJumpr31TNew
)

type immKind uint8

const (
	immNone immKind = iota
	immUnsigned
	immSigned
	immRelPC
)

type subClass uint8

const (
	subNone subClass = iota
	subL1
	subL2
	subS1
	subS2
	subA
)

var duplexClasses = [16][2]subClass{
	0x0: {subL1, subL1},
	0x1: {subL1, subL2},
	0x2: {subL2, subL2},
	0x3: {subA, subA},
	0x4: {subA, subL1},
	0x5: {subA, subL2},
	0x6: {subA, subS1},
	0x7: {subA, subS2},
	0x8: {subL1, subS1},
	0x9: {subL2, subS1},
	0xa: {subS1, subS1},
	0xb: {subS1, subS2},
	0xc: {subL1, subS2},
	0xd: {subL2, subS2},
	0xe: {subS2, subS2},
}

var regR16 = [16]int{0, 1, 2, 3, 4, 5, 6, 7, 16, 17, 18, 19, 20, 21, 22, 23}
var regRPair8 = [8]int{0, 2, 4, 6, 16, 18, 20, 22}

type bitField struct {
	bits []uint8 // bit indices from MSB to LSB
}

func (f bitField) extract(w uint32) uint64 {
	var v uint64
	for _, b := range f.bits {
		v = (v << 1) | uint64((w>>b)&1)
	}
	return v
}

func (f bitField) width() uint16 { return uint16(len(f.bits)) }

type decRule struct {
	op       opID
	mnemonic string
	mask     uint32
	val      uint32
	pop      int

	fS, fT, fD, fX, fU, fI, fBigI bitField

	imm1Kind  immKind
	imm1Shift uint8
	imm2Kind  immKind
	imm2Shift uint8
	extField  byte // 'i' or 'I' or 0

	useR16S bool
	useR16T bool
	useR16D bool
	useR8D  bool
	useR8T  bool
	pSense  bool
	pNew    bool
	pairDst bool
}

type ruleSpec struct {
	op       opID
	mnemonic string
	pattern  string
	imm1     immKind
	shift1   uint8
	imm2     immKind
	shift2   uint8
	extField byte
	useR16S  bool
	useR16T  bool
	useR16D  bool
	useR8D   bool
	useR8T   bool
	pSense   bool
	pNew     bool
	pairDst  bool
	subCls   subClass
}

var (
	rules32  [16][]decRule
	rulesSub [6][]decRule
)

func compileRule(spec ruleSpec, width int) decRule {
	var mask, val uint32
	pop := 0
	r := decRule{
		op:        spec.op,
		mnemonic:  spec.mnemonic,
		imm1Kind:  spec.imm1,
		imm1Shift: spec.shift1,
		imm2Kind:  spec.imm2,
		imm2Shift: spec.shift2,
		extField:  spec.extField,
		useR16S:   spec.useR16S,
		useR16T:   spec.useR16T,
		useR16D:   spec.useR16D,
		useR8D:    spec.useR8D,
		useR8T:    spec.useR8T,
		pSense:    spec.pSense,
		pNew:      spec.pNew,
		pairDst:   spec.pairDst,
	}
	if len(spec.pattern) != width {
		panic(fmt.Sprintf("hexagon rule %s pattern length %d != %d", spec.mnemonic, len(spec.pattern), width))
	}
	for i := 0; i < width; i++ {
		bit := uint8(width - 1 - i)
		ch := spec.pattern[i]
		switch ch {
		case '0':
			mask |= 1 << bit
			pop++
		case '1':
			mask |= 1 << bit
			val |= 1 << bit
			pop++
		case 's':
			r.fS.bits = append(r.fS.bits, bit)
		case 't':
			r.fT.bits = append(r.fT.bits, bit)
		case 'd':
			r.fD.bits = append(r.fD.bits, bit)
		case 'x':
			r.fX.bits = append(r.fX.bits, bit)
		case 'u':
			r.fU.bits = append(r.fU.bits, bit)
		case 'i':
			r.fI.bits = append(r.fI.bits, bit)
		case 'I':
			r.fBigI.bits = append(r.fBigI.bits, bit)
		case 'P', '-':
		default:
			panic(fmt.Sprintf("hexagon rule %s unknown pattern char %q", spec.mnemonic, ch))
		}
	}
	r.mask = mask
	r.val = val
	r.pop = pop
	return r
}

func init() {
	specs32 := []ruleSpec{
		// Extender & NOP
		{op: opExt, mnemonic: "immext", pattern: "0000iiiiiiiiiiiiPPiiiiiiiiiiiiii", imm1: immUnsigned},
		{op: opNop, mnemonic: "nop", pattern: "011111110-------PP--------------"},

		// A-type 3-reg ALU / compare
		{op: opAdd, mnemonic: "add", pattern: "11110011000sssssPP-ttttt---ddddd"},
		{op: opSub, mnemonic: "sub", pattern: "11110011001sssssPP-ttttt---ddddd"},
		{op: opAnd, mnemonic: "and", pattern: "11110001000sssssPP-ttttt---ddddd"},
		{op: opOr, mnemonic: "or", pattern: "11110001001sssssPP-ttttt---ddddd"},
		{op: opXor, mnemonic: "xor", pattern: "11110001011sssssPP-ttttt---ddddd"},
		{op: opCombineW, mnemonic: "combine", pattern: "111101010--sssssPP-ttttt---ddddd", pairDst: true},
		{op: opPXorT, mnemonic: "pxort", pattern: "11111001-11sssssPP0ttttt0uuddddd", pSense: true},
		{op: opPXorF, mnemonic: "pxorf", pattern: "11111001-11sssssPP0ttttt1uuddddd", pSense: false},
		{op: opCmpEq, mnemonic: "cmp.eq", pattern: "11110010000sssssPP-ttttt---000dd"},
		{op: opCmpGt, mnemonic: "cmp.gt", pattern: "11110010010sssssPP-ttttt---000dd"},
		{op: opCmpGtU, mnemonic: "cmp.gtu", pattern: "11110010011sssssPP-ttttt---000dd"},

		// Immediate ALU / transfer / sign-zero extend / predicated imm
		{op: opAddI, mnemonic: "add", pattern: "1011iiiiiiisssssPPiiiiiiiiiddddd", imm1: immSigned, extField: 'i'},
		{op: opAndI, mnemonic: "and", pattern: "0111011000isssssPPiiiiiiiiiddddd", imm1: immSigned, extField: 'i'},
		{op: opTfr, mnemonic: "tfr", pattern: "01110000011sssssPP0--------ddddd"},
		{op: opSxtH, mnemonic: "sxth", pattern: "01110000100sssssPP0--------ddddd"},
		{op: opSxtB, mnemonic: "sxtb", pattern: "01110000101sssssPP0--------ddddd"},
		{op: opZxtH, mnemonic: "zxth", pattern: "01110000110sssssPP0--------ddddd"},
		{op: opZxtB, mnemonic: "zxtb", pattern: "01110000111sssssPP0--------ddddd"},
		{op: opTfrSI, mnemonic: "const", pattern: "01111000ii-iiiiiPPiiiiiiiiiddddd", imm1: immSigned, extField: 'i'},
		{op: opPAddITNew, mnemonic: "paddit.new", pattern: "011101000uusssssPP1iiiiiiiiddddd", imm1: immSigned, extField: 'i', pSense: true, pNew: true},
		{op: opCMovEIT, mnemonic: "cmoveit", pattern: "011111100uu0iiiiPP0iiiiiiiiddddd", imm1: immSigned, extField: 'i', pSense: true},
		{op: opCMovENewIT, mnemonic: "cmovenewit", pattern: "011111100uu0iiiiPP1iiiiiiiiddddd", imm1: immSigned, extField: 'i', pSense: true, pNew: true},
		{op: opCmpEqI, mnemonic: "cmp.eq", pattern: "0111010100isssssPPiiiiiiiii000dd", imm1: immSigned, extField: 'i'},
		{op: opCmpGtUI, mnemonic: "cmp.gtu", pattern: "01110101100sssssPPiiiiiiiii000dd", imm1: immUnsigned, extField: 'i'},
		{op: opBitsClr, mnemonic: "bitsclr", pattern: "11000111100sssssPP-ttttt------dd"},
		{op: opAddIPC, mnemonic: "addipc", pattern: "0110101001001001PP-iiiiii--ddddd", imm1: immUnsigned, extField: 'i'},

		// Legacy S6/hx compat aliases (strictly lower popcount or disjoint bits)
		{op: opTfr, mnemonic: "tfr", pattern: "01110000000sssssPP---------ddddd"},
		{op: opJumpr, mnemonic: "jumpr", pattern: "01010010000sssssPP--------------"},

		// Branches / calls / jumps
		{op: opCall, mnemonic: "call", pattern: "0101101iiiiiiiiiPPiiiiiiiiiiiii0", imm1: immRelPC, shift1: 2, extField: 'i'},
		{op: opJump, mnemonic: "jump", pattern: "0101100iiiiiiiiiPPiiiiiiiiiiiii-", imm1: immRelPC, shift1: 2, extField: 'i'},
		{op: opJumpCond, mnemonic: "jump", pattern: "01011100ii0iiiiiPPi00-uuiiiiiii-", imm1: immRelPC, shift1: 2, extField: 'i', pSense: true},
		{op: opJumpCond, mnemonic: "jump", pattern: "01011100ii1iiiiiPPi00-uuiiiiiii-", imm1: immRelPC, shift1: 2, extField: 'i', pSense: false},
		{op: opJumpCond, mnemonic: "jump", pattern: "01011100ii0iiiiiPPi10-uuiiiiiii-", imm1: immRelPC, shift1: 2, extField: 'i', pSense: true, pNew: true},
		{op: opJumpCond, mnemonic: "jump", pattern: "01011100ii0iiiiiPPi11-uuiiiiiii-", imm1: immRelPC, shift1: 2, extField: 'i', pSense: true, pNew: true},
		{op: opJumpCond, mnemonic: "jump", pattern: "01011100ii1iiiiiPPi10-uuiiiiiii-", imm1: immRelPC, shift1: 2, extField: 'i', pSense: false, pNew: true},
		{op: opJumpCond, mnemonic: "jump", pattern: "01011100ii1iiiiiPPi11-uuiiiiiii-", imm1: immRelPC, shift1: 2, extField: 'i', pSense: false, pNew: true},
		{op: opJumpr, mnemonic: "jumpr", pattern: "01010010100sssssPP--------------"},
		{op: opJumprCond, mnemonic: "jumpr", pattern: "01010011010sssssPP-00-uu--------", pSense: true},

		// J4 compound compare-and-jump / set-and-jump
		{op: opJ4CmpEqIJump, mnemonic: "j4.cmpeqi.t", pattern: "0001000000iissssPP0IIIIIiiiiiii-", imm1: immRelPC, shift1: 2, imm2: immUnsigned, extField: 'i', useR16S: true, pSense: true, pNew: true},
		{op: opJ4CmpEqIJump, mnemonic: "j4.cmpeqi.t", pattern: "0001000000iissssPP1IIIIIiiiiiii-", imm1: immRelPC, shift1: 2, imm2: immUnsigned, extField: 'i', useR16S: true, pSense: true, pNew: true},
		{op: opJ4CmpEqIJump, mnemonic: "j4.cmpeqi.f", pattern: "0001000001iissssPP0IIIIIiiiiiii-", imm1: immRelPC, shift1: 2, imm2: immUnsigned, extField: 'i', useR16S: true, pSense: false, pNew: true},
		{op: opJ4CmpEqIJump, mnemonic: "j4.cmpeqi.f", pattern: "0001000001iissssPP1IIIIIiiiiiii-", imm1: immRelPC, shift1: 2, imm2: immUnsigned, extField: 'i', useR16S: true, pSense: false, pNew: true},
		{op: opJ4CmpGtUIJump, mnemonic: "j4.cmpgtui.f", pattern: "0001000101iissssPP1IIIIIiiiiiii-", imm1: immRelPC, shift1: 2, imm2: immUnsigned, extField: 'i', useR16S: true, pSense: false, pNew: true},
		{op: opJ4CmpGtUJump, mnemonic: "j4.cmpgtu.t", pattern: "0001010100iissssPP10ttttiiiiiii-", imm1: immRelPC, shift1: 2, extField: 'i', useR16S: true, useR16T: true, pSense: true, pNew: true},
		{op: opJ4JumpSetR, mnemonic: "j4.jumpsetr", pattern: "00010111--iissssPP--ddddiiiiiii-", imm1: immRelPC, shift1: 2, extField: 'i', useR16S: true, useR16D: true},

		// Loads & dealloc_return
		{op: opLoadW, mnemonic: "memw", pattern: "10010ii1100sssssPPiiiiiiiiiddddd", imm1: immSigned, shift1: 2, extField: 'i'},
		{op: opLoadD, mnemonic: "memd", pattern: "10010ii1110sssssPPiiiiiiiiiddddd", imm1: immSigned, shift1: 3, extField: 'i', pairDst: true},
		{op: opLoadWRR, mnemonic: "memw", pattern: "00111010100sssssPPittttti--ddddd", imm1: immUnsigned},
		{op: opDeallocReturn, mnemonic: "dealloc_return", pattern: "10010110000sssssPP0000-----ddddd"},

		// Stores
		{op: opStoreW, mnemonic: "memw", pattern: "10100ii1100sssssPPitttttiiiiiiii", imm1: immSigned, shift1: 2, extField: 'i'},
		{op: opStoreD, mnemonic: "memd", pattern: "10100ii1110sssssPPitttttiiiiiiii", imm1: immSigned, shift1: 3, extField: 'i'},
		{op: opStoreWNew, mnemonic: "memw.new", pattern: "10100ii1101sssssPPi10tttiiiiiiii", imm1: immSigned, shift1: 2, extField: 'i', pNew: true},
		{op: opStoreWIImm, mnemonic: "memw.imm", pattern: "0011110--10sssssPPIiiiiiiIIIIIII", imm1: immUnsigned, shift1: 2, imm2: immSigned, extField: 'I'},
		{op: opStoreWNewRR, mnemonic: "memw.rr.new", pattern: "00111011101sssssPPiuuuuui--10ttt", imm1: immUnsigned, pNew: true},

		// Multiply / accumulate
		{op: opMpyI, mnemonic: "mpyi", pattern: "11101101000sssssPP0ttttt000ddddd"},
		{op: opMpySIP, mnemonic: "mpysip", pattern: "111000000--sssssPP0iiiiiiiiddddd", imm1: immUnsigned, extField: 'i'},
		{op: opMacSIP, mnemonic: "macsip", pattern: "111000010--sssssPP0iiiiiiiixxxxx", imm1: immUnsigned, extField: 'i'},
		{op: opAccI, mnemonic: "acci", pattern: "11101111000sssssPP0ttttt001xxxxx"},
		{op: opXorXAcc, mnemonic: "xor_xacc", pattern: "11101111100sssssPP0ttttt011xxxxx"},
		{op: opMpyRIAddI, mnemonic: "mpyri_addi", pattern: "11011000IiisssssPPidddddiiiIIIII", imm1: immUnsigned, imm2: immUnsigned, extField: 'i'},

		// Shifts / rotates / compound shift-op / tstbit
		{op: opAddAslRRRI, mnemonic: "addasl", pattern: "11000100000sssssPP0tttttiiiddddd", imm1: immUnsigned},
		{op: opAsrIR, mnemonic: "asr", pattern: "10001100000sssssPP0iiiii000ddddd", imm1: immUnsigned},
		{op: opLsrIRAcc, mnemonic: "lsr.acc", pattern: "1000111000-sssssPP0iiiii101xxxxx", imm1: immUnsigned},
		{op: opLsrIRXAcc, mnemonic: "lsr.xacc", pattern: "1000111010-sssssPP0iiiii001xxxxx", imm1: immUnsigned},
		{op: opAslIRXAcc, mnemonic: "asl.xacc", pattern: "1000111010-sssssPP0iiiii010xxxxx", imm1: immUnsigned},
		{op: opRolIR, mnemonic: "rol", pattern: "10001100000sssssPP0iiiii011ddddd", imm1: immUnsigned},
		{op: opRolIRXAcc, mnemonic: "rol.xacc", pattern: "1000111010-sssssPP0iiiii011xxxxx", imm1: immUnsigned},
		{op: opTstBitI, mnemonic: "tstbit", pattern: "10000101000sssssPP0iiiii------dd", imm1: immUnsigned},
		{op: opAslRP, mnemonic: "asl.p", pattern: "1100001110-sssssPP-ttttt10-ddddd", pairDst: true},
		{op: opLsrRRAnd, mnemonic: "lsr.and", pattern: "1100110001-sssssPP-ttttt01-xxxxx"},
		{op: opAddIAslRI, mnemonic: "addi_asl", pattern: "11011110iiixxxxxPPiIIIIIiii0i10-", imm1: immUnsigned, imm2: immUnsigned, extField: 'i'},
		{op: opAddILsrRI, mnemonic: "addi_lsr", pattern: "11011110iiixxxxxPPiIIIIIiii1i10-", imm1: immUnsigned, imm2: immUnsigned, extField: 'i'},
	}
	for _, spec := range specs32 {
		r := compileRule(spec, 32)
		ic := (r.val >> 28) & 0xf
		rules32[ic] = append(rules32[ic], r)
	}
	for ic := range rules32 {
		sort.SliceStable(rules32[ic], func(i, j int) bool {
			return rules32[ic][i].pop > rules32[ic][j].pop
		})
	}

	specsSub := []ruleSpec{
		// SUBINSN_A
		{subCls: subA, op: opAddI, mnemonic: "add", pattern: "00iiiiiiixxxx", imm1: immSigned, extField: 'i', useR16S: true, useR16D: true},
		{subCls: subA, op: opTfrSI, mnemonic: "const", pattern: "010iiiiiidddd", imm1: immUnsigned, extField: 'i', useR16D: true},
		{subCls: subA, op: opAddSP, mnemonic: "addsp", pattern: "011iiiiiidddd", imm1: immUnsigned, shift1: 2, useR16D: true},
		{subCls: subA, op: opTfr, mnemonic: "tfr", pattern: "10000ssssdddd", useR16S: true, useR16D: true},
		{subCls: subA, op: opAddI, mnemonic: "inc", pattern: "10001ssssdddd", useR16S: true, useR16D: true},
		{subCls: subA, op: opAddI, mnemonic: "dec", pattern: "10011ssssdddd", useR16S: true, useR16D: true},
		{subCls: subA, op: opZxtH, mnemonic: "zxth", pattern: "10110ssssdddd", useR16S: true, useR16D: true},
		{subCls: subA, op: opZxtB, mnemonic: "zxtb", pattern: "10111ssssdddd", useR16S: true, useR16D: true},
		{subCls: subA, op: opAdd, mnemonic: "addrx", pattern: "11000ssssxxxx", useR16S: true, useR16D: true},
		{subCls: subA, op: opCmpEqI, mnemonic: "cmp.eq", pattern: "11001ssss--ii", imm1: immUnsigned, useR16S: true},
		// SUBINSN_L1
		{subCls: subL1, op: opLoadW, mnemonic: "memw", pattern: "0iiiissssdddd", imm1: immUnsigned, shift1: 2, useR16S: true, useR16D: true},
		// SUBINSN_L2
		{subCls: subL2, op: opLoadWSP, mnemonic: "memw", pattern: "1110iiiiidddd", imm1: immUnsigned, shift1: 2, useR16D: true},
		{subCls: subL2, op: opLoadDSP, mnemonic: "memd", pattern: "11110iiiiiddd", imm1: immUnsigned, shift1: 3, useR8D: true, pairDst: true},
		{subCls: subL2, op: opDeallocReturn, mnemonic: "dealloc_return", pattern: "1111101---0--"},
		{subCls: subL2, op: opJumpr, mnemonic: "jumpr", pattern: "1111111---0--"},
		{subCls: subL2, op: opJumpr31TNew, mnemonic: "jumpr.tnew", pattern: "1111111---110", pSense: true, pNew: true},
		// SUBINSN_S2
		{subCls: subS2, op: opStoreWSP, mnemonic: "memw", pattern: "0100iiiiitttt", imm1: immUnsigned, shift1: 2, useR16T: true},
		{subCls: subS2, op: opStoreDSP, mnemonic: "memd", pattern: "0101iiiiiittt", imm1: immSigned, shift1: 3, useR8T: true},
		{subCls: subS2, op: opAllocFrame, mnemonic: "allocframe", pattern: "1110iiiii----", imm1: immUnsigned, shift1: 3},
	}
	for _, spec := range specsSub {
		r := compileRule(spec, 13)
		rulesSub[spec.subCls] = append(rulesSub[spec.subCls], r)
	}
	for sc := range rulesSub {
		sort.SliceStable(rulesSub[sc], func(i, j int) bool {
			return rulesSub[sc][i].pop > rulesSub[sc][j].pop
		})
	}
}

func mapReg(raw int, r16, r8 bool) int {
	if r16 {
		return regR16[raw&15]
	}
	if r8 {
		return regRPair8[raw&7]
	}
	return raw & 31
}

func extractImm(f bitField, kind immKind, shift uint8, isExt bool, hasExt bool, extVal uint32, w uint32, pktAddr uint64) (int64, uint64) {
	if len(f.bits) == 0 || kind == immNone {
		return 0, 0
	}
	raw := f.extract(w)
	var imm int64
	if isExt && hasExt {
		imm = int64(int32(extVal | uint32(raw&0x3f)))
	} else {
		switch kind {
		case immUnsigned:
			imm = int64(raw << shift)
		case immSigned, immRelPC:
			imm = irbuild.SignExtend(raw, uint(f.width())) << shift
		}
	}
	var target uint64
	if kind == immRelPC {
		target = uint64(int64(pktAddr) + imm)
	}
	return imm, target
}

func applyRule(r *decRule, w uint32, pktAddr, addr uint64, hasExt bool, extVal uint32, extAddr uint64) slotInsn {
	d := slotInsn{
		addr:     addr,
		word:     w,
		op:       r.op,
		mnemonic: r.mnemonic,
		pu:       -1,
		pSense:   r.pSense,
		pNew:     r.pNew,
		pairDst:  r.pairDst,
		hasExt:   hasExt,
		extAddr:  extAddr,
	}
	if len(r.fS.bits) > 0 {
		d.rs = mapReg(int(r.fS.extract(w)), r.useR16S, false)
	}
	if len(r.fT.bits) > 0 {
		if r.op == opStoreWNew || r.op == opStoreWNewRR {
			d.nt = int(r.fT.extract(w))
		} else {
			d.rt = mapReg(int(r.fT.extract(w)), r.useR16T, r.useR8T)
		}
	}
	if len(r.fD.bits) > 0 {
		rawD := int(r.fD.extract(w))
		switch r.op {
		case opCmpEq, opCmpGt, opCmpGtU, opCmpEqI, opCmpGtUI, opBitsClr, opTstBitI:
			d.pd = rawD & 3
		default:
			d.rd = mapReg(rawD, r.useR16D, r.useR8D)
		}
	}
	if len(r.fX.bits) > 0 {
		xr := mapReg(int(r.fX.extract(w)), r.useR16D, false)
		d.rd = xr
		if r.op == opAddI && r.mnemonic == "add" && len(r.fS.bits) == 0 {
			d.rs = xr
		}
	}
	if len(r.fU.bits) > 0 {
		if r.op == opStoreWNewRR {
			d.rt = int(r.fU.extract(w))
		} else {
			d.pu = int(r.fU.extract(w)) & 3
		}
	}
	ext1 := r.extField == 'i'
	ext2 := r.extField == 'I'
	d.imm, d.target = extractImm(r.fI, r.imm1Kind, r.imm1Shift, ext1, hasExt, extVal, w, pktAddr)
	if len(r.fBigI.bits) > 0 {
		d.imm2, _ = extractImm(r.fBigI, r.imm2Kind, r.imm2Shift, ext2, hasExt, extVal, w, pktAddr)
	}

	// Per-instruction normalization & formatting
	switch r.op {
	case opExt:
		d.kind = slotExt
		d.imm = int64((((w >> 16) & 0xfff) << 14) | (w & 0x3fff))
		d.text = fmt.Sprintf("immext(#0x%x)", uint32(d.imm)<<6)
	case opNop:
		d.kind, d.text = slotNop, "nop"
	case opAdd:
		d.kind, d.opcode = slotALU, core.OpAdd
		if r.mnemonic == "addrx" {
			d.rs, d.rt = d.rd, d.rs
		}
		d.text = fmt.Sprintf("%s = add(%s, %s)", rName(d.rd), rName(d.rs), rName(d.rt))
	case opSub:
		// True Qualcomm Hexagon ISA: Rd = sub(Rt, Rs) = Rt - Rs
		d.kind, d.opcode = slotALU, core.OpSub
		d.text = fmt.Sprintf("%s = sub(%s, %s)", rName(d.rd), rName(d.rt), rName(d.rs))
	case opAnd:
		d.kind, d.opcode = slotALU, core.OpAnd
		d.text = fmt.Sprintf("%s = and(%s, %s)", rName(d.rd), rName(d.rs), rName(d.rt))
	case opOr:
		d.kind, d.opcode = slotALU, core.OpOr
		d.text = fmt.Sprintf("%s = or(%s, %s)", rName(d.rd), rName(d.rs), rName(d.rt))
	case opXor:
		d.kind, d.opcode = slotALU, core.OpXor
		d.text = fmt.Sprintf("%s = xor(%s, %s)", rName(d.rd), rName(d.rs), rName(d.rt))
	case opCombineW:
		d.kind = slotCombine
		d.text = fmt.Sprintf("%s:%s = combine(%s, %s)", rName(d.rd+1), rName(d.rd), rName(d.rs), rName(d.rt))
	case opPXorT, opPXorF:
		d.kind, d.opcode = slotPredALU, core.OpXor
		bang := ""
		if !d.pSense {
			bang = "!"
		}
		d.text = fmt.Sprintf("if (%s%s) %s = xor(%s, %s)", bang, pName(d.pu), rName(d.rd), rName(d.rs), rName(d.rt))
	case opAddI:
		if r.mnemonic == "inc" {
			d.imm = 1
		} else if r.mnemonic == "dec" {
			d.imm = -1
		}
		d.kind, d.opcode = slotALUI, core.OpAdd
		d.text = fmt.Sprintf("%s = add(%s, #%d)", rName(d.rd), rName(d.rs), d.imm)
	case opAddSP:
		d.kind, d.opcode, d.rs = slotALUI, core.OpAdd, 29
		d.text = fmt.Sprintf("%s = add(r29, #%d)", rName(d.rd), d.imm)
	case opAndI:
		d.kind, d.opcode = slotALUI, core.OpAnd
		d.text = fmt.Sprintf("%s = and(%s, #%d)", rName(d.rd), rName(d.rs), d.imm)
	case opTfr:
		d.kind = slotTfr
		d.text = fmt.Sprintf("%s = %s", rName(d.rd), rName(d.rs))
	case opSxtB, opSxtH, opZxtB, opZxtH:
		d.kind = slotExtend
		d.text = fmt.Sprintf("%s = %s(%s)", rName(d.rd), r.mnemonic, rName(d.rs))
	case opTfrSI:
		d.kind = slotMovI
		d.text = fmt.Sprintf("%s = #%d", rName(d.rd), d.imm)
	case opPAddITNew:
		d.kind, d.opcode = slotPredALUI, core.OpAdd
		d.text = fmt.Sprintf("if (%s.new) %s = add(%s, #%d)", pName(d.pu), rName(d.rd), rName(d.rs), d.imm)
	case opCMovEIT, opCMovENewIT:
		d.kind = slotPredMovI
		ns := ""
		if d.pNew {
			ns = ".new"
		}
		d.text = fmt.Sprintf("if (%s%s) %s = #%d", pName(d.pu), ns, rName(d.rd), d.imm)
	case opCmpEq, opCmpGt, opCmpGtU:
		d.kind = slotCmp
		switch r.op {
		case opCmpEq:
			d.cond = irbuild.CmpEQ
		case opCmpGt:
			d.cond = irbuild.CmpSGT
		case opCmpGtU:
			d.cond = irbuild.CmpUGT
		}
		d.text = fmt.Sprintf("%s = %s(%s, %s)", pName(d.pd), r.mnemonic, rName(d.rs), rName(d.rt))
	case opCmpEqI, opCmpGtUI:
		d.kind = slotCmpI
		if r.op == opCmpEqI {
			d.cond = irbuild.CmpEQ
		} else {
			d.cond = irbuild.CmpUGT
		}
		d.text = fmt.Sprintf("%s = %s(%s, #%d)", pName(d.pd), r.mnemonic, rName(d.rs), d.imm)
	case opBitsClr:
		d.kind = slotBitsClr
		d.text = fmt.Sprintf("%s = bitsclr(%s, %s)", pName(d.pd), rName(d.rs), rName(d.rt))
	case opTstBitI:
		d.kind = slotTstBitI
		d.text = fmt.Sprintf("%s = tstbit(%s, #%d)", pName(d.pd), rName(d.rs), d.imm)
	case opAddIPC:
		d.kind = slotAddIPC
		d.text = fmt.Sprintf("%s = add(pc, #%d)", rName(d.rd), d.imm)
	case opCall:
		d.kind = slotCall
		d.text = fmt.Sprintf("call 0x%x", d.target)
	case opJump:
		d.kind = slotJump
		d.text = fmt.Sprintf("jump 0x%x", d.target)
	case opJumpCond:
		d.kind = slotJumpCond
		bang, ns := "", ""
		if !d.pSense {
			bang = "!"
		}
		if d.pNew {
			ns = ".new"
		}
		d.text = fmt.Sprintf("if (%s%s%s) jump 0x%x", bang, pName(d.pu), ns, d.target)
	case opJumpr:
		if r.mnemonic == "jumpr" && len(r.fS.bits) == 0 {
			d.rs = 31
		}
		d.kind = slotJumpr
		d.text = fmt.Sprintf("jumpr %s", rName(d.rs))
	case opJumprCond:
		d.kind = slotJumprCond
		d.text = fmt.Sprintf("if (%s) jumpr %s", pName(d.pu), rName(d.rs))
	case opJumpr31TNew:
		d.kind, d.rs, d.pu = slotJumprCond, 31, 0
		d.text = "if (p0.new) jumpr r31"
	case opDeallocReturn:
		if len(r.fS.bits) == 0 {
			d.rs = 30
		}
		d.kind = slotDeallocReturn
		d.text = fmt.Sprintf("dealloc_return(%s)", rName(d.rs))
	case opJ4CmpEqIJump:
		d.kind, d.pd, d.pu, d.cond = slotCmpJump, 0, 0, irbuild.CmpEQ
		d.text = fmt.Sprintf("p0 = cmp.eq(%s, #%d); if (%sp0.new) jump 0x%x", rName(d.rs), d.imm2, bangIf(!d.pSense), d.target)
	case opJ4CmpGtUIJump:
		d.kind, d.pd, d.pu, d.cond = slotCmpJump, 0, 0, irbuild.CmpUGT
		d.text = fmt.Sprintf("p0 = cmp.gtu(%s, #%d); if (%sp0.new) jump 0x%x", rName(d.rs), d.imm2, bangIf(!d.pSense), d.target)
	case opJ4CmpGtUJump:
		d.kind, d.pd, d.pu, d.cond = slotCmpJump, 0, 0, irbuild.CmpUGT
		d.text = fmt.Sprintf("p0 = cmp.gtu(%s, %s); if (p0.new) jump 0x%x", rName(d.rs), rName(d.rt), d.target)
	case opJ4JumpSetR:
		d.kind = slotJumpSetR
		d.text = fmt.Sprintf("%s = %s; jump 0x%x", rName(d.rd), rName(d.rs), d.target)
	case opLoadW:
		d.kind, d.width = slotLoad, 32
		d.text = fmt.Sprintf("%s = memw(%s + #%d)", rName(d.rd), rName(d.rs), d.imm)
	case opLoadD:
		d.kind, d.width = slotLoad, 64
		d.text = fmt.Sprintf("%s:%s = memd(%s + #%d)", rName(d.rd+1), rName(d.rd), rName(d.rs), d.imm)
	case opLoadWSP:
		d.kind, d.rs, d.width = slotLoad, 29, 32
		d.text = fmt.Sprintf("%s = memw(r29 + #%d)", rName(d.rd), d.imm)
	case opLoadDSP:
		d.kind, d.rs, d.width = slotLoad, 29, 64
		d.text = fmt.Sprintf("%s:%s = memd(r29 + #%d)", rName(d.rd+1), rName(d.rd), d.imm)
	case opLoadWRR:
		d.kind, d.width = slotLoadRR, 32
		d.text = fmt.Sprintf("%s = memw(%s + %s<<#%d)", rName(d.rd), rName(d.rs), rName(d.rt), d.imm)
	case opStoreW:
		d.kind, d.width = slotStore, 32
		d.text = fmt.Sprintf("memw(%s + #%d) = %s", rName(d.rs), d.imm, rName(d.rt))
	case opStoreD:
		d.kind, d.width = slotStore, 64
		d.text = fmt.Sprintf("memd(%s + #%d) = %s:%s", rName(d.rs), d.imm, rName(d.rt+1), rName(d.rt))
	case opStoreWSP:
		d.kind, d.rs, d.width = slotStore, 29, 32
		d.text = fmt.Sprintf("memw(r29 + #%d) = %s", d.imm, rName(d.rt))
	case opStoreDSP:
		d.kind, d.rs, d.width = slotStore, 29, 64
		d.text = fmt.Sprintf("memd(r29 + #%d) = %s:%s", d.imm, rName(d.rt+1), rName(d.rt))
	case opStoreWNew:
		d.kind, d.width = slotStore, 32
		d.text = fmt.Sprintf("memw(%s + #%d) = N%d.new", rName(d.rs), d.imm, d.nt)
	case opStoreWIImm:
		d.kind, d.width = slotStoreImm, 32
		d.text = fmt.Sprintf("memw(%s + #%d) = #%d", rName(d.rs), d.imm, d.imm2)
	case opStoreWNewRR:
		d.kind, d.width = slotStoreRR, 32
		d.text = fmt.Sprintf("memw(%s + %s<<#%d) = N%d.new", rName(d.rs), rName(d.rt), d.imm, d.nt)
	case opAllocFrame:
		d.kind = slotAllocFrame
		d.text = fmt.Sprintf("allocframe(#%d)", d.imm)
	case opMpyI:
		d.kind, d.opcode = slotALU, core.OpMul
		d.text = fmt.Sprintf("%s = mpyi(%s, %s)", rName(d.rd), rName(d.rs), rName(d.rt))
	case opMpySIP, opMacSIP, opAccI, opXorXAcc, opMpyRIAddI,
		opAddAslRRRI, opAsrIR, opLsrIRAcc, opLsrIRXAcc, opAslIRXAcc,
		opRolIR, opRolIRXAcc, opAslRP, opLsrRRAnd, opAddIAslRI, opAddILsrRI:
		d.kind = slotSpecialALU
		d.text = fmt.Sprintf("%s %s", r.mnemonic, rName(d.rd))
	}
	return d
}

func bangIf(neg bool) string {
	if neg {
		return "!"
	}
	return ""
}

func decodeSlot32(w uint32, pktAddr, addr uint64, hasExt bool, extVal uint32, extAddr uint64) slotInsn {
	iclass := (w >> 28) & 0xf
	for i := range rules32[iclass] {
		r := &rules32[iclass][i]
		if (w & r.mask) == r.val {
			return applyRule(r, w, pktAddr, addr, hasExt, extVal, extAddr)
		}
	}
	// Preserve legacy loop0 and 0x5c conditional jump encodings.
	switch iclass {
	case 0x6:
		sub := (w >> 24) & 0xf
		if sub == 0x0 || sub == 0x9 {
			d := slotInsn{addr: addr, word: w, pu: -1, kind: slotLoop0, mnemonic: "loop0"}
			off := irbuild.SignExtend(uint64(((w>>3)&0x7f)<<2), 9)
			d.target = uint64(int64(pktAddr) + off)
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
		if ((w >> 24) & 0xf) == 0xc {
			pu := int((w >> 8) & 3)
			neg := ((w >> 21) & 1) != 0
			isNew := ((w >> 11) & 1) != 0
			off := irbuild.SignExtend(uint64(((w>>16)&0x1f)<<8|(w&0xff)), 13) << 2
			d := slotInsn{
				addr:     addr,
				word:     w,
				kind:     slotJumpCond,
				op:       opJumpCond,
				mnemonic: "jump",
				pu:       pu,
				pSense:   !neg,
				pNew:     isNew,
				target:   uint64(int64(pktAddr) + off),
			}
			d.text = fmt.Sprintf("if (%s%s%s) jump 0x%x", bangIf(neg), pName(pu), map[bool]string{true: ".new"}[isNew], d.target)
			return d
		}
	case 0x9:
		if ((w >> 21) & 0x7f) == 0x4c {
			rs := int((w >> 16) & 0x1f)
			rd := int(w & 0x1f)
			imm := int64(((w >> 5) & 0x1ff) * 4)
			return slotInsn{
				addr: addr, word: w, pu: -1, kind: slotLoad, op: opLoadW, mnemonic: "memw",
				rd: rd, rs: rs, imm: imm, width: 32,
				text: fmt.Sprintf("%s = memw(%s + #%d)", rName(rd), rName(rs), imm),
			}
		}
	case 0xa:
		if ((w >> 22) & 0x3f) == 0x26 {
			rs := int((w >> 16) & 0x1f)
			rt := int((w >> 8) & 0x1f)
			imm := int64((w & 0x3f) * 4)
			pNew := ((w >> 21) & 1) != 0
			suffix := ""
			if pNew {
				suffix = ".new"
			}
			return slotInsn{
				addr: addr, word: w, pu: -1, kind: slotStore, op: opStoreW, mnemonic: "memw",
				rs: rs, rt: rt, imm: imm, width: 32, pNew: pNew,
				text: fmt.Sprintf("memw(%s + #%d) = %s%s", rName(rs), imm, rName(rt), suffix),
			}
		}
	}
	return slotInsn{addr: addr, word: w, pu: -1, kind: slotInvalid, mnemonic: "unknown", text: fmt.Sprintf(".word 0x%08x", w)}
}

func decodeSubInsn(cls subClass, bits13 uint32, pktAddr, addr uint64, hasExt bool, extVal uint32, extAddr uint64) slotInsn {
	for i := range rulesSub[cls] {
		r := &rulesSub[cls][i]
		if (bits13 & r.mask) == r.val {
			return applyRule(r, bits13, pktAddr, addr, hasExt, extVal, extAddr)
		}
	}
	return slotInsn{addr: addr, word: bits13, pu: -1, kind: slotInvalid, mnemonic: "unknown", text: fmt.Sprintf(".subinsn 0x%04x", bits13)}
}

func decodeDuplex(w uint32, pktAddr, addr uint64, hasExt bool, extVal uint32, extAddr uint64) (slotInsn, slotInsn) {
	dic := (((w >> 29) & 7) << 1) | ((w >> 13) & 1)
	pair := duplexClasses[dic]
	s1 := (w >> 16) & 0x1fff
	s0 := w & 0x1fff
	// Only Slot 1 (high 13 bits) receives a preceding immext extender.
	return decodeSubInsn(pair[0], s1, pktAddr, addr, hasExt, extVal, extAddr),
		decodeSubInsn(pair[1], s0, pktAddr, addr, false, 0, 0)
}
