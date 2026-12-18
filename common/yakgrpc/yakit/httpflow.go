package yakit

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	uuid "github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/mutate"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httpctx"
	"github.com/yaklang/yaklang/common/yakgrpc/model"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func init() {
	RegisterPostInitDatabaseFunction(func() error {
		RegisterLowHTTPSaveCallback()
		RegisterLowHTTPLabelingCallback()
		return nil
	})
}

func lowHTTPFlowSourceType(source string) string {
	source = strings.TrimSpace(source)
	switch strings.ToLower(source) {
	case "mitm":
		return schema.HTTPFlow_SourceType_MITM
	case "basic-crawler", "crawler", "crawlerx":
		return schema.HTTPFlow_SourceType_CRAWLER
	// WebFuzzer（含序列）发出的流量仍归到插件来源。流量分析页按 source_type=scan 查询，
	// 同时用 [WebFuzzer] tag 区分是不是 Fuzzer 发出的。
	// AI Fuzz 的 History 和发包详情也使用 scan 来源查询。
	case "", "scan", "port-scan", "plugin", "webfuzzer", "reactloop_http_fuzztest":
		return schema.HTTPFlow_SourceType_SCAN
	default:
		return source
	}
}

func SaveLowHTTPFlow(r *lowhttp.LowhttpResponse, forceSaveFlowSync bool) {
	SaveLowHTTPFlowTo(consts.CaptureProjectDatabaseBinding(), r, forceSaveFlowSync)
}

func SaveLowHTTPFlowTo(binding consts.ProjectDatabaseBinding, r *lowhttp.LowhttpResponse, forceSaveFlowSync bool) {
	var (
		https       = r.Https
		req         = r.RawRequest
		rsp         = r.RawPacket
		url         = r.Url
		remoteAddr  = r.RemoteAddr
		reqSource   = r.Source
		runtimeId   = r.RuntimeId
		fromPlugin  = r.FromPlugin
		hiddenIndex = r.HiddenIndex
		payloads    = r.Payloads
		tags        = r.Tags
		duration    = r.TraceInfo.TotalTime
		reqIns      *http.Request
	)

	// fix some field
	// WebFuzzer（含序列）发出的流量统一打上系统 Tag，便于从数据库按 [WebFuzzer] 筛选
	if strings.EqualFold(reqSource, "webfuzzer") {
		r.Tags = append(r.Tags, HTTPFlowTagWebFuzzer)
		tags = r.Tags
	}
	if identity, ok := httpctx.GetBrowserInstance(r.RequestInstance); ok {
		r.Tags = AppendBrowserInstanceHTTPFlowTags(r.Tags, identity)
		tags = r.Tags
	}
	if r.HiddenIndex == "" {
		r.HiddenIndex = uuid.NewString()
		hiddenIndex = r.HiddenIndex
	}
	if r.TooLarge {
		rsp = lowhttp.ReplaceHTTPPacketBodyFast(rsp, []byte(`[[response too large(`+utils.ByteSize(uint64(r.TooLargeLimit))+`), truncated]] find more in web fuzzer history!`))
	}
	if rsp == nil || len(rsp) == 0 {
		return
	}
	reqIns = r.RequestInstance

	wireRsp, displayRsp, keepWire := lowhttpResponsePackets(r)
	if r.TooLarge {
		displayRsp = rsp
	}
	saveOpts := []CreateHTTPFlowOptions{
		CreateHTTPFlowWithRequestIns(reqIns),
		CreateHTTPFlowWithTags(strings.Join(r.Tags, "|")),
		CreateHTTPFlowWithDuration(duration),
		CreateHTTPFlowWithAfterSave(r.AfterSaveHTTPFlowHandler...),
		CreateHTTPFlowWithResponseRaw(displayRsp),
	}
	if len(wireRsp) > 0 && !r.TooLarge {
		saveOpts = append(saveOpts, CreateHTTPFlowWithBareResponseRaw(wireRsp))
	}
	if keepWire {
		saveOpts = append(saveOpts, CreateHTTPFlowWithNoFixContentLength(true))
	}
	flow, err := CreateHTTPFlowFromHTTPWithBodySavedFromRaw(
		https,
		req,
		displayRsp,
		"scan",
		url,
		remoteAddr,
		saveOpts...,
	)
	if err != nil {
		log.Errorf("create httpflow from lowhttp failed: %s", err)
		return
	}
	flow.SourceType = lowHTTPFlowSourceType(reqSource)
	flow.FromPlugin = fromPlugin
	flow.RuntimeId = runtimeId
	flow.HiddenIndex = hiddenIndex
	flow.Payload = strings.Join(payloads, ",")
	if len(tags) > 0 {
		flow.AddTag(tags...)
	}
	err = insertHTTPFlowTo(binding, flow, forceSaveFlowSync, nil)
	if err != nil {
		log.Errorf("insert httpflow failed: %s", err)
	}
}

func RegisterLowHTTPSaveCallback() {
	lowhttp.RegisterSaveHTTPFlowHandler(SaveLowHTTPFlow)
}

type TagAndStatusCode struct {
	Value   string
	Count   int
	Builtin bool
}

type CreateHTTPFlowConfig struct {
	isHttps                   bool
	reqRaw                    []byte
	rspRaw                    []byte
	bareReqRaw                []byte // explicit alternate request packet for the current HTTPFlow
	bareRspRaw                []byte // wire packet; sidecar KV when it differs from display response
	forceStoreBarePackets     bool   // preserve explicit request/response packet pairs even when not charset conversion
	fixRspRaw                 []byte // 如果设置了，则不会再修复rspRaw
	noFixContentLength        bool   // keep wire in DB (NoFix / 不修复数据包)
	source                    string
	url                       string
	remoteAddr                string
	duration                  time.Duration
	reqIns                    *http.Request // 如果设置了，则不会再解析reqRaw
	hiddenIndex               string
	runtimeID                 string
	tags                      string
	tooLargeHeaderFile        string
	tooLargeBodyFile          string
	fromPlugin                string
	afterSaveHandlers         []func(*schema.HTTPFlow)
	reusablePacketQuoteBuffer bool
}

type CreateHTTPFlowOptions func(c *CreateHTTPFlowConfig)

func CreateHTTPFlowWithFromPlugin(pluginName string) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.fromPlugin = pluginName
	}
}

func CreateHTTPFlowWithAfterSave(handlers ...func(*schema.HTTPFlow)) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		if len(handlers) == 0 {
			return
		}
		c.afterSaveHandlers = append(c.afterSaveHandlers, handlers...)
	}
}

// CreateHTTPFlowWithReusablePacketQuoteBuffer enables bounded buffer reuse for
// the quoted Request and Response stored by HTTPFlow. The returned flow is
// one-shot: its Request and Response fields remain valid through persistence
// and AfterSaveHandlers, then are cleared when the buffers are released.
//
// This is intended for internal high-throughput capture paths such as MITM V2.
func CreateHTTPFlowWithReusablePacketQuoteBuffer() CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.reusablePacketQuoteBuffer = true
	}
}

func CreateHTTPFlowWithTags(tags string) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.tags = tags
	}
}

func CreateHTTPFlowWithRuntimeID(runtimeId string) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.runtimeID = runtimeId
	}
}

func CreateHTTPFlowWithHTTPS(isHttps bool) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.isHttps = isHttps
	}
}

func CreateHTTPFlowWithRequestRaw(reqRaw []byte) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.reqRaw = reqRaw
	}
}

func CreateHTTPFlowWithResponseRaw(rspRaw []byte) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.rspRaw = rspRaw
	}
}

// CreateHTTPFlowWithBarePacketsRaw preserves alternate request/response packets
// in the existing GetHTTPFlowBare sidecars. The main HTTPFlow remains the
// user-facing representation supplied through RequestRaw/ResponseRaw.
func CreateHTTPFlowWithBarePacketsRaw(bareReqRaw, bareRspRaw []byte) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.bareReqRaw = bareReqRaw
		c.bareRspRaw = bareRspRaw
		c.forceStoreBarePackets = true
	}
}

// CreateHTTPFlowWithBareResponseRaw sets wire-original response bytes (e.g. LowhttpResponse.BareResponse).
func CreateHTTPFlowWithBareResponseRaw(bareRspRaw []byte) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.bareRspRaw = bareRspRaw
	}
}

// CreateHTTPFlowWithNoFixContentLength keeps the wire response in DB (WebFuzzer「不修复数据包」).
func CreateHTTPFlowWithNoFixContentLength(noFix bool) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.noFixContentLength = noFix
	}
}

// 如果传入了fixRspRaw，则不会再修复
func CreateHTTPFlowWithFixResponseRaw(fixRspRaw []byte) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.fixRspRaw = fixRspRaw
	}
}

func CreateHTTPFlowWithSource(source string) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.source = source
	}
}

func CreateHTTPFlowWithURL(url string) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.url = url
	}
}

func CreateHTTPFlowWithRemoteAddr(remoteAddr string) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.remoteAddr = remoteAddr
	}
}

func CreateHTTPFlowWithDuration(d time.Duration) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.duration = d
	}
}

// 如果传入了RequestIns，则优先使用这个作为NewFuzzRequest的参数
func CreateHTTPFlowWithRequestIns(reqIns *http.Request) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.reqIns = reqIns
	}
}

func CreateHTTPFlowWithTooLargeResponseHeaderFile(fp string) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.tooLargeHeaderFile = fp
	}
}

func CreateHTTPFlowWithTooLargeResponseBodyFile(fp string) CreateHTTPFlowOptions {
	return func(c *CreateHTTPFlowConfig) {
		c.tooLargeBodyFile = fp
	}
}

func FuzzerResponseToHTTPFlow(db *gorm.DB, rsp *ypb.FuzzerResponse) (*schema.HTTPFlow, error) {
	index := rsp.GetUUID()
	_, flows, err := QueryHTTPFlow(db, &ypb.QueryHTTPFlowRequest{HiddenIndex: []string{index}})
	if err != nil || len(flows) < 1 {
		return SaveFromHTTPFromRaw(db, rsp.GetIsHTTPS(), rsp.GetRequestRaw(), rsp.GetResponseRaw(), "scan", rsp.GetUrl(), rsp.GetHost())
	}
	return flows[0], nil
}

