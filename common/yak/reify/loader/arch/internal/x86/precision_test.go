package x86

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestScalarSqrtsdAndPrecisionLifts(t *testing.T) {
	prof := Profile64()
	target := core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian}

	parse := func(code []byte) (*core.ParseResult, *core.Disassembly) {
		t.Helper()
		rd1, _ := core.NewByteReader("t", bytes.NewReader(code), int64(len(code)))
		rd1, _ = rd1.WithOrder(core.LittleEndian)
		res, err := Parse(context.Background(), prof, core.ParseRequest{Target: target, Address: 0x1000, Reader: rd1})
		if err != nil {
			t.Fatalf("parse(%x): %v", code, err)
		}
		rd2, _ := core.NewByteReader("t", bytes.NewReader(code), int64(len(code)))
		rd2, _ = rd2.WithOrder(core.LittleEndian)
		dis, err := disassemble(context.Background(), prof, core.ParseRequest{Target: target, Address: 0x1000, Reader: rd2, WithAssembly: true})
		if err != nil {
			t.Fatalf("disassemble(%x): %v", code, err)
		}
		return res, dis
	}

	// sqrtsd xmm0, xmm0; ret
	res, _ := parse([]byte{0xf2, 0x0f, 0x51, 0xc0, 0xc3})
	sawSqrt := false
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Name == "fp.sqrt" {
				sawSqrt = true
			}
		}
	}
	if !sawSqrt {
		t.Fatal("sqrtsd did not emit fp.sqrt intrinsic")
	}

	// cmpsd xmm0, xmm1, 0; ret -> mnemonic must be cmpsd, not cmpsd_xmm
	_, dis := parse([]byte{0xf2, 0x0f, 0xc2, 0xc1, 0x00, 0xc3})
	if strings.Contains(dis.Lines[0].Text, "cmpsd_xmm") || !strings.Contains(dis.Lines[0].Text, "cmpsd ") {
		t.Fatalf("unexpected cmpsd disasm: %q", dis.Lines[0].Text)
	}

	// pop fs; pop gs; movbe dword [rdi], esp; crc32 eax, ebx; ret
	for _, tc := range []struct {
		name string
		code []byte
	}{
		{"pop_fs_gs", []byte{0x0f, 0xa1, 0x0f, 0xa9, 0xc3}},
		{"movbe", []byte{0x0f, 0x38, 0xf1, 0x27, 0xc3}},
		{"crc32", []byte{0xf2, 0x0f, 0x38, 0xf1, 0xc3, 0xc3}},
	} {
		r, _ := parse(tc.code)
		for _, d := range r.Diagnostics {
			if d.Code == "unsupported-instruction" {
				t.Fatalf("%s emitted unsupported-instruction: %+v", tc.name, d)
			}
		}
	}
}
