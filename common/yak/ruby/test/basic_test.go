package test

import "testing"

func TestRubyBasicLiteralsAndOperators(t *testing.T) {
	checkPrintlnValue(t, `
a = 1 + 2 * 3
b = (10 - 4) * 2
c = 17 % 5
d = -a
puts a
puts b
puts c
puts d
puts 1 < 2 && 3 >= 3
puts 1 == 2 || 4 != 5
puts !false
puts "hello"
`, "7", "12", "2", "-7", "true", "true", "true", `"hello"`)
}

func TestRubyStringInterpolation(t *testing.T) {
	checkPrintlnValue(t, `
name = "ruby"
version = 5
puts "hello #{name} #{version + 1}"
puts "a\nb"
`, `"hello ruby 6"`, `"a\nb"`)
}

func TestRubyCollectionsAndBlocksParse(t *testing.T) {
	checkPrintlnValue(t, `
arr = [1, 2, 3]
h = { a: 10, "b" => 20 }
puts arr[0]
puts h[:a]
puts h["b"]
`, "1", "10", "20")
}
