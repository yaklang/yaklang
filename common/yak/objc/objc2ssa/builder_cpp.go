package objc2ssa

import (
	"fmt"
	"sort"
	"strings"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	objcparser "github.com/yaklang/yaklang/common/yak/objc/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Objective-C++ declarations are lowered onto the same SSA graph used by
// Objective-C.  Namespaces become qualified names, classes/structs become
// blueprints with normal members and methods, and inline method bodies are
// deferred with their namespace/class/template context captured.

type cppParam struct {
	name string
	typ  ssa.Type
}

type cppMethodKind int

const (
	cppMethodNormal cppMethodKind = iota
	cppMethodStatic
	cppMethodConstructor
	cppMethodDestructor
)

func cppCloneStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	return append([]string(nil), in...)
}

func cppCloneBlueprints(in []*ssa.Blueprint) []*ssa.Blueprint {
	if len(in) == 0 {
		return nil
	}
	return append([]*ssa.Blueprint(nil), in...)
}

func cppCloneTypes(in map[string]ssa.Type) map[string]ssa.Type {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]ssa.Type, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// cppQualifiedContextText joins direct Identifier and :: tokens while
// ignoring template argument sub-contexts.  It is used for typedef names and
// declarator names that may be namespace/class qualified.
func cppQualifiedContextText(ctx antlr.Tree) string {
	if ctx == nil {
		return ""
	}
	var sb strings.Builder
	for _, child := range ctx.GetChildren() {
		term, ok := child.(antlr.TerminalNode)
		if !ok {
			continue
		}
		text := term.GetText()
		if text == "::" || term.GetSymbol().GetTokenType() == objcparser.ObjCLexerIdentifier {
			sb.WriteString(text)
		}
	}
	return sb.String()
}

func cppIdentifierTexts(ids []antlr.TerminalNode) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != nil {
			out = append(out, id.GetText())
		}
	}
	return out
}

func cppClassDeclName(ast *objcparser.CppClassDeclarationContext) string {
	if ast == nil {
		return ""
	}
	ids := cppIdentifierTexts(ast.AllIdentifier())
	if len(ids) > 0 && ids[0] == "class" {
		ids = ids[1:]
	}
	if len(ids) > 0 && ids[len(ids)-1] == "final" {
		ids = ids[:len(ids)-1]
	}
	if len(ids) == 0 {
		return ""
	}
	dcolons := len(ast.AllDColon())
	if dcolons <= len(ids)-2 {
		ids = ids[1:]
	}
	if len(ids) == 0 {
		return ""
	}
	return strings.Join(ids, "::")
}

func cppStructDeclName(ast *objcparser.CppStructDeclarationContext) string {
	if ast == nil {
		return ""
	}
	ids := cppIdentifierTexts(ast.AllIdentifier())
	if len(ids) > 0 && ids[len(ids)-1] == "final" {
		ids = ids[:len(ids)-1]
	}
	if len(ids) == 0 {
		return ""
	}
	dcolons := len(ast.AllDColon())
	if dcolons <= len(ids)-2 {
		ids = ids[1:]
	}
	if len(ids) == 0 {
		return ""
	}
	return strings.Join(ids, "::")
}

func cppSimpleName(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndex(name, "::"); i >= 0 {
		return name[i+2:]
	}
	return name
}

func (b *astbuilder) cppDeclPrefix() string {
	if len(b.cppClassStack) > 0 {
		if bp := b.cppClassStack[len(b.cppClassStack)-1]; bp != nil {
			return bp.Name
		}
	}
	if len(b.cppNamespaces) > 0 {
		return strings.Join(b.cppNamespaces, "::")
	}
	return ""
}

func (b *astbuilder) cppQualifyDeclName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	absolute := strings.HasPrefix(name, "::")
	name = strings.TrimPrefix(name, "::")
	if absolute {
		return name
	}
	prefix := b.cppDeclPrefix()
	if prefix == "" {
		return name
	}
	if strings.HasPrefix(name, prefix+"::") {
		return name
	}
	return prefix + "::" + name
}

func (b *astbuilder) cppScopePrefixes() []string {
	var prefixes []string
	seen := make(map[string]bool)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		prefixes = append(prefixes, p)
	}
	for i := len(b.cppClassStack) - 1; i >= 0; i-- {
		if bp := b.cppClassStack[i]; bp != nil {
			add(bp.Name)
		}
	}
	for i := len(b.cppNamespaces); i > 0; i-- {
		add(strings.Join(b.cppNamespaces[:i], "::"))
	}
	return prefixes
}

func (b *astbuilder) cppLookupBlueprint(name string) *ssa.Blueprint {
	name = cppStripTemplateArgs(strings.TrimPrefix(strings.TrimSpace(name), "::"))
	if name == "" {
		return nil
	}
	if bp := b.GetBluePrint(name); bp != nil {
		return bp
	}
	for _, prefix := range b.cppScopePrefixes() {
		if bp := b.GetBluePrint(prefix + "::" + name); bp != nil {
			return bp
		}
	}
	return nil
}

func (b *astbuilder) cppLookupFunction(name string) *ssa.Function {
	name = strings.TrimPrefix(strings.TrimSpace(name), "::")
	if name == "" {
		return nil
	}
	try := func(candidate string) *ssa.Function {
		if fn, ok := b.GetFunc(candidate, ""); ok && fn != nil {
			return fn
		}
		return nil
	}
	if strings.Contains(name, "::") {
		if fn := try(name); fn != nil {
			return fn
		}
		for _, prefix := range b.cppScopePrefixes() {
			if fn := try(prefix + "::" + name); fn != nil {
				return fn
			}
		}
		return nil
	}
	for _, prefix := range b.cppScopePrefixes() {
		if fn := try(prefix + "::" + name); fn != nil {
			return fn
		}
	}
	return try(name)
}

func (b *astbuilder) cppLookupTypeName(name string) ssa.Type {
	name = cppStripTemplateArgs(strings.TrimPrefix(strings.TrimSpace(name), "::"))
	if name == "" {
		return nil
	}
	if b.cppTemplateTypes != nil {
		if typ, ok := b.cppTemplateTypes[name]; ok && typ != nil {
			return typ
		}
	}
	if typ := b.lookupTypedef(name); typ != nil {
		return typ
	}
	if bp := b.GetBluePrint(name); bp != nil {
		return bp
	}
	for _, prefix := range b.cppScopePrefixes() {
		candidate := prefix + "::" + name
		if typ := b.lookupTypedef(candidate); typ != nil {
			return typ
		}
		if bp := b.GetBluePrint(candidate); bp != nil {
			return bp
		}
	}
	switch name {
	case "std::string", "string":
		return ssa.CreateStringType()
	case "std::size_t", "size_t":
		return ssa.CreateNumberType()
	}
	if alias := objcBuiltinAliasType(name); alias != nil {
		return alias
	}
	if alias := objcBuiltinAliasType(cppSimpleName(name)); alias != nil {
		return alias
	}
	if typ := ssa.GetTypeByStr(name); typ != nil {
		return typ
	}
	return nil
}

