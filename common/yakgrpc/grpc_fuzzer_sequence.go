//go:build !yakit_exclude

package yakgrpc

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	uuid "github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

type WrapperHTTPFuzzerStream struct {
	grpc.ServerStream

	fallback *httpFuzzerFallback
}

func NewHTTPFuzzerFallbackWrapper(fallback *httpFuzzerFallback) *WrapperHTTPFuzzerStream {
	return &WrapperHTTPFuzzerStream{fallback: fallback, ServerStream: fallback.originStream}
}

func (w *WrapperHTTPFuzzerStream) Send(r *ypb.FuzzerResponse) error {
	return w.fallback.Send(r)
}

type httpFuzzerFallback struct {
	originStream ypb.Yak_HTTPFuzzerSequenceServer

	sendMutex          *sync.Mutex
	runtimeID          string
	allowMultiResponse bool
	belong             *ypb.FuzzerRequest

	// resp
	firstResponse   *ypb.FuzzerResponse
	onFirstResponse func(response *ypb.FuzzerResponse)
	onEveryResponse func(response *ypb.FuzzerResponse)
}

func (h *httpFuzzerFallback) Send(r *ypb.FuzzerResponse) error {
	if r == nil {
		log.Error("send empty FuzzerResponse")
		return nil
	}

	if h.firstResponse == nil && h.onFirstResponse != nil {
		h.firstResponse = r
		h.onFirstResponse(h.firstResponse)
	}

	if h.onEveryResponse != nil {
		h.onEveryResponse(r)
	}

	if h.originStream != nil {
		h.sendMutex.Lock()
		defer h.sendMutex.Unlock()
		return h.originStream.Send(&ypb.FuzzerSequenceResponse{
			Request:  h.belong,
			Response: r,
		})
	}
	return utils.Errorf("httpFuzzerFallback is not set for sender")
}

func newHTTPFuzzerFallback(senderMutex *sync.Mutex, runtimeID string, req *ypb.FuzzerRequest, server ypb.Yak_HTTPFuzzerSequenceServer) *httpFuzzerFallback {
	belong := req
	if req.GetFuzzerIndex() != "" {
		belong = &ypb.FuzzerRequest{FuzzerIndex: req.GetFuzzerIndex(), FuzzerTabIndex: req.GetFuzzerTabIndex()}
	}

	return &httpFuzzerFallback{
		sendMutex:    senderMutex,
		originStream: server,
		belong:       belong,
		runtimeID:    runtimeID,
	}
}

func ConvertLowhttpResponseToFuzzerResponseBase(r *lowhttp.LowhttpResponse) *ypb.FuzzerResponse {
	var (
		method  string
		code    int64
		uid     = uuid.New().String()
		headers []*ypb.HTTPHeader
		host    string
		body    []byte
	)
	host = utils.ExtractHost(r.RemoteAddr)

	lowhttp.SplitHTTPPacket(r.RawRequest, func(m string, requestUri string, proto string) error {
		method = m
		return nil
	}, nil)
	rsp, err := lowhttp.ParseBytesToHTTPResponse(r.RawPacket)
	if rsp == nil {
		return &ypb.FuzzerResponse{
			Method:     method,
			UUID:       uid,
			Host:       host,
			Timestamp:  time.Now().Unix(),
			RequestRaw: r.RawRequest,
			Ok:         false,
			Reason:     fmt.Sprintf("parse bytes to response instance failed: %v", err),
			IsHTTPS:    r.Https,
			Url:        r.Url,
			Proxy:      r.Proxy,
			RemoteAddr: r.RemoteAddr,
		}
	}
	code = int64(rsp.StatusCode)
	_, body = lowhttp.SplitHTTPPacketFast(r.RawPacket)
	for h, c := range rsp.Header {
		for _, v := range c {
			headers = append(headers, &ypb.HTTPHeader{
				Header: h,
				Value:  v,
			})
		}
	}
	fuzzerResponse := &ypb.FuzzerResponse{
		Method:                method,
		StatusCode:            int32(code),
		Host:                  host,
		ContentType:           rsp.Header.Get("Content-Type"),
		Headers:               headers,
		ResponseRaw:           r.RawPacket,
		BodyLength:            int64(len(body)),
		UUID:                  uid,
		Timestamp:             time.Now().Unix(),
		RequestRaw:            r.RawRequest,
		GuessResponseEncoding: Chardet(r.RawPacket),
		Ok:                    r.PortIsOpen,
		IsHTTPS:               r.Https,
		Url:                   r.Url,
		Proxy:                 r.Proxy,
		RemoteAddr:            r.RemoteAddr,
	}
	if r.TraceInfo != nil {
		fuzzerResponse.DurationMs = r.TraceInfo.ServerTime.Milliseconds()
		fuzzerResponse.DNSDurationMs = r.TraceInfo.DNSTime.Milliseconds()
		fuzzerResponse.FirstByteDurationMs = r.TraceInfo.ServerTime.Milliseconds()
		fuzzerResponse.TotalDurationMs = r.TraceInfo.TotalTime.Milliseconds()
	}
	return fuzzerResponse
}

