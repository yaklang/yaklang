package ppc64

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWS3ELFv1OPDDescriptorsAndStrictScanGap(t *testing.T) {
	// Two big-endian PPC64 functions:
	//   0x10000: stdu r1, -32(r1); mr r3, r3; blr
	//   0x1000c: nop; stdu r1, -48(r1); addi r3, r3, 1; blr
	words := []uint32{
		0xf821ffe1, // stdu r1, -32(r1)
		0x7c631b78, // mr r3, r3
		0x4e800020, // blr
		0x60000000, // nop
		0xf821ffd1, // stdu r1, -48(r1)
		0x38630001, // addi r3, r3, 1
		0x38630002, // addi r3, r3, 2
		0x38630003, // addi r3, r3, 3
		0x4e800020, // blr
	}
	code := make([]byte, len(words)*4)
	for i, w := range words {
		binary.BigEndian.PutUint32(code[i*4:], w)
	}
	reader, err := core.NewByteReader("ppc64-be", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	opdEntry := uint64(0x20000)
	hints := core.BoundaryHints{
		ByteOrder: core.BigEndian,
		ExecSections: []core.Region{{
			Address: 0x10000,
			Offset:  0,
			Size:    uint64(len(code)),
		}},
		OpdDescriptors: map[uint64]uint64{
			opdEntry: 0x10000, // points into .text
			0x20008:  0x30000, // TOC pointer (not executable -> ignored)
		},
	}
	image := &core.Image{Entry: &opdEntry}
	res, err := Parser{}.DiscoverBoundaries(reader, hints, image)
	if err != nil {
		t.Fatalf("DiscoverBoundaries failed: %v", err)
	}
	if len(res.Functions) != 2 {
		t.Fatalf("expected 2 functions (OPD entry + prologue scan, no mid-body spam), got %d: %+v", len(res.Functions), res.Functions)
	}
	if res.Functions[0].Address != 0x10000 || res.Functions[1].Address != 0x10010 {
		t.Fatalf("unexpected function addresses: %+v", res.Functions)
	}
}