func (b *astbuilder) cppRegisterTypedef(name string, typ ssa.Type) {
	name = strings.TrimSpace(name)
	if name == "" || typ == nil {
		return
	}
	if b.typedefs == nil {
		b.typedefs = make(map[string]ssa.Type)
	}
	b.typedefs[name] = typ
	if qualified := b.cppQualifyDeclName(name); qualified != "" && qualified != name {
		b.typedefs[qualified] = typ
	}
}

func (b *astbuilder) cppBuildNamespaceDefinition(ast *objcparser.CppNamespaceDefinitionContext) {
	if ast == nil {
		return
	}
	ids := cppIdentifierTexts(ast.AllIdentifier())
	var names []string
	if len(ids) > 1 {
		names = append(names, ids[1:]...)
	}
	b.cppNamespaces = append(b.cppNamespaces, names...)
	defer func() {
		b.cppNamespaces = b.cppNamespaces[:len(b.cppNamespaces)-len(names)]
	}()
	if unit, ok := ast.TranslationUnit().(*objcparser.TranslationUnitContext); ok && unit != nil {
		if b.PreHandler() {
			b.prebuildTranslationUnit(unit)
		} else {
			b.buildTranslationUnit(unit)
		}
	}
}

func (b *astbuilder) cppTemplateParameterNames(prefix *objcparser.CppTemplatePrefixContext) []string {
	if prefix == nil {
		return nil
	}
	list, _ := prefix.CppTemplateParameterList().(*objcparser.CppTemplateParameterListContext)
	if list == nil {
		return nil
	}
	var names []string
	for _, raw := range list.AllCppTemplateParameter() {
		param, _ := raw.(*objcparser.CppTemplateParameterContext)
		if param == nil {
			continue
		}
		ids := cppIdentifierTexts(param.AllIdentifier())
		name := ""
		if len(ids) > 0 {
			name = ids[len(ids)-1]
		}
		if name == "" && len(param.AllTypeName()) > 0 && param.TypeName(0) != nil {
			text := strings.TrimSpace(param.TypeName(0).GetText())
			if i := strings.LastIndex(text, "::"); i >= 0 {
				text = text[i+2:]
			}
			name = text
		}
		if name != "" && name != "typename" && name != "class" {
			names = append(names, name)
		}
	}
	return names
}

func (b *astbuilder) cppPushTemplateParameters(prefixes []objcparser.ICppTemplatePrefixContext) func() {
	var previous map[string]ssa.Type
	changed := false
	var add []string
	for _, raw := range prefixes {
		prefix, _ := raw.(*objcparser.CppTemplatePrefixContext)
		add = append(add, b.cppTemplateParameterNames(prefix)...)
	}
	if len(add) > 0 {
		previous = b.cppTemplateTypes
		next := cppCloneTypes(previous)
		if next == nil {
			next = make(map[string]ssa.Type)
		}
		for _, name := range add {
			next[name] = ssa.CreateAnyType()
		}
		b.cppTemplateTypes = next
		changed = true
	}
	return func() {
		if changed {
			b.cppTemplateTypes = previous
		}
	}
}

func (b *astbuilder) cppBuildTemplateDeclaration(ast *objcparser.CppTemplateDeclarationContext) {
	if ast == nil {
		return
	}
	restore := b.cppPushTemplateParameters(ast.AllCppTemplatePrefix())
	defer restore()
	switch {
	case ast.CppClassDeclaration() != nil:
		if c, ok := ast.CppClassDeclaration().(*objcparser.CppClassDeclarationContext); ok {
			b.cppBuildClassDeclaration(c)
		}
	case ast.CppStructDeclaration() != nil:
		if c, ok := ast.CppStructDeclaration().(*objcparser.CppStructDeclarationContext); ok {
			b.cppBuildStructDeclaration(c)
		}
	case ast.CppUsingDeclaration() != nil:
		if u, ok := ast.CppUsingDeclaration().(*objcparser.CppUsingDeclarationContext); ok {
			b.cppBuildUsingDeclaration(u)
		}
	case ast.CppConstructorDeclaration() != nil:
		if c, ok := ast.CppConstructorDeclaration().(*objcparser.CppConstructorDeclarationContext); ok {
			b.cppBuildConstructorDeclaration(nil, c)
		}
	case ast.FunctionOrDeclaration() != nil:
		if f, ok := ast.FunctionOrDeclaration().(*objcparser.FunctionOrDeclarationContext); ok {
			b.buildFunctionOrDeclaration(f)
		}
	}
}

func (b *astbuilder) cppBuildTemplateMemberDeclaration(ast *objcparser.CppTemplateMemberDeclarationContext, bp *ssa.Blueprint) {
	if ast == nil {
		return
	}
	restore := b.cppPushTemplateParameters([]objcparser.ICppTemplatePrefixContext{ast.CppTemplatePrefix()})
	defer restore()
	switch {
	case ast.CppClassDeclaration() != nil:
		if c, ok := ast.CppClassDeclaration().(*objcparser.CppClassDeclarationContext); ok {
			b.cppBuildClassDeclaration(c)
		}
	case ast.CppStructDeclaration() != nil:
		if c, ok := ast.CppStructDeclaration().(*objcparser.CppStructDeclarationContext); ok {
			b.cppBuildStructDeclaration(c)
		}
	case ast.CppUsingDeclaration() != nil:
		if u, ok := ast.CppUsingDeclaration().(*objcparser.CppUsingDeclarationContext); ok {
			b.cppBuildUsingDeclaration(u)
		}
	case ast.CppConstructorDeclaration() != nil:
		if c, ok := ast.CppConstructorDeclaration().(*objcparser.CppConstructorDeclarationContext); ok {
			b.cppBuildConstructorDeclaration(bp, c)
		}
	case ast.CppDestructorDeclaration() != nil:
		if d, ok := ast.CppDestructorDeclaration().(*objcparser.CppDestructorDeclarationContext); ok {
			b.cppBuildDestructorDeclaration(bp, d)
		}
	case ast.CppConversionOperatorDeclaration() != nil:
		if c, ok := ast.CppConversionOperatorDeclaration().(*objcparser.CppConversionOperatorDeclarationContext); ok {
			b.cppBuildConversionOperator(bp, c)
		}
	case ast.FunctionOrDeclaration() != nil:
		if f, ok := ast.FunctionOrDeclaration().(*objcparser.FunctionOrDeclarationContext); ok {
			b.cppBuildClassFunctionOrDeclaration(bp, f)
		}
	}
}

