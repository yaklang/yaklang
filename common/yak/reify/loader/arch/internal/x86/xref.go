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
	data, err := request.Reader.Bytes(0, uint64(request.Reader.Size()))
	if err != nil {
		return nil, fmt.Errorf("read code region at 0x%x: %w", request.Address, err)
	}
	result := make([]core.Xref, 0, 64)
	matches := func(target uint64) bool {
		if request.Targets == nil {
			return true
		}
		return request.Targets[target]
	}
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
		item, size, err := decodeInstruction(profile, data[offset:offset+available], address)
		if err != nil || size <= 0 {
			offset++
			address++
			continue
		}
		next := address + uint64(size)
		// Format the instruction only for a reference the caller keeps. A
		// target query on a large region rejects almost every candidate, and
		// IntelSyntax is the most expensive step in the loop.
		emit := func(target uint64, kind core.XrefKind) {
			text := item.text(profile, core.AsmSyntaxIntel)
			raw := append([]byte(nil), data[offset:offset+size]...)
			result = append(result, core.Xref{From: address, To: target, Kind: kind, Instruction: text, Size: size, Raw: raw})
		}
		for argIndex, arg := range item.inst.Args {
			switch value := arg.(type) {
			case x86asm.Mem:
				target, ok := memoryTarget(value, next)
				if !ok || !matches(target) {
					continue
				}
				kind := core.XrefRIPRead
				switch {
				case value.Base != x86asm.RIP:
					kind = core.XrefAbsolute
				case item.inst.Op == x86asm.LEA:
					kind = core.XrefRIPAddress
				case argIndex == 0 && memoryWrite(item.inst):
					kind = core.XrefRIPWrite
				}
				emit(target, kind)
			case x86asm.Rel:
				target := uint64(int64(next) + int64(value))
				if !matches(target) {
					continue
				}
				kind := core.XrefJump
				if item.inst.Op == x86asm.CALL {
					kind = core.XrefCall
				}
				emit(target, kind)
			case x86asm.Imm:
				if value <= 0 || !matches(uint64(value)) {
					continue
				}
				// An immediate is only a candidate: the caller filters it to a
				// mapped address, and it is always heuristic.
				emit(uint64(value), core.XrefAbsolute)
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
