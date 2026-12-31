package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

// traceWindow is how many bytes are decoded at the requested address. One
// instruction is enough; the window keeps the decoder from reading a section.
const traceWindow = 16

// TraceAddress answers "which instruction contains this address". The engine
// decodes the enclosing function, so a mid-instruction address resolves to the
// whole instruction; the backend only maps the answer into the stable schema.
func nativeTraceAddress(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("trace")
	report.Backend = schema.BackendYaklangReify
	value := strings.TrimSpace(o.Address)
	target, err := strconv.ParseUint(value, 0, 64)
	if err != nil || value == "" {
		report.Fail(schema.CodeUsage, "trace requires --addr 0xADDR or --func NAME --line N")
		return report, nil
	}
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillImageIdentity(report, artifact)

	traced, err := reify.TraceAddressInArtifact(ctx, artifact, target)
	if err != nil {
		if errors.Is(err, reify.ErrTraceUnmapped) {
			report.Fail(schema.CodeAddrUnmapped, "E_ADDR_UNMAPPED: "+err.Error())
			return report, nil
		}
		return report, mapBackendError(err)
	}
	info := &schema.TraceInfo{
		Address: traced.Address, Size: uint64(traced.Size), FileOffset: traced.FileOffset,
		Bytes: instructionHex(traced.Bytes), Text: traced.Text, InstructionID: instructionID(traced.Address),
		Function: &schema.TraceFunction{
			Name: traced.Function.Name, Address: traced.Function.Address,
			Size: traced.Function.Size, Source: traced.Function.Source,
		},
	}
	if section := traceSection(artifact, target); section != nil {
		info.Section = &schema.TraceSectionInfo{
			Name: section.Name, Address: section.VirtualAddress, FileOffset: section.FileOffset,
			Size: section.MemorySize, Executable: section.Executable,
		}
	}
	report.Trace = info
	report.Stats.Total = 1
	report.Stats.Returned = 1
	report.Stats.Limit = 1
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}

// sourceMapInfo converts the engine map into the envelope. Function identity is
// copied from the decoded function when the engine exposes it.
func sourceMapInfo(artifact *core.Artifact, lines []core.SourceMapLine, name string, address uint64) *schema.SourceMapInfo {
	info := &schema.SourceMapInfo{
		Available: len(lines) > 0,
		Function:  &schema.SourceMapSymbol{Name: name, Address: address},
		Lines:     make([]schema.SourceMapLine, 0, len(lines)),
	}
	for _, line := range lines {
		entry := schema.SourceMapLine{
			Line: line.Line, Text: line.Text,
			Instructions: make([]schema.SourceInstruction, 0, len(line.Instructions)),
		}
		for _, location := range line.Instructions {
			entry.Instructions = append(entry.Instructions, sourceInstruction(artifact, location))
		}
		info.Lines = append(info.Lines, entry)
	}
	if !info.Available {
		info.Reason = "engine_empty"
	}
	return info
}

func sourceInstruction(artifact *core.Artifact, location core.InstructionLocation) schema.SourceInstruction {
	section := ""
	if artifact != nil && artifact.Image != nil {
		if found, ok := artifact.Image.SectionAt(location.Address); ok {
			section = found.Name
		}
	}
	return schema.SourceInstruction{
		ID: instructionIDOf(location.ID), Address: location.Address, Size: uint64(location.Size),
		FileOffset: location.FileOffset, Bytes: instructionHex(location.Bytes), Section: section,
	}
}

// instructionID is the surface fallback for a traced address. The engine ID is
// a per-function ordinal; an address has no function context here, so the
// address itself is the stable key.
func instructionID(address uint64) string {
	return fmt.Sprintf("insn_0x%x", address)
}

func instructionIDOf(id core.InstructionID) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatUint(uint64(id), 10)
}

// instructionHex renders the raw encoding as space-separated lowercase hex,
// matching the disassembly bytes field.
func instructionHex(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	parts := make([]string, len(raw))
	for index, value := range raw {
		parts[index] = fmt.Sprintf("%02x", value)
	}
	return strings.Join(parts, " ")
}

func traceSection(artifact *core.Artifact, address uint64) *core.SectionInfo {
	if artifact == nil || artifact.Image == nil {
		return nil
	}
	var selected *core.SectionInfo
	for _, candidate := range artifact.SectionInfos() {
		if address < candidate.VirtualAddress || address-candidate.VirtualAddress >= candidate.MemorySize {
			continue
		}
		// Prefer a section that can supply bytes; a zero-fill section can share
		// addresses with a file-backed one.
		if selected == nil || (candidate.FileSize > 0 && selected.FileSize == 0) {
			copy := candidate
			selected = &copy
		}
	}
	return selected
}

func fillImageIdentity(report *schema.Report, artifact *core.Artifact) {
	if artifact == nil {
		return
	}
	report.Kind = schema.KindNative
	report.Format = string(artifact.Format)
	report.Arch = string(artifact.Target.Architecture)
	report.Bits = artifact.Target.Bits
	report.OS = string(artifact.Target.OS)
	report.ByteOrder = string(artifact.Target.ByteOrder)
}
