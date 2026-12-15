package projection_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

// The value saved before the store and the new value after the store
// must be distinguishable in both directions. The pair is forwarded so
// the selected key has to survive a second return and a captured callee.
func TestReturnedFieldUse(t *testing.T) {
	for _, tc := range []struct {
		lang          ssaconfig.Language
		file, program string
	}{
		{ssaconfig.GO, "demo.go", `package demo
type Pair struct {a,b int}
func origin() int {return 7}
func observe(v int) {}
func pair(v int) Pair {return Pair{a:v,b:9}}
func relay(v int) Pair {return pair(v)}
func run(){p:=relay(origin()); old:=p.a; p.a=10; observe(READ)}`},
		{ssaconfig.TS, "demo.js", `function origin(){return 7}
function observe(v){}
function pair(v){return {a:v,b:9}}
function relay(v){return pair(v)}
function run(){const p=relay(origin());const old=p.a;p.a=10;observe(READ)}`},
		{ssaconfig.RUST, "main.rs", `struct Pair{a:i32,b:i32}
fn origin()->i32{7}
fn observe(v:i32){}
fn pair(v:i32)->Pair{Pair{a:v,b:9}}
fn relay(v:i32)->Pair{pair(v)}
fn main(){let mut p=relay(origin());let old=p.a;p.a=10;observe(READ);}`},
		{ssaconfig.CPP, "demo.cpp", `struct Pair{int a;int b;};
int origin(){return 7;}
void observe(int v){}
Pair pair(int v){return Pair{v,9};}
Pair relay(int v){return pair(v);}
int main(){Pair p=relay(origin());int old=p.a;p.a=10;observe(READ);}`},
	} {
		for _, read := range []string{"old", "p.a", "p.b"} {
			t.Run(tc.file+"/"+read, func(t *testing.T) {
				code := strings.Replace(tc.program, "READ", read, 1)
				flow.CheckQueries(t, tc.lang, tc.file, code, read == "old", flow.Backward, flow.Forward)
			})
		}
	}
}

func TestIndexedFactoryUse(t *testing.T) {
	for _, tc := range []struct {
		lang          ssaconfig.Language
		file, program string
	}{
		{ssaconfig.KOTLIN, "Main.kt", `fun origin(): Int=7
fun observe(v:Int) {}
fun run(i:Int){val a=intArrayOf(origin(),1); val b=a; observe(b[KEY])}`},
		{ssaconfig.SCALA, "Main.scala", `object Main { def origin():Int=7
def observe(v:Int):Unit=()
def run(i:Int):Unit={val a=Array(origin(),1); val b=a; observe(b(KEY))}}`},
	} {
		for _, key := range []string{"0", "1", "i"} {
			t.Run(tc.file+"/"+key, func(t *testing.T) {
				code := strings.Replace(tc.program, "KEY", key, 1)
				flow.CheckQueries(t, tc.lang, tc.file, code, key != "1", flow.Backward, flow.Forward)
			})
		}
	}
}
