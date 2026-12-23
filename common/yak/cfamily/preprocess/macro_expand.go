package preprocess

import (
	"errors"
	"fmt"
	"strings"
)

// ExpandFunctionMacros expands function-like and object-like macros defined in src.
// #include and conditional compilation directives are left unchanged.
// Successfully parsed #define lines are removed from the output.
func ExpandFunctionMacros(src string) (string, error) {
	return ExpandFunctionMacrosWithTables(src, NewMacroTables())
}

// ExpandFunctionMacrosWithTables expands macros using a project-wide base table plus local #define/#undef.
func ExpandFunctionMacrosWithTables(src string, base MacroTables) (string, error) {
	collected := collectFunctionMacros(src, exportToMacroTables(base))
	if collected.err != nil {
		return "", collected.err
	}
	return collapsePreprocessorContinuations(collected.output), nil
}

// ErrMacroExpansionLimit indicates that the input was not fully expanded.
// Callers must not treat a prefix of the token stream as a complete file.
var ErrMacroExpansionLimit = errors.New("macro expansion budget exceeded")

// The limits are shared by all lines and included headers of one unit.
// The depth bound also covers argument prescan, before a macro is hidden.
// Token work bounds repeated empty substitutions, while the byte budget
// catches duplication of long arguments even when they are single tokens.
const (
	// A declaration or initializer without statement boundaries can
	// consume far more parser resources than many small statements. Limit
	// both a single run and the entire expansion, including whitespace.
	maxReplacementRun    = 64 << 10
	maxReplacementTokens = 4 * maxReplacementRun
	maxMacroDepth        = 256
	maxMacroWork         = 8 << 20
	maxMacroBytes        = 128 << 20
)

type macroEnv struct {
	err error
	// Optional observer of top-level input and output token spans.
	replaced           func(int, int, int, int)
	work, bytes        int
	hidden             map[string]bool
	tables             macroTables
	objectBodyTokens   map[string][]macroToken // session cache: tokenize only
	functionBodyTokens map[string][]macroToken
}

func newMacroEnvFromTables(tables MacroTables) *macroEnv {
	return &macroEnv{
		tables: exportToMacroTables(tables),
	}
}

// applyFunctionMacro installs a function-like macro in place. Any cached body
// tokens for the name are dropped, because a redefinition changes the body.
func (e *macroEnv) applyFunctionMacro(name string, fm functionMacro) {
	if e == nil {
		return
	}
	if e.tables.function == nil {
		e.tables.function = make(map[string]functionMacro)
	}
	e.tables.function[name] = fm
	delete(e.tables.object, name)
	e.forgetMacroTokens(name)
}

// applyObjectMacro installs an object-like macro in place.
func (e *macroEnv) applyObjectMacro(name, body string) {
	if e == nil {
		return
	}
	if e.tables.object == nil {
		e.tables.object = make(map[string]string)
	}
	e.tables.object[name] = body
	delete(e.tables.function, name)
	e.forgetMacroTokens(name)
}

// undefineMacro removes both forms of name in place.
func (e *macroEnv) undefineMacro(name string) {
	if e == nil {
		return
	}
	delete(e.tables.function, name)
	delete(e.tables.object, name)
	e.forgetMacroTokens(name)
}

func (e *macroEnv) forgetMacroTokens(name string) {
	if e.objectBodyTokens != nil {
		delete(e.objectBodyTokens, name)
	}
	if e.functionBodyTokens != nil {
		delete(e.functionBodyTokens, name)
	}
}

func (e *macroEnv) reserve(work, bytes int) bool {
	if e.err != nil {
		return false
	}
	if work < 0 || bytes < 0 || work > maxMacroWork-e.work || bytes > maxMacroBytes-e.bytes {
		e.err = ErrMacroExpansionLimit
		return false
	}
	e.work += work
	e.bytes += bytes
	return true
}

func (e *macroEnv) reserveTokens(tokens []macroToken) bool {
	if !e.reserve(len(tokens), 0) {
		return false
	}
	remaining := maxMacroBytes - e.bytes
	for _, token := range tokens {
		if len(token.text) > remaining {
			e.err = ErrMacroExpansionLimit
			return false
		}
		remaining -= len(token.text)
	}
	e.bytes = maxMacroBytes - remaining
	return true
}

func (e *macroEnv) getObjectBodyTokens(name, body string) []macroToken {
	if e.objectBodyTokens == nil {
		e.objectBodyTokens = make(map[string][]macroToken)
	}
	if toks, ok := e.objectBodyTokens[name]; ok {
		return toks
	}
	toks := sanitizeMacroBodyTokens(tokenizeMacroSource(body))
	e.objectBodyTokens[name] = toks
	return toks
}

