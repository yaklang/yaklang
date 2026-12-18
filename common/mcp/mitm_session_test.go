package mcp

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/yakgrpc/mitmv2"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

type mitmTestResponse struct {
	response *ypb.MITMV2Response
	err      error
}

type controlledMITMStream struct {
	grpc.ClientStream
	ctx       context.Context
	sent      chan *ypb.MITMV2Request
	responses chan mitmTestResponse
	mu        sync.Mutex
	sendErr   error
	blockSend bool
}

func (s *controlledMITMStream) Context() context.Context { return s.ctx }
func (s *controlledMITMStream) Send(req *ypb.MITMV2Request) error {
	s.mu.Lock()
	err, block := s.sendErr, s.blockSend
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if block {
		<-s.ctx.Done()
		return s.ctx.Err()
	}
	select {
	case s.sent <- proto.Clone(req).(*ypb.MITMV2Request):
		return nil
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
}
func (s *controlledMITMStream) Recv() (*ypb.MITMV2Response, error) {
	select {
	case next := <-s.responses:
		return next.response, next.err
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	}
}

type controlledMITMClient struct {
	ypb.YakClient
	opened     chan *controlledMITMStream
	mu         sync.Mutex
	persistErr error
	saved      int
	project    *gorm.DB
}

func (c *controlledMITMClient) GetProjectDatabase() *gorm.DB { return c.project }
func (c *controlledMITMClient) GetProfileDatabase() *gorm.DB { return nil }
func (c *controlledMITMClient) MITMV2(ctx context.Context, _ ...grpc.CallOption) (ypb.Yak_MITMV2Client, error) {
	s := &controlledMITMStream{ctx: ctx, sent: make(chan *ypb.MITMV2Request, 8), responses: make(chan mitmTestResponse, 8)}
	c.opened <- s
	return s, nil
}
func (c *controlledMITMClient) SetMITMFilter(context.Context, *ypb.SetMITMFilterRequest, ...grpc.CallOption) (*ypb.SetMITMFilterResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.saved++
	return &ypb.SetMITMFilterResponse{}, c.persistErr
}
func (c *controlledMITMClient) SetCurrentRules(context.Context, *ypb.MITMContentReplacers, ...grpc.CallOption) (*ypb.Empty, error) {
	return &ypb.Empty{}, nil
}

func newMITMOwnerForTest(t *testing.T, client *controlledMITMClient) *MCPServer {
	t.Helper()
	if client.project == nil {
		db, err := gorm.Open("sqlite3", ":memory:")
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		client.project = db
	}
	owner, err := NewMCPServer(WithEnableMITMToolSet(), WithGRPCClient(client))
	require.NoError(t, err)
	t.Cleanup(func() { owner.Close() })
	return owner
}

func callMITMToolAsync(owner *MCPServer, ctx context.Context, name string, args map[string]any) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := CallBuiltinTool(owner, ctx, name, args)
		done <- err
	}()
	return done
}

func receiveMITMTestValue[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for MITM test event")
		var zero T
		return zero
	}
}

func startOwnedMITMForTest(t *testing.T, owner *MCPServer, client *controlledMITMClient) *controlledMITMStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := callMITMToolAsync(owner, ctx, "start_mitm_v2", map[string]any{"host": "127.0.0.1", "port": 18080})
	stream := receiveMITMTestValue(t, client.opened)
	require.EqualValues(t, 18080, receiveMITMTestValue(t, stream.sent).GetPort())
	// Initial state messages arrive before the readiness message. They must
	// never be mistaken for an acknowledgement of a later update.
	stream.responses <- mitmTestResponse{response: &ypb.MITMV2Response{JustFilter: true, JustContentReplacer: true}}
	stream.responses <- mitmTestResponse{response: &ypb.MITMV2Response{HaveMessage: true, Message: &ypb.ExecResult{Message: []byte("starting mitm server")}}}
	require.NoError(t, receiveMITMTestValue(t, started))
	return stream
}

