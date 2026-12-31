package arm

import (
	"encoding/binary"
	"sort"
	"strings"

	"golang.org/x/arch/arm/armasm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// decodeAny decodes one instruction in the mode that address implies. It returns
// the instruction, its size and the mode.
func (s *boundaryScanner) decodeAny(address uint64) (armasm.Inst, int, bool) {
	if s.modeFor(address) == "thumb" {
		region := s.regionFor(address)
		if region == nil {
			return armasm.Inst{}, 0, false
		}
		data := s.regionData(region)
		offset := address - region.Address
		if offset+2 > uint64(len(data)) {
			return armasm.Inst{}, 0, false
		}
		size := 4
		if offset+4 > uint64(len(data)) {
			size = 2
		}
		decoded, decodedSize := decodeThumb(data[offset:offset+uint64(size)], &thumbState{})
		if decoded.undefined {
			return armasm.Inst{}, 0, false
		}
		return decoded.inst, decodedSize, true
	}
	inst, ok := s.decode(address)
	if !ok {
		return armasm.Inst{}, 0, false
	}
	return inst, 4, true
}

// modeFor returns the encoding mode one address decodes with. Only evidence
// decides: a boundary records its own mode, and a range whose format records a
// mode overrides it. A boundary with no mark follows the mode of the image
// entry point.
//
// Looking up the nearest marked boundary instead would be wrong twice: it is
// ambiguous when two marks bound the address, and it would let a Thumb function
// that follows the ARM PLT inherit the PLT mode.
func (s *boundaryScanner) modeFor(address uint64) string {
	if entry, ok := s.entries[address]; ok && entry.Mode != "" {
		return entry.Mode
	}
	for _, region := range s.hints.ModeRegions {
		if address >= region.Address && address-region.Address < region.Size {
			return region.Mode
		}
	}
	return s.defaultMode
}

// markThumbFromSymbols records the mode of every boundary that an odd symbol
// address or ARM ELF mapping symbol ($t/$a) identifies.
func (s *boundaryScanner) markThumbFromSymbols() {
	for _, symbol := range s.image.Symbols {
		if symbol.Name == "" {
			continue
		}
		address := symbol.Address &^ 1
		entry, ok := s.entries[address]
		if !ok {
			continue
		}
		if symbol.Address%2 == 1 {
			entry.Mode = "thumb"
			continue
		}
		if symbol.Name == "$t" || strings.HasPrefix(symbol.Name, "$t.") {
			entry.Mode = "thumb"
		} else if (symbol.Name == "$a" || strings.HasPrefix(symbol.Name, "$a.")) && entry.Mode == "" {
			entry.Mode = "arm"
		}
	}
}

// walkThumbCalls recovers Thumb functions by recursive descent. A stripped
// image has no symbols, so the call graph is the only reliable source: every BL
// target is a function, and the walk stops when the fall-through reaches
// another function.
func (s *boundaryScanner) walkThumbCalls() {
	queue := make([]uint64, 0, len(s.entries))
	for address, entry := range s.entries {
		if entry != nil && entry.Mode == "thumb" {
			queue = append(queue, address)
		}
	}
	sort.Slice(queue, func(i, j int) bool { return queue[i] < queue[j] })
	processed := make(map[uint64]bool, len(queue))
	for head := 0; head < len(queue); head++ {
		if head&63 == 0 && s.hints.Context != nil && s.hints.Context.Err() != nil {
			return
		}
		address := queue[head]
		if processed[address] {
			continue
		}
		processed[address] = true
		entry, ok := s.entries[address]
		if !ok || entry.Mode != "thumb" {
			continue
		}
		limit := s.nextBoundary(address)
		if entry.Size > 0 {
			if end := address + entry.Size; end < limit {
				limit = end
			}
		}
		end, calls := s.walkThumbFunction(address, limit)
		if end > address && (entry.Size == 0 || end-address > entry.Size) {
			entry.Size = end - address
			s.dirtySized = append(s.dirtySized, address)
		}
		for _, call := range calls {
			target := call.address
			if _, exists := s.entries[target]; exists || s.insideExisting(target) {
				continue
			}
			if s.addWithMode(target, 0, "", core.BoundaryCall, priorityCall, call.mode) && call.mode == "thumb" && !processed[target] {
				queue = append(queue, target)
			}
		}
	}
}

type thumbCallTarget struct {
	address uint64
	mode    string
}

// walkThumbFunction walks one Thumb function and returns its reached extent
// and direct call targets.
func (s *boundaryScanner) walkThumbFunction(start, limit uint64) (uint64, []thumbCallTarget) {
	type thumbWork struct {
		addr  uint64
		state thumbState
	}
	work := []thumbWork{{addr: start}}
	visited := make(map[uint64]bool)
	var calls []thumbCallTarget
	maxEnd := start
	for len(work) > 0 {
		item := work[len(work)-1]
		work = work[:len(work)-1]
		address := item.addr
		if address < start || address >= limit || visited[address] {
			continue
		}
		visited[address] = true
		var inst armasm.Inst
		var size int
		if s.modeFor(address) == "thumb" {
			region := s.regionFor(address)
			if region == nil {
				continue
			}
			data := s.regionData(region)
			offset := address - region.Address
			if offset+2 > uint64(len(data)) {
				continue
			}
			avail := uint64(4)
			if offset+4 > uint64(len(data)) {
				avail = 2
			}
			prevState := item.state
			decoded, decodedSize := decodeThumb(data[offset:offset+avail], &item.state)
			if decoded.undefined {
				continue
			}
			size = decodedSize
			end := address + uint64(size)
			if end > limit {
				continue
			}
			if end > maxEnd {
				maxEnd = end
			}
			if decoded.compare != nil {
				target := address + 4 + uint64(decoded.compare.target)
				if target >= start && target < limit {
					work = append(work, thumbWork{addr: target})
				}
				work = append(work, thumbWork{addr: end, state: item.state})
				continue
			}
			if decoded.opaque == "tbb" || decoded.opaque == "tbh" {
				if len(decoded.opaqueArgs) >= 1 && decoded.opaqueArgs[0] == armasm.PC {
					tableStart := address + 4
					entrySize := uint64(1)
					if decoded.opaque == "tbh" {
						entrySize = 2
					}
					minTarget := limit
					for i := uint64(0); i < 256; i++ {
						entryAddr := tableStart + i*entrySize
						if entryAddr+entrySize > minTarget || entryAddr+entrySize > limit {
							break
						}
						eoff := entryAddr - region.Address
						if eoff+entrySize > uint64(len(data)) {
							break
						}
						var val uint64
						if entrySize == 1 {
							val = uint64(data[eoff])
						} else {
							val = uint64(binary.LittleEndian.Uint16(data[eoff : eoff+2]))
						}
						target := tableStart + 2*val
						if target < tableStart || target >= limit {
							break
						}
						if target < minTarget {
							minTarget = target
						}
						work = append(work, thumbWork{addr: target})
						if entryAddr+entrySize > maxEnd {
							maxEnd = entryAddr + entrySize
						}
					}
				}
				if prevState.length > 0 {
					work = append(work, thumbWork{addr: end, state: item.state})
				}
				continue
			}
			inst = decoded.inst
		} else {
			var ok bool
			inst, size, ok = s.decodeAny(address)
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
		}
		end := address + uint64(size)
		base := baseOp(inst.Op)
		if base == armasm.BL || base == armasm.BLX {
			if target, ok := thumbStaticTarget(inst, address, size); ok {
				mode := s.modeFor(target)
				if base == armasm.BLX {
					// Thumb BLX <label> aligns (PC+4) down to a 4-byte boundary
					// and switches execution to ARM mode.
					if offset, hasOff := thumbPCRelOffset(inst); hasOff {
						target = ((address + 4) &^ 3) + uint64(offset)
					} else {
						target &^= 3
					}
					mode = "arm"
				}
				calls = append(calls, thumbCallTarget{address: target, mode: mode})
			}
			work = append(work, thumbWork{addr: end, state: item.state})
			continue
		}
		if base == armasm.B {
			if target, ok := thumbStaticTarget(inst, address, size); ok {
				if target >= start && target < limit {
					work = append(work, thumbWork{addr: target})
				} else if target&1 == 0 && s.regionFor(target) != nil && !s.insideExisting(target) {
					cond := condition(inst.Op)
					if cond == "al" || cond == "nv" || target < start {
						calls = append(calls, thumbCallTarget{address: target, mode: "thumb"})
					}
				}
			}
			// Conditional Thumb branches (B.EQ, B.NE, ...) fall through when not taken.
			if cond := condition(inst.Op); cond != "al" && cond != "nv" {
				work = append(work, thumbWork{addr: end, state: item.state})
			}
			continue
		}
		if base == armasm.POP {
			isRet := false
			if len(inst.Args) > 0 {
				if list, ok := inst.Args[0].(armasm.RegList); ok && list&(1<<15) != 0 {
					cond := condition(inst.Op)
					isRet = cond == "al" || cond == "nv"
				}
			}
			if !isRet {
				work = append(work, thumbWork{addr: end, state: item.state})
			}
			continue
		}
		if base == armasm.BX || base == armasm.BKPT {
			if cond := condition(inst.Op); cond != "al" && cond != "nv" {
				work = append(work, thumbWork{addr: end, state: item.state})
			}
			continue
		}
		// All normal instructions fall through preserving active IT-block state.
		if target, ok := thumbStaticTarget(inst, address, size); ok && target >= start && target < limit {
			work = append(work, thumbWork{addr: target})
		}
		work = append(work, thumbWork{addr: end, state: item.state})
	}
	return maxEnd, calls
}

func thumbPCRelOffset(inst armasm.Inst) (int64, bool) {
	for _, arg := range inst.Args {
		if arg == nil {
			break
		}
		if offset, ok := pcRelative(arg); ok {
			return offset, true
		}
	}
	return 0, false
}

// thumbStaticTarget returns the branch target of a Thumb instruction. A Thumb
// branch offset is relative to the instruction address plus four, and the
// decoder stores it that way.
func thumbStaticTarget(inst armasm.Inst, address uint64, size int) (uint64, bool) {
	for _, arg := range inst.Args {
		if arg == nil {
			break
		}
		offset, ok := pcRelative(arg)
		if !ok {
			continue
		}
		return address + 4 + uint64(offset), true
	}
	return 0, false
}

// addWithMode records one boundary together with its encoding mode. An existing
// record keeps the mode of its strongest source: a symbol or a PLT stub decides
// the mode, a scanned candidate only fills it in.
func (s *boundaryScanner) addWithMode(address, size uint64, name string, source core.BoundarySource, priority boundaryPriority, mode string) bool {
	if s.regionFor(address) == nil {
		return false
	}
	if size < 2 {
		size = 0
	}
	aligned := address &^ 1
	wasNew := s.add(aligned, size, name, source, priority)
	entry, ok := s.entries[aligned]
	if !ok {
		return wasNew
	}
	if wasNew || entry.Mode == "" || priority <= entry.priority {
		entry.Mode = mode
	}
	return wasNew
}
