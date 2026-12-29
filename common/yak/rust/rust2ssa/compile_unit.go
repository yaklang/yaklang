package rust2ssa

import (
	"path"
	"regexp"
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

var (
	rustPathAttrParseRe = regexp.MustCompile(`(?s)#\s*!?\s*\[\s*path\s*=\s*(?:"((?:\\.|[^"\\\r\n])*)"|r#*"([^"\r\n]*)"#*)`)
	rustModParseRe      = regexp.MustCompile(`^\s*mod\s+(?:r#)?([A-Za-z_][A-Za-z0-9_]*)\s*(;|\{)`)
	rustExternCrateRe   = regexp.MustCompile(`^\s*extern\s+crate\s+(?:r#)?([A-Za-z_][A-Za-z0-9_]*)`)
	rustUseLeadRe       = regexp.MustCompile(`^(?:::\s*)+`)
	rustUseRootRe       = regexp.MustCompile(`^(?:::)?(?:r#)?([A-Za-z_][A-Za-z0-9_]*)`)
	rustUseRootListRe   = regexp.MustCompile(`(?:^|,)\s*(?:::)?(?:r#)?([A-Za-z_][A-Za-z0-9_]*)`)
	rustUseInnerBlockRe = regexp.MustCompile(`\{[^{}]*\}`)
	rustModGapRe        = regexp.MustCompile(`^(?:\s+|pub\b|unsafe\b|async\b|extern\b|crate\b|self\b|super\b|#\s*!?\[[^\]]*\]|\])*$`)
	rustBraceRe         = regexp.MustCompile(`[{}]`)
)

func rustPathAttrValue(snippet string) string {
	match := rustPathAttrParseRe.FindStringSubmatch(snippet)
	if match == nil {
		return ""
	}
	if match[1] != "" {
		raw := `"` + match[1] + `"`
		if decoded, err := strconv.Unquote(raw); err == nil && len(decoded) <= 512 {
			return decoded
		}
		if len(raw) <= 514 {
			return raw[1 : len(raw)-1]
		}
		return ""
	}
	if len(match[2]) > 512 {
		return ""
	}
	return match[2]
}

func rustUseRootsText(snippet string) []string {
	s := strings.TrimSpace(snippet)
	s = strings.TrimSpace(strings.TrimPrefix(s, "use"))
	s = strings.TrimSpace(strings.TrimSuffix(s, ";"))
	s = rustUseLeadRe.ReplaceAllString(s, "")
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "{") {
		inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s, "{"), "}"))
		inner = rustUseInnerBlockRe.ReplaceAllString(inner, "")
		var out []string
		for _, match := range rustUseRootListRe.FindAllStringSubmatch(inner, -1) {
			if match[1] != "" {
				out = append(out, match[1])
			}
		}
		return out
	}
	match := rustUseRootRe.FindStringSubmatch(strings.TrimLeft(s, " \t\r\n"))
	if match == nil {
		return nil
	}
	return []string{match[1]}
}

func rustModInfo(snippet string) (name string, external bool, ok bool) {
	match := rustModParseRe.FindStringSubmatch(snippet)
	if match == nil {
		return "", false, false
	}
	return match[1], match[2] == ";", true
}

func rustParseExternCrate(snippet string) string {
	match := rustExternCrateRe.FindStringSubmatch(snippet)
	if match == nil {
		return ""
	}
	return match[1]
}

func rustModGapAllowed(code []byte, from, to int) bool {
	if from < 0 {
		from = 0
	}
	if to > len(code) {
		to = len(code)
	}
	if from > to {
		return false
	}
	return rustModGapRe.Match(code[from:to])
}

func rustScanWithSession(session *planscan.Session, src string) rustFileScan {
	res, err := session.ScanSource([]byte(src), planscan.CommentFamilyC, rustMaskConfig)
	if err != nil {
		return rustFileScan{}
	}
	return rustScanResult(res)
}

