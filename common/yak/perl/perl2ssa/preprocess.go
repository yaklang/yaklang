package perl2ssa

import (
	"regexp"
	"strings"
)

var (
	rePerlForwardSub          = regexp.MustCompile(`(?m)^[ \t]*sub[ \t]+[A-Za-z_][A-Za-z0-9_:]*[ \t]*(\([^)]*\))?[ \t]*;[ \t]*(#.*)?$`)
	rePerlUseVersion          = regexp.MustCompile(`(?m)(use\s+[0-9]+\.[0-9]+)\.([0-9]+)`)
	rePerlLineTry             = regexp.MustCompile(`(?m)^([ \t]*)try\b`)
	rePerlNotVar              = regexp.MustCompile(`(?m)(^|[^A-Za-z0-9_$:])not[ \t]+(\$[A-Za-z_])`)
	rePerlNotVar2             = regexp.MustCompile(`(^|[^A-Za-z0-9_$:])not[ \t]+(\$[A-Za-z_])`)
	rePerlProcID              = regexp.MustCompile(`\$\$($|[^A-Za-z0-9_{$])`)
	rePerlTrueCall            = regexp.MustCompile(`\btrue[ \t]*\(`)
	rePerlFalseCall           = regexp.MustCompile(`\bfalse[ \t]*\(`)
	rePerlRepX                = regexp.MustCompile(`(["')])x([0-9]+)`)
	rePerlBareConst           = regexp.MustCompile(`(^|[^$@%A-Za-z0-9_:])([A-Z][A-Z0-9_]*)[ \t]*(&&|\|\|)`)
	rePerlBlessedCall         = regexp.MustCompile(`\b((?:Scalar::Util::)?blessed|looks_like_number)[ \t]+(\$[A-Za-z_][A-Za-z0-9_]*(?:->[A-Za-z_][A-Za-z0-9_]*(?:\([^()\n]*\))?)?)[ \t]+&&`)
	rePerlNotT                = regexp.MustCompile(`!-t[ \t]+([A-Z]+)`)
	rePerlPkgDigit            = regexp.MustCompile(`(?m)^(package[ \t]+(?:[A-Za-z_][A-Za-z0-9_:]*::)*)([0-9][A-Za-z0-9_:]*)`)
	rePerlCheckLabel          = regexp.MustCompile(`(?m)^([ \t]*)CHECK:`)
	rePerlLenAnd              = regexp.MustCompile(`\blength[ \t]*&&`)
	rePerlFileTest            = regexp.MustCompile(`(^|[^A-Za-z0-9_$])-([fdewrxsopStTBAMCRWOXugk])([ \t]*)(&&|\|\|)`)
	rePerlFileUnderscore      = regexp.MustCompile(`(^|[^A-Za-z0-9_$])(-[fdewrxsopStTBAMCRWOXugk])[ \t]+_`)
	rePerlBareDiv             = regexp.MustCompile(`(^|[^A-Za-z0-9_$@%&#:.])([A-Za-z_][A-Za-z0-9_]*)[ \t]+/[ \t]*([0-9])`)
	rePerlBareCompare         = regexp.MustCompile(`(^|[^A-Za-z0-9_$@%&#:.])([A-Za-z_][A-Za-z0-9_]*)[ \t]+(<=?)([ \t])`)
	rePerlCmdCompare          = regexp.MustCompile(`(?m)^([ \t]*)([A-Za-z_][A-Za-z0-9_]*)[ \t]+(\$[A-Za-z0-9_]+(?:->[A-Za-z0-9_]+)*(?:[ \t]*<=?[ \t]*)[^,;)\n]+)`)
	rePerlRegexVarBracket     = regexp.MustCompile(`(\$[A-Za-z_][A-Za-z0-9_]*)\[\\`)
	rePerlCaretVar            = regexp.MustCompile(`\$\^([A-Za-z])`)
	rePerlCaretBraced         = regexp.MustCompile(`\$\{\^([A-Za-z_][A-Za-z0-9_]*)\}`)
	rePerlVersionVar          = regexp.MustCompile(`\$\]`)
	rePerlBracedVar           = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
	rePerlBuiltinLeadingParen = regexp.MustCompile(`\b(push|unshift|keys|values|delete|exists|defined|ref|scalar|splice)[ \t]*\(([^()\n]*)\)[ \t]*,`)
	rePerlGlobDeref           = regexp.MustCompile(`\*\{[^{}\n]*\}`)
	rePerlAmpCall             = regexp.MustCompile(`(^|[^A-Za-z0-9_$&])&[ \t]*(\$?[A-Za-z_][A-Za-z0-9_]*)[ \t]*\(`)
	rePerlAmpNamedCall        = regexp.MustCompile(`(^|[^A-Za-z0-9_$&])&[ \t]*([A-Za-z_][A-Za-z0-9_]*(?:::[A-Za-z_][A-Za-z0-9_]*)*)[ \t]*\(`)
	rePerlStmtLabel           = regexp.MustCompile(`(?m)^([ \t]*)([A-Za-z_][A-Za-z0-9_]*)[ \t]*:[ \t]*((?:for|foreach|while|until|if|unless|else|elsif|do|\{).*)$`)
	rePerlLoopJump            = regexp.MustCompile(`\b(last|next|redo)[ \t]+([A-Za-z_][A-Za-z0-9_]*)\b`)
	rePerlScalarDeref         = regexp.MustCompile(`\$\$([A-Za-z_{])`)
	codePerlEndMarker         = regexp.MustCompile(`(?m)^__(?:END|DATA)__[ \t]*\r?$`)
)

