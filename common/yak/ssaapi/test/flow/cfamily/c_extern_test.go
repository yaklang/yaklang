package cfamily_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestCExternalObjectRead(t *testing.T) {
	// Without a definition the first read has no reaching store. Keep the
	// argument position and the indirect call, then lower subsequent code.
	const prelude = `typedef void Handler(int);
 int origin(void) { return 42; }
 void observe(int v) {}
 int choose(int a, int b) {return PICK;}
 `
	for _, tc := range []struct{ name, decl, body string }{
		{"array", "extern Handler *table[];", "table[i](n);"},
		{"pointer", "extern Handler *callback;", "callback(n);"},
		{"block", "", "extern Handler *actions[4]; actions[i](n);"},
		{"struct", "struct Box { Handler *apply; }; extern struct Box box;", "box.apply(n);"},
	} {
		for _, pick := range []string{"a", "b"} {
			t.Run(tc.name+"/"+pick, func(t *testing.T) {
				code := strings.Replace(prelude, "PICK", pick, 1) + tc.decl + `
            extern int external;
            void run(int i){int n=origin();` + tc.body + ` observe(choose(external,n));}`
				flow.CheckQueries(t, ssaconfig.C, "input.c", code, pick == "b", flow.Backward, flow.Forward)
			})
		}
	}
}

func TestCExternalStores(t *testing.T) {
	const src = `int origin(void){return 7;}
 void observe(int n){}
 extern int value;
 void __attribute__((noinline)) entry(void){
    int n=origin();
    value=n;
    STORE
    observe(value);
 }`
	for _, tc := range []struct {
		name, store string
		want        bool
	}{
		{"write", "", true},
		{"replace", "value=2;", false},
		{"shadow", "{int value=2;}", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.C, "entry.c", strings.Replace(src, "STORE", tc.store, 1), tc.want, flow.Backward, flow.Forward)
		})
	}
}
