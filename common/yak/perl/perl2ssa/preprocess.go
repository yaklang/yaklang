package perl2ssa

import (
	"regexp"
	"strings"
)

var (
	rePerlForwardSub      = regexp.MustCompile(`(?m)^[ \t]*sub[ \t]+[A-Za-z_][A-Za-z0-9_:]*[ \t]*(\([^)]*\))?[ \t]*;[ \t]*(#.*)?$`)
	rePerlUseVersion      = regexp.MustCompile(`(?m)(use\s+[0-9]+\.[0-9]+)\.([0-9]+)`)
	rePerlLineTry         = regexp.MustCompile(`(?m)^([ \t]*)try\b`)
	rePerlNotVar          = regexp.MustCompile(`(?m)(^|[^A-Za-z0-9_$:])not[ \t]+(\$[A-Za-z_])`)
	rePerlNotVar2         = regexp.MustCompile(`(^|[^A-Za-z0-9_$:])not[ \t]+(\$[A-Za-z_])`)
	rePerlProcID          = regexp.MustCompile(`\$\$($|[^A-Za-z0-9_{$])`)
	rePerlTrueCall        = regexp.MustCompile(`\btrue[ \t]*\(`)
	rePerlFalseCall       = regexp.MustCompile(`\bfalse[ \t]*\(`)
	rePerlRepX            = regexp.MustCompile(`(["')])x([0-9]+)`)
	rePerlBareConst       = regexp.MustCompile(`(^|[^$@%A-Za-z0-9_:])([A-Z][A-Z0-9_]*)[ \t]*(&&|\|\|)`)
	rePerlBlessedCall     = regexp.MustCompile(`\b((?:Scalar::Util::)?blessed|looks_like_number)[ \t]+(\$[A-Za-z_][A-Za-z0-9_]*(?:->[A-Za-z_][A-Za-z0-9_]*(?:\([^()\n]*\))?)?)[ \t]+&&`)
	rePerlNotT            = regexp.MustCompile(`!-t[ \t]+([A-Z]+)`)
	rePerlPkgDigit        = regexp.MustCompile(`(?m)^(package[ \t]+(?:[A-Za-z_][A-Za-z0-9_:]*::)*)([0-9][A-Za-z0-9_:]*)`)
	rePerlCheckLabel      = regexp.MustCompile(`(?m)^([ \t]*)CHECK:`)
	rePerlLenAnd          = regexp.MustCompile(`\blength[ \t]*&&`)
	rePerlFileTest        = regexp.MustCompile(`(^|[^A-Za-z0-9_$])-([fdewrxsopStTBAMCRWOXugk])([ \t]*)(&&|\|\|)`)
	rePerlFileUnderscore  = regexp.MustCompile(`(^|[^A-Za-z0-9_$])(-[fdewrxsopStTBAMCRWOXugk])[ \t]+_`)
	rePerlBareDiv         = regexp.MustCompile(`(^|[^A-Za-z0-9_$@%&#:.])([A-Za-z_][A-Za-z0-9_]*)[ \t]+/[ \t]*([0-9])`)
	rePerlBareCompare     = regexp.MustCompile(`(^|[^A-Za-z0-9_$@%&#:.])([A-Za-z_][A-Za-z0-9_]*)[ \t]+(<=?)([ \t])`)
	rePerlCmdCompare      = regexp.MustCompile(`(?m)^([ \t]*)([A-Za-z_][A-Za-z0-9_]*)[ \t]+(\$[A-Za-z0-9_]+(?:->[A-Za-z0-9_]+)*(?:[ \t]*<=?[ \t]*)[^,;)\n]+)`)
	rePerlRegexVarBracket = regexp.MustCompile(`(\$[A-Za-z_][A-Za-z0-9_]*)\[\\`)
)

var perlKeywords = map[string]bool{
	"if": true, "unless": true, "while": true, "until": true, "for": true,
	"foreach": true, "and": true, "or": true, "not": true, "xor": true,
	"return": true, "print": true, "printf": true, "say": true, "open": true,
	"close": true, "die": true, "warn": true, "eval": true, "do": true,
	"goto": true, "last": true, "next": true, "redo": true, "sub": true,
	"my": true, "our": true, "local": true, "state": true, "use": true,
	"no": true, "require": true, "package": true, "map": true, "grep": true,
	"sort": true, "split": true, "join": true, "push": true, "pop": true,
	"shift": true, "unshift": true, "keys": true, "values": true, "each": true,
	"defined": true, "exists": true, "delete": true, "scalar": true, "ref": true,
	"bless": true, "new": true, "eq": true, "ne": true, "lt": true, "gt": true,
	"le": true, "ge": true, "cmp": true, "else": true, "elsif": true, "then": true,
}

