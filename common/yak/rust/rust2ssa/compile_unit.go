package rust2ssa

import (
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type rustToken struct {
	kind byte // 'i' identifier, 'p' punctuation, 's' string literal
	text string
}

type rustModDecl struct {
	name       string
	pathAttr   string
	inlinePath string
}

type rustFileScan struct {
	mods           []rustModDecl
	useRoots       []string
	crateRefs      []string
	dynamicInclude bool
}

func rustIdentStart(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

func rustIdentPart(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func skipRustString(src string, i int) (int, string) {
	start := i
	i++ // opening quote
	for i < len(src) {
		if src[i] == '\\' {
			i += 2
			continue
		}
		if src[i] == '"' {
			raw := src[start : i+1]
			if decoded, err := strconv.Unquote(raw); err == nil && len(decoded) <= 512 {
				return i + 1, decoded
			}
			if len(raw) <= 514 {
				return i + 1, raw[1 : len(raw)-1]
			}
			return i + 1, ""
		}
		i++
	}
	return len(src), ""
}

func rustRawStringStart(src string, i int) (hashes int, quoteAt int, ok bool) {
	j := i
	if j < len(src) && src[j] == 'b' {
		j++
	}
	if j >= len(src) || src[j] != 'r' {
		return 0, 0, false
	}
	j++
	for j < len(src) && src[j] == '#' {
		hashes++
		j++
	}
	if j < len(src) && src[j] == '"' {
		return hashes, j, true
	}
	return 0, 0, false
}

func isRustStringPrefix(src string, i int) bool {
	if _, _, ok := rustRawStringStart(src, i); ok {
		return true
	}
	return i < len(src) && src[i] == 'b' && i+1 < len(src) && src[i+1] == '"'
}

func skipRustRawString(src string, i int) (int, string, bool) {
	hashes, quoteAt, ok := rustRawStringStart(src, i)
	if !ok {
		return i, "", false
	}
	start := quoteAt + 1
	i = start
	for i < len(src) {
		if src[i] == '"' {
			k := i + 1
			for n := 0; n < hashes && k < len(src) && src[k] == '#'; n++ {
				k++
			}
			if k == i+1+hashes {
				content := src[start:i]
				if len(content) > 512 {
					content = ""
				}
				return k, content, true
			}
		}
		i++
	}
	return len(src), "", true
}

func lexRust(src string) []rustToken {
	var tokens []rustToken
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			i += 2
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			depth := 1
			for i < len(src) && depth > 0 {
				if i+1 < len(src) && src[i] == '/' && src[i+1] == '*' {
					depth++
					i += 2
					continue
				}
				if i+1 < len(src) && src[i] == '*' && src[i+1] == '/' {
					depth--
					i += 2
					continue
				}
				i++
			}
		case c == '"':
			var text string
			i, text = skipRustString(src, i)
			tokens = append(tokens, rustToken{kind: 's', text: text})
		case (c == 'r' || c == 'b') && isRustStringPrefix(src, i):
			if next, text, ok := skipRustRawString(src, i); ok {
				i = next
				tokens = append(tokens, rustToken{kind: 's', text: text})
				continue
			}
			if c == 'b' && i+1 < len(src) && src[i+1] == '"' {
				var text string
				i, text = skipRustString(src, i+1)
				tokens = append(tokens, rustToken{kind: 's', text: text})
				continue
			}
			i++
		case c == 'r' && i+1 < len(src) && src[i+1] == '#':
			// Handled by identifier case below.
			start := i
			i += 2
			for i < len(src) {
				r, size := utf8.DecodeRuneInString(src[i:])
				if !rustIdentPart(r) {
					break
				}
				i += size
			}
			tokens = append(tokens, rustToken{kind: 'i', text: src[start+2 : i]})
		case c == '\'':
			// Char literal or lifetime. Lifetimes are punctuation followed by an
			// identifier; char literals are skipped as one literal token.
			j := i + 1
			if j < len(src) && src[j] == '\\' {
				j += 2
				if j < len(src) && src[j] != '\'' {
					j++
				}
				if j < len(src) && src[j] == '\'' {
					i = j + 1
					tokens = append(tokens, rustToken{kind: 's'})
					continue
				}
			} else if j < len(src) {
				_, size := utf8.DecodeRuneInString(src[j:])
				if j+size < len(src) && src[j+size] == '\'' {
					i = j + size + 1
					tokens = append(tokens, rustToken{kind: 's'})
					continue
				}
			}
			tokens = append(tokens, rustToken{kind: 'p', text: "'"})
			i++
		default:
			r, size := utf8.DecodeRuneInString(src[i:])
			if rustIdentStart(r) {
				start := i
				if r == 'r' && i+1 < len(src) && src[i+1] == '#' {
					i += 2
				} else {
					i += size
				}
				for i < len(src) {
					r, size = utf8.DecodeRuneInString(src[i:])
					if !rustIdentPart(r) {
						break
					}
					i += size
				}
				text := src[start:i]
				text = strings.TrimPrefix(text, "r#")
				tokens = append(tokens, rustToken{kind: 'i', text: text})
				continue
			}
			if unicode.IsDigit(r) {
				i += size
				for i < len(src) {
					b := src[i]
					if (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || b == '.' {
						i++
						continue
					}
					break
				}
				tokens = append(tokens, rustToken{kind: 'p', text: "0"})
				continue
			}
			if c == ':' && i+1 < len(src) && src[i+1] == ':' {
				tokens = append(tokens, rustToken{kind: 'p', text: "::"})
				i += 2
				continue
			}
			if c == '=' && i+1 < len(src) && src[i+1] == '>' {
				tokens = append(tokens, rustToken{kind: 'p', text: "=>"})
				i += 2
				continue
			}
			tokens = append(tokens, rustToken{kind: 'p', text: string(r)})
			i += size
		}
	}
	return tokens
}

func parseRustModDecl(tokens []rustToken, i int) (string, bool, int) {
	if i >= len(tokens) || tokens[i].kind != 'i' {
		return "", false, i
	}
	name := tokens[i].text
	i++
	if i < len(tokens) && tokens[i].kind == 'p' && tokens[i].text == ";" {
		return name, true, i + 1
	}
	return name, false, i
}

func rustPathAttribute(inner []rustToken) string {
	for i := 0; i < len(inner); i++ {
		if inner[i].kind != 'i' || inner[i].text != "path" {
			continue
		}
		if i+2 < len(inner) && inner[i+1].kind == 'p' && inner[i+1].text == "=" && inner[i+2].kind == 's' {
			return inner[i+2].text
		}
	}
	return ""
}

func rustUseRoots(ts []rustToken) []string {
	// Trim optional whitespace surrogate tokens / leading `::` and trailing `;`.
	for len(ts) > 0 && ts[len(ts)-1].kind == 'p' && ts[len(ts)-1].text == ";" {
		ts = ts[:len(ts)-1]
	}
	var out []string
	appendUseItem := func(item []rustToken) {
		for len(item) > 0 && item[0].kind == 'p' && item[0].text == "::" {
			item = item[1:]
		}
		if len(item) == 0 {
			return
		}
		if item[0].kind == 'p' && item[0].text == "{" {
			// Grouped import list `use {a::x, b::y};`
			depth := 0
			end := len(item)
			for i, tok := range item {
				if tok.kind == 'p' && tok.text == "{" {
					depth++
				} else if tok.kind == 'p' && tok.text == "}" {
					depth--
					if depth == 0 {
						end = i
						break
					}
				}
			}
			if end > 1 {
				for _, root := range rustUseRoots(item[1:end]) {
					out = append(out, root)
				}
			}
			return
		}
		if item[0].kind == 'i' {
			out = append(out, item[0].text)
		}
	}
	// Split top-level commas.
	start, depth := 0, 0
	for i := 0; i < len(ts); i++ {
		tok := ts[i]
		if tok.kind == 'p' && tok.text == "{" {
			depth++
			continue
		}
		if tok.kind == 'p' && tok.text == "}" {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 && tok.kind == 'p' && tok.text == "," {
			appendUseItem(ts[start:i])
			start = i + 1
		}
	}
	if start < len(ts) {
		appendUseItem(ts[start:])
	}
	return out
}

func scanRustFile(src string) rustFileScan {
	tokens := lexRust(src)
	scan := rustFileScan{}
	pendingPath := ""
	var inlineModules []string
	var braceInline []string
	for i := 0; i < len(tokens); {
		tok := tokens[i]
		if tok.kind == 'p' && tok.text == "{" {
			braceInline = append(braceInline, "")
			i++
			continue
		}
		if tok.kind == 'p' && tok.text == "}" {
			if len(braceInline) > 0 {
				name := braceInline[len(braceInline)-1]
				braceInline = braceInline[:len(braceInline)-1]
				if name != "" && len(inlineModules) > 0 && inlineModules[len(inlineModules)-1] == name {
					inlineModules = inlineModules[:len(inlineModules)-1]
				}
			}
			i++
			continue
		}
		if tok.kind == 'p' && tok.text == "#" {
			j := i + 1
			if j < len(tokens) && tokens[j].kind == 'p' && tokens[j].text == "!" {
				j++
			}
			if j < len(tokens) && tokens[j].kind == 'p' && tokens[j].text == "[" {
				depth := 1
				k := j + 1
				var inner []rustToken
				for k < len(tokens) && depth > 0 {
					if tokens[k].kind == 'p' && tokens[k].text == "[" {
						depth++
					} else if tokens[k].kind == 'p' && tokens[k].text == "]" {
						depth--
						if depth == 0 {
							break
						}
					}
					if depth > 0 {
						inner = append(inner, tokens[k])
					}
					k++
				}
				if attrPath := rustPathAttribute(inner); attrPath != "" {
					pendingPath = attrPath
				}
				if k < len(tokens) {
					i = k + 1
				} else {
					i = len(tokens)
				}
				continue
			}
		}
		if tok.kind == 'i' && tok.text == "mod" {
			name, external, next := parseRustModDecl(tokens, i+1)
			if name != "" && external {
				scan.mods = append(scan.mods, rustModDecl{
					name:       name,
					pathAttr:   pendingPath,
					inlinePath: strings.Join(inlineModules, "/"),
				})
				pendingPath = ""
				i = next
				continue
			}
			if name != "" && next < len(tokens) && tokens[next].kind == 'p' && tokens[next].text == "{" {
				inlineModules = append(inlineModules, name)
				braceInline = append(braceInline, name)
				pendingPath = ""
				i = next + 1
				continue
			}
			pendingPath = ""
			i = next
			continue
		}
		if tok.kind == 'i' && tok.text == "use" {
			end := i + 1
			for end < len(tokens) && !(tokens[end].kind == 'p' && tokens[end].text == ";") {
				end++
			}
			scan.useRoots = append(scan.useRoots, rustUseRoots(tokens[i+1:end])...)
			if end < len(tokens) {
				i = end + 1
			} else {
				i = end
			}
			continue
		}
		if tok.kind == 'i' && tok.text == "extern" && i+2 < len(tokens) && tokens[i+1].kind == 'i' && tokens[i+1].text == "crate" && tokens[i+2].kind == 'i' {
			scan.useRoots = append(scan.useRoots, tokens[i+2].text)
			i += 3
			continue
		}
		if tok.kind == 'i' && tok.text == "include" && i+2 < len(tokens) && tokens[i+1].kind == 'p' && tokens[i+1].text == "!" && tokens[i+2].kind == 'p' && (tokens[i+2].text == "(" || tokens[i+2].text == "[") {
			scan.dynamicInclude = true
		}
		if tok.kind == 'i' && (tok.text == "crate" || tok.text == "super") && i+1 < len(tokens) && tokens[i+1].kind == 'p' && tokens[i+1].text == "::" {
			scan.crateRefs = append(scan.crateRefs, tok.text)
		}
		if pendingPath != "" && tok.kind == 'i' && tok.text != "pub" && tok.text != "unsafe" && tok.text != "async" && tok.text != "extern" && tok.text != "crate" && tok.text != "self" && tok.text != "super" {
			pendingPath = ""
		}
		i++
	}
	return scan
}

type cargoDependency struct {
	Path      string `toml:"path"`
	Package   string `toml:"package"`
	Workspace bool   `toml:"workspace"`
}

type cargoTarget struct {
	Name string `toml:"name"`
	Path string `toml:"path"`
}

type cargoManifest struct {
	Package struct {
		Name string `toml:"name"`
	} `toml:"package"`
	Workspace struct {
		Members      []string                  `toml:"members"`
		Dependencies map[string]toml.Primitive `toml:"dependencies"`
	} `toml:"workspace"`
	Lib struct {
		Name string `toml:"name"`
		Path string `toml:"path"`
	} `toml:"lib"`
	Bin []cargoTarget `toml:"bin"`
	// Dependencies maps include normal/dev/build dependency tables.
	Dependencies      map[string]toml.Primitive `toml:"dependencies"`
	DevDependencies   map[string]toml.Primitive `toml:"dev-dependencies"`
	BuildDependencies map[string]toml.Primitive `toml:"build-dependencies"`
	Target            map[string]struct {
		Dependencies      map[string]toml.Primitive `toml:"dependencies"`
		DevDependencies   map[string]toml.Primitive `toml:"dev-dependencies"`
		BuildDependencies map[string]toml.Primitive `toml:"build-dependencies"`
	} `toml:"target"`
}

type rustCrate struct {
	manifestDir string
	manifest    string
	packageName string // original package name
	crateName   string // normalized library/crate identifier
	rootFiles   []string
	rootUnits   map[string]bool
}

func normalizeRustCrateName(name string) string {
	return strings.ReplaceAll(strings.TrimSpace(name), "-", "_")
}

func rustJoin(base, rel string) string {
	rel = strings.ReplaceAll(rel, "\\", "/")
	if strings.HasPrefix(rel, "/") {
		p := path.Clean(rel)
		p = strings.TrimPrefix(p, "/")
		if p == "" {
			return "."
		}
		return p
	}
	if base == "" {
		base = "."
	}
	p := path.Clean(path.Join(base, rel))
	p = strings.TrimPrefix(p, "./")
	if p == "" {
		return "."
	}
	return p
}

func normalizeRustPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = path.Clean(p)
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return "."
	}
	return p
}

func rustModuleDir(file string) string {
	file = normalizeRustPath(file)
	base := path.Base(file)
	dir := path.Dir(file)
	if dir == "." {
		dir = ""
	}
	switch base {
	case "main.rs", "lib.rs", "mod.rs":
		if dir == "" {
			return "."
		}
		return dir
	default:
		stem := strings.TrimSuffix(base, path.Ext(base))
		if dir == "" {
			return stem
		}
		return path.Join(dir, stem)
	}
}

func rustManifestDependencyMaps(m cargoManifest) []map[string]toml.Primitive {
	maps := []map[string]toml.Primitive{m.Dependencies, m.DevDependencies, m.BuildDependencies, m.Workspace.Dependencies}
	for _, target := range m.Target {
		maps = append(maps, target.Dependencies, target.DevDependencies, target.BuildDependencies)
	}
	return maps
}

// CompileCapabilities keeps the first-stage Rust policy: Cargo/module/use edges
// improve ordering, but build.rs, cfg and proc-macros can still add source
// files outside this static graph, so entry reaching remains disabled.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{}
}

