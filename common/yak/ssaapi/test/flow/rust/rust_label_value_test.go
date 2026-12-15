package rust_test

import (
	"fmt"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestRustLabeledValues(t *testing.T) {
	checkRustExpressions(t, []struct{ name, expr string }{
		{"direct", "'out: { break 'out a; }"},
		{"tail", "'out: { let z=a; z }"},
		{"shadow", "'out: { let z='out: {break 'out a;}; break 'out z; }"},
		{"nested", "'out: { 'local: {break 'out a;} b }"},
		{"conditional", "'out: { if true { break 'out a; } b }"},
		{"fallthrough", "'out: { if false { break 'out b; } a }"},
		{"loop", "'out: loop {break 'out a;}"},
		{"loopNested", "'out: { loop {break 'out a;} }"},
		{"loopValue", "loop { break a; }"},
		{"ifLoop", "loop {if true {break a;} break b;}"},
		{"nestedLoop", "'outer: loop {loop {break 'outer a;} break 'outer b;}"},
		{"innerLoop", "'outer: {let r=loop {break a;};break 'outer r;}"},
		{"tuple", "{let z='out: { break 'out (a,b); }; z.0}"},
		{"loopTuple", "{let z=loop { break (b,a); }; z.1}"},
		{"outerInner", "'out: {if true {break 'out a;} else {break 'out b;}}"},
		{"rawLabel", "'r#type: {break 'r#type a;}"},
	})
}
func TestRustDestructuringAssignment(t *testing.T) {
	checkRustExpressions(t, []struct{ name, expr string }{
		{"left", `{let mut x=0;let mut y=0;(x,y)=(a,b);x}`},
		{"discard", `{let mut x=b;(_,x)=(b,a);x}`},
		{"rest", `{let mut x=b;(_,..,x)=(b,b,b,a);x}`},
		{"object", `{let mut x=b;let mut y=a;Pair {right:y,left:x}=Pair{left:a,right:b};x}`},
		{"unbound", `{let mut x=b;Pair{left:x,..}=Pair{left:a,right:b};x}`},
		{"update", `{let p=Pair{left:a,right:b};let q=Pair{right:7,..p};q.left}`},
		{"override", `{let p=Pair{left:b,right:a};let q=Pair{left:a,..p};q.left}`},
		{"field", `{let mut p=Pair{left:b,right:b};(p.left,p.right)=(a,b);p.left}`},
		{"array", `{let mut x=b;let mut y=a;[x,y]=[b,a];y}`},
		{"aremainder", `{let mut x=b;[_,..,x]=[b,b,b,a];x}`},
		{"aindex", `{let mut p=[b,b];[p[0],p[1]]=[a,b];p[0]}`},
		{"nested", `{let mut x=b;let mut y=b;((_,x),y)=((b,a),b);x}`},
		{"mix", `{let mut x=b;let mut y=b;([_,x],y)=([b,a],b);x}`},
		{"tuple", `{let mut t=(b,b);(t.0,t.1)=(a,b);t.0}`},
		{"member", `{let mut p=Pair{left:b,right:a};(p.left,p.right)=(p.right,p.left);p.left}`},
		{"attr", `{let mut x=b;#[allow(unused)] {x=a;} x}`},
	})
}
func checkRustExpressions(t *testing.T, cases []struct{ name, expr string }) {
	t.Helper()
	for _, tc := range cases {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				a, b := "origin()", "7"
				if !want {
					a, b = b, a
				}
				src := fmt.Sprintf(`struct Pair{left:i32,right:i32}
fn origin()->i32{11}
fn observe(v:i32){}
fn main(){let a=%s;let b=%s;let r=%s;observe(r);}`, a, b, tc.expr)
				flow.CheckFiles(t, ssaconfig.RUST, map[string]string{"main.rs": src}, want, flow.Backward, flow.Forward)
			})
		}
	}
}
