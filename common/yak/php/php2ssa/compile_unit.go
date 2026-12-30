package php2ssa

import (
	"strings"

	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// CompileCapabilities reports PHP's scheduler policy: pre-handlers run in
// parallel while body builds stay serial, and the static include graph is
// complete because dynamic includes emit UnitRefKindDynamicAll.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true, ConcurrentUnitPreHandler: true}
}

var phpCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:       "php",
	Language:   ssaconfig.PHP,
	Extensions: []string{".php"},
	Profile:    planscan.ProfileC,
	Syntax:     planscan.SyntaxOptions{HashComment: true},
	Rules: []planscan.RuleSpec{
		{
			ID: 0, Role: planscan.RoleImport, EdgeKind: "require", DependencyOnly: true,
			Expr:    `(?i)\b(?:require|include)(?:_once)?[ \t]*\(?\s*(?:"[^"\r\n]+"|'[^'\r\n]+')`,
			Extract: planscan.ExtractQuoted,
		},
		{
			ID: 1, Role: planscan.RoleImport, EdgeKind: "require-dir", DependencyOnly: true,
			Expr:    `(?i)\b(?:require|include)(?:_once)?[ \t]*\(?\s*(?:__DIR__|dirname[ \t]*\([ \t]*__FILE__[ \t]*\))[ \t]*\.[ \t]*(?:"[^"\r\n]+"|'[^'\r\n]+')`,
			Extract: planscan.ExtractQuoted,
		},
		{
			ID: 2, Role: planscan.RoleDynamicFallback, DependencyOnly: true,
			Expr: `(?i)\b(?:require|include)(?:_once)?\b`,
		},
	},
	PartitionMode: planscan.PartitionByDirectory,
	ResolveMode:   planscan.ResolveByRelativeFile,
	ResolveExts:   []string{".php"},
})

// PlanCompileUnits partitions files by directory. Include/require edges are
// scanned only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return phpCompileUnitPlanner.PlanWithHooks(fs, files, opts, planscan.PlanHooks{ResolveExtra: phpResolveDirImports})
}

func phpResolveDirImports(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, idx planscan.PlanIndex) (edges []ssa.UnitRef) {
	for _, unit := range units {
		for _, file := range unit.Files {
			fact := facts[ssa.NormalizeUnitPath(fs, file)]
			if fact == nil {
				continue
			}
			for _, imp := range fact.Imports {
				if imp.Kind != "require-dir" {
					continue
				}
				target := ssa.CleanUnitPath(fs, fs.Join(ssa.UnitDir(fs, file), strings.TrimPrefix(imp.Raw, "/")))
				if to := idx.FileToKey[ssa.NormalizeUnitPath(fs, target)]; to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "require", Raw: imp.Raw})
				}
			}
		}
	}
	return
}
