package elf

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

type synthELFSym struct {
	name  string
	value uint32
	size  uint32
	bind  elf.SymBind
	typ   elf.SymType
	shndx uint16
}

// buildMinimalARM32ELF constructs a valid 32-bit little-endian EM_ARM ELF image
// with .text, optional .symtab/.strtab, and optional .dynsym/.dynstr.
func buildMinimalARM32ELF(typ elf.Type, entry uint32, textAddr uint32, symtab, dynsym []synthELFSym) []byte {
	const (
		ehdrSize = 52
		shdrSize = 40
	)
	type secSpec struct {
		name      string
		shType    elf.SectionType
		flags     elf.SectionFlag
		addr      uint32
		data      []byte
		link      uint32
		info      uint32
		addralign uint32
		entsize   uint32
	}

	buildStrAndSym := func(syms []synthELFSym) ([]byte, []byte, uint32) {
		var strBuf bytes.Buffer
		strBuf.WriteByte(0)
		var symBuf bytes.Buffer
		// Index 0: STN_UNDEF
		symBuf.Write(make([]byte, 16))
		firstGlobal := uint32(1)
		for i, s := range syms {
			nameOff := uint32(strBuf.Len())
			strBuf.WriteString(s.name)
			strBuf.WriteByte(0)
			if s.bind == elf.STB_LOCAL {
				firstGlobal = uint32(i + 2)
			}
			var entry [16]byte
			binary.LittleEndian.PutUint32(entry[0:4], nameOff)
			binary.LittleEndian.PutUint32(entry[4:8], s.value)
			binary.LittleEndian.PutUint32(entry[8:12], s.size)
			entry[12] = elf.ST_INFO(s.bind, s.typ)
			entry[13] = 0
			binary.LittleEndian.PutUint16(entry[14:16], s.shndx)
			symBuf.Write(entry[:])
		}
		return symBuf.Bytes(), strBuf.Bytes(), firstGlobal
	}

	secs := []secSpec{
		{}, // 0: SHT_NULL
		{
			name:      ".text",
			shType:    elf.SHT_PROGBITS,
			flags:     elf.SHF_ALLOC | elf.SHF_EXECINSTR,
			addr:      textAddr,
			data:      bytes.Repeat([]byte{0x00, 0xbf}, 32), // 64 bytes of Thumb nop
			addralign: 4,
		},
	}

	if len(symtab) > 0 {
		symBytes, strBytes, firstGlobal := buildStrAndSym(symtab)
		strIdx := uint32(len(secs))
		secs = append(secs, secSpec{
			name:      ".strtab",
			shType:    elf.SHT_STRTAB,
			data:      strBytes,
			addralign: 1,
		})
		secs = append(secs, secSpec{
			name:      ".symtab",
			shType:    elf.SHT_SYMTAB,
			data:      symBytes,
			link:      strIdx,
			info:      firstGlobal,
			addralign: 4,
			entsize:   16,
		})
	}
	if len(dynsym) > 0 {
		symBytes, strBytes, firstGlobal := buildStrAndSym(dynsym)
		strIdx := uint32(len(secs))
		secs = append(secs, secSpec{
			name:      ".dynstr",
			shType:    elf.SHT_STRTAB,
			flags:     elf.SHF_ALLOC,
			data:      strBytes,
			addralign: 1,
		})
		secs = append(secs, secSpec{
			name:      ".dynsym",
			shType:    elf.SHT_DYNSYM,
			flags:     elf.SHF_ALLOC,
			data:      symBytes,
			link:      strIdx,
			info:      firstGlobal,
			addralign: 4,
			entsize:   16,
		})
	}

	shstrIdx := uint16(len(secs))
	var shstrBuf bytes.Buffer
	shstrBuf.WriteByte(0)
	nameOffsets := make([]uint32, len(secs)+1)
	for i := 1; i < len(secs); i++ {
		nameOffsets[i] = uint32(shstrBuf.Len())
		shstrBuf.WriteString(secs[i].name)
		shstrBuf.WriteByte(0)
	}
	nameOffsets[len(secs)] = uint32(shstrBuf.Len())
	shstrBuf.WriteString(".shstrtab")
	shstrBuf.WriteByte(0)
	secs = append(secs, secSpec{
		name:      ".shstrtab",
		shType:    elf.SHT_STRTAB,
		data:      shstrBuf.Bytes(),
		addralign: 1,
	})

	var out bytes.Buffer
	out.Write(make([]byte, ehdrSize))

	offsets := make([]uint32, len(secs))
	for i := 1; i < len(secs); i++ {
		for out.Len()%4 != 0 {
			out.WriteByte(0)
		}
		offsets[i] = uint32(out.Len())
		out.Write(secs[i].data)
	}
	for out.Len()%4 != 0 {
		out.WriteByte(0)
	}
	shoff := uint32(out.Len())

	for i, s := range secs {
		var sh [shdrSize]byte
		binary.LittleEndian.PutUint32(sh[0:4], nameOffsets[i])
		binary.LittleEndian.PutUint32(sh[4:8], uint32(s.shType))
		binary.LittleEndian.PutUint32(sh[8:12], uint32(s.flags))
		binary.LittleEndian.PutUint32(sh[12:16], s.addr)
		binary.LittleEndian.PutUint32(sh[16:20], offsets[i])
		binary.LittleEndian.PutUint32(sh[20:24], uint32(len(s.data)))
		binary.LittleEndian.PutUint32(sh[24:28], s.link)
		binary.LittleEndian.PutUint32(sh[28:32], s.info)
		binary.LittleEndian.PutUint32(sh[32:36], s.addralign)
		binary.LittleEndian.PutUint32(sh[36:40], s.entsize)
		out.Write(sh[:])
	}

	raw := out.Bytes()
	// ELF header
	copy(raw[0:4], []byte{0x7f, 'E', 'L', 'F'})
	raw[4] = byte(elf.ELFCLASS32)
	raw[5] = byte(elf.ELFDATA2LSB)
	raw[6] = byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(raw[16:18], uint16(typ))
	binary.LittleEndian.PutUint16(raw[18:20], uint16(elf.EM_ARM))
	binary.LittleEndian.PutUint32(raw[20:24], uint32(elf.EV_CURRENT))
	binary.LittleEndian.PutUint32(raw[24:28], entry)
	binary.LittleEndian.PutUint32(raw[32:36], shoff)
	binary.LittleEndian.PutUint16(raw[40:42], ehdrSize)
	binary.LittleEndian.PutUint16(raw[46:48], shdrSize)
	binary.LittleEndian.PutUint16(raw[48:50], uint16(len(secs)))
	binary.LittleEndian.PutUint16(raw[50:52], shstrIdx)
	return raw
}

