package test

import "testing"

func TestPythonMatchFirstSuccessfulCase(t *testing.T) {
	// Check the complete set of reachable calls. Merely finding a wanted
	// value would miss fall-through into subsequent clauses.
	for _, tc := range []struct {
		name, code string
	}{
		{"first match and literal separator", `
match "a|b":
    case "a" | "b": println("wrong")
    case "a|b": println(7)
    case _: println("fallthrough")
`},
		{"nested or and grouping", `
match "λβ"[1]:
    case ("α" | "β"): println(7)
    case _: println("wrong")
`},
		{"negative literal", `
match -3:
    case -4 | -3: println(7)
    case _: println("wrong")
`},
		{"guard only evaluated for successful pattern", `
match 3:
    case 2 if println("skipped"): println("wrong")
    case value if value == 9: println("wrong")
    case value if value == 3: println(value + 4)
    case _: println("wrong")
`},
		{"capture before failed guard", `
match 7:
    case value if False: println("wrong")
    case _: println(value)
`},
		{"nested mapping and sequence", `
match {"pair": [5, 7], "other": 9}:
    case {"missing": _}: println("wrong")
    case {"pair": [5, selected]}: println(selected)
    case _: println("wrong")
`},
		{"nested alternatives bind different members", `
match [7, 2]:
    case [1, selected] | [selected, 2]: println(selected)
    case _: println("wrong")
`},
		{"middle star and suffix", `
match (1, 6, 7, 4):
    case (head, *middle, 4): println(middle[1])
    case _: println("wrong")
`},
		{"sequence length", `
match [7]:
    case [a, *rest, z]: println("wrong")
    case [a]: println(a)
    case _: println("wrong")
`},
		{"string is not a match sequence", `
match "ab":
    case [a,b]: println("wrong")
    case _: println(7)
`},
		{"singleton identity", `
match 1:
    case True: println("wrong")
    case False: println("wrong")
    case None: println("wrong")
    case 1: println(7)
    case _: println("wrong")
`},
		{"none singleton", `
match None:
    case None: println(7)
    case _: println("wrong")
`},
		{"no matching case", `
v = 7
match "left":
    case "right": v = 8
println(v)
`},
	} {
		t.Run(tc.name, func(t *testing.T) { CheckPythonPrintlnValue(tc.code, []string{"7"}, t) })
	}
}

func TestPythonMatchUnknownPaths(t *testing.T) {
	CheckPythonPrintlnValue(`
def demo(subject):
    match subject:
        case 1: println("first")
        case 2 | 3: println("second")
        case _: println("fallback")
`, []string{`"first"`, `"second"`, `"fallback"`}, t)
	CheckPythonPrintlnValue(`
def demo(flag):
    match 3:
        case selected if flag: println(selected)
        case 3: println(7)
        case _: println("unreachable")
`, []string{"3", "7"}, t)
}
