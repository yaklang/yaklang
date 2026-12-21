package arm

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestThumbVFPDecodeAndLift(t *testing.T) {
	cases := []struct {
		name     string
		code     []uint16
		wantText string
		wantOp   vfpOp
	}{
		{"vpush", []uint16{0xed2d, 0x8b02}, "vpush {d8}", vfpPush},
		{"vldr", []uint16{0xed9f, 0x0b02}, "vldr d0, [pc, #8]", vfpLoad},
		{"vadd.f32", []uint16{0xee30, 0x0a81}, "vadd.f32 s0, s1, s2", vfpAdd},
		{"vsub.f64", []uint16{0xee31, 0x0b42}, "vsub.f64 d0, d1, d2", vfpSub},
		{"vfnms.f32", []uint16{0xee97, 0x0a81}, "vfnms.f32 s0, s15, s2", vfpFNMS},
		{"vcvt.f32.s32 fixed", []uint16{0xeeba, 0x0aef}, "vcvt.f32.s32 s0, s0, #1", vfpCvtFromSI},
		{"vcvt.f64.s32", []uint16{0xeeb8, 0x0bc0}, "vcvt.f64.s32 d0, s0", vfpCvtFromSI},
		{"vcmp.f32", []uint16{0xeeb4, 0x0a60}, "vcmp.f32 s0, s1", vfpCmp},
		{"vmrs", []uint16{0xeef1, 0xfa10}, "vmrs apsr_nzcv, fpscr", vfpVMRS},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decoded, size := decodeThumb(thumbBytes(tc.code...), &thumbState{})
			if decoded.undefined || size != 4 {
				t.Fatalf("decode failed: undef=%v size=%d", decoded.undefined, size)
			}
			if decoded.opaque != "" {
				t.Fatalf("unexpected opaque=%q", decoded.opaque)
			}
			if decoded.vfp == nil || decoded.vfp.op != tc.wantOp {
				t.Fatalf("vfp = %+v, want op %v", decoded.vfp, tc.wantOp)
			}
			if decoded.text != tc.wantText {
				t.Fatalf("text = %q, want %q", decoded.text, tc.wantText)
			}
		})
	}

	// Verify vcvt.f64.s32 d0, s0 reads 32-bit s0 (not d0), writes 64-bit d0,
	// and is unconditional (never wrapped in cond.eq).
	code := thumbBytes(0xeeb8, 0x0bc0, 0x4770)
	result := parseThumbAt(t, 0x8000000, code)
	var sawReadS0, sawWriteD0, sawCondEq bool
	for _, blk := range result.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpReadRegister && len(ins.Operands) > 0 && ins.Operands[0].Name == "s0" && ins.Operands[0].Type.Bits == 32 {
				sawReadS0 = true
			}
			if ins.Kind == core.OpWriteRegister && len(ins.Operands) > 0 && ins.Operands[0].Name == "d0" && ins.Operands[0].Type.Bits == 64 {
				sawWriteD0 = true
			}
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Name == "cond.eq" {
				sawCondEq = true
			}
		}
	}
	if !sawReadS0 || !sawWriteD0 || sawCondEq {
		t.Fatalf("vcvt.f64.s32 d0, s0 lift mismatch: readS0=%v writeD0=%v condEq=%v", sawReadS0, sawWriteD0, sawCondEq)
	}
}

func TestThumb16And32SystemDecode(t *testing.T) {
	cases := []struct {
		name     string
		code     []uint16
		wantSize int
		wantSub  string
	}{
		{"cpsie f", []uint16{0xb661}, 2, "cpsie f"},
		{"cpsid i", []uint16{0xb672}, 2, "cpsid i"},
		{"setend be", []uint16{0xb658}, 2, "setend be"},
		{"dsb sy", []uint16{0xf3bf, 0x8f4f}, 4, "dsb sy"},
		{"isb sy", []uint16{0xf3bf, 0x8f6f}, 4, "isb sy"},
		{"ldrex", []uint16{0xe851, 0x0f00}, 4, "ldrex"},
		{"strex", []uint16{0xe841, 0x2000}, 4, "strex"},
		{"mrs psp", []uint16{0xf3ef, 0x8009}, 4, "mrs r0, psp"},
		{"msr cpsr_fc", []uint16{0xf386, 0x8900}, 4, "msr cpsr_fc, r6"},
		{"msr apsr_nzcvqg", []uint16{0xf380, 0x8c00}, 4, "msr apsr_nzcvqg, r0"},
		{"pldw", []uint16{0xf8b0, 0xf000}, 4, "pldw [r0, #0]"},
		{"ldrbt", []uint16{0xf811, 0x0e04}, 4, "ldrbt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decoded, size := decodeThumb(thumbBytes(tc.code...), &thumbState{})
			if decoded.undefined || size != tc.wantSize {
				t.Fatalf("decode failed: undef=%v size=%d wantSize=%d", decoded.undefined, size, tc.wantSize)
			}
			got := decoded.text
			if got == "" {
				got = strings.ToLower(decoded.inst.String())
			}
			if !strings.Contains(strings.ToLower(got), tc.wantSub) {
				t.Fatalf("text = %q, want substring %q", got, tc.wantSub)
			}
		})
	}
}

