package ssaapi_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Every pair differs only in which argument the callback returns. A search
// starts inside run, so there is no incoming call frame to resolve f.
var callbackPrograms = []struct {
	name string
	lang ssaconfig.Language
	code string
}{
	{"go", ssaconfig.GO, `package main
func origin() int { return 1 }
func observe(v int) {}
func choose(a,b int) int { return PICK }
func run(f func(int,int) int) { observe(f(5,origin())) }
func main() { run(choose) }`},
	{"java", ssaconfig.JAVA, `class Demo {
 static int origin() { return 1; }
 static void observe(int v) {}
 static int choose(int a,int b) { return PICK; }
 static void run(java.util.function.IntBinaryOperator f) { observe(f.applyAsInt(5,origin())); }
 static void entry() { run(Demo::choose); }
}`},
	{"python", ssaconfig.PYTHON, `def origin(): return 1
def observe(v): pass
def choose(a,b): return PICK
def run(f): observe(f(5,origin()))
run(choose)`},
	{"javascript", ssaconfig.TS, `function origin(){ return 1 }
function observe(v){}
function choose(a,b){ return PICK }
function run(f){ observe(f(5, origin())) }
run(choose);`},
	{"typescript", ssaconfig.TS, `function origin(): number { return 1 }
function observe(v: number){}
function choose(a:number,b:number){ return PICK }
function run(f:(a:number,b:number)=>number){ observe(f(5,origin())) }
run(choose);`},
	{"php", ssaconfig.PHP, `<?php
function origin(){ return 1; }
function observe($v){}
function run($f){ observe($f(5,origin())); }
$choose = function($a,$b){ return $PICK; };
run($choose);`},
	{"c", ssaconfig.C, `int origin(void){ return 1; }
void observe(int v){}
int choose(int a,int b){ return PICK; }
void run(int (*f)(int,int)){ observe(f(5,origin())); }
int main(void){ run(choose); return 0; }`},
	{"cpp", ssaconfig.CPP, `int origin(){ return 1; }
void observe(int v){}
int choose(int a,int b){ return PICK; }
void run(int (*f)(int,int)){ observe(f(5,origin())); }
int main(){ run(choose); }`},
	{"csharp", ssaconfig.CSHARP, `class Demo {
 static int origin(){ return 1; }
 static void observe(int v){}
 static int choose(int a,int b){ return PICK; }
 static void run(System.Func<int,int,int> f){ observe(f(5,origin())); }
 static void Entry(){ run(choose); }
}`},
	{"kotlin", ssaconfig.KOTLIN, `fun origin():Int = 1
fun observe(v:Int){}
fun choose(a:Int,b:Int):Int = PICK
fun run(f:(Int,Int)->Int){ observe(f(5,origin())) }
fun main(){ run(::choose) }`},
	{"scala", ssaconfig.SCALA, `object Demo {
 def origin():Int = { 1 }
 def observe(v:Int):Unit = {}
 def choose(a:Int,b:Int):Int = { PICK }
 def run(f:(Int,Int)=>Int):Unit = { observe(f(5,origin())) }
 def main():Unit = { run(choose) }
}`},
	{"rust", ssaconfig.RUST, `fn origin()->i32 { 1 }
fn observe(v:i32){}
fn choose(a:i32,b:i32)->i32 { PICK }
fn run(f:fn(i32,i32)->i32) { observe(f(5,origin())); }
fn main(){ run(choose); }`},
	{"lua", ssaconfig.LUA, `local function origin() return 1 end
local function observe(v) end
local function choose(a,b) return PICK end
local function run(f) observe(f(5,origin())) end
run(choose)`},
	{"yak", ssaconfig.Yak, `origin = func(){ return 1 }
observe = func(v){}
choose = func(a,b){ return PICK }
run = func(f){ observe(f(5,origin())) }
run(choose)`},
}

const observedFlowQuery = `origin() as $source
observe(* as $argument)
observe(* #{until: "* & $source"}-> as $reached)`

func checkObservedFlow(t *testing.T, lang ssaconfig.Language, filename, code string, want bool) {
	t.Helper()
	checkObservedQueries(t, lang, filename, code, want, observedFlowQuery)
}

func checkObservedQueries(t *testing.T, lang ssaconfig.Language, filename, code string, want bool, queries ...string) {
	t.Helper()
	checkObservedFiles(t, lang, map[string]string{filename: code}, want, queries...)
}

func checkObservedFiles(t *testing.T, lang ssaconfig.Language, files map[string]string, want bool, queries ...string) {
	t.Helper()
	checkObservedCompilation(t, lang, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
		fs := filesys.NewVirtualFs()
		for _, filename := range utils.GetSortedMapKeys(files) {
			fs.AddFile(filename, files[filename])
		}
		t.Cleanup(func() {
			if t.Failed() {
				t.Logf("input: %v", files)
			}
		})
		ps, err := ssaapi.ParseProjectWithFS(fs, opts...)
		require.NoError(t, err)
		require.Len(t, ps, 1)
		return ps[0], nil
	}, want, queries...)
}

