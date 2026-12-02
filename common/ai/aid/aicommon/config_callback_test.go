package aicommon

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestCallbackSnapshotWaitsForHotPatch(t *testing.T) {
	cfg := NewTestConfig(context.Background())
	cfg.m.Lock()
	cfg.setAICallbacksLocked(nil)
	started := make(chan struct{})
	snapshot := make(chan *AICallbacks, 1)
	go func() {
		close(started)
		snapshot <- cfg.GetRawAICallbacks()
	}()
	<-started
	select {
	case <-snapshot:
		cfg.m.Unlock()
		t.Fatal("reader observed a partially installed callback set")
	case <-time.After(50 * time.Millisecond):
	}
	cfg.setQualityPriorityAICallbackFactoryLocked(func(*ypb.AIModelConfig) (AICallbackType, error) { return nil, nil })
	cfg.m.Unlock()
	select {
	case result := <-snapshot:
		require.NotNil(t, result.QualityPriorityRaw)
	case <-time.After(2 * time.Second):
		t.Fatal("reader did not receive the installed callback set")
	}
}

func TestAICallbacksStoreFactories(t *testing.T) {
	cfg := NewTestConfig(context.Background())
	var generated atomic.Int64
	factory := func(*ypb.AIModelConfig) (AICallbackType, error) {
		generated.Add(1)
		return func(i AICallerConfigIf, _ *AIRequest) (*AIResponse, error) {
			rsp := NewAIResponse(i)
			rsp.Close()
			return rsp, nil
		}, nil
	}

	require.NoError(t, WithAICallbacks(&AICallbacks{QualityPriorityRaw: factory})(cfg))
	require.EqualValues(t, 0, generated.Load(), "installing callbacks must not generate")
	require.NotNil(t, cfg.GetQualityPriorityAICallback())
	require.EqualValues(t, 1, generated.Load())
	require.NotNil(t, cfg.GetQualityPriorityAICallback())
	require.EqualValues(t, 2, generated.Load(), "each getter resolves the routing again")
}

func TestGeneratePrimaryAICallbackPassesSnapshotToFactory(t *testing.T) {
	cfg := NewTestConfig(context.Background())
	var seen *ypb.AIModelConfig
	factory := func(model *ypb.AIModelConfig) (AICallbackType, error) {
		seen = model
		return func(i AICallerConfigIf, _ *AIRequest) (*AIResponse, error) {
			rsp := NewAIResponse(i)
			rsp.Close()
			return rsp, nil
		}, nil
	}
	require.NoError(t, WithAICallbacks(&AICallbacks{QualityPriorityRaw: factory})(cfg))

	model := &ypb.AIModelConfig{ModelName: "pinned", Provider: &ypb.ThirdPartyApplicationConfig{Type: "openai"}}
	binding, err := cfg.GeneratePrimaryAICallback(model)
	require.NoError(t, err)
	require.NotNil(t, binding)
	require.NotNil(t, binding.Callback)
	require.NotNil(t, binding.Quality)
	require.Equal(t, "pinned", seen.GetModelName())

	// The binding owns a clone; mutating the caller's protobuf must not retarget
	// a round that already captured its prompt inputs.
	model.ModelName = "mutated-after-generation"
	require.Equal(t, "pinned", binding.ModelConfig.GetModelName())
}

func TestWithAICallback_WrapsTieredCallbacks(t *testing.T) {
	cfg := NewTestConfig(context.Background())

	seen := make(map[string]AICallerConfigIf)
	cb := func(i AICallerConfigIf, req *AIRequest) (*AIResponse, error) {
		seen[req.GetPrompt()] = i
		rsp := NewAIResponse(i)
		rsp.Close()
		return rsp, nil
	}

	require.NoError(t, WithAICallback(cb)(cfg))
	require.NotNil(t, cfg.GetOriginalAICallback())
	require.NotNil(t, cfg.GetQualityPriorityAICallback())
	require.NotNil(t, cfg.GetSpeedPriorityAICallback())
	require.NotNil(t, cfg.GetVisionPriorityAICallback())

	_, err := cfg.GetOriginalAICallback()(cfg, NewAIRequest("original"))
	require.NoError(t, err)
	_, err = cfg.GetQualityPriorityAICallback()(cfg, NewAIRequest("quality"))
	require.NoError(t, err)
	_, err = cfg.GetSpeedPriorityAICallback()(cfg, NewAIRequest("speed"))
	require.NoError(t, err)
	_, err = cfg.GetVisionPriorityAICallback()(cfg, NewAIRequest("vision"))
	require.NoError(t, err)

	origCfg, ok := seen["original"].(*Config)
	require.True(t, ok)
	require.Same(t, cfg, origCfg)

	qualityCfg, ok := seen["quality"].(*tierAwareConsumptionCaller)
	require.True(t, ok)
	require.Equal(t, consts.TierIntelligent, qualityCfg.tier)

	speedCfg, ok := seen["speed"].(*tierAwareConsumptionCaller)
	require.True(t, ok)
	require.Equal(t, consts.TierLightweight, speedCfg.tier)

	visionCfg, ok := seen["vision"].(*tierAwareConsumptionCaller)
	require.True(t, ok)
	require.Equal(t, consts.TierVision, visionCfg.tier)
}

