package ssaapi_test

import (
	"fmt"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"testing"
)

func TestJavaAnnotatedConstructionFlow(t *testing.T) {
	const annotations = `import java.lang.annotation.*;
 @Target(ElementType.TYPE_USE) @interface Mark {int value() default 0;}
 `
	for _, tc := range []struct{ name, body string }{
		{"plain", `Point p = new Point(%s, %s); observe(p.x);`},
		{"constructor", `Point p = new @Mark Point(%s, %s); observe(p.x);`},
		{"parameters", `@Mark(2) Point p = new @Mark(value=7) Point(%s, %s); observe(p.x);`},
		{"initializer", `int[] p = new @Mark int @Mark(2) [] {%s, %s}; observe(p[0]);`},
		{"array", `int[] p = new @Mark int @Mark(2) [2]; p[0]=%s; p[1]=%s; observe(p[0]);`},
		{"text", "int[] p = {%s,%s}; String text = \"\"\"\n  \\\"\"\"\n  \"\"\"; observe(p[0]);"},
	} {
		for _, want := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%v", tc.name, want), func(t *testing.T) {
				left, right := "origin()", "3"
				if !want {
					left, right = right, left
				}
				code := annotations + `class Demo {
 static int origin(){return 7;}
 static void observe(int x){}
 void run() throws @Mark Exception {` + fmt.Sprintf(tc.body, left, right) + `}
 }`
				checkObservedFiles(t, ssaconfig.JAVA, map[string]string{
					"Demo.java":  code,
					"Point.java": `class Point{int x,y;Point(int a,int b){this.x=a;this.y=b;}}`,
				}, want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestJavaLocalTypeBindings(t *testing.T) {
	for _, decl := range []string{
		`enum Choice { ONE; static int get(int x,int y){return x;} }`,
		`class Choice { static int get(int x,int y){return x;} }`,
		`interface Choice { static int get(int x,int y){return x;} }`,
	} {
		for _, want := range []bool{false, true} {
			for _, variant := range []string{"single", "sibling", "after", "outer"} {
				t.Run(fmt.Sprintf("%s/%s/%v", decl[:4], variant, want), func(t *testing.T) {
					a, b := "origin()", "9"
					if want == (variant == "outer") {
						a, b = b, a
					}
					expression := "observe(Choice.get(" + a + "," + b + "));"
					body := decl + expression
					other := `enum Choice{ TWO; static int get(int x,int y){return y;} }`
					switch variant {
					case "sibling":
						body = "{" + other + "} {" + body + "}"
					case "after":
						body = "{" + body + "} {" + other + "}"
					case "outer":
						body = "{" + decl + "}" + expression
					}
					code := `class Demo {
 static int origin(){return 7;}
 static void observe(int x){}
 static void run(){` + body + `}
 }`
					checkObservedFiles(t, ssaconfig.JAVA, map[string]string{
						"Demo.java":   code,
						"Choice.java": `class Choice { static int get(int a, int b){return b;} }`,
					}, want, observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestJavaLocalTypeInstanceFlow(t *testing.T) {
	for _, want := range []bool{false, true} {
		for _, tc := range []struct{ name, decl, call string }{
			{"enum method", `enum Choice{YES;int pick(int x,int y){return x;}}`, `Choice.YES.pick(a,b)`},
			{"instance", `class Choice{int pick(int x,int y){return x;}}`, `new Choice().pick(a,b)`},
			{"class field", `class Choice{int x;Choice(int first,int second){this.x=first;}}`, `new Choice(a,b).x`},
			{"constructor capture", `class Choice{int x; Choice(){x=a;}}`, `new Choice().x`},
			{"method capture", `class Choice{int pick(){return a;}} Choice c=new Choice();`, `c.pick()`},
			{"parameter shadow", `class Choice{int pick(int a){return a;}}`, `new Choice().pick(a)`},
			{"lambda", `java.util.function.IntSupplier choice=()->a;`, `choice.getAsInt()`},
			{"supplier", `java.util.function.Supplier<Integer> choice=()->a;`, `choice.get()`},
			{"lambda alias", `java.util.function.IntSupplier choice=()->a; var alias=choice;`, `alias.getAsInt()`},
			{"block supplier", `java.util.function.IntSupplier choice=()->{return a;};`, `choice.getAsInt()`},
			{"capture returned", `class Choice{int pick(){return a;}} java.util.function.IntSupplier c=()->new Choice().pick();`, `c.getAsInt()`},
			{"capture", `class Choice{int pick(){return a;}}`, `new Choice().pick()`},
		} {
			t.Run(fmt.Sprintf("%s/%v", tc.name, want), func(t *testing.T) {
				a, b := "origin()", "9"
				if !want {
					a, b = b, a
				}
				code := `class Demo {static int origin(){return 8;} static void observe(int x){}
    static void run(){int a=` + a + `; int b=` + b + `; ` + tc.decl + ` observe(` + tc.call + `);} }`
				checkObservedQueries(t, ssaconfig.JAVA, "Demo.java", code, want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestJavaScopedCaptures(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"outer shadow", `int x=origin(); class Local{int read(int x){return x;}} observe(new Local().read(2));`, false},
		{"field shadow", `int x=origin(); class Local{int x=42;int read(){return x;}} observe(new Local().read());`, false},
		{"source shadow", `int x=42; class Local{int read(int x){return x;}} observe(new Local().read(origin()));`, true},
		{"binding before return", `int x=origin(); class Local{int read(){return x;}} Local n=new Local();observe(n.read());`, true},
		{"parameter", `int x=origin();java.util.function.IntUnaryOperator f=i->i;observe(f.applyAsInt(42));`, false},
		{"lambda capture", `int x=origin();java.util.function.IntUnaryOperator f=i->x;observe(f.applyAsInt(42));`, true},
		{"lambda argument", `int x=11;java.util.function.IntUnaryOperator f=i->x;observe(f.applyAsInt(origin()));`, false},
		{"outer local", `{int x=origin(); class Local{int read(){return x;}}observe(new Local().read());}`, true},
		{"sibling local", `{int x=origin();class Local{int read(){return x;}}} {int x=2;class Local{int read(){return x;}} observe(new Local().read());}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := `class Demo {static int origin(){return 8;} static void observe(int x){}
        static void run(){` + tc.body + `}}`
			checkObservedQueries(t, ssaconfig.JAVA, "Demo.java", code, tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}