func checkObservedCompilation(t *testing.T, lang ssaconfig.Language, compile func(*testing.T, ...ssaconfig.Option) (*ssaapi.Program, error), want bool, queries ...string) {
	t.Helper()
	require.NotEmpty(t, queries)
	withObservedProgram(t, lang, compile, func(t *testing.T, p *ssaapi.Program) {
		t.Helper()
		for _, query := range queries {
			result, err := p.SyntaxFlowWithError(query)
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Empty(t, result.GetErrors())
			require.False(t, result.IsIncomplete())
			// Missing code or a broken selector must fail even negative cases.
			require.Len(t, result.GetValues("source"), 1)
			require.Len(t, result.GetValues("argument"), 1)
			require.Equal(t, want, len(result.GetValues("reached")) > 0, "%s", query)
		}
	})
}

func withObservedProgram(t *testing.T, lang ssaconfig.Language, compile func(*testing.T, ...ssaconfig.Option) (*ssaapi.Program, error), check func(*testing.T, *ssaapi.Program)) {
	t.Helper()
	for _, mode := range []string{"memory", "reload"} {
		t.Run(mode, func(t *testing.T) {
			name := ""
			if mode == "reload" {
				name = uuid.NewString()
				defer ssadb.DeleteProgram(ssadb.GetDB(), name)
			}
			p, err := compile(t, ssaapi.WithLanguage(lang),
				ssaapi.WithMemory(mode == "memory"), ssaapi.WithEnableCache(false), ssaapi.WithProgramName(name))
			require.NoError(t, err)
			defer p.Close()
			diag := p.Program.CompileDiagnostics()
			require.False(t, diag.Incomplete(), "%+v", diag)
			if mode == "reload" {
				ssaapi.ProgramCache.Remove(name)
				defer ssaapi.ProgramCache.Remove(name)
				p, err = ssaapi.FromDatabase(name)
				require.NoError(t, err)
				defer p.Close()
				require.True(t, p.IsFromDatabase())
			}
			check(t, p)
		})
	}
}

func TestCallbackArgumentFlow(t *testing.T) {
	for _, tc := range callbackPrograms {
		t.Run(tc.name, func(t *testing.T) {
			ext := tc.lang.GetFileExt()
			if tc.name == "javascript" {
				ext = ".js"
			}
			for _, pick := range []string{"a", "b"} {
				t.Run(pick, func(t *testing.T) {
					checkObservedQueries(t, tc.lang, "Demo"+ext, strings.ReplaceAll(tc.code, "PICK", pick), pick == "b", observedFlowQuery, forwardObservedQuery)
				})
			}
		})
	}
}

