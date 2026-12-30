package erlang2ssa

import (
	"path"
	"regexp"
	"strings"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: false}
}

var (
	erlangModuleRe = regexp.MustCompile(`-module[ \t]*\([ \t]*([a-z][A-Za-z0-9_@]*)[ \t]*\)`)
	erlangCallRe   = regexp.MustCompile(`-(?:import|behaviou?r)[ \t]*\([ \t]*([a-z][A-Za-z0-9_@]*)`)
)

var erlangCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:            "erlang",
	Language:        ssaconfig.ERLANG,
	Extensions:      []string{".erl", ".hrl", ".escript"},
	Profile:         planscan.ProfileErlang,
	PartitionMode:   planscan.PartitionByFile,
	UnitKeyPrefix:   "erlang:",
	DeclaredLibrary: true,
	ResolveMode:     planscan.ResolveNone,
	Rules: []planscan.RuleSpec{
		{ID: 0, Role: planscan.RolePackage,
			Expr:      `(?m)^[ \t]*-module[ \t]*\([ \t]*[a-z][A-Za-z0-9_@]*[ \t]*\)`,
			ExtractRe: erlangModuleRe},
		{ID: 1, Role: planscan.RoleImport, EdgeKind: "include", DependencyOnly: true,
			Expr:    `(?m)^[ \t]*-include(?:_lib)?[ \t]*\([ \t]*"[^"\r\n]+"[ \t]*\)`,
			Extract: planscan.ExtractQuoted},
		{ID: 2, Role: planscan.RoleImport, EdgeKind: "import", DependencyOnly: true,
			Expr:      `(?m)^[ \t]*-(?:import|behaviou?r)[ \t]*\([ \t]*[a-z][A-Za-z0-9_@]*`,
			ExtractRe: erlangCallRe},
	},
})

func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return erlangCompileUnitPlanner.PlanWithHooks(fs, files, opts, planscan.PlanHooks{ResolveExtra: erlangResolveExtra})
}

func erlangResolveExtra(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, idx planscan.PlanIndex) (edges []ssa.UnitRef) {
	pkgToKey := map[string]string{}
	for _, u := range units {
		for _, f := range u.Files {
			if fact := facts[ssa.NormalizeUnitPath(fs, f)]; fact != nil {
				for _, p := range fact.CurrentPackages {
					pkgToKey[p] = u.Key
				}
			}
		}
	}
	resolveInclude := func(importer, raw string) string {
		raw = strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
		dir := ssa.UnitDir(fs, importer)
		candidates := []string{path.Join(dir, raw), raw, path.Join("include", raw), path.Join(dir, "include", raw)}
		if parts := strings.Split(raw, "/"); len(parts) > 1 {
			rest := path.Join(parts[1:]...)
			candidates = append(candidates, rest, path.Join("include", rest), path.Join(dir, rest))
			for file, key := range idx.FileToKey {
				if strings.HasSuffix(file, "/"+rest) || strings.HasSuffix(file, "/"+parts[len(parts)-1]) && strings.HasPrefix(raw, parts[0]+"/include/") {
					candidates = append(candidates, file)
					_ = key
				}
			}
		}
		for _, c := range candidates {
			if key := idx.FileToKey[ssa.NormalizeUnitPath(fs, ssa.CleanUnitPath(fs, c))]; key != "" {
				return key
			}
		}
		return ""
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
				case "include":
					to = resolveInclude(f, imp.Raw)
				case "import":
					to = pkgToKey[imp.Raw]
					if to == "" {
						base := imp.Raw + ".erl"
						for file, key := range idx.FileToKey {
							if path.Base(file) == base {
								to = key
								break
							}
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
