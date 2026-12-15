package scripting_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestTypeScriptLazyLexicalBlock(t *testing.T) {
	for _, file := range []string{"main.js", "main.ts"} {
		for _, spec := range []struct {
			name, body string
			want       bool
		}{
			{"use after declaration", "{observe(x)}", true},
			{"outer assignment", "{x=8;observe(x)}", false},
			{"shadowing", "{let x=4;observe(x)}", false},
			{"end of scope", "{let x=4;use(x)}observe(x)", true},
			{"nested call", "{{observe(use(x))}}", true},
			{"arrow", "const id=v=>v;{let n=id(x);observe(n)}", true},
			{"capture", "{const pick=()=>x;{let x=4;observe(pick())}}", true},
			{"inner capture", "{let x=4;const pick=()=>x;{observe(pick())}}", false},
			{"deep", strings.Repeat("{x=x+1;", 64) + "observe(x)" + strings.Repeat("}", 64), true},
		} {
			t.Run(fmt.Sprintf("%s/%s", file, spec.name), func(t *testing.T) {
				src := "function origin(){return 9} function observe(v){void v} function use(v){return v} let x=origin();" + spec.body
				flow.CheckQueries(t, ssaconfig.TS, file, src, spec.want, flow.Backward, flow.Forward)
			})
		}
	}
}
