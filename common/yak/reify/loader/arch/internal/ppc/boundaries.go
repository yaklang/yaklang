package ppc

import (
	"encoding/binary"
	"sort"

	"golang.org/x/arch/ppc64/ppc64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/boundindex"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/ehframe"
)

type boundaryPriority int

const (
	prioritySymbol boundaryPriority = iota
	priorityEHFrame
	priorityFunctionStart
	priorityInitArray
	priorityPLT
	priorityEntry
	priorityCall
	priorityScan
)

type ppcBoundary struct {
	core.FunctionBoundary
	priority boundaryPriority
}

type boundaryScanner struct {
	profile Profile
	reader  *core.ByteReader
	hints   core.BoundaryHints
	image   *core.Image
	entries map[uint64]*ppcBoundary
	index   boundindex.Index
	data    map[uint64][]byte
	visited map[uint64]bool
	work    []uint64
	calls   []uint64
	stats   core.BoundaryStats
}

// discoverBoundaries finds PowerPC function starts from format metadata,
// symbols, .eh_frame, the entry point, direct calls and a prologue scan.
func discoverBoundaries(profile Profile, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	if reader == nil || image == nil || len(hints.ExecSections) == 0 {
		return core.BoundaryResult{}, nil
	}
	if hints.Context != nil {
		if err := hints.Context.Err(); err != nil {
			return core.BoundaryResult{}, err
		}
	}
	scanner := &boundaryScanner{
		profile: profile,
		reader:  reader,
		hints:   hints,
		image:   image,
		entries: make(map[uint64]*ppcBoundary),
		data:    make(map[uint64][]byte),
	}
	scanner.addSymbols()
	scanner.addOPDDescriptors()
	scanner.addEHFrame()
	scanner.addFunctionStarts()
	scanner.addInitArrays()
	scanner.addPLT()
	if entry := image.Entry; entry != nil {
		scanner.add(scanner.resolveOPD(*entry), 0, "", core.BoundaryEntry, priorityEntry)
	}
	if !hints.Budgeted {
		if err := scanner.walkDirectCalls(); err != nil {
			return core.BoundaryResult{}, err
		}
	}
	if hints.Context != nil {
		if err := hints.Context.Err(); err != nil {
			return core.BoundaryResult{}, err
		}
	}
	scanner.finishRanges()
	beforeScan := len(scanner.entries)
	scanner.addTailScan()
	if !hints.Budgeted && len(scanner.entries) > beforeScan {
		if err := scanner.walkDirectCalls(); err != nil {
			return core.BoundaryResult{}, err
		}
	}
	scanner.finishRanges()

	functions := make([]core.FunctionBoundary, 0, len(scanner.entries))
	for _, boundary := range scanner.entries {
		functions = append(functions, boundary.FunctionBoundary)
	}
	sort.Slice(functions, func(i, j int) bool { return functions[i].Address < functions[j].Address })
	return core.BoundaryResult{Functions: functions, Stats: scanner.stats}, nil
}

func (s *boundaryScanner) add(address, size uint64, name string, source core.BoundarySource, priority boundaryPriority) bool {
	if address%4 != 0 || s.regionFor(address) == nil {
		return false
	}
	if size < 4 {
		size = 0
	}
	switch source {
	case core.BoundarySymbol:
		s.stats.Symbol++
	case core.BoundaryEHFrame:
		s.stats.EHFrame++
	case core.BoundaryFunctionStart:
		s.stats.FunctionStart++
	case core.BoundaryInitArray:
		s.stats.InitArray++
	case core.BoundaryPLT:
		s.stats.PLT++
	case core.BoundaryEntry:
		s.stats.Entry++
	case core.BoundaryCall:
		s.stats.Call++
	case core.BoundaryScan:
		s.stats.Scan++
	}
	if existing, ok := s.entries[address]; ok {
		s.stats.Duplicates++
		if priority < existing.priority {
			existing.Size = size
			existing.Name = name
			existing.Source = source
			existing.priority = priority
		} else {
			if existing.Size == 0 && size != 0 {
				existing.Size = size
			}
			if existing.Name == "" && name != "" {
				existing.Name = name
			}
		}
		return false
	}
	s.entries[address] = &ppcBoundary{
		FunctionBoundary: core.FunctionBoundary{Address: address, Size: size, Name: name, Source: source},
		priority:         priority,
	}
	s.index.Add(address)
	return true
}

