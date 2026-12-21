package elf

import (
	"bytes"
	"context"
	"encoding/binary"
	"runtime"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestELFLoadSkipsOversizedCompressedDWARF(t *testing.T) {
	// Build a minimal ELF64 image with a SHF_COMPRESSED .debug_info claiming
	// 0x1000004d (256 MiB+) uncompressed from a tiny 45-byte section.
	shstrtab := []byte("\x00.text\x00.debug_abbrev\x00.debug_info\x00.shstrtab\x00")
	textData := make([]byte, 16)
	textData[0] = 0xc3
	abbrevData := []byte{0x01, 0x11, 0x00, 0x00, 0x00, 0x00}
	var infoData [45]byte
	binary.LittleEndian.PutUint32(infoData[0:], 1)          // ELFCOMPRESS_ZLIB
	binary.LittleEndian.PutUint32(infoData[4:], 0)          // reserved
	binary.LittleEndian.PutUint64(infoData[8:], 0x1000004d) // bogus 256 MiB+ size
	binary.LittleEndian.PutUint64(infoData[16:], 1)         // alignment

	const (
		ehdrSize = 64
		shdrSize = 64
	)
	textOff := uint64(ehdrSize)
	abbrevOff := textOff + uint64(len(textData))
	infoOff := abbrevOff + uint64(len(abbrevData))
	shstrOff := infoOff + uint64(len(infoData))
	shoff := (shstrOff + uint64(len(shstrtab)) + 7) &^ 7

	buf := make([]byte, shoff+5*shdrSize)
	copy(buf[0:4], []byte{0x7f, 'E', 'L', 'F'})
	buf[4] = 2                                        // ELFCLASS64
	buf[5] = 1                                        // ELFDATA2LSB
	buf[6] = 1                                        // EV_CURRENT
	binary.LittleEndian.PutUint16(buf[16:], 3)        // ET_DYN
	binary.LittleEndian.PutUint16(buf[18:], 62)       // EM_X86_64
	binary.LittleEndian.PutUint32(buf[20:], 1)        // EV_CURRENT
	binary.LittleEndian.PutUint64(buf[40:], shoff)    // e_shoff
	binary.LittleEndian.PutUint16(buf[52:], ehdrSize) // e_ehsize
	binary.LittleEndian.PutUint16(buf[58:], shdrSize) // e_shentsize
	binary.LittleEndian.PutUint16(buf[60:], 5)        // e_shnum
	binary.LittleEndian.PutUint16(buf[62:], 4)        // e_shstrndx

	copy(buf[textOff:], textData)
	copy(buf[abbrevOff:], abbrevData)
	copy(buf[infoOff:], infoData[:])
	copy(buf[shstrOff:], shstrtab)

	putShdr := func(idx int, nameOff, typ uint32, flags, addr, off, size uint64) {
		p := buf[shoff+uint64(idx)*shdrSize:]
		binary.LittleEndian.PutUint32(p[0:], nameOff)
		binary.LittleEndian.PutUint32(p[4:], typ)
		binary.LittleEndian.PutUint64(p[8:], flags)
		binary.LittleEndian.PutUint64(p[16:], addr)
		binary.LittleEndian.PutUint64(p[24:], off)
		binary.LittleEndian.PutUint64(p[32:], size)
		binary.LittleEndian.PutUint64(p[48:], 1)
	}
	putShdr(1, 1, 1, 0x6, 0x1000, textOff, uint64(len(textData)))
	putShdr(2, 7, 1, 0, 0, abbrevOff, uint64(len(abbrevData)))
	putShdr(3, 21, 1, 0x800, 0, infoOff, uint64(len(infoData))) // SHF_COMPRESSED
	putShdr(4, 33, 3, 0, 0, shstrOff, uint64(len(shstrtab)))

	reader, err := core.NewByteReader("oversized-dwarf.debug", bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	artifact, err := (Loader{}).Load(context.Background(), reader)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if artifact.DWARF != nil {
		t.Fatal("expected oversized compressed DWARF to be skipped")
	}
	var sawDiag bool
	for _, d := range artifact.Diagnostics {
		if d.Code == "elf-dwarf-compressed-oversized" {
			sawDiag = true
		}
	}
	if !sawDiag {
		t.Fatalf("missing elf-dwarf-compressed-oversized diagnostic: %+v", artifact.Diagnostics)
	}
	if delta := after.TotalAlloc - before.TotalAlloc; delta > 4<<20 {
		t.Fatalf("unexpectedly large allocation delta: %d bytes", delta)
	}
}
