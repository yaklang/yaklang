package sessionruntime

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/aiconfig"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

func TestConvertStartParamsEnableFunctionCallMode(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	aiconfig.EnsureConfigLoaded()
	previousTiered := consts.GetTieredAIConfig()
	t.Cleanup(func() {
		consts.SetTieredAIConfig(previousTiered)
	})

	for _, tc := range []struct {
		name         string
		provider     string
		enableNative bool
		param        *bool
		want         bool
	}{
		{name: "explicit false forces native action", provider: "openai", param: proto.Bool(false), want: false},
		{name: "explicit true forces function call on script provider", provider: "yak-script", param: proto.Bool(true), want: true},
		{name: "unset falls back to standard provider default", provider: "openai", want: true},
		{name: "unset falls back to script text default", provider: "yak-script", want: false},
		{name: "unset honors script native opt-in", provider: "yak-script", enableNative: true, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			consts.SetTieredAIConfig(&consts.TieredAIConfig{
				Enabled: true,
				IntelligentConfigs: []*ypb.AIModelConfig{{
					ModelName: "session-protocol",
					Provider:  &ypb.ThirdPartyApplicationConfig{Type: tc.provider, EnableNativeToolCalling: tc.enableNative},
				}},
			})

			opts := ConvertStartParamsToReActConfig(&ypb.AIStartParams{EnableFunctionCallMode: tc.param})
			opts = append(opts,
				aicommon.WithDisableAutoSkills(true),
				aicommon.WithDisableCreateDBRuntime(true),
				aicommon.WithFastAICallback(func(aicommon.AICallerConfigIf, *aicommon.AIRequest) (*aicommon.AIResponse, error) {
					t.Error("configuration must not call AI")
					return nil, nil
				}),
			)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			cfg := aicommon.NewConfig(ctx, opts...)
			require.Equal(t, tc.want, cfg.EnableFunctionCallMode)
			require.Equal(t, tc.want, cfg.GetConfigBool("EnableFunctionCallMode"))
		})
	}
}

func TestResolveSessionStartParamsReconnectIgnoresPersistedCallMode(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	aiconfig.EnsureConfigLoaded()
	previousTiered := consts.GetTieredAIConfig()
	t.Cleanup(func() {
		consts.SetTieredAIConfig(previousTiered)
	})
	consts.SetTieredAIConfig(&consts.TieredAIConfig{
		Enabled: true,
		IntelligentConfigs: []*ypb.AIModelConfig{{
			ModelName: "session-protocol",
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai"},
		}},
	})

	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionID := "reconnect-call-mode-" + uuid.NewString()
	_, err = yakit.CreateOrUpdateAISessionMetaOnStart(db, sessionID, &ypb.AIStartParams{
		TimelineSessionID:      sessionID,
		ReviewPolicy:           "yolo",
		EnableFunctionCallMode: proto.Bool(false),
	}, time.Now())
	require.NoError(t, err)

	// Simulate a legacy DB row that still had EnableFunctionCallMode serialized in start_params.
	require.NoError(t, db.Model(&schema.AISession{}).
		Where("session_id = ?", sessionID).
		UpdateColumn("start_params", `{"ReviewPolicy":"yolo","EnableFunctionCallMode":false}`).Error)

	// Reconnecting without EnableFunctionCallMode must not resurrect the legacy value;
	// it keeps other durable session settings while falling back to the provider default.
	resolvedDefault, err := ResolveSessionStartParams(db, sessionID, &ypb.AIStartParams{
		TimelineSessionID:         sessionID,
		PreferSessionCachedConfig: true,
	}, true)
	require.NoError(t, err)
	require.Equal(t, "yolo", resolvedDefault.GetReviewPolicy())
	require.Nil(t, resolvedDefault.EnableFunctionCallMode)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfgDefault := aicommon.NewConfig(ctx, append(
		ConvertStartParamsToReActConfig(resolvedDefault),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
	)...)
	require.True(t, cfgDefault.EnableFunctionCallMode)

	// Reconnecting with an explicit EnableFunctionCallMode honors the connection's value.
	resolvedExplicit, err := ResolveSessionStartParams(db, sessionID, &ypb.AIStartParams{
		TimelineSessionID:         sessionID,
		PreferSessionCachedConfig: true,
		EnableFunctionCallMode:    proto.Bool(false),
	}, true)
	require.NoError(t, err)
	require.NotNil(t, resolvedExplicit.EnableFunctionCallMode)
	require.False(t, resolvedExplicit.GetEnableFunctionCallMode())

	cfgExplicit := aicommon.NewConfig(ctx, append(
		ConvertStartParamsToReActConfig(resolvedExplicit),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
	)...)
	require.False(t, cfgExplicit.EnableFunctionCallMode)
}
