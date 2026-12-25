package swift2ssa

import (
	"encoding/base64"
	"strings"
)

const swiftStringLiteralMarker = "__yak_swift_lit_v1__"

// swiftRawLiteralInfo describes a placeholder substituted for a Swift string
// literal before ANTLR parsing. The marker keeps the original literal available
// to the SSA lowering without depending on nested interpolation lexing.
type swiftRawLiteral struct {
	Value        string
	Interpolated bool
}

func protectSwiftStringLiterals(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	for i := 0; i < len(src); {
		switch {
		case strings.HasPrefix(src[i:], "//"):
			j := i + 2
			for j < len(src) && src[j] != '\n' {
				j++
			}
			b.WriteString(src[i:j])
			i = j
		case strings.HasPrefix(src[i:], "/*"):
			j := skipSwiftBlockComment(src, i)
			b.WriteString(src[i:j])
			i = j
		case isSwiftExtendedRegexStart(src, i):
			j := skipSwiftExtendedRegex(src, i)
			b.WriteString(src[i:j])
			i = j
		default:
			if end, ok := scanSwiftStringLiteral(src, i); ok {
				raw := src[i:end]
				b.WriteByte('"')
				b.WriteString(swiftStringLiteralMarker)
				b.WriteString(base64.StdEncoding.EncodeToString([]byte(raw)))
				b.WriteByte('"')
				for n := strings.Count(raw, "\n"); n > 0; n-- {
					b.WriteByte('\n')
				}
				i = end
				continue
			}
			b.WriteByte(src[i])
			i++
		}
	}
	return b.String()
}

func skipSwiftBlockComment(src string, i int) int {
	depth := 0
	for i < len(src) {
		if strings.HasPrefix(src[i:], "/*") {
			depth++
			i += 2
			continue
		}
		if strings.HasPrefix(src[i:], "*/") {
			depth--
			i += 2
			if depth == 0 {
				return i
			}
			continue
		}
		i++
	}
	return i
}

func swiftHashCount(src string, i int) int {
	n := 0
	for i+n < len(src) && src[i+n] == '#' {
		n++
	}
	return n
}

func isSwiftExtendedRegexStart(src string, i int) bool {
	if src[i] != '#' {
		return false
	}
	h := swiftHashCount(src, i)
	return i+h < len(src) && src[i+h] == '/'
}

func skipSwiftExtendedRegex(src string, i int) int {
	h := swiftHashCount(src, i)
	i += h + 1
	closer := "/" + strings.Repeat("#", h)
	if idx := strings.Index(src[i:], closer); idx >= 0 {
		return i + idx + len(closer)
	}
	return len(src)
}

func isSwiftStringStart(src string, i int) bool {
	if src[i] == '"' {
		return true
	}
	if src[i] != '#' {
		return false
	}
	h := swiftHashCount(src, i)
	return i+h < len(src) && src[i+h] == '"'
}

func scanSwiftStringLiteral(src string, i int) (int, bool) {
	if !isSwiftStringStart(src, i) {
		return i, false
	}
	h := 0
	raw := false
	if src[i] == '#' {
		h = swiftHashCount(src, i)
		raw = true
	}
	q := i + h
	quotes := 1
	if strings.HasPrefix(src[q:], `"""`) {
		quotes = 3
	}
	pos := q + quotes
	delim := strings.Repeat(`"`, quotes)
	if raw {
		delim += strings.Repeat("#", h)
	}
	for pos < len(src) {
		if strings.HasPrefix(src[pos:], delim) {
			return pos + len(delim), true
		}
		if src[pos] == '\\' {
			if raw {
				if !strings.HasPrefix(src[pos+1:], strings.Repeat("#", h)) {
					pos++
					continue
				}
				after := pos + 1 + h
				if after < len(src) && src[after] == '(' {
					end, ok := scanSwiftInterpolation(src, after+1)
					if !ok {
						return len(src), false
					}
					pos = end
					continue
				}
				if after < len(src) {
					pos = after + 1
				} else {
					pos = after
				}
				continue
			}
			if pos+1 < len(src) && src[pos+1] == '(' {
				end, ok := scanSwiftInterpolation(src, pos+2)
				if !ok {
					return len(src), false
				}
				pos = end
				continue
			}
			if pos+1 < len(src) {
				pos += 2
			} else {
				pos++
			}
			continue
		}
		pos++
	}
	return i, false
}

func scanSwiftInterpolation(src string, pos int) (int, bool) {
	depth := 1
	for pos < len(src) {
		switch {
		case strings.HasPrefix(src[pos:], "//"):
			j := pos + 2
			for j < len(src) && src[j] != '\n' {
				j++
			}
			pos = j
		case strings.HasPrefix(src[pos:], "/*"):
			pos = skipSwiftBlockComment(src, pos)
		case isSwiftExtendedRegexStart(src, pos):
			pos = skipSwiftExtendedRegex(src, pos)
		case isSwiftStringStart(src, pos):
			end, ok := scanSwiftStringLiteral(src, pos)
			if !ok {
				return len(src), false
			}
			pos = end
		default:
			switch src[pos] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					return pos + 1, true
				}
			}
			pos++
		}
	}
	return pos, false
}