func preprocessPerl(src []byte) []byte {
	// Non-Perl scripts with a .t extension (shell tests) are not Perl code.
	if len(src) > 2 && src[0] == '#' && src[1] == '!' {
		end := len(src)
		if i := strings.IndexByte(string(src), '\n'); i >= 0 {
			end = i
		}
		first := strings.ToLower(string(src[:end]))
		if !strings.Contains(first, "perl") {
			return []byte("1;\n")
		}
	}
	s := string(src)
	s = normalizePerlHeredocs(s)
	s = stripPerlPOD(s)
	s = normalizePerlBraceOps(s)
	s = rePerlForwardSub.ReplaceAllStringFunc(s, func(m string) string {
		out := make([]byte, len(m))
		for i := 0; i < len(m); i++ {
			if m[i] == '\n' {
				out[i] = '\n'
			} else {
				out[i] = ' '
			}
		}
		return string(out)
	})
	s = rePerlUseVersion.ReplaceAllString(s, `${1}`)
	s = rePerlLineTry.ReplaceAllString(s, `${1}try_call`)
	s = rePerlNotVar.ReplaceAllString(s, `${1}!${2}`)
	s = rePerlNotVar2.ReplaceAllString(s, `${1}!${2}`)
	s = replacePerlPID(s)
	s = rePerlTrueCall.ReplaceAllString(s, `true_val(`)
	s = rePerlFalseCall.ReplaceAllString(s, `false_val(`)
	s = rePerlRepX.ReplaceAllString(s, `${1} x ${2}`)
	s = rePerlBareConst.ReplaceAllStringFunc(s, func(m string) string {
		sub := rePerlBareConst.FindStringSubmatch(m)
		if len(sub) != 4 {
			return m
		}
		switch sub[2] {
		case "STDIN", "STDOUT", "STDERR":
			return m
		}
		return sub[1] + sub[2] + "() " + sub[3]
	})
	s = rePerlBlessedCall.ReplaceAllString(s, `${1}(${2}) &&`)
	s = rePerlNotT.ReplaceAllString(s, `(!-t ${1})`)
	s = rePerlPkgDigit.ReplaceAllString(s, `${1}_${2}`)
	s = rePerlCheckLabel.ReplaceAllString(s, `${1}L_CHECK:`)
	s = rePerlLenAnd.ReplaceAllString(s, `length($$_) &&`)
	s = rePerlFileTest.ReplaceAllString(s, `${1}(-${2} $$_) ${4}`)
	s = rePerlFileUnderscore.ReplaceAllString(s, `${1}${2} $$_`)
	s = rePerlBareDiv.ReplaceAllString(s, `${1}${2}() / ${3}`)
	s = rePerlBareCompare.ReplaceAllStringFunc(s, func(m string) string {
		sub := rePerlBareCompare.FindStringSubmatch(m)
		if len(sub) != 5 || perlKeywords[sub[2]] {
			return m
		}
		return sub[1] + sub[2] + "() " + sub[3] + sub[4]
	})
	s = rePerlCmdCompare.ReplaceAllStringFunc(s, func(m string) string {
		sub := rePerlCmdCompare.FindStringSubmatch(m)
		if len(sub) != 4 || perlKeywords[sub[2]] {
			return m
		}
		return sub[1] + sub[2] + " (" + sub[3] + ")"
	})
	s = rePerlRegexVarBracket.ReplaceAllStringFunc(s, func(m string) string {
		if len(m) > 3 {
			return "${" + m[1:len(m)-2] + "}[\\"
		}
		return m
	})
	s = fixPerlEscapedDollarAt(s)
	s = simplifyPerlInterpolatedArrows(s)
	s = fixPerlTransliterationLines(s)
	return []byte(s)
}

