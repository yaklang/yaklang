package sessionruntime

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/aiconfig"
	"github.com/yaklang/yaklang/common/consts"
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
