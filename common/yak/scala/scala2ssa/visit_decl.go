package scala2ssa

import (
	scalaparser "github.com/yaklang/yaklang/common/yak/scala/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (b *singleFileBuilder) VisitCompilationUnit(raw scalaparser.ICompilationUnitContext) {
	unit, ok := raw.(*scalaparser.CompilationUnitContext)
	if !ok || unit == nil {
		return
	}
	b.indexUnit(unit)
	if b.pkg != "" {
		b.GetProgram().SetPackageName(b.pkg)
	}
	if stats := unit.TopStats(); stats != nil {
		b.visitTopStats(stats)
	}
}

func (b *singleFileBuilder) visitTopStats(raw scalaparser.ITopStatsContext) {
	stats, ok := raw.(*scalaparser.TopStatsContext)
	if !ok || stats == nil {
		return
	}
	list := stats.AllTopStat()
	defer b.enterImports()()
	defer declareExtensions(b, list)()
	for _, rawStat := range list {
		stat, ok := rawStat.(*scalaparser.TopStatContext)
		if !ok || stat == nil {
			continue
		}
		b.visitTopStat(stat)
		if b.IsStop() {
			return
		}
	}
}

func (b *singleFileBuilder) visitTopStat(stat *scalaparser.TopStatContext) {
	if stat == nil {
		return
	}
	if child := stat.Packaging(); child != nil && child.QualId() != nil && child.TopStats() != nil {
		prev := b.pkg
		b.pkg = qualify(prev, child.QualId().GetText())
		b.visitTopStats(child.TopStats())
		b.pkg = prev
		return
	}
	if stat.ImportDecl() != nil {
		b.selectors.declare(stat.ImportDecl())
	} else if stat.Def_() != nil {
		b.visitDef(stat.Def_())
	} else if ext := stat.Extension_(); ext != nil {
		b.visitExtension(ext)
	}
}

func (b *singleFileBuilder) visitDef(raw scalaparser.IDef_Context) {
	def, ok := raw.(*scalaparser.Def_Context)
	if !ok || def == nil {
		return
	}
	switch {
	case def.VAL() != nil || def.VAR() != nil:
		b.visitPatDef(def.PatDef())
	case def.DEF() != nil:
		b.visitDefDef(def.DefDef())
	case def.TmplDef() != nil:
		b.visitTmplDef(def.TmplDef())
	}
	// TODO(ssa-scala): given/using definitions are not lowered here.
}

func (b *singleFileBuilder) visitPatDef(raw scalaparser.IPatDefContext) {
	pat, ok := raw.(*scalaparser.PatDefContext)
	if !ok || pat == nil {
		return
	}
	var value ssa.Value = b.EmitConstInstNil()
	if pat.Expr() != nil {
		if v := b.visitExprValue(pat.Expr()); v != nil {
			value = v
		}
	}
	if ids := pat.Ids(); ids != nil {
		if names, ok := ids.(*scalaparser.IdsContext); ok && names != nil {
			for i := 0; i < len(names.AllId()); i++ {
				name := names.Id(i).GetText()
				b.assignPatDefName(name, value)
			}
		}
		return
	}
	if pattern := pat.Pattern2(); pattern != nil {
		b.bindPattern(pattern, value)
	}
}

func (b *singleFileBuilder) assignPatDefName(name string, value ssa.Value) {
	if b.inFunction {
		b.AssignVariable(b.CreateLocalVariable(name), value)
		return
	}
	b.AssignVariable(b.CreateVariable(name), value)
	b.GetProgram().SetExportValue(name, value)
	if b.classFields == nil {
		b.AddGlobalVariable(name, func() ssa.Value { return value })
	}
	if b.classFields != nil {
		// TODO(ssa-scala): class fields are copied into each method; writes do not propagate back to other methods.
		b.classFields[name] = value
	}
}

func (b *singleFileBuilder) visitDefDef(raw scalaparser.IDefDefContext) {
	name, fn := b.buildDefDef(raw, nil)
	if fn == nil {
		return
	}
	if b.inFunction {
		b.AssignVariable(b.CreateLocalVariable(name), fn)
		return
	}
	b.AssignVariable(b.CreateVariable(name), fn)
	b.GetProgram().SetExportValue(name, fn)
	if b.definition(raw) == nil {
		b.AddGlobalVariable(name, func() ssa.Value { return fn })
	}
}

