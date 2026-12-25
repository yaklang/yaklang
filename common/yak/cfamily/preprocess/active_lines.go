package preprocess

import "strings"

// VisitActiveLines exposes the active code in one source file, without
// importing other files or installing headers. It retains #include directives
// for source checks. Offsets always refer to the original, unexpanded input.
// For macro replacements and joined lines the smallest reliable span is the
// whole logical line. Otherwise byte positions in text match the input.
func VisitActiveLines(src string, defines map[string]string, visit func(start, end int, text string, expanded bool)) {
	_ = VisitActiveLinesChecked(src, defines, visit)
}

// VisitActiveLinesChecked returns an expansion error instead of treating
// an incomplete source view as an authoritative empty search.
func VisitActiveLinesChecked(src string, defines map[string]string, visit func(start, end int, text string, expanded bool)) error {
	_, err := walkSourceLines(src, defines, visit, nil, nil)
	return err
}

// MaskInactiveLines selects branches in a standalone translation unit.
// It does not read headers or rewrite macro calls. ANTLR's character
// indices count runes, so preserve one character per input rune, as well
// as CR/LF boundaries. Leave unresolved or unbalanced conditions intact.
func MaskInactiveLines(src string, defines map[string]string) string {
	if !strings.Contains(src, "#") || !strings.Contains(src, "if") {
		return src
	}
	var out strings.Builder
	last := 0
	ok, _ := walkSourceLines(src, defines, nil, func(start, end int) {
		out.WriteString(src[last:start])
		for _, r := range src[start:end] {
			if r == '\r' || r == '\n' {
				out.WriteRune(r)
			} else {
				out.WriteByte(' ')
			}
		}
		last = end
	}, nil)
	if !ok || last == 0 {
		return src
	}
	out.WriteString(src[last:])
	return out.String()
}

func walkSourceLines(src string, defines map[string]string, visit func(int, int, string, bool), inactive func(int, int), expansions *sourceExpansion) (bool, error) {
	return walkSourceLinesWithPredefined(src, defines, nil, visit, inactive, expansions)
}

func walkSourceLinesWithPredefined(src string, defines map[string]string, predefined []string, visit func(int, int, string, bool), inactive func(int, int), expansions *sourceExpansion) (bool, error) {
	tables := NewMacroTables()
	for _, line := range predefined {
		ApplyDefineLine(line, &tables, true)
	}
	if inactive != nil {
		// Seed a private table so #undef and later #define also apply
		// to the initial configuration without mutating the caller.
		for k, v := range defines {
			tables.Object[k] = v
		}
		defines = nil
	}
	env := newMacroEnvFromTables(tables)
	cond := NewConditionalStack(&MacroEnvironment{tables: tables}, defines)
	var state macroScanState
	var sawInclude bool
	var flags buildFlags
	var plan statementPlan
	var lines []string
	if expansions != nil && strings.Contains(src, "if") {
		lines = strings.Split(src, "\n")
		plan = planStatementConditions(lines)
	}
	for offset, index := 0, 0; offset < len(src); index++ {
		start := offset
		end := offset
		for {
			n := strings.IndexByte(src[offset:], '\n')
			if n < 0 {
				offset, end = len(src), len(src)
				break
			}
			end = offset + n
			offset = end + 1
			if end > start && src[end-1] == '\r' {
				end--
			}
			// ExpandStandalone already spliced its input. Its remaining
			// backslash-newlines are literal text in C++ raw strings.
			if expansions != nil || end == start || src[end-1] != '\\' || offset == len(src) {
				break
			}
		}
		raw := src[start:end]
		line := raw
		if strings.Contains(line, "\n") {
			line = CollapsePreprocessorContinuations(line)
		}
		initial := state
		inRawString := state.rawEnd != ""
		tokens := tokenizeMacroSourceWithState(line, &state)
		// A directive inside a comment or a continued raw string has no effect.
		for i, token := range tokens {
			if token.kind == macroTokComment || (inRawString && i == 0) {
				tokens[i].text = strings.Repeat(" ", len(token.text))
			}
		}
		line = tokensToString(tokens)
		directive := DirectiveName(line)
		if expansions != nil && directive != "" {
			if err := expansions.flush(env); err != nil {
				return false, err
			}
			if replacement, ok := plan.rewrite(index, cond, &flags); ok {
				expansions.replace(start, end, replacement, true)
				continue
			}
		}
		if inactive != nil {
			switch directive {
			case "include", "include_next", "import":
				sawInclude = sawInclude || cond.Active()
			case "if", "ifdef", "ifndef", "elif":
				// Without a header resolver we cannot assume that an
				// earlier include left a user feature macro undefined.
				if sawInclude {
					for _, t := range tokenizeIfExpr(DirectiveRest(line)) {
						if t.kind == ifTokIdent && t.text != "__cplusplus" && !cond.isMacroDefined(t.text) && !flags.undefined[t.text] {
							return false, nil
						}
					}
				}
			case "elifdef", "elifndef":
				return false, nil
			}
		}
		if handleCondDirective(cond, line) {
			continue
		}
		if inactive != nil && cond.uncertain {
			return false, nil
		}
		if !cond.Active() {
			if inactive != nil {
				inactive(start, end)
			}
			continue
		}
		switch directive {
		case "define":
			if lines != nil {
				line = flags.define(cond, lines, index, line)
			}
			applyDefineLineIncremental(line, &tables, env)
			continue
		case "undef":
			name := ppFirstIdent(DirectiveRest(line))
			if expansions != nil {
				flags.undef(name)
			}
			undefineMacroIncremental(name, &tables, env)
			continue
		case "include", "":
		default:
			continue
		}
		if expansions != nil && directive == "" {
			if skip := plan.typePrefix(index, raw); skip > 0 {
				expansions.mask(start, start+skip)
				start += skip
			}
			expansions.active(start, end, initial)
		}
		if visit == nil {
			continue
		}
		expanded := line
		if env.lineMayNeedExpand(line) {
			tokens = env.expandInto(nil, tokens, 0)
			if env.err != nil {
				return false, env.err
			}
			expanded = tokensToString(tokens)
		}
		if directive == "" {
			for i, token := range tokens {
				switch token.kind {
				case macroTokString, macroTokChar, macroTokComment:
					tokens[i].text = strings.Repeat(" ", len(token.text))
				}
			}
		}
		visit(start, end, tokensToString(tokens), expanded != line || len(raw) != len(line))
	}
	if expansions != nil {
		if err := expansions.flush(env); err != nil {
			return false, err
		}
	}
	return len(cond.frames) == 1 && !cond.uncertain, nil
}
