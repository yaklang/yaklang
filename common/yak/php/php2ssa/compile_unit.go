package php2ssa

import (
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
			ID: 1, Role: planscan.RoleImport, EdgeKind: "require", DependencyOnly: true,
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
	return phpCompileUnitPlanner.Plan(fs, files, opts)
}