func (b *singleFileBuilder) buildDefDef(raw scalaparser.IDefDefContext, extension *extensionMethod) (string, *ssa.Function) {
	def, ok := raw.(*scalaparser.DefDefContext)
	if !ok || def == nil || def.DefSig() == nil {
		return "", nil
	}
	sig, ok := def.DefSig().(*scalaparser.DefSigContext)
	if !ok || sig == nil || sig.Id() == nil {
		return "", nil
	}
	name := sig.Id().GetText()
	restore := b.SetRange(def)
	defer restore()
	var fn *ssa.Function
	if extension != nil {
		fn = extension.fn
	} else if declared := b.definition(raw); declared != nil {
		fn = declared
	} else {
		fn = b.NewFunc(name)
	}
	previous := b.FunctionBuilder
	defer b.enterFunction()()
	b.FunctionBuilder = b.PushFunction(fn)
	b.LoadGlobalVariable()
	for fieldName, fieldValue := range b.classFields {
		b.AssignVariable(b.CreateVariable(fieldName), fieldValue)
	}
	if b.symbols != nil && extension == nil {
		b.symbols.RLock()
		layout := b.symbols.receivers[fn]
		b.symbols.RUnlock()
		if layout != nil {
			self := b.NewParam("this")
			self.SetType(layout.typ)
			for _, group := range layout.clauses {
				for _, name := range group {
					if layout.visible[name] {
						v := b.ReadMemberCallValue(self, b.EmitConstInst(name))
						b.AssignVariable(b.CreateLocalVariable(name), v)
					}
				}
			}
		}
	}
	if extension != nil {
		b.addParameter(extension.receiver)
	}
	if clauses := sig.DefParamClauses(); clauses != nil {
		b.addDefParamClauses(clauses)
	}
	if def.MacroImpl() != nil {
		b.unsupported("Scala 2 macro expansion")
	} else if def.Expr() != nil {
		if value := b.visitExprValue(def.Expr()); value != nil {
			b.EmitReturn([]ssa.Value{value})
		}
	} else if def.Block() != nil {
		if value := b.visitBlockResult(def.Block()); value != nil {
			b.EmitReturn([]ssa.Value{value})
		}
	}
	b.Finish()
	b.FunctionBuilder = b.PopFunction()
	b.FunctionBuilder = previous
	return name, fn
}

func (b *singleFileBuilder) addDefParamClauses(raw scalaparser.IDefParamClausesContext) {
	clauses, ok := raw.(*scalaparser.DefParamClausesContext)
	if !ok || clauses == nil {
		return
	}
	for _, rawClause := range clauses.AllDefParamClause() {
		clause, ok := rawClause.(*scalaparser.DefParamClauseContext)
		if !ok || clause == nil || clause.DefTermParamClause() == nil {
			continue
		}
		term, ok := clause.DefTermParamClause().(*scalaparser.DefTermParamClauseContext)
		if !ok || term == nil || term.DefTermParams() == nil {
			continue
		}
		params, ok := term.DefTermParams().(*scalaparser.DefTermParamsContext)
		if !ok || params == nil {
			continue
		}
		for _, rawParam := range params.AllDefTermParam() {
			param, ok := rawParam.(*scalaparser.DefTermParamContext)
			if !ok || param == nil || param.Param() == nil {
				continue
			}
			parameter, ok := param.Param().(*scalaparser.ParamContext)
			if !ok || parameter == nil || parameter.Id() == nil {
				continue
			}
			b.addParameter(parameter)
		}
	}
}

func (b *singleFileBuilder) visitTmplDef(raw scalaparser.ITmplDefContext) {
	tmpl, ok := raw.(*scalaparser.TmplDefContext)
	if !ok || tmpl == nil {
		return
	}
	previous := b.owner
	defer func() { b.owner = previous }()
	switch {
	case tmpl.ClassDef() != nil:
		b.buildDefaults(tmpl.ClassDef())
		b.owner = ""
		if class, ok := tmpl.ClassDef().(*scalaparser.ClassDefContext); ok && class != nil && class.Template() != nil {
			b.visitTemplate(class.Template())
		}
	case tmpl.ObjectDef() != nil:
		if object, ok := tmpl.ObjectDef().(*scalaparser.ObjectDefContext); ok && object != nil && object.Template() != nil {
			if object.Id() != nil {
				prefix := b.owner
				if prefix == "" {
					prefix = b.pkg
				}
				b.owner = qualify(prefix, object.Id().GetText())
			}
			b.visitTemplate(object.Template())
		}
	case tmpl.EnumDef() != nil:
		b.visitEnum(tmpl.EnumDef())
	}
}

func (b *singleFileBuilder) visitTemplate(raw scalaparser.ITemplateContext) {
	template, ok := raw.(*scalaparser.TemplateContext)
	if !ok || template == nil || template.TemplateBody() == nil {
		return
	}
	body, ok := template.TemplateBody().(*scalaparser.TemplateBodyContext)
	if !ok || body == nil {
		return
	}
	old := b.inFunction
	b.inFunction = false
	defer func() { b.inFunction = old }()
	previousFields := b.classFields
	b.classFields = make(map[string]ssa.Value)
	defer func() { b.classFields = previousFields }()
	stats := body.AllTemplateStat()
	defer b.enterImports()()
	defer declareExtensions(b, stats)()
	for _, rawStat := range stats {
		b.visitTemplateStat(rawStat)
	}
}

