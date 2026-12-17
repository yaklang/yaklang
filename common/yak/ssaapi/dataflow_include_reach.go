package ssaapi

import (
	sf "github.com/yaklang/yaklang/common/syntaxflow/sfvm"
)

// dataflowPathNodeKey follows the same instruction identity as the path
// filter, falling back to pointer identity for synthetic values without an id.
type dataflowPathNodeKey struct {
	program string
	id      int64
	ptr     *Value
}

func dataflowPathNodeKeyOf(v *Value) dataflowPathNodeKey {
	if v == nil {
		return dataflowPathNodeKey{}
	}
	if key, ok := sf.InstructionKeyOf(v); ok {
		return dataflowPathNodeKey{program: key.Program, id: key.ID}
	}
	return dataflowPathNodeKey{ptr: v}
}

// dataflowIncludeReachability guards the simple-path enumeration in
// dataFlowFilter with a necessary reachability check for fast `* & $symbol`
// includes. A path emitted by dataFlowFilter consists of an EffectOn path and
// a DependOn path from the starting value, so an include target can only occur
// on a path if it is reachable from that value through EffectOn/DependOn
// edges. This check walks an undirected over-approximation of those edges:
// false means the include can never match any path, while true falls back to
// the exact existing path check. It therefore never drops a valid match.
type dataflowIncludeReachability struct {
	targets []map[sf.InstructionKey]struct{}
	caches  []map[dataflowPathNodeKey]bool
}

func newDataflowIncludeReachability(check *sfCheck) *dataflowIncludeReachability {
	if check == nil {
		return nil
	}
	sets := check.FastIncludeInstructionKeys()
	if len(sets) == 0 {
		return nil
	}
	return &dataflowIncludeReachability{
		targets: sets,
		caches:  make([]map[dataflowPathNodeKey]bool, len(sets)),
	}
}

func (r *dataflowIncludeReachability) mayMatch(v *Value) bool {
	if r == nil || v == nil {
		return true
	}
	for i, targets := range r.targets {
		if len(targets) == 0 {
			return false
		}
		cache := r.caches[i]
		if cache == nil {
			cache = make(map[dataflowPathNodeKey]bool)
			r.caches[i] = cache
		}
		if !dataflowNodeCanReachIncludeTarget(v, targets, cache) {
			return false
		}
	}
	return true
}

// dataflowNodeCanReachIncludeTarget reports whether start's connected
// component (under the union of EffectOn and DependOn edges) contains a node
// whose instruction key is in targets. The cache stores the component answer
// for visited nodes; negative components are cheap to skip on later sources,
// and positive components let later sources avoid another full walk.
func dataflowNodeCanReachIncludeTarget(
	start *Value,
	targets map[sf.InstructionKey]struct{},
	cache map[dataflowPathNodeKey]bool,
) bool {
	startKey := dataflowPathNodeKeyOf(start)
	if reachable, ok := cache[startKey]; ok {
		return reachable
	}
	if key, ok := sf.InstructionKeyOf(start); ok {
		if _, hit := targets[key]; hit {
			cache[startKey] = true
			return true
		}
	}

	visited := map[dataflowPathNodeKey]struct{}{startKey: {}}
	queue := make([]*Value, 1, 16)
	queue[0] = start
	head := 0
	markVisited := func(result bool) {
		for key := range visited {
			cache[key] = result
		}
	}
	visitNeighbor := func(next *Value) bool {
		if next == nil {
			return false
		}
		nextKey := dataflowPathNodeKeyOf(next)
		if reachable, ok := cache[nextKey]; ok {
			if reachable {
				markVisited(true)
				return true
			}
			return false
		}
		if key, ok := sf.InstructionKeyOf(next); ok {
			if _, hit := targets[key]; hit {
				cache[nextKey] = true
				markVisited(true)
				return true
			}
		}
		if _, seen := visited[nextKey]; seen {
			return false
		}
		visited[nextKey] = struct{}{}
		queue = append(queue, next)
		return false
	}

	for head < len(queue) {
		current := queue[head]
		head++
		for _, next := range current.GetEffectOn() {
			if visitNeighbor(next) {
				return true
			}
		}
		for _, next := range current.GetDependOn() {
			if visitNeighbor(next) {
				return true
			}
		}
	}
	markVisited(false)
	return false
}
