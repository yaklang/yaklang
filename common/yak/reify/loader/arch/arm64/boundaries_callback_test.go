package arm64

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestDiscoverBoundariesRecoversADRCallback(t *testing.T) {
	// Code region starts at 0x10000:
	// 0x10000: main: adr x0, #0x40 (targets 0x10040); ret
	// 0x10040: leaf callback: sub x0, x0, x1; ret (no direct BL calls it!)
	code := make([]byte, 0x80)
	// main @ 0x10000:
	// ADR x0, +0x40 -> imm = 0x40: immlo=0, immhi = 0x40>>2 = 0x10 -> raw = 0x10000200
	binary.LittleEndian.PutUint32(code[0x00:], 0x10000200) // adr x0, #0x40
	binary.LittleEndian.PutUint32(code[0x04:], 0xd65f03c0) // ret
	// callback @ 0x10040 (uses neither STP nor SUB sp prologue):
	binary.LittleEndian.PutUint32(code[0x40:], 0xcb010000) // sub x0, x0, x1
	binary.LittleEndian.PutUint32(code[0x44:], 0xd65f03c0) // ret

	reader, err := core.NewByteReader("arm64-cb", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	entry := uint64(0x10000)
	image := &core.Image{Entry: &entry}
	hints := core.BoundaryHints{
		ExecSections: []core.Region{{Address: 0x10000, Offset: 0, Size: uint64(len(code))}},
	}
	res, err := (Parser{}).DiscoverBoundariesWithContext(context.Background(), reader, hints, image)
	if err != nil {
		t.Fatal(err)
	}
	foundMain, foundCB := false, false
	for _, fn := range res.Functions {
		if fn.Address == 0x10000 {
			foundMain = true
		}
		if fn.Address == 0x10040 {
			foundCB = true
		}
	}
	if !foundMain || !foundCB {
		t.Fatalf("missing boundaries: main=%v cb=%v in %+v", foundMain, foundCB, res.Functions)
	}
}
