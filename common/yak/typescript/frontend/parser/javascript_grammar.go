package parser

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/typescript/frontend/ast"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/diagnostics"
)

// The shared TypeScript parser defers several JavaScript early errors
// to a binder. Check them only after a successful JS/JSX parse, without
// resolving types or loading imported files.
func checkJavaScriptSyntax(file *ast.SourceFile, module bool) *ast.Diagnostic {
	c := jsSyntax{file: file, module: module || ast.IsExternalModule(file) || strings.HasSuffix(file.FileName(), ".mjs")}
	c.strict = c.module || c.strictDirective(file.Statements) != nil
	file.ForEachChild(c.visit)
	return c.err
}

type jsSyntax struct {
	file           *ast.SourceFile
	strict, module bool
	path           []*ast.Node
	classes        []jsClass
	err            *ast.Diagnostic
}
type jsClass struct {
	depth   int
	private map[string]*ast.Node
}

func (c *jsSyntax) reject(n *ast.Node, text string) bool {
	if c.err == nil {
		c.err = ast.NewDiagnostic(c.file, n.Loc, diagnostics.JavaScriptSyntaxError, text)
	}
	return true
}
func (c *jsSyntax) strictDirective(stmts *ast.NodeList) *ast.Node {
	if stmts == nil {
		return nil
	}
	for _, stmt := range stmts.Nodes {
		if !ast.IsPrologueDirective(stmt) {
			break
		}
		expr := stmt.AsExpressionStatement().Expression
		if expr.Text() != "use strict" {
			continue
		}
		// Escapes do not enable strict mode, even when the value is identical.
		end := expr.End()
		if end >= 12 && end <= len(c.file.Text()) {
			raw := c.file.Text()[end-12 : end]
			if raw == "\"use strict\"" || raw == "'use strict'" {
				return expr
			}
		}
	}
	return nil
}
func (c *jsSyntax) visit(n *ast.Node) bool {
	if n == nil {
		return false
	}
	parent := c.file.AsNode()
	if len(c.path) != 0 {
		parent = c.path[len(c.path)-1]
	}
	c.path = append(c.path, n)
	fail := c.check(n, parent)
	c.path = c.path[:len(c.path)-1]
	return fail
}
func (c *jsSyntax) check(n, parent *ast.Node) bool {
	switch n.Kind {
	case ast.KindClassDeclaration, ast.KindFunctionDeclaration, ast.KindVariableStatement:
		if c.declaration(n, parent) {
			return true
		}
	}
	if ast.IsFunctionLikeDeclaration(n) {
		return c.function(n)
	}
	switch n.Kind {
	case ast.KindClassDeclaration, ast.KindClassExpression:
		return c.class(n)
	case ast.KindIdentifier:
		if c.identifier(n, parent) {
			return true
		}
	case ast.KindThrowStatement:
		if ast.NodeIsMissing(n.AsThrowStatement().Expression) {
			return c.reject(n, "line terminator after throw")
		}
	case ast.KindReturnStatement:
		for i := len(c.path) - 2; i >= 0; i-- {
			p := c.path[i]
			if ast.IsClassStaticBlockDeclaration(p) || ast.IsSourceFile(p) && c.module {
				return c.reject(n, "return outside function")
			}
			if ast.IsFunctionLikeDeclaration(p) {
				break
			}
		}
	case ast.KindBreakStatement, ast.KindContinueStatement:
		if c.jump(n) {
			return true
		}
	case ast.KindSuperKeyword:
		if c.receiver(n, parent) {
			return true
		}
	case ast.KindVariableDeclarationList:
		decls := n.AsVariableDeclarationList().Declarations.Nodes
		var names map[string]bool
		for _, d := range decls {
			if n.Flags&ast.NodeFlagsBlockScoped != 0 {
				if len(decls) == 1 && ast.IsIdentifier(d.Name()) {
					if d.Name().Text() == "let" {
						return c.reject(d, "invalid lexical binding let")
					}
				} else {
					if names == nil {
						names = make(map[string]bool)
					}
					if c.duplicate(d.Name(), names) {
						return true
					}
					if names["let"] {
						return c.reject(d, "invalid lexical binding let")
					}
				}
			}
			if !ast.IsForInStatement(parent) && !ast.IsForOfStatement(parent) {
				if d.Initializer() == nil && (n.Flags&ast.NodeFlagsConstant != 0 || ast.IsBindingPattern(d.Name())) {
					return c.reject(d, "missing initializer")
				}
			}
		}
	case ast.KindTaggedTemplateExpression:
		t := n.AsTaggedTemplateExpression()
		if t.QuestionDotToken != nil || ast.IsOptionalChain(t.Tag) {
			return c.reject(t.Tag, "tagged template in optional chain")
		}
	case ast.KindPrefixUnaryExpression:
		u := n.AsPrefixUnaryExpression()
		if (u.Operator == ast.KindPlusPlusToken || u.Operator == ast.KindMinusMinusToken) && c.assignment(u.Operand, false) {
			return true
		}
	case ast.KindPostfixUnaryExpression:
		if c.assignment(n.AsPostfixUnaryExpression().Operand, false) {
			return true
		}
	case ast.KindAwaitExpression, ast.KindYieldExpression:
		for i := len(c.path) - 2; i >= 0; i-- {
			p := c.path[i]
			if ast.IsParameter(p) {
				return c.reject(n, "await or yield expression in a parameter")
			}
			if ast.IsFunctionLikeOrClassStaticBlockDeclaration(p) && p.Name() != c.path[i+1] {
				if n.Kind == ast.KindYieldExpression && n.Flags&ast.NodeFlagsYieldContext == 0 {
					return c.reject(n, "yield outside generator")
				}
				if ast.IsAwaitExpression(n) && n.Flags&ast.NodeFlagsAwaitContext == 0 {
					return c.reject(n, "await outside async function")
				}
				break
			}
			if ast.IsSourceFile(p) {
				if n.Kind == ast.KindYieldExpression {
					return c.reject(n, "yield outside generator")
				}
				if strings.HasSuffix(c.file.FileName(), ".cjs") {
					return c.reject(n, "top-level await in CommonJS script")
				}
			}
		}
	case ast.KindStringLiteral:
		if c.strict && n.AsStringLiteral().TokenFlags&ast.TokenFlagsContainsInvalidEscape != 0 {
			return c.reject(n, "legacy string escape in strict mode")
		}
	case ast.KindWithStatement:
		if c.strict {
			return c.reject(n, "with statement in strict mode")
		}
	case ast.KindMetaProperty:
		x := n.AsMetaProperty()
		if x.KeywordToken == ast.KindNewKeyword && c.receiver(n, parent) {
			return true
		}
		switch x.KeywordToken {
		case ast.KindNewKeyword:
			if n.Name().Text() != "target" {
				return c.reject(n, "invalid new meta-property")
			}
		case ast.KindImportKeyword:
			if !ast.IsImportMeta(n) && !(jsImportPhase(n) && ast.IsCallExpression(parent) && parent.AsCallExpression().Expression == n) {
				return c.reject(n, "invalid import meta-property")
			}
		}
	case ast.KindImportDeclaration, ast.KindExportDeclaration, ast.KindExportAssignment:
		if !ast.IsSourceFile(parent) {
			return c.reject(n, "module declaration must be at top level")
		}
	case ast.KindCallExpression:
		x := n.AsCallExpression()
		if x.Expression.Kind == ast.KindImportKeyword || jsImportPhase(x.Expression) {
			if len(x.Arguments.Nodes) < 1 || len(x.Arguments.Nodes) > 2 {
				return c.reject(n, "import() requires a specifier and optional options")
			}
			for _, a := range x.Arguments.Nodes {
				if ast.IsSpreadElement(a) {
					return c.reject(a, "import() does not allow spread arguments")
				}
			}
		}
	case ast.KindArrayBindingPattern, ast.KindObjectBindingPattern:
		if c.binding(n) {
			return true
		}
	case ast.KindBinaryExpression:
		x := n.AsBinaryExpression()
		if ast.IsLogicalOrCoalescingBinaryExpression(n) {
			for _, operand := range []*ast.Node{x.Left, x.Right} {
				if ast.IsLogicalOrCoalescingBinaryExpression(operand) && ast.IsNullishCoalesce(n) != ast.IsNullishCoalesce(operand) {
					return c.reject(operand, "mixing ?? with && or || requires parentheses")
				}
			}
		}
		if ast.IsLogicalOrCoalescingAssignmentExpression(n) && ast.IsCallExpression(ast.SkipParentheses(x.Left)) {
			return c.reject(x.Left, "invalid logical assignment target")
		}
		if ast.IsAssignmentOperator(x.OperatorToken.Kind) && c.assignment(x.Left, x.OperatorToken.Kind == ast.KindEqualsToken) {
			return true
		}
	case ast.KindForOfStatement, ast.KindForInStatement:
		init := n.AsForInOrOfStatement().Initializer
		if ast.IsVariableDeclarationList(init) {
			decls := init.AsVariableDeclarationList().Declarations
			if len(decls.Nodes) != 1 {
				return c.reject(init, "loop needs one binding")
			}
			if (n.Kind == ast.KindForOfStatement || c.strict || init.Flags&ast.NodeFlagsBlockScoped != 0) && decls.Nodes[0].Initializer() != nil {
				return c.reject(init, "loop binding cannot have an initializer")
			}
		} else if c.assignment(init, true) {
			return true
		}
	case ast.KindDeleteExpression:
		target := ast.SkipParentheses(n.AsDeleteExpression().Expression)
		if ast.IsPropertyAccessExpression(target) && ast.IsPrivateIdentifier(target.Name()) {
			return c.reject(target, "cannot delete a private member")
		}
		if c.strict && ast.IsIdentifier(target) {
			return c.reject(target, "cannot delete a binding in strict mode")
		}
	case ast.KindPrivateIdentifier:
		if ast.IsPropertyAccessExpression(parent) && parent.AsPropertyAccessExpression().Expression.Kind == ast.KindSuperKeyword {
			return c.reject(n, "private access on super")
		}
		if !ast.IsPropertyAccessExpression(parent) && !ast.IsPrivateIdentifierClassElementDeclaration(parent) && !(ast.IsBinaryExpression(parent) && parent.AsBinaryExpression().OperatorToken.Kind == ast.KindInKeyword && parent.AsBinaryExpression().Left == n) {
			return c.reject(n, "unexpected private name")
		}
		if !c.privateDeclared(n.Text()) {
			return c.reject(n, "private name is not declared in an enclosing class")
		}
	}
	return n.ForEachChild(c.visit)
}
func (c *jsSyntax) class(n *ast.Node) bool {
	cls := jsClass{depth: len(c.path)}
	// Collect declarations first. A method may access private names
	// declared later, including those in enclosing classes.
	for _, m := range n.Members() {
		name := m.Name()
		if name == nil {
			continue
		}
		if (ast.IsIdentifier(name) || ast.IsStringLiteral(name)) && name.Text() == "prototype" && ast.HasStaticModifier(m) {
			return c.reject(m, "static member named prototype")
		}
		if !ast.IsPrivateIdentifier(name) {
			continue
		}
		key := name.Text()
		if key == "#constructor" {
			return c.reject(name, "private member named #constructor")
		}
		if cls.private == nil {
			cls.private = make(map[string]*ast.Node)
		}
		if prev, ok := cls.private[key]; ok {
			if !jsAccessorPair(prev, m) {
				return c.reject(name, "duplicate private name")
			}
			cls.private[key] = nil // an accessor pair consumes both declarations
		} else {
			cls.private[key] = m
		}
	}
	was := c.strict
	c.strict = true
	c.classes = append(c.classes, cls)
	bad := n.ForEachChild(c.visit)
	c.classes = c.classes[:len(c.classes)-1]
	c.strict = was
	return bad
}
func (c *jsSyntax) privateDeclared(name string) bool {
	for i := len(c.classes) - 1; i >= 0; i-- {
		cls := c.classes[i]
		// The private environment begins at the class body, after extends.
		if _, ok := cls.private[name]; ok && !ast.IsHeritageClause(c.path[cls.depth]) {
			return true
		}
	}
	return false
}
func (c *jsSyntax) binding(n *ast.Node) bool {
	list := n.AsBindingPattern().Elements
	for i, slot := range list.Nodes {
		if !ast.IsBindingElement(slot) {
			continue
		}
		b := slot.AsBindingElement()
		if b.DotDotDotToken == nil {
			continue
		}
		if i != len(list.Nodes)-1 || list.HasTrailingComma() {
			return c.reject(slot, "rest binding must be last and cannot have a trailing comma")
		}
		if b.Initializer != nil {
			return c.reject(slot, "rest binding cannot have an initializer")
		}
		if ast.IsObjectBindingPattern(n) && !ast.IsIdentifier(slot.Name()) {
			return c.reject(slot, "object rest binding requires an identifier")
		}
	}
	return false
}
func (c *jsSyntax) function(n *ast.Node) bool {
	var directive *ast.Node
	if body := n.Body(); body != nil && ast.IsBlock(body) {
		directive = c.strictDirective(body.AsBlock().Statements)
	}
	was := c.strict
	c.strict = c.strict || directive != nil
	params := n.ParameterList()
	if n.Kind == ast.KindGetAccessor && len(params.Nodes) > 0 {
		return c.reject(n, "getter cannot take parameters")
	}
	if n.Kind == ast.KindSetAccessor && (len(params.Nodes) != 1 || !ast.IsParameter(params.Nodes[0]) || params.Nodes[0].AsParameterDeclaration().DotDotDotToken != nil) {
		return c.reject(n, "setter requires exactly one non-rest parameter")
	}
	simple := true
	for i, p := range params.Nodes {
		if !ast.IsParameter(p) {
			continue
		}
		d := p.AsParameterDeclaration()
		if d.DotDotDotToken != nil {
			if i != len(params.Nodes)-1 || params.HasTrailingComma() {
				return c.reject(p, "rest parameter must be last and cannot have a trailing comma")
			}
			if d.Initializer != nil {
				return c.reject(p, "rest parameter cannot have an initializer")
			}
		}
		if d.DotDotDotToken != nil || d.Initializer != nil || ast.IsBindingPattern(p.Name()) {
			simple = false
		}
	}
	if directive != nil && !simple {
		return c.reject(directive, "strict directive requires simple parameters")
	}
	if len(params.Nodes) > 0 && (!simple || c.strict || n.Kind != ast.KindFunctionDeclaration && n.Kind != ast.KindFunctionExpression) {
		names := map[string]bool{}
		for _, p := range params.Nodes {
			if ast.IsParameter(p) && c.duplicate(p.Name(), names) {
				return true
			}
		}
	}
	bad := n.ForEachChild(c.visit)
	c.strict = was
	return bad
}
func (c *jsSyntax) duplicate(n *ast.Node, names map[string]bool) bool {
	if n == nil {
		return false
	}
	if ast.IsIdentifier(n) {
		key := n.Text()
		if names[key] {
			return c.reject(n, "duplicate binding")
		}
		names[key] = true
	} else if ast.IsBindingPattern(n) {
		for _, slot := range n.AsBindingPattern().Elements.Nodes {
			if ast.IsBindingElement(slot) && c.duplicate(slot.Name(), names) {
				return true
			}
		}
	}
	return false
}
func (c *jsSyntax) assignment(n *ast.Node, patterns bool) bool {
	if n == nil {
		return false
	}
	switch n.Kind {
	case ast.KindParenthesizedExpression:
		return c.assignment(ast.SkipParentheses(n), false)
	case ast.KindIdentifier:
		if c.strict && (n.Text() == "eval" || n.Text() == "arguments") {
			return c.reject(n, "invalid strict assignment target")
		}
		return false
	case ast.KindPropertyAccessExpression, ast.KindElementAccessExpression:
		if !ast.IsOptionalChain(n) {
			return false
		}
	case ast.KindCallExpression:
		// Some simple calls are accepted by legacy scripts and fail only
		// at evaluation time. Do not turn them into parser errors.
		if expr := n.AsCallExpression().Expression; !ast.IsOptionalChain(n) && expr.Kind != ast.KindImportKeyword && !jsImportPhase(expr) {
			return false
		}
	case ast.KindArrayLiteralExpression:
		if patterns {
			return c.assignmentList(n.AsArrayLiteralExpression().Elements, false)
		}
	case ast.KindObjectLiteralExpression:
		if patterns {
			return c.assignmentList(n.AsObjectLiteralExpression().Properties, true)
		}
	}
	return c.reject(n, "invalid assignment target")
}
func (c *jsSyntax) assignmentList(list *ast.NodeList, object bool) bool {
	for i, value := range list.Nodes {
		switch value.Kind {
		case ast.KindOmittedExpression:
			continue
		case ast.KindShorthandPropertyAssignment:
			if c.assignment(value.Name(), false) {
				return true
			}
			continue
		case ast.KindSpreadAssignment, ast.KindSpreadElement:
			if i != len(list.Nodes)-1 || list.HasTrailingComma() {
				return c.reject(value, "rest element must be last and cannot have a trailing comma")
			}
			if c.assignment(value.Expression(), !object) {
				return true
			}
			continue
		case ast.KindPropertyAssignment:
			value = value.AsPropertyAssignment().Initializer
		default:
			if object {
				return c.reject(value, "expected a property in assignment pattern")
			}
		}
		if ast.IsBinaryExpression(value) && value.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken {
			// The child's ordinary assignment visit checks the left side.
			continue
		}
		if c.assignment(value, true) {
			return true
		}
	}
	return false
}

