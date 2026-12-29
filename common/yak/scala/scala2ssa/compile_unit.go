package scala2ssa

import (
	"regexp"
	"sort"
	"strings"

	"github.com/yaklang/minirehs"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type scalaRawRef struct {
	raw string
	pkg string
}

type scalaFileScan struct {
	packages  []string
	primary   string
	imports   []scalaRawRef
	qualified []scalaRawRef
	decls     []string
	refs      []string
}

const (
	scalaRulePkgObj minirehs.PatternID = iota
	scalaRulePkg
	scalaRuleImport
	scalaRuleDecl
)

var scalaPlanRules = planscan.MustRuleSet("scala",
	planscan.Rule{
		ID:   scalaRulePkgObj,
		Expr: `\bpackage\s+object\s+(?:` + "`[^`\r\n]+`" + `|[A-Za-z_$][A-Za-z0-9_$]*)`,
	},
	planscan.Rule{
		ID:   scalaRulePkg,
		Expr: `\bpackage[ \t]+[^\r\n;{]+`,
	},
	planscan.Rule{
		ID:             scalaRuleImport,
		Expr:           `(?ms)^[ \t]*import[ \t]+[^\r\n;{]+(?:\{[^}]*\})?`,
		DependencyOnly: true,
	},
	planscan.Rule{
		ID:             scalaRuleDecl,
		Expr:           `\b(?:object|class|trait|enum)[ \t]+(?:` + "`[^`\r\n]+`" + `|[A-Za-z_$][A-Za-z0-9_$]*)`,
		DependencyOnly: true,
	},
)

var scalaMaskConfig = planscan.MaskConfig{NestedBlockComments: true, KeepBackticks: true}

const scalaIdentPattern = "`[^`\\r\\n]+`|[A-Za-z_$][A-Za-z0-9_$]*"
const scalaDottedPattern = "(?:" + scalaIdentPattern + ")(?:\\s*\\.\\s*(?:" + scalaIdentPattern + "))*"

var (
	scalaPkgObjParseRe   = regexp.MustCompile("^\\s*package\\s+object\\s+(" + scalaIdentPattern + ")")
	scalaPkgObjHeadRe    = regexp.MustCompile(`^\s*package\s+object\b`)
	scalaPkgParseRe      = regexp.MustCompile(`(?s)^\s*package\s+(.+?)\s*$`)
	scalaDottedRe        = regexp.MustCompile("^" + scalaDottedPattern + "$")
	scalaPathDotSpaceRe  = regexp.MustCompile(`\s*\.\s*`)
	scalaDeclParseRe     = regexp.MustCompile("^\\s*(?:object|class|trait|enum)\\s+(" + scalaIdentPattern + ")")
	scalaNextBraceRe     = regexp.MustCompile(`^\s*\{`)
	scalaBraceRe         = regexp.MustCompile(`[{}]`)
	scalaPrevDotRe       = regexp.MustCompile(`\.[ \t\r\n]*$`)
	scalaDeclKeywordRe   = regexp.MustCompile(`\b(?:object|class|trait|enum|def|val|var|type)\b`)
	scalaImportClauseRe  = regexp.MustCompile("(?s)(?:^|,)\\s*(" + scalaDottedPattern + `)(?:\s*\.\s*\{([^}]*)\})?`)
	scalaSelectorPathRe  = regexp.MustCompile("^(" + scalaDottedPattern + ")")
	scalaCallRefRe       = regexp.MustCompile(`\b(?:new\s+)?([A-Za-z_$][A-Za-z0-9_$]*)\s*[(\[]`)
	scalaSimpleTypeRefRe = regexp.MustCompile(`\b([A-Z][A-Za-z0-9_$]*)[ \t]*\.`)
)

func cleanScalaPath(raw string) string {
	raw = scalaPathDotSpaceRe.ReplaceAllString(strings.TrimSpace(raw), ".")
	return strings.ReplaceAll(raw, "`", "")
}

func scalaParseImportText(stmt string) []string {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(stmt), "import"))
	s = strings.TrimSpace(strings.TrimSuffix(s, ";"))
	var out []string
	for _, loc := range scalaImportClauseRe.FindAllStringSubmatchIndex(s, -1) {
		prefix := cleanScalaPath(s[loc[2]:loc[3]])
		if prefix == "" {
			continue
		}
		if loc[4] < 0 {
			out = append(out, prefix)
			continue
		}
		for _, sel := range strings.Split(s[loc[4]:loc[5]], ",") {
			sel = strings.TrimSpace(sel)
			if sel == "" {
				continue
			}
			switch {
			case sel == "*":
				out = append(out, prefix+".*")
			case sel == "_":
				out = append(out, prefix+"._")
			case sel == "given" || strings.HasPrefix(sel, "given ") || strings.HasPrefix(sel, "given\t") || strings.HasPrefix(sel, "given\n"):
				out = append(out, prefix+".given")
			default:
				match := scalaSelectorPathRe.FindStringSubmatch(sel)
				if match == nil {
					continue
				}
				path := cleanScalaPath(match[1])
				if path != "" {
					out = append(out, prefix+"."+path)
				}
			}
		}
	}
	return out
}

