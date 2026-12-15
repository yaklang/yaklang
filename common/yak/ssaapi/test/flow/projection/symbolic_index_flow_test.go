package projection_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestSymbolicIndexReads(t *testing.T) {
	for _, tc := range []struct {
		lang ssaconfig.Language
		code string
	}{
		{ssaconfig.GO, `package items
func origin() int{return 6}
func observe(x int){}
func f(i uint){a:=[]int{4,5,6,7};a[SLOT]=origin();observe(a[KEY])}`},
		{ssaconfig.C, `int origin(void){return 7;}
void observe(int x){(void)x;}
void f(unsigned i){int a[4]={4,5,6,7};a[SLOT]=origin();observe(a[KEY]);}`},
		{ssaconfig.TS, `function origin(){return 6}
function observe(v:number){}
function f(i:number){const a=[4,5,6,7];a[SLOT]=origin();observe(a[KEY]);}`},
		{ssaconfig.CSHARP, `class P{static int origin(){return 9;}
static void observe(int v){}
static void f(uint i){int[] a={4,5,6,7};a[SLOT]=origin();observe(a[KEY]);}}`},
	} {
		for _, q := range []struct {
			key, slot string
			want      bool
		}{
			{"i%2", "1", true}, {"i%2", "3", false}, {"i&1", "0", true}, {"i&1", "2", false},
			{"(i&1)+1", "2", true}, {"(i&1)+1", "0", false},
		} {
			t.Run(tc.lang.String()+"/"+q.key+"/"+q.slot, func(t *testing.T) {
				code := strings.NewReplacer("KEY", q.key, "SLOT", q.slot).Replace(tc.code)
				flow.CheckQueries(t, tc.lang, "sample"+tc.lang.GetFileExt(), code, q.want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestSymbolicReadHistory(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"a[1]=origin();observe(a[i]);a[1]=9", true},
		{"a[1]=origin();a[1]=9;observe(a[i])", false},
		{"observe(a[i]);a[1]=origin()", false},
		{"a[2]=a[i];a[1]=origin();observe(a[i])", true},
		{"a[1]=origin();observe(b[i])", false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			code := `package items
func origin() int{return 7}
func observe(x int){}
func f(i int){a:=[]int{3,4,5};b:=[]int{6,7,8};_=b;` + tc.body + "}"
			flow.CheckQueries(t, ssaconfig.GO, "history.go", code, tc.want, flow.Backward, flow.Forward)
		})
	}
}
