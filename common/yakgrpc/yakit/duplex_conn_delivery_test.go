package yakit

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestBroadcastAISessionChanged(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	responses := make(chan *ypb.DuplexConnectionResponse, 1)
	registerServerPushCallback(t.Name(), ctx, 2, func(response *ypb.DuplexConnectionResponse) error {
		responses <- response
		return nil
	})
	t.Cleanup(func() { UnRegisterServerPushCallback(t.Name()) })

	BroadcastAISessionChanged(AISessionPushActionStarted, "ai-schedule-running-session")
	select {
	case response := <-responses:
		require.Equal(t, ServerPushType_AISession, response.GetMessageType())
		var push AISessionPush
		require.NoError(t, json.Unmarshal(response.GetData(), &push))
		require.Equal(t, AISessionPushActionStarted, push.Action)
		require.Equal(t, "ai-schedule-running-session", push.SessionID)
		require.True(t, push.IsRunning)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for AI session server push")
	}
}

func TestSendWebFuzzerExecution(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	responses := make(chan *ypb.DuplexConnectionResponse, 1)
	registerServerPushCallback(t.Name(), ctx, 2, func(response *ypb.DuplexConnectionResponse) error {
		responses <- response
		return nil
	})
	t.Cleanup(func() { UnRegisterServerPushCallback(t.Name()) })

	command := WebFuzzerExecutionPush{ProjectID: "project", ExecutionID: "mcp-execution", PageID: "mcp-tab", ExpiresAt: 123456789}
	require.False(t, SendWebFuzzerExecution(command))
	require.True(t, SetServerPushSubscription(t.Name(), WorkspaceEvent, true))
	observer := t.Name() + "-observer"
	other := make(chan *ypb.DuplexConnectionResponse, 2)
	registerServerPushCallback(observer, ctx, 2, func(response *ypb.DuplexConnectionResponse) error {
		other <- response
		return nil
	})
	t.Cleanup(func() { UnRegisterServerPushCallback(observer) })
	require.True(t, SetServerPushSubscription(observer, WorkspaceEvent, true))
	require.False(t, SendWebFuzzerExecution(command))
	require.True(t, SetServerPushSubscription(observer, WorkspaceEvent, false))
	require.True(t, SendWebFuzzerExecution(command))
	select {
	case response := <-responses:
		require.Equal(t, ServerPushType_WebFuzzerExecution, response.GetMessageType())
		var push WebFuzzerExecutionPush
		require.NoError(t, json.Unmarshal(response.GetData(), &push))
		require.Equal(t, "project", push.ProjectID)
		require.Equal(t, "mcp-execution", push.ExecutionID)
		require.Equal(t, "mcp-tab", push.PageID)
		require.EqualValues(t, 123456789, push.ExpiresAt)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Web Fuzzer execution server push")
	}
	// FIFO markers ensure all earlier commands have been processed.
	broadcastRaw(&ypb.DuplexConnectionResponse{MessageType: "end"})
	for _, ch := range []chan *ypb.DuplexConnectionResponse{responses, other} {
		select {
		case msg := <-ch:
			require.Equal(t, "end", msg.MessageType)
		case <-time.After(time.Second):
			t.Fatal("missing queue marker")
		}
	}
}

func TestServerPushSlowClientDoesNotBlockOtherClients(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	slowStarted := make(chan struct{}, 1)
	releaseSlow := make(chan struct{})
	fastReceived := make(chan *ypb.DuplexConnectionResponse, 1)

	registerServerPushCallback("slow-client", ctx, 2, func(response *ypb.DuplexConnectionResponse) error {
		slowStarted <- struct{}{}
		<-releaseSlow
		return nil
	})
	registerServerPushCallback("fast-client", ctx, 2, func(response *ypb.DuplexConnectionResponse) error {
		fastReceived <- response
		return nil
	})
	t.Cleanup(func() {
		UnRegisterServerPushCallback("slow-client")
		UnRegisterServerPushCallback("fast-client")
	})

	response := &ypb.DuplexConnectionResponse{MessageType: ServerPushType_HttpFlow, Timestamp: 1}
	startedAt := time.Now()
	broadcastRaw(response)
	require.Less(t, time.Since(startedAt), 50*time.Millisecond)

	select {
	case <-slowStarted:
	case <-time.After(time.Second):
		t.Fatal("slow client sender did not start")
	}
	select {
	case received := <-fastReceived:
		require.Same(t, response, received)
	case <-time.After(time.Second):
		t.Fatal("fast client was blocked by slow client")
	}

	unregisterStartedAt := time.Now()
	UnRegisterServerPushCallback("slow-client")
	require.Less(t, time.Since(unregisterStartedAt), 50*time.Millisecond)
	close(releaseSlow)
}

