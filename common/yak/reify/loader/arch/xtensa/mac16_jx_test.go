package xtensa

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestXtensaMAC16AndIndirectJump(t *testing.T) {
	p := Parser{}
	target := core.Target{OS: core.OSLinux, Architecture: core.ArchXtensa, Bits: 32, ByteOrder: core.LittleEndian}
	for _, tc := range []struct {
		name string
		code []byte
		want string
	}{
		{"mul_ad_ll", []byte{0x04, 0x01, 0x34}, "mul.ad.ll"},
		{"mul_aa_ll", []byte{0x14, 0x02, 0x74}, "mul.aa.ll"},
		{"mula_da_ll_ldinc", []byte{0x14, 0x00, 0x48}, "mula.da.ll.ldinc"},
		{"mula_da_ll_lddec", []byte{0x14, 0x00, 0x58}, "mula.da.ll.lddec"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rd, err := core.NewByteReader("xtensa", bytes.NewReader(tc.code), int64(len(tc.code)))
			if err != nil {
				t.Fatal(err)
			}
			rd, _ = rd.WithOrder(core.LittleEndian)
			res, err := p.Parse(context.Background(), core.ParseRequest{Target: target, Address: 0x1000, Reader: rd, WithAssembly: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range res.Diagnostics {
				if d.Code == "xtensa-unsupported-opcode" || d.Code == "xtensa-decode-error" {
					t.Fatalf("unexpected diagnostic: %+v", d)
				}
			}
			if !strings.Contains(strings.ToLower(res.Assembly), tc.want) {
				t.Fatalf("got %q, want %q", res.Assembly, tc.want)
			}
		})
	}
	// jx a2 must emit an indirect jump, not OpTrap.
	rd, _ := core.NewByteReader("xtensa_jx", bytes.NewReader([]byte{0xa0, 0x02, 0x00}), 3)
	rd, _ = rd.WithOrder(core.LittleEndian)
	res, err := p.Parse(context.Background(), core.ParseRequest{Target: target, Address: 0x1000, Reader: rd})
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range res.IR.Functions {
		for _, blk := range fn.Blocks {
			for _, ins := range blk.Instructions {
				if ins.Kind == core.OpTrap {
					t.Fatalf("unexpected trap for jx a2: %+v", ins)
				}
			}
		}
	}
}
