package arm64

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func encodeWords(words ...uint32) []byte {
	out := make([]byte, len(words)*4)
	for i, w := range words {
		binary.LittleEndian.PutUint32(out[i*4:], w)
	}
	return out
}

func arm64BL(offset int64) uint32 {
	return 0x94000000 | uint32((offset>>2)&0x03FFFFFF)
}

func arm64B(offset int64) uint32 {
	return 0x14000000 | uint32((offset>>2)&0x03FFFFFF)
}

func arm64Bcond(offset int64, cond uint32) uint32 {
	return 0x54000000 | (uint32((offset>>2)&0x7FFFF) << 5) | (cond & 0xF)
}

func arm64CBZ(rt uint32, offset int64) uint32 {
	return 0xB4000000 | (uint32((offset>>2)&0x7FFFF) << 5) | (rt & 0x1F)
}

func arm64TBZ(rt uint32, bit uint32, offset int64) uint32 {
	return 0x36000000 | ((bit & 0x1F) << 19) | (uint32((offset>>2)&0x3FFF) << 5) | (rt & 0x1F)
}

func arm64ADR(rd uint32, offset int64) uint32 {
	immlo := uint32(offset&0x3) << 29
	immhi := uint32((offset>>2)&0x7FFFF) << 5
	return 0x10000000 | immlo | immhi | (rd & 0x1F)
}

func arm64ADRP(rd uint32, pageDelta int64) uint32 {
	imm := pageDelta >> 12
	immlo := uint32(imm&0x3) << 29
	immhi := uint32((imm>>2)&0x7FFFF) << 5
	return 0x90000000 | immlo | immhi | (rd & 0x1F)
}

func arm64LDRLit64(rt uint32, offset int64) uint32 {
	return 0x58000000 | (uint32((offset>>2)&0x7FFFF) << 5) | (rt & 0x1F)
}

func arm64ADDImm64(rd, rn uint32, imm12 uint32) uint32 {
	return 0x91000000 | ((imm12 & 0xFFF) << 10) | ((rn & 0x1F) << 5) | (rd & 0x1F)
}

func arm64LDRUImm64(rt, rn uint32, byteOffset uint32) uint32 {
	return 0xF9400000 | (((byteOffset >> 3) & 0xFFF) << 10) | ((rn & 0x1F) << 5) | (rt & 0x1F)
}

func arm64STRUImm32(rt, rn uint32, byteOffset uint32) uint32 {
	return 0xB9000000 | (((byteOffset >> 2) & 0xFFF) << 10) | ((rn & 0x1F) << 5) | (rt & 0x1F)
}

func arm64MOVReg64(rd, rm uint32) uint32 {
	return 0xAA0003E0 | ((rm & 0x1F) << 16) | (rd & 0x1F)
}

func arm64MOVZ64(rd uint32, imm16 uint32) uint32 {
	return 0xD2800000 | ((imm16 & 0xFFFF) << 5) | (rd & 0x1F)
}

const arm64RET uint32 = 0xD65F03C0

