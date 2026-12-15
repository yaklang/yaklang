package ssaapi_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

// Swap the inputs so even a negative case retains both query endpoints.
// The helper checks both directions before and after a database reload.
func checkMapInputs(t *testing.T, lang ssaconfig.Language, file, code string, left, right bool) {
	t.Helper()
	for _, tc := range []struct {
		name, x, y string
		want       bool
	}{
		{"first", "origin()", "47", left},
		{"second", "47", "origin()", right},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.NewReplacer("FIRST", tc.x, "SECOND", tc.y).Replace(code)
			flow.CheckQueries(t, lang, file, src, tc.want, flow.Backward, flow.Forward)
		})
	}
}

func TestJavaMapFlow(t *testing.T) {
	const prefix = `import java.util.*;
class Demo {
    static int origin(){return 6;}
    static void observe(Object v){}
    static Object first(Map<Object,Object> p){return p.get("a");}
    static Object relay(Map<Object,Object> p){return first(p);}
    static Object change(Map<Object,Object> p,int n){return p.put("a",n);}
    static void drop(Map<Object,Object> p){p.remove("a");}
    static void insert(Map<Object,Object> p,int n){p.put("b",n);}
    static Object read(Map<Object,Object> p,int n){return p.getOrDefault("a",n);}
    static void run(String k,boolean flag) {
        int x=FIRST, y=SECOND;
        Map<Object,Object> m=new HashMap<>();
`
	for _, tc := range []struct {
		name, body  string
		left, right bool
	}{
		{"boxed types", `m.put(1,x);m.put(1L,y);observe(m.get(1));`, true, false},
		{"member spelling", `m.put("get",x);m.put("a.b",y);observe(m.get("a.b"));`, false, true},
		{"alias", `Map<Object,Object> a=m;m.put("a",x);a.put("a",y);observe(m.get("a"));`, false, true},
		{"null mapping", `m.put("a",null);m.put("b",x);observe(m.getOrDefault("a",y));`, false, false},
		{"live slots", `m.put("a",x);m.put("b",y);drop(m);observe(m.get(k));`, false, true},
		{"possible overwrite", `m.put("a",x);m.put(k,y);observe(m.get("a"));`, true, true},
		{"member positions", `m.put("a",x);m.put("b",y);observe(relay(m));`, true, false},
		{"overwrite returns old", `m.put("a",x);observe(change(m,y));`, true, false},
		{"read after overwrite", `m.put("a",x);change(m,y);observe(first(m));`, false, true},
		{"conditional helper", `m.put("a",x);if(flag){change(m,y);}observe(m.get("a"));`, true, true},
		{"helper default", `m.put("a",x);observe(read(m,y));`, true, false},
		{"new slot", `m.put("a",x);insert(m,y);observe(m.get("b"));`, false, true},
		{"independent instances", `Map<Object,Object> a=new LinkedHashMap<>();m.put("a",x);a.put("a",y);change(a,y);observe(m.get("a"));`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkMapInputs(t, ssaconfig.JAVA, "Demo.java", prefix+tc.body+"}}", tc.left, tc.right)
		})
	}
	t.Run("source class shadows import", func(t *testing.T) {
		checkMapInputs(t, ssaconfig.JAVA, "Demo.java", `import java.util.*;
class Demo {
    static class HashMap {
        void put(String k,int n){}
        int get(String k){return FIRST;}
    }
    static int origin(){return 6;}
    static void observe(Object v){}
    static void run(){HashMap m=new HashMap();m.put("a",SECOND);observe(m.get("a"));}
}`, true, false)
	})
}

func TestKotlinMapFlow(t *testing.T) {
	const prefix = `fun origin():Int=6
fun observe(v:Any?){}
fun run(k:String,f:Boolean){val x=FIRST;val y=SECOND;`
	for _, tc := range []struct {
		name, body  string
		left, right bool
	}{
		{"factory", `val m=mapOf("a" to x,Pair("b",y));observe(m["a"])`, true, false},
		{"overwrite", `val m=mutableMapOf("a" to x);val r=m;r["a"]=y;observe(m.get("a"))`, false, true},
		{"old value", `val m=hashMapOf("a" to x);observe(m.put("a",y))`, true, false},
		{"nullable", `val m=mapOf("a" to null,"b" to x);observe(m["a"] ?: y)`, false, true},
		{"unknown key", `val m=mapOf("a" to x);observe(m[k] ?: y)`, true, true},
		{"conditional removal", `val m=mutableMapOf("a" to x);if(f){m.remove("a")};observe(m.getOrDefault("a",y))`, true, true},
		{"clear", `val m=mutableMapOf("a" to x);m.clear();m["b"]=y;observe(m[k])`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkMapInputs(t, ssaconfig.KOTLIN, "Main.kt", prefix+tc.body+"}", tc.left, tc.right)
		})
	}
}

func TestScalaMapFlow(t *testing.T) {
	const prefix = `import scala.collection.mutable.{Map => Table}
object Demo {
    def origin():Int=6
    def observe(v:Any):Unit=()
    def run(k:String,f:Boolean):Unit={val x=FIRST;val y=SECOND;`
	for _, tc := range []struct {
		name, body  string
		left, right bool
	}{
		{"tuple", `val m=Map("a" -> x, ("b",y));observe(m("b"))`, false, true},
		{"last write", `val m=Map("a" -> x,"a" -> y);observe(m(k))`, false, true},
		{"renamed import", `val m=Table("a" -> x);m("a")=y;observe(m.apply("a"))`, false, true},
		{"prior entry", `val m=Table("a" -> x);observe(m.put("a",y).get)`, true, false},
		{"missing", `val m=Map("a" -> x);observe(m.get("b").getOrElse(y))`, false, true},
		{"dynamic update", `val m=Table("a" -> x);m(k)=y;observe(m("a"))`, true, true},
		{"conditional clear", `val m=Table("a" -> x);if(f){m.clear()};observe(m.getOrElse("a",y))`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkMapInputs(t, ssaconfig.SCALA, "Main.scala", prefix+tc.body+"}}", tc.left, tc.right)
		})
	}
}
