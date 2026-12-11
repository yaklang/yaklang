package arm

import (
	"context"
	"encoding/binary"
	"sort"

	"golang.org/x/arch/arm/armasm"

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

type armBoundary struct {
	core.FunctionBoundary
	priority boundaryPriority
}

type boundaryScanner struct {
	reader         *core.ByteReader
	hints          core.BoundaryHints
	image          *core.Image
	entries        map[uint64]*armBoundary
	index          boundindex.Index
	sizedStarts    []uint64
	sizedMaxEnd    []uint64
	dirtySized     []uint64
	data           map[uint64][]byte
	vectorTableEnd map[uint64]uint64
	stats          core.BoundaryStats
	// defaultMode is the encoding of the image entry point. It decides the mode
	// of every function that no symbol marks.
	defaultMode string
}

// DiscoverBoundaries finds 32-bit ARM function starts. Format metadata, symbols,
// .eh_frame, the entry point, direct BL targets and a prologue scan contribute
// candidates. It never builds LowIR; asm2lowir calls Parse once per function.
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
		reader:         reader,
		hints:          hints,
		image:          image,
		entries:        make(map[uint64]*armBoundary),
		data:           make(map[uint64][]byte),
		vectorTableEnd: make(map[uint64]uint64),
	}
	// The target default mode or entry point records the encoding of the code
	// the compiler emitted most of: an odd address or Thumb-only target (e.g.
	// Cortex-M) means Thumb.
	scanner.defaultMode = "arm"
	if isThumbMode(hints.DefaultMode) {
		scanner.defaultMode = "thumb"
	}
	if entry := image.Entry; entry != nil && *entry%2 == 1 {
		scanner.defaultMode = "thumb"
	}
	scanner.addSymbols()
	scanner.addEHFrame()
	scanner.addFunctionStarts()
	scanner.addInitArrays()
	scanner.addPLT()
	scanner.addCortexMVectorSeeds()
	if entry := image.Entry; entry != nil && scanner.vectorTableEnd[*entry] == 0 {
		mode := scanner.modeFor(*entry &^ 1)
		if *entry%2 == 1 {
			mode = "thumb"
		}
		scanner.addWithMode(*entry, 0, "", core.BoundaryEntry, priorityEntry, mode)
	}
	scanner.markThumbFromSymbols()
	// Always run the call-graph walk to a fixpoint across ARM/Thumb transitions.
	if !hints.Budgeted {
		for pass := 0; pass < 8; pass++ {
			prev := len(scanner.entries)
			if err := scanner.walkDirectCalls(); err != nil {
				return core.BoundaryResult{}, err
			}
			scanner.walkThumbCalls()
			if len(scanner.entries) == prev {
				break
			}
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
		for pass := 0; pass < 8; pass++ {
			prev := len(scanner.entries)
			if err := scanner.walkDirectCalls(); err != nil {
				return core.BoundaryResult{}, err
			}
			scanner.walkThumbCalls()
			if len(scanner.entries) == prev {
				break
			}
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
	// An odd address marks Thumb code; the instruction stream itself starts at
	// the aligned address.
	address &^= 1
	if s.regionFor(address) == nil {
		return false
	}
	// ELF also carries marker symbols such as go:textfipsstart whose size is
	// one byte; a size smaller than one Thumb instruction is not a real range,
	// so let the next boundary decide it.
	if size < 2 {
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
			if size > 0 {
				s.dirtySized = append(s.dirtySized, address)
			}
		} else {
			if existing.Size == 0 && size != 0 {
				existing.Size = size
				s.dirtySized = append(s.dirtySized, address)
			}
			if existing.Name == "" && name != "" {
				existing.Name = name
			}
		}
		return false
	}
	s.entries[address] = &armBoundary{
		FunctionBoundary: core.FunctionBoundary{Address: address, Size: size, Name: name, Source: source},
		priority:         priority,
	}
	s.index.Add(address)
	if size > 0 {
		s.dirtySized = append(s.dirtySized, address)
	}
	return true
}

// addCortexMVectorSeeds recognizes a Cortex-M exception vector table at the
// start of an executable region when no symbols or entry point exist, seeding
// Thumb handler boundaries so recursive BL descent recovers each function.
func (s *boundaryScanner) addCortexMVectorSeeds() {
	if s.image == nil || len(s.entries) > 0 {
		return
	}
	for _, region := range s.hints.ExecSections {
		if region.Size < 16 {
			continue
		}
		data := s.regionData(&region)
		if len(data) < 16 {
			continue
		}
		sp := binary.LittleEndian.Uint32(data[0:4])
		if sp == 0 || sp&3 != 0 || sp < 0x10000000 || sp >= 0x40000000 {
			continue
		}
		reset := binary.LittleEndian.Uint32(data[4:8])
		if reset&1 == 0 {
			continue
		}
		resetAddr := uint64(reset &^ 1)
		if resetAddr < region.Address+8 || resetAddr >= region.Address+region.Size {
			continue
		}
		if s.image.Entry != nil && *s.image.Entry != 0 &&
			*s.image.Entry != region.Address &&
			*s.image.Entry != uint64(reset) &&
			(*s.image.Entry&^1) != resetAddr {
			continue
		}
		seeds := []uint64{resetAddr}
		seen := map[uint64]bool{resetAddr: true}
		vecWords := 2
		for i := 2; i < 64 && uint64((i+1)*4) <= uint64(len(data)) && region.Address+uint64(i*4) < resetAddr; i++ {
			w := binary.LittleEndian.Uint32(data[i*4 : i*4+4])
			if w == 0 {
				vecWords = i + 1
				continue
			}
			if w&1 == 1 {
				addr := uint64(w &^ 1)
				if addr >= region.Address+8 && addr < region.Address+region.Size {
					if !seen[addr] {
						seen[addr] = true
						seeds = append(seeds, addr)
					}
					vecWords = i + 1
					continue
				}
			}
			break
		}
		s.defaultMode = "thumb"
		s.vectorTableEnd[region.Address] = region.Address + uint64(vecWords*4)
		for _, addr := range seeds {
			s.addWithMode(addr, 0, "", core.BoundaryEntry, priorityEntry, "thumb")
		}
		return
	}
}

func (s *boundaryScanner) addSymbols() {
	for _, symbol := range s.image.Symbols {
		if symbol.Name == "" || symbol.Kind != sym.SymbolFunction || symbol.Imported {
			continue
		}
		// ARM ELF marks Thumb code by setting the low bit of st_value, and the
		// mapping symbols $a, $t and $d mark the start of an ARM, Thumb or data
		// run. Both carry the mode in the low bit.
		mode := s.modeFor(symbol.Address &^ 1)
		if symbol.Address%2 == 1 {
			mode = "thumb"
		}
		if symbol.Name == "$d" {
			// A data run is not a function.
			continue
		}
		s.addWithMode(symbol.Address, symbol.Size, symbol.Name, core.BoundarySymbol, prioritySymbol, mode)
	}
}

func (s *boundaryScanner) addEHFrame() {
	for _, entry := range ehframe.EntriesWithOrder(s.hints.EHFrame, s.hints.EHFrameAddr, binary.LittleEndian, 4) {
		s.add(entry.Location, entry.Range, "", core.BoundaryEHFrame, priorityEHFrame)
	}
}

func (s *boundaryScanner) addFunctionStarts() {
	for _, address := range s.hints.FunctionStarts {
		mode := s.modeFor(address &^ 1)
		if address%2 == 1 {
			mode = "thumb"
		}
		s.addWithMode(address, 0, "", core.BoundaryFunctionStart, priorityFunctionStart, mode)
	}
}

func (s *boundaryScanner) addInitArrays() {
	for _, address := range s.hints.InitTargets {
		mode := s.modeFor(address &^ 1)
		if address%2 == 1 {
			mode = "thumb"
		}
		s.addWithMode(address, 0, "", core.BoundaryInitArray, priorityInitArray, mode)
	}
}

func (s *boundaryScanner) addPLT() {
	for _, entry := range s.hints.PLTTargets {
		// The linker writes PLT stubs in ARM mode even when the rest of the
		// image is Thumb. The ARMv7 stub is three instructions: add ip, pc;
		// add ip, ip; ldr pc, [ip]. The literal lives in the GOT.
		s.addWithMode(entry.Address, 12, entry.Name, core.BoundaryPLT, priorityPLT, "arm")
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

func (s *boundaryScanner) decode(address uint64) (armasm.Inst, bool) {
	region := s.regionFor(address)
	if region == nil {
		return armasm.Inst{}, false
	}
	data := s.regionData(region)
	offset := address - region.Address
	if offset+4 > uint64(len(data)) {
		return armasm.Inst{}, false
	}
	inst, err := armasm.Decode(data[offset:], armasm.ModeARM)
	if err != nil {
		return armasm.Inst{}, false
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
	for address, entry := range s.entries {
		if entry != nil && entry.Mode == "thumb" {
			continue
		}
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
					s.dirtySized = append(s.dirtySized, start)
				}
			}
		}
		for _, target := range calls {
			mode := "arm"
			if target%2 == 1 {
				mode = "thumb"
				target &^= 1
			}
			if _, exists := s.entries[target]; exists || processed[target] {
				continue
			}
			if s.insideExisting(target) {
				// A call into the middle of a known range is a decoding
				// artifact: a Thumb BLX reaches an ARM PLT stub through an odd
				// address, and rounding it produces an address two bytes into
				// the stub.
				continue
			}
			if s.addWithMode(target, 0, "", core.BoundaryCall, priorityCall, mode) && mode == "arm" {
				queue = append(queue, target)
			}
		}
	}
	return nil
}

func (s *boundaryScanner) rebuildSizedIndex() {
	s.dirtySized = s.dirtySized[:0]
	starts := s.sizedStarts[:0]
	for start, entry := range s.entries {
		if entry.Size > 0 {
			starts = append(starts, start)
		}
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i] < starts[j] })
	maxEnd := make([]uint64, len(starts))
	var running uint64
	for i, start := range starts {
		end := start + s.entries[start].Size
		if end < start {
			end = ^uint64(0)
		}
		if end > running {
			running = end
		}
		maxEnd[i] = running
	}
	s.sizedStarts = starts
	s.sizedMaxEnd = maxEnd
}

