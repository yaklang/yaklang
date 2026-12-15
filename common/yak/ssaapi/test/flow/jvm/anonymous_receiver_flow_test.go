package jvm_test

import (
	"fmt"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
	"testing"
)

func TestJavaAnonymousReceiver(t *testing.T) {
	const makeReader = `static Reader make(final int x,int y){
 return new Reader(){public int read(){return x;}};
 }`
	const forward = `static int use(Reader x,Reader y){return x.read();}`
	const pair = "Reader u=make(b,a);Reader t=make(a,b);"
	const anon = `new Reader(){public int read(){return a;}}`
	for _, tc := range []struct{ name, decl, body, value string }{
		{"direct", "", "Reader t=" + anon + ";", "t.read()"},
		{"alias", "", "Reader t=" + anon + ";Reader s=t;", "s.read()"},
		{"factory", makeReader, pair + "int unused=u.read();", "t.read()"},
		{"forwarded", makeReader + forward, pair + "int unused=use(u,t);", "use(t,u)"},
		{"identity", makeReader + "static Reader keep(Reader x,Reader y){return x;}", pair, "keep(t,u).read()"},
		{"swapped", makeReader + "static Reader relay(int x,int y){return make(y,x);}", "Reader t=relay(b,a);Reader u=relay(a,b);", "t.read()"},
		{"local", `static Reader make(int x,int y){
 class Local implements Reader {public int read(){return x;}}
 return new Local();
 }`, pair, "t.read()"},
		{"nested", "", "Reader t=new Reader(){public int read(){Reader inner=" + anon + ";return inner.read();}};", "t.read()"},
		{"overload", "", "Reader t=new Reader(){public int read(){return a;}public int read(int id){return b;}};", "t.read()"},
		{"projected getter", forward + `static Reader make(int x,int y){return new Reader(){int v=x;public int read(){return v;}};}`, pair, "use(t,u)"},
		{"prior field", "", "Reader t=new Reader(){int v=a;public int read(){int old=v;v=b;return old;}};", "t.read()"},
		{"replace field", "", "Reader t=new Reader(){int v=b;public int read(){v=b;v=a;return v;}};", "t.read()"},
	} {
		for _, want := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				a, b := "origin()", "7"
				if !want {
					a, b = b, a
				}
				code := fmt.Sprintf(`class Entry{
 static int origin(){return 33;}
 static void observe(int v){}
 %s
 static void run(){
 final int a=%s;final int b=%s;
 %s
 observe(%s);
 }
 }`, tc.decl, a, b, tc.body, tc.value)
				flow.CheckFiles(t, ssaconfig.JAVA, map[string]string{"Entry.java": code, "Reader.java": "interface Reader{int read();}"}, want, flow.Backward, flow.Forward)
			})
		}
	}
}
