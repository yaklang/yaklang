package ruby2ssa

import (
	"regexp"
	"strings"
)

var reUnknownKw = regexp.MustCompile(`(^|[^:*])\*\*(\s*)([,)\]}])`)

func preprocessRuby(src string) string {
	src = truncateRubyEndData(src)
	src = maskRubyHeredocs(src)
	src = fixRubyUpperCommandDo(src)
	src = fixRubyBlockParamContinuation(src)
	src = joinRubyLineContinuedStrings(src)
	src = rewriteComplexInterpolatedStrings(src)
	src = fixRubyBlockKeywordPipe(src)
	src = convertRubyPercentParenQuote(src)
	src = convertRubyPercentLiterals(src)
	src = quoteRubySetterSymbols(src)
	src = reUnknownKw.ReplaceAllString(src, `${1}**_kw$2$3`)
	src = quoteUnicodeRubySymbols(src)
	src = fixRubyBlockKeywordPipe(src)
	src = rewriteRubyUnaryOperators(src)
	return src
}

func truncateRubyEndData(src string) string {
	lineStart := 0
	for lineStart < len(src) {
		lineEnd := strings.IndexByte(src[lineStart:], '\n')
		if lineEnd < 0 {
			lineEnd = len(src)
		} else {
			lineEnd += lineStart
		}
		line := strings.TrimSuffix(src[lineStart:lineEnd], "\r")
		if line == "__END__" {
			return src[:lineStart]
		}
		if lineEnd >= len(src) {
			break
		}
		lineStart = lineEnd + 1
	}
	return src
}

var (
	reRubyUpperCommandDo       = regexp.MustCompile(`(?m)^([ \t]*[A-Z][A-Za-z0-9_]*)[ \t]+do\b`)
	reRubyUpperCommandArgBlock = regexp.MustCompile(`(?m)^([ \t]*[A-Z][A-Za-z0-9_]*)[ \t]+([^\n]+?)[ \t]+do\b`)
	reRubyKernelConversion     = regexp.MustCompile(`^((?:[ \t]*[A-Za-z_][A-Za-z0-9_]*[ \t]*=[ \t]*)?(?:Array|Integer|Float|String|Hash|Rational|Complex))[ \t]+(.+?)[ \t]*$`)
)

func fixRubyUpperCommandDo(src string) string {
	src = reRubyUpperCommandDo.ReplaceAllString(src, `${1}() do`)
	var out strings.Builder
	for _, line := range strings.SplitAfter(src, "\n") {
		nl := ""
		body := line
		if strings.HasSuffix(body, "\n") {
			body = strings.TrimSuffix(body, "\n")
			nl = "\n"
		}
		trimmed := strings.TrimSpace(body)
		if m := reRubyUpperCommandArgBlock.FindStringSubmatch(body); m != nil && strings.HasPrefix(trimmed, m[1]) && m[2] != "" && !strings.Contains(m[2], "=") {
			body = m[1] + "(" + m[2] + ") do" + body[len(m[0]):]
		}
		out.WriteString(body)
		out.WriteString(nl)
	}
	return fixRubyKernelConversionCalls(out.String())
}

func fixRubyKernelConversionCalls(src string) string {
	var out strings.Builder
	for _, line := range strings.SplitAfter(src, "\n") {
		nl := ""
		body := line
		if strings.HasSuffix(body, "\n") {
			body = strings.TrimSuffix(body, "\n")
			nl = "\n"
		}
		if m := reRubyKernelConversion.FindStringSubmatch(body); m != nil && m[2] != "" {
			switch m[2][0] {
			case '=', '<', '>', '!', '&', '|', '+', '-', '*', '/', '%', '^', '~', '?', ':', ',', '.', ')', ']', '}':
			default:
				if !strings.Contains(m[2], "#") {
					body = m[1] + "(" + m[2] + ")"
				}
			}
		}
		out.WriteString(body)
		out.WriteString(nl)
	}
	return out.String()
}

func fixRubyBlockParamContinuation(src string) string {
	lines := strings.SplitAfter(src, "\n")
	var out strings.Builder
	out.Grow(len(src))
	inParams := false
	for _, line := range lines {
		hasNL := strings.HasSuffix(line, "\n")
		content := strings.TrimSuffix(line, "\n")
		if !inParams {
			if idx := strings.Index(content, "do"); idx >= 0 {
				rest := strings.TrimLeft(content[idx+2:], " \t")
				if strings.HasPrefix(rest, "|") && !strings.Contains(rest[1:], "|") {
					inParams = true
					if hasNL {
						out.WriteString(content)
						out.WriteString("\\\n")
						continue
					}
				}
			}
			out.WriteString(line)
			continue
		}
		if strings.Contains(content, "|") {
			inParams = false
			out.WriteString(line)
			continue
		}
		if hasNL {
			out.WriteString(content)
			out.WriteString("\\\n")
		} else {
			out.WriteString(content)
		}
	}
	return out.String()
}

