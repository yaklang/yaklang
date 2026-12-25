package ssa

import (
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// CompileUnit is a single translation unit (package/directory) of a project,
// produced by a language Builder's PlanCompileUnits. The compile engine
// walks units in dependency order so each unit can release its AST after build.
type CompileUnit struct {
	Key      string
	Path     string
	Files    []string
	Bytes    int64
	Language ssaconfig.Language
	// LibraryName identifies a frontend-owned library when its name cannot be
	// derived from the unit key (notably Go's declared package name).
	LibraryName string
	// LibraryNames lists every declared package in this unit when one directory
	// contains more than one Go package (package foo and package foo_test).
	// The non-test name comes first so the implementation is built before the
	// external test package. A single name stays in LibraryName only.
	LibraryNames []string
	// DeclaredLibrary means the frontend owns this unit's library. An empty
	// LibraryName then stays on the application instead of the path-derived name.
	DeclaredLibrary bool
}

// UnitRef is a directed dependency edge between two compile units.
type UnitRef struct {
	From string
	To   string
	Kind string
	Raw  string
}

// UnitRefKindDynamicAll marks a dependency the frontend cannot resolve
// statically, such as PHP's `include $path`. From owns the directive and To is
// empty: entry reachability keeps every unit once a unit carrying this edge is
// reachable. The edge is ignored by topological ordering.
const UnitRefKindDynamicAll = "dynamic-all"

// UnitPlanOptions controls the scope of PlanCompileUnits. AST-only planning
// without entry reachability passes IncludeDependencies=false so a frontend
// skips dependency scanning and unrelated config reads.
type UnitPlanOptions struct {
	IncludeDependencies bool
}

// CompileCapabilities declares a frontend's compile-unit planning and
// concurrency policy. The zero value is the most conservative behavior:
// serial pre-handler, serial body build, eager lookup, no split-cycle
// predeclaration, and an incomplete static dependency graph.
type CompileCapabilities struct {
	// DependencyGraphComplete reports whether PlanCompileUnits with
	// IncludeDependencies=true returns a complete static graph (including
	// conservative UnitRefKindDynamicAll edges) for entry reachability.
	DependencyGraphComplete bool
	// ConcurrentUnitBuild allows parallel body builds of independent units.
	ConcurrentUnitBuild bool
	// ConcurrentUnitPreHandler allows parallel PreHandlerProject of
	// independent units. It is explicit and is not derived from
	// ConcurrentUnitBuild.
	ConcurrentUnitPreHandler bool
	// DeferMethodBuildOnLookup keeps cross-library lookups from building the
	// target method body on the caller's goroutine. The scheduler drains it
	// in the target library's batch. Effective only with ConcurrentUnitBuild.
	DeferMethodBuildOnLookup bool
	// PredeclareSplitCycles means PreHandlerProject only registers
	// declarations, is idempotent, and retains no AST. When a large SCC is
	// split across batches, Tarjan order is preserved and providers of
	// forward edges across batches are predeclared.
	PredeclareSplitCycles bool
}

// UnitPlanner is the single compile-unit planning entry point for a frontend.
type UnitPlanner interface {
	PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts UnitPlanOptions) ([]*CompileUnit, []UnitRef)
}

// SetDeferMethodBuildOnLookup records the frontend's lookup policy.
func (p *Program) SetDeferMethodBuildOnLookup(enabled bool) {
	if app := p.GetApplication(); app != nil {
		app.deferMethodBuild = enabled
	}
}

// SetConcurrentUnitBuild fixes the ownership policy before unit work starts.
// Frontends that have not opted in retain their existing shared-scope behavior.
func (p *Program) SetConcurrentUnitBuild(enabled bool) {
	if app := p.GetApplication(); app != nil {
		app.concurrentUnitBuild = enabled
	}
}

func (p *Program) ConcurrentUnitBuildEnabled() bool {
	app := p.GetApplication()
	return app != nil && app.concurrentUnitBuild
}

// shouldBuildOnLookup reports whether reading a class or function should also
// drain its lazy body. Opted-in concurrent units register skeletons first and
// drain each library's bodies from the scheduler, so a lookup must not start a
// foreign library's body on the caller's goroutine.
func (p *Program) shouldBuildOnLookup() bool {
	if p == nil || p.PreHandler() {
		return false
	}
	return !p.ConcurrentUnitBuildEnabled()
}

// A frontend that schedules method bodies itself opts out of draining them on
// lookup. Other frontends still rely on eager method lookup.
func (p *Program) deferMethodBuildOnLookup() bool {
	if p == nil || !p.ConcurrentUnitBuildEnabled() {
		return false
	}
	app := p.GetApplication()
	return app != nil && app.deferMethodBuild
}

