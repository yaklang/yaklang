package preprocess

import "strings"

// MacroTables holds function-like and object-like macros for expansion.
type MacroTables struct {
	Function map[string]FunctionMacro
	Object   map[string]string
}

// FunctionMacro describes a function-like #define.
type FunctionMacro struct {
	Params        []string
	Variadic      bool
	VariadicParam string
	Body          string
}

func NewMacroTables() MacroTables {
	t := newMacroTables()
	return macroTablesToExport(t)
}

// ScanMacroTablesFromSource collects function/object macros without modifying src.
func ScanMacroTablesFromSource(src string) MacroTables {
	return MacroTablesFromInternal(scanMacroTablesFromSource(src))
}

func (m MacroTables) Clone() MacroTables {
	return macroTablesToExport(cloneMacroTables(exportToMacroTables(m)))
}

func (m *MacroTables) MergeFrom(other MacroTables) {
	if m.Function == nil {
		m.Function = make(map[string]FunctionMacro)
	}
	if m.Object == nil {
		m.Object = make(map[string]string)
	}
	for k, v := range other.Function {
		m.Function[k] = v
	}
	for k, v := range other.Object {
		m.Object[k] = v
	}
}

func (m MacroTables) ToInternal() macroTables {
	return exportToMacroTables(m)
}

func MacroTablesFromInternal(t macroTables) MacroTables {
	return macroTablesToExport(t)
}

func exportToMacroTables(m MacroTables) macroTables {
	out := newMacroTables()
	for k, v := range m.Function {
		out.function[k] = functionMacro{
			params:        v.Params,
			variadic:      v.Variadic,
			variadicParam: v.VariadicParam,
			body:          v.Body,
		}
	}
	for k, v := range m.Object {
		out.object[k] = v
	}
	return out
}

func macroTablesToExport(t macroTables) MacroTables {
	out := MacroTables{
		Function: make(map[string]FunctionMacro, len(t.function)),
		Object:   make(map[string]string, len(t.object)),
	}
	for k, v := range t.function {
		out.Function[k] = FunctionMacro{
			Params:        v.params,
			Variadic:      v.variadic,
			VariadicParam: v.variadicParam,
			Body:          v.body,
		}
	}
	for k, v := range t.object {
		out.Object[k] = v
	}
	return out
}

// ExpandSourceWithTables expands macros in src using tables (no local #define collection).
func ExpandSourceWithTables(src string, tables MacroTables) string {
	var st macroScanState
	return ExpandSourceWithTablesState(src, tables, &st)
}

// ExpandSourceWithTablesState expands macros while preserving block-comment state across calls.
func ExpandSourceWithTablesState(src string, tables MacroTables, st *macroScanState) string {
	env := newMacroEnvFromTables(tables)
	expanded := env.expandSourceWithState(src, st)
	return CollapsePreprocessorContinuations(expanded)
}

// ExpandAndStripDefines collects local #define/#undef, merges base tables, expands, strips defines.
func ExpandAndStripDefines(src string, base MacroTables) (string, MacroTables) {
	collected := collectFunctionMacros(src, exportToMacroTables(base))
	expanded := CollapsePreprocessorContinuations(collected.output)
	return expanded, MacroTablesFromInternal(collected.tables)
}

// CollapsePreprocessorContinuations removes backslash-newline sequences.
func CollapsePreprocessorContinuations(src string) string {
	return collapsePreprocessorContinuations(src)
}

// JoinLogicalLines merges physical lines connected by trailing backslash continuations.
func JoinLogicalLines(src string) []string {
	return joinLogicalLines(src)
}

// ApplyDefineLine applies a #define/#undef line to tables; returns true if a define was consumed.
// Mutates Function/Object maps in place (does not replace the map pointers), so shared
// MacroTables references stay consistent after updates.
func ApplyDefineLine(line string, tables *MacroTables, strip bool) bool {
	if tables == nil {
		return false
	}
	if tables.Function == nil {
		tables.Function = make(map[string]FunctionMacro)
	}
	if tables.Object == nil {
		tables.Object = make(map[string]string)
	}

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
			tables.Function[name] = FunctionMacro{
				Params:        fm.params,
				Variadic:      fm.variadic,
				VariadicParam: fm.variadicParam,
				Body:          fm.body,
			}
			delete(tables.Object, name)
			return strip
		}
		if name, body, ok := parseObjectDefineSafe(directive); ok {
			tables.Object[name] = body
			delete(tables.Function, name)
			return strip
		}
	case "undef":
		if len(parts) >= 2 {
			name := parts[1]
			delete(tables.Function, name)
			delete(tables.Object, name)
		}
	}
	return false
}

