package planscan

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// QualifiedRef is one dotted identifier chain found in code.
type QualifiedRef struct {
	Raw    string
	Offset int
}

// ScanQualifiedRefs returns dotted identifier chains from an already-masked
// source (comments and strings replaced by spaces, or at least comments and
// strings skipped). It is a lightweight byte-range scan used for fully
// qualified type/package references in Java, Kotlin and Scala; it allocates no
// token slice and only formats chains that actually contain a dot.
func ScanQualifiedRefs(masked []byte) []string {
	refs := ScanQualifiedRefsWithOffsets(masked)
	if len(refs) == 0 {
		return nil
	}
	out := make([]string, 0, len(refs))
	seen := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		if _, ok := seen[ref.Raw]; ok {
			continue
		}
		seen[ref.Raw] = struct{}{}
		out = append(out, ref.Raw)
	}
	return out
}

// ScanQualifiedRefsWithOffsets is ScanQualifiedRefs that retains each chain's
// starting byte offset and does not deduplicate. Callers that need to exclude
// declaration headers or associate a package context use the offsets.
func ScanQualifiedRefsWithOffsets(masked []byte) []QualifiedRef {
	var refs []QualifiedRef
	for i := 0; i < len(masked); {
		if !qualifiedIdentStartAt(masked, i) {
			i++
			continue
		}
		start := i
		var builder strings.Builder
		seg, next, ok := readQualifiedSegment(masked, i)
		if !ok {
			i++
			continue
		}
		builder.WriteString(seg)
		i = next
		hasDot := false
		for i < len(masked) && masked[i] == '.' {
			seg2, next2, ok2 := readQualifiedSegment(masked, i+1)
			if !ok2 {
				break
			}
			builder.WriteByte('.')
			builder.WriteString(seg2)
			hasDot = true
			i = next2
		}
		if hasDot {
			refs = append(refs, QualifiedRef{Raw: builder.String(), Offset: start})
		}
	}
	return refs
}

func qualifiedIdentStartAt(src []byte, i int) bool {
	if i >= len(src) {
		return false
	}
	c := src[i]
	if c == '`' {
		return true
	}
	if c < utf8.RuneSelf {
		return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	}
	r, _ := utf8.DecodeRune(src[i:])
	return r == '_' || r == '$' || unicode.IsLetter(r)
}

func qualifiedIdentPart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func readQualifiedSegment(src []byte, i int) (string, int, bool) {
	if i >= len(src) {
		return "", i, false
	}
	if src[i] == '`' {
		start := i + 1
		j := start
		for j < len(src) && src[j] != '`' {
			j++
		}
		if j >= len(src) || j == start {
			return "", i, false
		}
		return string(src[start:j]), j + 1, true
	}
	if !qualifiedIdentStartAt(src, i) || src[i] == '`' {
		return "", i, false
	}
	start := i
	for i < len(src) {
		r, size := utf8.DecodeRune(src[i:])
		if !qualifiedIdentPart(r) {
			break
		}
		i += size
	}
	if i == start {
		return "", i, false
	}
	return string(src[start:i]), i, true
}
