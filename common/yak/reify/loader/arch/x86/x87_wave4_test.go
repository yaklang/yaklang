package x86

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/csource"
)

func TestWave4EX87SemanticLiftingAndCdeclDouble(t *testing.T) {
	// 32-bit x86 helper:
	//   push ebp; mov ebp, esp
	//   fld qword [ebp+0x8]
	//   fld qword [ebp+0x10]
	//   faddp st1, st0
	//   fldz
	//   fucomip st0, st1
	//   fld1
	//   fcmovnbe st0, st1
	//   fstp st1, st0
	//   pop ebp; ret
	code := []byte{
		0x55, 0x89, 0xe5,
		0xdd, 0x45, 0x08,
		0xdd, 0x45, 0x10,
		0xde, 0xc1,
		0xd9, 0xee,
		0xdf, 0xe9,
		0xd9, 0xe8,
		0xdb, 0xd1,
		0xdd, 0xd9,
		0x5d, 0xc3,
	}
	r, err := core.NewByteReader("x87_test", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSWindows, Architecture: core.Arch386, Bits: 32, ByteOrder: core.LittleEndian},
		Address: 0x401080,
		Reader:  r,
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	var sawFAdd, sawWriteST0, sawOpaqueX87 bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpAdd && len(ins.Results) > 0 && ins.Results[0].Type.Kind == core.TypeFloat {
				sawFAdd = true
			}
			if ins.Kind == core.OpWriteRegister && len(ins.Operands) > 0 && ins.Operands[0].Name == "st0" {
				sawWriteST0 = true
			}
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 {
				n := ins.Operands[0].Name
				if n == "x86.fld" || n == "x86.faddp" || n == "x86.fstp" || n == "x86.fucomip" || n == "x86.fcmovnbe" {
					sawOpaqueX87 = true
				}
			}
		}
	}
	if !sawFAdd || !sawWriteST0 || sawOpaqueX87 {
		t.Fatalf("x87 lifting unexpected: fadd=%v writeST0=%v opaque=%v", sawFAdd, sawWriteST0, sawOpaqueX87)
	}

	ssaRes, err := lowir2ssa.Convert(context.Background(), res.IR, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("lowir2ssa.Convert failed: %v", err)
	}
	art := &core.Artifact{Target: core.Target{OS: core.OSWindows, Architecture: core.Arch386, Bits: 32, ByteOrder: core.LittleEndian}}
	out, err := csource.RenderSSAWithOptions(context.Background(), ssaRes.Program, art, ssaRes.Machine, csource.RenderOptions{})
	if err != nil {
		t.Fatalf("RenderSSAWithOptions failed: %v", err)
	}
	if !bytes.Contains([]byte(out.Text), []byte("double")) {
		t.Fatalf("expected double signature/ops in rendered C, got:\n%s", out.Text)
	}
}
