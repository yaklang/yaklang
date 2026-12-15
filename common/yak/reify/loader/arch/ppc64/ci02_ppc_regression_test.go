package ppc64

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestCI02PPC64RotateBctrBdnzAndRecordBitFixes(t *testing.T) {
	// PPC64LE instructions (encoded as 32-bit words, written little-endian):
	//   rotlwi r3, r3, 16 (rlwinm r3, r3, 16, 0, 31): 0x5463803e
	//   andi.  r4, r3, 1:                             0x70640001
	//   mulhwu r5, r3, r4:                            0x7ca32016
	//   mtctr  r6:                                    0x7cc903a6
	//   bdnz   -4 (0x10010 -> 0x1000c):               0x4200fffc
	//   bctr:                                         0x4e800420
	words := []uint32{0x5463803e, 0x70640001, 0x7ca32016, 0x7cc903a6, 0x4200fffc, 0x4e800420}
	code := make([]byte, 0, len(words)*4)
	for _, w := range words {
		code = binary.LittleEndian.AppendUint32(code, w)
	}
	reader, err := core.NewByteReader("ppc64le", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchPPC64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x10000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	sawCR0Write, sawCTRWrite, sawBdnzBranch, sawCTRJump, sawMul := false, false, false, false, false
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 {
				name := ins.Operands[0].Name
				if name == "ppc.rlwinm" || name == "ppc.mulhwu" || name == "ppc.mtctr" {
					t.Fatalf("must not emit opaque intrinsic %s", name)
				}
			}
			if ins.Kind == core.OpWriteRegister && len(ins.Operands) > 0 {
				if ins.Operands[0].Name == "cr0" {
					sawCR0Write = true
				}
				if ins.Operands[0].Name == "ctr" {
					sawCTRWrite = true
				}
			}
			if ins.Kind == core.OpBranch {
				sawBdnzBranch = true
			}
			if ins.Kind == core.OpJump && len(ins.Operands) == 1 && ins.Operands[0].Kind == core.OperandValue {
				sawCTRJump = true
			}
			if ins.Kind == core.OpMul {
				sawMul = true
			}
		}
	}
	if !sawCR0Write || !sawCTRWrite || !sawBdnzBranch || !sawCTRJump || !sawMul {
		t.Fatalf("missing lowered PPC64 semantics: cr0=%v ctr=%v bdnz=%v bctr_val=%v mulhwu=%v",
			sawCR0Write, sawCTRWrite, sawBdnzBranch, sawCTRJump, sawMul)
	}
}