func TestARMTailCallAndCortexMVectorDiscovery(t *testing.T) {
	// ARM: 0x10000: mov r0, #1; bx lr (leaf tail target)
	//      0x10008: b 0x10000 (tail call from entry)
	armCode := make([]byte, 0x10)
	binary.LittleEndian.PutUint32(armCode[0x00:], 0xe3a00001) // mov r0, #1
	binary.LittleEndian.PutUint32(armCode[0x04:], 0xe12fff1e) // bx lr
	binary.LittleEndian.PutUint32(armCode[0x08:], 0xeafffffc) // b 0x10000 (pc=0x10010, -16)

	reader, err := core.NewByteReader("arm-tail", bytes.NewReader(armCode), int64(len(armCode)))
	if err != nil {
		t.Fatal(err)
	}
	entry := uint64(0x10008)
	res, err := (Parser{}).DiscoverBoundariesWithContext(
		context.Background(),
		reader,
		core.BoundaryHints{ExecSections: []core.Region{{Address: 0x10000, Offset: 0, Size: uint64(len(armCode))}}},
		&core.Image{Entry: &entry},
	)
	if err != nil {
		t.Fatal(err)
	}
	foundTail := false
	for _, fn := range res.Functions {
		if fn.Address == 0x10000 {
			foundTail = true
		}
	}
	if !foundTail {
		t.Fatalf("ARM tail-call target 0x10000 not discovered: %+v", res.Functions)
	}

	// Cortex-M: vector table at 0x08000000 with e_entry == Reset_Handler|1 (0x08000041).
	cm := make([]byte, 0x60)
	binary.LittleEndian.PutUint32(cm[0x00:], 0x20004000) // initial SP
	binary.LittleEndian.PutUint32(cm[0x04:], 0x08000041) // Reset_Handler|1
	binary.LittleEndian.PutUint32(cm[0x08:], 0x08000045) // NMI_Handler|1
	// 0x08000040: movs r0, #1; bx lr (Reset_Handler)
	binary.LittleEndian.PutUint16(cm[0x40:], 0x2001)
	binary.LittleEndian.PutUint16(cm[0x42:], 0x4770)
	// 0x08000044: movs r0, #2; bx lr (NMI_Handler)
	binary.LittleEndian.PutUint16(cm[0x44:], 0x2002)
	binary.LittleEndian.PutUint16(cm[0x46:], 0x4770)
	// 0x08000048: movs r0, #3; bx lr (unreferenced leaf after NMI_Handler)
	binary.LittleEndian.PutUint16(cm[0x48:], 0x2003)
	binary.LittleEndian.PutUint16(cm[0x4a:], 0x4770)

	cmReader, err := core.NewByteReader("cm-vec", bytes.NewReader(cm), int64(len(cm)))
	if err != nil {
		t.Fatal(err)
	}
	cmEntry := uint64(0x08000041)
	cmRes, err := (Parser{}).DiscoverBoundariesWithContext(
		context.Background(),
		cmReader,
		core.BoundaryHints{ExecSections: []core.Region{{Address: 0x08000000, Offset: 0, Size: uint64(len(cm))}}},
		&core.Image{Entry: &cmEntry},
	)
	if err != nil {
		t.Fatal(err)
	}
	got := map[uint64]bool{}
	for _, fn := range cmRes.Functions {
		got[fn.Address] = true
	}
	for _, want := range []uint64{0x08000040, 0x08000044, 0x08000048} {
		if !got[want] {
			t.Fatalf("Cortex-M function 0x%x not discovered: %+v", want, cmRes.Functions)
		}
	}
}

func TestARMPrefetchSetendAndThumbSMC(t *testing.T) {
	// ARM: pld [r0, r0]; setend be; bx lr
	armCode := []byte{
		0x00, 0xf0, 0xd0, 0xf7,
		0x00, 0x02, 0x01, 0xf1,
		0x1e, 0xff, 0x2f, 0xe1,
	}
	rd, err := core.NewByteReader("arm-sys", bytes.NewReader(armCode), int64(len(armCode)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  rd,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "unsupported-instruction" {
			t.Fatalf("unexpected unsupported diagnostic: %+v", d)
		}
	}
	var sawSetend bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Name == "arm.setend" {
				sawSetend = true
			}
		}
	}
	if !sawSetend {
		t.Fatal("expected arm.setend intrinsic")
	}

	// Thumb-2: smc #15
	decoded, sz := decodeThumb(thumbBytes(0xf7ff, 0x8000), &thumbState{})
	if decoded.undefined || sz != 4 || decoded.text != "smc #15" || decoded.opaque != "smc" {
		t.Fatalf("smc decode = %+v (sz=%d), want smc #15", decoded, sz)
	}
}
