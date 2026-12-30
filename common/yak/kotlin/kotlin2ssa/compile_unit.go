package kotlin2ssa

import (
	"regexp"
	"strings"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const kotlinMaxFilesPerUnit = 64

const kotlinDottedSegment = "`[^`\\r\\n]+`|[A-Za-z_$][A-Za-z0-9_$]*"

var (
	kotlinPackageParseRe = regexp.MustCompile("(?m)^[ \\t]*package[ \\t]+((?:" + kotlinDottedSegment + ")(?:[ \\t]*\\.[ \\t]*(?:" + kotlinDottedSegment + "))*)")
	kotlinImportParseRe  = regexp.MustCompile("(?m)^[ \\t]*import[ \\t]+((?:" + kotlinDottedSegment + ")(?:[ \\t]*\\.[ \\t]*(?:" + kotlinDottedSegment + "))*\\.?\\*?)")
	kotlinSpaceDotRe     = regexp.MustCompile(`[ \t]*\.[ \t]*`)
	kotlinHeaderStopRe   = regexp.MustCompile(`(?m)^(?:import|public|class|interface|enum|record|sealed|data|open|abstract|fun|val|var|object)\b`)
)

func cleanKotlinDotted(raw string) string {
	raw = kotlinSpaceDotRe.ReplaceAllString(raw, ".")
	raw = strings.ReplaceAll(raw, "`", "")
	return strings.TrimSuffix(strings.TrimSpace(raw), ".*")
}

// CompileCapabilities reports a complete static package/import graph for
// Kotlin source files.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

var kotlinCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:              "kotlin",
	Language:          ssaconfig.KOTLIN,
	Extensions:        []string{".kt"},
	DepOnlyExtensions: []string{".kts"},
	Profile:           planscan.ProfileC,
	Syntax:            planscan.SyntaxOptions{Nested: true, Triple: true},
	Rules: []planscan.RuleSpec{
		{
			ID: 0, Role: planscan.RolePackage,
			Expr:      `(?m)^[ \t]*package[ \t]+[^\r\n;{]+`,
			ExtractRe: kotlinPackageParseRe, Normalize: cleanKotlinDotted,
		},
		{
			ID: 1, Role: planscan.RoleImport, EdgeKind: "import",
			Expr:      `(?m)^[ \t]*import[ \t]+[^\r\n;]+`,
			ExtractRe: kotlinImportParseRe, Normalize: cleanKotlinDotted,
			DependencyOnly: true,
		},
	},
	PartitionMode:      planscan.PartitionByPackage,
	UnitKeyPrefix:      "kotlin:",
	MaxFilesPerUnit:    kotlinMaxFilesPerUnit,
	QualifiedRefs:      true,
	HeaderStopRe:       kotlinHeaderStopRe,
	HeaderStopPartOnly: true,
	ResolveMode:        planscan.ResolveByPackagePrefix,
})

// PlanCompileUnits scans each Kotlin file once with minirehs. Files with a
// package header form package units; scripts and package-less files stay
// directory units.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return kotlinCompileUnitPlanner.Plan(fs, files, opts)
}
