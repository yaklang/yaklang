package yakit

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

type modelVisionCapability struct {
	ImageInput       *bool `json:"image_input,omitempty"`
	ImageToolCalling *bool `json:"image_tool_calling,omitempty"`
}

func (c modelVisionCapability) withFallback(fallback modelVisionCapability) modelVisionCapability {
	if c.ImageInput == nil {
		c.ImageInput = fallback.ImageInput
	}
	if c.ImageToolCalling == nil {
		c.ImageToolCalling = fallback.ImageToolCalling
	}
	return c
}

// The connection bucket is independent of the active model and its routing tier.
// Store only a digest of connection settings, including authentication and headers.
func modelVisionConnectionKey(provider *ypb.ThirdPartyApplicationConfig) string {
	headers := aispec.ExtraHeadersToMap(provider.GetHeaders())
	if len(headers) == 0 {
		headers = nil
	}
	connection, _ := json.Marshal(struct {
		Type, APIKey, APIType, Domain, BaseURL, Endpoint, Proxy, Script string
		EnableEndpoint, NoHTTPS, EnableNativeToolCalling                bool
		Headers                                                         map[string]string
	}{
		Type: provider.GetType(), APIKey: provider.GetAPIKey(), APIType: provider.GetAPIType(),
		Domain: provider.GetDomain(), BaseURL: provider.GetBaseURL(), Endpoint: provider.GetEndpoint(),
		Proxy: provider.GetProxy(), Script: provider.GetScript(), EnableEndpoint: provider.GetEnableEndpoint(),
		NoHTTPS: provider.GetNoHttps(), EnableNativeToolCalling: provider.GetEnableNativeToolCalling(),
		Headers: headers,
	})
	return fmt.Sprintf("ai-model-vision:%x", sha256.Sum256(connection))
}

func configuredAIModels(cfg *ypb.AIGlobalConfig) []*ypb.AIModelConfig {
	return slices.Concat(cfg.GetIntelligentModels(), cfg.GetLightweightModels(), cfg.GetVisionModels())
}

func visionModelsByConnection(cfg *ypb.AIGlobalConfig) map[string][]*ypb.AIModelConfig {
	models := make(map[string][]*ypb.AIModelConfig)
	for _, model := range configuredAIModels(cfg) {
		if model.GetProvider() == nil || model.GetModelName() == "" {
			continue
		}
		key := modelVisionConnectionKey(model.GetProvider())
		models[key] = append(models[key], model)
	}
	return models
}

func visionCapabilitiesByName(models []*ypb.AIModelConfig) map[string]modelVisionCapability {
	capabilities := make(map[string]modelVisionCapability)
	for _, model := range models {
		if model.SupportsImageInput == nil && model.SupportsImageToolCalling == nil {
			continue
		}
		name := model.GetModelName()
		capabilities[name] = capabilities[name].withFallback(modelVisionCapability{
			ImageInput: model.SupportsImageInput, ImageToolCalling: model.SupportsImageToolCalling,
		})
	}
	return capabilities
}

func readModelVision(db *gorm.DB, key string) (map[string]modelVisionCapability, error) {
	stored, err := GetKeyModel(db, key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return make(map[string]modelVisionCapability), nil
	}
	if err != nil {
		return nil, err
	}
	raw, err := strconv.Unquote(stored.Value)
	if err != nil {
		return nil, fmt.Errorf("decode model vision storage: %w", err)
	}
	capabilities := make(map[string]modelVisionCapability)
	if err := json.Unmarshal([]byte(raw), &capabilities); err != nil {
		return nil, fmt.Errorf("decode model vision capabilities: %w", err)
	}
	if capabilities == nil {
		return make(map[string]modelVisionCapability), nil
	}
	return capabilities, nil
}

