// Package cfamily holds lowering shared by the C and C++ frontends.
package cfamily

import "github.com/yaklang/yaklang/common/yak/ssa"

// StringLiterals tracks narrow string objects for one translation unit.
// SSA string constants can also represent wide strings, identifiers, and
// object keys. Only source literals have a known trailing zero byte.
type StringLiterals map[int64]string

func (s *StringLiterals) Record(value *ssa.ConstInst, text string) {
	if value == nil || value.GetId() <= 0 {
		return
	}
	if *s == nil {
		*s = make(StringLiterals)
	}
	(*s)[value.GetId()] = text
}

func (s StringLiterals) Element(base, index ssa.Value) (int, bool) {
	if len(s) == 0 {
		return 0, false
	}
	str, ok := ssa.ReachingConstant(base)
	if !ok {
		return 0, false
	}
	at, ok := ssa.ReachingConstant(index)
	if !ok {
		return 0, false
	}
	if _, known := s[str.GetId()]; !known {
		str, at = at, str
	}
	text, ok := s[str.GetId()]
	if !ok || str.IsObject() || len(str.GetMask()) != 0 {
		return 0, false
	}
	n, ok := at.IntInRange(0, len(text))
	if !ok || n == len(text) {
		return 0, ok
	}
	// The signedness of plain char is target-dependent.
	if text[n] >= 0x80 {
		return 0, false
	}
	return int(text[n]), true
}

// ArrayBytes returns the initialized prefix of a char array. Account for
// the implicit terminator and zero filling, but never allocate or emit an
// unbounded number of SSA values for a large declared capacity.
func ArrayBytes(text string, capacity int) int {
	size := len(text) + 1
	if capacity > 0 && (capacity < size || capacity <= 128) {
		return capacity
	}
	return size
}
