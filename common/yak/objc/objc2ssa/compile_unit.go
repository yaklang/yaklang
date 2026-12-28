package objc2ssa

import (
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/cfamily/preprocess"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// objcIncludeExtCandidates are extensions tried when an include path has no
// extension (e.g. `#include "util"`).
var objcIncludeExtCandidates = []string{".h", ".m", ".mm"}

// CompileCapabilities reports a complete static graph: every #include and
// project @import resolves to the unit that owns the referenced file.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

// PlanCompileUnits partitions by directory and extracts C/C++ #include and
// Objective-C @import edges only when dependencies are requested.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	units := ssa.DefaultPartitionCompileUnits(ssaconfig.OBJC, fs, files)
	if !opts.IncludeDependencies {
		return units, nil
	}
	return units, objcUnitDependencies(fs, units)
}

// objcUnitDependencies extracts C/C++ #include edges by resolving include
// paths against a file/path index. An include resolves to the unit that owns
// the referenced file; quoted includes are also tried relative to the
// including file's directory.
//
// The scan reads raw source instead of going through the C preprocessing hook:
// planning only needs the textual #include lines, while the hook expands every
// macro and inlines the whole include closure. On a macro-heavy tree that pass
// costs far more than the compile it is planning (nuttx: 10k+ TUs, tens of
// thousands of headers), and it is single-threaded. Files whose include operand
// is a macro (`#include FOO`) still fall back to the preprocessed text, because
// only expansion can resolve such a path.
func objcUnitDependencies(fs filesys_interface.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
	fileToKey := ssa.UnitFileIndex(fs, units)
	pathToKey := ssa.UnitPathIndex(units)
	var edges []ssa.UnitRef
	for _, unit := range units {
		for _, file := range unit.Files {
			ext := strings.ToLower(fs.Ext(file))
			if ext != ".m" && ext != ".mm" && ext != ".h" {
				continue
			}
			data, err := readUnitSourceRaw(fs, file)
			if err != nil {
				continue
			}
			src := string(data)
			if hasMacroInclude(src) {
				src = ssa.ReadUnitSource(fs, file)
			}
			for _, line := range preprocess.JoinLogicalLines(src) {
				raw, _, ok := preprocess.ParseIncludePath(line)
				if !ok {
					continue
				}
				if to := resolveCInclude(fs, fileToKey, pathToKey, file, raw); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "include", Raw: raw})
				}
			}
			for _, module := range parseObjCModuleImports(src) {
				for _, to := range resolveObjCModule(fs, units, fileToKey, module) {
					if to != "" && to != unit.Key {
						edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "module", Raw: module})
					}
				}
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}

// parseObjCModuleImports extracts module names from top-level `@import`
// directives. It skips comments and string/character literals with a small
// lexical pass so an `@import` mentioned in prose is not a dependency.
func parseObjCModuleImports(src string) []string {
	clean := stripNonCode(src)
	var modules []string
	for i := 0; i+7 <= len(clean); {
		if clean[i] != '@' {
			i++
			continue
		}
		j := i + 1
		for j < len(clean) && (clean[j] == ' ' || clean[j] == '\t' || clean[j] == '\r' || clean[j] == '\n') {
			j++
		}
		if !strings.HasPrefix(clean[j:], "import") {
			i++
			continue
		}
		k := j + len("import")
		if k < len(clean) && isObjCIdentByte(clean[k]) {
			i = k
			continue
		}
		for k < len(clean) && !isObjCIdentStart(clean[k]) {
			if clean[k] == ';' || clean[k] == '{' || clean[k] == '}' {
				break
			}
			k++
		}
		if k >= len(clean) || !isObjCIdentStart(clean[k]) {
			i = k
			continue
		}
		start := k
		for k < len(clean) {
			if isObjCIdentByte(clean[k]) {
				k++
				continue
			}
			if clean[k] == '.' {
				k++
				continue
			}
			break
		}
		module := strings.TrimRight(clean[start:k], ".")
		if module != "" {
			modules = append(modules, module)
		}
		i = k
	}
	return modules
}