func TestARMModeETRelAndEntrylessELF(t *testing.T) {
	cases := []struct {
		name     string
		typ      elf.Type
		entry    uint32
		textAddr uint32
		symtab   []synthELFSym
		dynsym   []synthELFSym
		wantMode string
	}{
		{
			name: "et_rel_thumb_ko_odd_funcs_and_dollar_t",
			typ:  elf.ET_REL,
			symtab: []synthELFSym{
				{name: "$t", value: 0x0, bind: elf.STB_LOCAL, typ: elf.STT_NOTYPE, shndx: 1},
				{name: "$t.1", value: 0x20, bind: elf.STB_LOCAL, typ: elf.STT_NOTYPE, shndx: 1},
				{name: "$d", value: 0x18, bind: elf.STB_LOCAL, typ: elf.STT_NOTYPE, shndx: 1},
				{name: "BASE_ModInit", value: 0x1, size: 16, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
				{name: "BASE_Ioctl", value: 0x21, size: 24, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
			},
			wantMode: "thumb",
		},
		{
			name: "et_rel_arm_ko_even_funcs_and_dollar_a",
			typ:  elf.ET_REL,
			symtab: []synthELFSym{
				{name: "$a", value: 0x0, bind: elf.STB_LOCAL, typ: elf.STT_NOTYPE, shndx: 1},
				{name: "arm_init", value: 0x0, size: 16, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
				{name: "arm_ioctl", value: 0x10, size: 16, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
			},
			wantMode: "arm",
		},
		{
			name: "et_rel_thumb_mapping_symbols_only",
			typ:  elf.ET_REL,
			symtab: []synthELFSym{
				{name: "$t", value: 0x0, bind: elf.STB_LOCAL, typ: elf.STT_NOTYPE, shndx: 1},
				{name: "asm_entry", value: 0x0, bind: elf.STB_GLOBAL, typ: elf.STT_NOTYPE, shndx: 1},
			},
			wantMode: "thumb",
		},
		{
			name: "et_rel_mixed_equal_unique_funcs_with_thumb_alias_stays_arm",
			typ:  elf.ET_REL,
			symtab: []synthELFSym{
				{name: "$a", value: 0x0, bind: elf.STB_LOCAL, typ: elf.STT_NOTYPE, shndx: 1},
				{name: "$t", value: 0x8, bind: elf.STB_LOCAL, typ: elf.STT_NOTYPE, shndx: 1},
				{name: "arm_func", value: 0x0, size: 8, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
				{name: "thumb_func", value: 0x9, size: 4, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
				{name: "thumb_alias", value: 0x9, size: 4, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
			},
			wantMode: "arm",
		},
		{
			name:     "et_dyn_entry_zero_stripped_dynsym_thumb",
			typ:      elf.ET_DYN,
			textAddr: 0x1000,
			dynsym: []synthELFSym{
				{name: "lib_fn1", value: 0x1001, size: 16, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
				{name: "lib_fn2", value: 0x1011, size: 16, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
			},
			wantMode: "thumb",
		},
		{
			name:     "et_exec_even_entry_stays_arm_even_with_thumb_syms",
			typ:      elf.ET_EXEC,
			entry:    0x1000,
			textAddr: 0x1000,
			symtab: []synthELFSym{
				{name: "$t", value: 0x1010, bind: elf.STB_LOCAL, typ: elf.STT_NOTYPE, shndx: 1},
				{name: "thumb_helper", value: 0x1011, size: 16, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
			},
			wantMode: "arm",
		},
		{
			name:     "et_exec_odd_entry_is_thumb",
			typ:      elf.ET_EXEC,
			entry:    0x1001,
			textAddr: 0x1000,
			wantMode: "thumb",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := buildMinimalARM32ELF(tc.typ, tc.entry, tc.textAddr, tc.symtab, tc.dynsym)
			reader, err := core.NewByteReader(tc.name, bytes.NewReader(raw), int64(len(raw)))
			if err != nil {
				t.Fatal(err)
			}
			_, target, _, _, _, err := inspectELF(reader, core.LoadOptions{})
			if err != nil {
				t.Fatalf("inspectELF failed: %v", err)
			}
			if target.Mode != tc.wantMode {
				t.Fatalf("target.Mode = %q, want %q", target.Mode, tc.wantMode)
			}
		})
	}
}

func TestARMSymbolDedupAcrossSymtabAndDynsymPreservesThumbBit(t *testing.T) {
	raw := buildMinimalARM32ELF(
		elf.ET_EXEC,
		0x56001,
		0x56000,
		[]synthELFSym{
			{name: "ovdProbeByval", value: 0x5600c, size: 0, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
			{name: "thumbBoth", value: 0x56021, size: 12, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
			{name: "thumb_func", value: 0x56031, size: 8, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
			{name: "thumb_alias", value: 0x56031, size: 8, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
		},
		[]synthELFSym{
			{name: "ovdProbeByval", value: 0x5600d, size: 16, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
			{name: "thumbBoth", value: 0x56020, size: 12, bind: elf.STB_GLOBAL, typ: elf.STT_FUNC, shndx: 1},
		},
	)
	reader, err := core.NewByteReader("arm_dedup", bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	image, _, _, _, _, err := inspectELF(reader, core.LoadOptions{})
	if err != nil {
		t.Fatalf("inspectELF failed: %v", err)
	}
	counts := make(map[string]int)
	byName := make(map[string]sym.Symbol)
	for _, s := range image.Symbols {
		counts[s.Name]++
		byName[s.Name] = s
	}
	for _, name := range []string{"ovdProbeByval", "thumbBoth", "thumb_func", "thumb_alias"} {
		if counts[name] != 1 {
			t.Fatalf("symbol %q appeared %d times, want 1 (all=%+v)", name, counts[name], image.Symbols)
		}
	}
	if byName["ovdProbeByval"].Address != 0x5600d || byName["ovdProbeByval"].Size != 16 {
		t.Fatalf("ovdProbeByval = %+v, want Address=0x5600d Size=16", byName["ovdProbeByval"])
	}
	if byName["thumbBoth"].Address != 0x56021 {
		t.Fatalf("thumbBoth = %+v, want Address=0x56021", byName["thumbBoth"])
	}
	if byName["thumb_func"].Address != 0x56031 || byName["thumb_alias"].Address != 0x56031 {
		t.Fatalf("aliases = (%+v, %+v), want both at 0x56031", byName["thumb_func"], byName["thumb_alias"])
	}
}
