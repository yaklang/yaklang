package ssaapi

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type structScopeBarrierKey struct{}
type structScopeBarrier struct {
	ready   chan<- string
	release <-chan struct{}
}

func TestStructQueryScopesConcurrentAndNoProgramState(t *testing.T) {
	for _, field := range []string{"structBound", "structScanActive", "structBoundCache"} {
		_, present := reflect.TypeOf(Program{}).FieldByName(field)
		require.False(t, present, "query state must not return to Program: %s", field)
	}
	prog := structScopeTestProgram(t)
	units := prog.Program.CompileUnits
	require.GreaterOrEqual(t, len(units), 2)

	sfvm.RegisterNativeCall("testStructQueryScopeBarrier", func(v sfvm.Values, frame *sfvm.SFFrame, _ *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
		ctx := frame.GetContext()
		barrier, _ := ctx.Value(structScopeBarrierKey{}).(*structScopeBarrier)
		if barrier != nil {
			bound := structBoundFromConfig(frame.GetConfig())
			if bound == nil {
				return false, nil, fmt.Errorf("missing frame-local struct scope")
			}
			barrier.ready <- bound.key
			select {
			case <-barrier.release:
			case <-ctx.Done():
				return false, nil, ctx.Err()
			}
		}
		return true, v, nil
	})
	const rule = `desc(mode: "struct", language: "java")
<testStructQueryScopeBarrier>
Runtime.getRuntime().exec(* as $cmd) as $call
alert $call`
	query := func(ctx context.Context, unit *ssa.CompileUnit) ([]string, error) {
		result, err := QuerySyntaxflow(QueryWithValue(NewStructQueryTarget(prog, unit, nil)),
			QueryWithStruct(unit), QueryWithRuleContent(rule), QueryWithContext(ctx), QueryWithNoFinalize())
		if err != nil {
			return nil, err
		}
		return structScopeValueLocations(result), nil
	}
	want := make([][]string, len(units))
	for i, unit := range units {
		var err error
		want[i], err = query(context.Background(), unit)
		require.NoError(t, err)
		require.NotEmpty(t, want[i], "fixture unit %s must have a call", unit.Key)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ready := make(chan string, len(units))
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	ctx = context.WithValue(ctx, structScopeBarrierKey{}, &structScopeBarrier{ready: ready, release: release})
	type outcome struct {
		index int
		got   []string
		err   error
	}
	outcomes := make(chan outcome, len(units))
	for i, unit := range units {
		go func(i int, unit *ssa.CompileUnit) {
			got, err := query(ctx, unit)
			outcomes <- outcome{i, got, err}
		}(i, unit)
	}
	for range units {
		select {
		case <-ready:
		case early := <-outcomes:
			t.Fatalf("query finished before all scopes overlapped: unit=%d err=%v", early.index, early.err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	unblock()
	for range units {
		result := <-outcomes
		require.NoError(t, result.err)
		require.Equal(t, want[result.index], result.got, "concurrent unit %s", units[result.index].Key)
	}
	// An ordinary query must not inherit whichever struct query finished last.
	result, err := prog.SyntaxFlowWithError(`Runtime.getRuntime().exec(* as $cmd) as $call`, QueryWithNoFinalize())
	require.NoError(t, err)
	require.Len(t, result.GetValues("call"), len(units))
}

func TestStructUnitParallelResultsMatchSerial(t *testing.T) {
	prog := structScopeTestProgram(t)
	rule, err := compileStructRuleContent(`desc(mode: "struct", language: "java", title: "parallel-equivalence")
Runtime.getRuntime().exec(* as $cmd) as $call
alert $call
alert $cmd`)
	require.NoError(t, err)
	rule.RuleName = "parallel-equivalence"
	run := func(workers int) []string {
		s := &structScanState{rules: []*schema.SyntaxFlowRule{rule}, ruleLoader: &sfvm.RuleLoader{}, taskID: uuid.NewString()}
		var risks []string
		// Intentionally not locked: published callbacks keep their serial contract.
		s.riskCB = func(risk *schema.SSARisk) {
			risks = append(risks, fmt.Sprintf("%s|%s|%s|%s|%s", risk.FromRule, risk.CodeSourceUrl, risk.CodeRange, risk.Variable, risk.Title))
		}
		require.NoError(t, s.scanStructUnits(prog, prog.Program.CompileUnits, workers, nil))
		require.Empty(t, s.errs)
		require.Len(t, s.results, len(prog.Program.CompileUnits))
		for _, result := range s.results {
			require.NotEmpty(t, result.GetValues("call"))
		}
		sort.Strings(risks)
		return risks
	}
	want := run(1)
	require.NotEmpty(t, want)
	for i := 0; i < 3; i++ {
		require.Equal(t, want, run(4), "parallel repetition %d", i)
	}
}

func structScopeTestProgram(t *testing.T) *Program {
	t.Helper()
	fs := filesys.NewVirtualFs()
	for i := 0; i < 4; i++ {
		fs.AddFile(fmt.Sprintf("pkg%d/Sink.java", i), fmt.Sprintf(`package pkg%d;
class Sink { void run() throws Exception { Runtime.getRuntime().exec("unit-%d"); } }`, i, i))
	}
	programs, err := ParseProjectWithFS(fs, WithLanguage(ssaconfig.JAVA), WithProgramName(uuid.NewString()), WithMemory())
	require.NoError(t, err)
	require.Len(t, programs, 1)
	return programs[0]
}

func structScopeValueLocations(result *SyntaxFlowResult) []string {
	var out []string
	for _, value := range result.GetValues("call") {
		if value == nil || value.GetRange() == nil || value.GetRange().GetEditor() == nil {
			continue
		}
		out = append(out, value.GetRange().GetEditor().GetUrl()+"|"+value.String())
	}
	sort.Strings(out)
	return out
}
