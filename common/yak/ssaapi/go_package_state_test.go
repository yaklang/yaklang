package ssaapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestGoMutablePackage(t *testing.T) {
	const prelude = `package main
func origin() int { return 9 }
func observe(x int) {}
`
	const scalar = `
var slot = 3
func save(v int){ slot = v }
func load() int { return slot }
`
	const record = `
type Item struct { Value, Count int }
var slot Item
func save(n int){ slot.Value = n }
func load() int { return slot.Value }
`
	for _, tc := range []struct{ name, lib, body string }{
		{"write", scalar, "save(B); save(A); observe(load())"},
		{"old", scalar, "save(A); old:=load(); save(B); observe(old)"},
		{"init", scalar + "func init(){save(A)}", "observe(load()); save(B)"},
		{"shadow", scalar + "func show(slot int){ observe(load()) }", "save(A); show(B)"},
		{"enter", scalar + "func relay(v int){ save(v) }", "slot:=B; _=slot; relay(A); observe(load())"},
		{"callback", scalar + "func apply(f func(int), v int){ f(v) }", "save(B); apply(save,A); observe(load())"},
		{"branch", scalar + "func update(v int,ok bool){if ok {save(v)}}", "save(A); update(B,false); observe(load())"},
		{"branch-taken", scalar + "func update(v int,ok bool){if ok {save(v)}}", "save(B); update(A,true); observe(load())"},
		{"recursive", scalar + "func put(v int,ok bool){if ok { save(v) }else{ put(v,true) }}", "save(B); put(A,false); observe(load())"},
		{"return", scalar + "func swap(v int) int {old:=slot;save(v);return old}", "save(A); observe(swap(B))"},
		{"field", record, "save(A); slot.Count=B; observe(load())"},
		{"address", record, "p:=&slot; p.Value=A; slot.Count=B; observe(load())"},
		{"copy", record, "save(A); x:=slot; save(B); observe(x.Value)"},
		{"replace", record, "save(B); slot=Item{Value:A}; observe(load())"},
		{"field-load", `type Item struct{ N int }
func wrap(v int) Item { return Item{v} }
var source = wrap(A)
`, "x:=Item{N:source.N}; source.N=B; observe(x.N)"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				x, y := "origin()", "7"
				if !want {
					x, y = y, x
				}
				subst := strings.NewReplacer("A", x, "B", y)
				checkObservedFiles(t, ssaconfig.GO, map[string]string{
					"decl.go": prelude + subst.Replace(tc.lib),
					"main.go": "package main\nfunc main(){" + subst.Replace(tc.body) + "}",
				}, want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestGoMutablePackageRecords(t *testing.T) {
	for _, addr := range []bool{false, true} {
		pointer, ref := "", ""
		if addr {
			pointer, ref = "*", "&"
		}
		for _, mode := range []string{"leaf", "replace", "alias"} {
			for _, want := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/pointer=%t/%t", mode, addr, want), func(t *testing.T) {
					x, y := "origin()", "7"
					if !want {
						x, y = y, x
					}
					body := fmt.Sprintf("send(Box{%sPair{%s,%s}})", ref, x, y)
					switch mode {
					case "replace":
						body = fmt.Sprintf("send(Box{%sPair{%s,1}});send(Box{%sPair{%s,1}})", ref, y, ref, x)
					case "alias":
						if addr {
							x, y = y, x
						}
						body = fmt.Sprintf("a:=Box{%sPair{%s,1}};send(a);a.Inner.X=%s", ref, x, y)
					}
					src := fmt.Sprintf(`package main
type Pair struct{ X,Y int }
type Box struct{ Inner %sPair }
var current Box
func origin() int {return 9}
func observe(n int){}
func send(a Box){b:=a;current=b}
func read() int{return current.Inner.X}
func main(){ %s; observe(read()) }
`, pointer, body)
					checkObservedFiles(t, ssaconfig.GO, map[string]string{"main.go": src}, want, observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestGoMutablePackageImport(t *testing.T) {
	for _, kind := range []string{"direct", "wrapper", "callback"} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", kind, want), func(t *testing.T) {
				x, y := "origin()", "7"
				if !want {
					x, y = y, x
				}
				save := map[string]string{"direct": "cache.Store", "wrapper": "relay", "callback": "apply"}[kind]
				code := fmt.Sprintf(`package main
import "demo.local/unit/cache"
import "demo.local/unit/state"
func origin() int{return 9}
func observe(n int){}
func relay(n int){cache.Store(n)}
func apply(n int){invoke(cache.Store,n)}
func invoke(f func(int),v int){f(v)}
func main(){%s(%s);state.Store(%s);observe(cache.Load())}
`, save, x, y)
				files := map[string]string{"go.mod": "module demo.local/unit\n\ngo 1.20\n", "main.go": code}
				for _, pkg := range []string{"cache", "state"} {
					files[pkg+"/state.go"] = "package " + pkg + "\nvar slot=0\n"
					files[pkg+"/api.go"] = "package " + pkg + "\nfunc Store(v int){slot=v}\nfunc Load()int{return slot}\n"
				}
				checkObservedFiles(t, ssaconfig.GO, files, want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestGoPackageInputStorage(t *testing.T) {
	checkStoredInstructions(t, ssaconfig.GO, map[string]string{
		"lib.go": `package main
var slot = 3
func save(v int){slot=v}
func load() int{return slot}
`,
		"main.go": `package main
func main(){save(7); _=load(); save(9); _=load()}
`,
	}, func(t *testing.T, p *ssa.Program) {
		seen := map[int64]bool{}
		for _, inst := range ssa.MatchInstructionByOpcodes(context.Background(), p, ssa.SSAOpcodeCall) {
			call, ok := ssa.ToCall(inst)
			require.True(t, ok)
			raw, _ := call.GetValueById(call.Method)
			fn, ok := ssa.ToFunction(raw)
			if !ok || fn.GetName() != "load" {
				continue
			}
			require.Empty(t, fn.FreeValues)
			require.Empty(t, fn.Params)
			require.Empty(t, call.Args)
			require.Len(t, fn.PackageInputs, 1)
			for name, id := range fn.PackageInputs {
				input, ok := fn.GetValueById(id)
				require.True(t, ok)
				param, ok := ssa.ToParameter(input)
				require.True(t, ok)
				require.True(t, param.IsPackageInput())
				require.False(t, param.IsFreeValue)
				require.Equal(t, name, param.GetName())
				actual := call.Binding[name]
				require.Positive(t, actual)
				requireOperandEdge(t, p, actual, call)
				seen[actual] = true
			}
		}
		require.Len(t, seen, 2)
	})
}

// Both directories expose a package named storage, with the same variable
// and method names. Import paths determine the storage identity.
func TestGoMutablePackageIdentity(t *testing.T) {
	for _, paths := range [][2]string{{"one/storage", "two/storage"}, {"v1", "v2"}, {"one/api", "two/state"}} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", paths[0], want), func(t *testing.T) {
				x, y := "origin()", "7"
				if !want {
					x, y = y, x
				}
				files := map[string]string{"go.mod": "module demo.local/unit\n\ngo 1.20\n",
					"main.go": fmt.Sprintf(`package main
import "demo.local/unit/%s"
import alt "demo.local/unit/%s"
func origin() int{return 9}
func observe(n int){}
func main(){save(%s);alt.Store(%s);observe(storage.Read())}
`, paths[0], paths[1], x, y),
					"helper.go": fmt.Sprintf("package main\nimport s \"demo.local/unit/%s\"\nfunc save(n int){s.Store(n)}", paths[0]),
				}
				for _, dir := range paths {
					files[dir+"/decl.go"] = "package storage\nvar slot = 1"
					files[dir+"/access.go"] = "package storage\nfunc Store(n int){slot=n}\nfunc Read()int{return slot}"
				}
				checkObservedFiles(t, ssaconfig.GO, files, want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestGoMutablePackageNestedWrites(t *testing.T) {
	for _, ptr := range []bool{true, false} {
		field, addr := "", ""
		if ptr {
			field, addr = "*", "&"
		}
		for _, kind := range []string{"direct", "callback", "replace"} {
			for _, want := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/pointer=%t/%t", kind, ptr, want), func(t *testing.T) {
					x, y := "origin()", "7"
					if !want {
						x, y = y, x
					}
					body := fmt.Sprintf("store(%s); n:=read(); store(%s); observe(n)", x, y)
					switch kind {
					case "callback":
						body = fmt.Sprintf("store(%s); apply(store,%s); observe(read())", y, x)
					case "replace":
						body = fmt.Sprintf("store(%s); state=Box{%sPair{X:%s}}; observe(read())", y, addr, x)
					}
					files := map[string]string{
						"state.go": fmt.Sprintf(`package main
type Pair struct{X,Y int}
type Box struct{P %sPair}
var state=Box{%sPair{}}
func store(n int){state.P.X=n}
func read()int{return state.P.X}
func apply(f func(int),n int){f(n)}
`, field, addr),
						"main.go": "package main\nfunc origin()int{return 9}\nfunc observe(n int){}\nfunc main(){" + body + "}",
					}
					checkObservedFiles(t, ssaconfig.GO, files, want, observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestGoPackageWritesBetweenBatches(t *testing.T) {
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_UNITS", "1")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_FILES", "1")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_BYTES", "0")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MAX_FILES", "2")
	const prelude = `package shelf
var current = 7
func Load() int {return current}
func Set(v int){current=v}
`
	for _, tc := range []struct{ name, code, call string }{
		{"branch", "if enabled{current=a}else{current=b}", "shelf.Put(x,y,true)"},
		{"other", "if enabled{current=b}else{current=a}", "shelf.Put(x,y,false)"},
		{"forward", "if enabled{Set(a)}else{Set(b)}", "shelf.Put(x,y,true)"},
		{"wrapper", "if enabled{Set(b)}else{Set(a)}", "relay(x,y)"},
		{"store", "if enabled{Set(a)}", "shelf.Set(y);shelf.Put(x,y,true)"},
		{"keep", "if enabled{Set(b)}", "shelf.Set(x);shelf.Put(x,y,false)"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				x, y := "origin()", "7"
				if !want {
					x, y = y, x
				}
				files := map[string]string{
					"go.mod":        "module demo.local/check\n\ngo 1.20\n",
					"shelf/decl.go": prelude,
					"shelf/lib.go":  "package shelf\nfunc Put(a,b int, enabled bool){" + tc.code + "}\n",
					"main.go": fmt.Sprintf(`package main
import "demo.local/check/shelf"
func origin() int{return 11}
func observe(n int){}
func relay(p,q int){shelf.Put(p,q,false)}
func main(){x,y:=%s,%s;%s;observe(shelf.Load())}
`, x, y, tc.call),
				}
				checkObservedFiles(t, ssaconfig.GO, files, want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestGoCapturedReceiverFields(t *testing.T) {
	const decl = `package main
func origin() int {return 11}
func observe(v int){}
type Pair struct {x,y int}
type Box struct {read func(int,int) int}
func (p Pair) Left() int {return p.x}
func (p *Pair) Ptr() int {return p.x}
func (p Pair) Pick(a,b int) int {return a}
func (p *Pair) Read(a int) int {return a}
func first(a,b int) int {return a}
func last(a,b int) int {return b}
`
	for _, tc := range []struct{ name, stmt string }{
		{"promoted", "m:=(*Pair).Left;f:=func()int{return m(&p)};observe(f())"},
		{"nested", "f:=func()int{m:=(*Pair).Left;g:=func()int{return m(&p)};return g()};observe(f())"},
		{"nestedArg", "f:=func()int{m:=(*Pair).Read;g:=func()int{return m(&p,x)};return g()};observe(f())"},
		{"nestedValue", "f:=func()int{m:=p.Ptr;g:=func()int{return m()};return g()};observe(f())"},
		{"throughAddress", "a:=&p;m:=a.Left;a.x=y;observe(m())"},
		{"cell", "m:=q.Ptr;q=p;observe(m())"},
		{"pointerValue", "a:=&p;m:=a.Ptr;a=&q;observe(m())"},
		{"snapshot", "f:=p.Left;p.x=y;observe(f())"},
		{"reassign", "f:=p.Left;p=q;observe(f())"},
		{"pointer", "f:=q.Ptr;q.x=x;observe(f())"},
		{"selected", "f:=q.Ptr;if true{f=p.Ptr};observe(f())"},
		{"retained", "f:=p.Ptr;if false{f=q.Ptr};observe(f())"},
		{"field", "z:=Box{read:first};old:=z.read;z.read=last;f:=func()int{return old(x,y)};observe(f())"},
		{"indirect", "z:=Box{read:first};m:=z.read;f:=func()int{return m(x,y)};observe(f())"},
		{"expression", "m:=Pair.Pick;f:=func()int{return m(p,x,y)};observe(f())"},
		{"address", "m:=(*Pair).Read;f:=func()int{return m(&p,x)};observe(f())"},
		{"bound", "z:=Box{read:p.Pick};f:=func()int{return z.read(x,y)};observe(f())"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				x, y := "origin()", "7"
				if !want {
					x, y = y, x
				}
				files := map[string]string{
					"decl.go": decl,
					"main.go": fmt.Sprintf("package main\nfunc main(){x,y:=%s,%s;p:=Pair{x,y};q:=Pair{y,x};_=p;_=q;%s}\n", x, y, tc.stmt),
				}
				checkObservedFiles(t, ssaconfig.GO, files, want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}
