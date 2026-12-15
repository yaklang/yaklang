package cpp2ssa

import (
	"strings"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils"
	cppparser "github.com/yaklang/yaklang/common/yak/cpp/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// An lvalue reference aliases the declaration, including later assignments.
// Use the current variable rather than the source spelling to respect shadowing.
func (b *singleFileBuilder) bindReference(name string, init cppparser.IInitializerContext) bool {
	if init == nil || init.BraceOrEqualInitializer() == nil {
		return false
	}
	clause := init.BraceOrEqualInitializer().InitializerClause()
	if clause == nil {
		return false
	}
	var value, ptr ssa.Value
	if isPlainCppIdentifier(clause.GetText()) {
		v := ssa.ReadVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, clause.GetText())
		if v == nil || utils.IsNil(v.GetValue()) {
			return false
		}
		value = v.GetValue()
		ptr = b.addressOf(v)
	} else {
		var node antlr.Tree = clause
		for node.GetChildCount() == 1 {
			node = node.GetChild(0)
		}
		postfix, ok := node.(*cppparser.PostfixExpressionContext)
		if !ok || (postfix.Dot() == nil && postfix.Arrow() == nil && postfix.LeftBracket() == nil) {
			return false
		}
		var member *ssa.Variable
		value, member = b.postfixLValue(postfix, true)
		if member == nil || utils.IsNil(value) {
			return false
		}
		ptr = b.addressOf(member)
	}
	if utils.IsNil(ptr) {
		return false
	}
	if b.references == nil {
		b.references = make(map[*ssa.Variable]ssa.Value)
	}
	ref := b.CreateLocalVariable(name)
	b.AssignVariable(ref, value)
	b.references[ref] = ptr
	return true
}

func (b *singleFileBuilder) reference(name string) ssa.Value {
	if len(b.references) == 0 {
		return nil
	}
	return b.references[ssa.ReadVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, name)]
}

func (b *singleFileBuilder) identifierLValue(name string, read bool) (ssa.Value, *ssa.Variable) {
	if ref := b.reference(name); !utils.IsNil(ref) {
		return b.pointerTarget(ref)
	}
	if b.class != nil && utils.IsNil(b.PeekValue(name)) && !utils.IsNil(b.class.GetNormalMember(name)) {
		if this := b.PeekValue("this"); !utils.IsNil(this) {
			key := b.EmitConstInst(name)
			if !read {
				return nil, b.CreateMemberCallVariable(this, key, true)
			}
			return b.ReadMemberCallValue(this, key), b.CreateMemberCallVariable(this, key, true)
		}
	}
	old := b.ReadValue(name)
	previous := ssa.ReadVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, name)
	next := b.CreateVariableForce(name)
	if previous != nil && previous.GetCaptured() != nil && next != nil {
		next.SetCaptured(previous.GetCaptured())
	}
	return old, next
}

func (b *singleFileBuilder) peekIdentifier(name string) ssa.Value {
	if ref := b.reference(name); !utils.IsNil(ref) {
		return b.loadPointer(ref)
	}
	return b.PeekValue(name)
}

func (b *singleFileBuilder) addressOf(variable *ssa.Variable) ssa.Value {
	if ref := b.references[variable]; !utils.IsNil(ref) {
		return ref
	}
	ptr := b.EmitConstPointer(variable)
	if variable.IsMemberCall() && !utils.IsNil(ptr) {
		if b.pointerMembers == nil {
			b.pointerMembers = make(map[ssa.Value]*ssa.Variable)
		}
		b.pointerMembers[ptr] = variable
	}
	return ptr
}

func (b *singleFileBuilder) loadPointer(pointer ssa.Value) ssa.Value {
	if member := b.pointerMembers[pointer]; member != nil {
		obj, key := member.GetMemberCall()
		return b.ReadMemberCallValue(obj, key)
	}
	if obj, key := b.ArrayElement(pointer, nil, b.pointerMembers); !utils.IsNil(obj) {
		return b.ReadMemberCallValue(obj, key)
	}
	return b.GetOriginValue(pointer)
}

func (b *singleFileBuilder) pointerTarget(pointer ssa.Value) (ssa.Value, *ssa.Variable) {
	if utils.IsNil(pointer) {
		return nil, nil
	}
	obj, key := b.ArrayElement(pointer, nil, b.pointerMembers)
	if member := b.pointerMembers[pointer]; member != nil {
		obj, key = member.GetMemberCall()
	}
	if !utils.IsNil(obj) {
		return b.ReadMemberCallValue(obj, key), b.CreateMemberCallVariable(obj, key, true)
	}
	if p, ok := ssa.ToParameter(pointer); ok && !p.IsFreeValue && p.GetType() != nil && p.GetType().GetTypeKind() == ssa.PointerKind {
		if v := ssa.ReadVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, p.GetName()); v != nil {
			b.ReferenceParameter(v.GetName(), p.FormalParameterIndex, ssa.PointerSideEffect)
			return b.GetOriginValue(p), b.GetAndCreateOriginPointer(b.EmitConstPointer(v))
		}
	}
	if _, known := ssa.GetLatestMemberByKeyString(pointer, "@pointer"); known {
		return b.GetOriginValue(pointer), b.GetAndCreateOriginPointer(pointer)
	}
	return pointer, nil
}

