package mutate

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/utils/chanx"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httpctx"
	utils2 "github.com/yaklang/yaklang/common/yak/httptpl/utils"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

var poolingList sync.Map

type RandomChunkedResultHandler func(id int, chunkRaw []byte, totalTime time.Duration, chunkSendTime time.Duration, isEnd bool)

const (
	httpPoolExtraInfoSSEUpdate    = "__yak_sse_update"
	httpPoolExtraInfoSSEStreamID  = "__yak_sse_stream_id"
	httpPoolExtraInfoSSEIndex     = "__yak_sse_index"
	httpPoolExtraInfoSSEHasHeader = "__yak_sse_has_header"
	httpPoolExtraInfoSSEFinal     = "__yak_sse_final"
	// httpPoolExtraInfoSSESpoolError marks an oversized SSE response whose disk
	// capture failed: the in-memory packet is a preview and no complete body file
	// was published.
	httpPoolExtraInfoSSESpoolError = "__yak_sse_spool_error"
)

// sseSpoolFile is the file handle used to spill an oversized SSE response to
// disk. It is an interface so tests can inject short writes and disk-full
// errors; production always writes through utils.OpenTempFile.
type sseSpoolFile interface {
	io.Writer
	io.Closer
	Name() string
	Sync() error
}

// sseSpoolOpenFile creates one spool file. Tests replace it to simulate a disk
// that fails after the capture already started.
var sseSpoolOpenFile = func(name string) (sseSpoolFile, error) {
	return utils.OpenTempFile(name)
}

// sseSpoolWriteAll writes data and reports a short write as an error: a spool
// file that did not take every byte cannot be published as a complete capture.
func sseSpoolWriteAll(f sseSpoolFile, data []byte) error {
	n, err := f.Write(data)
	if err != nil {
		return err
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	return nil
}

// sseSpoolUnavailableReason turns the first spool failure into an explicit
// marker that the captured body is a preview, not a complete response.
func sseSpoolUnavailableReason(err error) string {
	if err == nil {
		return "complete capture unavailable: spool files were not written"
	}
	return "complete capture unavailable: " + err.Error()
}

func httpPoolIsSSERequest(reqRaw []byte) bool {
	accept := lowhttp.GetHTTPPacketHeader(reqRaw, "Accept")
	for _, item := range strings.Split(accept, ",") {
		mediaType, params, err := mime.ParseMediaType(strings.TrimSpace(item))
		if err != nil || !strings.EqualFold(mediaType, "text/event-stream") {
			continue
		}
		if rawQ, ok := params["q"]; ok {
			q, err := strconv.ParseFloat(rawQ, 64)
			if err != nil || q <= 0 {
				continue
			}
		}
		return true
	}
	return false
}

func httpPoolIsSSEResponseHeader(respHeaderRaw []byte) (isSSE bool, isChunked bool) {
	isSSE = lowhttp.IsSSEContentTypeHeader(respHeaderRaw)
	for _, coding := range strings.Split(lowhttp.GetHTTPPacketHeader(respHeaderRaw, "Transfer-Encoding"), ",") {
		if strings.EqualFold(strings.TrimSpace(coding), "chunked") {
			isChunked = true
			break
		}
	}
	return
}

func httpPoolBuildSyntheticResponseHeader(respHeaderRaw []byte, bodyLen int) []byte {
	raw := strings.TrimRight(string(respHeaderRaw), "\r\n")
	if raw == "" {
		return []byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n", bodyLen))
	}
	lines := strings.Split(raw, "\r\n")
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[0])
	for _, line := range lines[1:] {
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "transfer-encoding:") || strings.HasPrefix(lower, "content-length:") {
			continue
		}
		out = append(out, line)
	}
	out = append(out, fmt.Sprintf("Content-Length: %d", bodyLen))
	return []byte(strings.Join(out, "\r\n") + "\r\n\r\n")
}

func httpPoolIsTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	return utils.MatchAnyOfSubString(strings.ToLower(err.Error()), "timeout", "i/o timeout", "context deadline exceeded")
}

func httpPoolIsAcceptableSSEError(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	if httpPoolIsTimeoutError(err) {
		return true
	}
	// When SSE connections are interrupted by deadlines, low-level chunked parsing may fail.
	// We still want to return the aggregated response as long as we captured some body bytes.
	return strings.Contains(lower, "chunked decoder error")
}

func httpPoolChunkedStreamDecode(ctx context.Context, r io.Reader, onData func([]byte)) error {
	br := bufio.NewReader(r)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line, err := br.ReadString('\n')
		if err != nil {
			return err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}
		sizeHex, _, _ := strings.Cut(line, ";")
		size, err := strconv.ParseInt(strings.TrimSpace(sizeHex), 16, 64)
		if err != nil {
			return err
		}
		if size == 0 {
			for {
				trailerLine, err := br.ReadString('\n')
				if err != nil {
					return err
				}
				if strings.TrimRight(trailerLine, "\r\n") == "" {
					return nil
				}
			}
		}

		// A peer controls the advertised chunk size. Read it in bounded blocks
		// instead of allocating the whole chunk at once.
		for remaining := size; remaining > 0; {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			blockSize := int64(32 * 1024)
			if remaining < blockSize {
				blockSize = remaining
			}
			buf := make([]byte, int(blockSize))
			_, err = io.ReadFull(br, buf)
			if err != nil {
				return err
			}
			onData(buf)
			remaining -= blockSize
		}

		crlf := make([]byte, 2)
		_, err = io.ReadFull(br, crlf)
		if err != nil {
			return err
		}
		if !bytes.Equal(crlf, []byte("\r\n")) {
			return fmt.Errorf("invalid chunk terminator %q", crlf)
		}
	}
}

func httpPoolRawStreamRead(ctx context.Context, r io.Reader, onData func([]byte)) error {
	buf := make([]byte, 32*1024)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, err := r.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			onData(chunk)
		}
		if err != nil {
			return err
		}
	}
}

type httpPoolConfig struct {
	Size                         int
	SizedWaitGroupInstance       *utils.SizedWaitGroup
	PerRequestTimeout            time.Duration
	DialTimeout                  time.Duration
	IsHttps                      bool
	IsGmTLS                      bool
	IsRandomJA3                  bool
	Host                         string
	Port                         int
	OverrideEnableSystemProxyEnv bool
	NoSystemProxy                bool
	Proxies                      []string
	UseRawMode                   bool
	RedirectTimes                int
	NoFollowRedirect             bool
	// NoFollowMetaRedirect             bool
	FollowJSRedirect                 bool
	PayloadsTable                    *sync.Map
	Ctx                              context.Context
	ForceFuzz                        bool
	ForceFuzzDangerous               bool
	ExtraFuzzOption                  []FuzzConfigOpt
	FuzzParams                       map[string][]string
	RequestCountLimiter              int
	NoFixContentLength               bool
	ExtraRegexpMutateCondition       []*RegexpMutateCondition
	ExtraRegexpMutateConditionGetter func() *RegexpMutateCondition
	DelayMinSeconds                  float64
	DelayMaxSeconds                  float64

	// beforeRequest
	// afterRequest
	HookBeforeRequest    func(https bool, originReq []byte, req []byte) []byte
	HookAfterRequest     func(https bool, originReq []byte, req []byte, originRsp []byte, rsp []byte) []byte
	MirrorHTTPFlow       func([]byte, []byte, map[string]string) map[string]string
	RetryHandler         func(https bool, retryCount int, req []byte, rsp []byte, retryFunc func(...[]byte))
	CustomFailureChecker func(https bool, req []byte, rsp []byte, fail func(string))
	MockHTTPRequest      func(https bool, url string, req []byte, mockResponse func(rsp interface{}))
	MutateHook           func([]byte) [][]byte

	// 请求来源
	Source string

	// 强制使用 h2
	ForceHttp2 bool

	// 重试
	RetryTimes           int
	RetryInStatusCode    []int
	RetryNotInStatusCode []int
	RetryWaitTime        float64
	RetryMaxWaitTime     float64

	// DNSServers
	DNSServers []string
	EtcHosts   map[string]string

	// RuntimeId
	RuntimeId string

	// batch
	BatchTarget string

	// with conn_pool
	WithConnPool bool
	ConnPool     *lowhttp.LowHttpConnPool

	EnableMaxContentLength bool
	MaxContentLength       int64

	DNSNoCache bool

	// 外部开关，用于控制暂停与继续
	ExternSwitch *utils.Switch

	// withPayloads 是否查询 payloads
	WithPayloads bool

	RandomSession bool // for cookie jar（保留选项，session 由 lowhttp.HTTP 在 session 为空时自动分配）

	DisableSession bool

	SaveHTTPFlow bool // 是否保存 HTTP 流量

	FromPlugin string

	SNI *string

	// Random Chunked
	EnableRandomChunked bool
	MinChunkedLength    int
	MaxChunkedLength    int
	MinChunkDelayTime   time.Duration
	MaxChunkDelayTime   time.Duration
	AutoDetectSSE       bool

	NoReadMultiResponse bool
}

// WithPoolOpt_DNSNoCache is not effective
func WithPoolOpt_DNSNoCache(b bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.DNSNoCache = b
		log.Warn("DNSNoCache is not effective")
	}
}