func mitmFilterTestArgs(path string) map[string]any {
	return map[string]any{"filterData": map[string]any{"excludeUri": []any{map[string]any{"matcherType": "word", "group": []string{path}}}}}
}

func TestMITMSessionControlAcknowledgement(t *testing.T) {
	client := &controlledMITMClient{opened: make(chan *controlledMITMStream, 4)}
	owner := newMITMOwnerForTest(t, client)
	stream := startOwnedMITMForTest(t, owner, client)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, release := mitmv2.Sessions.Begin(stream.ctx, client.project.DB(), mitmv2.Info{ID: "proxy"})
	defer release()
	session.Ready()
	incoming := make(chan *ypb.MITMV2Request, 1)
	complete := make(chan error, 1)
	go session.Run(func(req *ypb.MITMV2Request) (*ypb.MITMV2Response, error) {
		incoming <- req
		select {
		case err := <-complete:
			return nil, err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}, func(*ypb.MITMV2Response, error) {})

	updated := callMITMToolAsync(owner, ctx, "set_mitm_filter", mitmFilterTestArgs("/blocked"))
	request := receiveMITMTestValue(t, incoming)
	require.True(t, request.GetUpdateFilter())
	require.Equal(t, "/blocked", request.GetFilterData().ExcludeUri[0].Group[0])
	// A matching stream event is not an acknowledgement of a local command.
	stream.responses <- mitmTestResponse{response: &ypb.MITMV2Response{JustFilter: true, FilterData: request.FilterData}}
	select {
	case err := <-updated:
		t.Fatalf("returned before execution: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	complete <- errors.New("database write failed")
	require.ErrorContains(t, receiveMITMTestValue(t, updated), "database write failed")
	require.NoError(t, stream.ctx.Err())

	updated = callMITMToolAsync(owner, ctx, "set_current_rules", map[string]any{"rules": []any{}})
	require.True(t, receiveMITMTestValue(t, incoming).GetSetContentReplacers())
	complete <- nil
	require.NoError(t, receiveMITMTestValue(t, updated))
	require.Empty(t, stream.sent)
	require.Empty(t, client.opened)
	require.Zero(t, client.saved, "live commands own persistence")
	owner.Close()
	require.ErrorIs(t, stream.ctx.Err(), context.Canceled)
	_, err := CallBuiltinTool(owner, ctx, "set_mitm_filter", mitmFilterTestArgs("/closed"))
	require.ErrorContains(t, err, "MCP server is closed")
}

func TestMITMSessionOwnership(t *testing.T) {
	client := &controlledMITMClient{opened: make(chan *controlledMITMStream, 4)}
	first, second := newMITMOwnerForTest(t, client), newMITMOwnerForTest(t, client)
	firstStream := startOwnedMITMForTest(t, first, client)
	secondStream := startOwnedMITMForTest(t, second, client)
	session, release := mitmv2.Sessions.Begin(secondStream.ctx, client.project.DB(), mitmv2.Info{ID: "second"})
	defer release()
	session.Ready()
	go session.Run(func(req *ypb.MITMV2Request) (*ypb.MITMV2Response, error) {
		return &ypb.MITMV2Response{JustFilter: true, FilterData: req.FilterData}, nil
	}, func(*ypb.MITMV2Response, error) {})
	args := mitmFilterTestArgs("/other")
	args["sessionId"] = "second"
	_, err := CallBuiltinTool(first, context.Background(), "set_mitm_filter", args)
	require.NoError(t, err)
	require.Empty(t, firstStream.sent)
	require.Empty(t, secondStream.sent)
	first.Close()
	require.ErrorIs(t, firstStream.ctx.Err(), context.Canceled)
	require.NoError(t, secondStream.ctx.Err())
	_, err = CallBuiltinTool(second, context.Background(), "set_mitm_filter", args)
	require.NoError(t, err)
	secondStream.responses <- mitmTestResponse{err: io.EOF}
	require.Eventually(t, func() bool { return secondStream.ctx.Err() != nil }, time.Second, time.Millisecond)
	_, err = CallBuiltinTool(second, context.Background(), "set_mitm_filter", args)
	require.ErrorContains(t, err, "not found")
	require.Zero(t, client.saved)
}

func TestMITMSessionStartupSendFailures(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		streamCtx, stop := context.WithCancel(context.Background())
		stream := &controlledMITMStream{ctx: streamCtx, sendErr: io.ErrClosedPipe, blockSend: blocked}
		session := &mitmV2Session{stream: stream, cancel: stop, done: make(chan struct{})}
		err := session.send(ctx, &ypb.MITMV2Request{})
		cancel()
		require.Error(t, err)
		require.ErrorIs(t, streamCtx.Err(), context.Canceled)
	}
}

func TestMITMSessionPersistenceAndStartupFailure(t *testing.T) {
	client := &controlledMITMClient{opened: make(chan *controlledMITMStream, 4)}
	owner := newMITMOwnerForTest(t, client)
	_, err := CallBuiltinTool(owner, context.Background(), "set_mitm_filter", mitmFilterTestArgs("/before-start"))
	require.NoError(t, err)
	require.Empty(t, client.opened, "saving configuration must not start a proxy")
	client.mu.Lock()
	client.persistErr = errors.New("database write failed")
	client.mu.Unlock()
	_, err = CallBuiltinTool(owner, context.Background(), "set_mitm_filter", mitmFilterTestArgs("/not-saved"))
	require.ErrorContains(t, err, "database write failed")
	require.Empty(t, client.opened)

	started := callMITMToolAsync(owner, context.Background(), "start_mitm_v2", map[string]any{"port": 18081})
	failed := receiveMITMTestValue(t, client.opened)
	receiveMITMTestValue(t, failed.sent)
	failed.responses <- mitmTestResponse{err: errors.New("address already in use")}
	require.ErrorContains(t, receiveMITMTestValue(t, started), "address already in use")
	require.ErrorIs(t, failed.ctx.Err(), context.Canceled)
}

func TestMITMSessionProjectBindingAndTimeout(t *testing.T) {
	client := &controlledMITMClient{opened: make(chan *controlledMITMStream, 1)}
	owner := newMITMOwnerForTest(t, client)
	other, err := gorm.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	defer other.Close()
	active := client.project
	owner.projectDBProvider = func() *gorm.DB { return active.New() }

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, unregister := mitmv2.Sessions.Begin(ctx, client.project.DB(), mitmv2.Info{ID: "gui"})
	defer unregister()
	session.Ready()
	args := mitmFilterTestArgs("/example")
	args["sessionId"] = "gui"

	// Simulate an occupied command loop. A timeout must not close or persist
	// anything on the external session.
	wait, stop := context.WithTimeout(ctx, 30*time.Millisecond)
	defer stop()
	_, err = CallBuiltinTool(owner, wait, "set_mitm_filter", args)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	active = other
	_, err = CallBuiltinTool(owner, ctx, "set_mitm_filter", args)
	require.ErrorContains(t, err, "not found")
	require.Zero(t, client.saved)
	active = client.project
	go session.Run(func(req *ypb.MITMV2Request) (*ypb.MITMV2Response, error) {
		return &ypb.MITMV2Response{JustFilter: true, FilterData: req.FilterData}, nil
	}, func(*ypb.MITMV2Response, error) {})
	_, err = CallBuiltinTool(owner, ctx, "set_mitm_filter", args)
	require.NoError(t, err)
	owner.Close()
	_, err = session.Execute(ctx, &ypb.MITMV2Request{RecoverContext: true})
	require.NoError(t, err, "MCP shutdown must leave the external session running")
}