func (b *astbuilder) cppBuildUsingDeclaration(ast *objcparser.CppUsingDeclarationContext) {
	if ast == nil || ast.Assign() == nil || ast.TypeName() == nil {
		return
	}
	ids := cppIdentifierTexts(ast.AllIdentifier())
	if len(ids) < 2 {
		return
	}
	alias := ids[len(ids)-1]
	typ := b.buildTypeName(ast.TypeName().(*objcparser.TypeNameContext))
	if typ == nil {
		typ = ssa.CreateAnyType()
	}
	b.cppRegisterTypedef(alias, typ)
}

func (b *astbuilder) cppLinkClassBases(bp *ssa.Blueprint, clause objcparser.ICppClassBaseClauseContext) {
	if bp == nil || clause == nil {
		return
	}
	ctx, ok := clause.(*objcparser.CppClassBaseClauseContext)
	if !ok || ctx == nil {
		return
	}
	for _, raw := range ctx.AllCppBaseSpecifier() {
		base, _ := raw.(*objcparser.CppBaseSpecifierContext)
		if base == nil || base.TypeName() == nil {
			continue
		}
		text := strings.TrimSpace(base.TypeName().GetText())
		if text == "" || strings.ContainsAny(text, "<>") {
			continue
		}
		parent := b.cppLookupBlueprint(text)
		if parent == nil && !strings.Contains(text, "::") {
			parent = b.objcCreateBlueprint(b.cppQualifyDeclName(text), false)
		}
		if parent != nil && parent != bp {
			bp.AddParentBlueprintRelationOnly(parent)
		}
	}
}

func (b *astbuilder) cppBuildClassDeclaration(ast *objcparser.CppClassDeclarationContext) {
	if ast == nil {
		return
	}
	name := cppClassDeclName(ast)
	if name == "" {
		return
	}
	qname := b.cppQualifyDeclName(name)
	bp := b.objcCreateBlueprint(qname, false)
	if bp == nil {
		return
	}
	b.cppLinkClassBases(bp, ast.CppClassBaseClause())
	body, _ := ast.CppClassMemberList().(*objcparser.CppClassMemberListContext)
	if body == nil {
		return
	}
	b.cppClassStack = append(b.cppClassStack, bp)
	defer func() { b.cppClassStack = b.cppClassStack[:len(b.cppClassStack)-1] }()
	for _, raw := range body.AllCppClassMember() {
		if member, ok := raw.(*objcparser.CppClassMemberContext); ok && member != nil {
			b.cppBuildClassMember(bp, member)
		}
	}
}

func (b *astbuilder) cppBuildStructDeclaration(ast *objcparser.CppStructDeclarationContext) {
	if ast == nil {
		return
	}
	name := cppStructDeclName(ast)
	if name == "" {
		return
	}
	qname := b.cppQualifyDeclName(name)
	bp := b.objcCreateBlueprint(qname, false)
	if bp == nil {
		return
	}
	b.cppLinkClassBases(bp, ast.CppClassBaseClause())
	body, _ := ast.CppClassMemberList().(*objcparser.CppClassMemberListContext)
	if body == nil {
		return
	}
	b.cppClassStack = append(b.cppClassStack, bp)
	defer func() { b.cppClassStack = b.cppClassStack[:len(b.cppClassStack)-1] }()
	for _, raw := range body.AllCppClassMember() {
		if member, ok := raw.(*objcparser.CppClassMemberContext); ok && member != nil {
			b.cppBuildClassMember(bp, member)
		}
	}
}

func (b *astbuilder) cppBuildClassMember(bp *ssa.Blueprint, member *objcparser.CppClassMemberContext) {
	if member == nil {
		return
	}
	switch {
	case member.CppAccessSpecifier() != nil:
		return
	case member.StaticAssertDeclaration() != nil:
		if s, ok := member.StaticAssertDeclaration().(*objcparser.StaticAssertDeclarationContext); ok {
			b.buildStaticAssertDeclaration(s)
		}
	case member.CppClassDeclaration() != nil:
		if c, ok := member.CppClassDeclaration().(*objcparser.CppClassDeclarationContext); ok {
			b.cppBuildClassDeclaration(c)
		}
	case member.CppStructDeclaration() != nil:
		if c, ok := member.CppStructDeclaration().(*objcparser.CppStructDeclarationContext); ok {
			b.cppBuildStructDeclaration(c)
		}
	case member.CppUsingDeclaration() != nil:
		if u, ok := member.CppUsingDeclaration().(*objcparser.CppUsingDeclarationContext); ok {
			b.cppBuildUsingDeclaration(u)
		}
	case member.CppTemplateMemberDeclaration() != nil:
		if t, ok := member.CppTemplateMemberDeclaration().(*objcparser.CppTemplateMemberDeclarationContext); ok {
			b.cppBuildTemplateMemberDeclaration(t, bp)
		}
	case member.CppFriendDeclaration() != nil:
		return
	case member.CppConversionOperatorDeclaration() != nil:
		if c, ok := member.CppConversionOperatorDeclaration().(*objcparser.CppConversionOperatorDeclarationContext); ok {
			b.cppBuildConversionOperator(bp, c)
		}
	case member.CppConstructorDeclaration() != nil:
		if c, ok := member.CppConstructorDeclaration().(*objcparser.CppConstructorDeclarationContext); ok {
			b.cppBuildConstructorDeclaration(bp, c)
		}
	case member.CppDestructorDeclaration() != nil:
		if c, ok := member.CppDestructorDeclaration().(*objcparser.CppDestructorDeclarationContext); ok {
			b.cppBuildDestructorDeclaration(bp, c)
		}
	case member.FunctionOrDeclaration() != nil:
		if f, ok := member.FunctionOrDeclaration().(*objcparser.FunctionOrDeclarationContext); ok {
			b.cppBuildClassFunctionOrDeclaration(bp, f)
		}
	}
}

func cppDeclaratorSuffixes(decl *objcparser.DeclaratorContext) []objcparser.IDeclaratorSuffixContext {
	if decl == nil {
		return nil
	}
	dd, ok := decl.DirectDeclarator().(*objcparser.DirectDeclaratorContext)
	if !ok || dd == nil {
		return nil
	}
	return dd.AllDeclaratorSuffix()
}

