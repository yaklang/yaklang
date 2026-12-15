package golang_test

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestGoSliceStorage(t *testing.T) {
	const helpers = `package example
func origin()int{return 7}
func observe(int){}
`
	// The caller precedes declarations in a separate file. Every test
	// has a real source and sink even when the expected path is absent.
	for _, want := range []bool{false, true} {
		x, y := "origin()", "9"
		if !want {
			x, y = y, x
		}
		initial := fmt.Sprintf("s:=[]int{0,0,%s,%s,0};w:=s[1:4];", x, y)
		for _, tc := range []struct{ name, decl, body string }{
			{"offset", "", initial + "observe(w[1])"},
			{"write_through", "", fmt.Sprintf("s:=make([]int,5);w:=s[1:4];w[1]=%s;w[2]=%s;observe(s[2])", x, y)},
			{"bytes", "", fmt.Sprintf("s:=[]byte{2:byte(%s),byte(%s)};w:=s[1:];observe(int(w[1]))", x, y)},
			{"reslice", "", initial + "w=w[:1];w=w[:3:4];observe(w[1:][0])"},
			{"same_slot", "", initial + "if flag{w=s[1:]};observe(w[1])"},
			{"zero_sibling", "", fmt.Sprintf("s:=make([]int,5);w:=s[1:4];if flag{w[1]=%s}else{w[2]=%s};observe(s[2])", x, y)},
			{"alias_overwrite", "", initial + "u:=w;w[1]=u[1]+1;observe(s[2])"},
			{"delayed", "func get(a []int,k int)int{return a[k]}\n", initial + "v:=get(w,1);s[2]=0;observe(v)"},
			{"receiver", "type Row []int\nfunc(a Row)get()int{return a[1]}\n", fmt.Sprintf("s:=Row{0,0,%s,%s};observe(s[1:].get())", x, y)},
			{"returned", "func tail(a []int)[]int{return a[1:]}\n", initial + "observe(tail(w)[0])"},
			{"captured", "", initial + "f:=func(){observe(w[1])};f()"},
			{"overlap", "", initial + "copy(w[1:],w);observe(s[3])"},
			{"sparse", "", fmt.Sprintf("s:=[]int{2:%s,3:%s};t:=make([]int,3);n:=copy(t,s[1:]);observe(t[n-2])", x, y)},
			{"shadow_copy", "func copy(a,b []int)int{return 0}\n", initial + "copy(w,w[1:]);observe(s[2])"},
		} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				files := map[string]string{"a.go": "package example\nfunc run(flag bool){" + tc.body + "}\n", "z.go": helpers + tc.decl}
				flow.CheckFiles(t, ssaconfig.GO, files, want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestGoChannelMessages(t *testing.T) {
	const helpers = `package example
func origin()int{return 7}
func observe(int){}
func put(q chan<- int,n int){q<-n}
func take(q <-chan int)int{return <-q}
func filled(n int)chan int{q:=make(chan int,1);q<-n;return q}
`
	for _, want := range []bool{true, false} {
		a, b := "origin()", "3"
		if !want {
			a, b = b, a
		}
		for _, tc := range []struct{ name, body string }{
			{"fifo", "q<-b;q<-a;_=<-q;observe(<-q)"},
			{"alias", "r:=q;r<-a;q<-b;observe(<-q)"},
			{"close", "q<-b;q<-a;close(q);_=<-q;n,ok:=<-q;_=ok;observe(n)"},
			{"independent", "r:=make(chan int,1);r<-b;q<-a;observe(<-q)"},
			{"shadow", "q<-a;{q:=make(chan int,1);q<-b;_=<-q};observe(<-q)"},
			{"callers", "put(q,b);_=take(q);put(q,a);observe(take(q))"},
			{"factory", "_=q;observe(<-filled(a))"},
			{"select", "q<-a;select{case n:=<-q:observe(n);default:}"},
			{"conditional", "if flag{q<-a}else{q<-0};observe(<-q)"},
			{"closure", "go func(){q<-a}();observe(<-q)"},
		} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				code := fmt.Sprintf("package example\nfunc run(flag bool){q:=make(chan int,2);a,b:=%s,%s;_=b;%s}\n", a, b, tc.body)
				files := map[string]string{"a.go": code, "z.go": helpers}
				flow.CheckFiles(t, ssaconfig.GO, files, want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestGoSliceCopyBudgetVisible(t *testing.T) {
	const code = `package p
func f(){a:=make([]int,1000000);b:=make([]int,1000000);copy(a,b)}
`
	for _, memory := range []bool{true, false} {
		name := ""
		if !memory {
			name = uuid.NewString()
			defer ssadb.DeleteProgram(ssadb.GetDB(), name)
			defer ssaapi.ProgramCache.Remove(name)
		}
		p, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.GO), ssaapi.WithMemory(memory), ssaapi.WithEnableCache(false), ssaapi.WithProgramName(name))
		require.NoError(t, err)
		defer p.Close()
		require.Positive(t, p.Program.CompileDiagnostics().MemberLimits)
		if !memory {
			ssaapi.ProgramCache.Remove(name)
			p, err = ssaapi.FromDatabase(name)
			require.NoError(t, err)
			defer p.Close()
		}
		require.True(t, p.Program.CompileDiagnostics().Incomplete())
	}
}

func TestGoScalarLiteralRecovery(t *testing.T) {
	const decl = "package p\nfunc origin()int{return 1}\nfunc observe(int){}\n"
	for _, tc := range []struct {
		name, code string
		bad        bool
	}{
		{"package_number", "var broken=int{2}", true},
		{"local_string", "func f(){_ = string{'a','b'}}", true},
		{"empty_bool", "var broken=bool{}", true},
		{"named", "type T int;var broken=T{4}", true},
		{"nested", "var broken=[]int{{4}}", true},
		{"bytes", "var valid=[]byte{1:1,3}", false},
		{"struct", "type S struct{x int};var valid=S{4}", false},
		{"array", "var valid=[...]int{1:2}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := decl + tc.code + "\nfunc next(){observe(origin())}\n"
			p, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.GO), ssaapi.WithEnableCache(false), ssaapi.WithMemory(true))
			require.NoError(t, err)
			defer p.Close()
			require.Zero(t, p.Program.CompileDiagnostics().InternalErrors)
			if tc.bad {
				require.Contains(t, p.GetErrors().String(), "invalid composite literal type")
			} else {
				require.NotContains(t, p.GetErrors().String(), "invalid composite literal type")
			}
			flow.CheckFiles(t, ssaconfig.GO, map[string]string{"main.go": code}, true, flow.Backward, flow.Forward)
		})
	}
}
