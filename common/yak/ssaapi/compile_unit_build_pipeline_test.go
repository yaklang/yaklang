package ssaapi

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func newPipelineTestProgram(t *testing.T, names ...string) *ssa.Program {
	t.Helper()
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile)
	require.NoError(t, err)
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, filesys.NewVirtualFs(), ".", 0)
	for _, name := range names {
		prog.CompileUnits = append(prog.CompileUnits, &ssa.CompileUnit{Key: "java:" + name, LibraryName: name})
		prog.NewLibrary(name, []string{name})
	}
	return prog
}

func pipelineTestPlan(names []string, edges ...UnitRef) (*UnitPlan, compileUnitExecutionBatch) {
	plan := &UnitPlan{Edges: edges}
	batch := compileUnitExecutionBatch{}
	for _, name := range names {
		key := "java:" + name
		unit := &CompileUnit{Key: key}
		plan.Order = append(plan.Order, []*CompileUnit{unit})
		batch.unitKeys = append(batch.unitKeys, key)
	}
	return plan, batch
}

func TestCompileUnitPipelineReleasesDependentBeforeSlowSibling(t *testing.T) {
	prog := newPipelineTestProgram(t, "base", "slow", "child")
	slowEntered := make(chan struct{})
	releaseSlow := make(chan struct{})
	childEntered := make(chan struct{})
	prog.ProgramForCompileUnit("java:slow").NewFunction("slow").AddLazyBuilder(func() {
		close(slowEntered)
		<-releaseSlow
	})
	prog.ProgramForCompileUnit("java:child").NewFunction("child").AddLazyBuilder(func() { close(childEntered) })
	plan, batch := pipelineTestPlan([]string{"base", "slow", "child"}, UnitRef{From: "java:child", To: "java:base"})
	finished := make(chan error, 1)
	go func() {
		_, err := buildCompileUnitPipeline(context.Background(), prog, plan, batch, 2)
		finished <- err
	}()
	select {
	case <-slowEntered:
	case <-time.After(5 * time.Second):
		close(releaseSlow)
		t.Fatal("slow sibling did not start")
	}
	select {
	case <-childEntered:
	case <-time.After(5 * time.Second):
		close(releaseSlow)
		t.Fatal("ready dependent waited for unrelated slow sibling")
	}
	close(releaseSlow)
	require.NoError(t, <-finished)
}

func TestCompileUnitPipelineBoundsConcurrentLibraries(t *testing.T) {
	prog := newPipelineTestProgram(t, "a", "b", "c")
	entered := make(chan string, 3)
	release := make(chan struct{})
	for _, name := range []string{"a", "b", "c"} {
		name := name
		prog.ProgramForCompileUnit("java:" + name).NewFunction("work").AddLazyBuilder(func() {
			entered <- name
			<-release
		})
	}
	plan, batch := pipelineTestPlan([]string{"a", "b", "c"})
	finished := make(chan struct{})
	var peak int
	var err error
	go func() {
		peak, err = buildCompileUnitPipeline(context.Background(), prog, plan, batch, 2)
		close(finished)
	}()
	for range 2 {
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			close(release)
			t.Fatal("two independent libraries did not overlap")
		}
	}
	select {
	case <-entered:
		close(release)
		t.Fatal("third library exceeded concurrency limit")
	default:
	}
	close(release)
	<-finished
	require.NoError(t, err)
	require.Equal(t, 2, peak)
}

func TestCompileUnitPipelineApplicationIsExclusive(t *testing.T) {
	prog := newPipelineTestProgram(t, "child")
	appEntered := make(chan struct{})
	releaseApp := make(chan struct{})
	childEntered := make(chan struct{})
	prog.NewFunction("app").AddLazyBuilder(func() {
		close(appEntered)
		<-releaseApp
	})
	prog.ProgramForCompileUnit("java:child").NewFunction("child").AddLazyBuilder(func() {
		close(childEntered)
	})
	plan := &UnitPlan{Order: [][]*CompileUnit{{{Key: "resource:one"}}, {{Key: "java:child"}}}}
	batch := compileUnitExecutionBatch{unitKeys: []string{"resource:one", "java:child"}}
	finished := make(chan error, 1)
	go func() {
		_, err := buildCompileUnitPipeline(context.Background(), prog, plan, batch, 2)
		finished <- err
	}()
	select {
	case <-appEntered:
	case <-time.After(5 * time.Second):
		close(releaseApp)
		t.Fatal("application build did not start")
	}
	select {
	case <-childEntered:
		close(releaseApp)
		t.Fatal("library build overlapped the application")
	case <-time.After(25 * time.Millisecond):
	}
	close(releaseApp)
	require.NoError(t, <-finished)
	select {
	case <-childEntered:
	default:
		t.Fatal("library build was not resumed after application")
	}
}

