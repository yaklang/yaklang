package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/tools/reflect-prune-link/linkfilter"
)

const (
	directiveKeep = "yak:reflect-keep"
	directiveDeny = "yak:reflect-deny"
)

// GormHookMethods is the set of method names GORM resolves reflectively over a
// model type. TableName is included because gorm also calls it through
// reflection when a model overrides it.
var GormHookMethods = map[string]struct{}{
	"BeforeSave":   {},
	"BeforeCreate": {},
	"BeforeUpdate": {},
	"BeforeDelete": {},
	"AfterSave":    {},
	"AfterCreate":  {},
	"AfterUpdate":  {},
	"AfterDelete":  {},
	"AfterFind":    {},
	"TableName":    {},
}

// TypeDecl is one `type Name ...` declaration found in the repository.
type TypeDecl struct {
	PackagePath string
	Name        string
	File        string
	// KeepReason / DenyReason are non-empty when a directive applies.
	KeepReason string
	DenyReason string
	// Hooks are the GORM hook method names declared on the same receiver.
	Hooks []string
}

// ScanResult is the repository-wide AST index used by the generator.
type ScanResult struct {
	Module        string
	FilesScanned  int
	Types         map[string]*TypeDecl // key: "pkg.Type"
	Directives    DirectiveSet
	GormHookTypes map[string][]string // key: "pkg.Type", value: hook names
	// TypeNamesByPackage lists every declared type name per import path. It is
	// used to discover concrete implementations of script-visible interfaces.
	TypeNamesByPackage map[string][]string
	// Importers maps an import path to the in-repo packages that import it. It
	// bounds interface-implementation discovery to packages that can reference
	// the interface, keeping the resolution deterministic and cheap.
	Importers map[string][]string

	importsByPackage map[string]map[string]struct{}
}

// ScanRepository walks all non-test Go files (skipping .git, tools and vendor)
// and extracts type directives, GORM hook models and a per-package type index.
func ScanRepository(repo, module string) (*ScanResult, error) {
	result := &ScanResult{
		Module:             module,
		Types:              make(map[string]*TypeDecl),
		Directives:         DirectiveSet{byKey: make(map[string]*Directive)},
		GormHookTypes:      make(map[string][]string),
		TypeNamesByPackage: make(map[string][]string),
		Importers:          make(map[string][]string),
		importsByPackage:   make(map[string]map[string]struct{}),
	}

	fset := token.NewFileSet()
	err := filepath.WalkDir(repo, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if name == ".git" || name == "vendor" || name == "node_modules" {
				return filepath.SkipDir
			}
			// tools/ is the generator/linker toolchain itself; it is not part of
			// the Yak script runtime surface.
			if path != repo && name == "tools" {
				rel, relErr := filepath.Rel(repo, path)
				if relErr == nil && rel == "tools" {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if strings.Contains(path, string(filepath.Separator)+"testdata"+string(filepath.Separator)) {
			return nil
		}
		result.FilesScanned++

		relDir, relErr := filepath.Rel(repo, filepath.Dir(path))
		if relErr != nil {
			return relErr
		}
		pkgPath := module
		if relDir != "." {
			pkgPath = module + "/" + filepath.ToSlash(relDir)
		}

		file, parseErr := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if parseErr != nil {
			// A single unparsable generated file must not abort generation.
			return nil
		}
		collectTypeDecls(result, pkgPath, path, file)
		collectGormHooks(result, pkgPath, file)
		collectImports(result, pkgPath, file)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan repository %s: %w", repo, err)
	}

	for key, decl := range result.Types {
		if decl.KeepReason != "" {
			result.Directives.byKey[key] = &Directive{TypeKey: key, Keep: true, Reason: decl.KeepReason, File: decl.File}
		}
		if decl.DenyReason != "" {
			result.Directives.byKey[key] = &Directive{TypeKey: key, Deny: true, Reason: decl.DenyReason, File: decl.File}
		}
	}
	for pkgPath := range result.TypeNamesByPackage {
		sort.Strings(result.TypeNamesByPackage[pkgPath])
	}
	for pkgPath, imports := range result.importsByPackage {
		for imported := range imports {
			if imported == pkgPath {
				continue
			}
			result.Importers[imported] = append(result.Importers[imported], pkgPath)
		}
	}
	for imported := range result.Importers {
		list := result.Importers[imported]
		sort.Strings(list)
		deduped := list[:0]
		for i, item := range list {
			if i > 0 && list[i-1] == item {
				continue
			}
			deduped = append(deduped, item)
		}
		result.Importers[imported] = deduped
	}
	return result, nil
}

func collectImports(result *ScanResult, pkgPath string, file *ast.File) {
	for _, spec := range file.Imports {
		if spec.Path == nil {
			continue
		}
		path := strings.Trim(spec.Path.Value, `"`)
		if path == "" {
			continue
		}
		if result.importsByPackage[pkgPath] == nil {
			result.importsByPackage[pkgPath] = make(map[string]struct{})
		}
		result.importsByPackage[pkgPath][path] = struct{}{}
	}
}

func collectTypeDecls(result *ScanResult, pkgPath, path string, file *ast.File) {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok || typeSpec.Name == nil || typeSpec.Name.Name == "" {
				continue
			}
			name := typeSpec.Name.Name
			key := typeRuleKey(pkgPath, name)
			keep, keepReason := detectDirective(directiveKeep, gen.Doc, typeSpec.Doc, typeSpec.Comment)
			deny, denyReason := detectDirective(directiveDeny, gen.Doc, typeSpec.Doc, typeSpec.Comment)
			existing, ok := result.Types[key]
			if !ok {
				existing = &TypeDecl{PackagePath: pkgPath, Name: name, File: path}
				result.Types[key] = existing
				result.TypeNamesByPackage[pkgPath] = append(result.TypeNamesByPackage[pkgPath], name)
			}
			if keep {
				existing.KeepReason = keepReason
				existing.File = path
			}
			if deny {
				existing.DenyReason = denyReason
				existing.File = path
			}
		}
	}
}

