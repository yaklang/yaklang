// Package cunit contains shared compile-unit planning helpers for the C and
// C++ frontends.
package cunit

import (
	"regexp"
	"strings"

	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// IncludeExtCandidates are extensions tried when an include path has no
// extension (e.g. `#include "util"`).
var IncludeExtCandidates = []string{".h", ".hpp", ".hxx", ".hh", ".c", ".cc", ".cpp", ".cxx"}

// ReadSourceRaw reads unexpanded source without running the read hooks.
//
// A VirtualFS or archive FS keys entries without the leading separator while a
// scan may hand out "/a/b.c"; without the retry every include in such a project
// is silently unresolvable, which turns an entry cut into "seed only".
func ReadSourceRaw(fs filesys_interface.FileSystem, file string) ([]byte, error) {
	data, err := filesys.ReadFileRaw(fs, file)
	if err != nil {
		if normalized := ssa.NormalizeUnitPath(fs, file); normalized != file {
			data, err = filesys.ReadFileRaw(fs, normalized)
		}
	}
	return data, err
}

const cunitRuleInclude minirehs.PatternID = 0

var cunitPlanRules = planscan.MustRuleSet("cfamily",
	planscan.Rule{
		ID:   cunitRuleInclude,
		Expr: `(?m)^[ \t]*#[ \t]*include\b(?:[^\r\n]*\\\r?\n)*[^\r\n]*`,
	},
)

var (
	cIncludePathRe = regexp.MustCompile(`(?i)^[ \t]*#[ \t]*(?:include|import)\b[ \t]*(?:"((?:\\.|[^"\\\r\n])*)"|<([^>\r\n]*)>)`)
	cIncludeHeadRe = regexp.MustCompile(`(?i)^[ \t]*#[ \t]*(?:include|import)\b`)
)

// ParseIncludeDirective parses a scanned #include or #import directive snippet.
// It returns the literal include path when present. A non-literal operand sets
// hasMacro and returns false so callers can fall back to preprocessed source.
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

func scanCIncludesWithSession(session *planscan.Session, src []byte) ([]string, bool) {
	res, err := session.ScanSource(src, planscan.CommentFamilyC, planscan.MaskConfig{})
	if err != nil {
		return nil, false
	}
	var paths []string
	hasMacro := false
	for _, m := range res.Matches {
		snippet := string(res.Masked[m.From:m.To])
		if raw, ok := ParseIncludeDirective(snippet, &hasMacro); ok {
			paths = append(paths, raw)
		}
	}
	return paths, hasMacro
}

// HasMacroInclude reports whether src contains an #include whose operand is
// not a literal "..." / <...> path, i.e. a path only macro expansion can
// resolve.
func HasMacroInclude(src string) bool {
	session, err := planscan.OpenSession(cunitPlanRules, cunitPlanRules.Allowed(true))
	if err != nil {
		return false
	}
	defer session.Close()
	_, hasMacro := scanCIncludesWithSession(session, []byte(src))
	return hasMacro
}

// ResolveInclude maps an include path to its owning compile unit. It tries the
// path as a project-relative file, then relative to the including file's
// directory, with extension candidates for extensionless includes, and finally
// falls back to the unit-path index for includes that name a directory.
func ResolveInclude(fs filesys_interface.FileSystem, fileToKey, pathToKey map[string]string, importerFile, raw string, extCandidates []string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return ""
	}
	importerDir := ssa.UnitDir(fs, importerFile)
	candidates := []string{
		raw,
		ssa.CleanUnitPath(fs, fs.Join(importerDir, raw)),
	}
	lookup := func(p string) string {
		norm := ssa.NormalizeUnitPath(fs, p)
		if key := fileToKey[norm]; key != "" {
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
	// Fallback: the include names a path with no unit of its own, which is the
	// normal case for headers (C partitions handler files only). The unit that
	// owns the containing directory is the one that compiles the header, so it
	// must stay reachable. If no unit owns that directory either, return "" and
	// let the caller keep everything.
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

// IncludeEdges scans literal #include directives in files matching extensions.
// It reads raw source first; a file with a macro include falls back to the
// preprocessed source.
func IncludeEdges(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, extensions []string, extCandidates []string) []ssa.UnitRef {
	allowed := make(map[string]bool, len(extensions))
	for _, ext := range extensions {
		allowed[strings.ToLower(ext)] = true
	}
	fileToKey := ssa.UnitFileIndex(fs, units)
	pathToKey := ssa.UnitPathIndex(units)
	session, err := planscan.OpenSession(cunitPlanRules, cunitPlanRules.Allowed(true))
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
			if !allowed[strings.ToLower(fs.Ext(file))] {
				continue
			}
			data, err := ReadSourceRaw(fs, file)
			if err != nil {
				continue
			}
			paths, hasMacro := scanCIncludesWithSession(session, data)
			if hasMacro {
				paths, _ = scanCIncludesWithSession(session, []byte(ssa.ReadUnitSource(fs, file)))
			}
			for _, raw := range paths {
				if to := ResolveInclude(fs, fileToKey, pathToKey, file, raw, extCandidates); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "include", Raw: raw})
				}
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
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

// HasMacroIncludeRaw is a cheap raw-text precheck for non-literal #include
// operands, used to decide whether to fall back to preprocessed source.
func HasMacroIncludeRaw(data []byte) bool {
	return rawHasMacroDirective(data, true, false)
}

// HasMacroIncludeOrImportRaw detects non-literal #include or #import operands.
func HasMacroIncludeOrImportRaw(data []byte) bool {
	return rawHasMacroDirective(data, true, true)
}

func plannerReadFile(fs filesys_interface.FileSystem, file string) ([]byte, error) {
	raw, err := ReadSourceRaw(fs, file)
	if err != nil {
		return nil, err
	}
	if HasMacroIncludeRaw(raw) {
		return []byte(ssa.ReadUnitSource(fs, file)), nil
	}
	return raw, nil
}

// PlannerConfig returns the shared declarative compile-unit planner config
// for C-family frontends. Literal includes are scanned from raw source; files
// with macro includes fall back once to preprocessed source.
func PlannerConfig(language ssaconfig.Language, scanExtensions []string, resolveExts []string) planscan.PlannerConfig {
	return planscan.PlannerConfig{
		Name:        "cfamily",
		Language:    language,
		Extensions:  scanExtensions,
		Profile:     planscan.ProfileCFamily,
		ResolveMode: planscan.ResolveByRelativeFile,
		ResolveExts: resolveExts,
		ReadFile:    plannerReadFile,
		Rules:       []planscan.RuleSpec{{ID: cunitRuleInclude, Role: planscan.RoleCustom, Expr: `(?m)^[ \t]*#[ \t]*include\b(?:[^\r\n]*\\\r?\n)*[^\r\n]*`, DependencyOnly: true}},
		ExtractCustom: func(_ string, res planscan.ScanResult, facts *planscan.FileFacts) {
			for _, m := range res.Matches {
				snippet := string(res.Masked[m.From:m.To])
				if raw, ok := ParseIncludeDirective(snippet, nil); ok {
					facts.Imports = append(facts.Imports, planscan.ImportRef{Kind: "include", Raw: raw})
				}
			}
		},
	}
}
