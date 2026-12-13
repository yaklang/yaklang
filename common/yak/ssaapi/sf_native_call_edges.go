package ssaapi

import (
	"strings"

	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
)

// walkDirectEdges follows direct def/use edges. maxDepth returns the union
// of layers 1..N. The existing getUsers(depth=N) returns exactly layer N.
func walkDirectEdges(roots sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams, direction string) (bool, sfvm.Values, error) {
	if params.Existed("depth") || params.Existed(0) {
		return false, nil, utils.Errorf("%s: use maxDepth for a bounded walk", direction)
	}
	depth := 1
	if params.Existed("maxDepth") {
		depth = params.GetInt("maxDepth")
		if depth < 1 {
			return false, nil, utils.Errorf("%s: maxDepth must be positive", direction)
		}
	}
	var excluded map[sfvm.InstructionKey]struct{}
	if params.Existed("exclude") {
		name := strings.TrimPrefix(params.GetString("exclude"), "$")
		values, ok := frame.GetSymbolByName(name)
		if !ok {
			return false, nil, utils.Errorf("%s: unknown exclusion set %q", direction, name)
		}
		excluded = make(map[sfvm.InstructionKey]struct{}, len(values))
		for _, v := range values {
			if key, ok := sfvm.InstructionKeyOf(v); ok {
				excluded[key] = struct{}{}
			}
		}
	}

	// Match the structure-query scope of the single-step operators.
	var filter sfvm.ValueTraversalFilter
	for _, opt := range frame.GetConfig().RuntimeOptions {
		if f, ok := opt.(sfvm.ValueTraversalFilter); ok {
			filter = f
			break
		}
	}
	current := make(Values, 0, len(roots))
	for _, root := range roots {
		if v, ok := root.(*Value); ok && !v.IsNil() {
			if edgeExcluded(v, excluded) {
				continue
			}
			current = append(current, v)
		}
	}
	ctx := frame.GetContext()
	result := make(sfvm.Values, 0, len(current))
	seen := make(map[sfvm.InstructionKey]*Value, len(current))
	for step := 0; step < depth && len(current) > 0; step++ {
		var layer Values
		pred := frame.WithPredecessorContext(direction)
		for _, parent := range current {
			if ctx != nil && ctx.Err() != nil {
				return false, nil, ctx.Err()
			}
			var edges Values
			if direction == NativeCall_GetOperands {
				if parent.innerUser == nil {
					continue
				}
				edges = parent.GetOperands()
			} else {
				edges = parent.GetUsers()
			}
			if filter != nil {
				edges = FromSFVMValues(filter(ToSFVMValues(edges)))
			}
			for _, child := range edges {
				if child.IsNil() || edgeExcluded(child, excluded) {
					continue
				}
				sfvm.MergeAnchor(parent, child)
				if err := child.AppendPredecessor(parent, pred); err != nil {
					return false, nil, err
				}
				layer = append(layer, child)
			}
		}

		// Finish expanding a whole layer before merging new anchors.
		// Otherwise a longer path can transfer its bits to a shorter path
		// still in the queue, bypassing the depth limit.
		current = layer[:0]
		for _, child := range layer {
			if key, ok := sfvm.InstructionKeyOf(child); ok {
				if previous := seen[key]; previous != nil {
					previous.MergeProvenanceFrom(child)
					if !previous.GetAnchorBitVector().Contains(child.GetAnchorBitVector()) {
						sfvm.MergeAnchor(child, previous)
						current = append(current, child)
					}
					continue
				}
				seen[key] = child
			}
			result = append(result, child)
			current = append(current, child)
		}
	}
	return len(result) > 0, result, nil
}

func edgeExcluded(v *Value, excluded map[sfvm.InstructionKey]struct{}) bool {
	if len(excluded) == 0 {
		return false
	}
	key, ok := sfvm.InstructionKeyOf(v)
	_, blocked := excluded[key]
	return ok && blocked
}
