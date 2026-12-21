// Package bpf implements instruction decoding, disassembly, boundary discovery,
// and LowIR lifting for both standard RFC 9669 eBPF and Solana sBPF while
// keeping their dialect semantics and calling conventions strictly separate.
package bpf

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// Dialect selects between standard RFC 9669 eBPF and Solana sBPF semantics.
type Dialect int

const (
	DialectEBPF Dialect = iota
	DialectSBPF
)

func (d Dialect) Name() string {
	if d == DialectSBPF {
		return "sbpf"
	}
	return "bpf"
}

func (d Dialect) Arch() core.Architecture {
	if d == DialectSBPF {
		return core.ArchSBPF
	}
	return core.ArchBPF
}

func (d Dialect) ABI() string {
	if d == DialectSBPF {
		return "sbpf"
	}
	return "ebpf"
}

// BPF instruction classes (low 3 bits of opcode).
const (
	classLD    = 0x00
	classLDX   = 0x01
	classST    = 0x02
	classSTX   = 0x03
	classALU   = 0x04
	classJMP   = 0x05
	classJMP32 = 0x06
	classALU64 = 0x07
)

// Source operand bit (bit 3).
const (
	srcK = 0x00 // immediate
	srcX = 0x08 // register
)

// ALU/ALU64 operation codes (bits 7..4).
const (
	aluADD  = 0x00
	aluSUB  = 0x10
	aluMUL  = 0x20
	aluDIV  = 0x30
	aluOR   = 0x40
	aluAND  = 0x50
	aluLSH  = 0x60
	aluRSH  = 0x70
	aluNEG  = 0x80
	aluMOD  = 0x90
	aluXOR  = 0xa0
	aluMOV  = 0xb0
	aluARSH = 0xc0
	aluEND  = 0xd0
)

// JMP/JMP32 operation codes (bits 7..4).
const (
	jmpJA   = 0x00
	jmpJEQ  = 0x10
	jmpJGT  = 0x20
	jmpJGE  = 0x30
	jmpJSET = 0x40
	jmpJNE  = 0x50
	jmpJSGT = 0x60
	jmpJSGE = 0x70
	jmpCALL = 0x80
	jmpEXIT = 0x90
	jmpJLT  = 0xa0
	jmpJLE  = 0xb0
	jmpJSLT = 0xc0
	jmpJSLE = 0xd0
)

// Memory sizes (bits 4..3) and modes (bits 7..5).
const (
	sizeW  = 0x00 // 32-bit
	sizeH  = 0x08 // 16-bit
	sizeB  = 0x10 // 8-bit
	sizeDW = 0x18 // 64-bit

	modeIMM    = 0x00
	modeABS    = 0x20
	modeIND    = 0x40
	modeMEM    = 0x60
	modeMEMSX  = 0x80
	modeATOMIC = 0xc0
)

type instruction struct {
	address uint64
	size    int // 8 or 16 (LDDW)
	raw     []byte
	opcode  byte
	dst     byte
	src     byte
	off     int16
	imm     int32
	imm64   uint64 // populated for 16-byte LDDW
	invalid bool
	diagMsg string
}

type diagCollector struct {
	items   []core.Diagnostic
	dropped int
}

func (d *diagCollector) add(code, msg string) {
	if len(d.items) < 64 {
		d.items = append(d.items, core.Diagnostic{Code: code, Message: msg})
		return
	}
	d.dropped++
}

func (d *diagCollector) finish() []core.Diagnostic {
	if d.dropped == 0 {
		return d.items
	}
	return append(d.items, core.Diagnostic{
		Code:    "diagnostics-truncated",
		Message: "further bpf diagnostics were omitted",
	})
}

func byteOrderOf(target core.Target) binary.ByteOrder {
	if target.ByteOrder == core.BigEndian {
		return binary.BigEndian
	}
	return binary.LittleEndian
}

