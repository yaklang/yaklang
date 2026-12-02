package integration

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/rag/knowledgebase"
	"github.com/yaklang/yaklang/common/ai/rag/vectorstore"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

// A shared coordinate makes all entries equally relevant to "food". An exact
// ingredient adds a second coordinate, giving it a unique nearest document.
func foodEmbedding() vectorstore.EmbeddingClient {
	return vectorstore.NewMockEmbedder(func(text string) ([]float32, error) {
		v := make([]float32, 1024)
		v[0] = 1
		for i, ingredient := range []string{"apple", "oats", "pear"} {
			if strings.Contains(text, ingredient) {
				v[i+1] = 1
			}
		}
		return v, nil
	})
}

func TestKnowledgeBaseQuery(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	embed := foodEmbedding()
	kb, err := knowledgebase.NewKnowledgeBase(db, "recipes-"+utils.RandStringBytes(6), "recipes", "food", vectorstore.WithEmbeddingClient(embed))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, kb.Drop()) })
	titles := []string{"apple harvest", "oats harvest", "pear harvest"}
	for _, title := range titles {
		require.NoError(t, kb.AddKnowledgeEntry(&schema.KnowledgeBaseEntry{
			KnowledgeBaseID: kb.GetID(), KnowledgeTitle: title, KnowledgeDetails: title, Summary: title,
		}))
	}

	t.Run("search limit and ranking", func(t *testing.T) {
		for _, query := range []string{"apple", "oats", "pear"} {
			entries, err := kb.SearchKnowledgeEntries(query, 1)
			require.NoError(t, err)
			require.Len(t, entries, 1)
			require.Equal(t, query+" harvest", entries[0].KnowledgeTitle)
		}
	})
	t.Run("pagination and keyword", func(t *testing.T) {
		var found []string
		for i, want := range []int{2, 1, 0} {
			entries, err := kb.ListKnowledgeEntries("", i+1, 2)
			require.NoError(t, err)
			require.Len(t, entries, want)
			for _, e := range entries {
				found = append(found, e.KnowledgeTitle)
			}
		}
		require.ElementsMatch(t, titles, found)
		entries, err := kb.ListKnowledgeEntries("oats", 1, 10)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		require.Equal(t, "oats harvest", entries[0].KnowledgeTitle)
	})
	t.Run("summary uses the retrieved entry", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var calls atomic.Int32
		answer, err := kb.Query("apple", knowledgebase.WithCtx(ctx), knowledgebase.WithLimit(1),
			knowledgebase.WithEmbeddingClient(embed), func(cfg *knowledgebase.QueryConfig) {
				cfg.AICallback = func(c aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
					calls.Add(1)
					if !strings.Contains(req.GetPrompt(), "apple harvest") {
						return nil, fmt.Errorf("summary prompt omitted the retrieved entry")
					}
					rsp := c.NewAIResponse()
					rsp.EmitOutputStream(strings.NewReader(`{"@action":"object","answer":"apple is ready"}`))
					rsp.Close()
					return rsp, nil
				}
			})
		require.NoError(t, err)
		require.Equal(t, "apple is ready", answer)
		require.EqualValues(t, 1, calls.Load())
	})
	for _, phase := range []string{"before query", "on first progress message"} {
		t.Run("cancel "+phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if phase == "before query" {
				cancel()
			}
			var progress atomic.Bool
			stream, err := kb.SearchKnowledgeEntriesWithEnhance("apple", knowledgebase.WithCtx(ctx),
				knowledgebase.WithEmbeddingClient(embed), knowledgebase.WithMsgCallBack(func(event *knowledgebase.SearchKnowledgebaseResult) {
					if event.Type == knowledgebase.SearchResultTypeMessage {
						progress.Store(true)
						cancel()
					}
				}))
			if err != nil && phase == "before query" {
				require.ErrorIs(t, err, context.Canceled)
				return
			}
			require.NoError(t, err)
			deadline := time.After(5 * time.Second)
			for {
				select {
				case event, ok := <-stream:
					if !ok {
						require.Equal(t, phase == "on first progress message", progress.Load())
						return
					}
					require.NotEqual(t, knowledgebase.SearchResultTypeResult, event.Type)
				case <-deadline:
					t.Fatal("cancelled search did not close")
				}
			}
		})
	}
}
