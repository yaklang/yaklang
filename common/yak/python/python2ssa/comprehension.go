package python2ssa

import (
	"fmt"

	pythonparser "github.com/yaklang/yaklang/common/yak/python/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A comprehension has its own iteration variables. Evaluate each iterable
// before binding its target, and evaluate the projection after all guards.
func (b *singleFileBuilder) comprehension(loop pythonparser.IComp_forContext, key, element pythonparser.ITestContext, star pythonparser.IStar_exprContext) ssa.Value {
	projection, _ := element.(*pythonparser.TestContext)
	var spread *pythonparser.ExprContext
	if star != nil {
		spread, _ = star.Expr().(*pythonparser.ExprContext)
	}
	if projection == nil && spread == nil {
		path := ""
		if editor := b.GetEditor(); editor != nil {
			path = editor.GetUrl()
		}
		b.GetProgram().RecordCompileDiagnostic("ast", path, "missing comprehension projection")
		return b.EmitUndefined("comprehension")
	}
	var result ssa.Value
	if key == nil {
		result = b.pythonList(nil)
	} else {
		result = b.EmitMakeBuildWithType(ssa.NewMapType(ssa.CreateAnyType(), ssa.CreateAnyType()), nil, nil)
	}
	put := func(k, value ssa.Value) {
		if value == nil {
			return
		}
		if key == nil {
			name := listLengthName(result)
			k = b.ReadValue(name)
			b.AssignVariable(b.CreateVariable(name), b.EmitBinOp(ssa.OpAdd, k, b.EmitConstInst(int64(1))))
		}
		if k != nil {
			b.AssignVariable(b.CreateMemberCallVariable(result, k), value)
		}
	}
	// A starred projection (PEP 798) extends the result with the individual
	// elements, preserving the order of each iterable and the outer guards.
	remaining := 256
	project := func() {
		if spread != nil {
			iterable, _ := b.VisitExpr(spread).(ssa.Value)
			if iterable == nil {
				return
			}
			if values, ok := b.extractStaticIterableItems(iterable); ok && len(values) <= remaining {
				remaining -= len(values)
				for _, value := range values {
					put(nil, value)
				}
				return
			}
			loop := b.CreateLoopBuilder()
			var value ssa.Value
			loop.SetCondition(func() ssa.Value {
				item, _, more := b.EmitNext(iterable, true)
				value = item
				return more
			})
			loop.SetBody(func() { put(nil, value) })
			loop.Finish()
			return
		}
		var k ssa.Value
		if expr, ok := key.(*pythonparser.TestContext); ok {
			k, _ = b.VisitTest(expr).(ssa.Value)
		}
		value, _ := b.VisitTest(projection).(ssa.Value)
		put(k, value)
	}
	b.BuildSyntaxBlock(func() { b.comprehensionFor(loop, project, 256) })
	return result
}

func (b *singleFileBuilder) comprehensionFor(loop pythonparser.IComp_forContext, project func(), budget int) {
	ctx, ok := loop.Logical_test().(*pythonparser.Logical_testContext)
	if !ok {
		return
	}
	iterable, _ := b.VisitLogicalTest(ctx).(ssa.Value)
	if iterable == nil {
		return
	}
	targets := b.extractLoopTargets(loop.Exprlist())
	outer := b.comprehensionNames
	names := make(map[string]string, len(outer)+len(targets))
	for k, v := range outer {
		names[k] = v
	}
	b.conditionalValues++
	for i, target := range targets {
		if target.varName != "" {
			internal := fmt.Sprintf("$python.comp.%d.%s", b.conditionalValues, target.varName)
			names[target.varName] = internal
			targets[i].varName = internal
		}
	}
	b.comprehensionNames = names
	defer func() { b.comprehensionNames = outer }()
	items, static := b.staticForItems(iterable, ctx.GetText(), budget)
	if static {

		for _, item := range items {
			b.assignLoopTargets(targets, item)
			b.comprehensionNext(loop.Comp_iter(), project, budget/len(items))
		}
		return
	}
	builder := b.CreateLoopBuilder()
	builder.SetCondition(func() ssa.Value {
		item, _, more := b.EmitNext(iterable, true)
		b.assignLoopTargets(targets, item)
		return more
	})
	builder.SetBody(func() { b.comprehensionNext(loop.Comp_iter(), project, 1) })
	builder.Finish()
}

func (b *singleFileBuilder) comprehensionNext(iter pythonparser.IComp_iterContext, project func(), budget int) {
	if iter == nil {
		project()
		return
	}
	if loop := iter.Comp_for(); loop != nil {
		b.comprehensionFor(loop, project, budget)
		return
	}
	guard, ok := iter.Test().(*pythonparser.TestContext)
	if !ok {
		return
	}
	value, _ := b.VisitTest(guard).(ssa.Value)
	cond := b.pythonCondition(value)
	next := func() { b.comprehensionNext(iter.Comp_iter(), project, budget) }
	if yes, known := ssa.ConstantBoolean(cond); known {
		if yes {
			next()
		}
		return
	}
	branch := b.CreateIfBuilder()
	branch.AppendItem(func() ssa.Value { return cond }, next)
	branch.Build()
}