// applyDefineLineIncremental applies one #define line to the exported tables and,
// when an expander is already built, to that expander as well. Both are updated
// in place: rebuilding the expander tables after every #define/#undef copies the
// entire macro table, which is quadratic in a macro-heavy include closure.
//
// It mirrors ApplyDefineLine's semantics (a function-like define replaces an
// object-like one and vice versa) and reports whether the line was consumed.
func applyDefineLineIncremental(line string, tables *MacroTables, env *macroEnv) bool {
	if tables == nil {
		return false
	}
	directive, ok := macroDirectiveText(line)
	if !ok {
		return false
	}
	// parseObjectDefineSafe only trims a leading "define"; without this guard an
	// #include or #undef line could be recorded as a macro named "include"/"undef".
	fields := strings.Fields(directive)
	if len(fields) == 0 || fields[0] != "define" {
		return false
	}
	if name, fm, ok := parseFunctionDefineSafe(directive); ok {
		if tables.Function == nil {
			tables.Function = make(map[string]FunctionMacro)
		}
		tables.Function[name] = FunctionMacro{
			Params:        fm.params,
			Variadic:      fm.variadic,
			VariadicParam: fm.variadicParam,
			Body:          fm.body,
		}
		delete(tables.Object, name)
		env.applyFunctionMacro(name, fm)
		return true
	}
	if name, body, ok := parseObjectDefineSafe(directive); ok {
		if tables.Object == nil {
			tables.Object = make(map[string]string)
		}
		tables.Object[name] = body
		delete(tables.Function, name)
		env.applyObjectMacro(name, body)
		return true
	}
	return false
}

// undefineMacroIncremental removes name from the exported tables and the
// expander without rebuilding either.
func undefineMacroIncremental(name string, tables *MacroTables, env *macroEnv) {
	if name == "" {
		return
	}
	if tables != nil {
		delete(tables.Function, name)
		delete(tables.Object, name)
	}
	env.undefineMacro(name)
}

func macroDirectiveText(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || !strings.HasPrefix(trimmed, "#") {
		return "", false
	}
	directive := strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
	if directive == "" {
		return "", false
	}
	if fields := strings.Fields(directive); len(fields) == 0 {
		return "", false
	}
	return directive, true
}

// ParseIncludePath extracts the path from #include "..." / #include <...>
// and the Objective-C equivalent #import "..." / #import <...>.
func ParseIncludePath(line string) (path string, system bool, ok bool) {
	trimmed := trimDirectiveLine(line)
	if trimmed == "" {
		return "", false, false
	}
	keyword := ""
	switch {
	case strings.HasPrefix(trimmed, "include") &&
		(len(trimmed) == 7 || trimmed[7] == ' ' || trimmed[7] == '\t'):
		keyword = "include"
	case strings.HasPrefix(trimmed, "import") &&
		(len(trimmed) == 6 || trimmed[6] == ' ' || trimmed[6] == '\t'):
		keyword = "import"
	default:
		return "", false, false
	}
	rest := trimSpace(trimmed[len(keyword):])
	if len(rest) >= 2 && rest[0] == '"' {
		end := strings.Index(rest[1:], `"`)
		if end >= 0 {
			return rest[1 : 1+end], false, true
		}
	}
	if len(rest) >= 2 && rest[0] == '<' {
		end := strings.Index(rest, ">")
		if end > 1 {
			return rest[1:end], true, true
		}
	}
	return "", false, false
}

// DirectiveName returns the first token of a # directive line (e.g. "if", "define", "include").
// Only the leading identifier run counts, so comments without separating
// whitespace (`#endif// x`, `#endif/* x */`) and parenthesized conditions
// (`#if(x)`) still yield the directive name.
func DirectiveName(line string) string {
	trimmed := trimDirectiveLine(line)
	if trimmed == "" {
		return ""
	}
	i := 0
	for i < len(trimmed) && isDirectiveNameByte(trimmed[i]) {
		i++
	}
	return trimmed[:i]
}

// DirectiveRest returns everything after the directive name.
func DirectiveRest(line string) string {
	trimmed := trimDirectiveLine(line)
	name := DirectiveName(line)
	if name == "" || len(name) >= len(trimmed) {
		return ""
	}
	return trimSpace(trimmed[len(name):])
}

func isDirectiveNameByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func trimDirectiveLine(line string) string {
	trimmed := trimSpace(line)
	if trimmed == "" || trimmed[0] != '#' {
		return ""
	}
	return trimSpace(trimmed[1:])
}

func splitDirectiveFields(directive string) []string {
	var parts []string
	var cur strings.Builder
	inQuote := byte(0)
	for i := 0; i < len(directive); i++ {
		c := directive[i]
		if inQuote != 0 {
			cur.WriteByte(c)
			if c == inQuote && (i == 0 || directive[i-1] != '\\') {
				inQuote = 0
			}
			continue
		}
		switch c {
		case '"', '<':
			inQuote = c
			cur.WriteByte(c)
		case '>':
			cur.WriteByte(c)
		case ' ', '\t':
			if cur.Len() > 0 {
				parts = append(parts, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	return parts
}

func joinDirectiveRest(directive, first string) string {
	idx := indexDirectiveField(directive, first)
	if idx < 0 || idx+len(first) >= len(directive) {
		return ""
	}
	return trimSpace(directive[idx+len(first):])
}

func indexDirectiveField(directive, field string) int {
	// find field as whole token at start
	if len(directive) >= len(field) && directive[:len(field)] == field {
		if len(directive) == len(field) || directive[len(field)] == ' ' || directive[len(field)] == '\t' {
			return 0
		}
	}
	return -1
}

func trimSpace(s string) string {
	s = strings.TrimRight(s, "\r")
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	j := len(s)
	for j > i && (s[j-1] == ' ' || s[j-1] == '\t' || s[j-1] == '\r') {
		j--
	}
	return s[i:j]
}
