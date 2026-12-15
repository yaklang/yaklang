package scala2ssa

import (
	"slices"
	"strings"
	"sync"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	scalaparser "github.com/yaklang/yaklang/common/yak/scala/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Definitions in an object can refer to later members or to methods in
// another file. Keep signatures in the application, not on the language
// builder, and use source offsets to reconnect bodies without keeping ASTs.
type objectIndexKey struct{}
type objectIndex struct {
	sync.RWMutex
	files     map[string]map[int]*ssa.Function
	methods   map[string][]objectMethod
	objects   map[string]bool
	classes   map[string]*classLayout
	receivers map[*ssa.Function]*classLayout
}

type objectMethod struct {
	fn         *ssa.Function
	clauses    [][]string
	restricted bool
	sequence   bool
	primitive  string
}

func indexFor(program *ssa.Program) *objectIndex {
	if app := program.GetApplication(); app != nil {
		program = app
	}
	if p, ok := program.AnalysisCache.Load(objectIndexKey{}); ok {
		return p.(*objectIndex)
	}
	p, _ := program.AnalysisCache.LoadOrStore(objectIndexKey{}, &objectIndex{
		files:   make(map[string]map[int]*ssa.Function),
		methods: make(map[string][]objectMethod),
		objects: make(map[string]bool),
		classes: make(map[string]*classLayout), receivers: make(map[*ssa.Function]*classLayout),
	})
	return p.(*objectIndex)
}

func (s *SSABuilder) PreHandlerProject(_ fi.FileSystem, raw ssa.FrontAST, fb *ssa.FunctionBuilder, editor *memedit.MemEditor) error {
	unit, ok := raw.(scalaparser.ICompilationUnitContext)
	if !ok || unit == nil || editor == nil {
		return nil
	}
	prev := fb.GetEditor()
	fb.SetEditor(editor)
	defer fb.SetEditor(prev)
	b := &singleFileBuilder{FunctionBuilder: fb}
	b.indexUnit(unit)
	return nil
}

func qualify(scope, name string) string {
	if scope == "" {
		return name
	}
	return scope + "." + name
}

func (b *singleFileBuilder) indexUnit(unit scalaparser.ICompilationUnitContext) {
	b.symbols = indexFor(b.GetProgram())
	for _, id := range unit.AllQualId() {
		b.pkg = qualify(b.pkg, id.GetText())
	}
	file := ""
	if e := b.GetEditor(); e != nil {
		file = e.GetUrl()
	}
	b.symbols.Lock()
	defer b.symbols.Unlock()
	if defs, ok := b.symbols.files[file]; ok {
		b.definitions = defs
		return
	}
	b.definitions = make(map[int]*ssa.Function)
	b.symbols.files[file] = b.definitions
	if unit.TopStats() != nil {
		b.declareStats(b.pkg, unit.TopStats())
	}
}

func (b *singleFileBuilder) declareStats(pkg string, top scalaparser.ITopStatsContext) {
	for _, stat := range top.AllTopStat() {
		if child := stat.Packaging(); child != nil && child.QualId() != nil && child.TopStats() != nil {
			b.declareStats(qualify(pkg, child.QualId().GetText()), child.TopStats())
		} else {
			b.declareTemplate(pkg, stat.Def_())
		}
	}
}

func (b *singleFileBuilder) declareTemplate(prefix string, d scalaparser.IDef_Context) {
	if d == nil || d.TmplDef() == nil {
		return
	}
	if c := d.TmplDef().ClassDef(); c != nil && d.TmplDef().CLASS() != nil && c.Id() != nil {
		name := qualify(prefix, c.Id().GetText())
		if _, dup := b.symbols.classes[name]; dup {
			b.symbols.classes[name] = nil
		} else {
			bp := b.CreateBlueprint(name, c)
			b.GetProgram().SetExportType(name, bp)
			layout := b.layoutFor(name, c, d.TmplDef().CASE() != nil)
			layout.typ = bp
			b.symbols.classes[name] = layout
			if t := c.Template(); t != nil && t.TemplateBody() != nil {
				b.declareMethods(name, t.TemplateBody(), layout)
			}
		}
		return
	}
	obj := d.TmplDef().ObjectDef()
	if obj == nil || obj.Id() == nil {
		return
	}
	owner := qualify(prefix, obj.Id().GetText())
	_, duplicate := b.symbols.objects[owner]
	b.symbols.objects[owner] = !duplicate
	if obj.Template() == nil || obj.Template().TemplateBody() == nil {
		return
	}
	b.declareMethods(owner, obj.Template().TemplateBody(), nil)
}

func (b *singleFileBuilder) declareMethods(owner string, body scalaparser.ITemplateBodyContext, instance *classLayout) {
	for _, stat := range body.AllTemplateStat() {
		if b.IsStop() {
			return
		}
		def := stat.Def_()
		if def == nil {
			continue
		}
		if def.TmplDef() != nil {
			if instance == nil {
				b.declareTemplate(owner, def)
			}
			continue
		}
		method := def.DefDef()
		if method == nil || method.GetStart() == nil || method.DefSig() == nil || method.DefSig().Id() == nil || method.Expr() == nil && method.Block() == nil {
			continue
		}
		sig := method.DefSig()
		name := sig.Id().GetText()
		restore := b.SetRange(method)
		entry := objectMethod{fn: b.NewFunc(name)}
		if t := method.Type_(); t != nil {
			text := t.GetText()
			entry.sequence = sequenceType(text)
			entry.primitive = primitiveName(text)
		}
		restore()
		for _, mod := range stat.AllModifier() {
			if mod.AccessModifier() != nil {
				entry.restricted = true
			}
		}
		if params := sig.DefParamClauses(); params != nil {
			for _, clause := range params.AllDefParamClause() {
				term := clause.DefTermParamClause()
				if term == nil {
					continue
				}
				var names []string
				if term.DefTermParams() != nil {
					for _, param := range term.DefTermParams().AllDefTermParam() {
						if p := param.Param(); p != nil && p.Id() != nil {
							names = append(names, p.Id().GetText())
						}
					}
				}
				entry.clauses = append(entry.clauses, names)
			}
		}
		b.definitions[method.GetStart().GetStart()] = entry.fn
		if instance != nil {
			if instance.methods == nil {
				instance.methods = make(map[string][]objectMethod)
			}
			instance.methods[name] = append(instance.methods[name], entry)
			b.symbols.receivers[entry.fn] = instance
			continue
		}
		key := qualify(owner, name)
		b.symbols.methods[key] = append(b.symbols.methods[key], entry)
	}
}

func (b *singleFileBuilder) definition(def scalaparser.IDefDefContext) *ssa.Function {
	if def.GetStart() == nil {
		return nil
	}
	return b.definitions[def.GetStart().GetStart()]
}

func unappliedMethod(rest []scalaparser.ISimpleExprSuffixContext) bool {
	return len(rest) == 0 || len(rest) == 1 && rest[0].TypeArgs() != nil
}

// Access from a term always uses the lexical owner or an explicit name.
// An ambiguous overload is left to the usual dynamic call lowering.
func (b *singleFileBuilder) lookupMethod(full string, rest []scalaparser.ISimpleExprSuffixContext) (objectMethod, bool) {
	i := strings.LastIndexByte(full, '.')
	if i < 0 {
		return objectMethod{}, false
	}
	owner := full[:i]
	if !b.symbols.objects[owner] {
		return objectMethod{}, false
	}
	return b.selectMethod(owner, b.symbols.methods[full], rest)
}

func (b *singleFileBuilder) instanceMethod(value ssa.Value, name string, rest []scalaparser.ISimpleExprSuffixContext) (objectMethod, bool) {
	if b.symbols == nil || value == nil {
		return objectMethod{}, false
	}
	bp, ok := ssa.ToBluePrintType(value.GetType())
	if !ok || bp.Container() == value {
		return objectMethod{}, false
	}
	b.symbols.RLock()
	defer b.symbols.RUnlock()
	layout := b.symbols.classes[bp.Name]
	if layout == nil || layout.typ != bp {
		return objectMethod{}, false
	}
	m, ok := b.selectMethod(bp.Name, layout.methods[name], rest)
	if !ok || len(m.clauses) != 0 && unappliedMethod(rest) {
		return objectMethod{}, false
	}
	return m, true
}

func (b *singleFileBuilder) selectMethod(owner string, choices []objectMethod, rest []scalaparser.ISimpleExprSuffixContext) (objectMethod, bool) {
	// A method with parameters may be passed as a function value without
	// argument clauses. Select it only when the name is unambiguous.
	bare := unappliedMethod(rest)
	var result objectMethod
	for _, decl := range choices {
		if decl.restricted && owner != b.owner && !strings.HasPrefix(b.owner, owner+".") {
			continue
		}
		if !bare && !fitsClauses(decl.clauses, rest) {
			continue
		}
		if result.fn != nil {
			return objectMethod{}, false
		}
		result = decl
	}
	return result, result.fn != nil
}

func fitsClauses(clauses [][]string, rest []scalaparser.ISimpleExprSuffixContext) bool {
	for _, names := range clauses {
		for len(rest) > 0 && rest[0].TypeArgs() != nil {
			rest = rest[1:]
		}
		if len(rest) == 0 || rest[0].ArgumentExprs() == nil {
			return false
		}
		args := rest[0].ArgumentExprs()
		n := 0
		if args.BlockExpr() != nil {
			n = 1
		} else if par := args.ParArgumentExprs(); par != nil && par.ExprsInParens() != nil {
			n = len(par.ExprsInParens().AllExprInParens())
		}
		if n != len(names) {
			return false
		}
		rest = rest[1:]
	}
	return true
}

// Keep lexical bindings ahead of imported templates. Stop at the first
// application so that any subsequent selections operate on its result.
func (b *singleFileBuilder) templatePath(primary scalaparser.ISimpleExprPrimaryContext, suffixes []scalaparser.ISimpleExprSuffixContext) (string, int) {
	ref := primary.SimpleRef()
	if ref == nil || ref.SUPER() != nil || b.symbols == nil {
		return "", 0
	}
	var path strings.Builder
	switch ids := ref.AllId(); {
	case ref.THIS() != nil && len(ids) == 0:
		path.WriteString("this")
	case ref.THIS() == nil && len(ids) == 1:
		first := ids[0].GetText()
		if b.PeekValueInThisFunction(first) != nil {
			return "", 0
		}
		path.WriteString(first)
	default:
		return "", 0
	}
	i := 0
	for i < len(suffixes) && suffixes[i].DOT() != nil && suffixes[i].Id() != nil {
		path.WriteByte('.')
		path.WriteString(suffixes[i].Id().GetText())
		i++
	}
	return path.String(), i
}

func (b *singleFileBuilder) methodTarget(name string, rest []scalaparser.ISimpleExprSuffixContext) objectMethod {
	if name == "" {
		return objectMethod{}
	}
	b.symbols.RLock()
	defer b.symbols.RUnlock()
	key := b.lookupName(name, func(key string) bool { return len(b.symbols.methods[key]) != 0 })
	m, _ := b.lookupMethod(key, rest)
	return m
}

func (b *singleFileBuilder) lowerMethodCall(m objectMethod, receiver ssa.Value, suffixes []scalaparser.ISimpleExprSuffixContext) (ssa.Value, []scalaparser.ISimpleExprSuffixContext) {
	if len(m.clauses) > 0 && unappliedMethod(suffixes) {
		return m.fn, nil
	}
	var args []ssa.Value
	if receiver != nil {
		args = append(args, receiver)
	}
	for _, names := range m.clauses {
		for len(suffixes) > 0 && suffixes[0].TypeArgs() != nil {
			suffixes = suffixes[1:]
		}
		clause := suffixes[0].ArgumentExprs()
		if par := clause.ParArgumentExprs(); par != nil {
			values := b.bindArguments(par, names)
			for i, v := range values {
				if v == nil {
					values[i] = b.EmitUndefined(names[i])
				}
			}
			args = append(args, values...)
		} else {
			args = append(args, b.visitArgumentExprs(clause)...)
		}
		suffixes = suffixes[1:]
	}
	result := b.applyCall(m.fn, args)
	// A use can precede the body. Keep the distinction between a
	// sequence application and an application of a returned function.
	if m.sequence && result != nil {
		if typ := result.GetType(); typ == nil || typ.GetTypeKind() == ssa.AnyTypeKind {
			result.SetType(ssa.NewSliceType(ssa.CreateAnyType()))
		}
	}
	if m.primitive != "" {
		b.recordShape(result, m.primitive, false)
	}
	return result, suffixes
}

// Evaluate in source order but bind a named argument to its formal, without
// treating the argument name as an assignment in the caller.
func (b *singleFileBuilder) bindArguments(par scalaparser.IParArgumentExprsContext, names []string) []ssa.Value {
	if par.ExprsInParens() == nil {
		return make([]ssa.Value, len(names))
	}
	items := par.ExprsInParens().AllExprInParens()
	values := make([]ssa.Value, max(len(items), len(names)))
	for i, item := range items {
		if expr := item.Expr(); expr != nil && expr.Expr1() != nil {
			assign := expr.Expr1()
			if assign.ASSIGN() != nil && assign.PostfixExpr() != nil && len(assign.AllExpr()) == 1 {
				if slot := slices.Index(names, assign.PostfixExpr().GetText()); slot >= 0 {
					values[slot] = b.visitExprValue(assign.Expr(0))
					continue
				}
			}
		}
		values[i] = b.visitExprInParens(item)
	}
	return values
}
