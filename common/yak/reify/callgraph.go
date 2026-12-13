package reify

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/xref"
)

// CallEdge is one decoded direct call. Caller is the function that contains the
// call site, not the previous instruction of a linear sweep. An indirect call
// through a register or a memory slot has no callee address and is not listed.
type CallEdge struct {
	Caller      uint64 `json:"caller"`
	CallerName  string `json:"caller_name,omitempty"`
	Site        uint64 `json:"site"`
	Instruction string `json:"instruction,omitempty"`
	Callee      uint64 `json:"callee"`
	CalleeName  string `json:"callee_name,omitempty"`
	// Kind is "call" for a call instruction and "tail_call" for a jump that
	// transfers control to another function.
	Kind string `json:"kind,omitempty"`
	// Indirect marks a call through a memory slot. Slot is the slot address; a
	// relocation that names the slot supplies CalleeName.
	Indirect bool   `json:"indirect,omitempty"`
	Slot     uint64 `json:"slot,omitempty"`
	Depth    int    `json:"depth,omitempty"`
}

// CallGraphOptions controls CallGraph. Focus selects one function by name, by
// sub_0xADDR or by 0xADDR. Depth counts hops from the focus: 1 is one hop and
// 0 means every reachable hop. All ignores Focus and returns the whole graph,
// which is what a one-pass export needs. Reverse walks callers instead of
// callees.
type CallGraphOptions struct {
	Focus   string
	Depth   int
	All     bool
	Reverse bool
	MaxRefs int
}

// CallGraphCoverage reports how much of the image the edge list covers. A
// truncated export must say so, otherwise an empty result looks like a function
// without calls.
type CallGraphCoverage struct {
	Source    string `json:"source"`
	Functions int    `json:"functions"`
	Refs      int    `json:"refs"`
	Edges     int    `json:"edges"`
	Truncated bool   `json:"truncated"`
}

// CallGraphResult is an edge list with its coverage.
type CallGraphResult struct {
	Edges    []CallEdge        `json:"edges"`
	Coverage CallGraphCoverage `json:"coverage"`
}

// CallGraph returns direct call edges in one decoder pass. The previous raw
// 0xe8 scan assumed a five-byte call and therefore missed the address-size
// prefixed form; the xref scanner decodes the instruction stream instead.
// isTailJump accepts only an unconditional jump. A conditional branch is a
// control-flow edge inside a function, never a call to another function.
func isTailJump(text string) bool {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false
	}
	switch fields[0] {
	case "jmp", "jmpq", "ljmp", "b":
		return true
	default:
		return false
	}
}

func insideSameFunction(boundaries []core.FunctionBoundary, caller, target uint64) bool {
	if len(boundaries) == 0 {
		return false
	}
	pos := sort.Search(len(boundaries), func(i int) bool {
		return boundaries[i].Address > caller
	}) - 1
	if pos < 0 {
		return false
	}
	boundary := boundaries[pos]
	end := boundary.Address + boundary.Size
	if boundary.Size == 0 {
		if pos+1 < len(boundaries) && boundaries[pos+1].Address > boundary.Address {
			end = boundaries[pos+1].Address
		} else {
			return false
		}
	}
	if caller < boundary.Address || caller >= end {
		return false
	}
	return target >= boundary.Address && target < end
}

func CallGraph(ctx context.Context, artifact *core.Artifact, options CallGraphOptions) ([]CallEdge, error) {
	result, err := CallGraphDetailed(ctx, artifact, options)
	if err != nil {
		return nil, err
	}
	return result.Edges, nil
}

// CallGraphDetailed is CallGraph with coverage. The scan runs without a
// reference cap: a focused query filters the same decoded table that disasm
// prints, so a caller late in a large image must not look like a function
// without calls.
func CallGraphDetailed(ctx context.Context, artifact *core.Artifact, options CallGraphOptions) (*CallGraphResult, error) {
	if artifact == nil {
		return nil, fmt.Errorf("call graph: nil artifact")
	}
	limit := options.MaxRefs
	if limit == 0 {
		limit = -1
	}
	scan, err := xref.Scan(ctx, artifact, xref.Options{
		Discover: true,
		MaxRefs:  limit,
	})
	if err != nil {
		return nil, err
	}
	edges := callEdges(artifact, scan)
	coverage := CallGraphCoverage{
		Source: "xref", Functions: len(scan.Boundaries), Refs: len(scan.Refs),
		Edges: len(edges), Truncated: limit > 0 && len(scan.Refs) >= limit,
	}
	result := &CallGraphResult{Edges: edges, Coverage: coverage}
	if options.All {
		return result, nil
	}
	focus, err := focusAddress(artifact, scan, options.Focus)
	if err != nil {
		return nil, err
	}
	if focus == 0 {
		result.Edges = []CallEdge{}
		return result, nil
	}
	result.Edges = walkCallEdges(edges, focus, options.Depth, options.Reverse)
	return result, nil
}

