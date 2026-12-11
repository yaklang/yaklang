package jq

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestApply(t *testing.T) {
	results, err := Apply(".items[] | .name", map[string]any{
		"items": []any{map[string]any{"name": "a"}, map[string]any{"name": "b"}},
	})
	require.NoError(t, err)
	require.Equal(t, []any{"a", "b"}, results)

	results, err = Apply("map(select(.size > 4096)) | length", []any{
		map[string]any{"size": 100}, map[string]any{"size": 9000},
	})
	require.NoError(t, err)
	require.Equal(t, []any{1}, results)
}

func TestApplyJSON(t *testing.T) {
	raw, err := ApplyJSON(".[] | .name", []byte(`[{"name":"a"},{"name":"b"}]`))
	require.NoError(t, err)
	var values []string
	require.NoError(t, json.Unmarshal(raw, &values))
	require.Equal(t, []string{"a", "b"}, values)

	raw, err = ApplyJSON("length", []byte(`[1,2,3]`))
	require.NoError(t, err)
	require.Equal(t, "3", string(raw))
}

func TestApplyErrorHasOffset(t *testing.T) {
	_, err := Apply(".[", nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "offset")
}
