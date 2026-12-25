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
	scanMacroSource(src, st, nil)
}

// tokenizeMacroSource lexes src into preprocessor tokens, retaining comments.
func tokenizeMacroSource(src string) []macroToken {
	var st macroScanState
	return tokenizeMacroSourceWithState(src, &st)
}

func tokenizeMacroSourceWithState(src string, st *macroScanState) []macroToken {
	// Do not preallocate from len(src): token density varies by two orders of
	// magnitude (a long comment is one token), and an optimistic capacity hint
	// was measured to raise alloc_space by ~29% on a large C corpus.
	var out []macroToken
	scanMacroSource(src, st, &out)
	return out
}

// Keep only lexical state when the caller does not need the tokens. Raw
// delimiters still depend on the immediately preceding token in this mode.
func scanMacroSource(src string, st *macroScanState, dst *[]macroToken) {
	// Grow small lines normally. For dense units, keep completed chunks and
	// flatten once instead of repeatedly reallocating the entire prefix.
	const minChunk, maxChunk = 256, 8192
	var completed int
	var chunks [][]macroToken
	var out []macroToken
	if dst != nil {
		// A caller scanning one line at a time can reuse its token buffer.
		out = (*dst)[:0]
	}
	var previous string
	emit := func(tok macroToken) {
		previous = tok.text
		if dst == nil {
			return
		}
		if len(out) == cap(out) && len(out) >= minChunk {
			completed += len(out)
			chunks = append(chunks, out)
			out = make([]macroToken, 0, min(2*len(out), maxChunk))
		}
		out = append(out, tok)
	}
	i := 0
	for i < len(src) {
		// In a C++ raw string even quotes, comment delimiters and lines
		// beginning with # belong to the string until its matching delimiter.
		if st.rawEnd != "" {
			j := strings.Index(src[i:], st.rawEnd)
			if j < 0 {
				emit(macroToken{macroTokString, src[i:]})
				break
			}
			end := i + j + len(st.rawEnd)
			emit(macroToken{macroTokString, src[i:end]})
			i, st.rawEnd = end, ""
			continue
		}
		if st.inBlockComment {
			j := strings.Index(src[i:], "*/")
			if j < 0 {
				emit(macroToken{macroTokComment, src[i:]})
				break
			}
			emit(macroToken{macroTokComment, src[i : i+j+2]})
			i += j + 2
			st.inBlockComment = false
			continue
		}
		if i+1 < len(src) && src[i:i+2] == "/*" {
			start := i
			j := strings.Index(src[i+2:], "*/")
			if j < 0 {
				st.inBlockComment = true
				emit(macroToken{macroTokComment, src[start:]})
				break
			}
			emit(macroToken{macroTokComment, src[start : i+2+j+2]})
			i = start + 2 + j + 2
			continue
		}
		if i+1 < len(src) && src[i:i+2] == "//" {
			start := i
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				emit(macroToken{macroTokComment, src[start:]})
				break
			}
			emit(macroToken{macroTokComment, src[start : i+j]})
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
			if isRawStringPrefix(previous) {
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
			emit(macroToken{macroTokString, src[start:i]})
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
			emit(macroToken{macroTokChar, src[start:i]})
			continue
		case '\r':
			i++
			if i < len(src) && src[i] == '\n' {
				i++
			}
			emit(macroToken{macroTokNewline, "\n"})
			continue
		case '\n':
			i++
			emit(macroToken{macroTokNewline, "\n"})
			continue
		case ' ', '\t', '\f', '\v':
			start := i
			for i < len(src) && (src[i] == ' ' || src[i] == '\t' || src[i] == '\f' || src[i] == '\v') {
				i++
			}
			emit(macroToken{macroTokWhitespace, src[start:i]})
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
			emit(macroToken{macroTokIdent, src[start:i]})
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
			emit(macroToken{macroTokNumber, src[start:i]})
			continue
		}
		if p, n := matchMultiCharPunct(src, i); n > 0 {
			emit(macroToken{macroTokPunct, p})
			i += n
			continue
		}
		emit(macroToken{macroTokPunct, src[i : i+1]})
		i++
	}
	if dst == nil {
		return
	}
	if len(chunks) == 0 {
		*dst = out
		return
	}
	// A short final chunk may have room for the whole stream. Move its
	// suffix first because the source and destination can overlap.
	total := completed + len(out)
	var tokens []macroToken
	if total <= cap(out) {
		tokens = out[:total:total]
	} else {
		tokens = make([]macroToken, total)
	}
	copy(tokens[completed:], out)
	pos := 0
	for _, chunk := range chunks {
		pos += copy(tokens[pos:], chunk)
	}
	*dst = tokens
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
