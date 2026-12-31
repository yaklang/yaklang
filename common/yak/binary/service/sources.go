package service

import (
	"fmt"
	"strings"
)

// XrefSources is the explicit xref source selection. The zero value means all
// sources, matching the default of reify xref.
type XrefSources struct {
	Instructions bool
	Relocations  bool
	GOT          bool
	DataPointers bool
}

// AllXrefSources selects every source.
func AllXrefSources() XrefSources {
	return XrefSources{Instructions: true, Relocations: true, GOT: true, DataPointers: true}
}

// ParseXrefSources parses "insn,reloc,got,data". Empty and "all" mean every
// source. It is shared by the CLI and the MCP adapter so the two cannot drift.
func ParseXrefSources(raw string) (XrefSources, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "all") {
		return AllXrefSources(), nil
	}
	selected := XrefSources{}
	for _, part := range strings.Split(raw, ",") {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "insn", "instruction", "instructions":
			selected.Instructions = true
		case "reloc", "relocation", "relocations":
			selected.Relocations = true
		case "got", "got_plt", "got/plt":
			selected.GOT = true
		case "data", "data_pointer", "data-pointers", "datapointers":
			selected.DataPointers = true
		case "":
		default:
			return XrefSources{}, fmt.Errorf("unknown xref source %q; use insn,reloc,got,data", part)
		}
	}
	if !selected.Instructions && !selected.Relocations && !selected.GOT && !selected.DataPointers {
		return XrefSources{}, fmt.Errorf("--sources needs at least one of insn,reloc,got,data")
	}
	return selected, nil
}
