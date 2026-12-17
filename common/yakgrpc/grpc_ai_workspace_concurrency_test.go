package yakgrpc

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestGRPCMUSTPASS_AIWorkSpace_DeletedAfterNameLookup(t *testing.T) {
	for _, operation := range []string{"join", "move"} {
		t.Run(operation, func(t *testing.T) {
			client, server, err := NewLocalClientAndServerWithTempDatabase(t)
			require.NoError(t, err)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			profile, project := server.GetProfileDatabase(), server.GetProjectDatabase()
			var from int64
			if operation == "move" {
				from = createAIWorkSpaceForDeleteTest(t, client, ctx, "A")
			}
			target := createAIWorkSpaceForDeleteTest(t, client, ctx, "B")
			session := uuid.NewString()
			_, err = yakit.CreateOrUpdateAISessionMetaOnStart(project, session, &ypb.AIStartParams{WorkSpaceId: from}, time.Now())
			require.NoError(t, err)
			cfg := aicommon.NewConfig(ctx, aicommon.WithDisableAutoSkills(true), aicommon.WithPersistentSessionId(session),
				aicommon.WithAIWorkSpaceMonitorDB(func() *gorm.DB { return profile }),
				aicommon.WithAIWorkSpaceSessionDB(func() *gorm.DB { return project }))
			// Load the original snapshot, then prevent background repair from masking a stale write.
			require.True(t, cfg.StartAIWorkSpaceMonitor())
			cfg.StopAIWorkSpaceMonitor()
			before := cfg.Timeline.CurrentAIWorkSpaceSnapshot()
			require.Equal(t, from, cfg.GetAIWorkSpaceID())

			// The synchronous RPC is a barrier between resolving B and claiming its ID.
			var deleted atomic.Bool
			profile.Callback().Query().After("gorm:query").Register("test:delete_resolved_workspace", func(scope *gorm.Scope) {
				ws, ok := scope.Value.(*schema.AIWorkSpace)
				if !ok || int64(ws.ID) != target || !deleted.CompareAndSwap(false, true) {
					return
				}
				resp, err := client.DeleteAIWorkSpace(ctx, &ypb.DeleteAIWorkSpaceRequest{
					Filter: &ypb.AIWorkSpaceFilter{Id: []int64{target}}, KeepAISessions: true,
				})
				require.NoError(t, err)
				require.EqualValues(t, 1, resp.GetEffectRows())
				if operation == "move" {
					// A replacement with the same name is a different destination.
					require.NotEqual(t, target, createAIWorkSpaceForDeleteTest(t, client, ctx, "B"))
				}
			})
			result, err := cfg.ApplyAIWorkSpaceRequest(aicommon.AIWorkSpaceRequest{Operation: operation, Name: "B"})
			require.True(t, deleted.Load())
			require.ErrorIs(t, err, yakit.ErrAIWorkSpaceTargetNotFound)
			require.Nil(t, result)
			meta, err := yakit.GetAISessionMetaBySessionID(project, session)
			require.NoError(t, err)
			require.Equal(t, from, meta.WorkSpaceID)
			require.Equal(t, from, cfg.GetAIWorkSpaceID())
			require.Equal(t, before, cfg.Timeline.CurrentAIWorkSpaceSnapshot())
		})
	}
}

func TestGRPCMUSTPASS_AIWorkSpace_MoveDuringDelete(t *testing.T) {
	for _, mode := range []string{"detach", "cascade"} {
		t.Run(mode, func(t *testing.T) {
			client, server, err := NewLocalClientAndServerWithTempDatabase(t)
			require.NoError(t, err)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			profile, project := server.GetProfileDatabase(), server.GetProjectDatabase()
			a := createAIWorkSpaceForDeleteTest(t, client, ctx, "A")
			b := createAIWorkSpaceForDeleteTest(t, client, ctx, "B")
			c := createAIWorkSpaceForDeleteTest(t, client, ctx, "C")
			selected, resident, other := uuid.NewString(), uuid.NewString(), uuid.NewString()
			for id, ws := range map[string]int64{selected: a, resident: b, other: a} {
				_, err := yakit.CreateOrUpdateAISessionMetaOnStart(project, id, &ypb.AIStartParams{WorkSpaceId: ws}, time.Now())
				require.NoError(t, err)
			}
			move := func(session string, to int64) error {
				_, err := client.MoveAISessionWorkSpace(ctx, &ypb.MoveAISessionWorkSpaceRequest{
					SessionID: session, ExpectedWorkSpaceId: a,
					Target: &ypb.MoveAISessionWorkSpaceRequest_WorkSpaceId{WorkSpaceId: to},
				})
				return err
			}
			// Stop deletion after the project cleanup but before the profile DELETE.
			// A second existence check alone would still see B here.
			var checked bool
			profile.Callback().Delete().Before("gorm:begin_transaction").Register("test:move_during_delete", func(scope *gorm.Scope) {
				if _, ok := scope.Value.(*schema.AIWorkSpace); !ok {
					return
				}
				checked = true
				meta, err := yakit.GetAISessionMetaBySessionID(project, resident)
				if mode == "detach" {
					require.NoError(t, err)
					require.Zero(t, meta.WorkSpaceID)
				} else {
					require.ErrorIs(t, err, gorm.ErrRecordNotFound)
				}
				require.ErrorContains(t, move(selected, b), yakit.ErrAIWorkSpaceDeleting.Error())
				require.NoError(t, move(other, c), "a different destination must stay available")
			})
			_, err = server.DeleteAIWorkSpace(ctx, &ypb.DeleteAIWorkSpaceRequest{
				Filter: &ypb.AIWorkSpaceFilter{Id: []int64{b}}, KeepAISessions: mode == "detach",
			})
			require.NoError(t, err)
			require.True(t, checked)
			_, err = yakit.GetAIWorkSpaceByID(profile, b)
			require.ErrorIs(t, err, gorm.ErrRecordNotFound)
			meta, err := yakit.GetAISessionMetaBySessionID(project, selected)
			require.NoError(t, err)
			require.Equal(t, a, meta.WorkSpaceID)
		})
	}
}