func (b *astbuilder) cppParseParameterDeclaration(ast *objcparser.ParameterDeclarationContext, index int) cppParam {
	p := cppParam{name: fmt.Sprintf("arg%d", index), typ: ssa.CreateAnyType()}
	if ast == nil {
		return p
	}
	if ast.MacroCallExpression() != nil {
		if m, ok := ast.MacroCallExpression().(*objcparser.MacroCallExpressionContext); ok {
			_ = b.buildMacroCallExpression(m)
		}
		return p
	}
	if ds, ok := ast.DeclarationSpecifier().(*objcparser.DeclarationSpecifierContext); ok && ds != nil {
		p.typ = b.buildDeclarationSpecifier(ds)
	}
	if ptr, ok := ast.Pointer().(*objcparser.PointerContext); ok && ptr != nil {
		p.typ = declaredPointerType(p.typ, ptr)
	}
	if decl, ok := ast.Declarator().(*objcparser.DeclaratorContext); ok && decl != nil {
		name, typ := b.objcParseDeclarator(p.typ, decl)
		if name != "" {
			p.name = name
		}
		if typ != nil {
			p.typ = typ
		}
	} else if dd, ok := ast.DirectDeclarator().(*objcparser.DirectDeclaratorContext); ok && dd != nil {
		if name := cppQualifiedContextText(dd); name != "" {
			p.name = name
		}
	} else if abs, ok := ast.AbstractDeclarator().(*objcparser.AbstractDeclaratorContext); ok && abs != nil {
		p.typ = b.objcParseAbstractType(p.typ, abs)
	}
	if p.typ == nil {
		p.typ = ssa.CreateAnyType()
	}
	return p
}

func (b *astbuilder) cppParseParameterTypeList(ptl *objcparser.ParameterTypeListContext) ([]cppParam, bool) {
	if ptl == nil {
		return nil, false
	}
	var params []cppParam
	if list, ok := ptl.ParameterList().(*objcparser.ParameterListContext); ok && list != nil {
		for i, raw := range list.AllParameterDeclaration() {
			if pd, ok := raw.(*objcparser.ParameterDeclarationContext); ok {
				params = append(params, b.cppParseParameterDeclaration(pd, i))
			}
		}
	}
	variadic := ptl.Ellipsis() != nil
	return params, variadic
}

func (b *astbuilder) cppDeclaratorFunctionSuffix(decl *objcparser.DeclaratorContext) *objcparser.FunctionSuffixContext {
	for _, raw := range cppDeclaratorSuffixes(decl) {
		if sf, ok := raw.(*objcparser.DeclaratorSuffixContext); ok && sf != nil {
			if fs, ok := sf.FunctionSuffix().(*objcparser.FunctionSuffixContext); ok && fs != nil {
				return fs
			}
		}
	}
	return nil
}

func (b *astbuilder) cppParseDeclaratorMethodParams(decl *objcparser.DeclaratorContext) ([]cppParam, bool) {
	fs := b.cppDeclaratorFunctionSuffix(decl)
	if fs == nil {
		return nil, false
	}
	ptl, _ := fs.ParameterTypeList().(*objcparser.ParameterTypeListContext)
	return b.cppParseParameterTypeList(ptl)
}

func cppStaticFromDeclarationSpecifier(ds objcparser.IDeclarationSpecifierContext) bool {
	if ds == nil {
		return false
	}
	for _, raw := range ds.AllStorageClassSpecifier() {
		if raw != nil && raw.GetText() == "static" {
			return true
		}
	}
	return false
}

func (b *astbuilder) cppEnsureMethodFunction(bp *ssa.Blueprint, name string, kind cppMethodKind, retType ssa.Type, params []cppParam, variadic bool) *ssa.Function {
	if bp == nil || name == "" {
		return nil
	}
	if retType == nil {
		retType = ssa.CreateAnyType()
	}
	static := kind == cppMethodStatic
	paramTypes := make(ssa.Types, 0, len(params)+1)
	if !static {
		paramTypes = append(paramTypes, bp)
	}
	for _, p := range params {
		t := p.typ
		if t == nil {
			t = ssa.CreateAnyType()
		}
		paramTypes = append(paramTypes, t)
	}

	var fn *ssa.Function
	fullName := bp.Name + "::" + name
	switch kind {
	case cppMethodConstructor:
		simple := cppSimpleName(bp.Name)
		fullName = bp.Name + "::" + simple
		if v := bp.Constructor; v != nil {
			fn, _ = ssa.ToFunction(v)
		}
	case cppMethodDestructor:
		simple := cppSimpleName(bp.Name)
		fullName = bp.Name + "::~" + simple
		if v := bp.Destructor; v != nil {
			fn, _ = ssa.ToFunction(v)
		}
	case cppMethodStatic:
		if v := bp.StaticMethod[name]; v != nil {
			fn = v
		}
	default:
		if v := bp.NormalMethod[name]; v != nil {
			fn = v
		}
	}
	if fn == nil {
		if existing := b.GetProgram().GetFunction(fullName, ""); existing != nil {
			fn = existing
		}
	}
	if fn == nil {
		fn = b.NewFunc(fullName)
		if fn == nil {
			return nil
		}
		fn.SetMethodName(name)
		fn.SetVerboseName(name)
		switch kind {
		case cppMethodConstructor:
			bp.RegisterMagicMethod(ssa.Constructor, fn)
		case cppMethodDestructor:
			bp.RegisterMagicMethod(ssa.Destructor, fn)
		case cppMethodStatic:
			bp.RegisterStaticMethodExact(name, fn, false)
		default:
			bp.RegisterNormalMethodExact(name, fn, false)
		}
		b.GetProgram().SetExportValue(fullName, fn)
		if prog := b.GetProgram(); prog != nil && prog.Cache != nil {
			prog.Cache.AddVariable(fullName, fn)
		}
	}
	fn.SetType(ssa.NewFunctionType(fullName, paramTypes, retType, variadic))
	fn.SetCurrentReturnType(retType)
	return fn
}

func (b *astbuilder) cppAttachMethodBody(fn *ssa.Function, bp *ssa.Blueprint, name string, static bool, params []cppParam, body objcparser.ICompoundStatementContext, initList *objcparser.CppCtorInitializerListContext) {
	if fn == nil || bp == nil || body == nil || fn.IsFinished() {
		return
	}
	if b.cppRegisteredBodies == nil {
		b.cppRegisteredBodies = make(map[*ssa.Function]bool)
	}
	if b.cppRegisteredBodies[fn] {
		return
	}
	b.cppRegisteredBodies[fn] = true

	capturedBody, _ := body.(*objcparser.CompoundStatementContext)
	if capturedBody == nil {
		return
	}
	var capturedInit *objcparser.CppCtorInitializerListContext
	if initList != nil {
		capturedInit = ssa.DetachAST(initList)
	}
	capturedBody = ssa.DetachAST(capturedBody)
	capturedParams := append([]cppParam(nil), params...)
	capturedNS := cppCloneStrings(b.cppNamespaces)
	capturedClasses := cppCloneBlueprints(b.cppClassStack)
	capturedTemplates := cppCloneTypes(b.cppTemplateTypes)
	store := b.StoreFunctionBuilder()
	fn.AddLazyBuilder(func() {
		switchHandler := b.SwitchFunctionBuilder(store)
		defer switchHandler()
		prevNS := b.cppNamespaces
		prevClasses := b.cppClassStack
		prevTemplates := b.cppTemplateTypes
		prevBP := b.MarkedThisClassBlueprint
		b.cppNamespaces = cppCloneStrings(capturedNS)
		b.cppClassStack = cppCloneBlueprints(capturedClasses)
		b.cppTemplateTypes = cppCloneTypes(capturedTemplates)
		defer func() {
			b.cppNamespaces = prevNS
			b.cppClassStack = prevClasses
			b.cppTemplateTypes = prevTemplates
			b.MarkedThisClassBlueprint = prevBP
		}()
		b.FunctionBuilder = b.PushFunction(fn)
		b.SupportClosure = false
		b.MarkedThisClassBlueprint = bp
		if !static {
			param := b.NewParam("this")
			param.SetType(bp)
		}
		for _, p := range capturedParams {
			param := b.NewParam(p.name)
			param.SetType(p.typ)
		}
		if capturedInit != nil {
			b.buildCppCtorInitializerList(bp, capturedInit)
		}
		b.buildCompoundStatement(capturedBody, true)
		b.Finish()
		b.FunctionBuilder = b.PopFunction()
	}, false)
}

