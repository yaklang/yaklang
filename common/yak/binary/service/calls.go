package service

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

// Calls returns decoded call edges around a focus or the whole graph. It uses
// reify.CallGraph, so multi-hop traversal, reverse walks and the @0xADDR focus
// form share one decoder path with the engine CLI.
func nativeCalls(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	started := time.Now()
	report := schema.New("calls")
	report.Backend = schema.BackendYaklangReify
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)

	direction, reverse, usageErr := callDirection(o)
	if usageErr != nil {
		report.Fail(schema.CodeUsage, usageErr.Error())
		return report, nil
	}
	if o.CallDepth < 0 {
		report.Fail(schema.CodeUsage, "calls: --depth must not be negative")
		return report, nil
	}
	if o.CallAll && (strings.TrimSpace(o.Function) != "" || strings.TrimSpace(o.Address) != "") {
		report.Fail(schema.CodeUsage, "calls accepts --all or a focus, not both")
		return report, nil
	}
	if !o.CallAll && strings.TrimSpace(o.Function) == "" && strings.TrimSpace(o.Address) == "" {
		report.Fail(schema.CodeUsage, "calls requires --func, --addr or --all")
		return report, nil
	}

	boundaries, _, err := discoverBoundaries(ctx, artifact)
	if err != nil {
		return report, mapBackendError(err)
	}
	focus := strings.TrimSpace(o.Function)
	if address := strings.TrimSpace(o.Address); address != "" {
		focus = address
	}
	focus = strings.TrimPrefix(focus, "@")
	graphFocus := focus
	if !o.CallAll {
		address, snapped, focusErr := resolveCallFocus(boundaries, focus)
		if focusErr != nil {
			report.Fail(schema.CodeUsage, focusErr.Error())
			return report, nil
		}
		name := functionNameAt(boundaries, address)
		if snapped {
			report.Diagnostics = append(report.Diagnostics, schema.Diagnostic{
				Severity: "info", Code: "focus_contained",
				Message: fmt.Sprintf("%s is inside %s; focused on the containing function", focus, name),
			})
		}
		report.Functions = []schema.Function{{
			ID: functionID(address, name), Name: name, Address: address,
			Size: functionSizeAt(boundaries, address), Source: "boundary",
			Trusted: true, Confidence: "exact",
		}}
		report.Function = &report.Functions[0]
		graphFocus = fmt.Sprintf("0x%x", address)
	}

	graphOptions := reify.CallGraphOptions{
		Focus: graphFocus, Depth: o.CallDepth, All: o.CallAll,
		Reverse: reverse, MaxRefs: o.MaxRefs,
	}
	var edges []reify.CallEdge
	if o.CallAll || direction != "both" {
		edges, err = reify.CallGraph(ctx, artifact, graphOptions)
		if err != nil {
			return report, mapBackendError(err)
		}
	} else {
		forward, forwardErr := reify.CallGraph(ctx, artifact, reify.CallGraphOptions{
			Focus: graphFocus, Depth: o.CallDepth, MaxRefs: o.MaxRefs,
		})
		if forwardErr != nil {
			return report, mapBackendError(forwardErr)
		}
		backward, backwardErr := reify.CallGraph(ctx, artifact, reify.CallGraphOptions{
			Focus: graphFocus, Depth: o.CallDepth, Reverse: true, MaxRefs: o.MaxRefs,
		})
		if backwardErr != nil {
			return report, mapBackendError(backwardErr)
		}
		edges = append(forward, backward...)
	}
	edges = dedupeCallEdges(edges)

	boundaryIndex := make(map[uint64]core.FunctionBoundary, len(boundaries))
	for _, boundary := range boundaries {
		if _, exists := boundaryIndex[boundary.Address]; !exists {
			boundaryIndex[boundary.Address] = boundary
		}
	}
	report.Calls = make([]schema.CallEdge, 0, len(edges))
	for _, edge := range edges {
		callerName := edge.CallerName
		if callerName == "" && edge.Caller != 0 {
			callerName = indexedFunctionName(boundaryIndex, edge.Caller)
		}
		calleeName := edge.CalleeName
		if calleeName == "" && edge.Callee != 0 {
			calleeName = indexedFunctionName(boundaryIndex, edge.Callee)
		}
		kind := edge.Kind
		if kind == "" {
			kind = "call"
			if edge.Indirect {
				kind = "import"
			}
		}
		report.Calls = append(report.Calls, schema.CallEdge{
			Caller: edge.Caller, CallerName: callerName,
			Callee: edge.Callee, CalleeName: calleeName,
			Site: edge.Site, SiteOffset: callSiteFileOffset(artifact, edge.Site), Kind: kind,
			Resolved:    !edge.Indirect || edge.Callee != 0,
			Instruction: edge.Instruction, Depth: edge.Depth,
			Indirect: edge.Indirect, Slot: edge.Slot,
		})
	}
	sort.SliceStable(report.Calls, func(i, j int) bool {
		if report.Calls[i].Depth != report.Calls[j].Depth {
			return report.Calls[i].Depth < report.Calls[j].Depth
		}
		return report.Calls[i].Site < report.Calls[j].Site
	})
	report.Stats.CallsTotal = len(report.Calls)
	report.Stats.Returned = len(report.Calls)
	report.Stats.ElapsedMS = time.Since(started).Milliseconds()
	return report, nil
}

