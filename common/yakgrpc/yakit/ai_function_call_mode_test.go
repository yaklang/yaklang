package yakit

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

func TestSessionStartParamsEnableFunctionCallModeMergeAndOverlay(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cached  *bool
		request *bool
		want    *bool
	}{
		{name: "both unset", cached: nil, request: nil, want: nil},
		{name: "cached false", cached: proto.Bool(false), request: nil, want: proto.Bool(false)},
		{name: "cached true", cached: proto.Bool(true), request: nil, want: proto.Bool(true)},
		{name: "request false", cached: nil, request: proto.Bool(false), want: proto.Bool(false)},
		{name: "request true", cached: nil, request: proto.Bool(true), want: proto.Bool(true)},
		{name: "request false overrides cached true", cached: proto.Bool(true), request: proto.Bool(false), want: proto.Bool(false)},
		{name: "request true overrides cached false", cached: proto.Bool(false), request: proto.Bool(true), want: proto.Bool(true)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cached := &ypb.AIStartParams{EnableFunctionCallMode: tc.cached}
			request := &ypb.AIStartParams{EnableFunctionCallMode: tc.request}

			merged := MergeCachedAISessionStartParams(cached, request)
			require.Equal(t, tc.want != nil, merged.EnableFunctionCallMode != nil)
			if tc.want != nil {
				require.Equal(t, *tc.want, merged.GetEnableFunctionCallMode())
				if tc.request != nil {
					require.NotSame(t, merged.EnableFunctionCallMode, request.EnableFunctionCallMode)
				} else {
					require.NotSame(t, merged.EnableFunctionCallMode, cached.EnableFunctionCallMode)
				}
			}

			overlaid := OverlayAISessionStartParams(cached, request)
			require.Equal(t, tc.want != nil, overlaid.EnableFunctionCallMode != nil)
			if tc.want != nil {
				require.Equal(t, *tc.want, overlaid.GetEnableFunctionCallMode())
				if tc.request != nil {
					require.NotSame(t, overlaid.EnableFunctionCallMode, request.EnableFunctionCallMode)
				} else {
					require.NotSame(t, overlaid.EnableFunctionCallMode, cached.EnableFunctionCallMode)
				}
			}
		})
	}
}

func TestMergeCachedAISessionStartParamsEnableFunctionCallModeNilInputs(t *testing.T) {
	require.Nil(t, MergeCachedAISessionStartParams(nil, nil))
	require.Nil(t, OverlayAISessionStartParams(nil, nil))

	cached := &ypb.AIStartParams{EnableFunctionCallMode: proto.Bool(false)}
	merged := MergeCachedAISessionStartParams(cached, nil)
	require.NotNil(t, merged.EnableFunctionCallMode)
	require.False(t, merged.GetEnableFunctionCallMode())
	require.NotSame(t, merged.EnableFunctionCallMode, cached.EnableFunctionCallMode)

	overlaid := OverlayAISessionStartParams(nil, cached)
	require.NotNil(t, overlaid.EnableFunctionCallMode)
	require.False(t, overlaid.GetEnableFunctionCallMode())
	require.NotSame(t, overlaid.EnableFunctionCallMode, cached.EnableFunctionCallMode)
}