func SaveFromHTTP(db *gorm.DB, isHttps bool, req *http.Request, rsp *http.Response, source string, url string, remoteAddr string) (*schema.HTTPFlow, error) {
	return SaveFromHTTPWithBodySaved(db, isHttps, req, rsp, source, url, remoteAddr)
}

func SaveFromHTTPFromRaw(db *gorm.DB, isHttps bool, req []byte, rsp []byte, source string, url string, remoteAddr string) (*schema.HTTPFlow, error) {
	flow, err := CreateHTTPFlowFromHTTPWithBodySavedFromRaw(isHttps, req, rsp, source, url, remoteAddr)
	if err != nil {
		return nil, utils.Errorf("create httpflow failed: %s", err)
	}
	err = CreateOrUpdateHTTPFlow(db, flow.CalcHash(), flow)
	if err != nil {
		return nil, err
	}
	return flow, nil
}

func SaveFromHTTPWithBodySaved(db *gorm.DB, isHttps bool, req *http.Request, rsp *http.Response, source string, url string, remoteAddr string) (*schema.HTTPFlow, error) {
	flow, err := CreateHTTPFlowFromHTTPWithBodySaved(isHttps, req, rsp, source, url, remoteAddr)
	if err != nil {
		return nil, utils.Errorf("create httpflow failed: %s", err)
	}
	err = CreateOrUpdateHTTPFlow(db, flow.CalcHash(), flow)
	if err != nil {
		return nil, err
	}
	return flow, nil
}

const (
	// Responses dominate project-DB bloat; cap above fuzzer/MITM limits (~4–5MB) but below huge scan bodies.
	maxStoredHTTPFlowResponseBodyBytes = 5 * 1024 * 1024
	storedHTTPFlowTruncateNotice       = "[[yakit: body truncated for storage]]"
)

// truncateHTTPPacketBodyForStorage caps HTTP body stored in project DB to slow index/bloat growth.
func truncateHTTPPacketBodyForStorage(packet []byte, maxBody int) []byte {
	if maxBody <= 0 || len(packet) == 0 {
		return packet
	}
	header, body := lowhttp.SplitHTTPHeadersAndBodyFromPacketView(packet)
	if len(body) <= maxBody {
		return packet
	}
	notice := []byte(fmt.Sprintf("%s original=%s", storedHTTPFlowTruncateNotice, utils.ByteSize(uint64(len(body)))))
	keep := maxBody - len(notice)
	if keep < 0 {
		keep = maxBody
		notice = nil
	}
	truncated := make([]byte, keep+len(notice))
	copy(truncated, body[:keep])
	copy(truncated[keep:], notice)
	return lowhttp.ReplaceHTTPPacketBody([]byte(header), truncated, false)
}

func CreateHTTPFlow(opts ...CreateHTTPFlowOptions) (*schema.HTTPFlow, error) {
	c := &CreateHTTPFlowConfig{}
	for _, opt := range opts {
		opt(c)
	}

	var (
		isHttps            = c.isHttps
		reqRaw             = c.reqRaw
		rspRaw             = c.rspRaw
		bareReqRaw         = c.bareReqRaw
		bareRspRaw         = c.bareRspRaw
		forceStoreBare     = c.forceStoreBarePackets
		fixRspRaw          = c.fixRspRaw
		noFixContentLength = c.noFixContentLength
		source             = c.source
		url                = c.url
		remoteAddr         = c.remoteAddr
		reqIns             = c.reqIns
		runtimeID          = c.runtimeID
		tags               = c.tags
		duration           = int64(c.duration)
		tooLargeHeaderFile = c.tooLargeHeaderFile
		tooLargeBodyFile   = c.tooLargeBodyFile
		fromPlugin         = c.fromPlugin
	)

	var (
		method                string
		requestUri            string
		isTooLargeRequest     bool
		tooLargeReqHeaderFile string
		tooLargeReqBodyFile   string
		requestBodyLen        int
	)

	reqRaw, isTooLargeRequest, tooLargeReqHeaderFile, tooLargeReqBodyFile, requestBodyLen, err := applyPreparedLargeRequestSpill(reqIns, reqRaw)
	if err != nil {
		return nil, utils.Errorf("spill large request failed: %s", err)
	}

	header, body := lowhttp.SplitHTTPHeadersAndBodyFromPacketViewEx(reqRaw, func(m string, r string, proto string) error {
		method = m
		requestUri = r
		return nil
	})

	_ = header
	_ = body
	requestRaw := ""
	var requestQuote reusableHTTPPacketQuote
	if c.reusablePacketQuoteBuffer {
		requestRaw, requestQuote = quoteHTTPPacketReusable(reqRaw)
	} else {
		requestRaw = quoteHTTPPacket(reqRaw)
	}
	if strings.HasPrefix(requestRaw, `"HTTP/1.`) {
		log.Errorf("[BUG] requestRaw is invalid: %s", requestRaw)
		log.Errorf("[BUG] requestRaw is invalid: %s", requestRaw)
		log.Errorf("[BUG] requestRaw is invalid: %s", requestRaw)
	}

	wireRsp := httpFlowWireResponse(bareRspRaw, rspRaw)
	rspRaw = resolveHTTPFlowStoredResponse(wireRsp, rspRaw, fixRspRaw, noFixContentLength)
	if rspRaw == nil {
		rspRaw = make([]byte, 0)
	}
	autoFixedBareWire := httpFlowShouldStoreBareWire(wireRsp, rspRaw, noFixContentLength)
	storeBareWire := autoFixedBareWire ||
		(forceStoreBare && len(wireRsp) > 0 && !httpFlowResponsePacketsEqual(wireRsp, rspRaw))
	storeBareRequest := forceStoreBare && len(bareReqRaw) > 0 && !bytes.Equal(bareReqRaw, reqRaw)

	var rspContentType string
	rspRaw = truncateHTTPPacketBodyForStorage(rspRaw, maxStoredHTTPFlowResponseBodyBytes)
	header, body = lowhttp.SplitHTTPHeadersAndBodyFromPacketView(rspRaw, func(line string) {
		k, v := lowhttp.SplitHTTPHeader(line)
		if strings.ToLower(k) == "content-type" {
			rspContentType = v
		}
	})
	_ = header
	responseRaw := ""
	var responseQuote reusableHTTPPacketQuote
	if c.reusablePacketQuoteBuffer {
		responseRaw, responseQuote = quoteHTTPPacketReusable(rspRaw)
	} else {
		responseRaw = quoteHTTPPacket(rspRaw)
	}

	if storeBareWire {
		c.afterSaveHandlers = append(c.afterSaveHandlers, afterSaveHTTPFlowBareResponse(wireRsp))
	}
	if storeBareRequest {
		c.afterSaveHandlers = append(c.afterSaveHandlers, afterSaveHTTPFlowBareRequest(bareReqRaw))
	}

	flow := &schema.HTTPFlow{
		NoFixContentLength:         noFixContentLength,
		IsHTTPS:                    isHttps,
		Url:                        url,
		Path:                       requestUri,
		PathSuffix:                 lowhttp.GetPathSuffix(requestUri),
		Method:                     method,
		BodyLength:                 int64(len(body)),
		RequestLength:              int64(requestBodyLen),
		ContentType:                rspContentType,
		StatusCode:                 int64(lowhttp.ExtractStatusCodeFromResponse(rspRaw)),
		SourceType:                 source,
		Request:                    requestRaw,
		Response:                   responseRaw,
		HtmlTitle:                  sql.NullString{String: schema.ExtractHTTPFlowHTMLTitleBytes(rspRaw), Valid: true},
		RemoteAddr:                 remoteAddr,
		HiddenIndex:                uuid.NewString(),
		RuntimeId:                  runtimeID,
		Tags:                       tags,
		Duration:                   duration,
		TooLargeResponseBodyFile:   tooLargeBodyFile,
		TooLargeResponseHeaderFile: tooLargeHeaderFile,
		IsTooLargeRequest:          isTooLargeRequest,
		TooLargeRequestBodyFile:    tooLargeReqBodyFile,
		TooLargeRequestHeaderFile:  tooLargeReqHeaderFile,
		FromPlugin:                 fromPlugin,
	}
	if autoFixedBareWire {
		flow.AddTagToFirst(HTTPFlowTagAutoFixResponse)
	}
	if len(c.afterSaveHandlers) > 0 {
		flow.AfterSaveHandlers = append([]func(*schema.HTTPFlow){}, c.afterSaveHandlers...)
	}
	if c.reusablePacketQuoteBuffer {
		flow.AfterPersistCleanups = append(flow.AfterPersistCleanups, func(saved *schema.HTTPFlow) {
			if saved != nil {
				saved.Request = ""
				saved.Response = ""
			}
			requestQuote.release()
			responseQuote.release()
		})
	}

	// 如果设置了 reqIns，则不会再解析 reqRaw
	paramRequest := reqIns
	if reqIns != nil {
		flow.IsTooLargeResponse = httpctx.GetResponseTooLarge(reqIns)
		flow.IsReadTooSlowResponse = httpctx.GetResponseReadTooSlow(reqIns)
		if flow.IsTooLargeResponse || flow.IsReadTooSlowResponse {
			flow.TooLargeResponseHeaderFile = httpctx.GetResponseTooLargeHeaderFile(reqIns)
			flow.TooLargeResponseBodyFile = httpctx.GetResponseTooLargeBodyFile(reqIns)
			flow.BodyLength = httpctx.GetResponseTooLargeSize(reqIns)
		}
	} else {
		paramRequest, _ = lowhttp.ParseBytesToHttpRequest(reqRaw)
	}
	host, _, _ := utils.ParseStringToHostPort(url)
	flow.Host = host

	ip, _, _ := utils.ParseStringToHostPort(remoteAddr)
	if ip != "" {
		flow.IPAddress = ip
		ipInt, _ := utils.IPv4ToUint64(ip)
		if ipInt > 0 {
			flow.IPInteger = int(ipInt)
		}
	}

	if paramRequest != nil {
		flow.GetParamsTotal, flow.PostParamsTotal, flow.CookieParamsTotal = mutate.CountHTTPRequestParams(paramRequest)
	}

	flow.Hash = flow.CalcHash()
	return flow, nil
}

