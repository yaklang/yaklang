// Package ehframe parses DWARF call-frame information into function ranges.
// It reads CIE/FDE headers and address ranges only; it does not execute CFI
// instructions. Both the AMD64 and the ARM64 boundary discoverers use it.
package ehframe

import "encoding/binary"

// Entry is one FDE: a function range in image addresses, plus optional
// Itanium C++ ABI exception metadata (personality routine and LSDA pointer).
type Entry struct {
	Location    uint64
	Range       uint64
	Personality uint64
	LSDA        uint64
}

type cie struct {
	encoding        byte
	hasEncoding     bool
	hasAugmentation bool
	lsdaEncoding    byte
	hasLSDA         bool
	personality     uint64
}

// Entries returns every FDE range in data using little-endian 64-bit defaults.
// base is the image address of data[0] and resolves text-relative encodings.
func Entries(data []byte, base uint64) []Entry {
	return EntriesWithOrder(data, base, binary.LittleEndian, 8)
}

// EntriesWithOrder returns every FDE range in data using the target's byte
// order and pointer size (4 or 8 bytes for DW_EH_PE_absptr).
func EntriesWithOrder(data []byte, base uint64, order binary.ByteOrder, ptrSize int) []Entry {
	if len(data) == 0 {
		return nil
	}
	if order == nil {
		order = binary.LittleEndian
	}
	if ptrSize != 4 && ptrSize != 8 {
		ptrSize = 8
	}
	dataLen := uint64(len(data))
	result := make([]Entry, 0, 64)
	cies := make(map[uint64]cie)
	for offset := uint64(0); offset+4 <= dataLen; {
		length := uint64(order.Uint32(data[offset:]))
		entryStart := offset
		header := uint64(4)
		if length == 0 {
			break
		}
		if length == 0xffffffff {
			if offset+12 > dataLen {
				break
			}
			length = order.Uint64(data[offset+4:])
			header = 12
		}
		if length < 4 || length > dataLen-offset-header {
			break
		}
		idOffset := offset + header
		id := uint64(order.Uint32(data[idOffset:]))
		entryEnd := idOffset + length
		if id == 0 {
			if parsed, ok := parseCIE(data, int(idOffset), base, order, ptrSize); ok {
				cies[entryStart] = parsed
			}
			offset = entryEnd
			continue
		}
		// In .eh_frame the CIE pointer is relative to its own field.
		var pointer cie
		var ok bool
		if id <= idOffset {
			pointer, ok = cies[idOffset-id]
		}
		if !ok && id <= entryStart {
			pointer, ok = cies[entryStart-id]
		}
		if !ok || !pointer.hasEncoding {
			offset = entryEnd
			continue
		}
		pos := int(idOffset) + 4
		location, next, ok := readEncoded(data, pos, pointer.encoding, base+uint64(pos), base, order, ptrSize)
		if !ok {
			offset = entryEnd
			continue
		}
		pos = next
		size, afterSize, ok := readEncoded(data, pos, pointer.encoding&0x0f, 0, base, order, ptrSize)
		if ok && size != 0 && location != 0 {
			entry := Entry{
				Location:    location,
				Range:       size,
				Personality: pointer.personality,
			}
			if pointer.hasAugmentation && afterSize < int(entryEnd) {
				if augLen, augPos, okAug := readULEB(data, afterSize); okAug && augPos+int(augLen) <= int(entryEnd) {
					if pointer.hasLSDA && augLen > 0 && pointer.lsdaEncoding != 0xff {
						if lsda, _, okLSDA := readEncoded(data, augPos, pointer.lsdaEncoding, base+uint64(augPos), base, order, ptrSize); okLSDA {
							entry.LSDA = lsda
						}
					}
				}
			}
			result = append(result, entry)
		}
		offset = entryEnd
	}
	return result
}

