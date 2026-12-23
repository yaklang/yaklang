package schema

import (
	"strings"
	"testing"
)

func TestExpandLegacyAIToolNames(t *testing.T) {
	replacements := []string{"load_pcapfile", "query_pcapdb", "manage_pcapdb"}
	for _, retired := range DeprecatedAIToolNames() {
		if got := ExpandLegacyAIToolNames([]string{retired}); !equalStrings(got, replacements) {
			t.Fatalf("ExpandLegacyAIToolNames(%q) = %v, want %v", retired, got, replacements)
		}
		if err := AIToolDeprecationError(retired); err == nil || !strings.Contains(err.Error(), "load_pcapfile") {
			t.Fatalf("retired tool %q must keep its migration error, got %v", retired, err)
		}
	}
	got := ExpandLegacyAIToolNames([]string{" ip_info ", "analyze_pcap", "load_pcapfile", "decrypt_pcap", "read_file", ""})
	want := []string{"ip_info", "load_pcapfile", "query_pcapdb", "manage_pcapdb", "read_file"}
	if !equalStrings(got, want) {
		t.Fatalf("ExpandLegacyAIToolNames() = %v, want %v", got, want)
	}
	if err := AIToolDeprecationError("load_pcapfile"); err != nil {
		t.Fatalf("canonical replacement must stay available, got %v", err)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
