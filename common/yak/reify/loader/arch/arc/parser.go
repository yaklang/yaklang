// Package arc parses Synopsys ARCv2 (ARCompact EM/HS) 32-bit variable-length
// (16/32-bit + optional 32-bit LIMM) machine code into LowIR.
package arc

import (
	"context"
	"encoding/binary"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/irbuild"
)

// Parser implements core.Parser, core.Disassembler, and core.BoundaryDiscoverer
// for 32-bit Synopsys ARCv2 little-endian binaries and firmware.
type Parser struct{}

var (
	_ core.Parser                    = Parser{}
	_ core.Disassembler              = Parser{}
	_ core.BoundaryDiscoverer        = Parser{}
	_ core.ContextBoundaryDiscoverer = Parser{}
)

func (Parser) Kind() core.Architecture { return core.ArchARC }
func (Parser) Name() string            { return "arc" }
func (Parser) Available() bool         { return true }

// Facts describes the ARCv2 ABI: r0..r7 arguments, r0 return value,
// r28 stack pointer (sp), r31 return address (blink), r13..r25 callee-saved.
func (Parser) Facts() core.ArchFacts {
	return core.ArchFacts{
		Frame: core.FrameModel{
			StackPointer:  "r28",
			FramePointer:  "r27",
			ReturnAddress: "r31",
			CalleeSaved:   []string{"r13", "r14", "r15", "r16", "r17", "r18", "r19", "r20", "r21", "r22", "r23", "r24", "r25"},
			StackGrowth:   -1,
		},
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingPlain,
			Width:     32,
			Arguments: []string{"r0", "r1", "r2", "r3", "r4", "r5", "r6", "r7"},
			Return:    "r0",
		},
	}
}

