package pe

import (
	"bytes"
	"context"
	"debug/pe"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestPELoadRecoversBadRelocsAndOverflowingImageBase(t *testing.T) {
	raw := fixture(t, fixtureOptions{})
	// Corrupt OptionalHeader64.ImageBase to 0xfffffffffffffff8 so ImageBase + RVA overflows.
	peOff := int(binary.LittleEndian.Uint32(raw[0x3c:]))
	optOff := peOff + 24
	binary.LittleEndian.PutUint64(raw[optOff+24:], 0xfffffffffffffff8)
	// Corrupt section[0].NumberOfRelocations to a large count with PointerToRelocations = 0.
	optSz := int(binary.LittleEndian.Uint16(raw[peOff+20:]))
	sec0 := optOff + optSz
	binary.LittleEndian.PutUint32(raw[sec0+24:], 0)
	binary.LittleEndian.PutUint16(raw[sec0+32:], 18432)

	artifact, err := (Loader{}).Load(context.Background(), newReader(t, raw))
	if err != nil {
		t.Fatalf("Load failed instead of recovering: %v", err)
	}
	if artifact.Target.Architecture != core.ArchAMD64 || artifact.Target.Bits != 64 {
		t.Fatalf("unexpected target: %+v", artifact.Target)
	}
	if artifact.Image.Base != 0 {
		t.Fatalf("expected fallback base 0, got 0x%x", artifact.Image.Base)
	}
	if len(artifact.Image.Sections) == 0 {
		t.Fatal("expected sections to be preserved")
	}
	var sawHeaderDiag, sawOverflowDiag bool
	for _, d := range artifact.Diagnostics {
		switch d.Code {
		case "pe-malformed-header-recovered":
			sawHeaderDiag = true
		case "pe-address-overflow":
			sawOverflowDiag = true
		}
	}
	if !sawHeaderDiag || !sawOverflowDiag {
		t.Fatalf("expected recovery diagnostics, got %+v", artifact.Diagnostics)
	}
}

func buildRTTITestPE(t *testing.T, is64 bool) ([]byte, uint64) {
	t.Helper()
	const (
		rawSize   = 0x800
		textRVA   = 0x1000
		textOff   = 0x200
		textSize  = 0x100
		rdataRVA  = 0x2000
		rdataOff  = 0x400
		rdataSize = 0x100
		dataRVA   = 0x3000
		dataOff   = 0x600
		dataSize  = 0x100
	)
	raw := make([]byte, rawSize)
	copy(raw, "MZ")
	binary.LittleEndian.PutUint32(raw[0x3c:], 0x80)
	var base uint64 = 0x400000
	var machine uint16 = pe.IMAGE_FILE_MACHINE_I386
	if is64 {
		base = 0x140000000
		machine = pe.IMAGE_FILE_MACHINE_AMD64
	}
	methodVA := base + textRVA + 0x20
	colRVA := uint32(rdataRVA + 0x40)
	colVA := base + uint64(colRVA)

	// .text: ret at +0x20
	raw[textOff+0x20] = 0xc3
	// .data: TypeDescriptor for .?AUSample@@ (name at +16 on PE64, +8 on PE32)
	nameOff := 8
	if is64 {
		nameOff = 16
	}
	copy(raw[dataOff+nameOff:], ".?AUSample@@\x00")
	// .rdata: RTTICompleteObjectLocator at +0x40, vtable at +0x08 (col ptr at +0x00 on PE64 / +0x00 on PE32)
	if is64 {
		binary.LittleEndian.PutUint32(raw[rdataOff+0x40:], 1)
		binary.LittleEndian.PutUint32(raw[rdataOff+0x4c:], dataRVA)
		binary.LittleEndian.PutUint32(raw[rdataOff+0x54:], colRVA)
		binary.LittleEndian.PutUint64(raw[rdataOff+0x00:], colVA)
		binary.LittleEndian.PutUint64(raw[rdataOff+0x08:], methodVA)
	} else {
		binary.LittleEndian.PutUint32(raw[rdataOff+0x40:], 0)
		binary.LittleEndian.PutUint32(raw[rdataOff+0x4c:], uint32(base)+dataRVA)
		binary.LittleEndian.PutUint32(raw[rdataOff+0x50:], uint32(base)+rdataRVA+0x80)
		binary.LittleEndian.PutUint32(raw[rdataOff+0x00:], uint32(colVA))
		binary.LittleEndian.PutUint32(raw[rdataOff+0x04:], uint32(methodVA))
	}

	var sections []pe.SectionHeader32
	addSec := func(name string, rva, off, size, ch uint32) {
		var h pe.SectionHeader32
		copy(h.Name[:], name)
		h.VirtualSize, h.VirtualAddress, h.SizeOfRawData, h.PointerToRawData, h.Characteristics = size, rva, size, off, ch
		sections = append(sections, h)
	}
	addSec(".text", textRVA, textOff, textSize, 0x60000020)
	addSec(".rdata", rdataRVA, rdataOff, rdataSize, 0x40000040)
	addSec(".data", dataRVA, dataOff, dataSize, 0xc0000040)

	var optBytes bytes.Buffer
	if is64 {
		opt := pe.OptionalHeader64{
			Magic: 0x20b, ImageBase: base, AddressOfEntryPoint: textRVA,
			SectionAlignment: 0x1000, FileAlignment: 0x200, SizeOfImage: 0x4000, SizeOfHeaders: 0x200,
			Subsystem: pe.IMAGE_SUBSYSTEM_WINDOWS_CUI, NumberOfRvaAndSizes: 16,
		}
		writeValue(t, &optBytes, opt)
	} else {
		opt := pe.OptionalHeader32{
			Magic: 0x10b, ImageBase: uint32(base), AddressOfEntryPoint: textRVA,
			SectionAlignment: 0x1000, FileAlignment: 0x200, SizeOfImage: 0x4000, SizeOfHeaders: 0x200,
			Subsystem: pe.IMAGE_SUBSYSTEM_WINDOWS_CUI, NumberOfRvaAndSizes: 16,
		}
		writeValue(t, &optBytes, opt)
	}
	var hdr bytes.Buffer
	hdr.WriteString("PE\x00\x00")
	writeValue(t, &hdr, pe.FileHeader{
		Machine: machine, NumberOfSections: uint16(len(sections)),
		SizeOfOptionalHeader: uint16(optBytes.Len()), Characteristics: 0x0022,
	})
	hdr.Write(optBytes.Bytes())
	for _, s := range sections {
		writeValue(t, &hdr, s)
	}
	copy(raw[0x80:], hdr.Bytes())
	return raw, methodVA
}

func TestPEMSVCRTTISeedsVtableMethods(t *testing.T) {
	for _, is64 := range []bool{false, true} {
		name := "pe32"
		if is64 {
			name = "pe64"
		}
		t.Run(name, func(t *testing.T) {
			raw, wantMethod := buildRTTITestPE(t, is64)
			art, err := (Loader{}).Load(context.Background(), newReader(t, raw))
			if err != nil {
				t.Fatalf("Load failed: %v", err)
			}
			found := false
			for _, addr := range art.Hints.FunctionStarts {
				if addr == wantMethod {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected RTTI vtable method 0x%x in FunctionStarts %v", wantMethod, art.Hints.FunctionStarts)
			}
		})
	}
}
