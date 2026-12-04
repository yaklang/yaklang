package lifetime

import "github.com/yaklang/yaklang/common/yak/ssa"

// cfgView is the subset of a function CFG that can influence an anchored
// memory operation. For checkers whose report sites are memory facts, blocks
// that cannot reach any anchor are omitted from the dataflow worklist.
type cfgView struct {
	blocks  []*ssa.BasicBlock
	index   map[int64]int
	anchors map[int]struct{}
	entry   int
}

// buildCFGView returns all blocks when all is true or anchors is empty. With
// anchors it keeps the entry block, every anchor block, and the backward
// predecessor closure needed to compute their input states.
func buildCFGView(fn *ssa.Function, anchorIDs map[int64]struct{}, all bool) *cfgView {
	if fn == nil || len(fn.Blocks) == 0 {
		return nil
	}
	byID := make(map[int64]*ssa.BasicBlock, len(fn.Blocks))
	for _, bid := range fn.Blocks {
		b, ok := fn.GetBasicBlockByID(bid)
		if !ok || b == nil {
			continue
		}
		byID[b.GetId()] = b
	}
	if len(byID) == 0 {
		return nil
	}
	entryID := fn.EnterBlock
	if entryID <= 0 {
		entryID = fn.Blocks[0]
	}
	selected := make(map[int64]struct{}, len(byID))
	if all || len(anchorIDs) == 0 {
		for id := range byID {
			selected[id] = struct{}{}
		}
	} else {
		work := make([]int64, 0, len(anchorIDs)+1)
		add := func(id int64) {
			if _, ok := byID[id]; !ok {
				return
			}
			if _, ok := selected[id]; ok {
				return
			}
			selected[id] = struct{}{}
			work = append(work, id)
		}
		add(entryID)
		for id := range anchorIDs {
			add(id)
		}
		for len(work) > 0 {
			id := work[0]
			work = work[1:]
			b := byID[id]
			if b == nil {
				continue
			}
			for _, pid := range b.Preds {
				add(pid)
			}
		}
	}

	view := &cfgView{
		index:   make(map[int64]int, len(selected)),
		anchors: make(map[int]struct{}),
		entry:   -1,
	}
	for _, bid := range fn.Blocks {
		if _, ok := selected[bid]; !ok {
			continue
		}
		b := byID[bid]
		if b == nil {
			continue
		}
		view.index[bid] = len(view.blocks)
		view.blocks = append(view.blocks, b)
	}
	if len(view.blocks) == 0 {
		return nil
	}
	if idx, ok := view.index[entryID]; ok {
		view.entry = idx
	}
	for id := range anchorIDs {
		if idx, ok := view.index[id]; ok {
			view.anchors[idx] = struct{}{}
		}
	}
	return view
}
