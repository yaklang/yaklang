package schema

import (
	"fmt"
	"strings"
)

// DeprecatedAIToolNames reserves retired names across discovery, storage and
// invocation. Return a fresh slice so callers cannot mutate the policy.
func DeprecatedAIToolNames() []string {
	return []string{"analyze_pcap", "decrypt_pcap", "analyze_challenge_pcap"}
}

// AIToolReplacementNames returns the canonical tools that replace a retired AI
// tool. Legacy Forge configurations use these names during compatibility
// resolution; the retired tool name itself stays unavailable.
func AIToolReplacementNames(name string) []string {
	switch strings.TrimSpace(name) {
	case "analyze_pcap", "decrypt_pcap", "analyze_challenge_pcap":
		return []string{"load_pcapfile", "query_pcapdb", "manage_pcapdb"}
	default:
		return nil
	}
}

// ExpandLegacyAIToolNames expands retired AI tool references into their
// canonical replacement tools, trims surrounding whitespace and removes
// duplicates while preserving request order.
func ExpandLegacyAIToolNames(names []string) []string {
	out := make([]string, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	appendName := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	for _, name := range names {
		if replacements := AIToolReplacementNames(name); len(replacements) > 0 {
			for _, replacement := range replacements {
				appendName(replacement)
			}
			continue
		}
		appendName(name)
	}
	return out
}

// AIToolDeprecationError also supplies migration instructions for old sessions
// and callers that still remember a retired tool name.
func AIToolDeprecationError(name string) error {
	switch name {
	case "analyze_pcap", "decrypt_pcap", "analyze_challenge_pcap":
		return fmt.Errorf("AI tool %q has been deprecated and removed (已废弃并移除). 请改用 pcapdb 流量分析系统: load_pcapfile with {\"pcapfile\":\"/absolute/path/capture.pcapng\"} imports the capture and returns dataset_id; query_pcapdb with {\"id\":\"<dataset_id>\",\"query_type\":\"metadata\"} inspects it, then use protocols/fields/sessions/streams/details for analysis; manage_pcapdb manages datasets. query_pcapdb also accepts pcapfile instead of id for automatic import. Do not retry the retired tool or translate its legacy parameters blindly", name)
	default:
		return nil
	}
}
