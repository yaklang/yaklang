package ssa

import "golang.org/x/exp/slices"

// sortedStringKeys returns map keys in lexical order.  SSA emission order must
// not depend on Go's randomized map iteration; these helpers are used where
// the iteration order reaches persistent IR.
func sortedStringKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