// importAtSlot joins a GOT/IAT slot to its import. The PE import table is
// authoritative for a PE slot; a relocation covers ELF and a loader that
// records the slot on the imported symbol.
func importAtSlot(artifact *core.Artifact, slot uint64) (string, uint64) {
	if artifact == nil || artifact.Image == nil || slot == 0 {
		return "", 0
	}
	if name := artifact.Image.IATSlots[slot]; name != "" {
		return importName(name), 0
	}
	if relocation, ok := artifact.Image.RelocationAt(slot); ok && relocation.Symbol != "" {
		target := relocation.Value
		if _, ok := artifact.Image.SectionAt(target); !ok {
			target = 0
		}
		return importName(relocation.Symbol), target
	}
	for _, symbol := range artifact.Image.Symbols {
		if symbol.Imported && symbol.Address == slot && symbol.Name != "" {
			return importName(symbol.Name), 0
		}
	}
	return "", 0
}

// importName drops the version suffix an ELF relocation may carry, so
// strrchr@GLIBC_2.2.5 joins the dynsym entry strrchr.
func importName(name string) string {
	if index := strings.Index(name, "@"); index > 0 {
		return name[:index]
	}
	return name
}

func callEdges(artifact *core.Artifact, scan *xref.Result) []CallEdge {
	edges := make([]CallEdge, 0, len(scan.Refs))
	sortedBounds := make([]core.FunctionBoundary, len(scan.Boundaries))
	copy(sortedBounds, scan.Boundaries)
	sort.Slice(sortedBounds, func(i, j int) bool {
		return sortedBounds[i].Address < sortedBounds[j].Address
	})
	names := make(map[uint64]string, len(sortedBounds))
	for _, boundary := range sortedBounds {
		if boundary.Name != "" {
			names[boundary.Address] = boundary.Name
		}
	}
	for _, ref := range scan.Refs {
		if ref.FuncAddress == 0 {
			// An edge with no caller cannot be placed in the call graph.
			continue
		}
		if string(ref.Kind) == string(core.XrefCall) {
			calleeName := names[ref.To]
			if calleeName == "" {
				calleeName = fmt.Sprintf("sub_0x%x", ref.To)
			}
			callerName := ref.FuncName
			if callerName == "" {
				callerName = names[ref.FuncAddress]
			}
			edges = append(edges, CallEdge{
				Caller: ref.FuncAddress, CallerName: callerName, Site: ref.From,
				Instruction: ref.Instruction, Callee: ref.To, CalleeName: calleeName,
			})
			continue
		}
		if ref.Kind == core.XrefJump && isTailJump(ref.Instruction) && !garbageJumpTarget(ref.From, ref.To, ref.Size) && !insideSameFunction(sortedBounds, ref.FuncAddress, ref.To) {
			edge := CallEdge{
				Caller: ref.FuncAddress, CallerName: ref.FuncName, Site: ref.From,
				Instruction: ref.Instruction, Kind: "tail_call", Callee: ref.To,
				CalleeName: names[ref.To],
			}
			if edge.CallerName == "" {
				edge.CallerName = names[ref.FuncAddress]
			}
			if edge.CalleeName == "" {
				edge.CalleeName = fmt.Sprintf("sub_0x%x", ref.To)
			}
			if strings.Contains(ref.Instruction, "ptr [") {
				edge.Indirect = true
				edge.Slot = ref.To
				if artifact != nil && artifact.Image != nil {
					if relocation, ok := artifact.Image.RelocationAt(ref.To); ok && relocation.Symbol != "" {
						edge.CalleeName = importName(relocation.Symbol)
						edge.Callee = relocation.Value
					}
				}
			}
			edges = append(edges, edge)
			continue
		}
		// A tail jump through a GOT/IAT slot is an indirect tail call. The
		// decoder reports the slot as a RIP-relative read, not as XrefJump,
		// so the direct-jump branch above never sees it.
		if isTailJump(ref.Instruction) && strings.Contains(ref.Instruction, "ptr [") && !garbageJumpTarget(ref.From, ref.To, ref.Size) {
			name, target := importAtSlot(artifact, ref.To)
			edge := CallEdge{
				Caller: ref.FuncAddress, CallerName: ref.FuncName, Site: ref.From,
				Instruction: ref.Instruction, Kind: "tail_call", Indirect: true,
				Slot: ref.To, Callee: target, CalleeName: name,
			}
			if edge.CallerName == "" {
				edge.CallerName = names[ref.FuncAddress]
			}
			edges = append(edges, edge)
			continue
		}
		if !strings.HasPrefix(ref.Instruction, "call ") {
			continue
		}
		// A call through a GOT slot has no relocation target of its own: the
		// slot holds the import address at run time. The relocation that names
		// the slot is the join between the call site and the import table.
		edge := CallEdge{
			Caller: ref.FuncAddress, CallerName: ref.FuncName, Site: ref.From,
			Instruction: ref.Instruction, Slot: ref.To, Indirect: true,
		}
		if edge.CallerName == "" {
			edge.CallerName = names[ref.FuncAddress]
		}
		// The slot hold the import address at run time. IATSlots, a relocation
		// or an imported symbol names it; a data-section slot does not.
		edge.CalleeName, edge.Callee = importAtSlot(artifact, ref.To)
		edges = append(edges, edge)
	}
	sort.SliceStable(edges, func(i, j int) bool { return edges[i].Site < edges[j].Site })
	return edges
}

