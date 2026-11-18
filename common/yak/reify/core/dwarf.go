package core

import (
	"debug/dwarf"
	"fmt"
)

// DwarfFromSections assembles debug information from the sections of a
// container that does not expose a DWARF reader of its own. The map keys are
// the canonical suffixes: "info", "abbrev", "str", "line", "ranges", "frame",
// "aranges" and "pubnames". A container strips its own section prefix before
// calling, so PE ".debug_info" and Mach-O "__debug_info" both arrive as "info".
func DwarfFromSections(sections map[string][]byte) (*dwarf.Data, error) {
	info := sections["info"]
	abbrev := sections["abbrev"]
	if len(info) == 0 || len(abbrev) == 0 {
		return nil, fmt.Errorf("no DWARF sections")
	}
	return dwarf.New(abbrev, sections["aranges"], sections["frame"], info,
		sections["line"], sections["pubnames"], sections["ranges"], sections["str"])
}
