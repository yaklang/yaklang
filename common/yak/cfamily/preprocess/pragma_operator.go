package preprocess

// StripPragmaOperator removes C99/C++11 `_Pragma("...")` operator invocations
// from preprocessed source. The operator affects diagnostics only and has no
// runtime meaning for the AST frontends. Replacement keeps every byte offset
// and line break intact so source maps remain valid.
func StripPragmaOperator(src string) string {
	if !containsASCII(src, "_Pragma") {
		return src
	}
	out := []byte(src)
	for i := 0; i < len(out); {
		switch out[i] {
		case '"', '\'':
			i = skipQuotedByte(out, i, out[i])
			continue
		case '/':
			if i+1 < len(out) && out[i+1] == '/' {
				i += 2
				for i < len(out) && out[i] != '\n' {
					i++
				}
				continue
			}
			if i+1 < len(out) && out[i+1] == '*' {
				i += 2
				for i+1 < len(out) && !(out[i] == '*' && out[i+1] == '/') {
					i++
				}
				if i+1 < len(out) {
					i += 2
				}
				continue
			}
		}
		if hasWordAt(out, i, "_Pragma") {
			j := i + len("_Pragma")
			for j < len(out) && isPragmaSpace(out[j]) {
				j++
			}
			if j < len(out) && out[j] == '(' {
				if end, ok := matchPragmaParens(out, j); ok {
					for k := i; k < end; k++ {
						if out[k] != '\n' && out[k] != '\r' {
							out[k] = ' '
						}
					}
					i = end
					continue
				}
			}
		}
		i++
	}
	return string(out)
}

func containsASCII(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func hasWordAt(b []byte, i int, word string) bool {
	if i+len(word) > len(b) || string(b[i:i+len(word)]) != word {
		return false
	}
	if i > 0 && isIdentByte(b[i-1]) {
		return false
	}
	if i+len(word) < len(b) && isIdentByte(b[i+len(word)]) {
		return false
	}
	return true
}

func isIdentByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func isPragmaSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n' || b == '\v' || b == '\f'
}

func skipQuotedByte(b []byte, i int, quote byte) int {
	i++
	for i < len(b) {
		if b[i] == '\\' && i+1 < len(b) {
			i += 2
			continue
		}
		if b[i] == quote {
			return i + 1
		}
		i++
	}
	return i
}

func matchPragmaParens(b []byte, open int) (int, bool) {
	depth := 0
	for i := open; i < len(b); {
		switch b[i] {
		case '"', '\'':
			i = skipQuotedByte(b, i, b[i])
			continue
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1, true
			}
		}
		i++
	}
	return 0, false
}
