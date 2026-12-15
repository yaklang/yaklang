package ssaapi_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestRepeatedBranchFlow(t *testing.T) {
	const header = `package demo
func origin() int {return 1}
func observe(x int){}
func next() bool
func demo(f,g bool){
 x:=0
 `
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"overwrite", "if f {x=origin()}\nif f {x=7}", false},
		{"not overwritten", "if f {x=origin()}\nif !f {x=7}", true},
		{"negative arm", "if f {x=2} else {x=origin()}\nif !f {x=7}", false},
		{"inverse arm", "if !f {x=origin()}\nif f {x=7}", true},
		{"different", "if f {x=origin()}\nif g {x=7}", true},
		{"different version", "if f {x=origin()}\nf=g\nif f {x=7}", true},
		{"different calls", "if next() {x=origin()}\nif next() {x=7}", true},
		{"nested", "if f {x=origin()}\nif f {if g {x=7}}", true},
		{"read", "if f {x=origin()}\nif f {x=x+1}", true},
		{"read in opposite arm", "if f {x=origin()}\nif f {x=7} else {x=x+1}", false},
		{"saved use", "if f {x=origin()}\nsaved:=x\nif f {x=7}\nx=saved", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkObservedQueries(t, ssaconfig.GO, "demo.go", header+tc.body+"\nobserve(x)\n}", tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestRepeatedIntegralGuard(t *testing.T) {
	const header = `int origin(void){return 1;}
void observe(int x){}
void demo(int f){int x=0;`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"zero", "if(0){x=origin();}", false},
		{"nonzero", "x=origin();if(2){x=1;}", false},
		{"negative", "if(-1){x=origin();}", true},
		{"same", "if(f!=0){x=origin();}if(f!=0){x=1;}", false},
		{"opposite", "if(f!=0){x=origin();}if(f==0){x=1;}", true},
		{"different", "if(f!=0){x=origin();}if(f==2){x=1;}", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkObservedQueries(t, ssaconfig.C, "demo.c", header+tc.body+"observe(x);}", tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestRepeatedDynamicGuard(t *testing.T) {
	// A dynamically typed object may evaluate its truth value differently
	// at the second read. Do not assume a boolean without call-site evidence.
	for _, tc := range []struct {
		name, parameter, calls string
		want                   bool
	}{
		{"booleans", "f", "demo(True)\ndemo(False)", false},
		{"unresolved", "f", "", true},
		{"mixed", "f", "demo(True)\ndemo(make())", true},
		{"alias", "f", "demo(True)\nalias=demo\nalias(make())", true},
		{"passed as value", "f", "demo(True)\ntake(demo)", true},
		{"default", "f=True", "demo()", false},
		{"unresolved default", "f=make()", "demo()", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := `def origin():
    return 7
def observe(x):
    pass
def demo(` + tc.parameter + `):
    x=0
    if f:
        x=origin()
    if f:
        x=2
    observe(x)
` + tc.calls + "\n"
			checkObservedQueries(t, ssaconfig.PYTHON, "demo.py", code, tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}

// Returning before the join can leave two separate return instructions.
// Keep the source outside the guard: folding a dead call must not make a
// negative test pass simply because the source was removed.
func TestLiteralReturnFlow(t *testing.T) {
	for _, tc := range []struct {
		lang       ssaconfig.Language
		file, code string
	}{
		{ssaconfig.Yak, "demo.yak", `origin=()=>7
observe=x=>x
pick=(a,b)=>{if true{return a}else{return b}}
observe(pick(FIRST,SECOND))`},
		{ssaconfig.C, "demo.c", `int origin(void){return 3;}
void observe(int x){}
int pick(int a,int b){if(0){return b;}return a;}
void demo(void){observe(pick(FIRST,SECOND));}`},
		{ssaconfig.RUST, "main.rs", `fn origin()->i32{7}
fn observe(_v:i32){}
fn pick(a:i32,b:i32)->i32{if false {return b;}else{return a;}}
fn main(){observe(pick(FIRST,SECOND));}`},
		{ssaconfig.LUA, "demo.lua", `local function origin() return 7 end
local function observe(x) return x end
local function pick(a,b) if true then return a end return b end
observe(pick(FIRST,SECOND))`},
	} {
		for _, source := range []string{"FIRST", "SECOND"} {
			t.Run(tc.file+"/"+source, func(t *testing.T) {
				code := strings.ReplaceAll(tc.code, source, "origin()")
				code = strings.NewReplacer("FIRST", "3", "SECOND", "4").Replace(code)
				checkObservedQueries(t, tc.lang, tc.file, code, source == "FIRST", observedFlowQuery, forwardObservedQuery)
			})
		}
	}
	for _, source := range []string{"a", "b"} {
		t.Run("unknown/"+source, func(t *testing.T) {
			a, b := "origin()", "1"
			if source == "b" {
				a, b = b, a
			}
			code := `origin=()=>7
observe=x=>x
pick=(a,b,f)=>{if f{return a}else{return b}}
run=flag=>{observe(pick(` + a + "," + b + `,flag))}`
			checkObservedQueries(t, ssaconfig.Yak, "demo.yak", code, true, observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestShortCircuitJoinTruth(t *testing.T) {
	for _, tc := range []struct {
		lang          ssaconfig.Language
		code          string
		always, maybe []string
	}{
		{ssaconfig.GO, `package demo
func origin()int{return 1}
func observe(v int){}
func sample(flag,other bool){
 v:=origin()
 if COND {v=1}
 observe(v)
}`,
			[]string{"true || flag", "flag || true", "(3>1) && true", "flag || (2<4)"},
			[]string{"false && flag", "flag && false", "flag && other", "flag || other", "flag && true"}},
		{ssaconfig.PHP, `<?php
function origin(){return 1;}
function observe($v){}
function sample($flag,$other){
 $v=origin();
 if(COND){$v=1;}
 observe($v);
}`,
			[]string{"true || $flag", "$flag || true", "$flag or 2", "true and 'x'", "'00' xor '0'"},
			[]string{"false && $flag", "$flag && false", "$flag and $other", "$flag || $other", "'0' and true", "'1' xor 3"}},
		{ssaconfig.C, `int origin(void){return 42;}
void observe(int v){}
void sample(int flag, int other){
 int v=origin();
 if(COND){v=1;}
 observe(v);
}`,
			[]string{"flag || (2<4)", "flag || (9>1)"},
			[]string{"flag || other", "flag && (2>4)"}},
		{ssaconfig.Yak, `origin=()=>42
observe=(v)=>{}
sample=(flag,other)=>{
 v=origin()
 if COND {v=1}
 observe(v)
}`,
			[]string{"flag || true", "flag || (4>1)"},
			[]string{"flag || other", "flag && false"}},
		{ssaconfig.PYTHON, `def origin(): return 42
def observe(x): pass
def sample(flag, other):
    v = origin()
    if COND:
        v = 1
    observe(v)
`,
			[]string{"flag or True", "flag or (4>1)", "flag or 3"},
			[]string{"flag or other", "flag and False", "flag or 0"}},
		{ssaconfig.LUA, `local function origin() return 1 end
local function observe(v) end
local function sample(flag,other)
 local v=origin()
 if COND then v=1 end
 observe(v)
end`,
			[]string{"(3>1) or flag", "flag or true", "0 and true", "'' and true"},
			[]string{"false and flag", "flag and false", "flag or other", "nil and true"}},
		{ssaconfig.SCALA, `object Example {
 def origin():Int = 1
 def observe(v:Int):Unit = {}
 def sample(flag:Boolean,other:Boolean):Unit = {
  var v = origin()
  if (COND) { v = 1 }
  observe(v)
 }
}`,
			[]string{"5 + 2 * 3 == 11", "8 - 2 * 3 < 5", "10 - 6 - 2 == 2", "true || flag && other", "flag || true"},
			[]string{"(5 + 2) * 3 == 11", "(8 - 2) * 3 < 5", "10 - (6 - 2) == 2", "flag || other && false"}},
	} {
		for _, want := range []bool{false, true} {
			inputs := tc.always
			if want {
				inputs = tc.maybe
			}
			for _, expr := range inputs {
				t.Run(tc.lang.String()+"/"+expr, func(t *testing.T) {
					code := strings.Replace(tc.code, "COND", expr, 1)
					checkObservedQueries(t, tc.lang, "sample"+tc.lang.GetFileExt(), code, want, observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestRepeatedPythonTruthTest(t *testing.T) {
	for _, expr := range []string{"flag or True", "flag or (2<4)"} {
		code := `def origin(): return 42
def observe(x): pass
def sample(flag):
    v = origin()
    value = ` + expr + `
    if value:
        v = 1
    observe(v)
`
		checkObservedQueries(t, ssaconfig.PYTHON, "sample.py", code, true, observedFlowQuery, forwardObservedQuery)
	}
}

func TestYakLogicalOperandFlow(t *testing.T) {
	for _, tc := range []struct {
		expr string
		want bool
	}{
		{"false && v", false},
		{"true || v", false},
		{"(3 > 1) || v", false},
		{"true && v", true},
		{"false || v", true},
		{"flag || v", true},
		{"flag && v", true},
		{"(flag || true) && v", true},
		{"flag || (false && v)", false},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			code := `origin=()=>42
observe=(v)=>{}
sample=(flag)=>{
 v=origin()
 x=` + tc.expr + `
 observe(x)
}`
			checkObservedQueries(t, ssaconfig.Yak, "main.yak", code, tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestConditionalCallVisibility(t *testing.T) {
	for _, tc := range []struct {
		lang                  ssaconfig.Language
		file, pre, body, post string
	}{
		{ssaconfig.TS, "demo.js", "function origin(){return 11} function observe(x){} function run(){", "let n=GUARD?origin():5;", "observe(n);}"},
		{ssaconfig.TS, "implicit.js", "function origin(){return 11} function observe(x){}", "{n=GUARD&&origin();}", "observe(n);"},
		{ssaconfig.TS, "demo.ts", "function origin(){return 11} function observe(x:number){} function run(){", "let n=5;GUARD&&(n=origin());", "observe(n);}"},
		{ssaconfig.RUST, "demo.rs", "fn origin()->i32{11} fn observe(_:i32){} fn run(){", "let mut n=5; if GUARD{n=origin();}", "observe(n);}"},
		{ssaconfig.RUST, "cond.rs", "fn origin()->i32{11} fn observe(_:i32){} fn run(){", "let n=if GUARD{origin()}else{5};", "observe(n);}"},
		{ssaconfig.PHP, "demo.php", "<?php function origin(){return 11;} function observe($n){} function run(){", "$n=5;if(GUARD){$n=origin();}", "observe($n);}"},
		{ssaconfig.CSHARP, "Demo.cs", "class Demo{static int origin()=>11;static void observe(int n){} static void Main(){", "int k=GUARD?1:2;int n=k switch { 1=>origin(), _=>5 };", "observe(n);}}"},
		{ssaconfig.CSHARP, "Other.cs", "class Other{static int origin()=>11;static void observe(int n){} static void Main(){", "int? k=GUARD?null:5; int n=k??origin();", "observe(n);}}"},
	} {
		for _, v := range []string{"false", "true"} {
			t.Run(tc.file+"/"+v, func(t *testing.T) {
				checkObservedQueries(t, tc.lang, tc.file, tc.pre+strings.ReplaceAll(tc.body, "GUARD", v)+tc.post, v == "true", observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}
