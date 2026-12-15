package scala2ssa

import (
	"strings"

	scalaparser "github.com/yaklang/yaklang/common/yak/scala/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Constructor parameters are not necessarily fields. A case class
// implicitly exposes only its first parameter clause.
type classLayout struct {
	methods   map[string][]objectMethod
	typ       *ssa.Blueprint
	clauses   [][]string
	visible   map[string]bool
	caseClass bool
	defaults  map[string]*ssa.Function
}

func (b *singleFileBuilder) layoutFor(owner string, c scalaparser.IClassDefContext, isCase bool) *classLayout {
	layout := &classLayout{caseClass: isCase, visible: make(map[string]bool)}
	if c.ClassConstr() == nil || c.ClassConstr().ClsParamClauses() == nil {
		return layout
	}
	for i, params := range c.ClassConstr().ClsParamClauses().AllClsParamClause() {
		var names []string
		if params.ClsParams() != nil {
			for _, decl := range params.ClsParams().AllClsParam() {
				p := decl.Param()
				if p == nil || p.Id() == nil {
					continue
				}
				name := p.Id().GetText()
				names = append(names, name)
				visible := decl.VAL() != nil || decl.VAR() != nil || isCase && i == 0
				for _, mod := range decl.AllModifier() {
					if mod.AccessModifier() != nil {
						visible = false
					}
				}
				layout.visible[name] = visible
				if p.Expr() != nil && p.GetStart() != nil {
					if layout.defaults == nil {
						layout.defaults = make(map[string]*ssa.Function)
					}
					restore := b.SetRange(p)
					getter := b.NewFunc(owner + "$default$" + name)
					restore()
					layout.defaults[name] = getter
					b.definitions[p.GetStart().GetStart()] = getter
				}
			}
		}
		layout.clauses = append(layout.clauses, names)
	}
	return layout
}

func (b *singleFileBuilder) lookupClass(name string, caseOnly bool) *classLayout {
	if b.symbols == nil {
		return nil
	}
	b.symbols.RLock()
	defer b.symbols.RUnlock()
	if len(b.symbols.classes) == 0 {
		return nil
	}
	key := b.lookupName(name, func(k string) bool { _, ok := b.symbols.classes[k]; return ok })
	layout := b.symbols.classes[key]
	if caseOnly && (layout == nil || !layout.caseClass) {
		return nil
	}
	return layout
}

func (b *singleFileBuilder) caseClassApplication(name string, suffixes []scalaparser.ISimpleExprSuffixContext) (ssa.Value, int) {
	if name == "" {
		return nil, 0
	}
	i := 0
	if i < len(suffixes) && (suffixes[i].TypeArgs() != nil || suffixes[i].NamedTypeArgs() != nil) {
		i++
	}
	if i >= len(suffixes) || suffixes[i].ArgumentExprs() == nil {
		return nil, 0
	}
	layout := b.lookupClass(name, true)
	if layout == nil {
		return nil, 0
	}
	b.symbols.RLock()
	apply, ok := b.lookupMethod(qualify(layout.typ.Name, "apply"), suffixes[i:])
	b.symbols.RUnlock()
	if ok {
		value, left := b.lowerMethodCall(apply, nil, suffixes[i:])
		return value, len(suffixes) - len(left)
	}
	if len(layout.clauses) == 0 {
		return nil, 0
	}
	var clauses []scalaparser.IParArgumentExprsContext
	for range layout.clauses {
		if i >= len(suffixes) || suffixes[i].ArgumentExprs() == nil {
			return nil, 0
		}
		par := suffixes[i].ArgumentExprs().ParArgumentExprs()
		if par == nil {
			return nil, 0
		}
		clauses = append(clauses, par)
		i++
	}
	return b.construct(name, layout, clauses), i
}

func (b *singleFileBuilder) newInstance(app scalaparser.IConstrAppContext) ssa.Value {
	if app == nil || app.SimpleType_() == nil {
		return b.EmitConstInstNil()
	}
	name, _, _ := strings.Cut(app.SimpleType_().GetText(), "[")
	return b.construct(name, b.lookupClass(name, false), app.AllParArgumentExprs())
}

func (b *singleFileBuilder) construct(name string, layout *classLayout, clauses []scalaparser.IParArgumentExprsContext) ssa.Value {
	var args []ssa.Value
	var fields []string
	for i, clause := range clauses {
		var names []string
		if layout != nil && i < len(layout.clauses) {
			names = layout.clauses[i]
		}
		values := b.bindArguments(clause, names)
		prior := len(args)
		for j, v := range values {
			if v == nil && j < len(names) {
				if getter := layout.defaults[names[j]]; getter != nil {
					v = b.EmitCall(b.NewCall(getter, args[:prior]))
				}
			}
			if v == nil {
				continue
			}
			field := ""
			if j < len(names) && layout.visible[names[j]] {
				field = names[j]
			}
			fields = append(fields, field)
			args = append(args, v)
		}
	}
	ctor := b.EmitCall(b.NewCall(b.EmitUndefined(name), args))
	if layout == nil || ctor == nil {
		return ctor
	}
	obj := b.EmitEmptyContainer()
	obj.SetType(layout.typ)
	for i, field := range fields {
		if field != "" {
			b.AssignVariable(b.CreateMemberCallVariable(obj, b.EmitConstInst(field)), args[i])
		}
	}
	return obj
}

// Evaluate the owner once before visiting the RHS. Alias writes must use
// the same member variable as reads, not a binding named "a.field".
func (b *singleFileBuilder) assignmentField(target scalaparser.IInfixExprContext) *ssa.Variable {
	if target == nil || target.PrefixExpr() == nil {
		return nil
	}
	simple := target.PrefixExpr().SimpleExpr()
	if simple == nil || simple.SimpleExprPrimary() == nil {
		return nil
	}
	suffixes := simple.AllSimpleExprSuffix()
	if len(suffixes) == 0 {
		return nil
	}
	i := len(suffixes) - 1
	if suffixes[i].DOT() == nil || suffixes[i].Id() == nil {
		return nil
	}
	primary := simple.SimpleExprPrimary()
	if ref := primary.SimpleRef(); ref != nil && ref.THIS() != nil && i == 0 {
		return nil
	}
	object := b.visitSimpleExprParts(primary, suffixes[:i])
	if object == nil {
		return nil
	}
	return b.CreateMemberCallVariable(object, b.EmitConstInst(suffixes[i].Id().GetText()))
}

// Each default executes only when its argument is omitted. A later
// parameter list can refer to parameters from earlier lists.
func (b *singleFileBuilder) buildDefaults(c scalaparser.IClassDefContext) {
	if c.ClassConstr() == nil || c.ClassConstr().ClsParamClauses() == nil {
		return
	}
	var names []string
	for _, params := range c.ClassConstr().ClsParamClauses().AllClsParamClause() {
		if params.ClsParams() == nil {
			continue
		}
		prior := len(names)
		for _, decl := range params.ClsParams().AllClsParam() {
			p := decl.Param()
			if p == nil || p.Id() == nil {
				continue
			}
			names = append(names, p.Id().GetText())
			if p.Expr() == nil || p.GetStart() == nil {
				continue
			}
			getter := b.definitions[p.GetStart().GetStart()]
			if getter == nil {
				continue
			}
			outer := b.FunctionBuilder
			b.FunctionBuilder = b.PushFunction(getter)
			b.LoadGlobalVariable()
			for _, name := range names[:prior] {
				b.NewParam(name)
			}
			if v := b.visitExprValue(p.Expr()); v != nil {
				b.EmitReturn([]ssa.Value{v})
			}
			b.Finish()
			b.PopFunction()
			b.FunctionBuilder = outer
		}
	}
}
