package x86

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestScalarSSEFPLifting(t *testing.T) {
	// Win64 branchless clamp_f32:
	//   minss xmm2, xmm0
	//   cmpss xmm0, xmm1, 0x1
	//   movaps xmm3, xmm0
	//   andnps xmm3, xmm2
	//   andps xmm0, xmm1
	//   orps xmm0, xmm3
	//   ret
	clampCode := []byte{
		0xf3, 0x0f, 0x5d, 0xd0, // minss xmm2, xmm0
		0xf3, 0x0f, 0xc2, 0xc1, 0x01, // cmpss xmm0, xmm1, 1
		0x0f, 0x28, 0xd8, // movaps xmm3, xmm0
		0x0f, 0x55, 0xda, // andnps xmm3, xmm2
		0x0f, 0x54, 0xc1, // andps xmm0, xmm1
		0x0f, 0x56, 0xc3, // orps xmm0, xmm3
		0xc3, // ret
	}
	reader, err := core.NewByteReader("clamp_f32", bytes.NewReader(clampCode), int64(len(clampCode)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("Parse clamp_f32 failed: %v", err)
	}
	if parsed.IR == nil || len(parsed.IR.Functions) != 1 || len(parsed.IR.Functions[0].Blocks) == 0 {
		t.Fatalf("expected 1 function with blocks")
	}
	seenMin, seenCmp, seenAndn := false, false, false
	for _, ins := range parsed.IR.Functions[0].Blocks[0].Instructions {
		if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Kind == core.OperandSymbol {
			switch ins.Operands[0].Name {
			case "fp.min":
				seenMin = true
			case "fp.cmp.lt":
				seenCmp = true
			case "fp.andn":
				seenAndn = true
			}
		}
	}
	if !seenMin || !seenCmp || !seenAndn {
		t.Fatalf("expected fp.min/fp.cmp.lt/fp.andn intrinsics, got min=%v cmp=%v andn=%v", seenMin, seenCmp, seenAndn)
	}

	// MOVSD_XMM load + MULSD + ADDSD + RET
	dotCode := []byte{
		0xf2, 0x0f, 0x10, 0x09, // movsd xmm1, qword ptr [rcx]
		0xf2, 0x0f, 0x59, 0x0a, // mulsd xmm1, qword ptr [rdx]
		0xf2, 0x0f, 0x58, 0xc1, // addsd xmm0, xmm1
		0xc3, // ret
	}
	dotReader, err := core.NewByteReader("dot_step", bytes.NewReader(dotCode), int64(len(dotCode)))
	if err != nil {
		t.Fatal(err)
	}
	parsedDot, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001100,
		Reader:  dotReader,
	})
	if err != nil {
		t.Fatalf("Parse dot_step failed: %v", err)
	}
	loads, muls, adds := 0, 0, 0
	for _, ins := range parsedDot.IR.Functions[0].Blocks[0].Instructions {
		if ins.Kind == core.OpLoad && len(ins.Results) == 1 && ins.Results[0].Type.Kind == core.TypeFloat && ins.Results[0].Type.Bits == 64 {
			loads++
		}
		if ins.Kind == core.OpMul && len(ins.Results) == 1 && ins.Results[0].Type.Kind == core.TypeFloat {
			muls++
		}
		if ins.Kind == core.OpAdd && len(ins.Results) == 1 && ins.Results[0].Type.Kind == core.TypeFloat {
			adds++
		}
	}
	if loads != 2 || muls != 1 || adds != 1 {
		t.Fatalf("expected 2 f64 loads, 1 f64 mul, 1 f64 add; got loads=%d muls=%d adds=%d", loads, muls, adds)
	}
}

func TestPICJumpTableCFGLifting(t *testing.T) {
	// Synthetic 3-case PIC switch at 0x1000 with table at 0x2000:
	//   0x1000: lea rax, [rip+0xff9]      ; 48 8d 05 f9 0f 00 00 (next=0x1007 -> 0x2000)
	//   0x1007: cmp ecx, 2                ; 83 f9 02
	//   0x100a: ja 0x1028                 ; 77 1c (next=0x100c -> 0x1028)
	//   0x100c: movsxd rdx, [rax+rcx*4]   ; 48 63 14 88
	//   0x1010: add rdx, rax              ; 48 01 c2
	//   0x1013: jmp rdx                   ; ff e2
	//   0x1015: mov eax, 10; ret          ; b8 0a 00 00 00 c3
	//   0x101b: mov eax, 20; ret          ; b8 14 00 00 00 c3
	//   0x1021: mov eax, 30; ret          ; b8 1e 00 00 00 c3 (0x1027 pad)
	//   0x1028: mov eax, -1; ret          ; b8 ff ff ff ff c3
	code := []byte{
		0x48, 0x8d, 0x05, 0xf9, 0x0f, 0x00, 0x00,
		0x83, 0xf9, 0x02,
		0x77, 0x1c,
		0x48, 0x63, 0x14, 0x88,
		0x48, 0x01, 0xc2,
		0xff, 0xe2,
		0xb8, 0x0a, 0x00, 0x00, 0x00, 0xc3,
		0xb8, 0x14, 0x00, 0x00, 0x00, 0xc3,
		0xb8, 0x1e, 0x00, 0x00, 0x00, 0xc3, 0x90,
		0xb8, 0xff, 0xff, 0xff, 0xff, 0xc3,
	}
	tableBase := uint64(0x2000)
	tableBytes := make([]byte, 12)
	binary.LittleEndian.PutUint32(tableBytes[0:4], uint32(int32(0x1015-int64(tableBase))))
	binary.LittleEndian.PutUint32(tableBytes[4:8], uint32(int32(0x101b-int64(tableBase))))
	binary.LittleEndian.PutUint32(tableBytes[8:12], uint32(int32(0x1021-int64(tableBase))))

	reader, err := core.NewByteReader("switch3", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  reader,
		ReadMemory: func(addr uint64, size int) ([]byte, bool) {
			if addr < tableBase || addr+uint64(size) > tableBase+uint64(len(tableBytes)) {
				return nil, false
			}
			off := addr - tableBase
			return tableBytes[off : off+uint64(size)], true
		},
	})
	if err != nil {
		t.Fatalf("Parse switch3 failed: %v", err)
	}
	if parsed.IR == nil || len(parsed.IR.Functions) != 1 {
		t.Fatalf("expected 1 function")
	}
	blockAddrs := map[uint64]bool{}
	branches := 0
	for _, b := range parsed.IR.Functions[0].Blocks {
		blockAddrs[b.Address] = true
		for _, ins := range b.Instructions {
			if ins.Kind == core.OpBranch {
				branches++
			}
		}
	}
	for _, want := range []uint64{0x1015, 0x101b, 0x1021, 0x1028} {
		if !blockAddrs[want] {
			t.Fatalf("missing switch case block at 0x%x (blocks=%v)", want, blockAddrs)
		}
	}
	if branches < 3 {
		t.Fatalf("expected >= 3 branch instructions for switch dispatch, got %d", branches)
	}
}

