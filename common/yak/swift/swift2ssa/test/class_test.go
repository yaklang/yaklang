package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestSwiftClassMembers(t *testing.T) {
	t.Run("fields init methods and static", func(t *testing.T) {
		checkSyntaxFlow(t, `
class Counter {
    var value: Int
    static let base = 10
    init(start: Int) {
        value = start
    }
    func increment() {
        value = value + 1
    }
    func current() -> Int {
        return value
    }
    static func answer() -> Int {
        return base
    }
}
let counter = Counter(start: 5)
counter.increment()
println(counter.current())
println(Counter.base)
println(Counter.answer())
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"5", "10"},
		})
	})

	t.Run("computed property", func(t *testing.T) {
		checkSyntaxFlow(t, `
struct Rect {
    var width: Int
    var height: Int
    var area: Int {
        width * height
    }
}
let r = Rect(width: 3, height: 4)
println(r.area)
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"3", "4"},
		})
	})

	t.Run("subscript", func(t *testing.T) {
		checkSymbols(t, `
struct Indexed {
    var first: Int
    subscript(i: Int) -> Int {
        return first
    }
}
let indexed = Indexed(first: 1)
`, "Indexed", "indexed")
	})

	t.Run("deinit", func(t *testing.T) {
		checkSymbols(t, `
class Resource {
    var closed: Bool = false
    deinit {
        closed = true
    }
}
`, "Resource")
	})
}

func TestSwiftInheritanceAndProtocol(t *testing.T) {
	t.Run("inheritance and override", func(t *testing.T) {
		checkSyntaxFlow(t, `
class Animal {
    func sound() -> String {
        return "animal"
    }
}
class Dog: Animal {
    override func sound() -> String {
        return "dog"
    }
}
let dog = Dog()
println(dog.sound())
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {`"dog"`},
		})
	})

	t.Run("protocol and extension", func(t *testing.T) {
		checkSyntaxFlow(t, `
protocol Greeter {
    func greet() -> String
}
struct Person: Greeter {
    let name: String
    func greet() -> String {
        return name
    }
}
extension Person {
    func loud() -> String {
        return name
    }
}
let person = Person(name: "Ada")
println(person.greet())
println(person.loud())
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {`"Ada"`},
		})
	})

	t.Run("initializer delegation", func(t *testing.T) {
		checkSymbols(t, `
class Base {
    var x: Int
    init(x: Int) {
        self.x = x
    }
    convenience init() {
        self.init(x: 1)
    }
}
`, "Base", "x")
	})
}

func TestSwiftEnumsAndSwitch(t *testing.T) {
	t.Run("enum cases and switch", func(t *testing.T) {
		checkSyntaxFlow(t, `
enum Direction {
    case north
    case south
}
let dir = Direction.north
switch dir {
case .north:
    println("N")
case .south:
    println("S")
}
`, `println(* as $source)`, map[string][]string{
			"source": {`"N"`},
		})
	})

	t.Run("enum associated value binding", func(t *testing.T) {
		checkSyntaxFlow(t, `
enum Result {
    case ok(Int)
    case fail(String)
}
func describe(_ r: Result) {
    switch r {
    case .ok(let value):
        println(value)
    case .fail(let message):
        println(message)
    }
}
let good = Result.ok(42)
describe(good)
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"42"},
		})
	})

	t.Run("enum methods and raw value", func(t *testing.T) {
		checkSymbols(t, `
enum Code: Int {
    case ok = 200
    case notFound = 404
    func isOK() -> Bool {
        return self == .ok
    }
}
`, "Code")
	})

	t.Run("switch value expression", func(t *testing.T) {
		checkSyntaxFlow(t, `
let n = 2
let label = switch n {
case 1:
    "one"
case 2:
    "two"
default:
    "other"
}
println(label)
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {`"one"`, `"two"`, `"other"`},
		})
	})
}

