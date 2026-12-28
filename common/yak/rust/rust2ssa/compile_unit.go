package rust2ssa

import (
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/yaklang/minirehs"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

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

const (
	rustRulePathAttr minirehs.PatternID = iota
	rustRuleMod
	rustRuleUse
	rustRuleExternCrate
	rustRuleIncludeMacro
	rustRuleCrateSuper
)

var rustPlanRules = planscan.MustRuleSet("rust",
	planscan.Rule{
		ID:   rustRulePathAttr,
		Expr: `#\s*!?\s*\[\s*path\s*=\s*(?:"[^"\r\n]+"|r#*"[^"\r\n]+"#*)`,
	},
	planscan.Rule{
		ID:   rustRuleMod,
		Expr: `\bmod\s+(?:r#)?[A-Za-z_][A-Za-z0-9_]*\s*(?:;|\{)`,
	},
	planscan.Rule{
		ID:   rustRuleUse,
		Expr: `\buse\s+[^;]+;`,
	},
	planscan.Rule{
		ID:   rustRuleExternCrate,
		Expr: `\bextern\s+crate\s+(?:r#)?[A-Za-z_][A-Za-z0-9_]*`,
	},
	planscan.Rule{
		ID:   rustRuleIncludeMacro,
		Expr: `\binclude!\s*[\(\[]`,
	},
	planscan.Rule{
		ID:   rustRuleCrateSuper,
		Expr: `\b(?:crate|super)\s*::`,
	},
)

var rustMaskConfig = planscan.MaskConfig{NestedBlockComments: true, RustLifetimes: true}

func rustDecodePathAttr(snippet string) string {
	eq := strings.IndexByte(snippet, '=')
	if eq < 0 {
		return ""
	}
	value := strings.TrimSpace(snippet[eq+1:])
	if value == "" {
		return ""
	}
	if strings.HasPrefix(value, "\"") {
		end := 1
		for end < len(value) {
			if value[end] == '\\' {
				end += 2
				continue
			}
			if value[end] == '"' {
				raw := value[:end+1]
				if decoded, err := strconv.Unquote(raw); err == nil && len(decoded) <= 512 {
					return decoded
				}
				if len(raw) <= 514 {
					return raw[1 : len(raw)-1]
				}
				return ""
			}
			end++
		}
		return ""
	}
	if strings.HasPrefix(value, "r") {
		i := 1
		hashes := 0
		for i < len(value) && value[i] == '#' {
			hashes++
			i++
		}
		if i >= len(value) || value[i] != '"' {
			return ""
		}
		start := i + 1
		j := start
		for j < len(value) {
			if value[j] == '"' {
				k := j + 1
				for n := 0; n < hashes && k < len(value) && value[k] == '#'; n++ {
					k++
				}
				if k == j+1+hashes {
					if j-start > 512 {
						return ""
					}
					return value[start:j]
				}
			}
			j++
		}
	}
	return ""
}

func rustUseRootsText(snippet string) []string {
	s := strings.TrimSpace(snippet)
	if strings.HasPrefix(s, "use") {
		s = strings.TrimSpace(s[len("use"):])
	}
	s = strings.TrimSpace(strings.TrimSuffix(s, ";"))
	roots := rustUseRootsExpr(s)
	return roots
}

func rustTrimUseExpr(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t' || s[0] == '\r' || s[0] == '\n') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t' || s[len(s)-1] == '\r' || s[len(s)-1] == '\n') {
		s = s[:len(s)-1]
	}
	return s
}

func rustUseRootsExpr(s string) []string {
	s = rustTrimUseExpr(s)
	for strings.HasPrefix(s, "::") {
		s = rustTrimUseExpr(s[2:])
	}
	if s == "" {
		return nil
	}
	if s[0] == '{' {
		depth := 0
		end := -1
		for i := 0; i < len(s); i++ {
			switch s[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					end = i
				}
			}
			if end >= 0 {
				break
			}
		}
		if end <= 1 {
			return nil
		}
		inner := s[1:end]
		var out []string
		for _, part := range rustSplitUseTopLevel(inner) {
			out = append(out, rustUseRootsExpr(part)...)
		}
		return out
	}
	i := 0
	if strings.HasPrefix(s, "r#") {
		i = 2
	}
	start := i
	for i < len(s) {
		c := s[i]
		if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > start && c >= '0' && c <= '9' || c >= 0x80 {
			i++
			continue
		}
		break
	}
	if i == start {
		return nil
	}
	return []string{s[start:i]}
}

