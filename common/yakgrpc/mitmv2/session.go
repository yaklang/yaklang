// Package mitmv2 connects in-process callers to the command loop owned by a
// running MITMV2 stream. It does not own the proxy or the gRPC connection.
package mitmv2

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

var ErrClosed = errors.New("MITMV2 session closed")

type Info struct {
	ID         string   `json:"sessionId"`
	Host       string   `json:"host"`
	Port       int      `json:"port"`
	ExtraPorts []uint32 `json:"extraPorts,omitempty"`
}

type command struct {
	ctx   context.Context
	req   *ypb.MITMV2Request
	reply chan result // nil for requests received on the owning stream
}

type result struct {
	rsp *ypb.MITMV2Response
	err error
}

type Session struct {
	ctx      context.Context
	info     Info
	ready    atomic.Bool
	commands chan command
}

// Submit passes ownership of a request from the stream's sole Recv goroutine
// to the command loop. An unbuffered queue keeps the stream backpressured.
func (s *Session) Submit(req *ypb.MITMV2Request) error {
	select {
	case <-s.ctx.Done():
		return ErrClosed
	case s.commands <- command{ctx: s.ctx, req: req}:
		return nil
	}
}

// Execute waits for this command's result, independently of stream events.
// A timed out caller never cancels the proxy or blocks a late completion.
func (s *Session) Execute(ctx context.Context, req *ypb.MITMV2Request) (*ypb.MITMV2Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, errors.New("empty MITMV2 command")
	}
	cmd := command{ctx: ctx, req: proto.Clone(req).(*ypb.MITMV2Request), reply: make(chan result, 1)}
	select {
	case <-s.ctx.Done():
		return nil, ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	case s.commands <- cmd:
	}
	select {
	case <-s.ctx.Done():
		return nil, ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-cmd.reply:
		return res.rsp, res.err
	}
}

// Run serializes state changes from both sources. Stream sanitization can
// mutate responses, so events and in-process replies need independent copies.
func (s *Session) Run(handle func(*ypb.MITMV2Request) (*ypb.MITMV2Response, error), notify func(*ypb.MITMV2Response, error)) {
	for {
		select {
		case <-s.ctx.Done():
			return
		case cmd := <-s.commands:
			if s.ctx.Err() != nil {
				return
			}
			if cmd.ctx.Err() != nil {
				continue
			}
			rsp, err := handle(cmd.req)
			if cmd.reply != nil {
				cmd.reply <- result{rsp: cloneResponse(rsp), err: err}
				// A read by another client must not refresh the UI's editor.
				if cmd.req.GetRecoverContext() || err != nil {
					continue
				}
			}
			if rsp != nil || err != nil {
				notify(cloneResponse(rsp), err)
			}
		}
	}
}

func cloneResponse(rsp *ypb.MITMV2Response) *ypb.MITMV2Response {
	if rsp == nil {
		return nil
	}
	return proto.Clone(rsp).(*ypb.MITMV2Response)
}
