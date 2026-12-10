package aicommon

import (
	"strings"
	"unicode"

	"github.com/yaklang/yaklang/common/ai/aid/aimedia"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// ResolvedTokenEstimator records both the selected visual token heuristic and
// where that choice came from, so budget decisions remain observable.
type ResolvedTokenEstimator struct {
	Estimator aimedia.TokenEstimator
	Source    string // "config" | "profile" | "default"
	Vendor    string // Set only for a matched model vendor.
}

// imageTokenVendorProfile is a declarative vendor-to-estimator mapping. Model
// matching is intentionally broader than a single version: it recognizes
// vendor stems (glm, qwen, kimi) while reserving short ambiguous tokens
// (o1/o3/o4/seed/qwq/qvq) for exact token matches.
type imageTokenVendorProfile struct {
	vendor        string
	estimator     aimedia.TokenEstimator
	modelPrefixes []string
	modelExact    []string
	orgPrefixes   []string
	providerTypes []string
	hosts         []string
}

var imageTokenVendorProfiles = []imageTokenVendorProfile{
	{
		vendor: "zhipu", estimator: aimedia.EstimatorGrid28,
		modelPrefixes: []string{"glm", "chatglm", "zhipu"},
		orgPrefixes:   []string{"z-ai", "zhipu", "zhipuai"},
		providerTypes: []string{"chatglm", "zhipu", "glm"},
		hosts:         []string{"bigmodel.cn", "z.ai"},
	},
	{
		vendor: "moonshot", estimator: aimedia.EstimatorGrid28,
		modelPrefixes: []string{"kimi", "moonshot"},
		orgPrefixes:   []string{"moonshotai", "moonshot"},
		providerTypes: []string{"moonshot", "kimi"},
		hosts:         []string{"moonshot.cn", "moonshot.ai"},
	},
	{
		vendor: "minimax", estimator: aimedia.EstimatorGrid28,
		modelPrefixes: []string{"minimax", "abab"},
		orgPrefixes:   []string{"minimaxai", "minimax"},
		providerTypes: []string{"minimax"},
		hosts:         []string{"minimaxi.com", "minimax.chat", "minimax.io"},
	},
	{
		vendor: "volcengine", estimator: aimedia.EstimatorGrid28,
		modelPrefixes: []string{"doubao"},
		modelExact:    []string{"seed"},
		orgPrefixes:   []string{"bytedance", "volcengine"},
		providerTypes: []string{"volcengine", "doubao", "ark"},
		hosts:         []string{"volces.com"},
	},
	{
		vendor: "anthropic", estimator: aimedia.EstimatorGrid28,
		modelPrefixes: []string{"claude", "anthropic"},
		orgPrefixes:   []string{"anthropic"},
		providerTypes: []string{"anthropic", "claude"},
		hosts:         []string{"api.anthropic.com"},
	},
	{
		vendor: "qwen", estimator: aimedia.EstimatorGrid32,
		modelPrefixes: []string{"qwen", "tongyi"},
		modelExact:    []string{"qwq", "qvq"},
		orgPrefixes:   []string{"qwenlm", "qwen", "tongyi"},
		providerTypes: []string{"tongyi", "qwen", "dashscope"},
		hosts: []string{
			"dashscope.aliyuncs.com",
			"dashscope-intl.aliyuncs.com",
			"dashscope-us.aliyuncs.com",
		},
	},
	{
		vendor: "google", estimator: aimedia.EstimatorGrid32,
		modelPrefixes: []string{"gemini"},
		orgPrefixes:   []string{"google", "googleapis"},
		providerTypes: []string{"gemini", "google"},
		hosts:         []string{"generativelanguage.googleapis.com"},
	},
	{
		vendor: "deepseek", estimator: aimedia.EstimatorPatch32,
		modelPrefixes: []string{"deepseek"},
		orgPrefixes:   []string{"deepseek-ai", "deepseek"},
		providerTypes: []string{"deepseek"},
		hosts:         []string{"api.deepseek.com"},
	},
	{
		vendor: "openai", estimator: aimedia.EstimatorTile512,
		modelPrefixes: []string{"gpt", "chatgpt"},
		modelExact:    []string{"o1", "o3", "o4"},
		orgPrefixes:   []string{"openai"},
		hosts:         []string{"api.openai.com", "openai.azure.com"},
	},
}

var multiModelGatewayProviderTypes = map[string]bool{
	"aibalance": true, "openrouter": true, "siliconflow": true, "custom": true,
	"ollama": true, "vllm": true, "litellm": true, "oneapi": true,
	"newapi": true, "new-api": true, "openai-compatible": true, "openai_compatible": true,
}

// ResolveImageTokenEstimator applies the strict four-level resolution chain:
// explicit configuration, model vendor, single-vendor provider fallback, then
// the conservative default. Model names win over provider metadata so proxies
// route by the real upstream model family.
func ResolveImageTokenEstimator(model *ypb.AIModelConfig) ResolvedTokenEstimator {
	if model != nil {
		if estimator, ok := aimedia.ParseTokenEstimator(model.GetImageTokenEstimator()); ok {
			return ResolvedTokenEstimator{Estimator: estimator, Source: "config"}
		}
	}
	if profile, ok := vendorProfileForModelName(model.GetModelName()); ok {
		return ResolvedTokenEstimator{Estimator: profile.estimator, Source: "profile", Vendor: profile.vendor}
	}
	if profile, ok := vendorProfileForProvider(model.GetProvider()); ok {
		return ResolvedTokenEstimator{Estimator: profile.estimator, Source: "profile", Vendor: profile.vendor}
	}
	return ResolvedTokenEstimator{Estimator: aimedia.EstimatorConservative, Source: "default"}
}

func vendorProfileForModelName(raw string) (imageTokenVendorProfile, bool) {
	name := strings.ToLower(strings.TrimSpace(raw))
	if name == "" {
		return imageTokenVendorProfile{}, false
	}
	basename := name
	orgPath := ""
	if i := strings.LastIndex(name, "/"); i >= 0 {
		basename, orgPath = name[i+1:], name[:i]
	}
	// The actual model basename is the strongest signal. This keeps proxies
	// such as aibalance/openrouter/siliconflow from stealing vendor selection.
	if profile, ok := vendorProfileForModelTokens(basename); ok {
		return profile, true
	}
	// Then inspect explicit organization/namespace prefixes.
	for _, segment := range strings.Split(orgPath, "/") {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}
		for _, profile := range imageTokenVendorProfiles {
			for _, org := range profile.orgPrefixes {
				if segment == org {
					return profile, true
				}
			}
		}
	}
	// Finally allow vendor stems anywhere in the full model name, including
	// unusual gateways that place the vendor after a routing prefix.
	return vendorProfileForModelTokens(name)
}

