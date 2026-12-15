package cpp2ssa

import (
	"fmt"
	"strings"

	"github.com/yaklang/antlr/v4"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/cfamily"
	"github.com/yaklang/yaklang/common/yak/cfamily/cliteral"
	cppparser "github.com/yaklang/yaklang/common/yak/cpp/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// paramInfo is one formal parameter: a name (may be empty) and its type.
type paramInfo struct {
	name        string
	typ         ssa.Type
	source      *cppparser.ParameterDeclarationContext
	isReference bool
	isPack      bool
}

// declaratorInfo is the meaning of a C++ declarator: the declared name, its
// class scope when qualified, the resolved type, and the parameter list when the
// declarator is a function.
type declaratorInfo struct {
	name        string
	scope       []string
	typ         ssa.Type
	params      []paramInfo
	isFunction  bool
	isReference bool
	isPack      bool
	isVirtual   bool
	variadic    bool
	isStatic    bool
}

func (b *singleFileBuilder) visitTranslationUnit(raw cppparser.ITranslationUnitContext) {
	tu, ok := raw.(*cppparser.TranslationUnitContext)
	if !ok || tu == nil {
		return
	}
	b.visitDeclarationSeq(tu.DeclarationSeq())
}

func (b *singleFileBuilder) visitDeclarationSeq(raw cppparser.IDeclarationSeqContext) {
	seq, ok := raw.(*cppparser.DeclarationSeqContext)
	if !ok || seq == nil {
		return
	}
	for _, declaration := range seq.AllDeclaration() {
		b.visitDeclaration(declaration)
		if b.IsStop() {
			return
		}
	}
}

func (b *singleFileBuilder) visitDeclaration(raw cppparser.IDeclarationContext) {
	declaration, ok := raw.(*cppparser.DeclarationContext)
	if !ok || declaration == nil {
		return
	}
	switch {
	case declaration.ExportDeclaration() != nil:
		ex := declaration.ExportDeclaration()
		b.visitDeclaration(ex.Declaration())
		b.visitDeclarationSeq(ex.DeclarationSeq())
	case declaration.ModuleDeclaration() != nil:
		if key := declaration.ModuleDeclaration().Identifier(); key != nil && key.GetText() == "import" {
			b.unsupportedOperation("C++ module import requires a module interface")
		}
	case declaration.BlockDeclaration() != nil:
		b.visitBlockDeclaration(declaration.BlockDeclaration())
	case declaration.FunctionDefinition() != nil:
		b.visitFunctionDefinition(declaration.FunctionDefinition(), b.class)
	case declaration.TemplateDeclaration() != nil:
		b.visitTemplateDeclaration(declaration.TemplateDeclaration())
	case declaration.ExplicitInstantiation() != nil:
		if explicit, ok := declaration.ExplicitInstantiation().(*cppparser.ExplicitInstantiationContext); ok && explicit != nil {
			b.visitDeclaration(explicit.Declaration())
		}
	case declaration.ExplicitSpecialization() != nil:
		if explicit, ok := declaration.ExplicitSpecialization().(*cppparser.ExplicitSpecializationContext); ok && explicit != nil {
			b.visitDeclaration(explicit.Declaration())
		}
	case declaration.NamespaceDefinition() != nil:
		b.visitNamespaceDefinition(declaration.NamespaceDefinition())
	case declaration.LinkageSpecification() != nil:
		b.visitLinkageSpecification(declaration.LinkageSpecification())
	}
}

func (b *singleFileBuilder) visitBlockDeclaration(raw cppparser.IBlockDeclarationContext) {
	declaration, ok := raw.(*cppparser.BlockDeclarationContext)
	if !ok || declaration == nil {
		return
	}
	switch {
	case declaration.AsmDefinition() != nil:
		b.visitAsmDefinition(declaration.AsmDefinition())
	case declaration.SimpleDeclaration() != nil:
		b.visitSimpleDeclaration(declaration.SimpleDeclaration())
	case declaration.UsingDeclaration() != nil:
		b.visitUsingDeclaration(declaration.UsingDeclaration())
	case declaration.UsingDirective() != nil:
		b.visitUsingDirective(declaration.UsingDirective())
	case declaration.AliasDeclaration() != nil:
		b.visitAliasDeclaration(declaration.AliasDeclaration())
	case declaration.NamespaceAliasDefinition() != nil:
		b.visitNamespaceAlias(declaration.NamespaceAliasDefinition())
	}
}

// lowerCallShapedDeclaration rewrites the grammar's declaration reading of a
// statement such as `println(value);`. The C++ grammar cannot tell `T (x);`
// (a declaration) from `f(x);` (a call) without a symbol table, and ANTLR picks
// the declaration alternative. Resolve the callee before interpreting the
// parenthesized declarator as an argument, including nested calls.
func (b *singleFileBuilder) lowerCallShapedDeclaration(raw cppparser.IBlockDeclarationContext) bool {
	block, ok := raw.(*cppparser.BlockDeclarationContext)
	if !ok || block == nil || block.SimpleDeclaration() == nil {
		return false
	}
	declaration, ok := block.SimpleDeclaration().(*cppparser.SimpleDeclarationContext)
	if !ok || declaration == nil {
		return false
	}
	if declaration.DeclSpecifierSeq() == nil {
		if b.lowerCallDeclarator(declaration) {
			return true
		}
		if b.lowerDeclaratorStore(declaration) {
			return true
		}
		// `println("x");` parses as a declaration of a variable named println
		// with a parenthesized initializer: there is no decl-specifier. A block
		// declaration always needs a type, so this shape is a call.
		return b.lowerCallInitializerDeclaration(declaration)
	}
	callee := strings.TrimSpace(declaration.DeclSpecifierSeq().GetText())
	if !isCppName(callee) {
		return false
	}
	list, ok := declaration.InitDeclaratorList().(*cppparser.InitDeclaratorListContext)
	if !ok || list == nil || len(list.AllInitDeclarator()) != 1 {
		return false
	}
	init, ok := list.AllInitDeclarator()[0].(*cppparser.InitDeclaratorContext)
	if !ok || init == nil || init.Declarator() == nil {
		return false
	}
	if init.Initializer() != nil {
		// The grammar can split ns::f(a,b) between a specifier "ns" and
		// a declarator "::f" with a parenthesized initializer.
		return b.lowerCallInitializerDeclaration(declaration)
	}
	if b.isKnownTypeSpelling(callee) {
		return false
	}
	inner := parenthesizedDeclaratorInner(init.Declarator())
	if inner == nil {
		return false
	}
	defer b.SetRange(declaration)()
	calleeValue := b.resolveCallableValue(callee, 1)
	if utils.IsNil(calleeValue) {
		return false
	}
	var argumentValue ssa.Value
	if argument := parenthesizedDeclaratorIdentifier(init.Declarator()); argument != "" {
		argumentValue = b.peekIdentifier(argument)
		if utils.IsNil(argumentValue) && strings.Contains(callee, "::") && strings.ToUpper(argument) == argument {
			// Constants from skipped system headers may be unresolved. Avoid
			// turning an ordinary declaration such as ns::Type(x) into a call.
			argumentValue = b.ReadValue(argument)
		}
	} else {
		// `println(*p);` and `println(values[1]);` parse as declarations whose
		// parenthesized declarator is an expression-shaped declarator.
		argumentValue = b.evalDeclaratorExpression(inner)
	}
	if utils.IsNil(argumentValue) {
		// A sibling function used as a callback can be exported without
		// having a binding in this body. Do not turn unknown types into calls.
		name := parenthesizedDeclaratorIdentifier(init.Declarator())
		if name == "" {
			return false
		}
		fn, ok := ssa.ToFunction(b.resolveIdentifierValue(name))
		if !ok {
			return false
		}
		argumentValue = fn
	}
	if len(b.visible[callee]) > 1 {
		calleeValue = b.resolveCallWithArguments(callee, []ssa.Value{argumentValue})
	}
	b.EmitCall(b.NewCall(calleeValue, []ssa.Value{argumentValue}))
	return true
}

// In a statement with no type specifier, a call with identifier arguments
// can be parsed as a function declarator. Only lower known callables.
func (b *singleFileBuilder) lowerCallDeclarator(decl *cppparser.SimpleDeclarationContext) bool {
	list := decl.InitDeclaratorList()
	if list == nil || len(list.AllInitDeclarator()) != 1 {
		return false
	}
	init := list.InitDeclarator(0)
	if init == nil || init.Declarator() == nil || init.Initializer() != nil {
		return false
	}
	ptr := init.Declarator().PointerDeclarator()
	if ptr == nil || len(ptr.AllPointerOperator()) != 0 || ptr.NoPointerDeclarator() == nil {
		return false
	}
	node := ptr.NoPointerDeclarator()
	if node.ParametersAndQualifiers() == nil || node.NoPointerDeclarator() == nil {
		return false
	}
	name := node.NoPointerDeclarator().GetText()
	if utils.IsNil(b.resolveIdentifierValue(name)) {
		return false
	}
	defer b.SetRange(node)()
	return !utils.IsNil(b.callFromDeclarator(name, node.ParametersAndQualifiers()))
}

// Without a type specifier the grammar can still parse *p = v and
// a[i] = v as declarations. Resolve only concrete, previously bound
// lvalues here; the initializer is evaluated once.
func (b *singleFileBuilder) lowerDeclaratorStore(decl *cppparser.SimpleDeclarationContext) bool {
	list := decl.InitDeclaratorList()
	if list == nil || len(list.AllInitDeclarator()) != 1 {
		return false
	}
	init := list.InitDeclarator(0)
	if init == nil || init.Declarator() == nil || init.Initializer() == nil {
		return false
	}
	set := init.Initializer().BraceOrEqualInitializer()
	ptr := init.Declarator().PointerDeclarator()
	if set == nil || set.Assign() == nil || ptr == nil || ptr.NoPointerDeclarator() == nil {
		return false
	}
	target := ptr.NoPointerDeclarator()
	defer b.SetRange(decl)()
	var variable *ssa.Variable
	ops := ptr.AllPointerOperator()
	// Typeless *(&place) is a parenthesized assignment. A real reference
	// declaration would have declaration specifiers and cannot enter here.
	for len(ops) == 1 && ops[0].GetText() == "*" && target.PointerDeclarator() != nil {
		inner := target.PointerDeclarator()
		nested := inner.AllPointerOperator()
		if len(nested) != 1 || nested[0].GetText() != "&" || inner.NoPointerDeclarator() == nil {
			break
		}
		ops = nil
		target = inner.NoPointerDeclarator()
	}
	if len(ops) > 0 {
		if target.DeclaratorId() == nil {
			return false
		}
		obj := b.PeekValue(target.DeclaratorId().GetText())
		for i, op := range ops {
			if op.GetText() != "*" || utils.IsNil(obj) {
				return false
			}
			if i+1 == len(ops) {
				_, variable = b.pointerTarget(obj)
			} else {
				obj = b.loadPointer(obj)
			}
		}
	} else if target.LeftBracket() != nil && target.NoPointerDeclarator() != nil && target.ConstantExpression() != nil {
		obj := b.evalDeclaratorExpression(target.NoPointerDeclarator())
		if utils.IsNil(obj) {
			return false
		}
		key := b.evalNode(target.ConstantExpression())
		if arr, at := b.ArrayElement(obj, key, b.pointerMembers); arr != nil {
			obj, key = arr, at
		}
		variable = b.CreateMemberCallVariable(obj, key)
	} else if id := target.DeclaratorId(); id != nil && (!utils.IsNil(b.PeekValue(id.GetText())) || b.class != nil && !utils.IsNil(b.class.GetNormalMember(id.GetText()))) {
		_, variable = b.identifierLValue(id.GetText(), false)
	}
	if variable == nil {
		return false
	}
	right := b.evalNode(set.InitializerClause())
	if target.DeclaratorId() != nil && len(ptr.AllPointerOperator()) == 0 && !utils.IsNil(right) {
		if _, record := ssa.ToClassBluePrintType(right.GetType()); record && right.GetLastVariable() != nil {
			copy := b.copyRecord(right)
			copy.SetType(right.GetType())
			right = copy
		}
	}
	b.AssignVariable(variable, right)
	return true
}

// lowerCallInitializerDeclaration lowers `f(args);` when the parser read the
// call as a declaration whose declarator is the function name and whose
// initializer is the parenthesized argument list.
func (b *singleFileBuilder) lowerCallInitializerDeclaration(declaration *cppparser.SimpleDeclarationContext) bool {
	list, ok := declaration.InitDeclaratorList().(*cppparser.InitDeclaratorListContext)
	if !ok || list == nil || len(list.AllInitDeclarator()) != 1 {
		return false
	}
	init, ok := list.AllInitDeclarator()[0].(*cppparser.InitDeclaratorContext)
	if !ok || init == nil || init.Declarator() == nil || init.Initializer() == nil {
		return false
	}
	initializer, ok := init.Initializer().(*cppparser.InitializerContext)
	if !ok || initializer == nil || initializer.ExpressionList() == nil {
		return false
	}
	name := bareDeclaratorName(init.Declarator())
	if name == "" {
		return false
	}
	if prefix := declaration.DeclSpecifierSeq(); prefix != nil {
		if !strings.HasPrefix(name, "::") || isBuiltinTypeSpelling(prefix.GetText()) {
			return false
		}
		name = prefix.GetText() + name
	}
	if b.isKnownTypeSpelling(name) {
		return false
	}
	defer b.SetRange(declaration)()
	args := b.visitExpressionList(initializer.ExpressionList())
	callee := b.resolveCallWithArguments(name, args)
	if utils.IsNil(callee) {
		return false
	}
	b.EmitCall(b.NewCall(callee, args))
	return true
}

// bareDeclaratorName returns the name of a declarator with no pointer, array or
// parameter list decorations.
func bareDeclaratorName(raw cppparser.IDeclaratorContext) string {
	declarator, ok := raw.(*cppparser.DeclaratorContext)
	if !ok || declarator == nil {
		return ""
	}
	pointer, ok := declarator.PointerDeclarator().(*cppparser.PointerDeclaratorContext)
	if !ok || pointer == nil || len(pointer.AllPointerOperator()) != 0 {
		return ""
	}
	noPointer, ok := pointer.NoPointerDeclarator().(*cppparser.NoPointerDeclaratorContext)
	if !ok || noPointer == nil || noPointer.DeclaratorId() == nil {
		return ""
	}
	if noPointer.LeftParen() != nil || noPointer.LeftBracket() != nil || noPointer.ParametersAndQualifiers() != nil {
		return ""
	}
	id, ok := noPointer.DeclaratorId().(*cppparser.DeclaratorIdContext)
	if !ok || id == nil {
		return ""
	}
	name := strings.TrimSpace(id.GetText())
	if !isCppName(name) {
		return ""
	}
	return name
}

// parenthesizedDeclaratorIdentifier returns the inner name of a declarator that
// is exactly `(name)`. Other declarator shapes return an empty string.
func parenthesizedDeclaratorIdentifier(raw cppparser.IDeclaratorContext) string {
	declarator, ok := raw.(*cppparser.DeclaratorContext)
	if !ok || declarator == nil {
		return ""
	}
	pointer, ok := declarator.PointerDeclarator().(*cppparser.PointerDeclaratorContext)
	if !ok || pointer == nil || len(pointer.AllPointerOperator()) != 0 {
		return ""
	}
	noPointer, ok := pointer.NoPointerDeclarator().(*cppparser.NoPointerDeclaratorContext)
	if !ok || noPointer == nil || noPointer.LeftParen() == nil || noPointer.RightParen() == nil {
		return ""
	}
	inner, ok := noPointer.PointerDeclarator().(*cppparser.PointerDeclaratorContext)
	if !ok || inner == nil || len(inner.AllPointerOperator()) != 0 {
		return ""
	}
	innerNoPointer, ok := inner.NoPointerDeclarator().(*cppparser.NoPointerDeclaratorContext)
	if !ok || innerNoPointer == nil || innerNoPointer.LeftParen() != nil || innerNoPointer.DeclaratorId() == nil {
		return ""
	}
	id, ok := innerNoPointer.DeclaratorId().(*cppparser.DeclaratorIdContext)
	if !ok || id == nil {
		return ""
	}
	name := strings.TrimSpace(id.GetText())
	if !isPlainCppIdentifier(name) {
		return ""
	}
	return name
}

func isCppName(name string) bool {
	for _, part := range strings.Split(strings.TrimPrefix(name, "::"), "::") {
		if !isPlainCppIdentifier(part) {
			return false
		}
	}
	return true
}

func isPlainCppIdentifier(text string) bool {
	if text == "" {
		return false
	}
	for index, r := range text {
		if r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			continue
		}
		if index > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

// isKnownTypeSpelling reports whether name already names a type in this
// translation unit. It never creates a blueprint, so an unknown callee name is
// not poisoned into a declaration on the next occurrence.
func (b *singleFileBuilder) isKnownTypeSpelling(name string) bool {
	if imported, ok := b.usingDeclarations[name]; ok {
		name = imported
	}
	if strings.HasPrefix(name, "std::") && lookupStdlibType(strings.TrimPrefix(name, "std::")) != nil {
		return true
	}
	if isBuiltinTypeSpelling(name) {
		return true
	}
	if _, ok := b.typeAliases[name]; ok {
		return true
	}
	if b.GetBluePrint(name) != nil {
		return true
	}
	return b.GetProgram().GetType(name) != nil
}

func isBuiltinTypeSpelling(name string) bool {
	switch name {
	case "void", "bool", "char", "wchar_t", "char16_t", "char32_t", "char8_t",
		"short", "shortint", "unsignedshort", "unsignedshortint",
		"int", "signed", "signedint", "unsigned", "unsignedint",
		"long", "longint", "unsignedlong", "unsignedlongint",
		"longlong", "longlongint", "unsignedlonglong", "unsignedlonglongint",
		"float", "double", "longdouble", "auto", "decltype", "size_t", "ssize_t",
		"ptrdiff_t", "intptr_t", "uintptr_t",
		"int8_t", "int16_t", "int32_t", "int64_t", "uint8_t", "uint16_t", "uint32_t", "uint64_t":
		return true
	}
	return false
}

// resolveIdentifierValue mirrors the lookup order of visitIdExpression without
// materializing an Undefined value.
func (b *singleFileBuilder) resolveIdentifierValue(name string) ssa.Value {
	// PeekValue must come before ReadValue: ReadValue creates an Undefined
	// binding for an unknown name, which would shadow the program export table
	// and turn a call to a sibling function into a call to an undefined value.
	if value := b.PeekValue(name); !utils.IsNil(value) {
		return value
	}
	if value := b.GetProgram().GetExportValue(name); !utils.IsNil(value) {
		return value
	}
	for _, using := range b.usingNamespaces {
		if value := b.PeekValue(using + "::" + name); !utils.IsNil(value) {
			return value
		}
		if value := b.GetProgram().GetExportValue(using + "::" + name); !utils.IsNil(value) {
			return value
		}
	}
	return nil
}

// visitSimpleDeclaration handles variable declarations, typedefs, prototypes and
// inline class/struct definitions such as `struct Point { int x; } p;`.
func (b *singleFileBuilder) visitSimpleDeclaration(raw cppparser.ISimpleDeclarationContext) {
	declaration, ok := raw.(*cppparser.SimpleDeclarationContext)
	if !ok || declaration == nil {
		return
	}
	info := b.typeSpecifierInfo(declaration.DeclSpecifierSeq())
	list := declaration.InitDeclaratorList()
	if list == nil {
		return
	}
	declarators, ok := list.(*cppparser.InitDeclaratorListContext)
	if !ok || declarators == nil {
		return
	}
	for _, rawInit := range declarators.AllInitDeclarator() {
		init, ok := rawInit.(*cppparser.InitDeclaratorContext)
		if !ok || init == nil || init.Declarator() == nil {
			continue
		}
		resolved := b.parseDeclarator(init.Declarator(), info.typ)
		resolved.isStatic = info.isStatic
		resolved.isVirtual = info.isVirtual
		if info.isTypedef {
			b.recordTypeAlias(resolved.name, info)
			continue
		}
		if resolved.isFunction {
			if init.Initializer() != nil {
				// `int (*fp)(int) = inc;` is a pointer variable holding a
				// function, not a prototype declaration.
				if value := b.visitInitializer(init.Initializer(), resolved.typ); !utils.IsNil(value) {
					b.AssignVariable(b.CreateVariable(resolved.name), value)
				}
				continue
			}
			b.declareFunction(resolved, b.class, info)
			continue
		}
		if resolved.isReference && b.bindReference(resolved.name, init.Initializer()) {
			continue
		}
		declared := b.declareValue(resolved, info)
		value := declared
		if initializer := init.Initializer(); initializer != nil {
			if assigned := b.visitInitializer(initializer, resolved.typ); !utils.IsNil(assigned) {
				initializerType := assigned.GetType()
				value = assigned
				// An array initialized by a string owns mutable storage. In
				// particular, an assignment through a pointer must update this
				// array without changing the source literal or a second array.
				if text, known := b.literals[assigned.GetId()]; known && !utils.IsNil(declared) &&
					resolved.typ != nil && resolved.typ.GetTypeKind() == ssa.SliceTypeKind {
					if shape := ssa.UnderlyingObjectType(resolved.typ); shape != nil && shape.FieldType != nil && shape.FieldType.GetTypeKind() == ssa.ByteTypeKind && len(text) < 256 {
						for i, n := 0, cfamily.ArrayBytes(text, shape.Len); i < n; i++ {
							ch := 0
							if i < len(text) {
								ch = int(text[i])
							}
							b.AssignVariable(b.CreateMemberCallVariable(declared, b.EmitConstInst(i), true), b.EmitConstInst(ch))
						}
						value = declared
					}
				}
				if _, record := ssa.ToClassBluePrintType(initializerType); (record || isPair(initializerType)) && !resolved.isReference && assigned.GetLastVariable() != nil &&
					(resolved.typ == nil || resolved.typ.GetTypeKind() != ssa.PointerKind) {
					value = b.copyRecord(assigned)
					value.SetType(initializerType)
				}
				if !info.isAuto && !resolved.isReference && (initializerType == nil || initializerType.GetTypeKind() != ssa.SliceTypeKind) {
					value.SetType(resolved.typ)
				}
				if info.isAuto && initializerType != nil && !utils.IsNil(declared) {
					// auto takes the initializer's type; the placeholder value
					// keeps that type for name-based type queries.
					declared.SetType(initializerType)
				}
			}
		}
		b.AssignVariable(b.CreateLocalVariable(resolved.name), value)
		if info.isStatic && b.class != nil {
			b.class.RegisterStaticMember(resolved.name, value)
		}
	}
}

func (b *singleFileBuilder) recordTypeAlias(name string, info declTypeInfo) {
	if name == "" {
		return
	}
	if info.className != "" {
		b.typeAliases[name] = info.className
		return
	}
	b.typeAliases[name] = info.text
}

// Give each record and array its own storage, including declarations
// without an initializer. Scalars start out undefined.
func (b *singleFileBuilder) declareValue(resolved declaratorInfo, info declTypeInfo) ssa.Value {
	var value ssa.Value
	if _, ok := ssa.ToClassBluePrintType(resolved.typ); ok || isPair(resolved.typ) || resolved.typ != nil && resolved.typ.GetTypeKind() == ssa.SliceTypeKind {
		value = b.EmitEmptyContainer()
	} else {
		value = b.EmitUndefined(resolved.name)
	}
	if utils.IsNil(value) {
		return nil
	}
	value.SetType(resolved.typ)
	if resolved.typ != nil {
		value.SetVerboseName(fmt.Sprintf("%s %s", info.text, resolved.name))
	}
	return value
}

func isPair(typ ssa.Type) bool {
	t, ok := ssa.ToObjectType(typ)
	return ok && t != nil && t.Name == "std::pair" && len(t.Keys) == 2
}

// The two operands of pair construction initialize independent subobjects.
// Use the fields declared by the type, so reads and writes share storage.
func (b *singleFileBuilder) pairValue(typ ssa.Type, values []ssa.Value) ssa.Value {
	if !isPair(typ) || len(values) != 2 || utils.IsNil(values[0]) || utils.IsNil(values[1]) {
		return nil
	}
	t, _ := ssa.ToObjectType(typ)
	obj := b.EmitEmptyContainer()
	if utils.IsNil(obj) {
		return nil
	}
	obj.SetType(t)
	for i, value := range values {
		b.AssignVariable(b.CreateMemberCallVariable(obj, t.Keys[i], true), value)
	}
	return obj
}

// visitInitializer evaluates `= expr`, `(expr)`, `{...}` and `{x, y}`.
func (b *singleFileBuilder) visitInitializer(raw cppparser.IInitializerContext, typ ssa.Type) ssa.Value {
	initializer, ok := raw.(*cppparser.InitializerContext)
	if !ok || initializer == nil {
		return nil
	}
	if braceOrEqual := initializer.BraceOrEqualInitializer(); braceOrEqual != nil {
		return b.visitBraceOrEqualInitializer(braceOrEqual, typ)
	}
	if list := initializer.ExpressionList(); list != nil {
		values := b.visitExpressionList(list)
		if pair := b.pairValue(typ, values); pair != nil {
			return pair
		}
		if len(values) > 0 {
			return values[0]
		}
	}
	return nil
}

func (b *singleFileBuilder) visitBraceOrEqualInitializer(raw cppparser.IBraceOrEqualInitializerContext, typ ssa.Type) ssa.Value {
	initializer, ok := raw.(*cppparser.BraceOrEqualInitializerContext)
	if !ok || initializer == nil {
		return nil
	}
	if clause := initializer.InitializerClause(); clause != nil {
		if braced := clause.BracedInitList(); braced != nil {
			return b.visitBracedInitList(braced, typ)
		}
		return b.evalNode(clause)
	}
	if braced := initializer.BracedInitList(); braced != nil {
		return b.visitBracedInitList(braced, typ)
	}
	return nil
}

// Braced aggregates initialize fields in declaration order. Positional
// initializers for arrays retain their element index, even with one item.
func (b *singleFileBuilder) visitBracedInitList(raw cppparser.IBracedInitListContext, typ ssa.Type) ssa.Value {
	braced, ok := raw.(*cppparser.BracedInitListContext)
	if !ok || braced == nil {
		return b.EmitConstInstNil()
	}
	list := braced.InitializerList()
	if list == nil {
		value := b.EmitUndefined("braced-init")
		if typ != nil {
			value.SetType(typ)
		}
		return value
	}
	class, _ := ssa.ToClassBluePrintType(typ)
	values := b.visitInitializerList(list, b.aggregateFields[class]...)
	if pair := b.pairValue(typ, values); pair != nil {
		return pair
	}
	if class, ok := ssa.ToClassBluePrintType(typ); ok && utils.IsNil(class.Constructor) && len(class.GetParentBlueprint()) == 0 {
		if fields := b.aggregateFields[class]; len(fields) >= len(values) && len(values) > 0 {
			obj := b.EmitEmptyContainer()
			if utils.IsNil(obj) {
				return nil
			}
			obj.SetType(class)
			for i, member := range values {
				b.AssignVariable(b.CreateMemberCallVariable(obj, b.EmitConstInst(fields[i].name), true), member)
			}
			return obj
		}
	}
	if len(values) == 1 && (typ == nil || typ.GetTypeKind() != ssa.SliceTypeKind) {
		return values[0]
	}
	var sliceType ssa.Type = ssa.NewSliceType(ssa.CreateAnyType())
	if typ != nil {
		if object, ok := ssa.ToObjectType(typ); ok && object != nil && object.Kind == ssa.SliceTypeKind {
			sliceType = typ
		} else {
			sliceType = ssa.NewSliceType(typ)
		}
	}
	container := b.EmitEmptyContainer()
	if utils.IsNil(container) {
		return b.EmitUndefined("braced-init-list")
	}
	container.SetType(sliceType)
	for index, element := range values {
		key := b.EmitConstInst(int64(index))
		b.AssignVariable(b.CreateMemberCallVariable(container, key), element)
	}
	return container
}

func (b *singleFileBuilder) visitInitializerList(raw cppparser.IInitializerListContext, fields ...aggregateField) []ssa.Value {
	list, ok := raw.(*cppparser.InitializerListContext)
	if !ok || list == nil {
		return nil
	}
	values := make([]ssa.Value, 0, len(list.AllInitializerClause()))
	for i, rawClause := range list.AllInitializerClause() {
		var value ssa.Value
		if braced := rawClause.BracedInitList(); braced != nil && i < len(fields) {
			value = b.visitBracedInitList(braced, fields[i].typ)
		} else {
			value = b.evalNode(rawClause)
		}
		if value != nil {
			values = append(values, value)
		}
	}
	return values
}

// visitNamespaceDefinition opens a namespace scope. The namespace path prefixes
// every function and class declared inside so qualified lookups stay distinct.
func (b *singleFileBuilder) visitNamespaceDefinition(raw cppparser.INamespaceDefinitionContext) {
	definition, ok := raw.(*cppparser.NamespaceDefinitionContext)
	if !ok || definition == nil {
		return
	}
	// namespace a::b { } contributes one scope per name.
	var names []string
	for _, identifier := range definition.AllIdentifier() {
		if identifier != nil {
			names = append(names, identifier.GetText())
		}
	}
	if len(names) > 0 {
		b.namespace = append(b.namespace, names...)
	} else {
		b.unnamed++
		defer func() { b.unnamed-- }()
	}
	b.visitDeclarationSeq(definition.DeclarationSeq())
	if len(names) > 0 {
		b.namespace = b.namespace[:len(b.namespace)-len(names)]
	}
}

// visitLinkageSpecification builds the declarations of `extern "C" { ... }`.
func (b *singleFileBuilder) visitLinkageSpecification(raw cppparser.ILinkageSpecificationContext) {
	specification, ok := raw.(*cppparser.LinkageSpecificationContext)
	if !ok || specification == nil {
		return
	}
	b.visitDeclarationSeq(specification.DeclarationSeq())
	if declaration := specification.Declaration(); declaration != nil {
		b.visitDeclaration(declaration)
	}
}

func (b *singleFileBuilder) visitUsingDirective(raw cppparser.IUsingDirectiveContext) {
	directive, ok := raw.(*cppparser.UsingDirectiveContext)
	if !ok || directive == nil {
		return
	}
	name := ""
	if namespaceName := directive.NamespaceName(); namespaceName != nil {
		name = strings.TrimPrefix(namespaceName.GetText(), "::")
	}
	if name != "" {
		b.usingNamespaces = append(b.usingNamespaces, name)
	}
}

func (b *singleFileBuilder) visitUsingDeclaration(raw cppparser.IUsingDeclarationContext) {
	declaration, ok := raw.(*cppparser.UsingDeclarationContext)
	if !ok || declaration == nil {
		return
	}
	for _, rawItem := range declaration.AllUsingDeclarator() {
		item, ok := rawItem.(*cppparser.UsingDeclaratorContext)
		if !ok || item == nil {
			continue
		}
		unqualified := item.UnqualifiedId()
		if unqualified == nil {
			continue
		}
		name := unqualified.GetText()
		if name == "" {
			continue
		}
		full := name
		if nested := item.NestedNameSpecifier(); nested != nil {
			full = nested.GetText() + name
		}
		// Unlike a typedef or an alias declaration, a using-declaration can
		// also introduce a value (including a function).
		if b.usingDeclarations == nil {
			b.usingDeclarations = make(map[string]string)
		}
		b.usingDeclarations[name] = full
	}
}

func (b *singleFileBuilder) visitAliasDeclaration(raw cppparser.IAliasDeclarationContext) {
	declaration, ok := raw.(*cppparser.AliasDeclarationContext)
	if !ok || declaration == nil || declaration.Identifier() == nil {
		return
	}
	name := declaration.Identifier().GetText()
	if typeID := declaration.TheTypeId(); typeID != nil {
		b.typeAliases[name] = typeID.GetText()
	}
}

func (b *singleFileBuilder) visitNamespaceAlias(raw cppparser.INamespaceAliasDefinitionContext) {
	alias, ok := raw.(*cppparser.NamespaceAliasDefinitionContext)
	if !ok || alias == nil || alias.Identifier() == nil {
		return
	}
	if target := alias.QualifiedNamespaceSpecifier(); target != nil {
		b.typeAliases[alias.Identifier().GetText()] = strings.TrimPrefix(target.GetText(), "::")
	}
}

// visitTemplateDeclaration records the template parameters and then builds the
// declaration they parameterize. Template instantiation is not performed: the
// declared function or class is built once with placeholder parameter types.
// TODO(ssa-cpp): build one specialized function/class per template argument list.
func (b *singleFileBuilder) visitTemplateDeclaration(raw cppparser.ITemplateDeclarationContext) {
	declaration, ok := raw.(*cppparser.TemplateDeclarationContext)
	if !ok || declaration == nil {
		return
	}
	saved := b.templateTypes
	b.templateTypes = make(map[string]ssa.Type, len(saved)+2)
	for name, typ := range saved {
		b.templateTypes[name] = typ
	}
	if list, ok := declaration.TemplateParameterList().(*cppparser.TemplateParameterListContext); ok && list != nil {
		for _, rawParameter := range list.AllTemplateParameter() {
			parameter, ok := rawParameter.(*cppparser.TemplateParameterContext)
			if !ok || parameter == nil {
				continue
			}
			switch {
			case parameter.TypeParameter() != nil:
				if typeParameter, ok := parameter.TypeParameter().(*cppparser.TypeParameterContext); ok && typeParameter != nil && typeParameter.Identifier() != nil {
					b.templateTypes[typeParameter.Identifier().GetText()] = ssa.CreateAnyType()
				}
			case parameter.ParameterDeclaration() != nil:
				if declaration, ok := parameter.ParameterDeclaration().(*cppparser.ParameterDeclarationContext); ok && declaration != nil {
					resolved := b.parseParameterDeclaration(declaration)
					if resolved.name != "" {
						b.templateTypes[resolved.name] = resolved.typ
					}
				}
			}
		}
	}
	if inner := declaration.Declaration(); inner != nil {
		b.visitDeclaration(inner)
	}
	b.templateTypes = saved
}

// visitClassSpecifier builds a class, struct or union blueprint and its members,
// and relates base classes through the blueprint parent list.
func (b *singleFileBuilder) visitClassSpecifier(raw cppparser.IClassSpecifierContext) *ssa.Blueprint {
	specifier, ok := raw.(*cppparser.ClassSpecifierContext)
	if !ok || specifier == nil {
		return nil
	}
	head, ok := specifier.ClassHead().(*cppparser.ClassHeadContext)
	if !ok || head == nil {
		return nil
	}
	name := ""
	if headName, ok := head.ClassHeadName().(*cppparser.ClassHeadNameContext); ok && headName != nil {
		name = normalizeTypeName(headName.GetText())
	}
	if name == "" {
		name = fmt.Sprintf("anonymous_%d", specifier.GetStart().GetStart())
	}
	if b.class != nil && !strings.Contains(name, "::") {
		name = b.class.Name + "::" + name
	} else if !strings.Contains(name, "::") {
		name = b.qualifiedName(name)
	}
	blueprint := b.GetBluePrint(name)
	if blueprint == nil {
		blueprint = b.CreateBlueprint(name)
	}
	blueprint.SetKind(ssa.BlueprintClass)
	b.GetProgram().SetExportType(name, blueprint)

	if head.Union() == nil && head.BaseClause() == nil {
		if b.aggregateFields == nil {
			b.aggregateFields = make(map[*ssa.Blueprint][]aggregateField)
		}
		b.aggregateFields[blueprint] = nil
	}
	if baseClause, ok := head.BaseClause().(*cppparser.BaseClauseContext); ok && baseClause != nil {
		b.linkBaseClasses(blueprint, baseClause)
	}

	savedClass := b.class
	b.class = blueprint
	b.MarkedThisClassBlueprint = blueprint
	b.PushBlueprint(blueprint)
	if members, ok := specifier.MemberSpecification().(*cppparser.MemberSpecificationContext); ok && members != nil {
		for _, rawMember := range members.AllMemberDeclaration() {
			b.visitMemberDeclaration(rawMember, blueprint)
		}
	}
	b.PopBlueprint()
	b.MarkedThisClassBlueprint = nil
	b.class = savedClass
	return blueprint
}

func (b *singleFileBuilder) linkBaseClasses(blueprint *ssa.Blueprint, clause *cppparser.BaseClauseContext) {
	list, ok := clause.BaseSpecifierList().(*cppparser.BaseSpecifierListContext)
	if !ok || list == nil {
		return
	}
	for _, rawSpecifier := range list.AllBaseSpecifier() {
		specifier, ok := rawSpecifier.(*cppparser.BaseSpecifierContext)
		if !ok || specifier == nil || specifier.BaseTypeSpecifier() == nil {
			continue
		}
		parentName := normalizeTypeName(specifier.BaseTypeSpecifier().GetText())
		if parentName == "" {
			continue
		}
		parent := b.GetBluePrint(parentName)
		if parent == nil {
			parent = b.CreateBlueprint(parentName)
		}
		parent.SetKind(ssa.BlueprintClass)
		blueprint.AddParentBlueprintRelationOnly(parent)
	}
}

func (b *singleFileBuilder) visitMemberDeclaration(raw cppparser.IMemberDeclarationContext, blueprint *ssa.Blueprint) {
	member, ok := raw.(*cppparser.MemberDeclarationContext)
	if !ok || member == nil {
		return
	}
	switch {
	case member.FunctionDefinition() != nil:
		b.visitFunctionDefinition(member.FunctionDefinition(), blueprint)
	case member.ExplicitSpecialization() != nil:
		b.visitDeclaration(member.ExplicitSpecialization().Declaration())
	case member.TemplateDeclaration() != nil:
		b.visitTemplateDeclaration(member.TemplateDeclaration())
	case member.UsingDeclaration() != nil:
		b.visitUsingDeclaration(member.UsingDeclaration())
	case member.AliasDeclaration() != nil:
		b.visitAliasDeclaration(member.AliasDeclaration())
	}
	if member.MemberDeclaratorList() == nil {
		// A nested class or struct definition has no declarator; visiting the
		// specifier creates its blueprint (`class Outer { class Inner {}; };`).
		if specifiers := member.DeclSpecifierSeq(); specifiers != nil {
			b.typeSpecifierInfo(specifiers)
		}
		return
	}
	list, ok := member.MemberDeclaratorList().(*cppparser.MemberDeclaratorListContext)
	if !ok || list == nil {
		return
	}
	info := b.typeSpecifierInfo(member.DeclSpecifierSeq())
	for _, rawDeclarator := range list.AllMemberDeclarator() {
		declarator, ok := rawDeclarator.(*cppparser.MemberDeclaratorContext)
		if !ok || declarator == nil || declarator.Declarator() == nil {
			continue
		}
		if constant := declarator.ConstantExpression(); constant != nil {
			continue
		}
		resolved := b.parseDeclarator(declarator.Declarator(), info.typ)
		resolved.isStatic = info.isStatic
		resolved.isVirtual = info.isVirtual
		if resolved.name == "" {
			continue
		}
		if resolved.isFunction {
			b.declareFunction(resolved, blueprint, info)
			continue
		}
		value := b.declareValue(resolved, info)
		if initializer := declarator.BraceOrEqualInitializer(); initializer != nil {
			if assigned := b.visitBraceOrEqualInitializer(initializer, resolved.typ); assigned != nil {
				value = assigned
				value.SetType(resolved.typ)
			}
		}
		if info.isStatic {
			blueprint.RegisterStaticMember(resolved.name, value)
		} else {
			blueprint.RegisterNormalMember(resolved.name, value)
			if fields, ok := b.aggregateFields[blueprint]; ok {
				b.aggregateFields[blueprint] = append(fields, aggregateField{resolved.name, resolved.typ, resolved.isReference})
			}
		}
	}
}

// visitFunctionDefinition builds one function or member function body.
func (b *singleFileBuilder) visitFunctionDefinition(raw cppparser.IFunctionDefinitionContext, class *ssa.Blueprint) *ssa.Function {
	definition, ok := raw.(*cppparser.FunctionDefinitionContext)
	if !ok || definition == nil || definition.Declarator() == nil {
		return nil
	}
	defer b.SetRange(definition)()
	info := b.typeSpecifierInfo(definition.DeclSpecifierSeq())
	resolved := b.parseDeclarator(definition.Declarator(), info.typ)
	resolved.isStatic = info.isStatic
	resolved.isVirtual = info.isVirtual
	if target := b.classFromScope(resolved.scope); target != nil {
		class = target
	}
	return b.buildFunction(resolved, class, definition.FunctionBody())
}

func (b *singleFileBuilder) classFromScope(scope []string) *ssa.Blueprint {
	if len(scope) == 0 {
		return nil
	}
	name := normalizeTypeName(scope[len(scope)-1])
	if name == "" {
		return nil
	}
	return b.GetBluePrint(name)
}

// declareFunction registers a prototype without building a body, so calls to it
// still bind to a callable.
func (b *singleFileBuilder) declareFunction(resolved declaratorInfo, class *ssa.Blueprint, info declTypeInfo) *ssa.Function {
	fullName := b.functionFullName(resolved, class)
	if class == nil {
		return b.freeFunction(resolved, fullName, false)
	}
	// A prototype in a later translation unit must not replace the definition
	// that was already built under the same name; re-register the definition
	// instead of creating a body-less function.
	if existing := b.GetProgram().GetExportValue(fullName); !utils.IsNil(existing) {
		if fn, ok := ssa.ToFunction(existing); ok && fn != nil && len(fn.Params) == len(resolved.params) {
			b.registerFunction(fn, resolved.name, class, resolved.isStatic || info.isStatic, resolved.isVirtual)
			return fn
		}
	}
	fn := b.NewFunc(fullName)
	fn.SetMethodName(resolved.name)
	b.registerFunction(fn, resolved.name, class, resolved.isStatic || info.isStatic, resolved.isVirtual)
	b.GetProgram().SetExportValue(fullName, fn)
	return fn
}

// functionFullName prefers the declarator's own scope over the namespace stack,
// so an out-of-namespace definition `void ns::f()` keeps ns::f.
func (b *singleFileBuilder) functionFullName(resolved declaratorInfo, class *ssa.Blueprint) string {
	if class != nil {
		return class.Name + "::" + resolved.name
	}
	if len(resolved.scope) > 0 {
		return strings.Join(resolved.scope, "::") + "::" + resolved.name
	}
	return b.qualifiedName(resolved.name)
}

func (b *singleFileBuilder) registerFunction(fn *ssa.Function, name string, class *ssa.Blueprint, isStatic, isVirtual bool) {
	if class == nil {
		return
	}
	switch {
	case name == class.Name:
		class.RegisterMagicMethod(ssa.Constructor, fn)
	case strings.HasPrefix(name, "~"):
		class.RegisterMagicMethod(ssa.Destructor, fn)
	case isStatic:
		class.RegisterStaticMethod(name, fn)
	default:
		if inherited, ok := ssa.ToFunction(class.GetNormalMethod(name)); ok && b.virtualMethods[inherited] {
			isVirtual = true
		}
		if isVirtual {
			delete(b.aggregateFields, class)
			if b.virtualMethods == nil {
				b.virtualMethods = make(map[*ssa.Function]bool)
			}
			b.virtualMethods[fn] = true
		}
		class.RegisterNormalMethod(name, fn)
	}
}

// buildFunction builds the body of a function or method and binds its name.
func (b *singleFileBuilder) buildFunction(resolved declaratorInfo, class *ssa.Blueprint, body cppparser.IFunctionBodyContext) *ssa.Function {
	fullName := b.functionFullName(resolved, class)
	var fn *ssa.Function
	if class == nil {
		fn = b.freeFunction(resolved, fullName, true)
	} else {
		fn = b.NewFunc(fullName)
		fn.SetMethodName(resolved.name)
		b.registerFunction(fn, resolved.name, class, resolved.isStatic, resolved.isVirtual)
		b.GetProgram().SetExportValue(fullName, fn)
	}
	if class == nil {
		b.AssignVariable(b.CreateVariable(fullName), fn)
		if resolved.name != fullName {
			b.AssignVariable(b.CreateVariable(resolved.name), fn)
		}
	}

	previous := b.FunctionBuilder
	b.FunctionBuilder = b.PushFunction(fn)
	savedClass := b.class
	b.class = class
	if class != nil && !resolved.isStatic {
		b.MarkedThisClassBlueprint = class
		this := b.NewParam("this")
		this.SetType(class)
	}
	b.bindParameters(resolved.params)
	if resolved.isReference {
		if b.recordReferences == nil {
			b.recordReferences = make(map[*ssa.Function]bool)
		}
		b.recordReferences[fn] = true
	}
	b.visitFunctionBody(body, class)
	b.Finish()
	b.FunctionBuilder = b.PopFunction()
	b.FunctionBuilder = previous
	b.class = savedClass
	b.MarkedThisClassBlueprint = nil
	return fn
}

func (b *singleFileBuilder) bindParameters(params []paramInfo) {
	for _, param := range params {
		b.bindParameter(param)
	}
	if len(params) > 0 && params[len(params)-1].isPack {
		b.HandlerEllipsis()
	}
}

func (b *singleFileBuilder) bindParameter(parameter paramInfo) {
	defer b.SetRange(parameter.source)()
	param := b.NewParam(parameter.name)
	if parameter.isReference && parameter.name != "" {
		b.ReferenceParameter(parameter.name, param.FormalParameterIndex, ssa.PointerSideEffect)
	}
	if parameter.typ != nil {
		param.SetType(parameter.typ)
	}
}

func (b *singleFileBuilder) visitFunctionBody(raw cppparser.IFunctionBodyContext, class *ssa.Blueprint) {
	body, ok := raw.(*cppparser.FunctionBodyContext)
	if !ok || body == nil {
		b.EmitReturn(nil)
		return
	}
	if initializer := body.ConstructorInitializer(); initializer != nil {
		b.visitConstructorInitializer(initializer, class)
	}
	if block := body.CompoundStatement(); block != nil {
		b.visitCompoundStatement(block)
		return
	}
	if tryBlock := body.FunctionTryBlock(); tryBlock != nil {
		if functionTry, ok := tryBlock.(*cppparser.FunctionTryBlockContext); ok && functionTry != nil {
			if block := functionTry.CompoundStatement(); block != nil {
				b.visitCompoundStatement(block)
			}
			return
		}
	}
	// `= default` and `= delete` have no body.
	b.EmitReturn(nil)
}

// visitConstructorInitializer lowers `: member(value), Base(arg)` into member
// writes. A base-class initializer is kept as a constructor call.
func (b *singleFileBuilder) visitConstructorInitializer(raw cppparser.IConstructorInitializerContext, class *ssa.Blueprint) {
	initializer, ok := raw.(*cppparser.ConstructorInitializerContext)
	if !ok || initializer == nil {
		return
	}
	list, ok := initializer.MemInitializerList().(*cppparser.MemInitializerListContext)
	if !ok || list == nil {
		return
	}
	thisValue := b.ReadValue("this")
	for _, rawItem := range list.AllMemInitializer() {
		item, ok := rawItem.(*cppparser.MemInitializerContext)
		if !ok || item == nil || item.MemInitializerId() == nil {
			continue
		}
		name := normalizeTypeName(item.MemInitializerId().GetText())
		values := b.visitMemInitializerArguments(item)
		if len(values) == 0 {
			continue
		}
		if class != nil && name == class.Name {
			continue
		}
		if thisValue != nil {
			variable := b.CreateMemberCallVariable(thisValue, b.EmitConstInst(name), true)
			b.AssignVariable(variable, values[0])
			continue
		}
		b.AssignVariable(b.CreateVariable(name), values[0])
	}
}

func (b *singleFileBuilder) visitMemInitializerArguments(item *cppparser.MemInitializerContext) []ssa.Value {
	if list := item.ExpressionList(); list != nil {
		return b.visitExpressionList(list)
	}
	if braced := item.BracedInitList(); braced != nil {
		if value := b.visitBracedInitList(braced, nil); value != nil {
			return []ssa.Value{value}
		}
	}
	return nil
}

// parseDeclarator reads a C++ declarator: pointer and reference depth, array
// extents, a function parameter list, and the declared name with its scope.
func (b *singleFileBuilder) parseDeclarator(raw cppparser.IDeclaratorContext, base ssa.Type) declaratorInfo {
	info := declaratorInfo{typ: base}
	declarator, ok := raw.(*cppparser.DeclaratorContext)
	if !ok || declarator == nil {
		return info
	}
	if pointer, ok := declarator.PointerDeclarator().(*cppparser.PointerDeclaratorContext); ok && pointer != nil {
		return b.parsePointerDeclarator(pointer, info)
	}
	if noPointer := declarator.NoPointerDeclarator(); noPointer != nil {
		info = b.parseNoPointerDeclarator(noPointer, info)
	}
	if qualifiers := declarator.ParametersAndQualifiers(); qualifiers != nil {
		info.isFunction = true
		info.params, info.variadic = b.parseParametersAndQualifiers(qualifiers)
	}
	if trailing := declarator.TrailingReturnType(); trailing != nil {
		if returnType, ok := trailing.(*cppparser.TrailingReturnTypeContext); ok && returnType != nil {
			info.typ = b.typeFromText(returnType.TrailingTypeSpecifierSeq().GetText())
		}
	}
	return info
}

func (b *singleFileBuilder) parsePointerDeclarator(pointer *cppparser.PointerDeclaratorContext, info declaratorInfo) declaratorInfo {
	ops := pointer.AllPointerOperator()
	for _, op := range ops {
		if op.GetText() == "&" || op.GetText() == "&&" {
			info.isReference = true
		}
	}
	depth := countPointerOperators(ops)
	if noPointer, ok := pointer.NoPointerDeclarator().(*cppparser.NoPointerDeclaratorContext); ok && noPointer != nil {
		info = b.parseNoPointerDeclarator(noPointer, info)
	}
	info.typ = wrapPointerType(info.typ, depth)
	return info
}

func (b *singleFileBuilder) parseNoPointerDeclarator(raw cppparser.INoPointerDeclaratorContext, info declaratorInfo) declaratorInfo {
	declarator, ok := raw.(*cppparser.NoPointerDeclaratorContext)
	if !ok || declarator == nil {
		return info
	}
	switch {
	case declarator.NoPointerDeclarator() != nil:
		info = b.parseNoPointerDeclarator(declarator.NoPointerDeclarator(), info)
	case declarator.DeclaratorId() != nil:
		id := declarator.DeclaratorId()
		info.isPack = id.Ellipsis() != nil
		if id.IdExpression() == nil {
			return info
		}
		name, scope := splitQualifiedName(id.IdExpression().GetText())
		info.name = normalizeOperatorName(name)
		info.scope = scope
	case declarator.PointerDeclarator() != nil:
		if pointer, ok := declarator.PointerDeclarator().(*cppparser.PointerDeclaratorContext); ok && pointer != nil {
			info = b.parsePointerDeclarator(pointer, info)
		}
	}
	if declarator.ParametersAndQualifiers() != nil {
		info.isFunction = true
		info.params, info.variadic = b.parseParametersAndQualifiers(declarator.ParametersAndQualifiers())
	}
	if declarator.LeftBracket() != nil {
		array := ssa.NewSliceType(info.typ)
		if size := declarator.ConstantExpression(); size != nil {
			if n, err := cliteral.ParseInt(size.GetText()); err == nil && n > 0 && int64(int(n)) == n {
				array.Len = int(n)
			}
		}
		info.typ = array
	}
	return info
}

func (b *singleFileBuilder) parseParametersAndQualifiers(raw cppparser.IParametersAndQualifiersContext) ([]paramInfo, bool) {
	qualifiers, ok := raw.(*cppparser.ParametersAndQualifiersContext)
	if !ok || qualifiers == nil {
		return nil, false
	}
	clause, ok := qualifiers.ParameterDeclarationClause().(*cppparser.ParameterDeclarationClauseContext)
	if !ok || clause == nil {
		return nil, false
	}
	return b.parseParameterClause(clause)
}

func (b *singleFileBuilder) parseParameterClause(clause *cppparser.ParameterDeclarationClauseContext) ([]paramInfo, bool) {
	list, ok := clause.ParameterDeclarationList().(*cppparser.ParameterDeclarationListContext)
	if !ok || list == nil {
		return nil, clause.Ellipsis() != nil
	}
	params := make([]paramInfo, 0, len(list.AllParameterDeclaration()))
	for _, rawDeclaration := range list.AllParameterDeclaration() {
		declaration, ok := rawDeclaration.(*cppparser.ParameterDeclarationContext)
		if !ok || declaration == nil {
			continue
		}
		params = append(params, b.parseParameterDeclaration(declaration))
	}
	// A single unnamed void parameter denotes an empty parameter list.
	if len(params) == 1 && params[0].source.GetText() == "void" && clause.Ellipsis() == nil {
		return nil, false
	}
	// A named trailing pack has a formal. A C-style ellipsis has none.
	return params, clause.Ellipsis() != nil || (len(params) > 0 && params[len(params)-1].isPack)
}

func (b *singleFileBuilder) parseParameterDeclaration(raw *cppparser.ParameterDeclarationContext) paramInfo {
	info := b.typeSpecifierInfo(raw.DeclSpecifierSeq())
	param := paramInfo{typ: info.typ, source: raw}
	if declarator := raw.Declarator(); declarator != nil {
		resolved := b.parseDeclarator(declarator, info.typ)
		param.name = resolved.name
		param.isReference = resolved.isReference
		param.isPack = resolved.isPack
		param.typ = resolved.typ
	} else if abstract := raw.AbstractDeclarator(); abstract != nil {
		param.typ = b.applyAbstractDeclarator(abstract, info.typ)
	}
	return param
}

// applyAbstractDeclarator applies pointer/array/reference markers of an unnamed
// parameter, such as `const std::string&`.
func (b *singleFileBuilder) applyAbstractDeclarator(raw cppparser.IAbstractDeclaratorContext, base ssa.Type) ssa.Type {
	abstract, ok := raw.(*cppparser.AbstractDeclaratorContext)
	if !ok || abstract == nil {
		return base
	}
	if pointer := abstract.PointerAbstractDeclarator(); pointer != nil {
		if concrete, ok := pointer.(*cppparser.PointerAbstractDeclaratorContext); ok && concrete != nil {
			return wrapPointerType(base, countPointerOperators(concrete.AllPointerOperator()))
		}
	}
	if abstract.ParametersAndQualifiers() != nil {
		return ssa.NewFunctionType("function", nil, base, false)
	}
	return base
}

func countPointerOperators(operators []cppparser.IPointerOperatorContext) int {
	count := 0
	for _, operator := range operators {
		if operator == nil {
			continue
		}
		if strings.Contains(operator.GetText(), "*") || strings.Contains(operator.GetText(), "&") {
			count++
		}
	}
	return count
}

func wrapPointerType(base ssa.Type, depth int) ssa.Type {
	if depth <= 0 {
		return base
	}
	if base == nil {
		base = ssa.CreateAnyType()
	}
	pointer := ssa.NewPointerType()
	pointer.FieldType = base
	current := ssa.Type(pointer)
	for i := 1; i < depth; i++ {
		next := ssa.NewPointerType()
		next.FieldType = current
		current = next
	}
	return current
}

// splitQualifiedName splits `Foo::bar` into ("bar", ["Foo"]).
func splitQualifiedName(text string) (string, []string) {
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "::")
	if text == "" {
		return "", nil
	}
	parts := strings.Split(text, "::")
	name := parts[len(parts)-1]
	scope := parts[:len(parts)-1]
	return name, scope
}

// normalizeOperatorName makes overloaded operator names stable.
func normalizeOperatorName(text string) string {
	text = strings.ReplaceAll(text, " ", "")
	if strings.HasPrefix(text, "operator") {
		return text
	}
	return text
}

// functionAccepts reports whether fn can take argCount arguments.
// This is also the fallback for conversions and unresolved overloads.
func functionAccepts(fn *ssa.Function, argCount int) bool {
	if fn == nil {
		return false
	}
	if !fn.IsFinished() && len(fn.Params) == 0 {
		return fn.ParamLength == argCount
	}
	return len(fn.Params) == argCount
}

// resolveCallableValue resolves a function name and prefers the overload whose
// parameter count matches the call site. The export table holds one entry per
// name, so overloads must be looked up in the function table.
func (b *singleFileBuilder) resolveCallableValue(name string, argCount int) ssa.Value {
	value := b.resolveIdentifierValue(name)
	if _, known := ssa.ToFunction(value); known || utils.IsNil(value) {
		for _, choice := range b.visible[name] {
			if len(choice.params) == argCount {
				return choice.fn
			}
		}
	}
	if fn, ok := ssa.ToFunction(value); ok && fn != nil && functionAccepts(fn, argCount) {
		return fn
	}
	var match *ssa.Function
	b.GetProgram().Funcs.ForEach(func(key string, candidate *ssa.Function) bool {
		if candidate == nil || (key != name && candidate.GetName() != name) {
			return true
		}
		if functionAccepts(candidate, argCount) {
			match = candidate
			return false
		}
		return true
	})
	if match != nil {
		return match
	}
	if utils.IsNil(value) {
		// A using-declaration may import a function from a skipped header.
		if full := b.usingDeclarations[name]; strings.Contains(full, "::") {
			name = full
		}
		if strings.Contains(name, "::") {
			return b.readIdentifier(name)
		}
	}
	return b.callTarget(value)
}

// parenthesizedDeclaratorInner returns the declarator inside a declarator that
// is exactly `( ... )`, for call-shaped declarations such as `println(*p);`.
func parenthesizedDeclaratorInner(raw cppparser.IDeclaratorContext) antlr.Tree {
	declarator, ok := raw.(*cppparser.DeclaratorContext)
	if !ok || declarator == nil {
		return nil
	}
	pointer, ok := declarator.PointerDeclarator().(*cppparser.PointerDeclaratorContext)
	if !ok || pointer == nil || len(pointer.AllPointerOperator()) != 0 {
		return nil
	}
	noPointer, ok := pointer.NoPointerDeclarator().(*cppparser.NoPointerDeclaratorContext)
	if !ok || noPointer == nil || noPointer.LeftParen() == nil {
		return nil
	}
	if inner := noPointer.PointerDeclarator(); inner != nil {
		return inner
	}
	if inner := noPointer.NoPointerDeclarator(); inner != nil {
		return inner
	}
	return nil
}

// evalDeclaratorExpression evaluates a declarator node as an expression. It is
// used only for parenthesized declarators in call-shaped declarations, where
// the grammar has no expression context to evaluate.
func (b *singleFileBuilder) evalDeclaratorExpression(raw antlr.Tree) ssa.Value {
	switch node := raw.(type) {
	case *cppparser.PointerDeclaratorContext:
		if node == nil {
			return nil
		}
		value := b.evalDeclaratorExpression(node.NoPointerDeclarator())
		for _, operator := range node.AllPointerOperator() {
			switch operator.GetText() {
			case "*":
				if value != nil {
					if origin := b.GetOriginValue(value); origin != nil && !utils.IsNil(origin) {
						value = origin
					}
				}
			case "&":
				if id := node.NoPointerDeclarator(); id != nil && id.DeclaratorId() != nil {
					if v := ssa.ReadVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, id.GetText()); v != nil {
						value = b.EmitConstPointer(v)
					}
				}
			}
		}
		return value
	case *cppparser.NoPointerDeclaratorContext:
		if node == nil {
			return nil
		}
		if params := node.ParametersAndQualifiers(); params != nil && node.NoPointerDeclarator() != nil {
			defer b.SetRange(node)()
			return b.callFromDeclarator(node.NoPointerDeclarator().GetText(), params)
		}
		var value ssa.Value
		switch {
		case node.PointerDeclarator() != nil:
			value = b.evalDeclaratorExpression(node.PointerDeclarator())
		case node.NoPointerDeclarator() != nil:
			value = b.evalDeclaratorExpression(node.NoPointerDeclarator())
		case node.DeclaratorId() != nil:
			name, _ := splitQualifiedName(node.DeclaratorId().GetText())
			value = b.readIdentifier(name)
		}
		if node.LeftBracket() != nil && node.ConstantExpression() != nil {
			value = b.ReadMemberCallValue(value, b.evalNode(node.ConstantExpression()))
		}
		return value
	}
	return nil
}

