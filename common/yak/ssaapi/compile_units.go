package ssaapi

import (
	"sort"

	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// CompileUnit and UnitRef are owned by the ssa package so language Builders
// (in common/yak/<lang>2ssa) can produce them without importing ssaapi.
type CompileUnit = ssa.CompileUnit
type UnitRef = ssa.UnitRef

// UnitPlan is the engine-side result of partitioning + dependency extraction:
// the unit map, the dependency edges, and the units grouped into SCCs in
// topological order.
type UnitPlan struct {
	Units map[string]*CompileUnit
	Edges []UnitRef
	Order [][]*CompileUnit
}

// buildCompileUnitPlan delegates partitioning and dependency extraction to the
// language Builder, then topologically sorts the resulting units (collapsing
// cycles into SCCs). The engine fills CompileUnit.Language from the project
// language so language Builders need not set it themselves.
func buildCompileUnitPlan(builder ssa.Builder, language ssaconfig.Language, fs filesys_interface.FileSystem, files []string) *UnitPlan {
	return buildCompileUnitPlanEdges(builder, language, fs, files, true)
}

// buildCompileUnitPlanEdges partitions files into compile units. AST-only
// parsing does not schedule bodies, so it skips import and template edges.
// Those edges read every source file before any AST is parsed.
func buildCompileUnitPlanEdges(builder ssa.Builder, language ssaconfig.Language, fs filesys_interface.FileSystem, files []string, dependencies bool) *UnitPlan {
	files = append([]string(nil), files...)
	var unitSlice []*CompileUnit
	var edges []UnitRef
	// Frontends that derive both results from the same header can read it
	// once. AST-only planning still skips dependency extraction entirely.
	planner, plannedTogether := builder.(interface {
		PlanCompileUnits(filesys_interface.FileSystem, []string) ([]*CompileUnit, []UnitRef)
	})
	if dependencies && plannedTogether {
		unitSlice, edges = planner.PlanCompileUnits(fs, files)
	} else {
		unitSlice = builder.PartitionCompileUnits(fs, files)
	}
	units := make(map[string]*CompileUnit, len(unitSlice))
	for _, u := range unitSlice {
		if u == nil {
			continue
		}
		u.Language = language
		units[u.Key] = u
	}
	if dependencies && !plannedTogether {
		edges = builder.CompileUnitDependencies(fs, unitSlice)
	}
	return topoCompileUnits(units, edges, predeclaresSplitCycles(builder))
}

// planCompileUnits builds the unit graph and guarantees at least one unit, so
// every downstream stage (entry cut, batching, struct scan) has a plan even
// when the frontend partitions nothing.
func (c *Config) planCompileUnits(fs filesys_interface.FileSystem, files []string, dependencies bool) *UnitPlan {
	plan := buildCompileUnitPlanEdges(c.LanguageBuilder, c.GetLanguage(), fs, files, dependencies)
	if len(plan.Order) == 0 {
		unit := &CompileUnit{Key: "unit:all", Path: ".", Files: append([]string(nil), files...), Language: c.GetLanguage()}
		plan = &UnitPlan{Units: map[string]*CompileUnit{unit.Key: unit}, Order: [][]*CompileUnit{{unit}}}
	}
	return plan
}

// PredeclareSplitCycles opts a declaration-only frontend into looking
// ahead at later batches. Its PreHandlerProject must be idempotent and
// must not retain the AST. Other frontends keep their usual SCC order.
func predeclaresSplitCycles(builder ssa.Builder) bool {
	pre, ok := builder.(interface{ PredeclareSplitCycles() bool })
	return ok && pre.PredeclareSplitCycles()
}

func topoCompileUnits(units map[string]*CompileUnit, edges []UnitRef, predeclare bool) *UnitPlan {
	sccs := stronglyConnectedUnits(units, edges, predeclare)
	sccIndex := make(map[string]int)
	for idx, scc := range sccs {
		for _, unit := range scc {
			sccIndex[unit.Key] = idx
		}
	}
	out := make(map[int]map[int]struct{})
	indegree := make(map[int]int)
	for i := range sccs {
		indegree[i] = 0
	}
	for _, edge := range edges {
		from, fromOK := sccIndex[edge.From]
		to, toOK := sccIndex[edge.To]
		if !fromOK || !toOK || from == to {
			continue
		}
		if out[to] == nil {
			out[to] = make(map[int]struct{})
		}
		if _, exists := out[to][from]; !exists {
			out[to][from] = struct{}{}
			indegree[from]++
		}
	}
	queue := make([]int, 0)
	for idx, degree := range indegree {
		if degree == 0 {
			queue = append(queue, idx)
		}
	}
	sort.Ints(queue)
	var order [][]*CompileUnit
	for len(queue) > 0 {
		idx := queue[0]
		queue = queue[1:]
		order = append(order, sccs[idx])
		next := make([]int, 0, len(out[idx]))
		for dep := range out[idx] {
			indegree[dep]--
			if indegree[dep] == 0 {
				next = append(next, dep)
			}
		}
		sort.Ints(next)
		queue = append(queue, next...)
	}
	if len(order) != len(sccs) {
		order = sccs
	}
	return &UnitPlan{Units: units, Edges: edges, Order: order}
}

func stronglyConnectedUnits(units map[string]*CompileUnit, edges []UnitRef, predeclare bool) [][]*CompileUnit {
	keys := make([]string, 0, len(units))
	for key := range units {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	graph := make(map[string][]string)
	for _, edge := range edges {
		if units[edge.From] == nil || units[edge.To] == nil {
			continue
		}
		graph[edge.From] = append(graph[edge.From], edge.To)
	}
	for key := range graph {
		sort.Strings(graph[key])
	}
	index := 0
	stack := make([]string, 0)
	onStack := make(map[string]bool)
	indices := make(map[string]int)
	lowlink := make(map[string]int)
	var sccs [][]*CompileUnit
	var visit func(string)
	visit = func(v string) {
		indices[v] = index
		lowlink[v] = index
		index++
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range graph[v] {
			if _, seen := indices[w]; !seen {
				visit(w)
				if lowlink[w] < lowlink[v] {
					lowlink[v] = lowlink[w]
				}
			} else if onStack[w] && indices[w] < lowlink[v] {
				lowlink[v] = indices[w]
			}
		}
		if lowlink[v] != indices[v] {
			return
		}
		var scc []*CompileUnit
		for {
			w := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[w] = false
			scc = append(scc, units[w])
			if w == v {
				break
			}
		}
		// Tarjan pops descendants before their callers. Keep that
		// deterministic order when a split cycle may require a second
		// parse of providers that come after a caller.
		if !predeclare {
			sort.Slice(scc, func(i, j int) bool { return scc[i].Key < scc[j].Key })
		}
		sccs = append(sccs, scc)
	}
	for _, key := range keys {
		if _, seen := indices[key]; !seen {
			visit(key)
		}
	}
	sort.SliceStable(sccs, func(i, j int) bool { return sccs[i][0].Key < sccs[j][0].Key })
	return sccs
}
