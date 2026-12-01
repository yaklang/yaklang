package yakgrpc

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func queryAIWorkSpaceByID(t *testing.T, ctx context.Context, client ypb.YakClient, id int64) *ypb.AIWorkSpace {
	t.Helper()

	resp, err := client.QueryAIWorkSpace(ctx, &ypb.QueryAIWorkSpaceRequest{
		Filter: &ypb.AIWorkSpaceFilter{Id: []int64{id}},
	})
	require.NoError(t, err)
	require.Len(t, resp.GetData(), 1)
	return resp.GetData()[0]
}

func TestGRPCMUSTPASS_AIWorkSpace_BaseCRUD(t *testing.T) {
	client, err := NewLocalClientWithTempDatabase(t)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	dirs := []string{t.TempDir(), t.TempDir()}
	name := "workspace-" + time.Now().Format("150405.000000000")
	created, err := client.CreateAIWorkSpace(ctx, &ypb.AIWorkSpace{
		Name:        name,
		Directories: dirs,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), created.GetEffectRows())
	require.NotZero(t, created.GetCreateID())

	byID := queryAIWorkSpaceByID(t, ctx, client, created.GetCreateID())
	require.Equal(t, name, byID.GetName())
	require.Equal(t, dirs, byID.GetDirectories())
	require.Greater(t, byID.GetCreatedAt(), int64(0))
	require.Greater(t, byID.GetUpdatedAt(), int64(0))

	byName, err := client.QueryAIWorkSpace(ctx, &ypb.QueryAIWorkSpaceRequest{
		Filter: &ypb.AIWorkSpaceFilter{Name: []string{name}},
	})
	require.NoError(t, err)
	require.Len(t, byName.GetData(), 1)
	require.Equal(t, created.GetCreateID(), byName.GetData()[0].GetId())

	query, err := client.QueryAIWorkSpace(ctx, &ypb.QueryAIWorkSpaceRequest{
		Filter: &ypb.AIWorkSpaceFilter{Keyword: name},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), query.GetTotal())
	require.Len(t, query.GetData(), 1)
	require.Equal(t, int64(1), query.GetPagination().GetPage())
	require.Equal(t, int64(10), query.GetPagination().GetLimit())

	updatedDirs := []string{t.TempDir(), t.TempDir()}
	updatedName := name + "-updated"
	_, err = client.UpdateAIWorkSpace(ctx, &ypb.AIWorkSpace{
		Id:          created.GetCreateID(),
		Name:        updatedName,
		Directories: updatedDirs,
	})
	require.NoError(t, err)

	byID = queryAIWorkSpaceByID(t, ctx, client, created.GetCreateID())
	require.Equal(t, updatedName, byID.GetName())
	require.Equal(t, updatedDirs, byID.GetDirectories())

	_, err = client.CreateAIWorkSpace(ctx, &ypb.AIWorkSpace{
		Name:        updatedName,
		Directories: []string{t.TempDir()},
	})
	require.Error(t, err)

	deleted, err := client.DeleteAIWorkSpace(ctx, &ypb.AIWorkSpaceFilter{Id: []int64{created.GetCreateID()}})
	require.NoError(t, err)
	require.Equal(t, int64(1), deleted.GetEffectRows())

	afterDelete, err := client.QueryAIWorkSpace(ctx, &ypb.QueryAIWorkSpaceRequest{
		Filter: &ypb.AIWorkSpaceFilter{Id: []int64{created.GetCreateID()}},
	})
	require.NoError(t, err)
	require.Empty(t, afterDelete.GetData())

	// Deleting a workspace must not remove any referenced directory.
	for _, dir := range updatedDirs {
		_, err = os.Stat(dir)
		require.NoError(t, err)
	}
}
