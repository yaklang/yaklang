package rag

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/rag/enhancesearch"
	"github.com/yaklang/yaklang/common/ai/rag/hnsw"
	"github.com/yaklang/yaklang/common/ai/rag/vectorstore"

	"github.com/yaklang/yaklang/common/utils"
)

func TestRAGQuery(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	// An exact query outranks a document with one shared coordinate.
	embed := vectorstore.NewMockEmbedder(func(text string) ([]float32, error) {
		v := make([]float32, 1024)
		v[0] = 1
		if text == "coffee" {
			v[1] = 1
		}
		return v, nil
	})
	suffix := utils.RandStringBytes(8)
	teaName := "tea-" + suffix
	for _, item := range []struct{ name, doc string }{{teaName, "tea"}, {"coffee-" + suffix, "coffee"}} {
		collection, err := NewRAGSystem(WithDB(db), WithName(item.name), WithEmbeddingClient(embed))
		require.NoError(t, err)
		require.NoError(t, collection.Add(item.doc, item.doc, WithDocumentRawMetadata(map[string]any{"drink": item.doc})))
		t.Cleanup(func() { require.NoError(t, vectorstore.DeleteCollection(db, item.name)) })
		local, err := collection.Query(item.doc, 1)
		require.NoError(t, err)
		require.Len(t, local, 1)
		require.Equal(t, item.doc, local[0].Document.ID)
	}
	results, err := SimpleQuery(db, "tea", 2, WithEmbeddingClient(embed))
	require.NoError(t, err)
	require.Len(t, results, 2)
	require.Equal(t, "tea", results[0].Document.ID)
	require.Equal(t, "coffee", results[1].Document.ID)

	for _, tc := range []struct {
		name   string
		option RAGSystemConfigOption
		want   string
	}{
		{"named collection", WithRAGCollectionNames(teaName), "tea"},
		{"document metadata", WithRAGFilter(func(_ string, doc func() *vectorstore.Document) bool {
			return doc().Metadata["drink"] == "coffee"
		}), "coffee"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			stream, err := Query(db, "tea", WithRAGCtx(ctx), WithEmbeddingClient(embed), tc.option)
			require.NoError(t, err)
			var ids []string
			var status bool
			for event := range stream {
				switch event.Type {
				case vectorstore.RAGResultTypeError:
					t.Error(event.Message)
				case vectorstore.RAGResultTypeMessage:
					status = true
				case RAGResultTypeResult:
					doc, ok := event.Data.(*vectorstore.Document)
					require.True(t, ok)
					ids = append(ids, doc.ID)
				}
			}
			require.NoError(t, ctx.Err())
			require.True(t, status)
			require.Equal(t, []string{tc.want}, ids)
		})
	}
}