func WithPoolOpt_ExtraFuzzOptions(opts ...FuzzConfigOpt) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.ExtraFuzzOption = append(config.ExtraFuzzOption, opts...)
	}
}

func WithPoolOpt_BatchTarget(target any) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.BatchTarget = strings.TrimSpace(utils.InterfaceToString(target))
	}
}

func _httpPool_RequestCountLimiter(b int) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.RequestCountLimiter = b
	}
}

func _httpPool_NoSystemProxy(b bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.OverrideEnableSystemProxyEnv = true
		config.NoSystemProxy = b
	}
}

func _httpPool_DNSServers(i []string) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.DNSServers = i
	}
}

func _httpPool_EtcHosts(kv []*ypb.KVPair) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		if config.EtcHosts == nil {
			config.EtcHosts = make(map[string]string)
		}
		for _, i := range kv {
			config.EtcHosts[i.GetKey()] = i.GetValue()
		}
	}
}

func _httpPool_Retry(i int) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.RetryTimes = i
	}
}

func _httpPool_MaxContentLength(i int) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.EnableMaxContentLength = i > 0
		config.MaxContentLength = int64(i)
	}
}

func _httpPool_RetryWaitTime(i float64) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.RetryWaitTime = i
	}
}

func _httpPool_RetryMaxWaitTime(i float64) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.RetryMaxWaitTime = i
	}
}

func _httpPool_RetryInStatusCode(codes []int) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.RetryInStatusCode = codes
	}
}

func _httpPool_RetryNotInStatusCode(codes []int) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.RetryNotInStatusCode = codes
	}
}

func _hoopPool_SetHookCaller(
	before func(bool, []byte, []byte) []byte,
	after func(bool, []byte, []byte, []byte, []byte) []byte,
	extractor func([]byte, []byte, map[string]string) map[string]string,
	retryHandler func(bool, int, []byte, []byte, func(...[]byte)),
	customFailureChecker func(bool, []byte, []byte, func(string)),
	mockHTTPRequest func(bool, string, []byte, func(interface{})),
) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.HookBeforeRequest = before
		config.HookAfterRequest = after
		config.MirrorHTTPFlow = extractor
		config.RetryHandler = retryHandler
		config.CustomFailureChecker = customFailureChecker
		config.MockHTTPRequest = mockHTTPRequest
	}
}

func _httpPool_MutateHook(hook func([]byte) [][]byte) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.MutateHook = hook
	}
}

func _httpPool_MutateHookWithYPBStruct(params []*ypb.MutateMethod) HttpPoolConfigOption {
	if len(params) == 0 {
		return func(config *httpPoolConfig) {
			//config.MutateHook = func(i []byte) [][]byte {
			//	return [][]byte{i}
			//}
			config.MutateHook = nil
		}
	} else {
		return _httpPool_MutateHook(func(raw []byte) [][]byte {
			freq, err := NewFuzzHTTPRequest(raw)
			if err != nil {
				log.Errorf("parse request failed: %s", err)
				return nil
			}
			var results [][]byte

			results = append(results, lowhttp.FixHTTPRequest(raw))

			//var newFReq mutate.FuzzHTTPRequestIf
			//newFReq = freq
			//_ = newFReq

			for _, mm := range params {
				if len(mm.GetValue()) == 0 {
					continue
				}
				switch mm.GetType() {
				case "Headers":
					for _, kv := range mm.GetValue() {
						var check bool
						// fuzz 原有请求中存在的 key value 的情况
						for _, v := range freq.GetHeaderParams() {
							if v.Name() == kv.GetKey() {
								check = true
								v.Fuzz(kv.GetValue()).RequestMap(func(i []byte) {
									results = append(results, i)
								})
							}
						}
						// 追加 key value 的情况
						if !check {
							freq.FuzzHTTPHeader(kv.GetKey(), kv.GetValue()).RequestMap(func(i []byte) {
								results = append(results, i)
							})
						}
					}
				case "Cookie":
					for _, kv := range mm.GetValue() {
						var check bool
						for _, v := range freq.GetCookieParams() {
							if v.Name() == kv.GetKey() {
								check = true
								v.Fuzz(kv.GetValue()).RequestMap(func(i []byte) {
									results = append(results, i)
								})
							}
						}
						if !check {
							freq.FuzzCookie(kv.GetKey(), kv.GetValue()).RequestMap(func(i []byte) {
								results = append(results, i)
							})
						}
					}
				case "Get":
					for _, kv := range mm.GetValue() {
						var check bool
						for _, v := range freq.GetGetQueryParams() {
							if v.Name() == kv.GetKey() {
								check = true
								v.Fuzz(kv.GetValue()).RequestMap(func(i []byte) {
									results = append(results, i)
								})
							}
						}
						if !check {
							freq.FuzzGetParams(kv.GetKey(), kv.GetValue()).RequestMap(func(i []byte) {
								results = append(results, i)
							})
						}
					}

				case "Post":
					for _, kv := range mm.GetValue() {
						var check bool
						for _, v := range freq.GetPostCommonParams() {
							if v.Name() == kv.GetKey() {
								check = true
								v.Fuzz(kv.GetValue()).RequestMap(func(i []byte) {
									results = append(results, i)
								})
							}
						}
						if !check {
							freq.FuzzPostParams(kv.GetKey(), kv.GetValue()).RequestMap(func(i []byte) {
								results = append(results, i)
							})
						}
					}
				}
			}
			return results
		})
	}
}

// source 是一个 HTTP 连接池/批量请求配置选项，用于标记请求的来源（如关联的插件名）
// 参数:
//   - i: 来源标识字符串
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool / fuzzx 等
//
// Example:
// ```
// // 标记请求来源，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, fuzzx.source("my-plugin"))~
// ```
func _httpPool_Source(i string) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.Source = i
	}
}

// runtimeID 是一个 HTTP 连接池/批量请求配置选项，用于设置运行时 ID 以便结果关联与追踪
// 参数:
//   - i: 运行时 ID 字符串
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool / fuzzx 等
//
// Example:
// ```
// // 设置运行时 ID，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, fuzzx.runtimeID("task-001"))~
// ```
func _httpPool_runtimeId(i string) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.RuntimeId = i
	}
}

// fuzzParams 是一个 HTTP 连接池配置选项，用于为 fuzztag 渲染提供额外的参数表
// 参数:
//   - i: 额外参数（map 或可转换为 map 的值）
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool
//
// Example:
// ```
// // 提供 fuzztag 渲染参数，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, httpool.fuzz(true), httpool.fuzzParams({"id": ["1", "2"]}))~
// ```
func _httpPool_SetFuzzParams(i interface{}) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		if i != nil {
			config.FuzzParams = utils.InterfaceToMap(i)
		}
	}
}

// fuzz 是一个 HTTP 连接池配置选项，用于设置是否对请求模板进行 fuzztag 渲染（变形）
// 参数:
//   - b: 是否启用 fuzztag 渲染
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool
//
// Example:
// ```
// // 启用 fuzztag 渲染，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, httpool.fuzz(true))~
// ```
func _httpPool_SetForceFuzz(b bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.ForceFuzz = b
	}
}

func _httpPool_SetForceFuzzDangerous(b bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.ForceFuzzDangerous = b
	}
}

// delay 是一个 HTTP 连接池/批量请求配置选项，用于设置每个请求之间的固定延迟秒数
// 参数:
//   - b: 延迟时间，单位为秒，支持小数
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool / fuzz.Exec / fuzzx 等
//
// Example:
// ```
// // 设置每个请求间隔 1 秒，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, fuzzx.delay(1))~
// ```
func _httpPool_DelaySeconds(b float64) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.DelayMinSeconds = b
		config.DelayMaxSeconds = b
	}
}

func _httpPool_DelayMinSeconds(b float64) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.DelayMinSeconds = b
	}
}

func _httpPool_DelayMaxSeconds(b float64) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.DelayMaxSeconds = b
	}
}

// context 是一个 HTTP 连接池/批量请求配置选项，用于传入上下文以便外部取消批量任务
// 参数:
//   - ctx: 上下文对象
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool / fuzzx 等
//
// Example:
// ```
// // 传入可取消的上下文，依赖网络，无法本地验证(仅作示意)
// ctx = context.New()
// res = httpool.Pool(reqs, httpool.context(ctx))~
// ```
func _httpPool_SetContext(ctx context.Context) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.Ctx = ctx
	}
}

// noRedirect 是一个 HTTP 连接池/批量请求配置选项，用于设置是否禁止跟随重定向
// 参数:
//   - i: 是否禁止跟随重定向
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 fuzzx / fuzz 等
//
// Example:
// ```
// // 禁止跟随重定向，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, fuzzx.noRedirect(true))~
// ```
func _httpPool_SetNoFollowRedirect(i bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.NoFollowRedirect = i
	}
}

func _httpPool_SetFollowJSRedirect(i bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.FollowJSRedirect = i
	}
}

// size 是一个 HTTP 连接池/批量请求配置选项，用于设置并发请求数量（并发上限）
// 参数:
//   - i: 并发数量
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool / fuzz / fuzzx 等
//
// Example:
// ```
// // 设置 20 并发，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, httpool.size(20))~
// ```
func _httpPool_SetSize(i int) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.Size = i
		config.SizedWaitGroupInstance = utils.NewSizedWaitGroup(i)
	}
}

