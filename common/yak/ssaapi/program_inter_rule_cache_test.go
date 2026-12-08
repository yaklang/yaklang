package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// YAK_SSA_INTER_RULE_CACHE_ENTRIES overrides the memory-derived
// inter-rule Value cache threshold.  Only a positive integer is an override:
// empty, zero, negative and malformed values keep the memory-derived steps so
// a typo cannot silently disable the bound.
func TestInterRuleStateCacheThresholdEnvOverride(t *testing.T) {
	t.Setenv("YAK_SSA_INTER_RULE_CACHE_ENTRIES", "")
	baseline := resetInterRuleStateCacheThresholdForMemory()
	require.Positive(t, baseline, "the memory-derived threshold must stay positive")

	for raw, want := range map[string]int64{
		"1234":    1234,
		" 2048 ":  2048,
		"1":       1,
		"5000000": 5000000,
	} {
		t.Setenv("YAK_SSA_INTER_RULE_CACHE_ENTRIES", raw)
		require.Equal(t, want, resetInterRuleStateCacheThresholdForMemory(), "override %q", raw)
	}

	for _, raw := range []string{"0", "-1", "abc", "1.5", " "} {
		t.Setenv("YAK_SSA_INTER_RULE_CACHE_ENTRIES", raw)
		require.Equal(t, baseline, resetInterRuleStateCacheThresholdForMemory(), "value %q must not override", raw)
	}
}