func TestPICJumpTableNegativeRIPDisp(t *testing.T) {
	// Synthetic 3-case PIC switch at 0x2000 with table at 0x1000 (disp = -0x1007):
	//   0x2000: lea rax, [rip-0x1007]     ; 48 8d 05 f9 ef ff ff (next=0x2007 -> 0x1000)
	//   0x2007: cmp ecx, 2                ; 83 f9 02
	//   0x200a: ja 0x2028                 ; 77 1c
	//   0x200c: movsxd rdx, [rax+rcx*4]   ; 48 63 14 88
	//   0x2010: add rdx, rax              ; 48 01 c2
	//   0x2013: jmp rdx                   ; ff e2
	//   0x2015: mov eax, 10; ret
	//   0x201b: mov eax, 20; ret
	//   0x2021: mov eax, 30; ret; nop
	//   0x2028: mov eax, -1; ret
	code := []byte{
		0x48, 0x8d, 0x05, 0xf9, 0xef, 0xff, 0xff,
		0x83, 0xf9, 0x02,
		0x77, 0x1c,
		0x48, 0x63, 0x14, 0x88,
		0x48, 0x01, 0xc2,
		0xff, 0xe2,
		0xb8, 0x0a, 0x00, 0x00, 0x00, 0xc3,
		0xb8, 0x14, 0x00, 0x00, 0x00, 0xc3,
		0xb8, 0x1e, 0x00, 0x00, 0x00, 0xc3, 0x90,
		0xb8, 0xff, 0xff, 0xff, 0xff, 0xc3,
	}
	tableBase := uint64(0x1000)
	tableBytes := make([]byte, 12)
	binary.LittleEndian.PutUint32(tableBytes[0:4], uint32(int32(0x2015-int64(tableBase))))
	binary.LittleEndian.PutUint32(tableBytes[4:8], uint32(int32(0x201b-int64(tableBase))))
	binary.LittleEndian.PutUint32(tableBytes[8:12], uint32(int32(0x2021-int64(tableBase))))

	reader, err := core.NewByteReader("switch3_neg", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x2000,
		Reader:  reader,
		ReadMemory: func(addr uint64, size int) ([]byte, bool) {
			if addr < tableBase || addr+uint64(size) > tableBase+uint64(len(tableBytes)) {
				return nil, false
			}
			off := addr - tableBase
			return tableBytes[off : off+uint64(size)], true
		},
	})
	if err != nil {
		t.Fatalf("Parse switch3_neg failed: %v", err)
	}
	blockAddrs := map[uint64]bool{}
	for _, b := range parsed.IR.Functions[0].Blocks {
		blockAddrs[b.Address] = true
	}
	for _, want := range []uint64{0x2015, 0x201b, 0x2021, 0x2028} {
		if !blockAddrs[want] {
			t.Fatalf("missing negative-disp switch case block at 0x%x (blocks=%v)", want, blockAddrs)
		}
	}
}

func TestCallZeroDoesNotSplitFunctionBoundary(t *testing.T) {
	// 0x1000: call +0 (e8 00 00 00 00); pop rax (58); ret (c3)
	code := []byte{0xe8, 0x00, 0x00, 0x00, 0x00, 0x58, 0xc3}
	reader, err := core.NewByteReader("call0", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	entry := uint64(0x1000)
	image := &core.Image{
		Sections: []core.Section{{
			Name: ".text", VirtualAddress: entry, FileOffset: 0,
			FileSize: uint64(len(code)), MemorySize: uint64(len(code)),
		}},
	}
	res, err := discoverBoundaries(Profile64(), reader, core.BoundaryHints{
		ExecSections:   []core.Region{{Address: entry, Size: uint64(len(code)), Offset: 0}},
		FunctionStarts: []uint64{entry},
	}, image)
	if err != nil {
		t.Fatalf("discoverBoundaries failed: %v", err)
	}
	if len(res.Functions) != 1 || res.Functions[0].Address != entry {
		t.Fatalf("call +0 split boundary: %+v", res.Functions)
	}
}
