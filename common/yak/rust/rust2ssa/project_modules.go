package rust2ssa

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Collect one module tree per source file during pre-handling. Keep it with
// this compilation so independent projects cannot resolve each other's paths.
// A module edge refers only to a source already selected by the compiler.
type projectModulesKey struct{}

type projectModules struct {
	mu    sync.Mutex
	files map[string]*moduleScope
	edges []moduleEdge
}

type moduleEdge struct {
	parent                  *moduleScope
	name, source, alternate string
}

func projectFor(prog *ssa.Program, create bool) *projectModules {
	if app := prog.GetApplication(); app != nil {
		prog = app
	}
	if x, ok := prog.AnalysisCache.Load(projectModulesKey{}); ok {
		return x.(*projectModules)
	}
	if !create {
		return nil
	}
	v, _ := prog.AnalysisCache.LoadOrStore(projectModulesKey{}, &projectModules{files: make(map[string]*moduleScope)})
	return v.(*projectModules)
}

func modulePath(editor *memedit.MemEditor) string {
	return path.Clean(filepath.ToSlash(editor.GetUrl()))
}

func (s *SSABuilder) PreHandlerProject(_ fi.FileSystem, raw ssa.FrontAST, fb *ssa.FunctionBuilder, editor *memedit.MemEditor) error {
	crate, ok := raw.(*rustparser.CrateContext)
	if !ok || crate == nil || editor == nil {
		return nil
	}
	previous := fb.GetEditor()
	fb.SetEditor(editor)
	defer fb.SetEditor(previous)
	file := modulePath(editor)
	dir := path.Dir(file)
	switch filename := path.Base(file); filename {
	case "main.rs", "lib.rs", "mod.rs":
	default:
		dir = path.Join(dir, strings.TrimSuffix(filename, path.Ext(filename)))
	}
	table := projectFor(fb.GetProgram(), true)
	table.mu.Lock()
	_, alreadyDeclared := table.files[file]
	table.mu.Unlock()
	if alreadyDeclared {
		return nil
	}
	b := &singleFileBuilder{FunctionBuilder: fb, dir: dir}
	root := b.declareModule(nil, crate.AllItem())
	table.mu.Lock()
	table.files[file] = root
	table.edges = append(table.edges, b.edges...)
	table.mu.Unlock()
	return nil
}

func (b *singleFileBuilder) registerModule(item rustparser.IItemContext, sub rustparser.IModuleContext, parent *moduleScope) {
	name := sub.Identifier().GetText()
	dir := path.Join(b.dir, strings.TrimPrefix(name, "r#"))
	if sub.SEMI() == nil {
		old := b.dir
		b.dir = dir
		parent.children[name] = b.declareModule(parent, sub.AllItem())
		b.dir = old
		return
	}
	// An unresolved declaration must still mask any unrelated short name.
	parent.children[name] = nil
	if b.dir == "" {
		return
	}
	edge := moduleEdge{parent: parent, name: name, source: dir + ".rs", alternate: path.Join(dir, "mod.rs")}
	for _, a := range item.AllOuterAttribute() {
		attr := a.Attr()
		if attr == nil || attr.SimplePath() == nil {
			continue
		}
		if attr.SimplePath().GetText() != "path" {
			continue
		}

		input := attr.AttrInput()
		if input == nil || input.LiteralExpression() == nil {
			return
		}
		target, err := strconv.Unquote(input.LiteralExpression().GetText())
		if err != nil || target == "" || path.IsAbs(target) {
			return
		}
		base := b.dir
		if parent.parent == nil {
			base = path.Dir(modulePath(b.GetEditor()))
		}
		edge.source = path.Join(base, target)
		edge.alternate = ""
	}
	b.edges = append(b.edges, edge)
}

func (s *SSABuilder) AfterPreHandlerProject(fb *ssa.FunctionBuilder) {
	s.PreHandlerBase.AfterPreHandlerProject(fb)
	table := projectFor(fb.GetProgram(), false)
	if table == nil {
		return
	}
	table.mu.Lock()
	defer table.mu.Unlock()
	edges := table.edges
	var remaining []moduleEdge
	for _, e := range edges {
		source := table.files[e.source]
		var alt *moduleScope
		if e.alternate != "" {
			alt = table.files[e.alternate]
		}
		if source != nil && alt != nil {
			if prev := e.parent.children[e.name]; prev != nil {
				e.parent.children[e.name] = nil
				if prev.parent == e.parent {
					prev.parent = nil
				}
			}
			continue
		}
		child := source
		if child == nil {
			child = alt
		}
		if child == nil {
			remaining = append(remaining, e)
			continue
		}
		if child.contains(e.parent) {
			continue
		}
		if e.parent.children[e.name] != child {
			e.parent.children[e.name] = child
			if child.parent != nil && child.parent != e.parent {
				child.shared = true
				child.parent = nil
			} else if !child.shared {
				child.parent = e.parent
			}
		}
		if e.alternate != "" {
			remaining = append(remaining, e)
		}
	}
	table.edges = remaining
}

func (scope *moduleScope) contains(child *moduleScope) bool {
	for ; child != nil; child = child.parent {
		if child == scope {
			return true
		}
	}
	return false
}
