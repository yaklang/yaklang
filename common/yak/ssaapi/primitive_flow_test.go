package ssaapi_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestIndexedArithmeticUpdate(t *testing.T) {
	for _, update := range []string{"a[0]++", "--a[0]", "a[i++]++", "++a[i++]"} {
		for _, want := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", update, want), func(t *testing.T) {
				pick := 0
				if !want {
					pick = 1
				}
				src := fmt.Sprintf(`observe(){ :; }
a=("$(origin)" 0)
i=0
((%s))
observe "${a[%d]}"
`, update, pick)
				flow.CheckQueries(t, ssaconfig.BASH, "test.sh", src, want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestScalarLiteralFlow(t *testing.T) {
	for _, tc := range []struct {
		file     string
		lang     ssaconfig.Language
		code     string
		literals []string
	}{
		{"main.go", ssaconfig.GO, `package main
func origin() int {return 1}
func observe(x int){}
func main(){ other:=2; n:=origin(); value:=n+int(LITERAL); _,_=other,value; observe(PICK) }`, []string{`'字'`, `'\u5b57'`, `'\U00005b57'`, `'\''`}},
		{"demo.php", ssaconfig.PHP, `<?php function origin(){return 1;} function observe($v){}
$other=2; $n=origin(); $value=$n+LITERAL; observe($PICK);`, []string{"9223372036854775808", "0x8000000000000000", "0o1000000000000000000000"}},
	} {
		for _, literal := range tc.literals {
			for _, want := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/%t", tc.file, literal, want), func(t *testing.T) {
					pick := "value"
					if !want {
						pick = "other"
					}
					src := strings.NewReplacer("LITERAL", literal, "PICK", pick).Replace(tc.code)
					flow.CheckQueries(t, tc.lang, tc.file, src, want, flow.Backward, flow.Forward)
				})
			}
		}
	}
}

func TestCShortCircuitResults(t *testing.T) {
	for _, op := range []string{"&&", "||"} {
		for _, size := range []int{2, 8, 550} {
			for _, want := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%d/%t", op, size, want), func(t *testing.T) {
					lhs, rhs := "origin()", "n"
					if !want {
						lhs, rhs = rhs, lhs
					}
					src := fmt.Sprintf(`int origin(void){return 5;}
void observe(int n){}
void run(int n){int a=%s%s; int b=%s%s n; observe(a);}`, lhs, strings.Repeat(" "+op+" n", size), rhs, op)
					flow.CheckQueries(t, ssaconfig.C, "flow.c", src, want, flow.Backward, flow.Forward)
				})
			}
		}
	}
}
