package linkfilter

// This file is the reflection-time (documentation / IDE autocomplete / AI
// library-selection) projection of the keep allowlist.
//
// The patched linker (`reflect-prune-link exec --profile allowlist`) prunes
// every exported method that is only reachable through reflection unless a keep
// rule protects its receiver type. Documentation generators run on a stock,
// unpruned toolchain and reflect over the same runtime types, so they MUST apply
// the exact same matcher: otherwise `doc.gob.zst` advertises methods the shipped
// binary prunes, and every documented call fails at runtime with
// "no such field or method".
//
// The matcher below deliberately reuses the linker's own
// yakReflectKeepRuleIndexForReceiver implementation (see linkfilter.go), so the
// documented surface and the binary surface cannot drift.

import (
	"reflect"
	"strings"
)

// ReflectAllowlist is the reflection-time view of a keep allowlist. A nil
// *ReflectAllowlist allows everything, which is exactly the behaviour of a
// stock (unpruned) toolchain.
type ReflectAllowlist struct {
	rules []KeepRule
}

// NewReflectAllowlist wraps parsed keep rules. An empty rule set disables
// filtering (returns nil), so callers can treat "no rules" as "stock build".
func NewReflectAllowlist(rules []KeepRule) *ReflectAllowlist {
	if len(rules) == 0 {
		return nil
	}
	return &ReflectAllowlist{rules: rules}
}

// LoadReflectAllowlist reads and parses a keep allowlist file.
func LoadReflectAllowlist(path string) (*ReflectAllowlist, error) {
	rules, err := LoadKeepAllowlist(path)
	if err != nil {
		return nil, err
	}
	return NewReflectAllowlist(rules), nil
}

// Len returns the number of keep rules; 0 means "no filtering".
func (a *ReflectAllowlist) Len() int {
	if a == nil {
		return 0
	}
	return len(a.rules)
}

// Rules returns a copy of the underlying rules for diagnostics/reporting.
func (a *ReflectAllowlist) Rules() []KeepRule {
	if a == nil {
		return nil
	}
	out := make([]KeepRule, len(a.rules))
	copy(out, a.rules)
	return out
}

// ReflectTypeKeepIdentity resolves the (package, receiver type name) pair the
// linker matcher uses for a reflect.Type: pointers are unwrapped and generic
// type arguments are stripped, mirroring the linker's symbol normalisation
// (pkg.Type, *pkg.Type, pkg.Type[go.shape.int]).
//
// ok is false for unnamed types (builtins, composites, anonymous structs); the
// linker never prunes methods of unnamed types.
func ReflectTypeKeepIdentity(typ reflect.Type) (pkg, name string, ok bool) {
	for typ != nil && typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ == nil {
		return "", "", false
	}
	name = stripGenericArgs(typ.Name())
	if name == "" {
		return "", "", false
	}
	return typ.PkgPath(), name, true
}

// MatchesReceiver reports whether the rule protects the receiver type described
// by its owning import path and type name. It reuses the linker's own matcher so
// generator-side exemptions (a `//yak:reflect-keep` directive that overrides the
// boundary wall) can never disagree with what the linker actually keeps.
func (r KeepRule) MatchesReceiver(pkgPath, typeName string) bool {
	full := typeName
	if pkgPath != "" {
		full = pkgPath + "." + typeName
	}
	return yakReflectKeepRuleIndexForReceiver([]KeepRule{r}, pkgPath, typeName, full) >= 0
}

// AllowsReflectType reports whether the methods of typ survive the allowlist
// pruning, i.e. whether documenting them is safe on a `-profile allowlist`
// binary.
//
// Semantics (identical to the linker):
//   - interfaces are always kept: Go's linker never prunes interface methods;
//   - unnamed/composite types are always kept (they own no prunable method);
//   - named concrete types match KeepRuleType (T and *T, generic arguments
//     stripped), KeepRulePackage (exact package) and KeepRulePackageSubtree
//     (package and all subpackages).
func (a *ReflectAllowlist) AllowsReflectType(typ reflect.Type) bool {
	if a == nil || len(a.rules) == 0 || typ == nil {
		return true
	}
	base := typ
	for base.Kind() == reflect.Pointer {
		base = base.Elem()
		if base == nil {
			return true
		}
	}
	// Interface methods are dispatched dynamically and are never pruned.
	if base.Kind() == reflect.Interface {
		return true
	}
	pkgPath, typeName, ok := ReflectTypeKeepIdentity(base)
	if !ok {
		return true
	}
	full := typeName
	if pkgPath != "" {
		full = pkgPath + "." + typeName
	}
	return yakReflectKeepRuleIndexForReceiver(a.rules, pkgPath, typeName, full) >= 0
}

// AllowsPackage reports whether every type of pkgPath (and, for subtree rules,
// of its subpackages) is kept. Type rules never keep a whole package.
func (a *ReflectAllowlist) AllowsPackage(pkgPath string) bool {
	if a == nil || len(a.rules) == 0 {
		return true
	}
	pkgPath = strings.TrimSpace(pkgPath)
	if pkgPath == "" {
		return true
	}
	return yakReflectKeepRuleIndexForReceiver(a.rules, pkgPath, "", "") >= 0
}

// MatchedRule returns the first keep rule protecting typ, if any. It exists for
// reports and tests; AllowsReflectType is the semantic API.
func (a *ReflectAllowlist) MatchedRule(typ reflect.Type) (KeepRule, bool) {
	if a == nil || len(a.rules) == 0 || typ == nil {
		return KeepRule{}, false
	}
	base := typ
	for base.Kind() == reflect.Pointer {
		base = base.Elem()
		if base == nil {
			return KeepRule{}, false
		}
	}
	pkgPath, typeName, ok := ReflectTypeKeepIdentity(base)
	if !ok {
		return KeepRule{}, false
	}
	full := typeName
	if pkgPath != "" {
		full = pkgPath + "." + typeName
	}
	if idx := yakReflectKeepRuleIndexForReceiver(a.rules, pkgPath, typeName, full); idx >= 0 {
		return a.rules[idx], true
	}
	return KeepRule{}, false
}
