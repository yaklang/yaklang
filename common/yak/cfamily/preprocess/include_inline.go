package preprocess

import (
	"errors"
	"maps"
	"strings"
)

// ErrIncludeDepth means a reachable header would exceed the nesting limit.
var ErrIncludeDepth = errors.New("preprocessor include depth exceeded")

// ErrIncludeBudget bounds fan-out independently of the active include depth.
var ErrIncludeBudget = errors.New("preprocessor include expansion budget exceeded")

// A header can be expanded repeatedly with different macro bindings. Only
// active recursion and an executed pragma once unconditionally suppress it.
type includeState struct {
	active bool
	once   bool
	guard  string
}

type tuExpandCtx struct {
	tu           *tuProcessor
	env          *MacroEnvironment
	cond         *ConditionalStack
	localTables  MacroTables
	expandEnv    *macroEnv
	commentState *macroScanState
	fromPath     string
	headers      map[string]*includeState
	includeDepth int
	includesLeft int
	bytesLeft    int
	collectOnly  int
	typeAcc      headerStmtAcc
	// pendingExpand holds a macro invocation split over several source lines.
	pendingExpand []string
	pendingScan   macroParenScan
	// pendingNeedParen remembers a line ending in a function-like macro name;
	// the opening '(' may appear on a following line after whitespace.
	pendingNeedParen bool
}

func (tu *tuProcessor) run(src string) (string, error) {
	// tu.base is built per translation unit by PreprocessTU and nothing else
	// holds it, so the TU can mutate it directly. Cloning it here copied the
	// whole macro table (three map passes) only to be mutated immediately.
	localTables := tu.base
	for _, line := range tu.project.config.PredefinedMacros {
		ApplyDefineLine(line, &localTables, true)
	}
	env := &MacroEnvironment{tables: localTables}
	// An #undef in an included file also affects the parent, but not other TUs.
	if len(tu.defs) != 0 {
		tu.defs = maps.Clone(tu.defs)
	}
	cond := NewConditionalStack(env, tu.defs)
	var commentState macroScanState

	ctx := &tuExpandCtx{
		tu:           tu,
		env:          env,
		cond:         cond,
		localTables:  localTables,
		expandEnv:    newMacroEnvFromTables(localTables),
		commentState: &commentState,
		fromPath:     tu.entryPath,
		headers:      map[string]*includeState{tu.entryPath: {active: true}},
		includesLeft: tu.project.config.MaxIncludeExpansions,
		bytesLeft:    tu.project.config.MaxIncludeBytes,
	}
	if ctx.includesLeft <= 0 {
		ctx.includesLeft = 4096
	}
	if ctx.bytesLeft <= 0 {
		ctx.bytesLeft = 32 << 20
	}
	outLines := ctx.expandSource(directiveLogicalLines(src), tu.entryPath)
	if ctx.expandEnv.err != nil {
		return "", ctx.expandEnv.err
	}
	out := strings.Join(outLines, "\n")
	// Single collapse at end (logical lines already joined; macro bodies may reintroduce \\n).
	out = CollapsePreprocessorContinuations(out)
	out = StripPragmaOperator(out)
	// Translation phase 6: join string literals that macro expansion placed side by side.
	// Objective-C uses the same C-family token preparation (long long, strings).
	if lower := strings.ToLower(tu.entryPath); strings.HasSuffix(lower, ".c") || strings.HasSuffix(lower, ".m") || strings.HasSuffix(lower, ".mm") {
		return PrepareCParserSource(out), nil
	}
	return ConcatAdjacentStringLiterals(out), nil
}