// Save capabilities in the same transaction as the routing config. Seed records
// from the previous config before a model selection can replace those entries.
func syncModelVision(tx *gorm.DB, cfg, previous *ypb.AIGlobalConfig, discovered []map[*ypb.AIModelConfig]bool) error {
	currentModels := visionModelsByConnection(cfg)
	previousModels := visionModelsByConnection(previous)
	for key := range previousModels {
		if _, exists := currentModels[key]; !exists {
			currentModels[key] = nil
		}
	}
	for key, models := range currentModels {
		capabilities, err := readModelVision(tx, key)
		if err != nil {
			return err
		}
		before := maps.Clone(capabilities)
		for name, legacy := range visionCapabilitiesByName(previousModels[key]) {
			capabilities[name] = capabilities[name].withFallback(legacy)
		}
		for name, explicit := range visionCapabilitiesByName(models) {
			capabilities[name] = explicit.withFallback(capabilities[name])
		}
		for _, model := range models {
			name := model.GetModelName()
			capability := capabilities[name]
			model.SupportsImageInput = capability.ImageInput
			model.SupportsImageToolCalling = capability.ImageToolCalling
			applyBuiltinModelVision(model)
			if model.SupportsImageInput == nil {
				for _, results := range discovered {
					if supported, ok := results[model]; ok {
						capability.ImageInput = proto.Bool(supported)
						model.SupportsImageInput = capability.ImageInput
						break
					}
				}
			}
			if capability.ImageInput != nil && !*capability.ImageInput {
				capability.ImageToolCalling = proto.Bool(false)
				model.SupportsImageToolCalling = capability.ImageToolCalling
			}
			// Keep observed or migrated results. The defaults applied to the
			// active config above can be recomputed on every read.
			if capability.ImageInput != nil || capability.ImageToolCalling != nil {
				capabilities[name] = capability
			}
		}
		// Built-in flags can also round-trip through an existing config or the
		// model-list response. Preserve independent records and results that
		// cannot be recovered from the built-in rule.
		for _, model := range slices.Concat(previousModels[key], models) {
			name := model.GetModelName()
			capability, hasResult := capabilities[name]
			if _, saved := before[name]; saved || !hasResult {
				continue
			}
			builtin := &ypb.AIModelConfig{ModelName: name, Provider: model.GetProvider()}
			applyBuiltinModelVision(builtin)
			defaults := modelVisionCapability{
				ImageInput: builtin.SupportsImageInput, ImageToolCalling: builtin.SupportsImageToolCalling,
			}
			if reflect.DeepEqual(capability.withFallback(defaults), defaults) {
				delete(capabilities, name)
			}
		}
		if !reflect.DeepEqual(before, capabilities) {
			raw, err := json.Marshal(capabilities)
			if err != nil {
				return err
			}
			if err := SetKey(tx, key, string(raw)); err != nil {
				return err
			}
		}
	}
	return nil
}

// ListAIModelVision returns an entry for every provider model. Older profiles
// can still supply existing results from their currently configured models.
func ListAIModelVision(db *gorm.DB, connection *aispec.AIConfig, names []string) ([]*ypb.ListAiModelItem, error) {
	provider := &ypb.ThirdPartyApplicationConfig{
		Type: connection.Type, APIKey: connection.APIKey, APIType: connection.APIType,
		Domain: connection.Domain, BaseURL: connection.BaseURL, Endpoint: connection.Endpoint,
		Proxy: connection.Proxy, Script: connection.Script, EnableEndpoint: connection.EnableEndpoint,
		NoHttps: connection.NoHttps, EnableNativeToolCalling: connection.EnableNativeToolCalling,
		Headers: connection.Headers,
	}
	saved, err := GetAIGlobalConfig(db)
	if err != nil {
		return nil, err
	}
	key := modelVisionConnectionKey(provider)
	capabilities, err := readModelVision(db, key)
	if err != nil {
		return nil, err
	}
	legacy := visionCapabilitiesByName(visionModelsByConnection(saved)[key])
	items := make([]*ypb.ListAiModelItem, 0, len(names))
	for _, name := range names {
		capability := capabilities[name].withFallback(legacy[name])
		model := &ypb.AIModelConfig{
			ModelName: name, Provider: provider, SupportsImageInput: capability.ImageInput,
			SupportsImageToolCalling: capability.ImageToolCalling,
		}
		applyModelVisionDefaults(model)
		items = append(items, &ypb.ListAiModelItem{
			ModelName: name, SupportsImageInput: model.SupportsImageInput, SupportsImageToolCalling: model.SupportsImageToolCalling,
		})
	}
	return items, nil
}
