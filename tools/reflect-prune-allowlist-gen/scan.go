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
	// directiveKeep marks a type (or, with a rule, an explicit keep rule).
	directiveKeep = "yak:reflect-keep"
	// directiveDeny suppresses the annotated type.
	directiveDeny = "yak:reflect-deny"
	// directiveDenyPkg blocks Source 1 auto-derivation for the declaring
	// package (optionally its whole subtree).
	directiveDenyPkg = "yak:reflect-deny-pkg"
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
	// File is repo-relative and Line points at the declaration's name so the
	// generated allowlist can cite the owning source line.
	File string
	Line int
	// Keep / Deny record whether a directive applies, even when the human reason
	// is empty. KeepReason / DenyReason carry the preceding prose.
	Keep       bool
	Deny       bool
	KeepReason string
	DenyReason string
	// Hooks are the GORM hook method names declared on the same receiver.
	Hooks []string
}

// PackageDeny is one `//yak:reflect-deny-pkg [subtree]` declaration. It blocks
// Source 1 auto-derivation of the declaring package (or its whole subtree)
// while leaving explicit `//yak:reflect-keep` rules as the override.
type PackageDeny struct {
	Package string
	Subtree bool
	File    string
	Line    int
	Reason  string
}

// Describe renders the declaration for audit logs and rule details.
func (d PackageDeny) Describe() string {
	directive := "//" + directiveDenyPkg
	if d.Subtree {
		directive += " subtree"
	}
	out := directive + " at " + d.File
	if d.Line > 0 {
		out += fmt.Sprintf(":%d", d.Line)
	}
	if d.Reason != "" {
		out += " (" + d.Reason + ")"
	}
	return out
}

// ScanResult is the repository-wide AST index used by the generator.
type ScanResult struct {
	Module        string
	FilesScanned  int
	Types         map[string]*TypeDecl // key: "pkg.Type"
	Directives    DirectiveSet
	DenyPackages  []PackageDeny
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
		Directives:         DirectiveSet{byKey: make(map[string]*Directive), explicit: make(map[string]*ExplicitKeep)},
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
		relFile, relFileErr := filepath.Rel(repo, path)
		if relFileErr != nil {
			return relFileErr
		}
		relFile = filepath.ToSlash(relFile)
		pkgPath := module
		if relDir != "." {
			pkgPath = module + "/" + filepath.ToSlash(relDir)
		}

		file, parseErr := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if parseErr != nil {
			// A single unparsable generated file must not abort generation.
			return nil
		}
		if err := validateFileDirectives(file, relFile, fset); err != nil {
			return err
		}
		collectFileDirectives(result, pkgPath, relFile, fset, file)
		collectTypeDecls(result, pkgPath, relFile, fset, file)
		collectGormHooks(result, pkgPath, file)
		collectImports(result, pkgPath, file)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan repository %s: %w", repo, err)
	}

	for key, decl := range result.Types {
		if decl.Keep {
			result.Directives.byKey[key] = &Directive{TypeKey: key, Keep: true, Reason: decl.KeepReason, File: decl.File, Line: decl.Line}
		}
		if decl.Deny {
			result.Directives.byKey[key] = &Directive{TypeKey: key, Deny: true, Reason: decl.DenyReason, File: decl.File, Line: decl.Line}
		}
	}
	result.DenyPackages = dedupePackageDenies(result.DenyPackages)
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

func collectTypeDecls(result *ScanResult, pkgPath, relFile string, fset *token.FileSet, file *ast.File) {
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
			line := fset.Position(typeSpec.Name.Pos()).Line
			keep, keepReason := detectTypeDirective(directiveKeep, gen.Doc, typeSpec.Doc, typeSpec.Comment)
			deny, denyReason := detectTypeDirective(directiveDeny, gen.Doc, typeSpec.Doc, typeSpec.Comment)
			existing, ok := result.Types[key]
			if !ok {
				existing = &TypeDecl{PackagePath: pkgPath, Name: name, File: relFile, Line: line}
				result.Types[key] = existing
				result.TypeNamesByPackage[pkgPath] = append(result.TypeNamesByPackage[pkgPath], name)
			}
			if keep {
				existing.Keep = true
				existing.KeepReason = keepReason
				existing.File = relFile
				existing.Line = line
			}
			if deny {
				existing.Deny = true
				existing.DenyReason = denyReason
				existing.File = relFile
				existing.Line = line
			}
		}
	}
}

