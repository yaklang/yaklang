package x86

import (
	"context"
	"encoding/binary"
	"sort"

	"golang.org/x/arch/x86/x86asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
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

type boundary struct {
	core.FunctionBoundary
	priority boundaryPriority
}

type scannerChunk struct {
	region uint64
	start  uint64
	size   uint64
	buf    []byte
}

type boundaryScanner struct {
	ctx         context.Context
	profile     Profile
	reader      *core.ByteReader
	hints       core.BoundaryHints
	image       *core.Image
	entries     map[uint64]*boundary
	sortedAddrs []uint64
	pending     []uint64
	chunks      [16]scannerChunk
	chunkNext   int
	visitedBits []uint64
	work        []uint64
	calls       []uint64
	processed   map[uint64]bool
	stats       core.BoundaryStats
}

const (
	scannerChunkSize     = 1 << 18
	maxVisitedBitsetSpan = 65536
)

func (s *boundaryScanner) ctxErr() error {
	if s.ctx == nil {
		return nil
	}
	return s.ctx.Err()
}

// discoverBoundaries finds function starts using loader hints, symbols, entry,
// direct calls and tail scanning. It does not build LowIR; asm2lowir uses the
// result to call Parse per function.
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
		ctx:     hints.Context,
		profile: profile,
		reader:  reader,
		hints:   hints,
		image:   image,
		entries: make(map[uint64]*boundary),
	}
	scanner.addSymbols()
	scanner.addEHFrame()
	scanner.addFunctionStarts()
	scanner.addInitArrays()
	scanner.addPLT()
	if entry := image.Entry; entry != nil {
		scanner.add(*entry, 0, "", core.BoundaryEntry, priorityEntry)
	}
	var execBytes uint64
	for _, region := range hints.ExecSections {
		execBytes += region.Size
	}
	largeWellIndexed := execBytes > 16<<20 && scanner.stats.EHFrame+scanner.stats.Symbol+scanner.stats.FunctionStart >= 4096
	if !largeWellIndexed && !hints.MetadataOnly {
		if err := scanner.addTailScan(); err != nil {
			return core.BoundaryResult{}, err
		}
	}
	if !hints.Budgeted && !largeWellIndexed && !hints.MetadataOnly {
		if err := scanner.walkDirectCalls(); err != nil {
			return core.BoundaryResult{}, err
		}
	}
	scanner.finishRanges(!hints.MetadataOnly)
	if !largeWellIndexed && !hints.MetadataOnly {
		scanner.finishRanges(true)
	}
	// Release temporary scan buffers before returning.
	scanner.chunks = [16]scannerChunk{}
	scanner.sortedAddrs = nil
	scanner.pending = nil
	scanner.visitedBits = nil
	scanner.work = nil
	scanner.calls = nil
	scanner.processed = nil

	functions := make([]core.FunctionBoundary, 0, len(scanner.entries))
	for _, boundary := range scanner.entries {
		functions = append(functions, boundary.FunctionBoundary)
	}
	sort.Slice(functions, func(i, j int) bool { return functions[i].Address < functions[j].Address })
	return core.BoundaryResult{Functions: functions, Stats: scanner.stats}, nil
}

