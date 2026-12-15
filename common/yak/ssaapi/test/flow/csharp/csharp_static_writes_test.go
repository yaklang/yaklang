package csharp_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestCSharpRecursiveStaticWrites(t *testing.T) {
	for _, tc := range []struct{ name, store, helper string }{
		{"self", "Put(a,b,n);", `static void Put(int a,int b,int n){ if(n>0){ Put(a,b,n-1); }else{ Store.Item=a; } }`},
		{"mutual", "Put(a,b,n);", `static void Put(int a,int b,int n){ Save(b,a,n); }
 static void Save(int x,int y,int n){ if(n>0){ Put(y,x,n-1); }else{ Store.Item=y; } }`},
		{"through constructor", "Send(b,a,n);", `static void Send(int x,int y,int n){ if(n>0){ Send(x,y,n-1); } Store.Item=y; }`},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				a, b := "origin()", "3"
				if !want {
					a, b = b, a
				}
				code := fmt.Sprintf(`public class Store { public static int Item=1; }
public class Write {
 %s
 public Write(int a,int b,int n) { %s }
}
public class App {
 public static int origin(){return 5;}
 public static void observe(int v){}
 public static void Run(int n){ new Write(%s,%s,n); observe(Store.Item); }
}`, tc.helper, tc.store, a, b)
				flow.CheckQueries(t, ssaconfig.CSHARP, "Program.cs", code, want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestCSharpRepeatedCallsToCycle(t *testing.T) {
	for _, want := range []bool{true, false} {
		t.Run(fmt.Sprint(want), func(t *testing.T) {
			var code strings.Builder
			code.WriteString(`public class Store { public static int Item=1,Other=2; }
public class Write {
 public Write(int value){ Call0(value); }
`)
			for i := 0; i < 12; i++ {
				fmt.Fprintf(&code, "static void Call%d(int n){ Call%d(n); Call%d(n); }\n", i, i+1, i+1)
			}
			target := "Item"
			if !want {
				target = "Other"
			}
			fmt.Fprintf(&code, `static void Call12(int n){ if(n<0){Call12(-n);} Store.%s=n; }
}
public class App {
 public static int origin(){return 5;}
 public static void observe(int v){}
 public static void Main(){ new Write(origin()); observe(Store.Item); }
}`, target)
			flow.CheckQueries(t, ssaconfig.CSHARP, "Program.cs", code.String(), want, flow.Backward, flow.Forward)
		})
	}
}
