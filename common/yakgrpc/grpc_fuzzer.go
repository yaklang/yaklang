//go:build !yakit_exclude

package yakgrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/schema"

	"github.com/davecgh/go-spew/spew"
	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/consts"
	filter2 "github.com/yaklang/yaklang/common/filter"
	"github.com/yaklang/yaklang/common/go-funk"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/minimartian"
	"github.com/yaklang/yaklang/common/mutate"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httpctx"
	"github.com/yaklang/yaklang/common/utils/lowhttp/poc"
	"github.com/yaklang/yaklang/common/yak"
	"github.com/yaklang/yaklang/common/yak/cartesian"
	"github.com/yaklang/yaklang/common/yak/httptpl"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"

	"github.com/google/uuid"
	"github.com/saintfish/chardet"
	"google.golang.org/grpc/metadata"
)

var (
	_FuzzerTaskSwitchMap = new(sync.Map)
	fuzzerSessionPreFix  = "__FUZZER_SESSION__"
)

// Limit the displayed request without changing packets used by transport,
// retry lookup, or browser-transform traces. The full slice expression forces
// append to allocate instead of overwriting the original packet's body.
func fuzzerRequestPreview(packet []byte) []byte {
	const limit = 2 * 1024 * 1024
	if len(packet) <= limit {
		return packet
	}
	return append(packet[:limit:limit], "...(request > 2M) show chunked by yakit web fuzzer"...)
}

// The main FuzzerResponse already represents the final redirect record.
// Locate it by identity so an incomplete history cannot emit it twice.
func splitFuzzerRedirectFlows(flows []*lowhttp.RedirectFlow, final *lowhttp.LowhttpResponse) ([]*lowhttp.LowhttpResponse, []byte) {
	if len(flows) < 2 || final == nil {
		return nil, nil
	}
	finalIndex := -1
	for i := len(flows) - 1; i >= 0; i-- {
		if flows[i] != nil && flows[i].RespRecord == final {
			finalIndex = i
			break
		}
	}
	if finalIndex < 1 {
		return nil, nil
	}
	var intermediates []*lowhttp.LowhttpResponse
	for _, flow := range flows[:finalIndex] {
		if flow != nil && flow.RespRecord != nil {
			intermediates = append(intermediates, flow.RespRecord)
		}
	}
	return intermediates, flows[finalIndex].Request
}

func ensureLowhttpHiddenIndex(r *lowhttp.LowhttpResponse) string {
	if r == nil {
		return uuid.NewString()
	}
	if strings.TrimSpace(r.HiddenIndex) == "" {
		r.HiddenIndex = uuid.NewString()
	}
	return r.HiddenIndex
}

func Chardet(raw []byte) string {
	res, err := chardet.NewTextDetector().DetectBest(raw)
	if err != nil {
		return "utf-8"
	}
	return res.Charset
}

func extractFuzzerRequestHost(req *ypb.FuzzerRequest) string {
	if req == nil {
		return ""
	}
	extractHost := func(value string) string {
		value = strings.TrimSpace(value)
		if value == "" {
			return ""
		}
		if host, _, err := utils.ParseStringToHostPort(value); err == nil && host != "" {
			return strings.ToLower(host)
		}
		return strings.ToLower(value)
	}

	if addr := extractHost(req.GetActualAddr()); addr != "" {
		return addr
	}

	raw := req.GetRequestRaw()
	if len(raw) == 0 && req.GetRequest() != "" {
		raw = []byte(req.GetRequest())
	}
	if len(raw) == 0 {
		return ""
	}

	if u, err := lowhttp.ExtractURLFromHTTPRequestRaw(raw, req.GetIsHTTPS()); err == nil && u != nil {
		if host := strings.TrimSpace(u.Hostname()); host != "" {
			return strings.ToLower(host)
		}
		if host := extractHost(u.Host); host != "" {
			return host
		}
	}

	if httpReq, err := lowhttp.ParseBytesToHttpRequest(raw); err == nil && httpReq != nil {
		if host := extractHost(httpReq.Host); host != "" {
			return host
		}
	}

	return ""
}

func rulePatternsMatchHost(rule *ypb.ProxyRoute, host string) bool {
	if rule == nil {
		return false
	}
	patterns := rule.GetPatterns()
	if len(patterns) == 0 || host == "" {
		// 没有 pattern 或无法识别 host 时默认认为匹配，保持向后兼容
		return true
	}
	matcher := minimartian.NewProxyHostMatcher(patterns)
	return matcher.Match(host)
}

func buildFuzzerProxyList(req *ypb.FuzzerRequest) ([]string, error) {
	proxies := utils.StringArrayFilterEmpty(utils.PrettifyListFromStringSplited(req.GetProxy(), ","))
	ruleID := strings.TrimSpace(req.GetProxyRuleId())
	cfg, err := yakit.GetGlobalProxyRulesConfig()
	if err != nil {
		if ruleID == "" {
			return proxies, nil
		}
		return nil, err
	}
	if cfg == nil {
		if ruleID == "" {
			return proxies, nil
		}
		return nil, utils.Errorf("proxy rule config not initialized")
	}

	endpointURLByID := make(map[string]string, len(cfg.GetEndpoints()))
	for _, endpoint := range cfg.GetEndpoints() {
		if endpoint == nil {
			continue
		}
		url := yakit.BuildProxyEndpointURL(endpoint)
		if strings.TrimSpace(url) == "" {
			continue
		}
		endpointURLByID[endpoint.GetId()] = url
	}

	// 兼容一下前端把 proxy 当作 id 的错误传参行为
	if ruleID == "" && len(proxies) > 0 {
		if len(proxies) == 1 {
			candidate := strings.TrimSpace(proxies[0])
			for _, route := range cfg.GetRoutes() {
				if route == nil {
					continue
				}
				if strings.EqualFold(route.GetId(), candidate) {
					ruleID = candidate
					proxies = nil
					break
				}
			}
		}
		if ruleID == "" {
			expanded := make([]string, 0, len(proxies))
			for _, p := range proxies {
				if url := strings.TrimSpace(endpointURLByID[strings.TrimSpace(p)]); url != "" {
					expanded = append(expanded, url)
					continue
				}
				expanded = append(expanded, p)
			}
			proxies = utils.StringArrayFilterEmpty(lo.Uniq(expanded))
			return proxies, nil
		}
	}

	if ruleID == "" {
		return proxies, nil
	}

	var rule *ypb.ProxyRoute
	for _, route := range cfg.GetRoutes() {
		if route == nil {
			continue
		}
		if strings.EqualFold(route.GetId(), ruleID) {
			if route.GetDisabled() {
				return nil, utils.Errorf("proxy rule disabled: %s", ruleID)
			}
			rule = route
			break
		}
	}
	if rule == nil {
		return nil, utils.Errorf("proxy rule not found: %s", ruleID)
	}

	host := extractFuzzerRequestHost(req)
	if !rulePatternsMatchHost(rule, host) {
		return proxies, nil
	}

	ruleProxies := make([]string, 0, len(rule.GetEndpointIds()))
	for _, endpointID := range rule.GetEndpointIds() {
		if url := strings.TrimSpace(endpointURLByID[endpointID]); url != "" {
			ruleProxies = append(ruleProxies, url)
		}
	}
	if len(ruleProxies) == 0 {
		return nil, utils.Errorf("proxy rule has no available endpoint: %s", ruleID)
	}

	proxies = append(proxies, ruleProxies...)
	proxies = utils.StringArrayFilterEmpty(lo.Uniq(proxies))
	return proxies, nil
}

func extractURLFromFuzzerRequest(req *ypb.FuzzerRequest) (*url.URL, error) {
	requestText := req.GetRequest()
	res, err := mutate.FuzzTagExec(requestText, mutate.Fuzz_WithEnableDangerousTag(), mutate.Fuzz_WithResultLimit(1))
	raw := []byte(requestText)
	if err == nil && len(res) > 0 {
		raw = []byte(res[0])
	}
	return lowhttp.ExtractURLFromHTTPRequestRaw(raw, req.GetIsHTTPS())
}

func urlStringWithoutQuery(u *url.URL) string {
	if u == nil {
		return ""
	}
	cp := *u
	cp.RawQuery = ""
	cp.Fragment = ""
	return cp.String()
}

func (s *Server) ExtractUrl(ctx context.Context, req *ypb.FuzzerRequest) (*ypb.ExtractedUrl, error) {
	u, err := extractURLFromFuzzerRequest(req)
	if err != nil {
		return nil, err
	}
	return &ypb.ExtractedUrl{
		Url:             u.String(),
		UrlWithoutQuery: urlStringWithoutQuery(u),
	}, nil
}

func (s *Server) StringFuzzer(rootCtx context.Context, req *ypb.StringFuzzerRequest) (*ypb.StringFuzzerResponse, error) {
	max := req.GetLimit()
	timeoutSeconds := req.GetTimeoutSeconds()
	ctx := rootCtx
	cancel := func() {}
	if timeoutSeconds > 0 {
		ctx, cancel = context.WithTimeout(rootCtx, time.Duration(timeoutSeconds)*time.Second)
	}
	defer cancel()

	var res [][]byte
	var counter int64
	enabled, _, globalCode := yakit.GetGlobalHotPatchVersionAndCode()
	if !enabled {
		globalCode = ""
	}
	opts := yak.Fuzz_WithAllHotPatchChained(ctx, yak.HotPatchChain{
		GlobalCode: globalCode,
		ModuleCode: req.GetHotPatchCode(),
	})
	opts = append(opts, mutate.Fuzz_WithResultHandler(func(origin string, payloads []string) bool {
		select {
		case <-ctx.Done():
			return false
		default:
			if max > 0 && counter >= max {
				return false
			}
		}
		counter++
		res = append(res, []byte(origin))
		return true
	}), mutate.Fuzz_WithEnableDangerousTag())
	mutate.FuzzTagExec(
		req.GetTemplate(),
		opts...,
	)
	return &ypb.StringFuzzerResponse{Results: res}, nil
}

func buildHTTPFuzzerHotPatchChain(req *ypb.FuzzerRequest) yak.HotPatchChain {
	enabled, _, globalCode := yakit.GetGlobalHotPatchVersionAndCode()
	if !enabled {
		globalCode = ""
	}

	moduleCode := req.GetHotPatchCode()
	if req.GetDisableHotPatch() {
		moduleCode = ""
	}

	return yak.HotPatchChain{
		GlobalCode: globalCode,
		ModuleCode: moduleCode,
	}
}

