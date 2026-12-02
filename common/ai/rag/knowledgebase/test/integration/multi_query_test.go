package integration

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/rag/knowledgebase"
	"github.com/yaklang/yaklang/common/ai/rag/vectorstore"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

func TestMultiKnowledgeBaseQuery(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	embed := foodEmbedding()
	suffix := utils.RandStringBytes(8)
	fruit, grain := "fruit-"+suffix, "grain-"+suffix
	for _, item := range []struct{ collection, title string }{{fruit, "apple"}, {grain, "oats"}} {
		kb, err := knowledgebase.NewKnowledgeBase(db, item.collection, item.collection, "food", vectorstore.WithEmbeddingClient(embed))
		require.NoError(t, err)
		require.NoError(t, kb.AddKnowledgeEntry(&schema.KnowledgeBaseEntry{
			KnowledgeBaseID: kb.GetID(), KnowledgeTitle: item.title, KnowledgeType: item.title, KnowledgeDetails: "food",
		}))
		t.Cleanup(func() { require.NoError(t, kb.Drop()) })
	}
	for _, tc := range []struct {
		name string
		opts []knowledgebase.QueryOption
		want []string
	}{
		{"all collections", nil, []string{"apple", "oats"}},
		{"named collection", []knowledgebase.QueryOption{knowledgebase.WithCollectionName(grain)}, []string{"oats"}},
		{"entry filter", []knowledgebase.QueryOption{knowledgebase.WithFilter(func(_ string, doc func() *vectorstore.Document, _ func() (*schema.KnowledgeBaseEntry, error)) bool {
			return doc().Metadata["knowledge_type"] == "apple"
		})}, []string{"apple"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			stream, err := knowledgebase.Query(db, "food", append(tc.opts, knowledgebase.WithCtx(ctx), knowledgebase.WithEmbeddingClient(embed))...)
			require.NoError(t, err)
			var titles []string
			for event := range stream {
				switch event.Type {
				case knowledgebase.SearchResultTypeError:
					t.Error(event.Message)
				case knowledgebase.SearchResultTypeResult:
					entry, ok := event.Data.(*schema.KnowledgeBaseEntry)
					require.True(t, ok)
					require.Equal(t, entry.KnowledgeTitle, event.Message)
					titles = append(titles, entry.KnowledgeTitle)
				}
			}
			require.NoError(t, ctx.Err())
			require.ElementsMatch(t, tc.want, titles)
		})
	}
}
