package lua2ssa

import (
	"regexp"
	"sort"
	"strings"
	"sync"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	luaparser "github.com/yaklang/yaklang/common/yak/antlr4Lua/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Each project gets a new module index. Clearup runs between prehandling
// and lowering each batch, so this index must outlive the parser caches.
// Store only instruction IDs, never parse trees or pointers into prior IR.
type luaModules struct {
	units   map[string]string
	mu      sync.RWMutex
	exports map[string]int64
}

func (s *SSABuilder) PartitionCompileUnits(fs fi.FileSystem, files []string) []*ssa.CompileUnit {
	s.modules = nil
	sort.Strings(files)
	out := make([]*ssa.CompileUnit, 0, len(files))
	for _, filename := range files {
		// Chunks in one directory can import one another. Keep them on
		// the application builder but order them independently.
		u := &ssa.CompileUnit{
			Key:  "lua:" + ssa.NormalizeUnitPath(fs, filename),
			Path: ssa.UnitDir(fs, filename), Files: []string{filename},
			DeclaredLibrary: true,
		}
		if info, err := fs.Stat(filename); err == nil {
			u.Bytes = info.Size()
		}
		out = append(out, u)
	}
	return out
}

// This scan only schedules work. Binding a module requires an unshadowed
// require call with a literal name in the AST and an actual chunk return.
var literalRequire = regexp.MustCompile(`\brequire\s*\(?\s*["']([a-zA-Z0-9_./-]+)["']`)
var customLoader = regexp.MustCompile(`\bpackage\s*\.\s*(?:path|searchers|loaders)\s*=[^=]`)

func (s *SSABuilder) CompileUnitDependencies(fs fi.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
	if len(units) < 2 {
		return nil
	}
	m := &luaModules{units: make(map[string]string), exports: make(map[string]int64)}
	for _, u := range units {
		for _, f := range u.Files {
			name := ssa.NormalizeUnitPath(fs, f)
			if strings.HasSuffix(name, ".lua") {
				m.units[strings.TrimSuffix(name, ".lua")] = u.Key
			}
		}
	}
	var edges []ssa.UnitRef
	for _, u := range units {
		for _, f := range u.Files {
			raw := ssa.ReadUnitSource(fs, f)
			if customLoader.MatchString(raw) {
				return nil
			}
			for _, parts := range literalRequire.FindAllStringSubmatch(raw, -1) {
				if to := m.lookup(parts[1]); to != "" && to != u.Key {
					edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: "require", Raw: parts[1]})
				}
			}
		}
	}
	if len(edges) > 0 {
		s.modules = m
	}
	return ssa.DedupeUnitRefs(edges)
}

// Resolve only unambiguous project-relative names. Never read a module
// from the host's package.path or match by basename across directories.
func (m *luaModules) lookup(name string) string {
	p := strings.ReplaceAll(name, ".", "/")
	if p == "" || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") || strings.Contains(p, "//") {
		return ""
	}
	direct, init := m.units[p], m.units[p+"/init"]
	if direct != "" && init != "" {
		return ""
	}
	if direct != "" {
		return direct
	}
	return init
}

func (b *singleFileBuilder) publishModule(value ssa.Value) {
	if value == nil || value.GetId() <= 0 {
		return
	}
	key := b.GetProgram().CurrentCompileUnit()
	if key == "" {
		return
	}
	m := b.modules
	m.mu.Lock()
	m.exports[key] = value.GetId()
	m.mu.Unlock()
}

func (b *singleFileBuilder) requiredModule(args luaparser.IArgsContext) ssa.Value {
	m := b.modules
	if m == nil || args == nil {
		return nil
	}
	literal := args.String_()
	if list := args.Explist(); list != nil && len(list.AllExp()) == 1 {
		literal = list.Exp(0).String_()
	}
	if literal == nil {
		return nil
	}
	key := m.lookup(luaStringValue(literal.GetText()))
	if key == "" {
		return nil
	}
	m.mu.RLock()
	id := m.exports[key]
	m.mu.RUnlock()
	if id <= 0 {
		return nil
	}
	value, _ := b.Function.GetValueById(id)
	return value
}
