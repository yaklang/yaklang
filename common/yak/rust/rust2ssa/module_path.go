package rust2ssa

import (
	"strings"

	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type moduleImports struct {
	aliases map[string]moduleAlias
	globs   []moduleAlias
}

// Access is relative to the module declaring the name, including
// intermediate modules and re-exports. Empty means private.
type access string

func visibility(v rustparser.IVisibilityContext) access {
	switch {
	case v == nil || v.KW_SELFVALUE() != nil:
		return ""
	case v.KW_SUPER() != nil:
		return "super"
	case v.SimplePath() != nil:
		return access(v.SimplePath().GetText())
	default:
		return "crate"
	}
}

func (owner *moduleScope) allows(vis access, caller *moduleScope) bool {
	if vis == "crate" || owner.contains(caller) {
		return true
	}
	if vis == "" {
		return false
	}
	base := owner
	for _, step := range strings.Split(string(vis), "::") {
		switch step {
		case "self":
		case "crate":
			for base.parent != nil {
				base = base.parent
			}
		case "super":
			base = base.parent
		default:
			base = base.children[step]
		}
		if base == nil {
			return false
		}
	}
	return base.contains(owner) && base.contains(caller)
}

// Functions and unit struct constructors both occupy the value namespace.
// Carry the original owner through aliases and re-exports for method lookup.
type moduleTarget struct {
	fn    *ssa.Function
	scope *moduleScope
	unit  string
}

func (t moduleTarget) empty() bool { return t.fn == nil && t.scope == nil }

func (b *singleFileBuilder) resolve(prefix []rustparser.IPathExprSegmentContext, name string) (moduleTarget, bool) {
	scope := b.module
	if len(prefix) == 0 && len(b.localImports) == 0 {
		if entry := scope.functions[name]; entry.fn != nil {
			return moduleTarget{fn: entry.fn}, true
		}
		if _, ok := scope.unitStructs[name]; ok {
			return moduleTarget{scope: scope, unit: name}, true
		}
		if _, ok := scope.aliases[name]; !ok && len(scope.globs) == 0 {
			return moduleTarget{}, false
		}
	}
	parts := make([]string, 0, len(prefix)+1)
	for _, segment := range prefix {
		if segment == nil || segment.PathIdentSegment() == nil {
			return moduleTarget{}, false
		}
		parts = append(parts, segment.PathIdentSegment().GetText())
	}
	parts = append(parts, name)
	for i := len(b.localImports) - 1; i >= 0; i-- {
		imports := b.localImports[i]
		if alias, ok := imports.aliases[parts[0]]; ok {
			return scope.follow(alias, parts[1:], 0), true
		}
		if len(parts) == 1 {
			if target, found := scope.glob(imports.globs, name, scope); found {
				return target, true
			}
		}
	}
	return scope.lookupPath(parts, scope, 0)
}

// Import paths are rooted at the crate unless explicitly relative. Limit
// alias expansion so malformed cyclic re-exports cannot recurse forever.
func (s *moduleScope) follow(alias moduleAlias, tail []string, depth int) moduleTarget {
	if len(alias.path) == 0 || depth >= 16 {
		return moduleTarget{}
	}
	base := s
	if alias.path[0] != "super" && alias.path[0] != "self" {
		for base.parent != nil {
			base = base.parent
		}
	}
	parts := append(append([]string(nil), alias.path...), tail...)
	fn, _ := base.lookupPath(parts, s, depth+1)
	return fn
}

// Only a unique direct glob target can supply an unqualified name.
func (s *moduleScope) glob(globs []moduleAlias, name string, caller *moduleScope) (moduleTarget, bool) {
	var match moduleTarget
	for _, alias := range globs {
		if !s.allows(alias.visibility, caller) {
			continue
		}
		fn := s.follow(alias, []string{name}, 0)
		if fn.empty() {
			continue
		}
		if !match.empty() && match != fn {
			return moduleTarget{}, true
		}
		match = fn
	}
	return match, !match.empty()
}

func (s *moduleScope) lookupPath(parts []string, caller *moduleScope, depth int) (moduleTarget, bool) {
	known := false
	for i, part := range parts {
		if alias, ok := s.aliases[part]; ok {
			if !s.allows(alias.visibility, caller) {
				return moduleTarget{}, true
			}
			return s.follow(alias, parts[i+1:], depth), true
		}
		if i == len(parts)-1 {
			if vis, ok := s.unitStructs[part]; ok {
				if !s.allows(vis, caller) {
					return moduleTarget{}, true
				}
				return moduleTarget{scope: s, unit: part}, true
			}
			entry := s.functions[part]
			if entry.fn == nil && depth == 0 && len(s.globs) > 0 {
				if target, found := s.glob(s.globs, part, caller); found {
					return target, true
				}
			}
			if !s.allows(entry.visibility, caller) {
				return moduleTarget{}, true
			}
			return moduleTarget{fn: entry.fn}, known || entry.fn != nil
		}
		switch part {
		case "crate":
			for s.parent != nil {
				s = s.parent
			}
		case "self":
		case "super":
			s = s.parent
		default:
			child, ok := s.children[part]
			if !ok {
				return moduleTarget{}, known
			}
			if !s.allows(s.childAccess[part], caller) {
				return moduleTarget{}, true
			}
			s = child
		}
		known = true
		if s == nil {
			return moduleTarget{}, true
		}
	}
	return moduleTarget{}, known
}

// Record explicit imports, including nested groups and aliases. A glob
// or an underscore introduces no uniquely named binding here.
func (s *moduleImports) declareUse(tree rustparser.IUseTreeContext, prefix []string, vis access) {
	if tree == nil || tree.UNDERSCORE() != nil {
		return
	}
	parts := append([]string(nil), prefix...)
	if sub := tree.SimplePath(); sub != nil {
		if sub.GetStart() == nil || sub.GetStart().GetText() == "::" {
			return
		}
		for _, part := range sub.AllSimplePathSegment() {
			parts = append(parts, part.GetText())
		}
	}
	if tree.STAR() != nil {
		s.globs = append(s.globs, moduleAlias{parts, vis})
		return
	}
	if tree.LCURLYBRACE() != nil {
		for _, child := range tree.AllUseTree() {
			s.declareUse(child, parts, vis)
		}
		return
	}
	if len(parts) > 1 && parts[len(parts)-1] == "self" {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 {
		return
	}
	name := parts[len(parts)-1]
	if id := tree.Identifier(); id != nil {
		name = id.GetText()
	}
	if s.aliases == nil {
		s.aliases = make(map[string]moduleAlias)
	}
	if _, exists := s.aliases[name]; exists {
		parts = nil
	}
	s.aliases[name] = moduleAlias{parts, vis}
}

type moduleAlias struct {
	path       []string
	visibility access
}