func (s *Server) RedirectRequest(ctx context.Context, req *ypb.RedirectRequestParams) (*ypb.FuzzerResponse, error) {
	result := lowhttp.GetRedirectFromHTTPResponse([]byte(req.GetResponse()), false)
	if result == "" {
		return nil, utils.Error("cannot find redirect url")
	}

	originIsHttps := req.GetIsHttps()
	isHttps := originIsHttps
	if strings.HasPrefix(result, "https://") {
		isHttps = true
	}
	if strings.HasPrefix(result, "http://") {
		isHttps = false
	}
	newUrl := lowhttp.MergeUrlFromHTTPRequest([]byte(req.GetRequest()), result, originIsHttps)
	resultRequest, err := lowhttp.BuildRedirectRequestFromResponse(
		newUrl,
		[]byte(req.GetRequest()),
		[]byte(req.GetResponse()),
		originIsHttps,
	)
	if err != nil {
		return nil, utils.Wrapf(err, "cannot build redirect request. redirect url: %s", newUrl)
	}
	start := time.Now()
	host, port, _ := utils.ParseStringToHostPort(newUrl)
	rspIns, err := lowhttp.HTTPWithoutRedirect(
		lowhttp.WithHttps(isHttps),
		lowhttp.WithHost(host),
		lowhttp.WithPort(port),
		lowhttp.WithRequest(resultRequest),
		lowhttp.WithTimeoutFloat(req.GetPerRequestTimeoutSeconds()),
		lowhttp.WithGmTLS(req.GetIsGmTLS()),
		lowhttp.WithProxy(utils.PrettifyListFromStringSplited(req.GetProxy(), ",")...))
	if err != nil {
		return nil, err
	}
	rspRaw := rspIns.RawPacket
	// 提取响应
	extractHTTPResponseResult, err := s.ExtractHTTPResponse(ctx, &ypb.ExtractHTTPResponseParams{
		HTTPResponse: string(rspRaw),
		HTTPRequest:  string(rspIns.RawRequest),
		IsHTTPS:      isHttps,
		Extractors:   req.GetExtractors(),
	})
	var extractResults []*ypb.KVPair
	if err == nil && extractHTTPResponseResult != nil && extractHTTPResponseResult.GetValues() != nil {
		for _, value := range extractHTTPResponseResult.GetValues() {
			extractResults = append(extractResults, &ypb.KVPair{
				Key:   value.GetKey(),
				Value: utils.EscapeInvalidUTF8Byte([]byte(value.GetValue())),
			})
		}
	}
	// 匹配响应
	var matchResult FuzzerMatcherResult
	if len(req.GetMatchers()) != 0 {
		httpTplMatcher := make([]*YakFuzzerMatcher, 0)
		for _, matcher := range req.GetMatchers() {
			httpTplMatcher = append(httpTplMatcher, NewHttpFlowMatcherFromGRPCModel(matcher))
		}
		mergedParams := make(map[string]interface{})
		renderedParams, err := s.RenderVariables(ctx, &ypb.RenderVariablesRequest{
			Params: funk.Map(req.GetParams(), func(i *ypb.FuzzerParamItem) *ypb.KVPair {
				return &ypb.KVPair{Key: i.GetKey(), Value: i.GetValue()}
			}).([]*ypb.KVPair),
			IsHTTPS: req.GetIsHttps(),
			IsGmTLS: req.GetIsGmTLS(),
		})
		if err != nil {
			return nil, utils.Errorf("render variables failed: %v", err)
		}
		for _, kv := range renderedParams.GetResults() {
			mergedParams[kv.GetKey()] = kv.GetValue()
		}

		matcherParams := utils.CopyMapInterface(mergedParams)
		matchResult = ProcessYakMatch(httpTplMatcher, &httptpl.RespForMatch{
			RawPacket:     rspRaw,
			RequestPacket: rspIns.RawRequest,
		}, matcherParams)
		if matchResult.Matched {
			err := yakit.AppendHTTPFlowTagsByHiddenIndexEx(rspIns.HiddenIndex, matchResult.HitColor...)
			if err != nil {
				log.Errorf("append http flow tags failed: %s", err)
			}
		}
	}

	method := lowhttp.GetHTTPRequestMethod(resultRequest)
	rsp := &ypb.FuzzerResponse{
		Method:                method,
		ResponseRaw:           rspRaw,
		GuessResponseEncoding: Chardet(rspRaw),
		RequestRaw:            fuzzerRequestPreview(resultRequest),
		ExtractedResults:      extractResults,
	}
	rsp.UUID = uuid.New().String()
	rsp.Timestamp = start.Unix()
	rsp.DurationMs = time.Now().Sub(start).Milliseconds()

	requestIns, err := lowhttp.ParseBytesToHttpRequest(resultRequest)
	if err != nil {
		return nil, err
	}
	rsp.Host = requestIns.Header.Get("Host")
	if rsp.Host == "" {
		rsp.Host = requestIns.Host
	}

	responseIns, err := lowhttp.ParseBytesToHTTPResponse(rspRaw)
	if responseIns != nil {
		rsp.Ok = true
		rsp.StatusCode = int32(responseIns.StatusCode)
		rsp.ContentType = responseIns.Header.Get("Content-Type")
		var bodyLen int64 = 0
		if responseIns.Body != nil {
			raw, _ := ioutil.ReadAll(responseIns.Body)
			bodyLen = int64(len(raw))
		}
		rsp.BodyLength = bodyLen

		// 解析 Headers
		for k, vs := range responseIns.Header {
			for _, v := range vs {
				rsp.Headers = append(rsp.Headers, &ypb.HTTPHeader{
					Header: k,
					Value:  v,
				})
			}
		}
	}
	ApplyFuzzerMatcherResultToResponse(rsp, matchResult)
	return rsp, nil
}

func (s *Server) PreloadHTTPFuzzerParams(ctx context.Context, req *ypb.PreloadHTTPFuzzerParamsRequest) (*ypb.PreloadHTTPFuzzerParamsResponse, error) {
	vars := httptpl.NewVars()
	for _, k := range req.GetParams() {
		if k.GetType() == "raw" {
			vars.Set(k.GetKey(), k.GetValue())
			continue
		}
		vars.AutoSet(k.GetKey(), k.GetValue())
	}
	var results []*ypb.FuzzerParamItem
	for k, v := range vars.ToMap() {
		results = append(results, &ypb.FuzzerParamItem{
			Key:   k,
			Value: utils.InterfaceToString(v),
			Type:  "raw",
		})
	}
	return &ypb.PreloadHTTPFuzzerParamsResponse{Values: results}, nil
}

type fuzzerServerPush struct {
	FuzzerTabIndex      string `json:"fuzzer_tab_index"`
	FuzzerIndex         string `json:"fuzzer_index"`
	FuzzerSequenceIndex string `json:"fuzzer_sequence_index"`
	DiscardCount        int    `json:"discard_count"`
}

type httpFuzzerMode int

const (
	httpFuzzerModeNew httpFuzzerMode = iota
	httpFuzzerModeRetry
	httpFuzzerModePauseControl
	httpFuzzerModeHistoryView
	httpFuzzerModeReMatch
)

func detectHTTPFuzzerMode(req *ypb.FuzzerRequest) httpFuzzerMode {
	if req.GetPauseTaskID() > 0 && req.GetSetPauseStatus() {
		return httpFuzzerModePauseControl
	}
	if req.GetReMatch() {
		return httpFuzzerModeReMatch
	}
	if req.GetHistoryWebFuzzerId() > 0 {
		return httpFuzzerModeHistoryView
	}
	if req.GetRetryTaskID() > 0 {
		return httpFuzzerModeRetry
	}
	return httpFuzzerModeNew
}

type httpFuzzerRun struct {
	project consts.ProjectDatabaseBinding
	server  *Server
	req     *ypb.FuzzerRequest
	stream  ypb.Yak_HTTPFuzzerServer

	mode             httpFuzzerMode
	runtimeID        string
	engineDropPacket bool
	discardCount     *atomic.Int64

	sw            *utils.Switch
	rawRequest    []byte
	hotPatchChain yak.HotPatchChain
	extraOpt      []mutate.FuzzConfigOpt

	httpTplMatcher       []*YakFuzzerMatcher
	httpTplExtractor     []*httptpl.YakExtractor
	haveHTTPTplMatcher   bool
	haveHTTPTplExtractor bool

	feedbackResponse           func(rsp *ypb.FuzzerResponse, skipPoC bool, skipSend bool) error
	doFuzzerServerPushThrottle func()
	feedbackWg                 *sync.WaitGroup
	feedbackLock               *sync.Mutex
	pocSwg                     *utils.SizedWaitGroup
}

func (s *Server) newHTTPFuzzerRun(req *ypb.FuzzerRequest, stream ypb.Yak_HTTPFuzzerServer, project consts.ProjectDatabaseBinding) *httpFuzzerRun {
	var runtimeID string
	if wrapperStream, ok := stream.(*WrapperHTTPFuzzerStream); ok {
		// runtimeID from webfuzzer sequence
		runtimeID = wrapperStream.fallback.runtimeID
	} else {
		runtimeID = uuid.NewString()
	}

	return &httpFuzzerRun{
		project:          project,
		server:           s,
		req:              req,
		stream:           stream,
		mode:             detectHTTPFuzzerMode(req),
		runtimeID:        runtimeID,
		engineDropPacket: req.GetEngineDropPacket(),
		discardCount:     new(atomic.Int64),
	}
}

func (r *httpFuzzerRun) isRetry() bool {
	return r.req.GetRetryTaskID() > 0
}

func (r *httpFuzzerRun) initPauseSwitch() (handled bool, err error) {
	pauseTaskID := r.req.GetPauseTaskID()
	isPause := pauseTaskID > 0
	if !isPause {
		r.sw = utils.NewSwitch(true)
		go func() {
			select {
			case <-r.stream.Context().Done():
				r.sw.SwitchTo(true)
			}
		}()
		return false, nil
	}
	if r.req.GetSetPauseStatus() {
		i, ok := _FuzzerTaskSwitchMap.Load(uint(pauseTaskID))
		if ok {
			r.sw = i.(*utils.Switch)
			r.sw.SwitchTo(!r.req.GetIsPause())
			return true, nil
		}
		return true, utils.Errorf("pause task[%d] not found", pauseTaskID)
	}
	return false, nil
}

func (r *httpFuzzerRun) initRawRequest() {
	if r.isRetry() {
		return
	}
	if len(r.req.GetRequestRaw()) > 0 {
		r.rawRequest = r.req.GetRequestRaw()
		return
	}
	r.rawRequest = []byte(r.req.GetRequest())
}

func (r *httpFuzzerRun) initHotPatch() {
	r.hotPatchChain = buildHTTPFuzzerHotPatchChain(r.req)
	if strings.TrimSpace(r.hotPatchChain.GlobalCode) == "" && strings.TrimSpace(r.hotPatchChain.ModuleCode) == "" {
		return
	}
	r.extraOpt = append(r.extraOpt, yak.Fuzz_WithAllHotPatchChained(r.stream.Context(), r.hotPatchChain)...)
	r.extraOpt = append(r.extraOpt, mutate.Fuzz_WithExtraFuzzTagHandler("request", func(s string) []string {
		return []string{utils.UnsafeBytesToString(r.rawRequest)}
	}))
}

func (r *httpFuzzerRun) initMatchersAndExtractors() {
	r.httpTplMatcher = make([]*YakFuzzerMatcher, len(r.req.GetMatchers()))
	r.httpTplExtractor = make([]*httptpl.YakExtractor, len(r.req.GetExtractors()))
	r.haveHTTPTplMatcher = len(r.httpTplMatcher) > 0
	r.haveHTTPTplExtractor = len(r.httpTplExtractor) > 0

	if r.haveHTTPTplExtractor {
		for i, e := range r.req.GetExtractors() {
			r.httpTplExtractor[i] = httptpl.NewExtractorFromGRPCModel(e)
		}
	}
	if r.haveHTTPTplMatcher {
		for i, m := range r.req.GetMatchers() {
			r.httpTplMatcher[i] = NewHttpFlowMatcherFromGRPCModel(m)
		}
	}
}

func (r *httpFuzzerRun) pushFuzzerServerStatus() {
	yakit.BroadcastData(yakit.ServerPushType_Fuzzer, &fuzzerServerPush{
		FuzzerTabIndex:      r.req.GetFuzzerTabIndex(),
		FuzzerIndex:         r.req.GetFuzzerIndex(),
		FuzzerSequenceIndex: r.req.GetFuzzerSequenceIndex(),
		DiscardCount:        int(r.discardCount.Load()),
	})
}

func (r *httpFuzzerRun) initServerPushThrottle() {
	throttle := utils.NewThrottle(1)
	r.doFuzzerServerPushThrottle = func() {
		throttle(r.pushFuzzerServerStatus)
	}
}

func (r *httpFuzzerRun) handle() error {
	switch r.mode {
	case httpFuzzerModePauseControl:
		return r.handlePauseControl()
	case httpFuzzerModeHistoryView:
		return r.handleHistoryViewMode()
	case httpFuzzerModeReMatch:
		return r.handleReMatchMode()
	case httpFuzzerModeRetry, httpFuzzerModeNew:
		return r.handleExecutionMode()
	default:
		return utils.Errorf("unknown http fuzzer mode: %d", r.mode)
	}
}

func (r *httpFuzzerRun) handlePauseControl() error {
	pauseTaskID := r.req.GetPauseTaskID()
	i, ok := _FuzzerTaskSwitchMap.Load(uint(pauseTaskID))
	if !ok {
		return utils.Errorf("pause task[%d] not found", pauseTaskID)
	}
	sw := i.(*utils.Switch)
	sw.SwitchTo(!r.req.GetIsPause())
	return nil
}

func (r *httpFuzzerRun) handleHistoryViewMode() error {
	if handled, err := r.initPauseSwitch(); handled || err != nil {
		return err
	}
	r.initFeedback(nil)
	defer r.waitFeedback()
	return r.handleHistory()
}

func (r *httpFuzzerRun) handleReMatchMode() error {
	r.initHotPatch()
	r.initMatchersAndExtractors()
	r.initFeedback(nil)
	defer r.waitFeedback()
	return r.handleHistory()
}

