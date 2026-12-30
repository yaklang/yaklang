package fortran2ssa

import (
	"path"
	"strings"

	"github.com/yaklang/minirehs"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

var fortranNonModule = map[string]bool{
	"procedure": true, "function": true, "subroutine": true, "pure": true,
	"elemental": true, "recursive": true,
}

func fortranExtractModule(s string) []string {
	fields := strings.Fields(strings.ToLower(s))
	if len(fields) < 2 || fortranNonModule[fields[1]] {
		return nil
	}
	return []string{fields[1]}
}

func fortranExtractUse(s string) []string {
	fields := strings.Fields(strings.ToLower(s))
	if len(fields) == 0 {
		return nil
	}
	last := strings.Trim(fields[len(fields)-1], ",;")
	if last == "" || last == "use" || last == "::" || last == "intrinsic" || last == "non_intrinsic" {
		return nil
	}
	return []string{last}
}

var fortranCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:            "fortran",
	Language:        ssaconfig.FORTRAN,
	Extensions:      []string{".f", ".for", ".f77", ".fpp", ".f90", ".f95", ".f03", ".f08"},
	Profile:         planscan.ProfileFortran,
	PartitionMode:   planscan.PartitionByFile,
	UnitKeyPrefix:   "fortran:",
	DeclaredLibrary: true,
	ResolveMode:     planscan.ResolveNone,
	Rules: []planscan.RuleSpec{
		{ID: 0, Role: planscan.RolePackage, Flags: minirehs.FlagCaseless,
			Expr:    `(?m)^[ \t]*module[ \t]+[a-z_][a-z0-9_]*`,
			Extract: fortranExtractModule},
		{ID: 1, Role: planscan.RoleImport, EdgeKind: "use", Flags: minirehs.FlagCaseless, DependencyOnly: true,
			Expr:    `(?m)^[ \t]*use(?:[ \t]*,[ \t]*(?:intrinsic|non_intrinsic))?[ \t]*(?:::[ \t]*)?[a-z_][a-z0-9_]*`,
			Extract: fortranExtractUse},
		{ID: 2, Role: planscan.RoleImport, EdgeKind: "include", Flags: minirehs.FlagCaseless, DependencyOnly: true,
			Expr:    `(?m)^[ \t]*#?[ \t]*include[ \t]+(?:'[^'\r\n]+'|"[^"\r\n]+")`,
			Extract: planscan.ExtractQuoted},
	},
})

func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return fortranCompileUnitPlanner.PlanWithHooks(fs, files, opts, planscan.PlanHooks{ResolveExtra: fortranResolveExtra})
}

func fortranResolveExtra(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, idx planscan.PlanIndex) (edges []ssa.UnitRef) {
	pkgToKey := map[string]string{}
	for _, u := range units {
		for _, f := range u.Files {
			if fact := facts[ssa.NormalizeUnitPath(fs, f)]; fact != nil {
				for _, p := range fact.CurrentPackages {
					pkgToKey[strings.ToLower(p)] = u.Key
				}
			}
		}
	}
	for _, u := range units {
		for _, f := range u.Files {
			fact := facts[ssa.NormalizeUnitPath(fs, f)]
			if fact == nil {
				continue
			}
			for _, imp := range fact.Imports {
				to := ""
				switch imp.Kind {
				case "use":
					to = pkgToKey[strings.ToLower(imp.Raw)]
				case "include":
					raw := strings.ReplaceAll(strings.TrimSpace(imp.Raw), "\\", "/")
					for _, c := range []string{path.Join(ssa.UnitDir(fs, f), raw), raw} {
						c = ssa.CleanUnitPath(fs, c)
						if key := idx.FileToKey[ssa.NormalizeUnitPath(fs, c)]; key != "" {
							to = key
							break
						}
					}
				}
				if to != "" && to != u.Key {
					edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: imp.Kind, Raw: imp.Raw})
				}
			}
		}
	}
	return
}
