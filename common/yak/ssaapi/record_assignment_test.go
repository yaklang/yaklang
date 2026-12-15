package ssaapi_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestGoRecordAssignment(t *testing.T) {
	const decl = `package main
 type Pair struct { X, Y int }
 type Box struct { Inner Pair }
 type Record struct { Part Box }
 func origin() int { return 53 }
 func observe(v int) {}
 func makeRecord(x int) Record { return Record{Part:Box{Inner:Pair{X:x,Y:1}}} }
 `
	for _, source := range []string{"call", "parameter", "local"} {
		for _, assign := range []string{"b := a", "var b = a", "var b Record; b = a"} {
			for _, tc := range []struct {
				write, read string
				want        bool
			}{
				{"a.Part.Inner.X=7", "b.Part.Inner.X", true},
				{"b.Part.Inner.X=7", "a.Part.Inner.X", true},
				{"b.Part.Inner.X=7", "b.Part.Inner.X", false},
				{"c:=b.Part; b.Part.Inner.X=7", "c.Inner.X", true},
				{"c:=b.Part; b.Part.Inner.X=7", "c.Inner.Y", false},
			} {
				t.Run(strings.Join([]string{source, assign, tc.write, tc.read}, "/"), func(t *testing.T) {
					init := "func main(){a:=makeRecord(origin());"
					switch source {
					case "parameter":
						init = "func main(){use(Record{Box{Pair{origin(),1}}})}\nfunc use(a Record){"
					case "local":
						init = "func main(){a:=Record{Box{Pair{origin(),1}}};"
					}
					body := "package main\n" + init + assign + ";_=b;" + tc.write + ";observe(" + tc.read + ")}\n"
					checkObservedFiles(t, ssaconfig.GO, map[string]string{"types.go": decl, "main.go": body}, tc.want, observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestGoRecordPointerWrites(t *testing.T) {
	for _, tc := range []struct {
		field, param, actual, item string
		shared                     bool
	}{
		{"Pair", "Record", "v", "Pair", false},
		{"Pair", "*Record", "&v", "Pair", true},
		{"*Pair", "Record", "v", "&Pair", true},
		{"Ref", "Record", "v", "&Pair", true},
		{"*Pair", "*Record", "&v", "&Pair", true},
	} {
		for _, active := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%s/%t", tc.field, tc.param, active), func(t *testing.T) {
				initial, write := "origin()", "3"
				if active {
					initial, write = write, initial
				}
				src := fmt.Sprintf(`package main
        type Pair struct{X int}
        type Ref = *Pair
        type Record struct { Inner %s }
        func observe(x int) {}
        func origin() int {return 2}
        func set(r %s){r.Inner.X=%s}
        func main(){ v:=Record{Inner:%s{%s}};set(%s);observe(v.Inner.X) }`, tc.field, tc.param, write, tc.item, initial, tc.actual)
				checkObservedQueries(t, ssaconfig.GO, "main.go", src, tc.shared == active, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestGoRecordCopyEscapes(t *testing.T) {
	for _, route := range []string{"return b", "publish=b", "relay(b)"} {
		for _, pointer := range []bool{true, false} {
			for _, read := range []string{"X", "Y"} {
				t.Run(fmt.Sprintf("%s/%t/%s", route, pointer, read), func(t *testing.T) {
					field, lit := "Pair", "Pair"
					if pointer {
						field, lit = "*Pair", "&Pair"
					}
					result, main := " Record", "v:=send(Record{"+lit+"{origin(),2}});observe(v.Inner."+read+")"
					extra := ""
					switch route {
					case "publish=b":
						result = ""
						extra = "var publish Record"
						main = "send(Record{" + lit + "{origin(),2}});observe(publish.Inner." + read + ")"
					case "relay(b)":
						result = ""
						extra = "func relay(x Record){observe(x.Inner." + read + ")}"
						main = "send(Record{" + lit + "{origin(),2}})"
					}
					src := fmt.Sprintf(`package main
           type Pair struct { X,Y int }
           type Record struct { Inner %s }
           func origin()int{return 4}
           func observe(x int){}
           %s
           func send(a Record)%s{b:=a;%s}
           func main(){%s}
          `, field, extra, result, route, main)
					checkObservedQueries(t, ssaconfig.GO, "example.go", src, read == "X", observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestReturnedAggregateInstances(t *testing.T) {
	for _, lang := range []ssaconfig.Language{ssaconfig.C, ssaconfig.CPP} {
		for _, factory := range []string{"makePair", "wrap", "copy"} {
			for _, read := range []string{"one.a", "one.b", "two.a"} {
				t.Run(lang.String()+"/"+factory+"/"+read, func(t *testing.T) {
					arg := "(origin(),3)"
					if factory == "copy" {
						arg = "(makePair" + arg + ")"
					}
					code := `typedef struct Pair {int a,b;} Pair;
       int origin(void){return 2;}
       void observe(int n){(void)n;}
       Pair makePair(int first,int second){ Pair v={first*2+1,second+1};return v; }
       Pair wrap(int a,int b){return makePair(a,b);}
       Pair copy(Pair item){ return item; }
       int main(void){Pair one=` + factory + arg + `;Pair two=makePair(4,5);observe(` + read + `);return 0;}`
					checkObservedQueries(t, lang, "main"+lang.GetFileExt(), code, read == "one.a", observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestRecordReturnStorage(t *testing.T) {
	for _, lang := range []ssaconfig.Language{ssaconfig.C, ssaconfig.CPP} {
		for _, body := range []string{"return x;", "if(x.item.b) return x; return x;", "return x.item.b ? x : x;"} {
			for _, access := range []string{"read", "sibling", "overwrite", "mutate original"} {
				t.Run(lang.String()+"/"+body+"/"+access, func(t *testing.T) {
					end := "observe(y.item.a);"
					switch access {
					case "sibling":
						end = "observe(y.item.b);"
					case "overwrite":
						end = "y.item.a=0;observe(y.item.a);"
					case "mutate original":
						end = "a.item.a=0;observe(y.item.a);"
					}
					code := `typedef struct Pair{int a,b;} Pair;
         typedef struct Box{Pair item;int extra;} Box;
         int origin(void){return 7;}
         void observe(int x){(void)x;}
         Box relay(Box x){` + body + `}
         int main(void){Box a={{origin(),1},9};Box y=relay(a);` + end + `return 0;}`
					checkObservedQueries(t, lang, "main"+lang.GetFileExt(), code, access == "read" || access == "mutate original", observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestForwardingRecordFields(t *testing.T) {
	for _, ext := range []string{".js", ".ts", ".py"} {
		lang := ssaconfig.TS
		if ext == ".py" {
			lang = ssaconfig.PYTHON
		}
		for _, field := range []string{"x", "y"} {
			for _, source := range []string{"first", "second"} {
				t.Run(ext+"/"+source+"/"+field, func(t *testing.T) {
					src := `function origin(){return 4}
function observe(x){}
function pack(n){return {x:n+1,y:6}}
function relay(n){return pack(n)}
function consume(p){observe(p.` + field + `)}
const first=relay(origin());const second=relay(5);consume(` + source + `)`
					if lang == ssaconfig.PYTHON {
						src = `class Pair:
    pass
def origin():
    return 4
def observe(x):
    pass
def pack(n):
    obj=Pair()
    obj.x=n+1
    obj.y=6
    return obj
def relay(n):
    return pack(n)
def consume(p):
    observe(p.` + field + `)
first=relay(origin())
second=relay(5)
consume(` + source + `)
`
					}
					checkObservedQueries(t, lang, "demo"+ext, src, source == "first" && field == "x", observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestStructSnapshotBudget(t *testing.T) {
	// The number of assignments is independent of the number of fields
	// materialized. One leaf read fits even when more than 4096 copies exist.
	for _, n := range []int{32, 1024, 4100} {
		for _, fanout := range []bool{true, false} {
			t.Run(fmt.Sprintf("copies/%d/%t", n, fanout), func(t *testing.T) {
				var src strings.Builder
				src.WriteString("package sample\ntype Cell struct{ X int }\ntype Box struct{ Data Cell }\nfunc read(a Box) int {\nv0:=a\n")
				for i := 1; i < n; i++ {
					parent := i - 1
					if fanout {
						parent = 0
					}
					fmt.Fprintf(&src, "v%d:=v%d\n", i, parent)
					if fanout && i < n-1 {
						fmt.Fprintf(&src, "_=v%d\n", i)
					}
				}
				fmt.Fprintf(&src, "return v%d.Data.X\n}\n", n-1)
				checkSnapshotLimit(t, src.String(), false)
			})
		}
	}
	// Escaping an edited record requires all of its by-value fields.
	// An oversized materialization must still report an incomplete result.
	for _, n := range []int{16, 4100} {
		t.Run(fmt.Sprintf("escape/%d", n), func(t *testing.T) {
			var src strings.Builder
			src.WriteString("package sample\ntype Box struct{ F0")
			for i := 1; i < n; i++ {
				fmt.Fprintf(&src, ",F%d", i)
			}
			src.WriteString(" int }\nfunc read(a Box) Box {b:=a;b.F0=3;return b}\n")
			checkSnapshotLimit(t, src.String(), n > 4096)
		})
	}
}

func checkSnapshotLimit(t *testing.T, src string, limited bool) {
	t.Helper()
	name := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), name)
	defer ssaapi.ProgramCache.Remove(name)
	p, err := ssaapi.Parse(src, ssaapi.WithLanguage(ssaconfig.GO), ssaapi.WithEnableCache(false), ssaapi.WithProgramName(name))
	require.NoError(t, err)
	check := func(p *ssaapi.Program) {
		t.Helper()
		r, err := p.SyntaxFlowWithError(`read as $f`)
		require.NoError(t, err)
		require.NotEmpty(t, r.GetValues("f"))
		require.Equal(t, limited, p.Program.CompileDiagnostics().MemberLimits > 0)
		require.Equal(t, limited, r.IsIncomplete())
	}
	check(p)
	p.Close()
	ssaapi.ProgramCache.Remove(name)
	q, err := ssaapi.FromDatabase(name)
	require.NoError(t, err)
	defer q.Close()
	check(q)
}

func TestGoRecordFieldVersions(t *testing.T) {
	for _, item := range []string{"int", "struct{X int}"} {
		field, init := ".N", "3"
		if item != "int" {
			field += ".X"
			init = "struct{X int}{3}"
		}
		for _, read := range []string{"b", "c", "d", "a"} {
			t.Run(item+"/"+read, func(t *testing.T) {
				src := fmt.Sprintf(`package main
type Pair struct{N %s}
func factory()Pair{return Pair{N:%s}}
func origin()int{return 11}
func observe(n int){}
func main(){
 a:=factory()
 b:=a
 a%s=origin()
 c:=a
 a%s=7
 d:=a
 a%s=9
 _=b;_=c;_=d
 observe(%s%s)
}`, item, init, field, field, field, read, field)
				checkObservedQueries(t, ssaconfig.GO, "main.go", src, read == "c", observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestGoRecordRecursivePointer(t *testing.T) {
	for _, next := range []string{"Node", "Link"} {
		for _, level := range []int{1, 2, 4} {
			for _, field := range []string{"X", "Y"} {
				t.Run(fmt.Sprintf("%s/%d/%s", next, level, field), func(t *testing.T) {
					decl := "type Node struct { X,Y int; Next,Other *" + next + " }\n"
					if next != "Node" {
						decl += "type Link struct{ X,Y int; Next,Other *Node }\n"
					}
					lit := ""
					for i := level; i >= 0; i-- {
						name := "Node"
						if i%2 != 0 {
							name = next
						}
						fields := "X:origin(), Y:4"
						if i != level {
							fields = "Next:&" + lit
						}
						lit = name + "{" + fields + "}"
					}
					src := "package main\n" + decl + `func origin()int{return 11}
func observe(n int){}
func clone(a Node) Node { b:=a;return b }
func main(){v:=clone(` + lit + `);observe(v` + strings.Repeat(".Next", level) + "." + field + `)}`
					checkObservedQueries(t, ssaconfig.GO, "main.go", src, field == "X", observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestGoRecordAliasedField(t *testing.T) {
	for _, field := range []string{"*Pair", "Ref"} {
		for _, tc := range []struct {
			name, body, initial, run string
			want                     bool
		}{
			{"return", "PairBox { b:=a;a.Item.X=origin();return b }", "1", "z:=move(v);observe(z.Item.X)", true},
			{"sibling", "PairBox { b:=a;a.Item.Y=origin();return b }", "1", "z:=move(v);observe(z.Item.X)", false},
			{"replace", "{ b:=a;b.Item.X=2;c:=b;observe(c.Item.X) }", "origin()", "move(v)", false},
			{"write-through", "{ b:=a;b.Item.X=origin() }", "1", "move(v);observe(v.Item.X)", true},
			{"kill", "{ b:=a;b.Item.X=4 }", "origin()", "move(v);observe(v.Item.X)", false},
		} {
			t.Run(field+"/"+tc.name, func(t *testing.T) {
				src := fmt.Sprintf(`package main
type Pair struct{ X,Y int }
type Ref = *Pair
type PairBox struct{ Item %s }
func origin() int {return 3}
func observe(v int) {}
func move(a PairBox) %s
func main(){v:=PairBox{Item:&Pair{X:%s,Y:4}};%s}`, field, tc.body, tc.initial, tc.run)
				checkObservedQueries(t, ssaconfig.GO, "main.go", src, tc.want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestGoRecordInitializer(t *testing.T) {
	for _, file := range []string{"a.go", "z.go"} {
		for _, read := range []string{"X", "Y"} {
			t.Run(file+"/"+read, func(t *testing.T) {
				files := map[string]string{}
				files[file] = `package main
var base=initPair()
func main(){b:=base;b.X=42;observe(base.` + read + `)}`
				files["defs.go"] = `package main
type Pair struct{X,Y int}
func origin()int{return 8}
func observe(n int){}
func initPair()Pair{return Pair{X:origin(),Y:2}}`
				checkObservedFiles(t, ssaconfig.GO, files, read == "X", observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestReturnedPointerFields(t *testing.T) {
	for _, tc := range []struct {
		lang                         ssaconfig.Language
		item, decl, lit, access, ref string
	}{
		{ssaconfig.C, "Pair *", "Pair p={0,4};", "&p", "->", ""},
		{ssaconfig.CPP, "Pair *", "Pair p={0,4};", "&p", "->", ""},
		{ssaconfig.CPP, "Pair ", "", "{0,4}", ".", "&"},
	} {
		for _, owner := range []string{"a", "b"} {
			for _, read := range []string{"x", "y"} {
				t.Run(tc.lang.String()+"/"+tc.item+"/"+owner+"/"+read, func(t *testing.T) {
					other := "a"
					if owner == "a" {
						other = "b"
					}
					src := fmt.Sprintf(`typedef struct Pair{int x,y;} Pair;
typedef struct Box{%sitem;int extra;} Box;
int origin(void){return 5;}
void observe(int value){(void)value;}
Box %srelay(Box %sv){return v;}
int main(void){%sBox a={%s,0};Box %sb=relay(a);%s.item%sx=origin();observe(%s.item%s%s);return 0;}`, tc.item, tc.ref, tc.ref, tc.decl, tc.lit, tc.ref, owner, tc.access, other, tc.access, read)
					checkObservedQueries(t, tc.lang, "demo"+tc.lang.GetFileExt(), src, read == "x", observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestPackageRecordReadTime(t *testing.T) {
	for _, init := range []string{"x:=base", "var x=base", "var x Pair;x=base"} {
		for _, before := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", init, before), func(t *testing.T) {
				first, second := "origin()", "1"
				if !before {
					first, second = second, first
				}
				src := fmt.Sprintf(`package main
type Pair struct{X,Y int}
var base=makePair(%s)
func origin()int{return 7}
func observe(x int){}
func makePair(n int)Pair{return Pair{X:n,Y:3}}
func main(){%s;base.X=%s;observe(x.X)}`, first, init, second)
				checkObservedQueries(t, ssaconfig.GO, "main.go", src, before, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}
