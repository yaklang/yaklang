package ssaapi

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// unitBuildNode is one SCC, the smallest unit whose dependencies can be
// released independently. A batch may contain many unrelated SCCs, so a wave
// barrier needlessly makes their dependents wait for the slowest sibling.
type unitBuildNode struct {
	keys       []string
	libraries  []*ssa.Program
	remaining  int
	dependents []int
	exclusive  bool
}

// A library may back more than one compilation unit. The whole library is
// drained in one operation, so all its directories must wait for the union
// of their prerequisites. Condense them only for the scheduler. The source
// dependency graph and entry reachability still describe the original files.
func sharedLibraryBuildOrder(plan *UnitPlan, owners map[string][]*ssa.Program, application *ssa.Program) [][]*CompileUnit {
	// With no dependency edges there are no cycles. External callers
	// can group independent units in one wave. Schedule each separately
	// so they can still overlap. compileUnitBuildNodes drains each shared
	// owner only once and keeps multi-library directories exclusive.
	if len(plan.Edges) == 0 {
		return independentUnitOrder(plan.Order)
	}
	first := make(map[*ssa.Program]string)
	var edges []UnitRef
	connect := func(a, b string) {
		if a != "" && a != b {
			edges = append(edges, UnitRef{From: a, To: b}, UnitRef{From: b, To: a})
		}
	}
	for _, group := range plan.Order {
		for _, u := range group {
			if u == nil || !u.DeclaredLibrary {
				continue
			}
			for _, lib := range owners[u.Key] {
				if lib == nil || lib == application {
					continue
				}
				if key := first[lib]; key != "" {
					connect(key, u.Key)
				} else {
					first[lib] = u.Key
				}
			}
		}
	}
	if len(edges) == 0 {
		return plan.Order
	}
	units := make(map[string]*CompileUnit, len(owners))
	for _, group := range plan.Order {
		// Retain the original cycle even if the batch contains only part of it.
		head := ""
		for _, u := range group {
			if u == nil {
				continue
			}
			if _, ok := owners[u.Key]; !ok {
				continue
			}
			units[u.Key] = u
			if head == "" {
				head = u.Key
			} else {
				connect(head, u.Key)
			}
		}
	}
	for _, edge := range plan.Edges {
		if units[edge.From] != nil && units[edge.To] != nil {
			edges = append(edges, edge)
		}
	}
	return topoCompileUnits(units, edges, false).Order
}

func independentUnitOrder(order [][]*CompileUnit) [][]*CompileUnit {
	for i, group := range order {
		if len(group) <= 1 {
			continue
		}
		singles := make([][]*CompileUnit, i, len(order)+len(group)-1)
		copy(singles, order[:i])
		for _, wave := range order[i:] {
			for j := range wave {
				singles = append(singles, wave[j:j+1:j+1])
			}
		}
		return singles
	}
	return order
}

func compileUnitBuildNodes(prog *ssa.Program, plan *UnitPlan, batch compileUnitExecutionBatch) []unitBuildNode {
	owners := make(map[string][]*ssa.Program, len(batch.unitKeys))
	for _, key := range batch.unitKeys {
		owners[key] = prog.ProgramsForCompileUnit(key)
	}
	nodes := make([]unitBuildNode, 0, len(plan.Order))
	byKey := make(map[string]int, len(batch.unitKeys))
	builtOwner := make(map[*ssa.Program]bool)
	application := prog.GetApplication()
	for _, scc := range sharedLibraryBuildOrder(plan, owners, application) {
		var node unitBuildNode
		for _, unit := range scc {
			if unit == nil {
				continue
			}
			libs, selected := owners[unit.Key]
			if !selected {
				continue
			}
			byKey[unit.Key] = len(nodes)
			node.keys = append(node.keys, unit.Key)
			// One directory can own several libraries (package foo and
			// package foo_test). Build every one of them in this batch.
			// More than one library shares the directory's files, so they
			// run one after another.

			if len(libs) > 1 {
				node.exclusive = true
			}
			for _, library := range libs {
				if library == nil || builtOwner[library] {
					continue
				}
				builtOwner[library] = true
				node.libraries = append(node.libraries, library)
				node.exclusive = node.exclusive || library == application
			}
		}
		if len(node.keys) != 0 {
			nodes = append(nodes, node)
		}
	}
	seenEdges := make(map[[2]int]bool)
	for _, edge := range plan.Edges {
		from, fromOK := byKey[edge.From]
		to, toOK := byKey[edge.To]
		if !fromOK || !toOK || from == to || seenEdges[[2]int{from, to}] {
			continue
		}
		seenEdges[[2]int{from, to}] = true
		nodes[from].remaining++
		nodes[to].dependents = append(nodes[to].dependents, from)
	}
	return nodes
}

