package python2ssa

import (
	"fmt"

	pythonparser "github.com/yaklang/yaklang/common/yak/python/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A comprehension has its own iteration variables. Evaluate each iterable
// before binding its target, and evaluate the projection after all guards.
func (b *singleFileBuilder) comprehension(loop pythonparser.IComp_forContext, key, element pythonparser.ITestContext) ssa.Value {
	var result ssa.Value
	if key == nil {
		result = b.pythonList(nil)
	} else {
		result = b.EmitMakeBuildWithType(ssa.NewMapType(ssa.CreateAnyType(), ssa.CreateAnyType()), nil, nil)
	}
	project := func() {
		var k ssa.Value
		if key != nil {
			k, _ = b.VisitTest(key.(*pythonparser.TestContext)).(ssa.Value)
		}
		value, _ := b.VisitTest(element.(*pythonparser.TestContext)).(ssa.Value)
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
	items, static := b.extractStaticIterableItems(iterable)
	if call, ok := ssa.ToCall(iterable); ok {
		method, _ := call.GetValueById(call.Method)
		if method != nil && method.GetOpcode() == ssa.SSAOpcodeUndefined && method.GetName() == "range" {
			start, end, step, ok := parseRangeArgs(ctx.GetText())
			if ok {
				static = true
				for i := start; step > 0 && i < end || step < 0 && i > end; i += step {
					if len(items) >= budget {
						static = false
						break
					}
					items = append(items, b.EmitConstInst(i))
					if step > 0 && i+step < i || step < 0 && i+step > i {
						break
					}
				}
			}
		}
	}
	if static && len(items) <= budget {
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
