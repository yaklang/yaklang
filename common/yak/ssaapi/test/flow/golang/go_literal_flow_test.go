package golang_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestGoNumericLiterals(t *testing.T) {
	for _, tc := range []struct {
		literal string
		want    bool
	}{
		{"1_024", true}, {"0b_100_0000_0000", true}, {"0x_4_00", true}, {"0o_20_00", true}, {"0_20_00", true},
		{"1_023", false}, {"0B_100_0000", false}, {"0x_3_ff", false}, {"0o_21_00", false}, {"0_21_00", false},
	} {
		t.Run(tc.literal, func(t *testing.T) {
			code := `package example
func origin() int{return 42}
func observe(int){}
func run(){
    seed:=origin()
    v:=0
    if LITERAL==1024 {v=seed}
    observe(v)
}
`
			flow.CheckQueries(t, ssaconfig.GO, "sample.go", strings.Replace(code, "LITERAL", tc.literal, 1), tc.want, flow.Backward, flow.Forward)
		})
	}
}