type unitBuildResult struct {
	index int
	err   error
}

// executeCompileUnitBatch is the single entry point for one compile batch: it
// builds every library in the batch through the DAG scheduler (concurrency 1 is
// the scheduler's own serial mode, not a separate code path), then runs the
// batch cleanup — struct scan, unit/instruction/aux flushes — in the same
// goroutine, so the next batch can never observe a half-finished previous one.
//
// drainUnscheduled tells the scheduler to cover upstream libraries the plan did
// not schedule itself; frontends without a concurrency-safe unit build rely on
// that single-pass coverage to reach their shared application scope.
//
// The returned duration covers only the pipeline build so callers can keep
// their existing pre-handler accounting unchanged.
var compileUnitPipelineHeartbeatIntervalNanos atomic.Int64

func init() {
	compileUnitPipelineHeartbeatIntervalNanos.Store(int64(30 * time.Second))
}

func getCompileUnitPipelineHeartbeatInterval() time.Duration {
	return time.Duration(compileUnitPipelineHeartbeatIntervalNanos.Load())
}

func setCompileUnitPipelineHeartbeatInterval(d time.Duration) time.Duration {
	return time.Duration(compileUnitPipelineHeartbeatIntervalNanos.Swap(int64(d)))
}

func executeCompileUnitBatch(
	ctx context.Context,
	prog *ssa.Program,
	plan *UnitPlan,
	batch compileUnitExecutionBatch,
	concurrency, batchIndex int,
	cleanup compileBatchCleanup,
	drainUnscheduled bool,
) (time.Duration, error) {
	buildStart := time.Now()
	reportPipelineProgress := func(completed, total, active int, elapsed time.Duration) {
		log.Infof("[ssa-compile] batch=%d/%d pipeline progress %d/%d active=%d elapsed=%v",
			batchIndex+1, max(cleanup.batchCount, 1), completed, total, active, elapsed.Round(time.Millisecond))
		if cleanup.reportProgress != nil {
			progress := 0.0
			if cleanup.loadProgress != nil {
				progress = cleanup.loadProgress()
			}
			cleanup.reportProgress(progress, "[f3_unit_build] pipeline progress(%d/%d) batch(%d/%d) active=%d elapsed=%s",
				completed, total, batchIndex+1, max(cleanup.batchCount, 1), active, elapsed.Round(time.Second))
		}
	}
	checkpoint := cleanup.bodyCheckpoint()
	if checkpoint != nil {
		concurrency = 1
	}
	// A wave can consist of a single small library. Repeating a
	// program-wide flush for each of these waves visits an ever-growing
	// prefix of already settled functions. Keep the first flush and the
	// batch barrier unconditionally, and coalesce small intervening waves.
	step := max(1, flushCompileUnitThreshold()/4)
	last := -1
	peak, err := buildCompileUnitPipelineWithCallbacks(ctx, prog, plan, batch, concurrency, func() {
		if prog == nil || prog.Cache == nil || cleanup.holdSSAIR || cleanup.incremental {
			return
		}
		if last >= 0 && prog.Cache.CountInstruction()-last < step {
			return
		}
		cleanup.releaseBuiltBodies()
		last = prog.Cache.CountInstruction()
	}, reportPipelineProgress, checkpoint)
	buildCost := time.Since(buildStart)
	log.Infof("compile unit pipeline batch=%d groups=%d concurrency=%d peak_active=%d cost=%v",
		batchIndex+1, len(batch.unitKeys), concurrency, peak, buildCost)
	if err != nil {
		return buildCost, err
	}
	if drainUnscheduled {
		prog.DrainUnscheduledApplicationUpstreams(batch.unitKeys)
	}
	if err := cleanup.run(); err != nil {
		return buildCost, err
	}
	return buildCost, nil
}

// buildCompileUnitPipeline runs ready SCCs immediately when their own
// prerequisites finish. Every library has one owner in the batch, a global
// semaphore bounds all library builds, and application work is exclusive.
// On cancellation or panic it joins all running work before returning.
func buildCompileUnitPipeline(ctx context.Context, prog *ssa.Program, plan *UnitPlan, batch compileUnitExecutionBatch, concurrency int) (int, error) {
	return buildCompileUnitPipelineIdle(ctx, prog, plan, batch, concurrency, nil)
}

func buildCompileUnitPipelineIdle(ctx context.Context, prog *ssa.Program, plan *UnitPlan, batch compileUnitExecutionBatch, concurrency int, onIdle func()) (int, error) {
	return buildCompileUnitPipelineWithCallbacks(ctx, prog, plan, batch, concurrency, onIdle, nil, nil)
}

