package yak2ssa

import (
	"path"
	"strconv"
	"strings"

	"github.com/yaklang/minirehs"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// CompileCapabilities keeps the conservative policy: Yak include operands can
// be runtime strings, so entry pruning stays disabled.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{}
}

// PlanCompileUnits keeps directory units and scans literal include edges when
// dependencies are requested. Dynamic operands emit UnitRefKindDynamicAll.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	units := ssa.DefaultPartitionCompileUnits(ssaconfig.Yak, fs, files)
	if !opts.IncludeDependencies {
		return units, nil
	}
	fileToKey := ssa.UnitFileIndex(fs, units)
	session, err := planscan.OpenSession(yakPlanRules, yakPlanRules.Allowed(true))
	if err != nil {
		return units, nil
	}
	defer session.Close()
	var edges []ssa.UnitRef
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			src := ssa.ReadUnitSource(fs, file)
			includes := scanYakIncludesWithSession(session, []byte(src))
			for _, inc := range includes {
				if !inc.literal {
					edges = append(edges, ssa.UnitRef{From: unit.Key, Kind: ssa.UnitRefKindDynamicAll, Raw: file})
					continue
				}
				if to := resolveYakInclude(fs, fileToKey, file, inc.path); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "include", Raw: inc.path})
				}
			}
		}
	}
	return units, ssa.DedupeUnitRefs(edges)
}

type yakIncludeScan struct {
	literal bool
	path    string
}

const yakRuleInclude minirehs.PatternID = 0

var yakPlanRules = planscan.MustRuleSet("yak",
	planscan.Rule{
		ID:   yakRuleInclude,
		Expr: `\binclude\b`,
	},
)

func decodeYakString(raw string) string {
	if len(raw) >= 2 && raw[0] == '`' && raw[len(raw)-1] == '`' {
		return raw[1 : len(raw)-1]
	}
	if unquoted, err := strconv.Unquote(raw); err == nil {
		return unquoted
	}
	if len(raw) >= 2 {
		return raw[1 : len(raw)-1]
	}
	return raw
}

func parseYakStringAt(src []byte, i int) (string, bool) {
	if i >= len(src) {
		return "", false
	}
	quote := src[i]
	if quote != '"' && quote != '`' {
		return "", false
	}
	start := i
	i++
	for i < len(src) {
		if quote == '"' && src[i] == '\\' {
			i += 2
			continue
		}
		if src[i] == quote {
			return string(src[start : i+1]), true
		}
		if quote == '"' && src[i] == '\n' {
			return string(src[start:i]), false
		}
		i++
	}
	return string(src[start:i]), false
}

func scanYakIncludesWithSession(session *planscan.Session, src []byte) []yakIncludeScan {
	masked, matches, err := session.ScanSource(src, planscan.CommentFamilyC, planscan.MaskConfig{})
	if err != nil {
		return nil
	}
	var out []yakIncludeScan
	for _, m := range matches {
		if m.ID != yakRuleInclude {
			continue
		}
		i := m.To
		for i < len(masked) && (masked[i] == ' ' || masked[i] == '\t' || masked[i] == '\r' || masked[i] == '\n') {
			i++
		}
		if raw, ok := parseYakStringAt(masked, i); ok {
			out = append(out, yakIncludeScan{literal: true, path: strings.Clone(decodeYakString(raw))})
			continue
		}
		out = append(out, yakIncludeScan{})
	}
	return out
}

func scanYakIncludes(src string) []yakIncludeScan {
	session, err := planscan.OpenSession(yakPlanRules, yakPlanRules.Allowed(true))
	if err != nil {
		return nil
	}
	defer session.Close()
	return scanYakIncludesWithSession(session, []byte(src))
}

func resolveYakInclude(fs fi.FileSystem, fileToKey map[string]string, importerFile, raw string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return ""
	}
	candidates := []string{raw, path.Join(ssa.UnitDir(fs, importerFile), raw)}
	for _, candidate := range candidates {
		for _, p := range []string{candidate, candidate + ".yak", candidate + ".yaklang"} {
			if key := fileToKey[ssa.NormalizeUnitPath(fs, p)]; key != "" {
				return key
			}
		}
	}
	return ""
}