// collectFileDirectives records the file/package-scoped directives:
// `//yak:reflect-keep <rule>` (explicit keep rule) and
// `//yak:reflect-deny-pkg [subtree]`. Both are read from every comment group in
// the file, so package-doc and free-standing comments all work. The human reason
// is the ordinary `//` prose immediately above the directive (see
// precedingReason).
func collectFileDirectives(result *ScanResult, pkgPath, relFile string, fset *token.FileSet, file *ast.File) {
	for _, group := range file.Comments {
		for i, comment := range group.List {
			body := commentBody(comment)
			if body == "" {
				continue
			}
			line := fset.Position(comment.Pos()).Line
			if rest, ok := matchDirective(body, directiveKeep); ok {
				if rest == "" {
					// Type-declaration keeps are owned by collectTypeDecls.
					continue
				}
				rule, err := linkfilter.ParseKeepRule(rest)
				if err != nil {
					// validateFileDirectives already rejected malformed rules.
					continue
				}
				result.Directives.addExplicit(rule, relFile, line, precedingReason(group.List, i))
			}
			if rest, ok := matchDirective(body, directiveDenyPkg); ok {
				result.DenyPackages = append(result.DenyPackages, PackageDeny{
					Package: pkgPath,
					Subtree: rest == "subtree",
					File:    relFile,
					Line:    line,
					Reason:  precedingReason(group.List, i),
				})
			}
		}
	}
}

