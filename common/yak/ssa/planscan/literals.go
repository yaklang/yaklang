package planscan

// StringLiterals extracts the raw contents of double-quoted string literals
// from an already comment-masked source buffer. Escaped characters remain as
// written; callers can apply language-specific unquoting. Triple-quoted strings
// are skipped as one literal. This helper scans only short ranges used for
// literal operands such as template names and Java Class.forName targets.
func StringLiterals(masked []byte) []string {
	var out []string
	for i := 0; i < len(masked); {
		if masked[i] != '"' {
			i++
			continue
		}
		if i+2 < len(masked) && masked[i+1] == '"' && masked[i+2] == '"' {
			i += 3
			for i+2 < len(masked) {
				if masked[i] == '"' && masked[i+1] == '"' && masked[i+2] == '"' {
					i += 3
					break
				}
				i++
			}
			continue
		}
		start := i + 1
		i++
		for i < len(masked) {
			if masked[i] == '\\' {
				i += 2
				continue
			}
			if masked[i] == '"' {
				out = append(out, string(masked[start:i]))
				i++
				break
			}
			if masked[i] == '\n' {
				break
			}
			i++
		}
	}
	return out
}

// FirstStringLiteral returns the first double-quoted literal content in s.
func FirstStringLiteral(s string) string {
	lits := StringLiterals([]byte(s))
	if len(lits) == 0 {
		return ""
	}
	return lits[0]
}
