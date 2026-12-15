package cfamily_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestCppSelectionInitializerFlow(t *testing.T) {
	for _, tc := range []struct {
		name, statement string
		want            bool
	}{
		{"then", `if (int x=origin(); flag) { observe(x); }`, true},
		{"else", `if (auto x=origin(); flag) {} else { observe(x); }`, true},
		{"switch", `switch (auto x=origin(); flag) {case 1: observe(x); break;}`, true},
		{"assignment", `if (x=origin(); flag) {} observe(x);`, true},
		{"declared-condition", `if (int x=origin()) { observe(x); }`, true},
		{"shadow", `if (int x=origin(); flag) {} observe(x);`, false},
		{"shadow-else", `if (auto x=origin(); flag) {} else { ++x; } observe(x);`, false},
		{"shadow-switch", `switch (int x=origin(); flag) {default: break;} observe(x);`, false},
		{"shadow-condition", `if (int x=origin()) {} observe(x);`, false},
		{"same-scope", `if (int x=origin(); int n=x) { observe(n); }`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckFiles(t, ssaconfig.CPP, map[string]string{
				"lib.hpp": `static_assert(true);
inline __attribute__((always_inline)) int origin(...) { return 42; }
void observe(int value){}`,
				"demo.cpp": `#include "lib.hpp"
void demo(int flag) {int x=4; ` + tc.statement + ` }`,
			}, tc.want, flow.Backward, flow.Forward)
		})
	}
}

func TestCppImportedValues(t *testing.T) {
	for _, decl := range []string{"using lib::origin, lib::observe;", "using lib::origin; using lib::observe;"} {
		for _, expr := range []string{"v", "6"} {
			flow.CheckFiles(t, ssaconfig.CPP, map[string]string{
				"lib.hpp": `namespace lib {
int origin(){return 3;}
void observe(int value){}
}`,
				"app.cpp": `#include "lib.hpp"
` + decl + `
void sample(){ int v=origin(); observe(` + expr + `); }`,
			}, expr == "v", flow.Backward, flow.Forward)
		}
	}
}
