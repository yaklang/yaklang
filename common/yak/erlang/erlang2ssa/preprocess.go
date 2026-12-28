package erlang2ssa

import "strings"

// preprocessErlang removes constructs the OTP 23 expression grammar cannot
// model but that do not change the surrounding syntax:
//   - escript shebang and preprocessor directives (-define, -include, ...)
//   - macro uses (?NAME, ?NAME(...))
//   - OTP 27 sigil literals (~"text", ~s(...))
//   - triple-quoted strings (""")
//
// Macro uses become atoms or dummy top-level clauses, which keeps the file
// parseable. Sigils and triple-quoted strings become plain string literals.
// Line count is preserved so diagnostics still point at the source.
func preprocessErlang(src string) string {
	if looksLikeErlangTemplate(src) {
		src = preprocessErlangTemplate(src)
	}
	src = stripErlangShebang(src)
	src = stripErlangPreprocessor(src)
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '%':
			j := i
			for j < len(src) && src[j] != '\n' {
				j++
			}
			out.WriteString(src[i:j])
			i = j
		case c == '"':
			if isErlangTripleQuote(src, i) {
				j := skipErlangTripleString(src, i)
				out.WriteString(`""`)
				writeNewlines(&out, src[i:j])
				i = j
				continue
			}
			j := skipErlangString(src, i, '"')
			out.WriteString(src[i:j])
			i = j
		case c == '\'':
			j := skipErlangString(src, i, '\'')
			out.WriteString(src[i:j])
			i = j
		case c == '$':
			j := skipErlangCharLiteral(src, i)
			out.WriteString(src[i:j])
			i = j
		case c == '?':
			name, j := scanErlangMacroUse(src, i)
			if name == "" {
				// Not a macro use (for example the ?= operator). Drop only
				// the sigil; conditional match then parses as plain match.
				out.WriteByte(' ')
				i++
				continue
			}

			// A macro invocation occupying a complete top-level line is a
			// generated function clause or form. Replace it with a dummy
			// clause, keeping the trailing '.' or ';' separator.
			if i == 0 || src[i-1] == '\n' {
				k := j
				for k < len(src) && (src[k] == ' ' || src[k] == '\t' || src[k] == '\r') {
					k++
				}
				if k < len(src) && (src[k] == '.' || src[k] == ';') {
					term := src[k]
					out.WriteString("macro_value() -> ok")
					writeNewlines(&out, src[i:k])
					out.WriteByte(term)
					i = k + 1
					continue
				}
			}

			// Exception macros such as ?WITH_STACKTRACE(...) expand to a
			// whole catch-clause head including the '->'. When the macro is
			// alone on its line, restore that arrow.
			if strings.Contains(strings.ToUpper(name), "STACKTRACE") && lineContainsOnlyMacro(src, i, j) {
				out.WriteString("macro_value ->")
				writeNewlines(&out, src[i:j])
				i = j
				continue
			}

			// String concatenation adjacent to another string literal.
			if adjacentToErlangString(src, i, j) {
				out.WriteString(`"macro_value"`)
			} else {
				out.WriteString("macro_value")
			}
			writeNewlines(&out, src[i:j])
			i = j
		case c == '~':
			if end, ok := scanErlangSigil(src, i); ok {
				out.WriteString(`""`)
				writeNewlines(&out, src[i:end])
				i = end
				continue
			}
			out.WriteByte(c)
			i++
		default:
			out.WriteByte(c)
			i++
		}
	}
	return out.String()
}

func looksLikeErlangTemplate(src string) bool {
	if strings.Contains(src, "-module({{") {
		return true
	}
	trimmed := strings.TrimLeft(src, " \t\r\n\ufeff")
	return strings.HasPrefix(trimmed, "{{=")
}

// preprocessErlangTemplate replaces mustache/erb placeholders with a plain
// atom so template .erl files remain parseable. Erb output tags are erased.
func preprocessErlangTemplate(src string) string {
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		if strings.HasPrefix(src[i:], "{{") {
			if rel := strings.Index(src[i+2:], "}}"); rel >= 0 {
				end := i + 2 + rel + 2
				if i+2 < len(src) && src[i+2] == '=' {
					for k := i; k < end; k++ {
						if src[k] == '\n' {
							out.WriteByte('\n')
						} else {
							out.WriteByte(' ')
						}
					}
				} else {
					out.WriteString("template_value")
					writeNewlines(&out, src[i:end])
				}
				i = end
				continue
			}
		}
		if strings.HasPrefix(src[i:], "@@") {
			if rel := strings.Index(src[i+2:], "@@"); rel >= 0 {
				end := i + 2 + rel + 2
				out.WriteString("template_value")
				writeNewlines(&out, src[i:end])
				i = end
				continue
			}
		}
		out.WriteByte(src[i])
		i++
	}
	return out.String()
}

