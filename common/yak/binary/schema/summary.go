package schema

import "strings"

// Summarize keeps the first and last samples of every array and leaves the
// counters in stats untouched. Section samples always retain the key sections
// and report the omitted count in stats.sections_omitted.
func Summarize(object map[string]any) {
	summarizeValue(object, object, "")
}

func summarizeValue(value any, root map[string]any, prefix string) {
	object, ok := value.(map[string]any)
	if !ok {
		return
	}
	for field, item := range object {
		path := field
		if prefix != "" {
			path = prefix + "." + field
		}
		switch typed := item.(type) {
		case []any:
			if path == "sections" {
				// Section samples must never hide the payload. Keep the first
				// and last three rows plus the sections a reader always needs.
				sample, omitted := summarizeSections(typed)
				object[field] = sample
				if omitted > 0 {
					appendSummaryTruncated(root, path)
				}
				setStatsCount(root, "sections_omitted", omitted)
				continue
			}
			if len(typed) > 6 {
				sample := make([]any, 0, 6)
				sample = append(sample, typed[:3]...)
				sample = append(sample, typed[len(typed)-3:]...)
				object[field] = sample
				appendSummaryTruncated(root, path)
			}
		case map[string]any:
			summarizeValue(typed, root, path)
		}
	}
}

// summarizeSections keeps the first and last samples and every key section, so
// --summary never hides .text, .rodata, .data or .bun. It returns the sample and
// the number of omitted rows.
func summarizeSections(array []any) ([]any, int) {
	keep := make([]bool, len(array))
	for index := 0; index < len(array) && index < 3; index++ {
		keep[index] = true
	}
	for index := len(array) - 3; index < len(array); index++ {
		if index >= 0 {
			keep[index] = true
		}
	}
	for index, item := range array {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if name, _ := record["name"].(string); keySection(name) {
			keep[index] = true
		}
	}
	sample := make([]any, 0, len(array))
	for index, item := range array {
		if keep[index] {
			sample = append(sample, item)
		}
	}
	return sample, len(array) - len(sample)
}

// keySection is the set --summary always keeps: the executable body, read-only
// data, writable data and the Bun payload.
func keySection(name string) bool {
	for _, key := range []string{".text", ".rodata", ".data", ".bun"} {
		if name == key || strings.HasPrefix(name, key+".") {
			return true
		}
	}
	return false
}

func setStatsCount(root map[string]any, key string, value int) {
	stats, ok := root["stats"].(map[string]any)
	if !ok {
		stats = map[string]any{}
		root["stats"] = stats
	}
	stats[key] = value
}

func appendSummaryTruncated(object map[string]any, name string) {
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
