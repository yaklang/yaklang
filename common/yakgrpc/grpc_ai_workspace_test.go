package yakgrpc

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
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

	deleted, err := client.DeleteAIWorkSpace(ctx, &ypb.DeleteAIWorkSpaceRequest{
		Filter: &ypb.AIWorkSpaceFilter{Id: []int64{created.GetCreateID()}},
	})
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

func TestGRPCMUSTPASS_AIWorkSpaceOrderedDirectories(t *testing.T) {
	client, err := NewLocalClientWithTempDatabase(t)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	primary, secondary := t.TempDir(), t.TempDir()
	name := "ordered-" + uuid.NewString()
	created, err := client.CreateAIWorkSpace(ctx, &ypb.AIWorkSpace{Name: name})
	require.NoError(t, err)
	require.Empty(t, queryAIWorkSpaceByID(t, ctx, client, created.GetCreateID()).GetDirectories())
	for _, directories := range [][]string{
		{primary, secondary, primary}, // first occurrence wins
		{secondary, primary},          // promote to primary by reordering
		{primary},                     // removing primary promotes the next
		{},                            // clear without deleting the workspace
		{secondary},                   // repopulate the same workspace
	} {
		_, err = client.UpdateAIWorkSpace(ctx, &ypb.AIWorkSpace{Id: created.GetCreateID(), Name: name, Directories: directories})
		require.NoError(t, err)
		workspace := queryAIWorkSpaceByID(t, ctx, client, created.GetCreateID())
		expected := directories
		if len(expected) == 3 {
			expected = expected[:2]
		}
		if len(expected) == 0 {
			require.Empty(t, workspace.GetDirectories())
		} else {
			require.Equal(t, expected, workspace.GetDirectories())
		}
	}
	for _, directory := range []string{primary, secondary} {
		require.DirExists(t, directory, "removing directory references must not remove disk content")
	}
}

func createAIWorkSpaceForDeleteTest(t *testing.T, client ypb.YakClient, ctx context.Context, name string) int64 {
	t.Helper()
	resp, err := client.CreateAIWorkSpace(ctx, &ypb.AIWorkSpace{
		Name:        name,
		Directories: []string{t.TempDir()},
	})
	require.NoError(t, err)
	return resp.GetCreateID()
}

func TestGRPCMUSTPASS_AIWorkSpace_DeleteCascadesSessions(t *testing.T) {
	client, server, err := NewLocalClientAndServerWithTempDatabase(t)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	marker := "ws-cascade-" + uuid.NewString()
	workSpaceID := createAIWorkSpaceForDeleteTest(t, client, ctx, marker+"-target")
	otherWorkSpaceID := createAIWorkSpaceForDeleteTest(t, client, ctx, marker+"-other")

	projectDB := server.GetProjectDatabase()
	bind := func(sessionID string, wsID int64) {
		_, err := yakit.CreateOrUpdateAISessionMetaOnStart(projectDB, sessionID, &ypb.AIStartParams{WorkSpaceId: wsID}, time.Now())
		require.NoError(t, err)
	}
	targetA := marker + "-session-a"
	targetB := marker + "-session-b"
	otherSession := marker + "-session-other"
	unboundSession := marker + "-session-unbound"
	bind(targetA, workSpaceID)
	bind(targetB, workSpaceID)
	bind(otherSession, otherWorkSpaceID)
	_, err = yakit.CreateOrUpdateAISessionMetaOnStart(projectDB, unboundSession, &ypb.AIStartParams{}, time.Now())
	require.NoError(t, err)

	sessionExists := func(sessionID string) bool {
		_, sessions, err := yakit.QueryAISessionMetaPaging(projectDB, &ypb.AISessionFilter{SessionID: []string{sessionID}}, nil)
		require.NoError(t, err)
		return len(sessions) > 0
	}

	// Cascade is the default: deleting the workspace removes its sessions.
	_, err = client.DeleteAIWorkSpace(ctx, &ypb.DeleteAIWorkSpaceRequest{
		Filter: &ypb.AIWorkSpaceFilter{Id: []int64{workSpaceID}},
	})
	require.NoError(t, err)

	require.False(t, sessionExists(targetA), "session bound to the deleted workspace must be removed")
	require.False(t, sessionExists(targetB), "session bound to the deleted workspace must be removed")
	require.True(t, sessionExists(otherSession), "session bound to another workspace must stay")
	require.True(t, sessionExists(unboundSession), "unbound session must stay")

	afterDelete, err := client.QueryAIWorkSpace(ctx, &ypb.QueryAIWorkSpaceRequest{
		Filter: &ypb.AIWorkSpaceFilter{Id: []int64{workSpaceID}},
	})
	require.NoError(t, err)
	require.Empty(t, afterDelete.GetData())
}

