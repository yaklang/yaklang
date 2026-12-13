package reify

import (
	"context"
	"sort"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// ImportReachability answers one question about the import table: does the
// image call this imported function, and from which function. An unreachable
// entry is still listed, because an import that is never called is evidence of
// a compiled-out feature or of a call reached through a pointer.
type ImportReachability struct {
	Name       string `json:"name"`
	Library    string `json:"library,omitempty"`
	Address    uint64 `json:"address,omitempty"`
	PLT        uint64 `json:"plt,omitempty"`
	Reachable  bool   `json:"reachable"`
	Caller     uint64 `json:"caller,omitempty"`
	CallerName string `json:"caller_name,omitempty"`
	Site       uint64 `json:"site,omitempty"`
	CallSites  int    `json:"call_sites,omitempty"`
	// Indirect marks a call through a GOT slot. Slot is the dereferenced slot;
	// a binary without a PLT reaches its imports this way.
	Indirect bool   `json:"indirect,omitempty"`
	Slot     uint64 `json:"slot,omitempty"`
}

// DynamicReachability joins the import table with the decoded call graph. A
// call to an imported function lands on its PLT stub, so the stub address from
// the loader hints is what makes the join possible.
func DynamicReachability(ctx context.Context, artifact *core.Artifact) ([]ImportReachability, error) {
	if artifact == nil || artifact.Image == nil {
		return []ImportReachability{}, nil
	}
	pltNames := map[uint64]string{}
	if artifact.Hints != nil {
		for _, entry := range artifact.Hints.PLTTargets {
			if entry.Address != 0 && entry.Name != "" {
				pltNames[entry.Address] = entry.Name
			}
		}
	}
	edges, err := CallGraph(ctx, artifact, CallGraphOptions{All: true})
	if err != nil {
		return nil, err
	}
	byName := map[string][]CallEdge{}
	for _, edge := range edges {
		pltName := pltNames[edge.Callee]
		if pltName != "" {
			byName[pltName] = append(byName[pltName], edge)
		}
		if edge.CalleeName != "" {
			imp := importName(edge.CalleeName)
			if imp != "" && imp != pltName {
				byName[imp] = append(byName[imp], edge)
			}
		}
	}
	entries := make([]ImportReachability, 0)
	seen := make(map[string]bool)
	for _, entry := range artifact.Image.Symbols {
		if !entry.Imported && !entry.Dynamic {
			continue
		}
		if entry.Name == "" || seen[entry.Name] {
			continue
		}
		seen[entry.Name] = true
		item := ImportReachability{Name: entry.Name, Library: entry.Library, Address: entry.Address}
		for address, name := range pltNames {
			if importName(name) == importName(entry.Name) {
				item.PLT = address
				break
			}
		}
		if calls := byName[entry.Name]; len(calls) > 0 {
			sort.SliceStable(calls, func(i, j int) bool { return calls[i].Site < calls[j].Site })
			item.Reachable = true
			item.Caller = calls[0].Caller
			item.CallerName = calls[0].CallerName
			item.Site = calls[0].Site
			item.CallSites = len(calls)
			item.Indirect = calls[0].Indirect
			item.Slot = calls[0].Slot
		}
		entries = append(entries, item)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Reachable != entries[j].Reachable {
			return entries[i].Reachable
		}
		return entries[i].Name < entries[j].Name
	})
	return entries, nil
}
