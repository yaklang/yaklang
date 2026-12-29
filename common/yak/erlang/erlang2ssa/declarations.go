package erlang2ssa

import (
	"fmt"
	"strconv"
	"strings"

	erlangparser "github.com/yaklang/yaklang/common/yak/erlang/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type declaration struct {
	fn   *ssa.Function
	node *erlangparser.Function_Context
}

func remoteName(module, name string, arity int) string {
	return fmt.Sprintf("%s:%s/%d", module, name, arity)
}

func (v *erlangVisitor) moduleExports(forms []erlangparser.IFormContext) (string, map[signature]bool) {
	var module string
	exports := make(map[signature]bool)
	for _, form := range forms {
		attr := form.Attribute()
		if attr == nil || attr.TokAtom() == nil || attr.AttrVal() == nil {
			continue
		}
		expr := attr.AttrVal().Expr()
		switch v.atomName(attr.TokAtom()) {
		case "module":
			module = v.atomName(expr)
		case "export":
			// In -export([name/arity]) the grammar parses / as a binary operator.
			for _, item := range v.listElements(v.unwrapExprSingle(expr)) {
				pair, ok := v.unwrapExprSingle(item).(*erlangparser.Expr500Context)
				if !ok || len(pair.AllMultOp()) != 1 || pair.MultOp(0).GetText() != "/" || pair.Expr600(1) == nil {
					continue
				}
				name := v.atomName(pair.Expr600(0))
				arity, err := strconv.Atoi(strings.ReplaceAll(pair.Expr600(1).GetText(), "_", ""))
				if name != "" && err == nil {
					exports[signature{name, arity}] = true
				}
			}
		}
	}
	return module, exports
}

// Predeclare only exported functions. Local calls still use the current
// module's signature table, even if another module exports the same name.
func (v *erlangVisitor) declareFunctions(exportsOnly bool) []declaration {
	forms := v.ast.AllForm()
	module, exports := v.moduleExports(forms)
	if exportsOnly && (module == "" || len(exports) == 0) {
		return nil
	}
	v.functions = make(map[signature]*ssa.Function)
	var declarations []declaration
	for _, form := range forms {
		decl, ok := form.Function_().(*erlangparser.Function_Context)
		if !ok {
			continue
		}
		key := v.signature(decl)
		public := module != "" && exports[key]
		if key.name == "" || exportsOnly && !public {
			continue
		}
		restore := v.SetRange(decl)
		var fn *ssa.Function
		if public {
			name := remoteName(module, key.name, key.arity)
			if existing, ok := ssa.ToFunction(v.GetProgram().GetExportValue(name)); !ok {
				fn = v.NewFunc(key.name)
				v.GetProgram().SetExportValue(name, fn)
			} else if ed := existing.GetRange().GetEditor(); ed != nil && v.GetEditor() != nil && ed.GetUrl() == v.GetEditor().GetUrl() {
				fn = existing
			}
		}
		if !exportsOnly {
			if fn == nil {
				fn = v.NewFunc(key.name)
			}
			declarations = append(declarations, declaration{fn, decl})
			v.functions[key] = fn
			v.AssignVariable(v.CreateVariable(key.name), fn)
			v.GetProgram().SetExportValue(key.name, fn)
		}
		restore()
	}
	return declarations
}