func TestServerPushQueueKeepsLatestCoalescedInvalidation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	releaseFirst := make(chan struct{})
	sent := make(chan int64, 4)
	description := newServerPushDescription("coalescing-client", 1, func(response *ypb.DuplexConnectionResponse) error {
		sent <- response.GetTimestamp()
		if response.GetTimestamp() == 1 {
			<-releaseFirst
		}
		return nil
	})
	go description.run(ctx)
	t.Cleanup(description.stop)

	require.True(t, description.enqueue(&ypb.DuplexConnectionResponse{
		MessageType: ServerPushType_HttpFlow,
		Timestamp:   1,
	}))
	require.Equal(t, int64(1), receiveServerPushTimestamp(t, sent))
	require.True(t, description.enqueue(&ypb.DuplexConnectionResponse{
		MessageType: ServerPushType_HttpFlow,
		Timestamp:   2,
	}))
	require.True(t, description.enqueue(&ypb.DuplexConnectionResponse{
		MessageType: ServerPushType_HttpFlow,
		Timestamp:   3,
	}))
	require.True(t, description.enqueue(&ypb.DuplexConnectionResponse{
		MessageType: ServerPushType_HttpFlow,
		Timestamp:   4,
	}))

	close(releaseFirst)
	require.Equal(t, int64(2), receiveServerPushTimestamp(t, sent))
	require.Equal(t, int64(4), receiveServerPushTimestamp(t, sent))
	select {
	case unexpected := <-sent:
		t.Fatalf("unexpected superseded notification: %d", unexpected)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestHTTPFlowCommittedIsCoalescibleForSlowShadowConsumers(t *testing.T) {
	require.True(t, isCoalescibleServerPush(ServerPushType_HTTPFlowCommitted))
}

func TestServerPushClientSerializesSends(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	var (
		mutex      sync.Mutex
		inSend     bool
		concurrent bool
		deliveries []int64
	)
	description := newServerPushDescription("serial-client", 16, func(response *ypb.DuplexConnectionResponse) error {
		mutex.Lock()
		if inSend {
			concurrent = true
		}
		inSend = true
		mutex.Unlock()
		time.Sleep(time.Millisecond)
		mutex.Lock()
		deliveries = append(deliveries, response.GetTimestamp())
		inSend = false
		mutex.Unlock()
		return nil
	})
	go description.run(ctx)
	t.Cleanup(description.stop)

	for timestamp := int64(1); timestamp <= 8; timestamp++ {
		require.True(t, description.enqueue(&ypb.DuplexConnectionResponse{
			MessageType: "ordered",
			Timestamp:   timestamp,
		}))
	}
	require.Eventually(t, func() bool {
		mutex.Lock()
		defer mutex.Unlock()
		return len(deliveries) == 8
	}, time.Second, 5*time.Millisecond)

	mutex.Lock()
	defer mutex.Unlock()
	require.False(t, concurrent)
	require.Equal(t, []int64{1, 2, 3, 4, 5, 6, 7, 8}, deliveries)
}

func receiveServerPushTimestamp(t *testing.T, values <-chan int64) int64 {
	t.Helper()
	select {
	case value := <-values:
		return value
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for server push delivery")
		return 0
	}
}

func BenchmarkServerPushSlowConsumerIsolation(b *testing.B) {
	response := &ypb.DuplexConnectionResponse{MessageType: ServerPushType_HttpFlow, Timestamp: 1}

	b.Run("legacy-synchronous-send", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			time.Sleep(100 * time.Microsecond)
			_ = response
		}
	})

	b.Run("bounded-per-client-queue", func(b *testing.B) {
		ctx, cancel := context.WithCancel(context.Background())
		description := newServerPushDescription("benchmark-client", 8, func(*ypb.DuplexConnectionResponse) error {
			time.Sleep(100 * time.Microsecond)
			return nil
		})
		go description.run(ctx)
		b.Cleanup(func() {
			description.stop()
			cancel()
		})
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			description.enqueue(response)
		}
	})
}

func TestAIWorkSpaceChangesUseDuplex(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	db := newAIWorkSpaceTestDB(t)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)
	require.NoError(t, db.Create(&schema.AISession{SessionID: "duplex-workspace"}).Error)
	responses := make(chan *ypb.DuplexConnectionResponse, 32)
	registerServerPushCallback(t.Name(), ctx, 32, func(response *ypb.DuplexConnectionResponse) error {
		if response.GetMessageType() == ServerPushType_AIWorkSpace {
			responses <- response
		}
		return nil
	})
	t.Cleanup(func() { UnRegisterServerPushCallback(t.Name()) })
	workspace := newAIWorkSpace("default", "/z", "/a")
	require.NoError(t, CreateAISessionWorkSpace(db, db, "duplex-workspace", 0, workspace))
	select {
	case response := <-responses:
		require.JSONEq(t, `{"action":"changed"}`, string(response.GetData()))
	case <-time.After(time.Second):
		t.Fatal("workspace change must reach the duplex connection without an AI stream")
	}
	stored, err := GetAISessionMetaBySessionID(db, "duplex-workspace")
	require.NoError(t, err)
	require.EqualValues(t, workspace.ID, stored.WorkSpaceID)
	require.Equal(t, []string{"/z", "/a"}, queryAIWorkSpaceByID(t, db, workspace.ID).GetDirectories())
	workspace.SetDirectories(nil)
	require.NoError(t, UpdateAIWorkSpace(db, workspace))
	require.Empty(t, queryAIWorkSpaceByID(t, db, workspace.ID).GetDirectories())
	require.True(t, isCoalescibleServerPush(ServerPushType_AIWorkSpace))
}
