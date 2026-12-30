package objc2ssa

import (
	"regexp"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/cfamily/cunit"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

var objcIncludeExtCandidates = []string{".h", ".m", ".mm"}

// CompileCapabilities reports a complete static graph: every #include and
// project @import resolves to the unit that owns the referenced file.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

var objcModuleImportParseRe = regexp.MustCompile(`@import\s+([A-Za-z_$][A-Za-z0-9_$.]*)`)

func objcPlannerConfig() planscan.PlannerConfig {
	cfg := cunit.PlannerConfig(ssaconfig.OBJC, []string{".m", ".mm", ".h"}, objcIncludeExtCandidates)
	cfg.Name = "objc"
	cfg.Rules = append(cfg.Rules, planscan.RuleSpec{
		ID: 1, Role: planscan.RoleImport, EdgeKind: "module", DependencyOnly: true,
		Expr:      `@import\b[^\r\n;{]*`,
		ExtractRe: objcModuleImportParseRe,
		Normalize: func(s string) string { return strings.TrimSpace(strings.TrimRight(s, ".")) },
	})
	return cfg
}

var objcCompileUnitPlanner = planscan.NewPlanner(objcPlannerConfig())

// PlanCompileUnits partitions by directory and extracts #include, #import
// and project @import edges only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	hooks := cunit.PlannerHooks(true)
	hooks.ResolveExtra = func(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, idx planscan.PlanIndex) (edges []ssa.UnitRef) {
		for _, unit := range units {
			for _, file := range unit.Files {
				fact := facts[ssa.NormalizeUnitPath(fs, file)]
				if fact == nil {
					continue
				}
				for _, imp := range fact.Imports {
					if imp.Kind != "module" {
						continue
					}
					for _, to := range resolveObjCModule(fs, units, idx.FileToKey, imp.Raw) {
						if to != "" && to != unit.Key {
							edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "module", Raw: imp.Raw})
						}
					}
				}
			}
		}
		return
	}
	return objcCompileUnitPlanner.PlanWithHooks(fs, files, opts, hooks)
}

// resolveObjCModule maps an @import module name to the compile units that
// contain its source files.
func resolveObjCModule(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, fileToKey map[string]string, module string) []string {
	module = strings.TrimSpace(strings.ReplaceAll(module, ".", "/"))
	if module == "" {
		return nil
	}
	base := module
	if idx := strings.IndexByte(base, '/'); idx > 0 {
		base = base[:idx]
	}
	match := map[string]struct{}{}
	addKey := func(key string) {
		if key != "" {
			match[key] = struct{}{}
		}
	}
	candidates := []string{module, base}
	for _, root := range []string{module, base} {
		for _, ext := range objcIncludeExtCandidates {
			candidates = append(candidates, root+ext)
		}
		candidates = append(candidates, root+"/"+base+".h")
	}
	for _, candidate := range candidates {
		norm := ssa.NormalizeUnitPath(fs, candidate)
		addKey(fileToKey[norm])
		if fs.Ext(candidate) == "" {
			for _, ext := range objcIncludeExtCandidates {
				addKey(fileToKey[ssa.NormalizeUnitPath(fs, candidate+ext)])
			}
		}
	}
	needles := [][]string{{module}, {base}}
	if module != base {
		needles = append(needles, strings.Split(module, "/"))
	}
	for _, unit := range units {
		for _, file := range unit.Files {
			norm := "/" + ssa.NormalizeUnitPath(fs, file) + "/"
			matched := false
			for _, needle := range needles {
				if len(needle) > 0 && strings.Contains(norm, "/"+strings.Join(needle, "/")+"/") {
					matched = true
					break
				}
			}
			if matched {
				addKey(unit.Key)
			}
		}
	}
	keys := make([]string, 0, len(match))
	for key := range match {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
