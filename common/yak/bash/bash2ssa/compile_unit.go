package bash2ssa

import (
	"regexp"
	"strings"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// CompileCapabilities reports a complete static graph: literal source/.
// operands resolve to project scripts and dynamic operands emit DynamicAll.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

var bashSourceHeadRe = regexp.MustCompile(`^[;&|]?[ \t]*(?:source|\.)[ \t]+`)

func bashPathSuffix(s string) string {
	s = strings.TrimSpace(s)
	if loc := bashSourceHeadRe.FindStringIndex(s); loc != nil {
		s = s[loc[1]:]
	}
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	}
	return s
}

var bashDirPrefixRe = regexp.MustCompile(`^(?:\$\(dirname[ \t]+"?\$0"?\)|\$\(dirname[ \t]+"?\$\{BASH_SOURCE\[0\]\}"?\)|\$\{BASH_SOURCE(?:\[0\])?%\/\*\})/`)

func bashDirTarget(s string) []string {
	s = bashPathSuffix(s)
	s = bashDirPrefixRe.ReplaceAllString(s, "")
	if s == "" || strings.ContainsAny(s, "$`") {
		return nil
	}
	return []string{s}
}

func bashLiteralTarget(s string) []string {
	s = bashPathSuffix(s)
	if s == "" || strings.ContainsAny(s, "$`") {
		return nil
	}
	return []string{s}
}

var bashCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:     "bash",
	Language: ssaconfig.BASH,
	Profile:  planscan.ProfileHash,
	Syntax:   planscan.SyntaxOptions{HashBoundary: true, Heredoc: true},
	Rules: []planscan.RuleSpec{
		{
			ID: 0, Role: planscan.RoleImport, EdgeKind: "source", DependencyOnly: true,
			Expr:    `(?m)(?:^|[;&|][ \t]*)[ \t]*(?:source|\.)[ \t]+(?:"(?:\$\(dirname[ \t]+"?\$0"?\)|\$\(dirname[ \t]+"?\$\{BASH_SOURCE\[0\]\}"?\)|\$\{BASH_SOURCE(?:\[0\])?%/\*\})/[^"\r\n$]+"|(?:\$\(dirname[ \t]+"?\$0"?\)|\$\{BASH_SOURCE(?:\[0\])?%/\*\})/[^\s"'#;&|$]+)`,
			Extract: bashDirTarget,
		},
		{
			ID: 1, Role: planscan.RoleImport, EdgeKind: "source", DependencyOnly: true,
			Expr:    `(?m)(?:^|[;&|][ \t]*)[ \t]*(?:source|\.)[ \t]+(?:'[^'\r\n]+'|"[^"\r\n$` + "`" + `]+"|[^\s"'#;&|$` + "`" + `]+)`,
			Extract: bashLiteralTarget,
		},
		{
			ID: 2, Role: planscan.RoleDynamicFallback, DependencyOnly: true,
			Expr: `(?m)(?:^|[;&|][ \t]*)[ \t]*(?:source[ \t]+|\.[ \t]+)`,
		},
	},
	PartitionMode:   planscan.PartitionByFile,
	UnitKeyPrefix:   "bash:",
	DeclaredLibrary: true,
	ResolveMode:     planscan.ResolveByRelativeFile,
})

// PlanCompileUnits creates one unit per script. Dependency planning scans each
// script once with minirehs only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return bashCompileUnitPlanner.Plan(fs, files, opts)
}