func decodeInstructions(ctx context.Context, dialect Dialect, req core.ParseRequest, diags *diagCollector) ([]instruction, error) {
	if req.Reader == nil || req.Reader.Size() == 0 {
		return nil, fmt.Errorf("%s: empty code region", dialect.Name())
	}
	total := uint64(req.Reader.Size())
	buf, err := req.Reader.Bytes(0, total)
	if err != nil {
		return nil, err
	}
	order := byteOrderOf(req.Target)
	bigEndian := req.Target.ByteOrder == core.BigEndian

	out := make([]instruction, 0, len(buf)/8)
	for off := uint64(0); off < total; {
		if ctx != nil && len(out)&1023 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if total-off < 8 {
			diags.add("bpf-truncated-instruction", fmt.Sprintf("truncated %d-byte trailing fragment at 0x%x", total-off, req.Address+off))
			break
		}
		slot := buf[off : off+8]
		op := slot[0]
		regs := slot[1]
		var dst, src byte
		if bigEndian {
			dst = regs >> 4
			src = regs & 0x0f
		} else {
			dst = regs & 0x0f
			src = regs >> 4
		}
		ins := instruction{
			address: req.Address + off,
			size:    8,
			raw:     append([]byte(nil), slot...),
			opcode:  op,
			dst:     dst,
			src:     src,
			off:     int16(order.Uint16(slot[2:4])),
			imm:     int32(order.Uint32(slot[4:8])),
		}

		// 16-byte LDDW (opcode 0x18 = classLD | sizeDW | modeIMM).
		if op == (classLD | sizeDW | modeIMM) {
			if total-off < 16 {
				ins.invalid = true
				ins.diagMsg = fmt.Sprintf("truncated 16-byte lddw at 0x%x", ins.address)
				diags.add("bpf-truncated-lddw", ins.diagMsg)
				out = append(out, ins)
				break
			}
			slot2 := buf[off+8 : off+16]
			hi := order.Uint32(slot2[4:8])
			lo := uint32(ins.imm)
			ins.imm64 = uint64(hi)<<32 | uint64(lo)
			ins.size = 16
			ins.raw = append(ins.raw, slot2...)
			if slot2[0] != 0 {
				ins.invalid = true
				ins.diagMsg = fmt.Sprintf("malformed lddw second slot opcode 0x%02x at 0x%x", slot2[0], ins.address)
				diags.add("bpf-malformed-lddw", ins.diagMsg)
			}
			off += 16
			out = append(out, ins)
			continue
		}

		// Validate register numbers (r0..r10; r11 allowed in sBPF v2+).
		maxReg := byte(10)
		if dialect == DialectSBPF {
			maxReg = 11
		}
		cls := op & 0x07
		if cls == classALU || cls == classALU64 || cls == classLDX || cls == classSTX || cls == classJMP || cls == classJMP32 {
			if op != (classJMP|jmpEXIT) && op != (classJMP|jmpCALL) && op != (classJMP|jmpJA) && op != (classJMP32|jmpJA) {
				if dst > maxReg || ((op&srcX) != 0 && src > maxReg && op != (classJMP|jmpCALL|srcX)) {
					ins.invalid = true
					ins.diagMsg = fmt.Sprintf("invalid register operand (dst=r%d src=r%d) at 0x%x", dst, src, ins.address)
					diags.add("bpf-invalid-register", ins.diagMsg)
				}
			}
		}

		off += 8
		out = append(out, ins)
	}
	return out, nil
}

func regName(r byte) string {
	return fmt.Sprintf("r%d", r)
}

func memSizeSuffix(op byte) (string, uint16, bool) {
	switch op & 0x18 {
	case sizeB:
		return "b", 8, true
	case sizeH:
		return "h", 16, true
	case sizeW:
		return "w", 32, true
	case sizeDW:
		return "dw", 64, true
	default:
		return "", 0, false
	}
}

func formatSignedOff(off int16) string {
	if off < 0 {
		return fmt.Sprintf("-%d", -int(off))
	}
	if off > 0 {
		return fmt.Sprintf("+%d", off)
	}
	return ""
}

