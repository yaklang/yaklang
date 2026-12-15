package x86

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func parseAMD64Snippet(t *testing.T, code []byte) *core.LowIR {
	t.Helper()
	r, err := core.NewByteReader("lift03", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  r,
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	return res.IR
}

func TestLift03ShiftMaskingAndZeroCountPreserve(t *testing.T) {
	// shl eax, 32 (c1 e0 20) -> effective count 32 & 31 == 0 -> MUST NOT emit flags.shl!
	irZero := parseAMD64Snippet(t, []byte{0xc1, 0xe0, 0x20, 0xc3})
	for _, ins := range irZero.Functions[0].Blocks[0].Instructions {
		if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Name == "flags.shl" {
			t.Fatal("shl eax, 32 (effective count 0) must preserve flags without emitting flags.shl")
		}
		if ins.Kind == core.OpShl {
			t.Fatal("shl eax, 32 (effective count 0) should not emit UB shift by 32")
		}
	}

	// sar al, 31 (c0 f8 1f) -> 8-bit shift with c=31 >= 8 -> must clamp to ashr by 7!
	irSar8 := parseAMD64Snippet(t, []byte{0xc0, 0xf8, 0x1f, 0xc3})
	foundAshr := false
	for _, ins := range irSar8.Functions[0].Blocks[0].Instructions {
		if ins.Kind == core.OpAShr {
			foundAshr = true
		}
	}
	if !foundAshr {
		t.Fatal("sar al, 31 must clamp to OpAShr by 7")
	}

	// Dynamic shl eax, cl (d3 e0) -> must mask count with &31 and select oldFlags when c==0!
	irDyn := parseAMD64Snippet(t, []byte{0xd3, 0xe0, 0xc3})
	hasAnd, hasSelect, hasFlagsShl := false, false, false
	for _, ins := range irDyn.Functions[0].Blocks[0].Instructions {
		if ins.Kind == core.OpAnd {
			hasAnd = true
		}
		if ins.Kind == core.OpSelect {
			hasSelect = true
		}
		if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Name == "flags.shl" {
			hasFlagsShl = true
		}
	}
	if !hasAnd || !hasSelect || !hasFlagsShl {
		t.Fatalf("dynamic shl eax, cl missing mask/select/flags: and=%v select=%v flags=%v", hasAnd, hasSelect, hasFlagsShl)
	}
}

func TestLift03Div8AtomicAXAndMemoryDivisorSingleLoad(t *testing.T) {
	// 8-bit idiv r8b (41 f6 f8): must read ax once and write ax once (NOT separate al/ah writes).
	ir8 := parseAMD64Snippet(t, []byte{0x41, 0xf6, 0xf8, 0xc3})
	axReads, axWrites, alWrites, ahWrites := 0, 0, 0, 0
	for _, ins := range ir8.Functions[0].Blocks[0].Instructions {
		if ins.Kind == core.OpReadRegister && len(ins.Operands) > 0 && ins.Operands[0].Name == "ax" {
			axReads++
		}
		if ins.Kind == core.OpWriteRegister && len(ins.Operands) > 0 {
			switch ins.Operands[0].Name {
			case "ax":
				axWrites++
			case "al":
				alWrites++
			case "ah":
				ahWrites++
			}
		}
	}
	if axReads != 1 || axWrites != 1 || alWrites != 0 || ahWrites != 0 {
		t.Fatalf("8-bit idiv register accesses: axR=%d axW=%d alW=%d ahW=%d (want 1,1,0,0)", axReads, axWrites, alWrites, ahWrites)
	}

	// Memory divisor: div dword ptr [rdi] (f7 37) -> must emit exactly 1 OpLoad BEFORE x86.div.quot/rem.
	irMem := parseAMD64Snippet(t, []byte{0xf7, 0x37, 0xc3})
	loads := 0
	loadIdx, divIdx := -1, -1
	for i, ins := range irMem.Functions[0].Blocks[0].Instructions {
		if ins.Kind == core.OpLoad {
			loads++
			loadIdx = i
		}
		if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Name == "x86.div.quot" && divIdx < 0 {
			divIdx = i
		}
	}
	if loads != 1 || loadIdx < 0 || divIdx < 0 || loadIdx > divIdx {
		t.Fatalf("memory divisor load ordering invalid: loads=%d loadIdx=%d divIdx=%d", loads, loadIdx, divIdx)
	}
}
