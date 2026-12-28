package ruby2ssa

import (
	rubyparser "github.com/yaklang/yaklang/common/yak/ruby/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"strings"
)

func (v *rubyVisitor) ensureBlueprint(name string) *ssa.Blueprint {
	if name == "" {
		return nil
	}
	bp := v.GetBluePrint(name)
	if bp == nil {
		bp = v.CreateBlueprint(name)
	}
	if bp == nil {
		return nil
	}
	bp.SetKind(ssa.BlueprintClass)
	if bp.Container() != nil && v.PeekValue(name) == nil {
		v.AssignVariable(v.CreateVariable(name), bp.Container())
	}
	return bp
}

func (v *rubyVisitor) visitClassBody(body rubyparser.IBody_statementContext) {
	b, ok := body.(*rubyparser.Body_statementContext)
	if !ok || b == nil {
		return
	}
	for _, stmt := range b.AllStatement() {
		if v.IsStop() || v.IsBlockFinish() {
			return
		}
		v.visitStatement(stmt)
	}
}

func (v *rubyVisitor) withClassBlueprint(bp *ssa.Blueprint, body rubyparser.IBody_statementContext) {
	prevClass, prevBlueprint := v.currentClass, v.MarkedThisClassBlueprint
	v.currentClass, v.MarkedThisClassBlueprint = bp, bp
	defer func() {
		v.currentClass, v.MarkedThisClassBlueprint = prevClass, prevBlueprint
	}()
	v.visitClassBody(body)
}

func (v *rubyVisitor) defineClass(n *rubyparser.ClassContext) {
	if n == nil {
		return
	}
	name := ""
	if n.GetName() != nil {
		name = n.GetName().GetText()
	}
	bp := v.ensureBlueprint(name)
	if bp == nil {
		return
	}
	if n.GetSuperclass() != nil {
		parentName := strings.TrimSpace(n.GetSuperclass().GetText())
		if c, ok := n.GetSuperclass().(*rubyparser.ConstantContext); ok && c != nil {
			parentName = strings.TrimSpace(c.GetText())
		}
		if parentName != "" {
			if parent := v.ensureBlueprint(parentName); parent != nil && parent != bp {
				bp.AddParentBlueprint(parent)
			}
		}
	}
	v.withClassBlueprint(bp, n.GetBody())
}

func (v *rubyVisitor) defineModule(n *rubyparser.ModuleContext) {
	if n == nil {
		return
	}
	name := ""
	if n.GetName() != nil {
		name = n.GetName().GetText()
	}
	bp := v.ensureBlueprint(name)
	if bp == nil {
		return
	}
	v.withClassBlueprint(bp, n.GetBody())
}

// defineMethodBody lowers a method body into its own SSA function. The owner
// blueprint registers it as instance or singleton method; top-level methods
// are also exported as callable values.
func (v *rubyVisitor) defineMethodBody(name string, owner *ssa.Blueprint, static bool, addParams func(), body func() ssa.Value) *ssa.Function {
	fn := v.NewFunc(name)
	if owner != nil {
		if static {
			owner.RegisterStaticMethodExact(name, fn, false)
		} else {
			owner.RegisterNormalMethodExact(name, fn, false)
		}
	}
	prev := v.FunctionBuilder
	prevClass, prevBlueprint := v.currentClass, v.MarkedThisClassBlueprint
	v.FunctionBuilder = v.PushFunction(fn)
	if owner != nil {
		v.FunctionBuilder.MarkedThisClassBlueprint = owner
	}
	v.currentClass = owner
	if owner != nil && !static {
		self := v.NewParam("self")
		if self != nil {
			self.SetType(owner)
		}
		v.AssignVariable(v.CreateVariable("self"), self)
	} else if owner != nil {
		v.AssignVariable(v.CreateVariable("self"), owner.Container())
	}
	if addParams != nil {
		addParams()
	}
	last := body()
	if !v.IsBlockFinish() && !v.IsStop() {
		v.EmitReturn([]ssa.Value{v.nilValue(last)})
	}
	v.Finish()
	v.currentClass = prevClass
	v.MarkedThisClassBlueprint = prevBlueprint
	v.PopFunction()
	v.FunctionBuilder = prev
	return fn
}

func (v *rubyVisitor) defineMethod(n *rubyparser.MethodContext, owner *ssa.Blueprint, static bool) {
	if n == nil {
		return
	}
	name := ""
	if n.GetName() != nil {
		name = n.GetName().GetText()
	}
	if n.ASSIGN() != nil {
		name += "="
	}
	if name == "" {
		name = "anonymous"
	}
	fn := v.defineMethodBody(name, owner, static, func() {
		v.addMethodParameters(n.GetParameters())
	}, func() ssa.Value {
		if n.GetBody() == nil {
			return v.EmitConstInstNil()
		}
		return v.evalRescuableBody(n.GetBody(), n.AllRescue_clause(), n.Ensure_clause())
	})
	if owner == nil && name != "" && name != "anonymous" {
		v.AssignVariable(v.CreateVariable(name), fn)
		v.GetProgram().SetExportValue(name, fn)
	}
}