type fuzzerSequenceFlow struct {
	hijack func(request *ypb.FuzzerRequest) *ypb.FuzzerRequest
	origin *ypb.FuzzerRequest
}

func NewFuzzerSequenceFlow(request *ypb.FuzzerRequest) *fuzzerSequenceFlow {
	return &fuzzerSequenceFlow{origin: request}
}

func (f *fuzzerSequenceFlow) GetFuzzerRequest() *ypb.FuzzerRequest {
	if f.hijack == nil {
		return f.origin
	}
	f.hijack(f.origin)
	return f.origin
}

func (f *fuzzerSequenceFlow) FromFuzzerResponse(response *ypb.FuzzerResponse) *fuzzerSequenceFlow {
	f.hijack = func(request *ypb.FuzzerRequest) *ypb.FuzzerRequest {
		if request.InheritVariables {
			oldParams := lo.Map(response.GetExtractedResults(), func(item *ypb.KVPair, index int) *ypb.FuzzerParamItem {
				return &ypb.FuzzerParamItem{
					Key:          item.GetKey(),
					Value:        item.GetValue(),
					MarshalValue: item.GetMarshalValue(),
					Type:         "raw",
				}
			})
			request.Params = append(oldParams, request.Params...)
		}

		if request.InheritCookies {
			cookieFromReq := lowhttp.GetHTTPPacketCookies(response.GetRequestRaw())
			for _, f := range response.RedirectFlows {
				for k, v := range lowhttp.GetHTTPPacketCookies(f.GetRequest()) {
					cookieFromReq[k] = v
				}
			}
			for k, v := range lowhttp.GetHTTPPacketCookies(response.GetResponseRaw()) {
				cookieFromReq[k] = v
			}
			reqBytes := request.RequestRaw
			if reqBytes == nil || len(reqBytes) <= 0 {
				reqBytes = []byte(request.Request)
			}
			var cookies []*http.Cookie
			for k, v := range cookieFromReq {
				cookies = append(cookies, &http.Cookie{Name: k, Value: v})
			}
			if len(cookies) > 0 {
				reqBytes = lowhttp.ReplaceHTTPPacketHeader(reqBytes, "Cookie", lowhttp.CookiesToString(cookies))
			}
			request.Request = ""
			request.RequestRaw = reqBytes
		}

		return nil
	}
	return f
}

// One step can have several invocations. Keep the first error even if a
// sibling finishes successfully afterwards. Only report after all branches join.
type fuzzerSequenceStep struct {
	ran, emitted   bool
	err            error
	responseFailed bool
}

