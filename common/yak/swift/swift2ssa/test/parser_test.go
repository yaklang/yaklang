package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/swift/swift2ssa"
)

func TestSwiftParserSyntaxCoverage(t *testing.T) {
	cases := map[string]string{
		"basic": `
import Foundation
let greeting = "hello"
var count: Int = 2
func add(_ a: Int, _ b: Int) -> Int {
    return a + b
}
let result = add(count, 3)
print(result)
`,
		"class_protocol_extension": `
class Animal {
    var name: String
    init(name: String) { self.name = name }
    func speak() -> String { return name }
}
final class Dog: Animal {
    override func speak() -> String { return "woof" }
    convenience init() { self.init(name: "dog") }
}
struct Point: Equatable {
    var x: Int
    var y: Int
    func sum() -> Int { x + y }
}
enum Kind: Int {
    case fast = 1
    case slow
    case other(String, Int)
}
protocol Named {
    var name: String { get }
    func describe() -> String
}
extension Point: Named {
    var name: String { return "point" }
    func describe() -> String { return "\(x),\(y)" }
}
`,
		"control": `
func classify(_ value: Int?) -> String {
    guard let v = value else { return "none" }
    if v > 10 {
        return "big"
    } else if v > 3 {
        return "medium"
    }
    for i in 0..<v where i % 2 == 0 {
        print(i)
    }
    var n = 0
    while n < v {
        n += 1
        if n == 2 { continue }
        if n == 4 { break }
    }
    repeat { n -= 1 } while n > 0
    switch v {
    case 1, 2: return "small"
    case let x where x > 5: return "x"
    default: return "other"
    }
}
`,
		"closure_generic": `
let numbers = [1, 2, 3]
let doubled = numbers.map { value in value * 2 }
let filtered = numbers.filter { $0 > 1 }
func swapTwo<T>(_ a: inout T, _ b: inout T) {
    let temp = a
    a = b
    b = temp
}
var nested: Array<Array<Int>> = [[1], [2]]
let shifted = 8 >> 1
let shiftedLeft = 4 << 2
let optional: Int? = 3
let chained = optional?.description
let dict: [String: Int] = ["a": 1, "b": 2]
let empty: [String] = []
let tuple = (1, "x")
let labeled = (x: 1, y: 2)
`,
		"swift_modern_syntax": `
@available(iOS 17.0, *)
public struct Modern<Element: Sendable>: Sendable {
    public let value: Element
    public init(value: Element) {
        self.value = value
    }
    public func transform<T>(_ body: (Element) throws -> T) rethrows -> T {
        return try body(value)
    }
}
async let pending = fetch()
let outcome = await pending
let result = try? await operation()
let raw = #"raw \(interpolation) text"# as String
let multi = """
line one
line two
"""
if #available(iOS 16, *) {
    print(multi)
}
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			tree, err := swift2ssa.Frontend(src)
			require.NoError(t, err)
			require.NotNil(t, tree)
			if parser, ok := tree.GetParser().(interface{ ReleaseParseState() }); ok {
				parser.ReleaseParseState()
			}
		})
	}
}