func (s *boundaryScanner) resolveOPD(address uint64) uint64 {
	if len(s.hints.OpdDescriptors) == 0 {
		return address
	}
	if code, ok := s.hints.OpdDescriptors[address]; ok && s.regionFor(code) != nil {
		return code
	}
	return address
}

func (s *boundaryScanner) addOPDDescriptors() {
	if len(s.hints.OpdDescriptors) == 0 {
		return
	}
	// Sort descriptor addresses so function insertion order is deterministic.
	keys := make([]uint64, 0, len(s.hints.OpdDescriptors))
	for descAddr := range s.hints.OpdDescriptors {
		keys = append(keys, descAddr)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, descAddr := range keys {
		code := s.hints.OpdDescriptors[descAddr]
		if s.regionFor(code) != nil {
			s.add(code, 0, "", core.BoundaryFunctionStart, priorityFunctionStart)
		}
	}
}

func (s *boundaryScanner) addSymbols() {
	for _, symbol := range s.image.Symbols {
		if symbol.Name == "" || symbol.Kind != sym.SymbolFunction || symbol.Imported {
			continue
		}
		// PowerPC ELF marks code symbols with the low bit for the local entry
		// point; ELFv1 symbols point into .opd function descriptors.
		address := s.resolveOPD(symbol.Address) &^ 3
		s.add(address, symbol.Size, symbol.Name, core.BoundarySymbol, prioritySymbol)
	}
}

func (s *boundaryScanner) byteOrder() binary.ByteOrder {
	if s.hints.ByteOrder == core.LittleEndian {
		return binary.LittleEndian
	}
	return binary.BigEndian
}

func (s *boundaryScanner) addEHFrame() {
	ptrSize := int(s.profile.Bits / 8)
	if ptrSize != 4 && ptrSize != 8 {
		ptrSize = 8
	}
	for _, entry := range ehframe.EntriesWithOrder(s.hints.EHFrame, s.hints.EHFrameAddr, s.byteOrder(), ptrSize) {
		s.add(entry.Location, entry.Range, "", core.BoundaryEHFrame, priorityEHFrame)
	}
}

func (s *boundaryScanner) addFunctionStarts() {
	for _, address := range s.hints.FunctionStarts {
		s.add(address, 0, "", core.BoundaryFunctionStart, priorityFunctionStart)
	}
}

func (s *boundaryScanner) addInitArrays() {
	for _, address := range s.hints.InitTargets {
		s.add(s.resolveOPD(address), 0, "", core.BoundaryInitArray, priorityInitArray)
	}
}

func (s *boundaryScanner) addPLT() {
	for _, entry := range s.hints.PLTTargets {
		s.add(entry.Address, 16, entry.Name, core.BoundaryPLT, priorityPLT)
	}
}

func (s *boundaryScanner) regionFor(address uint64) *core.Region {
	for index := range s.hints.ExecSections {
		region := &s.hints.ExecSections[index]
		if address >= region.Address && address-region.Address < region.Size {
			return region
		}
	}
	return nil
}

func (s *boundaryScanner) regionData(region *core.Region) []byte {
	if data, ok := s.data[region.Address]; ok {
		return data
	}
	data, _ := s.reader.Bytes(region.Offset, region.Size)
	s.data[region.Address] = data
	return data
}

func (s *boundaryScanner) wordAt(address uint64) (uint32, bool) {
	region := s.regionFor(address)
	if region == nil {
		return 0, false
	}
	data := s.regionData(region)
	offset := address - region.Address
	if offset+4 > uint64(len(data)) {
		return 0, false
	}
	return s.byteOrder().Uint32(data[offset : offset+4]), true
}

// normalizeELFv2Entry maps a PowerPC64 ELFv2 local entry point (NEP = GEP + 8)
// back to the global entry point when the preceding two words are addis r2,r12
// followed by addi r2,r2.
func (s *boundaryScanner) normalizeELFv2Entry(target uint64) uint64 {
	if s.profile.Bits != 64 || target < 8 {
		return target
	}
	w0, ok0 := s.wordAt(target - 8)
	w1, ok1 := s.wordAt(target - 4)
	if ok0 && ok1 && (w0&0xffff0000) == 0x3c4c0000 && (w1&0xffff0000) == 0x38420000 {
		return target - 8
	}
	return target
}

func (s *boundaryScanner) decode(address uint64) (ppc64asm.Inst, int, bool) {
	region := s.regionFor(address)
	if region == nil {
		return ppc64asm.Inst{}, 0, false
	}
	data := s.regionData(region)
	offset := address - region.Address
	if offset+4 > uint64(len(data)) {
		return ppc64asm.Inst{}, 0, false
	}
	inst, err := safeDecode(data[offset:], s.byteOrder())
	if err != nil || inst.Len <= 0 {
		return ppc64asm.Inst{}, 0, false
	}
	return inst, inst.Len, true
}

func (s *boundaryScanner) nextBoundary(address uint64) uint64 {
	next := s.index.Next(address)
	if region := s.regionFor(address); region != nil {
		end := region.Address + region.Size
		if next == 0 || next > end {
			return end
		}
	}
	return next
}

func (s *boundaryScanner) walkDirectCalls() error {
	queue := make([]uint64, 0, len(s.entries))
	for address := range s.entries {
		queue = append(queue, address)
	}
	sort.Slice(queue, func(i, j int) bool { return queue[i] < queue[j] })
	processed := make(map[uint64]bool)
	for head := 0; head < len(queue); head++ {
		if head&63 == 0 && s.hints.Context != nil {
			if err := s.hints.Context.Err(); err != nil {
				return err
			}
		}
		start := queue[head]
		if processed[start] {
			continue
		}
		processed[start] = true
		if s.regionFor(start) == nil {
			continue
		}
		limit := s.nextBoundary(start)
		if entry, ok := s.entries[start]; ok && entry.Size > 0 {
			if end := start + entry.Size; end < limit {
				limit = end
			}
		}
		end, calls := s.walkFunction(start, limit)
		if end > start {
			if entry, ok := s.entries[start]; ok {
				if entry.Size == 0 || end-start > entry.Size {
					entry.Size = end - start
				}
			}
		}
		for _, target := range calls {
			target = s.normalizeELFv2Entry(target)
			if _, exists := s.entries[target]; exists || processed[target] {
				continue
			}
			if s.add(target, 0, "", core.BoundaryCall, priorityCall) {
				queue = append(queue, target)
			}
		}
	}
	return nil
}

func (s *boundaryScanner) walkFunction(start, limit uint64) (uint64, []uint64) {
	work := append(s.work[:0], start)
	if s.visited == nil {
		s.visited = make(map[uint64]bool)
	} else {
		clear(s.visited)
	}
	visited := s.visited
	calls := s.calls[:0]
	maxEnd := start
	steps := 0
	for len(work) > 0 {
		steps++
		if steps&0xfff == 0 && s.hints.Err() != nil {
			break
		}
		address := work[len(work)-1]
		work = work[:len(work)-1]
		if address < start || address >= limit || visited[address] {
			continue
		}
		visited[address] = true
		inst, size, ok := s.decode(address)
		if !ok {
			continue
		}
		end := address + uint64(size)
		if end > limit {
			continue
		}
		if end > maxEnd {
			maxEnd = end
		}
		name := opName(inst.Op)
		switch {
		case isCall(inst.Op):
			target, ok := staticTarget(inst, address)
			if ok && !isPCIdiom(name, address, target) {
				calls = append(calls, target)
			}
			work = append(work, end)
		case isBranch(name) || isJump(name):
			if target, ok := staticTarget(inst, address); ok && target >= start && target < limit {
				work = append(work, target)
			}
			if !isJump(name) && !unconditionalBranch(instruction{inst: inst}, name) {
				work = append(work, end)
			}
		case isReturn(name):
			// Conditional returns (beqlr, bnelr, etc.) fall through to end.
			if name != "blr" && name != "blrl" && !unconditionalBranch(instruction{inst: inst}, name) {
				work = append(work, end)
			}
		default:
			work = append(work, end)
		}
	}
	s.work = work[:0]
	s.calls = calls
	return maxEnd, calls
}

// staticTarget returns the branch target of one decoded instruction.
func staticTarget(inst ppc64asm.Inst, address uint64) (uint64, bool) {
	for _, arg := range inst.Args {
		if arg == nil {
			break
		}
		if offset, ok := pcRelative(arg); ok {
			return address + uint64(offset), true
		}
	}
	return 0, false
}

func (s *boundaryScanner) finishRanges() {
	addresses := s.index.Sorted()
	for idx, address := range addresses {
		entry := s.entries[address]
		if entry.Size != 0 {
			continue
		}
		var next uint64
		if idx+1 < len(addresses) {
			next = addresses[idx+1]
		}
		if region := s.regionFor(address); region != nil {
			end := region.Address + region.Size
			if next == 0 || next > end {
				next = end
			}
		}
		if next > address {
			entry.Size = next - address
		}
	}
}

func (s *boundaryScanner) addTailScan() {
	covered := make([]core.FunctionBoundary, 0, len(s.entries))
	for _, entry := range s.entries {
		covered = append(covered, entry.FunctionBoundary)
	}
	sort.Slice(covered, func(i, j int) bool { return covered[i].Address < covered[j].Address })
	for _, region := range s.hints.ExecSections {
		start := region.Address
		end := region.Address + region.Size
		cursor := start
		for _, function := range covered {
			if function.Address < start || function.Address >= end {
				continue
			}
			if function.Address > cursor {
				s.scanGap(cursor, function.Address)
			}
			funcEnd := function.Address + function.Size
			if funcEnd > end {
				funcEnd = end
			}
			if funcEnd > cursor {
				cursor = funcEnd
			}
		}
		if cursor < end {
			s.scanGap(cursor, end)
		}
	}
}

func (s *boundaryScanner) scanGap(start, end uint64) {
	afterBoundary := true
	steps := 0
	for address := start; address+4 <= end; address += 4 {
		steps++
		if steps&255 == 0 && s.hints.Context != nil && s.hints.Context.Err() != nil {
			return
		}
		w, ok := s.wordAt(address)
		if !ok {
			afterBoundary = true
			continue
		}
		if w == 0x60000000 || w == 0 {
			continue
		}
		if afterBoundary && isPPCPrologueWord(w) {
			s.add(address, 0, "", core.BoundaryScan, priorityScan)
			afterBoundary = false
			continue
		}
		afterBoundary = isPPCBoundaryTerminatorWord(w)
	}
}

func isPPCBoundaryTerminatorWord(w uint32) bool {
	if w == 0x4e800020 || w == 0x4e800420 {
		return true
	}
	if (w & 0xfc000001) == 0x48000000 {
		return true
	}
	switch w >> 26 {
	case 2, 3:
		return true
	case 31:
		xo := (w >> 1) & 0x3ff
		if xo == 4 || xo == 68 {
			return true
		}
	}
	return false
}

// isPPCPrologueWord matches genuine PowerPC function entry sequences (stack
// frame allocation stdu/stwu r1, -N(r1), link register capture mflr r0, or
// ELFv2 TOC setup addis r2, r12, ...).
func isPPCPrologueWord(w uint32) bool {
	if w == 0x7c0802a6 {
		return true
	}
	if (w & 0xffff0000) == 0x3c4c0000 {
		return true
	}
	if (w&0xffff0003) == 0xf8210001 && int16(w&0xfffc) < 0 {
		return true
	}
	if (w&0xffff0000) == 0x94210000 && int16(w&0xffff) < 0 {
		return true
	}
	return false
}