func isObjCIdentStart(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isObjCIdentByte(c byte) bool {
	return isObjCIdentStart(c) || c >= '0' && c <= '9'
}

func stripNonCode(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	for i := 0; i < len(src); {
		if i+1 < len(src) && src[i:i+2] == "//" {
			for i < len(src) && src[i] != '\n' {
				b.WriteByte(' ')
				i++
			}
			continue
		}
		if i+1 < len(src) && src[i:i+2] == "/*" {
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				for ; i < len(src); i++ {
					b.WriteByte(' ')
				}
				break
			}
			endPos := i + 2 + end + 2
			for ; i < endPos; i++ {
				if src[i] == '\n' {
					b.WriteByte('\n')
				} else {
					b.WriteByte(' ')
				}
			}
			continue
		}
		if src[i] == '"' || src[i] == '\'' {
			quote := src[i]
			b.WriteByte(' ')
			i++
			for i < len(src) {
				c := src[i]
				if c == '\\' && i+1 < len(src) {
					b.WriteString("  ")
					i += 2
					continue
				}
				if c == '\n' {
					b.WriteByte('\n')
					i++
					break
				}
				if c == quote {
					b.WriteByte(' ')
					i++
					break
				}
				b.WriteByte(' ')
				i++
			}
			continue
		}
		b.WriteByte(src[i])
		i++
	}
	return b.String()
}

// resolveObjCModule maps an @import module name to the compile units that
// contain its source files. A dotted module name is tried both as a path
// (`A/B`) and by its leading module (`A`). Project files rooted at or under a
// matching module segment are treated as the module; system modules with no
// project files resolve to no edge.
func resolveObjCModule(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, fileToKey map[string]string, module string) []string {
	module = strings.TrimSpace(strings.ReplaceAll(module, ".", "/"))
	if module == "" {
		return nil
	}
	base := module
	if idx := strings.IndexByte(base, '/'); idx > 0 {
		base = base[:idx]
	}
	match := map[string]struct{}{}
	addKey := func(key string) {
		if key != "" {
			match[key] = struct{}{}
		}
	}
	// Exact project file/framework header candidates.
	candidates := []string{module, base}
	for _, root := range []string{module, base} {
		for _, ext := range objcIncludeExtCandidates {
			candidates = append(candidates, root+ext)
		}
		candidates = append(candidates, root+"/"+base+".h")
	}
	for _, candidate := range candidates {
		norm := ssa.NormalizeUnitPath(fs, candidate)
		addKey(fileToKey[norm])
		if fs.Ext(candidate) == "" {
			for _, ext := range objcIncludeExtCandidates {
				addKey(fileToKey[ssa.NormalizeUnitPath(fs, candidate+ext)])
			}
		}
	}
	needles := [][]string{{module}, {base}}
	if module != base {
		needles = append(needles, strings.Split(module, "/"))
	}
	for _, unit := range units {
		for _, file := range unit.Files {
			norm := ssa.NormalizeUnitPath(fs, file)
			segs := strings.Split(norm, "/")
			matched := false
			for _, needle := range needles {
				if len(needle) == 0 {
					continue
				}
				for i := 0; i+len(needle) <= len(segs); i++ {
					ok := true
					for j := range needle {
						if segs[i+j] != needle[j] {
							ok = false
							break
						}
					}
					if ok {
						matched = true
						break
					}
				}
				if matched {
					break
				}
			}
			if matched {
				addKey(unit.Key)
			}
		}
	}
	keys := make([]string, 0, len(match))
	for key := range match {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// readUnitSourceRaw reads unexpanded source without running the read hooks.
//
// A VirtualFS or archive FS keys entries without the leading separator while a
// scan may hand out "/a/b.c"; without the retry every include in such a project
// is silently unresolvable, which turns an entry cut into "seed only".
func readUnitSourceRaw(fs filesys_interface.FileSystem, file string) ([]byte, error) {
	data, err := filesys.ReadFileRaw(fs, file)
	if err != nil {
		if normalized := ssa.NormalizeUnitPath(fs, file); normalized != file {
			data, err = filesys.ReadFileRaw(fs, normalized)
		}
	}
	return data, err
}

// hasMacroInclude reports whether src contains an #include whose operand is not
// a literal "..." / <...> path, i.e. a path only macro expansion can resolve.
func hasMacroInclude(src string) bool {
	for _, line := range preprocess.JoinLogicalLines(src) {
		name := preprocess.DirectiveName(line)
		if name != "include" && name != "import" {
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

// resolveCInclude maps a #include path to its owning compile unit. It tries the
// path as a project-relative file, then relative to the including file's
// directory, with extension candidates for extensionless includes, and finally
// falls back to the unit-path index for includes that name a directory.
func resolveCInclude(fs filesys_interface.FileSystem, fileToKey, pathToKey map[string]string, importerFile, raw string) string {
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
			for _, e := range objcIncludeExtCandidates {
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
