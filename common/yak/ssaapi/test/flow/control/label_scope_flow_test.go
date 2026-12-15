package control_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestJumpTargetIsolation(t *testing.T) {
	for _, lang := range []ssaconfig.Language{ssaconfig.GO, ssaconfig.C, ssaconfig.CPP} {
		header := `int origin(void){return 7;}
void observe(int v){}
`
		first := "int first(int v){if(v>0){goto finish;}return 1;finish:return v;}\n"
		second := "void second(int v){goto finish;finish:observe(v);}\n"
		caller := "void run(void){first(A);second(B); }\n"
		if lang == ssaconfig.GO {
			header = "package main\nfunc origin()int{return 7}\nfunc observe(v int){}\n"
			first = "func first(v int)int{if v>0{goto finish};return 1;finish:return v}\n"
			second = "func second(v int){goto finish;finish:observe(v)}\n"
			caller = "func run(){first(A);second(B)}\n"
		}
		for _, order := range []string{"forward", "reverse"} {
			for _, source := range []string{"A", "B"} {
				t.Run(lang.String()+"/"+order+"/"+source, func(t *testing.T) {
					decl := first + second
					if order == "reverse" {
						decl = second + first
					}
					use := strings.NewReplacer("A", "3", "B", "5").Replace(strings.ReplaceAll(caller, source, "origin()"))
					flow.CheckQueries(t, lang, "demo"+lang.GetFileExt(), header+decl+use, source == "B", flow.Backward, flow.Forward)
				})
			}
		}
	}
}

func TestLabelPredecessorValues(t *testing.T) {
	for _, tc := range []struct{ name, body, reach string }{
		{"bypass", "if(n>0){x=b;goto End;};x=c;End:observe(x);", "bc"},
		{"returned", "if(n>0){goto End;};x=b;return;End:observe(x);", "a"},
		{"shadow", "if(n>0){int x=b;(void)x;goto End;};x=c;End:observe(x);", "ac"},
		{"backward", "Again:if(n>0){x=b;n--;goto Again;};observe(x);", "ab"},
		{"twoLatches", "Again:if(n==1){x=b;n--;goto Again;};if(n>1){x=c;n=0;goto Again;};observe(x);", "abc"},
		{"severalEntries", "if(n==1){x=b;goto Again;};x=c;Again:if(n>1){n--;goto Again;};observe(x);", "bc"},
		{"lateEntry", "goto Start;Step:observe(x);return;Start:x=c;goto Step;", "c"},
		{"recordBranch", "v.val=a;if(n>0){v.val=b;goto End;};v.val=c;End:observe(v.val);", "bc"},
		{"recordLoop", "v.val=a;Again:if(n>0){v.val=b;n--;goto Again;};observe(v.val);", "ab"},
		{"recordKill", "v.val=a;if(n>0){v.val=b;goto End;};v.val=c;End:v.val=a;observe(v.val);", "a"},
		{"recordOther", "v.val=a;if(n>0){v.alt=b;goto End;};v.val=c;End:observe(v.val);", "ac"},
		{"indexedOther", "v[0]=a;if(n>0){v[1]=b;goto End;};v[0]=c;End:observe(v[0]);", "ac"},
		{"indexedLoop", "v[0]=a;Again:if(n>0){v[0]=b;n--;goto Again;};observe(v[0]);", "ab"},
		{"indexed", "v[0]=a;if(n>0){v[0]=b;goto End;};v[0]=c;End:observe(v[0]);", "bc"},
	} {
		for _, lang := range []ssaconfig.Language{ssaconfig.GO, ssaconfig.C, ssaconfig.CPP} {
			for _, source := range []string{"a", "b", "c"} {
				t.Run(lang.String()+"/"+tc.name+"/"+source, func(t *testing.T) {
					args := strings.NewReplacer("a", "3", "b", "4", "c", "5").Replace(strings.ReplaceAll("a,b,c", source, "origin()"))
					head, body, tail := "int origin(void){return 8;}\nvoid observe(int i){}\nvoid route(int n,int a,int b,int c){\n", tc.body, "\n}\nvoid run(int n){route(n,"+args+");}\n"
					decl := "int x=a;"
					if strings.HasPrefix(tc.name, "indexed") {
						decl = "int v[2]={0,1};"
					} else if strings.HasPrefix(tc.name, "record") {
						decl = "struct Pair { int val,alt; } v={0,1};"
					}
					if lang == ssaconfig.GO {
						head = "package main\nfunc origin()int{return 8}\nfunc observe(i int){}\nfunc route(n,a,b,c int){\n"
						tail = "\n}\nfunc run(n int){route(n," + args + ")}\n"
						decl = "x:=a;"
						if strings.HasPrefix(tc.name, "indexed") {
							decl = "v:=[2]int{0,1};"
						} else if strings.HasPrefix(tc.name, "record") {
							decl = "v:=struct{val,alt int}{0,1};"
						}
						body = strings.NewReplacer("int x=b", "x:=b", "(void)x", "_=x").Replace(body)
					}
					flow.CheckQueries(t, lang, "demo"+lang.GetFileExt(), head+decl+"\n"+body+tail, strings.Contains(tc.reach, source), flow.Backward, flow.Forward)
				})
			}
		}
	}
}

// Field writes reached from one predecessor must not redefine the value
// supplied by the caller on the other predecessors. The source is rotated
// through the incoming field, the write and a disjoint sibling.
func TestFormalMemberPredecessors(t *testing.T) {
	const callee = `package demo
type Pair struct { X,Y int }
type Box struct { Item Pair }
func observe(int){}
func update(n int, a TYPE, v int){
 BODY
 observe(a.Item.X)
}
`
	const caller = `package demo
func origin()int{return 7}
func route(n int){
 p,q,r:=P,Q,R
 update(n,ADDR Box{Item:Pair{X:p,Y:r}},q)
}
`
	for _, tc := range []struct{ name, stmt, seen string }{
		{"branch", "if n>0{a.Item.X=v}", "PQ"},
		{"readBeforeWrite", "if a.Item.X==n{a.Item.X=v}", "PQ"},
		{"returned", "if n>0{a.Item.X=v;return}", "P"},
		{"bypass", "if n>0{goto End};a.Item.X=v;End:", "PQ"},
		{"overwrite", "if n>0{a.Item.X=v};a.Item.X=22", ""},
		{"exhaustive", "if n>0{a.Item.X=v}else{a.Item.X=3}", "Q"},
	} {
		for _, sig := range []struct{ name, typ, addr string }{{"value", "Box", ""}, {"pointer", "*Box", "&"}} {
			for _, source := range []string{"P", "Q", "R"} {
				t.Run(tc.name+"/"+sig.name+"/"+source, func(t *testing.T) {
					args := strings.NewReplacer("P", "11", "Q", "12", "R", "13").Replace(strings.Replace("P,Q,R", source, "origin()", 1))
					files := map[string]string{
						"go.mod":    "module example.org/demo\n\ngo 1.22\n",
						"caller.go": strings.NewReplacer("P,Q,R", args, "ADDR", sig.addr).Replace(caller),
						"record.go": strings.NewReplacer("TYPE", sig.typ, "BODY", tc.stmt).Replace(callee),
					}
					flow.CheckFiles(t, ssaconfig.GO, files, strings.Contains(tc.seen, source), flow.Backward, flow.Forward)
				})
			}
		}
	}
}
