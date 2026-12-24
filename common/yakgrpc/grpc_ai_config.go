package yakgrpc

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func (s *Server) GetAIGlobalConfig(ctx context.Context, _ *ypb.Empty) (*ypb.AIGlobalConfig, error) {
	cfg, err := yakit.GetAIGlobalConfig(s.GetProfileDatabase())
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		return &ypb.AIGlobalConfig{}, nil
	}
	return cfg, nil
}

func (s *Server) SetAIGlobalConfig(ctx context.Context, cfg *ypb.AIGlobalConfig) (*ypb.Empty, error) {
	if cfg == nil {
		return nil, utils.Error("config is nil")
	}
	// Bound discovery across the entire save, even when many models were edited.
	discoveryCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	discovered := make(map[*ypb.AIModelConfig]bool)
	for _, models := range [][]*ypb.AIModelConfig{cfg.GetIntelligentModels(), cfg.GetLightweightModels(), cfg.GetVisionModels()} {
		for _, model := range models {
			if model == nil || model.SupportsImageInput != nil || discoveryCtx.Err() != nil {
				continue
			}
			if support := ai.DiscoverModelImageInput(discoveryCtx, model); support != nil {
				discovered[model] = *support
			}
		}
	}
	normalized, err := yakit.SetAIGlobalConfig(s.GetProfileDatabase(), cfg, discovered)
	if err != nil {
		return nil, err
	}
	if err := yakit.ApplyAIGlobalConfig(s.GetProfileDatabase(), normalized); err != nil {
		return nil, err
	}
	return &ypb.Empty{}, nil
}

func (s *Server) ListAIProviders(ctx context.Context, _ *ypb.Empty) (*ypb.ListAIProvidersResponse, error) {
	providers, err := yakit.ListAIProviders(s.GetProfileDatabase())
	if err != nil {
		return nil, err
	}
	return &ypb.ListAIProvidersResponse{Providers: providers}, nil
}

func (s *Server) QueryAIProvider(ctx context.Context, req *ypb.QueryAIProvidersRequest) (*ypb.QueryAIProvidersResponse, error) {
	if req == nil {
		req = &ypb.QueryAIProvidersRequest{}
	}

	paging := req.GetPagination()
	if paging == nil {
		paging = &ypb.Paging{Page: 1, Limit: 10, OrderBy: "id", Order: "asc"}
	}
	if paging.GetPage() <= 0 {
		paging.Page = 1
	}
	if paging.GetLimit() == 0 {
		paging.Limit = 10
	}
	if paging.GetRawOrder() == "" && paging.GetOrderBy() == "" {
		paging.OrderBy = "id"
	}
	if paging.GetRawOrder() == "" && paging.GetOrder() == "" {
		paging.Order = "asc"
	}

	pag, providers, err := yakit.QueryAIProviders(s.GetProfileDatabase(), req.GetFilter(), paging)
	if err != nil {
		return nil, err
	}

	resp := &ypb.QueryAIProvidersResponse{
		Pagination: &ypb.Paging{
			Page:    int64(pag.Page),
			Limit:   int64(pag.Limit),
			OrderBy: paging.GetOrderBy(),
			Order:   paging.GetOrder(),
		},
		Total: int64(pag.TotalRecord),
	}

	resp.Providers = providers

	return resp, nil
}

func (s *Server) UpsertAIProvider(ctx context.Context, req *ypb.UpsertAIProviderRequest) (*ypb.UpsertAIProviderResponse, error) {
	if req == nil || req.Provider == nil || req.Provider.Config == nil {
		return nil, utils.Error("provider config is required")
	}
	provider, err := yakit.UpsertAIProvider(s.GetProfileDatabase(), req.Provider)
	if err != nil {
		return nil, err
	}
	return &ypb.UpsertAIProviderResponse{Provider: provider}, nil
}

func (s *Server) DeleteAIProvider(ctx context.Context, req *ypb.DeleteAIProviderRequest) (*ypb.Empty, error) {
	if req == nil || req.Id == 0 {
		return nil, utils.Error("provider id is required")
	}
	if err := yakit.DeleteAIProvider(s.GetProfileDatabase(), req.Id); err != nil {
		return nil, err
	}
	return &ypb.Empty{}, nil
}

func (s *Server) GetAIThirdPartyAppConfigTemplate(ctx context.Context, _ *ypb.Empty) (*ypb.GetThirdPartyAppConfigTemplateResponse, error) {
	templates, err := buildAIGatewayTemplates()
	if err != nil {
		return nil, err
	}
	return &ypb.GetThirdPartyAppConfigTemplateResponse{Templates: templates}, nil
}

func (s *Server) GetApiKeyByOnline(ctx context.Context, req *ypb.GetApiKeyByOnlineRequest) (*ypb.GetApiKeyByOnlineResponse, error) {
	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	client := s.getOnlineClient()
	apiKey, err := client.GetAIApiKeyByOnline(cancelCtx, req.Token)
	if err != nil {
		return nil, err
	}

	cfg, err := s.GetAIGlobalConfig(ctx, &ypb.Empty{})
	if err != nil {
		return nil, err
	}
	if cfg != nil {
		for _, models := range [][]*ypb.AIModelConfig{
			cfg.IntelligentModels,
			cfg.LightweightModels,
			cfg.VisionModels,
		} {
			for _, model := range models {
				if yakit.IsBuiltinAIProvider(model) {
					model.Provider.APIKey = apiKey
				}
			}
		}
		// SetAIGlobalConfig 会写入并手动 Apply 到运行时缓存
		if _, err := s.SetAIGlobalConfig(ctx, cfg); err != nil {
			return nil, utils.Errorf("update AIGlobalConfig failed: %v", err)
		}
	}

	return &ypb.GetApiKeyByOnlineResponse{ApiKey: apiKey}, nil
}