func (b *astbuilder) cppBuildClassFunctionOrDeclaration(bp *ssa.Blueprint, ast *objcparser.FunctionOrDeclarationContext) {
	if bp == nil || ast == nil {
		return
	}
	if es, ok := ast.EnumSpecifier().(*objcparser.EnumSpecifierContext); ok && es != nil {
		b.buildEnumSpecifier(es)
		return
	}
	rest, _ := ast.FunctionOrDeclarationRest().(*objcparser.FunctionOrDeclarationRestContext)
	ds, _ := ast.DeclarationSpecifier().(*objcparser.DeclarationSpecifierContext)
	decl, _ := ast.Declarator().(*objcparser.DeclaratorContext)
	if decl == nil {
		return
	}
	isMethod := cIsFunctionPrototypeDeclarator(decl)
	if !isMethod {
		baseType := ssa.Type(ssa.CreateAnyType())
		if ds != nil {
			baseType = b.buildDeclarationSpecifier(ds)
		}
		name, fieldType := b.objcParseDeclarator(baseType, decl)
		if name != "" {
			if cppStaticFromDeclarationSpecifier(ds) {
				val := b.EmitUndefined(name)
				if val != nil {
					val.SetType(fieldType)
					bp.RegisterStaticMember(name, val, false)
				}
			} else {
				b.objcRegisterField(bp, name, fieldType)
			}
		}
		if rest != nil {
			for _, raw := range rest.AllInitDeclarator() {
				item, _ := raw.(*objcparser.InitDeclaratorContext)
				if item == nil {
					continue
				}
				d, _ := item.Declarator().(*objcparser.DeclaratorContext)
				if d == nil || cIsFunctionPrototypeDeclarator(d) {
					continue
				}
				n, t := b.objcParseDeclarator(baseType, d)
				if n != "" {
					b.objcRegisterField(bp, n, t)
				}
			}
		}
		return
	}

	var body objcparser.ICompoundStatementContext
	if rest != nil {
		body = rest.CompoundStatement()
	}
	b.cppBuildMethodFromParts(bp, ds, decl, body)
}

func (b *astbuilder) cppBuildConstructorDeclaration(bp *ssa.Blueprint, ast *objcparser.CppConstructorDeclarationContext) {
	if ast == nil {
		return
	}
	ids := cppIdentifierTexts(ast.AllIdentifier())
	if len(ids) == 0 {
		return
	}
	name := ids[len(ids)-1]
	if bp == nil {
		// Out-of-class constructor: find the owning blueprint by prefix.
		for i := len(ids) - 1; i > 0; i-- {
			prefix := strings.Join(ids[:i], "::")
			if candidate := b.cppLookupBlueprint(prefix); candidate != nil {
				bp = candidate
				break
			}
		}
		if bp == nil {
			return
		}
	}
	if name == "" {
		name = cppSimpleName(bp.Name)
	}
	ptl, _ := ast.ParameterTypeList().(*objcparser.ParameterTypeListContext)
	params, variadic := b.cppParseParameterTypeList(ptl)
	fn := b.cppEnsureMethodFunction(bp, name, cppMethodConstructor, ssa.CreateAnyType(), params, variadic)
	var initList *objcparser.CppCtorInitializerListContext
	if raw, ok := ast.CppCtorInitializerList().(*objcparser.CppCtorInitializerListContext); ok {
		initList = raw
	}
	if body, ok := ast.CompoundStatement().(*objcparser.CompoundStatementContext); ok && body != nil {
		b.cppAttachMethodBody(fn, bp, name, false, params, body, initList)
	}
}

func (b *astbuilder) cppBuildDestructorDeclaration(bp *ssa.Blueprint, ast *objcparser.CppDestructorDeclarationContext) {
	if ast == nil {
		return
	}
	ids := cppIdentifierTexts(ast.AllIdentifier())
	if bp == nil && len(ids) > 1 {
		for i := len(ids) - 1; i > 0; i-- {
			prefix := strings.Join(ids[:i], "::")
			if candidate := b.cppLookupBlueprint(prefix); candidate != nil {
				bp = candidate
				break
			}
		}
	}
	if bp == nil {
		return
	}
	name := cppSimpleName(bp.Name)
	fn := b.cppEnsureMethodFunction(bp, name, cppMethodDestructor, ssa.CreateAnyType(), nil, false)
	if body, ok := ast.CompoundStatement().(*objcparser.CompoundStatementContext); ok && body != nil {
		b.cppAttachMethodBody(fn, bp, name, false, nil, body, nil)
	}
}

func (b *astbuilder) cppBuildConversionOperator(bp *ssa.Blueprint, ast *objcparser.CppConversionOperatorDeclarationContext) {
	if bp == nil || ast == nil {
		return
	}
	retType := ssa.Type(ssa.CreateAnyType())
	typeText := ""
	if ct, ok := ast.CppConversionTypeName().(*objcparser.CppConversionTypeNameContext); ok && ct != nil {
		typeText = strings.TrimSpace(ct.GetText())
		if sq, ok := ct.SpecifierQualifierList().(*objcparser.SpecifierQualifierListContext); ok && sq != nil {
			retType = b.buildSpecifierQualifierList(sq)
		}
	}
	name := "operator"
	if typeText != "" {
		name += " " + typeText
	}
	ptl, _ := ast.ParameterTypeList().(*objcparser.ParameterTypeListContext)
	params, variadic := b.cppParseParameterTypeList(ptl)
	fn := b.cppEnsureMethodFunction(bp, name, cppMethodNormal, retType, params, variadic)
	if body, ok := ast.CompoundStatement().(*objcparser.CompoundStatementContext); ok && body != nil {
		b.cppAttachMethodBody(fn, bp, name, false, params, body, nil)
	}
}