// detectDirective reports whether any of the comment groups carries the
// directive, and returns the explanatory text that follows it.
func detectDirective(directive string, groups ...*ast.CommentGroup) (bool, string) {
	var comments []*ast.Comment
	for _, group := range groups {
		if group != nil {
			comments = append(comments, group.List...)
		}
	}
	for _, comment := range comments {
		text := strings.TrimSpace(comment.Text)
		if !strings.HasPrefix(text, "//") {
			continue
		}
		body := strings.TrimSpace(strings.TrimPrefix(text, "//"))
		if !strings.HasPrefix(body, directive) {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(body, directive))
		rest = strings.TrimPrefix(rest, ":")
		return true, strings.TrimSpace(rest)
	}
	return false, ""
}

func collectGormHooks(result *ScanResult, pkgPath string, file *ast.File) {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || len(fn.Recv.List) == 0 || fn.Name == nil {
			continue
		}
		if _, isHook := GormHookMethods[fn.Name.Name]; !isHook {
			continue
		}
		name := receiverTypeName(fn.Recv.List[0].Type)
		if name == "" {
			continue
		}
		key := typeRuleKey(pkgPath, name)
		seen := false
		for _, existing := range result.GormHookTypes[key] {
			if existing == fn.Name.Name {
				seen = true
				break
			}
		}
		if seen {
			continue
		}
		result.GormHookTypes[key] = append(result.GormHookTypes[key], fn.Name.Name)
	}
}

// receiverTypeName resolves the local type name of a method receiver, unwrapping
// pointer types and generic type parameters.
func receiverTypeName(expr ast.Expr) string {
	switch value := expr.(type) {
	case *ast.Ident:
		return value.Name
	case *ast.StarExpr:
		return receiverTypeName(value.X)
	case *ast.IndexExpr:
		return receiverTypeName(value.X)
	case *ast.IndexListExpr:
		return receiverTypeName(value.X)
	case *ast.ParenExpr:
		return receiverTypeName(value.X)
	}
	return ""
}

// Directive is one `//yak:reflect-keep` or `//yak:reflect-deny` annotation.
type Directive struct {
	TypeKey string
	Keep    bool
	Deny    bool
	Reason  string
	File    string
}

// DirectiveSet indexes directives by canonical type rule key.
type DirectiveSet struct {
	byKey map[string]*Directive
}

// Lookup returns the directive for the given package/type, if any.
func (d DirectiveSet) Lookup(pkgPath, name string) (*Directive, bool) {
	if d.byKey == nil {
		return nil, false
	}
	dir, ok := d.byKey[typeRuleKey(pkgPath, name)]
	return dir, ok
}

// Denied reports whether a type is explicitly suppressed.
func (d DirectiveSet) Denied(pkgPath, name string) bool {
	dir, ok := d.Lookup(pkgPath, name)
	return ok && dir.Deny
}

// Kept reports whether a type has an explicit keep annotation.
func (d DirectiveSet) Kept(pkgPath, name string) bool {
	dir, ok := d.Lookup(pkgPath, name)
	return ok && dir.Keep
}

// KeepRules renders all keep directives as allowlist rules.
func (d DirectiveSet) KeepRules() []Rule {
	if len(d.byKey) == 0 {
		return nil
	}
	keys := make([]string, 0, len(d.byKey))
	for key := range d.byKey {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var rules []Rule
	for _, key := range keys {
		dir := d.byKey[key]
		if !dir.Keep || dir.Deny {
			continue
		}
		pkgPath, name, ok := splitTypeRuleKey(key)
		if !ok {
			continue
		}
		reason := "explicit //yak:reflect-keep"
		if dir.Reason != "" {
			reason += ": " + dir.Reason
		}
		rules = append(rules, Rule{
			Keep:    linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: pkgPath, Type: name},
			Source:  SourceDirective,
			Details: []string{reason},
		})
	}
	return rules
}