func (Parser) Check(target core.Target) error {
	if target.Architecture != core.ArchARC {
		return fmt.Errorf("wanted architecture %s, got %s", core.ArchARC, target.Architecture)
	}
	if target.Bits != 0 && target.Bits != 32 {
		return fmt.Errorf("arc requires 32-bit addresses, got %d", target.Bits)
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
	kindB
	kindBL
	kindBcond
	kindBRcc
	kindBRccI
	kindJ
	kindJL
	kindIntrinsic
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
	hasCond  bool
	limmBase bool
	width    uint16
}

func rName(r int) string { return fmt.Sprintf("r%d", r&31) }

func compactReg(r3 int) int {
	if r3 < 4 {
		return r3
	}
	return 8 + r3
}

func arcCond(q uint32) (string, irbuild.CompareKind) {
	switch q & 0x1f {
	case 0x01:
		return "eq", irbuild.CmpEQ
	case 0x02:
		return "ne", irbuild.CmpNE
	case 0x03:
		return "p", irbuild.CmpSGE
	case 0x04:
		return "n", irbuild.CmpSLT
	case 0x05:
		return "lo", irbuild.CmpULT
	case 0x06:
		return "hs", irbuild.CmpUGE
	case 0x07:
		return "vs", irbuild.CmpNE
	case 0x08:
		return "vc", irbuild.CmpEQ
	case 0x09:
		return "gt", irbuild.CmpSGT
	case 0x0a:
		return "ge", irbuild.CmpSGE
	case 0x0b:
		return "lt", irbuild.CmpSLT
	case 0x0c:
		return "le", irbuild.CmpSLE
	case 0x0d:
		return "hi", irbuild.CmpUGT
	case 0x0e:
		return "ls", irbuild.CmpULE
	case 0x0f:
		return "pnz", irbuild.CmpSGT
	}
	return "ne", irbuild.CmpNE
}

func decodeOne(buf []byte, addr uint64) (decodedInsn, error) {
	if len(buf) < 2 {
		return decodedInsn{}, fmt.Errorf("truncated arc instruction at 0x%x", addr)
	}
	h0 := binary.LittleEndian.Uint16(buf[:2])
	major := (h0 >> 11) & 0x1f

	// ARCv2 rule: major opcodes 0x0c..0x1f are 16-bit compact instructions;
	// major opcodes 0x00..0x0b are 32-bit instructions (middle-endian halfwords).
	if major >= 0x0c {
		raw := append([]byte(nil), buf[:2]...)
		d := decodedInsn{addr: addr, size: 2, raw: raw}
		switch major {
		case 0x0f:
			sub := h0 & 0x1f
			b := compactReg(int((h0 >> 8) & 7))
			c := compactReg(int((h0 >> 5) & 7))
			switch {
			case h0 == 0x78e0:
				d.kind, d.mnemonic, d.text = kindNop, "nop_s", "nop_s"
				return d, nil
			case h0 == 0x7ee0: // j_s [blink]
				d.kind, d.mnemonic, d.rs = kindJ, "j_s", 31
				d.text = "j_s [blink]"
				return d, nil
			case sub == 0x00:
				if c == 0 {
					d.kind, d.mnemonic, d.rs = kindJ, "j_s", b
					d.text = fmt.Sprintf("j_s [%s]", rName(b))
					return d, nil
				}
				if c == 1 {
					d.kind, d.mnemonic, d.rs = kindJ, "j_s.d", b
					d.text = fmt.Sprintf("j_s.d [%s]", rName(b))
					return d, nil
				}
				if c == 2 {
					d.kind, d.mnemonic, d.rs = kindJL, "jl_s", b
					d.text = fmt.Sprintf("jl_s [%s]", rName(b))
					return d, nil
				}
				if c == 6 {
					d.kind, d.mnemonic, d.rs = kindIntrinsic, "jne_s", 31
					d.text = fmt.Sprintf("jne_s [%s]", rName(31))
					return d, nil
				}
				if c == 7 && b == 7 {
					d.kind, d.mnemonic = kindIntrinsic, "unimp_s"
					d.text = "unimp_s"
					return d, nil
				}
				if (h0 & 0x00ff) == 0x00ff {
					d.kind, d.mnemonic = kindIntrinsic, "brk_s"
					d.text = "brk_s"
					return d, nil
				}
			case sub == 0x02:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "sub_s", core.OpSub, b, b, c
				d.text = fmt.Sprintf("sub_s %s, %s, %s", rName(b), rName(b), rName(c))
				return d, nil
			case sub == 0x04:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "and_s", core.OpAnd, b, b, c
				d.text = fmt.Sprintf("and_s %s, %s, %s", rName(b), rName(b), rName(c))
				return d, nil
			case sub == 0x05:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "or_s", core.OpOr, b, b, c
				d.text = fmt.Sprintf("or_s %s, %s, %s", rName(b), rName(b), rName(c))
				return d, nil
			case sub == 0x07:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "xor_s", core.OpXor, b, b, c
				d.text = fmt.Sprintf("xor_s %s, %s, %s", rName(b), rName(b), rName(c))
				return d, nil
			case sub == 0x0c:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "mpy_s", core.OpMul, b, b, c
				d.text = fmt.Sprintf("mpy_s %s, %s, %s", rName(b), rName(b), rName(c))
				return d, nil
			case sub == 0x18:
				d.kind, d.mnemonic, d.rs, d.rt = kindCmp, "cmp_s", b, c
				d.text = fmt.Sprintf("cmp_s %s, %s", rName(b), rName(c))
				return d, nil
			case sub == 0x06:
				d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindIntrinsic, "bic_s", b, b, c
				d.text = fmt.Sprintf("bic_s %s, %s, %s", rName(b), rName(b), rName(c))
				return d, nil
			case sub == 0x09:
				d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindIntrinsic, "mpyw_s", b, b, c
				d.text = fmt.Sprintf("mpyw_s %s, %s, %s", rName(b), rName(b), rName(c))
				return d, nil
			case sub == 0x0a:
				d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindIntrinsic, "mpyuw_s", b, b, c
				d.text = fmt.Sprintf("mpyuw_s %s, %s, %s", rName(b), rName(b), rName(c))
				return d, nil
			case sub == 0x0d:
				d.kind, d.mnemonic, d.rd, d.rs = kindIntrinsic, "sexb_s", b, c
				d.text = fmt.Sprintf("sexb_s %s, %s", rName(b), rName(c))
				return d, nil
			case sub == 0x0e:
				d.kind, d.mnemonic, d.rd, d.rs = kindIntrinsic, "sexh_s", b, c
				d.text = fmt.Sprintf("sexh_s %s, %s", rName(b), rName(c))
				return d, nil
			case sub == 0x0f:
				d.kind, d.mnemonic, d.rd, d.rs = kindIntrinsic, "extb_s", b, c
				d.text = fmt.Sprintf("extb_s %s, %s", rName(b), rName(c))
				return d, nil
			case sub == 0x10:
				d.kind, d.mnemonic, d.rd, d.rs = kindIntrinsic, "exth_s", b, c
				d.text = fmt.Sprintf("exth_s %s, %s", rName(b), rName(c))
				return d, nil
			case sub == 0x11:
				d.kind, d.mnemonic, d.rd, d.rs = kindIntrinsic, "abs_s", b, c
				d.text = fmt.Sprintf("abs_s %s, %s", rName(b), rName(c))
				return d, nil
			case sub == 0x12:
				d.kind, d.mnemonic, d.rd, d.rs = kindIntrinsic, "not_s", b, c
				d.text = fmt.Sprintf("not_s %s, %s", rName(b), rName(c))
				return d, nil
			case sub == 0x13:
				d.kind, d.mnemonic, d.rd, d.rs = kindIntrinsic, "neg_s", b, c
				d.text = fmt.Sprintf("neg_s %s, %s", rName(b), rName(c))
				return d, nil
			case sub == 0x14, sub == 0x15, sub == 0x16:
				mn := fmt.Sprintf("add%d_s", sub-0x13)
				d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindIntrinsic, mn, b, b, c
				d.text = fmt.Sprintf("%s %s, %s, %s", mn, rName(b), rName(b), rName(c))
				return d, nil
			case sub == 0x1b:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "asl_s", core.OpShl, b, b, c
				d.text = fmt.Sprintf("asl_s %s, %s", rName(b), rName(c))
				return d, nil
			case sub == 0x1c:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "asr_s", core.OpAShr, b, b, c
				d.text = fmt.Sprintf("asr_s %s, %s", rName(b), rName(c))
				return d, nil
			case sub == 0x1d:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "lsr_s", core.OpLShr, b, b, c
				d.text = fmt.Sprintf("lsr_s %s, %s", rName(b), rName(c))
				return d, nil
			case h0 == 0x79e0:
				d.kind, d.mnemonic = kindIntrinsic, "unimp_s"
				d.text = "unimp_s"
				return d, nil
			case h0 == 0x7fff:
				d.kind, d.mnemonic = kindIntrinsic, "brk_s"
				d.text = "brk_s"
				return d, nil
			case (h0 & 0xf8ff) == 0x7820:
				d.kind, d.mnemonic, d.rs = kindJ, "j_s.d", b
				d.text = fmt.Sprintf("j_s.d [%s]", rName(b))
				return d, nil
			case h0 == 0x7de0:
				d.kind, d.mnemonic, d.rs = kindIntrinsic, "jne_s", 31
				d.text = "jne_s [%blink]"
				return d, nil
			}
		case 0x17:
			b := compactReg(int((h0 >> 8) & 7))
			sub := (h0 >> 5) & 7
			u5 := int64(h0 & 0x1f)
			switch sub {
			case 4:
				d.kind, d.mnemonic, d.rd, d.rs, d.imm = kindIntrinsic, "bset_s", b, b, u5
				d.text = fmt.Sprintf("bset_s %s, %s, %d", rName(b), rName(b), u5)
				return d, nil
			case 5:
				d.kind, d.mnemonic, d.rd, d.rs, d.imm = kindIntrinsic, "bclr_s", b, b, u5
				d.text = fmt.Sprintf("bclr_s %s, %s, %d", rName(b), rName(b), u5)
				return d, nil
			case 6:
				d.kind, d.mnemonic, d.rd, d.rs, d.imm = kindIntrinsic, "bmsk_s", b, b, u5
				d.text = fmt.Sprintf("bmsk_s %s, %s, %d", rName(b), rName(b), u5)
				return d, nil
			case 7:
				d.kind, d.mnemonic, d.rs, d.imm = kindIntrinsic, "btst_s", b, u5
				d.text = fmt.Sprintf("btst_s %s, %d", rName(b), u5)
				return d, nil
			}
		case 0x0c:
			b := compactReg(int((h0 >> 8) & 7))
			c := compactReg(int((h0 >> 5) & 7))
			a := compactReg(int(h0 & 7))
			sub := (h0 >> 3) & 3
			switch sub {
			case 0:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "add_s", core.OpAdd, a, b, c
				d.text = fmt.Sprintf("add_s %s, %s, %s", rName(a), rName(b), rName(c))
				return d, nil
			case 1:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "sub_s", core.OpSub, a, b, c
				d.text = fmt.Sprintf("sub_s %s, %s, %s", rName(a), rName(b), rName(c))
				return d, nil
			case 2:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "asl_s", core.OpShl, a, b, c
				d.text = fmt.Sprintf("asl_s %s, %s, %s", rName(a), rName(b), rName(c))
				return d, nil
			case 3:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "asr_s", core.OpAShr, a, b, c
				d.text = fmt.Sprintf("asr_s %s, %s, %s", rName(a), rName(b), rName(c))
				return d, nil
			}
		case 0x0d:
			b := compactReg(int((h0 >> 8) & 7))
			c := compactReg(int((h0 >> 5) & 7))
			u3 := int64(h0 & 7)
			sub := (h0 >> 3) & 3
			switch sub {
			case 0:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "add_s", core.OpAdd, c, b, u3
				d.text = fmt.Sprintf("add_s %s, %s, %d", rName(c), rName(b), u3)
				return d, nil
			case 1:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "sub_s", core.OpSub, c, b, u3
				d.text = fmt.Sprintf("sub_s %s, %s, %d", rName(c), rName(b), u3)
				return d, nil
			case 2:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "asl_s", core.OpShl, c, b, u3
				d.text = fmt.Sprintf("asl_s %s, %s, %d", rName(c), rName(b), u3)
				return d, nil
			case 3:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "asr_s", core.OpAShr, c, b, u3
				d.text = fmt.Sprintf("asr_s %s, %s, %d", rName(c), rName(b), u3)
				return d, nil
			}
		case 0x0e:
			b := compactReg(int((h0 >> 8) & 7))
			h := int(((h0 & 7) << 3) | ((h0 >> 5) & 7))
			sub := (h0 >> 3) & 3
			switch sub {
			case 0:
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.rt = kindALU, "add_s", core.OpAdd, b, b, h&31
				d.text = fmt.Sprintf("add_s %s, %s, %s", rName(b), rName(b), rName(h&31))
				return d, nil
			case 1:
				d.kind, d.mnemonic, d.rd, d.rs = kindMov, "mov_s", b, h&31
				d.text = fmt.Sprintf("mov_s %s, %s", rName(b), rName(h&31))
				return d, nil
			case 2:
				d.kind, d.mnemonic, d.rs, d.rt = kindCmp, "cmp_s", b, h&31
				d.text = fmt.Sprintf("cmp_s %s, %s", rName(b), rName(h&31))
				return d, nil
			case 3:
				d.kind, d.mnemonic, d.rd, d.rs = kindMov, "mov_s.ne", b, h&31
				d.text = fmt.Sprintf("mov_s.ne %s, %s", rName(b), rName(h&31))
				return d, nil
			}
		case 0x1b:
			b := compactReg(int((h0 >> 8) & 7))
			u8 := int64(h0 & 0xff)
			d.kind, d.mnemonic, d.rd, d.imm = kindMovI, "mov_s", b, u8
			d.text = fmt.Sprintf("mov_s %s, %d", rName(b), u8)
			return d, nil
		case 0x1c:
			b := compactReg(int((h0 >> 8) & 7))
			u7 := int64(h0 & 0x7f)
			if (h0 & 0x80) == 0 {
				d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "add_s", core.OpAdd, b, b, u7
				d.text = fmt.Sprintf("add_s %s, %s, %d", rName(b), rName(b), u7)
			} else {
				d.kind, d.mnemonic, d.rs, d.imm = kindCmpI, "cmp_s", b, u7
				d.text = fmt.Sprintf("cmp_s %s, %d", rName(b), u7)
			}
			return d, nil
		case 0x18:
			u7 := int64((h0 & 0x1f) * 4)
			sub := (h0 >> 5) & 7
			b := compactReg(int((h0 >> 8) & 7))
			switch sub {
			case 0:
				d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width = kindLoad, "ld_s", b, 28, u7, 32
				d.text = fmt.Sprintf("ld_s %s, [r28, %d]", rName(b), u7)
				return d, nil
			case 1:
				d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width = kindLoad, "ldb_s", b, 28, int64(h0&0x1f), 8
				d.text = fmt.Sprintf("ldb_s %s, [r28, %d]", rName(b), h0&0x1f)
				return d, nil
			case 2:
				d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = kindStore, "stb_s", b, 28, int64(h0&0x1f), 8
				d.text = fmt.Sprintf("stb_s %s, [r28, %d]", rName(b), h0&0x1f)
				return d, nil
			case 4:
				d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = kindStore, "st_s", b, 28, u7, 32
				d.text = fmt.Sprintf("st_s %s, [r28, %d]", rName(b), u7)
				return d, nil
			case 5:
				if b == 0 {
					d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "add_s", core.OpAdd, 28, 28, u7
					d.text = fmt.Sprintf("add_s r28, r28, %d", u7)
				} else {
					d.kind, d.mnemonic, d.opcode, d.rd, d.rs, d.imm = kindALUI, "sub_s", core.OpSub, 28, 28, u7
					d.text = fmt.Sprintf("sub_s r28, r28, %d", u7)
				}
				return d, nil
			case 6: // push_s
				d.kind, d.mnemonic, d.rs = kindIntrinsic, "push_s", int(h0&0x1f)
				d.text = fmt.Sprintf("push_s %s", rName(d.rs))
				return d, nil
			case 7: // pop_s
				d.kind, d.mnemonic, d.rd = kindIntrinsic, "pop_s", int(h0&0x1f)
				d.text = fmt.Sprintf("pop_s %s", rName(d.rd))
				return d, nil
			}
		case 0x10:
			b := compactReg(int((h0 >> 8) & 7))
			c := compactReg(int((h0 >> 5) & 7))
			u7 := int64((h0 & 0x1f) * 4)
			d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width = kindLoad, "ld_s", c, b, u7, 32
			d.text = fmt.Sprintf("ld_s %s, [%s, %d]", rName(c), rName(b), u7)
			return d, nil
		case 0x14:
			b := compactReg(int((h0 >> 8) & 7))
			c := compactReg(int((h0 >> 5) & 7))
			u7 := int64((h0 & 0x1f) * 4)
			d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = kindStore, "st_s", c, b, u7, 32
			d.text = fmt.Sprintf("st_s %s, [%s, %d]", rName(c), rName(b), u7)
			return d, nil
		case 0x16:
			b := compactReg(int((h0 >> 8) & 7))
			c := compactReg(int((h0 >> 5) & 7))
			u6 := int64((h0 & 0x1f) * 2)
			d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = kindStore, "sth_s", c, b, u6, 16
			d.text = fmt.Sprintf("sth_s %s, [%s, %d]", rName(c), rName(b), u6)
			return d, nil
		case 0x1a:
			b := compactReg(int((h0 >> 8) & 7))
			u10 := int64((h0 & 0xff) * 4)
			d.kind, d.mnemonic, d.rd, d.imm, d.width = kindLoad, "ld_s", b, u10, 32
			d.text = fmt.Sprintf("ld_s %s, [pcl, %d]", rName(b), u10)
			return d, nil
		case 0x1d:
			b := compactReg(int((h0 >> 8) & 7))
			off := irbuild.SignExtend(uint64(h0&0x7f), 7) * 2
			d.target = uint64(int64(addr&^uint64(3)) + off)
			d.rs, d.imm = b, 0
			if (h0 & 0x80) == 0 {
				d.kind, d.mnemonic, d.cond = kindBRccI, "breq_s", irbuild.CmpEQ
			} else {
				d.kind, d.mnemonic, d.cond = kindBRccI, "brne_s", irbuild.CmpNE
			}
			d.text = fmt.Sprintf("%s %s, 0, 0x%x", d.mnemonic, rName(b), d.target)
			return d, nil
		case 0x1e:
			sub := (h0 >> 9) & 3
			off := irbuild.SignExtend(uint64(h0&0x1ff), 9) * 2
			d.target = uint64(int64(addr&^uint64(3)) + off)
			switch sub {
			case 0:
				d.kind, d.mnemonic = kindB, "b_s"
				d.text = fmt.Sprintf("b_s 0x%x", d.target)
				return d, nil
			case 1:
				d.kind, d.mnemonic, d.cond = kindBcond, "beq_s", irbuild.CmpEQ
				d.text = fmt.Sprintf("beq_s 0x%x", d.target)
				return d, nil
			case 2:
				d.kind, d.mnemonic, d.cond = kindBcond, "bne_s", irbuild.CmpNE
				d.text = fmt.Sprintf("bne_s 0x%x", d.target)
				return d, nil
			case 3:
				off6 := irbuild.SignExtend(uint64(h0&0x3f), 6) * 2
				d.target = uint64(int64(addr&^uint64(3)) + off6)
				sub3 := (h0 >> 6) & 7
				bcc := [8]string{"bgt_s", "bge_s", "blt_s", "ble_s", "bhi_s", "bhs_s", "blo_s", "bls_s"}[sub3]
				d.kind, d.mnemonic, d.cond = kindBcond, bcc, irbuild.CmpNE
				d.text = fmt.Sprintf("%s 0x%x", bcc, d.target)
				return d, nil
			}
		case 0x1f:
			off := irbuild.SignExtend(uint64(h0&0x7ff), 11) * 4
			d.target = uint64(int64(addr&^uint64(3)) + off)
			d.kind, d.mnemonic = kindBL, "bl_s"
			d.text = fmt.Sprintf("bl_s 0x%x", d.target)
			return d, nil
		}
		return decodedInsn{addr: addr, size: 2, raw: raw, kind: kindInvalid, mnemonic: "unknown_s", text: fmt.Sprintf(".short 0x%04x", h0)}, nil
	}

	// 32-bit ARCv2 instruction: middle-endian (high16 first, then low16).
	if len(buf) < 4 {
		return decodedInsn{}, fmt.Errorf("truncated 32-bit arc instruction at 0x%x", addr)
	}
	h1 := binary.LittleEndian.Uint16(buf[2:4])
	w := (uint32(h0) << 16) | uint32(h1)
	raw := append([]byte(nil), buf[:4]...)
	d := decodedInsn{addr: addr, size: 4, raw: raw}

	switch major {
	case 0x00:
		s10 := (w >> 6) & 0x3ff
		s10hi := (w >> 17) & 0x3ff
		q := w & 0x1f
		off := irbuild.SignExtend(uint64((s10hi<<10)|s10), 20) * 2
		d.target = uint64(int64(addr&^uint64(3)) + off)
		if (w&(1<<16)) != 0 || q == 0 {
			d.kind, d.mnemonic = kindB, "b"
			d.text = fmt.Sprintf("b 0x%x", d.target)
		} else {
			cn, cc := arcCond(q)
			d.kind, d.mnemonic, d.cond = kindBcond, "b"+cn, cc
			d.text = fmt.Sprintf("b%s 0x%x", cn, d.target)
		}
		return d, nil
	case 0x01:
		if (w & (1 << 16)) != 0 {
			b := int(((w >> 24) & 7) | (((w >> 12) & 7) << 3))
			c := int((w >> 6) & 0x3f)
			useImm := (w & (1 << 4)) != 0
			s8 := (((w >> 15) & 1) << 7) | ((w >> 17) & 0x7f)
			off := irbuild.SignExtend(uint64(s8), 8) * 2
			d.target = uint64(int64(addr&^uint64(3)) + off)
			d.rs = b & 31
			var mn string
			var cc irbuild.CompareKind
			switch w & 7 {
			case 0:
				mn, cc = "breq", irbuild.CmpEQ
			case 1:
				mn, cc = "brne", irbuild.CmpNE
			case 2:
				mn, cc = "brlt", irbuild.CmpSLT
			case 3:
				mn, cc = "brge", irbuild.CmpSGE
			case 4:
				mn, cc = "brlo", irbuild.CmpULT
			case 5:
				mn, cc = "brhs", irbuild.CmpUGE
			}
			if mn != "" {
				d.mnemonic, d.cond = mn, cc
				if useImm {
					d.kind, d.imm = kindBRccI, int64(c)
					d.text = fmt.Sprintf("%s %s, %d, 0x%x", mn, rName(d.rs), d.imm, d.target)
				} else {
					d.kind, d.rt = kindBRcc, c&31
					d.text = fmt.Sprintf("%s %s, %s, 0x%x", mn, rName(d.rs), rName(d.rt), d.target)
				}
				return d, nil
			}
		}
		s10 := (w >> 6) & 0x3ff
		s10hi := (w >> 17) & 0x3ff
		off := irbuild.SignExtend(uint64((s10hi<<10)|s10), 20) * 4
		d.target = uint64(int64(addr&^uint64(3)) + off)
		d.kind, d.mnemonic = kindBL, "bl"
		d.text = fmt.Sprintf("bl 0x%x", d.target)
		return d, nil
	case 0x02:
		b := int(((w >> 24) & 7) | (((w >> 12) & 7) << 3))
		a := int(w & 0x3f)
		s9 := irbuild.SignExtend(uint64(((w>>16)&0xff)|(((w>>15)&1)<<8)), 9)
		zz := (w >> 7) & 3
		signExt := (w>>6)&1 != 0
		aa := (w >> 9) & 3
		mn := "ld"
		width := uint16(32)
		switch zz {
		case 1:
			mn, width = "ldb", 8
		case 2:
			mn, width = "ldh", 16
		}
		if signExt && width < 32 {
			mn += ".x"
		}
		switch aa {
		case 1:
			mn += ".aw"
		case 2:
			mn += ".ab"
		case 3:
			mn += ".as"
		}
		if b == 62 {
			if len(buf) < 8 {
				return decodedInsn{}, fmt.Errorf("truncated arc LIMM load at 0x%x", addr)
			}
			lh0 := binary.LittleEndian.Uint16(buf[4:6])
			lh1 := binary.LittleEndian.Uint16(buf[6:8])
			limmVal := int64(int32((uint32(lh0) << 16) | uint32(lh1)))
			d.size = 8
			d.raw = append([]byte(nil), buf[:8]...)
			d.kind, d.mnemonic, d.rd, d.imm, d.limmBase, d.width = kindLoad, mn, a&31, limmVal, true, width
			d.text = fmt.Sprintf("%s %s, [%d]", mn, rName(d.rd), uint32(limmVal))
			return d, nil
		}
		d.kind, d.mnemonic, d.rd, d.rs, d.imm, d.width = kindLoad, mn, a&31, b&31, s9, width
		d.text = fmt.Sprintf("%s %s, [%s, %d]", mn, rName(d.rd), rName(d.rs), s9)
		return d, nil
	case 0x03:
		b := int(((w >> 24) & 7) | (((w >> 12) & 7) << 3))
		c := int((w >> 6) & 0x3f)
		s9 := irbuild.SignExtend(uint64(((w>>16)&0xff)|(((w>>15)&1)<<8)), 9)
		zz := (w >> 1) & 3
		aa := (w >> 3) & 3
		mn := "st"
		width := uint16(32)
		switch zz {
		case 1:
			mn, width = "stb", 8
		case 2:
			mn, width = "sth", 16
		}
		switch aa {
		case 1:
			mn += ".aw"
		case 2:
			mn += ".ab"
		case 3:
			mn += ".as"
		}
		if b == 62 {
			if len(buf) < 8 {
				return decodedInsn{}, fmt.Errorf("truncated arc LIMM store at 0x%x", addr)
			}
			lh0 := binary.LittleEndian.Uint16(buf[4:6])
			lh1 := binary.LittleEndian.Uint16(buf[6:8])
			limmVal := int64(int32((uint32(lh0) << 16) | uint32(lh1)))
			d.size = 8
			d.raw = append([]byte(nil), buf[:8]...)
			d.kind, d.mnemonic, d.rt, d.imm, d.limmBase, d.width = kindStore, mn, c&31, limmVal, true, width
			d.text = fmt.Sprintf("%s %s, [%d]", mn, rName(d.rt), uint32(limmVal))
			return d, nil
		}
		d.kind, d.mnemonic, d.rt, d.rs, d.imm, d.width = kindStore, mn, c&31, b&31, s9, width
		d.text = fmt.Sprintf("%s %s, [%s, %d]", mn, rName(d.rt), rName(d.rs), s9)
		return d, nil
	case 0x04:
		p := (w >> 22) & 3
		sub := (w >> 16) & 0x3f
		b := int(((w >> 24) & 7) | (((w >> 12) & 7) << 3))
		c := int((w >> 6) & 0x3f)
		a := int(w & 0x3f)
		hasLimm := p == 0 && c == 62
		var limmVal int64
		if hasLimm {
			if len(buf) < 8 {
				return decodedInsn{}, fmt.Errorf("truncated arc LIMM instruction at 0x%x", addr)
			}
			lh0 := binary.LittleEndian.Uint16(buf[4:6])
			lh1 := binary.LittleEndian.Uint16(buf[6:8])
			limmVal = int64(int32((uint32(lh0) << 16) | uint32(lh1)))
			d.size = 8
			d.raw = append([]byte(nil), buf[:8]...)
		}
		if sub == 0x20 {
			if hasLimm {
				d.kind, d.mnemonic, d.imm, d.limmBase = kindJ, "j", limmVal, true
				d.text = fmt.Sprintf("j %d", uint32(limmVal))
				return d, nil
			}
			d.kind, d.mnemonic, d.rs = kindJ, "j", c&31
			d.text = fmt.Sprintf("j [%s]", rName(d.rs))
			return d, nil
		}
		if sub == 0x22 {
			d.kind, d.mnemonic, d.rs = kindJL, "jl", c&31
			d.text = fmt.Sprintf("jl [%s]", rName(d.rs))
			return d, nil
		}
		if sub == 0x0a {
			flagSfx := ""
			if (w & (1 << 15)) != 0 {
				flagSfx = ".f"
			}
			d.rd = b & 31
			if p == 1 {
				d.kind, d.mnemonic, d.imm = kindMovI, "mov"+flagSfx, int64(c)
				d.text = fmt.Sprintf("%s %s, %d", d.mnemonic, rName(d.rd), d.imm)
				return d, nil
			}
			if p == 2 {
				d.kind, d.mnemonic, d.imm = kindMovI, "mov"+flagSfx, irbuild.SignExtend(uint64((uint32(a&0x3f)<<6)|uint32(c)), 12)
				d.text = fmt.Sprintf("%s %s, %d", d.mnemonic, rName(d.rd), d.imm)
				return d, nil
			}
			if p == 3 {
				q := w & 0x1f
				useU6 := (w & (1 << 5)) != 0
				mn := "mov"
				if q != 0 {
					cn, cc := arcCond(q)
					mn += "." + cn
					d.cond, d.hasCond = cc, true
				}
				mn += flagSfx
				d.mnemonic = mn
				if useU6 {
					d.kind, d.imm = kindMovI, int64(c)
					d.text = fmt.Sprintf("%s %s, %d", mn, rName(d.rd), d.imm)
				} else {
					d.kind, d.rs = kindMov, c&31
					d.text = fmt.Sprintf("%s %s, %s", mn, rName(d.rd), rName(d.rs))
				}
				return d, nil
			}
			if hasLimm {
				d.kind, d.mnemonic, d.imm = kindMovI, "mov"+flagSfx, limmVal
				d.text = fmt.Sprintf("%s %s, 0x%x", d.mnemonic, rName(d.rd), uint32(limmVal))
				return d, nil
			}
			d.kind, d.mnemonic, d.rs = kindMov, "mov"+flagSfx, c&31
			d.text = fmt.Sprintf("%s %s, %s", d.mnemonic, rName(d.rd), rName(d.rs))
			return d, nil
		}
		if sub == 0x0c {
			d.rs = b & 31
			if p == 1 {
				d.kind, d.mnemonic, d.imm = kindCmpI, "cmp", int64(c)
				d.text = fmt.Sprintf("cmp %s, %d", rName(d.rs), d.imm)
				return d, nil
			}
			if hasLimm {
				d.kind, d.mnemonic, d.imm = kindCmpI, "cmp", limmVal
				d.text = fmt.Sprintf("cmp %s, 0x%x", rName(d.rs), uint32(limmVal))
				return d, nil
			}
			d.kind, d.mnemonic, d.rt = kindCmp, "cmp", c&31
			d.text = fmt.Sprintf("cmp %s, %s", rName(d.rs), rName(d.rt))
			return d, nil
		}
		var op core.Opcode
		var mn string
		switch sub {
		case 0x00:
			op, mn = core.OpAdd, "add"
		case 0x01:
			op, mn = core.OpAdd, "adc"
		case 0x02:
			op, mn = core.OpSub, "sub"
		case 0x03:
			op, mn = core.OpSub, "sbc"
		case 0x04:
			op, mn = core.OpAnd, "and"
		case 0x05:
			op, mn = core.OpOr, "or"
		case 0x06:
			op, mn = core.OpAnd, "bic"
		case 0x07:
			op, mn = core.OpXor, "xor"
		case 0x08:
			d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindIntrinsic, "max", a&31, b&31, c&31
			if p == 1 {
				d.imm = int64(c)
				d.text = fmt.Sprintf("max %s, %s, %d", rName(d.rd), rName(d.rs), d.imm)
			} else if hasLimm {
				d.imm = limmVal
				d.text = fmt.Sprintf("max %s, %s, 0x%x", rName(d.rd), rName(d.rs), uint32(limmVal))
			} else {
				d.text = fmt.Sprintf("max %s, %s, %s", rName(d.rd), rName(d.rs), rName(d.rt))
			}
			return d, nil
		case 0x09:
			d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindIntrinsic, "min", a&31, b&31, c&31
			d.text = fmt.Sprintf("min %s, %s, %s", rName(d.rd), rName(d.rs), rName(d.rt))
			return d, nil
		case 0x0e:
			op, mn = core.OpSub, "rsub"
		case 0x14, 0x15, 0x16:
			d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindIntrinsic, fmt.Sprintf("add%d", sub-0x13), a&31, b&31, c&31
			d.text = fmt.Sprintf("%s %s, %s, %s", d.mnemonic, rName(d.rd), rName(d.rs), rName(d.rt))
			return d, nil
		case 0x17, 0x18, 0x19:
			d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindIntrinsic, fmt.Sprintf("sub%d", sub-0x16), a&31, b&31, c&31
			d.text = fmt.Sprintf("%s %s, %s, %s", d.mnemonic, rName(d.rd), rName(d.rs), rName(d.rt))
			return d, nil
		case 0x1a:
			op, mn = core.OpMul, "mpy"
		case 0x2a:
			d.kind, d.mnemonic, d.rd, d.imm = kindIntrinsic, "lr", b&31, int64(c)
			d.text = fmt.Sprintf("lr %s, [%d]", rName(d.rd), c)
			return d, nil
		case 0x2b:
			d.kind, d.mnemonic, d.rs, d.imm = kindIntrinsic, "sr", b&31, int64(c)
			d.text = fmt.Sprintf("sr %s, [%d]", rName(d.rs), c)
			return d, nil
		case 0x2f:
			sop := a & 0x3f
			mn = "sop"
			switch sop {
			case 0x01:
				mn = "norm"
			case 0x04:
				mn = "normh"
			case 0x05:
				mn = "neg"
			case 0x06:
				mn = "abs"
			case 0x07:
				mn = "not"
			case 0x08:
				mn = "normh"
			case 0x11:
				mn = "fls"
			case 0x12:
				mn = "ffs"
			case 0x13:
				mn = "fls"
			}
			if (w & (1 << 15)) != 0 {
				mn += ".f"
			}
			d.kind, d.mnemonic, d.rd, d.rs = kindIntrinsic, mn, b&31, c&31
			d.text = fmt.Sprintf("%s %s, %s", mn, rName(d.rd), rName(d.rs))
			return d, nil
		case 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f:
			names := [8]string{"seteq", "setne", "setlt", "setge", "setlo", "seths", "setle", "setgt"}
			mn = names[sub-0x38]
			d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindIntrinsic, mn, a&31, b&31, c&31
			d.text = fmt.Sprintf("%s %s, %s, %s", mn, rName(d.rd), rName(d.rs), rName(d.rt))
			return d, nil
		}
		if mn != "" {
			flagSfx := ""
			if (w & (1 << 15)) != 0 {
				flagSfx = ".f"
			}
			d.rs = b & 31
			d.rd = a & 31
			d.opcode, d.mnemonic = op, mn+flagSfx
			if p == 1 {
				d.kind, d.imm = kindALUI, int64(c)
				d.text = fmt.Sprintf("%s %s, %s, %d", d.mnemonic, rName(d.rd), rName(d.rs), d.imm)
				return d, nil
			}
			if p == 2 {
				d.rd = b & 31
				d.kind, d.imm = kindALUI, irbuild.SignExtend(uint64((uint32(a&0x3f)<<6)|uint32(c)), 12)
				d.text = fmt.Sprintf("%s %s, %s, %d", d.mnemonic, rName(d.rd), rName(d.rs), d.imm)
				return d, nil
			}
			if p == 3 {
				q := w & 0x1f
				useU6 := (w & (1 << 5)) != 0
				d.rd = b & 31
				full := mn
				if q != 0 {
					cn, cc := arcCond(q)
					full += "." + cn
					d.cond, d.hasCond = cc, true
				}
				full += flagSfx
				d.mnemonic = full
				if useU6 {
					d.kind, d.imm = kindALUI, int64(c)
					d.text = fmt.Sprintf("%s %s, %s, %d", full, rName(d.rd), rName(d.rs), d.imm)
				} else {
					d.kind, d.rt = kindALU, c&31
					d.text = fmt.Sprintf("%s %s, %s, %s", full, rName(d.rd), rName(d.rs), rName(d.rt))
				}
				return d, nil
			}
			if hasLimm {
				d.kind, d.imm = kindALUI, limmVal
				d.text = fmt.Sprintf("%s %s, %s, 0x%x", d.mnemonic, rName(d.rd), rName(d.rs), uint32(limmVal))
				return d, nil
			}
			d.kind, d.rt = kindALU, c&31
			d.text = fmt.Sprintf("%s %s, %s, %s", d.mnemonic, rName(d.rd), rName(d.rs), rName(d.rt))
			return d, nil
		}
	case 0x05: // ARCv2 extension shifts (asl/lsr/asr/ror)
		p := (w >> 22) & 3
		sub := (w >> 16) & 0x3f
		b := int(((w >> 24) & 7) | (((w >> 12) & 7) << 3))
		c := int((w >> 6) & 0x3f)
		a := int(w & 0x3f)
		var op core.Opcode
		var mn string
		switch sub {
		case 0x00:
			op, mn = core.OpShl, "asl"
		case 0x01:
			op, mn = core.OpLShr, "lsr"
		case 0x02:
			op, mn = core.OpAShr, "asr"
		case 0x03:
			d.kind, d.mnemonic, d.rd, d.rs, d.rt = kindIntrinsic, "ror", a&31, b&31, c&31
			d.text = fmt.Sprintf("ror %s, %s, %s", rName(d.rd), rName(d.rs), rName(d.rt))
			return d, nil
		case 0x2f: // ARCv2 extension single-operand ops (ffs / fls / fls.f)
			sop := a & 0x3f
			switch sop {
			case 0x11, 0x13:
				mn = "fls"
			case 0x12:
				mn = "ffs"
			default:
				mn = "ext_sop"
			}
			if (w & (1 << 15)) != 0 {
				mn += ".f"
			}
			d.kind, d.mnemonic, d.rd, d.rs = kindIntrinsic, mn, b&31, c&31
			d.text = fmt.Sprintf("%s %s, %s", mn, rName(d.rd), rName(d.rs))
			return d, nil
		}
		if mn != "" {
			flagSfx := ""
			if (w & (1 << 15)) != 0 {
				flagSfx = ".f"
			}
			d.opcode, d.mnemonic, d.rs, d.rd = op, mn+flagSfx, b&31, a&31
			if p == 1 {
				d.kind, d.imm = kindALUI, int64(c)
				d.text = fmt.Sprintf("%s %s, %s, %d", d.mnemonic, rName(d.rd), rName(d.rs), d.imm)
			} else {
				d.kind, d.rt = kindALU, c&31
				d.text = fmt.Sprintf("%s %s, %s, %s", d.mnemonic, rName(d.rd), rName(d.rs), rName(d.rt))
			}
			return d, nil
		}
	}
	return decodedInsn{addr: addr, size: 4, raw: raw, kind: kindInvalid, mnemonic: "unknown32", text: fmt.Sprintf(".word 0x%08x", w)}, nil
}

func decodeRegion(ctx context.Context, request core.ParseRequest, b *irbuild.Builder) ([]decodedInsn, error) {
	buf, err := irbuild.ReadAll(request.Reader)
	if err != nil {
		return nil, fmt.Errorf("arc: %w", err)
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
			b.Diag("arc-decode-error", derr.Error())
			break
		}
		if ins.kind == kindInvalid {
			b.Diag("arc-unsupported-opcode", fmt.Sprintf("unsupported arc opcode at 0x%x: %s", addr, ins.text))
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
	b := irbuild.New("arc", 32)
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
	b := irbuild.New("arc", 32)
	insns, err := decodeRegion(ctx, request, b)
	if err != nil {
		return nil, err
	}
	if len(insns) == 0 {
		return nil, fmt.Errorf("arc: no instructions decoded at 0x%x", request.Address)
	}

	addrs := make([]uint64, len(insns))
	targets := make([][]uint64, len(insns))
	terms := make([]bool, len(insns))
	for i, ins := range insns {
		addrs[i] = ins.addr
		switch ins.kind {
		case kindB, kindBcond, kindBRcc, kindBRccI:
			targets[i] = []uint64{ins.target}
			terms[i] = true
		case kindJ:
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
			case kindMov:
				val := b.ReadReg(rName(ins.rs), 32)
				if ins.hasCond {
					c := b.Compare(ins.cond, b.ReadReg("status_lhs", 32), b.ReadReg("status_rhs", 32))
					val = b.Select(c, val, b.ReadReg(rName(ins.rd), 32))
				}
				b.WriteReg(rName(ins.rd), val)
			case kindMovI:
				val := b.ConstInt(ins.imm)
				if ins.hasCond {
					c := b.Compare(ins.cond, b.ReadReg("status_lhs", 32), b.ReadReg("status_rhs", 32))
					val = b.Select(c, val, b.ReadReg(rName(ins.rd), 32))
				}
				b.WriteReg(rName(ins.rd), val)
			case kindALU:
				val := b.Bin(ins.opcode, b.ReadReg(rName(ins.rs), 32), b.ReadReg(rName(ins.rt), 32))
				if ins.hasCond {
					c := b.Compare(ins.cond, b.ReadReg("status_lhs", 32), b.ReadReg("status_rhs", 32))
					val = b.Select(c, val, b.ReadReg(rName(ins.rd), 32))
				}
				b.WriteReg(rName(ins.rd), val)
			case kindALUI:
				val := b.Bin(ins.opcode, b.ReadReg(rName(ins.rs), 32), b.ConstInt(ins.imm))
				if ins.hasCond {
					c := b.Compare(ins.cond, b.ReadReg("status_lhs", 32), b.ReadReg("status_rhs", 32))
					val = b.Select(c, val, b.ReadReg(rName(ins.rd), 32))
				}
				b.WriteReg(rName(ins.rd), val)
			case kindCmp:
				b.WriteReg("status_lhs", b.ReadReg(rName(ins.rs), 32))
				b.WriteReg("status_rhs", b.ReadReg(rName(ins.rt), 32))
			case kindCmpI:
				b.WriteReg("status_lhs", b.ReadReg(rName(ins.rs), 32))
				b.WriteReg("status_rhs", b.ConstInt(ins.imm))
			case kindLoad:
				var ea core.Value
				if ins.limmBase {
					ea = b.Const(uint64(uint32(ins.imm)), 32)
				} else {
					ea = b.Bin(core.OpAdd, b.ReadReg(rName(ins.rs), 32), b.ConstInt(ins.imm))
				}
				b.WriteReg(rName(ins.rd), b.Load(ea, ins.width))
			case kindStore:
				var ea core.Value
				if ins.limmBase {
					ea = b.Const(uint64(uint32(ins.imm)), 32)
				} else {
					ea = b.Bin(core.OpAdd, b.ReadReg(rName(ins.rs), 32), b.ConstInt(ins.imm))
				}
				b.Store(ea, b.ReadReg(rName(ins.rt), 32), ins.width)
			case kindBL:
				if rel, ok := irbuild.RelocAt(request.Relocations, ins.addr, uint32(ins.size)); ok && rel.Symbol != "" {
					b.CallSym(rel.Symbol)
				} else {
					b.CallAddr(ins.target)
				}
			case kindJL:
				b.CallVal(b.ReadReg(rName(ins.rs), 32))
			case kindJ:
				if ins.limmBase {
					target := uint64(uint32(ins.imm))
					if dstBID, ok := blockIDs[target]; ok {
						b.Jump(dstBID)
					} else {
						b.JumpAddr(target)
					}
				} else if ins.rs == 31 {
					b.Return("r0")
				} else {
					b.JumpIndirect(b.ReadReg(rName(ins.rs), 32))
				}
			case kindB:
				if dstBID, ok := blockIDs[ins.target]; ok {
					b.Jump(dstBID)
				} else {
					b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", ins.target))
					b.JumpAddr(ins.target)
				}
			case kindBcond:
				c := b.Compare(ins.cond, b.ReadReg("status_lhs", 32), b.ReadReg("status_rhs", 32))
				trueID, hasTrue := blockIDs[ins.target]
				falseID, hasFalse := blockIDs[nextAddr]
				if hasTrue && hasFalse {
					b.Branch(c, trueID, falseID)
				} else if hasFalse {
					b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", ins.target))
					b.Jump(falseID)
				} else {
					b.BranchExternal(c, ins.target)
				}
			case kindBRcc, kindBRccI:
				lhs := b.ReadReg(rName(ins.rs), 32)
				rhs := b.ConstInt(ins.imm)
				if ins.kind == kindBRcc {
					rhs = b.ReadReg(rName(ins.rt), 32)
				}
				c := b.Compare(ins.cond, lhs, rhs)
				trueID, hasTrue := blockIDs[ins.target]
				falseID, hasFalse := blockIDs[nextAddr]
				if hasTrue && hasFalse {
					b.Branch(c, trueID, falseID)
				} else if hasFalse {
					b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", ins.target))
					b.Jump(falseID)
				} else {
					b.BranchExternal(c, ins.target)
				}
			case kindIntrinsic:
				var args []core.Value
				if ins.rs != 0 {
					args = append(args, b.ReadReg(rName(ins.rs), 32))
				}
				if ins.rt != 0 {
					args = append(args, b.ReadReg(rName(ins.rt), 32))
				}
				eff := core.EffectNone
				switch ins.mnemonic {
				case "lr", "sr":
					eff = core.EffectReadRegister | core.EffectWriteRegister
				case "push_s", "pop_s":
					eff = core.EffectReadMemory | core.EffectWriteMemory
				}
				if ins.rd != 0 || ins.mnemonic == "lr" || ins.mnemonic == "pop_s" {
					b.WriteReg(rName(ins.rd), b.Intrinsic("arc."+ins.mnemonic, args, 32, eff))
				} else {
					_ = b.Intrinsic("arc."+ins.mnemonic, args, 0, eff)
				}
			default:
				b.Trap("arc.unsupported")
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
			if ins.kind == kindALUI && ins.opcode == core.OpSub && ins.rd == 28 && ins.rs == 28 && ins.imm > 0 {
				prologues = append(prologues, addr)
			} else if ins.kind == kindBL {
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