func _httpPool_SetSizedWaitGroup(i *utils.SizedWaitGroup) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.SizedWaitGroupInstance = i
	}
}

// rawMode 是一个 HTTP 连接池配置选项，用于设置是否以原始报文模式发送（不做额外解析处理）
// 参数:
//   - b: 是否启用原始报文模式
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool
//
// Example:
// ```
// // 以原始报文模式发送，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, httpool.rawMode(true))~
// ```
func _httpPool_RawMode(b bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.UseRawMode = b
	}
}

// perRequestTimeout 是一个 HTTP 连接池/批量请求配置选项，用于设置单个请求的超时时间（单位：秒）
// 参数:
//   - f: 超时时间，单位为秒，支持小数
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool / fuzz / fuzzx 等
//
// Example:
// ```
// // 设置单请求超时 5 秒，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, httpool.perRequestTimeout(5))~
// ```
func _httpPool_PerRequestTimeout(f float64) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.PerRequestTimeout = utils.FloatSecondDuration(f)
	}
}

func _httpPool_DialTimeout(f float64) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.DialTimeout = utils.FloatSecondDuration(f)
	}
}

// noFixContentLength 是一个 HTTP 连接池/批量请求配置选项，用于开启「不修复数据包」模式
// 参数:
//   - f: 为 true 时请求报文原样发出（不修 CRLF/CL/chunked/multipart），
//     响应报文保留服务端原始字节（不解 Content-Encoding、不修 Content-Type/Length）
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool / fuzzx 等
//
// Example:
// ```
// // 不自动修复 Content-Length，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, httpool.noFixContentLength(true))~
// ```
func _httpPool_noFixContentLength(f bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.NoFixContentLength = f
	}
}

// redirectTimes 是一个 HTTP 连接池/批量请求配置选项，用于设置最大重定向跟随次数
// 参数:
//   - f: 最大重定向次数
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool / fuzzx 等
//
// Example:
// ```
// // 最多跟随 3 次重定向，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, httpool.redirectTimes(3))~
// ```
func _httpPool_redirectTimes(f int) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.RedirectTimes = f
		config.NoFollowRedirect = false
	}
}

// noRedirect 是一个 HTTP 连接池配置选项，用于设置是否禁止跟随重定向
// 参数:
//   - i: 是否禁止跟随重定向
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool
//
// Example:
// ```
// // 禁止跟随重定向，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, httpool.noRedirect(true))~
// ```
func _httpPool_noRedirects(i bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.NoFollowRedirect = i
	}
}

// host 是一个 HTTP 连接池/批量请求配置选项，用于强制指定请求实际连接的目标主机（覆盖报文中的 Host）
// 参数:
//   - h: 目标主机地址（可包含端口或 scheme）
//   - isHttps: 当地址未带端口时，是否按 HTTPS 推断默认端口（443/80）
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool / fuzzx 等
//
// Example:
// ```
// // 强制连接指定主机，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, httpool.host("127.0.0.1", false), httpool.port(8080))~
// ```
func _httpPool_Host(h string, isHttps bool) HttpPoolConfigOption {
	return func(c *httpPoolConfig) {
		lower := strings.ToLower(h)
		if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
			c.Host, c.Port, _ = utils.ParseStringToHostPort(lower)
		} else {
			c.Host, c.Port, _ = utils.ParseStringToHostPort(lower)
			if c.Port <= 0 {
				if isHttps {
					c.Port = 443
				} else {
					c.Port = 80
				}
			}
		}
		if c.Host == "" {
			c.Host = h
		}
	}
}

// port 是一个 HTTP 连接池/批量请求配置选项，用于强制指定请求实际连接的目标端口
// 参数:
//   - port: 目标端口
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool / fuzzx 等
//
// Example:
// ```
// // 强制连接 8080 端口，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, httpool.host("127.0.0.1", false), httpool.port(8080))~
// ```
func _httpPool_Port(port int) HttpPoolConfigOption {
	return func(c *httpPoolConfig) {
		c.Port = port
	}
}

// https 是一个 HTTP 连接池/批量请求配置选项，用于设置是否以 HTTPS 协议发送请求
// 参数:
//   - f: 是否使用 HTTPS
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool / fuzzx 等
//
// Example:
// ```
// // 以 HTTPS 发送，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, httpool.https(true))~
// ```
func _httpPool_IsHttps(f bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.IsHttps = f
	}
}

func _httpPool_IsGmTLS(f bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.IsGmTLS = f
	}
}

func _httpPool_RandomJA3(f bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.IsRandomJA3 = f
	}
}

// proxy 是一个 HTTP 连接池/批量请求配置选项，用于设置请求所使用的代理（支持多个，依次尝试）
// 参数:
//   - proxies: 一个或多个代理地址，支持 http、https、socks4、socks5 协议
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool / fuzzx 等
//
// Example:
// ```
// // 通过本地代理发送，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, httpool.proxy("http://127.0.0.1:8083"))~
// ```
func _httpPool_proxies(proxies ...string) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.Proxies = proxies
	}
}

// fromPlugin 是一个 HTTP 连接池/批量请求配置选项，用于标记请求来源的插件名称
// 参数:
//   - plugin: 来源插件名称
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 fuzzx 等
//
// Example:
// ```
// // 标记来源插件，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, fuzzx.fromPlugin("my-plugin"))~
// ```
func _httpPool_fromPlugin(plugin string) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.FromPlugin = plugin
	}
}

func _httpPool_sni(sni string) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.SNI = &sni
	}
}

func _httpPool_extraMutateCondition(codes ...*RegexpMutateCondition) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.ExtraRegexpMutateCondition = codes
	}
}

func _httpPool_extraMutateConditionGetter(getter func() *RegexpMutateCondition) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.ExtraRegexpMutateConditionGetter = getter
	}
}

func _httpPool_inner_payload(m *sync.Map) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.PayloadsTable = m
	}
}

// namingContext 是一个 HTTP 连接池/批量请求配置选项，用于设置命名调用上下文以便对并发任务进行分组限流
// 参数:
//   - invokerName: 调用者名称，用于并发分组标识
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 fuzz / fuzzx 等
//
// Example:
// ```
// // 设置命名调用上下文，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, fuzzx.namingContext("scan-group-1"))~
// ```
func _httpPool_namingContext(invokerName string) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.Ctx = context.WithValue(config.Ctx, "invoker", invokerName)
	}
}

// connPool 是一个 HTTP 连接池/批量请求配置选项，用于设置是否复用底层 TCP 连接池以提升性能
// 参数:
//   - b: 是否启用连接池复用
//
// 返回值:
//   - 一个连接池配置选项，作为可变参数传入 httpool.Pool / fuzzx 等
//
// Example:
// ```
// // 启用连接池复用，依赖网络，无法本地验证(仅作示意)
// res = httpool.Pool(reqs, httpool.connPool(true))~
// ```
func _httpPool_withConnPool(b bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.WithConnPool = b
	}
}

func _httpPool_ConnPool(pool *lowhttp.LowHttpConnPool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.ConnPool = pool
	}
}

func _httpPool_ExternSwitch(sw *utils.Switch) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.ExternSwitch = sw
	}
}

func _httpPool_withPayloads(b bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.WithPayloads = b
	}
}

func _httpPool_withRandomSession(randomSession bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.RandomSession = randomSession
	}
}

func _httpPool_withDisableSession(disableSession bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.DisableSession = disableSession
	}
}

func _httpPool_withSaveHTTPFlow(randomSession bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.SaveHTTPFlow = randomSession
	}
}

func _httpPool_enableRandomChunked(b bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.EnableRandomChunked = b
	}
}

func _httpPool_AutoDetectSSE(b bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.AutoDetectSSE = b
	}
}

func _httpPool_RandomChunkedLength(min, max int) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.MinChunkedLength = min
		config.MaxChunkedLength = max
	}
}

func _httpPool_RandomChunkDelayTime(min, max time.Duration) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.MinChunkDelayTime = min
		config.MaxChunkDelayTime = max
	}
}

func _httpPool_NoReadMultiResponse(b bool) HttpPoolConfigOption {
	return func(config *httpPoolConfig) {
		config.NoReadMultiResponse = b
	}
}

type HttpPoolConfigOption func(config *httpPoolConfig)

type HttpResult struct {
	Url         string
	Request     *http.Request
	Error       error
	RequestRaw  []byte
	ResponseRaw []byte
	Response    *http.Response
	Payloads    []string
	params      []interface{}

	DurationMs       int64
	ServerDurationMs int64
	Timestamp        int64
	// 如果有关联插件的话，这就是插件名
	Source string

	ExtraInfo map[string]string

	LowhttpResponse *lowhttp.LowhttpResponse

	RandomChunkedData []*RandomChunkedInfo
}

// RandomChunkedInfo 记录单个分块的信息
type RandomChunkedInfo struct {
	Index            int
	Data             []byte
	ChunkedLength    int
	CurrentDelayTime time.Duration
	TotalDelayTime   time.Duration
	IsFinal          bool
	// Direction 标识 Data 的语义方向，避免请求分块与响应增量（如 SSE）混淆：
	//   REQUEST  = 请求分块（随机分块传输发送的请求 body 分块）
	//   RESPONSE = 响应增量（如 SSE 流式响应的 body delta）
	// 缺省（UNSPECIFIED）按响应增量处理，兼容旧逻辑。
	Direction ypb.ChunkedDataDirection
}