func convertRubyPercentParenQuote(src string) string {
	if !strings.Contains(src, `%("`) {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		if strings.HasPrefix(src[i:], `%("`) {
			depth := 1
			j := i + 2
			for j < len(src) && depth > 0 {
				switch src[j] {
				case '(':
					depth++
				case ')':
					depth--
				}
				j++
			}
			if depth == 0 {
				content := src[i+2 : j-1]
				if len(content) >= 2 && content[0] == '"' && content[len(content)-1] == '"' && strings.Contains(content, "#{") {
					out.WriteString(`"\"`)
					out.WriteString(content[1 : len(content)-1])
					out.WriteString(`\""`)
					i = j
					continue
				}
			}
		}
		out.WriteByte(src[i])
		i++
	}
	return rewriteComplexInterpolatedStrings(out.String())
}

func rubyWordAllowsUnary(word string) bool {
	switch word {
	case "return", "when", "then", "else", "elsif", "if", "unless", "while",
		"until", "do", "and", "or", "not", "in", "case", "rescue", "yield",
		"raise", "puts", "print", "super", "break", "next":
		return true
	}
	return false
}

func scanRubyUnaryNumber(src string, i int) int {
	if i >= len(src) {
		return i
	}
	if src[i] == '0' && i+1 < len(src) && strings.IndexByte("xXbBoO", src[i+1]) >= 0 {
		j := i + 2
		for j < len(src) && (isRubyIdentChar(src[j])) {
			j++
		}
		return j
	}
	j := i
	for j < len(src) && (src[j] >= '0' && src[j] <= '9' || src[j] == '_') {
		j++
	}
	if j < len(src) && src[j] == '.' && !(j+1 < len(src) && src[j+1] == '.') {
		k := j + 1
		if k < len(src) && src[k] >= '0' && src[k] <= '9' {
			j = k
			for j < len(src) && (src[j] >= '0' && src[j] <= '9' || src[j] == '_') {
				j++
			}
		}
	}
	if j < len(src) && (src[j] == 'e' || src[j] == 'E') {
		k := j + 1
		if k < len(src) && (src[k] == '+' || src[k] == '-') {
			k++
		}
		d := k
		for k < len(src) && (src[k] >= '0' && src[k] <= '9' || src[k] == '_') {
			k++
		}
		if k > d {
			j = k
		}
	}
	return j
}

func scanRubyBalanced(src string, i int, open, close byte) int {
	if i >= len(src) || src[i] != open {
		return i
	}
	depth := 0
	for j := i; j < len(src); {
		ch := src[j]
		if ch == '\'' || ch == '"' || ch == '`' {
			end := scanQuotedRubyLiteral(src, j, ch)
			if end <= j {
				end = j + 1
			}
			j = end
			continue
		}
		if ch == open {
			depth++
		} else if ch == close {
			depth--
			if depth == 0 {
				return j + 1
			}
		}
		j++
	}
	return i
}

func scanRubyUnaryOperand(src string, start int) int {
	j := start
	if j >= len(src) {
		return start
	}
	if src[j] >= '0' && src[j] <= '9' {
		return scanRubyUnaryNumber(src, j)
	}
	if src[j] == '\'' || src[j] == '"' || src[j] == '`' {
		return scanQuotedRubyLiteral(src, j, src[j])
	}
	if src[j] == '(' || src[j] == '[' {
		open := src[j]
		close := byte(')')
		if open == '[' {
			close = ']'
		}
		end := scanRubyBalanced(src, j, open, close)
		if end > j {
			j = end
		}
		return j
	}
	if src[j] == '@' || src[j] == '$' {
		j++
		for j < len(src) && src[j] == '@' {
			j++
		}
	}
	if j < len(src) && !isRubyIdentStart(src[j]) {
		return start
	}
	for j < len(src) && isRubyIdentChar(src[j]) {
		j++
	}
	if j < len(src) && (src[j] == '?' || src[j] == '!') {
		j++
	}
	for {
		if j+1 < len(src) && src[j] == '.' && src[j+1] != '.' && isRubyIdentStart(src[j+1]) {
			j++
			for j < len(src) && isRubyIdentChar(src[j]) {
				j++
			}
			if j < len(src) && (src[j] == '?' || src[j] == '!') {
				j++
			}
			continue
		}
		if j+1 < len(src) && src[j] == ':' && src[j+1] == ':' && j+2 < len(src) && isRubyIdentStart(src[j+2]) {
			j += 2
			for j < len(src) && isRubyIdentChar(src[j]) {
				j++
			}
			continue
		}
		if j < len(src) && (src[j] == '(' || src[j] == '[') {
			open := src[j]
			close := byte(')')
			if open == '[' {
				close = ']'
			}
			end := scanRubyBalanced(src, j, open, close)
			if end > j {
				j = end
				continue
			}
		}
		break
	}
	return j
}