// garbageJumpTarget reports a jump whose target lands inside the instruction
// that performs it. A packed region decodes into such jumps; they are not
// call edges.
func garbageJumpTarget(from, to uint64, size int) bool {
	if size <= 0 {
		return false
	}
	end := from + uint64(size)
	if to >= from && to <= end+2 {
		return true
	}
	return to < from && to+2 >= from
}

// focusAddress accepts a symbol name, sub_0xADDR or 0xADDR. A name that is not
// a known function is an error, not an empty result: a typo must not look like
// a function without calls.
func focusAddress(artifact *core.Artifact, scan *xref.Result, focus string) (uint64, error) {
	focus = strings.TrimSpace(focus)
	if focus == "" {
		return 0, fmt.Errorf("call graph: focus is empty")
	}
	raw := strings.TrimPrefix(focus, "sub_")
	if value, err := strconv.ParseUint(raw, 0, 64); err == nil {
		return value, nil
	}
	if artifact != nil && artifact.Image != nil {
		if entry, ok := artifact.Image.SymbolByName(focus); ok && entry.Address != 0 {
			return entry.Address, nil
		}
	}
	for _, boundary := range scan.Boundaries {
		if boundary.Name == focus {
			return boundary.Address, nil
		}
	}
	return 0, fmt.Errorf("call graph: function %q not found", focus)
}

// walkCallEdges returns the edges of every hop up to depth. An edge joins the
// result when its caller is the focus or a node reached on an earlier hop.
func walkCallEdges(edges []CallEdge, focus uint64, depth int, reverse bool) []CallEdge {
	key := func(edge CallEdge) (uint64, uint64) {
		if reverse {
			return edge.Callee, edge.Caller
		}
		return edge.Caller, edge.Callee
	}
	bySource := make(map[uint64][]int, len(edges))
	for index, edge := range edges {
		source, _ := key(edge)
		bySource[source] = append(bySource[source], index)
	}
	visited := map[uint64]bool{focus: true}
	frontier := []uint64{focus}
	result := make([]CallEdge, 0)
	seen := make(map[int]bool)
	for hop := 1; len(frontier) > 0 && (depth <= 0 || hop <= depth); hop++ {
		var next []uint64
		for _, node := range frontier {
			for _, index := range bySource[node] {
				if seen[index] {
					continue
				}
				seen[index] = true
				edge := edges[index]
				edge.Depth = hop
				result = append(result, edge)
				_, target := key(edge)
				if !visited[target] {
					visited[target] = true
					next = append(next, target)
				}
			}
		}
		frontier = next
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Depth != result[j].Depth {
			return result[i].Depth < result[j].Depth
		}
		return result[i].Site < result[j].Site
	})
	return result
}
