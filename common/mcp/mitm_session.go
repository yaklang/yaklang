package mcp

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

const mitmControlTimeout = 10 * time.Second

// Only streams started by this MCP server are owned here. Runtime commands
// go to the engine session, never through another client's transport.
type mitmV2Session struct {
	stream  ypb.Yak_MITMV2Client
	cancel  context.CancelFunc
	ready   chan struct{}
	done    chan struct{}
	onClose func()
	once    sync.Once
	mu      sync.Mutex
	err     error
	id      string // published by closing ready
}

func (s *mitmV2Session) stop(err error) {
	s.once.Do(func() {
		s.mu.Lock()
		s.err = err
		s.mu.Unlock()
		s.cancel()
		if s.onClose != nil {
			s.onClose()
		}
		close(s.done)
	})
}

func (s *mitmV2Session) closedError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Errorf("MITM stream closed: %w", s.err)
}

func (s *mitmV2Session) receive(status *backgroundStreamStatus) {
	ready := false
	for {
		rsp, err := s.stream.Recv()
		if err != nil {
			s.stop(err)
			return
		}
		if !ready && rsp.GetPipelineStats().GetSessionId() != "" {
			s.id = rsp.GetPipelineStats().GetSessionId()
		}
		if rsp.GetHaveMessage() && rsp.GetMessage() != nil {
			content := handleExecMessage(string(rsp.GetMessage().GetMessage()))
			if content != "" {
				status.Logs = append(status.Logs, content)
			}
			if !ready && strings.Contains(content, "starting mitm server") {
				ready = true
				close(s.ready)
			}
		}
	}
}

func (s *mitmV2Session) waitReady(ctx context.Context) error {
	select {
	case <-s.done:
		return s.closedError()
	default:
	}
	select {
	case <-s.ready:
		return nil
	case <-s.done:
		return s.closedError()
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Only the initial request is sent via this stream.
func (s *mitmV2Session) send(ctx context.Context, req *ypb.MITMV2Request) error {
	result := make(chan error, 1)
	go func() { result <- s.stream.Send(req) }()
	select {
	case err := <-result:
		if err != nil {
			s.stop(err)
		}
		return err
	case <-s.done:
		return s.closedError()
	case <-ctx.Done():
		s.stop(ctx.Err())
		return ctx.Err()
	}
}

func (s *MCPServer) checkMITMOpen(ctx context.Context) error {
	s.mitmMu.Lock()
	defer s.mitmMu.Unlock()
	if s.mitmClosed {
		return fmt.Errorf("MCP server is closed")
	}
	return ctx.Err()
}

// Resolve the binding per call: the selected project may change while MCP
// stays running. A local client without a pinned server uses the process DB.
func (s *MCPServer) mitmProject() *sql.DB {
	db := s.getProjectDatabase()
	if db == nil && s.projectDBProvider == nil {
		if client, ok := s.grpcClient.(interface{ GetProjectDatabase() *gorm.DB }); ok {
			db = client.GetProjectDatabase()
			if db == nil {
				db = consts.GetGormProjectDatabase()
			}
		}
	}
	if db == nil {
		return nil
	}
	return db.DB()
}

func (s *MCPServer) closeMITMSessions() {
	s.mitmMu.Lock()
	s.mitmClosed = true
	sessions := make([]*mitmV2Session, 0, len(s.mitmSessions))
	for session := range s.mitmSessions {
		sessions = append(sessions, session)
	}
	s.mitmMu.Unlock()
	for _, session := range sessions {
		session.stop(context.Canceled)
	}
}
