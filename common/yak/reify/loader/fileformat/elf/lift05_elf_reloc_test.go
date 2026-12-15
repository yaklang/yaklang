package elf

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func buildMinimalELF64Rel(t *testing.T) []byte {
	t.Helper()
	// Sections:
	// 0: SHT_NULL
	// 1: .text (SHF_ALLOC|SHF_EXECINSTR, 32 bytes)
	// 2: .data (SHF_ALLOC|SHF_WRITE, 16 bytes)
	// 3: .symtab
	// 4: .strtab
	// 5: .rela.text (Info=1, Link=3)
	// 6: .shstrtab
	shstrtab := []byte("\x00.text\x00.data\x00.symtab\x00.strtab\x00.rela.text\x00.shstrtab\x00")
	strtab := []byte("\x00defined_obj\x00undef_ext\x00")
	textData := make([]byte, 32)
	dataData := make([]byte, 16)

	var symtab bytes.Buffer
	writeSym := func(name uint32, info byte, shndx uint16, val, size uint64) {
		_ = binary.Write(&symtab, binary.LittleEndian, elf.Sym64{
			Name: name, Info: info, Shndx: shndx, Value: val, Size: size,
		})
	}
	writeSym(0, 0, 0, 0, 0)                                           // 0: NULL
	writeSym(1, elf.ST_INFO(elf.STB_GLOBAL, elf.STT_OBJECT), 2, 4, 4) // 1: defined_obj at .data+4
	writeSym(13, elf.ST_INFO(elf.STB_GLOBAL, elf.STT_FUNC), 0, 0, 0)  // 2: undef_ext (SHN_UNDEF)

	var rela bytes.Buffer
	writeRela := func(off uint64, symIdx uint32, rtype uint32, addend int64) {
		_ = binary.Write(&rela, binary.LittleEndian, elf.Rela64{
			Off: off, Info: elf.R_INFO(symIdx, rtype), Addend: addend,
		})
	}
	writeRela(0x03, 1, uint32(elf.R_X86_64_PC32), -4)      // resolved defined_obj
	writeRela(0x0b, 2, uint32(elf.R_X86_64_PLT32), -4)     // unresolved undef_ext
	writeRela(0x13, 1, uint32(elf.R_X86_64_GOTPCRELX), -4) // GOT slot unresolved in ET_REL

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
	relaOff, relaSz := place(rela.Bytes())
	shstrOff, shstrSz := place(shstrtab)

	shoff := uint64(buf.Len())
	shdrs := []elf.Section64{
		{}, // 0: NULL
		{Name: 1, Type: uint32(elf.SHT_PROGBITS), Flags: uint64(elf.SHF_ALLOC | elf.SHF_EXECINSTR), Off: textOff, Size: textSz, Addralign: 16},
		{Name: 7, Type: uint32(elf.SHT_PROGBITS), Flags: uint64(elf.SHF_ALLOC | elf.SHF_WRITE), Off: dataOff, Size: dataSz, Addralign: 8},
		{Name: 13, Type: uint32(elf.SHT_SYMTAB), Off: symOff, Size: symSz, Link: 4, Info: 1, Addralign: 8, Entsize: 24},
		{Name: 21, Type: uint32(elf.SHT_STRTAB), Off: strOff, Size: strSz, Addralign: 1},
		{Name: 29, Type: uint32(elf.SHT_RELA), Off: relaOff, Size: relaSz, Link: 3, Info: 1, Addralign: 8, Entsize: 24},
		{Name: 40, Type: uint32(elf.SHT_STRTAB), Off: shstrOff, Size: shstrSz, Addralign: 1},
	}
	for _, s := range shdrs {
		_ = binary.Write(&buf, binary.LittleEndian, s)
	}
	out := buf.Bytes()
	var ehdr bytes.Buffer
	hdr := elf.Header64{
		Ident:     [16]byte{0x7f, 'E', 'L', 'F', byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)},
		Type:      uint16(elf.ET_REL),
		Machine:   uint16(elf.EM_X86_64),
		Version:   uint32(elf.EV_CURRENT),
		Shoff:     shoff,
		Ehsize:    uint16(ehdrSize),
		Shentsize: 64,
		Shnum:     uint16(len(shdrs)),
		Shstrndx:  6,
	}
	_ = binary.Write(&ehdr, binary.LittleEndian, hdr)
	copy(out[:ehdrSize], ehdr.Bytes())
	return out
}

func TestLift05ELFRelocatableStates(t *testing.T) {
	raw := buildMinimalELF64Rel(t)
	r, err := core.NewByteReader("rel.o", bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	art, err := (Loader{}).Load(context.Background(), r)
	if err != nil {
		t.Fatalf("ELF Load failed: %v", err)
	}
	if len(art.Image.Relocations) != 3 {
		t.Fatalf("got %d relocations, want 3: %+v", len(art.Image.Relocations), art.Image.Relocations)
	}
	r0 := art.Image.Relocations[0]
	if r0.State != core.RelocStateResolved || !r0.IsResolved() || r0.Symbol != "defined_obj" || r0.Section != ".text" || r0.Width != 4 || r0.Addend != -4 {
		t.Fatalf("rel[0] = %+v, want resolved PC32 on .text width 4 addend -4", r0)
	}
	r1 := art.Image.Relocations[1]
	if r1.State != core.RelocStateUnresolved || r1.IsResolved() || r1.Symbol != "undef_ext" || r1.Type != "R_X86_64_PLT32" {
		t.Fatalf("rel[1] = %+v, want unresolved PLT32 for undef_ext", r1)
	}
	r2 := art.Image.Relocations[2]
	if r2.State != core.RelocStateUnresolved || r2.IsResolved() || r2.Type != "R_X86_64_GOTPCRELX" {
		t.Fatalf("rel[2] = %+v, want unresolved GOTPCRELX in ET_REL", r2)
	}
}
