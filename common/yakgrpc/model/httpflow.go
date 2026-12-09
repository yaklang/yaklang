package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/samber/lo"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/domainextractor"
	"github.com/yaklang/yaklang/common/jsonextractor"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/mutate"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

var (
	GlobalHTTPFlowCache = utils.NewTTLCache[*ypb.HTTPFlow](10 * time.Minute)
	cacheMu             = new(sync.RWMutex)
)

func utf8safe(i string) string {
	return utils.EscapeInvalidUTF8Byte([]byte(i))
}

func SetHTTPFlowCacheGRPCModel(f *schema.HTTPFlow, full bool, m *ypb.HTTPFlow) {
	if f == nil {
		return
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	GlobalHTTPFlowCache.Set(f.CalcCacheHash(full), m)
}

func UpdateHTTPFlowCacheTags(f *schema.HTTPFlow) {
	if f == nil {
		return
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	for _, full := range []bool{false, true} {
		key := f.CalcCacheHash(full)
		if flow, ok := GlobalHTTPFlowCache.Get(key); ok && flow != nil {
			next := *flow
			next.Tags = utf8safe(f.Tags)
			GlobalHTTPFlowCache.Set(key, &next)
		}
	}
}

func DeleteHTTPFlowCacheGRPCModel(f *schema.HTTPFlow) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	// delete both full and not full cache
	GlobalHTTPFlowCache.Delete(f.CalcCacheHash(false))
	GlobalHTTPFlowCache.Delete(f.CalcCacheHash(true))
}

func DropHTTPFlowCacheGRPCModelByFlow() {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	GlobalHTTPFlowCache.DeleteAll()
}

func getCacheHTTPFlowGRPCModel(f *schema.HTTPFlow, full bool) *ypb.HTTPFlow {
	if f == nil {
		return nil
	}
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	v, ok := GlobalHTTPFlowCache.Get(f.CalcCacheHash(full))
	if !ok {
		return nil
	}
	// List SQL blanks request/response when they exceed the inline budget, but
	// the cache key is only ID + content hash. Reject a hit whose packet
	// presence does not match the row that was just loaded.
	if !full && listCachePayloadMismatch(f, v) {
		return nil
	}
	return v
}

func listCachePayloadMismatch(f *schema.HTTPFlow, cached *ypb.HTTPFlow) bool {
	if cached == nil {
		return true
	}
	return (f.Request != "") != (len(cached.Request) > 0) || (f.Response != "") != (len(cached.Response) > 0)
}

func FromHTTPFlowGRPCModel(f *ypb.HTTPFlow) (*schema.HTTPFlow, error) {
	if f == nil {
		return nil, fmt.Errorf("input HTTPFlow is nil")
	}

	flow := &schema.HTTPFlow{
		Model: gorm.Model{
			ID:        uint(f.Id),
			CreatedAt: time.Unix(f.CreatedAt, 0),
			UpdatedAt: time.Unix(f.UpdatedAt, 0),
		},
		HiddenIndex:                f.HiddenIndex,
		NoFixContentLength:         f.NoFixContentLength,
		Hash:                       f.Hash,
		IsHTTPS:                    f.IsHTTPS,
		Url:                        f.Url,
		Path:                       f.Path,
		Method:                     f.Method,
		RequestLength:              f.RequestLength,
		BodyLength:                 f.BodyLength,
		ContentType:                f.ContentType,
		StatusCode:                 f.StatusCode,
		SourceType:                 f.SourceType,
		Duration:                   f.DurationMs * int64(time.Millisecond),
		GetParamsTotal:             int(f.GetParamsTotal),
		PostParamsTotal:            int(f.PostParamsTotal),
		CookieParamsTotal:          int(f.CookieParamsTotal),
		IPAddress:                  f.IPAddress,
		RemoteAddr:                 f.HostPort,
		Tags:                       f.Tags,
		Payload:                    strings.Join(f.Payloads, ","),
		IsWebsocket:                f.IsWebsocket,
		WebsocketHash:              f.WebsocketHash,
		FromPlugin:                 f.FromPlugin,
		PathSuffix:                 f.PathSuffix,
		IsTooLargeResponse:         f.IsTooLargeResponse,
		IsReadTooSlowResponse:      f.IsReadTooSlowResponse,
		TooLargeResponseBodyFile:   string(f.TooLargeResponseBodyFile),
		TooLargeResponseHeaderFile: string(f.TooLargeResponseHeaderFile),
		IsTooLargeRequest:          f.IsTooLargeRequest,
		TooLargeRequestBodyFile:    string(f.TooLargeRequestBodyFile),
		TooLargeRequestHeaderFile:  string(f.TooLargeRequestHeaderFile),
		IsRequestOversize:          f.IsRequestOversize || f.IsTooLargeRequest,
	}

	flow.Response = strconv.Quote(string(f.Response))
	flow.Request = strconv.Quote(string(f.Request))

	return flow, nil
}

func ToHTTPFlowGRPCModel(f *schema.HTTPFlow, full bool) (*ypb.HTTPFlow, error) {
	return toHTTPFlowGRPCModel(f, full)
}

// ToHTTPFlowGRPCModelWithoutResponseRaw keeps list metadata while omitting the
// raw response and response-header expansion. Projected rows bypass the
// canonical cache so a live list cannot retain every response for ten minutes.
func ToHTTPFlowGRPCModelWithoutResponseRaw(f *schema.HTTPFlow, full bool) (*ypb.HTTPFlow, error) {
	return buildHTTPFlowGRPCModel(f, full, false, false, true)
}

// ToHTTPFlowGRPCModelWithListProjection omits packet bytes that a list caller
// explicitly does not need. Detail RPCs continue to use the canonical model.
func ToHTTPFlowGRPCModelWithListProjection(f *schema.HTTPFlow, full, excludeRequestRaw, excludeResponseRaw bool) (*ypb.HTTPFlow, error) {
	return buildHTTPFlowGRPCModel(f, full, false, excludeRequestRaw, excludeResponseRaw)
}

func ToHTTPFlowGRPCModelFull(f *schema.HTTPFlow) (*ypb.HTTPFlow, error) {
	return toHTTPFlowGRPCModel(f, true)
}

func toHTTPFlowGRPCModel(f *schema.HTTPFlow, full bool) (*ypb.HTTPFlow, error) {
	return buildHTTPFlowGRPCModel(f, full, true, false, false)
}

var httpFlowShortEscapes = [256]byte{
	'"': '"', '\\': '\\', 'a': '\a', 'b': '\b', 'f': '\f',
	'n': '\n', 'r': '\r', 't': '\t', 'v': '\v',
}

// Decode the double-quoted TEXT used by HTTPFlow into the owned protobuf
// buffer. Copy long literal spans together and use strconv for dense escapes
// and legacy quoting forms.
func decodeHTTPFlowPacket(quoted string) ([]byte, error) {
	if len(quoted) < 2 || quoted[0] != '"' || quoted[len(quoted)-1] != '"' ||
		strings.Count(quoted, "\\") > len(quoted)/5 || !utf8.ValidString(quoted) {
		decoded, err := strconv.Unquote(quoted)
		return []byte(decoded), err
	}
	text := quoted[1 : len(quoted)-1]
	if strings.IndexByte(text, '\n') >= 0 {
		return nil, strconv.ErrSyntax
	}
	packet := make([]byte, 0, len(text))
	for {
		literal, _, escaped := strings.Cut(text, "\\")
		if strings.IndexByte(literal, '"') >= 0 {
			return nil, strconv.ErrSyntax
		}
		packet = append(packet, literal...)
		if !escaped {
			break
		}
		text = text[len(literal):]
		if len(text) > 1 {
			if value := httpFlowShortEscapes[text[1]]; value != 0 {
				packet = append(packet, value)
				text = text[2:]
				continue
			}
		}
		value, multibyte, tail, err := strconv.UnquoteChar(text, '"')
		if err != nil {
			return nil, err
		}
		if multibyte {
			packet = utf8.AppendRune(packet, value)
		} else {
			packet = append(packet, byte(value))
		}
		text = tail
	}
	// An unusually long escape can still leave excess capacity in the buffer.
	if len(packet) < cap(packet)/2 {
		return bytes.Clone(packet), nil
	}
	return packet, nil
}

func buildHTTPFlowGRPCModel(f *schema.HTTPFlow, full, useCache, excludeRequestRaw, excludeResponseRaw bool) (*ypb.HTTPFlow, error) {
	if useCache {
		if flow := getCacheHTTPFlowGRPCModel(f, full); flow != nil {
			return flow, nil
		}
	}
	if f == nil {
		return nil, nil
	}
	if (excludeRequestRaw || excludeResponseRaw) && full {
		// Full controls expensive detail fields. A response-raw projection is a
		// list contract, so never perform full response extraction accidentally.
		full = false
	}
	flow := &ypb.HTTPFlow{
		FromPlugin:                 f.FromPlugin,
		HiddenIndex:                f.HiddenIndex,
		Id:                         uint64(f.ID),
		IsHTTPS:                    f.IsHTTPS,
		Url:                        utf8safe(f.Url),
		SourceType:                 utf8safe(f.SourceType),
		Path:                       utf8safe(f.Path),
		Method:                     utf8safe(f.Method),
		RequestLength:              f.RequestLength,
		BodyLength:                 f.BodyLength,
		ContentType:                utf8safe(f.ContentType),
		StatusCode:                 f.StatusCode,
		GetParamsTotal:             int64(f.GetParamsTotal),
		PostParamsTotal:            int64(f.PostParamsTotal),
		UpdatedAt:                  f.UpdatedAt.Unix(),
		CreatedAt:                  f.CreatedAt.Unix(),
		HostPort:                   utf8safe(f.RemoteAddr),
		IPAddress:                  utf8safe(f.IPAddress),
		Tags:                       utf8safe(f.Tags),
		NoFixContentLength:         f.NoFixContentLength,
		IsWebsocket:                f.IsWebsocket,
		WebsocketHash:              f.WebsocketHash,
		IsTooLargeResponse:         f.IsTooLargeResponse,
		IsReadTooSlowResponse:      f.IsReadTooSlowResponse,
		TooLargeResponseBodyFile:   utf8safe(f.TooLargeResponseBodyFile),
		TooLargeResponseHeaderFile: utf8safe(f.TooLargeResponseHeaderFile),
		IsTooLargeRequest:          f.IsTooLargeRequest,
		TooLargeRequestBodyFile:    utf8safe(f.TooLargeRequestBodyFile),
		TooLargeRequestHeaderFile:  utf8safe(f.TooLargeRequestHeaderFile),
		IsRequestOversize:          f.IsRequestOversize || f.IsTooLargeRequest,
		DurationMs:                 f.Duration / int64(time.Millisecond),
		PathSuffix:                 utf8safe(f.PathSuffix),
		Payloads: lo.Map(strings.Split(f.Payload, ","), func(i string, _ int) string {
			return utf8safe(i)
		}),
		Host:         f.Host,
		IssueType:    f.IssueType,
		Severity:     f.Severity,
		Status:       f.Status,
		StatusReason: f.StatusReason,
	}

	// Fill MultipartFiles for multipart-spilled requests so the frontend can
	// render a per-file download dropdown. The manifest lives next to the
	// 0-byte body placeholder in the sidecar directory.
	if mpFiles := loadFlowMultipartFiles(f); len(mpFiles) > 0 {
		flow.MultipartFiles = mpFiles
	}
	// 设置 title
	unquotedResponse, unquotedRequest := []byte{}, []byte{}
	var err error
	if f.Response != "" {
		unquotedResponse, err = decodeHTTPFlowPacket(f.Response)
		if err != nil {
			log.Errorf("unquoted response failed: %s", err)
			fmt.Println(f.Response)
			unquotedResponse = []byte(f.Response)
		}
	}
	if f.HtmlTitle.Valid {
		flow.HtmlTitle = utf8safe(f.HtmlTitle.String)
	} else {
		flow.HtmlTitle = utf8safe(schema.ExtractHTTPFlowHTMLTitleBytes(unquotedResponse))
	}

	if f.UpdatedAt.IsZero() {
		flow.UpdatedAt = time.Now().Unix()
		flow.CreatedAt = time.Now().Unix()
	}
	if f.Hash == "" {
		flow.Hash = utf8safe(f.CalcHash())
	} else {
		flow.Hash = f.Hash
	}
	host, port, _ := utils.ParseStringToHostPort(flow.Url)
	flow.HostPort = utf8safe(utils.HostPort(host, port))
	if f.Host == "" {
		flow.Host = host
	}

	flow.BodySizeVerbose = utf8safe(utils.ByteSize(uint64(flow.BodyLength)))

	if f.Request != "" {
		unquotedRequest, err = decodeHTTPFlowPacket(f.Request)
		if err != nil {
			unquotedRequest = []byte(f.Request)
			log.Errorf("unquoted request failed: %s\n%s", err, f.Request)
		}
	}

	// 只有在 RequestLength 为 0 且能获取到 request 内容时才重新计算
	// 如果只选择了 request_length 字段而没有选择 request 字段，应该使用数据库中的值
	if flow.RequestLength == 0 && len(unquotedRequest) > 0 {
		flow.RequestLength = int64(len(unquotedRequest))
	}
	// RequestSizeVerbose 使用 RequestLength 计算，与 BodySizeVerbose 风格统一
	flow.RequestSizeVerbose = utf8safe(utils.ByteSize(uint64(flow.RequestLength)))

	requireRequest := !excludeRequestRaw && (full || (!f.IsRequestOversize && !f.IsTooLargeRequest))
	requireResponse := !excludeResponseRaw && (full || !f.IsResponseOversize)
	inlineMax := consts.GetHTTPFlowListInlineMaxContentLength()
	inlineRequest := excludeRequestRaw && len(unquotedRequest) > 0 && uint64(len(unquotedRequest)) <= inlineMax
	inlineResponse := excludeResponseRaw && len(unquotedResponse) > 0 && uint64(len(unquotedResponse)) <= inlineMax
	isStandardRequest := !flow.NoFixContentLength

	var requestBody []byte
	if requireRequest {
		// return request:
		// 1. request is not required (!full)
		// 2. not a large request
		// 3. request is not oversize
		flow.Request = unquotedRequest
		if isStandardRequest && len(flow.Request) > 0 {
			// unfix request:
			var requestURI string
			_, requestBody = lowhttp.SplitHTTPHeadersAndBodyFromPacketViewEx(flow.Request, func(method string, requestUri string, proto string) error {
				requestURI = requestUri
				return nil
			}, func(line string) {
				k, v := lowhttp.SplitHTTPHeader(line)
				flow.RequestHeader = append(flow.RequestHeader, &ypb.HTTPHeader{
					Header: utf8safe(utils.ParseStringToVisible(k)),
					Value:  utf8safe(utils.ParseStringToVisible(v)),
				})
			})
			if flow.Path == "" {
				flow.Path = utf8safe(requestURI)
			}

			fReq, _ := mutate.NewFuzzHTTPRequest(flow.Request, mutate.OptHTTPS(flow.IsHTTPS))
			const maxParams = 150
			var index int
			// 限制 AutoTemplate 的总大小，防止数据膨胀
			// 例如：150 个参数 × 1MB = 150MB
			// 限制总大小为 20MB
			const maxAutoTemplateTotalSize = 20 * 1024 * 1024 // 20MB 总限制
			var autoTemplateTotalSize int

			if fReq != nil {
				for _, r := range fReq.GetCommonParams() {
					if index >= maxParams {
						break
					}
					fParam := &ypb.FuzzableParam{
						Position:  utf8safe(r.PositionVerbose()),
						ParamName: utf8safe(utils.ParseStringToVisible(r.Name())),
						IsHTTPS:   flow.IsHTTPS,
					}

					if full {
						// 详情模式，生成 AutoTemplate（但限制总大小）
						// 只有当前总大小未超限时才生成
						shouldGenerateAutoTemplate := autoTemplateTotalSize < maxAutoTemplateTotalSize
						fParam = FuzzParamsToGRPCFuzzableParam(r, flow.IsHTTPS, shouldGenerateAutoTemplate)

						// 累加实际生成的 AutoTemplate 大小
						if len(fParam.AutoTemplate) > 0 {
							autoTemplateTotalSize += len(fParam.AutoTemplate)
						}
					}
					fParam.ParamName = utf8safe(fParam.ParamName)
					if r.IsGetParams() {
						flow.GetParams = append(flow.GetParams, fParam)
					}
					if r.IsPostParams() {
						flow.PostParams = append(flow.PostParams, fParam)
					}
					if r.IsCookieParams() {
						flow.CookieParams = append(flow.CookieParams, fParam)
					}
					index++
				}

				flow.GetParamsTotal = int64(len(flow.GetParams))
				flow.PostParamsTotal = int64(len(flow.PostParams))
				flow.CookieParamsTotal = int64(len(flow.CookieParams))
			}
		}
	} else if inlineRequest {
		flow.Request = unquotedRequest
	}

	var responseBody []byte
	if requireResponse {
		flow.Response = unquotedResponse
		flow.DisableRenderStyles = len(flow.Response) > 2*1000*1000
		if isStandardRequest && len(flow.Response) > 0 {
			_, responseBody = lowhttp.SplitHTTPHeadersAndBodyFromPacketView(flow.Response, func(line string) {
				k, v := lowhttp.SplitHTTPHeader(line)
				flow.ResponseHeader = append(flow.ResponseHeader, &ypb.HTTPHeader{
					Header: utf8safe(utils.ParseStringToVisible(k)),
					Value:  utf8safe(utils.ParseStringToVisible(v)),
				})
			})
		}
	} else if inlineResponse {
		flow.Response = unquotedResponse
	}

	// 这里用来标记一下，UTF8 支持情况，要根据情况提供给用户合理 body 建议处理方案
	if requireRequest {
		flow.InvalidForUTF8Request = !utf8.Valid(unquotedRequest)
		if flow.InvalidForUTF8Request {
			flow.RawRequestBodyBase64 = codec.EncodeBase64(requestBody)
			// 这里需要修复请求，这是为了解决Content-Type与body中boundary不一致的问题
			fixReq := lowhttp.FixHTTPRequest(flow.Request)
			// first step try auto unzip
			fixReq = lowhttp.FastAutoUnzipPacketEncoding(fixReq)
			// second step try to fix invalid UTF-8
			fixReq = lowhttp.ConvertHTTPRequestToFuzzTag(fixReq)
			flow.SafeHTTPRequest = utils.EscapeInvalidUTF8Byte(fixReq)
		}
	}

	if requireResponse {
		flow.InvalidForUTF8Response = !utf8.Valid(unquotedResponse)
		if flow.InvalidForUTF8Response {
			flow.RawResponseBodyBase64 = codec.EncodeBase64(responseBody)
		}
	}

	// 提取数据 - 完整详细的数据的时候，才应该提取
	if full {
		domains, rootDomains := domainextractor.ExtractDomainsEx(string(flow.Response))
		var jsonObjects []string
		if !utils.MatchAnyOfSubString(strings.ToLower(f.ContentType), "json") {
			if len(flow.Response) > 200*1000 {
				jsonObjects = jsonextractor.ExtractStandardJSON(string(flow.Response[:200*1000]))
			} else {
				jsonObjects = jsonextractor.ExtractStandardJSON(string(flow.Response))
			}
		}
		flow.Domains = make([]string, len(domains))
		for i, d := range domains {
			flow.Domains[i] = utf8safe(d)
		}
		flow.RootDomains = make([]string, len(rootDomains))
		for i, d := range rootDomains {
			flow.RootDomains[i] = utf8safe(d)
		}
		for _, j := range jsonObjects {
			if j == "" || j == "&&" || j == "{}" {
				continue
			}

			if !utf8.ValidString(j) {
				continue
			}
			if strings.HasPrefix(j, `{"":`) {
				continue
			}
			flow.JsonObjects = append(flow.JsonObjects, utf8safe(j))
		}
	}
	if useCache {
		SetHTTPFlowCacheGRPCModel(f, full, flow)
	}
	return flow, nil
}

func FuzzParamsToGRPCFuzzableParam(r *mutate.FuzzHTTPRequestParam, isHttps bool, generateAutoTemplate bool) *ypb.FuzzableParam {
	p := &ypb.FuzzableParam{
		Position:  utf8safe(r.PositionVerbose()),
		ParamName: utf8safe(r.Name()),
		IsHTTPS:   isHttps,
	}

	switch ret := r.Value().(type) {
	case []string:
		if len(ret) == 1 {
			p.OriginValue = []byte(ret[0])
		} else {
			p.OriginValue = utils.InterfaceToBytes(ret)
		}
	default:
		p.OriginValue = utils.InterfaceToBytes(ret)
	}

	if !generateAutoTemplate {
		return p
	}

	flag := utils.RandNumberStringBytes(6)
	res, err := r.FriendlyDisplay().Fuzz(flag).Results()
	if err != nil {
		return p
	}

	var raw []byte
	for _, r := range res {
		raw, err = utils.HttpDumpWithBody(r, true)
		if err != nil {
			continue
		}
	}

	if raw != nil {
		if bytes.Contains(raw, []byte(flag)) {
			p.AutoTemplate = bytes.ReplaceAll(raw, []byte(flag), []byte("{{randstr(10,10,1)}}"))
		} else if bytes.Contains(raw, []byte(codec.EncodeBase64(flag))) {
			p.AutoTemplate = bytes.ReplaceAll(raw, []byte(codec.EncodeBase64(flag)), []byte("{{base64({{randstr(10,10,1)}})}}"))
		}
	}
	return p
}

// modelMultipartSidecarDirFromBodyFile mirrors yakit.multipartSidecarDirFromBodyFile.
// For multipart spills the body file is the first spilled part file, so its
// parent directory is the sidecar.
func modelMultipartSidecarDirFromBodyFile(bodyFile string) string {
	if bodyFile == "" {
		return ""
	}
	return filepath.Dir(bodyFile)
}

// manifestJSONEntry mirrors yakit.manifestJSONEntry (on-disk manifest.json).
type manifestJSONEntry struct {
	PartIndex   int    `json:"partIndex"`
	FieldName   string `json:"fieldName"`
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	File        string `json:"file"`
}

// loadFlowMultipartFiles reads the sidecar manifest.json for a multipart-
// spilled request and converts it to gRPC MultipartFileInfo entries for the
// frontend dropdown. Returns nil when the flow is not a multipart spill or the
// manifest is absent.
func loadFlowMultipartFiles(f *schema.HTTPFlow) []*ypb.MultipartFileInfo {
	if f == nil || !f.IsTooLargeRequest || f.TooLargeRequestBodyFile == "" {
		return nil
	}
	dir := modelMultipartSidecarDirFromBodyFile(f.TooLargeRequestBodyFile)
	// manifest.json is the authoritative multipart discriminator. Current
	// Editor-safe flows store file resource tags, while older flows may store
	// [[yakit: multipart file spilled...]] markers; checking packet text
	// here would make one representation silently lose MultipartFiles metadata.
	// Flat spills have no adjacent manifest and naturally return nil below.
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil
	}
	var entries []manifestJSONEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		log.Errorf("load multipart manifest failed: %s", err)
		return nil
	}
	out := make([]*ypb.MultipartFileInfo, 0, len(entries))
	for _, e := range entries {
		// Ordinary form fields may also be externalized to keep a valid
		// multipart skeleton bounded. They remain part resources internally but
		// must not appear in the frontend's uploaded-file dropdown.
		if e.Filename == "" {
			continue
		}
		out = append(out, &ypb.MultipartFileInfo{
			PartIndex:   int32(e.PartIndex),
			FieldName:   utf8safe(e.FieldName),
			Filename:    utf8safe(e.Filename),
			ContentType: utf8safe(e.ContentType),
			Size:        e.Size,
			// Absolute on-disk path so the frontend can open it directly via
			// openABSFileLocated, mirroring the existing "view body" flow.
			FilePath: utf8safe(filepath.Join(dir, e.File)),
		})
	}
	return out
}
