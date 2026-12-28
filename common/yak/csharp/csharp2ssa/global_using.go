package csharp2ssa

import (
	"strings"
	"sync"

	"github.com/yaklang/minirehs"
	csharpparser "github.com/yaklang/yaklang/common/yak/csharp/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
)

// A global using belongs to the whole C# compilation, not to the source file
// that contains it. Project files are parsed by independent singleFileBuilder
// values and their lazy bodies can run in later compile-unit batches, so the
// directives need a project-scoped, concurrency-safe registry.
type globalUsingState struct {
	mu         sync.RWMutex
	namespaces []string
	statics    []string
	aliases    map[string]string
	aliasTypes map[string]csharpparser.INamespace_or_type_nameContext
}

type globalUsingSnapshot struct {
	namespaces []string
	statics    []string
	aliases    map[string]string
	aliasTypes map[string]csharpparser.INamespace_or_type_nameContext
}

func newGlobalUsingSnapshot() globalUsingSnapshot {
	return globalUsingSnapshot{
		aliases:    make(map[string]string),
		aliasTypes: make(map[string]csharpparser.INamespace_or_type_nameContext),
	}
}

func appendUnique(values []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func (s *globalUsingSnapshot) addNamespace(path string) {
	s.namespaces = appendUnique(s.namespaces, path)
}

func (s *globalUsingSnapshot) addStatic(path string) {
	s.statics = appendUnique(s.statics, path)
}

func (s *globalUsingSnapshot) addAlias(name, target string, node csharpparser.INamespace_or_type_nameContext) {
	name, target = strings.TrimSpace(name), strings.TrimSpace(target)
	if name == "" || target == "" {
		return
	}
	if s.aliases == nil {
		s.aliases = make(map[string]string)
	}
	if s.aliasTypes == nil {
		s.aliasTypes = make(map[string]csharpparser.INamespace_or_type_nameContext)
	}
	s.aliases[name] = target
	if node != nil {
		s.aliasTypes[name] = node
	}
}

func (s *globalUsingState) replace(snapshot globalUsingSnapshot) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.namespaces = append([]string(nil), snapshot.namespaces...)
	s.statics = append([]string(nil), snapshot.statics...)
	s.aliases = cloneUsingAliases(snapshot.aliases)
	s.aliasTypes = cloneUsingAliasTypes(snapshot.aliasTypes)
	s.mu.Unlock()
}

func (s *globalUsingState) snapshot() globalUsingSnapshot {
	if s == nil {
		return newGlobalUsingSnapshot()
	}
	s.mu.RLock()
	snapshot := globalUsingSnapshot{
		namespaces: append([]string(nil), s.namespaces...),
		statics:    append([]string(nil), s.statics...),
		aliases:    cloneUsingAliases(s.aliases),
		aliasTypes: cloneUsingAliasTypes(s.aliasTypes),
	}
	s.mu.RUnlock()
	return snapshot
}

func (s *globalUsingState) addNamespace(path string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.namespaces = appendUnique(s.namespaces, path)
	s.mu.Unlock()
}

func (s *globalUsingState) addStatic(path string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.statics = appendUnique(s.statics, path)
	s.mu.Unlock()
}

func (s *globalUsingState) addAlias(name, target string, node csharpparser.INamespace_or_type_nameContext) {
	if s == nil {
		return
	}
	name, target = strings.TrimSpace(name), strings.TrimSpace(target)
	if name == "" || target == "" {
		return
	}
	s.mu.Lock()
	if s.aliases == nil {
		s.aliases = make(map[string]string)
	}
	if s.aliasTypes == nil {
		s.aliasTypes = make(map[string]csharpparser.INamespace_or_type_nameContext)
	}
	s.aliases[name] = target
	if node != nil {
		s.aliasTypes[name] = node
	}
	s.mu.Unlock()
}

func (b *singleFileBuilder) visibleUsings() []string {
	global := b.globalUsings.snapshot()
	ret := append([]string(nil), global.namespaces...)
	for _, path := range b.usings {
		ret = appendUnique(ret, path)
	}
	return ret
}

func (b *singleFileBuilder) visibleUsingStatics() []string {
	global := b.globalUsings.snapshot()
	ret := append([]string(nil), global.statics...)
	for _, path := range b.usingStatics {
		ret = appendUnique(ret, path)
	}
	return ret
}

