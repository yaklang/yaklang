package riscv

import (
	"encoding/binary"
	"sort"

	"golang.org/x/arch/riscv64/riscv64asm"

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

type riscvBoundary struct {
	core.FunctionBoundary
	priority boundaryPriority
}

type boundaryScanner struct {
	profile Profile
	reader  *core.ByteReader
	hints   core.BoundaryHints
	image   *core.Image
	entries map[uint64]*riscvBoundary
	index   boundindex.Index
	data    map[uint64][]byte
	stats   core.BoundaryStats
}

// discoverBoundaries finds RISC-V function starts from format metadata,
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
		entries: make(map[uint64]*riscvBoundary),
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
	if address%2 != 0 || s.regionFor(address) == nil {
		return false
	}
	// RISC-V instructions are at least two bytes wide; a smaller range is a
	// marker symbol, not a function.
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
	s.entries[address] = &riscvBoundary{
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
		// RISC-V ELF marks compressed instructions by setting the low bit.
		address := symbol.Address &^ 1
		s.add(address, symbol.Size, symbol.Name, core.BoundarySymbol, prioritySymbol)
	}
}

func (s *boundaryScanner) addEHFrame() {
	ptrSize := int(s.profile.Bits / 8)
	if ptrSize != 4 && ptrSize != 8 {
		ptrSize = 8
	}
	for _, entry := range ehframe.EntriesWithOrder(s.hints.EHFrame, s.hints.EHFrameAddr, binary.LittleEndian, ptrSize) {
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
		s.add(entry.Address, 8, entry.Name, core.BoundaryPLT, priorityPLT)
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

func (s *boundaryScanner) decode(address uint64) (riscv64asm.Inst, int, bool) {
	region := s.regionFor(address)
	if region == nil {
		return riscv64asm.Inst{}, 0, false
	}
	data := s.regionData(region)
	offset := address - region.Address
	if offset+2 > uint64(len(data)) {
		return riscv64asm.Inst{}, 0, false
	}
	inst, err := decodeRISCVInst(data[offset:])
	if err != nil || inst.Len <= 0 {
		return riscv64asm.Inst{}, 0, false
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
		case isCallInst(inst):
			if target, ok := jumpTarget(inst, address, size); ok {
				calls = append(calls, target)
			} else if target, ok := s.auipcJalrTarget(inst, address, start); ok {
				calls = append(calls, target)
			}
			work = append(work, end)
		case name == "jal" || name == "j" || name == "c.j":
			// Unconditional direct jump (jal with rd == x0, j, c.j): stay inside
			// the current function when the target lies within [start, limit)
			// instead of spawning a bogus call boundary or falling through.
			if target, ok := jumpTarget(inst, address, size); ok && target >= start && target < limit {
				work = append(work, target)
			}
		case isBranch(name):
			if target, ok := jumpTarget(inst, address, size); ok && target >= start && target < limit {
				work = append(work, target)
			}
			work = append(work, end)
		case isTerminatorInst(inst):
			// No successors inside this function (includes ret / jalr x0, 0(x1) / c.jr),
			// except AUIPC+JALR PC-relative tail calls or intra-function jumps.
			if name == "jalr" {
				if target, ok := s.auipcJalrTarget(inst, address, start); ok {
					if target >= start && target < limit {
						work = append(work, target)
					} else if s.regionFor(target) != nil {
						calls = append(calls, target)
					}
				}
			}
		default:
			work = append(work, end)
		}
	}
	return maxEnd, calls
}

// auipcJalrTarget resolves a RISC-V PC-relative AUIPC + JALR call/tail-call pair
// (the standard expansion of the pseudo-instructions `call sym` and `tail sym`).
func (s *boundaryScanner) auipcJalrTarget(inst riscv64asm.Inst, address, start uint64) (uint64, bool) {
	if opName(inst.Op) != "jalr" || address < start+4 || inst.Args[1] == nil {
		return 0, false
	}
	base, disp, ok := memoryOperand(inst.Args[1])
	if !ok || base == "" {
		return 0, false
	}
	prev, prevSize, ok := s.decode(address - 4)
	if !ok || prevSize != 4 || opName(prev.Op) != "auipc" || prev.Args[0] == nil || prev.Args[1] == nil {
		return 0, false
	}
	rd, _, ok := registerName(argRegister(prev.Args[0]))
	if !ok || rd != base {
		return 0, false
	}
	hi, ok := upperImmediate(prev.Args[1])
	if !ok {
		return 0, false
	}
	target := uint64(int64((address-4)+uint64(hi)<<12)+disp) &^ 1
	return target, true
}

// jumpTarget returns the immediate target of one branch or jump.
func jumpTarget(inst riscv64asm.Inst, address uint64, size int) (uint64, bool) {
	for _, arg := range inst.Args {
		if arg == nil {
			break
		}
		if value, ok := signedImmediate(arg); ok && value != 0 {
			return address + uint64(value), true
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
	for address := start; address+2 <= end; {
		steps++
		if steps&255 == 0 && s.hints.Context != nil && s.hints.Context.Err() != nil {
			return
		}
		inst, size, ok := s.decode(address)
		if !ok {
			afterBoundary = true
			address += 2
			continue
		}
		name := opName(inst.Op)
		if name == "nop" || name == "c.nop" {
			address += uint64(size)
			continue
		}
		if afterBoundary && isRISCVPrologue(inst, name) {
			s.add(address, 0, "", core.BoundaryScan, priorityScan)
			afterBoundary = false
			address += uint64(size)
			continue
		}
		afterBoundary = isRISCVUnconditionalTerminator(inst, name)
		address += uint64(size)
	}
}

func isRISCVUnconditionalTerminator(inst riscv64asm.Inst, name string) bool {
	switch name {
	case "j", "jr", "c.j", "c.jr", "ret", "tail", "ebreak", "c.ebreak", "mret", "sret", "uret":
		return true
	case "jal", "jalr":
		return !isCallInst(inst)
	}
	return false
}

// isRISCVPrologue matches standard and RVC compressed RISC-V prologues:
// `addi sp, sp, -N`, `c.addi16sp sp, -N`, `c.addi sp, -N`, or `-msave-restore`
// millicode `jal t0, __riscv_save_*`.
func isRISCVPrologue(inst riscv64asm.Inst, name string) bool {
	switch name {
	case "addi":
		if inst.Args[0] != nil && inst.Args[1] != nil && inst.Args[2] != nil {
			rd, _, ok0 := registerName(argRegister(inst.Args[0]))
			rs1, _, ok1 := registerName(argRegister(inst.Args[1]))
			imm, ok2 := signedImmediate(inst.Args[2])
			if ok0 && ok1 && ok2 && rd == "x2" && rs1 == "x2" && imm < 0 {
				return true
			}
		}
	case "c.addi16sp":
		for _, arg := range inst.Args {
			if arg == nil {
				break
			}
			if imm, ok := signedImmediate(arg); ok && imm < 0 {
				return true
			}
		}
	case "c.addi":
		if inst.Args[0] != nil {
			rd, _, ok0 := registerName(argRegister(inst.Args[0]))
			if ok0 && rd == "x2" {
				for _, arg := range inst.Args[1:] {
					if arg == nil {
						break
					}
					if imm, ok := signedImmediate(arg); ok && imm < 0 {
						return true
					}
				}
			}
		}
	case "jal":
		// GCC/Clang -msave-restore millicode prologue: `jal t0, __riscv_save_N`.
		if inst.Args[0] != nil {
			rd, _, ok0 := registerName(argRegister(inst.Args[0]))
			if ok0 && rd == "x5" {
				return true
			}
		}
	}
	return false
}