// Property names have a different grammar from variable bindings and
// references. The parser has not bound parent links at this stage.
func (c *jsSyntax) identifier(n, parent *ast.Node) bool {
	if ast.IsIdentifierNameOf(n, parent) {
		return false
	}
	name := n.Text()
	switch name {
	case "implements", "interface", "let", "package", "private", "protected", "public", "static", "yield":
		generator := n.Flags&ast.NodeFlagsYieldContext != 0
		if ast.IsFunctionExpression(parent) && parent.Name() == n {
			generator = parent.AsFunctionExpression().AsteriskToken != nil
		}
		if c.strict || name == "yield" && generator {
			return c.reject(n, "reserved identifier "+name)
		}
	case "await":
		async := n.Flags&ast.NodeFlagsAwaitContext != 0
		if ast.IsFunctionExpression(parent) && parent.Name() == n {
			async = ast.HasSyntacticModifier(parent, ast.ModifierFlagsAsync)
		}
		if c.module || async {
			return c.reject(n, "reserved identifier await")
		}
	case "eval", "arguments":
		if c.strict && parent.Name() == n && !ast.IsShorthandPropertyAssignment(parent) {
			return c.reject(n, "invalid strict binding")
		}
		if name == "arguments" && len(c.classes) > 0 {
			return c.receiver(n, parent)
		}
	}
	return false
}

