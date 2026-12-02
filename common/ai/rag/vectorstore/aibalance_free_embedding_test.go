package vectorstore

import (
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The constructor probes the public service. Exercise its shared client once per live run.
func TestAIBalanceFreeEmbedding_Live(t *testing.T) {
	if os.Getenv("YAK_RAG_REMOTE_EMBED") != "1" {
		t.Skip("set YAK_RAG_REMOTE_EMBED=1 to call the free embedding service")
	}
	ResetAIBalanceFreeService()
	t.Cleanup(ResetAIBalanceFreeService)
	service, err := NewAIBalanceFreeEmbedder()
	require.NoError(t, err)
	shared, err := GetAIBalanceFreeEmbeddingService()
	require.NoError(t, err)
	require.Same(t, service, shared)
	require.True(t, IsAIBalanceFreeServiceAvailable())
	domain, model, available := service.GetServiceInfo()
	require.Equal(t, aibalanceDomain, domain)
	require.Equal(t, aibalanceFreeModel, model)
	require.True(t, available)
	require.Equal(t, "Qwen3-Embedding-0.6B", service.GetModelName())
	require.Equal(t, 1024, service.GetModelDimension())

	vector, err := AIBalanceFreeEmbeddingFunc("示例文本")
	require.NoError(t, err)
	raw, err := service.EmbeddingRaw("sample text")
	require.NoError(t, err)
	require.Len(t, raw, 1)
	for _, v := range [][]float32{vector, raw[0]} {
		require.Len(t, v, service.GetModelDimension())
		require.True(t, slices.ContainsFunc(v, func(n float32) bool { return n != 0 }), "all-zero embedding")
	}
}

// TestNormalizeEmbeddingModelName 测试模型名称归一化
func TestNormalizeEmbeddingModelName(t *testing.T) {
	testCases := []struct {
		input    string
		expected string
		desc     string
	}{
		{"embedding-free", "Qwen3-Embedding-0.6B", "AIBalance 免费模型"},
		{"Qwen3-Embedding-0.6B-Q4_K_M", "Qwen3-Embedding-0.6B", "本地量化模型"},
		{"Qwen3-Embedding-0.6B", "Qwen3-Embedding-0.6B", "基础模型名"},
		{"unknown-model", "unknown-model", "未知模型保持不变"},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			result := NormalizeEmbeddingModelName(tc.input)
			assert.Equal(t, tc.expected, result, "模型名称归一化失败: %s", tc.desc)
		})
	}
}

// TestIsCompatibleEmbeddingModel 测试模型兼容性检查
func TestIsCompatibleEmbeddingModel(t *testing.T) {
	testCases := []struct {
		model1     string
		model2     string
		compatible bool
		desc       string
	}{
		{"embedding-free", "Qwen3-Embedding-0.6B-Q4_K_M", true, "免费模型与本地模型兼容"},
		{"embedding-free", "Qwen3-Embedding-0.6B", true, "免费模型与基础模型兼容"},
		{"Qwen3-Embedding-0.6B-Q4_K_M", "Qwen3-Embedding-0.6B", true, "量化模型与基础模型兼容"},
		{"embedding-free", "unknown-model", false, "免费模型与未知模型不兼容"},
		{"Qwen3-Embedding-0.6B", "text-embedding-3-small", false, "不同模型系列不兼容"},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			result := IsCompatibleEmbeddingModel(tc.model1, tc.model2)
			assert.Equal(t, tc.compatible, result, "模型兼容性检查失败: %s", tc.desc)
		})
	}
}
