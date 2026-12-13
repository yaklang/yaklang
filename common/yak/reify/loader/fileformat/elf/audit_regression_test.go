package elf

import (
	"bytes"
	"context"
	stdelf "debug/elf"
	"encoding/binary"
	"runtime"
	"testing"
	"time"
)

// buildSyntheticRELR64 builds a minimal valid 64-bit little-endian ELF with a
// large .data.rel.ro section and a .relr.dyn section referencing slotCount
// consecutive 8-byte slots via RELR bitmaps.
func buildSyntheticRELR64(dataSize uint64, slotCount int) []byte {
	const (
		ehdrSize  = 64
		shdrSize  = 64
		shnum     = 4 // null, .shstrtab, .data.rel.ro, .relr.dyn
		dataVAddr = uint64(0x200000)
	)
	shstrtab := []byte("\x00.shstrtab\x00.data.rel.ro\x00.relr.dyn\x00")
	shstrOff := uint64(ehdrSize)

	// Build RELR stream: initial address followed by bitmaps (63 bits each).
	var relr []uint64
	if slotCount > 0 {
		relr = append(relr, dataVAddr)
		rem := slotCount - 1
		for rem > 0 {
			bits := rem
			if bits > 63 {
				bits = 63
			}
			var mask uint64 = 1 // low bit indicates bitmap
			for i := 0; i < bits; i++ {
				mask |= uint64(1) << (i + 1)
			}
			relr = append(relr, mask)
			rem -= bits
		}
	}
	relrBytes := make([]byte, len(relr)*8)
	for i, w := range relr {
		binary.LittleEndian.PutUint64(relrBytes[i*8:], w)
	}

	relrOff := (shstrOff + uint64(len(shstrtab)) + 7) &^ 7
	dataOff := (relrOff + uint64(len(relrBytes)) + 7) &^ 7
	shdrOff := (dataOff + dataSize + 7) &^ 7

	img := make([]byte, shdrOff+shnum*shdrSize)
	// ELF64 header
	copy(img[0:4], []byte{0x7f, 'E', 'L', 'F'})
	img[4] = byte(stdelf.ELFCLASS64)
	img[5] = byte(stdelf.ELFDATA2LSB)
	img[6] = byte(stdelf.EV_CURRENT)
	binary.LittleEndian.PutUint16(img[16:18], uint16(stdelf.ET_DYN))
	binary.LittleEndian.PutUint16(img[18:20], uint16(stdelf.EM_X86_64))
	binary.LittleEndian.PutUint32(img[20:24], uint32(stdelf.EV_CURRENT))
	binary.LittleEndian.PutUint64(img[40:48], shdrOff)
	binary.LittleEndian.PutUint16(img[52:54], ehdrSize)
	binary.LittleEndian.PutUint16(img[58:60], shdrSize)
	binary.LittleEndian.PutUint16(img[60:62], shnum)
	binary.LittleEndian.PutUint16(img[62:64], 1) // shstrndx

	copy(img[shstrOff:], shstrtab)
	copy(img[relrOff:], relrBytes)
	// Populate sentinel values at first and last slot.
	for i := 0; i < slotCount; i++ {
		binary.LittleEndian.PutUint64(img[dataOff+uint64(i)*8:], 0x400000+uint64(i)*8)
	}

	writeShdr := func(idx int, nameOff uint32, typ stdelf.SectionType, flags uint64, addr, off, size, entsize uint64) {
		base := shdrOff + uint64(idx)*shdrSize
		binary.LittleEndian.PutUint32(img[base+0:], nameOff)
		binary.LittleEndian.PutUint32(img[base+4:], uint32(typ))
		binary.LittleEndian.PutUint64(img[base+8:], flags)
		binary.LittleEndian.PutUint64(img[base+16:], addr)
		binary.LittleEndian.PutUint64(img[base+24:], off)
		binary.LittleEndian.PutUint64(img[base+32:], size)
		binary.LittleEndian.PutUint64(img[base+56:], entsize)
	}
	writeShdr(1, 1, stdelf.SHT_STRTAB, 0, 0, shstrOff, uint64(len(shstrtab)), 0)
	writeShdr(2, 11, stdelf.SHT_PROGBITS, uint64(stdelf.SHF_ALLOC|stdelf.SHF_WRITE), dataVAddr, dataOff, dataSize, 0)
	writeShdr(3, 24, stdelf.SectionType(19), uint64(stdelf.SHF_ALLOC), 0x100000, relrOff, uint64(len(relrBytes)), 8)
	return img
}

