package ssaapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const recursiveRecord = `package example
type Entry struct{item, extra int; next *Entry}
func origin() int {return 8}
func observe(i int) {}
`
const recursiveLookup = `func lookup(a *Entry, n int) int {
 if a==nil { return 0 }
 if n==0 { return a.item }
 return lookup(a.next,n-1)
}
`

func TestRecursiveFieldReads(t *testing.T) {
	for _, want := range []bool{true, false} {
		field, other := "origin()", "3"
		if !want {
			field, other = other, field
		}
		tail := "&Entry{" + field + "," + other + ",nil}"
		root := "&Entry{2,4,&Entry{6,7," + tail + "}}"
		pick := strings.Replace(recursiveLookup, "return lookup(", "return hop(", 1) + strings.Replace(recursiveLookup, "func lookup(", "func hop(", 1)
		const method = `func(a *Entry) nth(n int) int {
 if a==nil {return 0}
 if n==0 {return a.item}
 return a.next.nth(n-1)
}
`
		for _, tc := range []struct{ name, helper, call string }{
			{"direct", recursiveLookup, "observe(lookup(x,2))"},
			{"mutual", pick, "observe(lookup(x,2))"},
			{"method", method, "observe(x.nth(k))"},
			{"bound", method, "f:=x.nth; observe(f(k))"},
			{"context", recursiveLookup, "_=lookup(x,1); observe(lookup(x,2))"},
			{"before_update", recursiveLookup, "observe(lookup(x,2)); x.next.next.item=0"},
			{"consumer", strings.Replace(recursiveLookup, "return a.item", "observe(a.item);return 1", 1), "_=lookup(x,2)"},
		} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				files := map[string]string{"a.go": "package example\nfunc run(k int){x:=" + root + ";" + tc.call + "}\n", "z.go": recursiveRecord + tc.helper}
				checkObservedFiles(t, ssaconfig.GO, files, want, observedFlowQuery, forwardObservedQuery)
			})
		}
		t.Run(fmt.Sprintf("countdown/%t", want), func(t *testing.T) {
			code := recursiveRecord + recursiveLookup + "func run(){x:=" + tail + ";x.next=x;observe(lookup(x,256))}"
			checkObservedQueries(t, ssaconfig.GO, "t.go", code, want, observedFlowQuery, forwardObservedQuery)
		})
		t.Run(fmt.Sprintf("chain/%t", want), func(t *testing.T) {
			var code strings.Builder
			code.WriteString(recursiveRecord + recursiveLookup + "func run(){e0:=" + tail + "\n")
			// Separate the length of a linear walk from the width of its results.
			for i := 1; i <= 128; i++ {
				fmt.Fprintf(&code, "e%d:=&Entry{0,1,e%d}\n", i, i-1)
			}
			code.WriteString("observe(lookup(e128,128))\n}")
			checkObservedQueries(t, ssaconfig.GO, "t.go", code.String(), want, observedFlowQuery, forwardObservedQuery)
		})
		t.Run(fmt.Sprintf("javascript/%t", want), func(t *testing.T) {
			code := `function origin(){return 4;}
function observe(n){}
function read(p,n){if(!p)return 0; if(n<=0)return p.val; return read(p.next,n-1);}
function use(n){let a={val:0,extra:1,next:{val:` + field + `,extra:` + other + `,next:null}}; observe(read(a,n));}`
			checkObservedQueries(t, ssaconfig.TS, "t.js", code, want, observedFlowQuery, forwardObservedQuery)
		})
		t.Run(fmt.Sprintf("python/%t", want), func(t *testing.T) {
			code := `def origin(): return 4
def observe(v): pass
def read(a,n):
    if not a:
        return 0
    if n<=0:
        return a["val"]
    return read(a["next"],n-1)
def run(n):
    x={"val":1,"extra":0,"next":{"val":` + field + `,"extra":` + other + `,"next":None}}
    observe(read(x,n))
`
			checkObservedQueries(t, ssaconfig.PYTHON, "t.py", code, want, observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestRecursiveMemberOperands(t *testing.T) {
	// The Go receiver is available during method binding. The direct
	// function case above also exercises references resolved after binding.
	files := map[string]string{"lib.go": recursiveRecord + `func(a *Entry) nth(n int) int {
 if a==nil {return 0}
 if n==0 {return a.item}
 return a.next.nth(n-1)
}
`}
	checkStoredInstructions(t, ssaconfig.GO, files, func(t *testing.T, p *ssa.Program) {
		projected := 0
		for _, ins := range ssa.MatchInstructionByOpcodes(context.Background(), p, ssa.SSAOpcodeCall) {
			c, ok := ssa.ToCall(ins)
			require.True(t, ok)
			if !c.HasDeferredMembers() {
				continue
			}
			fn := c.GetFunc()
			require.NotNil(t, fn)
			for i := range fn.ParameterMembers {
				if !c.IsDeferredMember(i) {
					continue
				}
				obj, keys, ok := c.DeferredMemberRead(i)
				require.True(t, ok)
				require.NotNil(t, obj)
				require.NotEmpty(t, keys)
				for _, key := range keys {
					require.NotNil(t, key)
				}
				projected++
			}
			for _, bad := range []int{-1, len(fn.ParameterMembers)} {
				_, _, ok := c.DeferredMemberRead(bad)
				require.False(t, ok)
			}
		}
		require.Positive(t, projected)
	})
}

func TestRecursiveReadLimits(t *testing.T) {
	for _, tc := range []struct{ name, delta, start, reason string }{
		{"cycle", "n", "1", string(ssaapi.DataflowUnresolvedProjection)},
		{"budget", "n-1", "6000", string(ssaapi.DataflowVisitLimit)},
	} {
		for _, mode := range []string{"memory", "reload"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				name := uuid.NewString()
				defer ssadb.DeleteProgram(ssadb.GetDB(), name)
				defer ssaapi.ProgramCache.Remove(name)
				code := recursiveRecord + strings.Replace(recursiveLookup, "n-1", tc.delta, 1) +
					"func run(){x:=&Entry{1,origin(),nil};x.next=x;observe(lookup(x," + tc.start + "))}"
				p, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.GO), ssaapi.WithMemory(mode == "memory"), ssaapi.WithEnableCache(false), ssaapi.WithProgramName(name))
				require.NoError(t, err)
				defer p.Close()
				if mode == "reload" {
					ssaapi.ProgramCache.Remove(name)
					p, err = ssaapi.FromDatabase(name)
					require.NoError(t, err)
					defer p.Close()
				}
				require.False(t, p.Program.CompileDiagnostics().Incomplete())
				for _, query := range []string{observedFlowQuery, forwardObservedQuery} {
					result, err := p.SyntaxFlowWithError(query)
					require.NoError(t, err)
					require.True(t, result.IsIncomplete())
					require.Contains(t, strings.Join(result.GetErrors(), "\n"), tc.reason)
					require.Len(t, result.GetValues("source"), 1)
					require.Len(t, result.GetValues("argument"), 1)
				}
			})
		}
	}
}

func TestRecursiveFieldReadsRest(t *testing.T) {
	const start = `observe(){ :; }
count(){ if [ "$1" -le 0 ]; then echo `
	const end = `; else count $(( $1 - 1 )) "$2"; fi; }
observe "$(count 2 "$(origin)")"
`
	for _, tc := range []struct {
		name, base string
		want       bool
	}{
		{"used", `"$2"`, true}, {"discarded", "7", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkObservedQueries(t, ssaconfig.BASH, "t.sh", start+tc.base+end, tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}

func TestRecursiveFieldReadsOverwrite(t *testing.T) {
	for _, helper := range []bool{false, true} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("helper=%t/source=%t", helper, want), func(t *testing.T) {
				before, after := "origin()", "2"
				if want {
					before, after = after, before
				}
				write := "a.item=" + after + ";"
				code := recursiveRecord
				if helper {
					code += "func replace(a *Entry){" + write + "}\n"
					write = "replace(a);"
				}
				code += strings.Replace(recursiveLookup, "if n==0", write+"if n==0", 1)
				code += "func run(n int){v:=&Entry{0,0,&Entry{" + before + ",3,nil}};observe(lookup(v,n))}"
				checkObservedQueries(t, ssaconfig.GO, "t.go", code, want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}