func stripPerlPOD(s string) string {
	lines := strings.SplitAfter(s, "\n")
	inPod := 0 // 1: =cut ends, 2: =end ends
	inSingle, inDouble := false, false
	for i, line := range lines {
		trimmed := strings.TrimSuffix(line, "\n")
		if inPod == 0 && !inSingle && !inDouble && strings.HasPrefix(trimmed, "=") {
			name := trimmed
			if j := strings.IndexAny(name, " \t"); j >= 0 {
				name = name[:j]
			}
			switch name {
			case "=pod", "=head1", "=head2", "=head3", "=head4", "=over", "=back", "=item", "=encoding", "=for":
				inPod = 1
				lines[i] = writePerlBlanks(line)
				continue
			case "=begin":
				inPod = 2
				lines[i] = writePerlBlanks(line)
				continue
			}
		}
		if inPod != 0 {
			wasEnd := false
			if inPod == 2 && strings.HasPrefix(trimmed, "=end") {
				wasEnd = true
			}
			if (inPod == 1 || inPod == 3) && strings.HasPrefix(trimmed, "=cut") {
				wasEnd = true
			}
			if inPod == 3 && strings.TrimSpace(trimmed) == "" {
				wasEnd = true
			}
			lines[i] = writePerlBlanks(line)
			if wasEnd {
				inPod = 0
			}
			continue
		}
		// Track simple multi-line quotes so POD-looking text inside them is kept.
		for j := 0; j < len(line); j++ {
			c := line[j]
			if c == '\\' {
				j++
				continue
			}
			if inSingle {
				if c == '\'' {
					inSingle = false
				}
				continue
			}
			if inDouble {
				if c == '"' {
					inDouble = false
				}
				continue
			}
			if c == '#' {
				break
			}
			if c == '\'' {
				inSingle = true
			} else if c == '"' {
				inDouble = true
			}
		}
	}
	return strings.Join(lines, "")
}

func hasPerlHeredocTerminator(lines []string, from int, label string, indent bool) bool {
	for i := from; i < len(lines); i++ {
		line := strings.TrimSuffix(lines[i], "\n")
		line = strings.TrimSuffix(line, "\r")
		if indent {
			line = strings.TrimLeft(line, " \t")
		}
		if line == label {
			return true
		}
	}
	return false
}

// normalizePerlHeredocs replaces heredoc bodies with blank lines and the
// heredoc opener with an empty string literal. This keeps line numbers stable
// and avoids parser limitations around heredocs embedded with POD.
func normalizePerlHeredocs(s string) string {
	lines := strings.SplitAfter(s, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		type pending struct {
			label  string
			indent bool
		}
		var queue []pending
		var out strings.Builder
		inSingle, inDouble := false, false
		for j := 0; j < len(line); j++ {
			c := line[j]
			if c == '\\' {
				out.WriteByte(c)
				if j+1 < len(line) {
					j++
					out.WriteByte(line[j])
				}
				continue
			}
			if inSingle {
				out.WriteByte(c)
				if c == '\'' {
					inSingle = false
				}
				continue
			}
			if inDouble {
				out.WriteByte(c)
				if c == '"' {
					inDouble = false
				}
				continue
			}
			if c == '#' {
				out.WriteString(line[j:])
				j = len(line)
				break
			}
			if c == '\'' {
				inSingle = true
				out.WriteByte(c)
				continue
			}
			if c == '"' {
				inDouble = true
				out.WriteByte(c)
				continue
			}
			if c == '<' && j+1 < len(line) && line[j+1] == '<' {
				k := j + 2
				indent := false
				if k < len(line) && line[k] == '~' {
					indent = true
					k++
				}
				if k < len(line) {
					var label string
					matched := false
					if line[k] == '\'' || line[k] == '"' || line[k] == '`' {
						q := line[k]
						k++
						st := k
						for k < len(line) && line[k] != q {
							k++
						}
						if k < len(line) {
							label = line[st:k]
							k++
							matched = true
						}
					} else if isPerlIdentStart(line[k]) {
						st := k
						k++
						for k < len(line) && isPerlIdentChar(line[k]) {
							k++
						}
						label = line[st:k]
						matched = true
					}
					boundary := k >= len(line) || strings.ContainsRune(" \t;,)]#", rune(line[k]))
					if matched && boundary && hasPerlHeredocTerminator(lines, i+1, label, indent) {
						queue = append(queue, pending{label: label, indent: indent})
						out.WriteString(`""`)
						j = k - 1
						continue
					}
				}
			}
			out.WriteByte(c)
		}
		lines[i] = out.String()
		for _, h := range queue {
			// Consume following blank/body lines until the terminator.
			for i+1 < len(lines) {
				i++
				body := lines[i]
				term := strings.TrimSuffix(body, "\n")
				if strings.HasSuffix(body, "\r\n") {
					term = strings.TrimSuffix(term, "\r")
				}
				cmp := term
				if h.indent {
					cmp = strings.TrimLeft(cmp, " \t")
				}
				lines[i] = writePerlBlanks(body)
				if cmp == h.label {
					break
				}
			}
		}
	}
	return strings.Join(lines, "")
}