// Non-arrow functions introduce their own receiver. Arrows inherit
// super, arguments and new.target. Computed keys run in the outer
// context, before the method or field initializer is entered.
func (c *jsSyntax) receiver(n, parent *ast.Node) bool {
	call := ast.IsCallExpression(parent) && parent.AsCallExpression().Expression == n
	for i := len(c.path) - 2; i >= 0; i-- {
		p := c.path[i]
		if ast.IsArrowFunction(p) || p.Name() == c.path[i+1] {
			continue
		}
		if ast.IsPropertyDeclaration(p) || ast.IsClassStaticBlockDeclaration(p) {
			if ast.IsIdentifier(n) {
				return c.reject(n, "arguments in a class initializer")
			}
			if n.Kind == ast.KindSuperKeyword && call {
				return c.reject(n, "super call in a class initializer")
			}
			return false
		}
		if !ast.IsFunctionLikeDeclaration(p) {
			continue
		}
		if n.Kind != ast.KindSuperKeyword {
			return false
		}
		if call {
			if ast.IsConstructorDeclaration(p) && i > 0 && ast.IsClassLike(c.path[i-1]) && ast.GetExtendsHeritageClauseElement(c.path[i-1]) != nil {
				return false
			}
		} else if ast.IsConstructorDeclaration(p) || ast.IsMethodDeclaration(p) || ast.IsGetAccessorDeclaration(p) || ast.IsSetAccessorDeclaration(p) {
			return false
		}
		return c.reject(n, "invalid super expression")
	}
	if ast.IsIdentifier(n) {
		return false
	}
	return c.reject(n, "no enclosing method or function")
}

