package riscv64

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestRISCVZicsrLift(t *testing.T) {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0x30059573)) // csrrw a0, mstatus, a1
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0x3000d073)) // csrrwi zero, mstatus, 1
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0x00008067)) // ret
	rd, err := core.NewByteReader("rv-csr", bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{Architecture: core.ArchRISCV64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  rd,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "unsupported-instruction" {
			t.Fatalf("unexpected unsupported diagnostic: %+v", d)
		}
	}
	var sawRW, sawRWI bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 {
				if ins.Operands[0].Name == "riscv.csrrw" {
					sawRW = true
				}
				if ins.Operands[0].Name == "riscv.csrrwi" {
					sawRWI = true
				}
			}
		}
	}
	if !sawRW || !sawRWI {
		t.Fatalf("missing CSR intrinsics: csrrw=%v csrrwi=%v", sawRW, sawRWI)
	}
}
