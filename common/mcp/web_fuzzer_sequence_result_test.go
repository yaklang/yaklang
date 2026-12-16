package mcp

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/grpc"
)

type sequenceResultClient struct {
	ypb.YakClient
	frames []*ypb.FuzzerSequenceResponse
}

type sequenceResultStream struct {
	ypb.Yak_HTTPFuzzerSequenceClient
	frames []*ypb.FuzzerSequenceResponse
}

func (c sequenceResultClient) HTTPFuzzerSequence(context.Context, *ypb.FuzzerRequests, ...grpc.CallOption) (ypb.Yak_HTTPFuzzerSequenceClient, error) {
	return &sequenceResultStream{frames: c.frames}, nil
}

func (s *sequenceResultStream) Recv() (*ypb.FuzzerSequenceResponse, error) {
	if len(s.frames) == 0 {
		return nil, io.EOF
	}
	frame := s.frames[0]
	s.frames = s.frames[1:]
	return frame, nil
}

func TestWebFuzzerSequencePartialResults(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	a, b := &ypb.FuzzerRequest{FuzzerIndex: "partial/a"}, &ypb.FuzzerRequest{FuzzerIndex: "partial/b"}
	plan := webFuzzerEnginePlan{DB: srv.getProjectDatabase(), Timeout: time.Second, Steps: []webFuzzerEngineStep{
		{ID: "a", TabID: "one", Request: a}, {ID: "b", TabID: "two", Request: b},
	}}
	first := &ypb.FuzzerSequenceResponse{Request: a, Response: &ypb.FuzzerResponse{TaskId: 8765, Ok: true}}
	second := &ypb.FuzzerSequenceResponse{Request: b, Response: &ypb.FuzzerResponse{TaskId: 8766, Ok: true}}
	bad := &ypb.FuzzerSequenceResponse{Request: b, Response: &ypb.FuzzerResponse{TaskId: 8767, Reason: "failed response"}}
	for _, tc := range []struct {
		name              string
		frames            []*ypb.FuzzerSequenceResponse
		operation, status string
		tasks             int
	}{
		{"first response then EOF", []*ypb.FuzzerSequenceResponse{first}, "incomplete", "not_executed", 0},
		{"failed sibling", []*ypb.FuzzerSequenceResponse{first, bad, second, {Request: b, StepStatus: "completed"}}, "failed", "failed", 2},
		{"branch failed before task creation", []*ypb.FuzzerSequenceResponse{first, second, {Request: b, StepStatus: "failed", StepReason: "branch failed"}}, "failed", "failed", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := plan.execute(ctx, sequenceResultClient{frames: tc.frames}, true)
			require.NoError(t, err)
			require.True(t, res.IsError)
			payload := decodeWebFuzzerToolResult(t, res)
			require.Equal(t, false, payload["ok"])
			require.Equal(t, tc.operation, payload["operation"])
			steps := payload["steps"].([]any)
			require.Equal(t, "completed", steps[0].(map[string]any)["status"])
			last := steps[1].(map[string]any)
			require.Equal(t, tc.status, last["status"])
			require.NotEmpty(t, last["reason"])
			require.Len(t, last["taskIds"], tc.tasks)
		})
	}
}

