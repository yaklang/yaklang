package riscv64

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWS3RISCVPrologueScanNoFalsePositiveSpam(t *testing.T) {
	// Function 1 @ 0x1000: c.addi16sp sp, -32 (0x1101); addi a0, a0, 1 (0x00150513); addi a0, a0, 2 (0x00250513); addi a0, a0, 3 (0x00350513); c.jr ra (0x8082)
	// Function 2 @ 0x1010: addi sp, sp, -32 (0xfe010113); addi a0, a0, 5 (0x00550513); ret (0x00008067)
	var buf bytes.Buffer
	w16 := func(v uint16) { _ = binary.Write(&buf, binary.LittleEndian, v) }
	w32 := func(v uint32) { _ = binary.Write(&buf, binary.LittleEndian, v) }

	w16(0x1101)     // 0x1000: c.addi16sp sp, -32
	w32(0x00150513) // 0x1002: addi a0, a0, 1
	w32(0x00250513) // 0x1006: addi a0, a0, 2
	w32(0x00350513) // 0x100a: addi a0, a0, 3
	w16(0x8082)     // 0x100e: c.jr ra (ret)
	w32(0xfe010113) // 0x1010: addi sp, sp, -32
	w32(0x00550513) // 0x1014: addi a0, a0, 5
	w32(0x00008067) // 0x1018: ret

	code := buf.Bytes()
	reader, err := core.NewByteReader("rv64", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	hints := core.BoundaryHints{
		ByteOrder: core.LittleEndian,
		ExecSections: []core.Region{{
			Address: 0x1000,
			Offset:  0,
			Size:    uint64(len(code)),
		}},
	}
	res, err := Parser{}.DiscoverBoundaries(reader, hints, &core.Image{})
	if err != nil {
		t.Fatalf("DiscoverBoundaries failed: %v", err)
	}
	if len(res.Functions) != 2 {
		t.Fatalf("expected exactly 2 functions (c.addi16sp + addi sp,-32), got %d: %+v", len(res.Functions), res.Functions)
	}
	if res.Functions[0].Address != 0x1000 || res.Functions[1].Address != 0x1010 {
		t.Fatalf("unexpected boundaries: %+v", res.Functions)
	}
}
