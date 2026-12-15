package scala2ssa

import (
	"fmt"
	"strings"
	"sync/atomic"

	scalaparser "github.com/yaklang/yaklang/common/yak/scala/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

var scalaIfExpressionSeq atomic.Uint64

func (b *singleFileBuilder) VisitExpr(raw scalaparser.IExprContext) ssa.Value {
	expr, ok := raw.(*scalaparser.ExprContext)
	if !ok || expr == nil {
		return b.EmitConstInstNil()
	}
	if expr.Expr1() != nil {
		return b.VisitExpr1(expr.Expr1())
	}
	if expr.Expr() != nil {
		if params := expr.FunParams(); params != nil {
			return b.lambda(params, func() ssa.Value { return b.visitExprValue(expr.Expr()) })
		}
		return b.VisitExpr(expr.Expr())
	}
	return b.EmitConstInstNil()
}

func (b *singleFileBuilder) VisitExpr1(raw scalaparser.IExpr1Context) ssa.Value {
	expr, ok := raw.(*scalaparser.Expr1Context)
	if !ok || expr == nil {
		return b.EmitConstInstNil()
	}
	switch {
	case expr.IF() != nil:
		return b.visitIfExpr1(expr)
	case expr.WHILE() != nil:
		return b.visitWhileExpr1(expr)
	case expr.RETURN() != nil:
		values := []ssa.Value{}
		if len(expr.AllExpr()) > 0 {
			if value := b.VisitExpr(expr.Expr(0)); value != nil {
				values = append(values, value)
			}
		}
		b.EmitReturn(values)
		return b.EmitConstInstNil()
	case expr.THROW() != nil:
		if len(expr.AllExpr()) > 0 {
			b.VisitExpr(expr.Expr(0))
		}
		return b.EmitConstInstNil()
	case expr.ForExpr() != nil:
		return b.visitForExpr(expr.ForExpr())
	case expr.ASSIGN() != nil:
		return b.visitAssignExpr1(expr)
	case expr.PostfixExpr() != nil:
		value := b.visitPostfixExpr(expr.PostfixExpr())
		if expr.Ascription() != nil {
			asp, ok := expr.Ascription().(*scalaparser.AscriptionContext)
			if ok && asp != nil && asp.InfixType() != nil {
				value = b.EmitTypeCast(value, scalaTypeFromText(asp.InfixType().GetText()))
			}
		}
		return value
	case expr.InfixExpr() != nil:
		return b.visitInfixExpr(expr.InfixExpr())
	}
	return b.EmitConstInstNil()
}

func (b *singleFileBuilder) visitIfExpr1(expr *scalaparser.Expr1Context) ssa.Value {
	exprs := expr.AllExpr()
	if len(exprs) < 2 {
		return b.EmitConstInstNil()
	}
	ifBuilder := b.CreateIfBuilder()
	previous := b.suppressValueBlock
	b.suppressValueBlock = true
	ifBuilder.SetCondition(func() ssa.Value {
		return b.VisitExpr(exprs[0])
	}, func() {
		b.VisitExpr(exprs[1])
	})
	if expr.ELSE() != nil && len(exprs) > 2 {
		ifBuilder.SetElse(func() {
			b.VisitExpr(exprs[2])
		})
	}
	ifBuilder.Build()
	b.suppressValueBlock = previous
	return b.EmitConstInstNil()
}

func (b *singleFileBuilder) visitExprValue(raw scalaparser.IExprContext) ssa.Value {
	expr, ok := raw.(*scalaparser.ExprContext)
	if !ok || expr == nil {
		return b.EmitConstInstNil()
	}
	if expr.Expr1() != nil {
		return b.visitExpr1Value(expr.Expr1())
	}
	return b.VisitExpr(raw)
}

func (b *singleFileBuilder) visitExpr1Value(raw scalaparser.IExpr1Context) ssa.Value {
	expr, ok := raw.(*scalaparser.Expr1Context)
	if !ok || expr == nil {
		return b.EmitConstInstNil()
	}
	if expr.IF() != nil {
		return b.visitIfExpr1Value(expr)
	}
	return b.VisitExpr1(raw)
}

func (b *singleFileBuilder) visitIfExpr1Value(expr *scalaparser.Expr1Context) ssa.Value {
	exprs := expr.AllExpr()
	if len(exprs) < 2 {
		return b.EmitConstInstNil()
	}
	name := fmt.Sprintf("__scala_if_%d", scalaIfExpressionSeq.Add(1))
	b.AssignVariable(b.CreateLocalVariable(name), b.EmitConstInstNil())
	assign := func(body func() ssa.Value) {
		value := body()
		if value == nil {
			value = b.EmitConstInstNil()
		}
		b.AssignVariable(b.CreateVariable(name), value)
	}
	ifBuilder := b.CreateIfBuilder()
	ifBuilder.SetCondition(func() ssa.Value {
		return b.VisitExpr(exprs[0])
	}, func() {
		assign(func() ssa.Value { return b.visitExprValue(exprs[1]) })
	})
	if expr.ELSE() != nil && len(exprs) > 2 {
		ifBuilder.SetElse(func() {
			assign(func() ssa.Value { return b.visitExprValue(exprs[2]) })
		})
	}
	ifBuilder.Build()
	return b.ReadValue(name)
}

func (b *singleFileBuilder) visitWhileExpr1(expr *scalaparser.Expr1Context) ssa.Value {
	exprs := expr.AllExpr()
	if len(exprs) < 2 {
		return b.EmitConstInstNil()
	}
	loop := b.CreateLoopBuilder()
	loop.SetCondition(func() ssa.Value { return b.VisitExpr(exprs[0]) })
	loop.SetBody(func() { b.VisitExpr(exprs[1]) })
	loop.Finish()
	return b.EmitConstInstNil()
}

func (b *singleFileBuilder) visitAssignExpr1(expr *scalaparser.Expr1Context) ssa.Value {
	var base, key ssa.Value
	var field *ssa.Variable
	if target := expr.PostfixExpr(); target != nil {
		field = b.assignmentField(target.InfixExpr())
		if field == nil {
			base, key = b.indexedTarget(target.InfixExpr())
		}
	}
	var value ssa.Value = b.EmitConstInstNil()
	if len(expr.AllExpr()) > 0 {
		if v := b.visitExprValue(expr.Expr(0)); v != nil {
			value = v
		}
	}
	if field != nil {
		b.AssignVariable(field, value)
	} else if base != nil && key != nil {
		b.indexed.Write(b.FunctionBuilder, base, key, value)
	} else if expr.PostfixExpr() != nil {
		target := expr.PostfixExpr().GetText()
		if strings.HasPrefix(target, "this.") {
			target = strings.TrimPrefix(target, "this.")
		}
		b.AssignVariable(b.CreateVariable(target), value)
		if !b.inFunction && b.classFields != nil {
			if _, ok := b.classFields[target]; ok {
				b.classFields[target] = value
			}
		}
	}
	return value
}

// v(i) = x desugars to an update, not to a variable named "v(i)".
func (b *singleFileBuilder) indexedTarget(target scalaparser.IInfixExprContext) (ssa.Value, ssa.Value) {
	if target == nil || target.PrefixExpr() == nil {
		return nil, nil
	}
	simple := target.PrefixExpr().SimpleExpr()
	if simple == nil || simple.SimpleExprPrimary() == nil {
		return nil, nil
	}
	// Do not evaluate an arbitrary call twice when an overloaded compound
	// assignment falls back to normal infix dispatch.
	ref := simple.SimpleExprPrimary().SimpleRef()
	if ref == nil || len(ref.AllId()) != 1 || !b.indexedValue(b.PeekValue(ref.Id(0).GetText())) {
		return nil, nil
	}
	suffixes := simple.AllSimpleExprSuffix()
	if len(suffixes) == 0 {
		return nil, nil
	}
	last := len(suffixes) - 1
	args := suffixes[last].ArgumentExprs()
	if args == nil {
		return nil, nil
	}
	base := b.visitSimpleExprParts(simple.SimpleExprPrimary(), suffixes[:last])
	if b.indexedValue(base) {
		if keys := b.visitArgumentExprs(args); len(keys) == 1 {
			return base, keys[0]
		}
	}
	return nil, nil
}
