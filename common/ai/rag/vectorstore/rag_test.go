package vectorstore

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/embedding"
)

// 测试文本分块功能
func TestMUSTPASS_ChunkText(t *testing.T) {
	// 测试中文文本
	chineseText := "这是一个测试文本，用于测试文本分块功能。我们需要确保它可以正确地分割成多个块，每个块的大小应该在指定范围内。这样可以更好地处理中文字符。"

	// 测试基本分块（按rune计算）
	chunks := ChunkText(chineseText, 20, 0)
	assert.True(t, len(chunks) > 1, "Should split into multiple chunks")

	// 验证每个块的长度（rune计算）
	for i, chunk := range chunks {
		runeCount := len([]rune(chunk))
		t.Logf("Chunk %d (length: %d runes): %s", i, runeCount, chunk)
		if i < len(chunks)-1 { // 除了最后一个块
			assert.True(t, runeCount <= 25, "Chunk should not exceed max size + boundary adjustment")
		}
	}

	// 测试有重叠的情况
	chunksWithOverlap := ChunkText(chineseText, 20, 5)
	assert.True(t, len(chunksWithOverlap) >= len(chunks), "With overlap should have same or more chunks")

	// 测试英文文本
	englishText := "This is a test text for testing text chunking functionality. We need to ensure it can properly split into multiple chunks."
	englishChunks := ChunkText(englishText, 30, 0)
	assert.True(t, len(englishChunks) > 1, "English text should also split")

	// 测试混合文本（中英文）
	mixedText := "This is English. 这是中文。Mixed text testing for 文本分块功能。"
	mixedChunks := ChunkText(mixedText, 20, 0)
	for i, chunk := range mixedChunks {
		t.Logf("Mixed chunk %d: %s", i, chunk)
		assert.True(t, len([]rune(chunk)) > 0, "Chunk should not be empty")
	}

	// 测试单块情况
	shortText := "短文本"
	singleChunk := ChunkText(shortText, 100, 0)
	assert.Equal(t, 1, len(singleChunk), "Short text should remain as single chunk")
	assert.Equal(t, shortText, singleChunk[0], "Single chunk should match original text")

	// 测试边界情况
	emptyText := ""
	emptyChunks := ChunkText(emptyText, 100, 0)
	assert.Equal(t, 0, len(emptyChunks), "Empty text should return no chunks")

	// 测试标点符号分割
	punctuationText := "第一句话。第二句话！第三句话？第四句话；第五句话，第六句话。"
	punctChunks := ChunkText(punctuationText, 8, 0)
	for i, chunk := range punctChunks {
		t.Logf("Punctuation chunk %d: %s", i, chunk)
	}
	// 应该在标点符号处合理分割
	assert.True(t, len(punctChunks) > 1, "Should split at punctuation marks")
}

// 测试RAG系统
func TestMUSTPASS_RAGSystem(t *testing.T) {
	// 创建模拟嵌入器
	mockEmbed := NewMockEmbedder(testEmbedder)

	// 创建内存向量存储
	store := NewMemoryVectorStore(mockEmbed)

	// 准备测试文档
	docs := []*Document{
		{
			ID:       "doc1",
			Content:  "Yaklang是一种安全研究编程语言",
			Metadata: map[string]any{"source": "Yaklang介绍"},
		},
		{
			ID:       "doc2",
			Content:  "RAG是一种结合检索和生成的AI技术",
			Metadata: map[string]any{"source": "RAG介绍"},
		},
	}

	// 添加文档到RAG系统
	err := store.Add(docs...)
	assert.NoError(t, err)

	// 测试查询
	results, err := store.QueryWithPage("什么是RAG", 1, 5)
	assert.NoError(t, err)
	assert.Equal(t, 2, len(results))
	assert.Equal(t, "doc2", results[0].Document.ID) // 第一个结果应该是RAG文档

	// 测试生成提示
	prompt := FormatRagPrompt("什么是RAG?", results, "")
	assert.Contains(t, prompt, "RAG是一种结合检索和生成的AI技术")
	assert.Contains(t, prompt, "问题: 什么是RAG?")
}

// 测试TextToDocuments
func TestMUSTPASS_TextToDocuments(t *testing.T) {
	text := "这是一个长文本 需要被分割成多个文档 这样我们可以测试文本到文档的转换功能"
	metadata := map[string]any{"source": "测试文档"}

	docs := TextToDocuments(text, 2, 0, metadata)

	assert.True(t, len(docs) > 1)
	for _, doc := range docs {
		assert.NotEmpty(t, doc.ID)
		assert.NotEmpty(t, doc.Content)
		assert.Equal(t, "测试文档", doc.Metadata["source"])
		assert.Contains(t, doc.Metadata, "chunk_index")
		assert.Contains(t, doc.Metadata, "total_chunks")
		assert.Contains(t, doc.Metadata, "created_at")
	}
}

