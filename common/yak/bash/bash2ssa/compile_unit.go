package bash2ssa

import (
	"path"
	"sort"
	"strings"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"mvdan.cc/sh/v3/syntax"
)

// CompileCapabilities reports a complete static graph: literal source/.
// operands resolve to project scripts and dynamic operands emit DynamicAll.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

// PlanCompileUnits creates one unit per script. Dependency planning parses each
// script once with mvdan/sh only when dependencies are requested.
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
	var edges []ssa.UnitRef
	for _, u := range out {
		for _, file := range u.Files {
			src := ssa.ReadUnitSource(fs, file)
			parser := syntax.NewParser(syntax.Variant(syntax.LangBash))
			parsed, err := parser.Parse(strings.NewReader(src), file)
			if err != nil {
				continue
			}
			dynamic := false
			syntax.Walk(parsed, func(node syntax.Node) bool {
				call, ok := node.(*syntax.CallExpr)
				if !ok || call == nil || len(call.Args) < 2 {
					return true
				}
				name, ok := staticWord(call.Args[0])
				if !ok || (name != "source" && name != ".") {
					return true
				}
				arg := call.Args[1]
				if target, ok := staticWord(arg); ok {
					if target == "" {
						return true
					}
					if to, found := resolveBashScript(fs, fileToKey, file, target); found {
						if to != u.Key {
							edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: "source", Raw: target})
						}
						return true
					}
					return true
				}
				if rel, ok := normalizedBashSourceWord(src, arg); ok {
					if to := fileToKey[ssa.NormalizeUnitPath(fs, path.Join(ssa.UnitDir(fs, file), rel))]; to != "" && to != u.Key {
						edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: "source", Raw: rel})
					}
					return true
				}
				dynamic = true
				return true
			})
			if dynamic {
				edges = append(edges, ssa.UnitRef{From: u.Key, Kind: ssa.UnitRefKindDynamicAll, Raw: file})
			}
		}
	}
	return out, ssa.DedupeUnitRefs(edges)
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

func normalizedBashSourceWord(src string, word *syntax.Word) (string, bool) {
	if word == nil {
		return "", false
	}
	start, end := int(word.Pos().Offset()), int(word.End().Offset())
	if start < 0 || end > len(src) || start >= end {
		return "", false
	}
	raw := strings.TrimSpace(src[start:end])
	if len(raw) >= 2 && (raw[0] == '"' || raw[0] == '\'') && raw[len(raw)-1] == raw[0] {
		raw = raw[1 : len(raw)-1]
	}
	for _, prefix := range []string{
		`$(dirname "$0")/`,
		`$(dirname $0)/`,
		`$(dirname "${BASH_SOURCE[0]}")/`,
		`${BASH_SOURCE[0]%/*}/`,
		`${BASH_SOURCE%/*}/`,
	} {
		if strings.HasPrefix(raw, prefix) {
			rest := raw[len(prefix):]
			if rest != "" {
				return rest, true
			}
		}
	}
	return "", false
}
