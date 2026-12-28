package php2ssa

import (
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

// PlanCompileUnits partitions files by directory. Include/require edges are
// scanned only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	units := ssa.DefaultPartitionCompileUnits(ssaconfig.PHP, fs, files)
	if !opts.IncludeDependencies {
		return units, nil
	}
	session, err := planscan.OpenSession(phpPlanRules, phpPlanRules.Allowed(true))
	if err != nil {
		return units, nil
	}
	defer session.Close()
	return units, phpUnitDependenciesWithSession(session, fs, units)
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

func phpSkipSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n') {
		i++
	}
	return i
}

func phpReadQuoted(s string, i int) (string, int, bool) {
	if i >= len(s) || (s[i] != '\'' && s[i] != '"') {
		return "", i, false
	}
	quote := s[i]
	start := i + 1
	end := start
	for end < len(s) && s[end] != quote && s[end] != '\r' && s[end] != '\n' {
		end++
	}
	if end >= len(s) || s[end] != quote {
		return "", i, false
	}
	return s[start:end], end + 1, true
}

func phpParseIncludeSnippet(snippet string) (raw string, kind int, ok bool) {
	i := 0
	// Move past require/include and optional _once.
	for i < len(snippet) && (snippet[i] == '_' || snippet[i] >= 'a' && snippet[i] <= 'z' || snippet[i] >= 'A' && snippet[i] <= 'Z') {
		i++
	}
	i = phpSkipSpace(snippet, i)
	if i < len(snippet) && snippet[i] == '(' {
		i++
		i = phpSkipSpace(snippet, i)
	}
	if i >= len(snippet) {
		return "", phpIncludeDynamic, false
	}
	// __DIR__ . "relative"
	if strings.HasPrefix(snippet[i:], "__DIR__") {
		j := phpSkipSpace(snippet, i+len("__DIR__"))
		if j < len(snippet) && snippet[j] == '.' {
			j = phpSkipSpace(snippet, j+1)
			if lit, _, ok := phpReadQuoted(snippet, j); ok {
				return lit, phpIncludeDir, true
			}
		}
		return "", phpIncludeDynamic, true
	}
	// dirname(__FILE__) . "relative"
	if strings.HasPrefix(snippet[i:], "dirname") {
		j := phpSkipSpace(snippet, i+len("dirname"))
		if j < len(snippet) && snippet[j] == '(' {
			j = phpSkipSpace(snippet, j+1)
			if strings.HasPrefix(snippet[j:], "__FILE__") {
				j = phpSkipSpace(snippet, j+len("__FILE__"))
				if j < len(snippet) && snippet[j] == ')' {
					j = phpSkipSpace(snippet, j+1)
					if j < len(snippet) && snippet[j] == '.' {
						j = phpSkipSpace(snippet, j+1)
						if lit, _, ok := phpReadQuoted(snippet, j); ok {
							return lit, phpIncludeDir, true
						}
					}
				}
			}
		}
		return "", phpIncludeDynamic, true
	}
	if lit, _, ok := phpReadQuoted(snippet, i); ok {
		return lit, phpIncludeLiteral, true
	}
	return "", phpIncludeDynamic, true
}

func scanPHPIncludesWithSession(session *planscan.Session, src []byte) (literals []string, dirs []string, dynamic bool) {
	masked, matches, err := session.ScanSource(src, planscan.CommentFamilyC, planscan.MaskConfig{HashComments: true})
	if err != nil {
		return nil, nil, false
	}
	for _, m := range matches {
		snippet := string(planscan.MaskedSlice(masked, m))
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
