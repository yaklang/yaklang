package preprocess

import (
	"strings"
	"unicode/utf8"
)

type macroScanState struct {
	inBlockComment bool
	rawEnd         string
}

// macroParenScan carries the balance and lexical state between logical lines.
// Each feed is separated from the next by a newline in the pending text.
type macroParenScan struct {
	macroScanState
	depth int
	quote byte
}

func (s *macroParenScan) feed(line string) {
	for i := 0; i < len(line); i++ {
		if s.inBlockComment {
			end := strings.Index(line[i:], "*/")
			if end < 0 {
				return
			}
			i += end + 1
			s.inBlockComment = false
			continue
		}
		c := line[i]
		if s.quote != 0 {
			switch c {
			case '\\':
				i++
			case s.quote:
				s.quote = 0
			}
			continue
		}
		switch c {
		case '/':
			if i+1 == len(line) {
				continue
			}
			switch line[i+1] {
			case '*':
				s.inBlockComment = true
				i++
			case '/':
				end := strings.IndexByte(line[i+2:], '\n')
				if end < 0 {
					return
				}
				i += end + 2
			}
		case '"', '\'':
			s.quote = c
		case '(':
			s.depth++
		case ')':
			if s.depth > 0 {
				s.depth--
			}
		}
	}
}

// A block comment in a directive can cross physical lines even without a
// backslash. Keep the whole comment with the directive that consumes it.
// Ordinary source comments remain available for source mapping.
func directiveLogicalLines(src string) []string {
	lines := JoinLogicalLines(src)
	out := lines[:0]
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if strings.Contains(line, "/*") || strings.Contains(line, `R"`) {
			var state macroScanState
			start := i
			advanceMacroScanState(line, &state)
			for (state.inBlockComment || state.rawEnd != "") && i+1 < len(lines) {
				i++
				advanceMacroScanState(lines[i], &state)
			}
			if i > start {
				line = strings.Join(lines[start:i+1], "\n")
			}
		}
		if strings.Contains(line, "#") && (strings.Contains(line, "/*") || strings.Contains(line, "//")) {
			withoutComments := tokensToString(sanitizeMacroBodyTokens(tokenizeMacroSource(line)))
			if DirectiveName(withoutComments) != "" {
				line = withoutComments
			}
		}
		out = append(out, line)
	}
	return out
}

