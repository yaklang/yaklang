package csharp_test

import (
	"fmt"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
	"testing"
)

func TestCSharpValueFlow(t *testing.T) {
	for _, tc := range []struct{ name, decl, run string }{
		{"value copy", "struct Box{public int X,Y;public Box(int x,int y){X=x;Y=y;}}", "var p=new Box(a,b);Box q=p;q.X=b;observe(p.X);"},
		{"class alias", "class Box{public int X,Y;public Box(int x,int y){X=x;Y=y;}}", "var p=new Box(b,a);var q=p;q.X=a;observe(p.X);"},
		{"record init", "record Box(int X,int Y);", "var p=new Box(Y:b,X:a);observe(p.X);"},
		{"record struct", "record struct Box(int X,int Y);", "var p=new Box(a,b);var q=p;q.X=b;observe(p.X);"},
		{"ref struct", "struct Box{public int X,Y;public Box(int x,int y){X=x;Y=y;}}", "var p=new Box(b,a);ref Box q=ref p;q.X=a;observe(p.X);"},
		{"second instance", "record Box(int X,int Y);", "var p=new Box(a,b);var q=new Box(b,a);observe(p.X);"},
		{"null coalescing", "", "int? x=null;observe(x??a);"},
		{"non null coalescing", "", "int? x=a;observe(x??b);"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				args := "int a=origin(), b=4;"
				if !want {
					args = "int a=4, b=origin();"
				}
				code := tc.decl + ` class Demo{ static int origin(){return 9;} static void observe(int x){} static void Main(){` + args + tc.run + "}}"
				flow.CheckQueries(t, ssaconfig.CSHARP, "Demo.cs", code, want, flow.Backward, flow.Forward)
			})
		}
	}
}
