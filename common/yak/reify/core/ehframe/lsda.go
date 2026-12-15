package ehframe

import (
	"encoding/binary"
	"fmt"
)

// LSDAAction describes one entry in an Itanium C++ ABI action chain.
type LSDAAction struct {
	TypeFilter  int64
	TypeAddress uint64
	IsCleanup   bool
	IsCatchAll  bool
}

// LSDACallSite describes one protected address range in .gcc_except_table.
type LSDACallSite struct {
	Start      uint64
	End        uint64
	LandingPad uint64
	Actions    []LSDAAction
}

// LSDATable holds the parsed call-site and type-info mappings for one FDE.
type LSDATable struct {
	LPStart   uint64
	CallSites []LSDACallSite
}

// ParseLSDA decodes an Itanium C++ ABI Language-Specific Data Area (LSDA)
// from .gcc_except_table starting at data[0] (whose virtual address is lsdaBase)
// for a function beginning at funcStart. readIndirect optionally dereferences
// DW_EH_PE_indirect (0x80) pointers (e.g. GOT slots holding RTTI type_info).
func ParseLSDA(
	data []byte,
	lsdaBase uint64,
	funcStart uint64,
	order binary.ByteOrder,
	ptrSize int,
	readIndirect func(address uint64) (uint64, bool),
) (*LSDATable, error) {
	if len(data) < 3 {
		return nil, fmt.Errorf("lsda: truncated header (%d bytes)", len(data))
	}
	if order == nil {
		order = binary.LittleEndian
	}
	if ptrSize != 4 && ptrSize != 8 {
		ptrSize = 8
	}
	pos := 0
	lpStartEnc := data[pos]
	pos++
	lpStart := funcStart
	if lpStartEnc != 0xff {
		val, next, ok := readEncoded(data, pos, lpStartEnc, lsdaBase+uint64(pos), lsdaBase, order, ptrSize)
		if !ok {
			return nil, fmt.Errorf("lsda: invalid LPStart encoding 0x%02x", lpStartEnc)
		}
		lpStart = val
		pos = next
	}
	if pos >= len(data) {
		return nil, fmt.Errorf("lsda: missing TType encoding")
	}
	ttypeEnc := data[pos]
	pos++
	hasTType := ttypeEnc != 0xff
	ttypeEnd := 0
	if hasTType {
		ttypeOffset, next, ok := readULEB(data, pos)
		if !ok {
			return nil, fmt.Errorf("lsda: invalid TType offset")
		}
		pos = next
		if ttypeOffset > uint64(len(data)-pos) {
			return nil, fmt.Errorf("lsda: TType table exceeds section bounds")
		}
		ttypeEnd = pos + int(ttypeOffset)
	}
	if pos >= len(data) {
		return nil, fmt.Errorf("lsda: missing call-site encoding")
	}
	csEnc := data[pos]
	pos++
	csLen, next, ok := readULEB(data, pos)
	if !ok {
		return nil, fmt.Errorf("lsda: invalid call-site table length")
	}
	pos = next
	if csLen > uint64(len(data)-pos) {
		return nil, fmt.Errorf("lsda: call-site table exceeds section bounds")
	}
	csEnd := pos + int(csLen)
	actionBase := csEnd

	ttypeEntrySize := encodedFixedSize(ttypeEnc, ptrSize)
	resolveTType := func(filter int64) (uint64, bool) {
		if !hasTType || filter <= 0 || ttypeEntrySize <= 0 {
			return 0, false
		}
		byteOffset := int(filter) * ttypeEntrySize
		if byteOffset <= 0 || byteOffset > ttypeEnd {
			return 0, false
		}
		entryPos := ttypeEnd - byteOffset
		addr, _, ok := readEncoded(data, entryPos, ttypeEnc&0x7f, lsdaBase+uint64(entryPos), lsdaBase, order, ptrSize)
		if !ok {
			return 0, false
		}
		// Zero raw slot means catch-all (`catch (...)`).
		if rawZero(data[entryPos : entryPos+ttypeEntrySize]) {
			return 0, true
		}
		if (ttypeEnc&0x80) != 0 && readIndirect != nil {
			if deref, okDeref := readIndirect(addr); okDeref {
				addr = deref
			}
		}
		return addr, true
	}

	table := &LSDATable{LPStart: lpStart}
	for pos < csEnd {
		csStart, n1, ok1 := readEncoded(data, pos, csEnc&0x0f, 0, lsdaBase, order, ptrSize)
		if !ok1 {
			break
		}
		csLength, n2, ok2 := readEncoded(data, n1, csEnc&0x0f, 0, lsdaBase, order, ptrSize)
		if !ok2 {
			break
		}
		csLP, n3, ok3 := readEncoded(data, n2, csEnc&0x0f, 0, lsdaBase, order, ptrSize)
		if !ok3 {
			break
		}
		csAction, n4, ok4 := readULEB(data, n3)
		if !ok4 {
			break
		}
		pos = n4
		if csLP == 0 {
			continue
		}
		site := LSDACallSite{
			Start:      funcStart + csStart,
			End:        funcStart + csStart + csLength,
			LandingPad: lpStart + csLP,
		}
		if csAction == 0 {
			site.Actions = []LSDAAction{{TypeFilter: 0, IsCleanup: true}}
		} else {
			actPos := actionBase + int(csAction) - 1
			for steps := 0; steps < 64 && actPos >= actionBase && actPos < len(data); steps++ {
				filter, afterFilter, okF := readSLEB(data, actPos)
				if !okF || afterFilter >= len(data) {
					break
				}
				nextOffPos := afterFilter
				nextDisp, _, okN := readSLEB(data, nextOffPos)
				if !okN {
					break
				}
				if filter == 0 {
					site.Actions = append(site.Actions, LSDAAction{TypeFilter: 0, IsCleanup: true})
				} else if filter > 0 {
					taddr, okT := resolveTType(filter)
					site.Actions = append(site.Actions, LSDAAction{
						TypeFilter:  filter,
						TypeAddress: taddr,
						IsCatchAll:  okT && taddr == 0,
					})
				}
				if nextDisp == 0 {
					break
				}
				nextPos := nextOffPos + int(nextDisp)
				if nextPos == actPos || nextPos < actionBase || nextPos >= len(data) {
					break
				}
				actPos = nextPos
			}
		}
		table.CallSites = append(table.CallSites, site)
	}
	return table, nil
}

func encodedFixedSize(encoding byte, ptrSize int) int {
	switch encoding & 0x0f {
	case 0x00:
		return ptrSize
	case 0x02, 0x0a:
		return 2
	case 0x03, 0x0b:
		return 4
	case 0x04, 0x0c:
		return 8
	}
	return 0
}

func rawZero(b []byte) bool {
	for _, x := range b {
		if x != 0 {
			return false
		}
	}
	return true
}
