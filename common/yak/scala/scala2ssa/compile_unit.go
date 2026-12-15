package scala2ssa

import (
	"regexp"
	"strings"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A qualified call may use an object in a later directory, even with no
// explicit import. Order those directories ahead of the caller. The
// declaration index, rather than a textual match, resolves each call.
const scalaWord = "(`[^`\\r\\n]+`|[\\pL_$][\\pL\\pN_$]*)"

var (
	declarationHint = regexp.MustCompile(`\b(?:object|class)\s+` + scalaWord)
	referenceHint   = regexp.MustCompile(scalaWord + `\s*[.(\[]|\bnew\s+` + scalaWord)
	importHint      = regexp.MustCompile(`\bimport\s+[^;\n\r]+`)
	importedWord    = regexp.MustCompile(scalaWord)
)

func (*SSABuilder) CompileUnitDependencies(fs fi.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
	if len(units) < 2 {
		return nil
	}
	providers := make(map[string]map[string]bool)
	references := make(map[string]map[string]bool)
	for _, u := range units {
		refs := make(map[string]bool)
		references[u.Key] = refs
		for _, file := range u.Files {
			src := ssa.ReadUnitSource(fs, file)
			for _, match := range declarationHint.FindAllStringSubmatch(src, -1) {
				name := match[1]
				if providers[name] == nil {
					providers[strings.Clone(name)] = make(map[string]bool)
				}
				providers[name][u.Key] = true
			}
			for _, match := range referenceHint.FindAllStringSubmatch(src, -1) {
				refs[strings.Clone(match[1]+match[2])] = true
			}
			for _, line := range importHint.FindAllString(src, -1) {
				for _, name := range importedWord.FindAllString(line, -1) {
					refs[strings.Clone(name)] = true
				}
			}
		}
	}
	var edges []ssa.UnitRef
	for key, names := range references {
		for name := range names {
			for target := range providers[name] {
				if target != key {
					edges = append(edges, ssa.UnitRef{From: key, To: target, Kind: "template"})
				}
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}

// The index records each file once and can be populated ahead of its
// build batch when declarations in different directories form a cycle.
func (*SSABuilder) PredeclareSplitCycles() bool { return true }
