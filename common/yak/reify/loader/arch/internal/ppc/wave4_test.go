package ppc

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWave4PPC64CanaryAndBLPCIdiom(t *testing.T) {
	prof := Profile64()
	if prof.Canary.Kind != core.CanaryTLS || prof.Canary.Register != "r13" || prof.Canary.Offset != 0x7010 {
		t.Fatalf("unexpected PPC64 canary model: %+v", prof.Canary)
	}
	words := []uint32{
		0x48000005, // 0x10000: bl +4 (PC-idiom to 0x10004)
		0x7c6802a6, // 0x10004: mflr r3
		0x4e800020, // 0x10008: blr
	}
	buf := make([]byte, len(words)*4)
	for i, w := range words {
		binary.BigEndian.PutUint32(buf[i*4:], w)
	}
	reader, err := core.NewByteReader("ppc64_w4", bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Parse(context.Background(), prof, core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchPPC64, Bits: 64, ByteOrder: core.BigEndian},
		Address: 0x10000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("ppc64 Parse failed: %v", err)
	}
	if res.IR.Canary != prof.Canary {
		t.Fatalf("LowIR.Canary = %+v, want %+v", res.IR.Canary, prof.Canary)
	}
	var sawLRWrite, sawConstNext, sawCall bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpCall {
				sawCall = true
			}
			if ins.Kind == core.OpConstant && ins.Address == 0x10000 && len(ins.Operands) > 0 &&
				len(ins.Operands[0].Literal) == 8 && binary.LittleEndian.Uint64(ins.Operands[0].Literal) == 0x10004 {
				sawConstNext = true
			}
			if ins.Kind == core.OpWriteRegister && ins.Address == 0x10000 && len(ins.Operands) > 0 && ins.Operands[0].Name == "lr" {
				sawLRWrite = true
			}
		}
	}
	if sawCall {
		t.Fatal("expected bl PC+4 followed by mflr to be lifted as PC idiom, not OpCall")
	}
	if !sawLRWrite || !sawConstNext {
		t.Fatalf("expected lr write with 0x10004 constant, got lrWrite=%v constNext=%v", sawLRWrite, sawConstNext)
	}
}

func TestWave4CPPC64ExternalTailJump(t *testing.T) {
	// 0x10468: rldicl r3, r3, 0, 60
	// 0x1046c: b 0x103d8   (outside region -> must emit OpJump with constant target, NOT fallthrough)
	// 0x10470: .long 0
	words := []uint32{
		0x78630720,
		0x4bffff6c,
		0x00000000,
	}
	buf := make([]byte, len(words)*4)
	for i, w := range words {
		binary.BigEndian.PutUint32(buf[i*4:], w)
	}
	reader, err := core.NewByteReader("ppc64_tail", bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchPPC64, Bits: 64, ByteOrder: core.BigEndian},
		Address: 0x10468,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("ppc64 Parse failed: %v", err)
	}
	found := false
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address == 0x1046c && ins.Kind == core.OpJump {
				if len(ins.Targets) != 0 || len(ins.Operands) != 1 || ins.Operands[0].Kind != core.OperandConstant {
					t.Fatalf("expected external OpJump with constant target, got targets=%v ops=%+v", ins.Targets, ins.Operands)
				}
				if got := binary.LittleEndian.Uint64(ins.Operands[0].Literal); got != 0x103d8 {
					t.Fatalf("tail jump target = 0x%x, want 0x103d8", got)
				}
				found = true
			}
		}
	}
	if !found {
		t.Fatal("missing OpJump at 0x1046c")
	}
}
