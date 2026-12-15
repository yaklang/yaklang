package ssa

import "slices"

// Concurrent skeleton workers can register an importer before its provider.
// Restore the scheduler's unit order before evaluating module bodies. Keep
// the slots of other tasks and the order of files within each unit.
func orderUnitFiles(ready []*deferredBuildTask, rank map[string]int) {
	if len(rank) < 2 {
		return
	}
	last, ordered := -1, true
	for _, t := range ready {
		if t.module {
			if rank[t.unitKey] < last {
				ordered = false
				break
			}
			last = rank[t.unitKey]
		}
	}
	if ordered {
		return
	}
	var files []*deferredBuildTask
	for _, t := range ready {
		if t.module {
			files = append(files, t)
		}
	}
	slices.SortStableFunc(files, func(a, b *deferredBuildTask) int {
		return rank[a.unitKey] - rank[b.unitKey]
	})
	for i, t := range ready {
		if t.module {
			ready[i], files = files[0], files[1:]
		}
	}
}

// Evaluate module dependencies before their importers. The queue keeps
// its original non-file tasks and unit boundaries; only the positions
// occupied by files in the same unit are permuted. Use an explicit stack
// for deep chains. A back edge uses the predeclared export placeholders.
func orderModuleTasks(ready []*deferredBuildTask) {
	var units map[string][]int
	for _, t := range ready {
		if len(t.imports) > 0 {
			if units == nil {
				units = make(map[string][]int)
			}
			units[t.unitKey] = nil
		}
	}
	if len(units) == 0 {
		return
	}
	for idx, t := range ready {
		if t.kind == DeferredBuildKindFile {
			if a, ok := units[t.unitKey]; ok {
				units[t.unitKey] = append(a, idx)
			}
		}
	}
	for _, slots := range units {
		if len(slots) < 2 {
			continue
		}
		byID := make(map[string]*deferredBuildTask, len(slots))
		for _, idx := range slots {
			t := ready[idx]
			byID[t.id] = t
		}
		type frame struct {
			task *deferredBuildTask
			next int
		}
		var stack []frame
		ordered := make([]*deferredBuildTask, 0, len(slots))
		visit := func(id string) {
			if dep := byID[id]; dep != nil {
				delete(byID, id)
				stack = append(stack, frame{task: dep})
			}
		}
		for _, idx := range slots {
			visit(ready[idx].id)
			for len(stack) != 0 {
				top := &stack[len(stack)-1]
				if top.next < len(top.task.imports) {
					name := top.task.imports[top.next]
					top.next++
					id := string(DeferredBuildKindFile) + ":" + name
					if _, ok := byID[id]; !ok && len(name) > 0 && name[0] != '/' {
						id = string(DeferredBuildKindFile) + ":/" + name
					}
					visit(id)
					continue
				}
				ordered = append(ordered, top.task)
				stack = stack[:len(stack)-1]
			}
		}
		for i, task := range ordered {
			ready[slots[i]] = task
		}
	}
}