func (b *singleFileBuilder) lookupUsingAlias(name string) (string, csharpparser.INamespace_or_type_nameContext, bool) {
	if target, ok := b.usingAlias[name]; ok {
		return target, b.usingAliasTypes[name], true
	}
	global := b.globalUsings.snapshot()
	target, ok := global.aliases[name]
	if !ok {
		return "", nil, false
	}
	return target, global.aliasTypes[name], true
}

func (b *singleFileBuilder) hasUsingAlias(name string) bool {
	_, _, ok := b.lookupUsingAlias(name)
	return ok
}

type csharpScannedUsing struct {
	target string
	global bool
}

// csharpFileScan is the project-planning view of one source file. It is kept
// deliberately smaller than an AST: compilation-unit partitioning needs only
// the declared namespace, import targets and the global-using snippets that are
// parsed into the project-wide registry below.
type csharpFileScan struct {
	namespaceName    string
	namespaceNames   []string
	usings           []csharpScannedUsing
	globalDirectives []string
}

const (
	csharpRuleNamespace minirehs.PatternID = iota
	csharpRuleGlobalUsing
	csharpRuleUsing
)

var csharpPlanRules = planscan.MustRuleSet("csharp",
	planscan.Rule{
		ID:   csharpRuleNamespace,
		Expr: `\bnamespace[ \t\r\n]+[A-Za-z_@][A-Za-z0-9_.@ \t\r\n]*?(?:\{|;)`,
	},
	planscan.Rule{
		ID:   csharpRuleGlobalUsing,
		Expr: `\bglobal\s+using\s+(?:static\s+)?[^;{}]+;`,
	},
	planscan.Rule{
		ID:             csharpRuleUsing,
		Expr:           `(?m)^[ \t]*using[ \t\r\n]+(?:static[ \t\r\n]+)?[^;{}]+;`,
		DependencyOnly: true,
	},
)

var csharpMaskConfig = planscan.MaskConfig{}

func isCSharpWordByte(c byte) bool {
	return c == '_' || c == '@' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}

func consumeCSharpWord(s string, i int) (string, int) {
	if i >= len(s) {
		return "", i
	}
	start := i
	if s[i] == '@' {
		i++
	}
	if i >= len(s) || !(s[i] == '_' || s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z' || s[i] >= 0x80) {
		return "", start
	}
	for i < len(s) && isCSharpWordByte(s[i]) {
		i++
	}
	return s[start:i], i
}

func csharpValidIdentifier(s string) bool {
	if s == "" {
		return false
	}
	_, end := consumeCSharpWord(s, 0)
	return end == len(s)
}

func csharpConsumeGenerics(s string, i int) (int, bool) {
	if i >= len(s) || s[i] != '<' {
		return i, true
	}
	depth := 0
	for i < len(s) {
		switch s[i] {
		case '<':
			depth++
			i++
		case '>':
			depth--
			i++
			if depth == 0 {
				return i, true
			}
		case ',', '.', '?', '[', ']', ':', '_', '@', ' ':
			i++
		default:
			if s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z' || s[i] >= '0' && s[i] <= '9' || s[i] >= 0x80 {
				i++
			} else {
				return i, false
			}
		}
	}
	return i, false
}

func csharpNamespaceOrTypeNameText(text string) (string, bool) {
	text = strings.Join(strings.Fields(text), "")
	if text == "" {
		return "", false
	}
	i := 0
	_, end := consumeCSharpWord(text, i)
	if end == i {
		return "", false
	}
	i = end
	if i+1 < len(text) && text[i] == ':' && text[i+1] == ':' {
		i += 2
		_, end = consumeCSharpWord(text, i)
		if end == i {
			return "", false
		}
		i = end
	}
	var ok bool
	if i, ok = csharpConsumeGenerics(text, i); !ok {
		return "", false
	}
	for i < len(text) {
		if text[i] != '.' {
			return "", false
		}
		i++
		_, end = consumeCSharpWord(text, i)
		if end == i {
			return "", false
		}
		i = end
		if i, ok = csharpConsumeGenerics(text, i); !ok {
			return "", false
		}
	}
	return text, true
}

