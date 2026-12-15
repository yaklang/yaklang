package syntaxflow

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestMemberKeyDistinguishesDynamicReads(t *testing.T) {
	const code = `
function lookup(rows, key) {
    const item = rows[key];
    const saved = { selected: item };
    return item;
}
function property(rows) { return rows.title; }
function fixed(rows) { return rows[0]; }`
	check := func(p *ssaapi.Program) error {
		r, err := p.SyntaxFlowWithError(`
*.*?{opcode: param_member} as $reads
$reads?{<getMemberKey>?{!opcode: const}}<getMemberKey> as $dynamic
$reads<getMemberKey>?{opcode: const} as $fixed`)
		require.NoError(t, err)
		require.False(t, r.IsIncomplete())
		require.Len(t, r.GetValues("dynamic"), 1)
		require.Equal(t, "Parameter-key", r.GetValues("dynamic")[0].String())
		var keys []string
		for _, k := range r.GetValues("fixed") {
			keys = append(keys, k.String())
		}
		require.ElementsMatch(t, []string{`"title"`, "0"}, keys)
		return nil
	}
	opt := ssaapi.WithLanguage(ssaconfig.TS)
	p, err := ssaapi.Parse(code, opt, ssaapi.WithMemory())
	require.NoError(t, err)
	defer p.Close()
	require.NoError(t, check(p))
	ssatest.Check(t, code, check, opt)
}

func TestParameterMember(t *testing.T) {
	// from free-value(println) to Parameter(a)
	code := `
	println = () => {}
	f = (a)  => {
		target = a.c
		print(target)
	}
	`
	ssatest.CheckSyntaxFlowContain(t, code,
		`print(* #-> * as $target)`,
		map[string][]string{
			"target": {
				"Parameter-a",
			},
		},
	)
}

func Test_ExternFunction(t *testing.T) {
	code := `
	a = 1
	print(a)
	`
	ssatest.CheckSyntaxFlow(t, code,
		`print(* as $target)`,
		map[string][]string{
			"target": {"1"},
		},
		ssaapi.WithExternValue(map[string]any{
			"print": func(a any) {},
		}),
	)
}
