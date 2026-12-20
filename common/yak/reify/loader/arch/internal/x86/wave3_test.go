package x86

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWave3SSEPackedF64BitwiseAndWin64AlignPop(t *testing.T) {
	if p := Profile32(); p.Canary.Kind != core.CanarySegment || p.Canary.Register != "gs" || p.Canary.Offset != 0x14 {
		t.Fatalf("unexpected Profile32 canary: %+v", p.Canary)
	}
	// push rax; cvtdq2pd xmm0, xmm1; addpd xmm0, xmm1; mulpd xmm0, xmm1;
	// unpckhpd xmm0, xmm1; andpd xmm0, xmm1; orpd xmm0, xmm1; pop rax; ret
	code := []byte{
		0x50,
		0xf3, 0x0f, 0xe6, 0xc1,
		0x66, 0x0f, 0x58, 0xc1,
		0x66, 0x0f, 0x59, 0xc1,
		0x66, 0x0f, 0x15, 0xc1,
		0x66, 0x0f, 0x54, 0xc1,
		0x66, 0x0f, 0x56, 0xc1,
		0x58,
		0xc3,
	}
	r, err := core.NewByteReader("x86_w3", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x140001000,
		Reader:  r,
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	var sawCvt, sawAdd, sawMul, sawUnpck, sawAnd, sawOr bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address == 0x140001019 && ins.Kind == core.OpWriteRegister && len(ins.Operands) > 0 && ins.Operands[0].Name == "rax" {
				t.Fatal("aligned epilogue `pop rax; ret` must not overwrite rax")
			}
			if ins.Kind == core.OpAnd && ins.Address == 0x140001011 {
				sawAnd = true
			}
			if ins.Kind == core.OpOr && ins.Address == 0x140001015 {
				sawOr = true
			}
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 {
				switch ins.Operands[0].Name {
				case "vec.cvtdq2pd":
					sawCvt = true
				case "vec.add.f64":
					sawAdd = true
				case "vec.mul.f64":
					sawMul = true
				case "vec.punpckh.i64":
					sawUnpck = true
				}
			}
		}
	}
	if !sawCvt || !sawAdd || !sawMul || !sawUnpck || !sawAnd || !sawOr {
		t.Fatalf("missing x86 Wave 3 SSE ops: cvt=%v add=%v mul=%v unpck=%v and=%v or=%v",
			sawCvt, sawAdd, sawMul, sawUnpck, sawAnd, sawOr)
	}
}