func scanScalaFileWithSession(session *planscan.Session, src string, includeDependencies bool) scalaFileScan {
	res, err := session.ScanSource([]byte(src), planscan.CommentFamilyC, scalaMaskConfig)
	if err != nil {
		return scalaFileScan{}
	}
	return scanScalaResult(res, includeDependencies)
}

func scanScalaResult(res planscan.ScanResult, includeDependencies bool) scalaFileScan {
	scan := scalaFileScan{}
	code := res.Code
	codeStr := string(code)
	braces := scalaBraceRe.FindAllIndex(code, -1)
	currentPkg := ""
	var stack []string
	var eventPos []int
	var eventPkg []string
	record := func(pos int, pkg string) {
		if len(eventPkg) > 0 && eventPkg[len(eventPkg)-1] == pkg {
			return
		}
		eventPos = append(eventPos, pos)
		eventPkg = append(eventPkg, pkg)
	}
	record(0, "")
	appendPackage := func(pkg string) {
		if pkg != "" {
			scan.packages = appendUniqueScala(scan.packages, pkg)
		}
	}
	var skipSpans [][2]int
	inSkip := func(offset int) bool {
		for _, span := range skipSpans {
			if offset >= span[0] && offset < span[1] {
				return true
			}
		}
		return false
	}
	packageAt := func(offset int) string {
		pkg := ""
		for i, pos := range eventPos {
			if pos <= offset {
				pkg = eventPkg[i]
			} else {
				break
			}
		}
		return pkg
	}
	cursor, braceIdx := 0, 0
	advanceBraces := func(to int) {
		if to > len(code) {
			to = len(code)
		}
		for braceIdx < len(braces) && braces[braceIdx][0] < to {
			pos := braces[braceIdx][0]
			if pos >= cursor {
				if code[pos] == '{' {
					stack = append(stack, currentPkg)
				} else if len(stack) > 0 {
					currentPkg = stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					record(pos+1, currentPkg)
				}
				cursor = pos + 1
			}
			braceIdx++
		}
		if to > cursor {
			cursor = to
		}
	}
	handlePackage := func(m minirehs.Match, effective string) {
		if loc := scalaNextBraceRe.FindIndex(code[m.To:]); loc != nil && loc[0] == 0 {
			bracePos := m.To + loc[1] - 1
			stack = append(stack, currentPkg)
			currentPkg = effective
			record(bracePos+1, currentPkg)
			skipSpans = append(skipSpans, [2]int{m.From, bracePos + 1})
			cursor = bracePos + 1
			return
		}
		currentPkg = effective
		record(m.To, currentPkg)
		skipSpans = append(skipSpans, [2]int{m.From, m.To})
		cursor = m.To
	}
	for _, m := range res.Matches {
		if m.From < cursor {
			continue
		}
		advanceBraces(m.From)
		snippet := string(res.Masked[m.From:m.To])
		switch m.ID {
		case scalaRulePkgObj:
			match := scalaPkgObjParseRe.FindStringSubmatch(snippet)
			if match == nil {
				cursor = m.To
				continue
			}
			name := strings.ReplaceAll(match[1], "`", "")
			effective := name
			if currentPkg != "" {
				effective = currentPkg + "." + name
			}
			appendPackage(effective)
			scan.decls = appendUniqueScala(scan.decls, name)
			if scan.primary == "" {
				scan.primary = effective
			}
			handlePackage(m, effective)
		case scalaRulePkg:
			if scalaPkgObjHeadRe.MatchString(snippet) {
				cursor = m.To
				continue
			}
			match := scalaPkgParseRe.FindStringSubmatch(snippet)
			if match == nil {
				cursor = m.To
				continue
			}
			rawName := strings.TrimSpace(match[1])
			if !scalaDottedRe.MatchString(rawName) {
				cursor = m.To
				continue
			}
			name := cleanScalaPath(rawName)
			effective := name
			if currentPkg != "" {
				effective = currentPkg + "." + name
			}
			appendPackage(effective)
			handlePackage(m, effective)
		case scalaRuleImport:
			if includeDependencies {
				for _, rawImport := range scalaParseImportText(snippet) {
					scan.imports = append(scan.imports, scalaRawRef{raw: strings.Clone(rawImport), pkg: currentPkg})
				}
			}
			skipSpans = append(skipSpans, [2]int{m.From, m.To})
			cursor = m.To
		case scalaRuleDecl:
			if scalaPrevDotRe.Match(code[:m.From]) {
				cursor = m.To
				continue
			}
			match := scalaDeclParseRe.FindStringSubmatch(snippet)
			if match == nil {
				cursor = m.To
				continue
			}
			name := strings.ReplaceAll(match[1], "`", "")
			scan.decls = appendUniqueScala(scan.decls, name)
			if scan.primary == "" && currentPkg != "" {
				scan.primary = currentPkg
			}
			skipSpans = append(skipSpans, [2]int{m.From, m.To})
			cursor = m.To
		default:
			cursor = m.To
		}
	}
	advanceBraces(len(code))
	if scan.primary == "" && len(scan.packages) > 0 {
		for _, loc := range scalaDeclKeywordRe.FindAllStringIndex(codeStr, -1) {
			if inSkip(loc[0]) {
				continue
			}
			if pkg := packageAt(loc[0]); pkg != "" {
				scan.primary = pkg
				break
			}
		}
	}
	if scan.primary == "" && len(scan.packages) > 0 {
		scan.primary = scan.packages[len(scan.packages)-1]
	}
	if !includeDependencies {
		return scan
	}
	for _, loc := range planscan.QualifiedRefRe.FindAllStringSubmatchIndex(codeStr, -1) {
		if inSkip(loc[0]) {
			continue
		}
		raw := strings.ReplaceAll(codeStr[loc[0]:loc[1]], "`", "")
		if raw == "" {
			continue
		}
		scan.qualified = append(scan.qualified, scalaRawRef{raw: strings.Clone(raw), pkg: packageAt(loc[0])})
		root := raw
		if dot := strings.IndexByte(root, '.'); dot >= 0 {
			root = root[:dot]
		}
		if root != "" {
			scan.refs = appendUniqueScala(scan.refs, strings.Clone(root))
		}
	}
	for _, loc := range scalaSimpleTypeRefRe.FindAllStringSubmatchIndex(codeStr, -1) {
		if inSkip(loc[0]) {
			continue
		}
		root := codeStr[loc[2]:loc[3]]
		if root != "" {
			scan.refs = appendUniqueScala(scan.refs, strings.Clone(root))
		}
	}
	for _, loc := range scalaCallRefRe.FindAllStringSubmatchIndex(codeStr, -1) {
		if inSkip(loc[0]) || scalaPrevDotRe.Match(code[:loc[0]]) {
			continue
		}
		name := codeStr[loc[2]:loc[3]]
		if name != "" {
			scan.refs = appendUniqueScala(scan.refs, strings.Clone(name))
		}
	}
	return scan
}

