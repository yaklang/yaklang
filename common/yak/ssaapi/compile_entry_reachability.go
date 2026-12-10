package ssaapi

import (
	"fmt"
	"os"
	"path"
	"strings"

	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// compileEntryReachabilityEnv is the escape hatch back to a full compile. It
// exists because a static dependency graph cannot see every dynamic reference
// (reflection, string-assembled include paths); a project that relies on those
// must still be compilable as a whole.
//
// Unset means enabled: the entry files select the compiled subgraph.
const compileEntryReachabilityEnv = "YAK_SSA_COMPILE_ENTRY_REACHABILITY"

// entryReachabilityCut is the compile plan and file lists restricted to the
// dependency closure of the configured entry files.
type entryReachabilityCut struct {
	Plan            *UnitPlan
	HandlerFiles    []string
	PreHandlerFiles []string
	Applied         bool
	Seeds           int
	Entries         int
	UnitsBefore     int
	UnitsAfter      int
	FilesBefore     int
	FilesAfter      int
	// FallbackReason is non-empty when entry files are configured but the cut
	// was skipped, so the run compiled every unit. It is recorded in the plan
	// artifact and the log, so a full compile is never mistaken for a pruned
	// one.
	FallbackReason string
}

func entryReachabilityDisabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(compileEntryReachabilityEnv))) {
	case "0", "false", "no", "off", "disable", "disabled":
		return true
	}
	return false
}

// restrictToEntryReachability trims the compile plan to the units reachable
// from the configured entry files. It reuses the language frontend's compile
// unit dependency graph (ssa.UnitPartitioner) and never invents its own edges.
//
// The returned files are the unit files that survived the cut. When entry
// files are not configured, or the frontend cannot provide a complete static
// graph, the input is returned unchanged so compilation stays a full build.
func (c *Config) restrictToEntryReachability(
	fs filesys_interface.FileSystem,
	plan *UnitPlan,
	handlerFiles []string,
	preHandlerFiles []string,
) (*entryReachabilityCut, error) {
	cut := &entryReachabilityCut{
		Plan:            plan,
		HandlerFiles:    handlerFiles,
		PreHandlerFiles: preHandlerFiles,
	}
	if plan != nil {
		cut.UnitsBefore = len(plan.Units)
	}
	cut.FilesBefore = len(handlerFiles)
	entries := c.GetCompileEntryFiles()
	cut.Entries = len(entries)
	if len(entries) == 0 || plan == nil || len(plan.Units) == 0 {
		return cut, nil
	}
	if entryReachabilityDisabled() {
		cut.FallbackReason = fmt.Sprintf("disabled by %s", compileEntryReachabilityEnv)
		log.Infof("[ssa-compile] entry reachability disabled by %s; compiling every unit", compileEntryReachabilityEnv)
		return cut, nil
	}
	partitioner, ok := c.LanguageBuilder.(ssa.UnitPartitioner)
	if c.LanguageBuilder == nil || !ok || !partitioner.CompileUnitDependencyGraphComplete() {
		cut.FallbackReason = fmt.Sprintf("language %q has no complete static dependency graph; see its CompileUnitDependencyGraphComplete TODO", c.GetLanguage())
		log.Warnf("[ssa-compile] entry reachability skipped: %s; compilation stays full", cut.FallbackReason)
		return cut, nil
	}

	seeds, err := resolveEntryUnits(fs, plan, entries, c.programPath)
	if err != nil {
		return nil, err
	}
	keep := forwardReachableUnits(plan, seeds)
	if len(keep) == 0 {
		return nil, fmt.Errorf("%w: entry files resolve to no compile unit", ErrNoFoundCompiledFile)
	}

	cut.Plan = filterUnitPlan(plan, keep)
	keptFiles := unitFileSet(cut.Plan)
	cut.HandlerFiles = intersectFileList(handlerFiles, keptFiles)
	cut.PreHandlerFiles = intersectFileList(preHandlerFiles, keptFiles)
	if len(cut.HandlerFiles) == 0 {
		return nil, fmt.Errorf("%w: entry files select no compilable source", ErrNoFoundCompiledFile)
	}
	cut.Applied = true
	cut.Seeds = len(seeds)
	cut.UnitsAfter = len(cut.Plan.Units)
	cut.FilesAfter = len(cut.HandlerFiles)
	log.Infof("[ssa-compile] entry reachability entries=%d seeds=%d units %d->%d files %d->%d prehandler %d->%d",
		len(entries), cut.Seeds, cut.UnitsBefore, cut.UnitsAfter, cut.FilesBefore, cut.FilesAfter,
		len(preHandlerFiles), len(cut.PreHandlerFiles))
	return cut, nil
}

