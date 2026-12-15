package php2ssa

import (
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

type functionKey string
type fileIncludesKey struct{}
type fileIncludes struct {
	mu       sync.Mutex
	programs []*ssa.Program
}

// Function and namespace lookup are ASCII case insensitive. Preserve
// non-ASCII bytes and the original names used in the IR.
func foldPHPName(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

// Traverse only dependencies actually selected by the include loader.
func (y *builder) noteInclude(p *ssa.Program) {
	if p == nil || p == y.GetProgram() {
		return
	}
	v, _ := y.GetProgram().AnalysisCache.LoadOrStore(fileIncludesKey{}, new(fileIncludes))
	files := v.(*fileIncludes)
	files.mu.Lock()
	defer files.mu.Unlock()
	for _, old := range files.programs {
		if p == old {
			return
		}
	}
	files.programs = append(files.programs, p)
}

func (f *fileIncludes) appendTo(queue []*ssa.Program) []*ssa.Program {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append(queue, f.programs...)
}

type namespaceKey string
type scriptKey struct{ dir, file string }

func (y *builder) currentScript() scriptKey {
	if e := y.GetEditor(); e != nil {
		return scriptKey{e.GetFolderPath(), e.GetIrSourceHash()}
	}
	return scriptKey{}
}

func (y *builder) registerFunction(name string, f *ssa.Function) {
	p := y.GetProgram()
	if p == nil || f == nil || name == "" {
		return
	}
	p.AnalysisCache.Store(functionKey(foldPHPName(name)), f)
	app := p.GetApplication()
	if app == nil {
		return
	}
	if p != app && p.PkgName == "" {
		if script := y.currentScript(); script.file != "" {
			app.AnalysisCache.Store(script, p)
		}
	}
	if p != app && p.PkgName != "" {
		app.AnalysisCache.Store(namespaceKey(foldPHPName(p.PkgName)), p)
	}
}

// Import aliases are lexical and never affect a callback string or
// an absolute name. A function import and a namespace prefix can have
// the same spelling.
type importKey struct {
	script   scriptKey
	name     string
	function bool
}

func (y *builder) importAlias(path []string, realName, alias string, function bool) {
	if alias == "" || realName == "" {
		return
	}
	name := strings.Join(path, `\`)
	if name != "" {
		name += `\`
	}
	y.GetProgram().AnalysisCache.Store(importKey{y.currentScript(), foldPHPName(alias), function}, name+realName)
}

func (y *builder) expandImport(name string) string {
	prefix, tail, qualified := strings.Cut(name, `\`)
	if prefix == "" || foldPHPName(prefix) == "namespace" {
		return name
	}
	key := importKey{y.currentScript(), foldPHPName(prefix), !qualified}
	if original, ok := y.GetProgram().AnalysisCache.Load(key); ok {
		resolved := `\` + original.(string)
		if qualified {
			resolved += `\` + tail
		}
		return resolved
	}
	return name
}

// PHP distinguishes direct names relative to the current namespace
// from callback strings, whose names always start at the global root.
func (y *builder) lookupNamedFunction(name string, dynamic bool) *ssa.Function {
	if name == "" {
		return nil
	}
	p := y.GetProgram()
	if p == nil {
		return nil
	}
	app := p.GetApplication()
	if app == nil {
		app = p
	}
	current := p.PkgName
	if p == app {
		current = ""
	}
	if !dynamic {
		name = y.expandImport(name)
	}
	absolute := strings.HasPrefix(name, "\\")
	member := strings.TrimPrefix(name, "\\")
	key := foldPHPName(member)

	if i := strings.LastIndexByte(key, '\\'); i >= 0 {
		pkg := strings.ReplaceAll(key[:i], "\\", ".")
		if !dynamic && !absolute {
			if pkg == "namespace" {
				pkg = foldPHPName(current)
			} else if x, ok := strings.CutPrefix(pkg, "namespace."); ok {
				pkg = x
				if current != "" {
					pkg = foldPHPName(current) + "." + pkg
				}
			} else if current != "" {
				pkg = foldPHPName(current) + "." + pkg
			}
		}
		key = key[i+1:]
		if pkg != "" {
			if lib, ok := app.AnalysisCache.Load(namespaceKey(pkg)); ok {
				if f, ok := lib.(*ssa.Program).AnalysisCache.Load(functionKey(key)); ok {
					return f.(*ssa.Function)
				}
			}
			return nil
		}
		absolute = true
	}
	if !absolute && !dynamic {
		if f, ok := p.AnalysisCache.Load(functionKey(key)); ok {
			return f.(*ssa.Function)
		}
		if f, ok := y.GetFunc(name, ""); ok {
			return f
		}
	}
	todo := []*ssa.Program{app}
	if current != "" {
		script := y.currentScript()

		if v, ok := app.AnalysisCache.Load(script); ok {
			todo = append(todo, v.(*ssa.Program))
		}
	}
	if p != app {
		if current == "" {
			todo = []*ssa.Program{p, app}
		} else if v, ok := p.AnalysisCache.Load(fileIncludesKey{}); ok {
			list := v.(*fileIncludes)
			todo = list.appendTo(todo)
		}
	}
	seen := map[*ssa.Program]bool{}
	for len(todo) > 0 {
		entry := todo[0]
		todo = todo[1:]
		if entry == nil || seen[entry] {
			continue
		}
		seen[entry] = true
		if v, ok := entry.AnalysisCache.Load(functionKey(key)); ok {
			return v.(*ssa.Function)
		}
		if v, ok := entry.AnalysisCache.Load(fileIncludesKey{}); ok {
			files := v.(*fileIncludes)
			todo = files.appendTo(todo)
		}
	}
	return nil
}