// DeniedKeys returns all denied type rule keys.
func (d DirectiveSet) DeniedKeys() map[string]string {
	out := make(map[string]string)
	for key, dir := range d.byKey {
		if dir.Deny {
			out[key] = dir.Reason
		}
	}
	return out
}

// GormHookRules renders every GORM model type as an exact type rule.
func (s *ScanResult) GormHookRules() []Rule {
	keys := make([]string, 0, len(s.GormHookTypes))
	for key := range s.GormHookTypes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rules := make([]Rule, 0, len(keys))
	for _, key := range keys {
		pkgPath, name, ok := splitTypeRuleKey(key)
		if !ok {
			continue
		}
		dir, hasDirective := s.Directives.Lookup(pkgPath, name)
		if hasDirective && dir.Deny {
			continue
		}
		hooks := append([]string(nil), s.GormHookTypes[key]...)
		sort.Strings(hooks)
		rules = append(rules, Rule{
			Keep:    linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: pkgPath, Type: name},
			Source:  SourceGormHook,
			Details: []string{"gorm hook: " + strings.Join(hooks, "/")},
		})
	}
	return rules
}

func typeRuleKey(pkgPath, name string) string {
	return "type:" + pkgPath + "." + name
}

func splitTypeRuleKey(key string) (pkgPath, name string, ok bool) {
	body := strings.TrimPrefix(key, "type:")
	idx := strings.LastIndexByte(body, '.')
	if idx <= 0 || idx == len(body)-1 {
		return "", "", false
	}
	return body[:idx], body[idx+1:], true
}

// -----------------------------------------------------------------------------
// Internal implementation boundary wall.
// -----------------------------------------------------------------------------

// BoundaryWall is the explicit denylist of internal/heavy implementation
// domains Source 1 must never cross into automatically. Explicit
// //yak:reflect-keep directives override it.
type BoundaryWall struct {
	// exact matches one package only; prefix matches the package and its
	// subpackages.
	exact    []string
	prefix   []string
	contains []string
}

// NewBoundaryWall builds the boundary wall documented in the generator README.
func NewBoundaryWall() *BoundaryWall {
	return &BoundaryWall{
		exact: []string{
			// Generated ANTLR parsers (also matched structurally below).
			"github.com/yaklang/yaklang/common/syntaxflow/sf",
			"github.com/yaklang/yaklang/common/yak/typescript/frontend/ast",
			// SSA IR. ssaapi and ssadb are the public wrappers and stay
			// available, so this must match the exact package only.
			"github.com/yaklang/yaklang/common/yak/ssa",
		},
		prefix: []string{
			// Protobuf/gRPC transport.
			"github.com/yaklang/yaklang/common/yakgrpc/ypb",
			// Raw browser automation; common/browser is the public wrapper.
			"github.com/go-rod/rod",
			// netstack/gvisor internals (common/lowtun is the wrapper).
			"github.com/yaklang/yaklang/common/lowtun/netstack/gvisor",
			"github.com/gopacket/gopacket",
			// ANTLR runtime and Yak engine internals (antlr4yak = 4,618 methods).
			"github.com/yaklang/antlr/v4",
			"google.golang.org/grpc",
			"github.com/yaklang/yaklang/common/yak/antlr4yak",
			"github.com/yaklang/javajive",
		},
		contains: []string{
			"/internal/",
		},
	}
}

// Blocks reports whether the boundary wall rejects the package.
func (w *BoundaryWall) Blocks(pkgPath string) bool {
	if w == nil || pkgPath == "" {
		return false
	}
	for _, exact := range w.exact {
		if pkgPath == exact {
			return true
		}
	}
	for _, prefix := range w.prefix {
		if pkgPath == prefix || strings.HasPrefix(pkgPath, prefix+"/") {
			return true
		}
	}
	for _, fragment := range w.contains {
		if strings.Contains(pkgPath, fragment) {
			return true
		}
	}
	if strings.HasSuffix(pkgPath, "/internal") {
		return true
	}
	// Generated ANTLR/parser packages: never cross into them implicitly.
	if strings.HasSuffix(pkgPath, "/parser") || strings.Contains(pkgPath, "/parser/") {
		return true
	}
	return false
}

// BlockReason returns a short explanation for the audit log.
func (w *BoundaryWall) BlockReason(pkgPath string) string {
	if !w.Blocks(pkgPath) {
		return ""
	}
	return "internal boundary wall"
}
