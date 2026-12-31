package schema

import (
	"encoding/json"
	"strconv"
	"strings"
)

// HexAddresses changes only the representation of locations in an OutputValue.
// Keep the typed report numeric. In particular, never round-trip a VA through
// float64: addresses in the upper half of the uint64 range must stay exact.
func HexAddresses(root map[string]any) { hexRecord("", root) }

func hexRecord(parent string, object map[string]any) {
	for key, value := range object {
		switch key {
		case "stats", "coverage", "results":
			// stats.boundaries.plt and similar names are counts. Batch results
			// have already been formatted and measured as individual reports.
			continue
		case "rows":
			if parent == "table" {
				hexTablePointers(object)
			}
			continue // These are user-defined columns, not schema field names.
		}
		switch v := value.(type) {
		case map[string]any:
			hexRecord(key, v)
		case []any:
			for i, item := range v {
				if row, ok := item.(map[string]any); ok {
					hexRecord(key, row)
				} else if parent == "jump_tables" && key == "targets" {
					v[i] = hexNumber(item)
				}
			}
		case json.Number:
			switch key {
			case "address", "file_offset", "section_offset", "offset", "vaddr", "paddr",
				"entry_point", "e_entry", "e_phoff", "e_shoff", "pc_begin", "base",
				"from", "from_address", "to", "function", "caller", "callee", "site", "site_offset",
				"call_target", "target_address", "table_address", "conflicts_with", "slot", "got", "plt",
				"pointer_value", "resolved_address", "entry_address", "virtual_address", "image_base":
				object[key] = hexNumber(v)
			case "value":
				if parent == "relocations" || ((parent == "extract" || parent == "extracts") && object["pointer_value"] != nil) {
					object[key] = hexNumber(v)
				}
			}
		}
	}
}

func hexTablePointers(table map[string]any) {
	fields, _ := table["fields"].([]any)
	rows, _ := table["rows"].([]any)
	for _, f := range fields {
		field, _ := f.(map[string]any)
		if field["type"] != "ptr" {
			continue
		}
		name, _ := field["name"].(string)
		for _, r := range rows {
			row, _ := r.(map[string]any)
			if value, ok := row[name]; ok {
				row[name] = hexNumber(value) // a dereferenced string stays a string
			}
		}
	}
}

func hexNumber(v any) any {
	n, ok := v.(json.Number)
	if !ok {
		return v
	}
	digits, negative := strings.CutPrefix(n.String(), "-")
	u, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return v
	}
	s := "0x" + strconv.FormatUint(u, 16)
	if negative {
		return "-" + s
	}
	return s
}
