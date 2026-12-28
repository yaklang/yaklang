package lua2ssa

import (
	"sort"
	"strings"
	"sync"

	"github.com/yaklang/minirehs"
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

// PlanCompileUnits keeps each Lua chunk in its own unit and scans literal
// require/dofile/loadfile edges only when dependencies are requested.
func (s *SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	s.modules = nil
	sort.Strings(files)
	out := make([]*ssa.CompileUnit, 0, len(files))
	fileToKey := make(map[string]string, len(files))
	for _, filename := range files {
		// Chunks in one directory can import one another. Keep them on
		// the application builder but order them independently.
		u := &ssa.CompileUnit{
			Key:  "lua:" + ssa.NormalizeUnitPath(fs, filename),
			Path: ssa.UnitDir(fs, filename), Files: []string{filename},
			Language: ssaconfig.LUA, DeclaredLibrary: true,
		}
		if info, err := fs.Stat(filename); err == nil {
			u.Bytes = info.Size()
		}
		out = append(out, u)
		fileToKey[ssa.NormalizeUnitPath(fs, filename)] = u.Key
	}
	if !opts.IncludeDependencies || len(out) == 0 {
		return out, nil
	}
	m := &luaModules{units: make(map[string]string), exports: make(map[string]int64)}
	for _, u := range out {
		for _, f := range u.Files {
			name := ssa.NormalizeUnitPath(fs, f)
			if strings.HasSuffix(name, ".lua") {
				m.units[strings.TrimSuffix(name, ".lua")] = u.Key
			}
		}
	}
	var edges []ssa.UnitRef
	hasStaticRequire := false
	session, err := planscan.OpenSession(luaPlanRules, luaPlanRules.Allowed(true))
	if err != nil {
		return out, nil
	}
	defer session.Close()
	for _, u := range out {
		for _, f := range u.Files {
			src := ssa.ReadUnitSource(fs, f)
			facts := scanLuaModuleFactsWithSession(session, []byte(src))
			for _, name := range facts.requires {
				if to := m.lookup(name); to != "" && to != u.Key {
					hasStaticRequire = true
					edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: "require", Raw: name})
				}
			}
			for _, item := range facts.dofiles {
				if to := resolveLuaFile(fs, fileToKey, f, item); to != "" && to != u.Key {
					edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: "dofile", Raw: item})
				}
			}
			for _, item := range facts.loadfiles {
				if to := resolveLuaFile(fs, fileToKey, f, item); to != "" && to != u.Key {
					edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: "loadfile", Raw: item})
				}
			}
			if facts.dynamic {
				edges = append(edges, ssa.UnitRef{From: u.Key, Kind: ssa.UnitRefKindDynamicAll, Raw: f})
			}
		}
	}
	edges = ssa.DedupeUnitRefs(edges)
	if hasStaticRequire {
		s.modules = m
	}
	return out, edges
}

func resolveLuaFile(fs fi.FileSystem, fileToKey map[string]string, importerFile, raw string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return ""
	}
	var candidates []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		p = ssa.CleanUnitPath(fs, p)
		candidates = append(candidates, p)
		if strings.EqualFold(fs.Ext(p), "") {
			candidates = append(candidates, p+".lua")
		}
	}
	add(raw)
	add(fs.Join(ssa.UnitDir(fs, importerFile), raw))
	for _, c := range candidates {
		if key := fileToKey[ssa.NormalizeUnitPath(fs, c)]; key != "" {
			return key
		}
	}
	return ""
}

type luaModuleFacts struct {
	requires  []string
	dofiles   []string
	loadfiles []string
	dynamic   bool
}

const (
	luaRulePackageMutation minirehs.PatternID = iota
	luaRuleRequire
	luaRuleDofile
	luaRuleLoadfile
)

var luaPlanRules = planscan.MustRuleSet("lua",
	planscan.Rule{
		ID:   luaRulePackageMutation,
		Expr: `\bpackage\s*\.\s*(?:path|searchers|loaders)(?:\s*\[[^\]]*\])?\s*=[^=]`,
	},
	planscan.Rule{
		ID:   luaRuleRequire,
		Expr: `\brequire\b`,
	},
	planscan.Rule{
		ID:   luaRuleDofile,
		Expr: `\bdofile\b`,
	},
	planscan.Rule{
		ID:   luaRuleLoadfile,
		Expr: `\bloadfile\b`,
	},
)

func isLuaLongBracketOpen(src string, i int) (int, bool) {
	if i >= len(src) || src[i] != '[' {
		return 0, false
	}
	j := i + 1
	for j < len(src) && src[j] == '=' {
		j++
	}
	if j < len(src) && src[j] == '[' {
		return j - i - 1, true
	}
	return 0, false
}

func luaLongBracketEndAt(src []byte, i int) (int, bool) {
	eq, ok := isLuaLongBracketOpen(string(src), i)
	if !ok {
		return i, false
	}
	start := i + eq + 2
	close := "]" + strings.Repeat("=", eq) + "]"
	if rel := strings.Index(string(src[start:]), close); rel >= 0 {
		return start + rel + len(close), true
	}
	return len(src), true
}

