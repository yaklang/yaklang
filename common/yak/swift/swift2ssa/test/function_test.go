package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	ssatest "github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestSwiftFunctionsAndParameters(t *testing.T) {
	t.Run("parameters and return", func(t *testing.T) {
		checkSyntaxFlow(t, `
func add(_ a: Int, _ b: Int) -> Int {
    return a + b
}
println(add(2, 3))
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"2", "3"},
		})
	})

	t.Run("argument labels and default value", func(t *testing.T) {
		checkSyntaxFlow(t, `
func greet(name: String = "swift", times: Int = 2) -> String {
    return name
}
func defaultGreeting() -> String {
    return greet()
}
println(greet(name: "hi"))
println(defaultGreeting())
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"\"hi\"", `"swift"`},
		})
	})

	t.Run("call skips first default by label", func(t *testing.T) {
		checkSyntaxFlow(t, `
func combine(first: Int = 1, second: Int = 2) -> Int {
    return first + second
}
println(combine(second: 9))
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"1", "9"},
		})
	})

	t.Run("nested function", func(t *testing.T) {
		checkSymbols(t, `
func outer() -> Int {
    func inner(_ x: Int) -> Int {
        return x * 2
    }
    return inner(4)
}
println(outer())
`, "outer", "inner")
	})

	t.Run("implicit return last expression", func(t *testing.T) {
		checkSyntaxFlow(t, `
func square(_ x: Int) -> Int {
    x * x
}
println(square(7))
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"7"},
		})
	})

	t.Run("inout and variadic signature", func(t *testing.T) {
		checkSymbols(t, `
func bump(_ value: inout Int) {
    value = value + 1
}
func sum(_ values: Int...) -> Int {
    return 0
}
var x = 1
bump(&x)
println(sum(1, 2, 3))
`, "bump", "sum", "x")
	})
}

func TestSwiftClosures(t *testing.T) {
	t.Run("closure invocation with signature", func(t *testing.T) {
		checkSyntaxFlow(t, `
let f = { (x: Int) -> Int in
    return x + 1
}
println(f(2))
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"2"},
		})
	})

	t.Run("shorthand arguments", func(t *testing.T) {
		checkSyntaxFlow(t, `
let double = { $0 * 2 }
println(double(3))
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"3"},
		})
	})

	t.Run("closure captures outer value", func(t *testing.T) {
		ssatest.CheckSyntaxFlowContain(t, swiftWithPrintln(`
func main() {
    let n = 10
    let f = { (x: Int) -> Int in
        return x + n
    }
    println(f(1))
}
`), `println(* #-> * as $source)`, map[string][]string{
			"source": {"10"},
		}, ssaapi.WithLanguage(ssaconfig.SWIFT), ssaapi.WithMemory())
	})

	t.Run("trailing closure argument", func(t *testing.T) {
		checkSyntaxFlow(t, `
func apply(_ value: Int, _ transform: (Int) -> Int) -> Int {
    return transform(value)
}
let result = apply(3) { $0 * 2 }
println(result)
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"3"},
		})
	})

	t.Run("closure symbol exists", func(t *testing.T) {
		checkSymbols(t, `
let closure = { (v: Int) in
    println(v)
}
closure(9)
`, "closure")
	})
}

func TestSwiftUnsupportedNotes(t *testing.T) {
	// Sanity: parser can still consume attributes and availabilities around
	// declarations without dropping the body.
	prog, err := ssaapi.Parse(swiftWithPrintln(`
@available(iOS 13.0, *)
func available(_ x: Int) -> Int {
    return x
}
println(available(5))
`), ssaapi.WithLanguage(ssaconfig.SWIFT), ssaapi.WithMemory())
	require.NoError(t, err)
	require.NotEmpty(t, prog.Ref("available"))
}