func TestScanXrefsARM64AllKinds(t *testing.T) {
	const base uint64 = 0x10000
	words := []uint32{
		// 0x10000: bl 0x10400 (+0x400)
		arm64BL(0x400),
		// 0x10004: b.eq 0x10020 (+0x1c)
		arm64Bcond(0x1c, 0),
		// 0x10008: cbz x0, 0x10024 (+0x1c)
		arm64CBZ(0, 0x1c),
		// 0x1000c: tbz w1, #3, 0x10028 (+0x1c)
		arm64TBZ(1, 3, 0x1c),
		// 0x10010: adr x2, 0x10080 (+0x70)
		arm64ADR(2, 0x70),
		// 0x10014: ldr x3, 0x10090 (+0x7c)
		arm64LDRLit64(3, 0x7c),
		// 0x10018: adrp x19, 0x12000 (+0x2000 page)
		arm64ADRP(19, 0x2000),
		// 0x1001c: add x0, x19, #0x120 -> 0x12120 (x19 preserved!)
		arm64ADDImm64(0, 19, 0x120),
		// 0x10020: ldr x1, [x19, #0x200] -> 0x12200 (reuse same adrp x19!)
		arm64LDRUImm64(1, 19, 0x200),
		// 0x10024: str w2, [x19, #0x204] -> 0x12204
		arm64STRUImm32(2, 19, 0x204),
		// 0x10028: mov x4, x19 (propagates page 0x12000)
		arm64MOVReg64(4, 19),
		// 0x1002c: add x4, x4, #0x300 -> 0x12300
		arm64ADDImm64(4, 4, 0x300),
		// 0x10030: adrp x0, 0x13000 (page-aligned symbol, no ADD #0)
		arm64ADRP(0, 0x3000),
		// 0x10034: bl 0x10500 (flushes x0=0x13000 as standalone XrefRIPAddress)
		arm64BL(0x4cc),
		// 0x10038: adrp x8, 0x14000; ldr x8, [x8, #0x80] (GOT load rt==rn)
		arm64ADRP(8, 0x4000),
		arm64LDRUImm64(8, 8, 0x80),
		// 0x10040: b 0x10600 (tail jump, flushes all ADRP state)
		arm64B(0x5c0),
	}

	target := core.Target{Architecture: core.ArchARM64, Bits: 64}
	code := encodeWords(words...)
	reader, err := core.NewByteReader("arm64-xref", bytes.NewReader(code), int64(len(code)))
	require.NoError(t, err)
	refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
		Target:  target,
		Address: base,
		Reader:  reader,
	})
	require.NoError(t, err)

	type key struct {
		from uint64
		to   uint64
		kind core.XrefKind
	}
	got := make(map[key]string, len(refs))
	for _, ref := range refs {
		got[key{from: ref.From, to: ref.To, kind: ref.Kind}] = ref.Instruction
		require.Equal(t, 4, ref.Size)
		require.Len(t, ref.Raw, 4)
		require.NotEmpty(t, ref.Instruction)
	}

	expected := []key{
		{0x10000, 0x10400, core.XrefCall},
		{0x10004, 0x10020, core.XrefJump},
		{0x10008, 0x10024, core.XrefJump},
		{0x1000c, 0x10028, core.XrefJump},
		{0x10010, 0x10080, core.XrefRIPAddress},
		{0x10014, 0x10090, core.XrefRIPRead},
		{0x1001c, 0x12120, core.XrefRIPAddress},
		{0x10020, 0x12200, core.XrefRIPRead},
		{0x10024, 0x12204, core.XrefRIPWrite},
		{0x1002c, 0x12300, core.XrefRIPAddress},
		{0x10030, 0x13000, core.XrefRIPAddress}, // standalone page-aligned ADRP flushed at BL
		{0x10034, 0x10500, core.XrefCall},
		{0x1003c, 0x14080, core.XrefRIPRead},
		{0x10040, 0x10600, core.XrefJump},
	}
	require.Len(t, got, len(expected), "refs=%+v", refs)
	for _, k := range expected {
		_, ok := got[k]
		require.True(t, ok, "missing expected xref %+v in %+v", k, refs)
	}
	require.Contains(t, got[key{0x10040, 0x10600, core.XrefJump}], "b ")
}

func TestScanXrefsARM64InvalidationAndFiltering(t *testing.T) {
	const base uint64 = 0x20000
	words := []uint32{
		// Clobbering x8 with MOVZ must invalidate ADRP so subsequent ADD does not emit 0x25010.
		arm64ADRP(8, 0x5000),
		arm64MOVZ64(8, 1),
		arm64ADDImm64(8, 8, 0x10),
		// RET must flush and clear x19 so next function's ADD does not inherit 0x26000.
		arm64ADRP(19, 0x6000),
		arm64RET,
		arm64ADDImm64(19, 19, 0x20),
		// Genuine pair to verify target filter keeps only requested address.
		arm64ADRP(9, 0x7000),
		arm64ADDImm64(9, 9, 0x44), // 0x27044
	}
	target := core.Target{Architecture: core.ArchARM64, Bits: 64}
	code := encodeWords(words...)
	reader, err := core.NewByteReader("arm64-xref", bytes.NewReader(code), int64(len(code)))
	require.NoError(t, err)

	// Targeted query for the clobbered / post-RET addresses must return zero hits,
	// while querying 0x27044 returns exactly one hit.
	refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
		Target:  target,
		Address: base,
		Reader:  reader,
		Targets: map[uint64]bool{
			0x25010: true,
			0x26020: true,
			0x27044: true,
		},
	})
	require.NoError(t, err)
	require.Len(t, refs, 1)
	require.Equal(t, uint64(0x27044), refs[0].To)
	require.Equal(t, core.XrefRIPAddress, refs[0].Kind)
}

