package kotlin2ssa

import (
	kotlinparser "github.com/yaklang/yaklang/common/yak/kotlin/parser"
	"maps"
	"strconv"
	"strings"
)

// A local constructor is visible from its declaration to the end of
// the block. Never publish its methods in the package index.
type localClass struct {
	name   string
	info   *declaration
	bases  []string
	parent *localClass
}

func (b *singleFileBuilder) bindLocalClass(c kotlinparser.IClassDeclarationContext) {
	at := c.GetStart().GetStart()
	name := c.SimpleIdentifier().GetText()
	if !b.privateDefs {
		b.defs = maps.Clone(b.defs)
		if b.defs == nil {
			b.defs = make(map[int]*declaration)
		}
		b.privateDefs = true
	}
	info := b.defs[at]
	if info == nil {
		key := qualified(b.pkg, name) + "$local$" + b.GetEditor().GetIrSourceHash() + "$" + strconv.Itoa(at)
		info = b.declareClass(c, key)
	}
	if info.class != nil {
		b.locals = &localClass{name: name, info: info, bases: b.superTypes(c), parent: b.locals}
	}
}

func (b *singleFileBuilder) superTypes(c kotlinparser.IClassDeclarationContext) []string {
	specs := c.DelegationSpecifiers()
	if specs == nil {
		return nil
	}
	var out []string
	for _, entry := range specs.AllAnnotatedDelegationSpecifier() {
		spec := entry.DelegationSpecifier()
		if spec == nil {
			continue
		}
		typ := spec.UserType()
		if ctor := spec.ConstructorInvocation(); ctor != nil {
			typ = ctor.UserType()
		}
		if by := spec.ExplicitDelegation(); by != nil {
			typ = by.UserType()
		}
		if typ != nil {
			out = append(out, b.contextTypeName(typ.GetText()))
		}
	}
	return out
}

// Follow declared base types only, without equating distinct generic
// arguments. Malformed cyclic hierarchies cannot recurse indefinitely.
func (b *singleFileBuilder) assignableContext(have, want string) bool {
	if have == "" || want == "" {
		return false
	}
	if have == want {
		return true
	}
	if b.symbols == nil {
		return false
	}
	b.symbols.RLock()
	defer b.symbols.RUnlock()
	if len(b.symbols.bases) == 0 && b.locals == nil {
		return false
	}
	seen := make(map[string]bool)
	stack := []string{have}
	for len(stack) > 0 {
		i := len(stack) - 1
		name := stack[i]
		stack = stack[:i]
		if seen[name] {
			continue
		}
		seen[name] = true
		base, _, _ := strings.Cut(name, "<")
		parents := b.symbols.bases[base]
		for local := b.locals; local != nil; local = local.parent {
			if local.info.class.Name == base {
				parents = local.bases
				break
			}
		}
		for _, parent := range parents {
			if parent == want {
				return true
			}
			if !seen[parent] {
				stack = append(stack, parent)
			}
		}
	}
	return false
}