// In a call-shaped declaration the parser encodes f(g(x)) as a function
// declarator for g with a parameter "type" x. Recover the call tree only
// after the enclosing statement has been resolved to a call.
func (b *singleFileBuilder) callFromDeclarator(name string, params cppparser.IParametersAndQualifiersContext) ssa.Value {
	if !isCppName(name) || b.isKnownTypeSpelling(name) {
		return nil
	}
	var args []ssa.Value
	if clause := params.ParameterDeclarationClause(); clause != nil && clause.ParameterDeclarationList() != nil {
		for _, param := range clause.ParameterDeclarationList().AllParameterDeclaration() {
			if param.DeclSpecifierSeq() == nil {
				return nil
			}
			id := param.DeclSpecifierSeq().GetText()
			if !isCppName(id) {
				return nil
			}
			var arg ssa.Value
			if decl := param.Declarator(); decl != nil {
				inner := parenthesizedDeclaratorInner(decl)
				if inner == nil || utils.IsNil(b.resolveIdentifierValue(id)) {
					return nil
				}
				value := b.evalDeclaratorExpression(inner)
				if utils.IsNil(value) {
					return nil
				}
				restore := b.SetRange(param)
				arg = b.EmitCall(b.NewCall(b.resolveCallWithArguments(id, []ssa.Value{value}), []ssa.Value{value}))
				restore()
			} else if abstract := param.AbstractDeclarator(); abstract != nil {
				// Within a resolved call the declaration grammar can parse
				// a[i] as an unnamed array of type a. Require an existing
				// value before interpreting its extent as an index expression.
				if index := abstract.ConstantExpression(); index != nil && abstract.LeftBracket() != nil && len(abstract.AllPointerOperator()) == 0 {
					base := b.peekIdentifier(id)
					if utils.IsNil(base) || b.isKnownTypeSpelling(id) {
						return nil
					}
					restore := b.SetRange(param)
					key := b.evalNode(index)
					if !utils.IsNil(key) {
						arg = b.ReadMemberCallValue(base, key)
					}
					restore()
				} else {
					ptr := abstract.PointerAbstractDeclarator()
					if ptr == nil || ptr.NoPointerAbstractDeclarator() == nil {
						return nil
					}
					inner := ptr.NoPointerAbstractDeclarator().ParametersAndQualifiers(0)
					if inner == nil {
						return nil
					}
					restore := b.SetRange(param)
					arg = b.callFromDeclarator(id, inner)
					restore()
				}
			} else {
				arg = b.readIdentifier(id)
			}
			if utils.IsNil(arg) {
				return nil
			}
			args = append(args, arg)
		}
	}
	callee := b.resolveCallWithArguments(name, args)
	if utils.IsNil(callee) {
		callee = b.readIdentifier(name)
	}
	return b.EmitCall(b.NewCall(callee, args))
}
