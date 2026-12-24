package macho

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestParseChainedFixupsAndARM64StubTarget(t *testing.T) {
	// Synthetic 64-bit chained fixup payload + 1-page segment holding one bind slot pointing to import 0 ("_puts").
	imageBuf := make([]byte, 0x8000)
	// Bound pointer at file offset 0x4000 (vmAddr 0x4000): bind=1 (bit63), next=0, ordinal=0.
	binary.LittleEndian.PutUint64(imageBuf[0x4000:0x4008], uint64(1)<<63)

	fix := make([]byte, 0x80)
	binary.LittleEndian.PutUint32(fix[0:4], 0)      // version
	binary.LittleEndian.PutUint32(fix[4:8], 0x20)   // starts_offset
	binary.LittleEndian.PutUint32(fix[8:12], 0x60)  // imports_offset
	binary.LittleEndian.PutUint32(fix[12:16], 0x64) // symbols_offset
	binary.LittleEndian.PutUint32(fix[16:20], 1)    // imports_count
	binary.LittleEndian.PutUint32(fix[20:24], dyldChainedImportFormatStandard)
	// starts_in_image at 0x20: seg_count=2, seg_info_offset[1]=0x10 (at 0x30)
	binary.LittleEndian.PutUint32(fix[0x20:0x24], 2)
	binary.LittleEndian.PutUint32(fix[0x24:0x28], 0)
	binary.LittleEndian.PutUint32(fix[0x28:0x2c], 0x10)
	// starts_in_segment at 0x30: page_size=0x4000, ptr_fmt=2, seg_offset=0x4000, page_count=1, page_start[0]=0
	binary.LittleEndian.PutUint32(fix[0x30:0x34], 24)
	binary.LittleEndian.PutUint16(fix[0x34:0x36], 0x4000)
	binary.LittleEndian.PutUint16(fix[0x36:0x38], dyldChainedPtr64)
	binary.LittleEndian.PutUint64(fix[0x38:0x40], 0x4000)
	binary.LittleEndian.PutUint16(fix[0x44:0x46], 1)
	binary.LittleEndian.PutUint16(fix[0x46:0x48], 0)
	// import[0] at 0x60: name_offset=0, lib_ordinal=1
	binary.LittleEndian.PutUint32(fix[0x60:0x64], 1)
	copy(fix[0x64:], "_puts\x00")

	rd, err := core.NewByteReader("img", bytes.NewReader(imageBuf), int64(len(imageBuf)))
	if err != nil {
		t.Fatal(err)
	}
	bound := map[uint64]string{}
	segs := []machoSegmentSpan{{fileOff: 0x4000, fileSz: 0x4000, vmAddr: 0x4000, vmSize: 0x4000}}
	parseChainedFixups(fix, binary.LittleEndian, segs, rd, 0, bound)
	if bound[0x4000] != "puts" {
		t.Fatalf("bound[0x4000] = %q, want %q", bound[0x4000], "puts")
	}

	// ARM64 stub at 0x4ac: adrp x16, +0x4000 (0x4000); ldr x16, [x16, #0]; br x16
	stub := []byte{
		0x30, 0x00, 0x00, 0x90,
		0x10, 0x02, 0x40, 0xf9,
		0x00, 0x02, 0x1f, 0xd6,
	}
	slot, ok := decodeMachOStubTarget(core.ArchARM64, stub, 0x4ac)
	if !ok || slot != 0x4000 {
		t.Fatalf("stub target = 0x%x (ok=%v), want 0x4000", slot, ok)
	}
}

