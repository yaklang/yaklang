package ruby2ssa

import (
	"path"
	"strings"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

var rubyCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:            "ruby",
	Language:        ssaconfig.RUBY,
	Extensions:      []string{".rb", ".rake", ".gemspec", ".ru"},
	Profile:         planscan.ProfileHash,
	PartitionMode:   planscan.PartitionByFile,
	UnitKeyPrefix:   "ruby:",
	DeclaredLibrary: true,
	ResolveMode:     planscan.ResolveNone,
	Rules: []planscan.RuleSpec{
		{ID: 0, Role: planscan.RoleImport, EdgeKind: "require_relative", DependencyOnly: true,
			Expr:    `(?m)(?:^|;)[ \t]*require_relative[ \t]*\(?\s*(?:"[^"\r\n]+"|'[^'\r\n]+')`,
			Extract: planscan.ExtractQuoted},
		{ID: 1, Role: planscan.RoleImport, EdgeKind: "require", DependencyOnly: true,
			Expr:    `(?m)(?:^|;)[ \t]*(?:require|load)[ \t]*\(?\s*(?:"[^"\r\n]+"|'[^'\r\n]+')`,
			Extract: planscan.ExtractQuoted},
		{ID: 2, Role: planscan.RoleDynamicFallback, DependencyOnly: true,
			Expr: `(?m)(?:^|;)[ \t]*(?:require_relative|require|load)(?:[ \t]+|\()`},
	},
})

func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return rubyCompileUnitPlanner.PlanWithHooks(fs, files, opts, planscan.PlanHooks{ResolveExtra: rubyResolveExtra})
}

func rubyResolveExtra(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, idx planscan.PlanIndex) (edges []ssa.UnitRef) {
	for _, u := range units {
		for _, f := range u.Files {
			fact := facts[ssa.NormalizeUnitPath(fs, f)]
			if fact == nil {
				continue
			}
			for _, imp := range fact.Imports {
				var bases []string
				if imp.Kind == "require_relative" {
					bases = []string{path.Join(ssa.UnitDir(fs, f), imp.Raw)}
				} else {
					bases = []string{imp.Raw, path.Join("lib", imp.Raw), path.Join(ssa.UnitDir(fs, f), imp.Raw)}
				}
				to := ""
				for _, base := range bases {
					base = ssa.CleanUnitPath(fs, base)
					candidates := []string{base}
					if fs.Ext(base) == "" {
						candidates = append(candidates, base+".rb")
					}
					for _, c := range candidates {
						if key := idx.FileToKey[ssa.NormalizeUnitPath(fs, c)]; key != "" {
							to = key
							break
						}
					}
					if to != "" {
						break
					}
				}
				if to != "" && to != u.Key {
					edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: imp.Kind, Raw: strings.TrimSpace(imp.Raw)})
				}
			}
		}
	}
	return
}