var perlKeywords = map[string]bool{
	"if": true, "unless": true, "while": true, "until": true, "for": true,
	"foreach": true, "and": true, "or": true, "not": true, "xor": true,
	"given": true, "when": true, "default": true,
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
	"splice": true, "length": true, "chomp": true, "chop": true, "sprintf": true,
	"int": true, "abs": true, "sqrt": true, "uc": true, "lc": true, "undef": true,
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
	s = truncatePerlEndData(s)
	s = stripPerlPOD(s)
	s = normalizePerlLastIndex(s)
	s = normalizePerlRegexLiterals(s)
	s = normalizePerlEvalBlocks(s)
	s = normalizePerlAngleReadline(s)
	s = normalizePerlDefinedOr(s)
	s = replacePerlWordOutsideStrings(s, "xor", "!=")
	s = normalizePerlSigilDerefRef(s)
	s = rePerlCaretBraced.ReplaceAllStringFunc(s, func(m string) string {
		sub := rePerlCaretBraced.FindStringSubmatch(m)
		if len(sub) == 2 {
			return "$__perl_caret_" + sub[1]
		}
		return m
	})
	s = rePerlCaretVar.ReplaceAllStringFunc(s, func(m string) string {
		sub := rePerlCaretVar.FindStringSubmatch(m)
		if len(sub) == 2 {
			return "$__perl_caret_" + sub[1]
		}
		return m
	})
	s = rePerlBracedVar.ReplaceAllStringFunc(s, func(m string) string {
		sub := rePerlBracedVar.FindStringSubmatch(m)
		if len(sub) == 2 {
			return "$" + sub[1]
		}
		return m
	})
	s = rePerlVersionVar.ReplaceAllString(s, "$$__perl_version")
	s = rePerlScalarDeref.ReplaceAllString(s, "$$$1")
	s = rePerlStmtLabel.ReplaceAllString(s, `${1}${3}`)
	s = rePerlLoopJump.ReplaceAllStringFunc(s, func(m string) string {
		sub := rePerlLoopJump.FindStringSubmatch(m)
		if len(sub) != 3 || perlKeywords[sub[2]] {
			return m
		}
		return sub[1]
	})
	s = normalizePerlFileTest(s)
	s = normalizePerlQuoteLiterals(s)
	s = normalizePerlDerefBraces(s)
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
	s = normalizePerlNotOperator(s)
	s = normalizePerlCodeRefCalls(s)
	s = rePerlAmpNamedCall.ReplaceAllString(s, "${1}${2}(")
	s = rePerlPrintFilehandle.ReplaceAllString(s, `${1}(${2}, ${3}`)
	s = rePerlPrintBareFilehandle.ReplaceAllString(s, `${1} ${2}, ${3}`)
	s = rePerlGlobDeref.ReplaceAllString(s, "$__perl_glob")
	s = rePerlBuiltinLeadingParen.ReplaceAllString(s, "$1 $2,")
	s = normalizePerlArrowCall(s)
	s = normalizePerlUnaryNotParens(s)
	s = normalizePerlBareListOperators(s)
	s = normalizePerlPostfixForeach(s)
	s = normalizePerlEmptyListArgs(s)
	s = normalizePerlCommaStatements(s)
	s = normalizePerlTrailingCommaStatements(s)
	s = normalizePerlMissingSemicolons(s)
	s = normalizePerlBarewordCommandCalls(s)
	return []byte(s)
}