// insideExisting reports whether one address falls inside a range another
// boundary already covers.
func (s *boundaryScanner) insideExisting(address uint64) bool {
	if len(s.dirtySized) >= 64 {
		s.rebuildSizedIndex()
	}
	if pos := sort.Search(len(s.sizedStarts), func(i int) bool { return s.sizedStarts[i] >= address }); pos > 0 {
		if s.sizedMaxEnd[pos-1] > address {
			return true
		}
	}
	for _, start := range s.dirtySized {
		entry := s.entries[start]
		if entry == nil || entry.Size == 0 || address <= start {
			continue
		}
		if address < start+entry.Size {
			return true
		}
	}
	return false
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
		base := baseOp(inst.Op)
		switch base {
		case armasm.BL:
			if target, ok := staticTarget(inst, address); ok {
				calls = append(calls, target)
			}
			work = append(work, end)
		case armasm.BLX:
			// Immediate ARM BLX always switches to Thumb mode; tag bit 0 so
			// walkDirectCalls records Thumb mode on the target boundary.
			if target, ok := staticTarget(inst, address); ok {
				calls = append(calls, target|1)
			}
			work = append(work, end)
		case armasm.B:
			cond := condition(inst.Op)
			if target, ok := staticTarget(inst, address); ok {
				if target >= start && target < limit {
					work = append(work, target)
				} else if target&3 == 0 && s.regionFor(target) != nil && !s.insideExisting(target) {
					if cond == "al" || cond == "nv" || target < start {
						calls = append(calls, target)
					}
				}
			}
			// Conditional branches (B.cond where cond != AL/NV) also fall through.
			if cond != "al" && cond != "nv" {
				work = append(work, end)
			}
		case armasm.POP:
			// POP {..., pc} returns from the function unless predicated.
			isRet := false
			if len(inst.Args) > 0 {
				if list, ok := inst.Args[0].(armasm.RegList); ok && list&(1<<15) != 0 {
					cond := condition(inst.Op)
					isRet = cond == "al" || cond == "nv"
				}
			}
			if !isRet {
				work = append(work, end)
			}
		case armasm.SVC:
			// Supervisor calls (Linux EABI syscalls) return to the following instruction.
			work = append(work, end)
		case armasm.LDR:
			if dst, ok := inst.Args[0].(armasm.Reg); ok && dst == armasm.PC {
				if mem, okM := inst.Args[1].(armasm.Mem); okM && mem.Base == armasm.PC && mem.Sign > 0 && mem.Shift == armasm.ShiftLeft && mem.Count == 2 {
					if region := s.regionFor(address); region != nil {
						data := s.regionData(region)
						tableStart := address + 8
						minTarget := limit
						for i := uint64(0); i < 256; i++ {
							entryAddr := tableStart + i*4
							if entryAddr+4 > minTarget || entryAddr+4 > limit {
								break
							}
							off := entryAddr - region.Address
							if off+4 > uint64(len(data)) {
								break
							}
							target := uint64(binary.LittleEndian.Uint32(data[off : off+4]))
							if target < start || target >= limit || target&3 != 0 {
								break
							}
							if target >= tableStart && target < minTarget {
								minTarget = target
							}
							work = append(work, target)
							if entryAddr+4 > maxEnd {
								maxEnd = entryAddr + 4
							}
						}
					}
					if cond := condition(inst.Op); cond != "al" && cond != "nv" {
						work = append(work, end)
					}
					continue
				}
			}
			work = append(work, end)
		case armasm.ADD:
			if dst, ok := inst.Args[0].(armasm.Reg); ok && dst == armasm.PC {
				if src, okS := inst.Args[1].(armasm.Reg); okS && src == armasm.PC {
					if sh, okSh := inst.Args[2].(armasm.RegShift); okSh && sh.Shift == armasm.ShiftLeft && sh.Count == 2 {
						tableStart := address + 8
						minTarget := limit
						for i := uint64(0); i < 256; i++ {
							entryAddr := tableStart + i*4
							if entryAddr+4 > minTarget || entryAddr+4 > limit {
								break
							}
							ti, okT := s.decode(entryAddr)
							if !okT || baseOp(ti.Op) != armasm.B {
								break
							}
							target, okTarget := staticTarget(ti, entryAddr)
							if !okTarget || target < start || target >= limit {
								break
							}
							if target >= tableStart && target < minTarget {
								minTarget = target
							}
							work = append(work, target)
							if entryAddr+4 > maxEnd {
								maxEnd = entryAddr + 4
							}
						}
						if cond := condition(inst.Op); cond != "al" && cond != "nv" {
							work = append(work, end)
						}
						continue
					}
				} else if src, okS := inst.Args[1].(armasm.Reg); okS && src != armasm.PC {
					_, isRegOff := inst.Args[2].(armasm.Reg)
					_, isShiftOff := inst.Args[2].(armasm.RegShift)
					if isRegOff || isShiftOff {
						if region := s.regionFor(address); region != nil {
							data := s.regionData(region)
							tableStart := address + 4
							minTarget := limit
							foundAny := false
							for i := uint64(0); i < 256; i++ {
								entryAddr := tableStart + i*4
								if entryAddr+4 > minTarget || entryAddr+4 > limit {
									break
								}
								off := entryAddr - region.Address
								if off+4 > uint64(len(data)) {
									break
								}
								rel := int64(int32(binary.LittleEndian.Uint32(data[off : off+4])))
								targetI := int64(tableStart) + rel
								if targetI < 0 {
									break
								}
								target := uint64(targetI)
								if target < start || target >= limit || target&3 != 0 {
									break
								}
								if target >= tableStart && target < minTarget {
									minTarget = target
								}
								work = append(work, target)
								foundAny = true
								if entryAddr+4 > maxEnd {
									maxEnd = entryAddr + 4
								}
							}
							if foundAny {
								if cond := condition(inst.Op); cond != "al" && cond != "nv" {
									work = append(work, end)
								}
								continue
							}
						}
					}
				}
			}
			work = append(work, end)
		case armasm.BX, armasm.BKPT:
			// Conditional BX also falls through.
			if cond := condition(inst.Op); cond != "al" && cond != "nv" {
				work = append(work, end)
			}
		default:
			work = append(work, end)
		}
	}
	return maxEnd, calls
}

