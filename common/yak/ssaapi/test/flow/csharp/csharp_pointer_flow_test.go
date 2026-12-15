package csharp_test

import (
	"fmt"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
	"strings"
	"testing"
)

func TestCSharpFunctionPointerFlow(t *testing.T) {
	for _, declaration := range []string{`delegate*<int,int,int> select=&Choose;`, `delegate* managed<int,int,int> select=&Choose;`, `delegate*<int,int,int> p=&Choose; var select=p;`} {
		for _, want := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%v", declaration, want), func(t *testing.T) {
				a, b := "origin()", "9"
				if !want {
					a, b = b, a
				}
				code := `unsafe class Demo{
                static int origin(){return 7;}
                static void observe(int x){}
                static int Choose(int x,int y){return x;}
                static void Run(){` + declaration + ` observe(select(` + a + `,` + b + `));}
            }`
				flow.CheckQueries(t, ssaconfig.CSHARP, "Demo.cs", code, want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestCSharpFunctionPointerParameterFlow(t *testing.T) {
	for _, tc := range []struct{ name, helper, body string }{
		{"address", `public static int Read(delegate*<int,int,int> f,int a,int b){return f(a,b);}`, `observe(Bridge.Read(&Choose, LEFT, RIGHT));`},
		{"argument", `public static int Read(delegate* managed<int,int,int> f,int a,int b)=>f(a,b);`, `delegate*<int,int,int> p=&Choose; observe(Bridge.Read(p, LEFT, RIGHT));`},
		{"returned", `public static delegate*<int,int,int> Keep(delegate*<int,int,int> f){return f;}`, `var p=Bridge.Keep(&Choose); observe(p(LEFT, RIGHT));`},
		{"selected", `public static delegate*<int,int,int> First(delegate*<int,int,int> f,delegate*<int,int,int> g){return f;}`, `var p=Bridge.First(&Choose,&Other);observe(p(LEFT, RIGHT));`},
		{"array", "", `delegate*<int,int,int>[] p = {&Choose,&Other}; observe(p[0](LEFT, RIGHT));`},
	} {
		for _, want := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%v", tc.name, want), func(t *testing.T) {
				a, b := "origin()", "9"
				if !want {
					a, b = b, a
				}
				body := strings.NewReplacer("LEFT", a, "RIGHT", b).Replace(tc.body)
				code := `unsafe class Demo{
                static int origin(){return 7;}
                static void observe(int x){}
                static int Choose(int x,int y){return x;}
                static int Other(int x,int y){return y;}
                static void Run(){` + body + `}
            }`
				flow.CheckFiles(t, ssaconfig.CSHARP, map[string]string{
					"Demo.cs":   code,
					"Bridge.cs": "unsafe class Bridge {" + tc.helper + "}",
				}, want, flow.Backward, flow.Forward)
			})
		}
	}
}
