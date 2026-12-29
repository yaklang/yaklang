package bash2ssa

import (
	"path"
	"regexp"
	"strings"

	"github.com/yaklang/minirehs"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const (
	bashRuleSource minirehs.PatternID = iota
	bashRuleDotSpace
	bashRuleDotTab
)

var bashPlanRules = planscan.MustRuleSet("bash",
	planscan.Rule{
		ID:   bashRuleSource,
		Expr: `(?m)(?:^|[;&|][ \t]*)source[ \t]+[^\r\n#;&|]+`,
	},
	planscan.Rule{
		ID:   bashRuleDotSpace,
		Expr: `(?m)(?:^|[;&|][ \t]*)\. [^\r\n#;&|]+`,
	},
	planscan.Rule{
		ID:   bashRuleDotTab,
		Expr: `(?m)(?:^|[;&|][ \t]*)\.\t[^\r\n#;&|]+`,
	},
)

var bashMaskConfig = planscan.MaskConfig{
	HashBoundaryOnly: true,
	BashHeredoc:      true,
}

// CompileCapabilities reports a complete static graph: literal source/.
// operands resolve to project scripts and dynamic operands emit DynamicAll.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

var bashCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:     "bash",
	Language: ssaconfig.BASH,
	Profile:  planscan.ProfileBash,
	Rules: []planscan.RuleSpec{
		{ID: bashRuleSource, Role: planscan.RoleCustom, Expr: `(?m)(?:^|[;&|][ \t]*)source[ \t]+[^\r\n#;&|]+`, DependencyOnly: true},
		{ID: bashRuleDotSpace, Role: planscan.RoleCustom, Expr: `(?m)(?:^|[;&|][ \t]*)\. [^\r\n#;&|]+`, DependencyOnly: true},
		{ID: bashRuleDotTab, Role: planscan.RoleCustom, Expr: `(?m)(?:^|[;&|][ \t]*)\.\t[^\r\n#;&|]+`, DependencyOnly: true},
	},
	PartitionMode:        planscan.PartitionByFile,
	UnitKeyPrefix:        "bash:",
	DeclaredLibrary:      true,
	ResolveMode:          planscan.ResolveByRelativeFile,
	NeedFullCodeWhenDeps: true,
	ExtractCustom: func(_ string, res planscan.ScanResult, facts *planscan.FileFacts) {
		for _, m := range res.Matches {
			snippet := string(res.Masked[m.From:m.To])
			word, dynamic, ok := bashSourceWord(m.ID, snippet)
			if !ok {
				continue
			}
			if dynamic {
				facts.DynamicAll = true
				continue
			}
			facts.Imports = append(facts.Imports, planscan.ImportRef{Kind: "source", Raw: word})
		}
	},
})

// PlanCompileUnits creates one unit per script. Dependency planning scans each
// script once with minirehs only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return bashCompileUnitPlanner.Plan(fs, files, opts)
}

func bashSourceWord(ruleID minirehs.PatternID, snippet string) (word string, dynamic, ok bool) {
	s := strings.TrimLeft(snippet, " \t;&|")
	var rest string
	switch ruleID {
	case bashRuleSource:
		if !strings.HasPrefix(s, "source") {
			return "", false, false
		}
		rest = s[len("source"):]
	case bashRuleDotSpace, bashRuleDotTab:
		if !strings.HasPrefix(s, ".") {
			return "", false, false
		}
		rest = s[len("."):]
	default:
		return "", false, false
	}
	if rest == "" || !(rest[0] == ' ' || rest[0] == '\t') {
		return "", false, false
	}
	word = readBashWord(strings.TrimLeft(rest, " \t"))
	if word == "" {
		return "", false, false
	}
	if normalized, ok := normalizeBashSourceWord(word); ok {
		return normalized, false, true
	}
	if target, ok := staticBashWord(word); ok {
		return target, false, true
	}
	return word, true, true
}

var bashWordRe = regexp.MustCompile(`^(?:\\.|"(?:\\.|[^"\\])*"|'[^']*'|[^\s"'\\])+`)

// readBashWord extracts the first shell word while preserving quotes and
// $(...) expansions. Only whitespace at top-level ends the word.
func readBashWord(s string) string {
	return bashWordRe.FindString(s)
}

// normalizeBashSourceWord recognizes the common heredoc-free relative source
// idioms that use dirname/BASH_SOURCE. The returned value is relative to the
// importing script directory.
func normalizeBashSourceWord(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 2 && (raw[0] == '"' || raw[0] == '\'') && raw[len(raw)-1] == raw[0] {
		raw = raw[1 : len(raw)-1]
	}
	for _, prefix := range []string{
		`$(dirname "$0")/`,
		`$(dirname $0)/`,
		`$(dirname "${BASH_SOURCE[0]}")/`,
		`$(dirname "${BASH_SOURCE}")/`,
		`$(dirname $BASH_SOURCE)/`,
		`${BASH_SOURCE[0]%/*}/`,
		`${BASH_SOURCE%/*}/`,
	} {
		if strings.HasPrefix(raw, prefix) {
			rest := raw[len(prefix):]
			if rest != "" && !strings.ContainsAny(rest, "$`") {
				return rest, true
			}
		}
	}
	return "", false
}

// staticBashWord returns the literal path when the word has no shell
// expansion. Quoted words without expansions are accepted.
func staticBashWord(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if len(raw) >= 2 && (raw[0] == '"' || raw[0] == '\'') && raw[len(raw)-1] == raw[0] {
		inner := raw[1 : len(raw)-1]
		if strings.ContainsAny(inner, "$`") {
			return "", false
		}
		return inner, true
	}
	if strings.ContainsAny(raw, "$`") {
		return "", false
	}
	if strings.ContainsAny(raw, "'\"\\ \t\r\n") {
		return "", false
	}
	return raw, true
}

func resolveBashScript(fs fi.FileSystem, fileToKey map[string]string, importerFile, target string) (string, bool) {
	if strings.HasPrefix(target, "/") {
		key := fileToKey[ssa.NormalizeUnitPath(fs, target)]
		return key, key != ""
	}
	candidates := []string{
		path.Join(ssa.UnitDir(fs, importerFile), target),
		target,
	}
	for _, candidate := range candidates {
		if key := fileToKey[ssa.NormalizeUnitPath(fs, candidate)]; key != "" {
			return key, true
		}
	}
	return "", false
}
