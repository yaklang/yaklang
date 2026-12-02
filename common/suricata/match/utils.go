package match

import (
	"bytes"

	"github.com/yaklang/yaklang/common/suricata/data"
)

func negIf(flag bool, val bool) bool {
	if flag {
		return !val
	}
	return val
}

// find all index of sub in s
func bytesIndexAll(s []byte, sep []byte, nocase bool) []data.Matched {
	return bytesIndexAllInto(nil, s, sep, nocase)
}

func bytesIndexAllInto(indexes []data.Matched, s []byte, sep []byte, nocase bool) []data.Matched {
	indexes = indexes[:0]
	if len(sep) == 0 {
		need := len(s) + 1
		if cap(indexes) < need {
			indexes = make([]data.Matched, need)
		} else {
			indexes = indexes[:need]
		}
		for i := range indexes {
			indexes[i] = data.Matched{Pos: i, Len: 0}
		}
		return indexes
	}
	if len(sep) > len(s) {
		return indexes
	}
	limit := len(s) - len(sep)
	if !nocase {
		for offset := 0; offset <= limit; {
			position := bytes.Index(s[offset:], sep)
			if position < 0 {
				break
			}
			position += offset
			indexes = append(indexes, data.Matched{Pos: position, Len: len(sep)})
			offset = position + 1
		}
		return indexes
	}

	// Case-insensitive SIMD scan: track the next lowercase/uppercase position of
	// sep[0] so bytes.IndexByte skips non-matching regions without re-scanning.
	lo0 := asciiLowerByte(sep[0])
	hi0 := lo0
	if lo0 >= 'a' && lo0 <= 'z' {
		hi0 = lo0 - ('a' - 'A')
	}
	loLast := asciiLowerByte(sep[len(sep)-1])
	hiLast := loLast
	if loLast >= 'a' && loLast <= 'z' {
		hiLast = loLast - ('a' - 'A')
	}

	nextLo, nextHi := -1, -1
	findNext := func(from int, target byte) int {
		if from > limit {
			return limit + 1
		}
		idx := bytes.IndexByte(s[from:limit+1], target)
		if idx < 0 {
			return limit + 1
		}
		return from + idx
	}

	offset := 0
	if lo0 == hi0 {
		for offset <= limit {
			idx := bytes.IndexByte(s[offset:limit+1], lo0)
			if idx < 0 {
				break
			}
			pos := offset + idx
			tail := s[pos+len(sep)-1]
			if (tail == loLast || tail == hiLast) && equalFoldASCII(s[pos:pos+len(sep)], sep) {
				indexes = append(indexes, data.Matched{Pos: pos, Len: len(sep)})
			}
			offset = pos + 1
		}
		return indexes
	}

	nextLo = findNext(0, lo0)
	nextHi = findNext(0, hi0)
	for {
		pos := nextLo
		if nextHi < pos {
			pos = nextHi
		}
		if pos > limit {
			break
		}
		tail := s[pos+len(sep)-1]
		if (tail == loLast || tail == hiLast) && equalFoldASCII(s[pos:pos+len(sep)], sep) {
			indexes = append(indexes, data.Matched{Pos: pos, Len: len(sep)})
		}
		offset = pos + 1
		if nextLo == pos {
			nextLo = findNext(offset, lo0)
		}
		if nextHi == pos {
			nextHi = findNext(offset, hi0)
		}
	}
	return indexes
}

// ContainsLiteral reports whether literal appears in buffer using fast SIMD
// search (and case-insensitive ASCII folding when nocase is true) without allocating.
func ContainsLiteral(buffer, literal []byte, nocase bool) bool {
	return containsLiteral(buffer, literal, nocase)
}

func containsLiteral(buffer, literal []byte, nocase bool) bool {
	if !nocase {
		return bytes.Contains(buffer, literal)
	}
	if len(literal) == 0 {
		return true
	}
	if len(literal) > len(buffer) {
		return false
	}
	limit := len(buffer) - len(literal)
	lo0 := asciiLowerByte(literal[0])
	hi0 := lo0
	if lo0 >= 'a' && lo0 <= 'z' {
		hi0 = lo0 - ('a' - 'A')
	}
	if lo0 == hi0 {
		for offset := 0; offset <= limit; {
			idx := bytes.IndexByte(buffer[offset:limit+1], lo0)
			if idx < 0 {
				return false
			}
			pos := offset + idx
			if equalFoldASCII(buffer[pos:pos+len(literal)], literal) {
				return true
			}
			offset = pos + 1
		}
		return false
	}
	findNext := func(from int, target byte) int {
		if from > limit {
			return limit + 1
		}
		idx := bytes.IndexByte(buffer[from:limit+1], target)
		if idx < 0 {
			return limit + 1
		}
		return from + idx
	}
	nextLo := findNext(0, lo0)
	nextHi := findNext(0, hi0)
	for {
		pos := nextLo
		if nextHi < pos {
			pos = nextHi
		}
		if pos > limit {
			return false
		}
		if equalFoldASCII(buffer[pos:pos+len(literal)], literal) {
			return true
		}
		offset := pos + 1
		if nextLo == pos {
			nextLo = findNext(offset, lo0)
		}
		if nextHi == pos {
			nextHi = findNext(offset, hi0)
		}
	}
}

func equalFoldASCII(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i, first := range a {
		second := b[i]
		if first != second && asciiLowerByte(first) != asciiLowerByte(second) {
			return false
		}
	}
	return true
}

func asciiLowerByte(value byte) byte {
	if value >= 'A' && value <= 'Z' {
		return value + ('a' - 'A')
	}
	return value
}
