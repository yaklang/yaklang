package sfvm

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type fixedGraphScope struct{ values Values }

func (s fixedGraphScope) FilterGraphValues(Values) Values { return s.values }

func TestGraphScopeIsFrameLocalAndInnermost(t *testing.T) {
	a, b := &SimpleValue{}, &SimpleValue{}
	first := &SFFrame{config: NewConfig(WithGraphValueScope(fixedGraphScope{ValuesOf(a)}), WithRuntimeOption("caller-only"))}
	second := &SFFrame{config: first.config.Copy()}
	require.Empty(t, second.config.RuntimeOptions, "graph scope must not change condition runtime-option inheritance")
	WithGraphValueScope(fixedGraphScope{ValuesOf(b)})(second.config)
	got, err := second.scopedGraphValues(nil, nil)
	require.NoError(t, err)
	require.Equal(t, ValuesOf(b), got)
	got, err = first.scopedGraphValues(nil, nil)
	require.NoError(t, err)
	require.Equal(t, ValuesOf(a), got)
	require.Len(t, first.config.RuntimeOptions, 1)

	inherited := &Config{}
	WithConfig(second.config)(inherited)
	got, err = (&SFFrame{config: inherited}).scopedGraphValues(nil, nil)
	require.NoError(t, err)
	require.Equal(t, ValuesOf(b), got)
	WithGraphValueScope(fixedGraphScope{ValuesOf(a)})(inherited)
	got, err = second.scopedGraphValues(nil, nil)
	require.NoError(t, err)
	require.Equal(t, ValuesOf(b), got, "a nested scope must not mutate its caller")

	failure := errors.New("navigation failure")
	got, err = first.scopedGraphValues(ValuesOf(b), failure)
	require.ErrorIs(t, err, failure)
	require.Equal(t, ValuesOf(b), got)
	got, err = (&SFFrame{config: &Config{}}).scopedGraphValues(ValuesOf(b), nil)
	require.NoError(t, err)
	require.Equal(t, ValuesOf(b), got, "unscoped queries keep their graph")
}
