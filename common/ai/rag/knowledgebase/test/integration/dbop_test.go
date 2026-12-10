package integration

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/rag/knowledgebase"
	"github.com/yaklang/yaklang/common/ai/rag/vectorstore"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

func TestKnowledgeBaseDBOperation(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	name := "sync-" + utils.RandStringBytes(6)
	embed := vectorstore.WithEmbeddingClient(foodEmbedding())
	kb, err := knowledgebase.NewKnowledgeBase(db, name, "recipes", "food", embed)
	require.NoError(t, err)
	kbID := kb.GetID()
	collectionID := kb.GetVectorStore().GetCollectionInfo().ID
	count, err := kb.CountDocuments()
	require.NoError(t, err)
	require.Zero(t, count)

	first := &schema.KnowledgeBaseEntry{KnowledgeBaseID: kbID, KnowledgeTitle: "apple", KnowledgeDetails: "apple harvest"}
	second := &schema.KnowledgeBaseEntry{KnowledgeBaseID: kbID, KnowledgeTitle: "oats", KnowledgeDetails: "oats harvest"}
	require.NoError(t, kb.AddKnowledgeEntry(first))
	require.NoError(t, kb.AddKnowledgeEntry(second))
	reopened, err := knowledgebase.LoadKnowledgeBase(db, name, embed)
	require.NoError(t, err)
	require.Equal(t, kbID, reopened.GetID())
	updated, err := reopened.GetKnowledgeEntry(first.HiddenIndex)
	require.NoError(t, err)
	require.Equal(t, first.KnowledgeTitle, updated.KnowledgeTitle)
	updated.KnowledgeTitle = "apple storage"
	require.NoError(t, reopened.UpdateKnowledgeEntry(first.HiddenIndex, updated))
	saved, err := reopened.GetKnowledgeEntry(first.HiddenIndex)
	require.NoError(t, err)
	require.Equal(t, updated.KnowledgeTitle, saved.KnowledgeTitle)
	index := reopened.GetVectorStore()
	doc, found, err := index.Get(first.HiddenIndex)
	require.NoError(t, err)
	require.True(t, found)
	require.Contains(t, doc.Content, updated.KnowledgeTitle)

	require.NoError(t, reopened.DeleteKnowledgeEntry(first.HiddenIndex))
	_, err = reopened.GetKnowledgeEntry(first.HiddenIndex)
	require.Error(t, err)
	_, found, err = index.Get(first.HiddenIndex)
	require.NoError(t, err)
	require.False(t, found)
	_, found, err = index.Get(second.HiddenIndex)
	require.NoError(t, err)
	require.True(t, found)
	require.NoError(t, reopened.Drop())
	require.False(t, vectorstore.HasCollection(db, name))
	_, err = knowledgebase.LoadKnowledgeBase(db, name, embed)
	require.Error(t, err)

	var remaining int
	require.NoError(t, db.Model(&schema.KnowledgeBaseEntry{}).Where("knowledge_base_id = ?", kbID).Count(&remaining).Error)
	require.Zero(t, remaining)
	// Query by the original ID so orphaned documents remain visible after the collection is gone.
	require.NoError(t, db.Model(&schema.VectorStoreDocument{}).Where("collection_id = ?", collectionID).Count(&remaining).Error)
	require.Zero(t, remaining)
}
