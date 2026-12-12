package csource

import "strconv"

type edgeMove struct {
	dst, rhs string
}

// All phi inputs on one edge read the old values. Work backwards using
// the final C names, since coalescing can give several SSA values one
// spelling and an inlined expression can read more than one destination.
func (e *ssaEmitter) parallelCopies(moves []edgeMove) []string {
	if len(moves) == 0 {
		return nil
	}
	if len(moves) == 1 {
		return []string{moves[0].dst + " = " + moves[0].rhs + ";"}
	}
	reads := make(map[string]bool)
	writes := make(map[string]bool)
	var delayed []string
	for i := len(moves) - 1; i >= 0; i-- {
		dst, rhs := moves[i].dst, moves[i].rhs
		if reads[dst] {
			// A later move needs dst. Delay this write until all later
			// moves have run. A stable scalar can move with the write.
			// Otherwise evaluate the RHS in place, in its original order,
			// and preserve its conversion to the destination's type.
			value := rhs
			moves[i].dst = ""
			typ, named := e.declNameTypes[rhs]
			if writes[rhs] || !simpleCopyRHS.MatchString(rhs) || named && !copyScalar(typ) {
				value = e.edgeTemporary(dst)
				moves[i].dst = value
			}
			delayed = append(delayed, dst+" = "+value+";")
		}
		addIdentifiers(rhs, reads)
		writes[dst] = true
	}
	lines := make([]string, 0, len(moves)+len(delayed))
	for _, move := range moves {
		if move.dst != "" {
			lines = append(lines, move.dst+" = "+move.rhs+";")
		}
	}
	return append(lines, delayed...)
}

func (e *ssaEmitter) edgeTemporary(dst string) string {
	for n := len(e.edgeTemps) + 1; ; n++ {
		name := "phi_tmp" + strconv.Itoa(n)
		if _, taken := e.declNameTypes[name]; taken || e.declaredExterns[name] || e.functionByName[name] != nil {
			continue
		}
		typ := e.declNameTypes[dst]
		e.declNameTypes[name] = typ
		e.edgeTemps = append(e.edgeTemps, Declare(typ, name))
		return name
	}
}