func (b *singleFileBuilder) visitTemplateStat(stat scalaparser.ITemplateStatContext) {
	if stat == nil {
		return
	}
	if stat.ImportDecl() != nil {
		b.selectors.declare(stat.ImportDecl())
	} else if stat.Def_() != nil {
		b.visitDef(stat.Def_())
	} else if ext := stat.Extension_(); ext != nil {
		b.visitExtension(ext)
	} else if stat.Expr1() != nil {
		b.VisitExpr1(stat.Expr1())
	}
}

// Singleton cases are distinct objects. Parameterized cases occupy an
// ordinal too, but their constructors do not denote singleton values.
func (b *singleFileBuilder) visitEnum(def scalaparser.IEnumDefContext) {
	if def == nil || def.Id() == nil || def.EnumBody() == nil {
		return
	}
	restore := b.SetRange(def)
	defer restore()
	companion := b.EmitEmptyContainer()
	b.assignPatDefName(def.Id().GetText(), companion)
	previous := b.classFields
	b.classFields = make(map[string]ssa.Value)
	defer func() { b.classFields = previous }()
	var cases []ssa.Value
	ordinal := 0
	addCase := func(id scalaparser.IIdContext) {
		if id == nil {
			return
		}
		restore := b.SetRange(id)
		defer restore()
		value := b.EmitEmptyContainer()
		name := id.GetText()
		b.AssignVariable(b.CreateMemberCallVariable(companion, b.EmitConstInst(name)), value)
		b.AssignVariable(b.CreateMemberCallVariable(value, b.EmitConstInst("ordinal")), b.EmitConstInst(ordinal))
		cases = append(cases, value)
		b.classFields[name] = value
		ordinal++
	}
	stats := def.EnumBody().AllEnumStat()
	for _, stat := range stats {
		if b.IsStop() {
			return
		}
		variant := stat.EnumCase()
		if variant == nil {
			continue
		}
		if names := variant.Ids(); names != nil {
			for _, id := range names.AllId() {
				addCase(id)
			}
		} else if constr := variant.ClassConstr(); constr != nil && constr.GetText() != "" {
			ordinal++
		} else {
			addCase(variant.Id())
		}
	}
	// Compile each shared method once and attach it to the singleton
	// receivers. Do not publish an unqualified function in the outer scope.
	for _, stat := range stats {
		if b.IsStop() {
			return
		}
		member := stat.TemplateStat()
		if member == nil {
			continue
		}
		if d := member.Def_(); d != nil && d.DefDef() != nil {
			restore := b.SetRange(d)
			name, fn := b.buildDefDef(d.DefDef(), nil)
			if fn != nil {
				for _, receiver := range cases {
					b.AssignVariable(b.CreateMemberCallVariable(receiver, b.EmitConstInst(name)), fn)
				}
			}
			restore()
			continue
		}
		b.visitTemplateStat(member)
	}
}

func (b *singleFileBuilder) visitBlock(raw scalaparser.IBlockContext) {
	b.visitBlockResult(raw)
}

func (b *singleFileBuilder) visitBlockResult(raw scalaparser.IBlockContext) ssa.Value {
	block, ok := raw.(*scalaparser.BlockContext)
	if !ok || block == nil {
		return nil
	}
	if result := block.BlockResult(); result != nil && result.Block() != nil {
		body := func() ssa.Value { return b.visitBlockResult(result.Block()) }
		if params := result.FunParams(); params != nil {
			return b.lambda(params, body)
		}
		if id := result.Id(); id != nil {
			defer b.SetRange(id)()
			return b.lambdaWithNames([]string{id.GetText()}, body)
		}
	}
	return b.blockStatements(block.AllBlockStat())
}

func (b *singleFileBuilder) blockStatements(stats []scalaparser.IBlockStatContext) ssa.Value {
	b.blockDepth++
	defer func() { b.blockDepth-- }()
	var result ssa.Value
	defer b.enterImports()()
	defer declareExtensions(b, stats)()
	for index, rawStat := range stats {
		stat, ok := rawStat.(*scalaparser.BlockStatContext)
		if !ok || stat == nil {
			continue
		}
		if stat.ImportDecl() != nil {
			b.selectors.declare(stat.ImportDecl())
		} else if stat.Def_() != nil {
			b.visitDef(stat.Def_())
			result = nil
		} else if ext := stat.Extension_(); ext != nil {
			b.visitExtension(ext)
			result = nil
		} else if stat.Expr1() != nil {
			if index == len(stats)-1 && !b.suppressValueBlock {
				result = b.visitExpr1Value(stat.Expr1())
			} else {
				b.VisitExpr1(stat.Expr1())
				result = nil
			}
		}
	}
	return result
}

func (b *singleFileBuilder) enterFunction() func() {
	prev, depth := b.inFunction, b.blockDepth
	b.inFunction, b.blockDepth = true, 0
	return func() { b.inFunction, b.blockDepth = prev, depth }
}

func (b *singleFileBuilder) unsupported(message string) {
	file := ""
	if ed := b.GetEditor(); ed != nil {
		file = ed.GetUrl()
	}
	b.GetProgram().RecordCompileDiagnostic("unsupported", file, message)
}