func (f *Function) buildOnLookup() {
	if f == nil {
		return
	}
	if program := f.GetProgram(); program == nil || !program.deferMethodBuildOnLookup() {
		f.Build()
	}
}

// --- shared compile-unit path helpers (used by language builders) ---

// ReadUnitSource reads a file's content via fs, returning "" on error.
func ReadUnitSource(fs filesys_interface.FileSystem, file string) string {
	if fs == nil {
		return ""
	}
	data, err := fs.ReadFile(file)
	if err != nil {
		// Virtual and archive filesystems key their entries without the leading
		// separator, while a scan can hand out "/a/b.c". Retry the normalized
		// form so planning never silently misses a unit's source.
		if normalized := NormalizeUnitPath(fs, file); normalized != file {
			data, err = fs.ReadFile(normalized)
		}
	}
	if err != nil {
		return ""
	}
	return string(data)
}

// NormalizeUnitPath converts a path to forward-slash, trimmed, "."-for-empty form.
func NormalizeUnitPath(fs filesys_interface.FileSystem, p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.ReplaceAll(p, string(fs.GetSeparators()), "/")
	p = strings.Trim(p, "/")
	if p == "" {
		return "."
	}
	return p
}

// UnitDir returns the directory part of a unit path ("." for empty).
func UnitDir(fs filesys_interface.FileSystem, file string) string {
	file = NormalizeUnitPath(fs, file)
	if file == "." {
		return "."
	}
	idx := strings.LastIndex(file, "/")
	if idx < 0 {
		return "."
	}
	dir := strings.Trim(file[:idx], "/")
	if dir == "" {
		return "."
	}
	return dir
}

// UnitBase returns the last path element.
func UnitBase(fs filesys_interface.FileSystem, p string) string {
	p = NormalizeUnitPath(fs, p)
	if p == "." {
		return "."
	}
	if idx := strings.LastIndex(p, "/"); idx >= 0 {
		return p[idx+1:]
	}
	return p
}

// CleanUnitPath resolves "."/".." segments in a forward-slash path.
func CleanUnitPath(fs filesys_interface.FileSystem, p string) string {
	parts := strings.Split(NormalizeUnitPath(fs, p), "/")
	stack := make([]string, 0, len(parts))
	for _, part := range parts {
		switch part {
		case "", ".":
			continue
		case "..":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		default:
			stack = append(stack, part)
		}
	}
	if len(stack) == 0 {
		return "."
	}
	return strings.Join(stack, "/")
}

// RelativeUnitPath returns target relative to root, or (ok=false) if target is
// not under root.
func RelativeUnitPath(root, target string) (string, bool) {
	root = strings.Trim(strings.ReplaceAll(root, "\\", "/"), "/")
	target = strings.Trim(strings.ReplaceAll(target, "\\", "/"), "/")
	if root == "" {
		root = "."
	}
	if target == "" {
		target = "."
	}
	if root == "." {
		if target == "." {
			return ".", true
		}
		return target, true
	}
	if target == root {
		return ".", true
	}
	prefix := root + "/"
	if strings.HasPrefix(target, prefix) {
		return strings.TrimPrefix(target, prefix), true
	}
	return "", false
}

// PackagePath converts a dotted package name to a slash path.
func PackagePath(pkg string) string {
	pkg = strings.Trim(strings.ReplaceAll(pkg, ".", "/"), "/")
	if pkg == "" {
		return "."
	}
	return pkg
}

// ResolvePathImport resolves a raw import path against a path->unitKey index,
// preferring an exact match, otherwise the longest suffix match.
func ResolvePathImport(pathToKey map[string]string, raw string) string {
	raw = strings.Trim(strings.ReplaceAll(raw, "\\", "/"), "/")
	if raw == "" {
		return ""
	}
	if key := pathToKey[raw]; key != "" {
		return key
	}
	bestPath := ""
	for unitPath := range pathToKey {
		if strings.HasSuffix(raw, unitPath) && len(unitPath) > len(bestPath) {
			bestPath = unitPath
		}
	}
	if bestPath == "" {
		return ""
	}
	return pathToKey[bestPath]
}

// UnitPathIndex maps each unit's normalized Path to its Key (skipping ".").
func UnitPathIndex(units []*CompileUnit) map[string]string {
	ret := make(map[string]string)
	for _, unit := range units {
		if unit == nil {
			continue
		}
		p := strings.Trim(strings.ReplaceAll(unit.Path, "\\", "/"), "/")
		if p == "." || p == "" {
			continue
		}
		ret[p] = unit.Key
	}
	return ret
}

