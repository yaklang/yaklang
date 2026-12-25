package php2ssa

import (
	"regexp"
	"strings"

	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

var (
	phpRequireRe = regexp.MustCompile(`(?i)\b(?:require|include)(?:_once)?\s*\(?\s*['"]([^'"]+)['"]`)
	// phpRequireDirRe matches the __DIR__-anchored form, which is the normal way
	// PHP builds an absolute include path: require __DIR__ . "/lib/x.php".
	phpRequireDirRe = regexp.MustCompile(`(?i)\b(?:require|include)(?:_once)?\s*\(?\s*(?:__DIR__|dirname\s*\(\s*__FILE__\s*\))\s*\.\s*['"]([^'"]+)['"]`)
	// phpIncludeDirectiveRe matches every include/require directive, literal or
	// not. Comparing its count with the resolvable forms finds the dynamic ones.
	phpIncludeDirectiveRe = regexp.MustCompile(`(?i)\b(?:require|include)(?:_once)?\b`)
)

// CompileCapabilities reports PHP's scheduler policy: pre-handlers run in
// parallel while body builds stay serial, and the static include graph is
// complete because dynamic includes emit UnitRefKindDynamicAll.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{
		DependencyGraphComplete:  true,
		ConcurrentUnitPreHandler: true,
	}
}

// PlanCompileUnits partitions files by directory. Include/require edges are
// scanned only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	units := ssa.DefaultPartitionCompileUnits(ssaconfig.PHP, fs, files)
	if !opts.IncludeDependencies {
		return units, nil
	}
	return units, phpUnitDependencies(fs, units)
}

func phpUnitDependencies(fs filesys_interface.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
	fileToKey := ssa.UnitFileIndex(fs, units)
	pathToKey := ssa.UnitPathIndex(units)
	var edges []ssa.UnitRef
	for _, unit := range units {
		for _, file := range unit.Files {
			if !strings.EqualFold(fs.Ext(file), ".php") {
				continue
			}
			src := ssa.ReadUnitSource(fs, file)
			for _, match := range phpRequireRe.FindAllStringSubmatch(src, -1) {
				raw := match[1]
				if to := ssa.ResolveRelativeImportUnit(fs, pathToKey, fileToKey, file, raw, []string{".php"}); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "require", Raw: raw})
				}
			}
			for _, match := range phpRequireDirRe.FindAllStringSubmatch(src, -1) {
				raw := match[1]
				target := ssa.CleanUnitPath(fs, fs.Join(ssa.UnitDir(fs, file), strings.TrimPrefix(raw, "/")))
				if to := fileToKey[ssa.NormalizeUnitPath(fs, target)]; to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "require", Raw: raw})
				}
			}
			if hasDynamicPHPInclude(src) {
				// The target is only known at run time. Compiling the whole
				// project is the only answer that cannot drop included code.
				edges = append(edges, ssa.UnitRef{From: unit.Key, Kind: ssa.UnitRefKindDynamicAll, Raw: file})
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}

// hasDynamicPHPInclude reports whether src has an include/require whose operand
// is not a resolvable literal path.
func hasDynamicPHPInclude(src string) bool {
	literal := len(phpRequireRe.FindAllStringIndex(src, -1)) + len(phpRequireDirRe.FindAllStringIndex(src, -1))
	directive := len(phpIncludeDirectiveRe.FindAllStringIndex(src, -1))
	return directive > literal
}