func quoteHTTPPacket(packet []byte) string {
	quotedBytes := make([]byte, 0, quoteHTTPPacketCapacity(packet))
	quotedBytes = appendQuoteHTTPPacket(quotedBytes, packet)
	// quotedBytes is freshly allocated and never mutated after this handoff.
	return utils.UnsafeBytesToString(quotedBytes)
}

const reusableHTTPPacketQuotePoolSlots = 8

type reusableHTTPPacketQuotePool struct {
	capacity int
	buffers  chan []byte
}

type reusableHTTPPacketQuote struct {
	buffer []byte
	pool   *reusableHTTPPacketQuotePool
}

var reusableHTTPPacketQuotePools = [...]reusableHTTPPacketQuotePool{
	{capacity: 4 * 1024, buffers: make(chan []byte, reusableHTTPPacketQuotePoolSlots)},
	{capacity: 16 * 1024, buffers: make(chan []byte, reusableHTTPPacketQuotePoolSlots)},
	{capacity: 64 * 1024, buffers: make(chan []byte, reusableHTTPPacketQuotePoolSlots)},
	{capacity: 256 * 1024, buffers: make(chan []byte, reusableHTTPPacketQuotePoolSlots)},
	{capacity: 512 * 1024, buffers: make(chan []byte, reusableHTTPPacketQuotePoolSlots)},
	{capacity: 1024 * 1024, buffers: make(chan []byte, reusableHTTPPacketQuotePoolSlots)},
}

func acquireReusableHTTPPacketQuoteBuffer(capacity int) ([]byte, *reusableHTTPPacketQuotePool) {
	for idx := range reusableHTTPPacketQuotePools {
		pool := &reusableHTTPPacketQuotePools[idx]
		if capacity > pool.capacity {
			continue
		}
		select {
		case buffer := <-pool.buffers:
			if cap(buffer) >= capacity {
				return buffer[:0], pool
			}
		default:
		}
		return make([]byte, 0, pool.capacity), pool
	}
	return make([]byte, 0, capacity), nil
}

func releaseReusableHTTPPacketQuoteBuffer(buffer []byte, pool *reusableHTTPPacketQuotePool) {
	if pool == nil || cap(buffer) > pool.capacity {
		return
	}
	clear(buffer)
	select {
	case pool.buffers <- buffer[:0]:
	default:
	}
}

func quoteHTTPPacketReusable(packet []byte) (string, reusableHTTPPacketQuote) {
	quotedBytes, pool := acquireReusableHTTPPacketQuoteBuffer(quoteHTTPPacketCapacity(packet))
	quotedBytes = appendQuoteHTTPPacket(quotedBytes, packet)
	quoted := utils.UnsafeBytesToString(quotedBytes)
	return quoted, reusableHTTPPacketQuote{buffer: quotedBytes, pool: pool}
}

func (quote *reusableHTTPPacketQuote) release() {
	if quote == nil || quote.buffer == nil {
		return
	}
	releaseReusableHTTPPacketQuoteBuffer(quote.buffer, quote.pool)
	quote.buffer = nil
	quote.pool = nil
}

func appendQuoteHTTPPacket(quotedBytes []byte, packet []byte) []byte {
	if quoteHTTPPacketSampleIsASCII(packet) {
		var ascii bool
		quotedBytes, ascii = appendQuotedASCII(quotedBytes, packet)
		if !ascii {
			quotedBytes = strconv.AppendQuote(quotedBytes, utils.UnsafeBytesToString(packet))
		}
	} else {
		quotedBytes = strconv.AppendQuote(quotedBytes, utils.UnsafeBytesToString(packet))
	}
	runtime.KeepAlive(packet)
	return quotedBytes
}

func quoteHTTPPacketSampleIsASCII(packet []byte) bool {
	const sampleSize = 4 * 1024
	check := func(sample []byte) bool {
		for _, c := range sample {
			if c >= utf8.RuneSelf {
				return false
			}
		}
		return true
	}
	if len(packet) <= sampleSize {
		return check(packet)
	}
	outerSample := sampleSize / 3
	middleSample := sampleSize - 2*outerSample
	middleStart := (len(packet) - middleSample) / 2
	return check(packet[:outerSample]) &&
		check(packet[middleStart:middleStart+middleSample]) &&
		check(packet[len(packet)-outerSample:])
}

func appendQuotedASCII(dst []byte, packet []byte) ([]byte, bool) {
	originalLength := len(dst)
	const lowerHex = "0123456789abcdef"

	dst = append(dst, '"')
	start := 0
	for i, c := range packet {
		if c >= utf8.RuneSelf {
			return dst[:originalLength], false
		}
		if c >= ' ' && c < 0x7f && c != '"' && c != '\\' {
			continue
		}
		dst = append(dst, packet[start:i]...)
		switch c {
		case '"', '\\':
			dst = append(dst, '\\', c)
		case '\a':
			dst = append(dst, `\a`...)
		case '\b':
			dst = append(dst, `\b`...)
		case '\f':
			dst = append(dst, `\f`...)
		case '\n':
			dst = append(dst, `\n`...)
		case '\r':
			dst = append(dst, `\r`...)
		case '\t':
			dst = append(dst, `\t`...)
		case '\v':
			dst = append(dst, `\v`...)
		default:
			dst = append(dst, '\\', 'x', lowerHex[c>>4], lowerHex[c&0x0f])
		}
		start = i + 1
	}
	dst = append(dst, packet[start:]...)
	return append(dst, '"'), true
}

func quoteHTTPPacketCapacity(packet []byte) int {
	const sampleSize = 4 * 1024

	sampledBytes := len(packet)
	escapedExtra := 0
	if len(packet) <= sampleSize {
		escapedExtra = quoteHTTPPacketEscapedExtra(packet)
	} else {
		sampledBytes = sampleSize
		outerSample := sampleSize / 3
		middleSample := sampleSize - 2*outerSample
		middleStart := (len(packet) - middleSample) / 2
		escapedExtra = quoteHTTPPacketEscapedExtra(packet[:outerSample])
		escapedExtra += quoteHTTPPacketEscapedExtra(packet[middleStart : middleStart+middleSample])
		escapedExtra += quoteHTTPPacketEscapedExtra(packet[len(packet)-outerSample:])
	}

	// Ordinary HTTP text needs little beyond CRLF escaping; retain wider tiers for JSON-like and binary packets.
	slackDivisor := 8
	if escapedExtra <= sampledBytes/64 {
		slackDivisor = 64
	} else if escapedExtra > sampledBytes/8 {
		slackDivisor = 2
	}
	slack := len(packet) / slackDivisor
	capacity := len(packet) + slack + 2
	if capacity < len(packet) {
		return len(packet)
	}
	return capacity
}

func quoteHTTPPacketEscapedExtra(sample []byte) int {
	extra := 0
	for len(sample) > 0 {
		c := sample[0]
		if c < utf8.RuneSelf {
			sample = sample[1:]
			switch c {
			case '"', '\\', '\a', '\b', '\f', '\n', '\r', '\t', '\v':
				extra++
			default:
				if c < ' ' || c == 0x7f {
					extra += 3
				}
			}
			continue
		}

		r, width := utf8.DecodeRune(sample)
		sample = sample[width:]
		if r == utf8.RuneError && width == 1 {
			extra += 3
			continue
		}
		if strconv.IsPrint(r) {
			continue
		}
		if r < 0x10000 {
			extra += 6 - width
		} else {
			extra += 10 - width
		}
	}
	return extra
}

func CreateHTTPFlowFromHTTPWithBodySavedFromRaw(isHttps bool, reqRaw []byte, rspRaw []byte, source string, url string, remoteAddr string, opts ...CreateHTTPFlowOptions) (*schema.HTTPFlow, error) {
	extOpts := []CreateHTTPFlowOptions{
		CreateHTTPFlowWithHTTPS(isHttps), CreateHTTPFlowWithRequestRaw(reqRaw), CreateHTTPFlowWithResponseRaw(rspRaw), CreateHTTPFlowWithSource(source), CreateHTTPFlowWithURL(url), CreateHTTPFlowWithRemoteAddr(remoteAddr),
	}
	extOpts = append(extOpts, opts...)
	flow, err := CreateHTTPFlow(extOpts...)
	if err != nil {
		return nil, err
	}
	return flow, nil
}

func createHTTPFlowFromHTTP(isHttps bool, req *http.Request, rsp *http.Response, source string, url string, remoteAddr string, opts ...CreateHTTPFlowOptions) (*schema.HTTPFlow, error) {
	opts = append(opts, CreateHTTPFlowWithRequestIns(req))

	urlRaw := url
	if urlRaw == "" {
		u, err := lowhttp.ExtractURLFromHTTPRequest(req, isHttps)
		if err != nil {
			log.Warnf("extract url from request failed: %s", err)
		}
		if u != nil {
			urlRaw = u.String()
		} else {
			if isHttps {
				urlRaw = "https://" + remoteAddr
			} else {
				urlRaw = "http://" + remoteAddr
			}
		}
	}

	var (
		plainRequest  []byte
		plainResponse []byte
		fixedResponse []byte
		err           error
	)
	// 为了此处的请求与mitm的请求保持一致，需要重新从httpctx中获取
	if httpctx.GetRequestIsModified(req) {
		plainRequest = httpctx.GetHijackedRequestBytes(req)
	} else {
		plainRequest = httpctx.GetPlainRequestBytes(req)
		if len(plainRequest) <= 0 {
			plainRequest = lowhttp.DeletePacketEncoding(httpctx.GetBareRequestBytes(req))
		}
	}
	if len(plainRequest) <= 0 {
		plainRequest, err = utils.HttpDumpWithBody(req, true)
		if err != nil {
			plainRequest, err = utils.HttpDumpWithBody(req, false)
			if err != nil {
				log.Errorf("dump request failed: %s", err)
			}
		}
	}
	plainRequest = PrepareLargeHTTPFlowRequest(req, plainRequest)

	// 为了此处的响应与mitm的响应保持一致，需要重新从httpctx中获取
	if rsp != nil {
		if httpctx.GetResponseIsModified(req) {
			plainResponse = httpctx.GetHijackedResponseBytes(req)
		} else {
			fixedResponse = httpctx.TakeFixedResponseBytes(req)
			plainResponse = httpctx.GetPlainResponseBytes(req)
			if len(plainResponse) <= 0 && len(fixedResponse) > 0 {
				plainResponse = fixedResponse
			}
			if len(plainResponse) <= 0 {
				plainResponse = lowhttp.DeletePacketEncoding(httpctx.GetBareResponseBytes(req))
			}
		}
		if len(plainResponse) <= 0 {
			plainResponse, err = utils.HttpDumpWithBody(rsp, true)
			if err != nil {
				log.Errorf("dump response failed: %s", err)
			}
		}
	} else {
		plainResponse = make([]byte, 0)
	}

	wireResponse := httpctx.GetBareResponseBytes(req)
	if len(wireResponse) == 0 {
		wireResponse = plainResponse
	}
	opts = append(opts, CreateHTTPFlowWithBareResponseRaw(wireResponse))
	if len(fixedResponse) > 0 {
		opts = append(opts, CreateHTTPFlowWithFixResponseRaw(fixedResponse))
	}

	return CreateHTTPFlowFromHTTPWithBodySavedFromRaw(isHttps, plainRequest, plainResponse, source, urlRaw, remoteAddr, opts...)
}