func formatInstructionText(dialect Dialect, ins instruction, regionStart, regionEnd uint64) string {
	if ins.invalid {
		return fmt.Sprintf(".invalid 0x%02x", ins.opcode)
	}
	op := ins.opcode
	cls := op & 0x07
	code := op & 0xf0
	useReg := (op & srcX) != 0

	switch cls {
	case classLD:
		if op == (classLD | sizeDW | modeIMM) {
			return fmt.Sprintf("lddw %s, 0x%x", regName(ins.dst), ins.imm64)
		}
		if suf, _, ok := memSizeSuffix(op); ok {
			switch op & 0xe0 {
			case modeABS:
				if ins.imm < 0 {
					return fmt.Sprintf("ldabs%s [skb-0x%x]", suf, uint32(-ins.imm))
				}
				return fmt.Sprintf("ldabs%s [skb+0x%x]", suf, uint32(ins.imm))
			case modeIND:
				if ins.imm < 0 {
					return fmt.Sprintf("ldind%s [skb+%s-0x%x]", suf, regName(ins.src), uint32(-ins.imm))
				}
				return fmt.Sprintf("ldind%s [skb+%s+0x%x]", suf, regName(ins.src), uint32(ins.imm))
			}
		}
		return fmt.Sprintf(".ld 0x%02x", op)

	case classLDX:
		suf, _, ok := memSizeSuffix(op)
		if !ok {
			return fmt.Sprintf(".ldx 0x%02x", op)
		}
		mode := op & 0xe0
		if mode == modeMEM {
			return fmt.Sprintf("ldx%s %s, [%s%s]", suf, regName(ins.dst), regName(ins.src), formatSignedOff(ins.off))
		}
		if mode == modeMEMSX {
			return fmt.Sprintf("ldxsx%s %s, [%s%s]", suf, regName(ins.dst), regName(ins.src), formatSignedOff(ins.off))
		}
		return fmt.Sprintf(".ldx 0x%02x", op)

	case classST:
		suf, _, ok := memSizeSuffix(op)
		if ok && (op&0xe0) == modeMEM {
			return fmt.Sprintf("st%s [%s%s], %d", suf, regName(ins.dst), formatSignedOff(ins.off), ins.imm)
		}
		return fmt.Sprintf(".st 0x%02x", op)

	case classSTX:
		suf, _, ok := memSizeSuffix(op)
		if !ok {
			return fmt.Sprintf(".stx 0x%02x", op)
		}
		switch op & 0xe0 {
		case modeMEM:
			return fmt.Sprintf("stx%s [%s%s], %s", suf, regName(ins.dst), formatSignedOff(ins.off), regName(ins.src))
		case modeATOMIC:
			width := "32"
			if (op & 0x18) == sizeDW {
				width = "64"
			}
			mn := fmt.Sprintf("atomic%s", suf)
			switch uint32(ins.imm) {
			case 0x00:
				mn = "aadd" + width
			case 0x01:
				mn = "aaddfetch" + width
			case 0x40:
				mn = "aor" + width
			case 0x41:
				mn = "aorfetch" + width
			case 0x50:
				mn = "aand" + width
			case 0x51:
				mn = "aandfetch" + width
			case 0xa0:
				mn = "axor" + width
			case 0xa1:
				mn = "axorfetch" + width
			case 0xe1:
				mn = "axchg" + width
			case 0xf1:
				mn = "acmpxchg" + width
			}
			return fmt.Sprintf("%s [%s%s], %s", mn, regName(ins.dst), formatSignedOff(ins.off), regName(ins.src))
		}
		return fmt.Sprintf(".stx 0x%02x", op)

	case classALU, classALU64:
		width := "64"
		if cls == classALU {
			width = "32"
		}
		if code == aluNEG {
			return fmt.Sprintf("neg%s %s", width, regName(ins.dst))
		}
		if code == aluEND {
			if cls == classALU64 && useReg {
				return fmt.Sprintf("bswap%d %s", ins.imm, regName(ins.dst))
			}
			if useReg {
				return fmt.Sprintf("be%d %s", ins.imm, regName(ins.dst))
			}
			return fmt.Sprintf("le%d %s", ins.imm, regName(ins.dst))
		}
		var mnem string
		switch code {
		case aluADD:
			mnem = "add"
		case aluSUB:
			mnem = "sub"
		case aluMUL:
			mnem = "mul"
		case aluDIV:
			if ins.off == 1 {
				mnem = "sdiv"
			} else {
				mnem = "div"
			}
		case aluOR:
			mnem = "or"
		case aluAND:
			mnem = "and"
		case aluLSH:
			mnem = "lsh"
		case aluRSH:
			mnem = "rsh"
		case aluMOD:
			if ins.off == 1 {
				mnem = "smod"
			} else {
				mnem = "mod"
			}
		case aluXOR:
			mnem = "xor"
		case aluMOV:
			if ins.off != 0 {
				mnem = fmt.Sprintf("movsx%d_", ins.off)
			} else {
				mnem = "mov"
			}
		case aluARSH:
			mnem = "arsh"
		default:
			return fmt.Sprintf(".alu 0x%02x", op)
		}
		if useReg {
			return fmt.Sprintf("%s%s %s, %s", mnem, width, regName(ins.dst), regName(ins.src))
		}
		return fmt.Sprintf("%s%s %s, %d", mnem, width, regName(ins.dst), ins.imm)

	case classJMP, classJMP32:
		if op == (classJMP | jmpEXIT) {
			return "exit"
		}
		if op == (classJMP | jmpJA) {
			target := uint64(int64(ins.address+8) + int64(ins.off)*8)
			return fmt.Sprintf("ja 0x%x", target)
		}
		if op == (classJMP32 | jmpJA) {
			target := uint64(int64(ins.address+8) + int64(ins.imm)*8)
			return fmt.Sprintf("ja32 0x%x", target)
		}
		if op == (classJMP | jmpCALL) {
			if target, ok := internalCallTarget(dialect, ins, regionStart, regionEnd); ok {
				return fmt.Sprintf("call 0x%x", target)
			}
			if dialect == DialectSBPF {
				return fmt.Sprintf("call sol_syscall_0x%08x", uint32(ins.imm))
			}
			return fmt.Sprintf("call bpf_helper_%d", ins.imm)
		}
		if op == (classJMP | jmpCALL | srcX) {
			if dialect == DialectSBPF {
				reg := callxRegister(ins)
				return fmt.Sprintf("callx %s", regName(reg))
			}
			return fmt.Sprintf(".invalid_callx 0x%02x", op)
		}
		suf := ""
		if cls == classJMP32 {
			suf = "32"
		}
		var mnem string
		switch code {
		case jmpJEQ:
			mnem = "jeq"
		case jmpJGT:
			mnem = "jgt"
		case jmpJGE:
			mnem = "jge"
		case jmpJSET:
			mnem = "jset"
		case jmpJNE:
			mnem = "jne"
		case jmpJSGT:
			mnem = "jsgt"
		case jmpJSGE:
			mnem = "jsge"
		case jmpJLT:
			mnem = "jlt"
		case jmpJLE:
			mnem = "jle"
		case jmpJSLT:
			mnem = "jslt"
		case jmpJSLE:
			mnem = "jsle"
		default:
			return fmt.Sprintf(".jmp 0x%02x", op)
		}
		target := uint64(int64(ins.address+8) + int64(ins.off)*8)
		if useReg {
			return fmt.Sprintf("%s%s %s, %s, 0x%x", mnem, suf, regName(ins.dst), regName(ins.src), target)
		}
		return fmt.Sprintf("%s%s %s, %d, 0x%x", mnem, suf, regName(ins.dst), ins.imm, target)
	}
	return fmt.Sprintf(".byte 0x%02x", op)
}