func rustScanResult(res planscan.ScanResult) rustFileScan {
	scan := rustFileScan{}
	code := res.Code
	braces := rustBraceRe.FindAllIndex(code, -1)
	var braceStack []string
	var inlineModules []string
	cursor, braceIdx := 0, 0
	advanceBraces := func(to int) {
		if to > len(code) {
			to = len(code)
		}
		for braceIdx < len(braces) && braces[braceIdx][0] < to {
			pos := braces[braceIdx][0]
			if pos >= cursor {
				if code[pos] == '{' {
					braceStack = append(braceStack, "")
				} else if len(braceStack) > 0 {
					name := braceStack[len(braceStack)-1]
					braceStack = braceStack[:len(braceStack)-1]
					if name != "" && len(inlineModules) > 0 && inlineModules[len(inlineModules)-1] == name {
						inlineModules = inlineModules[:len(inlineModules)-1]
					}
				}
				cursor = pos + 1
			}
			braceIdx++
		}
		if to > cursor {
			cursor = to
		}
	}
	pendingPath := ""
	pendingEnd := 0
	for _, m := range res.Matches {
		if m.From < cursor {
			continue
		}
		advanceBraces(m.From)
		snippet := string(res.Masked[m.From:m.To])
		switch m.ID {
		case rustRulePathAttr:
			if pathValue := rustPathAttrValue(snippet); pathValue != "" {
				pendingPath = pathValue
				pendingEnd = m.To
			}
			cursor = m.To
		case rustRuleMod:
			if pendingPath != "" && !rustModGapAllowed(code, pendingEnd, m.From) {
				pendingPath = ""
			}
			name, external, ok := rustModInfo(snippet)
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

type rustPlannerExtra struct {
	Scan rustFileScan
}

func rustCompilePostPartition(fs fi.FileSystem, units []*ssa.CompileUnit, _ map[string]*planscan.FileFacts) []*ssa.CompileUnit {
	var cargoFiles []string
	out := make([]*ssa.CompileUnit, 0, len(units))
	for _, unit := range units {
		if unit == nil {
			continue
		}
		kept := unit.Files[:0]
		for _, file := range unit.Files {
			if ssa.UnitBase(fs, file) == "Cargo.toml" {
				cargoFiles = append(cargoFiles, file)
				continue
			}
			kept = append(kept, file)
		}
		unit.Files = kept
		if len(unit.Files) > 0 {
			sort.Strings(unit.Files)
			out = append(out, unit)
		}
	}
	if len(cargoFiles) > 0 {
		sort.Strings(cargoFiles)
		unit := &ssa.CompileUnit{Key: "resource:cargo", Path: ".", Language: ssaconfig.RUST, Files: cargoFiles}
		for _, file := range cargoFiles {
			if info, err := fs.Stat(file); err == nil && info != nil {
				unit.Bytes += info.Size()
			}
		}
		out = append(out, unit)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func rustExtractCustom(_ string, res planscan.ScanResult, facts *planscan.FileFacts) {
	facts.Extra = &rustPlannerExtra{Scan: rustScanResult(res)}
}

var rustCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:         "rust",
	Language:     ssaconfig.RUST,
	Extensions:   []string{".rs"},
	Profile:      planscan.ProfileRust,
	NeedFullCode: true,
	Rules: []planscan.RuleSpec{
		{ID: rustRulePathAttr, Role: planscan.RoleCustom, Expr: `#\s*!?\s*\[\s*path\s*=\s*(?:"[^"\r\n]+"|r#*"[^"\r\n]+"#*)`, DependencyOnly: true},
		{ID: rustRuleMod, Role: planscan.RoleCustom, Expr: `\bmod\s+(?:r#)?[A-Za-z_][A-Za-z0-9_]*\s*(?:;|\{)`, DependencyOnly: true},
		{ID: rustRuleUse, Role: planscan.RoleCustom, Expr: `\buse\s+[^;]+;`, DependencyOnly: true},
		{ID: rustRuleExternCrate, Role: planscan.RoleCustom, Expr: `\bextern\s+crate\s+(?:r#)?[A-Za-z_][A-Za-z0-9_]*`, DependencyOnly: true},
		{ID: rustRuleIncludeMacro, Role: planscan.RoleCustom, Expr: `\binclude!\s*[\(\[]`, DependencyOnly: true},
		{ID: rustRuleCrateSuper, Role: planscan.RoleCustom, Expr: `\b(?:crate|super)\s*::`, DependencyOnly: true},
	},
	PartitionMode: planscan.PartitionByDirectory,
	PostPartition: rustCompilePostPartition,
})

// PlanCompileUnits groups .rs files by directory and Cargo manifests into the
// resource:cargo unit. AST-only planning reads neither source nor Cargo.toml.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return rustCompileUnitPlanner.PlanWithHooks(fs, files, opts, planscan.PlanHooks{
		ExtractCustom: rustExtractCustom,
		ResolveExtra: func(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
			fileToKey := make(map[string]string)
			var cargoFiles []string
			for _, unit := range units {
				if unit == nil {
					continue
				}
				for _, file := range unit.Files {
					normalized := ssa.NormalizeUnitPath(fs, file)
					fileToKey[normalized] = unit.Key
					if unit.Key == "resource:cargo" {
						cargoFiles = append(cargoFiles, file)
					}
				}
			}
			fileScans := make(map[string]rustFileScan)
			for norm, fact := range facts {
				if fact == nil {
					continue
				}
				if extra, ok := fact.Extra.(*rustPlannerExtra); ok && extra != nil {
					fileScans[norm] = extra.Scan
				}
			}
			return rustUnitDependenciesWithScans(fs, units, cargoFiles, fileToKey, fileScans)
		},
	})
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
	return rustUnitDependenciesWithScans(fs, units, cargoFiles, fileToKey, fileScans)
}

func rustUnitDependenciesWithScans(fs fi.FileSystem, units []*ssa.CompileUnit, cargoFiles []string, fileToKey map[string]string, fileScans map[string]rustFileScan) []ssa.UnitRef {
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