// callDirection maps the legacy --direction flag onto the reverse walk. The
// default stays both, so the command keeps one hop in each direction.
func callDirection(o nativeOptions) (string, bool, error) {
	direction := strings.ToLower(strings.TrimSpace(o.CallDirection))
	if direction == "" {
		direction = "both"
	}
	if direction != "both" && direction != "callers" && direction != "callees" {
		return "", false, fmt.Errorf("unknown call direction %q: use callers, callees or both", direction)
	}
	reverse := o.CallReverse
	if reverse && direction == "callees" {
		return "", false, fmt.Errorf("--reverse conflicts with --direction callees")
	}
	if reverse {
		direction = "callers"
	}
	return direction, reverse || direction == "callers", nil
}

func dedupeCallEdges(edges []reify.CallEdge) []reify.CallEdge {
	seen := make(map[[3]uint64]bool, len(edges))
	result := make([]reify.CallEdge, 0, len(edges))
	for _, edge := range edges {
		key := [3]uint64{edge.Caller, edge.Callee, edge.Site}
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, edge)
	}
	return result
}

// callSiteFileOffset maps a call site address to its file offset, the same
// value dump and extract accept with --file-offset. A site outside every
// file-backed section has no offset and stays 0 (omitted from JSON).
func callSiteFileOffset(artifact *core.Artifact, address uint64) uint64 {
	if artifact == nil || artifact.Image == nil {
		return 0
	}
	section, ok := artifact.Image.SectionAt(address)
	if !ok || address < section.VirtualAddress || address-section.VirtualAddress >= section.FileSize {
		return 0
	}
	return section.FileOffset + (address - section.VirtualAddress)
}

// resolveCallFocus accepts a symbol name, sub_0xADDR, 0xADDR or @0xADDR. An
// address inside a recovered function snaps to that function, because a call
// site address from disasm is not a function start.
func resolveCallFocus(boundaries []core.FunctionBoundary, focus string) (uint64, bool, error) {
	focus = strings.TrimSpace(focus)
	if focus == "" {
		return 0, false, fmt.Errorf("calls requires --func, --addr or --all")
	}
	for _, boundary := range boundaries {
		if boundary.Name == focus {
			return boundary.Address, false, nil
		}
	}
	// PE32/COFF and Mach-O C symbols carry a leading underscore (_main,
	// _he_gcd) or stdcall decoration (_func@8). Fall back when exact match fails.
	if !strings.HasPrefix(focus, "_") && !strings.HasPrefix(focus, "0x") && !strings.HasPrefix(focus, "sub_0x") {
		prefixed := "_" + focus
		for _, boundary := range boundaries {
			if boundary.Name == prefixed {
				return boundary.Address, false, nil
			}
		}
		prefixAt := prefixed + "@"
		var stdcallAddr uint64
		stdcallMatches := 0
		for _, boundary := range boundaries {
			if isStdcallDecoration(boundary.Name, prefixAt) {
				if stdcallMatches == 0 || boundary.Address != stdcallAddr {
					stdcallMatches++
					stdcallAddr = boundary.Address
				}
			}
		}
		if stdcallMatches == 1 {
			return stdcallAddr, false, nil
		}
	}
	raw := strings.TrimPrefix(focus, "@")
	raw = strings.TrimPrefix(raw, "sub_")
	value, err := strconv.ParseUint(raw, 0, 64)
	if err != nil {
		return 0, false, fmt.Errorf("function %q not found; pass a function name, sub_0xADDR or an address inside a function", focus)
	}
	if value == 0 {
		return 0, false, fmt.Errorf("address 0 is not a function")
	}
	for _, boundary := range boundaries {
		if boundary.Address == value {
			return value, false, nil
		}
	}
	var contained *core.FunctionBoundary
	for index := range boundaries {
		boundary := &boundaries[index]
		if boundary.Size == 0 || value <= boundary.Address || value >= boundary.Address+boundary.Size {
			continue
		}
		if contained == nil || boundary.Size < contained.Size || (boundary.Size == contained.Size && boundary.Address > contained.Address) {
			contained = boundary
		}
	}
	if contained != nil {
		return contained.Address, true, nil
	}
	return 0, false, fmt.Errorf("no function boundary at 0x%x and the address is not inside a recovered function; pass a function name, sub_0xADDR or an address inside a function", value)
}

func indexedFunctionName(index map[uint64]core.FunctionBoundary, address uint64) string {
	if boundary, ok := index[address]; ok && boundary.Name != "" {
		return boundary.Name
	}
	return fmt.Sprintf("sub_0x%x", address)
}

func functionNameAt(boundaries []core.FunctionBoundary, address uint64) string {
	for _, boundary := range boundaries {
		if boundary.Address == address {
			if boundary.Name != "" {
				return boundary.Name
			}
			return fmt.Sprintf("sub_0x%x", address)
		}
	}
	return fmt.Sprintf("sub_0x%x", address)
}

func functionSizeAt(boundaries []core.FunctionBoundary, address uint64) uint64 {
	for _, boundary := range boundaries {
		if boundary.Address == address {
			return boundary.Size
		}
	}
	return 0
}
