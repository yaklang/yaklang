package asm2lowir

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/ehframe"
)

type artifactEHIndex struct {
	fdesByStart map[uint64]ehframe.Entry
	allFDEs     []ehframe.Entry
	hasEHFrame  bool
	fdesSorted  bool
}

func buildArtifactEHIndex(artifact *core.Artifact) *artifactEHIndex {
	idx := &artifactEHIndex{}
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		return idx
	}
	var order binary.ByteOrder = binary.LittleEndian
	if artifact.Target.ByteOrder == core.BigEndian {
		order = binary.BigEndian
	}
	ptrSize := int(artifact.Target.Bits / 8)
	if ptrSize != 4 && ptrSize != 8 {
		ptrSize = 8
	}
	var sec *core.Section
	var unwindSec *core.Section
	textBase := uint64(0)
	hasTextBase := false
	for i := range artifact.Image.Sections {
		s := &artifact.Image.Sections[i]
		if s.Name == ".eh_frame" || s.Name == "__TEXT,__eh_frame" {
			sec = s
		}
		if s.Name == "__TEXT,__unwind_info" {
			unwindSec = s
		}
		if strings.HasPrefix(s.Name, "__TEXT,") && s.FileSize > 0 && s.VirtualAddress >= s.FileOffset {
			base := s.VirtualAddress - s.FileOffset
			if !hasTextBase || base < textBase {
				textBase = base
				hasTextBase = true
			}
		}
	}
	install := func(data []byte, address uint64) bool {
		if len(data) == 0 {
			return false
		}
		entries := ehframe.EntriesWithOrder(data, address, order, ptrSize)
		if len(entries) == 0 {
			return false
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Location < entries[j].Location })
		idx.hasEHFrame = true
		idx.allFDEs = entries
		idx.fdesSorted = true
		idx.fdesByStart = make(map[uint64]ehframe.Entry, len(entries))
		for _, e := range entries {
			idx.fdesByStart[e.Location] = e
		}
		return true
	}
	if artifact.Hints != nil && len(artifact.Hints.EHFrame) > 0 {
		if install(artifact.Hints.EHFrame, artifact.Hints.EHFrameAddr) {
			return idx
		}
	}
	if sec != nil && sec.FileSize > 0 {
		data, err := artifact.Reader.Bytes(sec.FileOffset, sec.FileSize)
		if err == nil && len(data) > 0 {
			if install(data, sec.VirtualAddress) {
				return idx
			}
		}
	}
	if unwindSec != nil && unwindSec.FileSize >= 28 && hasTextBase {
		data, err := artifact.Reader.Bytes(unwindSec.FileOffset, unwindSec.FileSize)
		if err == nil && len(data) >= 28 {
			entries := parseMachOCompactUnwindLSDA(data, textBase, order)
			if len(entries) > 0 {
				sort.Slice(entries, func(i, j int) bool { return entries[i].Location < entries[j].Location })
				idx.hasEHFrame = true
				idx.allFDEs = entries
				idx.fdesSorted = true
				idx.fdesByStart = make(map[uint64]ehframe.Entry, len(entries))
				for _, e := range entries {
					idx.fdesByStart[e.Location] = e
				}
			}
		}
	}
	return idx
}

func parseMachOCompactUnwindLSDA(data []byte, textBase uint64, order binary.ByteOrder) []ehframe.Entry {
	if len(data) < 28 {
		return nil
	}
	version := order.Uint32(data[0:4])
	indexOff := uint64(order.Uint32(data[20:24]))
	indexCount := uint64(order.Uint32(data[24:28]))
	if version != 1 || indexCount < 2 || indexCount > 1<<20 {
		return nil
	}
	if indexOff > uint64(len(data)) || indexCount*12 > uint64(len(data))-indexOff {
		return nil
	}
	var out []ehframe.Entry
	for i := uint64(0); i+1 < indexCount; i++ {
		e0 := indexOff + i*12
		e1 := indexOff + (i+1)*12
		lsdaStart := uint64(order.Uint32(data[e0+8 : e0+12]))
		lsdaEnd := uint64(order.Uint32(data[e1+8 : e1+12]))
		if lsdaEnd <= lsdaStart || lsdaStart > uint64(len(data)) || lsdaEnd > uint64(len(data)) {
			continue
		}
		for pos := lsdaStart; pos+8 <= lsdaEnd; pos += 8 {
			funcOff := uint64(order.Uint32(data[pos : pos+4]))
			lsdaOff := uint64(order.Uint32(data[pos+4 : pos+8]))
			if lsdaOff == 0 {
				continue
			}
			out = append(out, ehframe.Entry{
				Location: textBase + funcOff,
				LSDA:     textBase + lsdaOff,
			})
		}
	}
	return out
}

