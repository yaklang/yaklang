package riscv64

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestCI02RISCV64RemAndStoreWidthFixes(t *testing.T) {
	// 0x02b5753b = remuw a0, a0, a1 (funct7=0x01, rs2=11, rs1=10, funct3=7, rd=10, op=0x3b)
	// 0x02b57533 = remu  a0, a0, a1 (funct7=0x01, rs2=11, rs1=10, funct3=7, rd=10, op=0x33)
	// 0x00a5a023 = sw    a0, 0(a1)
	// 0x00008067 = ret
	words := []uint32{0x02b5753b, 0x02b57533, 0x00a5a023, 0x00008067}
	code := make([]byte, 0, len(words)*4)
	for _, w := range words {
		code = binary.LittleEndian.AppendUint32(code, w)
	}
	reader, err := core.NewByteReader("rv64", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchRISCV64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x10000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	udivCount, subCount, truncStore := 0, 0, false
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && (ins.Operands[0].Name == "riscv.remuw" || ins.Operands[0].Name == "riscv.remu") {
				t.Fatalf("remu/remuw must not emit opaque intrinsic %s", ins.Operands[0].Name)
			}
			if ins.Kind == core.OpUDiv {
				udivCount++
			}
			if ins.Kind == core.OpSub {
				subCount++
			}
			if ins.Kind == core.OpStore && len(ins.Operands) == 2 && ins.Operands[1].Type.Bits == 32 {
				truncStore = true
			}
		}
	}
	if udivCount < 2 || subCount < 2 {
		t.Fatalf("expected lowered remuw+remu via udiv+mul+sub, got udiv=%d sub=%d", udivCount, subCount)
	}
	if !truncStore {
		t.Fatal("expected sw on riscv64 to store a 32-bit truncated value")
	}
}
