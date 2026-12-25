package lua2ssa

import (
	"sort"
	"strings"
	"sync"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	luaparser "github.com/yaklang/yaklang/common/yak/antlr4Lua/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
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
	for _, u := range out {
		for _, f := range u.Files {
			src := ssa.ReadUnitSource(fs, f)
			facts := scanLuaModuleFacts(src)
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

type luaToken struct {
	kind byte // i identifier, s string literal (raw), p punctuation
	text string
}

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

func lexLua(src string) []luaToken {
	var tokens []luaToken
	for i := 0; i < len(src); {
		c := src[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		if c == '-' && i+1 < len(src) && src[i+1] == '-' {
			i += 2
			if eq, ok := isLuaLongBracketOpen(src, i); ok {
				close := "]" + strings.Repeat("=", eq) + "]"
				bodyStart := i + eq + 2
				if rel := strings.Index(src[bodyStart:], close); rel >= 0 {
					i = bodyStart + rel + len(close)
				} else {
					return tokens
				}
				continue
			}
			for i < len(src) && src[i] != '\n' {
				i++
			}
			continue
		}
		if c == '[' {
			if eq, ok := isLuaLongBracketOpen(src, i); ok {
				close := "]" + strings.Repeat("=", eq) + "]"
				start := i
				bodyStart := i + eq + 2
				if rel := strings.Index(src[bodyStart:], close); rel >= 0 {
					i = bodyStart + rel + len(close)
					tokens = append(tokens, luaToken{kind: 's', text: src[start:i]})
				} else {
					i = len(src)
					tokens = append(tokens, luaToken{kind: 's', text: src[start:]})
				}
				continue
			}
		}
		if c == '"' || c == '\'' {
			start := i
			quote := c
			i++
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == quote {
					i++
					break
				}
				i++
			}
			if i > len(src) {
				i = len(src)
			}
			tokens = append(tokens, luaToken{kind: 's', text: src[start:i]})
			continue
		}
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' {
			start := i
			i++
			for i < len(src) {
				b := src[i]
				if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' {
					i++
					continue
				}
				break
			}
			tokens = append(tokens, luaToken{kind: 'i', text: src[start:i]})
			continue
		}
		tokens = append(tokens, luaToken{kind: 'p', text: string(c)})
		i++
	}
	return tokens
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

func scanLuaModuleFacts(src string) luaModuleFacts {
	tokens := lexLua(src)
	var facts luaModuleFacts
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind != 'i' {
			continue
		}
		prevDot := i > 0 && tokens[i-1].kind == 'p' && (tokens[i-1].text == "." || tokens[i-1].text == ":")
		switch tok.text {
		case "package":
			if prevDot || i+3 >= len(tokens) {
				continue
			}
			if tokens[i+1].kind == 'p' && tokens[i+1].text == "." &&
				tokens[i+2].kind == 'i' && (tokens[i+2].text == "path" || tokens[i+2].text == "searchers" || tokens[i+2].text == "loaders") {
				j := i + 3
				if tokens[j].kind == 'p' && tokens[j].text == "[" {
					depth := 0
					for j < len(tokens) {
						if tokens[j].kind == 'p' && tokens[j].text == "[" {
							depth++
						} else if tokens[j].kind == 'p' && tokens[j].text == "]" {
							depth--
							if depth == 0 {
								j++
								break
							}
						}
						j++
					}
				}
				if j < len(tokens) && tokens[j].kind == 'p' && tokens[j].text == "=" &&
					!(j+1 < len(tokens) && tokens[j+1].kind == 'p' && tokens[j+1].text == "=") {
					facts.dynamic = true
				}
			}
		case "require", "dofile", "loadfile":
			if prevDot || (i > 0 && tokens[i-1].kind == 'i' && tokens[i-1].text == "function") {
				continue
			}
			literal := ""
			hasCall := false
			if i+1 < len(tokens) && tokens[i+1].kind == 's' {
				hasCall = true
				literal = decodeLuaLiteral(tokens[i+1].text)
				if i+2 < len(tokens) && tokens[i+2].kind == 'p' && tokens[i+2].text == "." {
					literal = ""
				}
			} else if i+1 < len(tokens) && tokens[i+1].kind == 'p' && tokens[i+1].text == "(" {
				hasCall = true
				if i+2 < len(tokens) && tokens[i+2].kind == 's' &&
					(i+3 >= len(tokens) || (tokens[i+3].kind == 'p' && tokens[i+3].text == ")")) {
					literal = decodeLuaLiteral(tokens[i+2].text)
				}
			}
			if !hasCall {
				continue
			}
			if literal == "" {
				facts.dynamic = true
				continue
			}
			switch tok.text {
			case "require":
				facts.requires = append(facts.requires, strings.Clone(literal))
			case "dofile":
				facts.dofiles = append(facts.dofiles, strings.Clone(literal))
			case "loadfile":
				facts.loadfiles = append(facts.loadfiles, strings.Clone(literal))
			}
		}
	}
	return facts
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