func (b *astbuilder) cppBuildOutOfClassConstructor(ast *objcparser.CppConstructorDeclarationContext) {
	b.cppBuildConstructorDeclaration(nil, ast)
}

func (b *astbuilder) cppBuildOutOfClassDestructor(ast *objcparser.CppDestructorDeclarationContext) {
	b.cppBuildDestructorDeclaration(nil, ast)
}

func (b *astbuilder) buildCppCtorInitializerList(bp *ssa.Blueprint, ast *objcparser.CppCtorInitializerListContext) {
	if ast == nil || bp == nil {
		return
	}
	receiver := b.PeekValue("this")
	if receiver == nil {
		receiver = b.PeekValue("self")
	}
	if receiver == nil {
		return
	}
	for _, raw := range ast.AllCppCtorInitializer() {
		init, _ := raw.(*objcparser.CppCtorInitializerContext)
		if init == nil {
			continue
		}
		ids := cppIdentifierTexts(init.AllIdentifier())
		if len(ids) == 0 {
			continue
		}
		name := ids[len(ids)-1]
		if name == "" {
			continue
		}
		var vals ssa.Values
		if al, ok := init.ArgumentExpressionList().(*objcparser.ArgumentExpressionListContext); ok && al != nil {
			vals = b.buildArgumentExpressionList(al)
		}
		var val ssa.Value
		if init.BracedInitializer() != nil {
			if bi, ok := init.BracedInitializer().(*objcparser.BracedInitializerContext); ok {
				val = b.buildBracedInitializer(bi, nil)
			}
		}
		if func() bool {
			member := bp.GetNormalMember(name)
			if member == nil {
				return false
			}
			if val == nil {
				if len(vals) > 0 {
					val = vals[0]
				} else {
					val = b.GetDefaultValue(member.GetType())
				}
			}
			addr, left := b.memberAccess(receiver, b.emitMemberKey(name), true, true)
			if !utils.IsNil(addr) && left != nil {
				b.assignToVar(left, addr, val)
			}
			return true
		}() {
			continue
		}
		// Base-class constructor: dispatch when the initializer names a parent.
		var target *ssa.Blueprint
		for _, parent := range bp.ParentBlueprints {
			if parent != nil && (parent.Name == name || cppSimpleName(parent.Name) == name) {
				target = parent
				break
			}
		}
		if target != nil && target.Constructor != nil {
			if fn, ok := ssa.ToFunction(target.Constructor); ok && fn != nil {
				callArgs := append(ssa.Values{receiver}, vals...)
				b.EmitCall(b.NewCall(fn, callArgs))
			}
		}
	}
}

func (b *astbuilder) buildBracedInitializer(ast *objcparser.BracedInitializerContext, typ ssa.Type) ssa.Value {
	if ast == nil {
		if typ != nil {
			return b.GetDefaultValue(typ)
		}
		return b.EmitUndefined("initializer")
	}
	list, _ := ast.InitializerList().(*objcparser.InitializerListContext)
	if list == nil {
		if typ != nil {
			return b.GetDefaultValue(typ)
		}
		return b.EmitUndefined("initializer")
	}
	if typ != nil {
		return b.buildInitializerList(list, typ)
	}
	return b.buildInitializerList(list)
}

func (b *astbuilder) buildCppLambdaExpression(ast *objcparser.CppLambdaExpressionContext) ssa.Value {
	if ast == nil {
		return b.EmitConstInst(0)
	}
	previous := b.FunctionBuilder
	if previous == nil {
		return b.EmitConstInstNil()
	}
	var params []cppParam
	if ptl, ok := ast.ParameterTypeList().(*objcparser.ParameterTypeListContext); ok && ptl != nil {
		params, _ = b.cppParseParameterTypeList(ptl)
	}
	retType := ssa.Type(ssa.CreateAnyType())
	if tn, ok := ast.TypeName().(*objcparser.TypeNameContext); ok && tn != nil {
		if typ := b.buildTypeName(tn); typ != nil {
			retType = typ
		}
	}
	prevSupport := previous.SupportClosure
	previous.SupportClosure = true
	fn := previous.NewFunc("")
	previous.SupportClosure = prevSupport
	if fn == nil {
		return b.EmitConstInstNil()
	}
	paramTypes := make(ssa.Types, 0, len(params))
	for _, p := range params {
		paramTypes = append(paramTypes, p.typ)
	}
	fn.SetType(ssa.NewFunctionType("", paramTypes, retType, false))
	fn.SetCurrentReturnType(retType)

	b.FunctionBuilder = previous.PushFunction(fn)
	b.SupportClosure = true
	b.SetForceCapture(true)
	for _, p := range params {
		param := b.NewParam(p.name)
		param.SetType(p.typ)
	}
	if body, ok := ast.CompoundStatement().(*objcparser.CompoundStatementContext); ok && body != nil {
		b.buildCompoundStatement(body, true)
	}
	b.Finish()
	b.SetForceCapture(false)
	b.FunctionBuilder = b.PopFunction()
	b.FunctionBuilder = previous
	return fn
}

func (b *astbuilder) buildCppNewExpression(ast *objcparser.CppNewExpressionContext) ssa.Value {
	if ast == nil {
		return b.EmitConstInst(0)
	}
	var elem ssa.Type = ssa.CreateAnyType()
	if sq, ok := ast.SpecifierQualifierList().(*objcparser.SpecifierQualifierListContext); ok && sq != nil {
		elem = b.buildSpecifierQualifierList(sq)
	}
	if elem == nil {
		elem = ssa.CreateAnyType()
	}
	var initArgs ssa.Values
	lists := ast.AllArgumentExpressionList()
	if len(lists) > 0 {
		// The final argument list is the constructor/initializer list.
		for i, raw := range lists {
			if al, ok := raw.(*objcparser.ArgumentExpressionListContext); ok && al != nil {
				vals := b.buildArgumentExpressionList(al)
				if i == len(lists)-1 {
					initArgs = vals
				}
			}
		}
	}
	if ast.BracedInitializer() != nil {
		if bi, ok := ast.BracedInitializer().(*objcparser.BracedInitializerContext); ok {
			if v := b.buildBracedInitializer(bi, elem); v != nil {
				initArgs = append(initArgs, v)
			}
		}
	}
	ptr := b.emitHeapPointer(elem)
	if bp, ok := ssa.ToBluePrintType(elem); ok && bp != nil {
		if !utils.IsNil(ptr) {
			pt := ssa.NewPointerType()
			pt.SetName("Pointer")
			pt.FieldType = bp
			ptr.SetType(pt)
		}
		if v := bp.Constructor; v != nil {
			if fn, ok := ssa.ToFunction(v); ok && fn != nil {
				callArgs := append(ssa.Values{ptr}, initArgs...)
				if call := b.EmitCall(b.NewCall(fn, callArgs)); call != nil {
					call.SetType(bp)
				}
			}
		}
	}
	return ptr
}

