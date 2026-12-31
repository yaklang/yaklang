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

func TestScanXrefsThumb2BLXAndBranchForms(t *testing.T) {
	// Layout starting at 0x11830:
	//   0x11830: nop                    (0xbf00)
	//   0x11832: blx 0x10cf0            (ff f7 5e ea -> hw1=0xf7ff, hw2=0xea5e, %4==2)
	//   0x11836: blx (H=1 undefined)    (ff f7 5f ea -> hw1=0xf7ff, hw2=0xea5f, ignored)
	//   0x1183a: bl  0x1185a            (00 f0 0e f8 -> target = 0x1183a + 4 + 0x1c = 0x1185a)
	//   0x1183e: b.w 0x11860            (00 f0 0f b8 -> target = 0x1183e + 4 + 0x1e = 0x11860)
	//   0x11842: beq.w 0x11866          (00 f0 10 80 -> target = 0x11842 + 4 + 0x20 = 0x11866)
	//   0x11846: nop                    (0xbf00)
	//   0x11848: blx 0x10d08            (ff f7 5e ea -> Align(0x11848+4,4)-0xb44 = 0x1184c-0xb44 = 0x10d08, %4==0)
	code := encodeThumbHalfwords(
		0xbf00,
		0xf7ff, 0xea5e, // BLX at 0x11832 -> 0x10cf0
		0xf7ff, 0xea5f, // invalid BLX (hw2&1==1) at 0x11836 -> ignored
		0xf000, 0xf80e, // BL at 0x1183a -> 0x1185a
		0xf000, 0xb80f, // B.W at 0x1183e -> 0x11860
		0xf000, 0x8010, // BEQ.W at 0x11842 -> 0x11866
		0xbf00,
		0xf7ff, 0xea5e, // BLX at 0x11848 -> 0x10d08
	)
	reader, err := core.NewByteReader("thumb2_blx", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
		Target:  core.Target{Architecture: core.ArchARM, Bits: 32, Mode: "thumb"},
		Address: 0x11830,
		Reader:  reader,
	})
	if err != nil {
		t.Fatalf("ScanXrefs Thumb-2 BLX failed: %v", err)
	}
	type edge struct {
		from uint64
		to   uint64
		kind core.XrefKind
	}
	got := make(map[edge]bool, len(refs))
	for _, r := range refs {
		got[edge{from: r.From, to: r.To, kind: r.Kind}] = true
		if r.From == 0x11836 {
			t.Fatalf("unexpected xref from undefined BLX (hw2&1==1) at 0x11836: %+v", r)
		}
	}
	want := []edge{
		{0x11832, 0x10cf0, core.XrefCall},
		{0x1183a, 0x1185a, core.XrefCall},
		{0x1183e, 0x11860, core.XrefJump},
		{0x11842, 0x11866, core.XrefJump},
		{0x11848, 0x10d08, core.XrefCall},
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing expected xref %+v; got=%+v", w, refs)
		}
	}
}

func TestScanXrefsThumbModeDecodesARM32PLTAsARM32(t *testing.T) {
	// Real ARMv7 ELF .plt from a Thumb-2 binary: 20-byte PLT0 header + 2 GNU ld
	// 12-byte ARM PLT stubs targeting GOT slots 0x270e8 and 0x270ec.
	pltWithHeader := encodeARM32Words(
		// PLT0 resolver header at 0x10c40
		0xe52de004, // str lr, [sp, #-4]!
		0xe59fe004, // ldr lr, [pc, #4]
		0xe08fe00e, // add lr, pc, lr
		0xe5bef008, // ldr pc, [lr, #8]!
		0x0001648c, // GOT offset literal
		// Stub 0 at 0x10c54 -> GOT slot 0x10c54 + 8 + 0 + 0x16000 + 0x48c = 0x270e8
		0xe28fc600, // add ip, pc, #0, 12
		0xe28cca16, // add ip, ip, #22, 20
		0xe5bcf48c, // ldr pc, [ip, #0x48c]!
		// Stub 1 at 0x10c60 -> GOT slot 0x10c60 + 8 + 0 + 0x16000 + 0x484 = 0x270ec
		0xe28fc600, // add ip, pc, #0, 12
		0xe28cca16, // add ip, ip, #22, 20
		0xe5bcf484, // ldr pc, [ip, #0x484]!
	)
	cases := []struct {
		name      string
		addr      uint64
		data      []byte
		wantSlots []uint64
	}{
		{
			name:      "full_plt_with_plt0_header",
			addr:      0x10c40,
			data:      pltWithHeader,
			wantSlots: []uint64{0x270e8, 0x270ec},
		},
		{
			name:      "plt_stubs_only_slice",
			addr:      0x10c54,
			data:      pltWithHeader[20:],
			wantSlots: []uint64{0x270e8, 0x270ec},
		},
		{
			name: "thumb_veneer_plus_arm_plt_stub",
			addr: 0x10c50,
			data: encodeARM32Words(
				0x46c04778, // Thumb: bx pc; nop
				0xe28fc600, // ARM stub at 0x10c54
				0xe28cca16,
				0xe5bcf48c,
			),
			wantSlots: []uint64{0x270e8},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader, err := core.NewByteReader(tc.name, bytes.NewReader(tc.data), int64(len(tc.data)))
			if err != nil {
				t.Fatal(err)
			}
			refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
				Target:  core.Target{Architecture: core.ArchARM, Bits: 32, Mode: "thumb"},
				Address: tc.addr,
				Reader:  reader,
			})
			if err != nil {
				t.Fatalf("ScanXrefs on ARM PLT failed: %v", err)
			}
			gotSlots := make(map[uint64]bool)
			for _, r := range refs {
				if r.Kind == core.XrefJump || r.Kind == core.XrefCall {
					t.Fatalf("ARM32 PLT misdecoded as Thumb produced spurious %v xref: %+v", r.Kind, r)
				}
				if r.Kind == core.XrefRIPRead {
					gotSlots[r.To] = true
				}
			}
			for _, slot := range tc.wantSlots {
				if !gotSlots[slot] {
					t.Errorf("missing expected GOT slot xref 0x%x; got refs=%+v", slot, refs)
				}
			}
		})
	}
}