type fuzzerSequenceRun struct {
	server   *Server
	project  consts.ProjectDatabaseBinding
	stream   ypb.Yak_HTTPFuzzerSequenceServer
	requests []*ypb.FuzzerRequest
	limit    int
	wg       sync.WaitGroup
	sendMu   sync.Mutex
	mu       sync.Mutex
	steps    []fuzzerSequenceStep
}

func (r *fuzzerSequenceRun) execFlow(index int, f *fuzzerSequenceFlow) {
	req := f.GetFuzzerRequest()
	req.FuzzerSequenceIndex = uuid.NewString()
	fallback := newHTTPFuzzerFallback(&r.sendMu, uuid.NewString(), req, r.stream)
	step := &r.steps[index]
	var swg *utils.SizedWaitGroup
	if index+1 < len(r.requests) {
		swg = utils.NewSizedWaitGroup(r.limit)
	}
	fallback.onEveryResponse = func(response *ypb.FuzzerResponse) {
		r.mu.Lock()
		step.emitted = true
		step.responseFailed = step.responseFailed || !response.Ok
		r.mu.Unlock()
		if swg == nil {
			return
		}
		next := cloneFuzzerRequest(r.requests[index+1])
		previous := proto.Clone(response).(*ypb.FuzzerResponse)
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			swg.Add()
			defer swg.Done()
			r.execFlow(index+1, NewFuzzerSequenceFlow(next).FromFuzzerResponse(previous))
		}()
	}
	err := r.server.httpFuzzer(req, NewHTTPFuzzerFallbackWrapper(fallback), r.project)
	r.mu.Lock()
	step.ran = true
	if step.err == nil {
		step.err = err
	}
	r.mu.Unlock()
}

// A missing child is a normal skip only if its upstream completed without
// producing input (e.g. every response was filtered), or was itself skipped.
func (r *fuzzerSequenceRun) finish(report bool) error {
	var firstErr error
	var skip bool
	for i, step := range r.steps {
		status, reason := "completed", ""
		switch {
		case step.err != nil:
			status, reason = "failed", step.err.Error()
			if firstErr == nil {
				firstErr = fmt.Errorf("sequence step %d: %w", i+1, step.err)
			}
		case step.responseFailed:
			status, reason = "failed", "one or more responses failed"
		case !step.ran && skip:
			status, reason = "skipped", "no upstream output"
		case !step.ran:
			status, reason = "not_executed", "upstream execution did not reach this step"
			if firstErr == nil {
				firstErr = fmt.Errorf("sequence step %d was not executed", i+1)
			}
		}
		skip = status == "skipped" || (status == "completed" && !step.emitted)
		if report {
			req := r.requests[i]
			if err := r.stream.Send(&ypb.FuzzerSequenceResponse{
				Request:    &ypb.FuzzerRequest{FuzzerIndex: req.FuzzerIndex, FuzzerTabIndex: req.FuzzerTabIndex},
				StepStatus: status, StepReason: reason,
			}); err != nil {
				return err
			}
		}
	}
	return firstErr
}

func (s *Server) HTTPFuzzerSequence(seqreq *ypb.FuzzerRequests, stream ypb.Yak_HTTPFuzzerSequenceServer) error {
	reqs := seqreq.GetRequests()
	if len(reqs) == 0 {
		return utils.Error("empty fuzzer request")
	}
	for i, req := range reqs {
		if req == nil {
			return utils.Errorf("empty sequence step %d", i+1)
		}
	}
	project, err := s.fuzzerProject(stream.Context())
	if err != nil {
		return err
	}
	run := &fuzzerSequenceRun{
		server: s, project: project, stream: stream, requests: reqs,
		limit: int(seqreq.GetConcurrent()), steps: make([]fuzzerSequenceStep, len(reqs)),
	}
	if run.limit <= 0 {
		run.limit = 5
	}
	run.execFlow(0, NewFuzzerSequenceFlow(cloneFuzzerRequest(reqs[0])))
	run.wg.Wait()
	if err := stream.Context().Err(); err != nil {
		return err
	}
	return run.finish(seqreq.GetReportStepStatus())
}
