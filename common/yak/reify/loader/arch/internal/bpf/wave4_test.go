package bpf

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWave4BPFRelocatedLDDWAndCall(t *testing.T) {
	var code bytes.Buffer
	// 0x1000: lddw r1, 0x1234 (overridden by reloc to 0x4000)
	lddw := make([]byte, 16)
	lddw[0] = 0x18
	lddw[1] = 0x01
	binary.LittleEndian.PutUint32(lddw[4:8], 0x1234)
	code.Write(lddw)
	// 0x1010: call -1 (overridden by reloc to 0x2000)
	call := make([]byte, 8)
	call[0] = 0x85
	binary.LittleEndian.PutUint32(call[4:8], 0xffffffff)
	code.Write(call)
	// 0x1018: exit
	exit := make([]byte, 8)
	exit[0] = 0x95
	code.Write(exit)

	reader, err := core.NewByteReader("bpf_w4", bytes.NewReader(code.Bytes()), int64(code.Len()))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Parse(context.Background(), DialectEBPF, core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchBPF, Bits: 64, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  reader,
		Relocations: []core.Relocation{
			{Address: 0x1000, Type: "R_BPF_64_64", Value: 0x4000, HasValue: true},
			{Address: 0x1010, Type: "R_BPF_64_32", Value: 0x2000, HasValue: true},
		},
	})
	if err != nil {
		t.Fatalf("ebpf Parse failed: %v", err)
	}
	var sawLDDWReloc, sawCallReloc bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address == 0x1000 && ins.Kind == core.OpConstant && len(ins.Operands) > 0 &&
				len(ins.Operands[0].Literal) == 8 && binary.LittleEndian.Uint64(ins.Operands[0].Literal) == 0x4000 {
				sawLDDWReloc = true
			}
			if ins.Address == 0x1010 && ins.Kind == core.OpCall && len(ins.Operands) > 0 &&
				len(ins.Operands[0].Literal) == 8 && binary.LittleEndian.Uint64(ins.Operands[0].Literal) == 0x2000 {
				sawCallReloc = true
			}
		}
	}
	if !sawLDDWReloc || !sawCallReloc {
		t.Fatalf("missing relocated BPF ops: lddw=%v call=%v", sawLDDWReloc, sawCallReloc)
	}
}