func TestMUSTPASS_RAGQuery(t *testing.T) {

	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	/*
		测试逻辑：
		原始输入是一个uuid，基本不存在任何语义相关性。相似度近似0，即在原始输入的情况下应该没有任何返回结果。
		开启增强搜索后，通过mock embedding生成与各自对应集合中的文档有一定相似度的文本。
		- Hypothetical Answer生成的文本与集合中文档的相似度最高，设置为0.8
		- Generalize Query生成的文本与集合中文档的相似度次之，设置为0.6
		- Split Query生成的文本与集合中文档的相似度最低，设置为0.4

		test 1：相似度阈值设置为0.4，确保只要生成的文本与集合中的文档有一定的相似度就能命中。预期 应得到 三个集合的三个文档
		test 2：相似度阈值设置为0.6，确保只有Hypothetical Answer和Generalize Query生成的文本能命中。预期 应得到 两个集合的两个文档
		test 3：相似度阈值设置为0.8，确保只有Hypothetical Answer生成的文本能命中。预期 应得到 一个集合的一个文档
	*/
	// Preserve the 1024-dimensional mock backend while making the three
	// document axes orthogonal. Random overlapping documents can make the
	// old bounded rejection sampler unable to meet its cross-score limit.
	vocabulary := []string{"alpha", "bravo", "charlie", "padding"}
	for len(vocabulary) < 1024 {
		vocabulary = append(vocabulary, fmt.Sprintf("unused-rag-token-%d", len(vocabulary)))
	}
	mockEmbedding, err := vectorstore.NewMockEmbedding(vocabulary)
	require.NoError(t, err)
	HighSimilarThresh := 0.8
	MidSimilarThresh := 0.6
	LowSimilarThresh := 0.4

	contentHypotheticalAnswer := "alpha"
	contentGeneralizeQuery := "bravo"
	contentSplitQuery := "charlie"

	// Cosines are 2/sqrt(5), 1/sqrt(2), and 3/sqrt(34). Qualify
	// actual mock embeddings before testing the unchanged 0.4/0.6/0.8 filters.
	highText := "alpha alpha padding"
	midText := "bravo padding"
	lowText := "charlie charlie charlie padding padding padding padding padding"
	documents := []string{contentHypotheticalAnswer, contentGeneralizeQuery, contentSplitQuery}
	for i, c := range []struct {
		text      string
		low, high float64
	}{{highText, 0.85, 0.99}, {midText, 0.65, 0.75}, {lowText, 0.45, 0.55}} {
		query, err := mockEmbedding.Embedding(c.text)
		require.NoError(t, err)
		require.Len(t, query, 1024)
		for j, document := range documents {
			vector, err := mockEmbedding.Embedding(document)
			require.NoError(t, err)
			similarity, err := hnsw.CosineSimilarity(vector, query)
			require.NoError(t, err)
			if i == j {
				require.GreaterOrEqual(t, similarity, c.low)
				require.Less(t, similarity, c.high)
			} else {
				require.InDelta(t, 0, similarity, 1e-9)
			}
		}
	}

	uuidHypotheticalAnswer := uuid.NewString()
	uuidGeneralizeQuery := uuid.NewString()
	uuidSplitQuery := uuid.NewString()

	enhanceHandler := enhancesearch.NewMockSearchHandler()

	enhanceHandler.SetHypotheticalAnswerFunc(func(ctx context.Context, query string) (string, error) {
		return highText, nil
	})

	enhanceHandler.SetGeneralizeQueryFunc(func(ctx context.Context, query string) ([]string, error) {
		return []string{midText}, nil
	})

	enhanceHandler.SetSplitQueryFunc(func(ctx context.Context, query string) ([]string, error) {
		return []string{lowText}, nil
	})

	// 定义三个不同领域的集合
	collections := []struct {
		name        string
		description string
		document    vectorstore.Document
	}{
		{
			name:        "A" + utils.RandStringBytes(6),
			description: "测试知识库A",
			document: vectorstore.Document{
				ID:      uuidHypotheticalAnswer,
				Content: contentHypotheticalAnswer,
			},
		},
		{
			name:        "B" + utils.RandStringBytes(6),
			description: "测试知识库B",
			document: vectorstore.Document{
				ID:      uuidGeneralizeQuery,
				Content: contentGeneralizeQuery,
			},
		},
		{
			name:        "C" + utils.RandStringBytes(6),
			description: "测试知识库C",
			document: vectorstore.Document{
				ID:      uuidSplitQuery,
				Content: contentSplitQuery,
			},
		},
	}

	// 创建并初始化所有集合
	var collectionNames []string

	for i, col := range collections {
		t.Logf("Creating collection %d: %s", i+1, col.name)
		ragSystem, err := NewRAGSystem(WithDB(db), WithName(col.name), WithDescription(col.description), WithEmbeddingClient(mockEmbedding))
		require.NoError(t, err)

		collectionNames = append(collectionNames, col.name)

		doc := col.document
		err = ragSystem.Add(doc.ID, doc.Content, WithDocumentRawMetadata(doc.Metadata))
		if err != nil {
			t.Fatalf("Failed to add document %s to collection %s: %v", doc.ID, col.name, err)
		}

		t.Logf("Added %s document to collection: %s", doc.ID, col.name)
	}

	// 清理资源
	defer func() {
		for _, name := range collectionNames {
			vectorstore.DeleteCollection(db, name)
		}
	}()

	allEnhancePlans := []string{
		vectorstore.EnhancePlanHypotheticalAnswer,
		vectorstore.EnhancePlanGeneralizeQuery,
		vectorstore.EnhancePlanSplitQuery,
	}

	t.Run("test_low", func(t *testing.T) {
		results, err := SimpleQuery(db, uuid.NewString(), 5,
			WithRAGEnhanceSearchHandler(enhanceHandler),
			WithRAGEnhance(allEnhancePlans...),
			WithEmbeddingClient(mockEmbedding),
			WithRAGSimilarityThreshold(LowSimilarThresh))
		require.NoError(t, err)
		require.Len(t, results, 3)
		require.ElementsMatch(t, []string{uuidHypotheticalAnswer, uuidGeneralizeQuery, uuidSplitQuery}, lo.Map(results, func(item *vectorstore.SearchResult, index int) string {
			return item.Document.ID
		}))
	})

	t.Run("test_mid", func(t *testing.T) {
		results, err := SimpleQuery(db, uuid.NewString(), 5,
			WithRAGEnhanceSearchHandler(enhanceHandler),
			WithRAGEnhance(allEnhancePlans...),
			WithEmbeddingClient(mockEmbedding),
			WithRAGSimilarityThreshold(MidSimilarThresh))
		require.NoError(t, err)
		require.Len(t, results, 2)
		require.ElementsMatch(t, []string{uuidHypotheticalAnswer, uuidGeneralizeQuery}, lo.Map(results, func(item *vectorstore.SearchResult, index int) string {
			return item.Document.ID
		}))
	})

	t.Run("test_high", func(t *testing.T) {
		results, err := SimpleQuery(db, uuid.NewString(), 5,
			WithRAGEnhanceSearchHandler(enhanceHandler),
			WithRAGEnhance(allEnhancePlans...),
			WithEmbeddingClient(mockEmbedding),
			WithRAGSimilarityThreshold(HighSimilarThresh))
		require.NoError(t, err)
		require.Len(t, results, 1)
		require.Contains(t, lo.Map(results, func(item *vectorstore.SearchResult, index int) string {
			return item.Document.ID
		}), uuidHypotheticalAnswer)
	})

}