func TestSwiftGenericsAndActors(t *testing.T) {
	t.Run("generic function and struct", func(t *testing.T) {
		checkSyntaxFlow(t, `
func identity<T>(_ value: T) -> T {
    return value
}
struct Box<T> {
    let value: T
    func get() -> T {
        return value
    }
}
let box = Box<Int>(value: 12)
println(box.get())
println(identity(3))
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"12", "3"},
		})
	})

	t.Run("actor declaration", func(t *testing.T) {
		prog, err := ssaapi.Parse(swiftWithPrintln(`
actor Cache {
    var count = 0
    func clear() {
        count = 0
    }
}
let cache = Cache()
println(cache.count)
`), ssaapi.WithLanguage(ssaconfig.SWIFT), ssaapi.WithMemory())
		require.NoError(t, err)
		require.NotEmpty(t, prog.Ref("Cache"))
		require.NotEmpty(t, prog.Ref("cache"))
	})
}

func TestSwiftAdditionalClassFeatures(t *testing.T) {
	t.Run("convenience initializer delegates to designated init", func(t *testing.T) {
		checkSyntaxFlow(t, `
class Base {
    var x: Int
    init(x: Int) {
        self.x = x
    }
    convenience init() {
        self.init(x: 7)
    }
}
let base = Base()
println(base.x)
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"7"},
		})
	})

	t.Run("subscript read", func(t *testing.T) {
		checkSyntaxFlow(t, `
struct Indexed {
    var first: Int
    subscript(i: Int) -> Int {
        return first
    }
}
let indexed = Indexed(first: 9)
println(indexed[0])
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"9"},
		})
	})

	t.Run("computed property setter", func(t *testing.T) {
		checkSyntaxFlow(t, `
struct Box {
    var width: Int
    var scaled: Int {
        get {
            return width * 2
        }
        set {
            width = newValue / 2
        }
    }
}
let box = Box(width: 4)
println(box.scaled)
box.scaled = 10
println(box.width)
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"4", "10"},
		})
	})

	t.Run("typealias resolves target type", func(t *testing.T) {
		checkSyntaxFlow(t, `
class Counter {
    var value: Int
    init(value: Int) {
        self.value = value
    }
}
typealias AliasCounter = Counter
func show(_ c: AliasCounter) {
    println(c.value)
}
let c = Counter(value: 11)
show(c)
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"11"},
		})
	})
}

func TestSwiftExpressionForms(t *testing.T) {
	t.Run("if expression", func(t *testing.T) {
		checkSyntaxFlow(t, `
let flag = true
let result = if flag {
    10
} else {
    20
}
println(result)
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"10", "20"},
		})
	})

	t.Run("switch case where", func(t *testing.T) {
		checkSyntaxFlow(t, `
func classify(_ value: Int) -> Int {
    switch value {
    case let x where x > 5:
        return 1
    default:
        return 0
    }
}
println(classify(8))
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"1", "0"},
		})
	})

	t.Run("for where clause", func(t *testing.T) {
		code := `
var total = 0
for n in 1...4 where n > 2 {
    total = total + n
}
println(total)
`
		prog := parseSwiftForTest(t, code)
		require.GreaterOrEqual(t, countInstructions(prog, func(inst ssa.Instruction) bool {
			return inst.GetOpcode() == ssa.SSAOpcodeLoop
		}), 1)
		require.NotEmpty(t, prog.Ref("total"))
	})

	t.Run("dynamic nil coalescing", func(t *testing.T) {
		checkSyntaxFlow(t, `
func fallback(_ value: Int?) -> Int {
    return value ?? 9
}
println(fallback(3))
println(fallback(nil))
`, `println(* #-> * as $source)`, map[string][]string{
			"source": {"9", "3", "nil"},
		})
	})
}

func TestSwiftProtocolDispatch(t *testing.T) {
	checkSyntaxFlow(t, `
protocol Greeter {
    func greet() -> String
}
struct Person: Greeter {
    let name: String
    func greet() -> String {
        return name
    }
}
func welcome(_ greeter: Greeter) -> String {
    return greeter.greet()
}
let person = Person(name: "Ada")
println(welcome(person))
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {`"Ada"`},
	})

	checkSyntaxFlow(t, `
protocol Greeter {
    func greet() -> String
}
extension Greeter {
    func welcome() -> String {
        return greet()
    }
}
struct Person: Greeter {
    let name: String
    func greet() -> String {
        return name
    }
}
let person = Person(name: "Linus")
println(person.welcome())
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {`"Linus"`},
	})
}
