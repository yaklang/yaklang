package kotlin2ssa

import (
	"strings"
	"sync"
	"sync/atomic"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	kotlinparser "github.com/yaklang/yaklang/common/yak/kotlin/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A declaration is keyed by its file and source offset. Retaining parse
// contexts here would keep token buffers alive across compilation units.
type symbolKey struct{}
type projectSymbols struct {
	sync.RWMutex
	files map[string]map[int]*declaration
	names map[string][]*declaration
	bases map[string][]string
}
type declaration struct {
	body         atomic.Pointer[functionBody]
	started      atomic.Bool
	fields       map[string]struct{}
	fn           *ssa.Function
	class        *ssa.Blueprint
	data         bool
	receiver     *declaration
	params       []parameter
	initializers []parameter
	members      map[string][]*declaration
	contexts     []contextParameter
	getter       bool
	unresolved   bool
}
type parameter struct {
	name      string
	field     bool
	defaultFn *ssa.Function
	arity     *int
}

func (s *SSABuilder) PreHandlerProject(_ fi.FileSystem, raw ssa.FrontAST, fb *ssa.FunctionBuilder, editor *memedit.MemEditor) error {
	file, ok := raw.(*kotlinparser.KotlinFileContext)
	if !ok || file == nil || editor == nil {
		return nil
	}
	prev := fb.GetEditor()
	fb.SetEditor(editor)
	defer fb.SetEditor(prev)
	b := &singleFileBuilder{FunctionBuilder: fb}
	b.indexFile(file)
	return nil
}

func qualified(pkg, name string) string {
	if pkg == "" {
		return name
	}
	return pkg + "." + name
}

func (b *singleFileBuilder) indexFile(file *kotlinparser.KotlinFileContext) {
	prog := b.GetProgram()
	if app := prog.GetApplication(); app != nil {
		prog = app
	}
	raw, ok := prog.AnalysisCache.Load(symbolKey{})
	if !ok {
		raw, _ = prog.AnalysisCache.LoadOrStore(symbolKey{}, &projectSymbols{files: make(map[string]map[int]*declaration), names: make(map[string][]*declaration)})
	}
	b.symbols = raw.(*projectSymbols)
	if h := file.PackageHeader(); h != nil && h.Identifier() != nil {
		b.pkg = h.Identifier().GetText()
	}
	path := ""
	if editor := b.GetEditor(); editor != nil {
		path = editor.GetUrl()
	}
	if b.aliases == nil {
		b.collectImports(file.ImportList())
	}
	b.symbols.Lock()
	defer b.symbols.Unlock()
	if defs, ok := b.symbols.files[path]; ok {
		b.defs = defs
		return
	}
	b.defs = make(map[int]*declaration)
	b.symbols.files[path] = b.defs
	if ed := b.GetEditor(); ed != nil {
		b.indexing = &sourceFile{editor: ed, pkg: b.pkg, aliases: b.aliases, stars: b.stars, defs: b.defs}
		defer func() { b.indexing = nil }()
	}
	for _, obj := range file.AllTopLevelObject() {
		d := obj.Declaration()
		if d == nil || b.IsStop() {
			continue
		}
		if fn := d.FunctionDeclaration(); fn != nil {
			b.declareFunction(fn, nil)
			continue
		}
		b.declareContextProperty(d.PropertyDeclaration(), nil)
		c := d.ClassDeclaration()
		if c == nil || c.SimpleIdentifier() == nil || c.GetStart() == nil {
			continue
		}
		name := qualified(b.pkg, c.SimpleIdentifier().GetText())
		if parents := b.superTypes(c); len(parents) > 0 {
			if b.symbols.bases == nil {
				b.symbols.bases = make(map[string][]string)
			}
			b.symbols.bases[name] = parents
		}
		if c.CLASS() == nil {
			continue
		}
		info := b.declareClass(c, name)
		b.symbols.names[name] = append(b.symbols.names[name], info)
	}
}

func (b *singleFileBuilder) declareClass(c kotlinparser.IClassDeclarationContext, name string) *declaration {
	info := &declaration{class: b.CreateBlueprint(name, c), members: make(map[string][]*declaration)}
	if mods := c.Modifiers(); mods != nil {
		for _, m := range mods.AllModifier() {
			if cls := m.ClassModifier(); cls != nil && cls.DATA() != nil {
				info.data = true
				break
			}
		}
	}
	b.defs[c.GetStart().GetStart()] = info
	if constructor := c.PrimaryConstructor(); constructor != nil && constructor.ClassParameters() != nil {
		for _, p := range constructor.ClassParameters().AllClassParameter() {
			if p.SimpleIdentifier() == nil {
				continue
			}
			param := parameter{name: p.SimpleIdentifier().GetText(), arity: callbackArity(p.Type_()), field: p.VAL() != nil || p.VAR() != nil}
			if p.Expression() != nil {
				restore := b.SetRange(p)
				param.defaultFn = b.NewFunc(name + "$default$" + param.name)
				restore()
			}
			info.params = append(info.params, param)
		}
	}
	if body := c.ClassBody(); body != nil && body.ClassMemberDeclarations() != nil {
		for _, m := range body.ClassMemberDeclarations().AllClassMemberDeclaration() {
			decl := m.Declaration()
			if decl == nil {
				continue
			}
			if fn := decl.FunctionDeclaration(); fn != nil {
				b.declareFunction(fn, info)
			} else if prop := decl.PropertyDeclaration(); prop != nil && prop.Getter() != nil {
				b.declareContextProperty(prop, info)
			} else if prop := decl.PropertyDeclaration(); prop != nil && prop.Getter() == nil {
				v := prop.VariableDeclaration()
				if v == nil || v.SimpleIdentifier() == nil {
					continue
				}
				field := v.SimpleIdentifier().GetText()
				if info.fields == nil {
					info.fields = make(map[string]struct{})
				}
				info.fields[field] = struct{}{}
				if len(info.params) == 0 || propertyInitializer(prop) == nil {
					continue
				}
				restore := b.SetRange(prop)
				init := b.NewFunc(name + "$init$" + field)
				restore()
				info.initializers = append(info.initializers, parameter{name: field, defaultFn: init, field: true})
			}
		}
	}
	return info
}

func (b *singleFileBuilder) declareContextProperty(prop kotlinparser.IPropertyDeclarationContext, owner *declaration) {
	if prop == nil || prop.GetStart() == nil || prop.Getter() == nil || prop.Getter().FunctionBody() == nil || prop.VariableDeclaration() == nil || prop.ReceiverType() != nil {
		return
	}
	id := prop.VariableDeclaration().SimpleIdentifier()
	params := b.contextParameters(prop.ExtensionModifiers())
	if id == nil || len(params) == 0 {
		return
	}
	name := id.GetText()
	restore := b.SetRange(prop)
	entry := &declaration{fn: b.NewFunc("get$" + name), receiver: owner, getter: true, contexts: params}
	restore()
	b.defs[prop.GetStart().GetStart()] = entry
	b.register(name, entry)
}

func (b *singleFileBuilder) declareFunction(f kotlinparser.IFunctionDeclarationContext, owner *declaration) {
	if f.SimpleIdentifier() == nil || f.GetStart() == nil || f.FunctionBody() == nil || f.ReceiverType() != nil {
		return
	}
	name := f.SimpleIdentifier().GetText()
	restore := b.SetRange(f)
	d := &declaration{fn: b.NewFunc(name), receiver: owner, contexts: b.contextParameters(f.ExtensionModifiers())}
	restore()
	if params := f.FunctionValueParameters(); params != nil {
		for _, slot := range params.AllFunctionValueParameter() {
			if p := slot.Parameter(); p != nil && p.SimpleIdentifier() != nil {
				item := parameter{name: p.SimpleIdentifier().GetText(), arity: callbackArity(p.Type_())}
				if slot.Expression() != nil {
					restore := b.SetRange(slot)
					item.defaultFn = b.NewFunc(name + "$default$" + item.name)
					restore()
				}
				d.params = append(d.params, item)
			}
		}
	}
	if b.indexing != nil && f.GetStop() != nil {
		start := f.GetStart()
		d.body.Store(&functionBody{file: b.indexing, start: start.GetStart(), end: f.GetStop().GetStop(), line: start.GetLine(), column: start.GetColumn()})
	}
	b.defs[f.GetStart().GetStart()] = d
	b.register(name, d)
}
func (b *singleFileBuilder) register(name string, d *declaration) {
	if owner := d.receiver; owner != nil {
		owner.members[name] = append(owner.members[name], d)
		return
	}
	key := qualified(b.pkg, name)
	b.symbols.names[key] = append(b.symbols.names[key], d)
}

func (b *singleFileBuilder) lookup(name string, receiver ssa.Value) *declaration {
	return b.lookupCall(name, receiver, nil)
}

func (b *singleFileBuilder) lookupCall(name string, receiver ssa.Value, call kotlinparser.ICallSuffixContext) *declaration {
	list := b.candidates(name, receiver)
	if len(list) == 1 {
		return list[0]
	}
	if len(list) > 1 && call != nil {
		return b.contextOverload(list, call)
	}
	return nil
}

// Take the candidate list before testing applicability. Resolving the
// types of context arguments can itself need the project symbol table.
func (b *singleFileBuilder) candidates(name string, receiver ssa.Value) []*declaration {
	if b.symbols == nil {
		return nil
	}
	if receiver != nil {
		owner := b.classOf(receiver)
		if owner == nil {
			return nil
		}
		return owner.members[name]
	}
	for cls := b.locals; cls != nil; cls = cls.parent {
		if cls.name == name || cls.info.class.Name == name {
			return []*declaration{cls.info}
		}
	}
	b.symbols.RLock()
	defer b.symbols.RUnlock()
	names := b.symbols.names
	if strings.Contains(name, ".") {
		return names[name]
	}
	if full, ok := b.aliases[name]; ok {
		return names[full]
	}
	if list, ok := names[qualified(b.pkg, name)]; ok {
		return list
	}
	var found []*declaration
	for _, pkg := range b.stars {
		list := names[qualified(pkg, name)]
		if len(list) == 0 {
			continue
		}
		if found != nil && found[0] != list[0] {
			return nil
		}
		found = list
	}
	return found
}

// Prefer a visible local binding, then an explicit import, the current
// package and finally a unique wildcard import. Never choose by suffix.
func (b *singleFileBuilder) pathTarget(postfix kotlinparser.IPostfixUnaryExpressionContext, suffixes []kotlinparser.IPostfixUnarySuffixContext) (*declaration, int) {
	if len(suffixes) == 0 || postfix.PrimaryExpression() == nil || postfix.PrimaryExpression().SimpleIdentifier() == nil {
		return nil, 0
	}
	name := postfix.PrimaryExpression().SimpleIdentifier().GetText()
	if value := b.PeekValueInThisFunction(name); value != nil {
		// LoadGlobalVariable may have copied an unrelated package's
		// function into scope. Never override a lexical binding.
		f, ok := ssa.ToFunction(value)
		if !ok || f.GetParent() == b.Function {
			return nil, 0
		}
	}
	for i, s := range suffixes {
		if s.CallSuffix() != nil {
			if b.self != nil && i == 0 {
				if target := b.lookupCall(name, b.self, s.CallSuffix()); target != nil {
					return target, i
				}
			}
			return b.lookupCall(name, nil, s.CallSuffix()), i
		}
		nav := s.NavigationSuffix()
		if nav == nil || nav.SimpleIdentifier() == nil || nav.MemberAccessOperator() == nil || nav.MemberAccessOperator().GetText() != "." {
			break
		}
		name += "." + nav.SimpleIdentifier().GetText()
	}
	return nil, 0
}

// Evaluate arguments in source order before applying their formal names.
// Resolve the slot before building callbacks, so their type information
// agrees with the arguments ultimately passed to the callee.
func (d *declaration) argumentSlot(call kotlinparser.ICallSuffixContext, i, count int) int {
	slot := i
	var name string
	if call.AnnotatedLambda() != nil && i == count-1 {
		slot = len(d.params) - 1
	} else if call.ValueArguments() != nil {
		actual := call.ValueArguments().ValueArgument(i)
		if actual == nil || actual.MULT() != nil {
			return -1
		}
		if actual.SimpleIdentifier() != nil && actual.ASSIGNMENT() != nil {
			slot = -1
			name = actual.SimpleIdentifier().GetText()
			for j, p := range d.params {
				if p.name == name {
					slot = j
					break
				}
			}
		}
	}
	// Context arguments may only be passed by name. Keep them after
	// the positional formals so a trailing lambda never moves their slots.
	if slot < 0 && name != "" {
		for j, p := range d.contexts {
			if name == p.name && name != "_" {
				slot = len(d.params) + j
				break
			}
		}
	} else if slot >= len(d.params) {
		return -1
	}
	return slot
}

func (b *singleFileBuilder) invoke(d *declaration, receiver ssa.Value, call kotlinparser.ICallSuffixContext, args []ssa.Value) ssa.Value {
	if d.unresolved {
		return b.EmitCall(b.NewCall(b.EmitUndefined("$ambiguous"), args))
	}
	bound := make([]ssa.Value, len(d.params)+len(d.contexts))
	if len(args) > len(bound) {
		return nil
	}
	for i, arg := range args {
		slot := d.argumentSlot(call, i, len(args))
		if slot < 0 || bound[slot] != nil {
			return nil
		}
		bound[slot] = arg
	}
	// A data class copy uses the current properties of the receiver
	// for omitted arguments, including when the constructor has defaults.
	if d.class != nil && receiver != nil {
		if !d.data {
			return nil
		}
		for i, p := range d.params {
			if bound[i] == nil {
				bound[i] = b.ReadMemberCallValue(receiver, b.EmitConstInst(p.name))
			}
		}
	}
	for i, p := range d.params {
		if bound[i] == nil && p.defaultFn == nil {
			return nil
		}
	}
	if d.fn != nil {
		b.ensureFunction(d)
	}
	for i, p := range d.params {
		if bound[i] == nil {
			bound[i] = b.EmitCall(b.NewCall(p.defaultFn, bound[:i]))
		}
	}
	if d.fn != nil {
		b.fillContextArguments(d.contexts, bound[len(d.params):])
		if receiver != nil {
			bound = append([]ssa.Value{receiver}, bound...)
		}
		return b.EmitCall(b.NewCall(d.fn, bound))
	}
	obj := b.EmitEmptyContainer()
	obj.SetType(d.class)
	for i, p := range d.params {
		if p.field && bound[i] != nil {
			b.AssignVariable(b.CreateMemberCallVariable(obj, b.EmitConstInst(p.name)), bound[i])
		}
	}
	for _, p := range d.initializers {
		value := b.EmitCall(b.NewCall(p.defaultFn, bound))
		b.AssignVariable(b.CreateMemberCallVariable(obj, b.EmitConstInst(p.name)), value)
		bound = append(bound, value)
	}
	return obj
}

// Default arguments and property initializers execute for each call,
// in lexical order. Pass earlier values to a separate function so a
// declaration in a different file keeps its own names and ranges.
func (b *singleFileBuilder) buildInitializer(fn *ssa.Function, params []parameter, expr kotlinparser.IExpressionContext) {
	if fn == nil || expr == nil {
		return
	}
	b.FunctionBuilder = b.PushFunction(fn)
	for _, p := range params {
		b.NewParam(p.name)
	}
	if value := b.VisitExpression(expr); value != nil {
		b.EmitReturn([]ssa.Value{value})
	}
	b.Finish()
	b.FunctionBuilder = b.PopFunction()
}

func (b *singleFileBuilder) buildClassDefaults(c kotlinparser.IClassDeclarationContext) *declaration {
	if c.GetStart() == nil {
		return nil
	}
	d := b.defs[c.GetStart().GetStart()]
	if d == nil || c.PrimaryConstructor() == nil || c.PrimaryConstructor().ClassParameters() == nil {
		return d
	}
	for i, p := range c.PrimaryConstructor().ClassParameters().AllClassParameter() {
		if i < len(d.params) {
			b.buildInitializer(d.params[i].defaultFn, d.params[:i], p.Expression())
		}
	}
	return d
}
