package rule

import (
	"math/rand"
	"strconv"
	"strings"
)

func asciiUnquoteFast(s string) (string, bool) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	inner := s[1 : len(s)-1]
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		if c < 0x20 || c >= 0x7f || c == '"' || c == '\\' {
			return "", false
		}
	}
	return inner, true
}

func hexNibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

func matchHexPipeBlock(s string, pipeIdx int) (endIdx int, byteCount int, ok bool) {
	i := pipeIdx + 1
	n := len(s)
	for i < n && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	for {
		if i+1 >= n {
			break
		}
		if _, ok1 := hexNibble(s[i]); !ok1 {
			break
		}
		if _, ok2 := hexNibble(s[i+1]); !ok2 {
			break
		}
		byteCount++
		i += 2
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
	}
	if byteCount == 0 || i >= n || s[i] != '|' {
		return 0, 0, false
	}
	return i + 1, byteCount, true
}

func appendDecodedHexPipe(dst []byte, s string, pipeIdx, endIdx int) []byte {
	i := pipeIdx + 1
	last := endIdx - 1
	for i < last {
		if s[i] == ' ' || s[i] == '\t' {
			i++
			continue
		}
		hi, _ := hexNibble(s[i])
		lo, _ := hexNibble(s[i+1])
		dst = append(dst, (hi<<4)|lo)
		i += 2
	}
	return dst
}

func unquoteAndParseHexBytes(s string) []byte {
	rawStr, ok := asciiUnquoteFast(s)
	var cloned bool
	if !ok {
		unquoted, err := strconv.Unquote(s)
		if err != nil {
			trimmed := strings.Trim(strings.TrimSpace(s), `"`)
			if len(trimmed) == 0 {
				return []byte{}
			}
			return []byte(trimmed)
		}
		rawStr = unquoted
		cloned = true
	}
	if len(rawStr) == 0 {
		return []byte{}
	}
	firstPipe := strings.IndexByte(rawStr, '|')
	if firstPipe < 0 {
		if cloned {
			// Still return a byte copy so modifications cannot alias anything.
		}
		return []byte(rawStr)
	}
	var out []byte
	pos := 0
	search := firstPipe
	for {
		rel := strings.IndexByte(rawStr[search:], '|')
		if rel < 0 {
			break
		}
		pipeIdx := search + rel
		endIdx, _, matched := matchHexPipeBlock(rawStr, pipeIdx)
		if !matched {
			search = pipeIdx + 1
			continue
		}
		if out == nil {
			out = make([]byte, 0, len(rawStr))
		}
		out = append(out, rawStr[pos:pipeIdx]...)
		out = appendDecodedHexPipe(out, rawStr, pipeIdx, endIdx)
		pos = endIdx
		search = endIdx
	}
	if out == nil {
		return []byte(rawStr)
	}
	out = append(out, rawStr[pos:]...)
	if len(out) == 0 {
		return []byte{}
	}
	return out
}

func unquoteAndParseHex(s string) string {
	return string(unquoteAndParseHexBytes(s))
}

var unquoteReplacer = strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\;`, `;`)

func unquoteString(s string) string {
	if !(strings.HasSuffix(s, `"`) && strings.HasPrefix(s, `"`)) {
		return s
	}
	s = strings.Trim(s, `"`)
	var tmp string
	tmp = unquoteReplacer.Replace(s)
	for tmp != s {
		s = tmp
		tmp = unquoteReplacer.Replace(s)
	}
	return tmp
}

// unquotePCREString removes the rule-level quotes around a pcre value without
// collapsing regular-expression backslashes. Suricata passes the PCRE body to
// the regex engine mostly verbatim: ET rules rely on "\\x" matching a literal
// backslash followed by x and on "\\" matching a literal backslash. Repeatedly
// unescaping those pairs changes character classes and grouping, so only an
// escaped quote is translated here.
func unquotePCREString(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	if strings.IndexByte(s, '\\') < 0 {
		return strings.Clone(s)
	}
	var builder strings.Builder
	builder.Grow(len(s))
	for index := 0; index < len(s); index++ {
		if s[index] != '\\' || index+1 >= len(s) {
			builder.WriteByte(s[index])
			continue
		}
		switch {
		case s[index+1] == '"':
			builder.WriteByte('"')
			index++
		default:
			builder.WriteByte(s[index])
		}
	}
	return builder.String()
}

func atoi(i string) int {
	parsed, _ := strconv.Atoi(i)
	return parsed
}

func parseOptionalInt(i string) (*int, error) {
	if i == "" {
		return nil, nil
	}
	parsed, err := strconv.Atoi(i)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func parseOptionalIntOrVar(i string) (*int, string, error) {
	i = strings.TrimSpace(i)
	if i == "" {
		return nil, "", nil
	}
	parsed, err := strconv.Atoi(i)
	if err == nil {
		return &parsed, "", nil
	}
	if isVariableName(i) {
		return nil, i, nil
	}
	return nil, "", err
}

func isVariableName(value string) bool {
	if value == "" {
		return false
	}
	for index, ch := range value {
		if index == 0 {
			if !(ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z') {
				return false
			}
			continue
		}
		if !(ch == '_' || ch == '.' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9') {
			return false
		}
	}
	return true
}

func getHighPort() uint16 {
	return uint16(55000 + rand.Intn(65535-55000))
}