func (idx *artifactEHIndex) lookupFDE(address uint64) (ehframe.Entry, bool) {
	if idx == nil || !idx.hasEHFrame {
		return ehframe.Entry{}, false
	}
	if e, ok := idx.fdesByStart[address]; ok {
		return e, true
	}
	if len(idx.allFDEs) == 0 {
		return ehframe.Entry{}, false
	}
	if !idx.fdesSorted {
		sort.Slice(idx.allFDEs, func(i, j int) bool { return idx.allFDEs[i].Location < idx.allFDEs[j].Location })
		idx.fdesSorted = true
	}
	pos := sort.Search(len(idx.allFDEs), func(i int) bool { return idx.allFDEs[i].Location > address })
	for i := pos - 1; i >= 0; i-- {
		e := idx.allFDEs[i]
		if e.Range > 0 && address-e.Location < e.Range {
			return e, true
		}
		if pos-1-i > 8 {
			break
		}
	}
	return ehframe.Entry{}, false
}

// resolveFunctionExceptions parses the .gcc_except_table LSDA referenced by a
// function's .eh_frame FDE (if any), resolves RTTI type_info symbol names, and
// returns the exception regions plus any diagnostic when LSDA recovery fails.
func resolveFunctionExceptions(
	artifact *core.Artifact,
	ehIdx *artifactEHIndex,
	funcAddr uint64,
) ([]core.ExceptionRegion, *core.Diagnostic) {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil || ehIdx == nil {
		return nil, nil
	}
	fde, ok := ehIdx.lookupFDE(funcAddr)
	if !ok || fde.LSDA == 0 {
		return nil, nil
	}
	sec, ok := artifact.Image.SectionAt(fde.LSDA)
	if !ok || sec.FileSize == 0 || fde.LSDA < sec.VirtualAddress {
		d := core.Diagnostic{
			Code:    "eh-lsda-unmapped",
			Message: fmt.Sprintf("function at 0x%x references LSDA at 0x%x outside mapped sections", funcAddr, fde.LSDA),
		}
		return nil, &d
	}
	delta := fde.LSDA - sec.VirtualAddress
	if delta >= sec.FileSize {
		d := core.Diagnostic{
			Code:    "eh-lsda-unmapped",
			Message: fmt.Sprintf("function at 0x%x LSDA 0x%x exceeds section %s file size", funcAddr, fde.LSDA, sec.Name),
		}
		return nil, &d
	}
	avail := sec.FileSize - delta
	if avail > 64<<10 {
		avail = 64 << 10
	}
	lsdaBytes, err := artifact.Reader.Bytes(sec.FileOffset+delta, avail)
	if err != nil || len(lsdaBytes) == 0 {
		d := core.Diagnostic{
			Code:    "eh-lsda-read-error",
			Message: fmt.Sprintf("function at 0x%x failed reading LSDA at 0x%x: %v", funcAddr, fde.LSDA, err),
		}
		return nil, &d
	}
	var order binary.ByteOrder = binary.LittleEndian
	if artifact.Target.ByteOrder == core.BigEndian {
		order = binary.BigEndian
	}
	ptrSize := int(artifact.Target.Bits / 8)
	if ptrSize != 4 && ptrSize != 8 {
		ptrSize = 8
	}
	readIndirect := func(addr uint64) (uint64, bool) {
		for _, rel := range artifact.Image.RelocationsInRange(addr, addr+1) {
			if rel.Address == addr && rel.IsResolved() {
				return rel.Value, true
			}
		}
		reg, err := artifact.RegionAt(addr, uint64(ptrSize))
		if err != nil {
			return 0, false
		}
		raw, err := artifact.Reader.Bytes(reg.Offset, uint64(ptrSize))
		if err != nil || len(raw) < ptrSize {
			return 0, false
		}
		if ptrSize == 4 {
			return uint64(order.Uint32(raw)), true
		}
		return order.Uint64(raw), true
	}
	table, err := ehframe.ParseLSDA(lsdaBytes, fde.LSDA, fde.Location, order, ptrSize, readIndirect)
	if err != nil {
		d := core.Diagnostic{
			Code:    "eh-lsda-malformed",
			Message: fmt.Sprintf("function at 0x%x LSDA at 0x%x could not be decoded: %v", funcAddr, fde.LSDA, err),
		}
		return nil, &d
	}
	resolveTypeName := func(addr uint64) string {
		if addr == 0 {
			return ""
		}
		for _, s := range artifact.Image.SymbolsAt(addr) {
			if s.Name != "" {
				return s.Name
			}
		}
		for _, rel := range artifact.Image.RelocationsInRange(addr, addr+1) {
			if rel.Address == addr && rel.Symbol != "" {
				return rel.Symbol
			}
		}
		return fmt.Sprintf("typeinfo_0x%x", addr)
	}
	regions := make([]core.ExceptionRegion, 0, len(table.CallSites))
	for _, cs := range table.CallSites {
		reg := core.ExceptionRegion{
			Start:      cs.Start,
			End:        cs.End,
			LandingPad: cs.LandingPad,
			Actions:    make([]core.ExceptionAction, 0, len(cs.Actions)),
		}
		for _, a := range cs.Actions {
			reg.Actions = append(reg.Actions, core.ExceptionAction{
				TypeFilter:  a.TypeFilter,
				TypeAddress: a.TypeAddress,
				TypeName:    resolveTypeName(a.TypeAddress),
				IsCleanup:   a.IsCleanup,
				IsCatchAll:  a.IsCatchAll,
			})
		}
		regions = append(regions, reg)
	}
	return regions, nil
}