func (c *jsSyntax) jump(n *ast.Node) bool {
	label := n.Label()
	for i := len(c.path) - 2; i >= 0; i-- {
		p := c.path[i]
		if ast.IsFunctionLikeOrClassStaticBlockDeclaration(p) {
			break
		}
		if label != nil {
			if !ast.IsLabeledStatement(p) || p.Label().Text() != label.Text() {
				continue
			}
			if n.Kind == ast.KindBreakStatement || ast.IsIterationStatement(p, true) {
				return false
			}
			break
		}
		if ast.IsIterationStatement(p, false) || n.Kind == ast.KindBreakStatement && p.Kind == ast.KindSwitchStatement {
			return false
		}
	}
	return c.reject(n, "no enclosing target for jump")
}

func jsAccessorPair(a, b *ast.Node) bool {
	if a == nil || ast.HasStaticModifier(a) != ast.HasStaticModifier(b) {
		return false
	}
	return a.Kind == ast.KindGetAccessor && b.Kind == ast.KindSetAccessor || a.Kind == ast.KindSetAccessor && b.Kind == ast.KindGetAccessor
}

// The parser represents the source and defer import proposals as
// meta-properties. They are only meaningful as direct import calls.
func jsImportPhase(n *ast.Node) bool {
	return n.Kind == ast.KindMetaProperty && n.AsMetaProperty().KeywordToken == ast.KindImportKeyword && (n.Name().Text() == "source" || n.Name().Text() == "defer")
}