func (r *httpFuzzerRun) initFeedback(pocs []*schema.YakScript) {
	r.pocSwg = utils.NewSizedWaitGroup(int(r.req.GetConcurrent()))
	r.feedbackWg = new(sync.WaitGroup)
	r.feedbackLock = new(sync.Mutex)
	r.feedbackResponse = func(rsp *ypb.FuzzerResponse, skipPoC bool, skipSend bool) error {
		r.feedbackLock.Lock()
		defer r.feedbackLock.Unlock()
		startTime := time.Now()
		defer func() {
			duration := time.Now().Sub(startTime)
			if duration > time.Second {
				log.Infof("http fuzzer response feedback cost too much for %v", duration)
			}
		}()

		if !r.req.GetReMatch() && r.sw != nil {
			r.sw.WaitUntilOpen()
		}

		if !skipSend {
			err := r.stream.Send(rsp)
			if err != nil {
				return err
			}
		}

		if skipPoC {
			return nil
		}

		r.feedbackWg.Add(1)
		go func() {
			defer r.feedbackWg.Done()
			for _, p := range pocs {
				poc := p
				err := r.pocSwg.AddWithContext(r.stream.Context())
				if err != nil {
					break
				}
				go func() {
					defer r.pocSwg.Done()
					defer func() {
						if err := recover(); err != nil {
							spew.Dump(err)
							utils.PrintCurrentGoroutineRuntimeStack()
						}
					}()
					httptpl.ScanPacket(
						rsp.RequestRaw, lowhttp.WithHttps(rsp.IsHTTPS),
						httptpl.WithTemplateRaw(poc.Content),
						lowhttp.WithSaveHTTPFlowHandler(func(i *lowhttp.LowhttpResponse) {
							err := r.stream.Send(ConvertLowhttpResponseToFuzzerResponseBase(i))
							if err != nil {
								log.Errorf("yaml poc send failed")
							}
						}),
						httptpl.WithOnRisk(rsp.Url, func(i *schema.Risk) {
							log.Infof("found risk: %s", i.Title)
						}),
					)
				}()

			}
		}()
		return nil
	}
}

func (r *httpFuzzerRun) waitFeedback() {
	if r.feedbackWg != nil {
		r.feedbackWg.Wait()
	}
	if r.pocSwg != nil {
		r.pocSwg.Wait()
	}
}

func (r *httpFuzzerRun) loadYamlPoCs() []*schema.YakScript {
	var pocs []*schema.YakScript
	for _, i := range r.req.GetYamlPoCNames() {
		poc, err := yakit.GetYakScriptByName(consts.GetGormProfileDatabase(), i)
		if err != nil {
			log.Errorf("get yaml poc[%v] failed: %s", i, err)
			continue
		}
		if poc.Type != "nuclei" {
			log.Errorf("poc[%s] is not yaml poc: %s", i, poc.Type)
			continue
		}
		pocs = append(pocs, poc)
	}
	return pocs
}

func (r *httpFuzzerRun) resolveBatchTarget() (string, error) {
	if !r.req.GetBatchTargetFile() {
		return string(r.req.GetBatchTarget()), nil
	}
	if ret := utils.GetFirstExistedFile(string(r.req.BatchTarget)); ret != "" {
		fp, err := os.Open(ret)
		if err != nil {
			return "", utils.Errorf("open batch target file failed: %s", err)
		}
		raw, _ := io.ReadAll(fp)
		fp.Close()
		return strings.TrimSpace(string(raw)), nil
	}
	return "", utils.Errorf("batch target file not found: %s", r.req.GetBatchTarget())
}

func (r *httpFuzzerRun) handleHistory() error {
	historyID := r.req.GetHistoryWebFuzzerId()
	if historyID <= 0 {
		if r.mode == httpFuzzerModeReMatch {
			return utils.Error("rematch requires HistoryWebFuzzerId")
		}
		return utils.Error("history view requires HistoryWebFuzzerId")
	}
	oldIDs, err := yakit.GetWebFuzzerTasksIDByRetryRootID(r.project.Database, uint(historyID))
	latestID := lo.Max(oldIDs)
	if r.mode == httpFuzzerModeHistoryView {
		oldIDs = lo.Filter(oldIDs, func(item uint, _ int) bool {
			return item != latestID
		})
	}

	if err != nil {
		log.Errorf("get old web fuzzer success response failed: %s", err)
		return nil
	}
	if r.mode == httpFuzzerModeReMatch {
		return r.handleReMatch(oldIDs, historyID)
	}
	return r.handleHistoryView(oldIDs, latestID)
}

func (r *httpFuzzerRun) handleReMatch(oldIDs []uint, historyID int32) (runErr error) {
	task, err := yakit.SaveWebFuzzerTask(r.project.Database, r.req, 0, false, "rematch")
	if err != nil {
		return utils.Errorf("save to web fuzzer to database failed: %s", err)
	}
	defer func() {
		if db := r.project.Database.Save(task); db.Error != nil {
			runErr = errors.Join(runErr, fmt.Errorf("update web fuzzer task: %w", db.Error))
		}
	}()
	task.RetryRootID = task.ID
	if len(oldIDs) == 0 { // 尝试修复
		oldIDs = []uint{uint(historyID)}
	}
	// 重试树中最新(task id 最大)的任务保存的是当前最新的执行结果,
	// 老任务里失败的包会被重试任务里的新包覆盖。这里以最新任务为基准:
	// 只重新匹配"老任务里成功的包" + "最新任务里的全部包",
	// 避免同一请求的新旧响应被重复计入导致 rematch 结果数量抖动。
	latestTaskID := lo.Max(oldIDs)
	_, _, getMirrorHTTPFlowParams, _, _, _ := yak.MutateHookCallerChained(r.stream.Context(), r.hotPatchChain, nil)
	for resp := range yakit.YieldWebFuzzerResponseByTaskIDs(r.project.Database, r.stream.Context(), oldIDs) {
		var extractorResults []*ypb.KVPair
		respModel, err := resp.ToGRPCModel()
		if err != nil || respModel == nil {
			log.Errorf("convert web fuzzer response to grpc model failed: %s", err)
			continue
		}
		if respModel.TaskId != int64(latestTaskID) && !respModel.Ok { // 不处理重试树中老任务的失败包(已被新的重试包覆盖),避免重复计入
			continue
		}
		ResetFuzzerResponseMatcherStateForRematch(respModel, resp)

		if r.haveHTTPTplExtractor { // 提取器提取参数
			params := make(map[string]any)
			for _, extractor := range r.httpTplExtractor {
				vars, err := extractor.ExecuteWithRequest(respModel.ResponseRaw, respModel.RequestRaw, respModel.IsHTTPS, params)
				if err != nil {
					log.Errorf("extractor execute failed: %s", err)
					continue
				}
				for k, v := range vars {
					params[k] = v
					extractorResults = append(extractorResults, &ypb.KVPair{Key: k, Value: httptpl.ExtractResultToString(v), MarshalValue: marshalValue(v)}) // 提取器 参数
				}
			}
		}
		var matchResult FuzzerMatcherResult
		for mergedParams := range r.server.PreRenderVariables(r.stream.Context(), r.req.GetParams(), r.req.GetIsHTTPS(), r.req.GetIsGmTLS(), false) {
			existedParams := make(map[string]string) // 传入的参数
			if mergedParams != nil {
				for k, v := range utils.InterfaceToMap(mergedParams) {
					existedParams[k] = strings.Join(v, ",")
				}
			}

			if getMirrorHTTPFlowParams != nil {
				for k, v := range getMirrorHTTPFlowParams(respModel.RequestRaw, respModel.ResponseRaw, existedParams) { // 热加载的参数
					extractorResults = append(extractorResults, &ypb.KVPair{Key: utils.EscapeInvalidUTF8Byte([]byte(k)), Value: utils.EscapeInvalidUTF8Byte([]byte(v)), MarshalValue: marshalValue(v)})
				}
			}

			matcherParams := utils.CopyMapInterface(mergedParams)
			for _, kv := range extractorResults { // 合并
				matcherParams[kv.GetKey()] = kv.GetValue()
			}
			matchResult = ProcessYakMatch(r.httpTplMatcher,
				&httptpl.RespForMatch{
					RawPacket:     respModel.ResponseRaw,
					Duration:      float64(respModel.DurationMs),
					RequestPacket: respModel.RequestRaw,
				},
				matcherParams)
			if matchResult.Matched {
				break
			}
		}
		ApplyFuzzerMatcherResultToResponse(respModel, matchResult)
		respModel.TaskId = int64(task.ID)
		respModel.ExtractedResults = extractorResults
		yakit.SaveWebFuzzerResponseTo(r.project.Database, int(task.ID), resp.HiddenIndex, respModel)
		if matchResult.Discard && r.engineDropPacket {
			r.discardCount.Add(1)
			r.doFuzzerServerPushThrottle()
			continue
		}
		r.feedbackResponse(respModel, true, false)
	}
	return nil
}

func (r *httpFuzzerRun) handleHistoryView(oldIDs []uint, latestID uint) error {
	// 只展示之前成功的包
	if len(oldIDs) > 0 {
		for resp := range yakit.YieldWebFuzzerResponseByTaskIDs(r.project.Database, r.stream.Context(), oldIDs, true) {
			respModel, err := resp.ToGRPCModel()
			if err != nil {
				log.Errorf("convert web fuzzer response to grpc model failed: %s", err)
				continue
			}
			r.feedbackResponse(respModel, true, false)
		}
	}

	// 展示最新任务的所有包
	for resp := range yakit.YieldWebFuzzerResponses(r.project.Database, r.stream.Context(), int(latestID)) {
		respModel, err := resp.ToGRPCModel()
		if err != nil {
			log.Errorf("convert web fuzzer response to grpc model failed: %s", err)
			continue
		}
		r.feedbackResponse(respModel, true, false)
	}
	return nil
}

// Resolve the project once at RPC entry. An in-flight run keeps the original
// writer even if a different project becomes active before the last response.
func (s *Server) fuzzerProject(ctx context.Context) (consts.ProjectDatabaseBinding, error) {
	project := consts.CaptureProjectDatabaseBinding()
	if s != nil && s.projectDatabase != nil && s.projectDatabase != project.Database {
		project = consts.ProjectDatabaseBinding{Database: s.projectDatabase, ReadDatabase: s.projectReadDatabase, Generation: project.Generation}
	}
	if project.Database == nil {
		return project, utils.Error("project database unavailable")
	}
	if ids := metadata.ValueFromIncomingContext(ctx, yakit.WebFuzzerProjectHeader); len(ids) > 0 {
		if len(ids) != 1 || ids[0] != yakit.WebFuzzerBindingID(project) {
			return project, utils.Error("project changed before execution")
		}
	}
	return project, nil
}

func (s *Server) HTTPFuzzer(req *ypb.FuzzerRequest, stream ypb.Yak_HTTPFuzzerServer) error {
	project, err := s.fuzzerProject(stream.Context())
	if err != nil {
		return err
	}
	return s.httpFuzzer(req, stream, project)
}

func (s *Server) httpFuzzer(req *ypb.FuzzerRequest, stream ypb.Yak_HTTPFuzzerServer, project consts.ProjectDatabaseBinding) (finalError error) {
	defer func() {
		if err := recover(); err != nil {
			finalError = utils.Errorf("panic from httpfuzzer: %v", err)
			utils.PrintCurrentGoroutineRuntimeStack()
		}
	}()
	run := s.newHTTPFuzzerRun(req, stream, project)
	run.initServerPushThrottle()
	defer run.pushFuzzerServerStatus()
	return run.handle()
}

