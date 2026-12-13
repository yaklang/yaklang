package test

import "testing"

func TestPythonSequenceSlice(t *testing.T) {
	for _, tc := range []struct{ name, expression string }{
		{"reversed list", "[2,7,9][::-1][1]"},
		{"tuple and negative index", "(5,7,9,1)[1:4:2][-2]"},
		{"offset from end", "[5,7,9][-2:][0]"},
		{"clamp both ends", "[7,3,4][-30:90][0]"},
		{"negative step", "[5,7,9,2][3:0:-2][1]"},
		{"none bound", "[7,3][None:None:None][0]"},
		{"oversized step", "[5,7,9][1::9223372036854775807][0]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			CheckPythonPrintlnValue("println("+tc.expression+")", []string{"7"}, t)
		})
	}

	CheckPythonPrintlnValue(`
values = [1, 2, 3]
copy = values[:]
values[0] = 4
copy[2] = 5
copy.append(6)
println(copy[0])
println(values[-1])
println(copy[-1])
`, []string{"1", "3", "6"}, t)
	CheckPythonPrintlnValue(`
word = "aβc"
println(word[::-1])
println(word[:-1:-1])
println(word[-2::2])
`, []string{`"cβa"`, `""`, `"β"`}, t)
}
