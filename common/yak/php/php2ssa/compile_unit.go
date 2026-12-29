package php2ssa

import (
	"regexp"
	"strings"

	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const phpRuleIncludeAll minirehs.PatternID = 0

var phpPlanRules = planscan.MustRuleSet("php",
	planscan.Rule{
		ID:   phpRuleIncludeAll,
		Expr: `(?i)\b(?:require|include)(?:_once)?\b[^\r\n;]*`,
	},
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

type phpPlannerExtra struct {
	Dirs []string
}

var phpCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:                 "php",
	Language:             ssaconfig.PHP,
	Extensions:           []string{".php"},
	Rules:                []planscan.RuleSpec{{ID: phpRuleIncludeAll, Role: planscan.RoleCustom, Expr: `(?i)\b(?:require|include)(?:_once)?\b[^\r\n;]*`, DependencyOnly: true}},
	PartitionMode:        planscan.PartitionByDirectory,
	ResolveMode:          planscan.ResolveByRelativeFile,
	ResolveExts:          []string{".php"},
	NeedFullCodeWhenDeps: true,
	ExtractCustom: func(file string, res planscan.ScanResult, facts *planscan.FileFacts) {
		extra, _ := facts.Extra.(*phpPlannerExtra)
		if extra == nil {
			extra = &phpPlannerExtra{}
			facts.Extra = extra
		}
		for _, m := range res.Matches {
			snippet := string(res.Masked[m.From:m.To])
			raw, kind, ok := phpParseIncludeSnippet(snippet)
			if !ok {
				facts.DynamicAll = true
				continue
			}
			switch kind {
			case phpIncludeLiteral:
				facts.Imports = append(facts.Imports, planscan.ImportRef{Kind: "require", Raw: raw})
			case phpIncludeDir:
				extra.Dirs = append(extra.Dirs, raw)
			default:
				facts.DynamicAll = true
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
				extra, _ := fact.Extra.(*phpPlannerExtra)
				if extra == nil {
					continue
				}
				for _, raw := range extra.Dirs {
					target := ssa.CleanUnitPath(fs, fs.Join(ssa.UnitDir(fs, file), strings.TrimPrefix(raw, "/")))
					if to := idx.FileToKey[ssa.NormalizeUnitPath(fs, target)]; to != "" && to != unit.Key {
						edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "require", Raw: raw})
					}
				}
			}
		}
		return edges
	},
})

// PlanCompileUnits partitions files by directory. Include/require edges are
// scanned only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return phpCompileUnitPlanner.Plan(fs, files, opts)
}

func phpUnitDependencies(fs filesys_interface.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
	session, err := planscan.OpenSession(phpPlanRules, phpPlanRules.Allowed(true))
	if err != nil {
		return nil
	}
	defer session.Close()
	return phpUnitDependenciesWithSession(session, fs, units)
}

const (
	phpIncludeLiteral = iota
	phpIncludeDir
	phpIncludeDynamic
)

var (
	phpIncludeLeadRe   = regexp.MustCompile(`(?i)^\s*(?:require|include)(?:_once)?\s*`)
	phpDirConcatRe     = regexp.MustCompile(`^\s*\(?\s*(?:__DIR__|dirname\s*\(\s*__FILE__\s*\))\s*\.\s*(?:"((?:\\.|[^"\\\r\n])*)"|'((?:\\.|[^'\\\r\n])*)')`)
	phpLiteralTargetRe = regexp.MustCompile(`^\s*\(?\s*(?:"((?:\\.|[^"\\\r\n])*)"|'((?:\\.|[^'\\\r\n])*)')`)
)

func phpFirstGroup(m []string) string {
	if len(m) > 1 && m[1] != "" {
		return m[1]
	}
	if len(m) > 2 {
		return m[2]
	}
	return ""
}

func phpParseIncludeSnippet(snippet string) (raw string, kind int, ok bool) {
	loc := phpIncludeLeadRe.FindStringIndex(snippet)
	if loc == nil {
		return "", phpIncludeDynamic, false
	}
	rest := snippet[loc[1]:]
	if match := phpDirConcatRe.FindStringSubmatch(rest); match != nil {
		return phpFirstGroup(match), phpIncludeDir, true
	}
	if match := phpLiteralTargetRe.FindStringSubmatch(rest); match != nil {
		return phpFirstGroup(match), phpIncludeLiteral, true
	}
	return "", phpIncludeDynamic, true
}

func scanPHPIncludesWithSession(session *planscan.Session, src []byte) (literals []string, dirs []string, dynamic bool) {
	res, err := session.ScanSource(src, planscan.CommentFamilyC, planscan.MaskConfig{HashComments: true})
	if err != nil {
		return nil, nil, false
	}
	for _, m := range res.Matches {
		snippet := string(res.Masked[m.From:m.To])
		raw, kind, ok := phpParseIncludeSnippet(snippet)
		if !ok {
			dynamic = true
			continue
		}
		switch kind {
		case phpIncludeLiteral:
			literals = append(literals, raw)
		case phpIncludeDir:
			dirs = append(dirs, raw)
		default:
			dynamic = true
		}
	}
	return literals, dirs, dynamic
}

func phpUnitDependenciesWithSession(session *planscan.Session, fs filesys_interface.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
	fileToKey := ssa.UnitFileIndex(fs, units)
	pathToKey := ssa.UnitPathIndex(units)
	var edges []ssa.UnitRef
	for _, unit := range units {
		for _, file := range unit.Files {
			if !strings.EqualFold(fs.Ext(file), ".php") {
				continue
			}
			src := ssa.ReadUnitSource(fs, file)
			literals, dirs, dynamic := scanPHPIncludesWithSession(session, []byte(src))
			for _, raw := range literals {
				if to := ssa.ResolveRelativeImportUnit(fs, pathToKey, fileToKey, file, raw, []string{".php"}); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "require", Raw: raw})
				}
			}
			for _, raw := range dirs {
				target := ssa.CleanUnitPath(fs, fs.Join(ssa.UnitDir(fs, file), strings.TrimPrefix(raw, "/")))
				if to := fileToKey[ssa.NormalizeUnitPath(fs, target)]; to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "require", Raw: raw})
				}
			}
			if dynamic {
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
	session, err := planscan.OpenSession(phpPlanRules, phpPlanRules.Allowed(true))
	if err != nil {
		return false
	}
	defer session.Close()
	_, _, dynamic := scanPHPIncludesWithSession(session, []byte(src))
	return dynamic
}