func (r *httpFuzzerRun) handleExecutionMode() (runErr error) {
	s := r.server
	req := r.req
	stream := r.stream
	runtimeID := r.runtimeID
	engineDropPacket := r.engineDropPacket
	discardCount := r.discardCount
	doFuzzerServerPushThrottle := r.doFuzzerServerPushThrottle
	isRetry := r.isRetry()
	if handled, err := r.initPauseSwitch(); handled || err != nil {
		return err
	}
	sw := r.sw
	isPause := req.GetPauseTaskID() > 0

	r.initRawRequest()
	r.initHotPatch()
	extraOpt := r.extraOpt
	hotPatchChain := r.hotPatchChain
	pocs := r.loadYamlPoCs()
	batchTarget, err := r.resolveBatchTarget()
	if err != nil {
		return err
	}
	r.initFeedback(pocs)
	defer r.waitFeedback()

	r.initMatchersAndExtractors()
	httpTplMatcher := r.httpTplMatcher
	httpTplExtractor := r.httpTplExtractor
	haveHTTPTplMatcher := r.haveHTTPTplMatcher
	haveHTTPTplExtractor := r.haveHTTPTplExtractor
	feedbackResponse := r.feedbackResponse

	if !isRetry && len(r.rawRequest) <= 0 {
		return utils.Errorf("empty request is not allowed")
	}
	log.Infof("build fuzzer proxy list: %s", req.GetProxyRuleId())
	log.Infof("build fuzzer proxy list: %s", req.GetProxy())
	proxies, err := buildFuzzerProxyList(req)
	if err != nil {
		return err
	}
	concurrent := req.GetConcurrent()
	if concurrent <= 0 {
		concurrent = 20
	}
	timeoutSeconds := req.GetPerRequestTimeoutSeconds()
	if timeoutSeconds <= 0 {
		timeoutSeconds = 10
	}
	var transformCaller browserTransformCaller
	if s.browserBridge != nil {
		transformCaller = serverBrowserExtensionBridge{server: s}
	}
	browserTransform, err := prepareBrowserTransform(
		stream.Context(),
		transformCaller,
		req.GetBrowserExtensionDeviceId(),
		req.GetBrowserTransformProfileId(),
		time.Duration(timeoutSeconds*float64(time.Second)),
	)
	if err != nil {
		return err
	}

	dialTimeoutSeconds := req.GetDialTimeoutSeconds()
	if dialTimeoutSeconds <= 0 {
		dialTimeoutSeconds = 5
	}

	task, err := yakit.SaveWebFuzzerTask(r.project.Database, req, 0, false, "executing...")
	if err != nil {
		return utils.Errorf("save to web fuzzer to database failed: %s", err)
	}
	// 重试任务
	var retryRootID uint
	taskID := task.ID
	task.FuzzerIndex = req.GetFuzzerIndex()
	task.FuzzerTabIndex = req.GetFuzzerTabIndex()
	if !isRetry {
		task.RetryRootID = task.ID
	} else {
		retryRootID, err = yakit.GetWebFuzzerRetryRootID(r.project.Database, uint(req.RetryTaskID))
		if err != nil {
			return err
		}
		if retryRootID == 0 {
			log.Warnf("retry root id is zero, auto fix to retry task id: %d", req.RetryTaskID)
			retryRootID = uint(req.RetryTaskID)
		}
		task.RetryRootID = retryRootID
	}
	// 存储重试任务的开关
	_FuzzerTaskSwitchMap.Store(task.ID, sw)

	defer func() {
		if db := r.project.Database.Save(task); db.Error != nil {
			runErr = errors.Join(runErr, fmt.Errorf("update web fuzzer task: %w", db.Error))
		}
	}()

	/* 丢包过滤器 */
	includeStatusCodeFilter := utils.NewPortsFilter()
	var maxBody, minBody int64
	var regexps, keywords []string
	filter := req.GetFilter()
	if filter != nil {
		includeStatusCodeFilter.Add(filter.GetStatusCode()...)
		regexps = filter.GetRegexps()
		keywords = filter.GetKeywords()
		minBody = filter.GetMinBodySize()
		maxBody = filter.GetMaxBodySize()
	}

	// 保存 request 中 host/port
	defer func() {
		if req.GetActualAddr() != "" {
			task.Host = req.GetActualAddr()
		} else {
			results := extractHostRegexp.FindStringSubmatch(string(r.rawRequest))
			if len(results) > 1 {
				task.Host = results[1]
				if len(task.Host) > 40 {
					task.Host = task.Host[:40] + "..."
				}
			}
		}
		_, task.Port, _ = utils.ParseStringToHostPort(task.Host)
	}()

	inStatusCode := utils.ParseStringToPorts(req.GetRetryInStatusCode())
	notInStatusCode := utils.ParseStringToPorts(req.GetRetryNotInStatusCode())

	var iInput any
	retryPayloadsMap := make(map[string][]string) // key 是原始请求报文，value 是重试的payload，我们需要将重试的payload绑定回去
	// 这里可能会出现原始请求报文一样的情况，但是这样也是因为payload没有而导致的，例如{{repeat(10)}}

	if !isRetry {
		// 插入 {{repeat(n)}}的fuzz标签
		if req.GetRepeatTimes() > 0 {
			var buf bytes.Buffer
			buf.WriteString("{{repeat(" + fmt.Sprint(req.GetRepeatTimes()) + ")}}")
			buf.Write(r.rawRequest)
			r.rawRequest = buf.Bytes()
		}
		iInput = r.rawRequest
	} else {
		// 找到上次任务的包
		failedResponses := make([]*schema.WebFuzzerResponse, 0)
		for resp := range yakit.YieldWebFuzzerResponses(r.project.Database, stream.Context(), int(req.RetryTaskID)) {
			if !resp.OK {
				failedResponses = append(failedResponses, resp)
				retryPayloadsMap[resp.Request] = strings.Split(resp.Payload, ",")
			}
		}

		if len(failedResponses) == 0 {
			return utils.Errorf("no failed web fuzzer request found")
		}

		// 回溯找到所有之前重试成功的包
		oldIDs, err := yakit.GetWebFuzzerTasksIDByRetryRootID(r.project.Database, retryRootID)
		if err != nil {
			log.Errorf("get old web fuzzer success response failed: %s", err)
		} else {
			for resp := range yakit.YieldWebFuzzerResponseByTaskIDs(r.project.Database, stream.Context(), oldIDs, true) {
				respModel, err := resp.ToGRPCModel()
				if err != nil {
					log.Errorf("convert web fuzzer response to grpc model failed: %s", err)
					continue
				}
				feedbackResponse(respModel, true, false)
			}
		}

		iInput = lo.Map(failedResponses, func(i *schema.WebFuzzerResponse, _ int) []byte {
			return []byte(i.Request)
		})
	}

	requestCount := 0
	if req.GetForceOnlyOneResponse() {
		requestCount = 1
	}

	//maxBodySize := 5 * 1024 * 1024
	maxBodySize := consts.GetGlobalMaxContentLength()
	// 页面上的响应体长度限制只能再收紧，不能把全局配置放宽。否则全局 1MB 时，默认 5MB 会让超大响应标记丢失。
	if reqSize := uint64(req.GetMaxBodySize()); reqSize > 1024 && reqSize < maxBodySize {
		maxBodySize = reqSize
	}

	fuzzerRequestSwg := utils.NewSizedWaitGroup(int(concurrent))
	executeBatchRequestsWithParams := func(mergedParams map[string]any) (retErr error) {
		defer func() {
			if err := recover(); err != nil {
				retErr = utils.Errorf("panic from grpc.httpfuzzer executeBatchRequestsWithParams: %v", err)
				utils.Debug(func() {
					utils.PrintCurrentGoroutineRuntimeStack()
				})
			}
		}()

		httpPoolOpts := []mutate.HttpPoolConfigOption{
			mutate.WithPoolOpt_FuzzParams(mergedParams),
			mutate.WithPoolOpt_ExtraFuzzOptions(extraOpt...),
			mutate.WithPoolOpt_Timeout(timeoutSeconds),
			mutate.WithPoolOpt_DialTimeout(dialTimeoutSeconds),
			mutate.WithPoolOpt_Proxy(proxies...),
			mutate.WithPoolOpt_BatchTarget(batchTarget),
			mutate.WithPoolOpt_SizedWaitGroup(fuzzerRequestSwg),
			mutate.WithPoolOpt_Addr(req.GetActualAddr(), req.GetIsHTTPS()),
			mutate.WithPoolOpt_RawMode(true),
			mutate.WithPoolOpt_Https(req.GetIsHTTPS()),
			mutate.WithPoolOpt_GmTLS(req.GetIsGmTLS()),
			mutate.WithPoolOpt_RandomJA3(req.GetRandomJA3()),
			mutate.WithPoolOpt_Context(stream.Context()),
			mutate.WithPoolOpt_FollowJSRedirect(req.GetFollowJSRedirect()),
			mutate.WithPoolOpt_RedirectTimes(int(req.GetRedirectTimes())),
			mutate.WithPoolOpt_NoFollowRedirect(req.GetNoFollowRedirect()),
			mutate.WithPoolOpt_noFixContentLength(req.GetNoFixContentLength()),
			// mutate.WithPoolOpt_ExtraMutateConditionGetter(yak.MutateWithParamsGetter(req.GetHotPatchCodeWithParamGetter())),
			// mutate.WithPoolOpt_ExtraMutateCondition(yak.MutateWithYaklang(req.GetHotPatchCode())),
			mutate.WithPoolOpt_DelayMinSeconds(req.GetDelayMinSeconds()),
			mutate.WithPoolOPt_DelayMaxSeconds(req.GetDelayMaxSeconds()),
			mutate.WithPoolOpt_Source("webfuzzer"),
			mutate.WithPoolOpt_RetryTimes(int(req.GetMaxRetryTimes())),
			mutate.WithPoolOpt_MaxContentLength(int(maxBodySize)),
			mutate.WithPoolOpt_RetryInStatusCode(inStatusCode),
			mutate.WithPoolOpt_RetryNotInStatusCode(notInStatusCode),
			mutate.WithPoolOpt_RetryWaitTime(req.GetRetryWaitSeconds()),
			mutate.WithPoolOpt_RetryMaxWaitTime(req.GetRetryMaxWaitSeconds()),
			mutate.WithPoolOpt_DNSServers(req.GetDNSServers()),
			mutate.WithPoolOpt_EtcHosts(req.GetEtcHosts()),
			mutate.WithPoolOpt_NoSystemProxy(req.GetNoSystemProxy()),
			mutate.WithPoolOpt_RequestCountLimiter(requestCount),
			mutate.WithPoolOpt_MutateWithMethods(req.GetMutateMethods()),
			mutate.WithPoolOpt_RuntimeId(runtimeID),
			mutate.WithPoolOpt_WithPayloads(true),
			mutate.WithPoolOpt_RandomSession(true),
			mutate.WithPoolOpt_UseConnPool(!req.GetDisableUseConnPool()),
			mutate.WithPoolOpt_SaveHTTPFlow(false),
			mutate.WithPoolOpt_NoReadMultiResponse(req.GetNoReadMultiResponse()),
			// Auto-detect SSE streams by response headers so users don't need to set Accept: text/event-stream.
			mutate.WithPoolOpt_AutoDetectSSE(true),
			//mutate.WithPoolOpt_ConnPool(true),
		}

		if !req.GetDisableUseConnPool() {
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_ConnPool(lowhttp.NewHttpConnPool(stream.Context(), int(concurrent*50), int(concurrent))))
		}

		if strings.TrimSpace(hotPatchChain.GlobalCode) != "" || strings.TrimSpace(hotPatchChain.ModuleCode) != "" {
			beforeRequest, afterRequest, mirrorHTTPFlow, retryHandler, customFailureChecker, mockHTTPRequest := yak.MutateHookCallerChained(stream.Context(), hotPatchChain, nil)
			if browserTransform != nil {
				beforeRequest = composeBrowserTransformBefore(beforeRequest, browserTransform.beforeHook(stream.Context()))
				afterRequest = composeBrowserTransformAfter(browserTransform.afterHook(stream.Context()), afterRequest)
			}
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_HookCodeCaller(beforeRequest, afterRequest, mirrorHTTPFlow, retryHandler, customFailureChecker, mockHTTPRequest))
		} else if browserTransform != nil {
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_HookCodeCaller(
				browserTransform.beforeHook(stream.Context()),
				browserTransform.afterHook(stream.Context()),
				nil, nil, nil, nil,
			))
		}

		if req.GetOverwriteSNI() {
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_SNI(req.GetSNI()))
		}

		if req.GetEnableRandomChunked() {
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_EnableRandomChunked(req.GetEnableRandomChunked()))
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_RandomChunkedLength(int(req.GetRandomChunkedMinLength()), int(req.GetRandomChunkedMaxLength())))
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_RandomChunkDelayTime(
				time.Duration(req.GetRandomChunkedMinDelay())*time.Millisecond,
				time.Duration(req.GetRandomChunkedMaxDelay())*time.Millisecond,
			))
		}
		fuzzMode := req.GetFuzzTagMode() // ""/"close"/"standard"/"legacy"
		forceFuzz := req.GetForceFuzz()  // true/false
		if fuzzMode == "" {              // 以forceFuzz为准
			if forceFuzz {
				fuzzMode = "standard"
			} else {
				fuzzMode = "close"
			}
		}
		if isRetry {
			// 重试的时候，不需要渲染fuzztag
			fuzzMode = "close"
		}
		switch fuzzMode {
		case "close":
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_ForceFuzz(false))
		case "standard":
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_ForceFuzz(true))
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_ForceFuzzDangerous(true))
		case "simple", "legacy":
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_ForceFuzz(true))
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_ForceFuzzDangerous(true))
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_ExtraFuzzOptions(mutate.Fuzz_WithSimple(true)))
		}
		if req.GetFuzzTagSyncIndex() {
			syncOpts := []mutate.FuzzConfigOpt{mutate.Fuzz_SyncTag(true)}
			if len(mergedParams) > 0 {
				// Request variables are already expanded by PreRenderVariables. Treat the
				// selected scalar as dynamic here so a single-valued {{p(...)}} remains
				// available for every row of a longer pitchfork payload group. Keep list
				// values non-dynamic so their indexed pitchfork behavior is unchanged.
				paramValues := func(name string) []string {
					if value, ok := mergedParams[name]; ok {
						return utils.InterfaceToStringSlice(value)
					}
					return []string{""}
				}
				syncOpts = append(syncOpts, mutate.Fuzz_WithExtraFuzzTag("params", &mutate.FuzzTagDescription{
					TagName: "params",
					Handler: paramValues,
					IsDynFun: func(_, name string) bool {
						return len(paramValues(name)) <= 1
					},
				}))
			}
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_ExtraFuzzOptions(syncOpts...))
		}
		if !isPause {
			httpPoolOpts = append(httpPoolOpts, mutate.WithPoolOpt_ExternSwitch(sw))
		}
		res, err := mutate.ExecPool(
			iInput,
			httpPoolOpts...,
		)
		if err != nil {
			task.Ok = false
			task.Reason = utils.Errorf("exec http pool failed: %s", err).Error()
			return err
		}
		// 可以用于计算相似度
		var firstHeader, firstBody []byte

		nowTime := time.Now()
		count := 0

		type sseStreamMeta struct {
			statusCode  int32
			contentType string
		}
		var sseMetaCache sync.Map    // streamID -> *sseStreamMeta
		var sseBodyLenCache sync.Map // streamID -> int64 (累计 body bytes)

		for result := range res {
			count++
			if count > 2 && time.Now().Sub(nowTime).Seconds() > 1 {
				log.Error("HELP! handle result cost too much time, can someone investigate it?")
			}
			nowTime = time.Now()

			// For SSE streams, incremental updates are already pushed to the frontend.
			// The final aggregated response (from normal path) can cause unnecessary UI re-render/flicker.
			// We still keep the normal path to persist/save and run matchers/extractors, but may skip sending.
			isSSEFinal := result != nil && result.ExtraInfo != nil && result.ExtraInfo["__yak_sse_final"] == "1"
			sseFinalStreamID := ""
			skipSendForSSEFinal := false
			if isSSEFinal {
				sseFinalStreamID = result.ExtraInfo["__yak_sse_stream_id"]
				if sseFinalStreamID != "" {
					if _, ok := sseMetaCache.Load(sseFinalStreamID); ok {
						skipSendForSSEFinal = true
					}
				}
			}

			// SSE incremental updates (chunk-style). The final aggregated response will be handled by normal path.
			if result != nil && result.ExtraInfo != nil && result.ExtraInfo["__yak_sse_update"] == "1" {
				// A streamed wire body cannot be labelled as plaintext before the
				// document-bound response pipeline has seen the complete packet.
				// The final aggregated result is still processed and delivered below.
				if browserTransform != nil {
					continue
				}
				streamID := result.ExtraInfo["__yak_sse_stream_id"]
				if streamID == "" {
					// Fallback: keep it stable across updates (e.g. older engines not providing stream-id).
					streamID = uuid.NewSHA1(uuid.Nil, result.RequestRaw).String()
				}
				method, _, _ := lowhttp.GetHTTPPacketFirstLine(result.RequestRaw)
				host := lowhttp.GetHTTPPacketHeader(result.RequestRaw, "Host")

				var (
					statusCode  int32
					contentType string
					deltaLen    int64
					isFinal     bool
				)

				// SSE updates are produced as:
				// - incremental body bytes are always delivered via RandomChunkedData.Data (delta-only)
				// - ResponseRaw only carries response headers on the first update (to initialize meta/UI)
				hasHeader := result.ExtraInfo["__yak_sse_has_header"] == "1" || bytes.HasPrefix(result.ResponseRaw, []byte("HTTP/"))
				if hasHeader {
					respHeaders, _ := lowhttp.SplitHTTPHeadersAndBodyFromPacket(result.ResponseRaw)
					statusLine := strings.SplitN(respHeaders, "\r\n", 2)[0]
					_, code, _, _ := utils.ParseHTTPResponseLine(statusLine)
					if code <= 0 {
						code = http.StatusOK
					}
					statusCode = int32(code)
					contentType = lowhttp.GetHTTPPacketHeader(result.ResponseRaw, "Content-Type")
					sseMetaCache.Store(streamID, &sseStreamMeta{
						statusCode:  statusCode,
						contentType: contentType,
					})
				} else {
					if metaRaw, ok := sseMetaCache.Load(streamID); ok {
						meta := metaRaw.(*sseStreamMeta)
						statusCode = meta.statusCode
						contentType = meta.contentType
					} else {
						statusCode = http.StatusOK
					}
				}

				if result.RandomChunkedData != nil {
					for _, chunkInfo := range result.RandomChunkedData {
						if chunkInfo == nil {
							continue
						}
						// 仅统计响应方向的增量（SSE body delta）。请求分块
						// （Direction=REQUEST）是请求 body 的发送记录，不应计入响应长度，
						// 否则开启分块传输时会把请求 body 当作响应内容回显。
						if chunkInfo.Direction == ypb.ChunkedDataDirection_CHUNKED_DATA_DIRECTION_REQUEST {
							continue
						}
						deltaLen += int64(len(chunkInfo.Data))
						if chunkInfo.IsFinal {
							isFinal = true
						}
					}
				}

				// Track cumulative body length for UI stats.
				var totalLen int64
				if v, ok := sseBodyLenCache.Load(streamID); ok {
					if n, ok := v.(int64); ok {
						totalLen = n
					}
				}
				if deltaLen > 0 {
					totalLen = totalLen + deltaLen
					sseBodyLenCache.Store(streamID, totalLen)
				} else if !isFinal {
					// keep previous totalLen as-is
				}

				rsp := &ypb.FuzzerResponse{
					Ok:          true,
					Url:         utils.EscapeInvalidUTF8Byte([]byte(result.Url)),
					Method:      utils.EscapeInvalidUTF8Byte([]byte(method)),
					Host:        utils.EscapeInvalidUTF8Byte([]byte(host)),
					StatusCode:  statusCode,
					ContentType: utils.EscapeInvalidUTF8Byte([]byte(contentType)),
					ResponseRaw: result.ResponseRaw,
					RequestRaw:  fuzzerRequestPreview(result.RequestRaw),
					UUID:        streamID,
					Timestamp:   result.Timestamp,
					TaskId:      int64(taskID),
					Payloads:    result.Payloads,
					RuntimeID:   runtimeID,
					HiddenIndex: ensureLowhttpHiddenIndex(result.LowhttpResponse),
					BodyLength:  totalLen,
					DurationMs:  result.DurationMs,
				}
				if result.RandomChunkedData != nil {
					for _, chunkInfo := range result.RandomChunkedData {
						rsp.RandomChunkedData = append(rsp.RandomChunkedData, chunkInfo.ToGRPCModel())
					}
				}
				_ = feedbackResponse(rsp, true, false)
				continue
			}

			plainRequestRaw, wireRequestRaw, wireResponseRaw := transformedResponsePackets(
				browserTransform,
				result.RequestRaw,
				result.ResponseRaw,
			)

			plainRequestRaw = fuzzerRequestPreview(plainRequestRaw)
			wireRequestRaw = fuzzerRequestPreview(wireRequestRaw)

			var payloads []string
			task.HTTPFlowTotal++

			if !isRetry {
				payloads = make([]string, len(result.Payloads))
				for i, payload := range result.Payloads {
					if len(payload) > 100 {
						payload = payload[:100] + "..."
					}
					payloads[i] = utils.ParseStringToVisible(payload)
				}
			} else {
				payloads, _ = retryPayloadsMap[string(result.RequestRaw)]
			}

			var extractorResults []*ypb.KVPair

			if result != nil && result.ExtraInfo != nil {
				for k, v := range result.ExtraInfo {
					if strings.HasPrefix(k, "__yak_") {
						continue
					}
					extractorResults = append(extractorResults, &ypb.KVPair{Key: utils.EscapeInvalidUTF8Byte([]byte(k)), Value: utils.EscapeInvalidUTF8Byte([]byte(v)), MarshalValue: marshalValue(v)})
				}
			}

			if result.Error != nil {
				log.Errorf("http pool error: %s", result.Error)
				hiddenIndex := ensureLowhttpHiddenIndex(result.LowhttpResponse)
				rsp := &ypb.FuzzerResponse{}
				rsp.RequestRaw = plainRequestRaw
				rsp.WireRequestRaw = wireRequestRaw
				rsp.WireResponseRaw = wireResponseRaw
				rsp.BrowserTransformProfileId = req.GetBrowserTransformProfileId()
				rsp.UUID = uuid.New().String()
				rsp.Url = utils.EscapeInvalidUTF8Byte([]byte(result.Url))
				rsp.Ok = false
				rsp.Reason = result.Error.Error()
				if transformReason := browserTransformRequestFailureReason(wireRequestRaw); transformReason != "" {
					rsp.Reason = transformReason
				}
				rsp.TaskId = int64(taskID)
				rsp.Payloads = payloads
				rsp.RuntimeID = runtimeID
				rsp.HiddenIndex = hiddenIndex
				rsp.ResponseRaw = result.ResponseRaw
				if result.LowhttpResponse != nil && result.LowhttpResponse.TraceInfo != nil {
					SetFuzzerRespTraceInfo(rsp, result.LowhttpResponse.TraceInfo)
					rsp.RemoteAddr = result.LowhttpResponse.RemoteAddr
				}

				task.HTTPFlowFailedCount++
				yakit.SaveWebFuzzerResponseTo(r.project.Database, int(task.ID), hiddenIndex, rsp)
				_ = feedbackResponse(rsp, false, false)
				if isSSEFinal && sseFinalStreamID != "" {
					// Cleanup per-stream caches once the final aggregated response has been handled.
					sseMetaCache.Delete(sseFinalStreamID)
					sseBodyLenCache.Delete(sseFinalStreamID)
				}
				continue
			}

			if haveHTTPTplExtractor {
				params := make(map[string]any)
				for _, extractor := range httpTplExtractor {
					vars, err := extractor.ExecuteWithRequest(result.ResponseRaw, result.RequestRaw, req.GetIsHTTPS(), params)
					if err != nil {
						log.Errorf("extractor execute failed: %s", err)
						continue
					}
					for k, v := range vars {
						params[k] = v
						extractorResults = append(extractorResults, &ypb.KVPair{Key: k, Value: httptpl.ExtractResultToString(v), MarshalValue: marshalValue(v)})
					}
				}
			}
			extractorResultsOrigin := extractorResults
			for k, v := range mergedParams {
				extractorResults = append(extractorResults, &ypb.KVPair{
					Key: k, Value: utils.EscapeInvalidUTF8Byte(codec.AnyToBytes(v)),
					MarshalValue: marshalValue(v),
				},
				)
			}

			var matchResult FuzzerMatcherResult
			lowhttpResponse := result.LowhttpResponse

			if haveHTTPTplMatcher && lowhttpResponse != nil {
				//cond := "and"
				//switch ret := strings.ToLower(req.GetMatchersCondition()); ret {
				//case "or", "and":
				//	cond = ret
				//default:
				//}
				//ins := &httptpl.YakMatcher{
				//	SubMatcherCondition: cond,
				//	SubMatchers:         httpTplMatcher,
				//}

				matcherParams := utils.CopyMapInterface(mergedParams)
				for _, kv := range extractorResultsOrigin {
					matcherParams[kv.GetKey()] = kv.GetValue()
				}
				matchColorStart := time.Now()
				matchResult = ProcessYakMatch(httpTplMatcher, &httptpl.RespForMatch{
					RawPacket:     result.ResponseRaw,
					Duration:      lowhttpResponse.GetDurationFloat(),
					RequestPacket: result.RequestRaw,
				}, matcherParams)
				if du := time.Now().Sub(matchColorStart); du > time.Second {
					log.Warnf("match color and append httpflow tags cost too much time, can someone investigate it? cost: %v", du)
				}

				if matchResult.Discard && engineDropPacket {
					discardCount.Add(1)
					doFuzzerServerPushThrottle()
					continue
				} else {
					if matchResult.Matched {
						result.LowhttpResponse.Tags = append(result.LowhttpResponse.Tags, matchResult.HitColor...)
					}
				}
			}

			if consts.GLOBAL_HTTP_FLOW_SAVE.IsSet() && result.LowhttpResponse != nil {
				if browserTransform != nil {
					result.LowhttpResponse.Tags = yakit.AppendBrowserInstanceHTTPFlowTags(result.LowhttpResponse.Tags, browserTransform.instance)
				}
				ensureLowhttpHiddenIndex(result.LowhttpResponse)
				yakit.SaveLowHTTPFlowTo(r.project, result.LowhttpResponse, false)
			}

			_, body := lowhttp.SplitHTTPHeadersAndBodyFromPacket(result.ResponseRaw)

			if !req.GetNoFixContentLength() && (result.Request != nil && result.Request.ProtoMajor != 2) { // no fix for h2 rsp
				result.ResponseRaw = lowhttp.ReplaceHTTPPacketBody(result.ResponseRaw, body, false)
				result.Response, _ = lowhttp.ParseStringToHTTPResponse(string(result.ResponseRaw))
			}

			tooLarge := false
			tooLargeHeaderFile, tooLargeBodyFile := "", ""
			if lowhttpResponse != nil {
				tooLarge = lowhttpResponse.TooLarge
				if tooLarge {
					reqIns := lowhttpResponse.RequestInstance
					tooLargeHeaderFile = httpctx.GetResponseTooLargeHeaderFile(reqIns)
					tooLargeBodyFile = httpctx.GetResponseTooLargeBodyFile(reqIns)
				}
			}

			feedbackNormalResponseStart := time.Now()
			isAutoFixContentType := false
			originContentType := ""
			fixContentType := ""
			isSetContentTypeOptions := false
			if lowhttpResponse != nil {
				isAutoFixContentType = lowhttpResponse.IsFixContentType
				originContentType = lowhttpResponse.OriginContentType
				fixContentType = lowhttpResponse.FixContentType
				isSetContentTypeOptions = lowhttpResponse.IsSetContentTypeOptions
			}
			rsp := &ypb.FuzzerResponse{
				Ok:                         true,
				Url:                        utils.EscapeInvalidUTF8Byte([]byte(result.Url)),
				Method:                     utils.EscapeInvalidUTF8Byte([]byte(result.Request.Method)),
				ResponseRaw:                result.ResponseRaw,
				GuessResponseEncoding:      Chardet(result.ResponseRaw),
				RequestRaw:                 plainRequestRaw,
				WireRequestRaw:             wireRequestRaw,
				WireResponseRaw:            wireResponseRaw,
				BrowserTransformProfileId:  req.GetBrowserTransformProfileId(),
				Payloads:                   payloads,
				IsHTTPS:                    strings.HasPrefix(strings.ToLower(result.Url), "https://"),
				ExtractedResults:           extractorResults,
				IsTooLargeResponse:         tooLarge,
				TooLargeResponseBodyFile:   tooLargeBodyFile,
				TooLargeResponseHeaderFile: tooLargeHeaderFile,
				DisableRenderStyles:        len(body) > 1024*1024*2,
				RuntimeID:                  runtimeID,
				HiddenIndex:                ensureLowhttpHiddenIndex(result.LowhttpResponse),
				IsAutoFixContentType:       isAutoFixContentType,
				OriginalContentType:        originContentType,
				FixContentType:             fixContentType,
				IsSetContentTypeOptions:    isSetContentTypeOptions,
			}
			// For SSE, keep UUID stable across incremental updates and final aggregated response.
			if result.ExtraInfo != nil {
				if streamID := result.ExtraInfo["__yak_sse_stream_id"]; streamID != "" {
					rsp.UUID = streamID
				}
			}

			if result.RandomChunkedData != nil {
				for _, chunkInfo := range result.RandomChunkedData {
					rsp.RandomChunkedData = append(rsp.RandomChunkedData, chunkInfo.ToGRPCModel())
				}
			}

			var redirectPacket []*lowhttp.RedirectFlow
			if result.LowhttpResponse != nil {
				redirectPacket = result.LowhttpResponse.RedirectRawPackets
				// redirect
				for _, f := range redirectPacket {
					if f == nil {
						continue
					}
					rsp.RedirectFlows = append(rsp.RedirectFlows, &ypb.RedirectHTTPFlow{
						IsHttps:  f.IsHttps,
						Request:  f.Request,
						Response: f.Response,
					})
				}
			}

			// 处理额外时间
			if result.LowhttpResponse != nil && result.LowhttpResponse.TraceInfo != nil {
				SetFuzzerRespTraceInfo(rsp, result.LowhttpResponse.TraceInfo)
				rsp.Proxy = result.LowhttpResponse.Proxy
				rsp.RemoteAddr = result.LowhttpResponse.RemoteAddr
			}
			if len(rsp.ResponseRaw) == 0 { // 只有在http pool请求、解析未出错，但响应为空时才会进入此分支
				rsp.Ok = false
				rsp.Reason = "empty response"
			}
			if transformReason := browserTransformResponseFailureReason(browserTransform, rsp.ResponseRaw); transformReason != "" {
				rsp.Ok = false
				rsp.Reason = transformReason
			}
			ApplyFuzzerMatcherResultToResponse(rsp, matchResult)
			if rsp.ResponseRaw != nil {
				// 处理结果，相似度
				header, body := lowhttp.SplitHTTPHeadersAndBodyFromPacket(rsp.ResponseRaw)
				if firstHeader == nil {
					log.Debugf("start to set first header[%v]...", result.Url)
					firstHeader = []byte(header)
					rsp.HeaderSimilarity = 1.0
				} else {
					rsp.HeaderSimilarity = utils.CalcSimilarity(firstHeader, []byte(header))
				}

				if firstBody == nil {
					log.Debugf("start to set first body[%v]...", result.Url)
					firstBody = body
					rsp.BodySimilarity = 1.0
				} else {
					rsp.BodySimilarity = utils.CalcSimilarity(firstBody, body)
				}
			}

			if rsp.UUID == "" {
				rsp.UUID = uuid.New().String()
			}
			rsp.Timestamp = result.Timestamp
			rsp.DurationMs = result.DurationMs
			rsp.Host = utils.EscapeInvalidUTF8Byte([]byte(result.Request.Header.Get("Host")))
			if rsp.Host == "" {
				rsp.Host = result.Request.Host
			}
			rsp.Host = utils.EscapeInvalidUTF8Byte([]byte(utils.ParseStringToVisible(result.Request.Host)))

			if result.Response != nil {
				rsp.StatusCode = int32(result.Response.StatusCode)
				rsp.ContentType = utils.ParseStringToVisible(result.Response.Header.Get("Content-Type"))
				var bodyLen int64 = 0
				if result.Response.Body != nil {
					raw, _ := ioutil.ReadAll(result.Response.Body)
					bodyLen = int64(len(raw))
				}
				rsp.BodyLength = bodyLen

				// 解析 Headers
				for k, vs := range result.Response.Header {
					for _, v := range vs {
						rsp.Headers = append(rsp.Headers, &ypb.HTTPHeader{
							Header: utils.ParseStringToVisible(k),
							Value:  utils.ParseStringToVisible(v),
						})
					}
				}
			}
			if rsp.Ok {
				task.HTTPFlowSuccessCount++
			} else {
				task.HTTPFlowFailedCount++
			}

			if rsp.StatusCode > 0 {
				// 通过长度过滤
				if minBody <= maxBody && (minBody > 0 || maxBody > 0) {
					if maxBody >= rsp.BodyLength && minBody <= rsp.BodyLength {
						rsp.MatchedByFilter = true
					}
				}

				// 通过 StatusCode 过滤
				if !rsp.MatchedByFilter {
					rsp.MatchedByFilter = includeStatusCodeFilter.Contains(int(rsp.StatusCode))
				}

				// rule
				if !rsp.MatchedByFilter && (len(regexps) > 0 || len(keywords) > 0) {
					if utils.MatchAnyOfRegexp(rsp.ResponseRaw, regexps...) {
						rsp.MatchedByFilter = true
					}
					if rsp.MatchedByFilter || utils.MatchAllOfRegexp(rsp.ResponseRaw, keywords...) {
						rsp.MatchedByFilter = true
					}
				}
			}
			// 自动重定向
			if !req.GetNoFollowRedirect() {
				intermediateRecords, finalRequest := splitFuzzerRedirectFlows(redirectPacket, result.LowhttpResponse)
				for _, redirectRes := range intermediateRecords {
					method, _, _ := lowhttp.GetHTTPPacketFirstLine(redirectRes.RawRequest)
					var redirectMatchResult FuzzerMatcherResult
					if haveHTTPTplMatcher {
						matcherParams := utils.CopyMapInterface(mergedParams)
						for _, kv := range extractorResultsOrigin {
							matcherParams[kv.GetKey()] = kv.GetValue()
						}
						redirectMatchResult = ProcessYakMatch(httpTplMatcher, &httptpl.RespForMatch{
							RawPacket:     redirectRes.RawPacket,
							Duration:      redirectRes.GetDurationFloat(),
							RequestPacket: redirectRes.RawRequest,
						}, matcherParams)

						if redirectMatchResult.Discard && engineDropPacket {
							discardCount.Add(1)
							doFuzzerServerPushThrottle()
							continue
						} else {
							if redirectMatchResult.Matched {
								redirectRes.Tags = append(redirectRes.Tags, redirectMatchResult.HitColor...)
							}
						}

					}

					if consts.GLOBAL_HTTP_FLOW_SAVE.IsSet() {
						if browserTransform != nil {
							redirectRes.Tags = yakit.AppendBrowserInstanceHTTPFlowTags(redirectRes.Tags, browserTransform.instance)
						}
						ensureLowhttpHiddenIndex(redirectRes)
						yakit.SaveLowHTTPFlowTo(r.project, redirectRes, false)
					}

					redirectRsp := &ypb.FuzzerResponse{
						Url:                   utils.EscapeInvalidUTF8Byte([]byte(redirectRes.Url)),
						Method:                utils.EscapeInvalidUTF8Byte([]byte(method)),
						ResponseRaw:           redirectRes.RawPacket,
						GuessResponseEncoding: Chardet(redirectRes.RawPacket),
						RequestRaw:            fuzzerRequestPreview(redirectRes.RawRequest),
						Payloads:              payloads,
						IsHTTPS:               redirectRes.Https,
						RuntimeID:             runtimeID,
						HiddenIndex:           ensureLowhttpHiddenIndex(redirectRes),
					}
					if redirectRes.TraceInfo != nil {
						SetFuzzerRespTraceInfo(redirectRsp, redirectRes.TraceInfo)
						redirectRsp.Proxy = redirectRes.Proxy
						redirectRsp.RemoteAddr = redirectRes.RemoteAddr
					}
					redirectRsp.UUID = uuid.New().String()
					redirectRsp.Timestamp = result.Timestamp
					redirectRsp.DurationMs = result.DurationMs
					redirectRsp.Host = utils.EscapeInvalidUTF8Byte([]byte(lowhttp.GetHTTPPacketHeader(redirectRes.RawRequest, "Host")))

					if redirectRes.RawPacket != nil {
						redirectRsp.Ok = true
						redirectRsp.StatusCode = int32(lowhttp.GetStatusCodeFromResponse(redirectRes.RawPacket))
						redirectRsp.ContentType = utils.ParseStringToVisible(lowhttp.GetHTTPPacketHeader(redirectRes.RawPacket, "Content-Type"))
						var bodyLen int64 = 0
						if lowhttp.GetHTTPPacketBody(redirectRes.RawPacket) != nil {
							bodyLen = int64(len(lowhttp.GetHTTPPacketBody(redirectRes.RawPacket)))
						}
						redirectRsp.BodyLength = bodyLen

						// 解析 Headers
						for k, vs := range lowhttp.GetHTTPPacketHeaders(redirectRes.RawPacket) {
							for _, v := range vs {
								redirectRsp.Headers = append(redirectRsp.Headers, &ypb.HTTPHeader{
									Header: utils.ParseStringToVisible(k),
									Value:  utils.ParseStringToVisible(v),
								})
							}
						}
					}
					ApplyFuzzerMatcherResultToResponse(redirectRsp, redirectMatchResult)

					if redirectRsp.StatusCode > 0 {
						// 通过长度过滤
						if minBody <= maxBody && (minBody > 0 || maxBody > 0) {
							if maxBody >= redirectRsp.BodyLength && minBody <= redirectRsp.BodyLength {
								redirectRsp.MatchedByFilter = true
							}
						}

						// 通过 StatusCode 过滤
						if !redirectRsp.MatchedByFilter {
							redirectRsp.MatchedByFilter = includeStatusCodeFilter.Contains(int(redirectRsp.StatusCode))
						}

						// rule
						if !redirectRsp.MatchedByFilter && (len(regexps) > 0 || len(keywords) > 0) {
							if utils.MatchAnyOfRegexp(redirectRsp.ResponseRaw, regexps...) {
								redirectRsp.MatchedByFilter = true
							}
							if redirectRsp.MatchedByFilter || utils.MatchAllOfRegexp(redirectRsp.ResponseRaw, keywords...) {
								redirectRsp.MatchedByFilter = true
							}
						}
					}
					redirectRsp.TaskId = int64(taskID)
					yakit.SaveWebFuzzerResponseTo(r.project.Database, int(task.ID), redirectRsp.HiddenIndex, redirectRsp)
					err := feedbackResponse(redirectRsp, false, false)
					if err != nil {
						log.Errorf("send to client failed: %s", err)
						continue
					}
				}
				// The main response represents the final hop, not the original
				// request that started the chain.
				if len(finalRequest) > 0 && browserTransform == nil {
					rsp.RequestRaw = fuzzerRequestPreview(finalRequest)
					if method := lowhttp.GetHTTPRequestMethod(finalRequest); method != "" {
						rsp.Method = utils.EscapeInvalidUTF8Byte([]byte(method))
					}
					if host := lowhttp.GetHTTPPacketHeader(finalRequest, "Host"); host != "" {
						rsp.Host = utils.EscapeInvalidUTF8Byte([]byte(host))
					}
					if finalResponse := result.LowhttpResponse; finalResponse != nil {
						if finalResponse.Url != "" {
							rsp.Url = utils.EscapeInvalidUTF8Byte([]byte(finalResponse.Url))
						}
						rsp.IsHTTPS = finalResponse.Https
					}
				}
			}
			if browserTransform != nil {
				rsp.RequestRaw = plainRequestRaw
				rsp.WireRequestRaw = wireRequestRaw
				rsp.WireResponseRaw = wireResponseRaw
				rsp.BrowserTransformProfileId = req.GetBrowserTransformProfileId()
			}
			rsp.TaskId = int64(taskID)
			yakit.SaveWebFuzzerResponseTo(r.project.Database, int(task.ID), rsp.HiddenIndex, rsp)
			// 流式响应的最终包默认不发，避免整段替换已增量渲染的正文。
			// 超大标记和落盘路径只在这包上，不发则 Web Fuzzer 没有「完整响应」。
			if skipSendForSSEFinal && rsp.IsTooLargeResponse {
				skipSendForSSEFinal = false
				rsp.RandomChunkedData = nil
			}
			err := feedbackResponse(rsp, false, skipSendForSSEFinal)
			if du := time.Now().Sub(feedbackNormalResponseStart); du > time.Second {
				log.Warnf("feedbackNormalResponse cost too much time, try investigate it, cost: %v", du)
			}
			if err != nil {
				log.Errorf("send to client failed: %s", err)
			}
			if isSSEFinal && sseFinalStreamID != "" {
				// Cleanup per-stream caches once the final aggregated response has been handled.
				sseMetaCache.Delete(sseFinalStreamID)
				sseBodyLenCache.Delete(sseFinalStreamID)
			}
		}
		return nil
	}

	/*
		handle vars
	*/
	wg := new(sync.WaitGroup)

	errReader, errWriter := utils.NewBufPipe(nil)
	errFilter := filter2.NoCacheNewFilter()

	mtx := new(sync.Mutex)
	for _param := range s.PreRenderVariables(stream.Context(), req.GetParams(), req.GetIsHTTPS(), req.GetIsGmTLS(), req.GetFuzzTagSyncIndex()) {
		mergedParams := _param
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := executeBatchRequestsWithParams(mergedParams)
			if err != nil {

				mtx.Lock()
				defer func() {
					mtx.Unlock()
				}()
				msgs := err.Error()
				if errFilter.Exist(msgs) {
					return
				}
				errFilter.Insert(msgs)
				if errReader.Count() > 0 {
					errWriter.Write([]byte("\n"))
				}
				_, _ = errWriter.Write([]byte(msgs))
			}
		}()
	}
	wg.Wait()
	errWriter.Close()

	var errBuf bytes.Buffer
	io.Copy(&errBuf, errReader)

	if errBuf.Len() > 0 {
		task.Ok = false
		task.Reason = errBuf.String()
		return utils.Errorf("execute batch requests failed: %s", errBuf.String())
	}
	task.Ok = true
	task.Reason = "normal exit / user canceled"
	return nil
}

