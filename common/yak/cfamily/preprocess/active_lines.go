package preprocess

import "strings"

// VisitActiveLines exposes the active code in one source file, without
// importing other files or installing headers. It retains #include directives
// for source checks. Offsets always refer to the original, unexpanded input.
// For macro replacements and joined lines the smallest reliable span is the
// whole logical line. Otherwise byte positions in text match the input.
func VisitActiveLines(src string, defines map[string]string, visit func(start, end int, text string, expanded bool)) {
	tables := NewMacroTables()
	env := newMacroEnvFromTables(tables)
	cond := NewConditionalStack(&MacroEnvironment{tables: tables}, defines)
	var state macroScanState
	for offset := 0; offset < len(src); {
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
			if end == start || src[end-1] != '\\' || offset == len(src) {
				break
			}
		}
		raw := src[start:end]
		line := raw
		if strings.Contains(line, "\n") {
			line = CollapsePreprocessorContinuations(line)
		}
		inRawString := state.rawEnd != ""
		tokens := tokenizeMacroSourceWithState(line, &state)
		// A directive inside a comment or a continued raw string has no effect.
		for i, token := range tokens {
			if token.kind == macroTokComment || (inRawString && i == 0) {
				tokens[i].text = strings.Repeat(" ", len(token.text))
			}
		}
		line = tokensToString(tokens)
		if handleCondDirective(cond, line) || !cond.Active() {
			continue
		}
		directive := DirectiveName(line)
		switch directive {
		case "define":
			applyDefineLineIncremental(line, &tables, env)
			continue
		case "undef":
			undefineMacroIncremental(ppFirstIdent(DirectiveRest(line)), &tables, env)
			continue
		case "include", "":
		default:
			continue
		}
		expanded := line
		if env.lineMayNeedExpand(line) {
			tokens = env.expandTokens(tokens, nil)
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
}