func (e *macroEnv) getFunctionBodyTokens(name string, fm functionMacro) []macroToken {
	if e.functionBodyTokens == nil {
		e.functionBodyTokens = make(map[string][]macroToken)
	}
	if toks, ok := e.functionBodyTokens[name]; ok {
		return toks
	}
	toks := sanitizeMacroBodyTokens(tokenizeMacroSource(fm.body))
	e.functionBodyTokens[name] = toks
	return toks
}

// lineMayNeedExpand cheaply checks whether line contains an identifier that is a known macro.
// False positives are safe (full expand still correct); false negatives must be avoided.
func (e *macroEnv) lineMayNeedExpand(line string) bool {
	if len(e.tables.function) == 0 && len(e.tables.object) == 0 {
		return false
	}
	for i := 0; i < len(line); {
		c := line[i]
		if isMacroIdentStart(rune(c)) {
			start := i
			i++
			for i < len(line) {
				r := rune(line[i])
				if !isMacroIdentPart(r) {
					break
				}
				i++
			}
			name := line[start:i]
			if _, ok := e.tables.object[name]; ok {
				return true
			}
			if _, ok := e.tables.function[name]; ok {
				return true
			}
			continue
		}
		i++
	}
	return false
}

func (e *macroEnv) expandSource(src string) string {
	return e.expandSourceWithState(src, &macroScanState{})
}

func (e *macroEnv) expandSourceWithState(src string, st *macroScanState) string {
	if e.err != nil {
		return src
	}
	tokens := tokenizeMacroSourceWithState(src, st)
	// A long argument list can collapse into one token. Reserve only for
	// ordinary lines or when the input is unlikely to change size. This
	// heuristic affects capacity only. Every token still passes expandInto.
	const smallLine = 64
	var dst []macroToken
	if len(tokens) <= smallLine || !e.lineMayNeedExpand(src) {
		dst = make([]macroToken, 0, len(tokens))
	}
	expanded := e.expandInto(dst, tokens, 0)
	if e.err != nil {
		return src
	}
	return tokensToString(expanded)
}

// expandInto appends to one destination through the entire replacement
// chain. The hide set belongs to the active call path. Sibling replacements
// share neither suppressed names nor copies of the whole ancestor set.
func (e *macroEnv) expandInto(out, tokens []macroToken, depth int) []macroToken {
	if depth >= maxMacroDepth {
		e.err = ErrMacroExpansionLimit
		return nil
	}
	if !e.reserveTokens(tokens) {
		return nil
	}
	for i := 0; i < len(tokens); {
		t := tokens[i]
		name := t.text
		if t.kind != macroTokIdent || e.hidden[name] {
			if t.kind == macroTokIdent {
				t.kind = macroTokSuppressed
			}
			out = append(out, t)
			i++
			continue
		}
		start, before := i, len(out)
		var repl []macroToken
		if body, ok := e.tables.object[name]; ok {
			repl = e.getObjectBodyTokens(name, body)
			i++
		} else if fm, ok := e.tables.function[name]; ok {
			j := skipWhitespaceTokens(tokens, i+1)
			if j >= len(tokens) || tokens[j].text != "(" {
				out = append(out, t)
				i++
				continue
			}
			args, end, err := e.parseMacroCallArgs(tokens, j+1, fm)
			if err != nil {
				if e.err != nil {
					return nil
				}
				// Leave a malformed invocation for the language parser.
				out = append(out, t)
				i++
				continue
			}
			repl = e.substituteMacro(name, fm, args, depth+1)
			if e.err != nil {
				return nil
			}
			i = end + 1
		} else {
			out = append(out, t)
			i++
			continue
		}
		out = e.rescan(out, name, repl, depth)
		// A replacement can end in a function-like name whose opening
		// parenthesis is in the caller's remaining input. Rescan that boundary
		// without copying or recursively walking the whole unread suffix.
		for len(out) > before && i < len(tokens) {
			k := len(out) - 1
			for k >= before && isMacroWhitespaceToken(out[k]) {
				k--
			}
			if k < before || out[k].kind != macroTokIdent {
				break
			}
			name = out[k].text
			fm, ok := e.tables.function[name]
			if !ok {
				break
			}
			j := skipWhitespaceTokens(tokens, i)
			if j >= len(tokens) || tokens[j].text != "(" {
				break
			}
			args, end, err := e.parseMacroCallArgs(tokens, j+1, fm)
			if err != nil {
				break
			}
			repl = e.substituteMacro(name, fm, args, depth+1)
			out = e.rescan(out[:k], name, repl, depth)
			i = end + 1
		}
		if e.err != nil {
			return nil
		}
		if len(out)-before > maxReplacementRun && !boundedReplacement(out[before:]) {
			e.err = ErrMacroExpansionLimit
			return nil
		}
		if depth == 0 && e.replaced != nil {
			e.replaced(start, i, before, len(out))
		}
	}
	return out
}