// resolveEntryUnits maps entry strings to compile unit keys. An entry may name
// a source file, a directory, a unit path (newline-free package/directory path)
// or a unit key. A directory/package entry seeds every unit under it.
func resolveEntryUnits(
	fs filesys_interface.FileSystem,
	plan *UnitPlan,
	entries []string,
	programPath string,
) (map[string]struct{}, error) {
	units := planUnitSlice(plan)
	fileIndex := ssa.UnitFileIndex(fs, units)
	normalize := func(p string) string {
		return ssa.CleanUnitPath(fs, strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"))
	}
	seeds := make(map[string]struct{})
	seedUnit := func(key string) {
		if _, ok := plan.Units[key]; ok {
			seeds[key] = struct{}{}
		}
	}
	seedPathPrefix := func(prefix string) bool {
		prefix = strings.TrimSuffix(prefix, "/")
		matched := false
		for _, unit := range units {
			if unit == nil {
				continue
			}
			unitPath := normalize(unit.Path)
			if unitPath == prefix || strings.HasPrefix(unitPath, prefix+"/") {
				seedUnit(unit.Key)
				matched = true
			}
		}
		return matched
	}
	// A directory entry often names a source root rather than a unit path:
	// ruoyi-gateway/src/main/java/com/ruoyi/gateway is a directory, while the
	// Java unit path is com/ruoyi/gateway. Match the file prefix as well.
	seedFilePrefix := func(prefix string) bool {
		prefix = strings.TrimSuffix(prefix, "/")
		matched := false
		for file, key := range fileIndex {
			if file == prefix || strings.HasPrefix(file, prefix+"/") {
				seedUnit(key)
				matched = true
			}
		}
		return matched
	}

	for _, raw := range entries {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		if key := strings.TrimPrefix(entry, "./"); plan.Units[key] != nil {
			seedUnit(key)
			continue
		}
		candidates := []string{normalize(entry)}
		if programPath != "" {
			candidates = append(candidates, normalize(path.Join(programPath, entry)))
		}
		matched := false
		for _, candidate := range candidates {
			if key, ok := fileIndex[candidate]; ok {
				seedUnit(key)
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		for _, candidate := range candidates {
			// Both indexes must be consulted: a module directory matches the
			// resource unit whose Path is exactly that directory and the Java
			// package units that only match by file prefix.
			pathMatched := seedPathPrefix(candidate)
			fileMatched := seedFilePrefix(candidate)
			if pathMatched || fileMatched {
				matched = true
				break
			}
			// Package entries are written with dots while unit paths use
			// slashes: com.example.app -> com/example/app.
			if pkgPath := ssa.PackagePath(candidate); pkgPath != candidate {
				pathMatched = seedPathPrefix(pkgPath)
				fileMatched = seedFilePrefix(pkgPath)
				if pathMatched || fileMatched {
					matched = true
					break
				}
			}
		}
		if matched {
			continue
		}
		for _, unit := range units {
			if unit == nil {
				continue
			}
			if unit.LibraryName == entry {
				seedUnit(unit.Key)
				matched = true
				break
			}
			for _, name := range unit.LibraryNames {
				if name == entry {
					seedUnit(unit.Key)
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if matched {
			continue
		}
		return nil, fmt.Errorf("%w: entry %q is not a compilable source", ErrNoFoundCompiledFile, entry)
	}
	return seeds, nil
}

// forwardReachableUnits walks dependency edges from the seed units. Edges point
// from the referencing unit to the unit it depends on, so the closure is the
// set of units the entries need. A reachable unit carrying a dynamic-all edge
// keeps every unit: the target cannot be known statically.
func forwardReachableUnits(plan *UnitPlan, seeds map[string]struct{}) map[string]struct{} {
	adjacency := make(map[string][]string, len(plan.Edges))
	dynamicAll := make(map[string]struct{})
	for _, edge := range plan.Edges {
		if edge.Kind == ssa.UnitRefKindDynamicAll {
			dynamicAll[edge.From] = struct{}{}
			continue
		}
		if edge.From == "" || edge.To == "" || edge.From == edge.To {
			continue
		}
		adjacency[edge.From] = append(adjacency[edge.From], edge.To)
	}
	keep := make(map[string]struct{}, len(seeds))
	queue := make([]string, 0, len(seeds))
	for key := range seeds {
		if plan.Units[key] == nil {
			continue
		}
		keep[key] = struct{}{}
		queue = append(queue, key)
	}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if _, ok := dynamicAll[current]; ok {
			for key := range plan.Units {
				keep[key] = struct{}{}
			}
		}
		for _, next := range adjacency[current] {
			if _, ok := keep[next]; ok {
				continue
			}
			if plan.Units[next] == nil {
				continue
			}
			keep[next] = struct{}{}
			queue = append(queue, next)
		}
	}
	return keep
}

func filterUnitPlan(plan *UnitPlan, keep map[string]struct{}) *UnitPlan {
	out := &UnitPlan{Units: make(map[string]*CompileUnit, len(keep))}
	for key, unit := range plan.Units {
		if _, ok := keep[key]; ok && unit != nil {
			out.Units[key] = unit
		}
	}
	for _, scc := range plan.Order {
		filtered := make([]*CompileUnit, 0, len(scc))
		for _, unit := range scc {
			if unit == nil {
				continue
			}
			if _, ok := keep[unit.Key]; ok {
				filtered = append(filtered, unit)
			}
		}
		if len(filtered) > 0 {
			out.Order = append(out.Order, filtered)
		}
	}
	for _, edge := range plan.Edges {
		if _, ok := keep[edge.From]; !ok {
			continue
		}
		if edge.To != "" {
			if _, ok := keep[edge.To]; !ok {
				continue
			}
		}
		out.Edges = append(out.Edges, edge)
	}
	return out
}

func unitFileSet(plan *UnitPlan) map[string]struct{} {
	files := make(map[string]struct{})
	for _, unit := range plan.Units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			files[file] = struct{}{}
		}
	}
	return files
}

func intersectFileList(files []string, keep map[string]struct{}) []string {
	out := make([]string, 0, len(files))
	for _, file := range files {
		if _, ok := keep[file]; ok {
			out = append(out, file)
		}
	}
	return out
}

func fileSetOf(files []string) map[string]struct{} {
	set := make(map[string]struct{}, len(files))
	for _, file := range files {
		set[file] = struct{}{}
	}
	return set
}

// sumCompiledFileBytes reports the source bytes that enter the compile stage.
// Adaptive cache and GC policy key off this number, so a pruned project must
// not keep advertising the bytes of units it will never build.
func sumCompiledFileBytes(fs filesys_interface.FileSystem, files []string) int64 {
	var total int64
	for _, file := range files {
		if info, err := fs.Stat(file); err == nil && info != nil {
			total += info.Size()
		}
	}
	return total
}

func planUnitSlice(plan *UnitPlan) []*CompileUnit {
	if plan == nil {
		return nil
	}
	units := make([]*CompileUnit, 0, len(plan.Units))
	for _, unit := range plan.Units {
		if unit != nil {
			units = append(units, unit)
		}
	}
	return units
}
