package service

import (
	"encoding/json"
	"strings"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

// defaultToolOutputLimit mirrors the CLI projection default per command.
func defaultToolOutputLimit(command string) int {
	switch command {
	case "detect", "symbols", "disasm", "calls":
		return -1
	default:
		return 200
	}
}

func toolPrimaryKey(command string) string {
	switch command {
	case "constants", "search":
		return "constants"
	case "xref":
		return "xrefs"
	case "strings":
		return "strings"
	case "relocs":
		return "relocations"
	case "functions":
		return "functions"
	case "sections":
		return "sections"
	case "symbols", "detect":
		return "symbols"
	case "table":
		return "table.rows"
	case "dump":
		return "dump.lines"
	case "dynamic":
		return "dynamic.symbols"
	case "imports":
		return "imports"
	case "calls":
		return "calls"
	case "disasm":
		return "instructions"
	case "explain":
		return "functions"
	case "project":
		return "projects"
	default:
		return ""
	}
}

var toolPrimaryArrays = []string{
	"constants", "xrefs", "strings", "relocations", "functions", "sections",
	"symbols", "related_functions", "dynamic_symbols", "instructions", "imports", "lines",
}

func toolLookupField(record map[string]any, path string) (any, bool) {
	var current any = record
	for _, part := range strings.Split(path, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func toolSetPath(object map[string]any, path string, value any) {
	parts := strings.Split(path, ".")
	current := object
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			return
		}
		current = next
	}
	current[parts[len(parts)-1]] = value
}

func toolNumberValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case json.Number:
		number, err := typed.Float64()
		return number, err == nil
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	}
	return 0, false
}

func toolAppendTruncated(object map[string]any, name string) {
	if name == "" {
		return
	}
	current, _ := object["truncated"].([]any)
	for _, item := range current {
		if item == name {
			return
		}
	}
	object["truncated"] = append(current, name)
}

var toolListTotals = map[string]struct {
	totalKey      string
	truncatedName string
}{
	"symbols":         {"symbols_total", "symbols"},
	"functions":       {"functions_total", "functions"},
	"xrefs":           {"xrefs_total", "xrefs"},
	"constants":       {"constants_total", "constants"},
	"relocations":     {"relocations_total", "relocations"},
	"strings":         {"strings_total", "strings"},
	"sections":        {"sections", "sections"},
	"dynamic.symbols": {"dynamic_symbols_total", "dynamic_symbols"},
	"instructions":    {"instructions", "instructions"},
	"fdes":            {"fde_total", "fdes"},
	"calls":           {"calls_total", "calls"},
	"jump_tables":     {"", "jump_tables"},
	"imports":         {"imports_total", "imports"},
}

func toolUpdateListStats(object map[string]any, key string, limit, returned int, pageCut bool) {
	stats, ok := object["stats"].(map[string]any)
	if !ok {
		stats = map[string]any{}
		object["stats"] = stats
	}
	totals, exists := toolListTotals[key]
	totalKey, truncatedName := "", ""
	if exists {
		totalKey, truncatedName = totals.totalKey, totals.truncatedName
	}
	total := returned
	if totalKey != "" {
		if value, found := toolNumberValue(stats[totalKey]); found && int(value) > total {
			total = int(value)
		}
	}
	stats["limit"] = limit
	stats["returned"] = returned
	stats["total"] = total
	if totalKey != "" {
		stats[totalKey] = total
	}
	if pageCut && total > returned {
		toolAppendTruncated(object, truncatedName)
		if key == "symbols" {
			stats["truncated_symbols"] = total - returned
		}
		if key == "functions" {
			stats["truncated_functions"] = total - returned
		}
	}
}

func toolServicePaged(object map[string]any, limit, returned int) bool {
	stats, ok := object["stats"].(map[string]any)
	if !ok {
		return false
	}
	reported, found := toolNumberValue(stats["returned"])
	if !found || int(reported) != returned {
		return false
	}
	reportedLimit, found := toolNumberValue(stats["limit"])
	return found && int(reportedLimit) == limit
}

func applyToolPaging(object map[string]any, command string, limit, offset int) {
	if object == nil || object["ok"] != true {
		return
	}
	key := ""
	var array []any
	if candidate := toolPrimaryKey(command); candidate != "" {
		if value, ok := toolLookupField(object, candidate); ok {
			if list, ok := value.([]any); ok && (len(list) > 0 || command == "disasm") {
				key, array = candidate, list
			}
		}
		if key == "" {
			return
		}
	}
	if key == "" {
		for _, candidate := range toolPrimaryArrays {
			if value, ok := object[candidate].([]any); ok && len(value) > 0 {
				key, array = candidate, value
				break
			}
		}
	}
	if key == "" {
		return
	}
	if command == "disasm" {
		schema.PageInstructions(object, limit, offset)
		return
	}
	if limit == 0 {
		limit = 200
	}
	returned := len(array)
	paged := toolServicePaged(object, limit, returned)
	available := len(array)
	if !paged {
		if offset > 0 {
			if offset >= len(array) {
				array = nil
			} else {
				array = array[offset:]
			}
		}
		if limit > 0 && len(array) > limit {
			array = array[:limit]
		}
		returned = len(array)
	}
	toolSetPath(object, key, array)
	if !paged && returned != available {
		toolUpdateListStats(object, key, limit, returned, returned < available)
	}
}

func applyToolProjection(object map[string]any, command string, limit, offset int, summary, hex bool) {
	applyToolPaging(object, command, limit, offset)
	if hex {
		schema.HexAddresses(object)
	}
	if summary {
		schema.Summarize(object)
	}
}
