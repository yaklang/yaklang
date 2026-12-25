package test

import (
	"testing"
)

func TestSwiftOptionals(t *testing.T) {
	checkSyntaxFlow(t, `
let missing: String? = nil
let fallback = missing ?? "anonymous"
println(fallback)
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {`"anonymous"`},
	})

	checkSyntaxFlow(t, `
struct Profile {
    var name: String
}
let profile: Profile? = Profile(name: "Ada")
if let p = profile {
    println(p.name)
}
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {`"Ada"`},
	})

	checkSyntaxFlow(t, `
let maybe: Int? = 7
if let value = maybe {
    println(value)
} else {
    println("none")
}
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {"7", `"none"`},
	})

	checkSyntaxFlow(t, `
struct Profile {
    var name: String
}
let profile: Profile? = Profile(name: "Grace")
println(profile?.name)
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {`"Grace"`},
	})

	checkSyntaxFlow(t, `
func unwrap(_ input: Int?) -> Int {
    guard let value = input else {
        return 0
    }
    return value
}
println(unwrap(5))
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {"5", "0"},
	})
}

func TestSwiftCollections(t *testing.T) {
	checkPrintlnValue(t, `
var values = [10, 20, 30]
values[1] = 25
println(values[1])
println(values[0] + values[2])
println(values.count)
values.append(40)
println(values[3])
`, "25", "40", "3", "40")

	checkPrintlnValue(t, `
let mapping = ["a": 1, "b": 2]
println(mapping["b"])
`, "2")

	checkPrintlnValue(t, `
let pair = (7, 8)
let (x, y) = pair
println(x)
println(y)
`, "7", "8")

	checkPrintlnValue(t, `
let empty: [String: Int] = [:]
println(empty.count)
`, "0")
}

func TestSwiftCollectionLoopAndMap(t *testing.T) {
	checkSyntaxFlow(t, `
let items = [1, 2, 3]
var sum = 0
for item in items {
    sum = sum + item
}
println(sum)
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {"0", "1", "2", "3"},
	})
}
