package cfamily_test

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

func TestCPPConstrainedFlow(t *testing.T) {
	for _, tt := range []struct{ name, decl, body string }{
		{"concept", "template<class T> concept Scalar = sizeof(T)<=sizeof(long); template<Scalar T> T pick(T x,T y){return x;}", "observe(pick(a,b));"},
		{"leading", "template<class T> requires (sizeof(T)>0) T pick(T x,T y){return x;}", "observe(pick(a,b));"},
		{"trailing", "template<class T> T pick(T x,T y) requires true {return y;}", "observe(pick(b,a));"},
		{"compound", "template<class T> concept Add=requires(T x){{x+x} noexcept;}; template<class T>T pick(T x,T y) requires Add<T>{return x;}", "observe(pick(a,b));"},
		{"nested", "template<class T> requires requires(T v){requires (sizeof(T)>0);v+v;} T pick(T x,T y){return y;}", "observe(pick(b,a));"},
		{"method", "template<class T> struct Pair {T x,y;T pick() requires true {return x;}};", "Pair<int> p{a,b};observe(p.pick());"},
		{"unevaluated", "", "bool ok=requires{a=b;}; observe(a);"},
		{"unevaluated write", "", "bool ok=requires{b=a;}; observe(a);"},
		{"compare", "#include <compare>\n", "observe((a <=> 11)==0);"},
		{"compare reverse", "#include <compare>\n", "observe((11 <=> a)==0);"},
		{"compare callee", "#include <compare>\nbool equal(int x,int y){return (x <=> y)==0;}", "observe(equal(a,11));"},
		{"export", "export module values; export int pick(int x,int y){return x;}", "observe(pick(a,b));"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tt.name, want), func(t *testing.T) {
				a, b := "origin()", "7"
				if !want {
					a, b = b, a
				}
				code := fmt.Sprintf("%s\nint origin(){return 11;}\nvoid observe(int n){}\nvoid run(){int a=%s;int b=%s;%s}", tt.decl, a, b, tt.body)
				flow.CheckQueries(t, ssaconfig.CPP, "unit.cpp", code, want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestCPPOpaqueResults(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"parent", `int f(){co_return 1;}`},
		{"suspend", `int f(){co_await next();}`},
		{"yield", `int f(){co_yield 1;}`},
		{"read", `void f(int x){asm volatile("" : : "r"(x));}`},
		{"write", `void f(int x){asm("" : "+r"(x));}`},
		{"interface", `import values; int f(){return 1;}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := uuid.NewString()
			defer ssadb.DeleteProgram(ssadb.GetDB(), name)
			defer ssaapi.ProgramCache.Remove(name)
			check := func(p *ssaapi.Program) {
				d := p.Program.CompileDiagnostics()
				require.Equal(t, 1, d.UnsupportedFeatures, "%+v", d)
				require.Zero(t, d.InternalErrors+d.ASTErrors)
				result, err := p.SyntaxFlowWithError("absent() as $calls")
				require.NoError(t, err)
				require.Empty(t, result.GetValues("calls"))
				require.True(t, result.IsIncomplete())
			}
			for _, memory := range []bool{true, false} {
				p, err := ssaapi.Parse(tc.src, ssaapi.WithLanguage(ssaconfig.CPP), ssaapi.WithMemory(memory), ssaapi.WithEnableCache(false), ssaapi.WithProgramName(name), ssaapi.WithIgnoreSyntaxError(false))
				require.NoError(t, err)
				check(p)
				p.Close()
				ssaapi.ProgramCache.Remove(name)
			}
			loaded, err := ssaapi.FromDatabase(name)
			require.NoError(t, err)
			defer loaded.Close()
			require.True(t, loaded.IsFromDatabase())
			check(loaded)
		})
	}
}