// 测试FilterResults
func TestMUSTPASS_FilterResults(t *testing.T) {
	results := []SearchResult{
		{Score: 0.9},
		{Score: 0.7},
		{Score: 0.5},
		{Score: 0.3},
	}

	filtered := FilterResults(results, 0.6)
	assert.Equal(t, 2, len(filtered))
	assert.Equal(t, 0.9, filtered[0].Score)
	assert.Equal(t, 0.7, filtered[1].Score)
}

// 测试BigTextPlan功能
func TestMUSTPASS_BigTextPlan(t *testing.T) {
	// 创建模拟嵌入器，模拟文本过长时的错误
	mockEmbed := &MockEmbedder{
		MockEmbedderFunc: func(text string) ([]float32, error) {
			// 模拟长文本会失败，短文本成功
			if len([]rune(text)) > 50 {
				return nil, fmt.Errorf("text too long: %d runes,%w", len([]rune(text)), embedding.ErrInputTooLarge)
			}
			// 为短文本生成简单的嵌入向量
			return []float32{float32(len(text)), 0.5, 0.1}, nil
		},
	}

	// 创建RAG系统
	collectionMg := NewMemoryVectorStore(mockEmbed, WithMaxChunkSize(30), WithOverlap(10), WithBigTextPlan(BigTextPlanChunkText))
	defer collectionMg.Remove()

	// 准备一个长文本（会触发BigTextPlan）
	longText := "这是一个非常长的测试文本，用于测试BigTextPlan功能。" +
		"这个文本故意写得很长，以便触发嵌入生成失败的情况。" +
		"在这种情况下，系统应该自动使用BigTextPlan来处理这个文档。" +
		"我们将测试两种不同的策略：chunkText和chunkTextAndAvgPooling。"

	// 测试chunkText策略
	t.Run("ChunkText Strategy", func(t *testing.T) {
		err := collectionMg.AddWithOptions("long_doc_1", longText)
		assert.NoError(t, err)

		// 检查文档数量，应该创建多个分块文档
		count, err := collectionMg.Count()
		assert.NoError(t, err)
		assert.True(t, count > 1, "Should create multiple chunk documents")

		// 检索文档
		docs, err := collectionMg.List()
		assert.NoError(t, err)

		// 验证分块文档的元数据
		chunkFound := false
		for _, doc := range docs {
			if isChunk, ok := doc.Metadata["is_chunk"].(bool); ok && isChunk {
				chunkFound = true
				assert.Contains(t, doc.Metadata, "original_doc_id")
				assert.Contains(t, doc.Metadata, "chunk_index")
				assert.Contains(t, doc.Metadata, "total_chunks")
				assert.Equal(t, "long_doc_1", doc.Metadata["original_doc_id"])
			}
		}
		assert.True(t, chunkFound, "Should find at least one chunk document")

		// 清理
		collectionMg.Clear()
	})

	// 测试短文本（不会触发BigTextPlan）
	t.Run("Short Text No BigTextPlan", func(t *testing.T) {
		shortText := "短文本"

		err := collectionMg.AddWithOptions("short_doc", shortText)
		assert.NoError(t, err)

		count, err := collectionMg.Count()
		assert.NoError(t, err)
		assert.Equal(t, 1, count, "Short text should create exactly one document")

		doc, exists, err := collectionMg.Get("short_doc")
		assert.NoError(t, err)
		assert.True(t, exists)
		assert.Equal(t, shortText, doc.Content)

		// 短文本不应该有分块或池化标记
		assert.Nil(t, doc.Metadata["is_chunk"])
		assert.Nil(t, doc.Metadata["is_pooled"])
	})
}

// 测试平均池化功能
func TestMUSTPASS_AveragePooling(t *testing.T) {
	// 测试空向量
	result := averagePooling([][]float32{})
	assert.Nil(t, result)

	// 测试单个向量
	single := [][]float32{{1.0, 2.0, 3.0}}
	result = averagePooling(single)
	assert.Equal(t, []float32{1.0, 2.0, 3.0}, result)

	// 测试多个向量的平均
	multiple := [][]float32{
		{1.0, 2.0, 3.0},
		{3.0, 4.0, 5.0},
		{5.0, 6.0, 7.0},
	}
	result = averagePooling(multiple)
	expected := []float32{3.0, 4.0, 5.0} // (1+3+5)/3, (2+4+6)/3, (3+5+7)/3
	assert.Equal(t, expected, result)

	// 测试维度不匹配的情况（应该跳过不匹配的向量）
	mismatched := [][]float32{
		{1.0, 2.0, 3.0},
		{3.0, 4.0}, // 维度不匹配
		{5.0, 6.0, 7.0},
	}
	result = averagePooling(mismatched)
	// 应该只计算匹配的向量: (1+5)/2, (2+6)/2, (3+7)/2
	expected = []float32{3.0, 4.0, 5.0}
	assert.Equal(t, expected, result)
}

func TestListRoundtripsLongDocument(t *testing.T) {
	_, store := persistTestStore(t, 3)
	content := strings.Repeat("中文 document text\n", 1024)
	require.NoError(t, store.AddWithOptions("long", content))
	docs, err := store.List()
	require.NoError(t, err)
	require.Len(t, docs, 1)
	require.Equal(t, content, docs[0].Content)
}
