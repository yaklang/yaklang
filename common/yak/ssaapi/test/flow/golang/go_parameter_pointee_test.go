package golang_test

import (
	"fmt"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestGoParameterPointeeFlow(t *testing.T) {
	const store = "func set(dst *int,n int){ *dst=n }\n"
	for _, tc := range []struct{ name, decl, body string }{
		{"direct", store, "v:=b; set(&v,a); observe(v)"},
		{"forward", store + "func pass(v int,q *int){ set(q,v) }", "v:=b; pass(a,&v); observe(v)"},
		{"forward twice", store + "func pass(p *int,x,y int){set(p,x);set(p,y)}", "v:=b; pass(&v,b,a); observe(v)"},
		{"indirect", "func set(p **int,n int){ **p=n }", "v:=b; ptr:=&v; set(&ptr,a); observe(v)"},
		{"alias", "func set(p *int,x,y int){ q:=p; *p=y; *q=x }", "v:=b; set(&v,a,b); observe(v)"},
		{"alias read", "func set(p *int,x int)int{ q:=p; *p=x; return *q }", "v:=b; observe(set(&v,a))"},
		{"rebind", "func set(p,q *int,x,y int){ *p=x; p=q; *p=y }", "v,w:=b,b; set(&v,&w,a,b); observe(v)"},
		{"rebound", "func set(p,q *int,x,y int){ *p=x; p=q; *p=y }", "v,w:=b,b; set(&v,&w,b,a); observe(w)"},
		{"local", "func set(p *int,x,y int){ *p=x; p=&y; *p=y }", "v:=b; set(&v,a,b); observe(v)"},
		{"same argument", "func set(p,q *int,x,y int){ *p=x; *q=y }", "v:=b; set(&v,&v,b,a); observe(v)"},
		{"reverse stores", "func set(p,q *int,x,y int){ *q=y; *p=x }", "v:=b; set(&v,&v,a,b); observe(v)"},
		{"swap", "func swap(p,q *int){ *p,*q=*q,*p }", "v,w:=a,b; swap(&v,&w); observe(w)"},
		{"shadow", store, "v:=b; p:=&v; { v:=b; _=v; set(p,a) }; observe(v)"},
		{"inner", store, "v:=b; p:=&v; { v:=a; set(p,b); observe(v) }"},
		{"overwrite inner", store, "v:=b; p:=&v; { v:=a; set(p,a); v=b; _=v }; observe(v)"},
		{"capture", "func set(p *int,x int){ f:=func(){ *p=x }; f() }", "v:=b; set(&v,a); observe(v)"},
		{"capture argument", "func set(p *int,x int){ f:=func(v int){ *p=v }; f(x) }", "v:=b; set(&v,a); observe(v)"},
		{"captured pointer follows rebinding", "func set(p,q *int,x int){ f:=func(){ *p=x }; p=q; f() }", "v,w:=b,b; set(&v,&w,a); observe(w)"},
		{"captured pointer skips shadow", "func set(p,q *int,x int){ f:=func(){ *p=x }; { p:=q; _=p; f() } }", "v,w:=b,b; set(&v,&w,a); observe(v)"},
		{"nested capture", "func set(p *int,x int){ func(){func(){*p=x}()}() }", "v:=b; set(&v,a); observe(v)"},
		{"declaration order", "func pass(p *int,n int){ func(){set(p,n)}() }\n" + store, "v:=b; pass(&v,a); observe(v)"},
		{"nested shadow", store, "v:=b; p:=&v; { v:=a; { set(p,a) }; v=b; _=v }; observe(v)"},
		{"dereference after direct store", "func get(p *int)int{return *p}", "v:=b; p:=&v; v=a; observe(get(p))"},
		{"dereference after indirect store", store + "func get(p *int)int{return *p}", "v:=b; p:=&v; set(p,a); observe(get(p))"},
		{"dereference in closure", "", "v:=b; p:=&v; f:=func()int{return *p}; v=a; observe(f())"},
		{"read then write", "func get(p *int,x int)int{old:=*p; *p=x; return old}", "v:=b; p:=&v; v=a; observe(get(p,b))"},
		{"self assignment", "func keep(p *int){ *p=*p }", "v:=b; p:=&v; v=a; keep(p); observe(v)"},
		{"indirect read", "func get(p *int)int{return *p}\nfunc run(p **int)int{return get(*p)}", "v:=b; p:=&v; v=a; observe(run(&p))"},
		{"indirect store", "func set(p ***int,n int){ ***p=n }", "v:=b; p:=&v; q:=&p; set(&q,a); observe(v)"},
		{"replace address", "func set(p **int,q *int){ *p=q }", "v,w:=b,b; p,q:=&v,&w; w=a; set(&p,q); observe(*p)"},
		{"swap addresses", "func swap(p,q **int){ *p,*q=*q,*p }", "v,w:=b,b; p,q:=&v,&w; v=a; swap(&p,&q); observe(*q)"},
		{"forward address", "type Record struct{Value int}\nfunc get(p *interface{})*Record{r,_:=(*p).(*Record); return r}\nfunc run(p *interface{})*Record{return get(p)}", "v:=Record{Value:a}; var h interface{}=&v; _=b; observe(run(&h).Value)"},
		{"forward field", "type Record struct{Value int}\ntype Box struct{ ref *interface{} }\nfunc get(p *Box)*Record{r,_:=(*p.ref).(*Record); return r}\nfunc run(p *Box)*Record{return get(p)}", "v:=Record{Value:a}; var h interface{}=&v; box:=Box{ref:&h}; _=b; observe(run(&box).Value)"},
		{"type name shadow", "type Label struct{V int}", "Label:=&b; b=a; f:=func()int{return *Label}; observe(f())"},
		{"type name shadow address", "type Item struct{V int}", "Item:=&b; b=a; f:=func()int{q:=Item;return *q}; observe(f())"},
		{"nested pointer read", "", "v:=b; p:=&v; v=a; f:=func()int{g:=func()int{return *p};return g()}; observe(f())"},
		{"nested pointer read after call", store, "v:=b;p:=&v;f:=func()int{g:=func()int{return *p};return g()};set(p,a);observe(f())"},
		{"uncalled", "func set(p *int,x int){ f:=func(){ *p=x }; _=f }", "v:=a; set(&v,b); observe(v)"},
	} {
		for _, lang := range []ssaconfig.Language{ssaconfig.GO, "go"} {
			for _, want := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/%t", tc.name, lang, want), func(t *testing.T) {
					init := "a,b:=origin(),7"
					if !want {
						init = "a,b:=7,origin()"
					}
					flow.CheckFiles(t, lang, map[string]string{
						"use.go":  "package main\nfunc main(){" + init + ";_=a;_=b;" + tc.body + "}\n",
						"defs.go": "package main\nfunc origin()int{return 11}\nfunc observe(x int){}\n" + tc.decl + "\n",
					}, want, flow.Backward, flow.Forward)
				})
			}
		}
	}
}