// UnitFileIndex maps each unit file's normalized path to its unit Key.
func UnitFileIndex(fs filesys_interface.FileSystem, units []*CompileUnit) map[string]string {
	ret := make(map[string]string)
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			ret[NormalizeUnitPath(fs, file)] = unit.Key
		}
	}
	return ret
}

// UniqueStringIndex maps raw strings to a single unit key, dropping any raw
// string that maps to more than one key (collision).
type UniqueStringIndex struct {
	values     map[string]string
	collisions map[string]struct{}
}

// NewUniqueStringIndex creates an empty UniqueStringIndex.
func NewUniqueStringIndex() *UniqueStringIndex {
	return &UniqueStringIndex{
		values:     make(map[string]string),
		collisions: make(map[string]struct{}),
	}
}

// Add records raw -> key; a raw that ever maps to two different keys is dropped.
func (idx *UniqueStringIndex) Add(raw string, key string) {
	raw = strings.Trim(strings.ReplaceAll(raw, "\\", "/"), "/")
	if raw == "" || raw == "." || key == "" {
		return
	}
	if _, collided := idx.collisions[raw]; collided {
		return
	}
	if old, ok := idx.values[raw]; ok && old != key {
		delete(idx.values, raw)
		idx.collisions[raw] = struct{}{}
		return
	}
	idx.values[raw] = key
}

// Values returns the non-colliding raw -> key mapping.
func (idx *UniqueStringIndex) Values() map[string]string {
	ret := make(map[string]string, len(idx.values))
	for raw, key := range idx.values {
		if _, collided := idx.collisions[raw]; collided {
			continue
		}
		ret[raw] = key
	}
	return ret
}

// ResolveRelativeImportUnit resolves a relative JS/TS import against file/path indexes.
func ResolveRelativeImportUnit(
	fs filesys_interface.FileSystem,
	pathToKey map[string]string,
	fileToKey map[string]string,
	importerFile string,
	raw string,
	extensions []string,
) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" || !strings.HasPrefix(raw, ".") {
		return ""
	}
	importerDir := UnitDir(fs, importerFile)
	base := CleanUnitPath(fs, fs.Join(importerDir, raw))
	candidates := []string{base}
	if fs.Ext(base) == "" {
		for _, ext := range extensions {
			candidates = append(candidates, base+ext)
		}
		for _, ext := range extensions {
			candidates = append(candidates, CleanUnitPath(fs, fs.Join(base, "index"+ext)))
		}
	}
	for _, candidate := range candidates {
		if key := fileToKey[NormalizeUnitPath(fs, candidate)]; key != "" {
			return key
		}
	}
	if key := pathToKey[base]; key != "" {
		return key
	}
	if key := pathToKey[UnitDir(fs, base)]; key != "" {
		return key
	}
	return ""
}

// DedupeUnitRefs removes duplicate edges and sorts them by (From, To, Raw).
func DedupeUnitRefs(edges []UnitRef) []UnitRef {
	seen := make(map[string]struct{})
	ret := make([]UnitRef, 0, len(edges))
	for _, edge := range edges {
		key := edge.From + "\x00" + edge.To + "\x00" + edge.Kind + "\x00" + edge.Raw
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		ret = append(ret, edge)
	}
	sort.Slice(ret, func(i, j int) bool {
		if ret[i].From != ret[j].From {
			return ret[i].From < ret[j].From
		}
		if ret[i].To != ret[j].To {
			return ret[i].To < ret[j].To
		}
		return ret[i].Raw < ret[j].Raw
	})
	return ret
}

// --- default PlanCompileUnits implementation on PreHandlerBase ---

// DefaultPartitionCompileUnits groups files by directory. Languages with a
// stronger notion of a translation unit override PlanCompileUnits.
func DefaultPartitionCompileUnits(language ssaconfig.Language, fs filesys_interface.FileSystem, files []string) []*CompileUnit {
	sort.Strings(files)
	units := make(map[string]*CompileUnit)
	order := make([]*CompileUnit, 0)
	add := func(key, unitPath, file string) {
		if key == "" {
			key = "unit:" + NormalizeUnitPath(fs, unitPath)
		}
		unit := units[key]
		if unit == nil {
			unit = &CompileUnit{Key: key, Path: unitPath, Language: language}
			units[key] = unit
			order = append(order, unit)
		}
		unit.Files = append(unit.Files, file)
		if info, err := fs.Stat(file); err == nil && info != nil {
			unit.Bytes += info.Size()
		}
	}
	for _, file := range files {
		unitPath := UnitDir(fs, file)
		key := "dir:" + NormalizeUnitPath(fs, unitPath)
		add(key, unitPath, file)
	}
	for _, unit := range order {
		sort.Strings(unit.Files)
	}
	return order
}