// PlanCompileUnits groups .rs files by directory and Cargo manifests into the
// resource:cargo unit. AST-only planning reads neither source nor Cargo.toml.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	sort.Strings(files)
	units := make(map[string]*ssa.CompileUnit)
	order := make([]*ssa.CompileUnit, 0)
	add := func(key, unitPath, file string) {
		unit := units[key]
		if unit == nil {
			unit = &ssa.CompileUnit{Key: key, Path: unitPath, Language: ssaconfig.RUST}
			units[key] = unit
			order = append(order, unit)
		}
		unit.Files = append(unit.Files, file)
		if info, err := fs.Stat(file); err == nil && info != nil {
			unit.Bytes += info.Size()
		}
	}
	fileToKey := make(map[string]string, len(files))
	var cargoFiles []string
	for _, file := range files {
		normalized := ssa.NormalizeUnitPath(fs, file)
		base := ssa.UnitBase(fs, file)
		if base == "Cargo.toml" {
			cargoFiles = append(cargoFiles, file)
			fileToKey[normalized] = "resource:cargo"
			continue
		}
		dir := ssa.UnitDir(fs, file)
		key := "dir:" + ssa.NormalizeUnitPath(fs, dir)
		fileToKey[normalized] = key
		add(key, dir, file)
	}
	if len(cargoFiles) > 0 {
		u := &ssa.CompileUnit{Key: "resource:cargo", Path: ".", Language: ssaconfig.RUST}
		for _, file := range cargoFiles {
			u.Files = append(u.Files, file)
			if info, err := fs.Stat(file); err == nil && info != nil {
				u.Bytes += info.Size()
			}
		}
		sort.Strings(u.Files)
		units[u.Key] = u
		order = append(order, u)
	}
	// Ensure stale entries are never reused and keep deterministic unit order.
	for _, unit := range order {
		sort.Strings(unit.Files)
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i].Key < order[j].Key })
	if !opts.IncludeDependencies || len(files) == 0 {
		return order, nil
	}
	return order, rustUnitDependencies(fs, order, cargoFiles, fileToKey)
}