func (ctx *tuExpandCtx) expandSource(lines []string, filePath string) []string {
	prevFrom := ctx.fromPath
	ctx.fromPath = normalizeSlash(filePath)
	defer func() { ctx.fromPath = prevFrom }()

	var outLines []string
	for i, line := range lines {
		if ctx.expandEnv.err != nil {
			return nil
		}
		// A line inside a block comment is comment text, not a directive, and
		// nothing in it can expand. Consume it for the scan state so the
		// closing */ is seen, then keep it verbatim.
		if ctx.commentState.inBlockComment {
			advanceMacroScanState(line, ctx.commentState)
			outLines = append(outLines, line)
			continue
		}
		if handleCondDirective(ctx.cond, line) {
			continue
		}
		if !ctx.cond.Active() {
			continue
		}

		if incPath, system, ok := ParseIncludePath(line); ok {
			included := ctx.ingestInclude(incPath, system)
			// Keep the entry file's line numbers when an include emits no
			// text. Padding nested headers would shift the caller's lines.
			if ctx.includeDepth == 0 && len(included) == 0 {
				outLines = append(outLines, "")
			} else {
				outLines = append(outLines, included...)
			}
			continue
		}

		directive := DirectiveName(line)
		if directive == "pragma" {
			if args := directiveTokens(line); len(args) == 1 && args[0].isIdent("once") {
				ctx.headers[ctx.fromPath].once = true
				continue
			}
		}
		switch directive {
		case "define":
			// Missing build configuration sometimes has a #error followed
			// by a placeholder definition. Keep the identifier symbolic in
			// expressions while preserving #ifdef and the original #error.
			if i >= 2 && DirectiveName(lines[i-1]) == "error" && DirectiveName(lines[i-2]) == "ifndef" {
				name := strings.TrimSpace(DirectiveRest(line))
				if name != "" && ppFirstIdent(name) == name && strings.TrimSpace(DirectiveRest(lines[i-2])) == name {
					line = "#define " + name + " " + name
				}
			}
			if applyDefineLineIncremental(line, &ctx.localTables, ctx.expandEnv) {
				continue
			}
			if ctx.collectOnly > 0 {
				continue
			}
			outLines = append(outLines, line)
		case "undef":
			if macro := ppFirstIdent(DirectiveRest(line)); macro != "" {
				delete(ctx.tu.defs, macro)
				undefineMacroIncremental(macro, &ctx.localTables, ctx.expandEnv)
			}
			if ctx.collectOnly > 0 {
				continue
			}
			outLines = append(outLines, line)
		default:
			if ctx.collectOnly > 0 {
				outLines = append(outLines, ctx.takeHeaderTypeLines(line)...)
				continue
			}
			if len(ctx.pendingExpand) > 0 {
				if ctx.pendingNeedParen {
					trimmed := strings.TrimSpace(line)
					if trimmed == "" {
						ctx.pendingExpand = append(ctx.pendingExpand, line)
						continue
					}
					if trimmed[0] == '(' {
						ctx.pendingExpand = append(ctx.pendingExpand, line)
						ctx.pendingScan.feed(line)
						ctx.pendingNeedParen = false
						if ctx.pendingScan.depth == 0 {
							joined := strings.Join(ctx.pendingExpand, "\n")
							expanded := ctx.expandEnv.expandSourceWithState(joined, ctx.commentState)
							outLines = append(outLines, strings.Split(expanded, "\n")...)
							ctx.pendingExpand = nil
							ctx.pendingScan = macroParenScan{}
						}
						continue
					}
					// The next non-blank line did not start a function-like
					// invocation. Publish the buffered line and process this one.
					joined := strings.Join(ctx.pendingExpand, "\n")
					expanded := ctx.expandEnv.expandSourceWithState(joined, ctx.commentState)
					outLines = append(outLines, strings.Split(expanded, "\n")...)
					ctx.pendingExpand = nil
					ctx.pendingScan = macroParenScan{}
					ctx.pendingNeedParen = false
				} else {
					ctx.pendingExpand = append(ctx.pendingExpand, line)
					ctx.pendingScan.feed(line)
					if ctx.pendingScan.depth == 0 {
						joined := strings.Join(ctx.pendingExpand, "\n")
						expanded := ctx.expandEnv.expandSourceWithState(joined, ctx.commentState)
						outLines = append(outLines, strings.Split(expanded, "\n")...)
						ctx.pendingExpand = nil
						ctx.pendingScan = macroParenScan{}
					}
					continue
				}
			}
			if !ctx.expandEnv.lineMayNeedExpand(line) {
				outLines = append(outLines, line)
				continue
			}
			var scan macroParenScan
			scan.feed(line)
			if scan.depth > 0 {
				// A macro invocation may span lines (TEST_CASE("x" * tag(...))).
				// Join until the parentheses balance, then expand once.
				ctx.pendingExpand = []string{line}
				ctx.pendingScan = scan
				ctx.pendingNeedParen = false
				continue
			}
			if trailingFunctionMacro(line, ctx.expandEnv) {
				// A newline is whitespace between a function-like macro name
				// and its opening parenthesis (SHADER_STRING\n(...)).
				ctx.pendingExpand = []string{line}
				ctx.pendingScan = scan
				ctx.pendingNeedParen = true
				continue
			}
			expanded := ctx.expandEnv.expandSourceWithState(line, ctx.commentState)
			outLines = append(outLines, expanded)
		}
	}
	if len(ctx.pendingExpand) > 0 {
		if ctx.pendingNeedParen {
			joined := strings.Join(ctx.pendingExpand, "\n")
			expanded := ctx.expandEnv.expandSourceWithState(joined, ctx.commentState)
			outLines = append(outLines, strings.Split(expanded, "\n")...)
		} else {
			// Unbalanced to EOF: keep the original text instead of dropping code.
			outLines = append(outLines, ctx.pendingExpand...)
		}
		ctx.pendingExpand = nil
		ctx.pendingScan = macroParenScan{}
		ctx.pendingNeedParen = false
	}
	if ctx.collectOnly > 0 {
		if _, lines, keep := ctx.typeAcc.flush(); keep {
			outLines = append(outLines, ctx.expandHeaderTypeLines(lines)...)
		}
	}
	return outLines
}

