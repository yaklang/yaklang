package ssaapi_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestArrayPointerProjections(t *testing.T) {
	for _, lang := range []ssaconfig.Language{ssaconfig.C, ssaconfig.CPP} {
		for _, place := range []string{"*(a+2)", "*(2+a)", "*(q-1)", "p[1]", "*(p+2-1)", "*(&a[2])"} {
			for _, test := range []struct {
				tail, read string
				want       bool
			}{
				{"", "a[2]", true}, {"a[1]=6;", "*(p+1)", true}, {"", "a[3]", false}, {"a[2]=7;", "a[2]", false},
			} {
				t.Run(lang.String()+"/"+place+"/"+test.tail+test.read, func(t *testing.T) {
					code := `int origin(void){return 3;}
void observe(int x){(void)x;}
void route(void){
 int a[4]={1,2,3,4};
 int *p=&a[1];
 int *q=a+3;
 ` + place + "=origin();" + test.tail + "observe(" + test.read + ");}"
					checkObservedQueries(t, lang, "route"+lang.GetFileExt(), code, test.want, observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestIndependentAggregateSnapshots(t *testing.T) {
	for _, lang := range []ssaconfig.Language{ssaconfig.C, ssaconfig.CPP} {
		for _, shape := range []struct{ decl, field, sibling string }{
			{"Pair a; a.x=5; a.y=9; Pair b=a;", ".x", ".y"},
			{"Pair a={1,2};Pair *p=&a;Pair b=*p;", ".x", ".y"},
			{"Outer a={{1,2},3};Outer b=a;", ".item.x", ".item.y"},
		} {
			for _, read := range []string{"a" + shape.field, "a" + shape.sibling, "b" + shape.field, "b" + shape.sibling} {
				t.Run(lang.String()+"/"+shape.decl+"/"+read, func(t *testing.T) {
					code := `typedef struct Pair {int x,y;} Pair;
typedef struct Outer {Pair item;int tag;} Outer;
int origin(void){return 7;}
void observe(int x){(void)x;}
void route(void){` + shape.decl + "a" + shape.field + "=origin();observe(" + read + ");}"
					checkObservedQueries(t, lang, "route"+lang.GetFileExt(), code, read == "a"+shape.field, observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestUnionIntegerStorage(t *testing.T) {
	for _, decl := range []string{
		"union W{int a,b;unsigned int c;};union W x,y;",
		"union {int a,b;unsigned c;} x,y;",
		"typedef union W{int a,b;unsigned int c;} W;W x;W y;",
	} {
		for _, tc := range []struct {
			tail, read string
			want       bool
		}{
			{"", "x.b", true}, {"", "x.c", true}, {"x.b=14;", "x.a", false}, {"", "y.b", false},
		} {
			t.Run(decl+"/"+tc.tail+tc.read, func(t *testing.T) {
				code := `int origin(void){return 9;}
void observe(int x){(void)x;}
void route(void){` + decl + "y.b=5;x.a=origin();" + tc.tail + "observe((int)" + tc.read + ");}"
				checkObservedQueries(t, ssaconfig.C, "union.c", code, tc.want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestBlockTypedefLifetime(t *testing.T) {
	for _, inner := range []string{"typedef union W{int a,b;} Local;", "typedef union {int a,b;} Local;"} {
		for _, inside := range []bool{false, true} {
			code := `typedef struct R{int a,b;} Local;
int origin(void){return 7;}
void observe(int x){(void)x;}
void route(void){`
			use := "Local val;val.b=4;val.a=origin();observe(val.b);"
			if inside {
				code += "{" + inner + use + "}"
			} else {
				code += "{" + inner + "}" + use
			}
			checkObservedQueries(t, ssaconfig.C, "local.c", code+"}", inside, observedFlowQuery, forwardObservedQuery)
		}
	}
}
