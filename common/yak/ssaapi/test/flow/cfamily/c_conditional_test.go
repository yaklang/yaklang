package cfamily_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestCConditionalCompilation(t *testing.T) {
	const src = `int origin(void) {return 9;}
void observe(int v){}
void entry(void){
 int n=origin();
#if SELECT
 observe(n);
#else
 observe(1);
#endif
}
`
	for _, tc := range []struct {
		name, prefix, condition string
		live                    bool
	}{
		{"language", "", "defined(__cplusplus)", false},
		{"inverse", "", "!defined(__cplusplus)", true},
		{"macro", "#define FEATURE 2\n", "FEATURE == 2", true},
		{"disabled", "#define FEATURE 2\n#undef FEATURE\n", "defined(FEATURE)", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := tc.prefix + strings.Replace(src, "SELECT", tc.condition, 1)
			t.Run("standalone", func(t *testing.T) {
				flow.CheckCompilation(t, ssaconfig.C, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
					return ssaapi.Parse(code, opts...)
				}, tc.live, flow.Backward, flow.Forward)
			})
			t.Run("translation_unit", func(t *testing.T) {
				flow.CheckQueries(t, ssaconfig.C, "entry.c", code, tc.live, flow.Backward, flow.Forward)
			})
		})
	}
}
