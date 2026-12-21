package tms320c6x

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func encodeWords(order binary.ByteOrder, words ...uint32) []byte {
	var buf bytes.Buffer
	for _, w := range words {
		_ = binary.Write(&buf, order, w)
	}
	return buf.Bytes()
}

func TestC6xExtendedUnitsAndParallelPacket(t *testing.T) {
	// Words encoded per decodeWord bit layout:
	//   add.D1:   op5=0x00, [11:7]=0x10, dst=A4, src2=A5, src1=A6, p=1
	//   cmpeq.L1X: op5=0x06, [10:5]=0x2a, xbit=1, dst=A7, src2=B4, src1=A5, p=0
	//   ldbu:     op5=0x00, [11:7]=0x00 (baseSide=0), base=A4, reg=A8, off=3, p=0
	//   lddw:     op5=0x01, baseSide=0, base=A4, reg=A10, off=2, p=0
	//   ldndw:    op5=0x02, baseSide=0, base=A4, reg=A12, off=1, p=0
	//   ret:      B B3 ([12:2]=0x0d8, side=1, src2=3)
	addD1 := uint32(4<<23) | uint32(5<<18) | uint32(6<<13) | uint32(0x10<<7) | uint32(0x00<<2) | 1
	cmpeqL1X := uint32(7<<23) | uint32(4<<18) | uint32(5<<13) | uint32(1<<12) | uint32(0x2a<<5) | uint32(0x06<<2)
	ldbu := uint32(8<<23) | uint32(4<<18) | uint32(3<<13) | uint32(0x00<<2)
	lddw := uint32(10<<23) | uint32(4<<18) | uint32(2<<13) | uint32(0x01<<2)
	ldndw := uint32(12<<23) | uint32(4<<18) | uint32(1<<13) | uint32(0x02<<2)
	retB3 := uint32(3<<18) | uint32(0x0d8<<2) | (1 << 1)

	raw := encodeWords(binary.LittleEndian, addD1, cmpeqL1X, ldbu, lddw, ldndw, retB3)
	rd, err := core.NewByteReader("c6x-le", bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:       core.Target{Architecture: core.ArchTMS320C6x, Bits: 32, ByteOrder: core.LittleEndian},
		Address:      0x1000,
		Reader:       rd,
		WithAssembly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "c6x-unsupported-opcode" || d.Code == "c6x-decode-error" || d.Code == "c6x-packet-unterminated" {
			t.Fatalf("unexpected diagnostic: %+v", d)
		}
	}
	for _, want := range []string{"ADD.D1", " || ", "CMPEQ.L1X", "LDBU", "LDDW", "LDNDW", "B B3"} {
		if !strings.Contains(res.Assembly, want) {
			t.Errorf("missing %q in assembly:\n%s", want, res.Assembly)
		}
	}
	if res.IR == nil || len(res.IR.Functions) != 1 {
		t.Fatalf("expected 1 function in LowIR, got %+v", res.IR)
	}
}

func TestC6xBigEndianParseAndDisassemble(t *testing.T) {
	// MVK 42, A4; B B3 (Big-Endian)
	mvk := uint32(4<<23) | uint32(42<<7) | uint32(0x0a<<2)
	retB3 := uint32(3<<18) | uint32(0x0d8<<2) | (1 << 1)
	raw := encodeWords(binary.BigEndian, mvk, retB3)
	rd, err := core.NewByteReader("c6x-be", bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	target := core.Target{Architecture: core.ArchTMS320C6x, Bits: 32, ByteOrder: core.BigEndian}
	dis, err := (Parser{}).Disassemble(context.Background(), core.ParseRequest{
		Target:  target,
		Address: 0x2000,
		Reader:  rd,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dis.Text, "MVK 42, A4") || !strings.Contains(dis.Text, "B B3") {
		t.Fatalf("unexpected big-endian disassembly:\n%s", dis.Text)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  target,
		Address: 0x2000,
		Reader:  rd,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "c6x-unsupported-opcode" || d.Code == "c6x-decode-error" {
			t.Fatalf("unexpected diagnostic: %+v", d)
		}
	}
}
