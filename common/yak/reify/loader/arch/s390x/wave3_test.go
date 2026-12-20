package s390x

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWave3S390XCanaryAlghsikDsgfrLtrLocrRll(t *testing.T) {
	//   b2 4f 00 10          : ear %r1, %a0
	//   eb 11 00 20 00 0d    : sllg %r1, %r1, 32
	//   b2 4f 00 11          : ear %r1, %a1
	//   ec 11 00 01 00 db    : alghsik %r1, %r1, 1
	//   b9 1d 00 24          : dsgfr %r2, %r4
	//   12 34                : ltr %r3, %r4
	//   b9 f2 80 31          : locre %r3, %r1
	//   eb 02 30 00 00 1d    : rll %r0, %r2, 0(%r3)
	//   07 fe                : br %r14
	code := []byte{
		0xb2, 0x4f, 0x00, 0x10,
		0xeb, 0x11, 0x00, 0x20, 0x00, 0x0d,
		0xb2, 0x4f, 0x00, 0x11,
		0xec, 0x11, 0x00, 0x01, 0x00, 0xdb,
		0xb9, 0x1d, 0x00, 0x24,
		0x12, 0x34,
		0xb9, 0xf2, 0x80, 0x31,
		0xeb, 0x02, 0x30, 0x00, 0x00, 0x1d,
		0x07, 0xfe,
	}
	reader, err := core.NewByteReader("s390x_w3", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchS390X, Bits: 64, ByteOrder: core.BigEndian},
		Address: 0x2000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("s390x Parse failed: %v", err)
	}
	if res.IR.Canary.Kind != core.CanaryTLS || res.IR.Canary.Offset != 0x28 {
		t.Fatalf("unexpected s390x canary model: %+v", res.IR.Canary)
	}
	var sawTLS, sawAlghsikCC, sawSDiv, sawLtrCmp, sawSelect, sawRllOr bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 {
				switch ins.Operands[0].Name {
				case core.TLSBaseIntrinsic:
					sawTLS = true
				case "flags.cmpld":
					if ins.Address == 0x200e {
						sawAlghsikCC = true
					}
				case "flags.cmp":
					if ins.Address == 0x2018 {
						sawLtrCmp = true
					}
				}
			}
			if ins.Address == 0x2014 && ins.Kind == core.OpSDiv {
				sawSDiv = true
			}
			if ins.Address == 0x201a && ins.Kind == core.OpSelect {
				sawSelect = true
			}
			if ins.Address == 0x201e && ins.Kind == core.OpOr {
				sawRllOr = true
			}
		}
	}
	if !sawTLS || !sawAlghsikCC || !sawSDiv || !sawLtrCmp || !sawSelect || !sawRllOr {
		t.Fatalf("missing s390x Wave 3 semantics: tls=%v alghsik=%v dsgfr=%v ltr=%v locr=%v rll=%v",
			sawTLS, sawAlghsikCC, sawSDiv, sawLtrCmp, sawSelect, sawRllOr)
	}
}