func (r *RandomChunkedInfo) ToGRPCModel() *ypb.RandomChunkedResponse {
	if r == nil {
		return nil
	}
	direction := r.Direction
	if direction == 0 {
		// 兼容旧调用方：未显式设置方向时，默认按响应增量处理，
		// 保持与历史 SSE 逻辑一致。
		direction = ypb.ChunkedDataDirection_CHUNKED_DATA_DIRECTION_RESPONSE
	}
	return &ypb.RandomChunkedResponse{
		Index:                   int64(r.Index),
		Data:                    r.Data,
		ChunkedLength:           int64(r.ChunkedLength),
		CurrentChunkedDelayTime: r.CurrentDelayTime.Milliseconds(),
		TotalDelayTime:          r.TotalDelayTime.Milliseconds(),
		IsFinal:                 r.IsFinal,
		Direction:               direction,
	}
}

func NewDefaultHttpPoolConfig(opts ...HttpPoolConfigOption) *httpPoolConfig {
	base := &httpPoolConfig{
		PerRequestTimeout:  10 * time.Second,
		IsHttps:            false,
		IsGmTLS:            false,
		NoFollowRedirect:   true,
		UseRawMode:         true,
		RedirectTimes:      0,
		FollowJSRedirect:   false,
		Ctx:                context.Background(),
		ForceFuzz:          true,
		SaveHTTPFlow:       consts.GLOBAL_HTTP_FLOW_SAVE.IsSet(),
		ForceFuzzDangerous: false,
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		opt(base)
	}
	return base
}