func CreateHTTPFlowFromHTTPWithNoRspSaved(isHttps bool, req *http.Request, source string, url string, remoteAddr string, opts ...CreateHTTPFlowOptions) (*schema.HTTPFlow, error) {
	return createHTTPFlowFromHTTP(isHttps, req, nil, source, url, remoteAddr, opts...)
}

func CreateHTTPFlowFromHTTPWithBodySaved(isHttps bool, req *http.Request, rsp *http.Response, source string, url string, remoteAddr string, opts ...CreateHTTPFlowOptions) (*schema.HTTPFlow, error) {
	return createHTTPFlowFromHTTP(isHttps, req, rsp, source, url, remoteAddr, opts...)
}

// direct save
func UpdateHTTPFlowTags(db *gorm.DB, i *schema.HTTPFlow) (finErr error) {
	if i == nil {
		return nil
	}
	db = db.Model(&schema.HTTPFlow{})
	id, tags := i.ID, i.Tags
	defer func() {
		if finErr == nil {
			// 需要手动触发广播，因为要拿到id，在AfterSave/AfterUpdate中无法拿到id
			schema.GetBroadCast_Data().Call("httpflow", map[string]any{
				"id":         id,
				"tags":       tags,
				"action":     "update",
				"runtime_id": i.RuntimeId,
			})
			schema.PublishRuntimeScopedBroadcast(schema.RuntimeScopedBroadcastTypeHTTPFlow, i.RuntimeId, "update", uint(id))
		}
	}()
	updateData := map[string]interface{}{
		"tags": i.Tags,
	}
	if i.ID > 0 {
		i.Hash = i.CalcHash()
		updateData["hash"] = i.Hash
		if db = db.Where("id = ?", i.ID).UpdateColumns(updateData); db.Error != nil {
			log.Errorf("update tags(by id) failed: %s", db.Error)
			return db.Error
		}
	} else if i.HiddenIndex != "" {
		i.Hash = i.CalcHash()
		updateData["hash"] = i.Hash
		if db = db.Where("hidden_index = ?", i.HiddenIndex).UpdateColumns(updateData); db.Error != nil {
			log.Errorf("update tags(by hidden_index) failed: %s", db.Error)
			return db.Error
		}
	} else if i.Hash != "" {
		if db = db.Where("hash = ?", i.Hash).UpdateColumns(updateData); db.Error != nil {
			log.Errorf("update tags(by hash) failed: %s", db.Error)
			return db.Error
		}
	}
	return nil
}

func InsertHTTPFlow(db *gorm.DB, i *schema.HTTPFlow) error {
	applySecvecAutoTagsBeforePersist(i)
	return insertHTTPFlow(db, i, nil)
}

func InsertHTTPFlowObserved(db *gorm.DB, i *schema.HTTPFlow, observe HTTPFlowWriteObserver) error {
	applySecvecAutoTagsBeforePersist(i)
	observe.notify(HTTPFlowWriteSubmitting, 0, nil)
	return insertHTTPFlow(db, i, observe)
}

func insertHTTPFlow(db *gorm.DB, i *schema.HTTPFlow, observe HTTPFlowWriteObserver) (fErr error) {
	committed := false
	if observe != nil {
		defer func() {
			if !committed {
				observe.notify(HTTPFlowWriteFinished, 0, fErr)
			}
		}()
	}
	defer func() {
		if err := recover(); err != nil {
			fErr = utils.Errorf("met panic error: %v", err)
			debug.PrintStack()
		}
	}()
	defer releaseHTTPFlowPersistResources(i)

	i.ID = 0
	if timing := i.RuntimeTiming; timing != nil {
		now := time.Now().UnixMilli()
		if timing.DatabaseIdentity == "" || timing.ProjectGeneration == 0 {
			binding := consts.CaptureProjectDatabaseBinding()
			if timing.DatabaseIdentity == "" {
				timing.DatabaseIdentity = HTTPFlowDatabaseIdentity(binding.Path)
			}
			if timing.ProjectGeneration == 0 {
				timing.ProjectGeneration = binding.Generation
			}
		}
		if timing.PersistEnqueuedAtUnixMs == 0 {
			timing.PersistEnqueuedAtUnixMs = now
		}
		timing.PersistStartedAtUnixMs = now
		timing.PersistedAtUnixMs = 0
	}
	if i.PathSuffix == "" && i.Path != "" {
		i.PathSuffix = lowhttp.GetPathSuffix(i.Path)
	}
	observe.notify(HTTPFlowWriteStarted, 0, nil)
	if db = createHTTPFlowRecord(db, i); db.Error != nil {
		return utils.Errorf("insert HTTPFlow failed: %w", db.Error)
	}
	committed = true
	observe.notify(HTTPFlowWriteFinished, i.ID, nil)
	if timing := i.RuntimeTiming; timing != nil {
		timing.PersistedAtUnixMs = time.Now().UnixMilli()
		RecordHTTPFlowPersisted(i)
		BroadcastHTTPFlowCommitted(i)
	}
	callHTTPFlowAfterSaveHandlers(i)

	return nil
}

const sqliteHTTPFlowTextBytesMinSize = 64 * 1024

func createHTTPFlowRecord(db *gorm.DB, flow *schema.HTTPFlow) *gorm.DB {
	if db == nil || flow == nil || db.Dialect().GetName() != "sqlite3" {
		return db.Create(flow)
	}

	expressions := httpFlowSQLiteTextExpressions(flow)
	if len(expressions) == 0 {
		return db.Create(flow)
	}
	result := db.CreateWithColumnExpressions(flow, expressions)
	runtime.KeepAlive(flow)
	return result
}

func httpFlowSQLiteTextExpressions(flow *schema.HTTPFlow) map[string]*gorm.SqlExpr {
	var expressions map[string]*gorm.SqlExpr
	add := func(column string, value string) {
		if len(value) < sqliteHTTPFlowTextBytesMinSize {
			return
		}
		if expressions == nil {
			expressions = make(map[string]*gorm.SqlExpr, 2)
		}
		expressions[column] = gorm.Expr("CAST(? AS TEXT)", utils.UnsafeStringToBytes(value))
	}
	add("request", flow.Request)
	add("response", flow.Response)
	return expressions
}

func CreateOrUpdateHTTPFlow(db *gorm.DB, hash string, i *schema.HTTPFlow) (fErr error) {
	defer func() {
		if err := recover(); err != nil {
			fErr = utils.Errorf("met panic error: %v", err)
		}
	}()
	defer releaseHTTPFlowPersistResources(i)

	if i.PathSuffix == "" && i.Path != "" {
		i.PathSuffix = lowhttp.GetPathSuffix(i.Path)
	}
	applySecvecAutoTagsBeforePersist(i)
	var flowCopy schema.HTTPFlow
	if db := db.Model(&flowCopy).Where("hash = ?", hash).Assign(i).FirstOrCreate(&flowCopy); db.Error != nil {
		return utils.Errorf("create/update HTTPFlow failed: %s", db.Error)
	}
	i.ID = flowCopy.ID
	callHTTPFlowAfterSaveHandlers(i)
	return nil
}

func SaveHTTPFlow(db *gorm.DB, i *schema.HTTPFlow) error {
	return saveHTTPFlow(db, i, nil)
}

func saveHTTPFlow(db *gorm.DB, i *schema.HTTPFlow, observe HTTPFlowWriteObserver) error {
	defer releaseHTTPFlowPersistResources(i)
	// The stream recorder saves the completed (header + body) flow here, so this
	// is where response-side signals become visible to the tagger.
	applySecvecAutoTagsBeforePersist(i)
	observe.notify(HTTPFlowWriteSubmitting, 0, nil)
	observe.notify(HTTPFlowWriteStarted, 0, nil)
	result := db.Model(&schema.HTTPFlow{}).Save(i)
	if result.Error != nil {
		observe.notify(HTTPFlowWriteFinished, 0, result.Error)
		return result.Error
	}
	observe.notify(HTTPFlowWriteFinished, i.ID, nil)
	callHTTPFlowAfterSaveHandlers(i)

	return nil
}

func callHTTPFlowAfterSaveHandlers(flow *schema.HTTPFlow) {
	if flow == nil || len(flow.AfterSaveHandlers) == 0 {
		return
	}
	for _, handler := range flow.AfterSaveHandlers {
		if handler == nil {
			continue
		}
		func() {
			defer func() {
				if err := recover(); err != nil {
					log.Errorf("httpflow after-save handler panic: %v", err)
				}
			}()
			handler(flow)
		}()
	}
}

// ReleaseHTTPFlowPersistResources releases one-shot runtime resources when a
// flow is deliberately discarded before it reaches a persistence function.
func ReleaseHTTPFlowPersistResources(flow *schema.HTTPFlow) {
	releaseHTTPFlowPersistResources(flow)
}

