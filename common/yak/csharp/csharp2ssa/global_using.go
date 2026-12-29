package csharp2ssa

import (
	"bytes"
	"regexp"
	"slices"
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
type csharpFileScan struct {
	namespaceName                    string
	namespaceNames, globalDirectives []string
	usings                           []csharpScannedUsing
}

const csharpRuleNamespace, csharpRuleUsing = minirehs.PatternID(0), minirehs.PatternID(1)

var (
	csharpPlanRules        = planscan.MustRuleSet("csharp", planscan.Rule{ID: csharpRuleNamespace, Expr: `\bnamespace\s+[A-Za-z_@][A-Za-z0-9_.@\s]*?(?:\{|;)`}, planscan.Rule{ID: csharpRuleUsing, Expr: `\b(?:global\s+)?using\s+(?:static\s+)?[^;{}]+;`})
	csharpInactiveRe       = regexp.MustCompile(`(?ms)^[ \t]*#[ \t]*if[ \t]+false\b[\s\S]*?^[ \t]*#[ \t]*(?:endif|else|elif)\b`)
	csharpNonNewlineRe     = regexp.MustCompile(`[^\r\n]`)
	csharpBraceRe          = regexp.MustCompile(`[{}]`)
	csharpNamespaceParseRe = regexp.MustCompile(`(?s)^\s*namespace\s+([A-Za-z_@][A-Za-z0-9_@]*(?:\s*\.\s*[A-Za-z_@][A-Za-z0-9_@]*)*)\s*(\{|;)\s*$`)
	csharpUsingParseRe     = regexp.MustCompile(`(?s)^\s*(global\s+)?using\s+(?:static\s+)?(?:[A-Za-z_@][A-Za-z0-9_]*\s*=\s*)?([A-Za-z_@][A-Za-z0-9_.@:<>?,\[\]\s]*?)\s*;$`)
)

func maskCSharpInactive(src []byte) []byte {
	if !bytes.Contains(src, []byte("#if")) {
		return src
	}
	return csharpInactiveRe.ReplaceAllFunc(src, func(m []byte) []byte { return csharpNonNewlineRe.ReplaceAll(m, []byte(" ")) })
}
func csharpNamespaceOnlyScope(stack []string) bool { return !slices.Contains(stack, "") }
func csharpActiveNamespace(stack []string, fileScoped string) string {
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i] != "" {
			return stack[i]
		}
	}
	return fileScoped
}
func scanCSharpFileWithSession(session *planscan.Session, source string) csharpFileScan {
	res, err := session.ScanSource(maskCSharpInactive([]byte(source)), planscan.CommentFamilyC, planscan.MaskConfig{})
	if err != nil {
		return csharpFileScan{}
	}
	return scanCSharpResult(res)
}

func scanCSharpResult(res planscan.ScanResult) csharpFileScan {
	scan := csharpFileScan{}
	braces := csharpBraceRe.FindAllIndex(res.Code, -1)
	var stack []string
	fileScoped := ""
	cursor, braceIdx := 0, 0
	advance := func(to int) {
		for ; braceIdx < len(braces) && braces[braceIdx][0] < to; braceIdx++ {
			pos := braces[braceIdx][0]
			if pos < cursor {
				continue
			}
			if res.Code[pos] == '{' {
				stack = append(stack, "")
			} else if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			cursor = pos + 1
		}
		if to > cursor {
			cursor = to
		}
	}
	for _, m := range res.Matches {
		if m.From < cursor {
			continue
		}
		advance(m.From)
		snippet := string(res.Masked[m.From:m.To])
		switch m.ID {
		case csharpRuleNamespace:
			if parts := csharpNamespaceParseRe.FindStringSubmatch(snippet); parts != nil && csharpNamespaceOnlyScope(stack) {
				name := strings.Join(strings.Fields(parts[1]), "")
				if parent := csharpActiveNamespace(stack, fileScoped); parent != "" {
					name = parent + "." + name
				}
				if scan.namespaceName == "" {
					scan.namespaceName = name
				}
				scan.namespaceNames = appendUnique(scan.namespaceNames, name)
				if parts[2] == "{" {
					stack = append(stack, name)
				} else if len(stack) == 0 && fileScoped == "" {
					fileScoped = name
				}
			}
		case csharpRuleUsing:
			if parts := csharpUsingParseRe.FindStringSubmatch(snippet); parts != nil {
				target, global := strings.Join(strings.Fields(parts[2]), ""), parts[1] != ""
				if target != "" && (!global || (len(stack) == 0 && fileScoped == "")) && (global || csharpNamespaceOnlyScope(stack)) {
					scan.usings = append(scan.usings, csharpScannedUsing{target: target, global: global})
					if global {
						scan.globalDirectives = append(scan.globalDirectives, strings.TrimSpace(snippet))
					}
				}
			}
		}
		cursor = m.To
	}
	return scan
}
func scanCSharpFile(source string) csharpFileScan {
	session, err := planscan.OpenSession(csharpPlanRules, csharpPlanRules.Allowed(true))
	if err != nil {
		return csharpFileScan{}
	}
	defer session.Close()
	return scanCSharpFileWithSession(session, source)
}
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