func jsStatementList(n *ast.Node) bool {
	switch n.Kind {
	case ast.KindSourceFile, ast.KindBlock, ast.KindCaseClause, ast.KindDefaultClause, ast.KindModuleBlock:
		return true
	}
	return false
}
func (c *jsSyntax) declaration(n, parent *ast.Node) bool {
	if jsStatementList(parent) {
		return false
	}
	if ast.IsVariableStatement(n) {
		if n.AsVariableStatement().DeclarationList.Flags&ast.NodeFlagsBlockScoped != 0 {
			return c.reject(n, "lexical declaration requires a block")
		}
		return false
	}
	// Annex B permits ordinary functions in non-strict if clauses
	// and labelled statements, but not as the body of an iteration.
	if ast.IsFunctionDeclaration(n) && !c.strict && !ast.HasSyntacticModifier(n, ast.ModifierFlagsAsync) && n.AsFunctionDeclaration().AsteriskToken == nil {
		if parent.Kind == ast.KindIfStatement {
			return false
		}
		for i := len(c.path) - 2; i >= 0 && ast.IsLabeledStatement(c.path[i]); i-- {
			if i == 0 || jsStatementList(c.path[i-1]) {
				return false
			}
		}
	}
	return c.reject(n, "declaration requires a block")
}
