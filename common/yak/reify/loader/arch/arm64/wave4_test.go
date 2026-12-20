package arm64

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWave4ARM64COFFRelocsOnADRPAndADD(t *testing.T) {
	words := []uint32{
		0x90000000, // 0x1000: adrp x0, #0
		0x91000000, // 0x1004: add x0, x0, #0
		0xd65f03c0, // 0x1008: ret
	}
	buf := make([]byte, len(words)*4)
	for i, w := range words {
		binary.LittleEndian.PutUint32(buf[i*4:], w)
	}
	reader, err := core.NewByteReader("arm64_w4", bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchARM64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  reader,
		Relocations: []core.Relocation{
			{Address: 0x1000, Type: "COFF_4", Value: 0x140005123, HasValue: true},
			{Address: 0x1004, Type: "COFF_6", Value: 0x140005123, HasValue: true},
		},
	})
	if err != nil {
		t.Fatalf("arm64 Parse failed: %v", err)
	}
	var sawPage, sawOff bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpConstant && len(ins.Operands) > 0 && len(ins.Operands[0].Literal) == 8 {
				val := binary.LittleEndian.Uint64(ins.Operands[0].Literal)
				if ins.Address == 0x1000 && val == 0x140005000 {
					sawPage = true
				}
				if ins.Address == 0x1004 && val == 0x123 {
					sawOff = true
				}
			}
		}
	}
	if !sawPage || !sawOff {
		t.Fatalf("expected COFF_4 page=0x140005000 and COFF_6 off=0x123, got page=%v off=%v", sawPage, sawOff)
	}
}
