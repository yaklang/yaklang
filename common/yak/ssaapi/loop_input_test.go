package ssaapi_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const forwardObservedQuery = `origin() as $source
observe(* as $argument) as $end
$source -{until: "* & $end"}-> as $reached`

func TestLoopInputFlow(t *testing.T) {
	const prefix = `package demo
func origin() int {return 8}
func observe(v int){}
func sample(n int){
 value := 4
 `
	const suffix = `
 observe(value)
}`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"body", "for i:=0; i<5; i++ {value = origin()}", true},
		{"never", "for false {value = origin()}", false},
		{"empty interval", "for i:=7; i<6; i++ {value = origin()}", false},
		{"unknown interval", "for i:=0; i<n; i++ {value = origin()}", true},
		{"entry", "value = origin(); for i:=0; i<n; i++ {value=9}", true},
		{"one step", "older:=3; for i:=4; i<5; i++ {value=older; older=origin()}", false},
		{"two steps", "older:=3; for i:=4; i<6; i++ {value=older; older=origin()}", true},
		{"first iteration reads entry", "older:=origin(); for i:=0; i<1; i++ {value=older; older=2}", true},
		{"different counter", "older:=3; for i:=0; i<n; i++ {value=older; older=origin()}", true},
		{"skipped", "i:=2; for i<6 {i++; if i<7 {continue}; value=origin()}", false},
		{"last iteration", "i:=2; for i<6 {i++; if i<6 {continue}; value=origin()}", true},
		{"guard uses parameter", "i:=2; for i<6 {i++; if i<n {continue}; value=origin()}", true},
		{"nested write", "for n>0 { for n>1 { value=origin(); n-- }; n-- }", true},
		{"nested with guard", "for n>0 { for n>1 { if n>2 {value=origin()}; n-- }; n-- }", true},
		{"nested shadow", "for n>0 { for n>1 { value:=origin(); _=value; n-- }; n-- }", false},
		{"nested overwrite", "for n>0 { for n>1 { value=origin(); value=3; n-- }; n-- }", false},
		{"reset after loop", "for i:=0; i<4; i++ {value=origin()}; value=4", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkObservedQueries(t, ssaconfig.GO, "demo.go", prefix+tc.body+suffix, tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestRangeTripCount(t *testing.T) {
	// Carry the latest value one position on each iteration. Only an inclusive
	// upper bound or a second iteration propagates the new value into prior.
	for _, tc := range []struct {
		lang              ssaconfig.Language
		code, once, twice string
	}{
		{ssaconfig.KOTLIN, `fun origin():Int=7
fun observe(x:Int){}
fun demo(){
 var prior=0
 var latest=0
 for (sample in SPAN) { prior=latest; latest=origin() }
 observe(prior)
}`, "2 until 3", "2..3"},
		{ssaconfig.SCALA, `object Demo {
 def origin():Int = 7
 def observe(x:Int): Unit = {}
 def run(): Unit = {
   var prior = 0
   var latest = 0
   for (sample <- SPAN) { prior=latest; latest=origin() }
   observe(prior)
 }
}`, "2 until 3", "2 to 3"},
		{ssaconfig.RUST, `fn origin()->i32{7}
fn observe(x:i32){}
fn demo(){
 let mut prior = 0;
 let mut latest = 0;
 for sample in SPAN { prior=latest; latest=origin(); }
 observe(prior);
}`, "2..3", "2..=3"},
		{ssaconfig.PHP, `<?php
function origin() {return 7;}
function observe($v){}
function demo() {
 $prior=0; $latest=0;
 for ($i=2; $unused=1, SPAN; $i++) { $prior=$latest; $latest=origin(); }
 observe($prior);
}`, "$i<3", "$i<=3"},
	} {
		for _, span := range []string{tc.once, tc.twice} {
			t.Run(tc.lang.String()+"/"+span, func(t *testing.T) {
				checkObservedQueries(t, tc.lang, "demo"+tc.lang.GetFileExt(), strings.Replace(tc.code, "SPAN", span, 1), span == tc.twice, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestPHPContinueFlow(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"condition", `for($i=0;$i<3;$i++){ if(1){continue;} $v=origin(); }`, false},
		{"unconditional", `$raw=origin(); while($n){continue; $v=$raw;}`, false},
		{"nested", `for($i=0;$i<3;$i++){for($j=0;$j<3;$j++){continue 2;} $v=origin();}`, false},
		{"empty inner", `for($i=0;$i<3;$i++){for($j=4;$j<3;$j++){continue 2;} $v=origin();}`, true},
		{"inner exit", `for($i=0;$i<3;$i++){for($j=0;$j<3;$j++){break;} $v=origin();}`, true},
		{"possible exit", `for($i=0;$i<3;$i++){for($j=0;$j<3;$j++){if($n){break;} continue 2;} $v=origin();}`, true},
		{"switch", `$raw=origin(); for($i=0;$i<3;$i++){switch ($n) {case 1: continue; default: continue;} $v=$raw;}`, true},
		{"switch to outer", `$raw=origin(); for($i=0;$i<3;$i++){switch ($n) {case 1: continue 2; default: continue 2;} $v=$raw;}`, false},
		{"leave outer", `$raw=origin(); for($i=0;$i<3;$i++){switch ($n) {default: break 2;} $v=$raw;}`, false},
		{"do while", `do { $v=origin(); } while(false);`, true},
		{"post-test overwrite", `$v=origin(); do { $v=1; } while(false);`, false},
		{"post-test both branches", `$v=origin(); do { if($n){$v=1;}else{$v=2;} } while($n);`, false},
		{"post-test single branch", `$v=origin(); do { if($n){$v=1;} } while(false);`, true},
		{"post-test preserves via read", `$v=origin(); do { $v++; } while(false);`, true},
		{"pre-test may skip", `$v=origin(); while($n){$v=1;}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := `<?php function origin() {return 7;} function observe($v) {} function demo($n){$v=0;` + tc.body + `observe($v);}`
			checkObservedQueries(t, ssaconfig.PHP, "demo.php", code, tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestKotlinLoopGuard(t *testing.T) {
	const code = `fun origin(): Int = 8
fun observe(v: Int) {}
fun demo(flag:Boolean) {
 var v = 1
 for(k in 0 until 4) { if(GUARD) { continue }; v = origin() }
 observe(v)
}`
	for _, guard := range []string{"true", "false", "flag"} {
		t.Run(guard, func(t *testing.T) {
			checkObservedQueries(t, ssaconfig.KOTLIN, "demo.kt", strings.Replace(code, "GUARD", guard, 1),
				guard != "true", observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestGoCompactFlow(t *testing.T) {
	const header = `package p;func origin()int{return 7};func observe(x int){};func demo(ok bool){i,x:=0,1;_ = i;`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"condition", "for ;i<3;i++ {x=origin()};", true},
		{"empty", "for ;i<0;i++ {x=origin()};", false},
		{"disabled", "for ;false;i++ {x=origin()};", false},
		{"preserve", "x=origin();for ;false;{x=2};", true},
		{"line breaks", "for i=0\n i<3\n i++ {x=origin()};", true},
		{"overwrite", "x=origin();x=2;", false},
		{"comment", "x=origin()/* a\nb */x=2;", false},
		{"if", "if ;ok{x=origin()};", true},
		{"label", "if ok{x=origin();goto L};x=2; L:", true},
		{"two jumps", "if ok{x=origin();goto L};if !ok{x=3;goto L};x=2; L:", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkObservedQueries(t, ssaconfig.GO, "main.go", header+tc.body+"observe(x)}", tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}

// Missing statement boundaries are syntax errors, even when an editor can
// still recover the code after the error and show the right source ranges.
func TestGoSeparatorRecovery(t *testing.T) {
	const src = `package demo
func origin() int { return 8 }
func observe(x int) {}
func run(ok bool) {
    結果 := 1
    if ok { 結果 = origin() observe(結果) }
}`
	_, err := ssaapi.Parse(src, ssaapi.WithLanguage(ssaconfig.GO), ssaapi.WithMemory(true), ssaapi.WithEnableCache(false))
	require.Error(t, err)
	p, err := ssaapi.Parse(src, ssaapi.WithLanguage(ssaconfig.GO), ssaapi.WithMemory(true), ssaapi.WithEnableCache(false), ssaapi.WithIgnoreSyntaxError(true))
	require.NoError(t, err)
	defer p.Close()
	require.EqualValues(t, 1, p.Program.CompileDiagnostics().ASTErrors)
	for _, query := range []string{observedFlowQuery, forwardObservedQuery} {
		r, err := p.SyntaxFlowWithError(query)
		require.NoError(t, err)
		require.Empty(t, r.GetErrors())
		require.Len(t, r.GetValues("source"), 1)
		require.Len(t, r.GetValues("argument"), 1)
		require.NotEmpty(t, r.GetValues("reached"))
		require.Equal(t, src, r.GetValues("source")[0].GetRange().GetEditor().GetSourceCode())
	}
}