func TestWithAICallback_FunctionCallMode(t *testing.T) {
	callback := func(i AICallerConfigIf, _ *AIRequest) (*AIResponse, error) {
		response := NewAIResponse(i)
		response.Close()
		return response, nil
	}
	for _, tc := range []struct {
		name string
		opts []ConfigOption
		want bool
	}{
		{name: "provider default", want: true},
		{name: "legacy callback", opts: []ConfigOption{WithAICallback(callback)}},
		{name: "explicit native before callback", opts: []ConfigOption{WithEnableFunctionCallMode(true), WithAICallback(callback)}, want: true},
		{name: "explicit native after callback", opts: []ConfigOption{WithAICallback(callback), WithEnableFunctionCallMode(true)}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := NewConfig(context.Background(), tc.opts...)
			require.Equal(t, tc.want, cfg.EnableFunctionCallMode)
			require.Equal(t, tc.want, cfg.GetConfigBool("EnableFunctionCallMode"))
			derived := NewConfig(context.Background(), ConvertConfigToOptions(cfg)...)
			require.Equal(t, tc.want, derived.GetConfigBool("EnableFunctionCallMode"))
		})
	}
}

func TestWithAICallback_WithAICallbackNegative(t *testing.T) {
	consts.SetTieredAIConfig(&consts.TieredAIConfig{
		Enabled:       true,
		RoutingPolicy: consts.PolicyPerformance,
	})
	seen := make(map[string]AICallerConfigIf)
	cfg := NewConfig(context.Background(), WithDisableDynamicPlanning(true),
		WithAICallback(func(i AICallerConfigIf, req *AIRequest) (*AIResponse, error) {
			seen[req.GetPrompt()] = i
			rsp := NewAIResponse(i)
			rsp.Close()
			return rsp, nil
		}))

	require.NotNil(t, cfg.GetOriginalAICallback())
	require.NotNil(t, cfg.GetQualityPriorityAICallback())
	require.NotNil(t, cfg.GetSpeedPriorityAICallback())
	require.NotNil(t, cfg.GetVisionPriorityAICallback())

	_, err := cfg.GetOriginalAICallback()(cfg, NewAIRequest("original"))
	require.NoError(t, err)
	_, err = cfg.GetQualityPriorityAICallback()(cfg, NewAIRequest("quality"))
	require.NoError(t, err)
	_, err = cfg.GetSpeedPriorityAICallback()(cfg, NewAIRequest("speed"))
	require.NoError(t, err)
	_, err = cfg.GetVisionPriorityAICallback()(cfg, NewAIRequest("vision"))
	require.NoError(t, err)

	origCfg, ok := seen["original"].(*Config)
	require.True(t, ok)
	require.Same(t, cfg, origCfg)

	qualityCfg, ok := seen["quality"].(*tierAwareConsumptionCaller)
	require.True(t, ok)
	require.Equal(t, consts.TierIntelligent, qualityCfg.tier)

	speedCfg, ok := seen["speed"].(*tierAwareConsumptionCaller)
	require.True(t, ok)
	require.Equal(t, consts.TierLightweight, speedCfg.tier)

	visionCfg, ok := seen["vision"].(*tierAwareConsumptionCaller)
	require.True(t, ok)
	require.Equal(t, consts.TierVision, visionCfg.tier)
}

func TestWithFastAICallback_OnlySetsOriginal(t *testing.T) {
	cfg := NewTestConfig(context.Background())

	var gotConfig AICallerConfigIf
	cb := func(i AICallerConfigIf, req *AIRequest) (*AIResponse, error) {
		gotConfig = i
		rsp := NewAIResponse(gotConfig)
		rsp.Close()
		return rsp, nil
	}

	require.NoError(t, WithFastAICallback(cb)(cfg))
	require.NotNil(t, cfg.GetOriginalAICallback())
	require.Nil(t, cfg.GetQualityPriorityAICallback())
	require.Nil(t, cfg.GetSpeedPriorityAICallback())
	require.Nil(t, cfg.GetVisionPriorityAICallback())

	_, err := cfg.GetOriginalAICallback()(cfg, NewAIRequest("original"))
	require.NoError(t, err)

	_, ok := gotConfig.(*Config)
	require.True(t, ok)
}

func TestWithAutoTieredAICallback_FallbackWhenTieredDisabled(t *testing.T) {
	originalTiered := consts.GetTieredAIConfig()
	consts.SetTieredAIConfig(nil)
	t.Cleanup(func() {
		consts.SetTieredAIConfig(originalTiered)
	})

	cfg := NewTestConfig(context.Background())

	seen := make(map[string]AICallerConfigIf)
	cb := func(i AICallerConfigIf, req *AIRequest) (*AIResponse, error) {
		seen[req.GetPrompt()] = i
		rsp := NewAIResponse(i)
		rsp.Close()
		return rsp, nil
	}

	require.NoError(t, WithAutoTieredAICallback(cb)(cfg))
	require.NotNil(t, cfg.GetOriginalAICallback())
	require.NotNil(t, cfg.GetQualityPriorityAICallback())
	require.NotNil(t, cfg.GetSpeedPriorityAICallback())
	require.NotNil(t, cfg.GetVisionPriorityAICallback())

	_, err := cfg.GetQualityPriorityAICallback()(cfg, NewAIRequest("quality"))
	require.NoError(t, err)
	_, err = cfg.GetSpeedPriorityAICallback()(cfg, NewAIRequest("speed"))
	require.NoError(t, err)
	_, err = cfg.GetVisionPriorityAICallback()(cfg, NewAIRequest("vision"))
	require.NoError(t, err)

	qualityCfg, ok := seen["quality"].(*tierAwareConsumptionCaller)
	require.True(t, ok)
	require.Equal(t, consts.TierIntelligent, qualityCfg.tier)

	speedCfg, ok := seen["speed"].(*tierAwareConsumptionCaller)
	require.True(t, ok)
	require.Equal(t, consts.TierLightweight, speedCfg.tier)

	visionCfg, ok := seen["vision"].(*tierAwareConsumptionCaller)
	require.True(t, ok)
	require.Equal(t, consts.TierVision, visionCfg.tier)
}
