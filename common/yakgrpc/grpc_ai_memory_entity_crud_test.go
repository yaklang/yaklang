package yakgrpc

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestAIMemoryEntity_CRUD_DBOnly(t *testing.T) {
	client := newProjectTestClient(t, &schema.AIMemoryEntity{}, &schema.AIMemoryCollection{},
		&schema.VectorStoreCollection{}, &schema.VectorStoreDocument{})
	db := client.GetProjectDatabase()
	ctx := context.Background()
	const sessionID = "test-session"
	for _, entity := range []schema.AIMemoryEntity{
		{MemoryID: "m1", SessionID: sessionID, Content: "hello yaklang", Tags: schema.StringArray{"yaklang", "grpc"}, PotentialQuestions: schema.StringArray{"what is yaklang?"}},
		{MemoryID: "m2", SessionID: sessionID, Content: "another memory", Tags: schema.StringArray{"grpc"}},
		{MemoryID: "m3", SessionID: sessionID, Content: "third memory", Tags: schema.StringArray{"grpc", "tag2"}},
		{MemoryID: "foreign", SessionID: "other-session", Content: "hello yaklang", Tags: schema.StringArray{"grpc"}},
	} {
		require.NoError(t, db.Create(&entity).Error)
	}

	tags, err := client.CountAIMemoryEntityTags(ctx, &ypb.CountAIMemoryEntityTagsRequest{SessionID: sessionID})
	require.NoError(t, err)
	require.Len(t, tags.GetTagsCount(), 3)
	for i, want := range []struct {
		tag   string
		total int64
	}{{"grpc", 3}, {"tag2", 1}, {"yaklang", 1}} {
		require.Equal(t, want.tag, tags.GetTagsCount()[i].GetValue())
		require.EqualValues(t, want.total, tags.GetTagsCount()[i].GetTotal())
	}

	// Read (gRPC Get)
	got, err := client.GetAIMemoryEntity(ctx, &ypb.GetAIMemoryEntityRequest{
		SessionID: sessionID,
		MemoryID:  "m1",
	})
	require.NoError(t, err)
	require.Equal(t, "m1", got.GetMemoryID())
	require.Equal(t, sessionID, got.GetSessionID())
	require.Equal(t, "hello yaklang", got.GetContent())
	require.ElementsMatch(t, []string{"yaklang", "grpc"}, got.GetTags())

	// Query (gRPC Query, non-vector path)
	q1, err := client.QueryAIMemoryEntity(ctx, &ypb.QueryAIMemoryEntityRequest{
		Pagination: &ypb.Paging{Page: 1, Limit: 10, OrderBy: "memory_id", Order: "asc"},
		Filter: &ypb.AIMemoryEntityFilter{
			SessionID:                sessionID,
			ContentKeyword:           "yaklang",
			TagMatchAll:              false,
			PotentialQuestionKeyword: "",
		},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), q1.GetTotal())
	require.Len(t, q1.GetData(), 1)
	require.Equal(t, "m1", q1.GetData()[0].GetMemoryID())

	// Update (gRPC Update)
	_, err = client.UpdateAIMemoryEntity(ctx, &ypb.AIMemoryEntity{
		MemoryID:  "m1",
		SessionID: sessionID,
		Content:   "hello yaklang updated",
		Tags:      []string{"yaklang", "crud"},
	})
	require.NoError(t, err)

	got2, err := client.GetAIMemoryEntity(ctx, &ypb.GetAIMemoryEntityRequest{
		SessionID: sessionID,
		MemoryID:  "m1",
	})
	require.NoError(t, err)
	require.Equal(t, "hello yaklang updated", got2.GetContent())
	require.ElementsMatch(t, []string{"yaklang", "crud"}, got2.GetTags())

	// Delete (gRPC Delete)
	deleted, err := client.DeleteAIMemoryEntity(ctx, &ypb.DeleteAIMemoryEntityRequest{
		Filter: &ypb.AIMemoryEntityFilter{
			SessionID: sessionID,
			MemoryID:  []string{"m1"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), deleted.GetEffectRows())

	_, err = client.GetAIMemoryEntity(ctx, &ypb.GetAIMemoryEntityRequest{
		SessionID: sessionID,
		MemoryID:  "m1",
	})
	require.Error(t, err)
}
