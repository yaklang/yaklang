package x86

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func parseAMD64WithRelocs(t *testing.T, addr uint64, code []byte, relocs []core.Relocation) *core.ParseResult {
	t.Helper()
	reader, err := core.NewByteReader("lift05", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:           core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address:          addr,
		Reader:           reader,
		Relocations:      relocs,
		RawIndirectJumps: true,
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	return res
}

func firstPointerConst(res *core.ParseResult) (uint64, bool) {
	if res == nil || res.IR == nil || len(res.IR.Functions) == 0 {
		return 0, false
	}
	for _, b := range res.IR.Functions[0].Blocks {
		for _, ins := range b.Instructions {
			if ins.Kind == core.OpConstant && len(ins.Results) == 1 && ins.Results[0].Type.Kind == core.TypePointer && len(ins.Operands) == 1 {
				v, err := core.ReadLiteral(ins.Operands[0].Literal, ins.Operands[0].Type.Bits)
				if err == nil {
					return v, true
				}
			}
		}
	}
	return 0, false
}

func hasDiagCode(res *core.ParseResult, code string) bool {
	for _, d := range res.Diagnostics {
		if d.Code == code || strings.Contains(strings.ToLower(d.Code+" "+d.Message), strings.ToLower(code)) {
			return true
		}
	}
	return false
}

func TestLift05PC32VectorsAndNegativeControls(t *testing.T) {
	// L5-d: lea rax, [rip+0] (start=4095, P=4098, end=4102), S=8192, A=-4 -> target=8192.
	leaCode := []byte{0x48, 0x8d, 0x05, 0x00, 0x00, 0x00, 0x00, 0xc3}
	resD := parseAMD64WithRelocs(t, 4095, leaCode, []core.Relocation{{
		Address: 4098, Value: uint64(8192 - 4), Addend: -4, HasAddend: true, HasValue: true,
		State: core.RelocStateResolved, Type: "R_X86_64_PC32", Symbol: "sym_d", Width: 4,
	}})
	if got, ok := firstPointerConst(resD); !ok || got != 8192 {
		t.Fatalf("L5-d: got (%d,%v), want 8192", got, ok)
	}

	// L5-e: S=4, A=-4 => Value==0, State==Resolved -> target=4 (must NOT be dropped as unresolved!).
	resE := parseAMD64WithRelocs(t, 4095, leaCode, []core.Relocation{{
		Address: 4098, Value: 0, Addend: -4, HasAddend: true, HasValue: true,
		State: core.RelocStateResolved, Type: "R_X86_64_PC32", Symbol: "sym_e", Width: 4,
	}})
	if got, ok := firstPointerConst(resE); !ok || got != 4 {
		t.Fatalf("L5-e: got (%d,%v), want 4 (diags=%+v)", got, ok, resE.Diagnostics)
	}

	// L5-f: unresolved symbol -> diagnostic + symbolic intrinsic (no fabricated concrete ptr const).
	resF := parseAMD64WithRelocs(t, 4095, leaCode, []core.Relocation{{
		Address: 4098, Value: 0, Addend: -4, HasAddend: true,
		State: core.RelocStateUnresolved, Type: "R_X86_64_PC32", Symbol: "undef_f", Width: 4,
	}})
	if !hasDiagCode(resF, "reloc-unresolved") {
		t.Fatalf("L5-f: expected reloc-unresolved diagnostic, got %+v", resF.Diagnostics)
	}
	if got, ok := firstPointerConst(resF); ok {
		t.Fatalf("L5-f: unresolved relocation must not fabricate concrete pointer 0x%x", got)
	}

	// L5-g: cmp byte ptr [rip+0], 0 (80 3d 00 00 00 00 00, start=4096, P=4098, end=4103 -> end-P==5).
	cmpImmCode := []byte{0x80, 0x3d, 0x00, 0x00, 0x00, 0x00, 0x00, 0xc3}
	resG := parseAMD64WithRelocs(t, 4096, cmpImmCode, []core.Relocation{{
		Address: 4098, Value: uint64(8192 - 4), Addend: -4, HasAddend: true, HasValue: true,
		State: core.RelocStateResolved, Type: "R_X86_64_PC32", Symbol: "sym_g", Width: 4,
	}})
	if got, ok := firstPointerConst(resG); !ok || got != 8193 {
		t.Fatalf("L5-g: got (%d,%v), want 8193 (diags=%+v)", got, ok, resG.Diagnostics)
	}

	// L5-h: S=4294967296, A=-4, P=4098, end=4102 -> disp overflows signed32 -> overflow diagnostic!
	resH := parseAMD64WithRelocs(t, 4095, leaCode, []core.Relocation{{
		Address: 4098, Value: uint64(4294967296 - 4), Addend: -4, HasAddend: true, HasValue: true,
		State: core.RelocStateResolved, Type: "R_X86_64_PC32", Symbol: "sym_h", Width: 4,
	}})
	if !hasDiagCode(resH, "reloc-overflow") {
		t.Fatalf("L5-h: expected reloc-overflow diagnostic, got %+v", resH.Diagnostics)
	}
	if got, ok := firstPointerConst(resH); ok {
		t.Fatalf("L5-h: overflow relocation must not emit truncated pointer 0x%x", got)
	}

	// Non-zero in-place disp (e.g. [rip+0x10]) with a relocation MUST still apply relocation.
	leaNonZero := []byte{0x48, 0x8d, 0x05, 0x10, 0x00, 0x00, 0x00, 0xc3}
	resNZ := parseAMD64WithRelocs(t, 4095, leaNonZero, []core.Relocation{{
		Address: 4098, Value: uint64(8192 - 4), Addend: -4, HasAddend: true, HasValue: true,
		State: core.RelocStateResolved, Type: "R_X86_64_PC32", Symbol: "sym_nz", Width: 4,
	}})
	if got, ok := firstPointerConst(resNZ); !ok || got != 8192 {
		t.Fatalf("non-zero disp reloc: got (%d,%v), want 8192", got, ok)
	}

	// Negative control 1: relocation on the trailing imm32 field of `mov dword ptr [rip+0], imm32`
	// (c7 05 <disp32@+2> <imm32@+6>, len=10) must NOT hijack the RIP disp32 field!
	movImmCode := []byte{0xc7, 0x05, 0x20, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xc3}
	resOtherField := parseAMD64WithRelocs(t, 0x1000, movImmCode, []core.Relocation{{
		Address: 0x1006, Value: 0x9999, HasValue: true, State: core.RelocStateResolved,
		Type: "R_X86_64_32S", Symbol: "imm_sym", Width: 4,
	}})
	if got, ok := firstPointerConst(resOtherField); !ok || got != 0x100a+0x20 {
		t.Fatalf("other-field reloc hijacked RIP disp32: got (0x%x,%v), want 0x%x", got, ok, 0x100a+0x20)
	}

	// Negative control 2: conflicting relocations on the same disp32 field -> reloc-conflict.
	resConflict := parseAMD64WithRelocs(t, 4095, leaCode, []core.Relocation{
		{Address: 4098, Value: 8188, State: core.RelocStateResolved, HasValue: true, Type: "R_X86_64_PC32", Symbol: "a", Width: 4},
		{Address: 4098, Value: 9000, State: core.RelocStateResolved, HasValue: true, Type: "R_X86_64_PC32", Symbol: "b", Width: 4},
	})
	if !hasDiagCode(resConflict, "reloc-conflict") {
		t.Fatalf("expected reloc-conflict diagnostic, got %+v", resConflict.Diagnostics)
	}

	// Negative control 3: unresolved GOTPCREL -> symbolic + diagnostic.
	resGOT := parseAMD64WithRelocs(t, 4095, leaCode, []core.Relocation{{
		Address: 4098, Value: 0, State: core.RelocStateUnresolved, Type: "R_X86_64_GOTPCRELX", Symbol: "ext_got", Width: 4,
	}})
	if !hasDiagCode(resGOT, "reloc-unresolved") {
		t.Fatalf("expected reloc-unresolved for GOTPCRELX, got %+v", resGOT.Diagnostics)
	}

	// Negative control 4: relocation extending beyond instruction end -> reloc-out-of-bounds.
	resOOB := parseAMD64WithRelocs(t, 4095, leaCode, []core.Relocation{{
		Address: 4100, Value: 8188, State: core.RelocStateResolved, HasValue: true, Type: "R_X86_64_PC32", Symbol: "oob", Width: 4,
	}})
	if !hasDiagCode(resOOB, "reloc-out-of-bounds") {
		t.Fatalf("expected reloc-out-of-bounds diagnostic, got %+v", resOOB.Diagnostics)
	}
}
