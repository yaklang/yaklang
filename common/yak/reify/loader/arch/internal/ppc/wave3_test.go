package ppc

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWave3PPC64CanaryCarryMcrfIselAndVSX(t *testing.T) {
	prof := Profile64()
	if prof.Canary.Kind != core.CanaryTLS || prof.Canary.Register != "r13" || prof.Canary.Offset != 0x7010 {
		t.Fatalf("unexpected PPC64 canary model: %+v", prof.Canary)
	}
	words := []uint32{
		0xe92d8ff0, // ld r9, -0x7010(r13)
		0x7c830e70, // srawi r3, r4, 1
		0x7c630194, // addze r3, r3
		0x4c040000, // mcrf cr0, cr1
		0x7c64291e, // isel r3, r4, r5, 4
		0x7c032698, // lxvd2x vs0, r3, r4
		0x7c032798, // stxvd2x vs0, r3, r4
		0x4e800020, // blr
	}
	buf := make([]byte, len(words)*4)
	for i, w := range words {
		binary.BigEndian.PutUint32(buf[i*4:], w)
	}
	reader, err := core.NewByteReader("ppc64", bytes.NewReader(buf), int64(len(buf)))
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
	var sawTLS, sawXERCAWrite, sawXERCARead, sawVSXLo, sawCR1 bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Name == core.TLSBaseIntrinsic {
				sawTLS = true
			}
			if ins.Kind == core.OpWriteRegister && len(ins.Operands) > 0 {
				if ins.Operands[0].Name == "xer_ca" {
					sawXERCAWrite = true
				}
				if ins.Operands[0].Name == "vs0_lo" {
					sawVSXLo = true
				}
			}
			if ins.Kind == core.OpReadRegister && len(ins.Operands) > 0 {
				if ins.Operands[0].Name == "xer_ca" {
					sawXERCARead = true
				}
				if ins.Operands[0].Name == "cr1" {
					sawCR1 = true
				}
			}
		}
	}
	if !sawTLS || !sawXERCAWrite || !sawXERCARead || !sawVSXLo || !sawCR1 {
		t.Fatalf("missing PPC64 Wave 3 semantics: tls=%v xerW=%v xerR=%v vsx=%v cr1=%v",
			sawTLS, sawXERCAWrite, sawXERCARead, sawVSXLo, sawCR1)
	}
}