func boundedReplacement(tokens []macroToken) bool {
	if len(tokens) > maxReplacementTokens {
		return false
	}
	run := 0
	for _, t := range tokens {
		if t.kind == macroTokPunct && t.text == ";" {
			run = 0
			continue
		}
		run++
		if run > maxReplacementRun {
			return false
		}
	}
	return true
}

func (e *macroEnv) rescan(out []macroToken, name string, repl []macroToken, depth int) []macroToken {
	if e.hidden == nil {
		e.hidden = make(map[string]bool)
	}
	e.hidden[name] = true
	out = e.expandInto(out, repl, depth+1)
	delete(e.hidden, name)
	return out
}

// Argument tokens are immutable slices. Keeping their boundaries avoids
// copying every nested token list before recursion and budget checks.
func (e *macroEnv) parseMacroCallArgs(tokens []macroToken, start int, fm functionMacro) ([][]macroToken, int, error) {
	var args [][]macroToken
	depth := 1
	for i := start; i < len(tokens); i++ {
		if !e.reserve(1, 0) {
			return nil, 0, e.err
		}
		t := tokens[i]
		if t.kind != macroTokPunct {
			continue
		}
		switch t.text {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return append(args, trimArgTokens(tokens[start:i])), i, nil
			}
		case ",":
			// Keep the original commas and whitespace within the variadic tail.
			if depth == 1 && len(args) < fm.fixedParamCount() {
				args = append(args, trimArgTokens(tokens[start:i]))
				start = i + 1
			}
		}
	}
	return nil, 0, fmt.Errorf("unterminated macro argument list")
}

func trimArgTokens(tokens []macroToken) []macroToken {
	start, end := 0, len(tokens)
	for start < end && isMacroWhitespaceToken(tokens[start]) {
		start++
	}
	for end > start && isMacroWhitespaceToken(tokens[end-1]) {
		end--
	}
	return tokens[start:end]
}

// # and ## use the original spelling. Ordinary occurrences use the
// prescanned argument, at most once per formal, with the caller's hide set.
type macroArgument struct {
	raw, expanded []macroToken
	ready         bool
}

func (e *macroEnv) substituteMacro(name string, fm functionMacro, args [][]macroToken, depth int) []macroToken {
	body := e.getFunctionBodyTokens(name, fm)
	if !e.reserve(len(body)+len(fm.params), 0) {
		return nil
	}
	fixed := fm.fixedParamCount()
	params := make(map[string]*macroArgument, len(fm.params)+1)
	for i := 0; i < fixed; i++ {
		arg := &macroArgument{}
		if i < len(args) {
			arg.raw = args[i]
		}
		params[fm.params[i]] = arg
	}
	if fm.variadic {
		var va []macroToken
		if fixed < len(args) {
			va = args[fixed]
		}
		vaName := fm.variadicParam
		if vaName == "" {
			vaName = vaArgsName
		}
		params[vaName] = &macroArgument{raw: va}
	}
	resolve := func(t macroToken, raw bool) []macroToken {
		arg := params[t.text]
		if t.kind != macroTokIdent || arg == nil {
			return []macroToken{t}
		}
		if raw {
			return arg.raw
		}
		if !arg.ready {
			arg.expanded = e.expandInto(nil, arg.raw, depth)
			arg.ready = true
		}
		return arg.expanded
	}
	var out []macroToken
	for i := 0; i < len(body); {
		t := body[i]
		i++
		next := skipWhitespaceTokens(body, i)
		// GNU ", ## __VA_ARGS__" drops the comma only for an omitted tail.
		// A supplied tail is expanded normally, not pasted into the comma.
		if fm.variadic && t.text == "," && next < len(body) && body[next].text == "##" {
			rhs := skipWhitespaceTokens(body, next+1)
			if rhs < len(body) && body[rhs].text == vaArgsName {
				if len(args) <= len(fm.params) {
					i = rhs + 1
					continue
				}
				i = rhs
			}
		}
		var produced []macroToken
		if t.text == "#" && next < len(body) && params[body[next].text] != nil {
			arg := params[body[next].text].raw
			if !e.reserveTokens(arg) {
				return nil
			}
			produced = []macroToken{{macroTokString, stringifyMacroTokens(arg)}}
			i = next + 1
		} else {
			produced = resolve(t, next < len(body) && body[next].text == "##")
		}
		for {
			k := skipWhitespaceTokens(body, i)
			if k >= len(body) || body[k].text != "##" {
				break
			}
			rhs := skipWhitespaceTokens(body, k+1)
			if rhs >= len(body) {
				break
			}
			right := resolve(body[rhs], true)
			if !e.reserveTokens(produced) || !e.reserveTokens(right) {
				return nil
			}
			// GNU `, ## __VA_ARGS__`: swallow the comma when the variadic tail
			// is empty; otherwise keep the comma as a separate token so later
			// rescans still see macro-call argument separators.
			vaName := fm.variadicParam
			if vaName == "" {
				vaName = vaArgsName
			}
			if fm.variadic && body[rhs].text == vaName && len(produced) > 0 && produced[len(produced)-1].text == "," {
				if len(right) == 0 {
					produced = produced[:len(produced)-1]
				} else {
					produced = append(produced, right...)
				}
			} else {
				produced = pasteMacroTokens(produced, right)
			}
			i = rhs + 1
		}
		if !e.reserveTokens(produced) {
			return nil
		}
		out = append(out, produced...)
	}
	return out
}

