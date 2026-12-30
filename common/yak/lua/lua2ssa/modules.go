package lua2ssa

import (
	"regexp"
	"strings"
	"sync"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	luaparser "github.com/yaklang/yaklang/common/yak/antlr4Lua/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Each project gets a new module index. Clearup runs between prehandling
// and lowering each batch, so this index must outlive the parser caches.
// Store only instruction IDs, never parse trees or pointers into prior IR.
type luaModules struct {
	units   map[string]string
	mu      sync.RWMutex
	exports map[string]int64
}

// CompileCapabilities reports a complete static graph when literal calls are
// resolved; dynamic calls and runtime loader changes emit DynamicAll edges.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

var luaArgLitRe = regexp.MustCompile(`(?s)"(?:\\.|[^"\\\r\n])*"|'(?:\\.|[^'\\\r\n])*'|\[==\[[\s\S]*?\]==\]|\[=\[[\s\S]*?\]=\]|\[\[[\s\S]*?\]\]`)
var luaLongLiteralRe = regexp.MustCompile(`(?s)^\[\[(.*)\]\]$|^\[=\[(.*)\]=\]$|^\[==\[(.*)\]==\]$`)

func luaExtractArg(s string) []string {
	tok := luaArgLitRe.FindString(s)
	if tok == "" {
		return nil
	}
	return []string{decodeLuaLiteral(tok)}
}

func decodeLuaLiteral(raw string) string {
	if strings.HasPrefix(raw, "[") {
		if loc := luaLongLiteralRe.FindStringSubmatchIndex(raw); loc != nil {
			for group := 1; group <= 3; group++ {
				if loc[2*group] < 0 {
					continue
				}
				body := raw[loc[2*group]:loc[2*group+1]]
				if strings.HasPrefix(body, "\r\n") {
					body = body[2:]
				} else if strings.HasPrefix(body, "\n") {
					body = body[1:]
				}
				return body
			}
		}
	}
	return luaStringValue(raw)
}

const luaLitArg = `(?:"[^"\r\n]+"|'[^'\r\n]+'|\[=*\[[\s\S]*?\]=*\])`

func luaCallPattern(name string) string {
	return `(?:^|[^A-Za-z0-9_.:])` + name + `(?:[ \t]*\([ \t]*` + luaLitArg + `[ \t]*\)|[ \t]*` + luaLitArg + `)`
}

var luaCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:       "lua",
	Language:   ssaconfig.LUA,
	Extensions: []string{".lua"},
	Profile:    planscan.ProfileLua,
	Rules: []planscan.RuleSpec{
		{ID: 0, Role: planscan.RoleImport, EdgeKind: "require", DependencyOnly: true, Expr: luaCallPattern("require"), Extract: luaExtractArg},
		{ID: 1, Role: planscan.RoleImport, EdgeKind: "dofile", DependencyOnly: true, Expr: luaCallPattern("dofile"), Extract: luaExtractArg},
		{ID: 2, Role: planscan.RoleImport, EdgeKind: "loadfile", DependencyOnly: true, Expr: luaCallPattern("loadfile"), Extract: luaExtractArg},
		{ID: 3, Role: planscan.RoleDynamicFallback, DependencyOnly: true, Expr: `(?:^|[^A-Za-z0-9_.:])(?:require|dofile|loadfile)(?:[ \t]*\(|[ \t]+)`},
		{ID: 4, Role: planscan.RoleDynamicAll, DependencyOnly: true, Expr: `\bpackage\s*\.\s*(?:path|searchers|loaders)(?:\s*\[[^\]]*\])?\s*=[^=]`},
		// A local function declaration is not a call and must not trigger DynamicAll.
		{ID: 5, Role: planscan.RoleImport, DependencyOnly: true, Expr: `\bfunction[ \t]+(?:require|dofile|loadfile)\b[^\r\n]*`, Extract: func(string) []string { return nil }},
	},
	PartitionMode:   planscan.PartitionByFile,
	UnitKeyPrefix:   "lua:",
	DeclaredLibrary: true,
})

// PlanCompileUnits keeps each Lua chunk in its own unit and scans literal
// require/dofile/loadfile edges only when dependencies are requested.
func (s *SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	s.modules = nil
	return luaCompileUnitPlanner.PlanWithHooks(fs, files, opts, planscan.PlanHooks{ResolveExtra: s.luaResolveExtra})
}

func (s *SSABuilder) luaResolveExtra(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
	fileToKey := make(map[string]string, len(facts))
	m := &luaModules{units: make(map[string]string), exports: make(map[string]int64)}
	for _, u := range units {
		if u == nil {
			continue
		}
		for _, f := range u.Files {
			name := ssa.NormalizeUnitPath(fs, f)
			fileToKey[name] = u.Key
			if strings.HasSuffix(name, ".lua") {
				m.units[strings.TrimSuffix(name, ".lua")] = u.Key
			}
		}
	}
	var edges []ssa.UnitRef
	hasStaticRequire := false
	for _, u := range units {
		if u == nil {
			continue
		}
		for _, f := range u.Files {
			fact := facts[ssa.NormalizeUnitPath(fs, f)]
			if fact == nil {
				continue
			}
			for _, imp := range fact.Imports {
				switch imp.Kind {
				case "require":
					to := m.lookup(imp.Raw)
					if to == "" {
						to = resolveLuaFile(fs, fileToKey, f, imp.Raw)
					}
					if to != "" && to != u.Key {
						if m.lookup(imp.Raw) != "" {
							hasStaticRequire = true
						}
						edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: "require", Raw: imp.Raw})
					}
				case "dofile", "loadfile":
					if to := resolveLuaFile(fs, fileToKey, f, imp.Raw); to != "" && to != u.Key {
						edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: imp.Kind, Raw: imp.Raw})
					}
				}
			}
		}
	}
	if hasStaticRequire {
		s.modules = m
	}
	return edges
}

func resolveLuaFile(fs fi.FileSystem, fileToKey map[string]string, importerFile, raw string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return ""
	}
	for _, p := range []string{raw, fs.Join(ssa.UnitDir(fs, importerFile), raw)} {
		p = ssa.CleanUnitPath(fs, p)
		if key := fileToKey[ssa.NormalizeUnitPath(fs, p)]; key != "" {
			return key
		}
		if strings.EqualFold(fs.Ext(p), "") {
			if key := fileToKey[ssa.NormalizeUnitPath(fs, p+".lua")]; key != "" {
				return key
			}
		}
	}
	return ""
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