func releaseHTTPFlowPersistResources(flow *schema.HTTPFlow) {
	if flow == nil || len(flow.AfterPersistCleanups) == 0 {
		return
	}
	cleanups := flow.AfterPersistCleanups
	flow.AfterPersistCleanups = nil
	for _, cleanup := range cleanups {
		if cleanup == nil {
			continue
		}
		func() {
			defer func() {
				if err := recover(); err != nil {
					log.Errorf("httpflow after-persist cleanup panic: %v", err)
				}
			}()
			cleanup(flow)
		}()
	}
}

// choose db save mode by const
func UpdateHTTPFlowTagsEx(i *schema.HTTPFlow) error {
	if consts.GLOBAL_DB_SAVE_SYNC.IsSet() {
		return UpdateHTTPFlowTags(consts.GetGormProjectDatabase(), i)
	} else {
		return EnqueueDBSave(func(db *gorm.DB) error {
			return UpdateHTTPFlowTags(db, i)
		})
	}
}

func InsertHTTPFlowEx(i *schema.HTTPFlow, forceSync bool, finishHandler ...func()) error {
	return InsertHTTPFlowExObserved(i, forceSync, nil, finishHandler...)
}

func InsertHTTPFlowExObserved(i *schema.HTTPFlow, forceSync bool, observe HTTPFlowWriteObserver, finishHandler ...func()) error {
	return insertHTTPFlowTo(consts.CaptureProjectDatabaseBinding(), i, forceSync, observe, finishHandler...)
}

func insertHTTPFlowTo(binding consts.ProjectDatabaseBinding, i *schema.HTTPFlow, forceSync bool, observe HTTPFlowWriteObserver, finishHandler ...func()) error {
	// Opt-in (YAK_SECVEC_HTTPFLOW_AUTOTAG / EnableHTTPFlowSecvecAutoTag): append
	// "secvec:" risk tags on the caller goroutine *before* the write is (possibly)
	// dispatched to the async DB writer. This keeps Tags + Hash consistent in a
	// single insert and avoids mutating the flow from the writer goroutine, which
	// the MITM mirror still reads. No-op and zero cost when disabled.
	applySecvecAutoTagsBeforePersist(i)
	if i != nil && i.RuntimeTiming != nil {
		i.RuntimeTiming.PersistEnqueuedAtUnixMs = time.Now().UnixMilli()
		i.RuntimeTiming.DatabaseIdentity = HTTPFlowDatabaseIdentity(binding.Path)
		i.RuntimeTiming.ProjectGeneration = binding.Generation
	}
	observe.notify(HTTPFlowWriteSubmitting, 0, nil)
	write := func(db *gorm.DB) error {
		err := insertHTTPFlow(db, i, observe)
		if err != nil {
			cleanupDiscardedHTTPFlowRequestResources(i)
			return err
		}
		for _, h := range finishHandler {
			h()
		}
		return nil
	}
	if consts.GLOBAL_DB_SAVE_SYNC.IsSet() || forceSync {
		return write(binding.Database)
	}
	if observe == nil {
		return enqueueDBSaveTo(binding.Database, write)
	}
	if binding.Database == nil {
		err := utils.Error("cannot execute async database save without a project database")
		observe.notify(HTTPFlowWriteFinished, 0, err)
		cleanupDiscardedHTTPFlowRequestResources(i)
		return err
	}
	enqueueObservedHTTPFlowWrite(DBSaveAsyncChannel, bindDBSaveFunc(binding.Database, write), observe)
	return nil
}

func CreateOrUpdateHTTPFlowExg(hash string, i *schema.HTTPFlow) error {
	if consts.GLOBAL_DB_SAVE_SYNC.IsSet() {
		return CreateOrUpdateHTTPFlow(consts.GetGormProjectDatabase(), hash, i)
	} else {
		return EnqueueDBSave(func(db *gorm.DB) error {
			return CreateOrUpdateHTTPFlow(db, hash, i)
		})
	}
}

func AppendHTTPFlowTagsByHiddenIndexEx(hiddenIndex string, tags ...string) error {
	if consts.GLOBAL_DB_SAVE_SYNC.IsSet() {
		flow, err := GetHTTPFlowByHiddenIndex(consts.GetGormProjectDatabase(), hiddenIndex)
		if err != nil {
			return err
		} else {
			flow.AddTag(tags...)
		}
		return UpdateHTTPFlowTags(consts.GetGormProjectDatabase(), flow)
	} else {
		return EnqueueDBSave(func(db *gorm.DB) error {
			flow, err := GetHTTPFlowByHiddenIndex(db, hiddenIndex)
			if err != nil {
				return err
			} else {
				flow.AddTag(tags...)
			}
			return UpdateHTTPFlowTags(db, flow)
		})
	}
}

func GetHTTPFlow(db *gorm.DB, id int64) (*schema.HTTPFlow, error) {
	var req schema.HTTPFlow
	if db := db.Model(&schema.HTTPFlow{}).Where("id = ?", id).First(&req); db.Error != nil {
		return nil, utils.Errorf("get HTTPFlow failed: %s", db.Error)
	}

	return &req, nil
}

func GetHTTPFlowByIDOrHash(db *gorm.DB, id int64, hash string) (*schema.HTTPFlow, error) {
	var req schema.HTTPFlow
	if db := db.Model(&schema.HTTPFlow{}).Where("id = ? OR hash = ?", id, hash).First(&req); db.Error != nil {
		return nil, utils.Errorf("get HTTPFlow failed: %s", db.Error)
	}

	return &req, nil
}

func SaveSetTagForHTTPFlow(db *gorm.DB, id int64, hash string, tags []string) error {
	extLen := len(tags)
	tagsData := make([]string, extLen)
	if extLen > 0 {
		for i := 0; i < extLen; i++ {
			tagsData[i] = tags[i]
		}
	}
	tagValue := strings.Join(utils.RemoveRepeatStringSlice(tagsData), "|")

	var flow schema.HTTPFlow
	query := db.Model(&schema.HTTPFlow{}).Select("id, hash, runtime_id")
	switch {
	case id > 0:
		query = query.Where("id = ?", id)
	case hash != "":
		query = query.Where("hash = ?", hash)
	default:
		return utils.Errorf("id or hash is required")
	}
	if query := query.First(&flow); query.Error != nil {
		return utils.Errorf("get HTTPFlow failed: %s", query.Error)
	}

	flow.Tags = tagValue
	if db := db.Model(&schema.HTTPFlow{}).Where("id = ?", flow.ID).UpdateColumn("tags", tagValue); db.Error != nil {
		log.Errorf("update tags(by id) failed: %s", db.Error)
		return db.Error
	}

	model.UpdateHTTPFlowCacheTags(&flow)
	schema.GetBroadCast_Data().Call("httpflow", map[string]any{
		"id":         flow.ID,
		"tags":       flow.Tags,
		"action":     "update",
		"runtime_id": flow.RuntimeId,
	})
	schema.PublishRuntimeScopedBroadcast(schema.RuntimeScopedBroadcastTypeHTTPFlow, flow.RuntimeId, "update", flow.ID)
	return nil
}

func GetHttpFlowByRuntimeId(db *gorm.DB, rid string) (*schema.HTTPFlow, error) {
	var req schema.HTTPFlow
	if dbx := db.Model(&schema.HTTPFlow{}).Where("runtime_id=?", rid).First(&req); dbx.Error != nil {
		return nil, utils.Errorf("get HTTPFlow failed: %s", db.Error)
	}
	return &req, nil
}

func GetHTTPFlowByHash(db *gorm.DB, hash string) (*schema.HTTPFlow, error) {
	var req schema.HTTPFlow
	if db := db.Model(&schema.HTTPFlow{}).Where("hash = ?", hash).First(&req); db.Error != nil {
		return nil, utils.Errorf("get HTTPFlow failed: %s", db.Error)
	}

	return &req, nil
}

func GetHTTPFlowByHiddenIndex(db *gorm.DB, index string) (*schema.HTTPFlow, error) {
	var req schema.HTTPFlow
	if db := db.Model(&schema.HTTPFlow{}).Where("hidden_index = ?", index).First(&req); db.Error != nil {
		return nil, utils.Errorf("get HTTPFlow failed: %s", db.Error)
	}

	return &req, nil
}

func DeleteHTTPFlowByID(db *gorm.DB, id int64) error {
	flow, _ := GetHTTPFlow(db, id)
	if db := db.Model(&schema.HTTPFlow{}).Where(
		"id = ?", id,
	).Unscoped().Delete(&schema.HTTPFlow{}); db.Error != nil {
		return db.Error
	}
	cleanupHTTPFlowRequestResources(db, flow)
	return nil
}

func DeleteHTTPFlow(db *gorm.DB, req *ypb.DeleteHTTPFlowRequest) error {
	if req.GetDeleteAll() {
		var flows []*schema.HTTPFlow
		query := db.Model(&schema.HTTPFlow{}).Select(
			"id, too_large_request_header_file, too_large_request_body_file",
		).Find(&flows)
		if query.Error != nil {
			return query.Error
		}
		if err := schema.DropRecreateTable(db, &schema.HTTPFlow{}); err != nil {
			log.Errorf("drop recreate http_flows failed: %s", err)
			return err
		}
		for _, flow := range flows {
			cleanupHTTPFlowRequestResources(db, flow)
		}
		cleanupAllBareRequestResources(db)
		DeleteProjectKeyBareRequestAndResponse(db)
		return nil
	}

	if len(req.GetId()) > 0 {
		query := db.Model(&schema.HTTPFlow{}).Or("false")
		query = bizhelper.ExactQueryInt64ArrayOr(query, "id", req.GetId())
		return deleteHTTPFlowsWithRequestResourceCleanup(db, query)
	}

	if req.GetFilter() != nil {
		query := FilterHTTPFlow(db.Model(&schema.HTTPFlow{}), req.GetFilter())
		return deleteHTTPFlowsWithRequestResourceCleanup(db, query)
	}

	if req.GetURLPrefix() != "" {
		query := bizhelper.FuzzQueryLike(db.Model(&schema.HTTPFlow{}), "url", req.GetURLPrefix())
		return deleteHTTPFlowsWithRequestResourceCleanup(db, query)
	}

	if req.GetItemHash() != nil {
		query := bizhelper.ExactQueryStringArrayOr(db.Model(&schema.HTTPFlow{}), "hash", req.GetItemHash()).Where("true")
		return deleteHTTPFlowsWithRequestResourceCleanup(db, query)
	}

	if len(req.GetURLPrefixBatch()) > 0 {
		query := bizhelper.FuzzQueryStringArrayOrLike(db.Model(&schema.HTTPFlow{}), "url", req.GetURLPrefixBatch())
		return deleteHTTPFlowsWithRequestResourceCleanup(db, query)
	}
	return nil
}