// buildSyntheticRELR32 builds a minimal 32-bit little-endian ELF with SHT_RELR
// to verify 4-byte entry size and 31-bit bitmap stepping.
func buildSyntheticRELR32(slotCount int) []byte {
	const (
		ehdrSize  = 52
		shdrSize  = 40
		shnum     = 4
		dataVAddr = uint32(0x20000)
	)
	shstrtab := []byte("\x00.shstrtab\x00.data.rel.ro\x00.relr.dyn\x00")
	shstrOff := uint32(ehdrSize)

	var relr []uint32
	if slotCount > 0 {
		relr = append(relr, dataVAddr)
		rem := slotCount - 1
		for rem > 0 {
			bits := rem
			if bits > 31 {
				bits = 31
			}
			var mask uint32 = 1
			for i := 0; i < bits; i++ {
				mask |= uint32(1) << (i + 1)
			}
			relr = append(relr, mask)
			rem -= bits
		}
	}
	relrBytes := make([]byte, len(relr)*4)
	for i, w := range relr {
		binary.LittleEndian.PutUint32(relrBytes[i*4:], w)
	}
	dataSize := uint32(slotCount * 4)
	relrOff := (shstrOff + uint32(len(shstrtab)) + 3) &^ 3
	dataOff := (relrOff + uint32(len(relrBytes)) + 3) &^ 3
	shdrOff := (dataOff + dataSize + 3) &^ 3

	img := make([]byte, shdrOff+shnum*shdrSize)
	copy(img[0:4], []byte{0x7f, 'E', 'L', 'F'})
	img[4] = byte(stdelf.ELFCLASS32)
	img[5] = byte(stdelf.ELFDATA2LSB)
	img[6] = byte(stdelf.EV_CURRENT)
	binary.LittleEndian.PutUint16(img[16:18], uint16(stdelf.ET_DYN))
	binary.LittleEndian.PutUint16(img[18:20], uint16(stdelf.EM_386))
	binary.LittleEndian.PutUint32(img[20:24], uint32(stdelf.EV_CURRENT))
	binary.LittleEndian.PutUint32(img[32:36], shdrOff)
	binary.LittleEndian.PutUint16(img[40:42], ehdrSize)
	binary.LittleEndian.PutUint16(img[46:48], shdrSize)
	binary.LittleEndian.PutUint16(img[48:50], shnum)
	binary.LittleEndian.PutUint16(img[50:52], 1)

	copy(img[shstrOff:], shstrtab)
	copy(img[relrOff:], relrBytes)
	for i := 0; i < slotCount; i++ {
		binary.LittleEndian.PutUint32(img[dataOff+uint32(i)*4:], 0x80000+uint32(i)*4)
	}
	writeShdr := func(idx int, nameOff uint32, typ stdelf.SectionType, flags, addr, off, size, entsize uint32) {
		base := shdrOff + uint32(idx)*shdrSize
		binary.LittleEndian.PutUint32(img[base+0:], nameOff)
		binary.LittleEndian.PutUint32(img[base+4:], uint32(typ))
		binary.LittleEndian.PutUint32(img[base+8:], flags)
		binary.LittleEndian.PutUint32(img[base+12:], addr)
		binary.LittleEndian.PutUint32(img[base+16:], off)
		binary.LittleEndian.PutUint32(img[base+20:], size)
		binary.LittleEndian.PutUint32(img[base+36:], entsize)
	}
	writeShdr(1, 1, stdelf.SHT_STRTAB, 0, 0, shstrOff, uint32(len(shstrtab)), 0)
	writeShdr(2, 11, stdelf.SHT_PROGBITS, uint32(stdelf.SHF_ALLOC|stdelf.SHF_WRITE), dataVAddr, dataOff, dataSize, 0)
	writeShdr(3, 24, stdelf.SectionType(19), uint32(stdelf.SHF_ALLOC), 0x10000, relrOff, uint32(len(relrBytes)), 4)
	return img
}

// TestAuditRELRNoSectionCopyBombAndELF32 guards MEM-01:
// 50,000 SHT_RELR entries into a 16 MiB .data.rel.ro section must not re-copy
// the section per slot (which used to allocate ~800 GiB) and ELF32 must decode
// 4-byte entries with 31-bit bitmaps accurately.
func TestAuditRELRNoSectionCopyBombAndELF32(t *testing.T) {
	const slotCount = 50000
	raw64 := buildSyntheticRELR64(16<<20, slotCount)
	ef64, err := stdelf.NewFile(bytes.NewReader(raw64))
	if err != nil {
		t.Fatalf("open synthetic ELF64: %v", err)
	}
	defer ef64.Close()

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()

	rels64 := relrRelocations(context.Background(), ef64)
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)

	if len(rels64) != slotCount {
		t.Fatalf("ELF64 RELR count = %d, want %d", len(rels64), slotCount)
	}
	if rels64[0].Address != 0x200000 || rels64[0].Value != 0x400000 {
		t.Fatalf("ELF64 first RELR = %+v", rels64[0])
	}
	last := rels64[slotCount-1]
	wantLastAddr := uint64(0x200000) + uint64(slotCount-1)*8
	wantLastVal := uint64(0x400000) + uint64(slotCount-1)*8
	if last.Address != wantLastAddr || last.Value != wantLastVal {
		t.Fatalf("ELF64 last RELR = %+v, want addr=%#x val=%#x", last, wantLastAddr, wantLastVal)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("ELF64 50k RELR took %v (want < 500ms)", elapsed)
	}
	allocDelta := after.TotalAlloc - before.TotalAlloc
	if allocDelta > 32<<20 {
		t.Fatalf("ELF64 50k RELR allocated %d bytes (want < 32 MiB)", allocDelta)
	}

	// Verify ELF32 4-byte RELR with 31-bit bitmaps (>32 slots crosses bitmap boundary).
	const slots32 = 100
	raw32 := buildSyntheticRELR32(slots32)
	ef32, err := stdelf.NewFile(bytes.NewReader(raw32))
	if err != nil {
		t.Fatalf("open synthetic ELF32: %v", err)
	}
	defer ef32.Close()

	rels32 := relrRelocations(context.Background(), ef32)
	if len(rels32) != slots32 {
		t.Fatalf("ELF32 RELR count = %d, want %d", len(rels32), slots32)
	}
	for i := 0; i < slots32; i++ {
		wantAddr := uint64(0x20000) + uint64(i)*4
		wantVal := uint64(0x80000) + uint64(i)*4
		if rels32[i].Address != wantAddr || rels32[i].Value != wantVal {
			t.Fatalf("ELF32 RELR[%d] = %+v, want addr=%#x val=%#x", i, rels32[i], wantAddr, wantVal)
		}
	}
}