// trailingFunctionMacro reports whether the final token on a line names a
// function-like macro. Its opening parenthesis may follow on later lines.
func trailingFunctionMacro(line string, env *macroEnv) bool {
	if env == nil || len(env.tables.function) == 0 {
		return false
	}
	tokens := tokenizeMacroSource(line)
	i := len(tokens) - 1
	for i >= 0 && isMacroWhitespaceToken(tokens[i]) {
		i--
	}
	if i < 0 || tokens[i].kind != macroTokIdent {
		return false
	}
	_, ok := env.tables.function[tokens[i].text]
	return ok
}

func (ctx *tuExpandCtx) takeHeaderTypeLines(line string) []string {
	done, lines, keep := ctx.typeAcc.feed(line)
	if !done || !keep {
		return nil
	}
	return ctx.expandHeaderTypeLines(lines)
}

func (ctx *tuExpandCtx) expandHeaderTypeLines(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if ctx.expandEnv.lineMayNeedExpand(line) {
			line = ctx.expandEnv.expandSourceWithState(line, ctx.commentState)
		}
		out = append(out, line)
	}
	return out
}

// ingestInclude imports project code when requested. External libraries contribute only macros and types.
func (ctx *tuExpandCtx) ingestInclude(incPath string, system bool) []string {
	if ctx.tu == nil || ctx.tu.project == nil || ctx.tu.project.resolver == nil {
		return nil
	}
	max := ctx.tu.project.config.MaxIncludeDepth
	if max <= 0 {
		max = 64
	}
	h, ok := ctx.tu.project.resolver.ResolveHeader(incPath, system, ctx.fromPath)
	if !ok {
		return nil
	}
	state := ctx.headers[h.Path]
	if state != nil && (state.active || state.once || ctx.cond.isMacroDefined(state.guard)) {
		return nil
	}
	if ctx.includeDepth >= max {
		ctx.expandEnv.err = ErrIncludeDepth
		return nil
	}
	if ctx.includesLeft == 0 || len(h.Content) > ctx.bytesLeft {
		ctx.expandEnv.err = ErrIncludeBudget
		return nil
	}
	lines := directiveLogicalLines(string(h.Content))
	if state == nil {
		state = &includeState{guard: detectHeaderIncludeGuardLines(lines)}
		ctx.headers[h.Path] = state
	}
	ctx.includesLeft--
	ctx.bytesLeft -= len(h.Content)
	state.active = true

	savedCond := ctx.cond
	savedAcc := ctx.typeAcc
	savedCollect := ctx.collectOnly
	ctx.cond = NewConditionalStack(ctx.env, ctx.tu.defs)
	ctx.typeAcc = headerStmtAcc{}
	ctx.includeDepth++
	defer func() {
		state.active = false
		ctx.includeDepth--
		ctx.collectOnly = savedCollect
		ctx.cond = savedCond
		ctx.typeAcc = savedAcc
	}()
	if ctx.tu.headerUnit {
		ctx.collectOnly++
		ctx.expandSource(lines, h.Path)
		return nil
	}
	if ctx.tu.project.config.InlineProjectHeaders && !h.External {
		// Project headers may define functions and classes. Keep the header body
		// instead of extracting type declarations only.
		body := ctx.expandSource(lines, h.Path)
		// Macro-only headers often leave blank lines after preprocessing.
		// They contribute no tokens. Preserve the caller's include line in
		// that case, and keep the entire expansion when there is any code.
		for _, line := range body {
			if strings.TrimSpace(line) != "" {
				return body
			}
		}
		return nil
	}
	ctx.collectOnly++
	return ctx.expandSource(lines, h.Path)
}