func writeNewlines(out *strings.Builder, s string) {
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out.WriteByte('\n')
		}
	}
}

func isErlangTripleQuote(src string, i int) bool {
	return i+2 < len(src) && src[i] == '"' && src[i+1] == '"' && src[i+2] == '"'
}

func skipErlangTripleString(src string, i int) int {
	j := i + 3
	for j+2 < len(src) {
		if src[j] == '"' && src[j+1] == '"' && src[j+2] == '"' {
			return j + 3
		}
		j++
	}
	return len(src)
}

func skipErlangString(src string, i int, quote byte) int {
	j := i + 1
	for j < len(src) {
		if src[j] == '\\' {
			j += 2
			continue
		}
		if src[j] == quote {
			return j + 1
		}
		j++
	}
	return j
}

// scanErlangMacroUse scans ?NAME or ?NAME(...). It returns the macro name
// (empty when the '?' is not a macro sigil) and the index after the use.
func scanErlangMacroUse(src string, i int) (string, int) {
	j := i + 1
	if j < len(src) && src[j] == '?' {
		j++
	}
	nameStart := j
	for j < len(src) && isErlangMacroNameByte(src[j]) {
		j++
	}
	if j == nameStart {
		return "", i + 1
	}
	name := src[nameStart:j]
	if j < len(src) && src[j] == '(' {
		j = skipBalancedParens(src, j)
	}
	return name, j
}

func lineContainsOnlyMacro(src string, start, end int) bool {
	lineStart := strings.LastIndexByte(src[:start], '\n') + 1
	for i := lineStart; i < start; i++ {
		if src[i] != ' ' && src[i] != '\t' && src[i] != '\r' {
			return false
		}
	}
	lineEnd := strings.IndexByte(src[end:], '\n')
	if lineEnd < 0 {
		lineEnd = len(src)
	} else {
		lineEnd += end
	}
	for i := end; i < lineEnd; i++ {
		if src[i] == '%' {
			return true
		}
		if src[i] != ' ' && src[i] != '\t' && src[i] != '\r' {
			return false
		}
	}
	return true
}

func adjacentToErlangString(src string, i, j int) bool {
	if j < len(src) && src[j] == '"' {
		return true
	}
	for q := j; q < len(src) && (src[q] == ' ' || src[q] == '\t' || src[q] == '\r'); q++ {
		if src[q] == '"' {
			return true
		}
		if q+1 < len(src) && src[q+1] == '"' {
			return true
		}
	}
	for p := i - 1; p >= 0 && (src[p] == ' ' || src[p] == '\t' || src[p] == '\r'); p-- {
		if src[p] == '"' {
			return true
		}
	}
	return false
}

func scanErlangSigil(src string, i int) (int, bool) {
	j := i + 1
	// Optional sigil name (letters) before the delimiter.
	for j < len(src) && ((src[j] >= 'a' && src[j] <= 'z') || (src[j] >= 'A' && src[j] <= 'Z')) {
		j++
	}
	if j >= len(src) {
		return 0, false
	}
	open := src[j]
	var close byte
	switch open {
	case '"', '\'', '`', '/', '|', '#':
		close = open
	case '(':
		close = ')'
	case '[':
		close = ']'
	case '{':
		close = '}'
	case '<':
		close = '>'
	default:
		return 0, false
	}
	depth := 1
	j++
	for j < len(src) {
		c := src[j]
		if c == '\\' {
			j += 2
			continue
		}
		if open != close && c == open {
			depth++
		} else if c == close {
			depth--
			if depth == 0 {
				return j + 1, true
			}
		}
		j++
	}
	return 0, false
}

func stripErlangShebang(src string) string {
	if !strings.HasPrefix(src, "#!") {
		return src
	}
	end := strings.IndexByte(src, '\n')
	if end < 0 {
		end = len(src)
	}
	out := []byte(src)
	for i := 0; i < end; i++ {
		if out[i] != '\n' {
			out[i] = ' '
		}
	}
	return string(out)
}