// decodeSwiftStringLiteral restores a protected literal and extracts its
// runtime string value for simple literals. Interpolated literals are reported
// via bool so the lowering can decide how much evaluation to perform.
func decodeSwiftStringLiteral(tokenText string) (swiftRawLiteral, bool) {
	if len(tokenText) < 2 || tokenText[0] != '"' || tokenText[len(tokenText)-1] != '"' {
		return swiftRawLiteral{Value: tokenText}, false
	}
	inner := tokenText[1 : len(tokenText)-1]
	if !strings.HasPrefix(inner, swiftStringLiteralMarker) {
		return swiftRawLiteral{Value: tokenText}, false
	}
	rawBytes, err := base64.StdEncoding.DecodeString(inner[len(swiftStringLiteralMarker):])
	if err != nil {
		return swiftRawLiteral{Value: tokenText}, false
	}
	raw := string(rawBytes)
	value, interpolated := swiftLiteralValue(raw)
	return swiftRawLiteral{Value: value, Interpolated: interpolated}, true
}

func swiftLiteralValue(raw string) (string, bool) {
	i := 0
	hashes := 0
	for i < len(raw) && raw[i] == '#' {
		hashes++
		i++
	}
	if i >= len(raw) || raw[i] != '"' {
		return raw, false
	}
	quotes := 1
	if strings.HasPrefix(raw[i:], `"""`) {
		quotes = 3
	}
	delim := strings.Repeat(`"`, quotes) + strings.Repeat("#", hashes)
	if len(raw) < i+quotes+len(delim) || !strings.HasSuffix(raw, delim) {
		return raw, false
	}
	content := raw[i+quotes : len(raw)-len(delim)]
	if quotes == 3 {
		content = strings.TrimPrefix(content, "\n")
	}
	var b strings.Builder
	interpolated := false
	for j := 0; j < len(content); {
		if hashes > 0 {
			esc := "\\" + strings.Repeat("#", hashes)
			if strings.HasPrefix(content[j:], esc) {
				rest := content[j+len(esc):]
				if strings.HasPrefix(rest, "(") {
					interpolated = true
					// Keep the source text of an interpolation unsupported as a
					// constant expression; preserve it for diagnostics/fallback.
					depth := 1
					k := j + len(esc) + 1
					for k < len(content) && depth > 0 {
						switch content[k] {
						case '(':
							depth++
						case ')':
							depth--
						}
						k++
					}
					b.WriteString(content[j:k])
					j = k
					continue
				}
				if len(rest) > 0 {
					b.WriteByte(rest[0])
					j += len(esc) + 1
					continue
				}
			}
			b.WriteByte(content[j])
			j++
			continue
		}
		if content[j] == '\\' && j+1 < len(content) {
			next := content[j+1]
			if next == '(' {
				interpolated = true
				depth := 1
				k := j + 2
				for k < len(content) && depth > 0 {
					switch content[k] {
					case '(':
						depth++
					case ')':
						depth--
					case '"':
						if end, ok := scanSwiftStringLiteral(content, k); ok {
							k = end
							continue
						}
					}
					k++
				}
				b.WriteString(content[j:k])
				j = k
				continue
			}
			switch next {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '0':
				b.WriteByte(0)
			case '\\':
				b.WriteByte('\\')
			case '"':
				b.WriteByte('"')
			case '\'':
				b.WriteByte('\'')
			case 'u':
				// Unicode scalar escapes are preserved if not trivially decoded.
				if j+2 < len(content) && content[j+2] == '{' {
					if end := strings.IndexByte(content[j+3:], '}'); end >= 0 {
						code := content[j+3 : j+3+end]
						if n, ok := parseHexScalar(code); ok {
							b.WriteRune(n)
							j = j + 3 + end + 1
							continue
						}
					}
				}
				b.WriteByte(next)
			default:
				b.WriteByte(next)
			}
			j += 2
			continue
		}
		b.WriteByte(content[j])
		j++
	}
	return b.String(), interpolated
}

func parseHexScalar(s string) (rune, bool) {
	if s == "" {
		return 0, false
	}
	var v rune
	for i := 0; i < len(s); i++ {
		c := s[i]
		var d rune
		switch {
		case c >= '0' && c <= '9':
			d = rune(c - '0')
		case c >= 'a' && c <= 'f':
			d = rune(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = rune(c-'A') + 10
		default:
			return 0, false
		}
		v = v*16 + d
		if v > 0x10FFFF {
			return 0, false
		}
	}
	return v, true
}