func rustUnitDependencies(fs fi.FileSystem, units []*ssa.CompileUnit, cargoFiles []string, fileToKey map[string]string) []ssa.UnitRef {
	fileScans := make(map[string]rustFileScan)
	for file, key := range fileToKey {
		if key == "resource:cargo" || !strings.HasSuffix(strings.ToLower(file), ".rs") {
			continue
		}
		if src := ssa.ReadUnitSource(fs, file); src != "" || fs != nil {
			fileScans[file] = scanRustFile(src)
		}
	}
	// Parse each Cargo manifest once.
	manifests := make(map[string]cargoManifest)
	manifestMeta := make(map[string]toml.MetaData)
	crates := make([]*rustCrate, 0)
	crateByDir := make(map[string][]int)
	for _, file := range cargoFiles {
		normalized := ssa.NormalizeUnitPath(fs, file)
		src := ssa.ReadUnitSource(fs, file)
		var m cargoManifest
		md, err := toml.Decode(src, &m)
		if err != nil && src != "" {
			// Ignore malformed manifests for dependency planning.
		}
		manifests[normalized] = m
		manifestMeta[normalized] = md
		dir := ssa.UnitDir(fs, file)
		dir = normalizeRustPath(dir)
		if m.Package.Name == "" && m.Lib.Path == "" && len(m.Bin) == 0 {
			continue
		}
		idx := len(crates)
		name := m.Package.Name
		if name == "" {
			name = path.Base(dir)
			if name == "." || name == "" {
				name = "crate"
			}
		}
		libName := m.Lib.Name
		if libName == "" {
			libName = name
		}
		c := &rustCrate{
			manifestDir: dir,
			manifest:    normalized,
			packageName: name,
			crateName:   normalizeRustCrateName(libName),
			rootUnits:   make(map[string]bool),
		}
		addRoot := func(rel string) {
			target := rustJoin(dir, rel)
			if key := fileToKey[target]; key != "" && key != "resource:cargo" {
				c.rootFiles = appendUniqueRust(c.rootFiles, target)
				c.rootUnits[key] = true
			}
		}
		libPath := m.Lib.Path
		if libPath == "" {
			libPath = "src/lib.rs"
		}
		addRoot(libPath)
		for _, bin := range m.Bin {
			if bin.Path != "" {
				addRoot(bin.Path)
			}
		}
		if len(m.Bin) == 0 || true {
			addRoot("src/main.rs")
		}
		sort.Strings(c.rootFiles)
		crates = append(crates, c)
		crateByDir[dir] = append(crateByDir[dir], idx)
	}
	// Determine local path dependencies from manifests.
	globalCrateTargets := make(map[string]map[string]bool) // crate identifier -> root unit keys
	for _, c := range crates {
		for _, name := range []string{c.crateName, normalizeRustCrateName(c.packageName)} {
			if name == "" {
				continue
			}
			if globalCrateTargets[name] == nil {
				globalCrateTargets[name] = make(map[string]bool)
			}
			for key := range c.rootUnits {
				globalCrateTargets[name][key] = true
			}
		}
	}
	var edges []ssa.UnitRef
	addEdge := func(from, to, kind, raw string) {
		if from == "" || to == "" || from == to {
			return
		}
		edges = append(edges, ssa.UnitRef{From: from, To: to, Kind: kind, Raw: raw})
	}
	localDepTargets := make(map[int]map[string]map[string]bool)
	addLocalTarget := func(idx int, aliases []string, target *rustCrate, rawDep string, from *rustCrate) {
		for _, alias := range aliases {
			if alias == "" {
				continue
			}
			if localDepTargets[idx] == nil {
				localDepTargets[idx] = make(map[string]map[string]bool)
			}
			if localDepTargets[idx][alias] == nil {
				localDepTargets[idx][alias] = make(map[string]bool)
			}
			for key := range target.rootUnits {
				localDepTargets[idx][alias][key] = true
			}
		}
		for _, name := range aliases {
			if name != "" {
				globalCrateTargets[name] = mergeCrateTargets(globalCrateTargets[name], target.rootUnits)
			}
		}
		for fromKey := range from.rootUnits {
			for toKey := range target.rootUnits {
				addEdge(fromKey, toKey, "crate-dep", rawDep)
			}
		}
	}
	for idx, c := range crates {
		m := manifests[c.manifest]
		md := manifestMeta[c.manifest]
		for _, deps := range rustManifestDependencyMaps(m) {
			for depName, prim := range deps {
				var dep cargoDependency
				if err := md.PrimitiveDecode(prim, &dep); err != nil {
					continue
				}
				alias := normalizeRustCrateName(depName)
				if dep.Path == "" {
					if dep.Workspace {
						if targets, ok := resolveWorkspaceDependency(c.manifestDir, depName, manifests, manifestMeta, crates); ok {
							for _, targetIdx := range targets {
								target := crates[targetIdx]
								addLocalTarget(idx, []string{alias, target.crateName}, target, depName, c)
							}
						}
					}
					continue
				}
				depDir := normalizeRustPath(rustJoin(c.manifestDir, dep.Path))
				for _, targetIdx := range crateByDir[depDir] {
					target := crates[targetIdx]
					aliases := []string{alias, normalizeRustCrateName(dep.Package), target.crateName, normalizeRustCrateName(target.packageName)}
					addLocalTarget(idx, aliases, target, depName, c)
				}
			}
		}
	}
	// Index crate roots by owning manifest directory for file ownership.
	crateForFile := func(file string) *rustCrate {
		best := -1
		for i, c := range crates {
			dir := c.manifestDir
			if dir != "." && file != dir && !strings.HasPrefix(file, dir+"/") {
				continue
			}
			if best < 0 || len(c.manifestDir) > len(crates[best].manifestDir) {
				best = i
			}
		}
		if best < 0 {
			return nil
		}
		return crates[best]
	}
	// Fallback crate roots by directory paths when Cargo manifests are absent.
	fallbackRootByDir := make(map[string]string)
	for file, key := range fileToKey {
		if key == "resource:cargo" {
			continue
		}
		base := path.Base(file)
		if base == "main.rs" || base == "lib.rs" {
			dir := normalizeRustPath(path.Dir(file))
			fallbackRootByDir[dir] = key
		}
	}
	fallbackRootUnit := func(file string) string {
		dir := path.Dir(file)
		for {
			if key := fallbackRootByDir[normalizeRustPath(dir)]; key != "" {
				return key
			}
			if dir == "." || dir == "/" || dir == "" {
				return ""
			}
			dir = path.Dir(dir)
		}
	}
	rootUnitForFile := func(file string) string {
		if c := crateForFile(file); c != nil {
			units := sortedRustSet(c.rootUnits)
			if len(units) > 0 {
				return units[0]
			}
		}
		return fallbackRootUnit(file)
	}
	moduleTargetsByRoot := make(map[string]map[string]map[string]bool)
	for file, scan := range fileScans {
		sourceKey := fileToKey[file]
		if sourceKey == "" {
			continue
		}
		for _, mod := range scan.mods {
			modDir := rustModuleDir(file)
			if mod.inlinePath != "" {
				modDir = path.Join(modDir, mod.inlinePath)
			}
			var candidates []string
			if mod.pathAttr != "" {
				candidates = []string{
					rustJoin(modDir, mod.pathAttr),
					rustJoin(rustModuleDir(file), mod.pathAttr),
					rustJoin(path.Dir(file), mod.pathAttr),
				}
			} else {
				candidates = []string{
					path.Join(modDir, mod.name+".rs"),
					path.Join(modDir, mod.name, "mod.rs"),
				}
			}
			targetKey := ""
			for _, candidate := range candidates {
				if key := fileToKey[normalizeRustPath(candidate)]; key != "" && key != "resource:cargo" {
					targetKey = key
					break
				}
			}
			if targetKey == "" {
				continue
			}
			if targetKey != sourceKey {
				addEdge(sourceKey, targetKey, "mod", mod.name)
			}
			rootKey := rootUnitForFile(file)
			if rootKey != "" {
				if moduleTargetsByRoot[rootKey] == nil {
					moduleTargetsByRoot[rootKey] = make(map[string]map[string]bool)
				}
				if moduleTargetsByRoot[rootKey][mod.name] == nil {
					moduleTargetsByRoot[rootKey][mod.name] = make(map[string]bool)
				}
				moduleTargetsByRoot[rootKey][mod.name][targetKey] = true
			}
		}
	}
	// Scan use/crate refs for module and cross-crate dependencies.
	for file, scan := range fileScans {
		sourceKey := fileToKey[file]
		if sourceKey == "" {
			continue
		}
		crate := crateForFile(file)
		rootKey := rootUnitForFile(file)
		if rootKey == "" && crate != nil {
			for key := range crate.rootUnits {
				rootKey = key
				break
			}
		}
		if crate != nil {
			crateIdx := -1
			for i, candidate := range crates {
				if candidate == crate {
					crateIdx = i
					break
				}
			}
			for _, rootRef := range scan.useRoots {
				switch rootRef {
				case "self":
					continue
				case "crate", "super":
					if rootKey != "" {
						addEdge(sourceKey, rootKey, "module", rootRef)
					}
					continue
				}
				norm := normalizeRustCrateName(rootRef)
				if crateIdx >= 0 {
					if targets := localDepTargets[crateIdx][norm]; len(targets) > 0 {
						for _, to := range sortedRustSet(targets) {
							addEdge(sourceKey, to, "crate-dep", rootRef)
						}
						continue
					}
				}
				if targets := globalCrateTargets[norm]; len(targets) > 0 && len(crates) > 0 {
					// Only treat a name as another crate when it is not a
					// same-crate module declared from the crate root.
					if mods := moduleTargetsByRoot[rootKey]; mods != nil && len(mods[norm]) > 0 {
						for _, to := range sortedRustSet(mods[norm]) {
							addEdge(sourceKey, to, "module", rootRef)
						}
						continue
					}
					for _, to := range sortedRustSet(targets) {
						addEdge(sourceKey, to, "crate-dep", rootRef)
					}
					continue
				}
				if mods := moduleTargetsByRoot[rootKey]; mods != nil {
					for _, to := range sortedRustSet(mods[norm]) {
						addEdge(sourceKey, to, "module", rootRef)
					}
				}
			}
			for _, rootRef := range scan.crateRefs {
				if rootKey != "" {
					addEdge(sourceKey, rootKey, "module", rootRef)
				}
			}
		} else {
			for _, rootRef := range append(append([]string{}, scan.useRoots...), scan.crateRefs...) {
				switch rootRef {
				case "self":
					continue
				case "crate", "super":
					if rootKey != "" {
						addEdge(sourceKey, rootKey, "module", rootRef)
					}
					continue
				}
				norm := normalizeRustCrateName(rootRef)
				if targets := globalCrateTargets[norm]; len(targets) > 0 {
					for _, to := range sortedRustSet(targets) {
						addEdge(sourceKey, to, "crate-dep", rootRef)
					}
					continue
				}
				if mods := moduleTargetsByRoot[rootKey]; mods != nil {
					for _, to := range sortedRustSet(mods[norm]) {
						addEdge(sourceKey, to, "module", rootRef)
					}
				}
			}
		}
		if scan.dynamicInclude {
			edges = append(edges, ssa.UnitRef{From: sourceKey, Kind: ssa.UnitRefKindDynamicAll, Raw: file})
		}
	}
	return ssa.DedupeUnitRefs(edges)
}

