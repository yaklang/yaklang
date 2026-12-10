package php2ssa

import (
	"regexp"
	"strings"

	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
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

// SupportsConcurrentUnitPreHandler allows independent directory owners to
// register declarations in parallel. The PHP deferred body drain remains
// serial because include execution and the global container are shared.
func (*SSABuilder) SupportsConcurrentUnitPreHandler() bool { return true }

// CompileUnitDependencyGraphComplete reports a static graph for literal
// require/include paths. A dynamic directive emits UnitRefKindDynamicAll so the
// engine keeps every unit instead of guessing a target.
func (*SSABuilder) CompileUnitDependencyGraphComplete() bool { return true }

// CompileUnitDependencies extracts require/include file edges. The graph
// orders directories that include each other even with a serial body drain.
func (*SSABuilder) CompileUnitDependencies(fs filesys_interface.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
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