func (b *astbuilder) buildCppDeleteStatement(ast *objcparser.CppDeleteStatementContext) {
	if ast == nil {
		return
	}
	e, ok := ast.Expression().(*objcparser.ExpressionContext)
	if !ok || e == nil {
		return
	}
	value, _ := b.buildExpression(e, false)
	if utils.IsNil(value) {
		return
	}
	if bp := cppBlueprintFromValue(value); bp != nil && bp.Destructor != nil {
		if dtor, ok := ssa.ToFunction(bp.Destructor); ok && dtor != nil {
			b.EmitCall(b.NewCall(dtor, ssa.Values{value}))
		}
	}
	freeFn, ok := b.GetFunc("free", "")
	if !ok || freeFn == nil {
		if bp := b.objcLookupBlueprintGlobal("free"); bp != nil {
			// no-op; keep the pointer as evaluated.
		}
	}
	var callee ssa.Value
	if freeFn != nil {
		callee = freeFn
	} else {
		callee = b.EmitUndefined("free")
	}
	if call := b.EmitCall(b.NewCall(callee, ssa.Values{value})); call != nil {
		ssa.MarkFree(call, value)
	}
}

func (b *astbuilder) objcLookupBlueprintGlobal(name string) *ssa.Blueprint {
	if b == nil || b.FunctionBuilder == nil {
		return nil
	}
	return b.GetBluePrint(name)
}

func cppBlueprintFromValue(v ssa.Value) *ssa.Blueprint {
	if utils.IsNil(v) {
		return nil
	}
	typ := v.GetType()
	if typ == nil {
		return nil
	}
	if bp, ok := ssa.ToBluePrintType(typ); ok {
		return bp
	}
	if obj, ok := typ.(*ssa.ObjectType); ok && obj != nil && obj.Kind == ssa.PointerKind {
		if bp, ok := ssa.ToBluePrintType(obj.FieldType); ok {
			return bp
		}
	}
	return nil
}

func (b *astbuilder) cppResolveMemberCall(receiver ssa.Value, methodName string) (*ssa.Function, ssa.Value, bool) {
	bp := cppBlueprintFromValue(receiver)
	if bp == nil || methodName == "" {
		return nil, nil, false
	}
	// A field/property with the same name wins: `obj.block()` calls the field.
	if bp.GetNormalMember(methodName) != nil {
		return nil, nil, false
	}
	if v := bp.GetNormalMethod(methodName); v != nil {
		if fn, ok := ssa.ToFunction(v); ok && fn != nil {
			return fn, receiver, true
		}
	}
	if v := bp.GetStaticMethod(methodName); v != nil {
		if fn, ok := ssa.ToFunction(v); ok && fn != nil {
			return fn, nil, true
		}
	}
	return nil, nil, false
}

func (b *astbuilder) cppResolveUnqualifiedMethodCall(methodName string) (*ssa.Function, ssa.Value, bool) {
	bp := b.MarkedThisClassBlueprint
	if bp == nil || methodName == "" {
		return nil, nil, false
	}
	if local := b.PeekValue(methodName); local != nil {
		return nil, nil, false
	}
	if v := bp.GetNormalMethod(methodName); v != nil {
		if fn, ok := ssa.ToFunction(v); ok && fn != nil {
			receiver := b.PeekValue("this")
			if receiver == nil {
				receiver = b.PeekValue("self")
			}
			if receiver != nil {
				return fn, receiver, true
			}
		}
	}
	if v := bp.GetStaticMethod(methodName); v != nil {
		if fn, ok := ssa.ToFunction(v); ok && fn != nil {
			return fn, nil, true
		}
	}
	return nil, nil, false
}

func cppPostfixMemberName(sf *objcparser.PostfixSuffixContext) (string, bool) {
	if sf == nil || sf.Identifier() == nil {
		return "", false
	}
	if sf.Dot() != nil || sf.Arrow() != nil {
		return sf.Identifier().GetText(), true
	}
	return "", false
}

func cppPostfixIsCall(sf *objcparser.PostfixSuffixContext) bool {
	return sf != nil && sf.LeftParen() != nil && sf.RightParen() != nil
}

func (b *astbuilder) cppEvalCallSuffix(sf *objcparser.PostfixSuffixContext) ssa.Values {
	if sf == nil {
		return nil
	}
	if al, ok := sf.ArgumentExpressionList().(*objcparser.ArgumentExpressionListContext); ok && al != nil {
		return b.buildArgumentExpressionList(al)
	}
	return nil
}

// cppTryQualifiedPostfix resolves `ns::fn(args)` and `Class::method(args)`
// before the generic postfix evaluator turns `ns` into an ordinary variable.
func (b *astbuilder) cppTryQualifiedPostfix(ast *objcparser.PostfixExpressionContext, isLeft bool) (ssa.Value, *ssa.Variable, int, bool) {
	if ast == nil {
		return nil, nil, 0, false
	}
	primary, _ := ast.PrimaryExpression().(*objcparser.PrimaryExpressionContext)
	if primary == nil {
		return nil, nil, 0, false
	}
	name := ""
	if id := primary.Identifier(); id != nil {
		name = id.GetText()
	} else if scoped, ok := primary.CppScopedIdentifier().(*objcparser.CppScopedIdentifierContext); ok && scoped != nil && scoped.Identifier() != nil {
		name = "::" + scoped.Identifier().GetText()
	}
	if name == "" {
		return nil, nil, 0, false
	}
	suffixes := ast.AllPostfixSuffix()
	consumed := 0
	qualified := name
	for consumed < len(suffixes) {
		sf, _ := suffixes[consumed].(*objcparser.PostfixSuffixContext)
		if sf == nil {
			break
		}
		if sf.DColon() != nil && sf.Identifier() != nil {
			qualified += "::" + sf.Identifier().GetText()
			consumed++
			continue
		}
		if cqs, ok := sf.CppTemplateQualifiedSuffix().(*objcparser.CppTemplateQualifiedSuffixContext); ok && cqs != nil && cqs.Identifier() != nil {
			qualified += "::" + cqs.Identifier().GetText()
			consumed++
			continue
		}
		break
	}
	if consumed == 0 {
		return nil, nil, 0, false
	}
	if consumed < len(suffixes) {
		if callSuffix, ok := suffixes[consumed].(*objcparser.PostfixSuffixContext); ok && cppPostfixIsCall(callSuffix) {
			args := b.cppEvalCallSuffix(callSuffix)
			var callee ssa.Value
			var callArgs ssa.Values
			if fn := b.cppLookupFunction(qualified); fn != nil {
				callee = fn
				callArgs = args
			} else if bp := b.cppLookupBlueprint(qualified); bp != nil {
				// Constructor temporary `Class(args)`.
				if v := bp.Constructor; v != nil {
					if fn, ok := ssa.ToFunction(v); ok && fn != nil {
						callee = fn
						callArgs = args
					}
				}
			}
			if callee == nil {
				// Static method through Class::method(args).
				if idx := strings.LastIndex(qualified, "::"); idx > 0 {
					owner := b.cppLookupBlueprint(qualified[:idx])
					method := qualified[idx+2:]
					if owner != nil && method != "" {
						if v := owner.GetStaticMethod(method); v != nil {
							if fn, ok := ssa.ToFunction(v); ok && fn != nil {
								callee = fn
								callArgs = args
							}
						} else if v := owner.GetNormalMethod(method); v != nil {
							if fn, ok := ssa.ToFunction(v); ok && fn != nil && len(args) > 0 {
								callee = fn
								callArgs = args
							}
						}
					}
				}
			}
			if callee == nil {
				callee = b.EmitUndefined(qualified)
				callArgs = args
			}
			value := ssa.Value(b.EmitCall(b.NewCall(callee, callArgs)))
			if utils.IsNil(value) {
				value = b.EmitUndefined(qualified)
			}
			return value, nil, consumed + 1, true
		}
	}
	if fn := b.cppLookupFunction(qualified); fn != nil {
		return fn, nil, consumed, true
	}
	if bp := b.cppLookupBlueprint(qualified); bp != nil {
		if container := bp.Container(); container != nil {
			return container, nil, consumed, true
		}
		return b.EmitUndefined(qualified), nil, consumed, true
	}
	return b.EmitUndefined(strings.TrimPrefix(qualified, "::")), nil, consumed, true
}

