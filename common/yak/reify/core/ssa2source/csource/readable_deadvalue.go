package csource

import "strings"

// collectReadableDeadValueEdits removes pure expression statements whose
// value is discarded. These come from lowered selects, unused loads and
// vector temporaries; keeping them costs both warnings and casts.
func collectReadableDeadValueEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC {
		return nil
	}
	masked := cleanupCodeMasked(text, e)
	if len(masked) != len(text) {
		return nil
	}
	var edits []textEdit
	chunkStart := 0
	parenDepth := 0
	bracketDepth := 0
	for i := 0; i < len(masked); i++ {
		switch masked[i] {
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case '[':
			bracketDepth++
		case ']':
			if bracketDepth > 0 {
				bracketDepth--
			}
		case '{', '}':
			if parenDepth == 0 && bracketDepth == 0 {
				chunkStart = i + 1
			}
		case ';':
			if parenDepth != 0 || bracketDepth != 0 {
				continue
			}
			start, control := readableDeadValueExprStart(masked, chunkStart, i)
			if start >= 0 {
				expr := strings.TrimSpace(masked[start:i])
				if readablePureDiscardedExpr(expr) {
					if control {
						edits = append(edits, textEdit{start: start, end: i + 1, text: "{ ; }"})
					} else {
						ls, le, whole := readableDeadValueLineSpan(masked, start, i+1)
						if whole {
							edits = append(edits, textEdit{start: ls, end: le, text: ""})
						} else {
							edits = append(edits, textEdit{start: start, end: i + 1, text: ""})
						}
					}
				}
			}
			chunkStart = i + 1
		}
	}
	return edits
}

// readableDeadValueExprStart skips control headers and labels before the
// expression that ends at end; it returns the expression start or -1.
func readableDeadValueExprStart(masked string, start, end int) (int, bool) {
	control := false
	i := start
	for i < end {
		for i < end && isWrapSpace(masked[i]) {
			i++
		}
		if i >= end {
			return -1, false
		}
		if masked[i] == ';' || masked[i] == '}' {
			return -1, false
		}
		// Skip labels and case/default prefixes.
		word := ""
		if isIdentByte(masked[i]) {
			j := i
			for j < end && isIdentByte(masked[j]) {
				j++
			}
			word = masked[i:j]
			k := j
			for k < end && isWrapSpace(masked[k]) {
				k++
			}
			if word == "else" || word == "do" {
				control = true
				i = j
				continue
			}
			if (word == "if" || word == "while" || word == "for" || word == "switch") && k < end && masked[k] == '(' {
				close := matchingParenMasked(masked, k)
				if close <= k || close >= end {
					return -1, false
				}
				control = true
				i = close + 1
				continue
			}
			if word == "case" || word == "default" {
				colon := strings.IndexByte(masked[j:end], ':')
				if colon < 0 {
					return -1, false
				}
				i = j + colon + 1
				continue
			}
			// A label before the expression.
			if k < end && masked[k] == ':' {
				i = k + 1
				continue
			}
			// Declarations and control statements are not pure values.
			if word == "return" || word == "goto" || word == "break" || word == "continue" ||
				word == "typedef" || word == "extern" || word == "static" || word == "const" ||
				word == "volatile" || word == "struct" || word == "union" || word == "enum" ||
				word == "unsigned" || word == "signed" || word == "void" || word == "char" ||
				word == "short" || word == "int" || word == "long" || word == "float" ||
				word == "double" || word == "size_t" || word == "uintptr_t" ||
				strings.HasSuffix(word, "_t") {
				return -1, false
			}
		}
		return i, control
	}
	return -1, false
}

func readablePureDiscardedExpr(expr string) bool {
	if expr == "" || strings.Contains(expr, "volatile") || strings.Contains(expr, "\"") || strings.Contains(expr, "'") {
		return false
	}
	// Assignment, increment/decrement and comma side effects disqualify it.
	paren, bracket := 0, 0
	ternary := false
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		switch c {
		case '(':
			paren++
		case ')':
			if paren > 0 {
				paren--
			}
		case '[':
			bracket++
		case ']':
			if bracket > 0 {
				bracket--
			}
		case '?':
			if paren == 0 && bracket == 0 {
				ternary = true
			}
		case ',', ';':
			if paren == 0 && bracket == 0 {
				return false
			}
		case '=':
			if paren == 0 && bracket == 0 {
				prev := byte(0)
				if i > 0 {
					prev = expr[i-1]
				}
				next := byte(0)
				if i+1 < len(expr) {
					next = expr[i+1]
				}
				if next == '=' {
					i++
					continue
				}
				if prev != '=' && prev != '!' && prev != '<' && prev != '>' {
					return false
				}
			}
		case '+', '-':
			if paren == 0 && bracket == 0 && i+1 < len(expr) && expr[i+1] == c {
				return false
			}
		}
	}
	memberLoad := strings.HasPrefix(expr, "frame_data.") || strings.HasPrefix(expr, "v") &&
		(strings.Contains(expr, ".") || strings.Contains(expr, "->"))
	if !ternary && !strings.HasPrefix(expr, "(") && !memberLoad {
		return false
	}
	// Reject calls; casts are type names followed by ')' then '(' and do not
	// look like identifier immediately followed by '('.
	for i := 0; i < len(expr); i++ {
		if expr[i] != '(' {
			continue
		}
		// Look at the token immediately before '('.
		j := i - 1
		for j >= 0 && isWrapSpace(expr[j]) {
			j--
		}
		if j < 0 || !isIdentByte(expr[j]) {
			continue
		}
		k := j
		for k >= 0 && isIdentByte(expr[k]) {
			k--
		}
		tok := expr[k+1 : j+1]
		// A cast is also identifier followed by ')' then '('. Here '(' directly
		// follows the identifier, so it is a call unless it is a known keyword.
		if tok == "sizeof" || tok == "_Alignof" || tok == "alignof" || tok == "typeof" ||
			tok == "__typeof__" || tok == "__builtin_offsetof" {
			continue
		}
		return false
	}
	return true
}

// readableDeadValueLineSpan reports a whole source line that only contains
// the removed expression and its trailing semicolon.
func readableDeadValueLineSpan(masked string, start, end int) (int, int, bool) {
	ls := start
	for ls > 0 && masked[ls-1] != '\n' {
		if masked[ls-1] != ' ' && masked[ls-1] != '\t' && masked[ls-1] != '\r' {
			return 0, 0, false
		}
		ls--
	}
	le := end
	for le < len(masked) && masked[le] != '\n' {
		if masked[le] != ' ' && masked[le] != '\t' && masked[le] != '\r' {
			return 0, 0, false
		}
		le++
	}
	if le < len(masked) && masked[le] == '\n' {
		le++
	}
	return ls, le, true
}