func (v *rubyVisitor) addMethodParameters(params rubyparser.IMethod_parametersContext) {
	if params == nil {
		return
	}
	mp, ok := params.(*rubyparser.Method_parametersContext)
	if !ok || mp == nil {
		return
	}
	type defaultParam struct {
		param *ssa.Parameter
		expr  rubyparser.IExpressionContext
	}
	var defaults []defaultParam
	for _, raw := range mp.AllParameter() {
		p, ok := raw.(*rubyparser.ParameterContext)
		if !ok || p == nil {
			continue
		}
		name := rubyParameterName(p)
		if name == "" {
			continue
		}
		param := v.NewParam(name)
		if p.ASSIGN() != nil && p.Expression() != nil {
			defaults = append(defaults, defaultParam{param: param, expr: p.Expression()})
		}
	}
	for _, item := range defaults {
		item.param.SetDefault(v.eval(item.expr))
	}
}

func (v *rubyVisitor) defineEndlessMethod(n *rubyparser.Endless_methodContext) {
	if n == nil {
		return
	}
	name := ""
	if n.GetName() != nil {
		name = n.GetName().GetText()
	}
	if name == "" {
		name = "anonymous"
	}
	static := n.DOT() != nil || v.singletonDepth > 0
	fn := v.defineMethodBody(name, v.currentClass, static, func() {
		v.addMethodParameters(n.GetParameters())
	}, func() ssa.Value {
		if n.Expression() == nil {
			return v.EmitConstInstNil()
		}
		return v.eval(n.Expression())
	})
	if v.currentClass == nil && name != "" && name != "anonymous" {
		v.AssignVariable(v.CreateVariable(name), fn)
		v.GetProgram().SetExportValue(name, fn)
	}
}

func constantString(val ssa.Value) string {
	if val == nil {
		return ""
	}
	c, ok := ssa.ToConstInst(val)
	if !ok || c == nil {
		return ""
	}
	switch raw := c.GetRawValue().(type) {
	case string:
		return raw
	case []byte:
		return string(raw)
	}
	return ""
}

func (v *rubyVisitor) defineAccessors(args []ssa.Value, read, write bool) {
	if v.currentClass == nil {
		return
	}
	for _, arg := range args {
		name := constantString(arg)
		if name == "" {
			continue
		}
		field := "@" + name
		v.currentClass.RegisterNormalMember(field, v.EmitUndefined(field), false)
		if read {
			attr := name
			fieldKey := field
			v.defineMethodBody(attr, v.currentClass, false, nil, func() ssa.Value {
				return v.readIVar(fieldKey)
			})
		}
		if write {
			attr := name + "="
			fieldKey := field
			v.defineMethodBody(attr, v.currentClass, false, func() {
				v.NewParam("value")
			}, func() ssa.Value {
				value := v.nilValue(v.ReadValue("value"))
				v.assignIVar(fieldKey, value)
				return value
			})
		}
	}
}

func (v *rubyVisitor) blueprintFromValue(val ssa.Value) *ssa.Blueprint {
	if val == nil {
		return nil
	}
	if bp, ok := ssa.ToBluePrintType(val.GetType()); ok && bp != nil {
		return bp
	}
	if name := constantString(val); name != "" {
		if bp := v.GetBluePrint(name); bp != nil {
			return bp
		}
		return v.ensureBlueprint(name)
	}
	if un, ok := ssa.ToUndefined(val); ok && un != nil {
		if name := strings.TrimSpace(un.GetName()); name != "" {
			if bp := v.GetBluePrint(name); bp != nil {
				return bp
			}
			return v.ensureBlueprint(name)
		}
	}
	return nil
}

func (v *rubyVisitor) includeModule(args []ssa.Value) {
	if v.currentClass == nil {
		return
	}
	for _, arg := range args {
		module := v.blueprintFromValue(arg)
		if module == nil || module == v.currentClass {
			continue
		}
		v.currentClass.AddParentBlueprint(module)
		for name, fn := range module.NormalMethod {
			if fn == nil || v.currentClass.GetNormalMethod(name) != nil {
				continue
			}
			v.currentClass.RegisterNormalMethodExact(name, fn, false)
		}
	}
}

func (v *rubyVisitor) extendModule(args []ssa.Value) {
	if v.currentClass == nil {
		return
	}
	for _, arg := range args {
		module := v.blueprintFromValue(arg)
		if module == nil || module == v.currentClass {
			continue
		}
		for name, fn := range module.NormalMethod {
			if fn == nil || v.currentClass.GetStaticMethod(name) != nil {
				continue
			}
			v.currentClass.RegisterStaticMethodExact(name, fn, false)
		}
		for name, fn := range module.StaticMethod {
			if fn == nil || v.currentClass.GetStaticMethod(name) != nil {
				continue
			}
			v.currentClass.RegisterStaticMethodExact(name, fn, false)
		}
	}
}