// staticTarget returns the branch target of one decoded instruction.
func staticTarget(inst armasm.Inst, address uint64) (uint64, bool) {
	for _, arg := range inst.Args {
		if arg == nil {
			break
		}
		if offset, ok := pcRelative(arg); ok {
			return address + 8 + uint64(offset), true
		}
	}
	return 0, false
}

func (s *boundaryScanner) finishRanges() {
	addresses := s.index.Sorted()
	for idx, address := range addresses {
		entry := s.entries[address]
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
		// A range never crosses the next boundary. The recursive descent can
		// walk past a boundary it did not know about, and an overlapping range
		// would decode the same bytes twice.
		if next > address && (entry.Size == 0 || entry.Size > next-address) {
			entry.Size = next - address
		}
	}
}

// addTailScan recovers functions that no metadata mentions. ARM instructions
// are fixed width, so every four-byte slot is a candidate; the scan trusts a
// slot only when the decoder accepts it and the instruction can start a
// function.
func (s *boundaryScanner) addTailScan() {
	covered := make([]core.FunctionBoundary, 0, len(s.entries))
	for _, entry := range s.entries {
		covered = append(covered, entry.FunctionBoundary)
	}
	sort.Slice(covered, func(i, j int) bool { return covered[i].Address < covered[j].Address })
	for _, region := range s.hints.ExecSections {
		start := region.Address
		end := region.Address + region.Size
		if end < start {
			end = ^uint64(0)
		}
		cursor := start
		if vecEnd := s.vectorTableEnd[region.Address]; vecEnd > cursor && vecEnd <= end {
			cursor = vecEnd
		}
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

// scanGap recovers a function start that neither a symbol nor the call graph
// reached. The scan is conservative: a candidate must follow padding or an
// unconditional branch/return, because anything else is mid-function.
func (s *boundaryScanner) scanGap(start, end uint64) {
	// A Thumb image is mostly Thumb but carries ARM PLT stubs, so the scan step
	// follows the region, not the image default.
	step := uint64(4)
	if s.modeFor(start) == "thumb" {
		step = 2
	}
	padding := true
	steps := 0
	for address := start; end >= step && address <= end-step; {
		steps++
		if steps&255 == 0 && s.hints.Context != nil && s.hints.Context.Err() != nil {
			return
		}
		inst, size, ok := s.decodeAny(address)
		if !ok {
			padding = true
			address += step
			continue
		}
		base := baseOp(inst.Op)
		if base == armasm.NOP {
			address += uint64(size)
			continue
		}
		if padding && plausibleFunctionStart(inst) {
			s.addWithMode(address, 0, "", core.BoundaryScan, priorityScan, s.modeFor(address))
			padding = false
			address += uint64(size)
			continue
		}
		if padding && step == 2 {
			if region := s.regionFor(address); region != nil && s.vectorTableEnd[region.Address] > 0 && s.isThumbLeafCandidate(address, end) {
				s.addWithMode(address, 0, "", core.BoundaryScan, priorityScan, "thumb")
				padding = false
				address += uint64(size)
				continue
			}
		}
		padding = isARMUnconditionalTerminator(inst)
		address += uint64(size)
	}
}

func (s *boundaryScanner) isThumbLeafCandidate(address, end uint64) bool {
	region := s.regionFor(address)
	if region == nil {
		return false
	}
	data := s.regionData(region)
	cur := address
	var state thumbState
	nonNop := 0
	for steps := 0; steps < 32 && cur+2 <= end; steps++ {
		off := cur - region.Address
		if off+2 > uint64(len(data)) {
			return false
		}
		hw := binary.LittleEndian.Uint16(data[off : off+2])
		if hw == 0 {
			return false
		}
		avail := uint64(4)
		if off+4 > uint64(len(data)) {
			avail = 2
		}
		decoded, sz := decodeThumb(data[off:off+avail], &state)
		if decoded.undefined || sz == 0 {
			return false
		}
		if decoded.compare != nil {
			nonNop++
			cur += uint64(sz)
			continue
		}
		if decoded.opaque != "" {
			if decoded.opaque == "tbb" || decoded.opaque == "tbh" {
				return nonNop > 0
			}
			nonNop++
			cur += uint64(sz)
			continue
		}
		base := baseOp(decoded.inst.Op)
		if base == armasm.NOP {
			cur += uint64(sz)
			continue
		}
		if base == armasm.UNDEF || base == armasm.BKPT {
			return false
		}
		cond := condition(decoded.inst.Op)
		if cond == "al" || cond == "nv" {
			if base == armasm.BX {
				return nonNop > 0
			}
			if base == armasm.POP {
				if len(decoded.inst.Args) > 0 {
					if list, ok := decoded.inst.Args[0].(armasm.RegList); ok && list&(1<<15) != 0 {
						return nonNop > 0
					}
				}
			}
			if base == armasm.B {
				target, okT := thumbStaticTarget(decoded.inst, cur, sz)
				if !okT || s.regionFor(target) == nil {
					return false
				}
				return nonNop > 0
			}
		}
		nonNop++
		cur += uint64(sz)
	}
	return false
}

func isARMUnconditionalTerminator(inst armasm.Inst) bool {
	cond := condition(inst.Op)
	if cond != "al" && cond != "nv" {
		return false
	}
	switch baseOp(inst.Op) {
	case armasm.B, armasm.BX, armasm.BKPT:
		return true
	case armasm.POP:
		if len(inst.Args) > 0 {
			if list, ok := inst.Args[0].(armasm.RegList); ok && list&(1<<15) != 0 {
				return true
			}
		}
	case armasm.LDM:
		// LDMIA sp!, {..., pc}
		if len(inst.Args) >= 2 {
			if list, ok := inst.Args[1].(armasm.RegList); ok && list&(1<<15) != 0 {
				return true
			}
		}
	}
	return false
}

// plausibleFunctionStart matches genuine ARM/Thumb prologues:
// PUSH {..., lr} / PUSH {callee-saves}, STMDB sp!, {..., lr}, or SUB sp, sp, #imm.
func plausibleFunctionStart(inst armasm.Inst) bool {
	cond := condition(inst.Op)
	if cond != "al" && cond != "nv" {
		return false
	}
	switch baseOp(inst.Op) {
	case armasm.PUSH:
		return true
	case armasm.STMDB:
		// push.w / stmdb sp!, {..., lr}
		if len(inst.Args) >= 2 {
			if reg, ok := inst.Args[0].(armasm.Reg); ok && reg == armasm.SP {
				return true
			}
			if regX, ok := inst.Args[0].(armasm.RegX); ok && regX.Reg == armasm.SP {
				return true
			}
		}
	case armasm.SUB:
		if len(inst.Args) >= 2 {
			r0, ok0 := inst.Args[0].(armasm.Reg)
			r1, ok1 := inst.Args[1].(armasm.Reg)
			if ok0 && ok1 && r0 == armasm.SP && r1 == armasm.SP {
				return true
			}
		}
	}
	return false
}