func csharpSpaceDirective(snippet string) string {
	// Keep the directive parseable while matching the historical detached-AST
	// input shape, which separated punctuation tokens with spaces.
	var parts []string
	for i := 0; i < len(snippet); {
		c := snippet[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		if c == '_' || c == '@' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			start := i
			if c == '@' {
				i++
			}
			for i < len(snippet) && isCSharpWordByte(snippet[i]) {
				i++
			}
			parts = append(parts, snippet[start:i])
			continue
		}
		if c == ':' && i+1 < len(snippet) && snippet[i+1] == ':' {
			parts = append(parts, "::")
			i += 2
			continue
		}
		parts = append(parts, string(c))
		i++
	}
	return strings.Join(parts, " ")
}

func parseCSharpUsingSnippet(snippet string) (csharpScannedUsing, string, bool) {
	s := strings.TrimSpace(snippet)
	if !strings.HasSuffix(s, ";") {
		return csharpScannedUsing{}, "", false
	}
	s = strings.TrimSpace(strings.TrimSuffix(s, ";"))
	isGlobal := false
	word, next := consumeCSharpWord(s, 0)
	if word == "global" {
		isGlobal = true
		s = strings.TrimSpace(s[next:])
		word, next = consumeCSharpWord(s, 0)
	}
	if word != "using" {
		return csharpScannedUsing{}, "", false
	}
	s = strings.TrimSpace(s[next:])
	word, next = consumeCSharpWord(s, 0)
	if word == "static" {
		s = strings.TrimSpace(s[next:])
	}
	if s == "" {
		return csharpScannedUsing{}, "", false
	}
	// An alias assignment is the only '=' accepted by a using directive and
	// must immediately follow its single identifier. This rejects top-level
	// using declarations such as `using var handle = Open();`.
	if eq := strings.IndexByte(s, '='); eq >= 0 {
		prefix := strings.TrimSpace(s[:eq])
		if !csharpValidIdentifier(prefix) {
			return csharpScannedUsing{}, "", false
		}
		s = strings.TrimSpace(s[eq+1:])
	}
	if strings.Contains(s, "=") {
		return csharpScannedUsing{}, "", false
	}
	target, ok := csharpNamespaceOrTypeNameText(s)
	if !ok {
		return csharpScannedUsing{}, "", false
	}
	return csharpScannedUsing{target: target, global: isGlobal}, csharpSpaceDirective(snippet), true
}

type csharpScope struct {
	namespace string
}

func csharpActiveNamespace(stack []csharpScope, fileScoped string) string {
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i].namespace != "" {
			return stack[i].namespace
		}
	}
	return fileScoped
}

func csharpNamespaceOnlyScope(stack []csharpScope) bool {
	for _, scope := range stack {
		if scope.namespace == "" {
			return false
		}
	}
	return true
}

func scanCSharpFileWithSession(session *planscan.Session, source string) csharpFileScan {
	scan := csharpFileScan{}
	src := planscan.MaskCSharpInactive([]byte(source))
	masked, matches, err := session.ScanSource(src, planscan.CommentFamilyC, csharpMaskConfig)
	if err != nil {
		return scan
	}
	code := planscan.MaskCommentsAndStrings(src, planscan.CommentFamilyC, csharpMaskConfig)
	var stack []csharpScope
	fileScoped := ""
	cursor := 0
	advanceBraces := func(to int) {
		if to > len(code) {
			to = len(code)
		}
		for cursor < to {
			switch code[cursor] {
			case '{':
				stack = append(stack, csharpScope{})
			case '}':
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			}
			cursor++
		}
	}
	for _, m := range matches {
		if m.From < cursor {
			continue
		}
		advanceBraces(m.From)
		snippet := string(planscan.MaskedSlice(masked, m))
		switch m.ID {
		case csharpRuleNamespace:
			trimmed := strings.TrimSpace(snippet)
			delim := byte(0)
			if strings.HasSuffix(trimmed, "{") {
				delim = '{'
			} else if strings.HasSuffix(trimmed, ";") {
				delim = ';'
			}
			if delim == 0 {
				continue
			}
			body := strings.TrimSpace(strings.TrimSuffix(trimmed, string(delim)))
			word, next := consumeCSharpWord(body, 0)
			if word != "namespace" {
				continue
			}
			declaredText := strings.TrimSpace(body[next:])
			declared := strings.Join(strings.Fields(declaredText), "")
			if !csharpNamespaceTextValid(declared) {
				continue
			}
			namespaceName := declared
			if parent := csharpActiveNamespace(stack, fileScoped); parent != "" {
				namespaceName = parent + "." + declared
			}
			if scan.namespaceName == "" {
				scan.namespaceName = namespaceName
			}
			scan.namespaceNames = appendUnique(scan.namespaceNames, namespaceName)
			if delim == '{' {
				stack = append(stack, csharpScope{namespace: namespaceName})
			} else if len(stack) == 0 {
				if fileScoped == "" {
					fileScoped = namespaceName
				}
			}
			cursor = m.To
		case csharpRuleGlobalUsing, csharpRuleUsing:
			if m.ID == csharpRuleUsing && csharpPrevWord(masked, m.From) == "global" {
				cursor = m.To
				continue
			}
			using, directive, ok := parseCSharpUsingSnippet(snippet)
			if !ok {
				cursor = m.To
				continue
			}
			if using.global && (len(stack) != 0 || fileScoped != "") {
				cursor = m.To
				continue
			}
			if m.ID == csharpRuleUsing && !csharpNamespaceOnlyScope(stack) {
				cursor = m.To
				continue
			}
			scan.usings = append(scan.usings, using)
			if using.global {
				scan.globalDirectives = append(scan.globalDirectives, directive)
			}
			cursor = m.To
		default:
			cursor = m.To
		}
	}
	return scan
}

