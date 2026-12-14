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
