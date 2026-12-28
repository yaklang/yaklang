package objc2ssa

import (
	"sort"
	"strings"

	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/cfamily/cunit"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// objcIncludeExtCandidates are extensions tried when an include path has no
// extension (e.g. `#include "util"`).
var objcIncludeExtCandidates = []string{".h", ".m", ".mm"}

const (
	objcRuleInclude minirehs.PatternID = iota
	objcRuleImportDirective
	objcRuleModuleImport
)

var objcPlanRules = planscan.MustRuleSet("objc",
	planscan.Rule{
		ID:             objcRuleInclude,
		Expr:           `(?m)^[ \t]*#[ \t]*include\b(?:[^\r\n]*\\\r?\n)*[^\r\n]*`,
		DependencyOnly: true,
	},
	planscan.Rule{
		ID:             objcRuleImportDirective,
		Expr:           `(?m)^[ \t]*#[ \t]*import\b(?:[^\r\n]*\\\r?\n)*[^\r\n]*`,
		DependencyOnly: true,
	},
	planscan.Rule{
		ID:             objcRuleModuleImport,
		Expr:           `@import\b[^\r\n;{]*`,
		DependencyOnly: true,
	},
)

// CompileCapabilities reports a complete static graph: every #include and
// project @import resolves to the unit that owns the referenced file.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

// PlanCompileUnits partitions by directory and extracts #include, #import
// and project @import edges only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	units := ssa.DefaultPartitionCompileUnits(ssaconfig.OBJC, fs, files)
	if !opts.IncludeDependencies {
		return units, nil
	}
	return units, objcUnitDependencies(fs, units)
}

// objcUnitDependencies scans #include/#import directives and @import modules
// with the shared planscan session. The scan reads raw source; a file with a
// macro include falls back to preprocessed source.
func objcUnitDependencies(fs filesys_interface.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
	fileToKey := ssa.UnitFileIndex(fs, units)
	pathToKey := ssa.UnitPathIndex(units)
	session, err := planscan.OpenSession(objcPlanRules, objcPlanRules.Allowed(true))
	if err != nil {
		return nil
	}
	defer session.Close()
	var edges []ssa.UnitRef
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			ext := strings.ToLower(fs.Ext(file))
			if ext != ".m" && ext != ".mm" && ext != ".h" {
				continue
			}
			data, err := cunit.ReadSourceRaw(fs, file)
			if err != nil {
				continue
			}
			includes, modules, hasMacro := scanObjCFileWithSession(session, data)
			if hasMacro {
				includes, modules, _ = scanObjCFileWithSession(session, []byte(ssa.ReadUnitSource(fs, file)))
			}
			for _, raw := range includes {
				if to := cunit.ResolveInclude(fs, fileToKey, pathToKey, file, raw, objcIncludeExtCandidates); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "include", Raw: raw})
				}
			}
			for _, module := range modules {
				for _, to := range resolveObjCModule(fs, units, fileToKey, module) {
					if to != "" && to != unit.Key {
						edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "module", Raw: module})
					}
				}
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}

func scanObjCFileWithSession(session *planscan.Session, src []byte) (includes, modules []string, hasMacro bool) {
	masked, matches, err := session.ScanSource(src, planscan.CommentFamilyC, planscan.MaskConfig{})
	if err != nil {
		return nil, nil, false
	}
	for _, m := range matches {
		snippet := string(planscan.MaskedSlice(masked, m))
		switch m.ID {
		case objcRuleInclude, objcRuleImportDirective:
			if raw, ok := cunit.ParseIncludeDirective(snippet, &hasMacro); ok {
				includes = append(includes, raw)
			}
		case objcRuleModuleImport:
			if module := parseObjCModuleImportSnippet(snippet); module != "" {
				modules = append(modules, module)
			}
		}
	}
	return includes, modules, hasMacro
}

func parseObjCModuleImportSnippet(snippet string) string {
	s := strings.TrimSpace(snippet)
	if !strings.HasPrefix(s, "@import") {
		return ""
	}
	s = s[len("@import"):]
	if len(s) == 0 || !isObjCModuleSpace(s[0]) {
		return ""
	}
	s = strings.TrimLeft(s, " \t\r\n")
	if s == "" || !isObjCIdentStart(s[0]) {
		return ""
	}
	end := 0
	for end < len(s) {
		c := s[end]
		if isObjCIdentByte(c) || c == '.' {
			end++
			continue
		}
		break
	}
	return strings.TrimRight(s[:end], ".")
}

func isObjCModuleSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

func isObjCIdentStart(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isObjCIdentByte(c byte) bool {
	return isObjCIdentStart(c) || c >= '0' && c <= '9'
}

// resolveObjCModule maps an @import module name to the compile units that
// contain its source files. A dotted module name is tried both as a path
// (`A/B`) and by its leading module (`A`). Project files rooted at or under a
// matching module segment are treated as the module; system modules with no
// project files resolve to no edge.
func resolveObjCModule(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, fileToKey map[string]string, module string) []string {
	module = strings.TrimSpace(strings.ReplaceAll(module, ".", "/"))
	if module == "" {
		return nil
	}
	base := module
	if idx := strings.IndexByte(base, '/'); idx > 0 {
		base = base[:idx]
	}
	match := map[string]struct{}{}
	addKey := func(key string) {
		if key != "" {
			match[key] = struct{}{}
		}
	}
	// Exact project file/framework header candidates.
	candidates := []string{module, base}
	for _, root := range []string{module, base} {
		for _, ext := range objcIncludeExtCandidates {
			candidates = append(candidates, root+ext)
		}
		candidates = append(candidates, root+"/"+base+".h")
	}
	for _, candidate := range candidates {
		norm := ssa.NormalizeUnitPath(fs, candidate)
		addKey(fileToKey[norm])
		if fs.Ext(candidate) == "" {
			for _, ext := range objcIncludeExtCandidates {
				addKey(fileToKey[ssa.NormalizeUnitPath(fs, candidate+ext)])
			}
		}
	}
	needles := [][]string{{module}, {base}}
	if module != base {
		needles = append(needles, strings.Split(module, "/"))
	}
	for _, unit := range units {
		for _, file := range unit.Files {
			norm := ssa.NormalizeUnitPath(fs, file)
			segs := strings.Split(norm, "/")
			matched := false
			for _, needle := range needles {
				if len(needle) == 0 {
					continue
				}
				for i := 0; i+len(needle) <= len(segs); i++ {
					ok := true
					for j := range needle {
						if segs[i+j] != needle[j] {
							ok = false
							break
						}
					}
					if ok {
						matched = true
						break
					}
				}
				if matched {
					break
				}
			}
			if matched {
				addKey(unit.Key)
			}
		}
	}
	keys := make([]string, 0, len(match))
	for key := range match {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
