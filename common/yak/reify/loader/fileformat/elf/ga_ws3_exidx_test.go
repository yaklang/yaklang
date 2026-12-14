package elf

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWS3ARMExidxFunctionStarts(t *testing.T) {
	// Synthesize a minimal ELF32 ARM binary with .text @ 0x1000 and .ARM.exidx @ 0x2000
	// containing two 8-byte prel31 entries pointing to 0x1000 and 0x1020.
	const (
		ehdrSize  = 52
		shdrSize  = 40
		textOff   = 0x100
		textAddr  = 0x1000
		textSize  = 0x40
		exidxOff  = 0x140
		exidxAddr = 0x2000
		exidxSize = 16
		shstrOff  = 0x160
	)
	shstr := "\x00.text\x00.ARM.exidx\x00.shstrtab\x00"
	shoff := uint32(0x1a0)
	buf := make([]byte, int(shoff)+4*shdrSize)

	// ELF32 header (ARM, little-endian, ET_EXEC)
	copy(buf[0:4], "\x7fELF")
	buf[4] = byte(elf.ELFCLASS32)
	buf[5] = byte(elf.ELFDATA2LSB)
	buf[6] = byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(buf[16:18], uint16(elf.ET_EXEC))
	binary.LittleEndian.PutUint16(buf[18:20], uint16(elf.EM_ARM))
	binary.LittleEndian.PutUint32(buf[20:24], uint32(elf.EV_CURRENT))
	binary.LittleEndian.PutUint32(buf[24:28], textAddr)
	binary.LittleEndian.PutUint32(buf[32:36], shoff)
	binary.LittleEndian.PutUint16(buf[40:42], ehdrSize)
	binary.LittleEndian.PutUint16(buf[46:48], shdrSize)
	binary.LittleEndian.PutUint16(buf[48:50], 4)
	binary.LittleEndian.PutUint16(buf[50:52], 3)

	// .ARM.exidx prel31 entries:
	// entry 0 @ 0x2000 -> 0x1000: rel = -0x1000 (masked to 31 bits)
	// entry 1 @ 0x2008 -> 0x1020: rel = -0x0fe8 (masked to 31 bits)
	d0 := int32(textAddr - exidxAddr)
	d1 := int32((textAddr + 0x20) - (exidxAddr + 8))
	rel0 := uint32(d0) & 0x7fffffff
	rel1 := uint32(d1) & 0x7fffffff
	binary.LittleEndian.PutUint32(buf[exidxOff+0:exidxOff+4], rel0)
	binary.LittleEndian.PutUint32(buf[exidxOff+4:exidxOff+8], 0x1) // EXIDX_CANTUNWIND
	binary.LittleEndian.PutUint32(buf[exidxOff+8:exidxOff+12], rel1)
	binary.LittleEndian.PutUint32(buf[exidxOff+12:exidxOff+16], 0x1)
	copy(buf[shstrOff:], shstr)

	writeShdr := func(idx int, nameOff, typ, flags, addr, off, size uint32) {
		p := int(shoff) + idx*shdrSize
		binary.LittleEndian.PutUint32(buf[p+0:p+4], nameOff)
		binary.LittleEndian.PutUint32(buf[p+4:p+8], typ)
		binary.LittleEndian.PutUint32(buf[p+8:p+12], flags)
		binary.LittleEndian.PutUint32(buf[p+12:p+16], addr)
		binary.LittleEndian.PutUint32(buf[p+16:p+20], off)
		binary.LittleEndian.PutUint32(buf[p+20:p+24], size)
	}
	writeShdr(1, 1, uint32(elf.SHT_PROGBITS), uint32(elf.SHF_ALLOC|elf.SHF_EXECINSTR), textAddr, textOff, textSize)
	writeShdr(2, 7, 0x70000001, uint32(elf.SHF_ALLOC), exidxAddr, exidxOff, exidxSize)
	writeShdr(3, 18, uint32(elf.SHT_STRTAB), 0, 0, shstrOff, uint32(len(shstr)))

	reader, err := core.NewByteReader("arm-exidx.elf", bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	art, err := Loader{}.Load(context.Background(), reader)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	want := map[uint64]bool{0x1000: false, 0x1020: false}
	for _, addr := range art.Hints.FunctionStarts {
		if _, ok := want[addr]; ok {
			want[addr] = true
		}
	}
	for addr, seen := range want {
		if !seen {
			t.Fatalf("missing .ARM.exidx function start 0x%x in %v", addr, art.Hints.FunctionStarts)
		}
	}
}