func parseCIE(data []byte, idOffset int, base uint64, order binary.ByteOrder, ptrSize int) (cie, bool) {
	pos := idOffset + 4
	if pos >= len(data) {
		return cie{}, false
	}
	version := data[pos]
	pos++
	augEnd := pos
	for augEnd < len(data) && data[augEnd] != 0 {
		augEnd++
	}
	if augEnd >= len(data) {
		return cie{}, false
	}
	augmentation := string(data[pos:augEnd])
	pos = augEnd + 1
	if version >= 4 {
		// DWARF v4+ CIEs carry address_size (1B) and segment_selector_size (1B)
		// before code_alignment_factor.
		if pos+2 > len(data) {
			return cie{}, false
		}
		pos += 2
	}
	if _, next, ok := readULEB(data, pos); ok {
		pos = next
	} else {
		return cie{}, false
	}
	if _, next, ok := readSLEB(data, pos); ok {
		pos = next
	} else {
		return cie{}, false
	}
	if version == 1 {
		if pos >= len(data) {
			return cie{}, false
		}
		pos++
	} else if _, next, ok := readULEB(data, pos); ok {
		pos = next
	} else {
		return cie{}, false
	}
	// Per LSB/DWARF .eh_frame, omitting 'R' from the CIE augmentation means
	// FDE initial_location uses DW_EH_PE_absptr (0x00) in target byte order.
	entry := cie{encoding: 0x00, hasEncoding: true}
	if len(augmentation) == 0 || augmentation[0] != 'z' {
		return entry, true
	}
	entry.hasAugmentation = true
	length, next, ok := readULEB(data, pos)
	if !ok || length > uint64(len(data)-next) {
		return cie{}, false
	}
	pos = next
	end := pos + int(length)
	for index := 1; index < len(augmentation) && pos < end; index++ {
		switch augmentation[index] {
		case 'R':
			if pos >= end {
				return cie{}, false
			}
			entry.encoding = data[pos]
			entry.hasEncoding = true
			pos++
		case 'P':
			if pos >= end {
				return cie{}, false
			}
			encoding := data[pos]
			pos++
			if pval, next, ok := readEncoded(data, pos, encoding, base+uint64(pos), base, order, ptrSize); ok && next <= end {
				entry.personality = pval
				pos = next
			} else {
				return cie{}, false
			}
		case 'L':
			if pos >= end {
				return cie{}, false
			}
			entry.lsdaEncoding = data[pos]
			entry.hasLSDA = true
			pos++
		case 'S', 'B':
			// No payload.
		default:
			pos = end
		}
	}
	return entry, true
}

func readEncoded(data []byte, pos int, encoding byte, fieldAddress, base uint64, order binary.ByteOrder, ptrSize int) (uint64, int, bool) {
	var value uint64
	switch encoding & 0x0f {
	case 0x00: // absptr
		if ptrSize == 4 {
			if pos+4 > len(data) {
				return 0, pos, false
			}
			value = uint64(order.Uint32(data[pos:]))
			pos += 4
		} else {
			if pos+8 > len(data) {
				return 0, pos, false
			}
			value = order.Uint64(data[pos:])
			pos += 8
		}
	case 0x04, 0x0c: // udata8, sdata8
		if pos+8 > len(data) {
			return 0, pos, false
		}
		value = order.Uint64(data[pos:])
		pos += 8
	case 0x01: // uleb128
		raw, next, ok := readULEB(data, pos)
		if !ok {
			return 0, pos, false
		}
		value, pos = raw, next
	case 0x02:
		if pos+2 > len(data) {
			return 0, pos, false
		}
		value = uint64(order.Uint16(data[pos:]))
		pos += 2
	case 0x03:
		if pos+4 > len(data) {
			return 0, pos, false
		}
		value = uint64(order.Uint32(data[pos:]))
		pos += 4
	case 0x09: // sleb128
		raw, next, ok := readSLEB(data, pos)
		if !ok {
			return 0, pos, false
		}
		value, pos = uint64(raw), next
	case 0x0a:
		if pos+2 > len(data) {
			return 0, pos, false
		}
		value = uint64(int64(int16(order.Uint16(data[pos:]))))
		pos += 2
	case 0x0b:
		if pos+4 > len(data) {
			return 0, pos, false
		}
		value = uint64(int64(int32(order.Uint32(data[pos:]))))
		pos += 4
	case 0x0f:
		return 0, pos, true
	default:
		return 0, pos, false
	}
	switch encoding & 0x70 {
	case 0x10: // pcrel
		value += fieldAddress
	case 0x20, 0x30, 0x40: // textrel, datarel, funcrel
		value += base
	}
	return value, pos, true
}

func readULEB(data []byte, pos int) (uint64, int, bool) {
	var value uint64
	var shift uint
	for pos < len(data) {
		current := data[pos]
		pos++
		value |= uint64(current&0x7f) << shift
		if current&0x80 == 0 {
			return value, pos, true
		}
		shift += 7
		if shift >= 64 {
			return 0, pos, false
		}
	}
	return 0, pos, false
}

func readSLEB(data []byte, pos int) (int64, int, bool) {
	var value int64
	var shift uint
	for pos < len(data) {
		current := data[pos]
		pos++
		value |= int64(current&0x7f) << shift
		shift += 7
		if current&0x80 == 0 {
			if shift < 64 && current&0x40 != 0 {
				value |= -1 << shift
			}
			return value, pos, true
		}
		if shift >= 64 {
			return 0, pos, false
		}
	}
	return 0, pos, false
}