var requestToMutateResult = func(reqs []*http.Request, chunked bool) (*ypb.MutateResult, error) {
	var raws [][]byte
	for _, r := range reqs {
		if chunked {
			r.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/83.0.4103.116 Safari/537.36")
			r.Header.Set("Accept-Encoding", "*/*")
			r.Close = true
			urlIns, err := lowhttp.ExtractURLFromHTTPRequest(r, false)
			if err != nil {
				log.Errorf("extract url from httprequest: %v", err)
			}

			if urlIns != nil {
				r.URL = urlIns
			} else {
				r.URL, err = url.Parse(fmt.Sprintf("http://%v", r.Header.Get("Host")))
				if err != nil {
					log.Errorf("fallback generate url failed: %s", err)
				}
			}
			reqRaw, err := utils.DumpHTTPRequest(r, true)
			if err != nil {
				log.Errorf("dump with transfer encoding failed: %s", err)
			}
			if len(reqRaw) > 0 {
				raws = append(raws, lowhttp.FixHTTPRequest(reqRaw))
			}
			continue
		}
		reqRaw, _ := utils.HttpDumpWithBody(r, true)
		if len(reqRaw) > 0 {
			raws = append(raws, reqRaw)
		}
	}

	if raws != nil && len(raws) > 1 {
		return &ypb.MutateResult{
			Result:       raws[0],
			ExtraResults: raws[1:],
		}, nil
	}

	if raws != nil && len(raws) == 1 {
		return &ypb.MutateResult{
			Result: raws[0],
		}, nil
	}

	return nil, utils.Errorf("empty result")
}

