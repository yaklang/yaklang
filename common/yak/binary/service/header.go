package service

import (
	"bufio"
	"debug/elf"
	"encoding/binary"
	"io"
	"os"

	"github.com/yaklang/yaklang/common/yak/reify/core"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

// fillEntryAndELFHeader records the loader entry and the ELF e_* fields. The
// header is read from the file, not inferred from sections, so the numbers are
// the on-disk header values a caller can verify independently.
func fillEntryAndELFHeader(report *schema.Report, artifact *core.Artifact) {
	if report == nil || artifact == nil || artifact.Image == nil {
		return
	}
	if entry := artifact.Image.Entry; entry != nil {
		info := &schema.EntryInfo{Address: *entry, Source: "image_header"}
		if section, ok := artifact.Image.SectionAt(*entry); ok {
			info.Section = section.Name
			if *entry >= section.VirtualAddress {
				info.FileOffset = section.FileOffset + (*entry - section.VirtualAddress)
			}
		}
		report.Entry = info
		report.EntryPoint = *entry
	}
	if artifact.Format != core.FormatELF {
		return
	}
	path := artifact.Origin.Name
	if path == "" {
		return
	}
	file, err := elf.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	header := &schema.ELFHeader{
		Class: file.Class.String(), Data: file.Data.String(),
		Type: file.Type.String(), Machine: file.Machine.String(), Entry: file.Entry,
	}
	raw := make([]byte, 64)
	fileHandle, readErr := os.Open(path)
	if readErr == nil {
		_, _ = io.ReadFull(fileHandle, raw)
		_ = fileHandle.Close()
	}
	if readErr == nil && len(raw) >= 52 {
		var order binary.ByteOrder = binary.LittleEndian
		if file.Data == elf.ELFDATA2MSB {
			order = binary.BigEndian
		}
		header.Flags = uint64(order.Uint32(raw[36:40]))
		header.EHSize = uint64(order.Uint16(raw[40:42]))
		header.PHEntSize = uint64(order.Uint16(raw[42:44]))
		header.PHNum = uint64(order.Uint16(raw[44:46]))
		header.SHEntSize = uint64(order.Uint16(raw[46:48]))
		header.SHNum = uint64(order.Uint16(raw[48:50]))
		header.SHStrNdx = uint64(order.Uint16(raw[50:52]))
		if file.Class == elf.ELFCLASS64 && len(raw) >= 64 {
			header.Entry = order.Uint64(raw[24:32])
			header.PHOff = order.Uint64(raw[32:40])
			header.SHOff = order.Uint64(raw[40:48])
			header.Flags = uint64(order.Uint32(raw[48:52]))
			header.EHSize = uint64(order.Uint16(raw[52:54]))
			header.PHEntSize = uint64(order.Uint16(raw[54:56]))
			header.PHNum = uint64(order.Uint16(raw[56:58]))
			header.SHEntSize = uint64(order.Uint16(raw[58:60]))
			header.SHNum = uint64(order.Uint16(raw[60:62]))
			header.SHStrNdx = uint64(order.Uint16(raw[62:64]))
		} else if file.Class == elf.ELFCLASS32 && len(raw) >= 52 {
			header.Entry = uint64(order.Uint32(raw[24:28]))
			header.PHOff = uint64(order.Uint32(raw[28:32]))
			header.SHOff = uint64(order.Uint32(raw[32:36]))
		}
	}
	report.ELFHeader = header
	if report.Command == "detect" {
		fillELFIdentity(report, file)
	}
}

func fillELFIdentity(report *schema.Report, file *elf.File) {
	stripped := file.SectionByType(elf.SHT_SYMTAB) == nil
	report.Stripped = &stripped
	var interpreter string
	for _, prog := range file.Progs {
		if prog.Type != elf.PT_INTERP {
			continue
		}
		// Read only the NUL-terminated name in the segment, never a path from
		// .interp or a debug file. Bound reads even for a corrupt p_filesz.
		name, err := bufio.NewReaderSize(prog.Open(), 4096).ReadSlice(0)
		if err != nil || len(name) < 2 {
			report.AddDiagnostic("warning", "invalid_interp", "PT_INTERP has no nonempty NUL-terminated path within 4096 bytes")
			return
		}
		interpreter = string(name[:len(name)-1])
		break
	}
	report.Interpreter = &interpreter
}
