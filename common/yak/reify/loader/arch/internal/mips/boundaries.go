package mips

import (
	"encoding/binary"
	"sort"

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

type mipsBoundary struct {
	core.FunctionBoundary
	priority boundaryPriority
}

type boundaryScanner struct {
	profile Profile
	reader  *core.ByteReader
	hints   core.BoundaryHints
	image   *core.Image
	entries map[uint64]*mipsBoundary
	index   boundindex.Index
	data    map[uint64][]byte
	stats   core.BoundaryStats
}

// discoverBoundaries finds MIPS function starts from format metadata, symbols,
// .eh_frame, the entry point, direct calls and a prologue scan.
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
		entries: make(map[uint64]*mipsBoundary),
		data:    make(map[uint64][]byte),
	}
	scanner.addSymbols()
	scanner.addEHFrame()
	scanner.addFunctionStarts()
	scanner.addInitArrays()
	scanner.addPLT()
	if entry := image.Entry; entry != nil {
		scanner.add(*entry, 0, "", core.BoundaryEntry, priorityEntry)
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
	s.entries[address] = &mipsBoundary{
		FunctionBoundary: core.FunctionBoundary{Address: address, Size: size, Name: name, Source: source},
		priority:         priority,
	}
	s.index.Add(address)
	return true
}

func (s *boundaryScanner) addSymbols() {
	for _, symbol := range s.image.Symbols {
		if symbol.Name == "" || symbol.Kind != sym.SymbolFunction || symbol.Imported {
			continue
		}
		s.add(symbol.Address, symbol.Size, symbol.Name, core.BoundarySymbol, prioritySymbol)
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
		s.add(address, 0, "", core.BoundaryInitArray, priorityInitArray)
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

func (s *boundaryScanner) decode(address uint64) (instruction, bool) {
	region := s.regionFor(address)
	if region == nil {
		return instruction{}, false
	}
	data := s.regionData(region)
	offset := address - region.Address
	if offset+4 > uint64(len(data)) {
		return instruction{}, false
	}
	raw := s.byteOrder().Uint32(data[offset:])
	decoded, ok := decodeWord(raw, s.profile)
	if !ok {
		return instruction{}, false
	}
	decoded.address = address
	decoded.raw = raw
	decoded.size = 4
	return decoded, true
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
	work := []uint64{start}
	visited := make(map[uint64]bool)
	calls := make([]uint64, 0)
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
		inst, ok := s.decode(address)
		if !ok {
			continue
		}
		end := address + uint64(inst.size)
		if end > limit {
			continue
		}
		if end > maxEnd {
			maxEnd = end
		}
		switch {
		case isCall(inst.op):
			if target, ok := staticTarget(inst); ok {
				calls = append(calls, target)
			}
			work = append(work, end)
		case isBranch(inst.op):
			if target, ok := staticTarget(inst); ok && target >= start && target < limit {
				work = append(work, target)
			}
			work = append(work, end)
		case isJump(inst.op):
			// Include the delay slot in the function extent.
			if delayEnd := end + delaySlotSize(inst.op); delayEnd <= limit && delayEnd > maxEnd {
				maxEnd = delayEnd
			}
			if target, ok := staticTarget(inst); ok && target >= start && target < limit {
				work = append(work, target)
			}
		case isTerminator(inst.op):
			// No successors inside this function.
		default:
			work = append(work, end)
		}
	}
	return maxEnd, calls
}

// staticTarget returns the branch target of one decoded instruction.
func staticTarget(inst instruction) (uint64, bool) {
	if len(inst.operands) == 0 {
		return 0, false
	}
	last := inst.operands[len(inst.operands)-1]
	if !isBranch(inst.op) && inst.op != "j" && inst.op != "jal" && inst.op != "bal" {
		return 0, false
	}
	if inst.op == "j" || inst.op == "jal" {
		target := ((inst.address + 4) &^ 0x0fffffff) | (uint64(last.immediat) & 0x0fffffff)
		return target, true
	}
	return inst.address + 4 + uint64(last.immediat), true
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
	for address := start; address+4 <= end; {
		steps++
		if steps&255 == 0 && s.hints.Context != nil && s.hints.Context.Err() != nil {
			return
		}
		inst, ok := s.decode(address)
		if !ok {
			afterBoundary = true
			address += 4
			continue
		}
		if inst.raw == 0 || inst.op == "nop" {
			address += 4
			continue
		}
		if afterBoundary && isMIPSPrologue(inst) {
			s.add(address, 0, "", core.BoundaryScan, priorityScan)
			afterBoundary = false
			address += 4
			continue
		}
		if isJump(inst.op) || isTerminator(inst.op) {
			afterBoundary = true
			// Step past branch delay slot so the delay-slot instruction is not
			// misidentified as a new function start.
			address += 4 + delaySlotSize(inst.op)
			continue
		}
		afterBoundary = false
		address += 4
	}
}

// isMIPSPrologue matches genuine MIPS function entry sequences:
// stack allocation `addiu/daddiu $sp, $sp, -N`, or PIC $gp setup `lui $gp, ...`.
func isMIPSPrologue(inst instruction) bool {
	switch inst.op {
	case "addiu", "daddiu":
		// $sp is register 29.
		if len(inst.operands) >= 3 &&
			inst.operands[0].kind == operandRegister && inst.operands[0].register == 29 &&
			inst.operands[1].kind == operandRegister && inst.operands[1].register == 29 &&
			inst.operands[2].kind == operandImmediate && inst.operands[2].immediat < 0 {
			return true
		}
	case "lui":
		// PIC $gp setup: lui $gp (r28), imm.
		if len(inst.operands) >= 2 && inst.operands[0].kind == operandRegister && inst.operands[0].register == 28 {
			return true
		}
	}
	return false
}
