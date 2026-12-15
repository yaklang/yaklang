package ts2ssa

import (
	"math"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/ast"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/scanner"
)

// Logical operators return an operand. Their branch condition is either
// ToBoolean or a nullish check. In particular, "0" is truthy and 0 is
// falsy, but neither selects the right operand of ??.
func jsCondition(v ssa.Value, nullish bool) (bool, bool) {
	// A modeled call retains the invocation and a separate result value.
	for depth := 0; depth < 8; depth++ {
		if utils.IsNil(v) {
			return false, false
		}
		call, ok := ssa.ToCall(v)
		if !ok || call.Binding[ssa.ModeledResultBinding] <= 0 {
			break
		}
		v, _ = call.GetValueById(call.Binding[ssa.ModeledResultBinding])
	}
	if utils.IsNil(v) {
		return false, false
	}
	if ssa.UnresolvedPath(v, "NaN") {
		return false, true
	}
	if isJSUndefined(v) {
		return nullish, true
	}
	if v.GetOpcode() == ssa.SSAOpcodeMake || v.GetOpcode() == ssa.SSAOpcodeFunction {
		return !nullish, true
	}
	c, ok := ssa.ReachingConstant(v)
	if !ok {
		return false, false
	}
	raw := c.GetRawValue()
	if nullish {
		return raw == nil, true
	}
	switch x := raw.(type) {
	case nil:
		return false, true
	case bool:
		return x, true
	case string:
		return x != "", true
	case int:
		return x != 0, true
	case int64:
		return x != 0, true
	case float64:
		return x != 0 && !math.IsNaN(x), true
	}
	return false, false
}

// Capture the reference before evaluating the right operand. A computed
// index or receiver can have side effects and must be evaluated once.
// Create the variable version only inside the branch that writes it.
func (b *builder) logicalReference(node *ast.Node) (ssa.Value, func() *ssa.Variable) {
	node = ast.SkipOuterExpressions(node, ast.OEKAll)
	if node == nil {
		return nil, nil
	}
	var obj, key ssa.Value
	switch node.Kind {
	case ast.KindElementAccessExpression:
		obj, key = b.VisitElementAccessExpression(node.AsElementAccessExpression())
	case ast.KindPropertyAccessExpression:
		prop := node.AsPropertyAccessExpression()
		if prop.Name() == nil {
			return nil, nil
		}
		obj = b.VisitRightValueExpression(prop.Expression)
		key = b.EmitConstInst(b.ProcessMemberName(prop.Name()))
	case ast.KindIdentifier:
		return b.VisitRightValueExpression(node), func() *ssa.Variable { return b.VisitLeftValueExpression(node) }
	default:
		return nil, nil
	}
	if utils.IsNil(obj) || utils.IsNil(key) {
		return nil, nil
	}
	value := b.proxyRead(obj, key)
	if value == nil {
		value = b.ReadMemberCallValue(obj, key)
	}
	return value, func() *ssa.Variable { return b.CreateMemberCallVariable(obj, key) }
}

func (b *builder) logicalExpression(node *ast.BinaryExpression) ssa.Value {
	op := node.OperatorToken.Kind
	assigning := op == ast.KindQuestionQuestionEqualsToken || op == ast.KindAmpersandAmpersandEqualsToken || op == ast.KindBarBarEqualsToken
	nullish := op == ast.KindQuestionQuestionToken || op == ast.KindQuestionQuestionEqualsToken
	or := op == ast.KindBarBarToken || op == ast.KindBarBarEqualsToken
	var left ssa.Value
	var target func() *ssa.Variable
	if assigning {
		left, target = b.logicalReference(node.Left)
	} else {
		left = b.VisitRightValueExpression(node.Left)
	}
	if utils.IsNil(left) {
		b.NewError(ssa.Error, TAG, BinOPWithNilSSAValue())
		return b.EmitUndefined("bad-binary-op")
	}
	right := func() ssa.Value {
		v := b.VisitRightValueExpression(node.Right)
		if utils.IsNil(v) {
			b.NewError(ssa.Error, TAG, BinOPWithNilSSAValue())
			return b.EmitUndefined("bad-binary-op")
		}
		if target != nil {
			if variable := target(); variable != nil {
				b.AssignVariable(variable, v)
			}
		}
		return v
	}
	keep := func() ssa.Value { return left }
	if or {
		return b.conditionalValue(node.AsNode(), ssa.OrExpressionVariable, left, false, keep, right)
	}
	return b.conditionalValue(node.AsNode(), ssa.AndExpressionVariable, left, nullish, right, keep)
}

func (b *builder) jsTest(value ssa.Value) ssa.Value {
	if test, known := jsCondition(value, false); known {
		if c, ok := ssa.ToConstInst(value); ok {
			if _, ok := c.GetRawValue().(bool); ok {
				return value
			}
		}
		return b.EmitFoldedConst(test, value)
	}
	return value
}

func (b *builder) conditionalValue(node *ast.Node, name string, left ssa.Value, nullish bool, onTrue, onFalse func() ssa.Value) ssa.Value {
	if utils.IsNil(left) {
		return b.EmitUndefined("missing-condition")
	}
	id := b.nextTSStableName(name)
	b.AssignVariable(b.CreateLocalVariable(id), b.EmitValueOnlyDeclare(id))
	branch := func(read func() ssa.Value) func() {
		return func() {
			v := read()
			if !utils.IsNil(v) {
				b.AssignVariable(b.CreateVariable(id), v)
			}
		}
	}
	join := b.CreateIfBuilder()
	// Conditional expressions keep their syntax on both edges. Only
	// the selected scope contributes to the value and subsequent writes.
	join.SelectConstantInput = func(ssa.Value) (bool, bool) { return jsCondition(left, nullish) }
	join.AppendItem(func() ssa.Value {
		if !nullish {
			return left
		}
		return b.EmitBinOp(ssa.OpLogicOr, b.EmitBinOp(ssa.OpEq, left, b.EmitConstInstNil()), b.EmitBinOp(ssa.OpEq, left, b.emitJSUndefined()))
	}, branch(onTrue))
	join.SetElse(branch(onFalse))
	join.Build()
	v := b.ReadValue(id)
	if !utils.IsNil(v) && v.IsPhi() {
		v.SetName(scanner.GetSourceTextOfNodeFromSourceFile(b.sourceFile, node, true))
	}
	return v
}
