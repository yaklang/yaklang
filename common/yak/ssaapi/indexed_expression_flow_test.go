package ssaapi_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Vary which element contains the source. An absent sink or tracing
// all elements is not a successful projection.
func TestComputedElementOperands(t *testing.T) {
	for _, tc := range []struct {
		lang  ssaconfig.Language
		code  string
		reads []string
	}{
		{ssaconfig.GO, `package demo
func origin()int{return 2}
func observe(x int){}
func ident[T any](x T)T{return x}
func f(){
 v:=[]int{LEFT,RIGHT}
 i:=0
 _=i
 BODY
}`, []string{"observe(v[i])", "observe(ident[int](v[i]))", "j:=i; observe(v[j])", "v[i]=v[0]; observe(v[0])"}},
		{ssaconfig.CSHARP, `class Test {
 static int origin(){return 2;}
 static void observe(int x){}
 static void F(){
 int[] v=new int[]{LEFT,RIGHT};
 BODY
 }
}`, []string{"observe(v[2-2]);", "observe(v[1*0]);", "observe(v[(1+2)-3]);", "int i=1; observe(v[i-1]);"}},
		{ssaconfig.CPP, `int origin(){return 2;}
void observe(int x){}
int pick(int x,int y){return x;}
void demo(){
 int v[]={LEFT,RIGHT};
 BODY
}`, []string{"observe(pick(v[0],v[1]));", "observe(pick(v[1-1],v[0+1]));", "int i=0; observe(pick(v[i],v[1]));"}},
	} {
		for _, body := range tc.reads {
			for _, source := range []string{"LEFT", "RIGHT"} {
				t.Run(tc.lang.String()+"/"+body+"/"+source, func(t *testing.T) {
					code := strings.ReplaceAll(tc.code, source, "origin()")
					code = strings.NewReplacer("LEFT", "4", "RIGHT", "7", "BODY", body).Replace(code)
					checkObservedQueries(t, tc.lang, "sample"+tc.lang.GetFileExt(), code, source == "LEFT", observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestGenericOrSubscript(t *testing.T) {
	for _, src := range []string{"LEFT", "RIGHT"} {
		t.Run(src, func(t *testing.T) {
			files := map[string]string{"ops.go": `package demo
func origin()int{return 3}
func observe(x int){}
func id[T any](x T) T {return x}`}
			const code = `package demo
func test(){
 a:=[]int{4,7}
 n:=1
 a[n]=RIGHT
 a[0]=LEFT
 observe(id[int](a[n]))
}`
			files["use.go"] = strings.NewReplacer("LEFT", "2", "RIGHT", "5").Replace(strings.ReplaceAll(code, src, "origin()"))
			checkObservedFiles(t, ssaconfig.GO, files, src == "RIGHT", observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestSelectorIndexArgument(t *testing.T) {
	const code = `package demo
type records struct{items map[string]int}
func (r *records) fetch(key string)int {return r.items[key]}
func origin()int{return 4}
func observe(v int){}
func demo(){
 r:=&records{items:map[string]int{"x":origin(),"y":2}}
 observe(r.fetch("KEY"))
}`
	for _, key := range []string{"x", "y"} {
		t.Run(key, func(t *testing.T) {
			checkObservedQueries(t, ssaconfig.GO, "sample.go", strings.Replace(code, "KEY", key, 1), key == "x", observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestAddressOperandOnce(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"p:=&box{value:origin()}; observe(p.value)", true},
		{"p:=&box{value:origin(),other:3}; observe(p.other)", false},
		{"p:=&(box{value:origin()}); observe(p.value)", true},
		{"p:=&[2]int{7,origin()}; observe(p[1])", true},
		{"p:=&[2]int{7,origin()}; observe(p[0])", false},
		{"x:=origin(); p:=&(x); observe(*p)", true},
	} {
		t.Run(tc.body, func(t *testing.T) {
			code := `package demo
type box struct{value,other int}
func origin()int{return 6}
func observe(x int){}
func sample(){` + tc.body + "}"
			checkObservedQueries(t, ssaconfig.GO, "test.go", code, tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestGoQualifiedSubscript(t *testing.T) {
	// The Go grammar may also parse a single selector as a type argument.
	// Exercise both interpretations in the same call expression.
	const template = `package main
import pos "example.org/test/positions"
type choice struct { Key int }
func origin() int {return 7}
func observe(x int) {}
func ident[T any](x T) T {return x}
func run(){
 _=pos.Key
 nums:=CONTAINER{0:LEFT,1:RIGHT}
 BODY
}
`
	for _, tc := range []struct {
		name, container, body, selected string
	}{
		{"imported", "[2]int", "observe(ident[int](nums[pos.Key]))", "RIGHT"},
		{"shadow", "[]int", "pos:=choice{Key:0}; observe(ident[int](nums[pos.Key]))", "LEFT"},
		{"pointer", "map[int]int", "p:=&choice{Key:1}; observe(nums[p.Key])", "RIGHT"},
		{"write", "[2]int", "nums[pos.Key]=5; observe(nums[0])", "LEFT"},
		{"overwrite", "map[int]int", "nums[pos.Key]=4; observe(nums[pos.Key])", ""},
		{"writeThrough", "[]int", "p:=choice{Key:0}; nums[p.Key]=nums[pos.Key]; observe(nums[0])", "RIGHT"},
	} {
		for _, source := range []string{"LEFT", "RIGHT"} {
			t.Run(tc.name+"/"+source, func(t *testing.T) {
				code := strings.NewReplacer("CONTAINER", tc.container, "BODY", tc.body).Replace(template)
				code = strings.NewReplacer("LEFT", "2", "RIGHT", "3").Replace(strings.ReplaceAll(code, source, "origin()"))
				files := map[string]string{
					"go.mod":            "module example.org/test\n\ngo 1.22\n",
					"positions/keys.go": "package positions\nconst Key=1\n",
					"use.go":            code,
				}
				checkObservedFiles(t, ssaconfig.GO, files, source == tc.selected, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestGoConstSpecOrdinals(t *testing.T) {
	const code = `package main
func origin()int{return 5}
func observe(i int){}
func use(){
 LOCAL
 values:=map[int]int{0:OTHER,INDEX:SELECTED}
 observe(values[KEY])
}
`
	for _, tc := range []struct{ name, decl, key, index string }{
		{"explicit", "first=4; choice=iota", "choice", "1"},
		{"implicit", "_ = iota; _; choice", "choice", "2"},
		{"shift", "one=1<<iota;two;choice", "choice", "4"},
		{"list", "a,b=iota,iota+1;c,choice", "choice", "2"},
		{"override", "a=iota;b=5; choice", "choice", "5"},
		{"shadow", "iota=3;choice=iota", "choice", "3"},
	} {
		for _, scope := range []string{"local", "otherFile"} {
			for _, source := range []string{"SELECTED", "OTHER"} {
				t.Run(tc.name+"/"+scope+"/"+source, func(t *testing.T) {
					files := make(map[string]string)
					decl := "const (" + tc.decl + ")"
					if scope == "otherFile" {
						files["const.go"] = "package main\n" + decl + "\n"
						decl = ""
					}
					body := strings.NewReplacer("INDEX", tc.index, "KEY", tc.key, "LOCAL", decl).Replace(code)
					files["use.go"] = strings.NewReplacer("OTHER", "7", "SELECTED", "8").Replace(strings.ReplaceAll(body, source, "origin()"))
					checkObservedFiles(t, ssaconfig.GO, files, source == "SELECTED", observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}
