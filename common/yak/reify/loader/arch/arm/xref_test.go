package arm

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func encodeARM32Words(words ...uint32) []byte {
	buf := make([]byte, len(words)*4)
	for i, w := range words {
		binary.LittleEndian.PutUint32(buf[i*4:], w)
	}
	return buf
}

func encodeThumbHalfwords(hws ...uint16) []byte {
	buf := make([]byte, len(hws)*2)
	for i, hw := range hws {
		binary.LittleEndian.PutUint16(buf[i*2:], hw)
	}
	return buf
}

func TestScanXrefsARM32(t *testing.T) {
	const base = uint64(0x10000)
	// 0x10000: bl +0x20       -> target = 0x10000 + 8 + 0x20 = 0x10028 (imm24 = 8)
	// 0x10004: b  +0x10       -> target = 0x10004 + 8 + 0x10 = 0x1001c (imm24 = 4)
	// 0x10008: ldr r0, [pc, #0x10] -> pool = 0x10008 + 8 + 0x10 = 0x10020 (holds 0x20040)
	// 0x1000c: add r1, pc, #0x10   -> target = 0x1000c + 8 + 0x10 = 0x10024 (ADR)
	// 0x10010: movw r2, #0x3456
	// 0x10014: movt r2, #0x1200    -> absolute 0x12003456
	// 0x10018: bx lr
	// 0x1001c: nop (mov r0, r0)
	// 0x10020: .word 0x00020040 (literal pool entry)
	code := encodeARM32Words(
		0xEB000008, // bl 0x10028
		0xEA000004, // b 0x1001c
		0xE59F0010, // ldr r0, [pc, #0x10]
		0xE28F1010, // add r1, pc, #0x10
		0xE3032456, // movw r2, #0x3456
		0xE3412200, // movt r2, #0x1200
		0xE12FFF1E, // bx lr
		0xE1A00000, // nop
		0x00020040, // literal pool target
	)
	reader, err := core.NewByteReader("arm32", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
		Target:  core.Target{Architecture: core.ArchARM, Bits: 32, Mode: "arm"},
		Address: base,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("ScanXrefs ARM32 failed: %v", err)
	}
	want := map[uint64]core.XrefKind{
		0x10028:    core.XrefCall,
		0x1001c:    core.XrefJump,
		0x10020:    core.XrefRIPRead,
		0x00020040: core.XrefAbsolute,
		0x10024:    core.XrefRIPAddress,
		0x12003456: core.XrefAbsolute,
	}
	seen := make(map[uint64]core.XrefKind, len(refs))
	for _, r := range refs {
		seen[r.To] = r.Kind
	}
	for addr, kind := range want {
		if got, ok := seen[addr]; !ok || got != kind {
			t.Errorf("ARM32 missing xref to 0x%x kind=%v (got ok=%v kind=%v; all=%+v)", addr, kind, ok, got, refs)
		}
	}

	// Verify target filter.
	filtered, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
		Target:  core.Target{Architecture: core.ArchARM, Bits: 32, Mode: "arm"},
		Address: base,
		Reader:  reader,
		Targets: map[uint64]bool{0x00020040: true},
	})
	if err != nil {
		t.Fatalf("filtered ScanXrefs ARM32 failed: %v", err)
	}
	if len(filtered) != 1 || filtered[0].To != 0x00020040 {
		t.Fatalf("filtered ARM32 xrefs = %+v, want single hit to 0x20040", filtered)
	}
}

func TestScanXrefsThumb2(t *testing.T) {
	const base = uint64(0x20000)
	// 0x20000: bl +0x20 (Thumb-2: S=0, I1=1, I2=1 -> J1=1, J2=1, imm10=0, imm11=0x10)
	//          target = 0x20000 + 4 + 0x20 = 0x20024
	// 0x20004: ldr r0, [pc, #8] -> align4(0x20004+4)+8 = 0x20010 (holds 0x30050)
	// 0x20006: b +0x6 -> target = 0x20006 + 4 + 6 = 0x20010 (imm11=3)
	// 0x20008: movw r1, #0x1234 (F241 2134)
	// 0x2000c: movt r1, #0x5678 (F2C5 6178) -> 0x56781234
	// 0x20010: .word 0x00030050
	code := encodeThumbHalfwords(
		0xF000, 0xF810, // bl +0x20 -> 0x20024
		0x4802,         // ldr r0, [pc, #8] -> 0x20010
		0xE003,         // b +6 -> 0x20010
		0xF241, 0x2134, // movw r1, #0x1234
		0xF2C5, 0x6178, // movt r1, #0x5678
		0x0050, 0x0003, // 0x00030050
	)
	reader, err := core.NewByteReader("thumb2", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
		Target:  core.Target{Architecture: core.ArchARM, Bits: 32, Mode: "thumb2"},
		Address: base,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("ScanXrefs Thumb-2 failed: %v", err)
	}
	hasCall, hasPool, hasPoolPtr, hasMovwt := false, false, false, false
	for _, r := range refs {
		switch {
		case r.To == 0x20024 && r.Kind == core.XrefCall:
			hasCall = true
		case r.To == 0x20010 && r.Kind == core.XrefRIPRead:
			hasPool = true
		case r.To == 0x00030050 && r.Kind == core.XrefAbsolute:
			hasPoolPtr = true
		case r.To == 0x56781234 && r.Kind == core.XrefAbsolute:
			hasMovwt = true
		}
	}
	if !hasCall || !hasPool || !hasPoolPtr || !hasMovwt {
		t.Fatalf("Thumb-2 missing expected xrefs: call=%v pool=%v poolPtr=%v movwt=%v all=%+v",
			hasCall, hasPool, hasPoolPtr, hasMovwt, refs)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Parser{}).ScanXrefs(ctx, core.XrefRequest{
		Target:  core.Target{Architecture: core.ArchARM, Bits: 32, Mode: "thumb2"},
		Address: base,
		Reader:  reader,
	}); err == nil {
		t.Fatal("expected context cancellation error")
	}
}