func stripPerlPOD(s string) string {
	lines := strings.SplitAfter(s, "\n")
	inPod := 0 // 1: =cut ends, 2: =end ends
	inSingle, inDouble := false, false
	for i, line := range lines {
		trimmed := strings.TrimSuffix(line, "\n")
		if inPod == 0 && strings.HasPrefix(trimmed, "=") {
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

func normalizePerlQuoteLiterals(src string) string {
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == ch {
					j++
					break
				}
				j++
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if ch == '\\' && i+1 < len(src) && src[i+1] >= '0' && src[i+1] <= '9' {
			i++
			continue
		}
		if ch == '\\' && i+1 < len(src) && (src[i+1] == '@' || src[i+1] == '%' || src[i+1] == '$') {
			out.WriteByte(src[i+1])
			i += 2
			continue
		}
		if ch == '\\' && i+1 < len(src) && (src[i+1] == '&' || src[i+1] == '*') {
			j := i + 2
			for j < len(src) && (isPerlIdentChar(src[j]) || src[j] == ':') {
				j++
			}
			out.WriteByte('"')
			out.WriteString(strings.ReplaceAll(src[i:j], `"`, `\"`))
			out.WriteByte('"')
			i = j
			continue
		}
		if (i == 0 || !isPerlIdentChar(src[i-1])) && isPerlQuoteStart(src, i) {
			op, delim, contentStart, contentEnd, closeEnd, ok := parsePerlQuoteLiteral(src, i)
			if ok {
				content := src[contentStart:contentEnd]
				if op == "qw" {
					fields := strings.Fields(content)
					out.WriteByte('(')
					for idx, f := range fields {
						if idx > 0 {
							out.WriteByte(',')
						}
						out.WriteByte('"')
						out.WriteString(strings.ReplaceAll(strings.ReplaceAll(f, `\`, `\\`), `"`, `\"`))
						out.WriteByte('"')
					}
					out.WriteByte(')')
				} else if op == "q" {
					out.WriteByte('"')
					for k := 0; k < len(content); k++ {
						c := content[k]
						switch c {
						case '\\', '"', '$', '@':
							out.WriteByte('\\')
							out.WriteByte(c)
						case '\n':
							out.WriteByte('\n')
						default:
							out.WriteByte(c)
						}
					}
					out.WriteByte('"')
				} else {
					out.WriteByte('"')
					for k := 0; k < len(content); k++ {
						c := content[k]
						if c == '"' {
							out.WriteString(`\"`)
						} else {
							out.WriteByte(c)
						}
					}
					out.WriteByte('"')
				}
				_ = delim
				i = closeEnd
				continue
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func isPerlQuoteStart(src string, i int) bool {
	if i >= len(src) || src[i] != 'q' {
		return false
	}
	ops := []string{"qq", "qw", "qx", "qr", "q"}
	for _, op := range ops {
		if strings.HasPrefix(src[i:], op) {
			j := i + len(op)
			for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
				j++
			}
			if j >= len(src) {
				return false
			}
			d := src[j]
			if (d >= 'a' && d <= 'z') || (d >= 'A' && d <= 'Z') || (d >= '0' && d <= '9') || d == '_' {
				continue
			}
			switch d {
			case '{', '(', '[', '<', '/', '|', '!', '#', '~', '%', '\'', '"':
				return true
			}
		}
	}
	return false
}

func parsePerlQuoteLiteral(src string, i int) (op string, delim byte, contentStart, contentEnd, closeEnd int, ok bool) {
	op = ""
	for _, cand := range []string{"qq", "qw", "qx", "qr", "q"} {
		if strings.HasPrefix(src[i:], cand) {
			op = cand
			break
		}
	}
	if op == "" {
		return
	}
	j := i + len(op)
	for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	if j >= len(src) {
		return "", 0, 0, 0, 0, false
	}
	open := src[j]
	var close byte
	switch open {
	case '{':
		close = '}'
	case '(':
		close = ')'
	case '[':
		close = ']'
	case '<':
		close = '>'
	default:
		close = open
	}
	pair := open != close
	depth := 1
	k := j + 1
	for k < len(src) {
		c := src[k]
		if c == '\\' && k+1 < len(src) {
			k += 2
			continue
		}
		if pair {
			if c == open {
				depth++
			} else if c == close {
				depth--
				if depth == 0 {
					return op, open, j + 1, k, k + 1, true
				}
			}
		} else if c == close {
			return op, open, j + 1, k, k + 1, true
		}
		k++
	}
	return "", 0, 0, 0, 0, false
}

func normalizePerlDerefBraces(src string) string {
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == ch {
					j++
					break
				}
				j++
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if (ch == '@' || ch == '%') && i+1 < len(src) && src[i+1] == '{' {
			end := -1
			depth := 0
			for j := i + 1; j < len(src); j++ {
				c := src[j]
				if c == '\'' || c == '"' || c == '`' {
					k := j + 1
					for k < len(src) {
						if src[k] == '\\' && k+1 < len(src) {
							k += 2
							continue
						}
						if src[k] == c {
							k++
							break
						}
						k++
					}
					j = k - 1
					continue
				}
				if c == '{' {
					depth++
				} else if c == '}' {
					depth--
					if depth == 0 {
						end = j
						break
					}
				}
			}
			if end >= 0 {
				out.WriteByte('(')
				out.WriteString(normalizePerlDerefBraces(src[i+2 : end]))
				out.WriteByte(')')
				i = end + 1
				continue
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func normalizePerlRegexLiterals(src string) string {
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		ch := src[i]
		if (i == 0 || !isPerlIdentChar(src[i-1])) && isPerlQuoteStart(src, i) && !strings.HasPrefix(src[i:], "qr") {
			if _, _, _, _, closeEnd, ok := parsePerlQuoteLiteral(src, i); ok {
				out.WriteString(src[i:closeEnd])
				i = closeEnd
				continue
			}
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == ch {
					j++
					break
				}
				j++
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		// =~ /.../ and !~
		if i+1 < len(src) && (src[i] == '=' || src[i] == '!') && src[i+1] == '~' {
			out.WriteString(src[i : i+2])
			start := i + 2
			j := start
			for j < len(src) && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n' || src[j] == '\r') {
				j++
			}
			if end, ok := scanPerlRegexAt(src, j, true); ok {
				out.WriteString(src[start:j])
				out.WriteString(`"re"`)
				for k := j; k < end; k++ {
					if src[k] == '\n' {
						out.WriteByte('\n')
					}
				}
				i = end
				continue
			}
			i += 2
			continue
		}
		// standalone /.../ regex in expression or statement position
		if ch == '/' && (i+1 >= len(src) || src[i+1] != '/') && perlBareRegexAllowed(src, i) {
			if end, ok := scanPerlRegexAt(src, i, true); ok {
				out.WriteString(`"re"`)
				for k := i; k < end; k++ {
					if src[k] == '\n' {
						out.WriteByte('\n')
					}
				}
				i = end
				continue
			}
		}
		// split /.../ and grep /.../, plus standalone s///, m//, qr//, tr///
		if isPerlWordStart(src, i) {
			j := i
			for j < len(src) && isPerlIdentChar(src[j]) {
				j++
			}
			word := src[i:j]
			if i > 0 && (src[i-1] == '$' || src[i-1] == '@' || src[i-1] == '%' || src[i-1] == '-' || src[i-1] == ':' || src[i-1] == '&') {
				out.WriteString(word)
				i = j
				continue
			}
			if word == "s" || word == "tr" || word == "y" || word == "m" || word == "qr" {
				if end, ok := scanPerlRegexAt(src, i, false); ok {
					out.WriteString(`"re"`)
					for k := i; k < end; k++ {
						if src[k] == '\n' {
							out.WriteByte('\n')
						}
					}
					i = end
					continue
				}
			}
			if word == "split" || word == "grep" {
				start := j
				k := j
				for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
					k++
				}
				if k < len(src) && src[k] == '/' {
					if end, ok := scanPerlRegexAt(src, k, false); ok {
						out.WriteString(word)
						out.WriteString(src[start:k])
						out.WriteString(`"re"`)
						for p := k; p < end; p++ {
							if src[p] == '\n' {
								out.WriteByte('\n')
							}
						}
						i = end
						continue
					}
				}
			}
			out.WriteString(word)
			i = j
			continue
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func isPerlWordStart(s string, i int) bool {
	if i >= len(s) || !isPerlIdentStart(s[i]) {
		return false
	}
	return i == 0 || !isPerlIdentChar(s[i-1])
}

// scanPerlRegexAt recognizes a regex/substitution/transliteration literal.
// allowBare permits /.../ without a leading m.
func scanPerlRegexAt(s string, i int, allowBare bool) (end int, ok bool) {
	if i >= len(s) {
		return 0, false
	}
	prefix := ""
	pos := i
	if allowBare && s[i] == '/' {
		prefix = "m"
		pos = i
	} else {
		for _, cand := range []string{"tr", "qr", "m", "s", "y"} {
			if !strings.HasPrefix(s[i:], cand) {
				continue
			}
			after := i + len(cand)
			if after < len(s) && isPerlIdentChar(s[after]) {
				continue
			}
			prefix = cand
			pos = after
			break
		}
		if prefix == "" {
			return 0, false
		}
	}
	for pos < len(s) && (s[pos] == ' ' || s[pos] == '\t') {
		pos++
	}
	if pos >= len(s) {
		return 0, false
	}
	open := s[pos]
	if !perlRegexDelimiterAllowed(open) {
		return 0, false
	}
	closeCh := perlClosingDelim(open)
	pair := closeCh != open
	scanPart := func(p int) (int, bool) {
		if p >= len(s) || s[p] != open {
			return 0, false
		}
		p++
		if !pair {
			for p < len(s) {
				if s[p] == '\\' && p+1 < len(s) {
					p += 2
					continue
				}
				if s[p] == open {
					return p + 1, true
				}
				p++
			}
			return 0, false
		}
		depth := 1
		for p < len(s) {
			if s[p] == '\\' && p+1 < len(s) {
				p += 2
				continue
			}
			if s[p] == open {
				depth++
			} else if s[p] == closeCh {
				depth--
				if depth == 0 {
					return p + 1, true
				}
			}
			p++
		}
		return 0, false
	}
	p, ok := scanPart(pos)
	if !ok {
		return 0, false
	}
	parts := 1
	if prefix == "s" || prefix == "tr" || prefix == "y" {
		parts = 2
	}
	if parts == 2 {
		if pair {
			if p >= len(s) {
				return 0, false
			}
			open = s[p]
			if isPerlIdentChar(open) {
				return 0, false
			}
			closeCh = perlClosingDelim(open)
			pair = closeCh != open
			p, ok = scanPart(p)
			if !ok {
				return 0, false
			}
		} else {
			found := false
			for p < len(s) {
				if s[p] == '\\' && p+1 < len(s) {
					p += 2
					continue
				}
				if s[p] == open {
					p++
					found = true
					break
				}
				p++
			}
			if !found {
				return 0, false
			}
		}
	}
	for p < len(s) {
		c := s[p]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			p++
			continue
		}
		break
	}
	return p, true
}

func perlRegexDelimiterAllowed(open byte) bool {
	switch open {
	case '/', '#', '!', '|', '~', '\'', '"', '{', '(', '[', '<', '^':
		return true
	}
	return false
}

func perlClosingDelim(open byte) byte {
	switch open {
	case '{':
		return '}'
	case '(':
		return ')'
	case '[':
		return ']'
	case '<':
		return '>'
	default:
		return open
	}
}

func normalizePerlAngleReadline(src string) string {
	if !strings.Contains(src, "<") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == ch {
					j++
					break
				}
				j++
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if ch == '<' && i+1 < len(src) && src[i+1] != '=' && src[i+1] != '<' {
			j := i + 1
			for j < len(src) && src[j] != '>' && src[j] != '\n' && src[j] != ' ' && src[j] != '\t' {
				j++
			}
			if j < len(src) && src[j] == '>' && j > i+1 {
				inner := src[i+1 : j]
				ok := false
				if inner[0] == '$' {
					rest := inner[1:]
					if rest != "" && isPerlIdentStart(rest[0]) {
						ok = true
						for k := 1; k < len(rest); k++ {
							if !isPerlIdentChar(rest[k]) && rest[k] != ':' {
								ok = false
								break
							}
						}
					}
				} else if isPerlIdentStart(inner[0]) {
					ok = true
					for k := 1; k < len(inner); k++ {
						if !isPerlIdentChar(inner[k]) && inner[k] != ':' {
							ok = false
							break
						}
					}
				} else if strings.HasPrefix(inner, "*.") || strings.HasPrefix(inner, "ARRAY") || strings.HasPrefix(inner, "GLOB") {
					ok = true
				}
				if ok {
					out.WriteString(`"readline"`)
					i = j + 1
					continue
				}
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func perlBareRegexAllowed(src string, i int) bool {
	j := i - 1
	for j >= 0 && (src[j] == ' ' || src[j] == '\t') {
		j--
	}
	if j < 0 {
		return true
	}
	c := src[j]
	if c == '\n' || c == ';' || c == '{' || c == '(' || c == '[' || c == ',' || c == '=' || c == '!' || c == '~' || c == '&' || c == '|' || c == '?' || c == ':' || c == '+' || c == '-' || c == '*' || c == '%' || c == '<' || c == '>' {
		return true
	}
	if isPerlIdentChar(c) {
		k := j
		for k >= 0 && isPerlIdentChar(src[k]) {
			k--
		}
		w := src[k+1 : j+1]
		switch w {
		case "and", "or", "not", "if", "unless", "while", "until", "return", "split", "grep", "map":
			return true
		}
	}
	return false
}

func normalizePerlDefinedOr(src string) string {
	if !strings.Contains(src, "//") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == ch {
					j++
					break
				}
				j++
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if ch == '/' && i+1 < len(src) && src[i+1] == '/' {
			out.WriteString("||")
			i += 2
			continue
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func normalizePerlEvalBlocks(src string) string {
	if !strings.Contains(src, "eval") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == ch {
					j++
					break
				}
				j++
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if isPerlWordStart(src, i) && strings.HasPrefix(src[i:], "eval") {
			j := i + 4
			if j == len(src) || !isPerlIdentChar(src[j]) {
				k := j
				for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
					k++
				}
				if k < len(src) && src[k] == '{' {
					depth := 1
					p := k + 1
					for p < len(src) && depth > 0 {
						if src[p] == '\'' || src[p] == '"' {
							q := src[p]
							p++
							for p < len(src) {
								if src[p] == '\\' && p+1 < len(src) {
									p += 2
									continue
								}
								if src[p] == q {
									p++
									break
								}
								p++
							}
							continue
						}
						if src[p] == '{' {
							depth++
						} else if src[p] == '}' {
							depth--
							if depth == 0 {
								p++
								break
							}
						}
						p++
					}
					if depth == 0 {
						out.WriteString("1")
						for q := i; q < p; q++ {
							if src[q] == '\n' {
								out.WriteByte('\n')
							}
						}
						i = p
						continue
					}
				}
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

var rePerlFileTestOp = regexp.MustCompile(`(^|[^A-Za-z0-9_$])-([fdewrxsopStTBAMCRWOXugk])[ \t]+([$@%A-Za-z_('"])`)
var rePerlPrintFilehandle = regexp.MustCompile(`\b(print|printf)[ \t]*\([ \t]*(\$[A-Za-z_][A-Za-z0-9_]*|[A-Z][A-Z0-9_]*)[ \t]+(["'])`)
var rePerlPrintBareFilehandle = regexp.MustCompile(`\b(print|printf|say)[ \t]+(\$[A-Za-z_][A-Za-z0-9_]*|[A-Z][A-Z0-9_]*)[ \t]+([A-Za-z0-9_$@%("'])`)

func normalizePerlFileTest(src string) string {
	return rePerlFileTestOp.ReplaceAllString(src, `${1}${3}`)
}

func truncatePerlEndData(src string) string {
	loc := codePerlEndMarker.FindStringIndex(src)
	if loc == nil {
		return src
	}
	end := loc[0]
	rest := src[end:]
	nl := strings.Count(rest, "\n")
	if nl == 0 {
		return src[:end]
	}
	return src[:end] + strings.Repeat("\n", nl)
}

var rePerlPostfixForeach = regexp.MustCompile(`(?m)^([ \t]*)([^#\n]+?)[ \t]+(?:foreach|for)[ \t]+([^;\n]+);[ \t]*(#.*)?$`)

func normalizePerlPostfixForeach(src string) string {
	if !strings.Contains(src, "for") {
		return src
	}
	lines := strings.Split(src, "\n")
	for li, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || !strings.HasSuffix(trimmed, ";") {
			continue
		}
		if fields := strings.Fields(trimmed); len(fields) > 0 {
			switch fields[0] {
			case "for", "foreach", "if", "unless", "while", "until", "sub", "else", "elsif", "my", "our", "local", "state", "use", "package", "require", "no":
				continue
			}
		}
		kwStart, kwEnd := -1, 0
		inS, inD, inB := false, false, false
		for i := 0; i < len(line); i++ {
			c := line[i]
			if inS || inD || inB {
				if c == '\\' && i+1 < len(line) {
					i++
					continue
				}
				if inS && c == '\'' {
					inS = false
				} else if inD && c == '"' {
					inD = false
				} else if inB && c == '`' {
					inB = false
				}
				continue
			}
			if c == '#' {
				break
			}
			if c == '\'' {
				inS = true
				continue
			}
			if c == '"' {
				inD = true
				continue
			}
			if c == '`' {
				inB = true
				continue
			}
			if (i == 0 || !isPerlIdentChar(line[i-1])) && (line[i] == 'f' || line[i] == 'F') {
				for _, kw := range []string{"foreach", "for"} {
					if strings.HasPrefix(line[i:], kw) {
						j := i + len(kw)
						if j < len(line) && isPerlIdentChar(line[j]) {
							continue
						}
						if j < len(line) && (line[j] == ' ' || line[j] == '\t') && strings.TrimSpace(line[:i]) != "" {
							kwStart = i
							kwEnd = j
							break
						}
					}
				}
				if kwStart >= 0 {
					break
				}
			}
		}
		if kwStart < 0 {
			continue
		}
		rest := line[kwEnd:]
		// Find last top-level semicolon outside strings/comments.
		inS, inD, inB = false, false, false
		semi := -1
		debugDepth := 0
		for i := 0; i < len(rest); i++ {
			c := rest[i]
			if inS || inD || inB {
				if c == '\\' && i+1 < len(rest) {
					i++
					continue
				}
				if inS && c == '\'' {
					inS = false
				} else if inD && c == '"' {
					inD = false
				} else if inB && c == '`' {
					inB = false
				}
				continue
			}
			if c == '#' {
				break
			}
			if c == '\'' {
				inS = true
				continue
			}
			if c == '"' {
				inD = true
				continue
			}
			if c == '`' {
				inB = true
				continue
			}
			if c == '(' || c == '[' || c == '{' {
				debugDepth++
			} else if c == ')' || c == ']' || c == '}' {
				if debugDepth > 0 {
					debugDepth--
				}
			} else if c == ';' && debugDepth == 0 {
				semi = i
			}
		}
		if semi < 0 {
			continue
		}
		list := strings.TrimSpace(rest[:semi])
		trailing := strings.TrimSpace(rest[semi+1:])
		stmt := strings.TrimSpace(line[:kwStart])
		if stmt == "" || list == "" {
			continue
		}
		stmt = splitPerlTopLevelCommasAsStatements(stmt)
		if !strings.HasSuffix(strings.TrimSpace(stmt), ";") {
			stmt += ";"
		}
		newLine := line[:len(line)-len(strings.TrimLeft(line, " \t"))] + "for my $__perl_pf (" + list + ") { " + stmt + " }"
		if trailing != "" {
			newLine += " # " + trailing
		}
		lines[li] = newLine
	}
	return strings.Join(lines, "\n")
}

func normalizePerlCommaStatements(src string) string {
	if !strings.Contains(src, ",") {
		return src
	}
	lines := strings.Split(src, "\n")
	depthParen, depthBracket := 0, 0
	inS, inD, inB := false, false, false
	for li, line := range lines {
		startP, startB, startS, startD, startT := depthParen, depthBracket, inS, inD, inB
		trimmed := strings.TrimSpace(line)
		skipLine := false
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || !strings.HasSuffix(trimmed, ";") || strings.Contains(trimmed, "=>") {
			skipLine = true
		}
		if !skipLine {
			fields := strings.Fields(trimmed)
			if len(fields) == 0 {
				skipLine = true
			} else {
				switch fields[0] {
				case "my", "our", "local", "state", "use", "package", "require", "no", "sub", "if", "elsif", "else", "unless", "while", "until", "for", "foreach", "return", "print", "printf", "say", "die", "warn", "open", "close", "push", "unshift", "pop", "shift", "join", "split", "sprintf", "splice", "map", "grep", "sort", "keys", "values", "each", "eval", "do", "length", "chomp", "chop", "int", "abs", "sqrt", "uc", "lc", "undef":
					skipLine = true
				}
			}
		}
		if startP != 0 || startB != 0 || startS || startD || startT {
			skipLine = true
		}
		var out strings.Builder
		if skipLine {
			out.Grow(len(line))
		}
		changed := false
		lineBrace := 0
		for i := 0; i < len(line); i++ {
			c := line[i]
			if inS || inD || inB {
				out.WriteByte(c)
				if c == '\\' && i+1 < len(line) {
					i++
					out.WriteByte(line[i])
					continue
				}
				if inS && c == '\'' {
					inS = false
				} else if inD && c == '"' {
					inD = false
				} else if inB && c == '`' {
					inB = false
				}
				continue
			}
			if c == '#' {
				out.WriteString(line[i:])
				break
			}
			switch c {
			case '\'':
				inS = true
				out.WriteByte(c)
			case '"':
				inD = true
				out.WriteByte(c)
			case '`':
				inB = true
				out.WriteByte(c)
			case '(':
				depthParen++
				out.WriteByte(c)
			case ')':
				if depthParen > 0 {
					depthParen--
				}
				out.WriteByte(c)
			case '[':
				depthBracket++
				out.WriteByte(c)
			case ']':
				if depthBracket > 0 {
					depthBracket--
				}
				out.WriteByte(c)
			case '{':
				lineBrace++
				out.WriteByte(c)
			case '}':
				if lineBrace > 0 {
					lineBrace--
				}
				out.WriteByte(c)
			case ',':
				if !skipLine && depthParen == 0 && depthBracket == 0 && lineBrace == 0 && !inS && !inD && !inB {
					out.WriteByte(';')
					changed = true
				} else {
					out.WriteByte(c)
				}
			default:
				out.WriteByte(c)
			}
		}
		if (depthParen != 0 || depthBracket != 0 || inS || inD || inB) && !skipLine && changed {
			depthParen, depthBracket, inS, inD, inB = startP, startB, startS, startD, startT
			lines[li] = line
			continue
		}
		if changed {
			lines[li] = out.String()
		}
	}
	return strings.Join(lines, "\n")
}

func normalizePerlNotOperator(src string) string {
	if !strings.Contains(src, "not") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == ch {
					j++
					break
				}
				j++
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if isPerlWordStart(src, i) && strings.HasPrefix(src[i:], "not") {
			j := i + 3
			if j < len(src) && !isPerlIdentChar(src[j]) {
				k := j
				for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
					k++
				}
				if k > j && k < len(src) {
					out.WriteByte('!')
					i = k
					continue
				}
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func normalizePerlSortBlocks(src string) string {
	if !strings.Contains(src, "sort") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == ch {
					j++
					break
				}
				j++
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if isPerlWordStart(src, i) && strings.HasPrefix(src[i:], "sort") {
			j := i + 4
			if j == len(src) || !isPerlIdentChar(src[j]) {
				k := j
				for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
					k++
				}
				if k < len(src) && src[k] == '{' {
					depth := 1
					p := k + 1
					for p < len(src) && depth > 0 {
						if src[p] == '\'' || src[p] == '"' || src[p] == '`' {
							q := src[p]
							p++
							for p < len(src) {
								if src[p] == '\\' && p+1 < len(src) {
									p += 2
									continue
								}
								if src[p] == q {
									p++
									break
								}
								p++
							}
							continue
						}
						if src[p] == '#' {
							n := strings.IndexByte(src[p:], '\n')
							if n < 0 {
								p = len(src)
								break
							}
							p += n
							continue
						}
						if src[p] == '{' {
							depth++
						} else if src[p] == '}' {
							depth--
							if depth == 0 {
								p++
								break
							}
						}
						p++
					}
					if depth == 0 {
						out.WriteString("sort ")
						for q := k; q < p; q++ {
							if src[q] == '\n' {
								out.WriteByte('\n')
							}
						}
						i = p
						continue
					}
				}
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func normalizePerlArrowCall(src string) string {
	if !strings.Contains(src, "->") || !strings.Contains(src, "(") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == ch {
					j++
					break
				}
				j++
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if ch == '-' && i+1 < len(src) && src[i+1] == '>' {
			j := i + 2
			for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
				j++
			}
			if j < len(src) && src[j] == '(' {
				out.WriteString("->call(")
				i = j + 1
				continue
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func normalizePerlBareListOperators(src string) string {
	if !strings.Contains(src, "sort") && !strings.Contains(src, "grep") && !strings.Contains(src, "map") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == ch {
					j++
					break
				}
				j++
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if isPerlWordStart(src, i) {
			j := i
			for j < len(src) && isPerlIdentChar(src[j]) {
				j++
			}
			word := src[i:j]
			if word == "sort" || word == "grep" || word == "map" {
				k := j
				for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
					k++
				}
				if k < len(src) && src[k] == '(' {
					out.WriteString(word)
					i = j
					continue
				}
				if k < len(src) && src[k] == '{' {
					p, ok := perlSkipBraceBlock(src, k)
					if ok {
						for q := i; q < p; q++ {
							if src[q] == '\n' {
								out.WriteByte('\n')
							}
						}
						i = p
						continue
					}
				}
				if word == "sort" {
					out.WriteString(" ")
					i = j
					continue
				}
				if strings.HasPrefix(src[k:], `"re"`) {
					p := k + 4
					for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
						p++
					}
					if p < len(src) && src[p] == ',' {
						p++
					}
					i = p
					continue
				}
				// Drop the bareword operator; leave the list expression.
				i = j
				continue
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func perlSkipBraceBlock(src string, k int) (int, bool) {
	if k >= len(src) || src[k] != '{' {
		return 0, false
	}
	depth := 1
	p := k + 1
	for p < len(src) && depth > 0 {
		c := src[p]
		if c == '\'' || c == '"' || c == '`' {
			q := c
			p++
			for p < len(src) {
				if src[p] == '\\' && p+1 < len(src) {
					p += 2
					continue
				}
				if src[p] == q {
					p++
					break
				}
				p++
			}
			continue
		}
		if c == '#' {
			n := strings.IndexByte(src[p:], '\n')
			if n < 0 {
				return len(src), true
			}
			p += n
			continue
		}
		if c == '{' {
			depth++
		} else if c == '}' {
			depth--
			if depth == 0 {
				return p + 1, true
			}
		}
		p++
	}
	return 0, false
}

func normalizePerlMissingSemicolons(src string) string {
	lines := strings.Split(src, "\n")
	inS, inD, inB := false, false, false
	endQuoted := make([]bool, len(lines))
	for li, line := range lines {
		for i := 0; i < len(line); i++ {
			c := line[i]
			if inS || inD || inB {
				if c == '\\' && i+1 < len(line) {
					i++
					continue
				}
				if inS && c == '\'' {
					inS = false
				} else if inD && c == '"' {
					inD = false
				} else if inB && c == '`' {
					inB = false
				}
				continue
			}
			if c == '#' {
				break
			}
			if c == '\'' {
				inS = true
			} else if c == '"' {
				inD = true
			} else if c == '`' {
				inB = true
			}
		}
		endQuoted[li] = inS || inD || inB
	}
	startQuoted := false
	for li, line := range lines {
		trimmed := strings.TrimSpace(line)
		quotedAtEnd := endQuoted[li]
		if !startQuoted && !quotedAtEnd && trimmed != "" && !strings.Contains(trimmed, "=>") && !strings.HasPrefix(trimmed, "#") && !strings.HasSuffix(trimmed, ";") && !strings.HasSuffix(trimmed, "{") && !strings.HasPrefix(trimmed, "}") && !strings.HasSuffix(trimmed, ",") && !strings.HasSuffix(trimmed, "(") && !strings.HasSuffix(trimmed, "[") && !strings.HasSuffix(trimmed, "\\") && !strings.HasSuffix(trimmed, "+") && !strings.HasSuffix(trimmed, "-") && !strings.HasSuffix(trimmed, ".") && !strings.HasSuffix(trimmed, "*") && !strings.HasSuffix(trimmed, "/") && !strings.HasSuffix(trimmed, "&&") && !strings.HasSuffix(trimmed, "||") && !strings.HasSuffix(trimmed, "=>") && !strings.HasSuffix(trimmed, "=") && !strings.HasSuffix(trimmed, "?") && !strings.HasSuffix(trimmed, ":") {
			next := ""
			for j := li + 1; j < len(lines); j++ {
				t := strings.TrimSpace(lines[j])
				if t == "" || strings.HasPrefix(t, "#") {
					continue
				}
				next = t
				break
			}
			prev := ""
			for j := li - 1; j >= 0; j-- {
				t := strings.TrimSpace(lines[j])
				if t == "" || strings.HasPrefix(t, "#") {
					continue
				}
				prev = t
				break
			}
			prevCont := strings.HasSuffix(prev, "=>") || strings.HasSuffix(prev, "=") || strings.HasSuffix(prev, "+") || strings.HasSuffix(prev, "-") || strings.HasSuffix(prev, ".") || strings.HasSuffix(prev, "*") || strings.HasSuffix(prev, "/") || strings.HasSuffix(prev, ",") || strings.HasSuffix(prev, "?") || strings.HasSuffix(prev, ":")
			if strings.HasPrefix(next, "}") && !prevCont {
				lines[li] = line + ";"
			}
		}
		startQuoted = quotedAtEnd
	}
	return strings.Join(lines, "\n")
}

func normalizePerlBarewordCommandCalls(src string) string {
	lines := strings.Split(src, "\n")
	for li, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || !strings.HasSuffix(trimmed, ";") || strings.Contains(trimmed, "=>") {
			continue
		}
		indentLen := len(line) - len(strings.TrimLeft(line, " \t"))
		payload := strings.TrimSuffix(line[indentLen:], ";")
		if len(payload) == 0 || !isPerlIdentStart(payload[0]) {
			continue
		}
		nameEnd := 1
		for nameEnd < len(payload) && isPerlIdentChar(payload[nameEnd]) {
			nameEnd++
		}
		if nameEnd >= len(payload) || (payload[nameEnd] != ' ' && payload[nameEnd] != '\t') {
			continue
		}
		name := payload[:nameEnd]
		if perlKeywords[name] {
			continue
		}
		argStart := nameEnd
		for argStart < len(payload) && (payload[argStart] == ' ' || payload[argStart] == '\t') {
			argStart++
		}
		if argStart >= len(payload) {
			continue
		}
		firstArg := payload[argStart]
		switch firstArg {
		case '=', ',', '>', '.', ')', ']', '}', ';', '+', '*', '/', '%', '&', '|', '^', '~', '?', ':':
			continue
		}
		// Find a top-level postfix if/unless outside strings and brackets.
		kwStart := -1
		depth := 0
		inS, inD, inB := false, false, false
		for i := argStart; i < len(payload); i++ {
			c := payload[i]
			if inS || inD || inB {
				if c == '\\' && i+1 < len(payload) {
					i++
					continue
				}
				if inS && c == '\'' {
					inS = false
				} else if inD && c == '"' {
					inD = false
				} else if inB && c == '`' {
					inB = false
				}
				continue
			}
			if c == '#' {
				break
			}
			switch c {
			case '\'':
				inS = true
			case '"':
				inD = true
			case '`':
				inB = true
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				if depth > 0 {
					depth--
				}
			case ' ', '\t':
				if depth == 0 {
					for _, kw := range []string{"unless", "if"} {
						if strings.HasPrefix(payload[i+1:], kw) {
							after := i + 1 + len(kw)
							if after < len(payload) && (payload[after] == ' ' || payload[after] == '\t') {
								kwStart = i + 1
								break
							}
						}
					}
					if kwStart >= 0 {
						break
					}
				}
			}
			if kwStart >= 0 {
				break
			}
		}
		args := strings.TrimSpace(payload[argStart:])
		suffix := ""
		if kwStart >= 0 {
			args = strings.TrimSpace(payload[argStart:kwStart])
			suffix = " " + strings.TrimSpace(payload[kwStart:])
		}
		if args == "" {
			continue
		}
		lines[li] = line[:indentLen] + name + "(" + args + ")" + suffix + ";"
	}
	return strings.Join(lines, "\n")
}

func splitPerlTopLevelCommasAsStatements(src string) string {
	var out strings.Builder
	depthParen, depthBracket, depthBrace := 0, 0, 0
	inS, inD, inB := false, false, false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inS || inD || inB {
			out.WriteByte(c)
			if c == '\\' && i+1 < len(src) {
				i++
				out.WriteByte(src[i])
				continue
			}
			if inS && c == '\'' {
				inS = false
			} else if inD && c == '"' {
				inD = false
			} else if inB && c == '`' {
				inB = false
			}
			continue
		}
		switch c {
		case '\'':
			inS = true
			out.WriteByte(c)
		case '"':
			inD = true
			out.WriteByte(c)
		case '`':
			inB = true
			out.WriteByte(c)
		case '(':
			depthParen++
			out.WriteByte(c)
		case ')':
			if depthParen > 0 {
				depthParen--
			}
			out.WriteByte(c)
		case '[':
			depthBracket++
			out.WriteByte(c)
		case ']':
			if depthBracket > 0 {
				depthBracket--
			}
			out.WriteByte(c)
		case '{':
			depthBrace++
			out.WriteByte(c)
		case '}':
			if depthBrace > 0 {
				depthBrace--
			}
			out.WriteByte(c)
		case ',':
			if depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
				out.WriteByte(';')
			} else {
				out.WriteByte(c)
			}
		default:
			out.WriteByte(c)
		}
	}
	return out.String()
}

func replacePerlWordOutsideStrings(src, from, to string) string {
	if !strings.Contains(src, from) {
		return src
	}
	var out strings.Builder
	out.Grow(len(src) + 16)
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == ch {
					j++
					break
				}
				j++
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if strings.HasPrefix(src[i:], from) && (i == 0 || !isPerlIdentChar(src[i-1])) {
			end := i + len(from)
			if end >= len(src) || !isPerlIdentChar(src[end]) {
				out.WriteString(to)
				i = end
				continue
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func normalizePerlSigilDerefRef(src string) string {
	if !strings.Contains(src, "$") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src) + 32)
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == ch {
					j++
					break
				}
				j++
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if (ch == '@' || ch == '%') && i+2 < len(src) && src[i+1] == '$' && isPerlIdentStart(src[i+2]) {
			j := i + 3
			for j < len(src) && isPerlIdentChar(src[j]) {
				j++
			}
			out.WriteByte(ch)
			out.WriteByte('{')
			out.WriteString(src[i+1 : j])
			out.WriteByte('}')
			i = j
			continue
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func findPerlMatchingChar(src string, openIdx int, open, close byte) int {
	depth := 0
	for i := openIdx; i < len(src); i++ {
		c := src[i]
		if c == '\'' || c == '"' || c == '`' {
			k := i + 1
			for k < len(src) {
				if src[k] == '\\' && k+1 < len(src) {
					k += 2
					continue
				}
				if src[k] == c {
					k++
					break
				}
				k++
			}
			i = k - 1
			continue
		}
		if c == open {
			depth++
		} else if c == close {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func normalizePerlCodeRefCalls(src string) string {
	if !strings.Contains(src, "&") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src) + 32)
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == ch {
					j++
					break
				}
				j++
			}
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if ch == '&' {
			k := i + 1
			for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
				k++
			}
			if k < len(src) && src[k] == '{' {
				endBrace := findPerlMatchingChar(src, k, '{', '}')
				if endBrace > k {
					callee := src[k+1 : endBrace]
					p := endBrace + 1
					for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
						p++
					}
					if p < len(src) && src[p] == '(' {
						endParen := findPerlMatchingChar(src, p, '(', ')')
						if endParen > p {
							args := strings.TrimSpace(src[p+1 : endParen])
							out.WriteString("__perl_call(")
							out.WriteString(callee)
							if args != "" {
								out.WriteString(", ")
								out.WriteString(args)
							}
							out.WriteByte(')')
							i = endParen + 1
							continue
						}
					}
				}
			} else if k < len(src) && (src[k] == '$' || isPerlIdentStart(src[k])) {
				start := k
				if src[k] == '$' {
					k++
				}
				nameEnd := k
				for nameEnd < len(src) && isPerlIdentChar(src[nameEnd]) {
					nameEnd++
				}
				if nameEnd > k {
					p := nameEnd
					for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
						p++
					}
					if p < len(src) && src[p] == '(' {
						endParen := findPerlMatchingChar(src, p, '(', ')')
						if endParen > p {
							callee := src[start:nameEnd]
							args := strings.TrimSpace(src[p+1 : endParen])
							if src[start] == '$' || callee != "" && src[start] == '$' {
								out.WriteString("__perl_call(")
								out.WriteString(callee)
								if args != "" {
									out.WriteString(", ")
									out.WriteString(args)
								}
								out.WriteByte(')')
							} else {
								out.WriteString(callee)
								out.WriteString(src[p : endParen+1])
							}
							i = endParen + 1
							continue
						}
					}
				}
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func normalizePerlLastIndex(src string) string {
	if !strings.Contains(src, "$#") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	inS, inD, inB := false, false, false
	for i := 0; i < len(src); {
		c := src[i]
		if inS || inD || inB {
			out.WriteByte(c)
			if c == '\\' && i+1 < len(src) {
				i++
				out.WriteByte(src[i])
				i++
				continue
			}
			if inS && c == '\'' {
				inS = false
			} else if inD && c == '"' {
				inD = false
			} else if inB && c == '`' {
				inB = false
			}
			i++
			continue
		}
		if c == '\'' {
			inS = true
			out.WriteByte(c)
			i++
			continue
		}
		if c == '"' {
			inD = true
			out.WriteByte(c)
			i++
			continue
		}
		if c == '`' {
			inB = true
			out.WriteByte(c)
			i++
			continue
		}
		if c == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if c == '$' && i+1 < len(src) && src[i+1] == '#' {
			j := i + 2
			if j < len(src) && src[j] == '{' {
				end := findPerlMatchingChar(src, j, '{', '}')
				if end > j {
					out.WriteString("$__perl_last_index")
					i = end + 1
					continue
				}
			}
			if j < len(src) && isPerlIdentStart(src[j]) {
				for j < len(src) && isPerlIdentChar(src[j]) {
					j++
				}
				out.WriteString("$__perl_last_index")
				i = j
				continue
			}
		}
		out.WriteByte(c)
		i++
	}
	return out.String()
}
func normalizePerlEmptyListArgs(src string) string {
	if !strings.Contains(src, ",,") && !strings.Contains(src, ", ,") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src) + 32)
	inS, inD, inB := false, false, false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inS || inD || inB {
			out.WriteByte(c)
			if c == '\\' && i+1 < len(src) {
				i++
				out.WriteByte(src[i])
				continue
			}
			if inS && c == '\'' {
				inS = false
			} else if inD && c == '"' {
				inD = false
			} else if inB && c == '`' {
				inB = false
			}
			continue
		}
		if c == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j - 1
			continue
		}
		if c == '\'' {
			inS = true
			out.WriteByte(c)
			continue
		}
		if c == '"' {
			inD = true
			out.WriteByte(c)
			continue
		}
		if c == '`' {
			inB = true
			out.WriteByte(c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
				j++
			}
			if j < len(src) && src[j] == ',' {
				out.WriteString(", undef")
				continue
			}
		}
		out.WriteByte(c)
	}
	return out.String()
}

func normalizePerlTrailingCommaStatements(src string) string {
	lines := strings.Split(src, "\n")
	re := regexp.MustCompile(`^(?:return|next|last|redo|die|warn|goto)\b`)
	for li, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || !strings.HasSuffix(trimmed, ",") {
			continue
		}
		next := ""
		for j := li + 1; j < len(lines); j++ {
			t := strings.TrimSpace(lines[j])
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			next = t
			break
		}
		doIt := next != "" && re.MatchString(next)
		if !doIt && strings.HasPrefix(next, "}") && !strings.Contains(trimmed, "=>") {
			if eq := strings.Index(trimmed, "="); eq > 0 && (eq+1 >= len(trimmed) || trimmed[eq+1] != '=') {
				doIt = true
			}
		}
		if !doIt {
			continue
		}
		idx := strings.LastIndex(line, ",")
		lines[li] = line[:idx] + ";" + line[idx+1:]
	}
	return strings.Join(lines, "\n")
}

func scanPerlQuotedLiteralEnd(src string, i int) int {
	ch := src[i]
	j := i + 1
	for j < len(src) {
		if src[j] == '\\' && j+1 < len(src) {
			j += 2
			continue
		}
		if src[j] == ch {
			return j + 1
		}
		j++
	}
	return j
}

func scanPerlUnaryOperandEnd(src string, i int) int {
	for i < len(src) && (src[i] == ' ' || src[i] == '\t') {
		i++
	}
	for i < len(src) {
		ch := src[i]
		if ch == '!' && (i+1 >= len(src) || (src[i+1] != '=' && src[i+1] != '~')) {
			i++
			for i < len(src) && (src[i] == ' ' || src[i] == '\t') {
				i++
			}
			continue
		}
		if ch == '+' || ch == '-' || ch == '~' {
			i++
			for i < len(src) && (src[i] == ' ' || src[i] == '\t') {
				i++
			}
			continue
		}
		break
	}
	if i >= len(src) {
		return -1
	}
	ch := src[i]
	switch {
	case ch == '\'' || ch == '"' || ch == '`':
		i = scanPerlQuotedLiteralEnd(src, i)
	case ch == '$' || ch == '@' || ch == '%':
		i++
		if i < len(src) && (src[i] == '$' || src[i] == '#') {
			i++
		}
		if i < len(src) && (isPerlIdentStart(src[i]) || src[i] == '_') {
			for i < len(src) && (isPerlIdentChar(src[i]) || strings.HasPrefix(src[i:], "::")) {
				if strings.HasPrefix(src[i:], "::") {
					i += 2
					continue
				}
				i++
			}
		} else if i < len(src) {
			i++
		}
	case ch == '(' || ch == '[' || ch == '{':
		end := findPerlMatchingChar(src, i, ch, perlClosingDelim(ch))
		if end <= i {
			return -1
		}
		i = end + 1
	case ch >= '0' && ch <= '9':
		for i < len(src) && ((src[i] >= '0' && src[i] <= '9') || src[i] == '.' || src[i] == '_' || src[i] == 'x' || (src[i] >= 'a' && src[i] <= 'f') || (src[i] >= 'A' && src[i] <= 'F')) {
			i++
		}
	case isPerlIdentStart(ch):
		for i < len(src) && (isPerlIdentChar(src[i]) || strings.HasPrefix(src[i:], "::")) {
			if strings.HasPrefix(src[i:], "::") {
				i += 2
				continue
			}
			i++
		}
	default:
		return -1
	}
	for i < len(src) {
		j := i
		for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
			j++
		}
		if j+1 < len(src) && src[j] == '-' && src[j+1] == '>' {
			k := j + 2
			for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
				k++
			}
			if k < len(src) && src[k] == '{' {
				end := findPerlMatchingChar(src, k, '{', '}')
				if end <= k {
					return i
				}
				i = end + 1
				continue
			}
			if k < len(src) && (isPerlIdentStart(src[k]) || src[k] == '_') {
				for k < len(src) && isPerlIdentChar(src[k]) {
					k++
				}
				if k < len(src) && src[k] == '(' {
					end := findPerlMatchingChar(src, k, '(', ')')
					if end > k {
						k = end + 1
					}
				}
				i = k
				continue
			}
			if k < len(src) && src[k] == '(' {
				end := findPerlMatchingChar(src, k, '(', ')')
				if end > k {
					i = end + 1
					continue
				}
			}
			break
		}
		if j < len(src) && (src[j] == '[' || src[j] == '{') {
			end := findPerlMatchingChar(src, j, src[j], perlClosingDelim(src[j]))
			if end <= j {
				break
			}
			i = end + 1
			continue
		}
		if j < len(src) && src[j] == '(' {
			end := findPerlMatchingChar(src, j, '(', ')')
			if end <= j {
				break
			}
			i = end + 1
			continue
		}
		break
	}
	return i
}

func normalizePerlUnaryNotParens(src string) string {
	if !strings.Contains(src, "!") {
		return src
	}
	var out strings.Builder
	out.Grow(len(src) + 32)
	for i := 0; i < len(src); {
		ch := src[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			j := scanPerlQuotedLiteralEnd(src, i)
			out.WriteString(src[i:j])
			i = j
			continue
		}
		if ch == '#' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+j])
			i += j
			continue
		}
		if ch == '!' && i+1 < len(src) && src[i+1] != '=' && src[i+1] != '~' {
			end := scanPerlUnaryOperandEnd(src, i+1)
			if end > i+1 {
				out.WriteByte('(')
				out.WriteString(src[i:end])
				out.WriteByte(')')
				i = end
				continue
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}
