// Package cunit contains shared compile-unit planning helpers for the C and
// C++ frontends.
package cunit

import (
	"strings"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/cfamily/preprocess"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// IncludeExtCandidates are extensions tried when an include path has no
// extension (e.g. `#include "util"`).
var IncludeExtCandidates = []string{".h", ".hpp", ".hxx", ".c", ".cc", ".cpp", ".cxx"}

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

// HasMacroInclude reports whether src contains an #include whose operand is
// not a literal "..." / <...> path, i.e. a path only macro expansion can
// resolve.
func HasMacroInclude(src string) bool {
	for _, line := range preprocess.JoinLogicalLines(src) {
		if preprocess.DirectiveName(line) != "include" {
			continue
		}
		if _, _, ok := preprocess.ParseIncludePath(line); ok {
			continue
		}
		rest := preprocess.DirectiveRest(line)
		if rest == "" || strings.HasPrefix(rest, "//") || strings.HasPrefix(rest, "/*") {
			continue
		}
		return true
	}
	return false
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
			src := string(data)
			if HasMacroInclude(src) {
				src = ssa.ReadUnitSource(fs, file)
			}
			for _, line := range preprocess.JoinLogicalLines(src) {
				raw, _, ok := preprocess.ParseIncludePath(line)
				if !ok {
					continue
				}
				if to := ResolveInclude(fs, fileToKey, pathToKey, file, raw, extCandidates); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "include", Raw: raw})
				}
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}