// 已弃用，使用 common\yak\yaklib\codec\codegrpc\codec_grpc_methods.go:HTTPRequestMutate
func (s *Server) HTTPRequestMutate(ctx context.Context, req *ypb.HTTPRequestMutateParams) (*ypb.MutateResult, error) {
	rawRequest := req.GetRequest()
	result := rawRequest
	method := strings.ToUpper(strings.Join(req.FuzzMethods, ""))
	// get params
	totalParams := lowhttp.GetFullHTTPRequestQueryParams(rawRequest)
	contentType := lowhttp.GetHTTPPacketHeader(rawRequest, "Content-Type")
	transferEncoding := lowhttp.GetHTTPPacketHeader(rawRequest, "Transfer-Encoding")
	_, body := lowhttp.SplitHTTPHeadersAndBodyFromPacket(rawRequest)
	// chunked 转 Content-Length
	if !req.ChunkEncode && utils.IContains(transferEncoding, "chunked") {
		result = lowhttp.ReplaceHTTPPacketBody(result, body, false)
		_, body = lowhttp.SplitHTTPHeadersAndBodyFromPacket(result)
	}
	// post params
	postParams, _, _ := lowhttp.GetParamsFromBody(contentType, body)
	if totalParams == nil {
		totalParams = make(map[string][]string)
	}
	for _, param := range postParams.Items {
		totalParams[param.Key] = append(totalParams[param.Key], param.Values...)
	}

	switch method {
	case "POST":
		result = poc.FixPacketByPocOptions(lowhttp.TrimLeftHTTPPacket(result),
			poc.WithReplaceHttpPacketMethod("POST"),
			poc.WithReplaceHttpPacketQueryParamRaw(""),
			poc.WithReplaceHttpPacketHeader("Content-Type", "application/x-www-form-urlencoded"),
			poc.WithDeleteHeader("Transfer-Encoding"),
			poc.WithAppendHeaderIfNotExist("User-Agent", consts.DefaultUserAgent),
			poc.WithReplaceFullHttpPacketPostParamsWithoutEscape(totalParams),
		)

	default:
		if len(method) > 0 {
			result = poc.FixPacketByPocOptions(lowhttp.TrimLeftHTTPPacket(result),
				poc.WithReplaceHttpPacketMethod(method),
				poc.WithReplaceFullHttpPacketQueryParamsWithoutEscape(totalParams),
				poc.WithDeleteHeader("Transfer-Encoding"),
				poc.WithDeleteHeader("Content-Type"),
				poc.WithAppendHeaderIfNotExist("User-Agent", consts.DefaultUserAgent),
				poc.WithReplaceHttpPacketBody(nil, false),
			)
		}
	}

	if req.ChunkEncode {
		// chunk编码
		_, body := lowhttp.SplitHTTPHeadersAndBodyFromPacket(result)
		result = lowhttp.ReplaceHTTPPacketBody(result, body, true)
	}
	if req.UploadEncode {
		opts := make([]poc.PocConfigOption, 0)
		opts = append(opts, poc.WithReplaceHttpPacketBody(nil, false))
		opts = append(opts, poc.WithReplaceHttpPacketQueryParamRaw(""))
		if len(totalParams) > 0 {
			for k, values := range totalParams {
				for _, v := range values {
					opts = append(opts, poc.WithAppendHttpPacketUploadFile(k, "", v, ""))
				}
			}
		} else {
			opts = append(opts, poc.WithAppendHttpPacketUploadFile("key", "", "[value]", ""))
		}
		result = poc.FixPacketByPocOptions(lowhttp.TrimLeftHTTPPacket(result), opts...)
	}

	return &ypb.MutateResult{
		Result:       result,
		ExtraResults: nil,
	}, nil
}

