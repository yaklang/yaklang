package csource

// planEmissionOrder keeps the order the SSA gives and improves it: a block
// whose next block is not one of its successors prints a jump, so its chosen
// successor is moved next to it. A move is accepted only when the number of
// adjacent successor pairs grows, so the order never loses a fallthrough.
func (e *ssaEmitter) planEmissionOrder() []int64 {
	order := append([]int64(nil), e.fn.Blocks...)
	if len(order) < 3 {
		return order
	}
	successors := make(map[int64][]int64, len(order))
	for _, id := range order {
		block, ok := e.blocks[id]
		if !ok || block == nil {
			continue
		}
		successors[id] = e.successorsInEmission(block)
	}
	adjacent := func(order []int64) int {
		pairs := 0
		for index := 0; index+1 < len(order); index++ {
			for _, successor := range successors[order[index]] {
				if successor == order[index+1] {
					pairs++
					break
				}
			}
		}
		return pairs
	}
	best := adjacent(order)
	position := make(map[int64]int, len(order))
	for index, id := range order {
		position[id] = index
	}
	for _, id := range append([]int64(nil), order...) {
		from := position[id]
		if from+1 >= len(order) {
			continue
		}
		if containsBlock(successors[id], order[from+1]) {
			continue
		}
		want, fewest := int64(0), 0
		for _, successor := range successors[id] {
			target, ok := position[successor]
			if !ok || target <= from+1 {
				continue
			}
			preds := len(e.predecessorsOf(successor))
			if want == 0 || preds < fewest {
				want, fewest = successor, preds
			}
		}
		if want == 0 {
			continue
		}
		to := position[want]
		moved := make([]int64, 0, len(order))
		moved = append(moved, order[:from+1]...)
		moved = append(moved, want)
		moved = append(moved, order[from+1:to]...)
		moved = append(moved, order[to+1:]...)
		if pairs := adjacent(moved); pairs > best {
			order, best = moved, pairs
			for index, blockID := range order {
				position[blockID] = index
			}
		}
	}
	return order
}

func containsBlock(ids []int64, target int64) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}
