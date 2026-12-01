package test

import "testing"

// The static-analyze chain must resolve the same builtin functions as the
// code-scan chain; both use yak2ssa.BuiltinSymbols.
func TestBuiltinSymbolsStaticAnalyze(t *testing.T) {
	check(t, `
print("hello")
println("hello")
printf("%s", "hello")
a = len("abc")
b = cap(a)
c = append([], 1)
m = make(map[string]int)
die("boom")
`, []string{})
}