func vendorProfileForModelTokens(name string) (imageTokenVendorProfile, bool) {
	tokens := splitImageModelName(name)
	for _, profile := range imageTokenVendorProfiles {
		for _, token := range tokens {
			for _, prefix := range profile.modelPrefixes {
				if strings.HasPrefix(token, prefix) {
					return profile, true
				}
			}
			for _, exact := range profile.modelExact {
				if token == exact {
					return profile, true
				}
			}
		}
	}
	return imageTokenVendorProfile{}, false
}

func splitImageModelName(name string) []string {
	return strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		switch r {
		case '/', '-', '_', '.', ':', '@':
			return true
		default:
			return unicode.IsSpace(r)
		}
	})
}

func vendorProfileForProvider(provider *ypb.ThirdPartyApplicationConfig) (imageTokenVendorProfile, bool) {
	if provider == nil {
		return imageTokenVendorProfile{}, false
	}
	providerType := strings.ToLower(strings.TrimSpace(provider.GetType()))
	if multiModelGatewayProviderTypes[providerType] {
		return imageTokenVendorProfile{}, false
	}
	for _, profile := range imageTokenVendorProfiles {
		if profile.vendor == "openai" {
			continue
		}
		for _, candidate := range profile.providerTypes {
			if providerType == candidate {
				return profile, true
			}
		}
	}
	host := strings.ToLower(strings.Join([]string{
		provider.GetDomain(), provider.GetBaseURL(), provider.GetEndpoint(),
	}, " "))
	for _, profile := range imageTokenVendorProfiles {
		for _, candidate := range profile.hosts {
			if strings.Contains(host, candidate) {
				return profile, true
			}
		}
	}
	// OpenAI's "openai" protocol type is also used by arbitrary compatible
	// proxies. Only fall back when its endpoint metadata is empty; custom hosts
	// must remain unknown instead of being mislabeled as OpenAI.
	if providerType == "openai" &&
		strings.TrimSpace(provider.GetDomain()) == "" &&
		strings.TrimSpace(provider.GetBaseURL()) == "" &&
		strings.TrimSpace(provider.GetEndpoint()) == "" {
		return imageTokenVendorProfile{
			vendor: "openai", estimator: aimedia.EstimatorTile512,
		}, true
	}
	return imageTokenVendorProfile{}, false
}
