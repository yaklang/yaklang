package ts2ssa

import (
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

// PlanCompileUnits partitions files by directory. Relative import edges are
// scanned only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	units := ssa.DefaultPartitionCompileUnits(ssaconfig.TS, fs, files)
	if !opts.IncludeDependencies {
		return units, nil
	}
	return units, jsUnitDependencies(fs, units)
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

func jsLiteralFromSnippet(snippet string) string {
	for i := 0; i < len(snippet); i++ {
		q := snippet[i]
		if q != '\'' && q != '"' {
			continue
		}
		start := i + 1
		for i = start; i < len(snippet); i++ {
			if snippet[i] == '\\' {
				i++
				continue
			}
			if snippet[i] == q {
				return snippet[start:i]
			}
		}
		return ""
	}
	return ""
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
	masked, matches, err := session.ScanSource([]byte(src), planscan.CommentFamilyC, planscan.MaskConfig{})
	if err != nil {
		return nil
	}
	for _, m := range matches {
		snippet := string(planscan.MaskedSlice(masked, m))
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
