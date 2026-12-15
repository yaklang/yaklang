package go2ssa

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

type packagePlanKey struct{}
type importedSymbol struct{ pkg, member string }

// Use lexical references only to schedule bodies. Actual values are
// always obtained from the current SSA scope at the point of a call.
type packagePlan struct {
	imported     map[importedSymbol][]string
	building     bool
	dependencies map[string][]string
	mu           sync.Mutex
	writes       map[string]bool
	links        map[string][]string
	ready        map[string]bool
}

// Resolve a local address or reference alias through declarations. This
// marks only candidate fields. The SSA storage identity at a later read
// still decides whether a write can affect the package instance.
func packageOrigin(x ast.Expr, global func(*ast.Ident) bool) *ast.Ident {
	for x != nil {
		x = ast.Unparen(x)
		if addr, ok := x.(*ast.UnaryExpr); ok && addr.Op == token.AND {
			x = addr.X
			continue
		}
		id, ok := x.(*ast.Ident)
		if !ok {
			return nil
		}
		if global(id) {
			return id
		}
		if id.Obj == nil {
			return nil
		}
		var next ast.Expr
		switch def := id.Obj.Decl.(type) {
		case *ast.AssignStmt:
			if def.Tok == token.DEFINE && len(def.Lhs) == len(def.Rhs) {
				for i, lhs := range def.Lhs {
					if lhs, ok := lhs.(*ast.Ident); ok && lhs.Obj == id.Obj {
						next = def.Rhs[i]
						break
					}
				}
			}
		case *ast.ValueSpec:
			if len(def.Names) == len(def.Values) {
				for i, lhs := range def.Names {
					if lhs.Obj == id.Obj {
						next = def.Values[i]
						break
					}
				}
			}
		}
		if next == nil || next.Pos() >= id.Pos() {
			return nil
		}
		x = next
	}
	return nil
}

// The project pre-handler is serial. Collect declarations once per source,
// before any package body runs. Keep only the dependency names and write
// candidates. AST nodes and their source buffers can be reclaimed immediately.
func (b *astbuilder) collectWrites(p *ssa.Program, src string) {
	if len(src) == 0 {
		return
	}
	file, _ := parser.ParseFile(token.NewFileSet(), "", src, 0)
	if file == nil || file.Scope == nil {
		return
	}
	raw, ok := p.AnalysisCache.Load(packagePlanKey{})
	if !ok {
		raw, _ = p.AnalysisCache.LoadOrStore(packagePlanKey{}, &packagePlan{
			imported:     make(map[importedSymbol][]string),
			dependencies: make(map[string][]string),
			links:        make(map[string][]string),
			writes:       make(map[string]bool),
		})
	}
	plan := raw.(*packagePlan)
	plan.mu.Lock()
	defer plan.mu.Unlock()
	unresolved := make(map[*ast.Ident]bool, len(file.Unresolved))
	for _, id := range file.Unresolved {
		unresolved[id] = true
	}
	global := func(id *ast.Ident) bool {
		return id != nil && id.Name != "_" && (unresolved[id] || id.Obj != nil && id.Obj == file.Scope.Lookup(id.Name))
	}
	mark := func(x ast.Expr) {
		if x == nil {
			return
		}
		var keys []string
		for {
			sel, ok := ast.Unparen(x).(*ast.SelectorExpr)
			if !ok || sel.Sel == nil {
				break
			}
			keys = append(keys, strings.Clone(sel.Sel.Name))
			x = sel.X
		}
		if len(keys) > 0 {
			if id := packageOrigin(x, global); id != nil {
				name := strings.Clone(id.Name)
				plan.writes[name] = true
				slices.Reverse(keys)
				p.NotePackageWrite(name, keys...)
			}
			return
		}
		if id, ok := ast.Unparen(x).(*ast.Ident); ok && global(id) {
			name := strings.Clone(id.Name)
			p.NotePackageWrite(name)
			plan.writes[name] = true
		}
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Name == nil || fn.Name.Name == goInitFunctionName {
			continue
		}
		name := strings.Clone(fn.Name.Name)
		seen := make(map[string]bool)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				if x.Tok != token.DEFINE {
					for _, expr := range x.Lhs {
						mark(expr)
					}
				}
			case *ast.IncDecStmt:
				mark(x.X)
			case *ast.RangeStmt:
				if x.Tok == token.ASSIGN {
					mark(x.Key)
					mark(x.Value)
				}
			case *ast.SelectorExpr:
				if id, ok := ast.Unparen(x.X).(*ast.Ident); ok && unresolved[id] && x.Sel != nil {
					if info := b.importMap[id.Name]; info != nil {
						k := importedSymbol{info.Name, strings.Clone(x.Sel.Name)}
						plan.imported[k] = append(plan.imported[k], name)
					}
				}
			case *ast.Ident:
				if global(x) && !seen[x.Name] {
					seen[x.Name] = true
					n := strings.Clone(x.Name)
					plan.links[n] = append(plan.links[n], name)
					plan.dependencies[name] = append(plan.dependencies[name], n)
				}
			}
			return true
		})
	}
	plan.ready = nil
}