func TestCallbackArgumentAlternatives(t *testing.T) {
	// With two different bindings the source inside run may reach the
	// result. A search starting there cannot select a single call site.
	const src = `package main
func origin() int { return 1 }
func observe(v int) {}
func first(a,b int) int { return a }
func second(a,b int) int { return b }
func run(f func(int,int) int) { observe(f(5,origin())) }
func main() { run(first);run(OTHER) }`
	for _, other := range []string{"first", "second"} {
		t.Run(other, func(t *testing.T) {
			checkObservedQueries(t, ssaconfig.GO, "main.go", strings.ReplaceAll(src, "OTHER", other), other == "second", observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestBashArgumentFlow(t *testing.T) {
	const prelude = `observe(){ :; }
`
	for _, tc := range []struct {
		name string
		want bool
		code string
	}{
		{"second", true, `choose(){ shift; observe "$1"; }; choose 0 "$(origin)"`},
		{"discarded", false, `choose(){ shift; observe "$1"; }; choose "$(origin)" 0`},
		{"repeat", true, `choose(){ shift; shift; observe "$1"; }; choose 0 1 "$(origin)"`},
		{"out of range", false, `choose(){ shift 2; observe "$1"; }; choose "$(origin)" 0`},
		{"failed shift", true, `choose(){ shift; shift 2; observe "$1"; }; choose 0 "$(origin)"`},
		{"different arities", true, `choose(){ shift 2; observe "$1"; }; choose 1 2 3; choose "$(origin)"`},
		{"forward", true, `run(){ choose 0 "$(origin)"; }; choose(){ shift; observe "$1"; }; run`},
		{"forward discarded", false, `run(){ choose "$(origin)" 0; }; choose(){ shift; observe "$1"; }; run`},
		{"unshifted forward", true, `run(){ choose 0 "$(origin)"; }; choose(){ observe "$2"; }; run`},
		{"operator", true, `op=$(origin); observe "$((2 $op 7))"`},
		{"operand", true, `op="<"; x=$(origin); observe "$((x ${op} 7))"`},
		{"unrelated", false, `op="<"; x=$(origin); observe "$((3 $op 7))"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkObservedFlow(t, ssaconfig.BASH, "demo.sh", prelude+tc.code, tc.want)
		})
	}
}

// BenchmarkObservedFlow separates building a fresh in-memory project from
// querying a built program. Use the same positive controls as the tests and
// require a complete compilation and a real data-flow path on every iteration.
func BenchmarkObservedFlow(b *testing.B) {
	run := func(name string, lang ssaconfig.Language, filename, code string) {
		b.Run(name, func(b *testing.B) {
			fs := filesys.NewVirtualFs()
			fs.AddFile(filename, code)
			compile := func(b *testing.B) *ssaapi.Program {
				ps, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(lang), ssaapi.WithMemory(), ssaapi.WithEnableCache(false))
				if err != nil || len(ps) != 1 {
					b.Fatalf("compile failed, programs=%d err=%v", len(ps), err)
				}
				if d := ps[0].Program.CompileDiagnostics(); d.Incomplete() {
					b.Fatalf("compile incomplete, diagnostics=%+v", d)
				}
				return ps[0]
			}
			b.Run("compile", func(b *testing.B) {
				b.SetBytes(int64(len(code)))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					compile(b).Close()
				}
			})
			b.Run("query", func(b *testing.B) {
				prog := compile(b)
				b.Cleanup(func() { _ = prog.Close() })
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					r, err := prog.SyntaxFlowWithError(observedFlowQuery, ssaapi.QueryWithUseCache(false))
					if err != nil || r == nil || len(r.GetErrors()) != 0 || len(r.GetValues("source")) != 1 || len(r.GetValues("argument")) != 1 || len(r.GetValues("reached")) == 0 {
						b.Fatalf("missing or invalid flow, err=%v", err)
					}
				}
			})
		})
	}
	for _, tc := range callbackPrograms {
		ext := tc.lang.GetFileExt()
		if tc.name == "javascript" {
			ext = ".js"
		}
		run(tc.name, tc.lang, "Demo"+ext, strings.ReplaceAll(tc.code, "PICK", "b"))
	}
	run("bash", ssaconfig.BASH, "demo.sh", `observe(){ :; }; choose(){ shift; observe "$1"; }; choose 0 "$(origin)"`)
}

func TestCapturedCallbackUsedArguments(t *testing.T) {
	for _, pick := range []string{"a", "b"} {
		t.Run(pick, func(t *testing.T) {
			code := `origin = func(){ return 42 }
observe = func(x){}
wrapper = func(x){ return selectArg(5,x) }
selectArg = func(a,b){ return PICK }
observe(wrapper(origin()))`
			checkObservedFlow(t, ssaconfig.Yak, "main.yak", strings.ReplaceAll(code, "PICK", pick), pick == "b")
		})
	}
}

// Exchange the two inputs so that both failure to find a path and
// incorrectly following a discarded input fail in either direction.
func TestFrontendSelectionFlow(t *testing.T) {
	const forward = `origin() as $source
observe(* as $argument) as $end
$source -{until: "* & $end"}-> as $reached`
	for _, tc := range []struct {
		name           string
		lang           ssaconfig.Language
		filename, code string
	}{
		{"borrowed trait", ssaconfig.RUST, "demo.rs", `fn origin()->i32{42}
fn observe(x:i32){}
struct Pair { a:i32 }
trait Pick { fn pick(&self,b:i32)->i32 { b } }
impl Pick for Pair {}
fn demo(p:&Pair,b:i32)->i32 { p.pick(b) }
fn main(){ let p=Pair{a:FIRST}; observe(demo(&p,SECOND)); }`},
		{"extension", ssaconfig.SCALA, "Demo.scala", `def origin(): Int = 42
def observe(x:Int): Unit = {}
def run(): Unit = { val a = FIRST; observe(a.pick(SECOND)) }
extension (a:Int) def pick(b:Int):Int = b`},
		{"enum case", ssaconfig.SCALA, "Demo.scala", `def origin(): Int = 42
def observe(x:Int): Unit = {}
enum Choice:
  case One, Two
  def pick(a:Int,b:Int):Int = b
def run(): Unit = observe(Choice.Two.pick(
 FIRST,
 SECOND,
))`},
		{"guard", ssaconfig.CSHARP, "Demo.cs", `class Demo {
 static int origin(){return 42;}
 static void observe(int x){}
 static void Run(){
  int a=FIRST,b=SECOND;
  observe(4 switch { >= 0 and < 8 when false => a, _ => b });
 }
}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, pick := range []string{"FIRST", "SECOND"} {
				t.Run(pick, func(t *testing.T) {
					code := strings.ReplaceAll(tc.code, pick, "origin()")
					code = strings.NewReplacer("FIRST", "12", "SECOND", "23").Replace(code)
					checkObservedQueries(t, tc.lang, tc.filename, code, pick == "SECOND", observedFlowQuery, forward)
				})
			}
		})
	}
}