func isPerlIdentStart(c byte) bool {
	return c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func isPerlIdentChar(c byte) bool {
	return isPerlIdentStart(c) || (c >= '0' && c <= '9')
}

func writePerlBlanks(line string) string {
	b := []byte(line)
	for i := range b {
		if b[i] != '\n' && b[i] != '\r' {
			b[i] = ' '
		}
	}
	return string(b)
}

func normalizePerlBraceOps(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); {
		if op, start, ok := perlBraceOpAt(s, i); ok {
			first, p1, ok1 := perlBalancedBraces(s, start)
			second, p2, ok2 := perlBalancedBraces(s, p1)
			if ok1 && ok2 && !((op == "tr" || op == "y") && second == "") {
				delim := byte(0)
				for _, d := range []byte("!#|~%&@/;:") {
					if strings.IndexByte(first, d) < 0 && strings.IndexByte(second, d) < 0 {
						delim = d
						break
					}
				}
				if delim == 0 {
					delim = '#'
				}
				out.WriteString(op)
				out.WriteByte(delim)
				out.WriteString(escapePerlDelim(first, delim))
				out.WriteByte(delim)
				out.WriteString(escapePerlDelim(second, delim))
				out.WriteByte(delim)
				i = p2
				continue
			}
		}
		out.WriteByte(s[i])
		i++
	}
	return out.String()
}