func appendUniqueRust(list []string, value string) []string {
	for _, item := range list {
		if item == value {
			return list
		}
	}
	return append(list, value)
}

func sortedRustSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func mergeCrateTargets(dst, src map[string]bool) map[string]bool {
	if dst == nil {
		dst = make(map[string]bool)
	}
	for key := range src {
		dst[key] = true
	}
	return dst
}

func resolveWorkspaceDependency(dir, depName string, manifests map[string]cargoManifest, meta map[string]toml.MetaData, crates []*rustCrate) ([]int, bool) {
	// Walk upward to the nearest manifest with [workspace].
	cur := normalizeRustPath(dir)
	for {
		manifestPath := cur
		if manifestPath == "." {
			manifestPath = "Cargo.toml"
		} else {
			manifestPath = manifestPath + "/Cargo.toml"
		}
		if m, ok := manifests[manifestPath]; ok && len(m.Workspace.Dependencies) > 0 {
			prim, found := m.Workspace.Dependencies[depName]
			if !found {
				return nil, false
			}
			var dep cargoDependency
			md := meta[manifestPath]
			if err := md.PrimitiveDecode(prim, &dep); err != nil || dep.Path == "" {
				return nil, false
			}
			base := path.Dir(manifestPath)
			if base == "." {
				base = "."
			}
			targetDir := normalizeRustPath(rustJoin(base, dep.Path))
			for i, c := range crates {
				if c.manifestDir == targetDir {
					return []int{i}, true
				}
			}
			return nil, false
		}
		if cur == "." {
			return nil, false
		}
		parent := path.Dir(cur)
		if parent == cur {
			return nil, false
		}
		cur = normalizeRustPath(parent)
	}
}
