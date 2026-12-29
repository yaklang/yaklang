package objc2ssa

import (
	"regexp"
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

type objcPlannerExtra struct {
	Modules []string
}

func objcPlannerReadFile(fs filesys_interface.FileSystem, file string) ([]byte, error) {
	raw, err := cunit.ReadSourceRaw(fs, file)
	if err != nil {
		return nil, err
	}
	if cunit.HasMacroIncludeOrImportRaw(raw) {
		return []byte(ssa.ReadUnitSource(fs, file)), nil
	}
	return raw, nil
}

var objcCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:       "objc",
	Language:   ssaconfig.OBJC,
	Extensions: []string{".m", ".mm", ".h"},
	Profile:    planscan.ProfileObjC,
	Rules: []planscan.RuleSpec{
		{ID: objcRuleInclude, Role: planscan.RoleCustom, Expr: `(?m)^[ \t]*#[ \t]*include\b(?:[^\r\n]*\\\r?\n)*[^\r\n]*`, DependencyOnly: true},
		{ID: objcRuleImportDirective, Role: planscan.RoleCustom, Expr: `(?m)^[ \t]*#[ \t]*import\b(?:[^\r\n]*\\\r?\n)*[^\r\n]*`, DependencyOnly: true},
		{ID: objcRuleModuleImport, Role: planscan.RoleCustom, Expr: `@import\b[^\r\n;{]*`, DependencyOnly: true},
	},
	ReadFile:      objcPlannerReadFile,
	ResolveMode:   planscan.ResolveByRelativeFile,
	ResolveExts:   objcIncludeExtCandidates,
	PartitionMode: planscan.PartitionByDirectory,
	ExtractCustom: func(_ string, res planscan.ScanResult, facts *planscan.FileFacts) {
		extra, _ := facts.Extra.(*objcPlannerExtra)
		if extra == nil {
			extra = &objcPlannerExtra{}
			facts.Extra = extra
		}
		for _, m := range res.Matches {
			snippet := string(res.Masked[m.From:m.To])
			switch m.ID {
			case objcRuleInclude, objcRuleImportDirective:
				if raw, ok := cunit.ParseIncludeDirective(snippet, nil); ok {
					facts.Imports = append(facts.Imports, planscan.ImportRef{Kind: "include", Raw: raw})
				}
			case objcRuleModuleImport:
				if match := objcModuleImportParseRe.FindStringSubmatch(snippet); match != nil {
					if module := strings.TrimRight(match[1], "."); module != "" {
						extra.Modules = append(extra.Modules, module)
					}
				}
			}
		}
	},
	ResolveExtra: func(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, idx planscan.PlanIndex) []ssa.UnitRef {
		var edges []ssa.UnitRef
		for _, unit := range units {
			if unit == nil {
				continue
			}
			for _, file := range unit.Files {
				fact := facts[ssa.NormalizeUnitPath(fs, file)]
				if fact == nil {
					continue
				}
				extra, _ := fact.Extra.(*objcPlannerExtra)
				if extra == nil {
					continue
				}
				for _, module := range extra.Modules {
					for _, to := range resolveObjCModule(fs, units, idx.FileToKey, module) {
						if to != "" && to != unit.Key {
							edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "module", Raw: module})
						}
					}
				}
			}
		}
		return edges
	},
})

// PlanCompileUnits partitions by directory and extracts #include, #import
// and project @import edges only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return objcCompileUnitPlanner.Plan(fs, files, opts)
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

var objcModuleImportParseRe = regexp.MustCompile(`@import\s+([A-Za-z_$][A-Za-z0-9_$.]*)`)

func scanObjCFileWithSession(session *planscan.Session, src []byte) (includes, modules []string, hasMacro bool) {
	res, err := session.ScanSource(src, planscan.CommentFamilyC, planscan.MaskConfig{})
	if err != nil {
		return nil, nil, false
	}
	for _, m := range res.Matches {
		snippet := string(res.Masked[m.From:m.To])
		switch m.ID {
		case objcRuleInclude, objcRuleImportDirective:
			if raw, ok := cunit.ParseIncludeDirective(snippet, &hasMacro); ok {
				includes = append(includes, raw)
			}
		case objcRuleModuleImport:
			if match := objcModuleImportParseRe.FindStringSubmatch(snippet); match != nil {
				if module := strings.TrimRight(match[1], "."); module != "" {
					modules = append(modules, module)
				}
			}
		}
	}
	return includes, modules, hasMacro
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
			norm := "/" + ssa.NormalizeUnitPath(fs, file) + "/"
			matched := false
			for _, needle := range needles {
				if len(needle) > 0 && strings.Contains(norm, "/"+strings.Join(needle, "/")+"/") {
					matched = true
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