func TestParseChainedFixupsARM64EUserland24(t *testing.T) {
	imageBuf := make([]byte, 0x8000)
	const (
		segFile = 0x4000
		segVM   = 0x100004000
		base    = 0x100000000
	)
	// Chain at slot 0x4000: unauth rebase -> next slot is +8 bytes.
	binary.LittleEndian.PutUint64(imageBuf[0x4000:0x4008], 0x8000|(1<<51))
	// Slot 0x4008: bind import 0 with next=1.
	binary.LittleEndian.PutUint64(imageBuf[0x4008:0x4010], (1<<51)|(1<<62))
	// Slot 0x4010: authenticated rebase target 0x8123 with next=1.
	binary.LittleEndian.PutUint64(imageBuf[0x4010:0x4018], 0x8123|(1<<51)|(1<<63))
	// Slot 0x4018: final rebase target 0x9000.
	binary.LittleEndian.PutUint64(imageBuf[0x4018:0x4020], 0x9000)

	fix := make([]byte, 0x80)
	binary.LittleEndian.PutUint32(fix[0:4], 0)
	binary.LittleEndian.PutUint32(fix[4:8], 0x20)  // starts_offset
	binary.LittleEndian.PutUint32(fix[8:12], 0x48) // imports_offset
	binary.LittleEndian.PutUint32(fix[12:16], 0x4c)
	binary.LittleEndian.PutUint32(fix[16:20], 1)
	binary.LittleEndian.PutUint32(fix[20:24], dyldChainedImportFormatStandard)
	binary.LittleEndian.PutUint32(fix[24:28], 0)
	binary.LittleEndian.PutUint32(fix[0x20:0x24], 1)
	binary.LittleEndian.PutUint32(fix[0x24:0x28], 0x10)
	binary.LittleEndian.PutUint32(fix[0x30:0x34], 24)
	binary.LittleEndian.PutUint16(fix[0x34:0x36], 0x4000)
	binary.LittleEndian.PutUint16(fix[0x36:0x38], dyldChainedPtrARM64EUserland24)
	binary.LittleEndian.PutUint64(fix[0x38:0x40], segFile)
	binary.LittleEndian.PutUint16(fix[0x44:0x46], 1)
	binary.LittleEndian.PutUint16(fix[0x46:0x48], 0)
	binary.LittleEndian.PutUint32(fix[0x48:0x4c], 1) // import 0, name offset 0
	copy(fix[0x4c:], "_objc_msgSend\x00")

	rd, err := core.NewByteReader("img", bytes.NewReader(imageBuf), int64(len(imageBuf)))
	if err != nil {
		t.Fatal(err)
	}
	bound := map[uint64]string{}
	chainedBound := map[uint64]bool{}
	rebased := map[uint64]uint64{}
	segs := []machoSegmentSpan{{fileOff: segFile, fileSz: segFile, vmAddr: segVM, vmSize: segFile}}
	parseChainedFixupsDetailed(fix, binary.LittleEndian, segs, rd, 0, base, bound, chainedBound, rebased)

	if bound[segVM+8] != "objc_msgSend" || !chainedBound[segVM+8] {
		t.Fatalf("bound[0x%x] = %q chained=%v", segVM+8, bound[segVM+8], chainedBound[segVM+8])
	}
	if rebased[segVM] != base+0x8000 {
		t.Fatalf("rebased[0x%x] = 0x%x", segVM, rebased[segVM])
	}
	if rebased[segVM+0x10] != base+0x8123 {
		t.Fatalf("auth rebased[0x%x] = 0x%x", segVM+0x10, rebased[segVM+0x10])
	}
	if rebased[segVM+0x18] != base+0x9000 {
		t.Fatalf("rebased[0x%x] = 0x%x", segVM+0x18, rebased[segVM+0x18])
	}
}

func TestParseChainedFixups64OffsetRebase(t *testing.T) {
	imageBuf := make([]byte, 0x8000)
	const (
		segFile = 0x4000
		segVM   = 0x100004000
		base    = 0x100000000
	)
	// DYLD_CHAINED_PTR_64_OFFSET rebase: target 0x1234, high8 0, next 0.
	binary.LittleEndian.PutUint64(imageBuf[0x4000:0x4008], 0x1234)
	fix := make([]byte, 0x80)
	binary.LittleEndian.PutUint32(fix[4:8], 0x20)
	binary.LittleEndian.PutUint32(fix[8:12], 0x48)
	binary.LittleEndian.PutUint32(fix[12:16], 0x4c)
	binary.LittleEndian.PutUint32(fix[16:20], 0) // imports_count 0: rebase-only image
	binary.LittleEndian.PutUint32(fix[20:24], dyldChainedImportFormatStandard)
	binary.LittleEndian.PutUint32(fix[0x20:0x24], 1)
	binary.LittleEndian.PutUint32(fix[0x24:0x28], 0x10)
	binary.LittleEndian.PutUint32(fix[0x30:0x34], 24)
	binary.LittleEndian.PutUint16(fix[0x34:0x36], 0x4000)
	binary.LittleEndian.PutUint16(fix[0x36:0x38], dyldChainedPtr64Offset)
	binary.LittleEndian.PutUint64(fix[0x38:0x40], segFile)
	binary.LittleEndian.PutUint16(fix[0x44:0x46], 1)
	binary.LittleEndian.PutUint16(fix[0x46:0x48], 0)
	rd, err := core.NewByteReader("img", bytes.NewReader(imageBuf), int64(len(imageBuf)))
	if err != nil {
		t.Fatal(err)
	}
	rebased := map[uint64]uint64{}
	segs := []machoSegmentSpan{{fileOff: segFile, fileSz: segFile, vmAddr: segVM, vmSize: segFile}}
	parseChainedFixupsDetailed(fix, binary.LittleEndian, segs, rd, 0, base, map[uint64]string{}, map[uint64]bool{}, rebased)
	if rebased[segVM] != base+0x1234 {
		t.Fatalf("rebased[0x%x] = 0x%x", segVM, rebased[segVM])
	}
}