func TestWebFuzzerSequenceFailureOutsideResponseSample(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	request := &ypb.FuzzerRequest{FuzzerIndex: "sample/a"}
	plan := webFuzzerEnginePlan{
		DB: srv.getProjectDatabase(), Timeout: time.Second,
		Steps: []webFuzzerEngineStep{{ID: "a", TabID: "one", Request: request}},
	}
	var frames []*ypb.FuzzerSequenceResponse
	for id := int64(1); id <= 11; id++ {
		frames = append(frames, &ypb.FuzzerSequenceResponse{
			Request: request, Response: &ypb.FuzzerResponse{TaskId: id, Ok: true},
		})
	}
	frames = append(frames, &ypb.FuzzerSequenceResponse{
		Request: request, Response: &ypb.FuzzerResponse{TaskId: 12, Reason: "late failure"},
	})
	res, err := plan.execute(ctx, sequenceResultClient{frames: frames}, true)
	require.NoError(t, err)
	require.True(t, res.IsError)
	payload := decodeWebFuzzerToolResult(t, res)
	require.Equal(t, "failed", payload["operation"])
	require.EqualValues(t, 12, payload["totalResponses"])
	require.EqualValues(t, 11, payload["successResponses"])
	require.EqualValues(t, 1, payload["failedResponses"])
	require.Len(t, payload["responses"], 10)
	step := payload["steps"].([]any)[0].(map[string]any)
	require.Equal(t, "late failure", step["reason"])
	require.Len(t, step["taskIds"], 12)
}

func TestWebFuzzerSequenceChildFailureAndFilteredOutput(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("filtered-local-result"))
	}))
	defer target.Close()
	packet := fmt.Sprintf("GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", strings.TrimPrefix(target.URL, "http://"))
	for _, filtered := range []bool{false, true} {
		id := uuid.NewString()
		plan := webFuzzerEnginePlan{DB: srv.getProjectDatabase(), ExecutionID: id, Timeout: 5 * time.Second}
		for _, step := range []string{"a", "b", "c"} {
			req := &ypb.FuzzerRequest{FuzzerIndex: id + "/" + step, FuzzerTabIndex: step, Request: packet}
			if step == "b" {
				// Fail before a task is created. The first step still has a successful response.
				req.Request = ""
			}
			plan.Steps = append(plan.Steps, webFuzzerEngineStep{ID: step, TabID: step, Request: req})
		}
		if filtered {
			first := plan.Steps[0].Request
			first.EngineDropPacket = true
			first.Matchers = []*ypb.HTTPResponseMatcher{{MatcherType: "word", Scope: "raw", Condition: "and", Group: []string{"filtered-local-result"}, Action: "discard"}}
		}
		res, err := plan.execute(ctx, srv.grpcClient, true)
		require.NoError(t, err)
		payload := decodeWebFuzzerToolResult(t, res)
		steps := payload["steps"].([]any)
		require.Len(t, steps, 3)
		require.Equal(t, "completed", steps[0].(map[string]any)["status"])
		child, last := steps[1].(map[string]any), steps[2].(map[string]any)
		require.Empty(t, child["taskIds"])
		require.Empty(t, last["taskIds"])
		if filtered {
			require.False(t, res.IsError, "%v", payload)
			require.Equal(t, true, payload["ok"])
			require.Equal(t, "completed_with_skips", payload["operation"])
			require.Equal(t, "skipped", child["status"])
			require.Equal(t, "skipped", last["status"])
			require.EqualValues(t, 0, payload["totalResponses"])
		} else {
			require.True(t, res.IsError)
			require.Equal(t, false, payload["ok"])
			require.Equal(t, "failed", payload["operation"])
			require.Equal(t, "failed", child["status"])
			require.Contains(t, child["reason"], "empty request")
			require.Contains(t, payload["reason"], "sequence step 2")
			require.Equal(t, "not_executed", last["status"])
			require.EqualValues(t, 1, payload["totalResponses"])
		}
	}
}

func TestWebFuzzerCancelledStreamWithCleanEOF(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	run, cancel := context.WithCancel(ctx)
	cancel()
	request := &ypb.FuzzerRequest{FuzzerIndex: "cancel/one"}
	plan := webFuzzerEnginePlan{DB: srv.getProjectDatabase(), Timeout: time.Second, Steps: []webFuzzerEngineStep{
		{ID: "one", TabID: "tab", Request: request},
	}}
	res, err := plan.execute(run, sequenceResultClient{}, true)
	require.NoError(t, err)
	require.True(t, res.IsError)
	result := decodeWebFuzzerToolResult(t, res)
	require.Equal(t, "cancelled", result["operation"])
	require.Equal(t, false, result["ok"])
}
