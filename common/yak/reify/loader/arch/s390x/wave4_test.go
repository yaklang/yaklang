package s390x

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWave4S390XLayMvcAgfLochi(t *testing.T) {
	//   41 20 30 10          : la    %r2, 16(%r3)
	//   e3 40 50 20 00 71    : lay   %r4, 32(%r5)
	//   d2 03 20 00 30 00    : mvc   0(4,%r2), 0(%r3)    (non-overlapping -> i32 load+store)
	//   d2 03 20 01 20 00    : mvc   1(4,%r2), 0(%r2)    (forward overlap -> 4x i8 load+store)
	//   e3 20 30 08 00 18    : agf   %r2, 8(%r3)         (32-bit sign-extended add)
	//   ec 22 00 05 00 42    : lochih %r2, 5             (M3=2)
	//   ec 38 00 07 00 46    : locghie %r3, 7            (M3=8)
	//   07 fe                : br    %r14
	code := []byte{
		0x41, 0x20, 0x30, 0x10,
		0xe3, 0x40, 0x50, 0x20, 0x00, 0x71,
		0xd2, 0x03, 0x20, 0x00, 0x30, 0x00,
		0xd2, 0x03, 0x20, 0x01, 0x20, 0x00,
		0xe3, 0x20, 0x30, 0x08, 0x00, 0x18,
		0xec, 0x22, 0x00, 0x05, 0x00, 0x42,
		0xec, 0x38, 0x00, 0x07, 0x00, 0x46,
		0x07, 0xfe,
	}
	reader, err := core.NewByteReader("s390x_w4", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchS390X, Bits: 64, ByteOrder: core.BigEndian},
		Address: 0x3000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("s390x Parse failed: %v", err)
	}
	var mvcNonOverlapI32, mvcOverlapI8, agfSext, laLoad, lochiSel, locghiSel int
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			switch ins.Address {
			case 0x3000, 0x3004:
				if ins.Kind == core.OpLoad {
					laLoad++
				}
			case 0x300a:
				if ins.Kind == core.OpLoad && len(ins.Results) > 0 && ins.Results[0].Type.Bits == 32 {
					mvcNonOverlapI32++
				}
			case 0x3010:
				if ins.Kind == core.OpLoad && len(ins.Results) > 0 && ins.Results[0].Type.Bits == 8 {
					mvcOverlapI8++
				}
			case 0x3016:
				if ins.Kind == core.OpSignExtend {
					agfSext++
				}
			case 0x301c:
				if ins.Kind == core.OpSelect {
					lochiSel++
				}
			case 0x3022:
				if ins.Kind == core.OpSelect {
					locghiSel++
				}
			}
		}
	}
	if laLoad != 0 {
		t.Fatalf("la/lay must not emit OpLoad, got %d", laLoad)
	}
	if mvcNonOverlapI32 != 1 {
		t.Fatalf("non-overlapping mvc(4) loads i32 count = %d, want 1", mvcNonOverlapI32)
	}
	if mvcOverlapI8 != 4 {
		t.Fatalf("overlapping mvc(4) loads i8 count = %d, want 4", mvcOverlapI8)
	}
	if agfSext != 1 {
		t.Fatalf("agf sign-extend count = %d, want 1", agfSext)
	}
	if lochiSel != 1 || locghiSel != 1 {
		t.Fatalf("expected lochi/locghi selects, got lochi=%d locghi=%d", lochiSel, locghiSel)
	}
}

