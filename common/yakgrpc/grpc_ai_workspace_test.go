package yakgrpc

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/sessionruntime"
	"github.com/yaklang/yaklang/common/ai/aid/reactservice"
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

type aiWorkSpaceNotifyCall struct {
	ID       int64
	Snapshot *aicommon.AIWorkSpaceSnapshot
}

type aiWorkSpaceNotifyRuntime struct {
	sessionruntime.ReActSessionRuntime

	mu    sync.Mutex
	calls []aiWorkSpaceNotifyCall
}

func (r *aiWorkSpaceNotifyRuntime) NotifyAIWorkSpaceUpdated(id int64, snapshot *aicommon.AIWorkSpaceSnapshot) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	var cp *aicommon.AIWorkSpaceSnapshot
	if snapshot != nil {
		value := *snapshot
		value.Directories = append([]string(nil), snapshot.Directories...)
		cp = &value
	}
	r.calls = append(r.calls, aiWorkSpaceNotifyCall{ID: id, Snapshot: cp})
	return 1
}

func (r *aiWorkSpaceNotifyRuntime) snapshotCalls() []aiWorkSpaceNotifyCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]aiWorkSpaceNotifyCall(nil), r.calls...)
}

func TestGRPCMUSTPASS_AIWorkSpace_CRUDNotifiesRunningSessions(t *testing.T) {
	client, server, err := NewLocalClientAndServerWithTempDatabase(t)
	require.NoError(t, err)
	notifyRuntime := &aiWorkSpaceNotifyRuntime{}
	server.reActService = reactservice.New(server.GetProjectDatabase, reactservice.WithRuntime(notifyRuntime))

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	name := "notify-workspace-" + time.Now().Format("150405.000000000")
	created, err := client.CreateAIWorkSpace(ctx, &ypb.AIWorkSpace{
		Name:        name,
		Directories: []string{t.TempDir()},
	})
	require.NoError(t, err)
	require.Empty(t, notifyRuntime.snapshotCalls(), "create has no running-session binding to refresh")

	updatedDir := t.TempDir()
	_, err = client.UpdateAIWorkSpace(ctx, &ypb.AIWorkSpace{
		Id:          created.GetCreateID(),
		Name:        name + "-updated",
		Directories: []string{updatedDir},
	})
	require.NoError(t, err)
	calls := notifyRuntime.snapshotCalls()
	require.Len(t, calls, 1)
	require.Equal(t, created.GetCreateID(), calls[0].ID)
	require.NotNil(t, calls[0].Snapshot)
	require.Equal(t, name+"-updated", calls[0].Snapshot.Name)
	require.Equal(t, []string{updatedDir}, calls[0].Snapshot.Directories)

	_, err = client.DeleteAIWorkSpace(ctx, &ypb.AIWorkSpaceFilter{Id: []int64{created.GetCreateID()}})
	require.NoError(t, err)
	calls = notifyRuntime.snapshotCalls()
	require.Len(t, calls, 2)
	require.Equal(t, created.GetCreateID(), calls[1].ID)
	require.Nil(t, calls[1].Snapshot, "delete must deliver a clear/tombstone notification")
}