func cleanupHTTPFlowRequestResources(db *gorm.DB, flow *schema.HTTPFlow) {
	if flow == nil {
		return
	}
	removeLargeRequestSpillFiles(flow.TooLargeRequestHeaderFile, flow.TooLargeRequestBodyFile)

	requestKey := strconv.FormatUint(uint64(flow.ID), 10) + "_request"
	if bareRequest, err := GetProjectKeyWithError(db, requestKey); err == nil {
		CleanupFuzzableHTTPRequestResources([]byte(bareRequest))
	}
	keys := []string{
		strconv.Quote(requestKey),
		strconv.Quote(strconv.FormatUint(uint64(flow.ID), 10) + "_response"),
		strconv.Quote(strconv.FormatUint(uint64(flow.ID), 10) + "_browser_gateway"),
	}
	_ = db.Where("key IN (?)", keys).Unscoped().Delete(&schema.ProjectGeneralStorage{}).Error
}

// cleanupDiscardedHTTPFlowRequestResources releases sidecars owned by a Flow
// that definitively will not be persisted. Unlike deletion cleanup it does not
// touch bare-request KV rows because a discarded Flow has no stable database
// identity.
func cleanupDiscardedHTTPFlowRequestResources(flow *schema.HTTPFlow) {
	if flow == nil {
		return
	}
	removeLargeRequestSpillFiles(flow.TooLargeRequestHeaderFile, flow.TooLargeRequestBodyFile)
	flow.TooLargeRequestHeaderFile = ""
	flow.TooLargeRequestBodyFile = ""
}

func cleanupAllBareRequestResources(db *gorm.DB) {
	var rows []*schema.ProjectGeneralStorage
	if query := db.Model(&schema.ProjectGeneralStorage{}).Where("\"group\" = ?", BARE_REQUEST_GROUP).Find(&rows); query.Error != nil {
		return
	}
	for _, row := range rows {
		value, err := strconv.Unquote(row.Value)
		if err == nil {
			CleanupFuzzableHTTPRequestResources([]byte(value))
		}
	}
}

func deleteHTTPFlowsWithRequestResourceCleanup(db, query *gorm.DB) error {
	var flows []*schema.HTTPFlow
	if result := query.Select(
		"id, too_large_request_header_file, too_large_request_body_file",
	).Find(&flows); result.Error != nil {
		return result.Error
	}
	if len(flows) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(flows))
	for _, flow := range flows {
		ids = append(ids, flow.ID)
	}
	if result := db.Where("id IN (?)", ids).Unscoped().Delete(&schema.HTTPFlow{}); result.Error != nil {
		return result.Error
	}
	for _, flow := range flows {
		cleanupHTTPFlowRequestResources(db, flow)
	}
	return nil
}

// FinalizeHTTPFlowTableRecreation rotates the logical project generation and
// clears process-local live-flow state after the HTTP flow table has been
// dropped and recreated. Callers must pass the binding captured for the
// database on which the recreation succeeded.
func FinalizeHTTPFlowTableRecreation(binding consts.ProjectDatabaseBinding) {
	if binding.Generation == 0 {
		return
	}
	_, _ = consts.AdvanceProjectDatabaseGeneration(binding.Generation)
	ResetHTTPFlowRuntimeState(
		HTTPFlowDatabaseIdentity(binding.Path),
		binding.Generation,
	)
}

func FilterHTTPFlow(db *gorm.DB, params *ypb.QueryHTTPFlowRequest) *gorm.DB {
	subQuery := db
	db = db.Model(&schema.HTTPFlow{}) //.Debug()
	if params == nil {
		params = &ypb.QueryHTTPFlowRequest{}
	}

	if params.GetAfterUpdatedAt() > 0 {
		db = bizhelper.QueryByTimeRangeWithTimestamp(db, "updated_at", params.GetAfterUpdatedAt(), time.Now().Add(10*time.Minute).Unix())
	}
	keywordType := strings.ToLower(params.GetKeywordType())
	keywordFields := []string{
		"tags", "url", "path", "request",
		"response", "remote_addr",
	}
	if keywordType == "request" {
		keywordFields = []string{"request"}
	} else if keywordType == "response" {
		keywordFields = []string{"response"}
	}
	if params.GetKeyword() != "" {
		params.Keyword = strings.Trim(strconv.Quote(params.Keyword), "\"")
	}
	db = bizhelper.FuzzSearchEx(db, keywordFields, params.GetKeyword(), false)
	if params.GetPayloadKeyword() != "" {
		db = bizhelper.FuzzQueryStringArrayOrLike(db, "payload", []string{params.GetPayloadKeyword()})
	}
	if len(params.GetExcludeKeywords()) > 0 {
		for _, keyword := range params.GetExcludeKeywords() {
			db = bizhelper.FuzzSearchNotEx(db, []string{
				"tags", "url", "path", "request",
				"response", "remote_addr",
			}, keyword, false)
		}
	}
	if params.GetAfterId() > 0 {
		db = db.Where("id > ?", params.GetAfterId())
	}
	if params.GetBeforeUpdatedAt() > 0 {
		db = bizhelper.QueryByTimeRangeWithTimestamp(db, "updated_at", 0, params.GetBeforeUpdatedAt())
	}
	if params.GetBeforeId() > 0 {
		db = db.Where("id < ?", params.GetBeforeId())
	}

	if params.GetOnlyWebsocket() {
		// log.Info("query websocket request flow")
		db = db.Where("is_websocket = ?", params.OnlyWebsocket)
	}
	switch params.GetIsWebsocket() {
	case "http/https":
		db = db.Where("is_websocket = false")
	case "websocket":
		db = db.Where("is_websocket = true")
	}

	sourceTypes := utils.PrettifyListFromStringSplited(params.SourceType, ",")
	// Include AI Fuzz flows saved before their source was normalized to scan.
	if lo.Contains(sourceTypes, schema.HTTPFlow_SourceType_SCAN) {
		sourceTypes = append(sourceTypes, "reactloop_http_fuzztest")
	}
	db = bizhelper.ExactQueryStringArrayOr(db, "source_type", sourceTypes)
	// 过滤 Methods
	if ms := utils.StringArrayFilterEmpty(utils.PrettifyListFromStringSplited(params.GetMethods(), ",")); ms != nil {
		db = bizhelper.ExactQueryStringArrayOr(db, "method", ms)
	}
	// 搜索 URL
	db = bizhelper.FuzzQueryLike(db, "url", params.GetSearchURL())
	db = bizhelper.FuzzQueryLike(db, "from_plugin", params.GetFromPlugin())
	// status code 这里可以支持范围搜索,支持1-200,300这样的写法
	statusCodeRaw := params.GetStatusCode()
	if strings.HasPrefix(statusCodeRaw, "-") || strings.HasSuffix(statusCodeRaw, "-") {
		// 排除-200,200-这样的写法
		db = db.Where("true = false")
	} else {
		statusCode := utils.ParseStringToPorts(statusCodeRaw)
		if len(statusCode) > 0 {
			db = bizhelper.ExactQueryIntArrayOr(db, "status_code", statusCode)
		} else if len(statusCodeRaw) > 0 {
			// 如果状态码不合理，应该返回空
			db = db.Where("true = false")
		}
	}
	excludeStatusCodeRaw := params.GetExcludeStatusCode()
	if strings.HasPrefix(excludeStatusCodeRaw, "-") || strings.HasSuffix(excludeStatusCodeRaw, "-") {
		// 排除-200,200-这样的写法
		// skip
	} else {
		excludeStatusCode := utils.ParseStringToPorts(excludeStatusCodeRaw)
		if len(excludeStatusCode) > 0 {
			db = bizhelper.ExactExcludeQueryInt64Array(db, "status_code", lo.Map(excludeStatusCode, func(item int, index int) int64 {
				return int64(item)
			}))
		} else if len(excludeStatusCodeRaw) > 0 {
			// 如果状态码不合理，应该返回空
			// skip
		}
	}
	if params.GetHaveBody() {
		db = db.Where("body_length > 0")
	}
	db = bizhelper.ExactQueryString(db, "runtime_id", params.GetRuntimeId())
	db = bizhelper.ExactOrQueryStringArrayOr(db, "runtime_id", params.GetRuntimeIDs())

	// 搜索是否有对应的参数
	if params.GetHaveCommonParams() {
		db = db.Where("((get_params_total > 0) OR (post_params_total > 0)) OR (cookie_params_total > 0)")
	}

	if params.GetHaveParamsTotal() == "true" {
		db = db.Where("((get_params_total > 0) OR (post_params_total > 0))")
	} else if params.GetHaveParamsTotal() == "false" {
		db = db.Where("((get_params_total = 0) and (post_params_total = 0))")
	}

	if len(params.GetTags()) > 0 {
		db = bizhelper.FuzzSearchWithStringArrayOrEx(db, []string{"tags"}, params.GetTags(), false)
	}

	if len(params.GetExcludeTags()) > 0 {
		// 排除 tags 列里包含这些 tag 的流量（与 Tags 的 LIKE 语义对称，用 NOT LIKE）
		var conds []string
		var items []interface{}
		for _, tag := range params.GetExcludeTags() {
			tag = strings.TrimSpace(tag)
			if tag == "" {
				continue
			}
			conds = append(conds, "( tags NOT LIKE ? )")
			items = append(items, fmt.Sprintf("%%%s%%", tag))
		}
		if len(conds) > 0 {
			db = db.Where(strings.Join(conds, " AND "), items...)
		}
	}

	if len(params.GetColor()) > 0 {
		const yakitColorNone = "YAKIT_COLOR_NONE"

		var wantNone bool
		var colors []string
		for _, c := range params.GetColor() {
			c = strings.TrimSpace(c)
			if c == "" {
				continue
			}
			if strings.EqualFold(c, yakitColorNone) {
				wantNone = true
				continue
			}
			colors = append(colors, c)
		}

		var conds []string
		var items []any
		if len(colors) > 0 {
			var colorConds []string
			for _, c := range colors {
				colorConds = append(colorConds, "( tags LIKE ? )")
				items = append(items, "%"+c+"%")
			}
			conds = append(conds, "("+strings.Join(colorConds, " OR ")+")")
		}
		if wantNone {
			conds = append(conds, "( tags = '' OR tags IS NULL OR lower(tags) NOT LIKE ? )")
			items = append(items, "%yakit_color_%")
		}
		if len(conds) > 0 {
			db = db.Where(strings.Join(conds, " OR "), items...)
		}
	}

	// 搜索 Content-Type
	db = bizhelper.FuzzQueryStringArrayOrLike(db, "content_type",
		utils.StringArrayFilterEmpty(utils.PrettifyListFromStringSplited(params.GetSearchContentType(), ",")))

	if len(params.GetHostnameFilter()) > 0 {
		db = bizhelper.FuzzQueryStringArrayOrLike(db, "url", params.GetHostnameFilter())
	}

	if len(params.GetIncludeInUrl()) > 0 {
		db = bizhelper.FuzzQueryStringArrayOrLike(db, "url", params.GetIncludeInUrl())
	}

	if len(params.GetIncludeInIP()) > 0 {
		db = bizhelper.FuzzQueryStringArrayOrLike(db, "ip_address", params.GetIncludeInIP())
	}

	if len(params.GetIncludeId()) > 0 {
		db = bizhelper.ExactQueryInt64ArrayOr(db, "id", params.GetIncludeId())
	}

	if len(params.GetExcludeInUrl()) > 0 {
		db = bizhelper.FuzzQueryStringArrayOrLikeExclude(db, "url", params.GetExcludeInUrl())
	}

	if len(params.GetExcludeInIP()) > 0 {
		db = bizhelper.FuzzQueryStringArrayOrLikeExclude(db, "ip_address", params.GetExcludeInIP())
	}

	if len(params.GetIncludePath()) > 0 {
		db = bizhelper.FuzzQueryStringArrayOrLike(db, "path", params.GetIncludePath())
	}

	if len(params.GetExcludePath()) > 0 {
		db = bizhelper.FuzzQueryStringArrayOrLikeExclude(db, "path", params.GetExcludePath())
	}

	if len(params.GetIncludeSuffix()) > 0 {
		var suffixes []string
		for _, suffix := range params.GetIncludeSuffix() {
			if !strings.HasPrefix(suffix, ".") {
				suffix = "." + suffix
			}
			suffixes = append(suffixes, suffix)
		}
		db = bizhelper.ExactQueryStringArrayOr(db, "path_suffix", suffixes)
	}
	if len(params.GetExcludeSuffix()) > 0 {
		var suffixes []string
		for _, suffix := range params.GetExcludeSuffix() {
			if !strings.HasPrefix(suffix, ".") {
				suffix = "." + suffix
			}
			suffixes = append(suffixes, suffix)
		}
		db = bizhelper.ExactQueryExcludeStringArrayOr(db, "path_suffix", suffixes)
	}
	if len(params.GetExcludeContentType()) > 0 {
		db = bizhelper.FuzzQueryStringArrayOrLikeExclude(db, "content_type", params.GetExcludeContentType())
	}

	if len(params.GetExcludeId()) > 0 {
		db = bizhelper.ExactExcludeQueryInt64Array(db, "id", params.GetExcludeId())
	}

	if len(params.GetIncludeHash()) > 0 {
		db = bizhelper.ExactQueryStringArrayOr(db, "hash", params.GetIncludeHash())
	}
	if len(params.GetHiddenIndex()) > 0 {
		db = bizhelper.ExactQueryStringArrayOr(db, "hidden_index", params.GetHiddenIndex())
	}
	if len(params.GetAnalyzedIds()) > 0 {
		db = db.Where("id IN (?)",
			subQuery.
				Table("analyzed_http_flows").
				Where("id IN (?)", params.GetAnalyzedIds()).
				Select("http_flow_id").QueryExpr(),
		)
	}
	if params.AfterBodyLength > 0 {
		db = db.Where("body_length >= ?", params.AfterBodyLength)
	}
	if params.BeforeBodyLength > 0 {
		db = db.Where("body_length <= ?", params.BeforeBodyLength)
	}

	if len(params.ProcessName) > 0 {
		db = bizhelper.ExactQueryStringArrayOr(db, "process_name", params.ProcessName)
	}
	db = bizhelper.ExactQueryString(db, "issue_type", params.IssueType)
	db = bizhelper.ExactQueryString(db, "severity", params.Severity)
	db = bizhelper.ExactQueryString(db, "status", params.Status)
	db = filterHTTPFlowByMITMExtractAggregateRows(db, params.GetMitmExtractAggregateFilterRows())

	return db
}