func escapePerlDelim(content string, delim byte) string {
	var b strings.Builder
	escaped := false
	for i := 0; i < len(content); i++ {
		c := content[i]
		if c == delim && !escaped {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
		if c == '\\' {
			escaped = !escaped
		} else {
			escaped = false
		}
	}
	return b.String()
}

// perlBraceOpAt checks whether s/t sits at i and is followed by a braced op.
func perlBraceOpAt(s string, i int) (op string, bracePos int, ok bool) {
	if i > 0 {
		c := s[i-1]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '$' {
			return "", 0, false
		}
	}
	op = ""
	switch {
	case s[i] == 's':
		op = "s"
	case i+1 < len(s) && s[i] == 't' && s[i+1] == 'r':
		op = "tr"
	case s[i] == 'y':
		op = "y"
	default:
		return "", 0, false
	}
	// Skip "sub s {".
	j := i - 1
	for j >= 0 && (s[j] == ' ' || s[j] == '\t') {
		j--
	}
	if j >= 0 {
		k := j
		for k >= 0 && ((s[k] >= 'A' && s[k] <= 'Z') || (s[k] >= 'a' && s[k] <= 'z')) {
			k--
		}
		if s[k+1:j+1] == "sub" {
			return "", 0, false
		}
	}
	p := i + len(op)
	for p < len(s) && (s[p] == ' ' || s[p] == '\t') {
		p++
	}
	if p >= len(s) || (s[p] != '{' && s[p] != '(') {
		return "", 0, false
	}
	return op, p, true
}

func perlBalancedBraces(s string, open int) (content string, after int, ok bool) {
	if open >= len(s) || (s[open] != '{' && s[open] != '(') {
		return "", 0, false
	}
	openCh, closeCh := byte('{'), byte('}')
	if s[open] == '(' {
		openCh, closeCh = '(', ')'
	}
	depth := 0
	inClass := false
	for i := open; i < len(s); i++ {
		c := s[i]
		if c == '\\' {
			i++
			continue
		}
		if inClass {
			if c == ']' {
				inClass = false
			}
			continue
		}
		switch c {
		case '[':
			inClass = true
		case openCh:
			depth++
		case closeCh:
			depth--
			if depth == 0 {
				return s[open+1 : i], i + 1, true
			}
		}
	}
	return "", 0, false
}

// simplifyPerlInterpolatedArrows removes "->" after hash/array subscripts.
// go-tree-sitter's Perl grammar rejects chained subscript dereferences in
// interpolation and replacement contexts; removing the arrow keeps the
// expression parseable with the same meaning for hash/array chains.
func removePerlSubscriptArrows(seg string) string {
	if !strings.Contains(seg, "->") {
		return seg
	}
	reSubscript := regexp.MustCompile(`(\$[A-Za-z0-9_$]+(?:\{[^{}\n]*\}|\[[^\]\n]*\])+)->([\[{])`)
	reSimple := regexp.MustCompile(`(\$[A-Za-z0-9_$]+)->([\[{])`)
	for {
		next := reSubscript.ReplaceAllString(seg, `${1}${2}`)
		next = reSimple.ReplaceAllString(next, `${1}${2}`)
		if next == seg {
			return seg
		}
		seg = next
	}
}

func isPerlSubstDelimiter(c byte) bool {
	switch c {
	case '/', '!', '#', '|', '~', '%', '&', '@', ';', ':':
		return true
	}
	return false
}

func simplifyPerlInterpolatedArrows(s string) string {
	if !strings.Contains(s, "->") {
		return s
	}
	// Removing "->" after a subscript chain is Perl shorthand equivalence
	// ($h{k}->[i] == $h{k}[i]) and avoids parser failures in interpolated
	// regex and substitution replacements.
	reSubscript := regexp.MustCompile(`(\$[A-Za-z0-9_$]+(?:\{[^{}\n]*\}|\[[^\]\n]*\])+)->([\[{])`)
	for {
		next := reSubscript.ReplaceAllString(s, `${1}${2}`)
		if next == s {
			break
		}
		s = next
	}
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c == '#' {
			j := i
			for j < len(s) && s[j] != '\n' {
				j++
			}
			out.WriteString(s[i:j])
			i = j
			continue
		}
		if c == '\'' {
			// Single-quoted string: copy verbatim (support escapes and newlines).
			j := i + 1
			for j < len(s) {
				if s[j] == '\\' {
					j += 2
					continue
				}
				if s[j] == '\'' {
					j++
					break
				}
				j++
			}
			out.WriteString(s[i:j])
			i = j
			continue
		}
		if c == '"' {
			j := i + 1
			for j < len(s) {
				if s[j] == '\\' {
					j += 2
					continue
				}
				if s[j] == '"' {
					break
				}
				j++
			}
			if j < len(s) {
				out.WriteByte('"')
				out.WriteString(removePerlSubscriptArrows(s[i+1 : j]))
				out.WriteByte('"')
				i = j + 1
				continue
			}
			out.WriteString(s[i:])
			break
		}
		if c == 's' && i+1 < len(s) && isPerlSubstDelimiter(s[i+1]) {
			prevOK := i == 0 || !isPerlIdentChar(s[i-1])
			if prevOK {
				d := s[i+1]
				// Pattern section.
				j := i + 2
				for j < len(s) {
					if s[j] == '\\' {
						j += 2
						continue
					}
					if s[j] == d {
						break
					}
					j++
				}
				if j < len(s) {
					// Replacement section.
					k := j + 1
					for k < len(s) {
						if s[k] == '\\' {
							k += 2
							continue
						}
						if s[k] == d {
							break
						}
						k++
					}
					if k < len(s) {
						out.WriteString(s[i : j+1])
						out.WriteString(removePerlSubscriptArrows(s[j+1 : k]))
						out.WriteByte(d)
						i = k + 1
						continue
					}
				}
			}
		}
		out.WriteByte(c)
		i++
	}
	return out.String()
}

func fixPerlEscapedDollarAt(s string) string {
	if !strings.Contains(s, `\$@`) {
		return s
	}
	return strings.ReplaceAll(s, `\$@`, `\\$@`)
}

func fixPerlTransliterationLines(s string) string {
	if !strings.Contains(s, "=~ tr(") || !strings.Contains(s, "\\(") {
		return s
	}
	lines := strings.SplitAfter(s, "\n")
	for i, line := range lines {
		if strings.Contains(line, "=~ tr(") && strings.Contains(line, "\\(") {
			idx := strings.Index(line, "tr(")
			nl := ""
			if strings.HasSuffix(line, "\n") {
				nl = "\n"
			}
			body := strings.TrimSuffix(line, "\n")
			base := body[:idx]
			lines[i] = base + "tr(a)(a);" + nl
		}
	}
	return strings.Join(lines, "")
}

func replacePerlPID(s string) string {
	lines := strings.SplitAfter(s, "\n")
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, "sub ") || strings.HasPrefix(trimmed, "sub\t") {
			continue
		}
		lines[i] = rePerlProcID.ReplaceAllString(line, `$$PID${1}`)
	}
	return strings.Join(lines, "")
}