func (s *Server) HTTPResponseMutate(ctx context.Context, req *ypb.HTTPResponseMutateParams) (*ypb.MutateResult, error) {
	return nil, nil
}

// Deprecated
func (s *Server) QueryHistoryHTTPFuzzerTask(ctx context.Context, req *ypb.Empty) (*ypb.HistoryHTTPFuzzerTasks, error) {
	return &ypb.HistoryHTTPFuzzerTasks{Tasks: yakit.QueryFirst50WebFuzzerTask(s.GetProjectDatabase())}, nil
}

func (s *Server) QueryHistoryHTTPFuzzerTaskEx(ctx context.Context, req *ypb.QueryHistoryHTTPFuzzerTaskExParams) (*ypb.HistoryHTTPFuzzerTasksResponse, error) {
	paging, tasks, err := yakit.QueryFuzzerHistoryTasks(s.GetProjectDatabase(), req)
	if err != nil {
		return nil, err
	}
	newTasks := funk.Map(tasks, func(i *schema.WebFuzzerTask) *ypb.HistoryHTTPFuzzerTaskDetail {
		return i.ToGRPCModelDetail()
	}).([]*ypb.HistoryHTTPFuzzerTaskDetail)
	return &ypb.HistoryHTTPFuzzerTasksResponse{
		Data:       newTasks,
		Total:      int64(paging.TotalRecord),
		TotalPage:  int64(paging.TotalPage),
		Pagination: req.GetPagination(),
	}, nil
}

func (s *Server) GetHistoryHTTPFuzzerTask(ctx context.Context, req *ypb.GetHistoryHTTPFuzzerTaskRequest) (*ypb.HistoryHTTPFuzzerTaskDetail, error) {
	task, err := yakit.GetWebFuzzerTaskById(s.GetProjectDatabase(), int(req.GetId()))
	if err != nil {
		return nil, err
	}
	var reqRaw ypb.FuzzerRequest
	err = json.Unmarshal([]byte(task.RawFuzzTaskRequest), &reqRaw)
	if err != nil {
		return nil, err
	}
	return &ypb.HistoryHTTPFuzzerTaskDetail{
		BasicInfo:     task.ToGRPCModel(),
		OriginRequest: &reqRaw,
	}, nil
}

func (s *Server) QueryHTTPFuzzerResponseByTaskId(ctx context.Context, req *ypb.QueryHTTPFuzzerResponseByTaskIdRequest) (*ypb.QueryHTTPFuzzerResponseByTaskIdResponse, error) {
	p, rets, err := yakit.QueryWebFuzzerResponse(s.GetProjectDatabase(), req)
	if err != nil {
		return nil, err
	}

	var results []*ypb.FuzzerResponse
	for _, i := range rets {
		r, err := i.ToGRPCModel()
		if err != nil {
			continue
		}
		results = append(results, r)
	}

	return &ypb.QueryHTTPFuzzerResponseByTaskIdResponse{
		Pagination: req.Pagination,
		Data:       results,
		Total:      int64(p.TotalRecord),
		TotalPage:  int64(p.TotalPage),
	}, nil
}

func (s *Server) ExtractHTTPResponse(ctx context.Context, req *ypb.ExtractHTTPResponseParams) (*ypb.ExtractHTTPResponseResult, error) {
	if req.GetHTTPResponse() == "" {
		return nil, utils.Error("empty http response")
	}

	if len(req.GetExtractors()) == 0 {
		return nil, utils.Error("empty extractors")
	}

	/*
		type YakExtractor struct {
			Name             string // name or index
			Type             string
			Scope            string // header body all
			Groups           []string
			RegexpMatchGroup []int
			XPathAttribute   string
		}
	*/
	extractors := funk.Map(req.GetExtractors(), func(i *ypb.HTTPResponseExtractor) *httptpl.YakExtractor {
		return httptpl.NewExtractorFromGRPCModel(i)
	}).([]*httptpl.YakExtractor)

	params := make(map[string]interface{})
	for _, i := range extractors {
		p, err := i.ExecuteWithRequest([]byte(req.GetHTTPResponse()), []byte(req.GetHTTPRequest()), req.GetIsHTTPS(), params)
		if err != nil {
			log.Errorf("extractor %s execute failed: %s", i.Name, err)
			continue
		}
		for k, v := range p {
			params[k] = httptpl.ExtractResultToString(v)
		}
	}

	var results []*ypb.FuzzerParamItem
	for k, v := range params {
		results = append(results, &ypb.FuzzerParamItem{
			Key:   k,
			Value: httptpl.ExtractResultToString(v),
		})
	}
	return &ypb.ExtractHTTPResponseResult{Values: results}, nil
}

