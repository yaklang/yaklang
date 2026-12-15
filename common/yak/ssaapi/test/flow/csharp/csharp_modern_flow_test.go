package csharp_test

import (
	"fmt"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestCSharpLocalStorageAndPatterns(t *testing.T) {
	const pair = "class Pair { public int X,Y; }"
	const entry = "struct Entry { public int X,Y; }"
	for _, tc := range []struct{ name, decl, body string }{
		{"alias", "", "int x=b;ref int r=ref x;r=a;observe(x);"},
		{"scoped", "", "int x=b;scoped ref int r=ref x;x=a;observe(r);"},
		{"readonly", "", "int x=b;ref readonly int r=ref x;x=a;observe(r);"},
		{"alias chain", "", "int x=b;ref int r=ref x;ref int q=ref r;q=a;observe(x);"},
		{"rebind", "", "int x=a,y=b;ref int r=ref x;ref int old=ref r;r=ref y;r=b;observe(old);"},
		{"copy", "", "int x=a;ref int r=ref x;int copy=r;r=b;observe(copy);"},
		{"block", "", "int x=b;{ref int r=ref x;r=a;}observe(x);"},
		{"subscript once", "", "int[] xs={b,b};int i=0;ref int r=ref xs[i++];r=a;observe(xs[0]);"},
		{"prior array", "", "int[] xs={b,b};int[] prior=xs;ref int r=ref xs[0];xs=new int[]{b};r=a;observe(prior[0]);"},
		{"sibling slot", "", "int[] xs={a,b};ref int r=ref xs[1];r=b;observe(xs[0]);"},
		{"field", entry, "var p=new Entry{X=b,Y=b};ref int r=ref p.X;r=a;observe(p.X);"},
		{"field read", entry, "var p=new Entry{X=b,Y=b};ref int r=ref p.X;p.X=a;observe(r);"},
		{"explicit lambda", "", "System.Func<int,int,int> f=static int (int x,int y)=>x;observe(f(a,b));"},
		{"delegate", "", "System.Func<int,int,int> f=static delegate(int x,int y){return y;};observe(f(b,a));"},
		{"argument attribute", "class MarkAttribute:System.Attribute{}", "System.Func<int,int,int> f=([Mark] int x,int y)=>x;observe(f(a,b));"},
		{"nested tuple", "", "foreach((int k,(int m,int n)) in new[]{(b,(a,b)),(7,(a,b))}){observe(m);}"},
		{"typed tuple", "", "foreach((int k,int v) in new[]{(b,a),(b,a)}){observe(v);}"},
		{"tuple discard", "", "var xs=new[]{(a,b),(a,7)};foreach(var (k,_) in xs){observe(k);}"},
		{"record with", "record Item(int X,int Y);", "var p=new Item(a,b);var q=p with {Y=7};observe(q.X);"},
		{"anonymous with", "", "var p=new {X=b,Y=b};var q=p with {X=a} with {Y=b};observe(q.X);"},
		{"struct with", entry, "var p=new Entry{X=a,Y=b};var q=p with {X=b};observe(p.X);"},
		{"guard", "", "object v=a;if(v is not int n)return;observe(n);"},
		{"inverted guard", "", "object v=a;if(!(v is int n))return;observe(n);"},
		{"guard or", "", "object v=a;if(v is not int n || n<0)return;observe(n);"},
		{"guard write", "", "object v=b;if(v is not int n)return;n=a;observe(n);"},
		{"else edge", "", "object v=a;if(v is not (int n)){}else observe(n);"},
		{"ternary", "", "object v=a;observe(v is not int n ? 0:n);"},
		{"short circuit", "", "object v=a;observe(v is int n && n>0 ? n:0);"},
		{"class guard", pair, "object v=new Pair{X=a,Y=b};if(v is not Pair p)return;observe(p.X);"},
		{"member pattern", pair, "object v=new Pair{X=a,Y=b};if(v is not Pair{X:var n})return;observe(n);"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkCSharpAlternatives(t, tc.decl, tc.body, "", "")
		})
	}
}

func TestCSharpExtensionMembers(t *testing.T) {
	const declaration = "public class Item{public int Left,Right;}"
	const init = "var item=new Item{Left=a,Right=b};"
	for _, tc := range []struct{ name, member, body string }{
		{"method", "int Pick()=>self.Left;", "observe(item.Pick());"},
		{"argument", "int Pick(int x)=>x;", "observe(item.Pick(a));"},
		{"property", "int Value=>self.Left;", "observe(item.Value);"},
		{"getter", "int Value{get{return self.Left;}}", "observe(item.Value);"},
		{"setter", "int Value{set{self.Left=value;}}", "item.Left=b;item.Value=a;observe(item.Left);"},
		{"bound", "int Pick()=>self.Left;", "System.Func<int> f=item.Pick;observe(f());"},
		{"static", "static int Choose(int x,int y)=>y;", "observe(Item.Choose(b,a));"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lib := "static class Helpers{extension(Item self){public " + tc.member + "}}"
			checkCSharpAlternatives(t, declaration+lib, init+tc.body, "", "")
		})
	}
	t.Run("declared member takes precedence", func(t *testing.T) {
		decl := `class Item { public int Left,Right;public int Pick()=>Left; }
 static class Helpers{extension(Item self){public int Pick()=>self.Right;}}`
		checkCSharpAlternatives(t, decl, init+"observe(item.Pick());", "", "")
	})
	const libraries = `namespace First {public static class Getters {extension(Item x){public int Pick()=>x.Left;}}}
 namespace Second {public static class Getters {extension(Item x){public int Pick()=>x.Right;}}}`
	for _, use := range []string{"First", "Second"} {
		t.Run("namespace "+use, func(t *testing.T) {
			body := init
			if use == "Second" {
				body = "var item=new Item{Left=b,Right=a};"
			}
			checkCSharpAlternatives(t, declaration, body+"observe(item.Pick());", "using "+use+";", libraries)
		})
	}
}

func checkCSharpAlternatives(t *testing.T, decl, body, imports, helpers string) {
	t.Helper()
	for _, want := range []bool{true, false} {
		t.Run(fmt.Sprint(want), func(t *testing.T) {
			init := "int a=origin();int b=7;"
			if !want {
				init = "int a=7;int b=origin();"
			}
			code := imports + decl + `
 class Demo{
 static int origin(){return 11;}
 static void observe(int n){}
 public static void Main(){` + init + body + `}
 }`
			files := map[string]string{"Demo.cs": code}
			if helpers != "" {
				files["Helpers.cs"] = helpers
			}
			flow.CheckFiles(t, ssaconfig.CSHARP, files, want, flow.Backward, flow.Forward)
		})
	}
}
