package scala2ssa

import (
	"strings"

	scalaparser "github.com/yaklang/yaklang/common/yak/scala/parser"
)

type wildcardImport struct {
	prefix   string
	excluded map[string]bool
}

type importScope struct {
	parent *importScope
	owner  string
	names  map[string]string
	stars  []wildcardImport
}

func (b *singleFileBuilder) enterImports() func() {
	prev := b.selectors
	b.selectors = &importScope{parent: prev, owner: b.owner}
	return func() { b.selectors = prev }
}

func (s *importScope) add(name, target string) {
	if s.names == nil {
		s.names = make(map[string]string)
	}
	if old, ok := s.names[name]; ok && old != target {
		target = ""
	}
	s.names[name] = target
}

func (s *importScope) declare(raw scalaparser.IImportDeclContext) {
	for _, expr := range raw.AllImportExpr() {
		ref := expr.SimpleRef()
		if ref == nil || len(ref.AllId()) != 1 {
			continue
		}
		prefix := ref.Id(0).GetText()
		if expr.AS() != nil && len(expr.AllId()) == 1 {
			s.add(expr.Id(0).GetText(), prefix)
			continue
		}
		for _, id := range expr.AllId() {
			prefix += "." + id.GetText()
		}

		spec := expr.ImportSpec()
		if spec == nil {
			continue
		}
		var star bool
		group := wildcardImport{prefix: prefix}
		add := func(n scalaparser.INamedSelectorContext, w scalaparser.IWildCardSelectorContext) {
			if n != nil && len(n.AllId()) > 0 {
				name := n.Id(0).GetText()
				if name == "*" {
					star = true
					return
				}
				if n.USCORE() != nil || len(n.AllId()) > 1 {
					if group.excluded == nil {
						group.excluded = make(map[string]bool)
					}
					group.excluded[name] = true
				}
				if n.USCORE() != nil {
					return
				}
				s.add(n.Id(len(n.AllId())-1).GetText(), qualify(prefix, name))
			} else if w != nil && (w.GetText() == "*" || w.GetText() == "_") {
				star = true
			}
		}
		if list := spec.ImportSelectors(); list != nil {
			for _, item := range list.AllImportSelector() {
				add(item.NamedSelector(), item.WildCardSelector())
			}
		} else {
			add(spec.NamedSelector(), spec.WildCardSelector())
		}
		if star {
			s.stars = append(s.stars, group)
		}
	}
}

// Resolve a name relative to its lexical template, then explicit imports,
// unambiguous wildcard imports and package names. Stop at a hidden name.
func (b *singleFileBuilder) lookupName(name string, exists func(string) bool) string {
	first, _, _ := strings.Cut(name, ".")
	tail := name[len(first):]
	if first == "this" {
		return b.owner + tail
	}
	if first == "_root_" {
		return strings.TrimPrefix(name, "_root_.")
	}
	if b.owner != "" {
		if full := qualify(b.owner, name); exists(full) {
			return full
		}
	}
	find := func(owner, path string) string {
		if strings.HasPrefix(path, "_root_.") {
			return strings.TrimPrefix(path, "_root_.")
		}
		// Resolve a local selector relative to the lexical template in
		// which the import was declared, including outer objects.
		for owner != "" && owner != b.pkg {
			if full := qualify(owner, path); exists(full) {
				return full
			}
			i := strings.LastIndexByte(owner, '.')
			if i < 0 {
				break
			}
			owner = owner[:i]
		}
		if b.pkg != "" {
			if full := qualify(b.pkg, path); exists(full) {
				return full
			}
		}
		if exists(path) {
			return path
		}
		return ""
	}
	for scope := b.selectors; scope != nil; scope = scope.parent {
		if target, ok := scope.names[first]; ok {
			if target == "" {
				return ""
			}
			return find(scope.owner, target+tail)
		}
		var result string
		for _, group := range scope.stars {
			if group.excluded[first] {
				continue
			}
			if key := find(scope.owner, qualify(group.prefix, name)); key != "" {
				if result != "" && result != key {
					return ""
				}
				result = key
			}
		}
		if result != "" {
			return result
		}
	}
	return find("", name)
}
