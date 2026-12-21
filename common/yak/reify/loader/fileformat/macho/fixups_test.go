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
