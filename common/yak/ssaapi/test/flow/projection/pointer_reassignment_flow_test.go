package projection_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestPointerPlaceAfterReassignment(t *testing.T) {
	for _, tt := range []struct {
		lang                 ssaconfig.Language
		file, program, local string
	}{
		{ssaconfig.C, "sample.c", `int origin(void){return 42;}
void observe(int v){}
void sample(void){int x=INITIAL; BEFORE int *p=&x; AFTER { INNER observe(*p); } }`, "int x=3;"},
		{ssaconfig.CPP, "sample.cpp", `int origin(){return 42;}
void observe(int v){}
void sample(){int x=INITIAL; BEFORE int *p=&x; AFTER { INNER observe(*p); } }`, "int x=3;"},
		{ssaconfig.GO, "sample.go", `package demo
func origin() int {return 42}
func observe(v int) {}
func sample(){ x:=INITIAL; BEFORE p:=&x; AFTER { INNER observe(*p) } }`, "x:=3; _=x;"},
		{ssaconfig.RUST, "lib.rs", `fn origin()->i32{42}
fn observe(v:i32){}
fn sample(){let mut x=INITIAL; BEFORE let p=&raw mut x; unsafe { AFTER { INNER observe(*p); } } }`, "let mut x=3;"},
	} {
		for _, want := range []bool{true, false} {
			initial, next := "origin()", "8"
			if want {
				initial, next = next, initial
			}
			for _, mode := range []struct{ name, before, after, inner string }{
				{"direct", "", "x=NEXT;", ""},
				{"shadow", "", "x=NEXT;", tt.local},
				{"again", "", "x=4; x=NEXT;", ""},
				{"prior", "x=4; x=INITIAL;", "x=NEXT;", ""},
				{"indirect", "", "*p=NEXT;", ""},
				{"inside", "", "", tt.local + " *p=NEXT;"},
				{"local-overwrite", "", "", tt.local + " *p=NEXT; x=11;"},
				{"local-first", "", "", tt.local + " x=11; *p=NEXT;"},
				{"nested", "", "x=NEXT;", tt.local + " { x=11; };"},
				{"old-pointer", "", "x=4; *p=NEXT;", ""},
				{"overwrite-store", "", "*p=4; x=NEXT;", ""},
			} {
				code := strings.NewReplacer("BEFORE", mode.before, "AFTER", mode.after, "INNER", mode.inner).Replace(tt.program)
				if mode.before != "" {
					code = strings.Replace(code, "INITIAL", "1", 1)
				}
				code = strings.NewReplacer("INITIAL", initial, "NEXT", next).Replace(code)
				t.Run(tt.lang.String()+"/"+mode.name+"/"+next, func(t *testing.T) {
					flow.CheckQueries(t, tt.lang, tt.file, code, want, flow.Backward, flow.Forward)
				})
			}
		}
	}
}
