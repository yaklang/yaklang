package ssaapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

const dataflowSample = `package main
func origin() int{return 1}
func observe(n int){}
func pass(n int)int{return n}
func main(){x:=origin();x=pass(x);x=pass(x);observe(x)}`

func TestDataflowInterruptionReasons(t *testing.T) {
	p, err := ssaapi.Parse(dataflowSample, ssaapi.WithLanguage(ssaconfig.GO), ssaapi.WithMemory(true))
	require.NoError(t, err)
	defer p.Close()
	r, err := p.SyntaxFlowWithError(`origin() as $source
observe(* as $argument) as $end`)
	require.NoError(t, err)
	require.False(t, r.IsIncomplete())
	for _, symbol := range []string{"source", "argument", "end"} {
		require.Len(t, r.GetValues(symbol), 1)
	}
	start, end, arg := r.GetValues("source")[0], r.GetValues("end")[0], r.GetValues("argument")[0]
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, dir := range []string{"forward", "backward"} {
		run, stop := start.GetBottomUses, end
		if dir == "backward" {
			run, stop = arg.GetTopDefs, start
		}
		for _, tc := range []struct {
			name   string
			option ssaapi.OperationOption
			reason ssaapi.DataflowInterruption
		}{
			{"depth", ssaapi.WithDepthLimit(1), ssaapi.DataflowDepthLimit},
			{"work", ssaapi.WithExclusiveWorkBudget(sfvm.NewRuleWorkBudget(1, nil)), ssaapi.DataflowWorkLimit},
			{"cancel", ssaapi.WithExclusiveContext(cancelled), ssaapi.DataflowCancelled},
			{"complete", ssaapi.WithDepthLimit(80), ""},
		} {
			t.Run(dir+"/"+tc.name, func(t *testing.T) {
				var signals []ssaapi.DataflowInterruption
				n := 0
				hits := run(tc.option, ssaapi.WithUntilNode(func(v *ssaapi.Value) bool { return v.GetId() == stop.GetId() }),
					ssaapi.WithHookEveryNode(func(*ssaapi.Value) error { n++; return nil }),
					ssaapi.WithDataflowInterruption(func(reason ssaapi.DataflowInterruption) { signals = append(signals, reason) }))
				if tc.reason == "" {
					require.Empty(t, signals)
					require.NotEmpty(t, hits)
					require.Greater(t, n, 2)
				} else {
					require.Equal(t, []ssaapi.DataflowInterruption{tc.reason}, signals)
					require.Empty(t, hits)
				}
			})
		}
	}
}

func TestSyntaxFlowIncompleteResultReload(t *testing.T) {
	name := uuid.NewString()
	p, err := ssaapi.Parse(dataflowSample, ssaapi.WithLanguage(ssaconfig.GO), ssaapi.WithProgramName(name))
	require.NoError(t, err)
	defer ssadb.DeleteProgram(ssadb.GetDB(), name)
	defer p.Close()
	for _, q := range []string{flow.Backward, flow.Forward} {
		limit := ssaapi.QueryWithSFOption(sfvm.WithRuntimeOption(ssaapi.WithDepthLimit(1)))
		save := ssaapi.QueryWithSave(schema.SFResultKindDebug)
		r, err := p.SyntaxFlowWithError(q, limit, save)
		require.NoError(t, err)
		require.True(t, r.IsIncomplete(), "%v", r.GetErrors())
		require.Empty(t, r.GetValues("reached"))
		require.Len(t, r.GetErrors(), 1)
		fromDB, err := ssaapi.LoadResultByID(r.GetResultID(), true)
		require.NoError(t, err)
		require.True(t, fromDB.IsIncomplete())
		require.Equal(t, r.GetErrors(), fromDB.GetErrors())
		complete, err := p.SyntaxFlowWithError(q, save, ssaapi.QueryWithUseCache())
		require.NoError(t, err)
		require.False(t, complete.IsIncomplete(), "%v", complete.GetErrors())
		require.NotEmpty(t, complete.GetValues("reached"))
	}
}

func TestDataflowLinearCallChain(t *testing.T) {
	// Each call is a separate context even when it reuses the same body.
	for _, lang := range []ssaconfig.Language{ssaconfig.GO, ssaconfig.TS, ssaconfig.PYTHON} {
		for _, keep := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%v", lang, keep), func(t *testing.T) {
				var files map[string]string
				middle := "passOn"
				if !keep {
					middle = "replace"
				}
				calls := strings.Repeat("x=passOn(x)\n", 100) + "x=" + middle + "(x)\n" + strings.Repeat("x=passOn(x)\n", 100)
				switch lang {
				case ssaconfig.GO:
					files = map[string]string{
						"steps.go": "package main\nfunc passOn(x int)int{return x}\nfunc replace(x int)int{return 5}\n",
						"main.go":  "package main\nfunc origin()int{return 7}\nfunc observe(x int){}\nfunc main(){x:=origin()\n" + calls + "observe(x)}\n",
					}
				case ssaconfig.TS:
					files = map[string]string{"entry.ts": "function origin(){return 7}\nfunction observe(x:number){}\nfunction passOn(x:number){return x}\nfunction replace(x:number){return 0}\nlet x=origin()\n" + calls + "observe(x)\n"}
				case ssaconfig.PYTHON:
					files = map[string]string{"entry.py": "def origin(): return 7\ndef observe(x): pass\ndef passOn(x): return x\ndef replace(x): return 0\nx=origin()\n" + calls + "observe(x)\n"}
				}
				flow.CheckFiles(t, lang, files, keep, flow.Backward, flow.Forward)
			})
		}
	}
}

func TestDataflowLinearJoins(t *testing.T) {
	for _, keep := range []bool{true, false} {
		t.Run(fmt.Sprint(keep), func(t *testing.T) {
			code := "package main\nfunc origin()int{return 7}\nfunc observe(x int){}\nfunc run(){x:=origin()\n"
			if !keep {
				code += "x=0\n"
			}
			code += strings.Repeat("if false{x=9}\n", 540) + "observe(x)}\n"
			flow.CheckQueries(t, ssaconfig.GO, "main.go", code, keep, flow.Backward, flow.Forward)
		})
	}
}

func TestDataflowNestedCapture(t *testing.T) {
	for _, depth := range []int{1, 4, 12} {
		for _, use := range []bool{true, false} {
			t.Run(fmt.Sprintf("%d/%v", depth, use), func(t *testing.T) {
				var body strings.Builder
				body.WriteString("def origin(): return 7\ndef observe(x): pass\ndef outer():\n    value=origin()\n")
				for d := 1; d <= depth; d++ {
					fmt.Fprintf(&body, "%sdef f%d():\n", strings.Repeat("    ", d), d)
				}
				result := "value"
				if !use {
					result = "9"
				}
				fmt.Fprintf(&body, "%sdiscard=value\n%sreturn %s\n", strings.Repeat("    ", depth+1), strings.Repeat("    ", depth+1), result)
				for d := depth; d > 1; d-- {
					fmt.Fprintf(&body, "%sreturn f%d()\n", strings.Repeat("    ", d), d)
				}
				body.WriteString("    observe(f1())\nouter()\n")
				flow.CheckQueries(t, ssaconfig.PYTHON, "outer.py", body.String(), use, flow.Backward, flow.Forward)
			})
		}
	}
}