func stripErlangPreprocessor(src string) string {
	out := []byte(src)
	atLineStart := true
	for i := 0; i < len(src); {
		c := src[i]
		if atLineStart {
			j := i
			for j < len(src) && (src[j] == ' ' || src[j] == '\t' || src[j] == '\r') {
				j++
			}
			if j < len(src) && src[j] == '-' {
				k := j + 1
				for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
					k++
				}
				if isStrippedErlangDirective(directiveName(src[k:])) {
					end := scanErlangDirectiveEnd(src, j)
					for p := i; p < end; p++ {
						if out[p] != '\n' {
							out[p] = ' '
						}
					}
					i = end
					continue
				}
			}
			atLineStart = false
		}
		switch c {
		case '\n':
			i++
			atLineStart = true
		case '%':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case '"':
			if isErlangTripleQuote(src, i) {
				i = skipErlangTripleString(src, i)
			} else {
				i = skipErlangString(src, i, '"')
			}
		case '\'':
			i = skipErlangString(src, i, '\'')
		case '$':
			i = skipErlangCharLiteral(src, i)
		default:
			i++
		}
	}
	return string(out)
}

// scanErlangDirectiveEnd returns the newline index ending the directive (or
// len(src)). Parentheses allow macro definitions to span multiple lines.
func scanErlangDirectiveEnd(src string, start int) int {
	depth := 0
	for pos := start; pos < len(src); {
		c := src[pos]
		switch c {
		case '\n':
			if depth == 0 {
				return pos
			}
			pos++
		case '%':
			for pos < len(src) && src[pos] != '\n' {
				pos++
			}
		case '"':
			if isErlangTripleQuote(src, pos) {
				pos = skipErlangTripleString(src, pos)
			} else {
				pos = skipErlangString(src, pos, '"')
			}
		case '\'':
			pos = skipErlangString(src, pos, '\'')
		case '$':
			pos = skipErlangCharLiteral(src, pos)
		case '(':
			depth++
			pos++
		case ')':
			if depth > 0 {
				depth--
			}
			pos++
		default:
			pos++
		}
	}
	return len(src)
}

func directiveName(s string) string {
	end := 0
	for end < len(s) && ((s[end] >= 'a' && s[end] <= 'z') || (s[end] >= 'A' && s[end] <= 'Z') || s[end] == '_') {
		end++
	}
	return s[:end]
}

func isStrippedErlangDirective(name string) bool {
	switch name {
	case "define", "undef", "ifdef", "ifndef", "if", "elif", "else", "endif",
		"include", "include_lib", "error", "warning", "file":
		return true
	}
	return false
}

func isErlangMacroNameByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '@'
}

func skipBalancedParens(src string, i int) int {
	depth := 0
	for i < len(src) {
		switch src[i] {
		case '%':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case '"':
			if isErlangTripleQuote(src, i) {
				i = skipErlangTripleString(src, i)
			} else {
				i = skipErlangString(src, i, '"')
			}
		case '\'':
			i = skipErlangString(src, i, '\'')
		case '$':
			i = skipErlangCharLiteral(src, i)
		case '(':
			depth++
			i++
		case ')':
			depth--
			i++
			if depth == 0 {
				return i
			}
		default:
			i++
		}
	}
	return i
}

func skipErlangCharLiteral(src string, i int) int {
	j := i + 1
	if j >= len(src) {
		return j
	}
	if src[j] != '\\' {
		return j + 1
	}
	j++
	if j >= len(src) {
		return j
	}
	switch src[j] {
	case 'x':
		j++
		if j < len(src) && src[j] == '{' {
			for j < len(src) && src[j] != '}' {
				j++
			}
			if j < len(src) {
				j++
			}
			return j
		}
		for n := 0; n < 2 && j < len(src) && isHexDigit(src[j]); n++ {
			j++
		}
		return j
	case '^':
		j++
		if j < len(src) {
			j++
		}
		return j
	default:
		if src[j] >= '0' && src[j] <= '7' {
			for n := 0; n < 3 && j < len(src) && src[j] >= '0' && src[j] <= '7'; n++ {
				j++
			}
			return j
		}
		return j + 1
	}
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
