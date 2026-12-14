package x86

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestRIPRelativeMOVAPS128BitStoreKeepsVec128(t *testing.T) {
	// 0x1000: movaps xmm0, [rip+0x100] (0f 28 05 00 01 00 00)
	// 0x1007: movups [rsp+0x10], xmm0  (0f 11 44 24 10)
	// 0x100c: ret                      (c3)
	code := []byte{
		0x0f, 0x28, 0x05, 0x00, 0x01, 0x00, 0x00,
		0x0f, 0x11, 0x44, 0x24, 0x10,
		0xc3,
	}
	reader, err := core.NewByteReader("movaps128", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if parsed.IR == nil || len(parsed.IR.Functions) == 0 {
		t.Fatal("expected lifted function")
	}
	hasVecLoad := false
	hasVecStore := false
	for _, blk := range parsed.IR.Functions[0].Blocks {
		for _, inst := range blk.Instructions {
			if inst.Kind == core.OpIntrinsic && len(inst.Operands) > 0 {
				if inst.Operands[0].Name == "vec.load128" {
					hasVecLoad = true
				}
				if inst.Operands[0].Name == "vec.store128" {
					hasVecStore = true
				}
			}
		}
	}
	if !hasVecLoad || !hasVecStore {
		t.Fatalf("expected 128-bit vec.load and vec.store for RIP-relative MOVAPS->MOVUPS copy, got vecLoad=%v vecStore=%v", hasVecLoad, hasVecStore)
	}
}
