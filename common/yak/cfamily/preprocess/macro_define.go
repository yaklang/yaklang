package preprocess

import (
	"fmt"
	"strings"
	"unicode"
)

const vaArgsName = "__VA_ARGS__"

type functionMacro struct {
	params        []string
	variadic      bool
	variadicParam string
	body          string
}

func (fm functionMacro) fixedParamCount() int {
	n := len(fm.params)
	if fm.variadic && n > 0 && fm.variadicParam != "" && fm.variadicParam != vaArgsName && fm.params[n-1] == fm.variadicParam {
		n--
	}
	return n
}

type collectResult struct {
	err    error
	tables macroTables
	output string
}

// scanMacroTablesFromSource collects function/object macros without modifying src.
func scanMacroTablesFromSource(src string) macroTables {
	tables := newMacroTables()
	logical := directiveLogicalLines(src)
	for _, line := range logical {
		applyDirectiveToTables(line, tables, false)
	}
	return tables
}

func applyDirectiveToTables(line string, tables macroTables, stripDefines bool) (removedDefine bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || !strings.HasPrefix(trimmed, "#") {
		return false
	}
	directive := strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
	if directive == "" {
		return false
	}
	parts := strings.Fields(directive)
	if len(parts) == 0 {
		return false
	}
	switch parts[0] {
	case "define":
		if name, fm, ok := parseFunctionDefineSafe(directive); ok {
			tables.function[name] = fm
			delete(tables.object, name)
			return stripDefines
		}
		if name, body, ok := parseObjectDefineSafe(directive); ok {
			tables.object[name] = body
			delete(tables.function, name)
			return stripDefines
		}
	case "undef":
		if len(parts) >= 2 {
			name := parts[1]
			delete(tables.function, name)
			delete(tables.object, name)
		}
	}
	return false
}

// collectFunctionMacros parses #define / #undef in src, merges base tables, and strips collected defines.
func collectFunctionMacros(src string, base macroTables) collectResult {
	env := macroEnv{tables: cloneMacroTables(base)}
	logical := directiveLogicalLines(src)
	var outLines []string
	start := 0
	flush := func(end int) {
		if start < end {
			outLines = append(outLines, env.expandSource(strings.Join(logical[start:end], "\n")))
		}
	}
	for i, line := range logical {
		if DirectiveName(line) == "" {
			continue
		}
		flush(i)
		if env.err != nil {
			return collectResult{tables: env.tables, output: src, err: env.err}
		}
		if !applyDirectiveToTables(line, env.tables, true) {
			outLines = append(outLines, line)
		}
		env.forgetMacroTokens(ppFirstIdent(DirectiveRest(line)))
		start = i + 1
	}
	flush(len(logical))
	if env.err != nil {
		return collectResult{tables: env.tables, output: src, err: env.err}
	}
	return collectResult{tables: env.tables, output: strings.Join(outLines, "\n")}
}

func parseFunctionDefineSafe(directive string) (name string, fm functionMacro, ok bool) {
	name, fm, ok, err := parseFunctionDefine(directive)
	if err != nil || !ok {
		return "", functionMacro{}, false
	}
	return name, fm, true
}

func parseObjectDefineSafe(directive string) (name, body string, ok bool) {
	rest := strings.TrimSpace(strings.TrimPrefix(directive, "define"))
	if rest == "" {
		return "", "", false
	}
	i := 0
	for i < len(rest) && unicode.IsSpace(rune(rest[i])) {
		i++
	}
	start := i
	for i < len(rest) {
		r := rune(rest[i])
		if r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			i++
			continue
		}
		break
	}
	if i == start {
		return "", "", false
	}
	name = rest[start:i]
	for i < len(rest) && unicode.IsSpace(rune(rest[i])) {
		i++
	}
	// `#define WEPOLL_EXPORT` (empty replacement) is valid and must expand to nothing.
	if i >= len(rest) {
		return name, "", true
	}
	if rest[i] == '(' && findMatchingParen(rest, i) < 0 {
		return "", "", false
	}
	return name, strings.TrimSpace(rest[i:]), true
}

