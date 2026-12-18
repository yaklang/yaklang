package yakit

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

func TestSessionStartParamsEnableFunctionCallModeIsNotPersisted(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	for _, tc := range []struct {
		name  string
		value *bool
	}{
		{name: "false", value: proto.Bool(false)},
		{name: "true", value: proto.Bool(true)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sessionID := "call-mode-session-" + uuid.NewString()
			_, err := CreateOrUpdateAISessionMetaOnStart(db, sessionID, &ypb.AIStartParams{
				TimelineSessionID:      sessionID,
				ReviewPolicy:           "yolo",
				EnableFunctionCallMode: tc.value,
			}, time.Now())
			require.NoError(t, err)

			stored, err := GetAISessionMetaBySessionID(db, sessionID)
			require.NoError(t, err)
			require.NotContains(t, stored.StartParams, "EnableFunctionCallMode", "call mode must not be persisted in session start_params")

			params, err := UnmarshalAISessionStartParams(stored.StartParams)
			require.NoError(t, err)
			require.Nil(t, params.EnableFunctionCallMode)
			require.Equal(t, "yolo", params.GetReviewPolicy())
		})
	}
}

func TestSessionStartParamsEnableFunctionCallModeMergeAndOverlay(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cached  *bool
		request *bool
		want    *bool
	}{
		{name: "both unset", cached: nil, request: nil, want: nil},
		{name: "stale cached false is ignored when request omits it", cached: proto.Bool(false), request: nil, want: nil},
		{name: "stale cached true is ignored when request omits it", cached: proto.Bool(true), request: nil, want: nil},
		{name: "request false", cached: nil, request: proto.Bool(false), want: proto.Bool(false)},
		{name: "request true", cached: nil, request: proto.Bool(true), want: proto.Bool(true)},
		{name: "request false overrides stale cached true", cached: proto.Bool(true), request: proto.Bool(false), want: proto.Bool(false)},
		{name: "request true overrides stale cached false", cached: proto.Bool(false), request: proto.Bool(true), want: proto.Bool(true)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cached := &ypb.AIStartParams{EnableFunctionCallMode: tc.cached}
			request := &ypb.AIStartParams{EnableFunctionCallMode: tc.request}

			merged := MergeCachedAISessionStartParams(cached, request)
			require.Equal(t, tc.want != nil, merged.EnableFunctionCallMode != nil)
			if tc.want != nil {
				require.Equal(t, *tc.want, merged.GetEnableFunctionCallMode())
				require.NotSame(t, merged.EnableFunctionCallMode, request.EnableFunctionCallMode)
			}

			// Overlay updates durable session start_params and must never keep or write EnableFunctionCallMode.
			overlaid := OverlayAISessionStartParams(cached, request)
			require.Nil(t, overlaid.EnableFunctionCallMode)
		})
	}
}

func TestMergeCachedAISessionStartParamsEnableFunctionCallModeNilInputs(t *testing.T) {
	require.Nil(t, MergeCachedAISessionStartParams(nil, nil))
	require.Nil(t, OverlayAISessionStartParams(nil, nil))

	cached := &ypb.AIStartParams{EnableFunctionCallMode: proto.Bool(false)}
	merged := MergeCachedAISessionStartParams(cached, nil)
	require.Nil(t, merged.EnableFunctionCallMode)

	requestOnly := MergeCachedAISessionStartParams(nil, cached)
	require.NotNil(t, requestOnly.EnableFunctionCallMode)
	require.False(t, requestOnly.GetEnableFunctionCallMode())
	require.NotSame(t, requestOnly.EnableFunctionCallMode, cached.EnableFunctionCallMode)

	require.Nil(t, OverlayAISessionStartParams(nil, cached).EnableFunctionCallMode)
	require.Nil(t, OverlayAISessionStartParams(cached, nil).EnableFunctionCallMode)
}
