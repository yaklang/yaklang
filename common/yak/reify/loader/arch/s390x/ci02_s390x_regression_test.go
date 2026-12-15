package s390x

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestCI02S390XIntegerExtRotateLoopAndTmllFixes(t *testing.T) {
	// Big-endian s390x machine instructions:
	//   b9 16 00 22          : llgfr %r2, %r2       (must NOT be classified as float!)
	//   e3 30 10 00 00 14    : lgf   %r3, 0(%r1)    (32-bit signed load, NOT 64-bit!)
	//   eb 23 00 10 00 1d    : rll   %r2, %r3, 16   (32-bit rotate left!)
	//   a7 21 00 01          : tmll  %r2, 1         (flags.tst, NOT opaque!)
	//   c0 41 12 34 56 78    : lgfi  %r4, 0x12345678 (constant load, NOT OpOr!)
	//   a7 56 ff fa          : brct  %r5, -12       (decrement + conditional branch!)
	//   07 fe                : br    %r14
	code := []byte{
		0xb9, 0x16, 0x00, 0x22,
		0xe3, 0x30, 0x10, 0x00, 0x00, 0x14,
		0xeb, 0x23, 0x00, 0x10, 0x00, 0x1d,
		0xa7, 0x21, 0x00, 0x01,
		0xc0, 0x41, 0x12, 0x34, 0x56, 0x78,
		0xa7, 0x56, 0xff, 0xfa,
		0x07, 0xfe,
	}
	reader, err := core.NewByteReader("s390x", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchS390X, Bits: 64, ByteOrder: core.BigEndian},
		Address: 0x1000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	sawLlgfrZext, sawLgfLoad32, sawRllOr, sawTmllTst, sawBrctBranch := false, false, false, false, false
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 {
				name := ins.Operands[0].Name
				if name == "s390x.llgfr" || name == "s390x.rll" || name == "s390x.tmll" || name == "s390x.brct" {
					t.Fatalf("must not emit opaque intrinsic %s", name)
				}
				if name == "flags.tst" {
					sawTmllTst = true
				}
			}
			if ins.Address == 0x1000 && ins.Kind == core.OpZeroExtend {
				sawLlgfrZext = true
			}
			if ins.Address == 0x1004 && ins.Kind == core.OpLoad && len(ins.Results) == 1 && ins.Results[0].Type.Bits == 32 {
				sawLgfLoad32 = true
			}
			if ins.Address == 0x100a && ins.Kind == core.OpOr {
				sawRllOr = true
			}
			if ins.Address == 0x1014 && ins.Kind == core.OpOr {
				t.Fatal("lgfi must load constant directly, not OpOr with previous register value")
			}
			if ins.Address == 0x101a && ins.Kind == core.OpBranch {
				sawBrctBranch = true
			}
		}
	}
	if !sawLlgfrZext || !sawLgfLoad32 || !sawRllOr || !sawTmllTst || !sawBrctBranch {
		t.Fatalf("missing lowered s390x semantics: llgfr=%v lgf32=%v rll=%v tmll=%v brct=%v",
			sawLlgfrZext, sawLgfLoad32, sawRllOr, sawTmllTst, sawBrctBranch)
	}
}