func TestScanXrefsARM64NegativeOffsetsAndShiftedADD(t *testing.T) {
	const base uint64 = 0x50100
	// ADD X0, X1, #2, LSL #12 (sh=1, imm12=2 -> +0x2000)
	addShifted := uint32(0x91400000 | (2 << 10) | (1 << 5) | 0)
	// LDR Q0, [X2, #0x40] (size=0, v=1, opc=3, scale=4 -> imm12=4)
	ldrQ := uint32(0x3DC00000 | (4 << 10) | (2 << 5) | 0)
	// STR Q1, [X2, #0x50] (size=0, v=1, opc=2, scale=4 -> imm12=5)
	strQ := uint32(0x3D800000 | (5 << 10) | (2 << 5) | 1)
	words := []uint32{
		// 0x50100: bl 0x4ff00 (-0x200)
		arm64BL(-0x200),
		// 0x50104: adr x3, 0x50004 (-0x100)
		arm64ADR(3, -0x100),
		// 0x50108: ldr x4, 0x50008 (-0x100)
		arm64LDRLit64(4, -0x100),
		// 0x5010c: adrp x1, 0x40000 (-0x10000 page from 0x50000)
		arm64ADRP(1, -0x10000),
		// 0x50110: add x0, x1, #0x2000 -> 0x42000
		addShifted,
		// 0x50114: adrp x2, 0x4e000 (-0x2000 page from 0x50000)
		arm64ADRP(2, -0x2000),
		// 0x50118: ldr q0, [x2, #0x40] -> 0x4e040
		ldrQ,
		// 0x5011c: str q1, [x2, #0x50] -> 0x4e050
		strQ,
	}
	code := encodeWords(words...)
	reader, err := core.NewByteReader("arm64-neg", bytes.NewReader(code), int64(len(code)))
	require.NoError(t, err)
	refs, err := (Parser{}).ScanXrefs(context.Background(), core.XrefRequest{
		Target:  core.Target{Architecture: core.ArchARM64, Bits: 64},
		Address: base,
		Reader:  reader,
	})
	require.NoError(t, err)
	byFrom := make(map[uint64]core.Xref, len(refs))
	for _, ref := range refs {
		byFrom[ref.From] = ref
	}
	require.Equal(t, uint64(0x4ff00), byFrom[0x50100].To)
	require.Equal(t, core.XrefCall, byFrom[0x50100].Kind)
	require.Equal(t, uint64(0x50004), byFrom[0x50104].To)
	require.Equal(t, core.XrefRIPAddress, byFrom[0x50104].Kind)
	require.Equal(t, uint64(0x50008), byFrom[0x50108].To)
	require.Equal(t, core.XrefRIPRead, byFrom[0x50108].Kind)
	require.Equal(t, uint64(0x42000), byFrom[0x50110].To)
	require.Equal(t, core.XrefRIPAddress, byFrom[0x50110].Kind)
	require.Equal(t, uint64(0x4e040), byFrom[0x50118].To)
	require.Equal(t, core.XrefRIPRead, byFrom[0x50118].Kind)
	require.Equal(t, uint64(0x4e050), byFrom[0x5011c].To)
	require.Equal(t, core.XrefRIPWrite, byFrom[0x5011c].Kind)

	// Cancelled context returns immediately.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = (Parser{}).ScanXrefs(ctx, core.XrefRequest{
		Target:  core.Target{Architecture: core.ArchARM64, Bits: 64},
		Address: base,
		Reader:  reader,
	})
	require.ErrorIs(t, err, context.Canceled)
}

func BenchmarkScanXrefsARM64(b *testing.B) {
	// 64 KiB synthetic AArch64 code region (16,384 instructions).
	words := make([]uint32, 16384)
	for i := 0; i < len(words); i += 4 {
		words[i] = arm64ADRP(0, 0x20000)
		words[i+1] = arm64ADDImm64(0, 0, uint32((i*4)&0xFFF))
		words[i+2] = arm64BL(0x100)
		words[i+3] = arm64RET
	}
	data := encodeWords(words...)
	reader, err := core.NewByteReader("arm64-bench", bytes.NewReader(data), int64(len(data)))
	if err != nil {
		b.Fatal(err)
	}
	req := core.XrefRequest{
		Target:  core.Target{Architecture: core.ArchARM64, Bits: 64},
		Address: 0x100000,
		Reader:  reader,
		Targets: map[uint64]bool{0x120040: true},
	}
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := (Parser{}).ScanXrefs(context.Background(), req); err != nil {
			b.Fatal(err)
		}
	}
}
