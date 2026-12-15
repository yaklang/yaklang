package rust_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

// The observed value should depend on FIRST alone. Swapping the source
// preserves both endpoints while testing the unselected slot or old value.
func TestRustValueFlow(t *testing.T) {
	const pair = `struct Pair { a: i32, b: i32 }`
	const write = `fn write(p:&mut i32, n:i32){*p=n;}`
	const trait = `trait T {fn read(&self)->i32;}
	struct A; struct B;
	impl T for A {fn read(&self)->i32{FIRST}}
	impl T for B {fn read(&self)->i32{SECOND}}`
	for _, tc := range []struct{ name, decl, body string }{
		{"block scope", "", `let x=FIRST;{let x=SECOND;let _=x;}observe(x);`},
		{"block value", "", `let x=SECOND;let y={let x=FIRST;x};observe(y);`},
		{"discarded tuple", "", `let _=(observe(FIRST),SECOND);`},
		{"nested pattern", "", `let ((_,x),_) = ((SECOND,FIRST),3);observe(x);`},
		{"tuple rest", "", `let (_,..,x)=(SECOND,2,FIRST);observe(x);`},
		{"slice rest", "", `let [_,..,x]=[SECOND,2,FIRST];observe(x);`},
		{"struct pattern", pair, `let Pair{b:x,..}=Pair{a:SECOND,b:FIRST};observe(x);`},
		{"tuple struct", `struct Pair(i32,i32);`, `let Pair(_,x)=Pair(SECOND,FIRST);observe(x);`},
		{"trait receiver", trait, `let a=A;observe(a.read());`},
		{"destructured parameter", `fn last((_,x):(i32,i32))->i32{x}`, `observe(last((SECOND,FIRST)));`},
		{"destructured return", `fn both()->(i32,i32){(SECOND,FIRST)}`, `let (_,x)=both();observe(x);`},
		{"nested option", "", `let o=Some(Some(FIRST));let y=if let Some(Some(x))=o{x}else{SECOND};observe(y);`},
		{"none branch", "", `let o:Option<i32> = None;let y=if let Some(_) = o{SECOND}else{FIRST};observe(y);`},
		{"result branch", "", `let r:Result<i32,i32> = Err(SECOND);let y=if let Ok(x)=r{x}else{FIRST};observe(y);`},
		{"success payload", "", `let r:Result<i32,i32> = Ok(FIRST);observe(r.unwrap_or(SECOND));`},
		{"fallback", "", `let r:Result<i32,i32> = Err(SECOND);observe(r.unwrap_or(FIRST));`},
		{"tuple copy", "", `let p=(FIRST,2);let mut q=p;q.0=SECOND;observe(p.0);`},
		{"nested copy", "", `let p=[[FIRST,1],[2,3]];let mut q=p;q[0][0]=SECOND;observe(p[0][0]);`},
		{"repeated array", "", `let mut p=[[FIRST,2];2];p[0][0]=SECOND;observe(p[1][0]);`},
		{"sparse read", "", `let mut p=[FIRST;1000000];p[23]=SECOND;observe(p[24]);`},
		{"sparse store", "", `let mut p=[SECOND;1000000];p[23]=FIRST;observe(p[23]);`},
		{"shadowed place", "", `let mut x=FIRST;let p=&mut x;let x=SECOND;observe(*p);`},
		{"ref binding", "", `let mut x=SECOND;let ref mut r=x;*r=FIRST;observe(x);`},
		{"reborrow", "", `let mut x=SECOND;let p=&mut x;let r=&mut *p;*r=FIRST;observe(*p);`},
		{"tuple borrow", "", `let mut p=(SECOND,1);let r=&mut p.0;*r=FIRST;observe(p.0);`},
		{"field borrow", pair, `let mut p=Pair{a:SECOND,b:2};let r=&mut p.a;*r=FIRST;observe(p.a);`},
		{"implicit dereference", pair, `let mut p=Pair{a:SECOND,b:2};let r=&mut p;r.a=FIRST;observe(p.a);`},
		{"sibling field", pair + write, `let mut p=Pair{a:FIRST,b:2};write(&mut p.b,SECOND);observe(p.a);`},
		{"element argument", write, `let mut p=[SECOND,2];write(&mut p[0],FIRST);observe(p[0]);`},
		{"independent targets", write, `let mut x=0;let mut y=0;write(&mut x,FIRST);write(&mut y,SECOND);observe(x);`},
		{"forwarded borrow", write + `fn pass(q:&mut i32,x:i32){write(q,x);}`, `let mut x=SECOND;pass(&mut x,FIRST);observe(x);`},
		{"returned borrow", `fn echo(x:&mut i32)->&mut i32{x}`, `let mut x=SECOND;*echo(&mut x)=FIRST;observe(x);`},
		{"read before write", `fn replace(p:&mut i32,x:i32)->i32{let old=*p;*p=x;old}`, `let mut v=FIRST;observe(replace(&mut v,SECOND));`},
	} {
		for _, source := range []string{"FIRST", "SECOND"} {
			t.Run(tc.name+"/"+source, func(t *testing.T) {
				code := "fn origin()->i32{7}\nfn observe(_:i32){}\n" + tc.decl + "\nfn main(){" + tc.body + "}"
				code = strings.ReplaceAll(code, source, "origin()")
				code = strings.NewReplacer("FIRST", "2", "SECOND", "4").Replace(code)
				flow.CheckQueries(t, ssaconfig.RUST, "main.rs", code, source == "FIRST", flow.Backward, flow.Forward)
			})
		}
	}
}
