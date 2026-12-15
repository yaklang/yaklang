package ssaapi_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestPythonImportedClassScope(t *testing.T) {
	for _, tc := range []struct{ name, imports, expr string }{
		{"direct", "from geom import Point", "Point(a,b).take()"},
		{"renamed", "from geom import Point as Coord", "Coord(a,b).take()"},
		{"multiple", "from geom import Point as Coord, Optional", "Coord(a,b).take()"},
		{"same local name", "from geom import Point as Optional", "Optional(a,b).take()"},
		{"aliased function", "from geom import choose as swap", "swap(a,b)"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				values := "origin(),4"
				if !want {
					values = "4,origin()"
				}
				flow.CheckFiles(t, ssaconfig.PYTHON, map[string]string{
					"app.py": tc.imports + `
def origin(): return 7
def observe(x): pass
def run():
    a,b=` + values + `
    observe(` + tc.expr + `)
run()
`,
					"geom.py": `class Point:
    def __init__(self,x,y):
        self.x=x
        self.y=y
    def take(self):
        return self.x
class Optional:
    def __init__(self,x,y):
        self.x=x
        self.y=y
    def take(self):
        return self.y
def choose(a,b): return a
def swap(a,b): return b
`,
					"elsewhere.py": `class Coord:
    def __init__(self,x,y):
        self.x=y
    def take(self):
        return self.x
`,
				}, want, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestKotlinInstanceScope(t *testing.T) {
	for _, tc := range []struct{ name, body, decl string }{
		{"alias", "take(P(a,b))", ""},
		{"named", "P(second=b,first=a).pick()", ""},
		{"fully qualified", "geom.Point(a,b).pick()", ""},
		{"default first", "P(a).pick()", ""},
		{"default expression", "P(a).other()", ""},
		{"argument shadows field", "P(b,a).select(a)", ""},
		{"explicit receiver", "P(a,b).shadow(b)", ""},
		{"local shadows field", "P(b,a).local(a)", ""},
		{"initializer", "Holder(a,b).pick()", "class Holder(x:Int,y:Int){val item=x; fun pick()=item}"},
		{"property", "Holder(a,b).item", "class Holder(x:Int,y:Int){val item=x}"},
		{"sibling", "P(a,b).sibling()", ""},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				values := "val a=origin();val b=4"
				if !want {
					values = "val a=4;val b=origin()"
				}
				files := map[string]string{
					"runner.kt": strings.Join([]string{"package user", "import geom.Point as P", "import geom.take", "fun origin()=7", "fun observe(x:Int){}", tc.decl, "fun run(){" + values + "; observe(" + tc.body + ")}"}, "\n"),
					"geo.kt": `package geom
class Point(val first:Int, val second:Int=first){
 fun pick()=first
 fun other()=second
 fun select(first:Int)=first
 fun shadow(first:Int)=this.first
 fun local(input:Int):Int {val first=input; return first}
 fun sibling()=pick()
}
fun take(p:Point)=p.first
`,
					"other.kt": `package other
class Point(val first:Int,val second:Int){fun pick()=second}
fun take(p:Point)=p.second
`,
				}
				flow.CheckFiles(t, ssaconfig.KOTLIN, files, want, flow.Backward, flow.Forward)
			})
		}
	}
}
