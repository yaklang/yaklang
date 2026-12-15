package jvm_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestMatchGuardEvaluation(t *testing.T) {
	for _, tc := range []struct {
		lang       ssaconfig.Language
		file, code string
	}{
		{ssaconfig.RUST, "lib.rs", `fn origin()->i32{42}
fn observe(v:i32)->bool{v>3}
fn sample(n:i32)->i32{let x=origin();match n{_ if observe(ARG) => 1,_=>0}}`},
		{ssaconfig.SCALA, "Example.scala", `object Example {
 def origin(): Int = 42
 def observe(v: Int): Boolean = v > 3
 def sample(n: Int): Int = {
   val x = origin()
   n match { case _ if observe(ARG) => 1; case _ => 0 }
 }
}`},
		{ssaconfig.KOTLIN, "demo.kt", `fun origin():Int = 42
fun observe(v:Int):Boolean = v>3
fun sample(n:Int):Int {
 val x=origin()
 return when {observe(ARG) -> 1; else -> 0}
}`},
	} {
		for _, expr := range []string{"x", "(x)", "n"} {
			t.Run(tc.lang.String()+"/"+expr, func(t *testing.T) {
				flow.CheckQueries(t, tc.lang, tc.file, strings.ReplaceAll(tc.code, "ARG", expr), expr != "n", flow.Backward, flow.Forward)
			})
		}
	}
}

func TestRustExpressionFlow(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"discard", "let x=origin(); _=x; observe(3);", false},
		{"discard-between", "let x=origin(); _=4; observe(x);", true},
		{"discard-side-effect", "let mut x=2; _={ x=origin(); 3 }; observe(x);", true},
		{"const", "let x=const {origin()}; observe(x);", true},
		{"const-local", "let x=const {let n=origin();n}; observe(x);", true},
		{"const-overwrite", "let x=const {let n=origin();3}; observe(x);", false},
		{"raw-const", "let v=origin(); let p=&raw const v; observe(unsafe{*p});", true},
		{"raw-mut", "let mut v=origin(); let p=&raw mut v; v=2; observe(unsafe{*p});", false},
		{"ordinary-raw", "let raw=origin(); let p=&raw; observe(*p);", true},
		{"less", "let x=origin(); observe(match 2 { ..3 => x, _=>0 });", true},
		{"exclusive", "let x=origin(); observe(match 3 { 0..3 => x, _=>0 });", false},
		{"from", "let x=origin(); observe(match 3 { 4.. => 0, _=>x });", true},
		{"to-inclusive", "let x=origin(); observe(match 3 { ..=3 => 0, _=>x });", false},
		{"interior", "let x=origin(); observe(match 2 { 1..4 => x, _=>0 });", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := `const fn origin()->i32{42}
fn observe(v:i32){}
fn sample(){` + tc.body + "}"
			flow.CheckQueries(t, ssaconfig.RUST, "lib.rs", code, tc.want, flow.Backward, flow.Forward)
		})
	}
}

func TestMatchArmBindingScope(t *testing.T) {
	for _, tc := range []struct {
		name, expr string
		want       bool
	}{
		{"body", "a => a", true},
		{"guard-body", "a if a>2 => a, _=> 2", true},
		{"failed-guard", "a if false => a, _=> a", false},
		{"fallback", "a if a>2 => 2, _=> a", false},
		{"after", "a => a", false},
		{"after-guard", "a if a>2 => a, _=> 2", false},
		{"outer", "a if false => a, _=> a", true},
	} {
		final := "r"
		if strings.HasPrefix(tc.name, "after") {
			final = "a"
		}
		inner, outer := "origin()", "1"
		if tc.name == "outer" {
			inner, outer = outer, inner
		}
		for _, lang := range []ssaconfig.Language{ssaconfig.RUST, ssaconfig.SCALA} {
			file := "lib.rs"
			expr := tc.expr
			code := `fn origin()->i32{42}
fn observe(v:i32){}
fn sample(){let a=OUTER;let r=match INNER{EXPR}; observe(FINAL);}`
			if lang == ssaconfig.SCALA {
				file = "Example.scala"
				expr = "case " + strings.ReplaceAll(expr, ", ", "; case ")
				code = `object Example {
 def origin():Int=42
 def observe(v:Int):Unit=()
 def sample():Unit={
   val a=OUTER
   val r=INNER match { EXPR }
   observe(FINAL)
 }
}`
			}
			code = strings.NewReplacer("OUTER", outer, "INNER", inner, "EXPR", expr, "FINAL", final).Replace(code)
			t.Run(lang.String()+"/"+tc.name, func(t *testing.T) {
				flow.CheckQueries(t, lang, file, code, tc.want, flow.Backward, flow.Forward)
			})
		}
	}
}