func rustSplitUseTopLevel(s string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func rustParseModSnippet(snippet string) (name string, external bool, ok bool) {
	rest := strings.TrimSpace(snippet)
	if !strings.HasPrefix(rest, "mod") {
		return "", false, false
	}
	rest = strings.TrimSpace(rest[len("mod"):])
	rest = strings.TrimPrefix(rest, "r#")
	start := 0
	i := 0
	for i < len(rest) {
		c := rest[i]
		if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && c >= '0' && c <= '9' || c >= 0x80 {
			i++
			continue
		}
		break
	}
	if i == start {
		return "", false, false
	}
	name = rest[start:i]
	tail := strings.TrimSpace(rest[i:])
	if tail == ";" {
		return name, true, true
	}
	if tail == "{" {
		return name, false, true
	}
	return "", false, false
}

func rustParseExternCrate(snippet string) string {
	fields := strings.Fields(snippet)
	if len(fields) < 3 || fields[0] != "extern" || fields[1] != "crate" {
		return ""
	}
	name := strings.TrimPrefix(fields[2], "r#")
	if name == "" {
		return ""
	}
	return name
}

func rustGapAllowsMod(code []byte, from, to int) bool {
	if from < 0 {
		from = 0
	}
	if to > len(code) {
		to = len(code)
	}
	i := from
	nextWord := func() (string, int, bool) {
		for i < to && (code[i] == ' ' || code[i] == '\t' || code[i] == '\r' || code[i] == '\n') {
			i++
		}
		if i >= to {
			return "", i, false
		}
		c := code[i]
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80) {
			return "", i, false
		}
		start := i
		i++
		for i < to {
			c = code[i]
			if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80 {
				i++
				continue
			}
			break
		}
		return string(code[start:i]), i, true
	}
	for i < to {
		for i < to && (code[i] == ' ' || code[i] == '\t' || code[i] == '\r' || code[i] == '\n') {
			i++
		}
		if i >= to {
			break
		}
		switch code[i] {
		case '#':
			i++
			if i < to && code[i] == '!' {
				i++
			}
			for i < to && (code[i] == ' ' || code[i] == '\t') {
				i++
			}
			if i < to && code[i] == '[' {
				depth := 1
				i++
				for i < to && depth > 0 {
					if code[i] == '[' {
						depth++
					} else if code[i] == ']' {
						depth--
					}
					i++
				}
			}
		case '_', 'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l', 'm', 'n', 'o', 'p', 'q', 'r', 's', 't', 'u', 'v', 'w', 'x', 'y', 'z',
			'A', 'B', 'C', 'D', 'E', 'F', 'G', 'H', 'I', 'J', 'K', 'L', 'M', 'N', 'O', 'P', 'Q', 'R', 'S', 'T', 'U', 'V', 'W', 'X', 'Y', 'Z':
			word, _, _ := nextWord()
			switch word {
			case "pub", "unsafe", "async", "extern", "crate", "self", "super":
			default:
				return false
			}
		default:
			i++
		}
	}
	return true
}

func rustScanWithSession(session *planscan.Session, src string) rustFileScan {
	scan := rustFileScan{}
	raw := []byte(src)
	masked, matches, err := session.ScanSource(raw, planscan.CommentFamilyC, rustMaskConfig)
	if err != nil {
		return scan
	}
	code := planscan.MaskCommentsAndStrings(raw, planscan.CommentFamilyC, rustMaskConfig)
	var braceStack []string
	var inlineModules []string
	cursor := 0
	advanceBraces := func(to int) {
		if to > len(code) {
			to = len(code)
		}
		for cursor < to {
			switch code[cursor] {
			case '{':
				braceStack = append(braceStack, "")
			case '}':
				if len(braceStack) > 0 {
					name := braceStack[len(braceStack)-1]
					braceStack = braceStack[:len(braceStack)-1]
					if name != "" && len(inlineModules) > 0 && inlineModules[len(inlineModules)-1] == name {
						inlineModules = inlineModules[:len(inlineModules)-1]
					}
				}
			}
			cursor++
		}
	}
	pendingPath := ""
	pendingEnd := 0
	for _, m := range matches {
		if m.From < cursor {
			continue
		}
		advanceBraces(m.From)
		snippet := string(planscan.MaskedSlice(masked, m))
		switch m.ID {
		case rustRulePathAttr:
			if pathValue := rustDecodePathAttr(snippet); pathValue != "" {
				pendingPath = pathValue
				pendingEnd = m.To
			}
			cursor = m.To
		case rustRuleMod:
			if pendingPath != "" && !rustGapAllowsMod(code, pendingEnd, m.From) {
				pendingPath = ""
			}
			name, external, ok := rustParseModSnippet(snippet)
			if !ok {
				pendingPath = ""
				cursor = m.To
				continue
			}
			if external {
				scan.mods = append(scan.mods, rustModDecl{
					name:       name,
					pathAttr:   pendingPath,
					inlinePath: strings.Join(inlineModules, "/"),
				})
			} else {
				inlineModules = append(inlineModules, name)
				braceStack = append(braceStack, name)
			}
			pendingPath = ""
			cursor = m.To
		case rustRuleUse:
			scan.useRoots = append(scan.useRoots, rustUseRootsText(snippet)...)
			pendingPath = ""
			cursor = m.To
		case rustRuleExternCrate:
			if name := rustParseExternCrate(snippet); name != "" {
				scan.useRoots = append(scan.useRoots, name)
			}
			pendingPath = ""
			cursor = m.To
		case rustRuleIncludeMacro:
			scan.dynamicInclude = true
			pendingPath = ""
			cursor = m.To
		case rustRuleCrateSuper:
			if idx := strings.Index(snippet, "::"); idx >= 0 {
				scan.crateRefs = append(scan.crateRefs, strings.TrimSpace(snippet[:idx]))
			}
			pendingPath = ""
			cursor = m.To
		default:
			cursor = m.To
		}
	}
	return scan
}

func scanRustFile(src string) rustFileScan {
	session, err := planscan.OpenSession(rustPlanRules, rustPlanRules.Allowed(true))
	if err != nil {
		return rustFileScan{}
	}
	defer session.Close()
	return rustScanWithSession(session, src)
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
	session, err := planscan.OpenSession(rustPlanRules, rustPlanRules.Allowed(true))
	if err != nil {
		return nil
	}
	for file, key := range fileToKey {
		if key == "resource:cargo" || !strings.HasSuffix(strings.ToLower(file), ".rs") {
			continue
		}
		if src := ssa.ReadUnitSource(fs, file); src != "" || fs != nil {
			fileScans[file] = rustScanWithSession(session, src)
		}
	}
	session.Close()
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