func TestGRPCMUSTPASS_AIWorkSpace_DeleteKeepsSessions(t *testing.T) {
	client, server, err := NewLocalClientAndServerWithTempDatabase(t)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	marker := "ws-keep-" + uuid.NewString()
	workSpaceID := createAIWorkSpaceForDeleteTest(t, client, ctx, marker)
	sessionID := marker + "-session"
	projectDB := server.GetProjectDatabase()
	_, err = yakit.CreateOrUpdateAISessionMetaOnStart(projectDB, sessionID, &ypb.AIStartParams{WorkSpaceId: workSpaceID}, time.Now())
	require.NoError(t, err)

	_, err = client.DeleteAIWorkSpace(ctx, &ypb.DeleteAIWorkSpaceRequest{
		Filter:         &ypb.AIWorkSpaceFilter{Id: []int64{workSpaceID}},
		KeepAISessions: true,
	})
	require.NoError(t, err)

	_, sessions, err := yakit.QueryAISessionMetaPaging(projectDB, &ypb.AISessionFilter{SessionID: []string{sessionID}}, nil)
	require.NoError(t, err)
	require.Len(t, sessions, 1, "KeepAISessions must preserve sessions")
	require.Zero(t, sessions[0].WorkSpaceID)
}

func TestGRPCMUSTPASS_AIWorkSpace_DefaultNameIsOrdinary(t *testing.T) {
	client, _, err := NewLocalClientAndServerWithTempDatabase(t)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	id := createAIWorkSpaceForDeleteTest(t, client, ctx, "default")
	_, err = client.DeleteAIWorkSpace(ctx, &ypb.DeleteAIWorkSpaceRequest{
		Filter: &ypb.AIWorkSpaceFilter{Id: []int64{id}},
	})
	require.NoError(t, err)
	remaining, err := client.QueryAIWorkSpace(ctx, &ypb.QueryAIWorkSpaceRequest{})
	require.NoError(t, err)
	require.Empty(t, remaining.Data)
}

func TestGRPCMUSTPASS_AIWorkSpace_MoveSession(t *testing.T) {
	client, server, err := NewLocalClientAndServerWithTempDatabase(t)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	project := server.GetProjectDatabase()
	a := createAIWorkSpaceForDeleteTest(t, client, ctx, "A")
	b := createAIWorkSpaceForDeleteTest(t, client, ctx, "B")
	_, err = yakit.CreateOrUpdateAISessionMeta(project, "selected", "preserve title")
	require.NoError(t, err)
	_, err = yakit.CreateOrUpdateAISessionMetaOnStart(project, "other", &ypb.AIStartParams{WorkSpaceId: a}, time.Now())
	require.NoError(t, err)
	check := func(want int64) {
		t.Helper()
		item, err := yakit.GetAISessionMetaBySessionID(project, "selected")
		require.NoError(t, err)
		require.Equal(t, want, item.WorkSpaceID)
		require.Equal(t, "preserve title", item.Title)
		other, err := yakit.GetAISessionMetaBySessionID(project, "other")
		require.NoError(t, err)
		require.Equal(t, a, other.WorkSpaceID)
	}
	move := func(from, to int64) (*ypb.AIWorkSpace, error) {
		return client.MoveAISessionWorkSpace(ctx, &ypb.MoveAISessionWorkSpaceRequest{
			SessionID: "selected", ExpectedWorkSpaceId: from,
			Target: &ypb.MoveAISessionWorkSpaceRequest_WorkSpaceId{WorkSpaceId: to},
		})
	}
	joined, err := move(0, a)
	require.NoError(t, err)
	require.Equal(t, a, joined.Id)
	check(a)
	for _, id := range []int64{-1, b + 999} {
		_, err = move(a, id)
		require.Error(t, err)
	}
	_, err = client.MoveAISessionWorkSpace(ctx, &ypb.MoveAISessionWorkSpaceRequest{SessionID: "selected", ExpectedWorkSpaceId: a})
	require.ErrorContains(t, err, "target is required")
	_, err = move(0, b)
	require.ErrorContains(t, err, "binding changed")
	check(a)
	moved, err := move(a, b)
	require.NoError(t, err)
	require.Equal(t, b, moved.Id)
	check(b)
	_, err = move(a, 0)
	require.ErrorContains(t, err, "binding changed")
	check(b)
	directory := t.TempDir()
	create := func(from int64, name string) (*ypb.AIWorkSpace, error) {
		return client.MoveAISessionWorkSpace(ctx, &ypb.MoveAISessionWorkSpaceRequest{
			SessionID: "selected", ExpectedWorkSpaceId: from,
			Target: &ypb.MoveAISessionWorkSpaceRequest_NewWorkSpace{NewWorkSpace: &ypb.AIWorkSpace{Name: name, Directories: []string{directory}}},
		})
	}
	_, err = create(a, "stale")
	require.Error(t, err)
	_, err = create(b, "A")
	require.Error(t, err)
	check(b)
	created, err := create(b, "C")
	require.NoError(t, err)
	require.Positive(t, created.Id)
	require.Equal(t, []string{directory}, created.Directories)
	check(created.Id)
	detached, err := move(created.Id, 0)
	require.NoError(t, err)
	require.Zero(t, detached.Id)
	check(0)
	created, err = create(0, "D")
	require.NoError(t, err)
	check(created.Id)
	list, err := client.QueryAIWorkSpace(ctx, &ypb.QueryAIWorkSpaceRequest{})
	require.NoError(t, err)
	require.Len(t, list.Data, 4)
}
