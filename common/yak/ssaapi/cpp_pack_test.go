package ssaapi_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestCppFoldFlow(t *testing.T) {
	const prelude = `int origin(){return 3;}
void observe(int n){}
template<class... T> int sum(int fixed,T... values){return EXPR;}
void entry(){int n=origin();observe(sum(ARGS));}`
	for _, fold := range []string{"(... + values)", "(values + ...)", "(1 + ... + values)", "(values + ... + 1)"} {
		for _, args := range []string{"n,6,7,8", "1,n,7,8", "1,6,n,8", "1,6,7,n"} {
			t.Run(fold+"/"+args, func(t *testing.T) {
				code := strings.NewReplacer("EXPR", fold, "ARGS", args).Replace(prelude)
				checkObservedQueries(t, ssaconfig.CPP, "entry.cpp", code, !strings.HasPrefix(args, "n"), observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestCppUnevaluatedTypeof(t *testing.T) {
	for _, form := range []string{"__typeof__(origin())", "__typeof(sizeof(int))", "__typeof__(int)", "decltype(origin())"} {
		for _, value := range []string{"n", "3"} {
			t.Run(form+"/"+value, func(t *testing.T) {
				// origin() inside the type operand is unevaluated. The two
				// queries must see exactly one runtime source call.
				code := `int origin(){return 3;} void observe(int n){}
                void f(){int n=origin(); ` + form + ` x=` + value + `;observe(x);}`
				checkObservedQueries(t, ssaconfig.CPP, "entry.cpp", code, value == "n", observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}