func (s *Server) UpdateApiKey(ctx context.Context, req *ypb.UpdateApiKeyRequest) (*ypb.Empty, error) {
	if req.ApiKey == "" {
		return nil, utils.Errorf("params is empty")
	}
	cfg, err := s.GetAIGlobalConfig(ctx, &ypb.Empty{})
	if err != nil {
		return nil, err
	}
	if cfg != nil {
		for _, models := range [][]*ypb.AIModelConfig{
			cfg.IntelligentModels,
			cfg.LightweightModels,
			cfg.VisionModels,
		} {
			for _, model := range models {
				if model.Provider == nil {
					continue
				}
				model.Provider.APIKey = req.ApiKey
			}
		}
		if _, err := s.SetAIGlobalConfig(ctx, cfg); err != nil {
			return nil, utils.Errorf("UpdateApiKey failed: %v", err)
		}
	}

	return &ypb.Empty{}, nil
}

func validateProbeReasoningEffortRequest(req *ypb.ProbeReasoningEffortRequest) error {
	if req == nil || req.Config == nil {
		return utils.Error("config is nil")
	}
	if strings.TrimSpace(req.Config.GetType()) == "" {
		return utils.Error("config.type is empty")
	}
	if !ai.HaveAI(req.Config.GetType()) {
		return utils.Errorf("unsupported ai type: %s", req.Config.GetType())
	}
	return nil
}

func buildProbeReasoningEffortResponse(probeRes ai.EffortProbeResult) *ypb.ProbeReasoningEffortResponse {
	supported := aispec.NormalizeSupportedEfforts(probeRes.SupportedEfforts)
	resp := &ypb.ProbeReasoningEffortResponse{
		XhighSupported:   slices.Contains(supported, "xhigh"),
		MaxSupported:     slices.Contains(supported, "max"),
		Probed:           probeRes.Probed,
		SupportedEfforts: supported,
	}
	fallbackErr := func(effort string) string {
		if msg := probeRes.EffortErrors[effort]; msg != "" {
			return msg
		}
		return probeRes.AbortError
	}
	if !resp.XhighSupported {
		resp.XhighErrorMessage = fallbackErr("xhigh")
	}
	if !resp.MaxSupported {
		resp.MaxErrorMessage = fallbackErr("max")
	}
	if !probeRes.Probed {
		resp.ErrorMessage = probeRes.AbortError
		if resp.ErrorMessage == "" {
			for _, effort := range aispec.CanonicalReasoningEfforts {
				if msg := probeRes.EffortErrors[effort]; msg != "" {
					resp.ErrorMessage = msg
					break
				}
			}
		}
	}
	return resp
}

func (s *Server) ProbeReasoningEffort(ctx context.Context, req *ypb.ProbeReasoningEffortRequest) (*ypb.ProbeReasoningEffortResponse, error) {
	if err := validateProbeReasoningEffortRequest(req); err != nil {
		return nil, err
	}
	var db *gorm.DB
	if s != nil {
		db = s.GetProfileDatabase()
	}
	model := strings.TrimSpace(req.GetModel())
	if !req.GetForceRefresh() {
		if stored, ok := yakit.GetModelEffortCapability(db, req.GetConfig(), model); ok && stored != nil && stored.Probed {
			return buildProbeReasoningEffortResponse(ai.EffortProbeResult{
				Probed:           true,
				SupportedEfforts: stored.SupportedEfforts,
			}), nil
		}
		if req.GetCacheOnly() {
			return &ypb.ProbeReasoningEffortResponse{}, nil
		}
	}

	resp, probeRes, err := probeReasoningEffort(ctx, req, ai.Chat, ai.WithParallelStages())
	if err != nil {
		return nil, err
	}
	if probeRes.Probed {
		if saveErr := yakit.SaveModelEffortCapability(db, req.GetConfig(), model, probeRes.SupportedEfforts); saveErr != nil {
			log.Warnf("save probed reasoning effort capability failed for model %q: %v", model, saveErr)
		}
	}
	return resp, nil
}

func probeReasoningEffort(ctx context.Context, req *ypb.ProbeReasoningEffortRequest, chat func(string, ...aispec.AIConfigOption) (string, error), opts ...ai.EffortProbeOption) (*ypb.ProbeReasoningEffortResponse, ai.EffortProbeResult, error) {
	if err := validateProbeReasoningEffortRequest(req); err != nil {
		return nil, ai.EffortProbeResult{}, err
	}

	model := strings.TrimSpace(req.GetModel())
	probeRes := ai.ProbeModelReasoningEffortsWithChat(ctx, &ypb.AIModelConfig{
		Provider:  cloneThirdPartyApplicationConfig(req.Config),
		ModelName: model,
	}, chat, opts...)

	return buildProbeReasoningEffortResponse(probeRes), probeRes, nil
}

func isLikelyErrorResponse(result string) bool {
	result = strings.TrimSpace(result)
	if result == "" {
		return true
	}
	lower := strings.ToLower(result)
	if strings.Contains(lower, "\"error\"") && strings.Contains(lower, "\"message\"") {
		return true
	}
	return false
}
