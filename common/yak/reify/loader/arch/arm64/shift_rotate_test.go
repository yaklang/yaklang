package arm64

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestARM64ShiftedEORRotateAndLSR(t *testing.T) {
	// 0x4ac86548: eor w8, w10, w8, ror #25
	// 0x4a483508: eor w8, w8, w8, lsr #13
	// 0xd65f03c0: ret
	code := []byte{
		0x48, 0x65, 0xc8, 0x4a,
		0x08, 0x35, 0x48, 0x4a,
		0xc0, 0x03, 0x5f, 0xd6,
	}
	reader, err := core.NewByteReader("arm64_eor_shift", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchARM64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("arm64.Parse failed: %v", err)
	}
	for _, diag := range parsed.Diagnostics {
		if diag.Code == "unsupported-instruction" {
			t.Fatalf("unexpected unsupported diagnostic: %+v", diag)
		}
	}
	sawROR := false
	sawLShr := false
	sawShl := false
	for _, fn := range parsed.IR.Functions {
		for _, blk := range fn.Blocks {
			for _, ins := range blk.Instructions {
				if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Name == "arm64.ror" {
					sawROR = true
					if len(ins.Results) != 1 || ins.Results[0].Type.Bits != 32 {
						t.Fatalf("expected 32-bit arm64.ror result, got %+v", ins.Results)
					}
				}
				if ins.Kind == core.OpLShr {
					sawLShr = true
				}
				if ins.Kind == core.OpShl {
					sawShl = true
				}
			}
		}
	}
	if !sawROR {
		t.Fatal("expected arm64.ror intrinsic for shifted EOR ... ror #25")
	}
	if !sawLShr {
		t.Fatal("expected OpLShr for shifted EOR ... lsr #13")
	}
	if sawShl {
		t.Fatal("unexpected spurious OpShl emitted for ROR/LSR shifted register operand")
	}
}