func callxRegister(ins instruction) byte {
	// SBPFv1+ encodes the target register in dst; legacy SBPFv0 encodes it in imm.
	if ins.dst != 0 {
		return ins.dst
	}
	if ins.imm >= 0 && ins.imm <= 11 {
		return byte(ins.imm)
	}
	return ins.dst
}

func internalCallTarget(dialect Dialect, ins instruction, regionStart, regionEnd uint64) (uint64, bool) {
	if ins.opcode != (classJMP | jmpCALL) {
		return 0, false
	}
	// RFC 9669 eBPF BPF-to-BPF pseudo-call (src == 1) and SBPFv2+ internal call (src == 1).
	if ins.src == 1 {
		t := int64(ins.address+8) + int64(ins.imm)*8
		if t >= 0 {
			return uint64(t), true
		}
		return 0, false
	}
	// Legacy SBPFv0/v1 uses src == 0 with a small signed PC-relative instruction
	// offset for local calls, whereas syscalls carry 32-bit Murmur3 hashes.
	if dialect == DialectSBPF && ins.src == 0 && ins.imm >= -0x4000 && ins.imm <= 0x4000 {
		t := int64(ins.address+8) + int64(ins.imm)*8
		if t >= 0 && uint64(t) >= regionStart && uint64(t) < regionEnd && uint64(t)%8 == 0 {
			return uint64(t), true
		}
	}
	return 0, false
}

func formatBytesHex(raw []byte) string {
	var sb strings.Builder
	for i, b := range raw {
		if i > 0 {
			sb.WriteByte(' ')
		}
		fmt.Fprintf(&sb, "%02x", b)
	}
	return sb.String()
}

// Disassemble decodes and renders eBPF or sBPF assembly.
func Disassemble(ctx context.Context, dialect Dialect, req core.ParseRequest) (*core.Disassembly, error) {
	diags := &diagCollector{}
	decoded, err := decodeInstructions(ctx, dialect, req, diags)
	if err != nil {
		return nil, err
	}
	if len(decoded) == 0 {
		return nil, fmt.Errorf("%s: no instructions decoded at 0x%x", dialect.Name(), req.Address)
	}
	end := req.Address + uint64(req.Reader.Size())
	var text strings.Builder
	lines := make([]core.DisassemblyLine, 0, len(decoded))
	for _, ins := range decoded {
		mnem := formatInstructionText(dialect, ins, req.Address, end)
		line := fmt.Sprintf("0x%x  %-23s  %s", ins.address, formatBytesHex(ins.raw), mnem)
		text.WriteString(line)
		text.WriteByte('\n')
		lines = append(lines, core.DisassemblyLine{
			Address: ins.address,
			Size:    uint32(ins.size),
			Bytes:   append([]byte(nil), ins.raw...),
			Text:    line,
		})
	}
	return &core.Disassembly{
		Text:         text.String(),
		Lines:        lines,
		Instructions: len(decoded),
		Diagnostics:  diags.finish(),
	}, nil
}
