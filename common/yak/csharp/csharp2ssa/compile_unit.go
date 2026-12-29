package csharp2ssa

import (
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// CompileCapabilities reports a complete static using graph. C# remains
// serial for unit pre-handling and body builds.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

var csharpCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:          "csharp",
	Language:      ssaconfig.CSHARP,
	Extensions:    []string{".cs"},
	Profile:       planscan.ProfileCSharp,
	NeedFullCode:  true,
	PartitionMode: planscan.PartitionByPackage,
	UnitKeyPrefix: "csharp:",
	Preprocess:    maskCSharpInactive,
	Rules: []planscan.RuleSpec{
		{ID: csharpRuleNamespace, Role: planscan.RoleCustom, Expr: `\bnamespace\s+[A-Za-z_@][A-Za-z0-9_.@\s]*?(?:\{|;)`},
		{ID: csharpRuleUsing, Role: planscan.RoleCustom, Expr: `\b(?:global\s+)?using\s+(?:static\s+)?[^;{}]+;`},
	},
})

func (s *SSABuilder) csharpPostPartition(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts) []*ssa.CompileUnit {
	var allFiles []string
	for _, unit := range units {
		if unit != nil {
			allFiles = append(allFiles, unit.Files...)
		}
	}
	sort.Strings(allFiles)
	globalFiles := make(map[string]bool)
	globalDirectives := make([]string, 0)
	for _, file := range allFiles {
		if !strings.EqualFold(fs.Ext(file), ".cs") {
			continue
		}
		fact := facts[ssa.NormalizeUnitPath(fs, file)]
		if fact == nil {
			continue
		}
		scan, _ := fact.Extra.(*csharpFileScan)
		if scan == nil || len(scan.globalDirectives) == 0 {
			continue
		}
		globalFiles[file] = true
		globalDirectives = append(globalDirectives, scan.globalDirectives...)
	}
	// Replace, rather than append, so reusing an SSABuilder cannot carry
	// globals into the next project.
	s.prepareGlobalUsings(globalDirectives)
	for _, unit := range units {
		if unit == nil {
			continue
		}
		sort.SliceStable(unit.Files, func(i, j int) bool {
			leftGlobal, rightGlobal := globalFiles[unit.Files[i]], globalFiles[unit.Files[j]]
			if leftGlobal != rightGlobal {
				return leftGlobal
			}
			return unit.Files[i] < unit.Files[j]
		})
	}
	return units
}

func (s *SSABuilder) csharpResolveExtra(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
	fileScans := make(map[string]csharpFileScan)
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			if !strings.EqualFold(fs.Ext(file), ".cs") {
				continue
			}
			fact := facts[ssa.NormalizeUnitPath(fs, file)]
			if fact == nil {
				continue
			}
			if scan, ok := fact.Extra.(*csharpFileScan); ok && scan != nil {
				fileScans[ssa.NormalizeUnitPath(fs, file)] = *scan
			}
		}
	}
	return s.csharpUnitDependencies(fs, units, fileScans)
}

func csharpExtractCustom(_ string, res planscan.ScanResult, facts *planscan.FileFacts) {
	scan := scanCSharpResult(res)
	if scan.namespaceName != "" {
		facts.CurrentPackages = []string{scan.namespaceName}
	}
	facts.Extra = &scan
}

// PlanCompileUnits scans each .cs file once for namespaces, usings and global
// using directives. Dependency edges reuse that scan map when requested.
func (s *SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	s.constructors.reset()
	s.declaredTypes.reset()
	return csharpCompileUnitPlanner.PlanWithHooks(fs, files, opts, planscan.PlanHooks{
		ExtractCustom: csharpExtractCustom,
		PostPartition: s.csharpPostPartition,
		ResolveExtra:  s.csharpResolveExtra,
	})
}

func (s *SSABuilder) csharpUnitDependencies(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, fileScans map[string]csharpFileScan) []ssa.UnitRef {
	namespaceIndex := ssa.NewUniqueStringIndex()
	for _, unit := range units {
		if unit == nil {
			continue
		}
		if strings.HasPrefix(unit.Key, "csharp:") {
			namespaceIndex.Add(strings.TrimPrefix(unit.Key, "csharp:"), unit.Key)
		}
		// One C# file may legally contain sibling namespace declarations or
		// nested block namespaces. The file still belongs to one compile unit,
		// but every fully-qualified namespace it declares must resolve back to
		// that unit when another file imports it.
		for _, file := range unit.Files {
			if !strings.EqualFold(fs.Ext(file), ".cs") {
				continue
			}
			cacheKey := ssa.NormalizeUnitPath(fs, file)
			scan, ok := fileScans[cacheKey]
			if !ok {
				scan = scanCSharpFile(ssa.ReadUnitSource(fs, file))
			}
			for _, namespaceName := range scan.namespaceNames {
				namespaceIndex.Add(namespaceName, unit.Key)
			}
		}
	}
	nsToKey := namespaceIndex.Values()
	var edges []ssa.UnitRef
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			if !strings.EqualFold(fs.Ext(file), ".cs") {
				continue
			}
			cacheKey := ssa.NormalizeUnitPath(fs, file)
			scan, ok := fileScans[cacheKey]
			if !ok {
				scan = scanCSharpFile(ssa.ReadUnitSource(fs, file))
			}
			for _, using := range scan.usings {
				if using.global {
					continue
				}
				raw := strings.ReplaceAll(stripGenericSuffix(using.target), "global::", "")
				if to := resolveCSharpUsing(nsToKey, raw); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "using", Raw: raw})
				}
			}
		}
	}

	// A global namespace/alias/static import is also a dependency of every
	// consumer unit, not merely of the file where the directive is written. The
	// registry is prepared before unit execution, so consumers do not depend on
	// the source unit that happened to declare the directive; retaining only the
	// real target edge also avoids artificial global-unit SCCs.
	globals := s.globalUsings.snapshot()
	globalTargets := append([]string(nil), globals.namespaces...)
	globalTargets = append(globalTargets, globals.statics...)
	for _, target := range globals.aliases {
		globalTargets = append(globalTargets, target)
	}
	for _, raw := range globalTargets {
		target := strings.ReplaceAll(stripGenericSuffix(raw), "global::", "")
		to := resolveCSharpUsing(nsToKey, target)
		if to == "" {
			continue
		}
		for _, unit := range units {
			if unit != nil && unit.Key != to {
				edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "global-using-target", Raw: raw})
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}

func resolveCSharpUsing(nsToKey map[string]string, raw string) string {
	if key := nsToKey[raw]; key != "" {
		return key
	}
	best := ""
	for ns := range nsToKey {
		if strings.HasPrefix(raw, ns+".") && len(ns) > len(best) {
			best = ns
		}
	}
	if best == "" {
		return ""
	}
	return nsToKey[best]
}