func pasteMacroTokens(left, right []macroToken) []macroToken {
	if len(left) == 0 {
		return right
	}
	if len(right) == 0 {
		return left
	}
	l := left[len(left)-1]
	r := right[0]
	mergedText := l.text + r.text
	kind := macroTokPunct
	if len(mergedText) > 0 {
		allIdent := true
		for _, ch := range mergedText {
			if !isMacroIdentPart(ch) {
				allIdent = false
				break
			}
		}
		if allIdent && isMacroIdentStart(rune(mergedText[0])) {
			kind = macroTokIdent
		}
	}
	// The left operand may share its backing store with an argument
	// used again in the body or with the cached definition.
	combined := make([]macroToken, len(left), len(left)+len(right)-1)
	copy(combined, left)
	combined[len(left)-1] = macroToken{kind, mergedText}
	combined = append(combined, right[1:]...)
	return combined
}

// sanitizeMacroBodyTokens turns comments into one space. Translation phase 3
// removes comments before macro expansion; leaving a // comment in a body would
// comment out the rest of the expansion and swallow the caller's semicolon.
func sanitizeMacroBodyTokens(tokens []macroToken) []macroToken {
	for i := range tokens {
		if tokens[i].kind == macroTokComment {
			tokens[i] = macroToken{kind: macroTokWhitespace, text: " "}
		}
	}
	return tokens
}

// isMacroWhitespaceToken reports whether t separates tokens in a macro body.
func isMacroWhitespaceToken(t macroToken) bool {
	return t.kind == macroTokWhitespace || t.kind == macroTokNewline || t.kind == macroTokComment
}

// escapeStringifyText escapes the characters that would end or alter the
// enclosing string literal produced by # (backslash and double quote).
func escapeStringifyText(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' || text[i] == '"' {
			b.WriteByte('\\')
		}
		b.WriteByte(text[i])
	}
	return b.String()
}

func stringifyMacroTokens(tokens []macroToken) string {
	var b strings.Builder
	b.WriteByte('"')
	// ISO C 6.10.3.2: a run of whitespace between tokens becomes one space,
	// and leading/trailing whitespace is dropped. Keeping a raw newline here
	// produced an unterminated string literal for multi-line arguments.
	pendingSpace := false
	for _, t := range tokens {
		if isMacroWhitespaceToken(t) || t.kind == macroTokComment {
			if b.Len() > 1 {
				pendingSpace = true
			}
			continue
		}
		if pendingSpace {
			b.WriteByte(' ')
			pendingSpace = false
		}
		switch t.kind {
		case macroTokString:
			inner := t.text
			if len(inner) >= 2 && inner[0] == '"' && inner[len(inner)-1] == '"' {
				inner = inner[1 : len(inner)-1]
			}
			// ISO C 6.10.3.2: escape \ and " of a string literal inside the result.
			b.WriteString(`\"`)
			b.WriteString(escapeStringifyText(inner))
			b.WriteString(`\"`)
		case macroTokChar:
			b.WriteString(escapeStringifyText(t.text))
		default:
			b.WriteString(t.text)
		}
	}
	b.WriteByte('"')
	return b.String()
}
