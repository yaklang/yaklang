package x86

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWave4ConstRegJumpAndPCThunkBoundary(t *testing.T) {
	// 0x1000: lea rax, [rip+2]  (48 8d 05 02 00 00 00) -> 0x1009
	// 0x1007: jmp rax           (ff e0)
	// 0x1009: mov eax, 42       (b8 2a 00 00 00)
	// 0x100e: ret               (c3)
	code := []byte{
		0x48, 0x8d, 0x05, 0x02, 0x00, 0x00, 0x00,
		0xff, 0xe0,
		0xb8, 0x2a, 0x00, 0x00, 0x00,
		0xc3,
	}
	reader, err := core.NewByteReader("x64_const_jmp", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	var sawDirectJump, sawIndirect bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address == 0x1007 {
				if ins.Kind == core.OpJump && len(ins.Targets) == 1 {
					sawDirectJump = true
				}
				if ins.Kind == core.OpJump && len(ins.Targets) == 0 && len(ins.Operands) > 0 {
					sawIndirect = true
				}
			}
		}
	}
	if sawIndirect || !sawDirectJump {
		t.Fatalf("expected lea+jmp rax folded to direct OpJump, got direct=%v indirect=%v", sawDirectJump, sawIndirect)
	}

	// 32-bit intra-function PC-thunk `call +1; pop ebx` must NOT split a new function entry:
	// 0x2000: call 0x2006 (e8 01 00 00 00)
	// 0x2005: nop         (90)
	// 0x2006: pop ebx     (5b)
	// 0x2007: ret         (c3)
	thunk := []byte{
		0xe8, 0x01, 0x00, 0x00, 0x00,
		0x90,
		0x5b,
		0xc3,
	}
	tr, err := core.NewByteReader("x86_pcthunk", bytes.NewReader(thunk), int64(len(thunk)))
	if err != nil {
		t.Fatal(err)
	}
	entry := uint64(0x2000)
	hints := core.BoundaryHints{
		ExecSections: []core.Region{{Address: 0x2000, Offset: 0, Size: uint64(len(thunk))}},
	}
	bRes, err := DiscoverBoundaries(Profile32(), tr, hints, &core.Image{Entry: &entry})
	if err != nil {
		t.Fatalf("DiscoverBoundaries failed: %v", err)
	}
	for _, fn := range bRes.Functions {
		if fn.Address == 0x2006 {
			t.Fatalf("intra-function call+pop PC thunk at 0x2006 should not be split into a separate function: %+v", bRes.Functions)
		}
	}
}

func TestWave4CETRelPICJumpTableLookupRelocs(t *testing.T) {
	// Mirrors ET_REL x86-64 switch where .text has only the lea relocation
	// while .rodata table entries are supplied via LookupRelocations.
	// 0x1000: cmp edi, 1           (83 ff 01)
	// 0x1003: ja  0x101c           (77 17)
	// 0x1005: mov ecx, edi         (89 f9)
	// 0x1007: lea rdx, [rip+0]     (48 8d 15 00 00 00 00) -> reloc at 0x100a to 0x2000-4
	// 0x100e: movsxd rcx,[rdx+rcx*4] (48 63 0c 8a)
	// 0x1012: add rcx, rdx         (48 01 d1)
	// 0x1015: jmp rcx              (ff e1)
	// 0x1017: mov eax, 10; ret     (b8 0a 00 00 00 c3) -> 0x1017..0x101c
	// 0x101c: mov eax, 20; ret     (b8 14 00 00 00 c3) -> 0x101c..0x1021
	code := []byte{
		0x83, 0xff, 0x01,
		0x77, 0x17,
		0x89, 0xf9,
		0x48, 0x8d, 0x15, 0x00, 0x00, 0x00, 0x00,
		0x48, 0x63, 0x0c, 0x8a,
		0x48, 0x01, 0xd1,
		0xff, 0xe1,
		0xb8, 0x0a, 0x00, 0x00, 0x00, 0xc3,
		0xb8, 0x14, 0x00, 0x00, 0x00, 0xc3,
	}
	reader, err := core.NewByteReader("etrel_jt", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	rodata := make([]byte, 8) // zeros in unlinked .o
	textRelocs := []core.Relocation{
		{Address: 0x100a, Type: "R_X86_64_PC32", Value: 0x1ffc, State: core.RelocStateResolved},
	}
	rodataRelocs := map[uint64][]core.Relocation{
		0x2000: {{Address: 0x2000, Type: "R_X86_64_PC32", Value: 0x1017, State: core.RelocStateResolved}},
		0x2004: {{Address: 0x2004, Type: "R_X86_64_PC32", Value: 0x1020, State: core.RelocStateResolved}}, // 0x1020 - 4 == 0x101c
	}
	res, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:      core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address:     0x1000,
		Reader:      reader,
		Relocations: textRelocs,
		LookupRelocations: func(addr uint64) []core.Relocation {
			return rodataRelocs[addr]
		},
		ReadMemory: func(addr uint64, size int) ([]byte, bool) {
			if addr >= 0x2000 && addr+uint64(size) <= 0x2008 {
				return rodata[addr-0x2000 : addr-0x2000+uint64(size)], true
			}
			return nil, false
		},
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	var sawIndirect bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address == 0x1015 && ins.Kind == core.OpJump && len(ins.Targets) == 0 {
				sawIndirect = true
			}
		}
	}
	if sawIndirect {
		t.Fatal("ET_REL PIC jump table should resolve via LookupRelocations instead of staying indirect")
	}
}
