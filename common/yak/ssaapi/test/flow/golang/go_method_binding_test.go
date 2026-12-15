package golang_test

import (
	"fmt"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
	"strings"
	"testing"
)

func TestGoMethodBindings(t *testing.T) {
	for _, tc := range []struct{ name, call string }{
		{"direct", "observe(a.Select(z))"},
		{"method expression", "read:=Payload.Select;observe(read(a,z))"},
		{"pointer expression", "read:=(*Payload).Select;observe(read(&a,z))"},
		{"stored", "read:=a.Select;_=b.Select(0);observe(read(z))"},
		{"field", "h:=Holder{a.Select};observe(h.Read(z))"},
		{"callback", "apply:=func(read func(int)int,in int)int{return read(in)};observe(apply(a.Select,z))"},
	} {
		for _, ret := range []string{"p.n", "arg"} {
			for _, src := range []string{"field", "arg"} {
				t.Run(tc.name+"/"+ret+"/"+src, func(t *testing.T) {
					typ := "Payload"
					if tc.name == "pointer expression" {
						typ = "*Payload"
					}
					a, z := "origin()", "4"
					if src == "arg" {
						a, z = z, a
					}
					files := map[string]string{
						"types.go": fmt.Sprintf(`package sample
 type Payload struct{n int}
 type Holder struct{Read func(int)int}
 func(p %s) Select(arg int)int{return %s}
 func origin()int{return 7}
 func observe(n int){}`, typ, ret),
						"use.go": fmt.Sprintf(`package sample
 func run(){a:=Payload{%s};b:=Payload{2};_=b;z:=%s;%s}`, a, z, tc.call),
					}
					flow.CheckFiles(t, ssaconfig.GO, files, (src == "arg") == (ret == "arg"), flow.Backward, flow.Forward)
				})
			}
		}
	}
}

func TestGoSeparatePackageAndMethodNames(t *testing.T) {
	for _, members := range []string{
		"type I interface{Select()int}",
		"type I interface{Select(a int)int}; type J interface{Select()int}",
		"type T struct{}; func (T) Select(n int)int{return 3}",
	} {
		for _, result := range []string{"n", "3"} {
			t.Run(members+"/"+result, func(t *testing.T) {
				code := strings.Replace(`package sample
 func origin()int{return 6}
 func observe(v int){}
 func Select(n int)int{return RESULT}
 func run(){observe(Select(origin()))}`, "RESULT", result, 1)
				flow.CheckFiles(t, ssaconfig.GO, map[string]string{"a.go": "package sample\n" + members, "b.go": code}, result == "n", flow.Backward, flow.Forward)
			})
		}
	}
}

// Go method values save the receiver at selection. A pointer receiver
// refers to the cell and reads its fields at invocation.
func TestGoBoundReceiverWrite(t *testing.T) {
	for _, c := range []struct{ name, selectMethod, invoke string }{
		{"local", "read:=p.Select", "read(0)"},
		{"aliased", "q:=&p;read:=q.Select", "read(0)"},
		{"field", "h:=Holder{p.Select}", "h.Read(0)"},
		{"callback", "read:=p.Select;apply:=func(f func(int)int)int{return f(0)}", "apply(read)"},
	} {
		for _, ptr := range []bool{true, false} {
			for _, write := range []string{"p.n=NEXT", "p=Payload{NEXT}"} {
				for _, before := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/pointer=%t/%s/before=%t", c.name, ptr, write, before), func(t *testing.T) {
						old, next := "2", "origin()"
						if before {
							old, next = next, old
						}
						receiver := "Payload"
						if ptr {
							receiver = "*Payload"
						}
						files := map[string]string{
							"main.go": fmt.Sprintf(`package sample
 func origin()int{return 7}
 func observe(n int){}
 func run(){ p:=Payload{%s};%s;%s;observe(%s) }`, old, c.selectMethod, strings.Replace(write, "NEXT", next, 1), c.invoke),
							"types.go": fmt.Sprintf(`package sample
 type Payload struct{n int}
 type Holder struct{Read func(int)int}
 func(p %s) Select(arg int)int{return p.n}`, receiver),
						}
						flow.CheckFiles(t, ssaconfig.GO, files, before != ptr, flow.Backward, flow.Forward)
					})
				}
			}
		}
	}
}