// Pool 以并发连接池的方式批量发送 HTTP 请求，输入可以是原始报文、请求列表或 fuzz 对象，返回结果管道
// 参数:
//   - i: 待发送的请求源（原始报文 []byte/[][]byte、*http.Request、FuzzHTTPRequest 等）
//   - opts: 可选配置，例如 httpool.https、httpool.size、httpool.proxy、httpool.perRequestTimeout
//
// 返回值:
//   - HTTP 结果管道，逐个产出每个请求的响应结果
//   - 错误信息，初始化失败时返回非空
//
// Example:
// ```
// // 并发批量发包，依赖网络，无法本地验证(仅作示意)
// raw = `GET / HTTP/1.1
// Host: www.example.com
//
// `
// ch = httpool.Pool(raw, httpool.https(false), httpool.size(10), httpool.perRequestTimeout(5))~
// for res = range ch { println(res.Url) }
// ```
func _httpPool(i interface{}, opts ...HttpPoolConfigOption) (chan *HttpResult, error) {
	config := NewDefaultHttpPoolConfig(opts...)
	externSwitch := config.ExternSwitch
	//if len(config.Proxies) <= 0 && netx.GetProxyFromEnv() != "" && !config.NoSystemProxy {
	//	WithPoolOpt_Proxy(netx.GetProxyFromEnv())(config)
	//}

	switch ret := i.(type) {
	case []*MutateResult:
		payloadsTable := new(sync.Map) // map[string][]string
		var results [][]byte
		for _, e := range ret {
			res := []byte(e.Result)
			results = append(results, res)
			payloadsTable.Store(codec.Sha256(res), e.Payloads)
		}
		opts = append(opts, _httpPool_inner_payload(payloadsTable))
		return _httpPool(results, opts...)
	case []*http.Request:
		if len(ret) <= 0 {
			return nil, utils.Errorf("empty target requests: %v", ret)
		}

		if config.Ctx.Value("invoker") != nil { // caller set NamingContext
			group := utils.NewSizedWaitGroup(config.Size)
			wg, _ := poolingList.LoadOrStore(config.Ctx.Value("invoker"), group)
			wg.(*utils.SizedWaitGroup).Add()
			defer func() { wg.(*utils.SizedWaitGroup).Done() }()
		}

		if !config.UseRawMode {
			config.UseRawMode = true
		}

		var results [][]byte
		for _, e := range ret {
			res, err := utils.HttpDumpWithBody(e, true)
			if err != nil {
				return nil, err
			}
			results = append(results, res)
		}
		return _httpPool(results, opts...)
	case *FuzzHTTPRequest:
		results, err := ret.Results()
		if err != nil {
			return nil, err
		}
		return _httpPool(results, opts...)
	case *FuzzHTTPRequestBatch:
		results, err := ret.Results()
		if err != nil {
			return nil, err
		}
		return _httpPool(results, opts...)
	case *http.Request:
		raw, err := utils.HttpDumpWithBody(ret, true)
		if err != nil {
			return nil, err
		}
		return _httpPool([][]byte{raw}, opts...)
	case []interface{}:
		var req []*http.Request
		for _, r := range ret {
			reqIns, ok := r.(*http.Request)
			if !ok {
				log.Errorf("cannot convert %v to *http.Request", reflect.TypeOf(r))
				continue
			}
			req = append(req, reqIns)
		}
		return _httpPool(req, opts...)
	case [][]byte:
		if len(ret) <= 0 {
			return nil, utils.Errorf("empty target requests: %v", ret)
		}

		if config.Size <= 0 {
			config.Size = 50
		}

		if config.SizedWaitGroupInstance == nil {
			config.SizedWaitGroupInstance = utils.NewSizedWaitGroup(config.Size)
		}

		results := make(chan *HttpResult, 2048)
		cache := chanx.NewUnlimitedChanEx[*HttpResult](config.Ctx, make(chan *HttpResult, 2048), results, 2048)

		go func() {
			//defer close(cache.In)
			defer cache.Close()
			defer func() {
				if e := recover(); e != nil {
					log.Error(e)
					utils.PrintCurrentGoroutineRuntimeStack()
				}
			}()
			delayer, _ := utils.NewFloatSecondsDelayWaiter(config.DelayMinSeconds, config.DelayMaxSeconds)

			maxSubmit := config.RequestCountLimiter
			var (
				requestCounter         *int64 = new(int64)
				requestFeedbackCounter *int64 = new(int64)
				debugCounter           *int64 = new(int64)

				beforeCount *int64 = new(int64)
				afterCount  *int64 = new(int64)

				// extern swg for overall concurrency  control
				swg = config.SizedWaitGroupInstance
				wg  = new(sync.WaitGroup)
			)

			requestCounterAdd := func() {
				atomic.AddInt64(requestCounter, 1)
				// log.Infof("submit fuzzer task count: %v", atomic.LoadInt64(requestCounter))
			}

			requestFeedbackCounterAdd := func() {
				atomic.AddInt64(requestFeedbackCounter, 1)
				// log.Infof("submit fuzzer result count: %v", atomic.LoadInt64(requestFeedbackCounter))
			}

			requestDebugCounterAdd := func(prompt string) {
				atomic.AddInt64(debugCounter, 1)
				// log.Infof("debug counter: %v, %v", prompt, atomic.LoadInt64(debugCounter))
			}

			execSubmitTaskWithoutBatchTarget := func(overrideHttps bool, overrideHost string, originRequestRaw []byte, payloads ...string) {
				if maxSubmit > 0 && atomic.LoadInt64(requestCounter) >= int64(maxSubmit) {
					return
				}

				if externSwitch != nil {
					externSwitch.WaitUntilOpen()
				}

				execRequestInstance := func(targetRequest []byte) {
					swg.Add()
					wg.Add(1)
					requestCounterAdd()

					go func() {
						defer func() {
							if delayer != nil {
								delayer.Wait()
							}
							swg.Done()
							wg.Done()
						}()

						var finalResult *HttpResult
						defer func() {
							if finalResult == nil {
								log.Errorf("submit fuzzer task failed: %s", "finalResult is nil")
								var fallbackUrlStr string
								_urlInsRaw, _ := lowhttp.ExtractURLFromHTTPRequestRaw(targetRequest, config.IsHttps)
								if _urlInsRaw != nil {
									fallbackUrlStr = _urlInsRaw.String()
								}
								fallbackRequestInstance, err := lowhttp.ParseBytesToHttpRequest(targetRequest)
								if err != nil {
									finalResult = &HttpResult{
										Url:        fallbackUrlStr,
										Error:      err,
										RequestRaw: targetRequest,
										Timestamp:  time.Now().Unix(),
										Payloads:   payloads,
										Source:     config.Source,
									}
								} else {
									finalResult = &HttpResult{
										Url:        fallbackUrlStr,
										Request:    fallbackRequestInstance,
										Error:      errors.New("finalResult is nil"),
										RequestRaw: targetRequest,
										Payloads:   payloads,
										Timestamp:  time.Now().Unix(),
										Source:     config.Source,
									}
								}
							}
							//cache.In <- finalResult
							cache.SafeFeed(finalResult)
							requestFeedbackCounterAdd()
						}()

						// 处理异常
						defer func() {
							if err := recover(); err != nil {
								log.Errorf("submit fuzzer task failed: %s", err)
								utils.PrintCurrentGoroutineRuntimeStack()
							}
						}()

						https := config.IsHttps
						if overrideHttps {
							https = true
						}

						if config.HookBeforeRequest != nil {
							newRequest := config.HookBeforeRequest(https, nil, targetRequest)
							if len(newRequest) > 0 {
								targetRequest = newRequest
							}
						}

						var urlStr string
						_urlInsRaw, _ := lowhttp.ExtractURLFromHTTPRequestRaw(targetRequest, config.IsHttps)
						if _urlInsRaw != nil {
							urlStr = _urlInsRaw.String()
						}
						reqIns, err := lowhttp.ParseBytesToHttpRequest(targetRequest)
						if err != nil {
							finalResult = &HttpResult{
								Url:        urlStr,
								Error:      err,
								RequestRaw: targetRequest,
								Timestamp:  time.Now().Unix(),
								Payloads:   payloads,
								Source:     config.Source,
							}
							return
						}

						needSSEStream := httpPoolIsSSERequest(targetRequest) || config.AutoDetectSSE
						sseStreamID := ""
						var (
							sseConfirmed   atomic.Bool
							sseFinalSent   atomic.Bool
							sseHeaderBytes []byte

							sseStateMu       sync.Mutex
							sseStartTime     time.Time
							sseLastFlush     time.Time
							sseIndex         int
							sseHeaderSent    bool
							sseBody          bytes.Buffer
							sseChunks        []*RandomChunkedInfo
							sseTooLarge      bool
							sseSpillBody     sseSpoolFile
							sseSpillHead     string
							sseSpillBodyPath string
							sseSpoolErr      error
							sseSpoolSealed   bool
						)

						// sseFailSpoolLocked keeps the first disk-capture failure and removes every
						// spool file created so far: a truncated file must never look like a
						// complete capture. Callers must hold sseStateMu.
						sseFailSpoolLocked := func(err error) {
							if err == nil || sseSpoolErr != nil {
								return
							}
							sseSpoolErr = err
							if sseSpillBody != nil {
								_ = sseSpillBody.Close()
								sseSpillBody = nil
							}
							for _, path := range []string{sseSpillHead, sseSpillBodyPath} {
								if path != "" {
									_ = os.Remove(path)
								}
							}
							sseSpillHead, sseSpillBodyPath = "", ""
						}

						// log.Infof("start to send to %v(%v) (packet mode)", urlStr, utils.HostPort(config.Host, config.Port))
						var host string
						var port int
						if config.Host == "" || config.Port <= 0 {
							hostInUrl, portInUrl, _ := utils.ParseStringToHostPort(urlStr)
							host = hostInUrl
							port = portInUrl
						} else {
							host = config.Host
							port = config.Port
						}

						// 如果 host 被强制覆盖，那么... 替换空
						if overrideHost != "" {
							host, port = "", 0
						}

						redictTimes := config.RedirectTimes
						if config.NoFollowRedirect {
							redictTimes = 0
						}
						requestStart := time.Now()
						useConnPool := config.WithConnPool
						lowhttpOptions := []lowhttp.LowhttpOpt{
							lowhttp.WithHttps(https),
							lowhttp.WithRuntimeId(config.RuntimeId),
							lowhttp.WithHost(host), lowhttp.WithPort(port),
							lowhttp.WithPacketBytes(targetRequest),
							lowhttp.WithTimeout(config.PerRequestTimeout),
							lowhttp.WithConnectTimeout(config.DialTimeout),
							lowhttp.WithRedirectTimes(redictTimes),
							lowhttp.WithJsRedirect(config.FollowJSRedirect),
							lowhttp.WithContext(config.Ctx),
							lowhttp.WithNoFixContentLength(config.NoFixContentLength),
							lowhttp.WithHttp2(config.ForceHttp2),
							lowhttp.WithSource(config.Source),
							lowhttp.WithProxy(config.Proxies...),
							lowhttp.WithRetryTimes(config.RetryTimes),
							lowhttp.WithRetryInStatusCode(config.RetryInStatusCode),
							lowhttp.WithRetryNotInStatusCode(config.RetryNotInStatusCode),
							lowhttp.WithRetryWaitTime(utils.FloatSecondDuration(config.RetryWaitTime)),
							lowhttp.WithRetryMaxWaitTime(utils.FloatSecondDuration(config.RetryMaxWaitTime)),
							lowhttp.WithDNSServers(config.DNSServers),
							lowhttp.WithETCHosts(config.EtcHosts),
							lowhttp.WithGmTLS(config.IsGmTLS),
							lowhttp.WithRandomJA3FingerPrint(config.IsRandomJA3),
							lowhttp.WithConnPool(useConnPool),
							lowhttp.WithDebugCount(beforeCount, afterCount),
							lowhttp.WithSaveHTTPFlow(config.SaveHTTPFlow),
							lowhttp.WithNoReadMultiResponse(config.NoReadMultiResponse),
						}

						if needSSEStream {
							// Accept: text/event-stream only says that the client can consume SSE.
							// Streamable HTTP endpoints (including MCP) may still return a normal
							// application/json response, so defer NoBodyBuffer to lowhttp's
							// response Content-Type detection instead of discarding the body here.
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithAutoDetectSSE(true))
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithBodyStreamReaderHandler(func(respHeaderRaw []byte, bodyReader io.ReadCloser) {
								defer bodyReader.Close()

								isSSE, isChunked := httpPoolIsSSEResponseHeader(respHeaderRaw)
								if !isSSE {
									_, _ = io.Copy(io.Discard, bodyReader)
									return
								}

								// For fuzzing, SSE streams are bounded by per-request timeout; use a derived context
								// so we can reliably terminate the stream reader and emit a final marker.
								streamCtx := config.Ctx
								var cancelStream context.CancelFunc
								if config.PerRequestTimeout > 0 {
									streamCtx, cancelStream = context.WithTimeout(config.Ctx, config.PerRequestTimeout)
									defer cancelStream()
								}

								sseConfirmed.Store(true)
								sseStateMu.Lock()
								if sseStreamID == "" {
									sseStreamID = uuid.NewString()
								}
								sseStartTime = time.Now()
								sseLastFlush = sseStartTime
								sseHeaderBytes = append([]byte(nil), respHeaderRaw...)
								sseStateMu.Unlock()

								dataCh := make(chan []byte, 64)

								go func() {
									defer close(dataCh)
									onData := func(b []byte) {
										select {
										case <-streamCtx.Done():
											return
										case dataCh <- b:
										}
									}
									var err error
									if isChunked {
										err = httpPoolChunkedStreamDecode(streamCtx, bodyReader, onData)
									} else {
										err = httpPoolRawStreamRead(streamCtx, bodyReader, onData)
									}
									_ = err
								}()

								window := 250 * time.Millisecond
								ticker := time.NewTicker(window)
								defer ticker.Stop()

								var buf bytes.Buffer
								const maxBufferedPerChunk = 256 * 1024
								var maxTotalBody int64 = 2 * 1024 * 1024
								if config.EnableMaxContentLength && config.MaxContentLength > 0 {
									maxTotalBody = config.MaxContentLength
								}
								const maxChunks = 2048

								flush := func() {
									if buf.Len() == 0 {
										return
									}
									now := time.Now()

									data := make([]byte, buf.Len())
									copy(data, buf.Bytes())
									buf.Reset()

									sseStateMu.Lock()
									sseIndex++
									curDelay := now.Sub(sseLastFlush)
									totalDelay := now.Sub(sseStartTime)
									sseLastFlush = now

									sseChunks = append(sseChunks, &RandomChunkedInfo{
										Index:            sseIndex,
										Data:             data,
										ChunkedLength:    len(data),
										CurrentDelayTime: curDelay,
										TotalDelayTime:   totalDelay,
									})
									if len(sseChunks) > maxChunks {
										sseChunks = sseChunks[:maxChunks]
									}

									remaining := maxTotalBody - int64(sseBody.Len())
									if !sseSpoolSealed && config.EnableMaxContentLength && maxTotalBody > 0 && int64(sseBody.Len())+int64(len(data)) > maxTotalBody {
										if !sseTooLarge {
											sseTooLarge = true
											// One spool per stream: the fuzzer runs requests concurrently and
											// a fixed name would let two oversized responses overwrite each other.
											spoolToken := sseStreamID
											if spoolToken == "" {
												spoolToken = uuid.NewString()
											}
											if fp, ferr := sseSpoolOpenFile("fuzzer-sse-response-header-" + spoolToken + ".txt"); ferr != nil {
												sseFailSpoolLocked(utils.Wrap(ferr, "create SSE response header spool"))
											} else {
												sseSpillHead = fp.Name()
												headerErr := sseSpoolWriteAll(fp, sseHeaderBytes)
												if headerErr == nil {
													headerErr = fp.Sync()
												}
												if closeErr := fp.Close(); headerErr == nil {
													headerErr = closeErr
												}
												if headerErr != nil {
													sseFailSpoolLocked(utils.Wrap(headerErr, "write SSE response header spool"))
												}
											}
											if sseSpoolErr == nil {
												if fp, ferr := sseSpoolOpenFile("fuzzer-sse-response-body-" + spoolToken + ".bin"); ferr != nil {
													sseFailSpoolLocked(utils.Wrap(ferr, "create SSE response body spool"))
												} else {
													sseSpillBody = fp
													sseSpillBodyPath = fp.Name()
													if bodyErr := sseSpoolWriteAll(fp, sseBody.Bytes()); bodyErr != nil {
														sseFailSpoolLocked(utils.Wrap(bodyErr, "write SSE response body spool"))
													}
												}
											}
										}
										if sseSpillBody != nil {
											if werr := sseSpoolWriteAll(sseSpillBody, data); werr != nil {
												sseFailSpoolLocked(utils.Wrap(werr, "write SSE response body spool"))
											}
										}
									}
									if remaining <= 0 {
										// still emit chunk update for UI even if body is truncated
									} else {
										if int64(len(data)) > remaining {
											sseBody.Write(data[:remaining])
										} else {
											sseBody.Write(data)
										}
									}

									// Emit incremental update as an extra result so the frontend can show progress.
									// Keep the same UUID via stream-id so frontend can choose to merge updates.
									streamID := sseStreamID
									headerSnapshot := append([]byte(nil), sseHeaderBytes...)
									sentHeader := sseHeaderSent
									if !sseHeaderSent {
										sseHeaderSent = true
									}
									updateIndex := sseIndex
									sseStateMu.Unlock()

									// SSE 增量：全面以 RandomChunkedData 为准（Data 永远是 body delta）。
									// ResponseRaw 在首包仅携带 header（便于前端初始化显示与解析 meta），后续保持为空。
									var rspRaw []byte
									if !sentHeader {
										rspRaw = append([]byte(nil), headerSnapshot...)
									}
									hasHeaderFlag := "0"
									if !sentHeader {
										hasHeaderFlag = "1"
									}
									cache.SafeFeed(&HttpResult{
										Url:         urlStr,
										Request:     reqIns,
										RequestRaw:  targetRequest,
										ResponseRaw: rspRaw,
										Timestamp:   time.Now().Unix(),
										DurationMs:  time.Since(requestStart).Milliseconds(),
										Payloads:    payloads,
										Source:      config.Source,
										ExtraInfo: map[string]string{
											httpPoolExtraInfoSSEUpdate:    "1",
											httpPoolExtraInfoSSEStreamID:  streamID,
											httpPoolExtraInfoSSEIndex:     strconv.Itoa(updateIndex),
											httpPoolExtraInfoSSEHasHeader: hasHeaderFlag,
										},
										RandomChunkedData: []*RandomChunkedInfo{
											{
												Index:            updateIndex,
												Data:             data,
												ChunkedLength:    len(data),
												CurrentDelayTime: curDelay,
												TotalDelayTime:   totalDelay,
												IsFinal:          false,
												Direction:        ypb.ChunkedDataDirection_CHUNKED_DATA_DIRECTION_RESPONSE,
											},
										},
									})
									requestFeedbackCounterAdd()
								}

								var finalOnce sync.Once
								emitFinalMarker := func() {
									finalOnce.Do(func() {
										if sseFinalSent.Swap(true) {
											return
										}
										// Emit a final marker event so the frontend can stop streaming without waiting for
										// an extra "final full response" packet.
										sseStateMu.Lock()
										sseIndex++
										finalIndex := sseIndex
										now := time.Now()
										curDelay := now.Sub(sseLastFlush)
										totalDelay := now.Sub(sseStartTime)
										sseLastFlush = now
										streamID := sseStreamID
										sseStateMu.Unlock()

										if streamID == "" {
											return
										}
										cache.SafeFeed(&HttpResult{
											Url:         urlStr,
											Request:     reqIns,
											RequestRaw:  targetRequest,
											ResponseRaw: nil,
											Timestamp:   time.Now().Unix(),
											DurationMs:  time.Since(requestStart).Milliseconds(),
											Payloads:    payloads,
											Source:      config.Source,
											ExtraInfo: map[string]string{
												httpPoolExtraInfoSSEUpdate:    "1",
												httpPoolExtraInfoSSEStreamID:  streamID,
												httpPoolExtraInfoSSEIndex:     strconv.Itoa(finalIndex),
												httpPoolExtraInfoSSEHasHeader: "0",
											},
											RandomChunkedData: []*RandomChunkedInfo{
												{
													Index:            finalIndex,
													Data:             nil,
													ChunkedLength:    0,
													CurrentDelayTime: curDelay,
													TotalDelayTime:   totalDelay,
													IsFinal:          true,
													Direction:        ypb.ChunkedDataDirection_CHUNKED_DATA_DIRECTION_RESPONSE,
												},
											},
										})
										requestFeedbackCounterAdd()
									})
								}

								for {
									select {
									case <-streamCtx.Done():
										flush()
										emitFinalMarker()
										return
									case b, ok := <-dataCh:
										if !ok {
											flush()
											emitFinalMarker()
											return
										}
										if len(b) == 0 {
											continue
										}
										if buf.Len()+len(b) > maxBufferedPerChunk {
											flush()
										}
										buf.Write(b)
									case <-ticker.C:
										flush()
									}
								}
							}))
						}

						if config.RetryHandler != nil {
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithRetryHandler(config.RetryHandler))
						}

						if config.CustomFailureChecker != nil {
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithCustomFailureChecker(config.CustomFailureChecker))
						}

						if useConnPool && config.ConnPool != nil {
							lowhttpOptions = append(lowhttpOptions, lowhttp.ConnPool(config.ConnPool))
						}

						if config.SNI != nil {
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithSNI(*config.SNI))
						}

						if config.DisableSession {
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithDisableSession(true))
						}

						if config.FromPlugin != "" {
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithFromPlugin(config.FromPlugin))
						}

						if config.OverrideEnableSystemProxyEnv {
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithEnableSystemProxyFromEnv(!config.NoSystemProxy))
						}

						if config.EnableMaxContentLength {
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithMaxContentLength(int(config.MaxContentLength)))
						}

						if config.WithPayloads {
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithPayloads(payloads))
						}

						var requestChunkedData []*RandomChunkedInfo
						if config.EnableRandomChunked {
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithEnableRandomChunked(config.EnableRandomChunked))
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithRandomChunkedLength(config.MinChunkedLength, config.MaxChunkedLength))
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithRandomChunkedDelay(config.MinChunkDelayTime, config.MaxChunkDelayTime))

							chunkedHandler := func(id int, chunkRaw []byte, totalTime time.Duration, chunkSendTime time.Duration) {
								chunkedInfo := &RandomChunkedInfo{
									Index:            id,
									Data:             make([]byte, len(chunkRaw)),
									ChunkedLength:    len(chunkRaw),
									CurrentDelayTime: chunkSendTime,
									TotalDelayTime:   totalTime,
									// 这是请求分块（随机分块传输发送的请求 body 分块），
									// 与响应增量（SSE）区分开，避免前端把请求 body 当响应内容回显。
									Direction: ypb.ChunkedDataDirection_CHUNKED_DATA_DIRECTION_REQUEST,
								}
								copy(chunkedInfo.Data, chunkRaw)

								requestChunkedData = append(requestChunkedData, chunkedInfo)
							}
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithRandomChunkedHandler(chunkedHandler))
						}

						if config.HookAfterRequest != nil {
							lowhttpOptions = append(lowhttpOptions, lowhttp.WithSaveHTTPFlowHandler(func(rspIns *lowhttp.LowhttpResponse) {
								newRspRaw := config.HookAfterRequest(https, nil, targetRequest, nil, rspIns.RawPacket)
								if len(newRspRaw) > 0 {
									rspIns.BareResponse = newRspRaw
									if fixed, _, err := lowhttp.FixHTTPResponse(newRspRaw); err == nil {
										rspIns.RawPacket = fixed
									} else {
										rspIns.RawPacket = newRspRaw
									}
								}
							}))
						}

						// 处理 MockHTTPRequest：如果定义了 mock 响应，则使用 mock 而不是真正发送请求
						var mockRspRaw []byte
						mockedRsp := utils.NewBool(false)
						if config.MockHTTPRequest != nil {
							config.MockHTTPRequest(https, urlStr, targetRequest, func(rsp interface{}) {
								mockRspRaw = utils.InterfaceToBytes(rsp)
								if fixed, _, fixErr := lowhttp.FixHTTPResponse(mockRspRaw); fixErr == nil {
									mockRspRaw = fixed
								}
								mockedRsp.Set()
							})
						}

						var rspInstance *lowhttp.LowhttpResponse
						if mockedRsp.IsSet() {
							reqInstance, _ := lowhttp.ParseBytesToHttpRequest(targetRequest)
							rspInstance = &lowhttp.LowhttpResponse{
								RawPacket:       mockRspRaw,
								BareResponse:    mockRspRaw,
								RequestInstance: reqInstance,
								TraceInfo:       &lowhttp.LowhttpTraceInfo{},
							}
						} else {
							rspInstance, err = lowhttp.HTTP(lowhttpOptions...)
						}
						requestDebugCounterAdd("after lowhttp.HTTP")

						var rsp []byte
						if rspInstance != nil {
							// 多请求的话，要保留原样
							rsp = rspInstance.RawPacket
							// 「不修复数据包」下必须保留服务端原始响应：解码 Content-Encoding 会同时
							// 改写 body / Content-Length 并丢掉 Content-Encoding 头，属于被禁止的修复。
							if !rspInstance.MultiResponse && !config.NoFixContentLength {
								if ret := lowhttp.GetHTTPPacketHeader(rspInstance.RawPacket, "Content-Encoding"); ret != "" {
									rspFixed, _, err := lowhttp.FixHTTPResponse(rspInstance.RawPacket)
									if len(rspFixed) > 0 && err == nil {
										rsp = rspFixed
									}
								}
							}
						}

						// If this is SSE, the underlying lowhttp reading may time out (by design).
						// We'll treat it as success as long as we have captured some body bytes.
						var sseCaptured bool
						var sseTooLargeCaptured bool
						var sseSpoolErrCaptured error
						if needSSEStream && sseConfirmed.Load() {
							sseStateMu.Lock()
							bodyBytes := append([]byte(nil), sseBody.Bytes()...)
							chunks := append([]*RandomChunkedInfo(nil), sseChunks...)
							headerBytes := append([]byte(nil), sseHeaderBytes...)
							sseTooLargeCaptured = sseTooLarge
							sseStateMu.Unlock()

							if len(bodyBytes) > 0 && len(headerBytes) > 0 {
								headerRaw := httpPoolBuildSyntheticResponseHeader(headerBytes, len(bodyBytes))
								rsp = append(append([]byte(nil), headerRaw...), bodyBytes...)
								requestChunkedData = append(requestChunkedData, chunks...)
								sseCaptured = true
							}
						}

						if err != nil && sseCaptured && httpPoolIsAcceptableSSEError(err) {
							err = nil
						}
						if sseCaptured && rspInstance == nil {
							rspInstance = &lowhttp.LowhttpResponse{
								RawPacket:        rsp,
								RawRequest:       targetRequest,
								Url:              urlStr,
								RemoteAddr:       "",
								Proxy:            "",
								Https:            https,
								Http2:            false,
								Source:           config.Source,
								RuntimeId:        config.RuntimeId,
								FromPlugin:       config.FromPlugin,
								MultiResponse:    false,
								RequestInstance:  reqIns,
								Payloads:         payloads,
								Tags:             nil,
								IsFixContentType: false,
							}
						}
						// Seal the spool before publishing anything: no later flush may create
						// or extend a spool file, and sync/close must succeed before a path
						// counts as a complete capture. A timeout ends SSE reads early and can
						// leave rspInstance nil until the synthetic response above exists.
						sseStateMu.Lock()
						sseSpoolSealed = true
						if spillBody := sseSpillBody; spillBody != nil {
							sseSpillBody = nil
							if syncErr := spillBody.Sync(); syncErr != nil {
								_ = spillBody.Close()
								sseFailSpoolLocked(utils.Wrap(syncErr, "sync SSE response body spool"))
							} else if closeErr := spillBody.Close(); closeErr != nil {
								sseFailSpoolLocked(utils.Wrap(closeErr, "close SSE response body spool"))
							}
						}
						spoolHeadPath, spoolBodyPath := sseSpillHead, sseSpillBodyPath
						if sseTooLargeCaptured && !(sseCaptured && rspInstance != nil) {
							// Nothing references the capture, so drop it instead of leaving files behind.
							sseFailSpoolLocked(errors.New("no SSE response assembled for the spool"))
						}
						spoolErr := sseSpoolErr
						if sseSpoolErr != nil {
							spoolHeadPath, spoolBodyPath = "", ""
						}
						sseStateMu.Unlock()
						sseSpoolErrCaptured = spoolErr

						if sseTooLargeCaptured {
							if sseCaptured && rspInstance != nil {
								rspInstance.TooLarge = true
								if reqIns := rspInstance.RequestInstance; reqIns != nil {
									httpctx.SetResponseTooLarge(reqIns, true)
									if spoolErr == nil && spoolHeadPath != "" && spoolBodyPath != "" {
										httpctx.SetResponseTooLargeHeaderFile(reqIns, spoolHeadPath)
										httpctx.SetResponseTooLargeBodyFile(reqIns, spoolBodyPath)
									} else {
										// The preview stays in ResponseRaw; no path is published because
										// the files on disk cannot be trusted.
										httpctx.SetResponseTooLargeSpoolError(reqIns, sseSpoolUnavailableReason(spoolErr))
									}
								}
							}
						}
						if rspInstance != nil && rspInstance.TraceInfo == nil {
							rspInstance.TraceInfo = &lowhttp.LowhttpTraceInfo{
								TotalTime:  time.Since(requestStart),
								ServerTime: time.Since(requestStart),
							}
						}

						existedParams := make(map[string]string)
						if config.FuzzParams != nil {
							for k, v := range config.FuzzParams {
								existedParams[k] = strings.Join(v, ",")
							}
						}

						extra := make(map[string]string)
						if needSSEStream && sseConfirmed.Load() && sseStreamID != "" {
							// Ensure we always emit a final marker before the request goroutine exits.
							// The stream handler also tries to emit it, but in some timeout/race paths the
							// handler might not get scheduled before the result channel is closed.
							if !sseFinalSent.Swap(true) {
								sseStateMu.Lock()
								sseIndex++
								finalIndex := sseIndex
								now := time.Now()
								curDelay := now.Sub(sseLastFlush)
								totalDelay := now.Sub(sseStartTime)
								sseLastFlush = now
								streamID := sseStreamID
								sseStateMu.Unlock()

								cache.SafeFeed(&HttpResult{
									Url:         urlStr,
									Request:     reqIns,
									RequestRaw:  targetRequest,
									ResponseRaw: nil,
									Timestamp:   time.Now().Unix(),
									DurationMs:  time.Since(requestStart).Milliseconds(),
									Payloads:    payloads,
									Source:      config.Source,
									ExtraInfo: map[string]string{
										httpPoolExtraInfoSSEUpdate:    "1",
										httpPoolExtraInfoSSEStreamID:  streamID,
										httpPoolExtraInfoSSEIndex:     strconv.Itoa(finalIndex),
										httpPoolExtraInfoSSEHasHeader: "0",
									},
									RandomChunkedData: []*RandomChunkedInfo{
										{
											Index:            finalIndex,
											Data:             nil,
											ChunkedLength:    0,
											CurrentDelayTime: curDelay,
											TotalDelayTime:   totalDelay,
											IsFinal:          true,
											Direction:        ypb.ChunkedDataDirection_CHUNKED_DATA_DIRECTION_RESPONSE,
										},
									},
								})
								requestFeedbackCounterAdd()
							}

							extra[httpPoolExtraInfoSSEStreamID] = sseStreamID
							extra[httpPoolExtraInfoSSEFinal] = "1"
							if sseSpoolErrCaptured != nil {
								extra[httpPoolExtraInfoSSESpoolError] = sseSpoolErrCaptured.Error()
							}
						}
						if config.MirrorHTTPFlow != nil {
							copiedParams := make(map[string]string)
							for k, v := range existedParams {
								copiedParams[k] = v
							}
							if ret := config.MirrorHTTPFlow(targetRequest, rsp, copiedParams); ret != nil {
								generalMap := utils.InterfaceToGeneralMap(ret)
								for k, vRaw := range generalMap {
									v := utils.InterfaceToString(vRaw)
									// duplicated existed params should not be extra info
									if old, ok := existedParams[k]; !ok || old != v {
										extra[k] = v
									}
								}
							}
						}

						if err != nil {
							log.Errorf("exec packet raw failed: %s", err)
							finalResult = &HttpResult{
								Url:         urlStr,
								Request:     reqIns,
								Error:       err,
								RequestRaw:  targetRequest,
								ResponseRaw: rsp,
								//DurationMs:      rspInstance.TraceInfo.GetServerDurationMS(),
								Timestamp:         time.Now().Unix(),
								Payloads:          payloads,
								Source:            config.Source,
								LowhttpResponse:   rspInstance,
								ExtraInfo:         extra,
								RandomChunkedData: requestChunkedData,
							}
							return
						}

						durationMs := int64(time.Since(requestStart).Milliseconds())
						if rspInstance != nil && rspInstance.TraceInfo != nil {
							durationMs = rspInstance.TraceInfo.GetServerDurationMS()
						}
						finalResult = &HttpResult{
							Url:               urlStr,
							Request:           reqIns,
							Error:             err,
							ExtraInfo:         extra,
							RequestRaw:        targetRequest,
							ResponseRaw:       rsp,
							DurationMs:        durationMs,
							ServerDurationMs:  durationMs,
							Timestamp:         time.Now().Unix(),
							Payloads:          payloads,
							Source:            config.Source,
							LowhttpResponse:   rspInstance,
							RandomChunkedData: requestChunkedData,
						}
						if len(rsp) <= 0 {
							finalResult.Error = utils.Error("服务端没有任何返回数据: empty response (timeout empty)")
						}
						if finalResult.Response == nil && rsp != nil {
							// 只解析报文元信息（状态码/头/长度），不修改 rsp。
							// 「不修复数据包」下也要解析，否则 WebFuzzer 结果表的
							// StatusCode/Headers/BodyLength 会全空。
							finalResult.Response, err = utils.ReadHTTPResponseFromBufioReader(bufio.NewReader(bytes.NewBuffer(rsp)), reqIns)
							if err != nil {
								log.Errorf("parse bytes to response failed: %s", err)
							}
						}
					}()
				}

				// MutateHook
				// change the final request
				// if config, return the new requests
				// used for auth / param / post data / etc.
				if config.MutateHook != nil {
					results := config.MutateHook(originRequestRaw)
					if len(results) > 0 {
						for _, r := range results {
							execRequestInstance(r)
						}
						return
					}
				}
				execRequestInstance(originRequestRaw)
			}

			submitTask := func(targetRequest []byte, payloads ...string) {
				if config.Ctx != nil {
					select {
					case <-config.Ctx.Done():
						return
					default:
					}
				}
				// handle batch target
				if config.BatchTarget != "" {
					targetsReplaced := utils.PrettifyListFromStringSplitEx(config.BatchTarget, "\n", ",", "|")
					for _, newTarget := range targetsReplaced {
						isHTTPS := config.IsHttps
						var overrideHost string
						if strings.HasPrefix(strings.ToLower(newTarget), "https://") {
							isHTTPS = true
						} else if strings.HasPrefix(strings.ToLower(newTarget), "http://") {
							isHTTPS = false
						}
						newTargetUrl, err := lowhttp.FixHttpURL(newTarget)
						if err != nil {
							log.Errorf("fix url failed: %s", err)
							continue
						}
						host, port, _ := utils.ParseStringToHostPort(newTargetUrl)
						if (isHTTPS && port != 443) || (!isHTTPS && port != 80) {
							// hide port
							overrideHost = utils.HostPort(host, port)
						} else {
							overrideHost = host
						}
						replacedPacket := lowhttp.ReplaceHTTPPacketHeader(targetRequest, "Host", overrideHost)
						execSubmitTaskWithoutBatchTarget(isHTTPS, overrideHost, replacedPacket, payloads...)
					}
				}
				execSubmitTaskWithoutBatchTarget(false, "", targetRequest, payloads...)
			}

			for _, reqRaw := range ret {
				if config.Ctx != nil {
					select {
					case <-config.Ctx.Done():
						return
					default:
					}
				}

				if config.ForceFuzz {
					var conds []*RegexpMutateCondition
					if len(config.FuzzParams) > 0 {
						conds = append(conds, MutateWithExtraParams(config.FuzzParams))
					}
					if len(config.ExtraRegexpMutateCondition) > 0 {
						conds = append(conds, config.ExtraRegexpMutateCondition...)
					}

					if config.ExtraRegexpMutateConditionGetter != nil {
						paramsGetterHandler := config.ExtraRegexpMutateConditionGetter()
						conds = append(conds, paramsGetterHandler)
					}
					opts := []FuzzConfigOpt{
						Fuzz_WithResultHandler(func(s string, i []string) bool {
							select {
							case <-config.Ctx.Done():
								return false
							default:
							}
							if maxSubmit > 0 && atomic.LoadInt64(requestCounter) >= int64(maxSubmit) {
								return false
							}
							submitTask([]byte(s), i...)
							return true
						}),
					}
					vars := utils2.ExtractorVarsFromPacket(reqRaw, config.IsHttps)
					for k, v := range vars {
						v := v
						opts = append(opts, Fuzz_WithExtraFuzzTagHandler(k, func(s string) []string {
							return []string{v}
						}))
					}
					if config.ForceFuzzDangerous {
						opts = append(opts, Fuzz_WithEnableDangerousTag())
					}
					if config.FuzzParams != nil && len(config.FuzzParams) > 0 {
						opts = append(opts, Fuzz_WithParams(config.FuzzParams))
					}
					opts = append(opts, config.ExtraFuzzOption...)
					_, err := FuzzTagExec(string(reqRaw), opts...)
					if err != nil {
						finalResult := &HttpResult{
							Error: utils.Errorf("fuzz tag exec failed: %s", err),
						}
						cache.SafeFeed(finalResult)
						//cache.In <- finalResult
						return
					}
				} else {
					submitTask(reqRaw)
				}
			}
			wg.Wait()
		}()
		return results, nil
	case []string:
		var results [][]byte
		for _, req := range ret {
			results = append(results, []byte(req))
		}
		return _httpPool(results, opts...)
	case string:
		return _httpPool([][]byte{
			[]byte(ret),
		}, opts...)
	case []byte:
		return _httpPool([][]byte{ret}, opts...)
	default:
		return nil, utils.Errorf("unsupported param type: %v", reflect.TypeOf(i))
	}
}

