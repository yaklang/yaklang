package ssaconfig

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateRuleLanguage(t *testing.T) {
	sourceOnly := []string{"dockerfile", "kubernetes", "ruby", "solidity", "swift", "terraform"}
	for _, name := range sourceOnly {
		t.Run(name+"/source", func(t *testing.T) {
			got, err := ValidateRuleLanguage(name, true)
			require.NoError(t, err)
			require.Equal(t, Language(name), got)
		})
		t.Run(name+"/non-source", func(t *testing.T) {
			_, err := ValidateRuleLanguage(name, false)
			require.Error(t, err)
		})
	}

	t.Run("case and space normalization", func(t *testing.T) {
		got, err := ValidateRuleLanguage("  DOCKERFILE ", true)
		require.NoError(t, err)
		require.Equal(t, Language("dockerfile"), got)
	})

	t.Run("compile language stays canonical", func(t *testing.T) {
		got, err := ValidateRuleLanguage("go", true)
		require.NoError(t, err)
		require.Equal(t, GO, got)
	})

	t.Run("unknown language is still rejected", func(t *testing.T) {
		_, err := ValidateRuleLanguage("unknown-test-language", true)
		require.Error(t, err)
	})

	t.Run("empty language stays empty", func(t *testing.T) {
		got, err := ValidateRuleLanguage("", true)
		require.NoError(t, err)
		require.Equal(t, Language(""), got)
	})
}