func TestCompileUnitPipelineCancellationJoinsRunningBuild(t *testing.T) {
	prog := newPipelineTestProgram(t, "a", "b")
	entered := make(chan struct{})
	release := make(chan struct{})
	prog.ProgramForCompileUnit("java:a").NewFunction("work").AddLazyBuilder(func() {
		close(entered)
		<-release
	})
	plan, batch := pipelineTestPlan([]string{"a", "b"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := buildCompileUnitPipeline(ctx, prog, plan, batch, 1)
		finished <- err
	}()
	<-entered
	cancel()
	select {
	case <-finished:
		close(release)
		t.Fatal("pipeline returned before running build completed")
	default:
	}
	close(release)
	require.ErrorIs(t, <-finished, context.Canceled)
}

func TestCompileUnitSharedOwnerWaitsForAllImports(t *testing.T) {
	for _, sibling := range []string{"shared", "other"} {
		t.Run(sibling, func(t *testing.T) {
			p := newPipelineTestProgram(t, "shared", "other", "dep", "consumer")
			var libs []*ssa.CompileUnit
			for _, u := range p.CompileUnits {
				u.DeclaredLibrary = true
				libs = append(libs, u)
			}
			extra := &ssa.CompileUnit{Key: "dir:second", LibraryName: sibling, DeclaredLibrary: true}
			p.CompileUnits = append(p.CompileUnits, extra)
			plan := &UnitPlan{
				Order: [][]*CompileUnit{{libs[0]}, {libs[2]}, {extra}, {libs[3]}},
				Edges: []UnitRef{{From: extra.Key, To: libs[2].Key}, {From: libs[3].Key, To: libs[0].Key}},
			}
			batch := compileUnitExecutionBatch{unitKeys: []string{libs[0].Key, libs[2].Key, extra.Key, libs[3].Key}}
			nodes := compileUnitBuildNodes(p, plan, batch)
			if sibling == "shared" {
				require.Len(t, nodes, 3)
				require.Equal(t, []string{libs[2].Key}, nodes[0].keys)
				require.ElementsMatch(t, []string{libs[0].Key, extra.Key}, nodes[1].keys)
				require.Len(t, nodes[1].libraries, 1)
				require.Equal(t, 1, nodes[1].remaining)
				require.Equal(t, []int{2}, nodes[1].dependents)
			} else {
				require.Len(t, nodes, 4)
				require.Equal(t, 0, nodes[0].remaining)
				require.Equal(t, 1, nodes[2].remaining)
			}
			require.Len(t, plan.Edges, 2)
			require.Len(t, plan.Order, 4)
		})
	}
}

func TestCompileUnitPipelinePreservesCycleOrder(t *testing.T) {
	for _, workers := range []int{1, 2, 4} {
		for _, names := range [][]string{{"a", "b"}, {"b", "a"}, {"c", "a", "b"}} {
			prog := newPipelineTestProgram(t, names...)
			plan, batch := pipelineTestPlan(names)
			units := make(map[string]*CompileUnit)
			var edges []UnitRef
			built := make(chan string, len(names))
			for i, group := range plan.Order {
				key := group[0].Key
				units[key] = group[0]
				next := plan.Order[(i+1)%len(plan.Order)][0].Key
				edges = append(edges, UnitRef{From: key, To: next})
				prog.ProgramForCompileUnit(key).NewFunction("work").AddLazyBuilder(func() { built <- key })
			}
			plan = topoCompileUnits(units, edges, false)
			require.Len(t, plan.Order, 1)
			peak, err := buildCompileUnitPipeline(context.Background(), prog, plan, batch, workers)
			require.NoError(t, err)
			require.Equal(t, 1, peak)
			require.Len(t, built, len(names))
			for _, u := range plan.Order[0] {
				require.Equal(t, u.Key, <-built)
			}
		}
	}
}

func TestIndependentWavesKeepOwnerOrder(t *testing.T) {
	for _, names := range [][]string{{"a", "b"}, {"b", "c", "a"}, {"a", "c", "b"}} {
		prog := newPipelineTestProgram(t, names...)
		plan, batch := pipelineTestPlan(names)
		last := len(plan.Order) - 1
		plan.Order[last-1] = append(plan.Order[last-1], plan.Order[last]...)
		plan.Order = plan.Order[:last]
		nodes := compileUnitBuildNodes(prog, plan, batch)
		require.Len(t, nodes, len(names))
		for i, node := range nodes {
			require.Zero(t, node.remaining)
			require.Equal(t, []string{"java:" + names[i]}, node.keys)
			require.Len(t, node.libraries, 1)
		}
		require.Len(t, plan.Order[last-1], 2)
	}
}