// validateFileDirectives enforces the pure machine syntax of every directive
// line. A directive is a single, argument-free or single-rule-token line; human
// explanations belong in ordinary `//` comment lines above it. Any malformed
// directive aborts the scan with a file:line error.
func validateFileDirectives(file *ast.File, relFile string, fset *token.FileSet) error {
	typeGroups := typeDeclCommentGroups(file)
	for _, group := range file.Comments {
		for _, comment := range group.List {
			body := commentBody(comment)
			if body == "" {
				continue
			}
			where := fmt.Sprintf("%s:%d", relFile, fset.Position(comment.Pos()).Line)
			// Deny-pkg must be checked before deny: `yak:reflect-deny-pkg` also
			// starts with `yak:reflect-deny` at a word boundary (`-`).
			if rest, ok := directiveCandidate(body, directiveKeep); ok {
				if err := validateKeepDirective(rest, typeGroups[group], where); err != nil {
					return err
				}
				continue
			}
			if rest, ok := directiveCandidate(body, directiveDenyPkg); ok {
				if err := validateDenyPackageDirective(rest, where); err != nil {
					return err
				}
				continue
			}
			if rest, ok := directiveCandidate(body, directiveDeny); ok {
				if err := validateDenyDirective(rest, typeGroups[group], where); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validateKeepDirective(rest string, attached bool, where string) error {
	if rest == "" {
		if !attached {
			return fmt.Errorf("%s: bare //%s is only valid directly above a type declaration; add a type:/pkg: rule or move it next to the type, and put human explanations in ordinary // comment lines above the directive", where, directiveKeep)
		}
		return nil
	}
	if strings.ContainsAny(rest, " \t\r\n") {
		return fmt.Errorf("%s: //%s takes a single rule token with no inline reason (%q); put human explanations in ordinary // comment lines above the directive", where, directiveKeep, rest)
	}
	if !strings.HasPrefix(rest, "type:") && !strings.HasPrefix(rest, "pkg:") {
		return fmt.Errorf("%s: //%s expects %q or %q, got %q; put human explanations in ordinary // comment lines above the directive", where, directiveKeep, "type:<pkg>.<Type>", "pkg:<pkg>[/...]", rest)
	}
	if _, err := linkfilter.ParseKeepRule(rest); err != nil {
		return fmt.Errorf("%s: //%s has an invalid keep rule %q: %v; put human explanations in ordinary // comment lines above the directive", where, directiveKeep, rest, err)
	}
	return nil
}

func validateDenyDirective(rest string, attached bool, where string) error {
	if rest == "" {
		if !attached {
			return fmt.Errorf("%s: bare //%s is only valid directly above a type declaration; put human explanations in ordinary // comment lines above the directive", where, directiveDeny)
		}
		return nil
	}
	return fmt.Errorf("%s: //%s takes no arguments (got %q); put human explanations in ordinary // comment lines above the directive", where, directiveDeny, rest)
}

func validateDenyPackageDirective(rest, where string) error {
	if rest == "" || rest == "subtree" {
		return nil
	}
	return fmt.Errorf("%s: //%s accepts only the optional %q token (got %q); put human explanations in ordinary // comment lines above the directive", where, directiveDenyPkg, "subtree", rest)
}

// commentBody strips the leading `//` marker and surrounding whitespace. Block
// comments yield "" so they act as a hard boundary for reason extraction.
func commentBody(comment *ast.Comment) string {
	if comment == nil {
		return ""
	}
	text := strings.TrimSpace(comment.Text)
	if !strings.HasPrefix(text, "//") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(text, "//"))
}

// matchDirective returns the text that follows a directive when the directive is
// followed by whitespace (or nothing). A colon or any other punctuation directly
// after the directive name is not a valid separator; validation treats such a
// line as malformed so inline `: reason` text cannot slip through.
func matchDirective(body, directive string) (string, bool) {
	if !strings.HasPrefix(body, directive) {
		return "", false
	}
	rest := body[len(directive):]
	if rest == "" {
		return "", true
	}
	if rest[0] != ' ' && rest[0] != '\t' {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// directiveCandidate reports whether body starts with directive at a word
// boundary (any non-identifier character). Unlike matchDirective it also accepts
// `:` and other punctuation so validation can reject inline-reason forms instead
// of silently ignoring them.
func directiveCandidate(body, directive string) (string, bool) {
	if !strings.HasPrefix(body, directive) {
		return "", false
	}
	rest := body[len(directive):]
	if rest == "" {
		return "", true
	}
	if isIdentifierByte(rest[0]) {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

func isIdentifierByte(b byte) bool {
	return b == '_' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// isDirectiveComment reports whether body is a directive line. It is used to
// skip sibling directives while walking upward for the reason of a grouped
// directive block.
func isDirectiveComment(body string) bool {
	for _, directive := range []string{directiveKeep, directiveDenyPkg, directiveDeny} {
		if _, ok := directiveCandidate(body, directive); ok {
			return true
		}
	}
	return false
}

// precedingReason extracts the human reason for the directive at list[index]
// from the immediately preceding contiguous ordinary `//` comment lines in the
// same comment group. Sibling directive lines are skipped so every directive in
// a grouped block inherits the shared explanation. A blank `//` line or any
// non-line comment stops the walk, keeping type/func doc comments separate.
func precedingReason(list []*ast.Comment, index int) string {
	lines := make([]string, 0, index)
	for i := index - 1; i >= 0; i-- {
		body := commentBody(list[i])
		if body == "" {
			break
		}
		if isDirectiveComment(body) {
			continue
		}
		lines = append(lines, body)
	}
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	return strings.TrimSpace(strings.Join(lines, " "))
}

// typeDeclCommentGroups returns every comment group attached to a type
// declaration. A bare `//yak:reflect-keep` / `//yak:reflect-deny` is only
// meaningful there.
func typeDeclCommentGroups(file *ast.File) map[*ast.CommentGroup]bool {
	groups := make(map[*ast.CommentGroup]bool)
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		if gen.Doc != nil {
			groups[gen.Doc] = true
		}
		for _, spec := range gen.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			if typeSpec.Doc != nil {
				groups[typeSpec.Doc] = true
			}
			if typeSpec.Comment != nil {
				groups[typeSpec.Comment] = true
			}
		}
	}
	return groups
}

// detectTypeDirective reports whether a type declaration carries the directive
// and returns the human reason from the prose above it. A `//yak:reflect-keep`
// comment that names an explicit rule is handled by collectFileDirectives
// instead, so it never keeps the annotated type implicitly.
func detectTypeDirective(directive string, groups ...*ast.CommentGroup) (bool, string) {
	for _, group := range groups {
		if group == nil {
			continue
		}
		for i, comment := range group.List {
			rest, ok := matchDirective(commentBody(comment), directive)
			if !ok {
				continue
			}
			if directive == directiveKeep && rest != "" {
				continue
			}
			return true, precedingReason(group.List, i)
		}
	}
	return false, ""
}

// dedupePackageDenies merges repeated declarations of the same package so the
// boundary wall stays deterministic.
func dedupePackageDenies(denies []PackageDeny) []PackageDeny {
	if len(denies) < 2 {
		return denies
	}
	out := make([]PackageDeny, 0, len(denies))
	index := make(map[string]int, len(denies))
	for _, deny := range denies {
		key := deny.Package
		if deny.Subtree {
			key += "/..."
		}
		if at, ok := index[key]; ok {
			if deny.Reason != "" && !strings.Contains(out[at].Reason, deny.Reason) {
				if out[at].Reason == "" {
					out[at].Reason = deny.Reason
				} else {
					out[at].Reason += "; " + deny.Reason
				}
			}
			continue
		}
		index[key] = len(out)
		out = append(out, deny)
	}
	return out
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

// Directive is one `//yak:reflect-keep` or `//yak:reflect-deny` annotation on a
// type declaration.
type Directive struct {
	TypeKey string
	Keep    bool
	Deny    bool
	Reason  string
	File    string
	Line    int
}

// ExplicitKeep is one `//yak:reflect-keep <rule>` declaration. The rule is any
// valid linkfilter keep rule, so a package or a foreign (third-party/stdlib)
// type can be kept from the exact source file that exposes it.
type ExplicitKeep struct {
	Rule   linkfilter.KeepRule
	File   string
	Line   int
	Reason string
}

// DirectiveSet indexes directives by canonical type rule key, plus the
// file-level explicit keep rules declared with `//yak:reflect-keep <rule>`.
type DirectiveSet struct {
	byKey    map[string]*Directive
	explicit map[string]*ExplicitKeep
}

// addExplicit records one file-level keep rule, deduplicated by canonical rule.
func (d *DirectiveSet) addExplicit(rule linkfilter.KeepRule, file string, line int, reason string) {
	if d.explicit == nil {
		d.explicit = make(map[string]*ExplicitKeep)
	}
	key := rule.String()
	if existing, ok := d.explicit[key]; ok {
		if existing.Reason == "" {
			existing.Reason = reason
		}
		return
	}
	d.explicit[key] = &ExplicitKeep{Rule: rule, File: file, Line: line, Reason: reason}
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

// Kept reports whether a type has an explicit keep annotation, either on the
// declaration itself or through a file-level `//yak:reflect-keep <rule>` that
// covers it (exact type or package/subtree rule). Explicit keeps override every
// boundary wall entry, including a self-declared `//yak:reflect-deny-pkg`.
func (d DirectiveSet) Kept(pkgPath, name string) bool {
	if dir, ok := d.Lookup(pkgPath, name); ok && dir.Keep {
		return true
	}
	for _, explicit := range d.explicit {
		if explicit.Rule.MatchesReceiver(pkgPath, name) {
			return true
		}
	}
	return false
}

// ExplicitCount returns the number of file-level `//yak:reflect-keep <rule>`
// declarations (type-declaration keeps are counted through KeepRules).
func (d DirectiveSet) ExplicitCount() int { return len(d.explicit) }

// KeepRules renders all keep directives as allowlist rules.
func (d DirectiveSet) KeepRules() []Rule {
	byKey := make(map[string]Rule)
	keys := make([]string, 0, len(d.byKey))
	for key := range d.byKey {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		dir := d.byKey[key]
		if !dir.Keep || dir.Deny {
			continue
		}
		pkgPath, name, ok := splitTypeRuleKey(key)
		if !ok {
			continue
		}
		byKey[key] = Rule{
			Keep:    linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: pkgPath, Type: name},
			Source:  SourceDirective,
			Details: []string{directiveDetail(dir.File, dir.Line, dir.Reason)},
		}
	}

	explicitKeys := make([]string, 0, len(d.explicit))
	for key := range d.explicit {
		explicitKeys = append(explicitKeys, key)
	}
	sort.Strings(explicitKeys)
	for _, key := range explicitKeys {
		explicit := d.explicit[key]
		if existing, ok := byKey[key]; ok {
			existing.Details = mergeDetails(existing.Details, []string{directiveDetail(explicit.File, explicit.Line, explicit.Reason)})
			byKey[key] = existing
			continue
		}
		byKey[key] = Rule{
			Keep:    explicit.Rule,
			Source:  SourceDirective,
			Details: []string{directiveDetail(explicit.File, explicit.Line, explicit.Reason)},
		}
	}

	out := make([]Rule, 0, len(byKey))
	for _, key := range sortedRuleKeys(byKey) {
		out = append(out, byKey[key])
	}
	return out
}

// directiveDetail renders the audit trail of one source directive.
func directiveDetail(file string, line int, reason string) string {
	detail := "//" + directiveKeep + " at " + file
	if line > 0 {
		detail += fmt.Sprintf(":%d", line)
	}
	if reason != "" {
		detail += ": " + reason
	}
	return detail
}

func sortedRuleKeys(rules map[string]Rule) []string {
	keys := make([]string, 0, len(rules))
	for key := range rules {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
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

// BoundaryWall is the generic deny policy Source 1 must respect. It is derived
// entirely from repository structure and in-repo self-declarations: it names no
// business package and no third-party dependency. Explicit
// //yak:reflect-keep directives override it.
type BoundaryWall struct {
	// module is the go.mod module path of the repository being scanned.
	module string
	// denies are the self-declared //yak:reflect-deny-pkg declarations.
	denies []PackageDeny
}

// NewBoundaryWall builds the boundary wall for a repository module. The denies
// are the `//yak:reflect-deny-pkg [subtree]` declarations found by the scanner,
// so every package that must stay out of the automatic surface documents that
// decision in its own source file.
func NewBoundaryWall(modulePath string, denies ...PackageDeny) *BoundaryWall {
	return &BoundaryWall{
		module: strings.TrimSpace(modulePath),
		denies: append([]PackageDeny(nil), denies...),
	}
}

// Blocks reports whether the boundary wall rejects the package. It combines
// the hard blocks (structural + self-declared) with the external third-party
// module boundary.
func (w *BoundaryWall) Blocks(pkgPath string) bool {
	return w.BlockReason(pkgPath) != ""
}

// HardBlocks reports a structural or self-declared block. These always stop
// derivation, even when the type is named directly by an in-repo/stdlib
// signature: generated parsers, Go internal packages and //yak:reflect-deny-pkg
// domains must never leak their implementation types.
func (w *BoundaryWall) HardBlocks(pkgPath string) bool {
	return w.HardBlockReason(pkgPath) != ""
}

// HardBlockReason returns the structural/self-declared block reason, or "".
func (w *BoundaryWall) HardBlockReason(pkgPath string) string {
	pkgPath = strings.TrimSpace(pkgPath)
	if pkgPath == "" {
		return ""
	}
	if reason := structuralBlockReason(pkgPath); reason != "" {
		return reason
	}
	if w == nil {
		return ""
	}
	for _, deny := range w.denies {
		if pkgPath == deny.Package {
			return deny.Describe()
		}
		if deny.Subtree && strings.HasPrefix(pkgPath, deny.Package+"/") {
			return deny.Describe()
		}
	}
	return ""
}

// IsExternal reports whether the package belongs to a third-party module. The
// generator keeps external types named by an in-repo/stdlib signature (directly
// or through another external type's method signature) and expands their own
// method signatures within the depth budget, but never crawls their exported
// struct fields or resolves their interface implementations.
func (w *BoundaryWall) IsExternal(pkgPath string) bool {
	return w.isExternalModule(strings.TrimSpace(pkgPath))
}

// BlockReason returns a short, auditable explanation of why a package is
// blocked, or "" when Source 1 may derive it automatically.
func (w *BoundaryWall) BlockReason(pkgPath string) string {
	if reason := w.HardBlockReason(pkgPath); reason != "" {
		return reason
	}
	if w != nil && w.isExternalModule(strings.TrimSpace(pkgPath)) {
		return "external third-party module"
	}
	return ""
}

// structuralBlockReason implements the two generic structural rules: generated
// parsers and Go internal packages never carry script-facing API surface.
func structuralBlockReason(pkgPath string) string {
	if strings.HasSuffix(pkgPath, "/parser") || strings.Contains(pkgPath, "/parser/") {
		return "generated parser package"
	}
	if pkgPath == "internal" || strings.HasSuffix(pkgPath, "/internal") || strings.Contains(pkgPath, "/internal/") {
		return "internal package"
	}
	return ""
}

// isExternalModule reports whether the package comes from a third-party module.
// Go standard library import paths never contain a dot in their first path
// segment (time, os, net/http, regexp, bytes, ...), while module paths always do
// (github.com/..., golang.org/x/..., gopkg.in/...). The external module is a
// SOFT boundary: a type named by an in-repo/stdlib signature (or by another
// external type's method signature) is kept and expands its own method
// signatures, but its exported struct fields are never crawled and its
// interfaces never resolve implementations.
func (w *BoundaryWall) isExternalModule(pkgPath string) bool {
	if w != nil && w.module != "" {
		if pkgPath == w.module || strings.HasPrefix(pkgPath, w.module+"/") {
			return false
		}
	}
	first := pkgPath
	if idx := strings.IndexByte(pkgPath, '/'); idx >= 0 {
		first = pkgPath[:idx]
	}
	return strings.Contains(first, ".")
}
