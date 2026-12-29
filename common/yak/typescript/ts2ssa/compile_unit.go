package ts2ssa

import (
	"regexp"
	"sort"
	"strings"

	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const (
	jsRuleImportExport minirehs.PatternID = iota
	jsRuleRequire
	jsRuleDynImport
)

var jsPlanRules = planscan.MustRuleSet("typescript",
	planscan.Rule{
		ID:   jsRuleImportExport,
		Expr: `(?m)^[ \t]*(?:import(?:\s+type)?(?:\s+[^'";]+?\s+from)?|export(?:\s+type)?\s+[^'";]+?\s+from)\s*['"][^'"]+['"]`,
	},
	planscan.Rule{
		ID:   jsRuleRequire,
		Expr: `\brequire\s*\(\s*['"][^'"]+['"]\s*\)`,
	},
	planscan.Rule{
		ID:   jsRuleDynImport,
		Expr: `\bimport\s*\(\s*['"][^'"]+['"]\s*\)`,
	},
)

var jsModuleExtensions = []string{".ts", ".tsx", ".js", ".jsx", ".mts", ".cts", ".mjs", ".cjs", ".json"}

// CompileCapabilities reports the JS/TS scheduler policy: directory units
// pre-handle and build in parallel with a complete static import graph.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{
		DependencyGraphComplete:  true,
		ConcurrentUnitBuild:      true,
		ConcurrentUnitPreHandler: true,
	}
}

var jsCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:       "typescript",
	Language:   ssaconfig.TS,
	Extensions: []string{".js", ".ts", ".tsx", ".jsx"},
	Rules: []planscan.RuleSpec{
		{
			ID: jsRuleImportExport, Role: planscan.RoleImport, EdgeKind: "import",
			Expr:           `(?m)^[ \t]*(?:import(?:\s+type)?(?:\s+[^'";]+?\s+from)?|export(?:\s+type)?\s+[^'";]+?\s+from)\s*['"][^'"]+['"]`,
			ExtractRe:      jsStringLiteralRe,
			DependencyOnly: true,
		},
		{
			ID: jsRuleRequire, Role: planscan.RoleImport, EdgeKind: "import",
			Expr:           `\brequire\s*\(\s*['"][^'"]+['"]\s*\)`,
			ExtractRe:      jsStringLiteralRe,
			DependencyOnly: true,
		},
		{
			ID: jsRuleDynImport, Role: planscan.RoleImport, EdgeKind: "import",
			Expr:           `\bimport\s*\(\s*['"][^'"]+['"]\s*\)`,
			ExtractRe:      jsStringLiteralRe,
			DependencyOnly: true,
		},
	},
	PartitionMode: planscan.PartitionByDirectory,
	ResolveMode:   planscan.ResolveByRelativeFile,
	ResolveExts:   jsModuleExtensions,
})

// PlanCompileUnits partitions files by directory. Relative import edges are
// scanned only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return jsCompileUnitPlanner.Plan(fs, files, opts)
}

func jsUnitDependencies(fs filesys_interface.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
	session, err := planscan.OpenSession(jsPlanRules, jsPlanRules.Allowed(true))
	if err != nil {
		return nil
	}
	defer session.Close()
	return jsUnitDependenciesWithSession(session, fs, units)
}

func jsUnitDependenciesWithSession(session *planscan.Session, fs filesys_interface.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
	pathToKey := ssa.UnitPathIndex(units)
	fileToKey := ssa.UnitFileIndex(fs, units)
	var edges []ssa.UnitRef
	for _, unit := range units {
		for _, file := range unit.Files {
			ext := strings.ToLower(fs.Ext(file))
			if ext != ".js" && ext != ".ts" && ext != ".tsx" && ext != ".jsx" {
				continue
			}
			src := ssa.ReadUnitSource(fs, file)
			for _, raw := range scanJSImportSpecsWithSession(session, src) {
				if !strings.HasPrefix(raw, ".") {
					continue
				}
				if to := ssa.ResolveRelativeImportUnit(fs, pathToKey, fileToKey, file, raw, jsModuleExtensions); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "import", Raw: raw})
				}
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}

var jsStringLiteralRe = regexp.MustCompile(`"((?:\\.|[^"\\\r\n])*)"|'((?:\\.|[^'\\\r\n])*)'`)

func jsLiteralFromSnippet(snippet string) string {
	match := jsStringLiteralRe.FindStringSubmatch(snippet)
	if match == nil {
		return ""
	}
	if match[1] != "" {
		return match[1]
	}
	return match[2]
}

func scanJSImportSpecsWithSession(session *planscan.Session, src string) []string {
	seen := make(map[string]struct{})
	var ret []string
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		if _, ok := seen[raw]; ok {
			return
		}
		seen[raw] = struct{}{}
		ret = append(ret, raw)
	}
	res, err := session.ScanSource([]byte(src), planscan.CommentFamilyC, planscan.MaskConfig{})
	if err != nil {
		return nil
	}
	for _, m := range res.Matches {
		snippet := string(res.Masked[m.From:m.To])
		add(jsLiteralFromSnippet(snippet))
	}
	sort.Strings(ret)
	return ret
}

func scanJSImportSpecs(src string) []string {
	session, err := planscan.OpenSession(jsPlanRules, jsPlanRules.Allowed(true))
	if err != nil {
		return nil
	}
	defer session.Close()
	return scanJSImportSpecsWithSession(session, src)
}