func rewriteRubyUnaryOperators(src string) string {
	if !strings.Contains(src, "-") && !strings.Contains(src, "+") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	var lastSig byte
	var lastWord string
	prevIdent := false
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\\' && i+1 < len(src) && (src[i+1] == '\n' || src[i+1] == '\r') {
			j := i + 1
			if src[j] == '\r' && j+1 < len(src) && src[j+1] == '\n' {
				j++
			}
			j++
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if isRubyDollarQuoted(src, i) {
			out.WriteString(src[i : i+2])
			i += 2
			lastSig = '$'
			lastWord = ""
			prevIdent = false
			continue
		}
		if end := rubyCharLiteralEnd(src, i); end > 0 {
			out.WriteString(src[i:end])
			i = end
			lastSig = '"'
			lastWord = ""
			prevIdent = false
			continue
		}
		if ch == '#' {
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+end])
			i += end
			lastWord = ""
			prevIdent = false
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			end := scanQuotedRubyLiteral(src, i, ch)
			out.WriteString(src[i:end])
			i = end
			lastSig = ch
			lastWord = ""
			prevIdent = false
			continue
		}
		if (ch == '-' || ch == '+') && !(i > 0 && src[i-1] == ':') {
			unary := lastSig == 0 || strings.IndexByte("=([{,;:?+-*/%&|^<>!~.\n", lastSig) >= 0 || rubyWordAllowsUnary(lastWord)
			if unary {
				j := i + 1
				for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
					j++
				}
				end := scanRubyUnaryOperand(src, j)
				if end > j {
					op := string(ch)
					if op == "+" {
						out.WriteString(src[j:end])
					} else {
						out.WriteByte('(')
						out.WriteString("0 ")
						out.WriteString(op)
						out.WriteByte(' ')
						out.WriteString(src[j:end])
						out.WriteByte(')')
					}
					i = end
					lastSig = ')'
					lastWord = ""
					prevIdent = false
					continue
				}
			}
		}
		out.WriteByte(ch)
		if ch == '\n' {
			lastSig = '\n'
			lastWord = ""
			prevIdent = false
		} else if ch == ' ' || ch == '\t' || ch == '\r' {
			prevIdent = false
		} else if isRubyIdentChar(ch) {
			if !prevIdent {
				lastWord = ""
			}
			lastWord += string(ch)
			lastSig = ch
			prevIdent = true
		} else {
			lastWord = ""
			lastSig = ch
			prevIdent = false
		}
		i++
	}
	return out.String()
}

func isRubyIdentStart(ch byte) bool {
	return ch == '_' || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
}

func isRubyIdentChar(ch byte) bool {
	return isRubyIdentStart(ch) || (ch >= '0' && ch <= '9')
}

var (
	reRubyLineContinuedDouble = regexp.MustCompile(`"[ \t]*\\[ \t]*\r?\n[ \t]*"`)
	reRubyLineContinuedSingle = regexp.MustCompile(`'[ \t]*\\[ \t]*\r?\n[ \t]*'`)
	reRubyMixedSingleDouble   = regexp.MustCompile(`'[ \t]*\\[ \t]*\r?\n[ \t]*"`)
	reRubyMixedDoubleSingle   = regexp.MustCompile(`"[ \t]*\\[ \t]*\r?\n[ \t]*'`)
)

func joinRubyLineContinuedStrings(src string) string {
	if !strings.Contains(src, "\\") {
		return src
	}
	joinSame := func(m string) string {
		idx := strings.IndexByte(m, '\n')
		if idx < 0 {
			return m
		}
		if idx > 0 && m[idx-1] == '\r' {
			return "\\\r\n"
		}
		return "\\\n"
	}
	joinMixed := func(m string) string {
		if len(m) < 2 {
			return m
		}
		idx := strings.IndexByte(m, '\n')
		if idx < 0 {
			return m
		}
		nl := "\n"
		if idx > 0 && m[idx-1] == '\r' {
			nl = "\r\n"
		}
		return string(m[0]) + " +" + nl + string(m[len(m)-1])
	}
	src = reRubyMixedSingleDouble.ReplaceAllStringFunc(src, joinMixed)
	src = reRubyMixedDoubleSingle.ReplaceAllStringFunc(src, joinMixed)
	src = reRubyLineContinuedDouble.ReplaceAllStringFunc(src, joinSame)
	src = reRubyLineContinuedSingle.ReplaceAllStringFunc(src, joinSame)
	return src
}

