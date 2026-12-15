package mips64

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestCI02MIPS64RotrDivuMultuAndMovzFixes(t *testing.T) {
	// MIPS64r2 encodings:
	//   rotr  $v0, $a0, 16: op=0, rs=1, rt=4, rd=2, sa=16, funct=0x02 -> 0x00241402
	//   divu  $a0, $a1:     op=0, rs=4, rt=5, rd=0, sa=0,  funct=0x1b -> 0x0085001b
	//   mfhi  $v1:          op=0, rs=0, rt=0, rd=3, sa=0,  funct=0x10 -> 0x00001810
	//   multu $a0, $a1:     op=0, rs=4, rt=5, rd=0, sa=0,  funct=0x19 -> 0x00850019
	//   movz  $v0, $a1, $a2:op=0, rs=5, rt=6, rd=2, sa=0,  funct=0x0a -> 0x00a6100a
	//   jr    $ra; nop
	words := []uint32{0x00241402, 0x0085001b, 0x00001810, 0x00850019, 0x00a6100a, 0x03e00008, 0x00000000}
	code := make([]byte, 0, len(words)*4)
	for _, w := range words {
		code = binary.LittleEndian.AppendUint32(code, w)
	}
	reader, err := core.NewByteReader("mips64el", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:       core.Target{OS: core.OSLinux, Architecture: core.ArchMIPS64, Bits: 64, ByteOrder: core.LittleEndian},
		Address:      0x10000,
		Reader:       reader,
		WithAssembly: true,
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !strings.Contains(res.Assembly, "rotr") {
		t.Fatalf("0x00241402 must decode as rotr (not srl), got assembly:\n%s", res.Assembly)
	}
	sawOr, sawUDiv, sawSelect := false, false, false
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 {
				name := ins.Operands[0].Name
				if name == "mips.divu.hi" || name == "mips.multu.hi" || name == "mips.movz" {
					t.Fatalf("must not emit opaque intrinsic %s", name)
				}
			}
			if ins.Kind == core.OpOr {
				sawOr = true
			}
			if ins.Kind == core.OpUDiv {
				sawUDiv = true
			}
			if ins.Kind == core.OpSelect {
				sawSelect = true
			}
		}
	}
	if !sawOr || !sawUDiv || !sawSelect {
		t.Fatalf("missing lowered ops: or(rotr)=%v udiv(divu)=%v select(movz)=%v", sawOr, sawUDiv, sawSelect)
	}
}