func TestWave4CS390XRisblgAndAlhsik(t *testing.T) {
	//   ec 32 1d 9f 00 51    : risblg %r3, %r2, 29, 159, 0
	//   ec 22 00 01 00 da    : alhsik %r2, %r2, 1
	//   07 fe                : br %r14
	code := []byte{
		0xec, 0x32, 0x1d, 0x9f, 0x00, 0x51,
		0xec, 0x22, 0x00, 0x01, 0x00, 0xda,
		0x07, 0xfe,
	}
	reader, err := core.NewByteReader("s390x_w4c", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchS390X, Bits: 64, ByteOrder: core.BigEndian},
		Address: 0x3000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("s390x Parse failed: %v", err)
	}
	var sawRisblgIntrinsic, sawRisblgAnd, sawAlhsikCC bool
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address == 0x3000 {
				if ins.Kind == core.OpIntrinsic {
					sawRisblgIntrinsic = true
				}
				if ins.Kind == core.OpAnd {
					sawRisblgAnd = true
				}
			}
			if ins.Address == 0x3006 && ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Name == "flags.cmpld" {
				sawAlhsikCC = true
			}
		}
	}
	if sawRisblgIntrinsic || !sawRisblgAnd {
		t.Fatalf("risblg must lower via rotateOrInsert, got intrinsic=%v and=%v", sawRisblgIntrinsic, sawRisblgAnd)
	}
	if !sawAlhsikCC {
		t.Fatal("alhsik must emit flags.cmpld for CC")
	}

	// Step 4B: rxsbg and signed 32-bit immediate on msgfi (bit 31 set).
	//   ec 03 30 3f 30 57    : rxsbg %r0, %r3, 48, 63, 48
	//   c2 00 92 49 24 93    : msgfi %r0, 0x92492493 (-1840700269)
	//   07 fe                : br %r14
	code4b := []byte{
		0xec, 0x03, 0x30, 0x3f, 0x30, 0x57,
		0xc2, 0x00, 0x92, 0x49, 0x24, 0x93,
		0x07, 0xfe,
	}
	reader4b, err := core.NewByteReader("s390x_w4b", bytes.NewReader(code4b), int64(len(code4b)))
	if err != nil {
		t.Fatal(err)
	}
	res4b, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchS390X, Bits: 64, ByteOrder: core.BigEndian},
		Address: 0x3000,
		Reader:  reader4b,
	})
	if err != nil {
		t.Fatalf("s390x Parse 4B failed: %v", err)
	}
	var sawRxsbgIntrinsic, sawRxsbgXor, sawMsgfiSigned bool
	for _, blk := range res4b.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			if ins.Address == 0x3000 {
				if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && strings.HasPrefix(ins.Operands[0].Name, "s390x.") {
					sawRxsbgIntrinsic = true
				}
				if ins.Kind == core.OpXor {
					sawRxsbgXor = true
				}
			}
			if ins.Address == 0x3006 && ins.Kind == core.OpConstant && len(ins.Operands) > 0 && len(ins.Operands[0].Literal) == 8 {
				var v uint64
				for i, b := range ins.Operands[0].Literal {
					v |= uint64(b) << (8 * i)
				}
				if v == 0xffffffff92492493 {
					sawMsgfiSigned = true
				}
			}
		}
	}
	if sawRxsbgIntrinsic || !sawRxsbgXor {
		t.Fatalf("rxsbg must lower via rotateOrInsert, got intrinsic=%v xor=%v", sawRxsbgIntrinsic, sawRxsbgXor)
	}
	if !sawMsgfiSigned {
		t.Fatal("msgfi immediate must be sign-extended to 64 bits (0xffffffff92492493)")
	}
}

func TestWave4DSignedHalfwordImmediates(t *testing.T) {
	//   a7 2c ff ff    : mhi %r2, -1
	//   a7 3a ff fe    : ahi %r3, -2
	//   a7 48 ff fd    : lhi %r4, -3
	//   a7 5e ff fc    : chi %r5, -4
	//   07 fe          : br %r14
	code := []byte{
		0xa7, 0x2c, 0xff, 0xff,
		0xa7, 0x3a, 0xff, 0xfe,
		0xa7, 0x48, 0xff, 0xfd,
		0xa7, 0x5e, 0xff, 0xfc,
		0x07, 0xfe,
	}
	reader, err := core.NewByteReader("s390x_w4d", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (Parser{}).Parse(context.Background(), core.ParseRequest{
		Target:  core.Target{OS: core.OSLinux, Architecture: core.ArchS390X, Bits: 64, ByteOrder: core.BigEndian},
		Address: 0x3000,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("s390x Parse failed: %v", err)
	}
	want := map[uint64]uint64{
		0x3000: 0xffffffffffffffff,
		0x3004: 0xfffffffffffffffe,
		0x3008: 0xfffffffffffffffd,
		0x300c: 0xfffffffffffffffc,
	}
	seen := map[uint64]bool{}
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			expected, ok := want[ins.Address]
			if !ok || ins.Kind != core.OpConstant || len(ins.Operands) == 0 {
				continue
			}
			var v uint64
			for i, b := range ins.Operands[0].Literal {
				v |= uint64(b) << (8 * i)
			}
			if v == expected {
				seen[ins.Address] = true
			}
		}
	}
	for addr, expected := range want {
		if !seen[addr] {
			t.Fatalf("0x%x did not emit sign-extended constant 0x%x", addr, expected)
		}
	}
}