// joinLogicalLines merges physical lines connected by trailing backslash continuations.
func joinLogicalLines(src string) []string {
	src = normalizeLineEndings(src)
	// Without a continuation every physical line is already a logical line, so
	// splitting without copying per line is both correct and allocation-free
	// beyond the slice of headers.
	if !hasBackslashContinuation(src) {
		return strings.Split(src, "\n")
	}
	var lines []string
	var b strings.Builder
	physical := strings.Split(src, "\n")
	for i, line := range physical {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimRight(line, " \t")
		if strings.HasSuffix(trimmed, `\`) {
			b.WriteString(trimmed[:len(trimmed)-1])
			continue
		}
		b.WriteString(line)
		lines = append(lines, b.String())
		b.Reset()
		if i == len(physical)-1 && strings.HasSuffix(strings.TrimRight(line, " \t"), `\`) {
			// dangling continuation at EOF
		}
	}
	if b.Len() > 0 {
		lines = append(lines, b.String())
	}
	return lines
}

// hasBackslashContinuation reports whether splice removal can change anything:
// a backslash followed by optional spaces or tabs and a newline, or a dangling
// backslash at end of input (which the joiner drops).
func hasBackslashContinuation(src string) bool {
	for i := 0; i < len(src); i++ {
		if src[i] != '\\' {
			continue
		}
		j := i + 1
		for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
			j++
		}
		if j == len(src) || src[j] == '\n' {
			return true
		}
	}
	return false
}

// advanceMacroScanState consumes one source line for its scan state only.
//
// The incremental preprocessor tokenizes a line only when it may contain a
// macro. A line inside a block comment usually does not, so without this the
// state would stay "in comment" after the closing */ and every later line
// would be tokenized as comment text, silently disabling expansion for the
// rest of the translation unit.
func advanceMacroScanState(src string, st *macroScanState) {
	_ = tokenizeMacroSourceWithState(src, st)
}

// tokenizeMacroSource lexes src into preprocessor tokens, skipping comments.
func tokenizeMacroSource(src string) []macroToken {
	var st macroScanState
	return tokenizeMacroSourceWithState(src, &st)
}

func tokenizeMacroSourceWithState(src string, st *macroScanState) []macroToken {
	// Do not preallocate from len(src): token density varies by two orders of
	// magnitude (a long comment is one token), and an optimistic capacity hint
	// was measured to raise alloc_space by ~29% on a large C corpus.
	var out []macroToken
	i := 0
	for i < len(src) {
		// In a C++ raw string even quotes, comment delimiters and lines
		// beginning with # belong to the string until its matching delimiter.
		if st.rawEnd != "" {
			j := strings.Index(src[i:], st.rawEnd)
			if j < 0 {
				out = append(out, macroToken{macroTokString, src[i:]})
				return out
			}
			end := i + j + len(st.rawEnd)
			out = append(out, macroToken{macroTokString, src[i:end]})
			i, st.rawEnd = end, ""
			continue
		}
		if st.inBlockComment {
			j := strings.Index(src[i:], "*/")
			if j < 0 {
				out = append(out, macroToken{macroTokComment, src[i:]})
				return out
			}
			out = append(out, macroToken{macroTokComment, src[i : i+j+2]})
			i += j + 2
			st.inBlockComment = false
			continue
		}
		if i+1 < len(src) && src[i:i+2] == "/*" {
			start := i
			j := strings.Index(src[i+2:], "*/")
			if j < 0 {
				st.inBlockComment = true
				out = append(out, macroToken{macroTokComment, src[start:]})
				return out
			}
			out = append(out, macroToken{macroTokComment, src[start : i+2+j+2]})
			i = start + 2 + j + 2
			continue
		}
		if i+1 < len(src) && src[i:i+2] == "//" {
			start := i
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out = append(out, macroToken{macroTokComment, src[start:]})
				return out
			}
			out = append(out, macroToken{macroTokComment, src[start : i+j]})
			i += j
			continue
		}

		if next := skipBackslashNewline(src, i); next != i {
			i = next
			continue
		}

		c := src[i]
		switch c {
		case '"':
			if len(out) > 0 && isRawStringPrefix(out[len(out)-1].text) {
				// A raw delimiter contains at most sixteen d-chars.
				if n := strings.IndexByte(src[i+1:], '('); n >= 0 && n <= 16 {
					delim := src[i+1 : i+1+n]
					if !strings.ContainsAny(delim, " )\\\t\v\f\r\n") {
						st.rawEnd = ")" + delim + "\""
						continue
					}
				}
			}
			start := i
			i++
			for i < len(src) {
				if src[i] == '\\' && i+1 < len(src) {
					i += 2
					continue
				}
				if src[i] == '"' {
					i++
					break
				}
				i++
			}
			out = append(out, macroToken{macroTokString, src[start:i]})
			continue
		case '\'':
			start := i
			i++
			for i < len(src) {
				if src[i] == '\\' && i+1 < len(src) {
					i += 2
					continue
				}
				if src[i] == '\'' {
					i++
					break
				}
				i++
			}
			out = append(out, macroToken{macroTokChar, src[start:i]})
			continue
		case '\r':
			i++
			if i < len(src) && src[i] == '\n' {
				i++
			}
			out = append(out, macroToken{macroTokNewline, "\n"})
			continue
		case '\n':
			i++
			out = append(out, macroToken{macroTokNewline, "\n"})
			continue
		case ' ', '\t', '\f', '\v':
			start := i
			for i < len(src) && (src[i] == ' ' || src[i] == '\t' || src[i] == '\f' || src[i] == '\v') {
				i++
			}
			out = append(out, macroToken{macroTokWhitespace, src[start:i]})
			continue
		}

		r, size := utf8.DecodeRuneInString(src[i:])
		if isMacroIdentStart(r) {
			start := i
			i += size
			for i < len(src) {
				r2, sz := utf8.DecodeRuneInString(src[i:])
				if !isMacroIdentPart(r2) {
					break
				}
				i += sz
			}
			out = append(out, macroToken{macroTokIdent, src[start:i]})
			continue
		}
		if c >= '0' && c <= '9' {
			start := i
			i++
			for i < len(src) {
				ch := src[i]
				if (ch >= '0' && ch <= '9') || ch == '.' || ch == 'x' || ch == 'X' ||
					(ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F') ||
					ch == 'u' || ch == 'U' || ch == 'l' || ch == 'L' {
					i++
					continue
				}
				break
			}
			out = append(out, macroToken{macroTokNumber, src[start:i]})
			continue
		}
		if p, n := matchMultiCharPunct(src, i); n > 0 {
			out = append(out, macroToken{macroTokPunct, p})
			i += n
			continue
		}
		out = append(out, macroToken{macroTokPunct, src[i : i+1]})
		i++
	}
	return out
}

func tokensToString(tokens []macroToken) string {
	size := 0
	for _, t := range tokens {
		size += len(t.text)
	}
	var b strings.Builder
	b.Grow(size)
	for _, t := range tokens {
		b.WriteString(t.text)
	}
	return b.String()
}

func skipWhitespaceTokens(tokens []macroToken, i int) int {
	for i < len(tokens) && isMacroWhitespaceToken(tokens[i]) {
		i++
	}
	return i
}
