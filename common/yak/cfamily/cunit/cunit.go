// Package cunit contains shared compile-unit planning helpers for the C-family
// frontends.
package cunit

import (
	"regexp"
	"strings"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// IncludeExtCandidates are extensions tried when an include path has no
// extension (e.g. `#include "util"`).
var IncludeExtCandidates = []string{".h", ".hpp", ".hxx", ".hh", ".c", ".cc", ".cpp", ".cxx"}

// ReadSourceRaw reads unexpanded source without running read hooks.
func ReadSourceRaw(fs filesys_interface.FileSystem, file string) ([]byte, error) {
	data, err := filesys.ReadFileRaw(fs, file)
	if err != nil {
		if normalized := ssa.NormalizeUnitPath(fs, file); normalized != file {
			data, err = filesys.ReadFileRaw(fs, normalized)
		}
	}
	return data, err
}

var (
	cIncludePathRe = regexp.MustCompile(`(?i)^[ \t]*#[ \t]*(?:include|import)\b[ \t]*(?:"((?:\\.|[^"\\\r\n])*)"|<([^>\r\n]*)>)`)
	cIncludeHeadRe = regexp.MustCompile(`(?i)^[ \t]*#[ \t]*(?:include|import)\b`)
	cCommentRe     = regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*`)
)

// ParseIncludeDirective parses a scanned #include or #import directive snippet.
func ParseIncludeDirective(snippet string, hasMacro *bool) (string, bool) {
	line := strings.ReplaceAll(snippet, "\\\r\n", "")
	line = strings.ReplaceAll(line, "\\\n", "")
	if m := cIncludePathRe.FindStringSubmatch(line); m != nil {
		if m[1] != "" {
			return m[1], true
		}
		return m[2], true
	}
	if loc := cIncludeHeadRe.FindStringIndex(line); loc != nil && strings.TrimSpace(line[loc[1]:]) != "" {
		if hasMacro != nil {
			*hasMacro = true
		}
	}
	return "", false
}

// HasMacroInclude reports whether src contains a non-literal #include operand.
func HasMacroInclude(src string) bool {
	return rawHasMacroDirective([]byte(cCommentRe.ReplaceAllString(src, "")), true, false)
}

var (
	rawIncludeDirectiveRe         = regexp.MustCompile(`(?m)^[ \t]*#[ \t]*include\b(?:[^\r\n]*\\\r?\n)*[^\r\n]*`)
	rawIncludeOrImportDirectiveRe = regexp.MustCompile(`(?m)^[ \t]*#[ \t]*(?:include|import)\b(?:[^\r\n]*\\\r?\n)*[^\r\n]*`)
)

func rawHasMacroDirective(data []byte, include, importDirective bool) bool {
	if !include && !importDirective {
		return false
	}
	re := rawIncludeDirectiveRe
	if importDirective {
		re = rawIncludeOrImportDirectiveRe
	}
	for _, loc := range re.FindAllIndex(data, -1) {
		directive := strings.TrimSpace(string(data[loc[0]:loc[1]]))
		hasMacro := false
		if _, ok := ParseIncludeDirective(directive, &hasMacro); !ok && hasMacro {
			return true
		}
	}
	return false
}

// HasMacroIncludeRaw is a cheap raw-text precheck for non-literal #include.
func HasMacroIncludeRaw(data []byte) bool { return rawHasMacroDirective(data, true, false) }

// HasMacroIncludeOrImportRaw detects non-literal #include or #import operands.
func HasMacroIncludeOrImportRaw(data []byte) bool { return rawHasMacroDirective(data, true, true) }

// PlannerConfig returns the shared declarative compile-unit planner config.
func PlannerConfig(language ssaconfig.Language, scanExtensions []string, resolveExts []string) planscan.PlannerConfig {
	return planscan.PlannerConfig{
		Name:          "cfamily",
		Language:      language,
		Extensions:    scanExtensions,
		Profile:       planscan.ProfileC,
		PartitionMode: planscan.PartitionByDirectory,
		ResolveMode:   planscan.ResolveByRelativeFile,
		ResolveExts:   resolveExts,
		Rules: []planscan.RuleSpec{{
			ID: 0, Role: planscan.RoleImport, EdgeKind: "include", DependencyOnly: true,
			Expr: `(?m)^[ \t]*#[ \t]*(?:include|import)\b(?:[^\r\n]*\\\r?\n)*[^\r\n]*`,
			Extract: func(snippet string) []string {
				if raw, ok := ParseIncludeDirective(snippet, nil); ok {
					return []string{raw}
				}
				return nil
			},
		}},
	}
}

// PlannerHooks returns the read hook that falls back to preprocessed source
// only when a file contains a macro include.
func PlannerHooks(includeImport bool) planscan.PlanHooks {
	return planscan.PlanHooks{ReadFile: func(fs filesys_interface.FileSystem, file string) ([]byte, error) {
		raw, err := ReadSourceRaw(fs, file)
		if err != nil {
			return nil, err
		}
		hasMacro := HasMacroIncludeRaw(raw)
		if includeImport {
			hasMacro = HasMacroIncludeOrImportRaw(raw)
		}
		if hasMacro {
			return []byte(ssa.ReadUnitSource(fs, file)), nil
		}
		return raw, nil
	}}
}

// ResolveInclude maps an include path to its owning compile unit.
func ResolveInclude(fs filesys_interface.FileSystem, fileToKey, pathToKey map[string]string, importerFile, raw string, extCandidates []string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return ""
	}
	candidates := []string{raw, ssa.CleanUnitPath(fs, fs.Join(ssa.UnitDir(fs, importerFile), raw))}
	lookup := func(p string) string {
		if key := fileToKey[ssa.NormalizeUnitPath(fs, p)]; key != "" {
			return key
		}
		if fs.Ext(p) == "" {
			for _, e := range extCandidates {
				if key := fileToKey[ssa.NormalizeUnitPath(fs, p+e)]; key != "" {
					return key
				}
			}
		}
		return ""
	}
	for _, c := range candidates {
		if key := lookup(c); key != "" {
			return key
		}
	}
	if key := pathToKey[ssa.CleanUnitPath(fs, raw)]; key != "" {
		return key
	}
	if key := pathToKey[ssa.UnitDir(fs, raw)]; key != "" {
		return key
	}
	for _, c := range candidates {
		if key := pathToKey[ssa.UnitDir(fs, c)]; key != "" {
			return key
		}
	}
	return ""
}
