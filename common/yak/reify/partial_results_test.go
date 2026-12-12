package reify_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
)

func TestPartialMemoryEffects(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		partial    bool
	}{
		{"copy", "f348a5c3", true},
		{"fill", "f348abc3", true},
		{"ordinary", "4889f8c3", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := r11Text(t, 0x1000, r11Bytes(t, tc.code))
			result, err := reify.Lift(context.Background(), "", reify.WithArtifact(a),
				reify.WithMode(reify.ModeSource), reify.WithFunction("fixture"))
			require.NoError(t, err)
			defer result.Close()
			require.NotEmpty(t, result.Source)
			require.Equal(t, tc.partial, result.Partial, "%v", result.Diagnostics)
		})
	}
}
