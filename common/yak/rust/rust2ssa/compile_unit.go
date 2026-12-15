package rust2ssa

import (
	"path"
	"regexp"
	"sort"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Compile independent child directories before their parent. Build a
// directory that also needs a name from its parent with the crate root:
// a hard file cap can otherwise split even a cycle between two batches.
// These are scheduling hints only; the AST controls name resolution.
func (s *SSABuilder) PartitionCompileUnits(fs fi.FileSystem, files []string) []*ssa.CompileUnit {
	units := s.PreHandlerBase.PartitionCompileUnits(fs, files)
	if len(units) < 2 {
		return units
	}
	roots := make(map[string]*ssa.CompileUnit)
	for _, u := range units {
		if crateRoot(fs, u) {
			roots[u.Path] = u
		}
	}
	if len(roots) == 0 {
		return units
	}
	merge := make(map[string]*ssa.CompileUnit)
	names := make(map[*ssa.CompileUnit]map[string]bool)
	for _, u := range units {
		if roots[u.Path] != nil {
			continue
		}
		root := nearestAncestor(u.Path, roots)
		if root == nil {
			continue
		}
		for _, f := range u.Files {
			if needsCrateRoot(ssa.ReadUnitSource(fs, f), func() map[string]bool {
				if names[root] == nil {
					names[root] = rootNames(fs, root)
				}
				return names[root]
			}) {
				for dir := u.Path; dir != root.Path; dir = path.Dir(dir) {
					merge[dir] = root
				}
				break
			}
		}
	}
	if len(merge) == 0 {
		return units
	}
	out := units[:0]
	for _, u := range units {
		if root := merge[u.Path]; root != nil {
			root.Files = append(root.Files, u.Files...)
			root.Bytes += u.Bytes
		} else {
			out = append(out, u)
		}
	}
	for _, root := range roots {
		sort.Strings(root.Files)
	}
	return out
}

func crateRoot(fs fi.FileSystem, u *ssa.CompileUnit) bool {
	for _, f := range u.Files {
		switch ssa.UnitBase(fs, f) {
		case "main.rs", "lib.rs":
			return true
		}
	}
	return false
}

func nearestAncestor(dir string, byPath map[string]*ssa.CompileUnit) *ssa.CompileUnit {
	for dir != path.Dir(dir) {
		dir = path.Dir(dir)
		if u := byPath[dir]; u != nil {
			return u
		}
	}
	return nil
}

func (*SSABuilder) CompileUnitDependencies(fs fi.FileSystem, units []*ssa.CompileUnit) []ssa.UnitRef {
	byDir := make(map[string]*ssa.CompileUnit, len(units))
	for _, u := range units {
		byDir[u.Path] = u
	}
	var refs []ssa.UnitRef
	for _, u := range units {
		if crateRoot(fs, u) {
			continue
		}
		if parent := nearestAncestor(u.Path, byDir); parent != nil {
			refs = append(refs, ssa.UnitRef{From: parent.Key, To: u.Key, Kind: "module"})
		}
	}
	return refs
}

// Do not turn every standard library import or pub(crate) declaration
// into a reverse dependency. A bare import prefix must occur in the
// crate root to refer to a local module or alias. Keep unknown selectors
// and wildcard re-exports together with the root conservatively.
var (
	rootReference = regexp.MustCompile(`\b(?:crate|super)\s*::|#\s*\[\s*path\s*=|\buse\b(?:\s+(?:r#)?([\pL\pN_]+))?`)
	rootToken     = regexp.MustCompile(`[\pL\pN_]+|\*`)
)

func needsCrateRoot(src string, names func() map[string]bool) bool {
	for {
		match := rootReference.FindStringSubmatchIndex(src)
		if match == nil {
			return false
		}
		if match[2] < 0 {
			return true
		}
		name := src[match[2]:match[3]]
		if name == "crate" || name == "super" {
			return true
		}
		if name != "self" {
			tokens := names()
			if tokens[name] || tokens["*"] {
				return true
			}
		}
		src = src[match[1]:]
	}
}

func rootNames(fs fi.FileSystem, u *ssa.CompileUnit) map[string]bool {
	names := make(map[string]bool)
	for _, f := range u.Files {
		switch ssa.UnitBase(fs, f) {
		case "main.rs", "lib.rs":
			for _, name := range rootToken.FindAllString(ssa.ReadUnitSource(fs, f), -1) {
				names[name] = true
			}
		}
	}
	return names
}
