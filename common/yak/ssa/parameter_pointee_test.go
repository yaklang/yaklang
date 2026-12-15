package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestToFreeValueRequiresCapture(t *testing.T) {
	for _, free := range []bool{false, true} {
		p := &Parameter{IsFreeValue: free}
		got, ok := ToFreeValue(p)
		require.Equal(t, free, ok)
		if free {
			require.Same(t, p, got)
		} else {
			require.Nil(t, got)
		}
		formal, ok := ToParameter(p)
		require.True(t, ok)
		require.Same(t, p, formal)
	}
}
