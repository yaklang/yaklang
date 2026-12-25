package yak2ssa

import (
	"path"
	"strconv"
	"strings"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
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
	var edges []ssa.UnitRef
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			src := ssa.ReadUnitSource(fs, file)
			includes := scanYakIncludes(src)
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

type yakIncludeToken struct {
	kind byte // i identifier, s string literal raw
	text string
}

func lexYakIncludes(src string) []yakIncludeToken {
	tokens := make([]yakIncludeToken, 0)
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			i += 2
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < len(src) {
				i += 2
			} else {
				i = len(src)
			}
		case c == '"' || c == '`':
			quote := c
			start := i
			i++
			for i < len(src) {
				if quote == '"' && src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == quote {
					i++
					break
				}
				if quote == '"' && src[i] == '\n' {
					break
				}
				i++
			}
			if i > len(src) {
				i = len(src)
			}
			tokens = append(tokens, yakIncludeToken{kind: 's', text: src[start:i]})
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$':
			start := i
			i++
			for i < len(src) {
				b := src[i]
				if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '$' {
					i++
					continue
				}
				break
			}
			tokens = append(tokens, yakIncludeToken{kind: 'i', text: src[start:i]})
		default:
			tokens = append(tokens, yakIncludeToken{kind: 'p', text: string(c)})
			i++
		}
	}
	return tokens
}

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

func scanYakIncludes(src string) []yakIncludeScan {
	tokens := lexYakIncludes(src)
	var out []yakIncludeScan
	for i := 0; i < len(tokens); i++ {
		if tokens[i].kind != 'i' || tokens[i].text != "include" {
			continue
		}
		if i+1 < len(tokens) && tokens[i+1].kind == 's' {
			out = append(out, yakIncludeScan{literal: true, path: strings.Clone(decodeYakString(tokens[i+1].text))})
			i++
			continue
		}
		out = append(out, yakIncludeScan{})
	}
	return out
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