func csharpNamespaceTextValid(s string) bool {
	if s == "" {
		return false
	}
	for _, part := range strings.Split(s, ".") {
		if !csharpValidIdentifier(part) {
			return false
		}
	}
	return true
}

func csharpPrevWord(src []byte, offset int) string {
	i := offset - 1
	for i >= 0 && (src[i] == ' ' || src[i] == '\t' || src[i] == '\r' || src[i] == '\n') {
		i--
	}
	if i < 0 || !isCSharpWordByte(src[i]) {
		return ""
	}
	end := i + 1
	for i >= 0 && isCSharpWordByte(src[i]) {
		i--
	}
	return string(src[i+1 : end])
}

func scanCSharpFile(source string) csharpFileScan {
	session, err := planscan.OpenSession(csharpPlanRules, csharpPlanRules.Allowed(true))
	if err != nil {
		return csharpFileScan{}
	}
	defer session.Close()
	return scanCSharpFileWithSession(session, source)
}

// scanCSharpGlobalUsingDirectives remains as the focused helper used by the
// registry tests. Project planning calls scanCSharpFile directly and caches the
// complete result.
func scanCSharpGlobalUsingDirectives(source string) []string {
	return scanCSharpFile(source).globalDirectives
}

// prepareGlobalUsings starts a fresh project lifecycle. Parsing the small
// directive-only source gives aliases a detached structured AST (including
// nested generic arguments), while avoiding a second parse of full source
// files. The detached nodes remain valid after the temporary AST root and the
// real source-file AST roots are released.
func (s *SSABuilder) prepareGlobalUsings(directives []string) {
	snapshot := newGlobalUsingSnapshot()
	if len(directives) == 0 {
		s.globalUsings.replace(snapshot)
		return
	}

	ast, err := Frontend(strings.Join(directives, "\n"))
	if err == nil && ast != nil {
		for _, raw := range ast.AllUsing_directive() {
			directive, _ := raw.(*csharpparser.Using_directiveContext)
			if directive == nil || directive.KW_GLOBAL() == nil {
				continue
			}
			switch {
			case directive.Using_namespace_directive() != nil:
				ns, _ := directive.Using_namespace_directive().(*csharpparser.Using_namespace_directiveContext)
				if ns != nil && ns.Namespace_name() != nil {
					snapshot.addNamespace(ns.Namespace_name().GetText())
				}
			case directive.Using_static_directive() != nil:
				static, _ := directive.Using_static_directive().(*csharpparser.Using_static_directiveContext)
				if static != nil && static.Type_name() != nil {
					snapshot.addStatic(static.Type_name().GetText())
				}
			case directive.Using_alias_directive() != nil:
				alias, _ := directive.Using_alias_directive().(*csharpparser.Using_alias_directiveContext)
				if alias != nil && alias.Namespace_or_type_name() != nil {
					node := ssa.DetachAST(alias.Namespace_or_type_name())
					snapshot.addAlias(identText(alias.Identifier()), alias.Namespace_or_type_name().GetText(), node)
				}
			}
		}
		ssa.ReleaseASTRoot(ast)
	}
	s.globalUsings.replace(snapshot)
}