func decodeLuaLiteral(raw string) string {
	if len(raw) > 4 && raw[0] == '[' {
		if eq, ok := isLuaLongBracketOpen(raw, 0); ok {
			openLen := eq + 2
			close := "]" + strings.Repeat("=", eq) + "]"
			if body := strings.TrimSuffix(raw[openLen:], close); body != "" {
				if strings.HasPrefix(body, "\n") {
					body = body[1:]
				}
				if strings.HasPrefix(body, "\r\n") {
					body = body[2:]
				}
				return body
			}
			return ""
		}
	}
	return luaStringValue(raw)
}

func parseLuaLiteralAt(src []byte, i int) (string, int, bool) {
	if i >= len(src) {
		return "", i, false
	}
	switch src[i] {
	case '\'', '"':
		start := i
		quote := src[i]
		i++
		for i < len(src) {
			if src[i] == '\\' {
				i += 2
				continue
			}
			if src[i] == quote {
				i++
				return string(src[start:i]), i, true
			}
			i++
		}
		return string(src[start:i]), i, false
	case '[':
		if end, ok := luaLongBracketEndAt(src, i); ok {
			return string(src[i:end]), end, true
		}
	}
	return "", i, false
}

func luaPrevWord(masked []byte, offset int) string {
	i := offset - 1
	for i >= 0 && (masked[i] == ' ' || masked[i] == '\t' || masked[i] == '\r' || masked[i] == '\n') {
		i--
	}
	if i < 0 {
		return ""
	}
	if !(masked[i] == '_' || masked[i] >= 'a' && masked[i] <= 'z' || masked[i] >= 'A' && masked[i] <= 'Z' || masked[i] >= '0' && masked[i] <= '9') {
		return string(masked[i])
	}
	end := i + 1
	for i >= 0 && (masked[i] == '_' || masked[i] >= 'a' && masked[i] <= 'z' || masked[i] >= 'A' && masked[i] <= 'Z' || masked[i] >= '0' && masked[i] <= '9') {
		i--
	}
	return string(masked[i+1 : end])
}

func scanLuaModuleFactsWithSession(session *planscan.Session, src []byte) luaModuleFacts {
	var facts luaModuleFacts
	masked, matches, err := session.ScanSource(src, planscan.CommentFamilyLua, planscan.MaskConfig{})
	if err != nil {
		return facts
	}
	for _, m := range matches {
		word := string(src[m.From:m.To])
		if m.ID == luaRulePackageMutation {
			facts.dynamic = true
			continue
		}
		prev := luaPrevWord(masked, m.From)
		if prev == "." || prev == ":" || prev == "function" {
			continue
		}
		i := m.To
		for i < len(masked) && (masked[i] == ' ' || masked[i] == '\t' || masked[i] == '\r' || masked[i] == '\n') {
			i++
		}
		literal := ""
		hasCall := false
		switch {
		case i < len(masked) && masked[i] == '(':
			hasCall = true
			j := i + 1
			for j < len(masked) && (masked[j] == ' ' || masked[j] == '\t' || masked[j] == '\r' || masked[j] == '\n') {
				j++
			}
			if raw, end, ok := parseLuaLiteralAt(masked, j); ok {
				k := end
				for k < len(masked) && (masked[k] == ' ' || masked[k] == '\t' || masked[k] == '\r' || masked[k] == '\n') {
					k++
				}
				if k < len(masked) && masked[k] == ')' {
					literal = decodeLuaLiteral(raw)
				} else {
					literal = ""
				}
			}
		case i < len(masked) && (masked[i] == '\'' || masked[i] == '"' || masked[i] == '['):
			if raw, end, ok := parseLuaLiteralAt(masked, i); ok {
				hasCall = true
				k := end
				for k < len(masked) && (masked[k] == ' ' || masked[k] == '\t' || masked[k] == '\r' || masked[k] == '\n') {
					k++
				}
				if k < len(masked) && masked[k] == '.' {
					literal = ""
				} else {
					literal = decodeLuaLiteral(raw)
				}
			}
		}
		if !hasCall {
			continue
		}
		if literal == "" {
			facts.dynamic = true
			continue
		}
		switch m.ID {
		case luaRuleRequire:
			facts.requires = append(facts.requires, strings.Clone(literal))
		case luaRuleDofile:
			facts.dofiles = append(facts.dofiles, strings.Clone(literal))
		case luaRuleLoadfile:
			facts.loadfiles = append(facts.loadfiles, strings.Clone(literal))
		}
		_ = word
	}
	return facts
}

func scanLuaModuleFacts(src string) luaModuleFacts {
	session, err := planscan.OpenSession(luaPlanRules, luaPlanRules.Allowed(true))
	if err != nil {
		return luaModuleFacts{}
	}
	defer session.Close()
	return scanLuaModuleFactsWithSession(session, []byte(src))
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
