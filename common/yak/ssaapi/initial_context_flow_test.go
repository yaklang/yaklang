package ssaapi_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils/omap"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestInitialContextFlow(t *testing.T) {
	for _, tc := range []struct {
		lang ssaconfig.Language
		code string
	}{
		{ssaconfig.GO, `package main
func origin()int{return 11}
func observe(n int){}
func other(){ observe(3) }
func main(){ observe(origin()+1) }`},
		{ssaconfig.C, `int origin(void){return 11;}
void observe(int n){(void)n;}
void other(void){observe(3);}
int main(void){int x=origin();observe(x+2);return 0;}`},
		{ssaconfig.CPP, `int origin(){return 11;}
void observe(int n){(void)n;}
void other(){observe(3);}
int main(){int n=origin();observe(n+1);return 0;}`},
	} {
		t.Run(tc.lang.String(), func(t *testing.T) {
			flow.WithProgram(t, tc.lang, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
				return ssaapi.Parse(tc.code, opts...)
			}, func(t *testing.T, p *ssaapi.Program) {
				observed, err := p.SyntaxFlowWithError(`origin() as $s
observe(* as $v) as $c`)
				require.NoError(t, err)
				require.Len(t, observed.GetValues("s"), 1)
				require.Len(t, observed.GetValues("c"), 2)
				source := observed.GetValues("s")[0]
				owners := map[string]bool{}
				for _, call := range observed.GetValues("c") {
					require.NotNil(t, call.GetFunction())
					name := call.GetFunction().GetName()
					owners[name] = true
					args := call.GetCallArgs()
					require.Len(t, args, 1)
					vars := omap.NewEmptyOrderedMap[string, sfvm.Values]()
					vars.Set("from", sfvm.ValuesOf(source))
					vars.Set("target", sfvm.ValuesOf(call))
					vars.Set("arg", sfvm.ValuesOf(args[0]))
					// Bindings are supplied only through the query API. Each child
					// must see them, and returning from one must leave the next intact.
					for _, q := range []string{
						`$arg #{until: "* & $from"}-> as $back
$from -{until: "* & $target"}-> as $forward`,
						`$from -{until: "* & $target"}-> as $forward
$arg #{until: "* & $from"}-> as $back`,
					} {
						res, err := p.SyntaxFlowWithError(q+`
$from as $again`, ssaapi.QueryWithInitVar(vars))
						require.NoError(t, err)
						require.Empty(t, res.GetErrors())
						require.False(t, res.IsIncomplete())
						require.Len(t, res.GetValues("again"), 1)
						require.Equal(t, source.GetId(), res.GetValues("again")[0].GetId())
						for key, target := range map[string]int64{"back": source.GetId(), "forward": call.GetId()} {
							matches := res.GetValues(key)
							if name == "main" {
								require.Len(t, matches, 1, "%s %s", key, q)
								require.Equal(t, target, matches[0].GetId())
							} else {
								require.Empty(t, matches, "%s %s", key, q)
							}
						}
						require.Equal(t, 3, vars.Len())
					}
				}
				require.Equal(t, map[string]bool{"main": true, "other": true}, owners)
			})
		})
	}
}