func (s *boundaryScanner) add(address, size uint64, name string, source core.BoundarySource, priority boundaryPriority) bool {
	if s.regionFor(address) == nil {
		return false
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
		if priority < existing.priority && !(existing.Source == core.BoundaryScan && source == core.BoundaryCall) {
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
	s.entries[address] = &boundary{
		FunctionBoundary: core.FunctionBoundary{Address: address, Size: size, Name: name, Source: source},
		priority:         priority,
	}
	s.pending = append(s.pending, address)
	return true
}

func (s *boundaryScanner) flushAddrs() {
	if len(s.pending) == 0 {
		return
	}
	// Sort only the new batch and merge it. Re-sorting the whole slice on
	// every flush is quadratic: a 460k-function image spent most of its
	// discovery time in this sort.
	sort.Slice(s.pending, func(i, j int) bool { return s.pending[i] < s.pending[j] })
	merged := make([]uint64, 0, len(s.sortedAddrs)+len(s.pending))
	left, right := 0, 0
	for left < len(s.sortedAddrs) && right < len(s.pending) {
		switch {
		case s.sortedAddrs[left] < s.pending[right]:
			merged = append(merged, s.sortedAddrs[left])
			left++
		case s.pending[right] < s.sortedAddrs[left]:
			merged = append(merged, s.pending[right])
			right++
		default:
			merged = append(merged, s.sortedAddrs[left])
			left++
			right++
		}
	}
	merged = append(merged, s.sortedAddrs[left:]...)
	merged = append(merged, s.pending[right:]...)
	s.sortedAddrs = merged
	s.pending = s.pending[:0]
}

func (s *boundaryScanner) addSymbols() {
	for _, symbol := range s.image.Symbols {
		if symbol.Name == "" || symbol.Kind != sym.SymbolFunction || symbol.Imported {
			continue
		}
		s.add(symbol.Address, symbol.Size, symbol.Name, core.BoundarySymbol, prioritySymbol)
	}
}

func (s *boundaryScanner) addPLT() {
	for _, entry := range s.hints.PLTTargets {
		s.add(entry.Address, 16, entry.Name, core.BoundaryPLT, priorityPLT)
	}
}

func (s *boundaryScanner) addInitArrays() {
	for _, address := range s.hints.InitTargets {
		s.add(address, 0, "", core.BoundaryInitArray, priorityInitArray)
	}
}

// addFunctionStarts inserts exact entries from format metadata: Mach-O
// LC_FUNCTION_STARTS, PE export tables and PE .pdata.
func (s *boundaryScanner) addFunctionStarts() {
	for _, address := range s.hints.FunctionStarts {
		s.add(address, 0, "", core.BoundaryFunctionStart, priorityFunctionStart)
	}
}

// addEHFrame inserts one boundary per FDE range. CFI is not executed.
func (s *boundaryScanner) addEHFrame() {
	ptrSize := int(s.profile.Bits / 8)
	if ptrSize != 4 && ptrSize != 8 {
		ptrSize = 8
	}
	for _, entry := range ehframe.EntriesWithOrder(s.hints.EHFrame, s.hints.EHFrameAddr, binary.LittleEndian, ptrSize) {
		s.add(entry.Location, entry.Range, "", core.BoundaryEHFrame, priorityEHFrame)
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

func (s *boundaryScanner) readBytesAt(region *core.Region, address uint64, need uint64) []byte {
	if region == nil || address < region.Address {
		return nil
	}
	offset := address - region.Address
	if offset >= region.Size {
		return nil
	}
	avail := region.Size - offset
	if need > avail {
		need = avail
	}
	if need == 0 {
		return nil
	}
	for i := range s.chunks {
		c := &s.chunks[i]
		if c.region == region.Address && c.size > 0 &&
			address >= c.start && address-c.start+need <= c.size {
			start := int(address - c.start)
			end := start + int(avail)
			if end > int(c.size) {
				end = int(c.size)
			}
			return c.buf[start:end]
		}
	}
	readOffset := offset &^ 0x3ffff
	regionAvail := region.Size - readOffset
	chunkSize := uint64(scannerChunkSize)
	if neededSpan := (offset - readOffset) + need; chunkSize < neededSpan {
		chunkSize = neededSpan
	}
	if regionAvail < chunkSize {
		chunkSize = regionAvail
	}
	slot := &s.chunks[s.chunkNext]
	s.chunkNext = (s.chunkNext + 1) & (len(s.chunks) - 1)
	if uint64(cap(slot.buf)) < chunkSize {
		slot.buf = make([]byte, int(chunkSize))
	}
	n, err := s.reader.ReadAt(slot.buf[:int(chunkSize)], int64(region.Offset+readOffset))
	if n == 0 || (err != nil && uint64(n) < (offset-readOffset)+need) {
		slot.size = 0
		return nil
	}
	slot.region = region.Address
	slot.start = region.Address + readOffset
	slot.size = uint64(n)
	start := int(address - slot.start)
	return slot.buf[start:n]
}

func (s *boundaryScanner) decode(address uint64) (x86asm.Inst, bool) {
	return s.decodeInRegion(s.regionFor(address), address)
}

func (s *boundaryScanner) decodeInRegion(region *core.Region, address uint64) (x86asm.Inst, bool) {
	if region == nil {
		return x86asm.Inst{}, false
	}
	data := s.readBytesAt(region, address, 15)
	if len(data) == 0 {
		return x86asm.Inst{}, false
	}
	// x86asm has no AVX tables: it decodes a VEX lead as POP or LES and then
	// reports a length that cuts the instruction. The parser keeps its own VEX,
	// EVEX, XOP and legacy-opaque decoders, so the walker must use the same
	// lengths or it ends a function in the middle of a vector instruction.
	decoded, size, err := decodeInstruction(s.profile, data, address)
	if err != nil || size <= 0 {
		return x86asm.Inst{}, false
	}
	if decoded.vector != nil || decoded.endbr != "" {
		return x86asm.Inst{Op: x86asm.NOP, Len: size}, true
	}
	if decoded.inst.Len <= 0 {
		return x86asm.Inst{}, false
	}
	return decoded.inst, true
}

func (s *boundaryScanner) nextBoundary(address uint64) uint64 {
	if len(s.pending) > 64 {
		s.flushAddrs()
	}
	next := uint64(0)
	if pos := sort.Search(len(s.sortedAddrs), func(i int) bool { return s.sortedAddrs[i] > address }); pos < len(s.sortedAddrs) {
		next = s.sortedAddrs[pos]
	}
	for _, candidate := range s.pending {
		if candidate > address && (next == 0 || candidate < next) {
			next = candidate
		}
	}
	if region := s.regionFor(address); region != nil {
		end := region.Address + region.Size
		if next == 0 || next > end {
			return end
		}
	}
	return next
}

func (s *boundaryScanner) walkDirectCalls() error {
	if s.processed == nil {
		s.processed = make(map[uint64]bool, len(s.entries))
	}
	queue := make([]uint64, 0, len(s.entries))
	for address := range s.entries {
		if !s.processed[address] {
			queue = append(queue, address)
		}
	}
	sort.Slice(queue, func(i, j int) bool { return queue[i] < queue[j] })
	for head := 0; head < len(queue); head++ {
		if head&63 == 0 {
			if err := s.ctxErr(); err != nil {
				return err
			}
		}
		start := queue[head]
		if s.processed[start] {
			continue
		}
		s.processed[start] = true
		region := s.regionFor(start)
		if region == nil {
			continue
		}
		limit := s.nextBoundary(start)
		entry := s.entries[start]
		if entry != nil && entry.Size > 0 {
			if end := start + entry.Size; end < limit {
				limit = end
			}
		}
		end, calls, err := s.walkFunction(region, start, limit)
		if err != nil {
			return err
		}
		if end > start && entry != nil {
			if entry.Size == 0 || end-start > entry.Size {
				entry.Size = end - start
			}
		}
		for _, target := range calls {
			if _, exists := s.entries[target]; exists || s.processed[target] {
				continue
			}
			if s.add(target, 0, "", core.BoundaryCall, priorityCall) {
				queue = append(queue, target)
			}
		}
	}
	return nil
}

func (s *boundaryScanner) hasAuthoritativeStarts() bool {
	return s.stats.Symbol > 0 || s.stats.EHFrame > 0 || s.stats.FunctionStart > 0
}

func (s *boundaryScanner) walkFunction(region *core.Region, start, limit uint64) (uint64, []uint64, error) {
	span := uint64(0)
	if limit > start {
		span = limit - start
	}
	useBitset := span > 0 && span <= maxVisitedBitsetSpan
	var visitedBits []uint64
	var visitedMap map[uint64]bool
	if useBitset {
		words := int((span + 63) / 64)
		if cap(s.visitedBits) < words {
			s.visitedBits = make([]uint64, words)
		} else {
			s.visitedBits = s.visitedBits[:words]
			clear(s.visitedBits)
		}
		visitedBits = s.visitedBits
	} else {
		visitedMap = make(map[uint64]bool, 128)
	}
	s.work = append(s.work[:0], start)
	s.calls = s.calls[:0]
	work := s.work
	maxEnd := start
	steps := 0
	for len(work) > 0 {
		steps++
		if steps&255 == 0 {
			if err := s.ctxErr(); err != nil {
				s.work = work[:0]
				return maxEnd, s.calls, err
			}
		}
		address := work[len(work)-1]
		work = work[:len(work)-1]
		if address < start || address >= limit {
			continue
		}
		if useBitset {
			off := address - start
			w := off >> 6
			bit := uint64(1) << (off & 63)
			if visitedBits[w]&bit != 0 {
				continue
			}
			visitedBits[w] |= bit
		} else {
			if visitedMap[address] {
				continue
			}
			visitedMap[address] = true
		}
		inst, ok := s.decodeInRegion(region, address)
		if !ok {
			continue
		}
		end := address + uint64(inst.Len)
		if end > limit {
			continue
		}
		if end > maxEnd {
			maxEnd = end
		}
		next := end
		switch inst.Op {
		case x86asm.CALL:
			if target, ok := directX86Target(inst, address); ok {
				if target > end && target-end <= 16 && target < limit && s.isIntraFuncPCThunkTarget(region, target) {
					if existing := s.entries[target]; existing == nil || existing.priority > priorityCall {
						work = append(work, target)
						continue
					}
				}
				if target < address || target > end {
					s.calls = append(s.calls, target)
				}
			} else if target, ok := s.indirectGOTTarget(inst, address); ok {
				s.calls = append(s.calls, target)
			}
		case x86asm.JMP:
			if target, ok := directX86Target(inst, address); ok {
				if target >= start && target < limit {
					work = append(work, target)
					continue
				}
				// A near direct jump (E9 rel32) leaving [start, limit) into an
				// executable section is a tail call (e.g. MSVC CRT entry
				// jumping to __tmainCRTStartup). Follow it when authoritative
				// unwind/symbol tables are absent or when the target has a
				// recognizable function prologue.
				if inst.Len >= 5 {
					if targetRegion := s.regionFor(target); targetRegion != nil {
						if !s.hasAuthoritativeStarts() || s.hasFunctionPrologue(targetRegion, target) {
							s.calls = append(s.calls, target)
						}
					}
				}
				continue
			}
			continue
		case x86asm.RET, x86asm.LRET, x86asm.IRET, x86asm.UD2, x86asm.HLT:
			continue
		case x86asm.INT:
			if imm, ok := inst.Args[0].(x86asm.Imm); ok && (imm == 3 || (s.profile.Mode == 16 && imm == 0x20)) {
				continue
			}
		default:
			if isConditionalJump(inst.Op) {
				if target, ok := directX86Target(inst, address); ok {
					work = append(work, target)
				}
				work = append(work, next)
				continue
			}
		}
		work = append(work, next)
	}
	s.work = work[:0]
	return maxEnd, s.calls, nil
}

func directX86Target(inst x86asm.Inst, address uint64) (uint64, bool) {
	if len(inst.Args) == 0 {
		return 0, false
	}
	switch arg := inst.Args[0].(type) {
	case x86asm.Rel:
		return address + uint64(inst.Len) + uint64(int64(arg)), true
	case x86asm.Imm:
		return uint64(int64(arg)), true
	default:
		return 0, false
	}
}

func (s *boundaryScanner) isIntraFuncPCThunkTarget(region *core.Region, target uint64) bool {
	tIns, ok := s.decodeInRegion(region, target)
	if !ok {
		return false
	}
	if tIns.Op == x86asm.POP {
		if _, okReg := tIns.Args[0].(x86asm.Reg); okReg {
			return true
		}
	}
	if tIns.Op == x86asm.MOV {
		if _, okReg := tIns.Args[0].(x86asm.Reg); okReg && isStackTopMem(s.profile, tIns.Args[1]) {
			if tIns2, ok2 := s.decodeInRegion(region, target+uint64(tIns.Len)); ok2 {
				if isStackPopAdjust(s.profile, instruction{inst: tIns2}) {
					return true
				}
			}
		}
	}
	return false
}

func (s *boundaryScanner) indirectGOTTarget(inst x86asm.Inst, address uint64) (uint64, bool) {
	if len(inst.Args) == 0 {
		return 0, false
	}
	mem, ok := inst.Args[0].(x86asm.Mem)
	if !ok || s.profile.InstructionPointer == "" || mem.Base != x86asm.RIP {
		return 0, false
	}
	got := address + uint64(inst.Len) + uint64(int64(mem.Disp))
	target, ok := s.hints.GOTRelocs[got]
	return target, ok && target != 0
}

func (s *boundaryScanner) finishRanges(resolveSizes bool) {
	s.flushAddrs()
	if !resolveSizes {
		// A metadata-only pass keeps zero sizes explicit. A selected
		// boundary with no recorded size must fall back to a full discovery:
		// filling it to the next metadata start would merge a whole gap into
		// the function.
		return
	}
	for idx, address := range s.sortedAddrs {
		entry := s.entries[address]
		if entry == nil {
			continue
		}
		var next uint64
		if idx+1 < len(s.sortedAddrs) {
			next = s.sortedAddrs[idx+1]
		}
		if region := s.regionFor(address); region != nil {
			end := region.Address + region.Size
			if next == 0 || next > end {
				next = end
			}
		}
		if next > address {
			if entry.Size == 0 || address+entry.Size > next {
				entry.Size = next - address
			}
		}
	}
}

func (s *boundaryScanner) addTailScan() error {
	covered := make([]core.FunctionBoundary, 0, len(s.entries))
	for _, entry := range s.entries {
		covered = append(covered, entry.FunctionBoundary)
	}
	sort.Slice(covered, func(i, j int) bool { return covered[i].Address < covered[j].Address })
	for _, region := range s.hints.ExecSections {
		if err := s.ctxErr(); err != nil {
			return err
		}
		start := region.Address
		end := region.Address + region.Size
		coveredInRegion := false
		for _, function := range covered {
			if function.Address < start || function.Address >= end {
				continue
			}
			coveredInRegion = true
		}
		// .init and .fini are separate one-function regions. Their first
		// instruction is usually endbr64 followed by sub rsp, and neither
		// has an FDE. Treat the region start as one function instead of
		// scanning every 16-byte boundary inside its body.
		if !coveredInRegion && region.Size > 0 && region.Size < 64 &&
			s.hasFunctionPrologue(&region, region.Address) {
			s.add(region.Address, 0, "", core.BoundaryScan, priorityScan)
			continue
		}
		cursor := start
		for index, function := range covered {
			if index&255 == 0 {
				if err := s.ctxErr(); err != nil {
					return err
				}
			}
			if function.Address < start || function.Address >= end {
				continue
			}
			if function.Address > cursor {
				if err := s.scanGap(&region, cursor, function.Address); err != nil {
					return err
				}
			}
			funcEnd := function.Address + function.Size
			if funcEnd < function.Address || funcEnd > end {
				funcEnd = end
			}
			if next := index + 1; next < len(covered) {
				nextAddress := covered[next].Address
				if nextAddress > function.Address && nextAddress < end && nextAddress < funcEnd {
					funcEnd = nextAddress
				}
			}
			if funcEnd > cursor {
				cursor = funcEnd
			}
			// A scan-discovered function at the end of a region may have
			// a following prologue but no next known boundary. Rescan from
			// its start so the prologue fallback can see that neighbor.
			if function.Source == core.BoundaryScan && funcEnd >= end {
				if err := s.scanGap(&region, function.Address, end); err != nil {
					return err
				}
			}
		}
		if cursor < end {
			if err := s.scanGap(&region, cursor, end); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *boundaryScanner) scanGap(region *core.Region, start, end uint64) error {
	if region == nil {
		return nil
	}
	if s.profile.Mode == 64 {
		return s.scanGap64(region, start, end)
	}
	foundPrologue := false
	steps := 0
	for address := start; address < end; {
		steps++
		if steps&4095 == 0 {
			if err := s.ctxErr(); err != nil {
				return err
			}
		}
		if plen := s.prologueLen(region, address); plen > 0 {
			if _, exists := s.entries[address]; !exists {
				s.add(address, 0, "", core.BoundaryScan, priorityScan)
			}
			foundPrologue = true
			address += uint64(plen)
			continue
		}
		address++
	}
	if foundPrologue {
		return nil
	}
	// A textual gap can contain a function whose prologue is absent. Add
	// the first plausible 16-byte aligned start and stop; continuing would turn
	// every 16-byte aligned instruction in its body into a function.
	for address := start; address < end; {
		steps++
		if steps&4095 == 0 {
			if err := s.ctxErr(); err != nil {
				return err
			}
		}
		data := s.readBytesAt(region, address, 1)
		if len(data) == 0 {
			return nil
		}
		if data[0] == 0xcc || data[0] == 0x90 || data[0] == 0x00 {
			address++
			continue
		}
		if s.profile.Mode != 16 && address%16 != 0 {
			address++
			continue
		}
		inst, ok := s.decodeInRegion(region, address)
		if !ok || inst.Op == x86asm.NOP || inst.Op == x86asm.INT {
			address++
			continue
		}
		if _, exists := s.entries[address]; !exists {
			s.add(address, 0, "", core.BoundaryScan, priorityScan)
		}
		return nil
	}
	return nil
}

func prologueLen64Bytes(data []byte) int {
	if len(data) >= 4 && data[0] == 0xf3 && data[1] == 0x0f && data[2] == 0x1e && (data[3] == 0xfa || data[3] == 0xfb) {
		return 4
	}
	if len(data) >= 4 && data[0] == 0x55 && data[1] == 0x48 && ((data[2] == 0x89 && data[3] == 0xe5) || (data[2] == 0x8b && data[3] == 0xec)) {
		return 4
	}
	return 0
}

// scanGap64 scans 64-bit gaps in chunks. Only ENDBR and `push rbp; mov rbp,
// rsp` are recognized prologues in 64-bit mode, so bytes that cannot start
// either marker are skipped without a per-byte reader lookup.
func (s *boundaryScanner) scanGap64(region *core.Region, start, end uint64) error {
	foundPrologue := false
	steps := 0
	address := start
	carry := 0
	for address < end {
		data := s.readBytesAt(region, address, 12)
		if len(data) == 0 {
			break
		}
		limit := len(data)
		if uint64(limit) > end-address {
			limit = int(end - address)
		}
		window := data[:limit]
		i := carry
		carry = 0
		for i < limit {
			steps++
			if steps&4095 == 0 {
				if err := s.ctxErr(); err != nil {
					return err
				}
			}
			b0 := window[i]
			if b0 != 0xf3 && b0 != 0x55 {
				i++
				continue
			}
			plen := 0
			if limit-i >= 4 {
				plen = prologueLen64Bytes(window[i:])
			} else if i+4 <= len(data) {
				plen = prologueLen64Bytes(data[i:])
			} else {
				plen = s.prologueLen(region, address+uint64(i))
			}
			if plen <= 0 {
				i++
				continue
			}
			addr := address + uint64(i)
			if _, exists := s.entries[addr]; !exists {
				s.add(addr, 0, "", core.BoundaryScan, priorityScan)
			}
			foundPrologue = true
			if i+plen > limit {
				carry = i + plen - limit
				break
			}
			i += plen
		}
		address += uint64(limit)
	}
	if foundPrologue {
		return nil
	}
	for address := start; address < end; {
		steps++
		if steps&4095 == 0 {
			if err := s.ctxErr(); err != nil {
				return err
			}
		}
		data := s.readBytesAt(region, address, 1)
		if len(data) == 0 {
			return nil
		}
		if data[0] == 0xcc || data[0] == 0x90 || data[0] == 0x00 {
			address++
			continue
		}
		if address%16 != 0 {
			address++
			continue
		}
		inst, ok := s.decodeInRegion(region, address)
		if !ok || inst.Op == x86asm.NOP || inst.Op == x86asm.INT {
			address++
			continue
		}
		if _, exists := s.entries[address]; !exists {
			s.add(address, 0, "", core.BoundaryScan, priorityScan)
		}
		return nil
	}
	return nil
}

// hasFunctionPrologue recognizes common function prologue markers on x86-64
// and 32-bit x86 (CET endbr, standard frame prologues, MSVC 32-bit hotpatch
// `mov edi, edi; push ebp; mov ebp, esp`, and MSVC 32-bit SEH prologues).
func (s *boundaryScanner) hasFunctionPrologue(region *core.Region, address uint64) bool {
	return s.prologueLen(region, address) > 0
}

func (s *boundaryScanner) prologueLen(region *core.Region, address uint64) int {
	data := s.readBytesAt(region, address, 12)
	if s.profile.Mode == 64 {
		return prologueLen64Bytes(data)
	}
	if len(data) >= 4 && data[0] == 0xf3 && data[1] == 0x0f && data[2] == 0x1e && (data[3] == 0xfa || data[3] == 0xfb) {
		return 4
	}
	if s.profile.Mode == 16 {
		// Standard 16-bit DOS/real-mode frame prologue: push bp; mov bp, sp.
		if len(data) >= 3 && data[0] == 0x55 && ((data[1] == 0x89 && data[2] == 0xe5) || (data[1] == 0x8b && data[2] == 0xec)) {
			return 3
		}
		return 0
	}
	if s.profile.Mode == 32 {
		// MSVC 32-bit hotpatch prologue: mov edi, edi; push ebp; mov ebp, esp.
		if len(data) >= 5 && data[0] == 0x8b && data[1] == 0xff && data[2] == 0x55 &&
			((data[3] == 0x8b && data[4] == 0xec) || (data[3] == 0x89 && data[4] == 0xe5)) {
			return 5
		}
		if !s.isPlausible32BitBoundary(region, address) {
			return 0
		}
		// Standard 32-bit frame prologue: push ebp; mov ebp, esp.
		if len(data) >= 3 && data[0] == 0x55 && ((data[1] == 0x8b && data[2] == 0xec) || (data[1] == 0x89 && data[2] == 0xe5)) {
			return 3
		}
		// Frameless 32-bit -O2/-fomit-frame-pointer prologues (MinGW/Clang/GCC):
		//   push ebx/ebp/esi/edi followed by another callee-save push or `sub esp, imm`.
		if len(data) >= 4 && (data[0] == 0x53 || data[0] == 0x55 || data[0] == 0x56 || data[0] == 0x57) {
			if (data[1] == 0x83 || data[1] == 0x81) && data[2] == 0xec {
				return 3
			}
			if (data[1] == 0x53 || data[1] == 0x55 || data[1] == 0x56 || data[1] == 0x57) && data[1] != data[0] {
				if (data[2] == 0x83 || data[2] == 0x81) && data[3] == 0xec {
					return 4
				}
				if data[2] == 0x53 || data[2] == 0x55 || data[2] == 0x56 || data[2] == 0x57 {
					return 3
				}
			}
		}
		// Direct `sub esp, imm8/imm32` frameless prologue at an aligned/padded boundary.
		if len(data) >= 3 && data[0] == 0x83 && data[1] == 0xec && data[2] > 0 && data[2] <= 0x7c && data[2]%4 == 0 {
			return 3
		}
		// MSVC 32-bit SEH prologue: push imm8; push imm32; call __SEH_prolog4.
		if len(data) >= 12 && data[0] == 0x6a && data[2] == 0x68 && data[7] == 0xe8 {
			rel := int32(uint32(data[8]) | uint32(data[9])<<8 | uint32(data[10])<<16 | uint32(data[11])<<24)
			target := uint64(int64(address+12) + int64(rel))
			if s.regionFor(target) != nil {
				return 12
			}
		}
		// Classic MSVC 32-bit SEH: push imm32; mov eax, fs:[0].
		if len(data) >= 11 && data[0] == 0x68 && data[5] == 0x64 && data[6] == 0xa1 &&
			data[7] == 0x00 && data[8] == 0x00 && data[9] == 0x00 && data[10] == 0x00 {
			return 11
		}
	}
	return 0
}

// isPlausible32BitBoundary reduces false positives for short 3-byte 32-bit
// prologues inside merged .rdata/switch-tables by requiring alignment or a
// preceding padding/terminator byte.
func (s *boundaryScanner) isPlausible32BitBoundary(region *core.Region, address uint64) bool {
	if address == region.Address || address%16 == 0 {
		return true
	}
	if address > region.Address {
		prev := s.readBytesAt(region, address-1, 1)
		if len(prev) == 1 {
			switch prev[0] {
			case 0xcc, 0x90, 0x00, 0xc3:
				return true
			}
		}
	}
	if address >= region.Address+3 {
		prev3 := s.readBytesAt(region, address-3, 3)
		if len(prev3) == 3 && prev3[0] == 0xc2 && prev3[2] == 0x00 {
			// Preceded by `ret imm16` (stdcall epilogue, e.g. c2 08 00).
			return true
		}
	}
	return false
}
