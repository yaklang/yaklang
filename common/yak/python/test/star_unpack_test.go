package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// A starred loop target past the end of a known sequence must not abort the
// module build. When the slice bounds were wrong the lazy builder recovered a
// panic, so every statement after the loop silently disappeared.
func TestPython_StarUnpackShorterSequence(t *testing.T) {
	cases := map[string]string{
		"star at end": `
for a, b, *c in [(1,)]:
    pass
println(a)
println(b)
println(c)
`,
		"star inside": `
for a, b, c, *d in [(1, 2)]:
    pass
println(a)
println(d)
`,
		"star beyond": `
for a, b, c, d, *e in [(1, 2, 3)]:
    pass
println(e)
`,
		"comprehension": `
values = [x for a, b, c, *d in [(1, 2)]]
println(values)
`,
	}

	for name, code := range cases {
		t.Run(name, func(t *testing.T) {
			prog, err := ssaapi.Parse(code,
				ssaapi.WithLanguage(ssaconfig.PYTHON),
				ssaapi.WithMemory(),
			)
			require.NoError(t, err)

			res, err := prog.SyntaxFlowWithError(`println(* as $arg)`)
			require.NoError(t, err)
			require.NotEmpty(t, res.GetValues("arg"),
				"statements after the starred unpack must still compile")
		})
	}
}

// Starred unpack boundary shapes: a star that consumes nothing, the `a, *b`
// form with no rest elements, and an empty sequence whose star sits past the
// end. Each one reaches restStart == len(staticValues) and must stay panic free.
func TestPython_StarUnpackBounds(t *testing.T) {
	cases := map[string]string{
		"empty star": `
for a, *b in [(1,)]:
    pass
println(a)
println(b)
`,
		"empty star no prefix": `
for *b, a in [(1,)]:
    pass
println(a)
println(b)
`,
		"star takes the rest": `
for a, *b in [(1, 2, 3)]:
    pass
println(a)
println(b)
`,
		"star on empty tuple": `
for a, *b in [()]:
    pass
println(a)
println(b)
`,
		"long target on empty tuple": `
for a, b, *c in [()]:
    pass
println(c)
`,
		"two names one element": `
for a, b, *c in [(1,)]:
    pass
println(c)
`,
		"empty sequence": `
for a, *b in []:
    pass
println(a)
println(b)
`,
		"empty sequence longer target": `
for a, b, *c in []:
    pass
println(c)
`,
		"comprehension empty star": `
values = [x for a, *b in [(1,)]]
println(values)
`,
	}

	for name, code := range cases {
		t.Run(name, func(t *testing.T) {
			prog, err := ssaapi.Parse(code,
				ssaapi.WithLanguage(ssaconfig.PYTHON),
				ssaapi.WithMemory(),
			)
			require.NoError(t, err)

			res, err := prog.SyntaxFlowWithError(`println(* as $arg)`)
			require.NoError(t, err)
			require.NotEmpty(t, res.GetValues("arg"),
				"statements after the starred unpack must still compile")
		})
	}
}