// diagnoseMissingExceptionTable emits an explicit structured diagnostic when a
// function invokes C++ exception unwinding primitives (__cxa_begin_catch,
// _Unwind_Resume, __cxa_rethrow) but has no recoverable LSDA exception table.
func diagnoseMissingExceptionTable(artifact *core.Artifact, fn *core.Function) *core.Diagnostic {
	if fn == nil || len(fn.Exceptions) > 0 {
		return nil
	}
	for _, blk := range fn.Blocks {
		for _, ins := range blk.Instructions {
			if ins.Kind != core.OpCall || len(ins.Operands) == 0 {
				continue
			}
			callee := ""
			switch ins.Operands[0].Kind {
			case core.OperandSymbol:
				callee = ins.Operands[0].Name
			case core.OperandConstant:
				if artifact != nil && artifact.Image != nil {
					if addr, err := core.ReadLiteral(ins.Operands[0].Literal, ins.Operands[0].Type.Bits); err == nil {
						for _, s := range artifact.Image.SymbolsAt(addr) {
							if s.Name != "" {
								callee = s.Name
								break
							}
						}
					}
				}
			}
			if at := strings.IndexByte(callee, '@'); at >= 0 {
				callee = callee[:at]
			}
			switch callee {
			case "__cxa_begin_catch", "__cxa_end_catch", "_Unwind_Resume", "__cxa_rethrow":
				return &core.Diagnostic{
					Code:    "eh-table-unrecoverable",
					Message: fmt.Sprintf("function %s at 0x%x calls %s without a recoverable .eh_frame LSDA / .gcc_except_table", fn.Name, fn.Address, callee),
				}
			}
		}
	}
	return nil
}
