package arm64

import (
	"context"
	"encoding/binary"
	"sort"

	"golang.org/x/arch/arm64/arm64asm"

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

type arm64Boundary struct {
	core.FunctionBoundary
	priority boundaryPriority
}

type boundaryScanner struct {
	reader  *core.ByteReader
	hints   core.BoundaryHints
	image   *core.Image
	entries map[uint64]*arm64Boundary
	index   boundindex.Index
	data    map[uint64][]byte
	stats   core.BoundaryStats
	// allowBRLeaf enables indirect tail-call stubs (BR x16/x17) in the
	// boundary tail scan for depth-limited scans. Well-indexed images keep the
	// historical scan so their sampled entry addresses remain stable.
	allowBRLeaf bool
}

// DiscoverBoundaries finds AArch64 function starts. Format metadata
// (LC_FUNCTION_STARTS, PE exception data), symbols, .eh_frame, the entry point,
// direct BL targets and a prologue scan contribute candidates. It never builds
// LowIR; asm2lowir calls Parse once per function.
func (p Parser) DiscoverBoundariesWithContext(ctx context.Context, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	hints.Context = ctx
	return p.DiscoverBoundaries(reader, hints, image)
}

func (Parser) DiscoverBoundaries(reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	if reader == nil || image == nil || len(hints.ExecSections) == 0 {
		return core.BoundaryResult{}, nil
	}
	if hints.Context != nil {
		if err := hints.Context.Err(); err != nil {
			return core.BoundaryResult{}, err
		}
	}
	scanner := &boundaryScanner{
		reader:      reader,
		hints:       hints,
		image:       image,
		entries:     make(map[uint64]*arm64Boundary),
		data:        make(map[uint64][]byte),
		allowBRLeaf: len(hints.FunctionStarts) < 512,
	}
	scanner.addSymbols()
	scanner.addEHFrame()
	scanner.addFunctionStarts()
	scanner.addInitArrays()
	scanner.addPLT()
	if entry := image.Entry; entry != nil {
		scanner.add(*entry, 0, "", core.BoundaryEntry, priorityEntry)
	}
	// LC_FUNCTION_STARTS on large Mach-O images is the linker's complete
	// function table. Scanning every instruction gap after loading that table
	// both costs a full copy of __TEXT and can only add false boundaries.
	largeWellIndexed := len(hints.FunctionStarts) >= 512
	if !hints.MetadataOnly && !largeWellIndexed {
		// Give zero-size metadata entries (COFF/Mach-O symbols and DWARF
		// starts) their range up to the next metadata boundary before the
		// tail scan runs. Otherwise the scan mistakes instructions inside the
		// function for prologues and its false starts truncate the function.
		// The entry point is excluded: a lone zero-size entry must not swallow
		// a stripped .text image.
		scanner.finishMetadataRanges()
		beforeScan := len(scanner.entries)
		scanner.addTailScan()
		if hints.Context != nil {
			if err := hints.Context.Err(); err != nil {
				return core.BoundaryResult{}, err
			}
		}
		if !hints.Budgeted && !largeWellIndexed {
			if err := scanner.walkDirectCalls(); err != nil {
				return core.BoundaryResult{}, err
			}
			if len(scanner.entries) > beforeScan || scanner.addCodePointerTargets() {
				if err := scanner.walkDirectCalls(); err != nil {
					return core.BoundaryResult{}, err
				}
			}
		}
	}
	if hints.Context != nil {
		if err := hints.Context.Err(); err != nil {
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
	// AArch64 instructions are four bytes wide. ELF also carries marker
	// symbols such as go:textfipsstart whose size is one byte; a range
	// smaller than one instruction is not a real function, so let the next
	// boundary decide its size.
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
	s.entries[address] = &arm64Boundary{
		FunctionBoundary: core.FunctionBoundary{Address: address, Size: size, Name: name, Source: source},
		priority:         priority,
	}
	s.index.Add(address)
	return true
}

func (s *boundaryScanner) isInsideKnownFunction(address uint64) (uint64, uint64, bool) {
	start, ok := s.index.PreviousOrEqual(address)
	if !ok {
		return 0, 0, false
	}
	entry, ok := s.entries[start]
	if !ok || entry.Size == 0 || address < entry.Address || address-entry.Address >= entry.Size {
		return 0, 0, false
	}
	return entry.Address, entry.Size, true
}

func (s *boundaryScanner) addCodePointerTargets() bool {
	type adrpState struct {
		valid  bool
		page   uint64
		offset int
	}
	added := false
	for _, region := range s.hints.ExecSections {
		data := s.regionData(&region)
		if len(data) < 4 {
			continue
		}
		limit := len(data) &^ 3
		var adrp [31]adrpState
		for offset := 0; offset+4 <= limit; offset += 4 {
			if offset&0x3ff == 0 && s.hints.Context != nil && s.hints.Context.Err() != nil {
				return added
			}
			pc := region.Address + uint64(offset)
			raw := binary.LittleEndian.Uint32(data[offset : offset+4])
			switch raw & 0x9F000000 {
			case 0x90000000: // ADRP Xd, page
				rd := int(raw & 0x1F)
				imm21 := signExtendARM64((((raw>>5)&0x7FFFF)<<2)|((raw>>29)&0x3), 21)
				page := uint64(int64(pc&^0xFFF) + (imm21 << 12))
				if rd < len(adrp) {
					adrp[rd] = adrpState{valid: true, page: page, offset: offset}
				}
				continue
			case 0x10000000: // ADR Xd, target
				rd := int(raw & 0x1F)
				imm21 := signExtendARM64((((raw>>5)&0x7FFFF)<<2)|((raw>>29)&0x3), 21)
				target := uint64(int64(pc) + imm21)
				if rd < len(adrp) {
					adrp[rd] = adrpState{}
				}
				if s.tryPromoteCodePointerTarget(pc, target) {
					added = true
				}
				continue
			}
			// ADD Xd, Xn, #imm12{, LSL #12}
			if raw&0xFF800000 == 0x91000000 {
				rn := int((raw >> 5) & 0x1F)
				rd := int(raw & 0x1F)
				if rn < len(adrp) && adrp[rn].valid && (offset-adrp[rn].offset) <= 32*4 {
					imm := uint64((raw >> 10) & 0xFFF)
					if (raw>>22)&1 != 0 {
						imm <<= 12
					}
					target := adrp[rn].page + imm
					if s.tryPromoteCodePointerTarget(pc, target) {
						added = true
					}
				}
				if rd < len(adrp) {
					adrp[rd] = adrpState{}
				}
				continue
			}
			// Reset ADRP state at unconditional control flow barriers.
			switch raw & 0xFC000000 {
			case 0x94000000, 0x14000000:
				adrp = [31]adrpState{}
				continue
			}
			if raw&0xFFFFFC1F == 0xD65F0000 || raw == 0xD65F03C0 {
				adrp = [31]adrpState{}
				continue
			}
			clobberADRP(raw, func(reg int) {
				if reg >= 0 && reg < len(adrp) {
					adrp[reg] = adrpState{}
				}
			})
		}
	}
	return added
}

func (s *boundaryScanner) tryPromoteCodePointerTarget(pc, target uint64) bool {
	if target%4 != 0 || target == pc || s.regionFor(target) == nil {
		return false
	}
	if _, exists := s.entries[target]; exists {
		return false
	}
	// Do not promote jump targets internal to the caller function.
	if fStart, fSize, ok := s.isInsideKnownFunction(pc); ok {
		if target >= fStart && target < fStart+fSize {
			return false
		}
	}
	if _, _, covered := s.isInsideKnownFunction(target); covered {
		return false
	}
	if !s.looksLikeValidFunctionTarget(target) {
		return false
	}
	return s.add(target, 0, "", core.BoundaryCall, priorityCall)
}

func (s *boundaryScanner) looksLikeValidFunctionTarget(start uint64) bool {
	region := s.regionFor(start)
	if region == nil {
		return false
	}
	limit := region.Address + region.Size
	if next := s.index.Next(start); next > start && next < limit {
		limit = next
	}
	work := []uint64{start}
	visited := make(map[uint64]bool, 32)
	decoded := 0
	sawTerm := false
	for len(work) > 0 && decoded < 128 {
		addr := work[len(work)-1]
		work = work[:len(work)-1]
		if addr < start || addr >= limit || visited[addr] {
			continue
		}
		visited[addr] = true
		raw, okRaw := s.rawWord(addr)
		if !okRaw || raw == 0 || raw == 0xffffffff {
			return false
		}
		if decoded == 0 && isARM64PrologueHint(raw) {
			decoded++
			work = append(work, addr+4)
			continue
		}
		inst, ok := s.decode(addr)
		if !ok {
			return false
		}
		if decoded == 0 && (inst.Op == arm64asm.BRK || inst.Op == arm64asm.HLT) {
			return false
		}
		decoded++
		if isARM64BoundaryTerminator(inst) {
			sawTerm = true
			continue
		}
		if tgt, hasTgt := branchTarget(inst, addr); hasTgt && inst.Op != arm64asm.BL && tgt >= start && tgt < limit {
			work = append(work, tgt)
		}
		work = append(work, addr+4)
	}
	return decoded >= 1 && sawTerm
}

func (s *boundaryScanner) addSymbols() {
	for _, symbol := range s.image.Symbols {
		if symbol.Name == "" || symbol.Kind != sym.SymbolFunction || symbol.Imported {
			continue
		}
		// Objective-C metadata recovery synthesizes objc_msgSend shims that
		// were not container symbols. Keep only the recovered names that
		// replace an existing container entry, so the image's function sample
		// stays stable without losing container-backed methods.
		if symbol.Source == sym.SourceObjCMetadata && !symbol.Container {
			continue
		}
		s.add(symbol.Address, symbol.Size, symbol.Name, core.BoundarySymbol, prioritySymbol)
	}
}

func (s *boundaryScanner) addEHFrame() {
	for _, entry := range ehframe.EntriesWithOrder(s.hints.EHFrame, s.hints.EHFrameAddr, binary.LittleEndian, 8) {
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

func (s *boundaryScanner) decode(address uint64) (arm64asm.Inst, bool) {
	region := s.regionFor(address)
	if region == nil {
		return arm64asm.Inst{}, false
	}
	data := s.regionData(region)
	offset := address - region.Address
	if offset+4 > uint64(len(data)) {
		return arm64asm.Inst{}, false
	}
	raw := binary.LittleEndian.Uint32(data[offset:])
	if inst, ok := pacInstruction(raw); ok {
		return inst, true
	}
	inst, err := arm64asm.Decode(data[offset:])
	if err != nil {
		return arm64asm.Inst{}, false
	}
	return inst, true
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
		end := address + 4
		if end > limit {
			continue
		}
		if end > maxEnd {
			maxEnd = end
		}
		switch inst.Op {
		case arm64asm.BL:
			if target, ok := branchTarget(inst, address); ok {
				calls = append(calls, target)
			}
			work = append(work, end)
		case arm64asm.B:
			isCond := false
			if len(inst.Args) > 0 {
				_, isCond = inst.Args[0].(arm64asm.Cond)
			}
			if target, ok := branchTarget(inst, address); ok {
				if target >= start && target < limit {
					work = append(work, target)
				} else if !isCond && target&3 == 0 && s.regionFor(target) != nil {
					if _, _, covered := s.isInsideKnownFunction(target); !covered {
						calls = append(calls, target)
					}
				}
			}
			// Conditional branch B.cond carries arm64asm.Cond in Args[0] and
			// falls through to the next instruction when not taken.
			if isCond {
				work = append(work, end)
			}
		case arm64asm.CBZ, arm64asm.CBNZ, arm64asm.TBZ, arm64asm.TBNZ:
			if target, ok := branchTarget(inst, address); ok && target >= start && target < limit {
				work = append(work, target)
			}
			work = append(work, end)
		case arm64asm.RET, arm64asm.BR, arm64asm.BRK, arm64asm.HLT:
			// No successors inside this function.
		default:
			work = append(work, end)
		}
	}
	return maxEnd, calls
}

// branchTarget returns the direct target of a branch or call. Conditional
// branches carry the condition in Args[0] and the label in Args[1].
func branchTarget(inst arm64asm.Inst, address uint64) (uint64, bool) {
	for _, arg := range inst.Args {
		if arg == nil {
			break
		}
		if offset, ok := arg.(arm64asm.PCRel); ok {
			return address + uint64(int64(offset)), true
		}
	}
	return 0, false
}

func (s *boundaryScanner) finishMetadataRanges() {
	addresses := s.index.Sorted()
	for idx, address := range addresses {
		entry := s.entries[address]
		if entry.Size != 0 || entry.Source == core.BoundaryEntry {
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

// addTailScan recovers functions that no metadata mentions. AArch64
// instructions are fixed-width, so every four-byte slot is a candidate; the
// scan trusts a slot only when the decoder accepts it and the instruction can
// start a function.
func (s *boundaryScanner) addTailScan() {
	s.addTailScanCovered(true)
}

func (s *boundaryScanner) addTailScanCovered(positiveOnly bool) {
	covered := make([]core.FunctionBoundary, 0, len(s.entries))
	for _, entry := range s.entries {
		if !positiveOnly || entry.Size > 0 {
			covered = append(covered, entry.FunctionBoundary)
		}
	}
	sort.Slice(covered, func(i, j int) bool { return covered[i].Address < covered[j].Address })
	for _, region := range s.hints.ExecSections {
		start := region.Address
		end := region.Address + region.Size
		if end < start {
			end = ^uint64(0)
		}
		cursor := start
		for _, function := range covered {
			if function.Address < start || function.Address >= end {
				continue
			}
			if function.Address > cursor {
				s.scanGap(cursor, function.Address)
			}
			funcEnd := function.Address + function.Size
			if funcEnd < function.Address || funcEnd > end {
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

func (s *boundaryScanner) rawWord(address uint64) (uint32, bool) {
	region := s.regionFor(address)
	if region == nil {
		return 0, false
	}
	data := s.regionData(region)
	offset := address - region.Address
	if offset+4 > uint64(len(data)) {
		return 0, false
	}
	return binary.LittleEndian.Uint32(data[offset:]), true
}

func isARM64PrologueHint(raw uint32) bool {
	// PACIASP (0xd503233f), PACIBSP (0xd503237f), BTI c/j/jc (0xd503245f/9f/df).
	return raw == 0xd503233f || raw == 0xd503237f || (raw&0xffffff3f) == 0xd503241f
}

func (s *boundaryScanner) scanGap(start, end uint64) {
	afterBoundary := true
	steps := 0
	for address := start; end >= 4 && address <= end-4; {
		steps++
		if steps&255 == 0 && s.hints.Context != nil && s.hints.Context.Err() != nil {
			return
		}
		raw, hasRaw := s.rawWord(address)
		if hasRaw && isARM64PrologueHint(raw) {
			if afterBoundary {
				s.add(address, 0, "", core.BoundaryScan, priorityScan)
				afterBoundary = false
			}
			address += 4
			continue
		}
		inst, ok := s.decode(address)
		if !ok {
			afterBoundary = true
			address += 4
			continue
		}
		if inst.Op == arm64asm.NOP {
			address += 4
			continue
		}
		if inst.Op == arm64asm.BRK || inst.Op == arm64asm.HLT {
			afterBoundary = true
			address += 4
			continue
		}
		if afterBoundary && isARM64Prologue(inst) {
			s.add(address, 0, "", core.BoundaryScan, priorityScan)
			afterBoundary = false
			address += 4
			continue
		}
		if afterBoundary && hasRaw && raw != 0 && s.isARM64LeafCandidate(address, end) {
			s.add(address, 0, "", core.BoundaryScan, priorityScan)
			afterBoundary = false
			address += 4
			continue
		}
		afterBoundary = isARM64BoundaryTerminator(inst)
		address += 4
	}
}

func (s *boundaryScanner) isARM64LeafCandidate(address, end uint64) bool {
	nonNop := 0
	for i := uint64(0); i < 32; i++ {
		cur := address + i*4
		if cur+4 > end {
			return false
		}
		raw, okRaw := s.rawWord(cur)
		if !okRaw || raw == 0 {
			return false
		}
		if raw>>16 == 0 {
			return false
		}
		inst, ok := s.decode(cur)
		if !ok {
			return false
		}
		switch inst.Op {
		case arm64asm.BRK, arm64asm.HLT:
			return false
		case arm64asm.NOP:
			continue
		case arm64asm.RET:
			return nonNop > 0
		case arm64asm.BR:
			if s.allowBRLeaf && len(inst.Args) > 0 {
				switch reg := inst.Args[0].(type) {
				case arm64asm.Reg:
					if reg == arm64asm.X16 || reg == arm64asm.X17 {
						return nonNop > 0
					}
				case arm64asm.RegSP:
					if name, _, ok := registerSPName(reg); ok && (name == "x16" || name == "x17") {
						return nonNop > 0
					}
				}
			}
			return false
		case arm64asm.B:
			isCond := false
			if len(inst.Args) > 0 {
				_, isCond = inst.Args[0].(arm64asm.Cond)
			}
			target, okT := branchTarget(inst, cur)
			if !okT || s.regionFor(target) == nil {
				return false
			}
			if !isCond {
				return nonNop > 0 || target != cur
			}
			nonNop++
		case arm64asm.CBZ, arm64asm.CBNZ, arm64asm.TBZ, arm64asm.TBNZ:
			target, okT := branchTarget(inst, cur)
			if !okT || s.regionFor(target) == nil {
				return false
			}
			nonNop++
		default:
			nonNop++
		}
	}
	return false
}

func isARM64BoundaryTerminator(inst arm64asm.Inst) bool {
	switch inst.Op {
	case arm64asm.RET, arm64asm.BR, arm64asm.BRK, arm64asm.HLT:
		return true
	case arm64asm.B:
		// Unconditional B only (conditional B.cond carries Cond in Args[0]).
		if len(inst.Args) > 0 {
			if _, isCond := inst.Args[0].(arm64asm.Cond); isCond {
				return false
			}
		}
		return true
	}
	return false
}

// isARM64Prologue recognizes stack-frame prologues emitted by Clang/GCC/Go:
// STP ... [sp, #-N]!, SUB sp, sp, #imm, or STR x30, [sp, #-N]!.
func isARM64Prologue(inst arm64asm.Inst) bool {
	isSPArg := func(arg arm64asm.Arg) bool {
		switch r := arg.(type) {
		case arm64asm.RegSP:
			name, _, ok := registerSPName(r)
			return ok && name == "sp"
		case arm64asm.Reg:
			return r == arm64asm.SP
		}
		return false
	}
	switch inst.Op {
	case arm64asm.STP:
		for _, arg := range inst.Args {
			if arg == nil {
				break
			}
			if mem, ok := arg.(arm64asm.MemImmediate); ok && mem.Mode == arm64asm.AddrPreIndex {
				if baseName, _, ok := registerSPName(mem.Base); ok && baseName == "sp" {
					if disp, ok := memImmediateDisplacement(mem); ok && disp < 0 {
						return true
					}
				}
			}
		}
	case arm64asm.SUB:
		if len(inst.Args) >= 2 && isSPArg(inst.Args[0]) && isSPArg(inst.Args[1]) {
			return true
		}
	case arm64asm.STR:
		if len(inst.Args) >= 2 {
			if r0, ok := inst.Args[0].(arm64asm.Reg); ok && r0 == arm64asm.X30 {
				if mem, ok := inst.Args[1].(arm64asm.MemImmediate); ok && mem.Mode == arm64asm.AddrPreIndex {
					if baseName, _, ok := registerSPName(mem.Base); ok && baseName == "sp" {
						return true
					}
				}
			}
		}
	}
	return false
}