func (s *Server) MatchHTTPResponse(ctx context.Context, req *ypb.MatchHTTPResponseParams) (*ypb.MatchHTTPResponseResult, error) {
	if req.GetHTTPResponse() == "" {
		return nil, utils.Error("empty http response")
	}

	if len(req.GetMatchers()) == 0 {
		return nil, utils.Error("empty matchers")
	}

	/*
		type YakMatcher struct {
			MatcherType string
			// just for expr
			ExprType string

			// groups
			Scope         string
			Condition     string
			Group         []string
			GroupEncoding string

			Negative bool

			// or / and
			SubMatcherCondition string
			SubMatchers         []*YakMatcher
		}
	*/

	//matchers := funk.Map(req.GetMatchers(), func(i *ypb.HTTPResponseMatcher) *httptpl.YakMatcher {
	//	res := &httptpl.YakMatcher{
	//		MatcherType:   i.GetMatcherType(),
	//		ExprType:      i.GetExprType(),
	//		Scope:         i.GetScope(),
	//		Condition:     i.GetCondition(),
	//		Group:         i.GetGroup(),
	//		GroupEncoding: i.GetGroupEncoding(),
	//		Negative:      i.GetNegative(),
	//	}
	//	res.Format()
	//	return res
	//}).([]*httptpl.YakMatcher)
	matchers := httptpl.NewMatcherSliceFromGRPCModel(req.GetMatchers())

	matcher := &httptpl.YakMatcher{
		SubMatcherCondition: req.GetMatcherCondition(),
		SubMatchers:         matchers,
	}
	if matcher.SubMatcherCondition == "" {
		matcher.SubMatcherCondition = "and"
	}

	// 使用 Execute 方法支持请求相关的 matcher
	result, err := matcher.Execute(&httptpl.RespForMatch{
		RawPacket:     []byte(req.GetHTTPResponse()),
		RequestPacket: []byte(req.GetHTTPRequest()),
		IsHttps:       req.GetIsHTTPS(),
	}, nil)
	if err != nil {
		return nil, err
	}
	return &ypb.MatchHTTPResponseResult{Matched: result}, nil
}

func (s *Server) RenderVariables(ctx context.Context, req *ypb.RenderVariablesRequest) (*ypb.RenderVariablesResponse, error) {
	vars := httptpl.NewVars()
	for _, kv := range req.GetParams() {
		vars.AutoSet(kv.GetKey(), kv.GetValue())
	}
	results := vars.ToMap()
	var finalResults []*ypb.KVPair
	for _, kv := range req.GetParams() {
		value, ok := results[kv.GetKey()]
		if !ok {
			continue
		}
		finalResults = append(finalResults, &ypb.KVPair{
			Key:   kv.GetKey(),
			Value: utils.EscapeInvalidUTF8Byte(utils.InterfaceToBytes(value)),
		})
	}

	var responseVars []*ypb.KVPair
	for k, v := range httptpl.LoadVarFromRawResponse(req.GetHTTPResponse(), 0) {
		responseVars = append(responseVars, &ypb.KVPair{
			Key:   k,
			Value: utils.EscapeInvalidUTF8Byte(utils.InterfaceToBytes(v)),
		})
	}
	sort.SliceStable(responseVars, func(i, j int) bool {
		return responseVars[i].Key < responseVars[j].Key
	})
	finalResults = append(finalResults, responseVars...)
	return &ypb.RenderVariablesResponse{Results: finalResults}, nil
}

func (s *Server) RenderVariablesWithTypedKV(ctx context.Context, kvs []*ypb.FuzzerParamItem) map[string]any {
	vars := httptpl.NewVars()
	for _, kv := range kvs {
		key, _ := kv.GetKey(), kv.GetValue()
		value := unmarshalValue(kv.GetMarshalValue())
		if kv.GetType() == "nuclei-dsl" {
			vars.SetAsNucleiTags(key, value)
		} else {
			vars.Set(key, value)
		}
	}
	return vars.ToMap()
}

func (s *Server) PreRenderVariables(ctx context.Context, params []*ypb.FuzzerParamItem, https, gmtls, syncTagIndex bool) chan map[string]any {
	resultsChan := make(chan map[string]any, 100)
	if len(params) <= 0 {
		resultsChan <- make(map[string]any)
		close(resultsChan)
		return resultsChan
	}

	l := make([][]any, len(params))
	idToParam := make(map[int]*ypb.FuzzerParamItem)
	hasNucleiTag := false
	paramsMap := lo.SliceToMap(params, func(item *ypb.FuzzerParamItem) (string, any) {
		if item.GetMarshalValue() == "" {
			return item.GetKey(), item.GetValue()
		}
		return item.GetKey(), unmarshalValue(item.GetMarshalValue())
	})

	for index, p := range params {
		_, valueStr := p.GetKey(), p.GetValue()
		var value any
		if p.GetMarshalValue() == "" {
			value = valueStr
		} else {
			value = unmarshalValue(p.GetMarshalValue())
		}

		typ := strings.TrimSpace(strings.ToLower(p.GetType()))
		idToParam[index] = p

		if typ == "fuzztag" {
			opts := mutate.FuzzFileOptions()
			opts = append(opts, mutate.Fuzz_WithParams(paramsMap))
			//if syncTagIndex {
			//	opts = append(opts, mutate.Fuzz_SyncTag(true))
			//}
			rets, _ := mutate.FuzzTagExec(valueStr, opts...)
			if len(rets) > 0 {
				anyRets := lo.Map(rets, func(item string, _ int) any {
					return item
				})
				l[index] = anyRets
				continue
			}
		} else if typ == "nuclei-dsl" {
			hasNucleiTag = true
		}

		l[index] = []any{value}
	}

	var count int64 = 0
	handlePayload := func(payloads []any) error {
		params := make([]*ypb.FuzzerParamItem, 0)
		resultMap := make(map[string]any)
		if hasNucleiTag {
			for index, v := range payloads {
				p := idToParam[index]
				key := p.GetKey()
				params = append(params, &ypb.FuzzerParamItem{Key: key, Value: codec.AnyToString(v), Type: p.GetType(), MarshalValue: marshalValue(v)})
			}
			resultMap = s.RenderVariablesWithTypedKV(ctx, params)
		} else {
			for index, v := range payloads {
				p := idToParam[index]
				key := p.GetKey()
				resultMap[key] = v
			}
		}

		atomic.AddInt64(&count, 1)
		resultsChan <- resultMap
		return nil
	}
	go func() {
		defer func() {
			if count <= 0 {
				resultsChan <- make(map[string]any)
				close(resultsChan)
				return
			}
			close(resultsChan)

			if err := recover(); err != nil {
				log.Errorf("cartesian to fuzztag vars failed: %v", err)
			}
		}()
		if syncTagIndex {
			for i := 0; ; i++ {
				ok := false
				payload := []any{}
				for _, group := range l {
					if i >= len(group) {
						payload = append(payload, "")
						continue
					}
					ok = true
					payload = append(payload, group[i])
				}
				if !ok {
					break
				}
				err := handlePayload(payload)
				if err != nil {
					log.Errorf("handle payload failed: %s", err)
				}
			}
		} else {
			err := cartesian.ProductExContext(ctx, l, handlePayload)
			if err != nil {
				log.Errorf("cartesian product failed: %s", err)
			}
		}
	}()
	return resultsChan
}

func (s *Server) GetSystemDefaultDnsServers(ctx context.Context, req *ypb.Empty) (*ypb.DefaultDnsServerResponse, error) {
	servers, err := utils.GetSystemDnsServers()
	return &ypb.DefaultDnsServerResponse{DefaultDnsServer: servers}, err
}

var (
	Action_Retain  = "retain"
	Action_Discard = "discard"
	Action_Fail    = "fail"
)

type YakFuzzerMatcher struct { // Added some display fields
	Matcher *httptpl.YakMatcher
	Color   string
	Action  string
}

const matcherActionFailReason = "request failed intentionally by matcher action"

type FuzzerMatcherResult struct {
	Matched    bool
	HitColor   []string
	Discard    bool
	MarkFailed bool
}

func (r FuzzerMatcherResult) HitColorString() string {
	return strings.Join(r.HitColor, "|")
}

func ApplyFuzzerMatcherResultToResponse(resp *ypb.FuzzerResponse, result FuzzerMatcherResult) {
	if resp == nil {
		return
	}
	resp.MatchedByMatcher = result.Matched
	resp.HitColor = result.HitColorString()
	resp.Discard = result.Discard
	resp.MatcherMarkFail = false
	if result.MarkFailed && resp.Ok {
		resp.MatcherMarkFail = true
		resp.Ok = false
		resp.Reason = matcherActionFailReason
	}
}

func ResetFuzzerResponseMatcherStateForRematch(resp *ypb.FuzzerResponse, stored *schema.WebFuzzerResponse) {
	if resp == nil {
		return
	}
	wasMatcherMarkedFail := resp.GetMatcherMarkFail() || resp.GetReason() == matcherActionFailReason
	if stored != nil && stored.MatchFail {
		wasMatcherMarkedFail = true
	}
	resp.MatchedByMatcher = false
	resp.HitColor = ""
	resp.Discard = false
	resp.MatcherMarkFail = false
	if wasMatcherMarkedFail {
		resp.Ok = true
		resp.Reason = ""
	}
}

func NewHttpFlowMatcherFromGRPCModel(m *ypb.HTTPResponseMatcher) *YakFuzzerMatcher {
	res := &YakFuzzerMatcher{
		Matcher: &httptpl.YakMatcher{
			MatcherType:         m.GetMatcherType(),
			ExprType:            m.GetExprType(),
			Scope:               m.GetScope(),
			Condition:           m.GetCondition(),
			Group:               m.GetGroup(),
			GroupEncoding:       m.GetGroupEncoding(),
			Negative:            m.GetNegative(),
			SubMatcherCondition: m.GetSubMatcherCondition(),
			SubMatchers:         funk.Map(m.GetSubMatchers(), httptpl.NewMatcherFromGRPCModel).([]*httptpl.YakMatcher),
		},
		Color:  m.GetHitColor(),
		Action: m.GetAction(),
	}
	return res
}

func ProcessYakMatch(m []*YakFuzzerMatcher, rsp *httptpl.RespForMatch, vars map[string]interface{}, suf ...string) (result FuzzerMatcherResult) {
	for _, flowMatcher := range m {
		startTime := time.Now()
		res, err := flowMatcher.Matcher.Execute(rsp, vars, suf...)
		elapsed := time.Since(startTime)
		if elapsed > time.Second {
			log.Infof("matcher execution took %v, cost is too heavy", elapsed)
		}
		if err != nil {
			log.Errorf("yak match err :%s", err)
		}

		if CheckShouldMarkFailed(flowMatcher.Action, res) {
			result.MarkFailed = true
		}

		if CheckShouldDiscard(flowMatcher.Action, res) { // if should discard, return directly
			result.Matched = res
			if res {
				result.HitColor = append(result.HitColor, flowMatcher.Color)
			}
			result.Discard = true
			return
		} else if res { // has not action and match success ,update match info
			result.Matched = true
			result.HitColor = append(result.HitColor, flowMatcher.Color)
		}
	}
	return
}

func CheckShouldDiscard(action string, matchRes bool) bool {
	return (action == Action_Retain && !matchRes) || (action == Action_Discard && matchRes)
}

func CheckShouldMarkFailed(action string, matchRes bool) bool {
	return action == Action_Fail && matchRes
}

func SetFuzzerRespTraceInfo(resp *ypb.FuzzerResponse, traceInfo *lowhttp.LowhttpTraceInfo) {
	if traceInfo == nil {
		return
	}
	resp.TotalDurationMs = traceInfo.TotalTime.Milliseconds()
	resp.DurationMs = traceInfo.ServerTime.Milliseconds()
	resp.FirstByteDurationMs = traceInfo.ServerTime.Milliseconds()
	resp.DNSDurationMs = traceInfo.DNSTime.Milliseconds()
	resp.TLSHandshakeDurationMs = traceInfo.TLSHandshakeTime.Milliseconds()
	resp.TCPDurationMs = traceInfo.TCPTime.Milliseconds()
	resp.ConnectDurationMs = traceInfo.ConnTime.Milliseconds()
}