var HttpPoolExports = map[string]interface{}{
	"Pool": _httpPool,

	// 选项
	"https":              _httpPool_IsHttps,
	"size":               _httpPool_SetSize,
	"host":               _httpPool_Host,
	"port":               _httpPool_Port,
	"proxy":              _httpPool_proxies,
	"perRequestTimeout":  _httpPool_PerRequestTimeout,
	"rawMode":            _httpPool_RawMode,
	"redirectTimes":      _httpPool_redirectTimes,
	"noRedirect":         _httpPool_noRedirects,
	"context":            _httpPool_SetContext,
	"fuzz":               _httpPool_SetForceFuzz,
	"fuzzParams":         _httpPool_SetFuzzParams,
	"noFixContentLength": _httpPool_noFixContentLength,
	"connPool":           _httpPool_withConnPool,
}

var (
	WithPoolOpt_noFixContentLength         = _httpPool_noFixContentLength
	WithPoolOpt_Proxy                      = _httpPool_proxies
	WithPoolOpt_FromPlugin                 = _httpPool_fromPlugin
	WithPoolOpt_SNI                        = _httpPool_sni
	WithPoolOpt_Timeout                    = _httpPool_PerRequestTimeout
	WithPoolOpt_DialTimeout                = _httpPool_DialTimeout
	WithPoolOpt_Concurrent                 = _httpPool_SetSize
	WithPoolOpt_SizedWaitGroup             = _httpPool_SetSizedWaitGroup
	WithPoolOpt_Addr                       = _httpPool_Host
	WithPoolOpt_Port                       = _httpPool_Port
	WithPoolOpt_RedirectTimes              = _httpPool_redirectTimes
	WithPoolOpt_RawMode                    = _httpPool_RawMode
	ExecPool                               = _httpPool
	WithPoolOpt_Https                      = _httpPool_IsHttps
	WithPoolOpt_RuntimeId                  = _httpPool_runtimeId
	WithPoolOpt_GmTLS                      = _httpPool_IsGmTLS
	WithPoolOpt_RandomJA3                  = _httpPool_RandomJA3
	WithPoolOpt_NoFollowRedirect           = _httpPool_SetNoFollowRedirect
	WithPoolOpt_FollowJSRedirect           = _httpPool_SetFollowJSRedirect
	WithPoolOpt_Context                    = _httpPool_SetContext
	WithPoolOpt_ForceFuzz                  = _httpPool_SetForceFuzz
	WithPoolOpt_ForceFuzzDangerous         = _httpPool_SetForceFuzzDangerous
	WithPoolOpt_FuzzParams                 = _httpPool_SetFuzzParams
	WithPoolOpt_ExtraMutateCondition       = _httpPool_extraMutateCondition
	WithPoolOpt_ExtraMutateConditionGetter = _httpPool_extraMutateConditionGetter
	WithPoolOpt_DelayMinSeconds            = _httpPool_DelayMinSeconds
	WithPoolOPt_DelayMaxSeconds            = _httpPool_DelayMaxSeconds
	WithPoolOPt_DelaySeconds               = _httpPool_DelaySeconds
	WithPoolOpt_HookCodeCaller             = _hoopPool_SetHookCaller
	WithPoolOpt_MutateHook                 = _httpPool_MutateHook
	WithPoolOpt_MutateWithMethods          = _httpPool_MutateHookWithYPBStruct
	WithPoolOpt_Source                     = _httpPool_Source
	WithPoolOpt_NamingContext              = _httpPool_namingContext
	WithPoolOpt_RetryTimes                 = _httpPool_Retry
	WithPoolOpt_MaxContentLength           = _httpPool_MaxContentLength
	WithPoolOpt_RetryInStatusCode          = _httpPool_RetryInStatusCode
	WithPoolOpt_RetryNotInStatusCode       = _httpPool_RetryNotInStatusCode
	WithPoolOpt_RetryWaitTime              = _httpPool_RetryWaitTime
	WithPoolOpt_RetryMaxWaitTime           = _httpPool_RetryMaxWaitTime
	WithPoolOpt_DNSServers                 = _httpPool_DNSServers
	WithPoolOpt_EtcHosts                   = _httpPool_EtcHosts
	WithPoolOpt_NoSystemProxy              = _httpPool_NoSystemProxy
	WithPoolOpt_RequestCountLimiter        = _httpPool_RequestCountLimiter
	WithPoolOpt_UseConnPool                = _httpPool_withConnPool
	WithPoolOpt_ConnPool                   = _httpPool_ConnPool
	WithPoolOpt_ExternSwitch               = _httpPool_ExternSwitch
	WithPoolOpt_WithPayloads               = _httpPool_withPayloads
	WithPoolOpt_RandomSession              = _httpPool_withRandomSession
	WithPoolOpt_DisableSession             = _httpPool_withDisableSession
	WithPoolOpt_SaveHTTPFlow               = _httpPool_withSaveHTTPFlow
	WithPoolOpt_EnableRandomChunked        = _httpPool_enableRandomChunked
	WithPoolOpt_AutoDetectSSE              = _httpPool_AutoDetectSSE
	WithPoolOpt_RandomChunkedLength        = _httpPool_RandomChunkedLength
	WithPoolOpt_RandomChunkDelayTime       = _httpPool_RandomChunkDelayTime
	WithPoolOpt_NoReadMultiResponse        = _httpPool_NoReadMultiResponse
)
