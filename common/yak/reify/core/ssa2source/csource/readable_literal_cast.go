package csource

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// literalCastPrefixRE finds a scalar or pointer cast whose operand may be a
// literal constant. The operand is validated by hand so nested parentheses and
// truncating arithmetic are handled explicitly.
var literalCastPrefixRE = regexp.MustCompile(`\(\s*(?:(?:const|volatile)\s+)*(?:(?:(?:unsigned|signed|long)\s+)*(?:u?int(?:8|16|32|64)_t|intptr_t|uintptr_t|size_t|ssize_t|int|unsigned|signed|short|char|long|float|double|bool|_Bool|void)|(?:struct|union|enum)\s+[A-Za-z_]\w*|[A-Za-z_]\w*_t|[A-Z_][A-Z0-9_]*)\s*(?:\*\s*){0,2}\)`)

// collectReadableLiteralCastEdits rewrites casts of integer literals to typed
// literals of the same width and signedness. This keeps the exact arithmetic
// conversion while dropping pure syntax noise such as (uint32_t)(0), and it
// runs before tail duplication so copied tails inherit the shorter spelling.
func collectReadableLiteralCastEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || e.p == nil || !e.readableC || !strings.Contains(text, ")") {
		return nil
	}
	_, masked := e.readableTextInfo(text)
	if len(masked) != len(text) {
		return nil
	}
	ptrBits := 64
	if e.p != nil && e.p.bits == 32 {
		ptrBits = 32
	}
	var edits []textEdit
	for start := 0; start < len(masked); {
		loc := literalCastPrefixRE.FindStringIndex(masked[start:])
		if loc == nil {
			break
		}
		cs := start + loc[0]
		ce := start + loc[1]
		start = ce
		cast := strings.Join(strings.Fields(masked[cs+1:ce-1]), "")
		if cast == "" {
			continue
		}
		p := skipTailSpace(masked, ce)
		opens := 0
		for p < len(masked) && masked[p] == '(' {
			opens++
			p = skipTailSpace(masked, p+1)
		}
		litStart := p
		if p >= len(masked) || !(masked[p] >= '0' && masked[p] <= '9') {
			continue
		}
		base := 10
		if masked[p] == '0' && p+1 < len(masked) && (masked[p+1] == 'x' || masked[p+1] == 'X') {
			base = 16
			p += 2
			digits := p
			for p < len(masked) && isHexDigit(masked[p]) {
				p++
			}
			if p == digits {
				continue
			}
		} else {
			for p < len(masked) && masked[p] >= '0' && masked[p] <= '9' {
				p++
			}
			if len(masked[litStart:p]) > 1 && masked[litStart] == '0' {
				base = 8
			}
		}
		numEnd := p
		for p < len(masked) && strings.ContainsRune("uUlL", rune(masked[p])) {
			p++
		}
		valStart := litStart
		if base == 16 {
			valStart += 2
		}
		value, err := strconv.ParseUint(masked[valStart:numEnd], base, 64)
		if err != nil {
			continue
		}
		afterLit := skipTailSpace(masked, p)
		closes := 0
		for closes < opens && afterLit < len(masked) && masked[afterLit] == ')' {
			closes++
			afterLit = skipTailSpace(masked, afterLit+1)
		}
		if closes != opens {
			continue
		}
		// Require a token boundary after the literal expression so longer
		// suffixes or adjacent identifiers are never split.
		if afterLit < len(masked) && (tailIdentByte(masked[afterLit]) || masked[afterLit] == '.') {
			continue
		}
		repl, ok := literalCastReplacement(cast, value, ptrBits)
		if !ok {
			continue
		}
		if repl == "NULL" {
			q := skipTailSpace(masked, afterLit)
			for q < len(masked) && masked[q] == ')' {
				q = skipTailSpace(masked, q+1)
			}
			if q < len(masked) {
				if masked[q] == '.' || masked[q] == '[' || masked[q] == '(' {
					continue
				}
				if masked[q] == '-' && strings.HasPrefix(masked[q:], "->") {
					continue
				}
			}
		}
		edits = append(edits, textEdit{start: cs, end: afterLit, text: repl})
	}
	return edits
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func literalCastReplacement(cast string, value uint64, ptrBits int) (string, bool) {
	ptr := strings.HasSuffix(cast, "*")
	base := strings.TrimSuffix(strings.TrimSuffix(cast, "*"), "*")
	base = strings.TrimPrefix(base, "const")
	base = strings.TrimPrefix(base, "volatile")
	if ptr {
		// Only a single void* cast can safely collapse to NULL. Any other
		// pointer type can be dereferenced or assigned through later code,
		// and replacing it with void* would change validity of that use.
		if value == 0 && base == "void" && strings.Count(cast, "*") == 1 {
			return "NULL", true
		}
		return "", false
	}
	switch base {
	case "uint32_t", "unsigned":
		return strconv.FormatUint(uint64(uint32(value)), 10) + "U", true
	case "uint64_t":
		return strconv.FormatUint(value, 10) + "ULL", true
	case "uint16_t":
		return strconv.FormatUint(uint64(uint16(value)), 10), true
	case "uint8_t", "unsignedchar":
		return strconv.FormatUint(uint64(uint8(value)), 10), true
	case "uintptr_t", "size_t":
		if ptrBits == 32 {
			return strconv.FormatUint(uint64(uint32(value)), 10) + "U", true
		}
		return strconv.FormatUint(value, 10) + "ULL", true
	case "int8_t", "signedchar":
		return strconv.FormatInt(int64(int8(value)), 10), true
	case "int16_t":
		return strconv.FormatInt(int64(int16(value)), 10), true
	case "int32_t", "int":
		v := int32(value)
		if v == math.MinInt32 {
			return "(-2147483647 - 1)", true
		}
		return strconv.FormatInt(int64(v), 10), true
	case "int64_t":
		v := int64(value)
		if v == math.MinInt64 {
			return "(-9223372036854775807LL - 1)", true
		}
		return strconv.FormatInt(v, 10) + "LL", true
	case "intptr_t":
		if ptrBits == 32 {
			v := int32(value)
			if v == math.MinInt32 {
				return "(-2147483647 - 1)", true
			}
			return strconv.FormatInt(int64(v), 10), true
		}
		v := int64(value)
		if v == math.MinInt64 {
			return "(-9223372036854775807LL - 1)", true
		}
		return strconv.FormatInt(v, 10) + "LL", true
	case "short":
		return strconv.FormatInt(int64(int16(value)), 10), true
	case "ushort": // unreachable with Fields normalization, kept for safety
		return strconv.FormatUint(uint64(uint16(value)), 10), true
	case "double":
		if value > 1<<53 {
			return "", false
		}
		return strconv.FormatUint(value, 10) + ".0", true
	case "float":
		if value > 1<<53 {
			return "", false
		}
		return strconv.FormatUint(value, 10) + ".0f", true
	case "bool", "_Bool":
		if value != 0 {
			return "1", true
		}
		return "0", true
	}
	return "", false
}