func QuickSearchHTTPFlowCount(token string) int {
	db := consts.GetGormProjectDatabase()
	var count int
	db.Model(&schema.HTTPFlow{}).Where(
		"(request like ?) OR (response like ?) OR (url like ?)",
		"%"+token+"%",
		"%"+token+"%",
		"%"+token+"%",
	).Count(&count)
	return count
}

func QuickSearchMITMHTTPFlowCount(token string) int {
	db := consts.GetGormProjectDatabase()
	var count int
	db.Model(&schema.HTTPFlow{}).Where(
		"(request like ?) OR (response like ?) OR (url like ?)",
		"%"+token+"%",
		"%"+token+"%",
		"%"+token+"%",
	).Where("source_type = ?", "mitm").Count(&count)
	return count
}

func CountHTTPFlowByRuntimeID(db *gorm.DB, runtimeId string) int {
	var count int
	db.Model(&schema.HTTPFlow{}).Where("runtime_id = ?", runtimeId).Count(&count)
	return count
}

// BuildHTTPFlowQuery 构建带有过滤条件的查询
func BuildHTTPFlowQuery(db *gorm.DB, params *ypb.QueryHTTPFlowRequest) *gorm.DB {
	// 应用所有过滤条件
	if params == nil {
		params = &ypb.QueryHTTPFlowRequest{}
	}

	if !params.GetFull() || params.GetExcludeRequestRaw() || params.GetExcludeResponseRaw() {
		extraSelectField := ""
		if params.GetWithPayload() || params.GetFull() {
			extraSelectField = "payload,"
		}
		inlineMax := consts.GetHTTPFlowListInlineMaxContentLength()
		var responseSelectFields string
		var requestSelectFields string
		if inlineMax == 0 {
			responseSelectFields = `
-- list-inline budget 0: never return response bytes on list queries.
0 as is_response_oversize,
'' as response,`
			requestSelectFields = `
-- list-inline budget 0: never return request bytes on list queries.
0 as is_request_oversize,
'' as request,`
		} else {
			responseSelectFields = fmt.Sprintf(`
-- list-inline budget: omit packets larger than %d bytes.
LENGTH(response) > %d as is_response_oversize,
CASE WHEN LENGTH(response) > %d THEN '' ELSE response END as response,`, inlineMax, inlineMax, inlineMax)
			requestSelectFields = fmt.Sprintf(`
-- list-inline budget: omit packets larger than %d bytes.
(is_too_large_request OR LENGTH(request) > %d) as is_request_oversize,
CASE WHEN (is_too_large_request OR LENGTH(request) > %d) THEN '' ELSE request END as request,`, inlineMax, inlineMax, inlineMax)
		}
		// 只查询部分字段，主要是为了处理大的 response 和 request 的情况，同时告诉用户
		// list packet bytes follow YAKIT_HTTPFLOW_LIST_INLINE_MAX_CONTENT_LENGTH (0–500K)
		db = db.Select(fmt.Sprintf(`id,created_at,updated_at,hidden_index,%s -- basic gorm fields
body_length, -- handle body length should be careful, if it's big, no return response
request_length, -- request body length

-- metainfo
is_http_s, -- legacy
no_fix_content_length, hash,url, path, method,
content_type, status_code, source_type,
get_params_total, post_params_total, cookie_params_total,
ip_address, remote_addr, ip_integer,
tags, is_websocket, websocket_hash, runtime_id, from_plugin,
process_name,
is_read_too_slow_response, html_title,
issue_type, severity, status, status_reason,

%s

-- is request too large (body spilled to file)
is_too_large_request,
too_large_request_header_file, too_large_request_body_file,

%s

-- is response too large
is_too_large_response, 
too_large_response_header_file, too_large_response_body_file, duration
`, extraSelectField, requestSelectFields, responseSelectFields))
	}

	if params.Pagination == nil {
		params.Pagination = &ypb.Paging{
			Page:    1,
			Limit:   30,
			OrderBy: "updated_at",
			Order:   "desc",
		}
	}

	p := params.Pagination
	if p.OrderBy == "" {
		p.OrderBy = "id" // 如果 没有设置 orderby 则以ID排序
	}

	db = bizhelper.QueryOrder(db, p.OrderBy, p.Order)

	db = FilterHTTPFlow(db, params)

	return db
}

func QueryHTTPFlow(db *gorm.DB, params *ypb.QueryHTTPFlowRequest) (paging *bizhelper.Paginator, httpflows []*schema.HTTPFlow, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Error(r)
			utils.PrintCurrentGoroutineRuntimeStack()
		}
	}()
	queryDB := BuildHTTPFlowQuery(db.Model(&schema.HTTPFlow{}), params)

	return SelectHTTPFlowFromDB(queryDB, params)
}