func (p *packagePlan) begin(lib *ssa.Program) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.building {
		return false
	}
	if p.ready == nil {
		p.index(lib)
	}
	p.building = true
	return true
}
func (p *packagePlan) end() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.building = false
}

// Walk the reverse reference graph once per package. Eagerly building
// unrelated functions would undo lazy body construction across the project.
func (p *packagePlan) index(lib *ssa.Program) {
	p.ready = make(map[string]bool)
	var todo []string
	for n := range p.writes {
		if lib.GlobalVariablesBlueprint != nil && lib.GlobalVariablesBlueprint.GetStaticMember(n) != nil {
			todo = append(todo, n)
		}
	}
	// Imported declarations are owned by another compile unit. Only
	// inspect published summaries and never invoke a foreign builder.
	for ref, callers := range p.imported {
		dep, _ := lib.GetApplication().GetLibrary(ref.pkg)
		if dep == nil || dep == lib || dep.ExportValue == nil {
			continue
		}
		value, ok := dep.ExportValue.Get(ref.member)
		if !ok {
			continue
		}
		if fn, ok := ssa.ToFunction(value); ok && fn.IsFinished() && len(fn.PackageInputs) != 0 {
			for _, caller := range callers {
				if !p.ready[caller] {
					p.ready[caller] = true
					todo = append(todo, caller)
				}
			}
		}
	}
	for len(todo) > 0 {
		name := todo[0]
		todo = todo[1:]
		for _, fn := range p.links[name] {
			if p.ready[fn] {
				continue
			}
			p.ready[fn] = true
			todo = append(todo, fn)
		}
	}
}

func (b *astbuilder) preparePackageCall(target ssa.Value, args []ssa.Value) {
	// The project initializer pass runs after declarations but before
	// the pre-handler flag is cleared.
	if b.PreHandler() && !b.Initializer {
		return
	}
	free, captured := ssa.ToFreeValue(target)
	if captured {
		target = free.GetDefault()
	}
	fn, ok := ssa.ToFunction(target)
	if !ok || fn.IsExtern() || fn == b.Function || fn.GetProgram() != b.GetProgram() {
		return
	}
	if captured && !fn.IsMethod() {
		// A function declaration captured before its body was built can
		// have a provisional signature without its parameter writes.
		defer func() {
			if fn.IsFinished() {
				free.SetType(fn.GetType())
			}
		}()
	}
	if fn.IsFinished() && len(args) == 0 {
		return
	}
	lib := b.GetProgram()
	raw, ok := lib.AnalysisCache.Load(packagePlanKey{})
	if !ok {
		return
	}
	plan := raw.(*packagePlan)
	if !plan.begin(lib) {
		return
	}
	defer plan.end()
	roots := make([]*ssa.Function, 0, 2)
	for _, arg := range args {
		cb, ok := ssa.ToFunction(arg)
		if !ok || cb == b.Function || cb.IsExtern() {
			continue
		}
		local := cb.GetProgram() == lib && plan.ready[cb.GetName()]
		if local || cb.IsFinished() && len(cb.PackageInputs) > 0 {
			roots = append(roots, cb)
		}
	}
	if !captured && len(roots) == 0 && !plan.ready[fn.GetName()] {
		return
	}
	plan.build(lib, b.Function, append(roots, fn))
}

// Build callees before their users without nesting Go builders along an
// unbounded call chain. No body on another compile-unit worker is entered.
func (plan *packagePlan) build(lib *ssa.Program, caller *ssa.Function, roots []*ssa.Function) {
	type item struct {
		f      *ssa.Function
		finish bool
	}
	seen := map[*ssa.Function]bool{caller: true}
	for _, root := range roots {
		stack := []item{{f: root}}
		for len(stack) != 0 {
			frame := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			cur := frame.f
			if cur == nil || cur.GetProgram() != lib || cur.IsFinished() || cur.IsExtern() {
				continue
			}
			if frame.finish {
				cur.LazyBuilder.Build()
				continue
			}
			if seen[cur] {
				continue
			}
			seen[cur] = true
			stack = append(stack, item{cur, true})
			for _, name := range plan.dependencies[cur.GetName()] {
				if plan.ready[name] {
					if dep, ok := lib.Funcs.Get(name); ok && !seen[dep] {
						stack = append(stack, item{f: dep})
					}
				}
			}
		}
	}
}
