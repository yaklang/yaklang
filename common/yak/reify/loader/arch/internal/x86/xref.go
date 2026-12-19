package x86

import (
	"context"
	"fmt"

	"golang.org/x/arch/x86/x86asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// ScanXrefs decodes one region and collects direct references. The scanner is
// intentionally decoder-level: it reports the operands an instruction carries
// and never builds LowIR or SSA.
//
// The walk resynchronizes one byte at a time after a decode error. A plain
// section scan reaches literal pools and jump tables that a function walk would
// skip, and the first bad byte must not end the scan.
func ScanXrefs(ctx context.Context, profile Profile, request core.XrefRequest) ([]core.Xref, error) {
	if err := profile.Check(request.Target); err != nil {
		return nil, err
	}
	if request.Reader == nil || request.Reader.Size() == 0 {
		return nil, nil
	}
	data, ok := request.Reader.RawSlice()
	if !ok {
		var err error
		data, err = request.Reader.Bytes(0, uint64(request.Reader.Size()))
		if err != nil {
			return nil, fmt.Errorf("read code region at 0x%x: %w", request.Address, err)
		}
	}
	var result []core.Xref
	targetSet := request.Targets
	hasTargets := targetSet != nil
	address := request.Address
	steps := 0
	for offset := 0; offset < len(data); {
		if steps&0x3fff == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if request.Progress != nil {
				request.Progress(uint64(offset), uint64(len(data)))
			}
		}
		steps++
		available := len(data) - offset
		if available > 15 {
			available = 15
		}
		buf := data[offset : offset+available]
		if vectorPrefix(profile.Mode, buf) {
			enc, err := parseVector(profile.Mode, buf)
			if err != nil || enc.size <= 0 {
				offset++
				address++
				continue
			}
			offset += enc.size
			address += uint64(enc.size)
			continue
		}
		if len(buf) >= 4 && buf[0] == 0xf3 && buf[1] == 0x0f && buf[2] == 0x1e && (buf[3] == 0xfa || buf[3] == 0xfb) {
			offset += 4
			address += 4
			continue
		}
		inst, err := x86asm.Decode(buf, profile.Mode)
		if err != nil || inst.Len <= 0 || inst.Len > available || inst.Op == 0 {
			offset++
			address++
			continue
		}
		size := inst.Len
		next := address + uint64(size)
		for argIndex, arg := range inst.Args {
			if arg == nil {
				break
			}
			switch value := arg.(type) {
			case x86asm.Mem:
				target, ok := memoryTarget(value, next)
				if !ok || (hasTargets && !targetSet[target]) {
					continue
				}
				kind := core.XrefRIPRead
				switch {
				case value.Base != x86asm.RIP:
					kind = core.XrefAbsolute
				case inst.Op == x86asm.LEA:
					kind = core.XrefRIPAddress
				case argIndex == 0 && memoryWrite(inst):
					kind = core.XrefRIPWrite
				}
				item := instruction{address: address, size: size, inst: inst}
				raw := append([]byte(nil), data[offset:offset+size]...)
				result = append(result, core.Xref{From: address, To: target, Kind: kind, Instruction: item.text(profile, core.AsmSyntaxIntel), Size: size, Raw: raw})
			case x86asm.Rel:
				target := uint64(int64(next) + int64(value))
				if hasTargets && !targetSet[target] {
					continue
				}
				kind := core.XrefJump
				if inst.Op == x86asm.CALL {
					kind = core.XrefCall
				}
				item := instruction{address: address, size: size, inst: inst}
				raw := append([]byte(nil), data[offset:offset+size]...)
				result = append(result, core.Xref{From: address, To: target, Kind: kind, Instruction: item.text(profile, core.AsmSyntaxIntel), Size: size, Raw: raw})
			case x86asm.Imm:
				if value <= 0 || (hasTargets && !targetSet[uint64(value)]) {
					continue
				}
				item := instruction{address: address, size: size, inst: inst}
				raw := append([]byte(nil), data[offset:offset+size]...)
				result = append(result, core.Xref{From: address, To: uint64(value), Kind: core.XrefAbsolute, Instruction: item.text(profile, core.AsmSyntaxIntel), Size: size, Raw: raw})
			}
		}
		offset += size
		address += uint64(size)
	}
	return result, nil
}

func memoryTarget(memory x86asm.Mem, next uint64) (uint64, bool) {
	switch {
	case memory.Base == x86asm.RIP:
		return uint64(int64(next) + memory.Disp), true
	case memory.Base == 0 && memory.Index == 0 && memory.Scale == 0 && memory.Disp > 0:
		return uint64(memory.Disp), true
	default:
		return 0, false
	}
}

// memoryWrite reports whether the first operand is a memory destination of an
// instruction that stores. A compare/test reads memory and is not a write.
func memoryWrite(instruction x86asm.Inst) bool {
	switch instruction.Op {
	case x86asm.MOV, x86asm.MOVNTI, x86asm.MOVD, x86asm.MOVQ, x86asm.MOVSS, x86asm.MOVSD,
		x86asm.MOVAPS, x86asm.MOVAPD, x86asm.MOVUPS, x86asm.MOVUPD, x86asm.MOVDQA, x86asm.MOVDQU,
		x86asm.ADD, x86asm.SUB, x86asm.AND, x86asm.OR, x86asm.XOR,
		x86asm.INC, x86asm.DEC, x86asm.NEG, x86asm.NOT,
		x86asm.SHL, x86asm.SHR, x86asm.SAR,
		x86asm.XADD, x86asm.CMPXCHG, x86asm.CMPXCHG8B, x86asm.CMPXCHG16B:
		return true
	default:
		return false
	}
}