// maskRubyHeredocs replaces heredoc expressions and their bodies with empty
// string literals. Heredoc bodies are arbitrary text, so emitting their tokens
// would corrupt the Ruby lexer state and make later code unreachable.
func maskRubyHeredocs(src string) string {
	if !strings.Contains(src, "<<") {
		return src
	}
	lines := strings.SplitAfter(src, "\n")
	var out strings.Builder
	out.Grow(len(src))
	var pending []string
	for _, line := range lines {
		hasNL := strings.HasSuffix(line, "\n")
		content := strings.TrimSuffix(line, "\n")
		content = strings.TrimSuffix(content, "\r")
		if len(pending) > 0 {
			if strings.TrimSpace(content) == pending[0] {
				pending = pending[1:]
			}
			if hasNL {
				out.WriteByte('\n')
			}
			continue
		}
		replaced, idents := replaceRubyHeredocMarkers(content)
		pending = append(pending, idents...)
		out.WriteString(replaced)
		if hasNL {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func replaceRubyHeredocMarkers(line string) (string, []string) {
	if !strings.Contains(line, "<<") {
		return line, nil
	}
	var out strings.Builder
	out.Grow(len(line))
	var idents []string
	var quote byte
	for i := 0; i < len(line); {
		ch := line[i]
		if quote != 0 {
			out.WriteByte(ch)
			if ch == '\\' && quote != '\'' && i+1 < len(line) {
				i++
				out.WriteByte(line[i])
			} else if ch == quote {
				quote = 0
			}
			i++
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			quote = ch
			out.WriteByte(ch)
			i++
			continue
		}
		if ch == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '	' || line[i-1] == ';') {
			out.WriteString(line[i:])
			break
		}
		if ch == '<' && i+1 < len(line) && line[i+1] == '<' {
			end, ident, ok := parseRubyHeredocMarker(line, i)
			if ok {
				idents = append(idents, ident)
				out.WriteString(`""`)
				i = end
				continue
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.String(), idents
}

func parseRubyHeredocMarker(line string, start int) (int, string, bool) {
	if start > 0 {
		prev := line[start-1]
		if (prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') || prev == '_' || prev == ')' || prev == ']' {
			return 0, "", false
		}
	}
	j := start + 2
	indented := false
	if j < len(line) && (line[j] == '~' || line[j] == '-') {
		indented = true
		j++
	}
	quoted := false
	var q byte
	if j < len(line) && (line[j] == '\'' || line[j] == '"' || line[j] == '`') {
		quoted = true
		q = line[j]
		j++
	}
	idStart := j
	if j >= len(line) || !isRubyIdentStart(line[j]) {
		return 0, "", false
	}
	j++
	for j < len(line) && isRubyIdentChar(line[j]) {
		j++
	}
	ident := line[idStart:j]
	if quoted {
		if j >= len(line) || line[j] != q {
			return 0, "", false
		}
		j++
	} else if !indented && !(ident[0] >= 'A' && ident[0] <= 'Z') {
		return 0, "", false
	}
	return j, ident, true
}

// convertRubyPercentLiterals lowers Ruby %q/%Q/%w/%W/%i/%I/%r/%s/%x and bare
// percent-delimited literals into ordinary string, symbol, or array tokens.
func convertRubyPercentLiterals(src string) string {
	if !strings.Contains(src, "%") && !strings.Contains(src, "/") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	var lastSig byte
	var lastWord string
	prevIdent := false
	for i := 0; i < len(src); {
		ch := src[i]
		if isRubyDollarQuoted(src, i) {
			out.WriteString(src[i : i+2])
			i += 2
			lastSig = '$'
			lastWord = ""
			prevIdent = false
			continue
		}
		if end := rubyCharLiteralEnd(src, i); end > 0 {
			out.WriteString(src[i:end])
			i = end
			lastSig = '"'
			lastWord = ""
			prevIdent = false
			continue
		}
		if ch == ':' && i+1 < len(src) && src[i+1] == '`' {
			out.WriteString(":`")
			i += 2
			lastSig = '`'
			lastWord = ""
			prevIdent = false
			continue
		}
		if ch == '#' {
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+end])
			i += end
			lastWord = ""
			prevIdent = false
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			end := scanQuotedRubyLiteral(src, i, ch)
			out.WriteString(src[i:end])
			i = end
			lastSig = ch
			lastWord = ""
			prevIdent = false
			continue
		}
		if ch == '/' && i+1 < len(src) && !(i > 0 && src[i-1] == ':') && rubyRegexLikelyStart(lastSig, lastWord) {
			end := scanRubyRegexLiteral(src, i)
			if end > i+1 {
				out.WriteString(rubyRegexLiteralAsString(src[i:end]))
				i = end
				lastSig = '"'
				lastWord = ""
				prevIdent = false
				continue
			}
		}
		if ch == '%' {
			skipPercent := false
			if i > 0 {
				prev := src[i-1]
				if isRubyIdentChar(prev) || prev == ')' || prev == ']' || prev == '}' || prev == ':' {
					skipPercent = true
				}
			}
			if end, replacement, ok := convertRubyPercentLiteralAt(src, i); ok && !skipPercent {
				out.WriteString(replacement)
				i = end
				lastSig = ']'
				lastWord = ""
				prevIdent = false
				continue
			}
		}
		out.WriteByte(ch)
		if ch == '\n' {
			lastSig = 0
			lastWord = ""
			prevIdent = false
		} else if ch == ' ' || ch == '\t' || ch == '\r' {
			prevIdent = false
		} else if isRubyIdentChar(ch) {
			if !prevIdent {
				lastWord = ""
			}
			lastWord += string(ch)
			lastSig = ch
			prevIdent = true
		} else {
			lastWord = ""
			lastSig = ch
			prevIdent = false
		}
		i++
	}
	return out.String()
}

func rubyRegexLiteralAsString(raw string) string {
	var b strings.Builder
	b.Grow(len(raw) + 4)
	b.WriteByte('"')
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		switch ch {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteByte(ch)
		case '#':
			b.WriteString(`\#`)
		default:
			b.WriteByte(ch)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func rubyRegexLikelyStart(prev byte, word string) bool {
	if prev == 0 || prev == '\n' {
		return true
	}
	switch prev {
	case '=', '(', '[', '{', ',', ':', ';', '!', '~', '&', '|', '^', '?', '+', '-', '*', '%', '<', '>':
		return true
	}
	switch word {
	case "if", "unless", "when", "while", "until", "return", "and", "or", "not", "then", "else", "elsif", "in", "do", "begin", "rescue":
		return true
	}
	return false
}

func scanRubyRegexLiteral(src string, start int) int {
	inClass := false
	for i := start + 1; i < len(src); i++ {
		ch := src[i]
		if ch == '#' && i+1 < len(src) && src[i+1] == '{' {
			end := findRubyInterpolationEnd(src, i+2)
			if end < 0 {
				return 0
			}
			i = end
			continue
		}
		if ch == '\\' && i+1 < len(src) {
			if src[i+1] == '\n' {
				return 0
			}
			i++
			continue
		}
		if ch == '[' {
			inClass = true
			continue
		}
		if ch == ']' {
			inClass = false
			continue
		}
		if ch == '/' && !inClass {
			end := i + 1
			for end < len(src) && strings.IndexByte("imxounse", src[end]) >= 0 {
				end++
			}
			return end
		}
	}
	return 0
}

func scanQuotedRubyLiteral(src string, start int, quote byte) int {
	for i := start + 1; i < len(src); i++ {
		if src[i] == '\\' && i+1 < len(src) {
			i++
			continue
		}
		if quote != '\'' && src[i] == '#' && i+1 < len(src) && src[i+1] == '{' {
			if end := findRubyInterpolationEnd(src, i+2); end >= 0 {
				i = end
				continue
			}
			return len(src)
		}
		if src[i] == quote {
			return i + 1
		}
	}
	return len(src)
}

func convertRubyPercentLiteralAt(src string, start int) (int, string, bool) {
	j := start + 1
	if j >= len(src) {
		return 0, "", false
	}
	typ := byte(0)
	if strings.IndexByte("qQwWiIrxs", src[j]) >= 0 {
		typ = src[j]
		j++
	}
	if j >= len(src) {
		return 0, "", false
	}
	open := src[j]
	if open == ' ' || open == '\t' || open == '\r' || open == '\n' || (open >= '0' && open <= '9') || (open >= 'a' && open <= 'z') || (open >= 'A' && open <= 'Z') || open == '_' {
		return 0, "", false
	}
	if typ == 0 && open == '=' {
		return 0, "", false
	}
	closeCh := open
	switch open {
	case '(':
		closeCh = ')'
	case '[':
		closeCh = ']'
	case '{':
		closeCh = '}'
	case '<':
		closeCh = '>'
	}
	depth := 1
	contentStart := j + 1
	end := -1
	for k := contentStart; k < len(src); k++ {
		if src[k] == '\\' && k+1 < len(src) {
			k++
			continue
		}
		if open != closeCh && src[k] == open {
			depth++
			continue
		}
		if src[k] == closeCh {
			depth--
			if depth == 0 {
				end = k
				break
			}
		}
	}
	if end < 0 {
		return 0, "", false
	}
	content := src[contentStart:end]
	next := end + 1
	if typ == 'r' {
		for next < len(src) && strings.IndexByte("imxounse", src[next]) >= 0 {
			next++
		}
	}
	switch typ {
	case 'q':
		return next, rubyPercentSQString(content), true
	case 'Q', 'r', 'x', 's', 0:
		if typ == 's' {
			return next, ":" + strings.TrimSpace(content), true
		}
		return next, rubyPercentInterpolatedExpr(content), true
	case 'w', 'W', 'i', 'I':
		return next, formatRubyWordArray(content, typ == 'i' || typ == 'I'), true
	}
	return 0, "", false
}

func splitRubyPercentWords(content string) []string {
	var words []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			words = append(words, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(content); i++ {
		ch := content[i]
		if ch == '\\' && i+1 < len(content) {
			next := content[i+1]
			if next == ' ' || next == '\t' || next == '\r' || next == '\n' || next == '\\' || strings.ContainsRune("[](){}<>|!/", rune(next)) {
				cur.WriteByte(next)
			} else {
				cur.WriteByte(ch)
				cur.WriteByte(next)
			}
			i++
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			flush()
			continue
		}
		cur.WriteByte(ch)
	}
	flush()
	return words
}

func rubySymbolLiteral(word string) string {
	if word == "" {
		return `:""`
	}
	isIdent := word[0] == '_' || (word[0] >= 'a' && word[0] <= 'z') || (word[0] >= 'A' && word[0] <= 'Z')
	for i := 1; i < len(word) && isIdent; i++ {
		ch := word[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ((ch == '?' || ch == '!' || ch == '=') && i == len(word)-1)) {
			isIdent = false
		}
	}
	if isIdent && !strings.HasSuffix(word, "=") {
		return ":" + word
	}
	switch word {
	case "[]", "[]=", "+", "-", "*", "/", "%", "**", "==", "===", "!=", "=~", "!~", "<=", ">=", "<", ">", "<=>", "<<", ">>", "&&", "||", "&", "|", "^", "~", "!", "+@", "-@":
		return ":" + word
	}
	var b strings.Builder
	b.WriteString(`:"`)
	for i := 0; i < len(word); i++ {
		if word[i] == '"' || word[i] == '\\' {
			b.WriteByte('\\')
		}
		b.WriteByte(word[i])
	}
	b.WriteByte('"')
	return b.String()
}

func formatRubyWordArray(content string, symbol bool) string {
	words := splitRubyPercentWords(content)
	var b strings.Builder
	b.WriteByte('[')
	for i, word := range words {
		if i > 0 {
			b.WriteString(", ")
		}
		if symbol {
			b.WriteString(rubySymbolLiteral(word))
		} else {
			b.WriteString(rubyPercentDQString(word))
		}
	}
	b.WriteByte(']')
	return b.String()
}

func rubyPercentSQString(content string) string {
	var b strings.Builder
	b.Grow(len(content) + 2)
	b.WriteByte('\'')
	for i := 0; i < len(content); i++ {
		ch := content[i]
		if ch == '\\' && i+1 < len(content) && (content[i+1] == '\'' || content[i+1] == '\\') {
			b.WriteByte('\\')
			i++
			b.WriteByte(content[i])
			continue
		}
		if ch == '\'' {
			b.WriteString(`\'`)
			continue
		}
		b.WriteByte(ch)
	}
	b.WriteByte('\'')
	return b.String()
}

func rubyPercentDQString(content string) string {
	var b strings.Builder
	b.Grow(len(content) + 2)
	b.WriteByte('"')
	for i := 0; i < len(content); i++ {
		ch := content[i]
		if ch == '"' {
			b.WriteString(`\"`)
			continue
		}
		if ch == '\\' {
			b.WriteString(`\\`)
			continue
		}
		b.WriteByte(ch)
	}
	b.WriteByte('"')
	return b.String()
}

func rubyPercentInterpolatedExpr(content string) string {
	var parts []string
	litStart := 0
	for i := 0; i < len(content); {
		if content[i] == '\\' && i+1 < len(content) {
			i += 2
			continue
		}
		if content[i] == '#' && i+1 < len(content) && content[i+1] == '{' {
			if i > litStart {
				parts = append(parts, rubyPercentDQString(content[litStart:i]))
			}
			end := findRubyInterpolationEnd(content, i+2)
			if end < 0 {
				break
			}
			expr := rewriteComplexInterpolatedStrings(content[i+2 : end])
			parts = append(parts, "("+expr+").to_s")
			i = end + 1
			litStart = i
			continue
		}
		i++
	}
	if len(parts) == 0 {
		return rubyPercentDQString(content)
	}
	if litStart < len(content) {
		parts = append(parts, rubyPercentDQString(content[litStart:]))
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "(" + strings.Join(parts, " + ") + ")"
}

type rubyStringSegment struct {
	expr bool
	text string
}

func rubyCharLiteralEnd(src string, i int) int {
	if i+1 >= len(src) || src[i] != '?' {
		return 0
	}
	next := src[i+1]
	if next == ' ' || next == '\t' || next == '\r' || next == '\n' {
		return 0
	}
	if i > 0 {
		prev := src[i-1]
		if isRubyIdentChar(prev) || prev == ')' || prev == ']' || prev == '"' || prev == '\'' || prev == '`' {
			return 0
		}
	}
	if next == '\\' {
		if i+2 < len(src) {
			return i + 3
		}
		return 0
	}
	return i + 2
}

func isRubyDollarQuoted(src string, i int) bool {
	if i+1 >= len(src) || src[i] != '$' {
		return false
	}
	switch src[i+1] {
	case '\'', '"', '`':
		return true
	}
	return false
}

func rewriteComplexInterpolatedStrings(src string) string {
	if !strings.Contains(src, `#{`) {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	var lastSig byte
	var lastWord string
	prevIdent := false
	for i := 0; i < len(src); {
		if isRubyDollarQuoted(src, i) {
			out.WriteString(src[i : i+2])
			i += 2
			lastSig = '$'
			lastWord = ""
			prevIdent = false
			continue
		}
		ch := src[i]
		if end := rubyCharLiteralEnd(src, i); end > 0 {
			out.WriteString(src[i:end])
			i = end
			lastSig = '"'
			lastWord = ""
			prevIdent = false
			continue
		}
		if ch == ':' && i+1 < len(src) && src[i+1] == '`' {
			out.WriteString(":`")
			i += 2
			lastSig = '`'
			lastWord = ""
			prevIdent = false
			continue
		}
		if ch == '#' {
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+end])
			i += end
			lastWord = ""
			prevIdent = false
			continue
		}
		if ch == '/' && i+1 < len(src) && !(i > 0 && src[i-1] == ':') && rubyRegexLikelyStart(lastSig, lastWord) {
			if end := scanRubyRegexLiteral(src, i); end > i+1 {
				out.WriteString(src[i:end])
				i = end
				lastSig = '"'
				lastWord = ""
				prevIdent = false
				continue
			}
		}
		if ch == '%' {
			if end, _, ok := convertRubyPercentLiteralAt(src, i); ok {
				out.WriteString(src[i:end])
				i = end
				lastSig = ']'
				lastWord = ""
				prevIdent = false
				continue
			}
		}
		if ch == '\'' || ch == '`' {
			end := scanRubyQuotedRaw(src, i, ch)
			out.WriteString(src[i:end])
			i = end
			lastSig = ch
			lastWord = ""
			prevIdent = false
			continue
		}
		if ch == '"' {
			if i > 0 && src[i-1] == ':' && (i < 2 || src[i-2] != ':') {
				end := scanRubyQuotedRaw(src, i, ch)
				out.WriteString(src[i:end])
				i = end
				lastSig = ch
				lastWord = ""
				prevIdent = false
				continue
			}
			end, segments, ok := scanRubyDoubleString(src, i)
			if !ok || !hasComplexRubyInterpolation(segments) {
				out.WriteString(src[i:end])
				i = end
				lastSig = ch
				lastWord = ""
				prevIdent = false
				continue
			}
			out.WriteString(buildRubyInterpolationConcat(segments))
			i = end
			lastSig = ')'
			lastWord = ""
			prevIdent = false
			continue
		}
		out.WriteByte(ch)
		if ch == '\n' {
			lastSig = 0
			lastWord = ""
			prevIdent = false
		} else if ch == ' ' || ch == '\t' || ch == '\r' {
			prevIdent = false
		} else if isRubyIdentChar(ch) {
			if !prevIdent {
				lastWord = ""
			}
			lastWord += string(ch)
			lastSig = ch
			prevIdent = true
		} else {
			lastWord = ""
			lastSig = ch
			prevIdent = false
		}
		i++
	}
	return out.String()
}

func fixRubyBlockKeywordPipe(src string) string {
	if !strings.Contains(src, ":|") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		ch := src[i]
		if isRubyDollarQuoted(src, i) {
			out.WriteString(src[i : i+2])
			i += 2
			continue
		}
		if end := rubyCharLiteralEnd(src, i); end > 0 {
			out.WriteString(src[i:end])
			i = end
			continue
		}
		if ch == ':' && i+1 < len(src) && src[i+1] == '`' {
			out.WriteString(":`")
			i += 2
			continue
		}
		if ch == '#' {
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+end])
			i += end
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			end := scanQuotedRubyLiteral(src, i, ch)
			out.WriteString(src[i:end])
			i = end
			continue
		}
		if ch == ':' && i+1 < len(src) && src[i+1] == '|' && i > 0 && isRubyIdentChar(src[i-1]) {
			out.WriteString(": ")
			i++
			continue
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func scanRubyQuotedRaw(src string, start int, quote byte) int {
	for i := start + 1; i < len(src); i++ {
		if src[i] == '\\' && i+1 < len(src) {
			i++
			continue
		}
		if src[i] == quote {
			return i + 1
		}
	}
	return len(src)
}

func scanRubyDoubleString(src string, start int) (int, []rubyStringSegment, bool) {
	var segments []rubyStringSegment
	litStart := start + 1
	for i := start + 1; i < len(src); {
		ch := src[i]
		if ch == '\\' && i+1 < len(src) {
			i += 2
			continue
		}
		if ch == '"' {
			if i > litStart {
				segments = append(segments, rubyStringSegment{text: src[litStart:i]})
			}
			return i + 1, segments, true
		}
		if ch == '#' && i+1 < len(src) && src[i+1] == '{' {
			if i > litStart {
				segments = append(segments, rubyStringSegment{text: src[litStart:i]})
			}
			closeIdx := findRubyInterpolationEnd(src, i+2)
			if closeIdx < 0 {
				return len(src), nil, false
			}
			segments = append(segments, rubyStringSegment{expr: true, text: src[i+2 : closeIdx]})
			i = closeIdx + 1
			litStart = i
			continue
		}
		i++
	}
	return len(src), nil, false
}

func findRubyInterpolationEnd(src string, start int) int {
	depth := 1
	for i := start; i < len(src); {
		if isRubyDollarQuoted(src, i) {
			i += 2
			continue
		}
		ch := src[i]
		if ch == '/' && i+1 < len(src) && src[i+1] != '/' && src[i+1] != '=' && rubySlashCouldStartRegex(src, i) {
			if end, ok := scanRubySlashLiteralRaw(src, i); ok {
				i = end
				continue
			}
		}
		switch ch {
		case '\'', '"', '`':
			i = scanRubyInterpolatedQuoted(src, i, ch)
			continue
		case '#':
			if i+1 < len(src) && src[i+1] != '{' {
				if j := strings.IndexByte(src[i:], '\n'); j >= 0 {
					i += j
					continue
				}
				return -1
			}
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
		i++
	}
	return -1
}

func rubySlashCouldStartRegex(src string, i int) bool {
	j := i - 1
	for j >= 0 && (src[j] == ' ' || src[j] == '\t') {
		j--
	}
	if j < 0 {
		return true
	}
	ch := src[j]
	if ch == '_' || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == ')' || ch == ']' || ch == '}' || ch == '@' || ch == '$' {
		return false
	}
	return true
}

func scanRubySlashLiteralRaw(src string, start int) (int, bool) {
	inClass := false
	for i := start + 1; i < len(src) && src[i] != '\n'; {
		ch := src[i]
		if ch == '\\' && i+1 < len(src) {
			i += 2
			continue
		}
		if ch == '[' {
			inClass = true
		} else if ch == ']' {
			inClass = false
		} else if ch == '/' && !inClass {
			i++
			for i < len(src) && ((src[i] >= 'a' && src[i] <= 'z') || (src[i] >= 'A' && src[i] <= 'Z')) {
				i++
			}
			return i, true
		}
		i++
	}
	return start, false
}

func scanRubyInterpolatedQuoted(src string, start int, quote byte) int {
	for i := start + 1; i < len(src); {
		ch := src[i]
		if ch == '\\' && i+1 < len(src) {
			i += 2
			continue
		}
		if ch == quote {
			return i + 1
		}
		if quote == '"' && ch == '#' && i+1 < len(src) && src[i+1] == '{' {
			end := findRubyInterpolationEnd(src, i+2)
			if end < 0 {
				return len(src)
			}
			i = end + 1
			continue
		}
		i++
	}
	return len(src)
}

func isSimpleRubyInterpolation(expr string) bool {
	if expr == "" || strings.ContainsAny(expr, "\n\r\t\"'`[]{}.:,?&|") {
		return false
	}
	for _, kw := range []string{"do", "end", "if", "unless", "case", "when", "while", "until", "def", "class", "module", "return", "yield", "begin", "rescue", "ensure", "then", "else", "elsif", "and", "or", "not", "in"} {
		if strings.Contains(" "+expr+" ", " "+kw+" ") {
			return false
		}
	}
	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == ' ' || ch == '+' || ch == '-' || ch == '*' || ch == '/' || ch == '<' || ch == '>' || ch == '=' || ch == '!' || ch == '(' || ch == ')' || ch == '%' || ch == '\t' {
			continue
		}
		return false
	}
	return true
}

func hasComplexRubyInterpolation(segments []rubyStringSegment) bool {
	for _, seg := range segments {
		if seg.expr && !isSimpleRubyInterpolation(seg.text) {
			return true
		}
	}
	return false
}

func buildRubyInterpolationConcat(segments []rubyStringSegment) string {
	var parts []string
	for _, seg := range segments {
		if seg.expr {
			inner := rewriteComplexInterpolatedStrings(seg.text)
			inner = convertRubyPercentLiterals(inner)
			parts = append(parts, "("+inner+").to_s")
		} else if seg.text != "" {
			parts = append(parts, `"`+seg.text+`"`)
		}
	}
	if len(parts) == 0 {
		return `""`
	}
	return "(" + strings.Join(parts, " + ") + ")"
}

func quoteRubySetterSymbols(src string) string {
	if !strings.Contains(src, ":") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		if isRubyDollarQuoted(src, i) {
			out.WriteString(src[i : i+2])
			i += 2
			continue
		}
		ch := src[i]
		if end := rubyCharLiteralEnd(src, i); end > 0 {
			out.WriteString(src[i:end])
			i = end
			continue
		}
		if ch == '#' {
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+end])
			i += end
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			end := scanQuotedRubyLiteral(src, i, ch)
			out.WriteString(src[i:end])
			i = end
			continue
		}
		if ch == ':' && (i == 0 || src[i-1] != ':') && i+1 < len(src) && (isRubyIdentStart(src[i+1]) || (src[i+1] >= 'a' && src[i+1] <= 'z') || src[i+1] == '_') {
			j := i + 1
			for j < len(src) && isRubyIdentChar(src[j]) {
				j++
			}
			if j < len(src) && src[j] == '=' && (j+1 >= len(src) || (src[j+1] != '>' && src[j+1] != '=')) {
				out.WriteString(`:"`)
				out.WriteString(src[i+1 : j])
				out.WriteString(`="`)
				i = j + 1
				continue
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func quoteUnicodeRubySymbols(src string) string {
	if !strings.ContainsFunc(src, func(r rune) bool { return r > 0x7f }) {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		ch := src[i]
		if isRubyDollarQuoted(src, i) {
			out.WriteString(src[i : i+2])
			i += 2
			continue
		}
		if end := rubyCharLiteralEnd(src, i); end > 0 {
			out.WriteString(src[i:end])
			i = end
			continue
		}
		if ch == '#' {
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+end])
			i += end
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			end := scanQuotedRubyLiteral(src, i, ch)
			out.WriteString(src[i:end])
			i = end
			continue
		}
		if ch == ':' && (i == 0 || (src[i-1] != ':' && !isRubyIdentChar(src[i-1]) && src[i-1] != ')' && src[i-1] != ']' && src[i-1] != '}')) && i+1 < len(src) && src[i+1] >= 0x80 {
			j := i + 1
			for j < len(src) && src[j] >= 0x80 {
				j++
			}
			out.WriteString(`:"`)
			out.WriteString(src[i+1 : j])
			out.WriteString(`"`)
			i = j
			continue
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}
