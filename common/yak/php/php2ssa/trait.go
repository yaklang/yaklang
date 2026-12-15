package php2ssa

import (
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"sort"
	"strings"
)

type traitAlias struct{ owner, method, alias string }
type traitMethod struct {
	owner  string
	name   string
	fn     *ssa.Function
	static bool
}

func (y *builder) traitType(name string) *ssa.Blueprint {
	parts := strings.Split(strings.TrimPrefix(name, "\\"), "\\")
	if len(parts) == 1 {
		return y.GetBluePrint(name)
	}
	app := y.GetProgram().GetApplication()
	if app == nil {
		return nil
	}
	lib, ok := app.GetLibrary(strings.Join(parts[:len(parts)-1], "."))
	if !ok || lib == nil {
		return nil
	}
	return lib.GetBluePrint(parts[len(parts)-1])
}

// Resolve after declarations have been collected. Capture names only so
// the declaration pass does not retain token streams for method bodies.
func (y *builder) composeTraits(class *ssa.Blueprint, use *phpparser.TraitUseContext) {
	if class == nil || use == nil || use.QualifiedNamespaceNameList() == nil {
		return
	}
	var names []string
	for _, n := range use.QualifiedNamespaceNameList().AllQualifiedNamespaceName() {
		names = append(names, n.GetText())
	}
	type precedence struct{ owner, method string }
	excluded := map[precedence]bool{}
	var aliases []traitAlias
	if adaptations := use.TraitAdaptations(); adaptations != nil {
		for _, item := range adaptations.AllTraitAdaptationStatement() {
			if p := item.TraitPrecedence(); p != nil && p.Identifier() != nil && p.QualifiedNamespaceNameList() != nil {
				for _, n := range p.QualifiedNamespaceNameList().AllQualifiedNamespaceName() {
					excluded[precedence{strings.ToLower(n.GetText()), strings.ToLower(p.Identifier().GetText())}] = true
				}
			} else if a := item.TraitAlias(); a != nil && a.Identifier() != nil && a.TraitMethodReference() != nil {
				ref := a.TraitMethodReference()
				if ref.Identifier() == nil {
					continue
				}
				owner := ""
				if n := ref.QualifiedNamespaceName(); n != nil {
					owner = strings.ToLower(n.GetText())
				}
				aliases = append(aliases, traitAlias{owner, strings.ToLower(ref.Identifier().GetText()), a.Identifier().GetText()})
			}
		}
	}
	store := y.StoreFunctionBuilder()
	class.AddLazyBuilder(func() {
		restore := y.SwitchFunctionBuilder(store)
		defer restore()
		methods := make(map[string][]traitMethod)
		for _, name := range names {
			source := y.traitType(name)
			if source == nil || source == class {
				continue
			}
			add := func(key string, f *ssa.Function, static bool) {
				if f == nil {
					return
				}
				k := strings.ToLower(key)
				methods[k] = append(methods[k], traitMethod{strings.ToLower(name), key, f, static})
			}
			for n, f := range source.NormalMethod {
				add(n, f, false)
			}
			for n, f := range source.StaticMethod {
				add(n, f, true)
			}
		}
		// The class's declarations take priority. A conflict without a
		// unique resolution must not pick an arbitrary map iteration winner.
		local := make(map[string]bool)
		for key := range class.NormalMethod {
			local[strings.ToLower(key)] = true
		}
		for key := range class.StaticMethod {
			local[strings.ToLower(key)] = true
		}
		bind := func(key, owner, alias string) {
			var selected *traitMethod
			for i, m := range methods[key] {
				if owner != "" {
					if m.owner != owner {
						continue
					}
				} else if excluded[precedence{m.owner, key}] {
					continue
				}
				if selected != nil {
					return
				}
				selected = &methods[key][i]
			}
			if selected == nil {
				return
			}
			name := selected.name
			if alias != "" {
				name = alias
			}
			if local[strings.ToLower(name)] {
				return
			}
			// Preserve the original declaring receiver for other users of
			// this trait. RegisterNormalMethod would reparent the function.
			if selected.static {
				class.StaticMethod[name] = selected.fn
			} else {
				class.NormalMethod[name] = selected.fn
			}
		}
		keys := make([]string, 0, len(methods))
		for k := range methods {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			bind(k, "", "")
		}
		for _, a := range aliases {
			bind(a.method, a.owner, a.alias)
		}
	})
}