func parseFunctionDefine(directive string) (name string, fm functionMacro, ok bool, err error) {
	rest := strings.TrimSpace(strings.TrimPrefix(directive, "define"))
	if rest == "" {
		return "", fm, false, nil
	}
	i := 0
	for i < len(rest) && unicode.IsSpace(rune(rest[i])) {
		i++
	}
	start := i
	for i < len(rest) {
		r := rune(rest[i])
		if r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			i++
			continue
		}
		break
	}
	if i == start {
		return "", fm, false, nil
	}
	name = rest[start:i]
	// ISO C: function-like only when '(' immediately follows the name (no space).
	// "#define __ASSERT_VOID_CAST (void)" is object-like; treating it as
	// CAST(void) with an empty body expands CAST(0) to nothing and turns
	// glibc assert() into the invalid ternary "? :".
	if i >= len(rest) || rest[i] != '(' {
		return "", fm, false, nil
	}
	closeIdx := findMatchingParen(rest, i)
	if closeIdx < 0 {
		return "", fm, false, fmt.Errorf("unbalanced parentheses in #define %s", name)
	}
	paramText := rest[i+1 : closeIdx]
	params, variadic, variadicParam, err := parseMacroParams(paramText)
	if err != nil {
		return "", fm, false, err
	}
	for _, p := range params {
		if !isValidMacroParamName(p) {
			return "", fm, false, nil
		}
	}
	body := strings.TrimSpace(rest[closeIdx+1:])
	fm = functionMacro{params: params, variadic: variadic, variadicParam: variadicParam, body: body}
	return name, fm, true, nil
}

func findMatchingParen(s string, open int) int {
	if open >= len(s) || s[open] != '(' {
		return -1
	}
	depth := 0
	for i := open; i < len(s); i++ {
		if i+1 < len(s) && s[i:i+2] == "/*" {
			j := strings.Index(s[i+2:], "*/")
			if j < 0 {
				return -1
			}
			i += j + 3
			continue
		}
		if i+1 < len(s) && s[i:i+2] == "//" {
			j := strings.IndexByte(s[i:], '\n')
			if j < 0 {
				break
			}
			i += j
			continue
		}
		switch s[i] {
		case '"':
			i++
			for i < len(s) {
				if s[i] == '\\' && i+1 < len(s) {
					i += 2
					continue
				}
				if s[i] == '"' {
					break
				}
				i++
			}
		case '\'':
			i++
			for i < len(s) {
				if s[i] == '\\' && i+1 < len(s) {
					i += 2
					continue
				}
				if s[i] == '\'' {
					break
				}
				i++
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func parseMacroParams(paramText string) ([]string, bool, string, error) {
	paramText = strings.TrimSpace(paramText)
	if paramText == "" {
		return nil, false, "", nil
	}
	raw := splitMacroParamNames(paramText)
	var params []string
	variadic := false
	variadicParam := ""
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p == "..." {
			variadic = true
			variadicParam = vaArgsName
			continue
		}
		if strings.HasPrefix(p, "...") {
			return nil, false, "", fmt.Errorf("invalid variadic macro parameter: %q", p)
		}
		if strings.HasSuffix(p, "...") {
			variadic = true
			p = strings.TrimSpace(strings.TrimSuffix(p, "..."))
			variadicParam = p
		}
		if p == "" {
			continue
		}
		params = append(params, p)
	}
	return params, variadic, variadicParam, nil
}

func isValidMacroParamName(p string) bool {
	if p == "" {
		return false
	}
	for i, r := range p {
		if i == 0 {
			if r != '_' && !unicode.IsLetter(r) {
				return false
			}
			continue
		}
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func splitMacroParamNames(s string) []string {
	var parts []string
	var cur strings.Builder
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '(':
			depth++
			cur.WriteByte(c)
		case ')':
			depth--
			cur.WriteByte(c)
		case ',':
			if depth == 0 {
				parts = append(parts, cur.String())
				cur.Reset()
				continue
			}
			cur.WriteByte(c)
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	return parts
}
