package yakgrpc

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/grpc/metadata"
)

// Exercise the real duplex subscription, project KV and acknowledgement path.
// A probe confirms registration without depending on scheduler timing.
func TestWebFuzzerWorkspaceDuplex(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClient(true)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stream, err := client.DuplexConnection(ctx)
	require.NoError(t, err)
	require.NoError(t, stream.Send(&ypb.DuplexConnectionRequest{MessageType: yakit.WorkspaceSubscribe}))
	receive := func(kind string) []byte {
		t.Helper()
		for {
			msg, err := stream.Recv()
			require.NoError(t, err)
			if msg.MessageType == kind {
				return msg.Data
			}
		}
	}
	const probe = "workspace-test-probe"
	probeCtx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-probeCtx.Done():
				return
			case <-ticker.C:
				yakit.BroadcastDataToSubscribers(yakit.WorkspaceEvent, probe, struct{}{})
			}
		}
	}()
	receive(probe)
	stop()
	read := func(key string) string {
		t.Helper()
		got, err := client.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: key})
		require.NoError(t, err)
		return got.Value
	}
	project := read(yakit.WebFuzzerIdentityKey)
	require.NotEmpty(t, project)
	started := make(chan *yakit.WorkspaceHandoff, 1)
	failed := make(chan error, 1)
	go func() {
		op, err := yakit.PrepareWebFuzzerWorkspace(ctx, project)
		if err != nil {
			failed <- err
			return
		}
		started <- op
	}()
	ack := func(phase, answer string) string {
		t.Helper()
		var event map[string]any
		require.NoError(t, json.Unmarshal(receive(yakit.WorkspaceEvent), &event))
		require.Equal(t, phase, event["phase"])
		require.Equal(t, project, event["projectId"])
		event["phase"] = answer
		data, err := json.Marshal(event)
		require.NoError(t, err)
		require.NoError(t, stream.Send(&ypb.DuplexConnectionRequest{MessageType: yakit.WorkspaceAck, Data: data}))
		return event["operationId"].(string)
	}
	id := ack("prepare", "ready")
	var op *yakit.WorkspaceHandoff
	select {
	case op = <-started:
	case err := <-failed:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.NotNil(t, op)
	defer op.Close()
	var snapshot yakit.WebFuzzerSnapshot
	require.NoError(t, json.Unmarshal([]byte(read(yakit.WebFuzzerSnapshotKey)), &snapshot))
	require.Equal(t, project, snapshot.ProjectID)
	require.NotEmpty(t, snapshot.Revision)
	for _, key := range []string{yakit.WebFuzzerCacheProjectKey, yakit.WebFuzzerSequenceKey} {
		_, err := client.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: key, Value: "[]"})
		require.ErrorContains(t, err, "being updated")
	}
	synced := make(chan string, 1)
	go func() { synced <- op.Finish(snapshot.Revision, "") }()
	require.Equal(t, id, ack("finish", "synced"))
	require.Equal(t, "synced", <-synced)
}

func TestWebFuzzerSaveRejectsStaleProject(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClient(true)
	require.NoError(t, err)
	ctx := context.Background()
	read := func() yakit.WebFuzzerSnapshot {
		t.Helper()
		res, err := client.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerSnapshotKey})
		require.NoError(t, err)
		var snap yakit.WebFuzzerSnapshot
		require.NoError(t, json.Unmarshal([]byte(res.Value), &snap))
		return snap
	}
	before := read()
	for _, key := range []string{yakit.WebFuzzerCacheProjectKey, yakit.WebFuzzerSequenceKey} {
		stale := metadata.AppendToOutgoingContext(ctx, yakit.WebFuzzerProjectHeader, "previous-session")
		_, err = client.SetProjectKey(stale, &ypb.SetKeyRequest{Key: key, Value: "[]"})
		require.ErrorContains(t, err, "project changed")
		require.Equal(t, before, read())
	}
}
