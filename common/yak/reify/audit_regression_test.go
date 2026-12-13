package reify

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/xref"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/amd64"
)

// TestAuditReadJumpEntriesNarrowWidths guards PAN-01:
// 1-byte and 2-byte jump table entries (ARM TBB/TBH, GCC -Os PIC tables) must
// decode cleanly instead of panicking inside order.Uint64(raw).
func TestAuditReadJumpEntriesNarrowWidths(t *testing.T) {
	// 1-byte signed relative offsets [0x04, 0x08, 0x0c] at 0x2000 targeting .text at [0x2000, 0x2100).
	data1 := make([]byte, 0x100)
	copy(data1, []byte{0x04, 0x08, 0x0c})
	r1, err := core.NewByteReader("jt1", bytes.NewReader(data1), int64(len(data1)))
	if err != nil {
		t.Fatal(err)
	}
	art1 := &core.Artifact{
		Format: core.FormatELF,
		Target: core.Target{OS: "linux", Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Sections: []core.Section{{
				Name:           ".text",
				VirtualAddress: 0x2000,
				FileOffset:     0,
				FileSize:       0x100,
				MemorySize:     0x100,
				Flags:          0x6, // SHF_ALLOC | SHF_EXECINSTR
				Alloc:          true,
			}},
		},
		Hints: &core.BoundaryHints{
			ExecSections: []core.Region{{Address: 0x2000, Offset: 0, Size: 0x100}},
		},
		Reader: r1,
	}
	got1, _ := readJumpEntries(art1, JumpTable{
		Base:      0x2000,
		EntrySize: 1,
		Relative:  true,
	}, 3)
	if len(got1) != 3 || got1[0] != 0x2004 || got1[1] != 0x2008 || got1[2] != 0x200c {
		t.Fatalf("1-byte jump table = %#x, want [0x2004, 0x2008, 0x200c]", got1)
	}

	// 2-byte signed relative offsets [0x0010, 0x0020] at 0x2000 targeting .text at [0x2000, 0x2100).
	data2 := make([]byte, 0x100)
	binary.LittleEndian.PutUint16(data2[0:2], 0x0010)
	binary.LittleEndian.PutUint16(data2[2:4], 0x0020)
	r2, err := core.NewByteReader("jt2", bytes.NewReader(data2), int64(len(data2)))
	if err != nil {
		t.Fatal(err)
	}
	art2 := &core.Artifact{
		Format: core.FormatELF,
		Target: core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{
			Sections: []core.Section{{
				Name:           ".text",
				VirtualAddress: 0x2000,
				FileOffset:     0,
				FileSize:       0x100,
				MemorySize:     0x100,
				Flags:          0x6, // SHF_ALLOC | SHF_EXECINSTR
				Alloc:          true,
			}},
		},
		Hints: &core.BoundaryHints{
			ExecSections: []core.Region{{Address: 0x2000, Offset: 0, Size: 0x100}},
		},
		Reader: r2,
	}
	got2, _ := readJumpEntries(art2, JumpTable{
		Base:      0x2000,
		EntrySize: 2,
		Relative:  true,
	}, 2)
	if len(got2) != 2 || got2[0] != 0x2010 || got2[1] != 0x2020 {
		t.Fatalf("2-byte jump table = %#x, want [0x2010, 0x2020]", got2)
	}
}

// TestAuditNilHintsImageAndContextNoPanic guards PAN-05 and RES-05:
// Nil Hints/Image and nil Context across core public entrypoints must return
// clean errors instead of nil-pointer panics.
func TestAuditNilHintsImageAndContextNoPanic(t *testing.T) {
	// PAN-05: SkipHints artifact (Hints == nil) in xref.Scan and functionExtentAt.
	artNoHints := &core.Artifact{
		Target: core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image:  &core.Image{},
		Parser: amd64.Parser{},
	}
	if _, err := xref.Scan(nil, artNoHints, xref.Options{}); err != nil {
		t.Fatalf("xref.Scan(nil ctx, nil Hints) returned unexpected error: %v", err)
	}
	if _, ok := functionExtentAt(artNoHints, 0x1000); ok {
		t.Fatal("functionExtentAt on empty artifact should return ok=false")
	}

	// PAN-05: TraceAddressInArtifact with nil Image.
	if _, err := TraceAddressInArtifact(nil, &core.Artifact{}, 0x1000); err == nil {
		t.Fatal("TraceAddressInArtifact on nil Image should return error")
	}

	// RES-05: nil Context on asm2lowir.Parse, asm2lowir.Disassemble, lowir2ssa.Convert, pass.ApplyContext.
	_, _ = asm2lowir.Parse(nil, artNoHints)
	_, _ = asm2lowir.Disassemble(nil, artNoHints)
	_, _ = lowir2ssa.Convert(nil, &core.LowIR{})
	if err := pass.ApplyContext(nil, &core.Function{}, core.ArchFacts{}); err != nil {
		t.Fatalf("pass.ApplyContext(nil) returned error: %v", err)
	}
}
