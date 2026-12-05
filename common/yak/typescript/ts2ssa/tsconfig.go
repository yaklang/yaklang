package ts2ssa

import (
	"fmt"
	"strings"
)

// normalizeTSConfig blanks JSONC comments and trailing commas, retaining byte
// offsets for the JSON decoder's diagnostics.
func normalizeTSConfig(source string) ([]byte, error) {
	out := []byte(strings.TrimPrefix(source, "\uFEFF"))
	inString, escaped := false, false
	previous := byte(0)
	comma := -1
	for i := 0; i < len(out); i++ {
		c := out[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		if c == '/' && i+1 < len(out) {
			switch out[i+1] {
			case '/':
				for i < len(out) && out[i] != '\r' && out[i] != '\n' {
					out[i] = ' '
					i++
				}
				continue
			case '*':
				start := i
				out[i], out[i+1] = ' ', ' '
				i += 2
				for i+1 < len(out) && (out[i] != '*' || out[i+1] != '/') {
					if out[i] != '\r' && out[i] != '\n' {
						out[i] = ' '
					}
					i++
				}
				if i+1 >= len(out) {
					return nil, fmt.Errorf("unterminated tsconfig comment at byte %d", start)
				}
				out[i], out[i+1] = ' ', ' '
				i++
				continue
			}
		}
		switch c {
		case ' ', '\t', '\n', '\r':
			continue
		case '}', ']':
			if comma >= 0 {
				out[comma] = ' '
			}
		case '"':
			inString = true
		}
		comma = -1
		if c == ',' && previous != 0 && !strings.ContainsRune("{[,:", rune(previous)) {
			comma = i
		}
		previous = c
	}
	return out, nil
}