func cppSortNames(names []string) {
	sort.Strings(names)
}

var _ = log.Debugf

func (b *astbuilder) buildCppTemplateCallExpression(ast *objcparser.CppTemplateCallExpressionContext) ssa.Value {
	if ast == nil {
		return b.EmitConstInst(0)
	}
	name := ""
	if ast.Identifier() != nil {
		name = ast.Identifier().GetText()
	}
	var args ssa.Values
	if al, ok := ast.ArgumentExpressionList().(*objcparser.ArgumentExpressionListContext); ok && al != nil {
		args = b.buildArgumentExpressionList(al)
	}
	var callee ssa.Value
	if fn := b.cppLookupFunction(name); fn != nil {
		callee = fn
	}
	if callee == nil {
		if bp := b.cppLookupBlueprint(name); bp != nil && bp.Constructor != nil {
			if fn, ok := ssa.ToFunction(bp.Constructor); ok && fn != nil {
				callee = fn
			}
		}
	}
	if callee == nil {
		callee = b.EmitUndefined(name)
	}
	if call := b.EmitCall(b.NewCall(callee, args)); call != nil {
		return call
	}
	return b.EmitUndefined(name)
}

func (b *astbuilder) buildCppTemplateBracedExpression(ast *objcparser.CppTemplateBracedExpressionContext) ssa.Value {
	if ast == nil {
		return b.EmitConstInst(0)
	}
	name := ""
	if ast.Identifier() != nil {
		name = ast.Identifier().GetText()
	}
	var typ ssa.Type
	if bp := b.cppLookupBlueprint(name); bp != nil {
		typ = bp
	}
	if bi, ok := ast.BracedInitializer().(*objcparser.BracedInitializerContext); ok && bi != nil {
		if typ != nil {
			return b.buildBracedInitializer(bi, typ)
		}
		return b.buildBracedInitializer(bi, nil)
	}
	return b.EmitUndefined(name)
}

// cppTryOutOfClassMethod attaches `int ns::Class::Method(...) { ... }` to the
// class blueprint instead of creating an unrelated free function.
func (b *astbuilder) cppTryOutOfClassMethod(ds objcparser.IDeclarationSpecifierContext, decl *objcparser.DeclaratorContext, body objcparser.ICompoundStatementContext) bool {
	if decl == nil || body == nil {
		return false
	}
	dd, _ := decl.DirectDeclarator().(*objcparser.DirectDeclaratorContext)
	if dd == nil || b.cppDeclaratorFunctionSuffix(decl) == nil {
		return false
	}
	full := cppQualifiedContextText(dd)
	if !strings.Contains(full, "::") {
		return false
	}
	idx := strings.LastIndex(full, "::")
	ownerName := full[:idx]
	methodName := full[idx+2:]
	if ownerName == "" || methodName == "" {
		return false
	}
	owner := b.cppLookupBlueprint(ownerName)
	if owner == nil {
		return false
	}
	retType := ssa.Type(ssa.CreateAnyType())
	if spec, ok := ds.(*objcparser.DeclarationSpecifierContext); ok && spec != nil {
		retType = b.buildDeclarationSpecifier(spec)
	}
	params, variadic := b.cppParseDeclaratorMethodParams(decl)
	kind := cppMethodNormal
	if cppStaticFromDeclarationSpecifier(ds) {
		kind = cppMethodStatic
	}
	fn := b.cppEnsureMethodFunction(owner, methodName, kind, retType, params, variadic)
	b.cppAttachMethodBody(fn, owner, methodName, kind == cppMethodStatic, params, body, nil)
	return true
}

// cppStripTemplateArgs removes balanced template-argument lists from a
// qualified type name: `demo::Box<int>` -> `demo::Box`.
func cppStripTemplateArgs(name string) string {
	if !strings.ContainsAny(name, "<>") {
		return name
	}
	var sb strings.Builder
	depth := 0
	for _, r := range name {
		switch r {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				sb.WriteRune(r)
			}
		}
	}
	return sb.String()
}

func (b *astbuilder) cppBuildMethodFromParts(bp *ssa.Blueprint, ds *objcparser.DeclarationSpecifierContext, decl *objcparser.DeclaratorContext, body objcparser.ICompoundStatementContext) bool {
	if bp == nil || decl == nil || !cIsFunctionPrototypeDeclarator(decl) {
		return false
	}
	retType := ssa.Type(ssa.CreateAnyType())
	if ds != nil {
		retType = b.buildDeclarationSpecifier(ds)
	}
	params, variadic := b.cppParseDeclaratorMethodParams(decl)
	methodName := cppSimpleName(cppQualifiedContextText(decl.DirectDeclarator()))
	if methodName == "" && decl.DirectDeclarator() != nil {
		if dd, ok := decl.DirectDeclarator().(*objcparser.DirectDeclaratorContext); ok && dd.Identifier(0) != nil {
			methodName = dd.Identifier(0).GetText()
		}
	}
	if methodName == "" {
		return false
	}
	kind := cppMethodNormal
	if cppStaticFromDeclarationSpecifier(ds) {
		kind = cppMethodStatic
	}
	fn := b.cppEnsureMethodFunction(bp, methodName, kind, retType, params, variadic)
	if body != nil {
		b.cppAttachMethodBody(fn, bp, methodName, kind == cppMethodStatic, params, body, nil)
	}
	return true
}