// evalLValue resolves the variable an assignment writes to. It returns the
// current value and the variable; either may be nil when the target is not a
// simple variable or member. A plain store must not record a read of
// the old parameter member. Compound assignments and increments need both.
func (b *singleFileBuilder) evalLValue(node antlr.Tree, read bool) (ssa.Value, *ssa.Variable) {
	switch n := node.(type) {
	case *cppparser.PostfixExpressionContext:
		return b.postfixLValue(n, read)
	case *cppparser.PrimaryExpressionContext:
		if id := n.IdExpression(); id != nil {
			name := strings.TrimPrefix(id.GetText(), "::")
			return b.identifierLValue(name, read)
		}
		if inner := n.Expression(); inner != nil {
			return b.evalLValue(inner, read)
		}
	case *cppparser.IdExpressionContext:
		name := strings.TrimPrefix(n.GetText(), "::")
		return b.identifierLValue(name, read)
	case *cppparser.UnaryExpressionContext:
		if n.UnaryOperator() != nil && n.UnaryOperator().GetText() == "*" {
			return b.pointerTarget(b.evalNode(n.CastExpression()))
		}
		if n.PostfixExpression() != nil {
			return b.postfixLValue(n.PostfixExpression().(*cppparser.PostfixExpressionContext), read)
		}
	case *cppparser.CastExpressionContext:
		if n.CastExpression() != nil {
			return b.evalLValue(n.CastExpression(), read)
		}
		if n.UnaryExpression() != nil {
			return b.evalLValue(n.UnaryExpression(), read)
		}
	}
	// Assignment targets enter through logicalOrExpression. Walk the
	// single-operand precedence layers before evaluating the target.
	// Evaluating first loses the receiver and writes a bare field name.
	if node != nil && node.GetChildCount() == 1 {
		if inner, ok := node.GetChild(0).(antlr.ParserRuleContext); ok {
			return b.evalLValue(inner, read)
		}
	}
	value := b.evalNode(node)
	if value == nil {
		return nil, nil
	}
	name := value.GetName()
	if name == "" {
		// Constants carry no name. Recover a plain lvalue from the source text
		// so `value += 2` still updates `value`; member and pointer targets are
		// handled by the branches above.
		if titled, ok := node.(interface{ GetText() string }); ok {
			if text := strings.TrimPrefix(titled.GetText(), "::"); isPlainCppIdentifier(text) {
				name = text
			}
		}
	}
	if name == "" {
		return value, nil
	}
	return value, b.CreateVariable(name)
}

func (b *singleFileBuilder) postfixLValue(expression *cppparser.PostfixExpressionContext, read bool) (ssa.Value, *ssa.Variable) {
	if expression == nil {
		return nil, nil
	}
	if expression.Dot() != nil || expression.Arrow() != nil {
		if nested := expression.PostfixExpression(); nested != nil {
			object := b.visitPostfixExpression(nested.(*cppparser.PostfixExpressionContext))
			if _, known := ssa.GetLatestMemberByKeyString(object, "@pointer"); expression.Arrow() != nil && known {
				if origin := b.GetOriginValue(object); origin != nil && !utils.IsNil(origin) {
					object = origin
				}
			}
			name := ""
			if id := expression.IdExpression(); id != nil {
				name = id.GetText()
			}
			if name != "" && object != nil {
				key := b.EmitConstInst(name)
				if !read {
					return nil, b.CreateMemberCallVariable(object, key, expression.Arrow() != nil)
				}
				value := b.ReadMemberCallValue(object, key)
				if expression.Arrow() != nil && value != nil {
					ssa.MarkDeref(value, object)
				}
				return value, b.CreateMemberCallVariable(object, key, expression.Arrow() != nil)
			}
			return object, nil
		}
	}
	if expression.LeftBracket() != nil && expression.PostfixExpression() != nil {
		base := b.visitPostfixExpression(expression.PostfixExpression().(*cppparser.PostfixExpressionContext))
		var index ssa.Value = b.EmitConstInstNil()
		if target := expression.Expression(); target != nil {
			index = b.evalNode(target)
		}
		if base != nil {
			if obj, at := b.ArrayElement(base, index, b.pointerMembers); obj != nil {
				base, index = obj, at
			}
			return b.ReadMemberCallValue(base, index), b.CreateMemberCallVariable(base, index)
		}
	}
	if nested := expression.PostfixExpression(); nested != nil {
		return b.evalLValue(nested, read)
	}
	if primary := expression.PrimaryExpression(); primary != nil {
		if ctx, ok := primary.(*cppparser.PrimaryExpressionContext); ok && ctx != nil {
			return b.evalLValue(ctx, read)
		}
	}
	return nil, nil
}
