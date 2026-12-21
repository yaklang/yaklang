package aispec

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNormalizeAndLowestSupportedEfforts(t *testing.T) {
	assert.Nil(t, NormalizeSupportedEfforts(nil))
	assert.Nil(t, NormalizeSupportedEfforts([]string{"", "auto", "unknown"}))

	got := NormalizeSupportedEfforts([]string{"HIGH", "low", "off", "low", "max", "medium", "xhigh"})
	assert.Equal(t, []string{"none", "low", "medium", "high", "xhigh", "max"}, got)

	assert.Equal(t, []string{"xhigh", "max"}, ExtractExtendedEfforts(got))
	assert.Nil(t, ExtractExtendedEfforts([]string{"low", "medium", "high"}))

	lowest, ok := LowestSupportedEffort([]string{"high", "low", "medium"})
	assert.True(t, ok)
	assert.Equal(t, "low", lowest)

	lowest, ok = LowestSupportedEffort([]string{"high", "none"})
	assert.True(t, ok)
	assert.Equal(t, "none", lowest)

	lowest, ok = LowestSupportedEffort(nil)
	assert.False(t, ok)
	assert.Equal(t, "", lowest)
}

func TestClampThinkingLevelToSupported(t *testing.T) {
	tests := []struct {
		name            string
		requested       string
		supported       []string
		supportedProbed bool
		legacyExtended  []string
		want            string
	}{
		{
			name:            "legacy unprobed clamps xhigh to high",
			requested:       "xhigh",
			supportedProbed: false,
			want:            "high",
		},
		{
			name:            "legacy unprobed preserves none",
			requested:       "none",
			supportedProbed: false,
			want:            "none",
		},
		{
			name:            "probed without none clamps none to low",
			requested:       "none",
			supported:       []string{"low", "medium", "high"},
			supportedProbed: true,
			want:            "low",
		},
		{
			name:            "probed without none clamps max to high",
			requested:       "max",
			supported:       []string{"low", "medium", "high"},
			supportedProbed: true,
			want:            "high",
		},
		{
			name:            "probed sparse low/high clamps medium down to low",
			requested:       "medium",
			supported:       []string{"low", "high"},
			supportedProbed: true,
			want:            "low",
		},
		{
			name:            "probed only high clamps low up to high",
			requested:       "low",
			supported:       []string{"high"},
			supportedProbed: true,
			want:            "high",
		},
		{
			name:            "probed only none does not disable thinking when caller asks high",
			requested:       "high",
			supported:       []string{"none"},
			supportedProbed: true,
			want:            "",
		},
		{
			name:            "probed only none keeps none",
			requested:       "none",
			supported:       []string{"none"},
			supportedProbed: true,
			want:            "none",
		},
		{
			name:            "probed empty omits all thinking levels",
			requested:       "none",
			supported:       nil,
			supportedProbed: true,
			want:            "",
		},
		{
			name:            "auto stays empty",
			requested:       "auto",
			supported:       []string{"low", "medium", "high"},
			supportedProbed: true,
			want:            "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClampThinkingLevelToSupported(tt.requested, tt.supported, tt.supportedProbed, tt.legacyExtended)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestClassifyThinkingEffortError(t *testing.T) {
	assert.Equal(t, ThinkingErrUnsupportedParam,
		ClassifyThinkingEffortError(400, `{"error":{"message":"Unknown parameter: 'reasoning_effort'"}}`, nil))
	assert.Equal(t, ThinkingErrUnsupportedParam,
		ClassifyThinkingEffortError(422, `{"detail":[{"type":"extra_forbidden","loc":["body","thinking"]}]}`, nil))
	assert.Equal(t, ThinkingErrUnsupportedValue,
		ClassifyThinkingEffortError(400, `{"error":{"message":"Invalid value: 'none'. Supported values are: 'low', 'medium', 'high'."}}`, nil))
	assert.Equal(t, ThinkingErrUnsupportedValue,
		ClassifyThinkingEffortError(400, `{"error":{"message":"thinking cannot be disabled for this model"}}`, nil))
	assert.Equal(t, ThinkingErrOpaqueClientError,
		ClassifyThinkingEffortError(400, `{"code":400,"msg":"参数非法"}`, nil))
	assert.Equal(t, ThinkingErrOtherClientError,
		ClassifyThinkingEffortError(400, `{"error":{"message":"maximum context length exceeded"}}`, nil))
	assert.Equal(t, ThinkingErrOtherClientError,
		ClassifyThinkingEffortError(400, `{"error":{"message":"model 'foo' does not exist"}}`, nil))
	assert.Equal(t, ThinkingErrOtherClientError,
		ClassifyThinkingEffortError(400, "", &PromptOverflowError{Cause: errors.New("HTTP 400: too many tokens")}))
	assert.Equal(t, ThinkingErrTransient,
		ClassifyThinkingEffortError(429, `{"error":{"message":"rate limit"}}`, nil))
	assert.Equal(t, ThinkingErrTransient,
		ClassifyThinkingEffortError(502, "bad gateway", nil))
	assert.Equal(t, ThinkingErrTransient,
		ClassifyThinkingEffortError(401, `{"error":{"message":"unauthorized"}}`, nil))
	assert.Equal(t, ThinkingErrTransient,
		ClassifyThinkingEffortError(0, "", errors.New("dial tcp 10.0.0.1:8000: connection refused")))

	// IsUnrecoverableInput returns true for explicit thinking effort 400s, false for opaque/transient.
	assert.True(t, IsUnrecoverableInput(errors.New(`AI provider returned HTTP 400: {"error":{"message":"Invalid value: 'none' for reasoning_effort"}}`)))
	assert.False(t, IsUnrecoverableInput(errors.New(`AI provider returned HTTP 400: {"msg":"参数错误"}`)))
	assert.False(t, IsUnrecoverableInput(errors.New(`AI provider returned HTTP 502: bad gateway`)))
}