func buildCompileUnitPipelineWithCallbacks(
	ctx context.Context,
	prog *ssa.Program,
	plan *UnitPlan,
	batch compileUnitExecutionBatch,
	concurrency int,
	onIdle func(),
	onProgress func(completed, total, active int, elapsed time.Duration),
	checkpoint func(),
) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if concurrency < 1 {
		concurrency = 1
	}
	nodes := compileUnitBuildNodes(prog, plan, batch)
	ready := make([]int, 0, len(nodes))
	for index := range nodes {
		if nodes[index].remaining == 0 {
			ready = append(ready, index)
		}
	}
	results := make(chan unitBuildResult, len(nodes))
	slots := make(chan struct{}, concurrency)
	var activeLibraries, peakLibraries atomic.Int32
	activeGroups := 0
	exclusive := false
	completed := 0
	var runErr error
	start := time.Now()
	lastReport := start
	reportStep := max(1, len(nodes)/20)
	var heartbeatC <-chan time.Time
	if heartbeatInterval := getCompileUnitPipelineHeartbeatInterval(); onProgress != nil && heartbeatInterval > 0 {
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		heartbeatC = ticker.C
	}
	for completed < len(nodes) {
		if runErr == nil {
			runErr = ctx.Err()
		}
		for runErr == nil && activeGroups < concurrency && len(ready) > 0 && !exclusive {
			index := ready[0]
			node := nodes[index]
			if node.exclusive && activeGroups != 0 {
				break
			}
			ready = ready[1:]
			activeGroups++
			exclusive = node.exclusive
			go func(index int, node unitBuildNode) {
				result := unitBuildResult{index: index}
				defer func() {
					if recovered := recover(); recovered != nil {
						result.err = fmt.Errorf("compile unit %v panic: %v\n%s", node.keys, recovered, debug.Stack())
					}
					results <- result
				}()
				result.err = runCompileUnitNode(ctx, node, slots, &activeLibraries, &peakLibraries, checkpoint)
			}(index, node)
		}
		if activeGroups == 0 {
			if runErr != nil {
				return int(peakLibraries.Load()), runErr
			}
			return int(peakLibraries.Load()), fmt.Errorf("compile unit dependency graph cannot progress: %d/%d SCCs complete", completed, len(nodes))
		}
		var result unitBuildResult
		for {
			select {
			case result = <-results:
				goto gotResult
			case <-heartbeatC:
				now := time.Now()
				lastReport = now
				onProgress(completed, len(nodes), activeGroups, now.Sub(start))
			}
		}
	gotResult:
		activeGroups--
		if nodes[result.index].exclusive {
			exclusive = false
		}
		completed++
		if runErr == nil {
			runErr = result.err
		}
		if onProgress != nil && runErr == nil {
			now := time.Now()
			if completed == len(nodes) || completed%reportStep == 0 || now.Sub(lastReport) >= 2*time.Second {
				lastReport = now
				onProgress(completed, len(nodes), activeGroups, now.Sub(start))
			}
		}
		for _, dependent := range nodes[result.index].dependents {
			nodes[dependent].remaining--
			if nodes[dependent].remaining == 0 {
				ready = append(ready, dependent)
			}
		}
		if activeGroups == 0 && onIdle != nil && runErr == nil && completed < len(nodes) {
			onIdle()
		}
	}
	return int(peakLibraries.Load()), runErr
}

func runCompileUnitNode(ctx context.Context, node unitBuildNode, slots chan struct{}, active, peak *atomic.Int32, checkpoint func()) error {
	// This node is one strongly connected component. A peer can
	// consult a declaration before its body has supplied the member and
	// return summaries. Respect the planner's dependency order within
	// the cycle, even at concurrency one (goroutine wakeup is unordered).
	// The outer scheduler still overlaps independent components.
	for _, library := range node.libraries {
		if err := runCompileUnitLibrary(ctx, node.keys, library, slots, active, peak, checkpoint); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func runCompileUnitLibrary(ctx context.Context, keys []string, library *ssa.Program, slots chan struct{}, active, peak *atomic.Int32, checkpoint func()) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-slots }()
	current := active.Add(1)
	for previous := peak.Load(); current > previous; previous = peak.Load() {
		if peak.CompareAndSwap(previous, current) {
			break
		}
	}
	defer active.Add(-1)
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("compile unit %v panic: %v\n%s", keys, recovered, debug.Stack())
		}
	}()
	library.LazyBuildWithCheckpoint(checkpoint)
	return ctx.Err()
}
