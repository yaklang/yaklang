package elf

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWave4EMBPFRelAddendExtraction(t *testing.T) {
	shstrtab := []byte("\x00.text\x00.data\x00.symtab\x00.strtab\x00.rel.text\x00.shstrtab\x00")
	strtab := []byte("\x00target_data\x00helper_fn\x00")

	// .text:
	// 0x00: lddw r1, 0x00000001_00000020 (opcode 0x18, lo32=0x20 at +4, hi32=0x1 at +12)
	// 0x10: call -1 (opcode 0x85, imm32=-1 at +4 -> addend must be 0!)
	textData := make([]byte, 24)
	textData[0] = 0x18
	textData[1] = 0x01
	binary.LittleEndian.PutUint32(textData[4:8], 0x20)
	binary.LittleEndian.PutUint32(textData[12:16], 0x01)
	textData[16] = 0x85
	binary.LittleEndian.PutUint32(textData[20:24], 0xffffffff)

	dataData := make([]byte, 16)

	var symtab bytes.Buffer
	writeSym := func(name uint32, info byte, shndx uint16, val, size uint64) {
		_ = binary.Write(&symtab, binary.LittleEndian, elf.Sym64{
			Name: name, Info: info, Shndx: shndx, Value: val, Size: size,
		})
	}
	writeSym(0, 0, 0, 0, 0)
	writeSym(1, elf.ST_INFO(elf.STB_GLOBAL, elf.STT_OBJECT), 2, 0x10, 8)
	writeSym(13, elf.ST_INFO(elf.STB_GLOBAL, elf.STT_FUNC), 1, 0x18, 8)

	var rel bytes.Buffer
	writeRel := func(off uint64, symIdx uint32, rtype uint32) {
		_ = binary.Write(&rel, binary.LittleEndian, elf.Rel64{
			Off: off, Info: elf.R_INFO(symIdx, rtype),
		})
	}
	writeRel(0x00, 1, 1)  // R_BPF_64_64
	writeRel(0x10, 2, 10) // R_BPF_64_32

	var buf bytes.Buffer
	ehdrSize := uint64(64)
	buf.Write(make([]byte, ehdrSize))
	place := func(b []byte) (uint64, uint64) {
		off := uint64(buf.Len())
		buf.Write(b)
		for buf.Len()%8 != 0 {
			buf.WriteByte(0)
		}
		return off, uint64(len(b))
	}
	textOff, textSz := place(textData)
	dataOff, dataSz := place(dataData)
	symOff, symSz := place(symtab.Bytes())
	strOff, strSz := place(strtab)
	relOff, relSz := place(rel.Bytes())
	shstrOff, shstrSz := place(shstrtab)

	shoff := uint64(buf.Len())
	shdrs := []elf.Section64{
		{},
		{Name: 1, Type: uint32(elf.SHT_PROGBITS), Flags: uint64(elf.SHF_ALLOC | elf.SHF_EXECINSTR), Off: textOff, Size: textSz, Addralign: 8},
		{Name: 7, Type: uint32(elf.SHT_PROGBITS), Flags: uint64(elf.SHF_ALLOC | elf.SHF_WRITE), Off: dataOff, Size: dataSz, Addralign: 8},
		{Name: 13, Type: uint32(elf.SHT_SYMTAB), Off: symOff, Size: symSz, Link: 4, Info: 1, Addralign: 8, Entsize: 24},
		{Name: 21, Type: uint32(elf.SHT_STRTAB), Off: strOff, Size: strSz, Addralign: 1},
		{Name: 29, Type: uint32(elf.SHT_REL), Off: relOff, Size: relSz, Link: 3, Info: 1, Addralign: 8, Entsize: 16},
		{Name: 39, Type: uint32(elf.SHT_STRTAB), Off: shstrOff, Size: shstrSz, Addralign: 1},
	}
	for _, s := range shdrs {
		_ = binary.Write(&buf, binary.LittleEndian, s)
	}
	out := buf.Bytes()
	var ehdr bytes.Buffer
	_ = binary.Write(&ehdr, binary.LittleEndian, elf.Header64{
		Ident:     [16]byte{0x7f, 'E', 'L', 'F', byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)},
		Type:      uint16(elf.ET_REL),
		Machine:   uint16(elf.EM_BPF),
		Version:   uint32(elf.EV_CURRENT),
		Shoff:     shoff,
		Ehsize:    uint16(ehdrSize),
		Shentsize: 64,
		Shnum:     uint16(len(shdrs)),
		Shstrndx:  6,
	})
	copy(out[:ehdrSize], ehdr.Bytes())

	r, err := core.NewByteReader("bpf_rel.o", bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatal(err)
	}
	art, err := (Loader{}).Load(context.Background(), r)
	if err != nil {
		t.Fatalf("ELF Load failed: %v", err)
	}
	var sawLDDW, sawCall bool
	for _, rel := range art.Image.Relocations {
		switch rel.Type {
		case "R_BPF_64_64":
			sawLDDW = true
			if rel.Addend != 0x0000000100000020 {
				t.Fatalf("R_BPF_64_64 addend = 0x%x, want 0x100000020", rel.Addend)
			}
		case "R_BPF_64_32":
			sawCall = true
			if rel.Addend != 0 {
				t.Fatalf("R_BPF_64_32 call(-1) addend = %d, want 0", rel.Addend)
			}
		}
	}
	if !sawLDDW || !sawCall {
		t.Fatalf("missing BPF relocs: lddw=%v call=%v (got %+v)", sawLDDW, sawCall, art.Image.Relocations)
	}
}

func TestWave4DRelocationTypeNames(t *testing.T) {
	cases := []struct {
		machine elf.Machine
		value   uint32
		want    string
	}{
		{elf.EM_386, 8, "R_386_RELATIVE"},
		{elf.EM_ARM, 23, "R_ARM_RELATIVE"},
		{elf.EM_PPC, 22, "R_PPC_RELATIVE"},
		{elf.EM_PPC64, 22, "R_PPC64_RELATIVE"},
		{elf.EM_S390, 12, "R_390_RELATIVE"},
		{elf.EM_RISCV, 3, "R_RISCV_RELATIVE"},
		{elf.EM_LOONGARCH, 3, "R_LARCH_RELATIVE"},
	}
	for _, tc := range cases {
		if got := elfRelocationTypeName(tc.machine, tc.value); got != tc.want {
			t.Fatalf("elfRelocationTypeName(%v, %d) = %q, want %q", tc.machine, tc.value, got, tc.want)
		}
	}
}
