package preprocess

import (
	"slices"
	"strings"
)

// Includes get a new conditional stack, but build flags and macro
// definitions live for the entire translation unit.
type buildFlags struct {
	// Distinguish an explicit #undef from an unknown build flag.
	undefined map[string]bool
	// An empty marker defined under #ifndef FLAG is present iff FLAG is absent.
	markers map[string]string
}

func (f *buildFlags) undef(name string) {
	if f.undefined == nil {
		f.undefined = make(map[string]bool)
	}
	f.undefined[name] = true
	delete(f.markers, name)
}

// Build configuration headers sometimes emit #error followed by an empty
// definition. A placeholder for the missing flag itself stays symbolic in
// expressions. A separate marker still expands to nothing, but its presence
// carries the original condition into later executable code.
func (f *buildFlags) define(cond *ConditionalStack, lines []string, i int, line string) string {
	if f.markers != nil {
		delete(f.markers, ppFirstIdent(DirectiveRest(line)))
	}
	if i < 2 || DirectiveName(lines[i-1]) != "error" {
		return line
	}
	flag := guardName(lines[i-2])
	args := directiveTokens(line)
	if flag == "" || len(args) != 1 || args[0].kind != macroTokIdent {
		return line
	}
	name := args[0].text
	if name == flag {
		return "#define " + name + " " + name
	}
	if i+1 < len(lines) && DirectiveName(lines[i+1]) == "endif" && f.unknown(cond, flag) && !cond.isMacroDefined(name) {
		if f.markers == nil {
			f.markers = make(map[string]string)
		}
		f.markers[name] = flag
	}
	return line
}

func (f *buildFlags) unknown(cond *ConditionalStack, name string) bool {
	return name != "__cplusplus" && name != "__STDC__" && !cond.isMacroDefined(name) && !f.undefined[name]
}

// Only the SSA source views request a plan. Source searches, header guards
// and branches that change preprocessing state retain concrete semantics.
type statementCondition struct {
	name                    string
	positive                bool
	start, alternative, end int
	depth                   int
	declaration             string
	enabled                 bool
}

type statementPlan map[int]*statementCondition

func (p statementPlan) rewrite(i int, cond *ConditionalStack, flags *buildFlags) (string, bool) {
	group := p[i]
	if group == nil {
		return "", false
	}
	switch i {
	case group.start:
		if !cond.Active() {
			return "", false
		}
		// Test presence, not the macro value (which may be zero), and
		// avoid reading a local variable named like the macro.
		name, negate := group.name, "!"
		if flag := flags.markers[name]; flag != "" {
			name = flag
			if !group.positive {
				negate = ""
			}
		} else if group.positive || !flags.unknown(cond, name) {
			return "", false
		}
		group.enabled = true
		return group.declaration + "if (" + negate + "__yak_defined_" + name + ") {", true
	case group.alternative:
		return "} else {", group.enabled
	case group.end:
		return "}", group.enabled
	}
	return "", false
}

// A declaration in both alternatives belongs to the enclosing block, not
// to either new if body. Hoist the common scalar and expand its initializers
// on their original lines. Keep the assignment coordinates unchanged.
func (p statementPlan) typePrefix(i int, line string) int {
	group := p[i]
	if group == nil || !group.enabled || group.declaration == "" || (i != group.start+1 && i != group.alternative+1) {
		return 0
	}
	typ, _, _ := strings.Cut(group.declaration, " ")
	return len(line) - len(strings.TrimLeft(line, " \t")) + len(typ)
}

func scalarDeclaration(line string) string {
	line = strings.TrimLeft(line, " \t")
	typ, rest := splitFirstIdent(line)
	switch typ {
	case "int", "long", "short", "char", "float", "double", "bool", "_Bool", "unsigned", "signed":
	default:
		return ""
	}
	name, rest := splitFirstIdent(rest)
	rest = strings.TrimSpace(rest)
	if name == "" || !strings.HasPrefix(rest, "=") || !strings.HasSuffix(rest, ";") || strings.ContainsAny(rest[:len(rest)-1], ",;{}") {
		return ""
	}
	return typ + " " + name + "; "
}

func (p statementPlan) record(group *statementCondition, end int, lines []string) {
	group.end = end
	p[group.start], p[end] = group, group
	if group.alternative < 0 {
		return
	}
	p[group.alternative] = group
	if group.alternative != group.start+2 || end != group.alternative+2 {
		return
	}
	a, b := group.start+1, group.alternative+1
	if decl := scalarDeclaration(lines[a]); decl != "" && decl == scalarDeclaration(lines[b]) {
		group.declaration = decl
		p[a], p[b] = group, group
	}
}

func planStatementConditions(lines []string) statementPlan {
	// Skip ordinary include guards without tokenizing the entire header.
	body := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, "{") })
	if body < 0 || !slices.ContainsFunc(lines[body+1:], func(line string) bool {
		return strings.Contains(line, "#") && (strings.Contains(line, "ifdef") || strings.Contains(line, "ifndef") || strings.Contains(line, "defined"))
	}) {
		return nil
	}
	var state macroScanState
	var tokens []macroToken
	var stack []*statementCondition
	var blocks []bool
	var parens int
	var last string
	lastEffect := -1
	plan := make(statementPlan)
	boundary := func() bool { return last == "{" || last == ";" || last == "}" }
	for i, line := range lines {
		scanMacroSource(line, &state, &tokens)
		tokens = slices.DeleteFunc(tokens, isMacroWhitespaceToken)
		if len(tokens) == 0 {
			continue
		}
		if tokens[0].text != "#" {
			for _, t := range tokens {
				switch t.text {
				case "(":
					parens++
				case ")":
					if parens > 0 {
						parens--
					}
				case "{":
					// Exclude file, aggregate, and initializer scopes.
					nested := len(blocks) > 0 && blocks[len(blocks)-1] && (boundary() || last == "else" || last == "do")
					blocks = append(blocks, last == ")" || nested)
				case "}":
					if len(blocks) > 0 {
						blocks = blocks[:len(blocks)-1]
					}
				}
				last = t.text
			}
			continue
		}
		directive := DirectiveName(line)
		switch directive {
		case "if", "ifdef", "ifndef":
			var group *statementCondition
			if parens == 0 && len(blocks) > 0 && blocks[len(blocks)-1] && boundary() {
				name := guardName(line)
				if directive == "ifdef" && len(tokens) == 3 && tokens[2].kind == macroTokIdent {
					name = tokens[2].text
				}
				if name != "" {
					group = &statementCondition{name: name, positive: directive == "ifdef", start: i, alternative: -1, depth: len(blocks)}
				}
			}
			stack = append(stack, group)
		case "else", "endif":
			if len(stack) == 0 {
				continue
			}
			top := len(stack) - 1
			group := stack[top]
			if group != nil && (group.start < lastEffect || parens != 0 || len(tokens) != 2 || len(blocks) != group.depth || !boundary()) {
				group = nil
			}
			if directive == "else" {
				if group != nil && group.alternative == -1 {
					group.alternative = i
				} else {
					stack[top] = nil
				}
				continue
			}
			stack = stack[:top]
			if group != nil {
				plan.record(group, i, lines)
			}
		default:
			// A #define, #include or other directive in either arm
			// could affect later expansions outside the group.
			lastEffect = i
		}
	}
	return plan
}
