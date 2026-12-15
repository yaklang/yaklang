package ssaapi_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestIndexedFactoryFlow(t *testing.T) {
	const kotlin = `fun origin():Int { return 42 }
fun observe(v:Int) {}
fun run(i:Int) {
`
	const scala = `object Demo {
 def origin():Int = { 42 }
 def observe(v:Int):Unit = {}
 def run(i:Int):Unit = {
`
	for _, tc := range []struct {
		name   string
		want   bool
		kt, sc string
	}{
		{"element", true, `observe(arrayOf<Int>(5,origin())[1])`, `observe(Array[Int](5,origin())(1))`},
		{"sibling", false, `observe(listOf(5,origin())[0])`, `observe(Vector(5,origin())(0))`},
		{"alias", true, `val a = intArrayOf(1,2)
val b = a
b[1] += origin()
observe(a[1])`, `val a = Array(1,2)
val b = a
b(1) += origin()
observe(a(1))`},
		{"method", true, `val a = mutableListOf(5,6)
a.set(1,origin())
observe(a.get(1))`, `val a = Array(5,6)
a.update(1,origin())
observe(a.apply(1))`},
		{"overwrite", false, `val a = intArrayOf(5,origin())
val b = a
b[1] = 2
observe(a[i])`, `val a = Array(5,origin())
val b = a
b(1) = 2
observe(a(i))`},
		{"dynamic store", true, `val a = intArrayOf(1,2)
a[i] = origin()
observe(a[0])`, `val a = Array(1,2)
a(i) = origin()
observe(a(0))`},
		{"dynamic then exact", false, `val a = intArrayOf(1,2)
a[i] = origin()
a[0] = 4
observe(a[0])`, `val a = Array(1,2)
a(i) = origin()
a(0) = 4
observe(a(0))`},
		{"dynamic read", true, `val a = intArrayOf(1,2)
a[0] = origin()
observe(a[i])`, `val a = Array(1,2)
a(0) = origin()
observe(a(i))`},
	} {
		t.Run("kotlin/"+tc.name, func(t *testing.T) {
			flow.Check(t, ssaconfig.KOTLIN, "Demo.kt", kotlin+tc.kt+"\n}", tc.want)
		})
		t.Run("scala/"+tc.name, func(t *testing.T) {
			flow.Check(t, ssaconfig.SCALA, "Demo.scala", scala+tc.sc+"\n} }", tc.want)
		})
	}
}

func TestScopedCallableFlow(t *testing.T) {
	const rust = `fn origin() -> i32 { 1 }
fn observe(v: i32) {}
`
	const lua = `local function origin() return 1 end
local function observe(v) end
`
	for _, tc := range []struct {
		name string
		lang ssaconfig.Language
		want bool
		code string
	}{
		{"rust/forward and wildcard", ssaconfig.RUST, true, rust + `fn run() { observe(select(1,origin())); }
fn select(_:i32,b:i32)->i32 { b }`},
		{"rust/sibling modules", ssaconfig.RUST, false, rust + `fn run() { observe(left::choose(5,origin())); }
mod left { pub fn choose(a:i32,b:i32)->i32 { a } }
mod right { pub fn choose(a:i32,b:i32)->i32 { b } }`},
		{"rust/shadowing", ssaconfig.RUST, false, rust + `fn choose(a:i32,b:i32)->i32 { b }
fn first(a:i32,b:i32)->i32 { a }
fn run() { let choose=first; observe(choose(5,origin())); }`},
		{"lua/forward global", ssaconfig.LUA, false, lua + `local function run() observe(choose(5,origin())) end
function choose(a,b) return a end
run()`},
		{"lua/late assignment", ssaconfig.LUA, true, lua + `local function choose(a,b) return a end
local function run() observe(choose(5,origin())) end
choose = function(a,b) return b end
run()`},
		{"lua/shadowed declaration", ssaconfig.LUA, false, lua + `local function choose(a,b) return a end
local function run() observe(choose(5,origin())) end
local function choose(a,b) return b end
run()`},
		{"lua/multiple callees", ssaconfig.LUA, true, lua + `local function first(a,b) return a end
local function second(a,b) return b end
local function run(f) observe(f(5,origin())) end
run(first)
run(second)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.Check(t, tc.lang, "Demo"+tc.lang.GetFileExt(), tc.code, tc.want)
		})
	}
}
