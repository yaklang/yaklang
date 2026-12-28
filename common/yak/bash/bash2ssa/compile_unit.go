package bash2ssa

import (
	"path"
	"sort"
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

// PlanCompileUnits creates one unit per script. Dependency planning scans each
// script once with minirehs only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	sort.Strings(files)
	out := make([]*ssa.CompileUnit, 0, len(files))
	fileToKey := make(map[string]string, len(files))
	for _, filename := range files {
		u := &ssa.CompileUnit{
			Key:             "bash:" + ssa.NormalizeUnitPath(fs, filename),
			Path:            ssa.UnitDir(fs, filename),
			Files:           []string{filename},
			Language:        ssaconfig.BASH,
			DeclaredLibrary: true,
		}
		if info, err := fs.Stat(filename); err == nil {
			u.Bytes = info.Size()
		}
		out = append(out, u)
		fileToKey[ssa.NormalizeUnitPath(fs, filename)] = u.Key
	}
	if !opts.IncludeDependencies || len(out) == 0 {
		return out, nil
	}
	session, err := planscan.OpenSession(bashPlanRules, bashPlanRules.Allowed(true))
	if err != nil {
		return out, nil
	}
	defer session.Close()
	var edges []ssa.UnitRef
	for _, u := range out {
		for _, file := range u.Files {
			src := []byte(ssa.ReadUnitSource(fs, file))
			masked, matches, err := session.ScanSource(src, planscan.CommentFamilyHash, bashMaskConfig)
			if err != nil {
				continue
			}
			for _, m := range matches {
				snippet := string(planscan.MaskedSlice(masked, m))
				word, dynamic, ok := bashSourceWord(m.ID, snippet)
				if !ok {
					continue
				}
				if dynamic {
					edges = append(edges, ssa.UnitRef{From: u.Key, Kind: ssa.UnitRefKindDynamicAll, Raw: file})
					continue
				}
				if rel, ok := normalizeBashSourceWord(word); ok {
					if to := fileToKey[ssa.NormalizeUnitPath(fs, path.Join(ssa.UnitDir(fs, file), rel))]; to != "" && to != u.Key {
						edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: "source", Raw: rel})
					}
					continue
				}
				if target, ok := staticBashWord(word); ok {
					if target == "" {
						continue
					}
					if to, found := resolveBashScript(fs, fileToKey, file, target); found {
						if to != u.Key {
							edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: "source", Raw: target})
						}
						continue
					}
					// An absolute path outside the project is ignored. A
					// relative path that does not resolve is ignored too; the
					// old AST walk took the same branch when staticWord failed
					// to resolve to a project script.
					continue
				}
				edges = append(edges, ssa.UnitRef{From: u.Key, Kind: ssa.UnitRefKindDynamicAll, Raw: file})
			}
		}
	}
	return out, ssa.DedupeUnitRefs(edges)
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

// readBashWord extracts the first shell word while preserving quotes and
// $(...) expansions. Only whitespace at top-level ends the word.
func readBashWord(s string) string {
	depthParen := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote == '"' && i+1 < len(s) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\\':
			if i+1 < len(s) {
				i++
			}
		case '\'', '"':
			quote = c
		case '(':
			depthParen++
		case ')':
			if depthParen > 0 {
				depthParen--
			}
		case ' ', '\t', '\r', '\n':
			if depthParen == 0 {
				return s[:i]
			}
		}
	}
	return s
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