func SelectHTTPFlowFromDB(queryDB *gorm.DB, params *ypb.QueryHTTPFlowRequest) (paging *bizhelper.Paginator, httpflows []*schema.HTTPFlow, err error) {
	var limitFlows []*schema.HTTPFlow

	if params.OffsetId > 0 {
		offsetDB := queryDB
		if params.Pagination.Order == "desc" {
			offsetDB = offsetDB.Where("id < ?", params.OffsetId)
		} else {
			offsetDB = offsetDB.Where("id > ?", params.OffsetId)
		}
		dataQueryStartedAt := time.Now()
		if err := offsetDB.Limit(int(params.Pagination.Limit)).Offset(0).Scan(&limitFlows).Error; err != nil {
			return nil, nil, utils.Errorf("query HTTP flows by offset failed: %s", err)
		}
		dataQueryDuration := time.Since(dataQueryStartedAt)
		var total int
		var countQueryDuration time.Duration
		if !params.GetSkipTotal() {
			countQueryStartedAt := time.Now()
			queryDB = queryDB.Count(&total)
			countQueryDuration = time.Since(countQueryStartedAt)
		}
		paging = &bizhelper.Paginator{
			TotalRecord:        total,
			Page:               int(params.Pagination.Page),
			Limit:              int(params.Pagination.Limit),
			CountQueryDuration: countQueryDuration,
			DataQueryDuration:  dataQueryDuration,
			CountExecuted:      !params.GetSkipTotal(),
		}
	} else {
		paging, queryDB = bizhelper.NewPagination(&bizhelper.Param{
			DB:                 queryDB,
			Page:               int(params.Pagination.Page),
			Limit:              int(params.Pagination.Limit),
			SkipCount:          params.GetSkipTotal(),
			DisableTransaction: true,
		}, &limitFlows)
	}

	if queryDB.Error != nil {
		return nil, nil, utils.Errorf("paging failed: %s", queryDB.Error)
	}

	return paging, limitFlows, nil
}

type HTTPFlowUrl struct {
	Url string `json:"url"`
}

func YieldHTTPUrl(db *gorm.DB, ctx context.Context) chan *HTTPFlowUrl {
	return bizhelper.YieldModel[*HTTPFlowUrl](ctx, db)
}

func YieldHTTPFlows(db *gorm.DB, ctx context.Context) chan *schema.HTTPFlow {
	return YieldHTTPFlowsEx(db, ctx, nil)
}

func YieldHTTPFlowsEx(db *gorm.DB, ctx context.Context, countCallback func(int)) chan *schema.HTTPFlow {
	return bizhelper.YieldModel[*schema.HTTPFlow](ctx, db, bizhelper.WithYieldModel_CountCallback(countCallback))
}

// YieldHTTPFlowsByFilter 根据过滤条件流式返回HTTPFlow
// 如果filter为nil，则返回所有流量
func YieldHTTPFlowsByFilter(db *gorm.DB, ctx context.Context, filter *ypb.QueryHTTPFlowRequest) chan *schema.HTTPFlow {
	query := FilterHTTPFlow(db, filter)
	return YieldHTTPFlows(query, ctx)
}

const (
	HTTPFLOW_TAG        = "HTTPFLOW_TAG"
	HTTPFLOW_STATUSCODE = "HTTPFLOW_STATUSCODE"
)

/*func HTTPFlowStatusCode(refreshRequest bool) (req []*TagAndStatusCode, err error) {
	var db = consts.GetGormProjectDatabase()
	if db == nil {
		log.Error("cannot found database config")
		return nil, utils.Error("empty database")
	}
	if !refreshRequest {
		value := GetKey(db, HTTPFLOW_STATUSCODE)
		if value != "" {
			var statusCode []*TagAndStatusCode
			_ = json.Unmarshal([]byte(value), &statusCode)
			if len(statusCode) > 0 {
				return statusCode, nil
			}
		}
	}

	// log.Info("start to execute updating tags")
	db = db.Raw(`SELECT count(*) as count, status_code as value FROM http_flows GROUP BY status_code order by count desc;`)
	rows, err := db.Rows()
	if err != nil {
		return nil, utils.Errorf("rows failed: %s", err)
	}

	var statusCode = make([]*TagAndStatusCode, 0)
	for rows.Next() {
		var codeName string
		var count int
		err = rows.Scan(&count, &codeName)
		if err != nil {
			log.Errorf("scan code stats failed: %s", err)
			continue
		}
		statusCode = append(statusCode, &TagAndStatusCode{
			Value: codeName,
			Count: count,
		})
	}

	raw, _ := json.Marshal(statusCode)
	if len(raw) > 0 {
		log.Infof("start to cache statusCode[%v]", len(raw))
		SetKey(consts.GetGormProfileDatabase(), HTTPFLOW_STATUSCODE, string(raw))
	}
	return statusCode, nil
}*/

func accumulateHTTPFlowTagField(rawTags string, tagCounts map[string]int) {
	for _, tag := range strings.Split(rawTags, "|") {
		tag = strings.TrimSpace(tag)
		if tag != "" && !strings.HasPrefix(tag, schema.COLORPREFIX) {
			tagCounts[tag]++
		}
	}
}

// HTTPFlowTags 从内存缓存统计 tag。
// refreshRequest 为历史兼容参数，当前未使用。
func HTTPFlowTags(refreshRequest bool) ([]*TagAndStatusCode, error) {
	_ = refreshRequest
	tagCounts := make(map[string]int)
	for _, v := range model.GlobalHTTPFlowCache.GetAll() {
		if v == nil {
			continue
		}
		accumulateHTTPFlowTagField(v.Tags, tagCounts)
	}
	return HTTPFlowTagsFromCounts(tagCounts), nil
}

// QueryHTTPFlowTags 从项目库全量统计 tag。
func QueryHTTPFlowTags() ([]*TagAndStatusCode, error) {
	return QueryHTTPFlowTagsWithDB(consts.GetGormProjectDatabase())
}

func QueryHTTPFlowTagsWithDB(db *gorm.DB) ([]*TagAndStatusCode, error) {
	if db == nil {
		return nil, utils.Error("project database is nil")
	}
	tagCounts := make(map[string]int)
	rows, err := db.Model(&schema.HTTPFlow{}).
		Select("tags").
		Where("tags IS NOT NULL AND tags != ''").
		Rows()
	if err != nil {
		return nil, utils.Errorf("query HTTP flow tags failed: %s", err)
	}
	defer rows.Close()

	for rows.Next() {
		var rawTags string
		if err := rows.Scan(&rawTags); err != nil {
			return nil, utils.Errorf("scan HTTP flow tags failed: %s", err)
		}
		accumulateHTTPFlowTagField(rawTags, tagCounts)
	}
	if err := rows.Err(); err != nil {
		return nil, utils.Errorf("iterate HTTP flow tags failed: %s", err)
	}
	return HTTPFlowTagsFromCounts(tagCounts), nil
}

func HTTPFlowSuffixes() ([]*TagAndStatusCode, error) {
	return HTTPFlowSuffixesWithDB(consts.GetGormProjectDatabase())
}

func HTTPFlowSuffixesWithDB(db *gorm.DB) ([]*TagAndStatusCode, error) {
	if db == nil {
		return nil, utils.Error("project database is nil")
	}
	rows, err := db.Model(&schema.HTTPFlow{}).
		Select("path_suffix, COUNT(*) AS total").
		Where("path_suffix IS NOT NULL AND path_suffix != ''").
		Group("path_suffix").
		Rows()
	if err != nil {
		return nil, utils.Errorf("query HTTP flow suffixes failed: %s", err)
	}
	defer rows.Close()

	suffixes := make([]*TagAndStatusCode, 0)
	for rows.Next() {
		var suffix string
		var count int
		if err := rows.Scan(&suffix, &count); err != nil {
			return nil, utils.Errorf("scan HTTP flow suffixes failed: %s", err)
		}
		suffix = strings.TrimSpace(suffix)
		if suffix == "" {
			continue
		}
		suffixes = append(suffixes, &TagAndStatusCode{Value: suffix, Count: count})
	}
	if err := rows.Err(); err != nil {
		return nil, utils.Errorf("iterate HTTP flow suffixes failed: %s", err)
	}
	return suffixes, nil
}

func QueryWebsocketFlowsByHTTPFlowHash(db *gorm.DB, req *ypb.DeleteHTTPFlowRequest) *gorm.DB {
	db = db.Model(&schema.HTTPFlow{})

	if len(req.GetId()) > 0 {
		db = db.Or("false")
		db = bizhelper.ExactQueryInt64ArrayOr(db, "id", req.GetId())
	}

	if req.GetFilter() != nil {
		db = FilterHTTPFlow(db, req.GetFilter())
	}

	if req.GetURLPrefix() != "" {
		db = bizhelper.FuzzQueryLike(db, "url", req.GetURLPrefix())
	}
	if len(req.GetURLPrefixBatch()) > 0 {
		db = bizhelper.FuzzQueryStringArrayOrLike(db, "url", req.GetURLPrefixBatch())
	}
	if req.GetItemHash() != nil {
		db = bizhelper.ExactQueryStringArrayOr(db, "hash", req.GetItemHash())
		db = db.Where("true")
	}
	return db
}

func ExportHTTPFlow(db *gorm.DB, params *ypb.ExportHTTPFlowsRequest) (paging *bizhelper.Paginator, ret []*schema.HTTPFlow, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Error(r)
			utils.PrintCurrentGoroutineRuntimeStack()
		}
	}()
	queryParams := params.ExportWhere
	queryParams.IncludeId = params.Ids

	db = db.Model(&schema.HTTPFlow{})
	// overwrite Select Field, fix payloads
	for i, field := range params.FieldName {
		if field != "payloads" {
			continue
		}
		queryParams.WithPayload = true
		params.FieldName[i] = "payload"
	}

	queryDB := BuildHTTPFlowQuery(db, queryParams).Select(params.FieldName)
	return SelectHTTPFlowFromDB(queryDB, queryParams)
}

func HTTPFlowToOnline(db *gorm.DB, hash []string) error {
	db = db.Model(&schema.HTTPFlow{})
	db = bizhelper.ExactOrQueryStringArrayOr(db, "hash", hash)
	db = db.Update(map[string]interface{}{"upload_online": true})
	if db.Error != nil {
		return utils.Errorf("HTTPFlowToOnline failed %s", db.Error)
	}
	return nil
}

func QueryHTTPFlowsProcessNames(db *gorm.DB, params *ypb.QueryHTTPFlowRequest) ([]string, error) {
	var processNames []sql.NullString
	db = db.Model(&schema.HTTPFlow{})
	db = FilterHTTPFlow(db, params)
	db = db.Where("process_name != '' and process_name IS NOT NULL")
	if db := db.Pluck("DISTINCT(`process_name`)", &processNames); db.Error != nil {
		return nil, db.Error
	}
	return lo.FilterMap(processNames, func(item sql.NullString, _ int) (string, bool) {
		s := item.String
		return s, s != "" && item.Valid
	}), nil
}