func scanScalaFile(src string, includeDependencies bool) scalaFileScan {
	session, err := planscan.OpenSession(scalaPlanRules, scalaPlanRules.Allowed(includeDependencies))
	if err != nil {
		return scalaFileScan{}
	}
	defer session.Close()
	return scanScalaFileWithSession(session, src, includeDependencies)
}

func appendUniqueScala(list []string, value string) []string {
	for _, item := range list {
		if item == value {
			return list
		}
	}
	return append(list, value)
}

func resolveScalaPackages(packageToKeys map[string]map[string]bool, currentPkg, raw string) []string {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "_root_."))
	if raw == "" {
		return nil
	}
	segments := strings.Split(raw, ".")
	for end := len(segments); end >= 1; end-- {
		suffix := strings.Join(segments[:end], ".")
		if suffix == "" {
			continue
		}
		if currentPkg != "" {
			if keys := packageToKeys[currentPkg+"."+suffix]; len(keys) > 0 {
				return sortedScalaKeys(keys)
			}
		}
		if keys := packageToKeys[suffix]; len(keys) > 0 {
			return sortedScalaKeys(keys)
		}
	}
	return nil
}

func sortedScalaKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// CompileCapabilities preserves split-cycle predeclaration. Package/import and
// enclosing edges are modeled, but given/implicit lookup and reflection stay
// beyond a complete static graph, so reachability pruning remains disabled.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{PredeclareSplitCycles: true}
}

var scalaCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:            "scala",
	Language:        ssaconfig.SCALA,
	Extensions:      []string{".scala"},
	Profile:         planscan.ProfileKotlinScala,
	PartitionMode:   planscan.PartitionByPackage,
	UnitKeyPrefix:   "scala:",
	MaxFilesPerUnit: 64,
	NeedFullCode:    true,
	Rules: []planscan.RuleSpec{
		{ID: scalaRulePkgObj, Role: planscan.RoleCustom, Expr: `\bpackage\s+object\s+(?:` + "`[^`\r\n]+`" + `|[A-Za-z_$][A-Za-z0-9_$]*)`},
		{ID: scalaRulePkg, Role: planscan.RoleCustom, Expr: `\bpackage[ \t]+[^\r\n;{]+`},
		{ID: scalaRuleImport, Role: planscan.RoleCustom, Expr: `(?ms)^[ \t]*import[ \t]+[^\r\n;{]+(?:\{[^}]*\})?`, DependencyOnly: true},
		{ID: scalaRuleDecl, Role: planscan.RoleCustom, Expr: `\b(?:object|class|trait|enum)[ \t]+(?:` + "`[^`\r\n]+`" + `|[A-Za-z_$][A-Za-z0-9_$]*)`, DependencyOnly: true},
	},
})

// PlanCompileUnits groups Scala sources into package units (directory units for
// package-less or multi-package files) and scans each file once.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return scalaCompileUnitPlanner.PlanWithHooks(fs, files, opts, planscan.PlanHooks{
		ExtractCustom: func(_ string, res planscan.ScanResult, facts *planscan.FileFacts) {
			scan := scanScalaResult(res, opts.IncludeDependencies)
			if scan.primary != "" {
				pkgs := make([]string, 0, len(scan.packages)+1)
				pkgs = append(pkgs, scan.primary)
				for _, pkg := range scan.packages {
					if pkg != scan.primary {
						pkgs = append(pkgs, pkg)
					}
				}
				facts.CurrentPackages = pkgs
			}
			if opts.IncludeDependencies {
				scanCopy := scan
				facts.Extra = &scanCopy
			}
		},
		ResolveExtra: func(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
			scans := make(map[string]scalaFileScan)
			for norm, fact := range facts {
				if fact == nil {
					continue
				}
				if scan, ok := fact.Extra.(*scalaFileScan); ok && scan != nil {
					scans[norm] = *scan
				}
			}
			return scalaUnitDependencies(fs, units, scans)
		},
	})
}

func scalaUnitDependencies(fs fi.FileSystem, units []*ssa.CompileUnit, scans map[string]scalaFileScan) []ssa.UnitRef {
	packageToKeys := make(map[string]map[string]bool)
	dirProviders := make(map[string]map[string]bool)
	unitScans := make(map[string][]scalaFileScan)
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			scan, ok := scans[ssa.NormalizeUnitPath(fs, file)]
			if !ok {
				continue
			}
			unitScans[unit.Key] = append(unitScans[unit.Key], scan)
			for _, pkg := range scan.packages {
				if packageToKeys[pkg] == nil {
					packageToKeys[pkg] = make(map[string]bool)
				}
				packageToKeys[pkg][unit.Key] = true
			}
			if strings.HasPrefix(unit.Key, "scala:") {
				pkg := strings.TrimPrefix(unit.Key, "scala:")
				if packageToKeys[pkg] == nil {
					packageToKeys[pkg] = make(map[string]bool)
				}
				packageToKeys[pkg][unit.Key] = true
			} else {
				for _, decl := range scan.decls {
					if dirProviders[decl] == nil {
						dirProviders[decl] = make(map[string]bool)
					}
					dirProviders[decl][unit.Key] = true
				}
			}
		}
	}
	var edges []ssa.UnitRef
	appendEdges := func(from, kind, raw string, targets []string) {
		for _, to := range targets {
			if to != "" && to != from {
				edges = append(edges, ssa.UnitRef{From: from, To: to, Kind: kind, Raw: raw})
			}
		}
	}
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, scan := range unitScans[unit.Key] {
			for _, ref := range scan.imports {
				appendEdges(unit.Key, "import", ref.raw, resolveScalaPackages(packageToKeys, ref.pkg, ref.raw))
			}
			for _, ref := range scan.qualified {
				appendEdges(unit.Key, "qualified", ref.raw, resolveScalaPackages(packageToKeys, ref.pkg, ref.raw))
			}
		}
		if strings.HasPrefix(unit.Key, "scala:") {
			pkg := strings.TrimPrefix(unit.Key, "scala:")
			parts := strings.Split(pkg, ".")
			for end := len(parts) - 1; end >= 1; end-- {
				parent := strings.Join(parts[:end], ".")
				if targets := packageToKeys[parent]; len(targets) > 0 {
					appendEdges(unit.Key, "enclosing-package", parent, sortedScalaKeys(targets))
				}
			}
		} else {
			for _, scan := range unitScans[unit.Key] {
				for _, ref := range scan.refs {
					if targets := dirProviders[ref]; len(targets) > 0 {
						appendEdges(unit.Key, "template", ref, sortedScalaKeys(targets))
					}
				}
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}
