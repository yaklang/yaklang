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
	var indexes []data.Matched
	if !nocase && len(sep) != 0 {
		for offset := 0; offset <= len(s)-len(sep); {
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
	var cmp func([]byte, []byte) bool
	if nocase {
		cmp = equalFoldASCII
	} else {
		cmp = bytes.Equal
	}

	for i := 0; i < len(s)-len(sep)+1; i++ {
		if cmp(s[i:i+len(sep)], sep) {
			indexes = append(indexes, data.Matched{
				Pos: i,
				Len: len(sep),
			})
		}
	}

	return indexes
}

func containsLiteral(buffer, literal []byte, nocase bool) bool {
	if !nocase {
		return bytes.Contains(buffer, literal)
	}
	for i := 0; i <= len(buffer)-len(literal); i++ {
		if equalFoldASCII(buffer[i:i+len(literal)], literal) {
			return true
		}
	}
	return false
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
