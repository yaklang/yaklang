package arm

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWS3ThumbConditionalBranchFallthroughDiscoversBL(t *testing.T) {
	// Thumb-2 entry @ 0x1000 (entry=0x1001 marks Thumb mode):
	//   0x1000: push {r4, lr}    (0xb510)
	//   0x1002: cmp r0, #0       (0x2800)
	//   0x1004: bne +4 -> 0x100c (0xd102)  <- conditional B MUST fall through to 0x1006!
	//   0x1006: bl 0x1010        (0xf000 0xf803)  (PC=0x100a + 6 = 0x1010)
	//   0x100a: nop              (0xbf00)
	//   0x100c: pop {r4, pc}     (0xbd10)
	//   0x100e: nop              (0xbf00)
	// Helper @ 0x1010:
	//   0x1010: push {lr}        (0xb500)
	//   0x1012: pop {pc}         (0xbd00)
	halfwords := []uint16{
		0xb510,         // 0x1000: push {r4, lr}
		0x2800,         // 0x1002: cmp r0, #0
		0xd102,         // 0x1004: bne 0x100c
		0xf000, 0xf803, // 0x1006: bl 0x1010
		0xbf00, // 0x100a: nop
		0xbd10, // 0x100c: pop {r4, pc}
		0xbf00, // 0x100e: nop
		0xb500, // 0x1010: push {lr}
		0xbd00, // 0x1012: pop {pc}
	}
	var buf bytes.Buffer
	for _, hw := range halfwords {
		_ = binary.Write(&buf, binary.LittleEndian, hw)
	}
	code := buf.Bytes()
	reader, err := core.NewByteReader("thumb2", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	entry := uint64(0x1001)
	hints := core.BoundaryHints{
		ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: uint64(len(code))}},
	}
	res, err := Parser{}.DiscoverBoundaries(reader, hints, &core.Image{Entry: &entry})
	if err != nil {
		t.Fatalf("DiscoverBoundaries failed: %v", err)
	}
	foundHelper := false
	for _, fn := range res.Functions {
		if fn.Address == 0x1010 {
			foundHelper = true
		}
	}
	if !foundHelper {
		t.Fatalf("expected Thumb conditional branch fallthrough to discover BL target 0x1010, got: %+v", res.Functions)
	}
}

func TestThumbITAndCBZBoundaryWalking(t *testing.T) {
	// 0x1000: cmp r0, #0        (0x2800)
	// 0x1002: itt eq            (0xbf04)
	// 0x1004: mov r0, r1        (0x4608)
	// 0x1006: bx lr             (0x4770)  <- predicated by IT eq, MUST fall through!
	// 0x1008: cbz r0, .+4       (0xb108)  <- target 0x1010, MUST fall through to 0x100a!
	// 0x100a: bl 0x1014         (0xf000 0xf803) (PC=0x100e + 6 = 0x1014)
	// 0x100e: bx lr             (0x4770)
	// 0x1010: movs r0, #1       (0x2001)
	// 0x1012: bx lr             (0x4770)
	// 0x1014: bx lr             (0x4770)
	halfwords := []uint16{
		0x2800,         // 0x1000
		0xbf04,         // 0x1002: itt eq
		0x4608,         // 0x1004: moveq r0, r1
		0x4770,         // 0x1006: bxeq lr
		0xb108,         // 0x1008: cbz r0, 0x1010
		0xf000, 0xf803, // 0x100a: bl 0x1014
		0x4770, // 0x100e: bx lr
		0x2001, // 0x1010: movs r0, #1
		0x4770, // 0x1012: bx lr
		0x4770, // 0x1014: bx lr
	}
	var buf bytes.Buffer
	for _, hw := range halfwords {
		_ = binary.Write(&buf, binary.LittleEndian, hw)
	}
	code := buf.Bytes()
	reader, err := core.NewByteReader("thumb_it_cbz", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	entry := uint64(0x1001)
	hints := core.BoundaryHints{
		ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: uint64(len(code))}},
	}
	res, err := Parser{}.DiscoverBoundaries(reader, hints, &core.Image{Entry: &entry})
	if err != nil {
		t.Fatalf("DiscoverBoundaries failed: %v", err)
	}
	foundBL := false
	for _, fn := range res.Functions {
		if fn.Address == 0x1014 {
			foundBL = true
		}
	}
	if !foundBL {
		t.Fatalf("expected Thumb IT+bxeq lr and CBZ fallthrough to discover BL target 0x1014, got: %+v", res.Functions)
	}
}
