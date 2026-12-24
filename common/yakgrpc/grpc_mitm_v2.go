//go:build !yakit_exclude

package yakgrpc

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/minimartian"
	"github.com/yaklang/yaklang/common/utils/netutil"
	"github.com/yaklang/yaklang/common/yak/yaklib"

	"github.com/davecgh/go-spew/spew"
	"github.com/samber/lo"
	"github.com/segmentio/ksuid"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/crep"
	"github.com/yaklang/yaklang/common/crep/trafficguard"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/mutate"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httpctx"
	"github.com/yaklang/yaklang/common/utils/omap"
	"github.com/yaklang/yaklang/common/yak"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
	"github.com/yaklang/yaklang/common/yakgrpc/mitmv2"
	"github.com/yaklang/yaklang/common/yakgrpc/model"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

var (
	Hijack_List_Add    = "add"
	Hijack_List_Delete = "delete"
	Hijack_List_Update = "update"
	Hijack_List_Reload = "reload"
)

var (
	Hijack_Status_Request  = "hijacking request"
	Hijack_Status_Response = "hijacking response"
	Hijack_Status_Waiting  = "wait hijack"
	Hijack_Status_WS       = "hijacking ws"
)

const mitmRequestHijackAtTimingKey = "yakit_mitm_request_hijack_at_unix_ms"

// wrapMITMV2ExtraIncomingConn preserves the generic extra-connection contract:
// an arbitrary injected net.Conn is still a normal proxy frontend connection.
// Only producers that explicitly implement minimartian.TransparentConn may
// provide an original destination and bypass frontend SOCKS5 detection.
func wrapMITMV2ExtraIncomingConn(conn net.Conn, strongHostLocalAddr string) (*minimartian.WrapperedConn, error) {
	if conn == nil {
		return nil, utils.Error("mitm: extra incoming connection is nil")
	}

	transparentConn, ok := conn.(minimartian.TransparentConn)
	if !ok {
		return minimartian.NewWrapperedConnWithStrongLocalHost(conn, strongHostLocalAddr, nil), nil
	}

	originalAddr := transparentConn.OriginalDestination()
	if originalAddr == nil {
		return nil, utils.Error("mitm: transparent incoming connection has no original destination")
	}
	originalDestination := originalAddr.String()
	targetHost, targetPort, err := utils.ParseStringToHostPort(originalDestination)
	if err != nil {
		return nil, utils.Errorf("mitm: transparent incoming connection has invalid original destination %q: %v", originalDestination, err)
	}
	if targetHost == "" || targetPort <= 0 {
		return nil, utils.Errorf("mitm: transparent incoming connection has invalid original destination %q", originalDestination)
	}

	return minimartian.NewWrapperedConnWithStrongLocalHostAndOriginalDestination(
		conn,
		strongHostLocalAddr,
		originalDestination,
		nil,
	), nil
}

// prepareMITMBareRequestForStorage stores original requests with the same
// fuzzable representation used by MITM and HTTPFlow. No bytes are truncated:
// editor-facing bodies above D become engine sidecars. Inline binary bodies
// are measured after their exact {{unquote}} expansion.
func prepareMITMBareRequestForStorage(packet []byte) (stored []byte, externalized bool, originalBodyLen, limit int, err error) {
	limit = yakit.GetMaxHTTPFlowRequestBodyInDBBytes()
	stored, externalized, originalBodyLen, err = yakit.PrepareFuzzableHTTPRequestForStorage(packet)
	return stored, externalized, originalBodyLen, limit, err
}

func cacheModifiedPlainResponseBytes(req *http.Request, plainResponse []byte) {
	if len(plainResponse) == 0 || !httpctx.GetResponseIsModified(req) {
		return
	}
	httpctx.SetPlainResponseBytes(req, plainResponse)
}

func splitMITMMirrorResponseView(plainResponse []byte) (string, []byte) {
	return lowhttp.SplitHTTPHeadersAndBodyFromPacketView(plainResponse)
}

func snapshotMITMMirrorHookBody(bodyView []byte) []byte {
	return bytes.Clone(bodyView)
}

func newMITMPlainResponseLoader(req *http.Request) func() []byte {
	var (
		once          sync.Once
		plainResponse []byte
	)
	return func() []byte {
		once.Do(func() {
			if httpctx.GetResponseIsModified(req) {
				plainResponse = httpctx.GetHijackedResponseBytes(req)
			} else {
				plainResponse = httpctx.GetPlainResponseBytes(req)
				if len(plainResponse) <= 0 {
					plainResponse = decodeAndCachePlainResponseBytes(req, httpctx.GetBareResponseBytes(req))
				}
			}
			cacheModifiedPlainResponseBytes(req, plainResponse)
		})
		return plainResponse
	}
}

func getMITMMirrorPlainResponseBytes(req *http.Request, requireIndependent bool) []byte {
	if !requireIndependent && !httpctx.GetResponseIsModified(req) {
		if plainResponse := httpctx.GetPlainResponseBytes(req); len(plainResponse) > 0 {
			return plainResponse
		}
		if fixedResponse := httpctx.GetFixedResponseBytes(req); len(fixedResponse) > 0 {
			return fixedResponse
		}
	}
	return newMITMPlainResponseLoader(req)()
}

// getMITMPlainOriginResponseBytes decodes the unmodified wire response for
// afterRequest's originRsp argument. httpctx.GetPlainResponseBytes cannot be
// used here because it may already hold a response rewritten by a hook,
// replacer or manual hijack; decoding the bare packet keeps originRsp as the
// original response while still removing gzip/chunked encoding.
func getMITMPlainOriginResponseBytes(req *http.Request) []byte {
	if req == nil {
		return nil
	}
	wire := httpctx.GetBareResponseBytes(req)
	if len(wire) <= 0 {
		return nil
	}
	return lowhttp.DeletePacketEncoding(wire)
}

// getMITMPlainOriginRequestBytes decodes the unmodified wire request for
// beforeRequest's originReq argument. The plain request cache cannot be used
// because it may already hold a request rewritten by a hook, replacer or
// manual hijack; decoding the bare packet keeps originReq as the original
// request while still removing gzip/chunked encoding.
func getMITMPlainOriginRequestBytes(req *http.Request) []byte {
	if req == nil {
		return nil
	}
	wire := httpctx.GetBareRequestBytes(req)
	if len(wire) <= 0 {
		return nil
	}
	return lowhttp.DeletePacketEncoding(wire)
}

var (
	mitmPluginCallerGlobalMu sync.RWMutex
	mitmPluginCallerGlobal   *yak.MixPluginCaller
	// 添加生命周期通知机制
	mitmPluginCallerNotifyChan chan struct{}
)

func registerMITMPluginCallerGlobal(caller *yak.MixPluginCaller) chan struct{} {
	notify := make(chan struct{})
	mitmPluginCallerGlobalMu.Lock()
	mitmPluginCallerGlobal = caller
	mitmPluginCallerNotifyChan = notify
	mitmPluginCallerGlobalMu.Unlock()
	return notify
}

func unregisterMITMPluginCallerGlobal(caller *yak.MixPluginCaller, notify chan struct{}) {
	mitmPluginCallerGlobalMu.Lock()
	if mitmPluginCallerGlobal == caller && mitmPluginCallerNotifyChan == notify {
		mitmPluginCallerGlobal = nil
		mitmPluginCallerNotifyChan = nil
	}
	mitmPluginCallerGlobalMu.Unlock()
	close(notify)
}

func loadMITMPluginCallerGlobal() (*yak.MixPluginCaller, chan struct{}) {
	mitmPluginCallerGlobalMu.RLock()
	caller, notify := mitmPluginCallerGlobal, mitmPluginCallerNotifyChan
	mitmPluginCallerGlobalMu.RUnlock()
	return caller, notify
}

func (s *Server) MITMV2(stream ypb.Yak_MITMV2Server) error {
	defer func() {
		if err := recover(); err != nil {
			log.Errorf("mitm panic... %v", err)
		}
	}()

	var mServer *crep.MITMServer
	var streamSendMu sync.Mutex

	send := func(rsp *ypb.MITMV2Response) (sendError error) {
		defer func() {
			if err := recover(); err != nil {
				rspRaw, _ := json.Marshal(rsp)
				spew.Dump(rspRaw)
				sendError = utils.Errorf("send error: %s", err)
			}
		}()

		streamSendMu.Lock()
		defer streamSendMu.Unlock()
		sendError = stream.Send(safeUTF8MITMV2Resp(rsp))
		return
	}
	sendLogged := func(rsp *ypb.MITMV2Response) {
		err := send(rsp)
		if err != nil {
			log.Errorf("send mitm response error: %v", err)
		}
	}
	notifyMITMStartFailed := func(reason string) {
		reason = strings.TrimSpace(reason)
		if reason == "" {
			return
		}
		sendLogged(&ypb.MITMV2Response{
			HaveNotification:    true,
			NotificationContent: []byte(fmt.Sprintf("启动 MITM 服务器 ERROR!\n%v", reason)),
		})
	}

	execFeedback := yak.YakitCallerIf(func(result *ypb.ExecResult) error {
		return send(&ypb.MITMV2Response{Message: result, HaveMessage: true})
	})

	feedbackToUser := feedbackFactory(s.GetProjectDatabase(), execFeedback, false, "")

	getPlainRequestBytes := getMITMDisplayRequestBytes
	firstReq, err := stream.Recv()
	if err != nil {
		return utils.Errorf("recv first req failed: %s", err)
	}
	feedbackToUser("接收到 MITM 启动参数 / receive mitm config request")

	getDownstreamProxy := func(request *ypb.MITMV2Request) ([]string, map[string][]string, error) {
		downstreamProxy := strings.TrimSpace(request.GetDownstreamProxy())
		// 容错处理一下代理
		downstreamProxy = strings.Trim(downstreamProxy, `":`)
		if downstreamProxy == "0" {
			downstreamProxy = ""
		}
		downstreamProxys := strings.Split(downstreamProxy, ",")
		var (
			proxys      []string
			proxyErrors []string // 格式错误等致命错误
		)
		for _, proxy := range downstreamProxys {
			if strings.TrimSpace(proxy) == "" {
				continue
			}
			proxyUrl, err := parseDownstreamProxy(proxy)
			if err != nil {
				errMsg := fmt.Sprintf("下游代理检测失败 / downstream proxy failed:[%v] %v", proxy, err)
				log.Errorf("代理检测失败 / proxy check failed:[%v] %v", proxy, err)
				feedbackToUser(errMsg)
				proxyErrors = append(proxyErrors, errMsg)
				continue
			}
			proxys = append(proxys, proxyUrl.String())
		}
		// 如果全部是致命错误（格式等），依然报错；连通性失败只告警不阻塞
		if len(proxys) == 0 && len(proxyErrors) > 0 {
			return nil, nil, utils.Errorf(strings.Join(proxyErrors, "; "))
		}
		ruleID := strings.TrimSpace(request.GetDownstreamProxyRuleId())
		var routeMap map[string][]string
		if ruleID != "" {
			cfg, err := yakit.GetGlobalProxyRulesConfig()
			if err != nil {
				return nil, nil, err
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
			var (
				rule         *ypb.ProxyRoute
				ruleDisabled bool
			)
			for _, r := range cfg.GetRoutes() {
				if r == nil || !strings.EqualFold(r.GetId(), ruleID) {
					continue
				}
				if r.GetDisabled() {
					ruleDisabled = true
					break
				}
				rule = r
				break
			}
			if rule == nil {
				if ruleDisabled {
					feedbackToUser(fmt.Sprintf("代理规则已禁用 / proxy rule disabled: %s", ruleID))
				} else {
					feedbackToUser(fmt.Sprintf("未找到代理规则 / proxy rule not found: %s", ruleID))
				}
			} else {
				ruleProxies := make([]string, 0, len(rule.GetEndpointIds()))
				for _, endpointID := range rule.GetEndpointIds() {
					if url := strings.TrimSpace(endpointURLByID[endpointID]); url != "" {
						ruleProxies = append(ruleProxies, url)
					}
				}
				ruleProxies = lo.Uniq(ruleProxies)
				for _, pattern := range rule.GetPatterns() {
					pattern = strings.TrimSpace(pattern)
					if pattern == "" {
						continue
					}

					// Support bypass rule pattern with a leading '!': e.g. "!example.com" / "!*.example.com".
					// Bypass patterns do not require any proxy endpoints and are handled by minimartian.Proxy.
					if strings.HasPrefix(pattern, "!") {
						if routeMap == nil {
							routeMap = make(map[string][]string)
						}
						routeMap[pattern] = nil
						continue
					}

					// Normal route pattern requires valid proxy endpoints.
					if len(ruleProxies) == 0 {
						continue
					}
					if routeMap == nil {
						routeMap = make(map[string][]string)
					}
					routeMap[pattern] = append(routeMap[pattern], ruleProxies...)
				}
			}
		}
		proxys = lo.Uniq(proxys)
		return proxys, routeMap, nil
	}
	var (
		host                                    = "127.0.0.1"
		port                                    = 8089
		packetLimit                             = 8 * 10 * 1000 * 1000 // 80M
		enableGMTLS                             = firstReq.GetEnableGMTLS()
		preferGMTLS                             = firstReq.GetPreferGMTLS()
		onlyGMTLS                               = firstReq.GetOnlyEnableGMTLS()
		proxyUsername                           = firstReq.GetProxyUsername()
		proxyPassword                           = firstReq.GetProxyPassword()
		dnsServers                              = firstReq.GetDnsServers()
		enableHostsMappingBeforeDownstreamProxy = firstReq.GetEnableHostsMappingBeforeDownstreamProxy()
		disableSystemProxy                      = firstReq.GetDisableSystemProxy()
		forceDisableKeepAlive                   = firstReq.GetForceDisableKeepAlive()
		disableCACertPage                       = firstReq.GetDisableCACertPage()
		disableWebsocketCompression             = firstReq.GetDisableWebsocketCompression()
		randomJA3                               = firstReq.GetRandomJA3()
		sni                                     = firstReq.GetSNI()
		overwriteSNI                            = firstReq.GetOverwriteSNI()
		filterWebSocket                         = utils.NewBool(firstReq.GetFilterWebsocket())
		pluginConcurrency                       = firstReq.GetPluginConcurrency()
		disableTrafficGuard                     = utils.NewBool(firstReq.GetDisableTrafficGuard())
	)

	if firstReq.GetHost() != "" {
		host = firstReq.GetHost()
	}

	if firstReq.GetPort() > 0 {
		port = int(firstReq.GetPort())
	}

	if pluginConcurrency <= 0 {
		pluginConcurrency = 20
	}
	addr := fmt.Sprintf("%s:%d", host, port)
	downstreamProxy, downstreamProxyRoutes, err := getDownstreamProxy(firstReq)
	if err != nil {
		notifyMITMStartFailed(err.Error())
		log.Errorf("close mitm server for %s, reason: %v", addr, err)
		return err
	}
	hostMapping := make(map[string]string)
	for _, pair := range firstReq.GetHosts() {
		hostMapping[pair.GetKey()] = pair.GetValue()
	}
	for _, pair := range firstReq.GetHostsMapping() {
		hostMapping[pair.GetKey()] = pair.GetValue()
	}

	sniMapping := make(map[string]string)
	for _, pair := range firstReq.GetSNIMapping() {
		sniMapping[pair.GetKey()] = pair.GetValue()
	}

	if !firstReq.GetEnableProxyAuth() {
		// 如果用户名密码不启用，设置为空
		proxyUsername = ""
		proxyPassword = ""
	}

	// restriction for username
	if strings.Contains(proxyUsername, ":") {
		return utils.Errorf("proxy username cannot contains ':'")
	}

	streamCtx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	pipelineTracker := newMITMPipelineTracker(ksuid.New().String())
	s.mitmDiagnostics.Store(pipelineTracker.sessionID, pipelineTracker)
	releaseDiagnostics := func() {
		s.mitmDiagnostics.Delete(pipelineTracker.sessionID)
		pipelineTracker.close()
	}
	stopDiagnosticsCleanup := context.AfterFunc(streamCtx, releaseDiagnostics)
	defer func() {
		if stopDiagnosticsCleanup() {
			releaseDiagnostics()
		}
	}()

	log.Infof("start to create mitm server instance for %v", addr)

	projectDB, profileDB := s.GetProjectDatabase(), s.GetProfileDatabase()
	session, unregister := mitmv2.Sessions.Begin(streamCtx, projectDB.DB(), mitmv2.Info{
		ID: pipelineTracker.sessionID, Host: host, Port: port, ExtraPorts: firstReq.GetExtraPorts(),
	})
	defer unregister()

	// Only the command loop writes these pointers. In-flight traffic keeps
	// its previous compiled matchers while a new snapshot is being built.
	var filterManager, hijackFilterManager atomic.Pointer[MITMFilter]
	filterManager.Store(GetMITMFilterManager(projectDB, profileDB))
	hijackFilterManager.Store(GetMITMHijackFilterManager(projectDB))
	var replacer atomic.Pointer[yakit.MitmReplacer]
	replacer.Store(yakit.NewMITMReplacerFromDB(profileDB))

	snapshot := func() *ypb.MITMV2Response {
		return &ypb.MITMV2Response{
			JustFilter:          true,
			FilterData:          filterManager.Load().Data,
			JustContentReplacer: true,
			Replacers:           replacer.Load().GetRules(),
		}
	}

	feedbackToUser("初始化过滤器... / initializing filters")

	mitmPluginCaller, err := yak.NewMixPluginCaller()
	if err != nil {
		return utils.Errorf("create mitm plugin manager failed: %s", err)
	}
	mitmPluginCaller.SetFeedback(execFeedback)
	mitmPluginCaller.SetDividedContext(true)
	mitmPluginCaller.SetConcurrent(int(pluginConcurrency))
	mitmPluginCaller.SetLoadPluginTimeout(consts.GetGlobalCallerLoadPluginTimeout())
	mitmPluginCaller.SetCallPluginTimeout(consts.GetGlobalCallerCallPluginTimeout())

	mitmPluginCallerNotify := registerMITMPluginCallerGlobal(mitmPluginCaller)
	defer func() {
		unregisterMITMPluginCallerGlobal(mitmPluginCaller, mitmPluginCallerNotify)
	}()

	allProxies := append([]string{}, downstreamProxy...)
	for _, proxies := range downstreamProxyRoutes {
		allProxies = append(allProxies, proxies...)
	}
	allProxies = lo.Uniq(allProxies)
	if len(allProxies) > 0 {
		mitmPluginCaller.SetProxy(allProxies...)
	}

	buildGlobalHotPatchCaller := func() (*yak.MixPluginCaller, error) {
		caller, err := yak.NewMixPluginCaller()
		if err != nil {
			return nil, err
		}
		caller.SetFeedback(execFeedback)
		caller.SetDividedContext(true)
		caller.SetConcurrent(int(pluginConcurrency))
		caller.SetLoadPluginTimeout(consts.GetGlobalCallerLoadPluginTimeout())
		caller.SetCallPluginTimeout(consts.GetGlobalCallerCallPluginTimeout())
		if len(allProxies) > 0 {
			caller.SetProxy(allProxies...)
		}
		return caller, nil
	}
	globalHotPatchCaller, err := buildGlobalHotPatchCaller()
	if err != nil {
		return utils.Errorf("create global hotpatch caller failed: %s", err)
	}
	hotPatchPipeline := newMitmGlobalHotPatchPipeline(streamCtx, mitmPluginCaller, globalHotPatchCaller, buildGlobalHotPatchCaller)

	cacheDebounce, _ := lo.NewDebounce(1*time.Second, func() {
		sendLogged(&ypb.MITMV2Response{
			HaveNotification:    true,
			NotificationContent: []byte("MITM 插件去重缓存已重置"),
		})
	})

	clearPluginHTTPFlowCache := func() {
		if mitmPluginCaller != nil {
			mitmPluginCaller.ResetFilter()
		}
		cacheDebounce()
	}

	hijackManger := newManualHijackManager()
	hijackManger.setHijackToManual(hijackFilterManager.Load().Data.GetHijackToManual())
	hijackListReload := func() {
		sendLogged(&ypb.MITMV2Response{
			ManualHijackListAction: Hijack_List_Reload,
			ManualHijackList:       hijackManger.getHijackingTaskInfo(),
		})
	}

	hijackListFeedback := func(action string, resp ...*ypb.SingleManualHijackInfoMessage) {
		for _, message := range resp { // utf8 check
			if !utf8.Valid(message.Request) {
				// Multipart conversion evaluates every part independently, so only
				// invalid UTF-8 part bodies become editable {{unquote}} values.
				message.Request = lowhttp.ConvertHTTPRequestToFuzzTag(message.Request)
			}

			if !utf8.Valid(message.Response) {
				message.Response = lowhttp.ConvertHTTPRequestToFuzzTag(message.Response)
				// Mark this task as having binary response converted to {{unquote}} fuzztag
				hijackManger.fuzztagConvertedTask.Set(message.TaskID, true)
			}

			if !utf8.Valid(message.Payload) {
				message.Payload = lowhttp.ConvertHTTPRequestToFuzzTag(message.Payload)
			}
		}
		// A task can be registered by either manual mode or a one-off conditional
		// hijack. Registered conditional tasks must be visible without promoting
		// the whole session to manual mode.
		sendLogged(&ypb.MITMV2Response{
			ManualHijackListAction: action,
			ManualHijackList:       resp,
		})
	}

	// Both stream messages and in-process commands run on this session's
	// single consumer. A reply goes to the caller, events to the owner.
	handleCommand := func(reqInstance *ypb.MITMV2Request) (*ypb.MITMV2Response, error) {
		if reqInstance.GetRecoverContext() {
			return snapshot(), nil
		}
		if reqInstance.GetResetFilter() || reqInstance.GetUpdateFilter() {
			data := reqInstance.GetFilterData()
			if reqInstance.GetResetFilter() {
				data = defaultMITMFilterData
			}
			next := NewMITMFilter(data)
			next.db = projectDB
			if err := next.SaveToDb(); err != nil {
				return nil, err
			}
			filterManager.Store(next)
			clearPluginHTTPFlowCache()
			if reqInstance.GetResetFilter() {
				return &ypb.MITMV2Response{JustFilter: true, FilterData: data}, nil
			}
			return snapshot(), nil
		}
		if reqInstance.GetSetContentReplacers() {
			next := yakit.NewMITMReplacer(func() []*ypb.MITMContentReplacer { return reqInstance.GetReplacers() })
			rules := next.GetRules()
			if rules == nil {
				rules = []*ypb.MITMContentReplacer{}
			}
			raw, err := json.Marshal(rules)
			if err != nil {
				return nil, err
			}
			if err := yakit.SetKey(profileDB, yakit.MITMReplacerKeyRecords, string(raw)); err != nil {
				return nil, err
			}
			replacer.Store(next)
			clearPluginHTTPFlowCache()
			return snapshot(), nil
		}

		// 自动加载所有 MITM 插件（基础插件）
		if reqInstance.GetSetPluginMode() {
			clearPluginHTTPFlowCache()
			if len(reqInstance.GetInitPluginNames()) > 0 {
				plugins := reqInstance.GetInitPluginNames()

				sendLogged(&ypb.MITMV2Response{HaveLoadingSetter: true, LoadingFlag: true})
				swg := utils.NewSizedWaitGroup(50)
				var failedCount, successCount atomic.Int64
				startTime := time.Now()
				for _, script := range yakit.QueryYakScriptByNames(profileDB, plugins...) {
					swg.Add()
					script := script
					go func() {
						defer swg.Done()
						err := mitmPluginCaller.LoadPluginEx(
							streamCtx,
							script, reqInstance.GetYakScriptParams()...,
						)
						if err != nil {
							failedCount.Add(1)
							log.Errorf("load %v failed: %s", script.ScriptName, err)
						} else {
							successCount.Add(1)
						}
					}()
				}
				swg.Wait()
				duration := time.Now().Sub(startTime).Seconds()
				sendLogged(&ypb.MITMV2Response{HaveLoadingSetter: true, LoadingFlag: false})
				sendLogged(&ypb.MITMV2Response{HaveNotification: true, NotificationContent: []byte(fmt.Sprintf(
					"初始化加载插件完成，加载成功【%v】个，失败【%v】个, 共耗时 %f 秒。", successCount.Load(), failedCount.Load(), duration,
				))})
			}
			clearPluginHTTPFlowCache()
			return nil, nil
		}

		// 设置中间人插件
		if reqInstance.GetSetYakScript() {
			clearPluginHTTPFlowCache()
			var loadErr error
			script, _ := yakit.GetYakScript(profileDB, reqInstance.GetYakScriptID())
			if script != nil {
				if script.Type == "mitm" || script.Type == "port-scan" {
					log.Infof("start to load yakScript[%v]: %v 's capabilities", script.ID, script.ScriptName)
					loadErr = mitmPluginCaller.LoadPluginEx(streamCtx, script, reqInstance.GetYakScriptParams()...)
					if loadErr != nil {
						if len(script.GetParams()) > 0 {
							sendLogged(&ypb.MITMV2Response{HaveNotification: true, NotificationContent: []byte(fmt.Sprintf(
								"加载插件【%s】，参数【%v】失败", script.ScriptName, reqInstance.GetYakScriptParams(),
							))})
						}
						log.Error(loadErr)
					}
				}
			} else if reqInstance.GetYakScriptContent() != "" {
				hotPatchScript := reqInstance.GetYakScriptContent()
				log.Info("start to load yakScriptContent content")
				err := mitmPluginCaller.LoadHotPatch(streamCtx, reqInstance.GetYakScriptParams(), hotPatchScript)
				if err != nil {
					if strings.Contains(err.Error(), "YakVM Panic:") {
						splitErr := strings.SplitN(err.Error(), "YakVM Panic:", 2)
						err = utils.Error(splitErr[1])
					}
					loadErr = err
					sendLogged(&ypb.MITMV2Response{HaveNotification: true, NotificationContent: []byte(fmt.Sprintf("mitm load hotpatch script error:%v", err))})
				}
			}

			return &ypb.MITMV2Response{
				GetCurrentHook: true,
				Hooks:          mitmPluginCaller.GetNativeCaller().GetCurrentHooksGRPCModel(),
			}, loadErr
		}

		if reqInstance.GetSetClearMITMPluginContext() {
			clearPluginHTTPFlowCache()
			return nil, nil
		}

		if reqInstance.GetRemoveHook() {
			clearPluginHTTPFlowCache()
			mitmPluginCaller.GetNativeCaller().Remove(reqInstance.GetRemoveHookParams())
			return &ypb.MITMV2Response{
				GetCurrentHook: true,
				Hooks:          mitmPluginCaller.GetNativeCaller().GetCurrentHooksGRPCModel(),
			}, nil
		}

		if reqInstance.GetGetCurrentHook() {
			return &ypb.MITMV2Response{
				GetCurrentHook: true,
				Hooks:          mitmPluginCaller.GetNativeCaller().GetCurrentHooksGRPCModel(),
			}, nil
		}
		if reqInstance.GetUpdateHijackFilter() {
			hijackManger.setHijackToManual(reqInstance.GetHijackFilterData().GetHijackToManual())
			hijackFilterManager.Store(NewMITMFilter(reqInstance.HijackFilterData))
			return nil, nil
		}

		// 是否过滤ws
		if reqInstance.GetUpdateFilterWebsocket() {
			filterWebSocket.SetTo(reqInstance.GetFilterWebsocket())
			return nil, nil
		}

		// 运行中热更新内置 TrafficGuard 扫描开关
		if reqInstance.GetUpdateDisableTrafficGuard() {
			disableTrafficGuard.SetTo(reqInstance.GetDisableTrafficGuard())
			log.Infof("MITMV2 update DisableTrafficGuard to %v", reqInstance.GetDisableTrafficGuard())
			return nil, nil
		}

		// 运行时更新代理
		if reqInstance.GetSetDownstreamProxy() {
			downstreamProxy, downstreamProxyRoutes, err := getDownstreamProxy(reqInstance)
			if err == nil && mServer != nil {
				err = mServer.Configure(
					crep.MITM_SetDownstreamProxy(downstreamProxy...),
					crep.MITM_SetDownstreamProxyRoutes(downstreamProxyRoutes),
				)
				if err != nil {
					feedbackToUser(fmt.Sprintf("设置下游代理失败 / set downstream proxy failed: %v", err))
					log.Errorf("set downstream proxy failed: %s", err)
					return nil, err
				}
				allProxies = append([]string{}, downstreamProxy...)
				for _, proxies := range downstreamProxyRoutes {
					allProxies = append(allProxies, proxies...)
				}
				allProxies = lo.Uniq(allProxies)
				if len(allProxies) > 0 {
					mitmPluginCaller.SetProxy(allProxies...)
					if global := hotPatchPipeline.getGlobalCaller(); global != nil {
						global.SetProxy(allProxies...)
					}
				}
				if len(downstreamProxyRoutes) > 0 {
					feedbackToUser(fmt.Sprintf("设置代理规则成功 / set downstream proxy routes successful: %v", reqInstance.GetDownstreamProxyRuleId()))
				} else {
					feedbackToUser(fmt.Sprintf("设置下游代理成功 / set downstream proxy successful: %v", downstreamProxy))
				}
			}
			return nil, err
		}

		// 运行时更新系统代理开关
		if reqInstance.GetSetDisableSystemProxy() {
			if mServer != nil {
				err := mServer.Configure(crep.MITM_SetDisableSystemProxy(reqInstance.GetDisableSystemProxy()))
				if err != nil {
					feedbackToUser(fmt.Sprintf("设置系统代理开关失败 / set disable system proxy failed: %v", err))
					log.Errorf("set disable system proxy failed: %s", err)
					return nil, err
				} else {
					if reqInstance.GetDisableSystemProxy() {
						feedbackToUser("已禁用系统代理 / system proxy disabled")
					} else {
						feedbackToUser("已启用系统代理 / system proxy enabled")
					}
				}
			}
			return nil, nil
		}

		if reqInstance.GetSetAutoForward() {
			autoForwardValue := reqInstance.GetAutoForwardValue()
			hijackManger.setCanRegister(!autoForwardValue)
			return nil, nil
		}

		if reqInstance.GetRecoverManualHijack() {
			hijackListReload()
			return nil, nil
		}

		if reqInstance.GetManualHijackControl() {
			hijackManger.unicast(reqInstance.GetManualHijackMessage())
			return nil, nil
		}
		return nil, nil
	}

	feedbackToUser("创建 MITM 服务器 / creating mitm server")

	/*
		设置数据包计数器
	*/
	count := 0
	packetCountLock := new(sync.Mutex)
	addCounter := func() {
		packetCountLock.Lock()
		defer packetCountLock.Unlock()
		count++
	}

	// 缓存 Websocket ID (当前程序的指针，一般不太会有问题)
	/*
		真正开始劫持的函数，以下内容分别针对
		1. 劫持 Websocket 的请求和响应
		2. 劫持普通 HTTP 的请求和响应
		3. 镜像 HTTP 请求和响应
	*/
	var wshashFrameIndexLock sync.Mutex
	wshashFrameIndex := make(map[string]int)
	requireWsFrameIndexByWSHash := func(i string) int {
		/*这个函数目前用在 Hijack 里面，不太需要加锁，因为 mitmLock 已经一般生效了*/
		wshashFrameIndexLock.Lock()
		defer wshashFrameIndexLock.Unlock()
		result, ok := wshashFrameIndex[i]
		if !ok {
			wshashFrameIndex[i] = 1
			return 1
		}
		wshashFrameIndex[i] = result + 1
		return wshashFrameIndex[i]
	}

	handleHijackWsResponse := func(raw []byte, req *http.Request, rsp *http.Response, ts int64) (finalResult []byte) {
		defer func() {
			if err := recover(); err != nil {
				log.Errorf("(ws) hijack response error: %s", err)
				utils.PrintCurrentGoroutineRuntimeStack()
			}
		}()

		/* 这儿比单纯劫持响应要简单的多了 */
		originRspRaw := raw[:]
		finalResult = originRspRaw

		if filterWebSocket.IsSet() {
			return originRspRaw
		}

		wshash := httpctx.GetWebsocketRequestHash(req)
		if wshash == "" {
			wshash = utils.CalcSha1(fmt.Sprintf("%p", req), fmt.Sprintf("%p", rsp), ts)
		}

		defer func() {
			wsFlow := yakit.BuildWebsocketFlow(true, wshash, requireWsFrameIndexByWSHash(wshash), finalResult[:])
			replacer.Load().HookColorWs(finalResult, wsFlow)
			yakit.SaveWebsocketFlowEx(s.GetProjectDatabase(), wsFlow, func(err error) {
				if err != nil {
					log.Warnf("save websocket flow(from server) failed: %s", err)
				}
			})
		}()

		if !httpctx.GetContextBoolInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest) {
			return raw
		}

		feedbackOrigin := &ypb.SingleManualHijackInfoMessage{
			IsHttps:     httpctx.GetRequestHTTPSWithFallback(req) || enableGMTLS,
			URL:         req.URL.String(),
			RemoteAddr:  httpctx.GetRemoteAddr(req),
			IsWebsocket: true,
			Payload:     raw,
			Status:      Hijack_Status_WS,
			Method:      "WS",
		}

		conditionalHijack := httpctx.GetContextBoolInfoFromRequest(req, mitmConditionalHijackContextKey)
		task := hijackManger.register(feedbackOrigin, conditionalHijack)
		if task == nil {
			return raw
		}

		hijackListFeedback(Hijack_List_Add, task.infoMessage)
		defer hijackListFeedback(Hijack_List_Delete, task.infoMessage)
		taskInfo := task.infoMessage
		taskInfo.IsWebsocket = true
		taskInfo.Payload = raw

		for {
			select {
			case <-streamCtx.Done():
				return raw
			case controlMessage, ok := <-task.messageChan:
				if !ok {
					return originRspRaw
				}
				if controlMessage.GetDrop() {
					return nil
				}
				if controlMessage.GetForward() {
					return originRspRaw
				}
				if controlMessage.GetSendPacket() {
					task.infoMessage.Payload = controlMessage.GetPayload()
					return task.infoMessage.Payload
				}
			}
		}
	}

	handleHijackResponse := func(isHttps bool, req *http.Request, rspInstance *http.Response, rsp []byte, remoteAddr string) (hijackRsp []byte) {
		pipelineTracker.upstreamCompleted(req, httpctx.GetUpstreamRoundTripSucceeded(req), rspInstance.StatusCode)
		pluginCtx := httpctx.GetPluginContext(req)
		urlStr := httpctx.GetRequestURL(req)

		var taskInfo *ypb.SingleManualHijackInfoMessage
		task, ok := hijackManger.getTask(httpctx.GetRequestMITMTaskID(req))
		if task != nil && ok {
			taskInfo = task.infoMessage
			defer hijackManger.unRegister(task.taskID)
			defer hijackListFeedback(Hijack_List_Delete, taskInfo)
		}

		// Decode the response lazily: both hijackHTTPResponseEx and afterRequest
		// operate on the plaintext view rather than the wire encoding.
		loadPlainResponse := newMITMPlainResponseLoader(req)

		defer func() {
			if err := recover(); err != nil {
				log.Errorf("hijack response error: %s", err)
				utils.PrintCurrentGoroutineRuntimeStack()
			}

			// Arguments are built lazily inside the hot-patch pipeline and only
			// materialized when an afterRequest hook is actually going to run.
			// origin* values always come from the unmodified bare packet; current
			// values may still be wire-encoded (manual hijack auto-zip) or already
			// plaintext, so they are decoded too. Keep nil/hijackRsp untouched to
			// preserve dropped responses.
			newHijackRsp := hotPatchPipeline.CallAfterRequestWithLazyCtx(
				pluginCtx, isHttps, urlStr,
				func() []byte {
					if plainOrigin := getMITMPlainOriginRequestBytes(req); len(plainOrigin) > 0 {
						return plainOrigin
					}
					return httpctx.GetBareRequestBytes(req)
				},
				func() []byte {
					current := httpctx.GetRequestBytes(req)
					if plainReq := lowhttp.DeletePacketEncoding(current); len(plainReq) > 0 {
						return plainReq
					}
					return current
				},
				func() []byte {
					if httpctx.GetResponseIsModified(req) {
						if plainOrigin := getMITMPlainOriginResponseBytes(req); len(plainOrigin) > 0 {
							return plainOrigin
						}
						return httpctx.GetBareResponseBytes(req)
					}
					return loadPlainResponse()
				},
				func() []byte {
					if len(hijackRsp) == 0 {
						return nil
					}
					if httpctx.GetResponseIsModified(req) {
						if plainRsp := lowhttp.DeletePacketEncoding(hijackRsp); len(plainRsp) > 0 {
							return plainRsp
						}
						return hijackRsp
					}
					return loadPlainResponse()
				},
			)
			if len(newHijackRsp) > 0 {
				httpctx.SetResponseModified(req, "yaklang.hook(ex) afterRequest")
				httpctx.SetHijackedResponseBytes(req, newHijackRsp)
				hijackRsp = newHijackRsp
			}
		}()

		// use handled request
		plainRequest := getPlainRequestBytes(req)

		dropped := utils.NewBool(false)
		hotPatchPipeline.CallHijackResponseExWithCtx(pluginCtx, isHttps, urlStr, func() interface{} {
			return plainRequest
		}, func() interface{} {
			return loadPlainResponse()
		}, constClujore(func(i interface{}) {
			plainResponse := loadPlainResponse()
			if ret := codec.AnyToBytes(i); packetModified(plainResponse, ret) {
				httpctx.SetResponseModified(req, "yaklang.hook(ex)")
				httpctx.SetHijackedResponseBytes(req, ret)
			}
		}), constClujore(func() {
			dropped.Set()
		}))

		// dropped.
		if !dropped.IsSet() {
			// legacy code
			hotPatchPipeline.CallHijackResponseWithCtx(pluginCtx, isHttps, urlStr, func() interface{} {
				if httpctx.GetResponseIsModified(req) {
					return httpctx.GetHijackedResponseBytes(req)
				} else {
					return loadPlainResponse()
				}
			}, constClujore(func(i interface{}) {
				plainResponse := loadPlainResponse()
				if ret := codec.AnyToBytes(i); packetModified(ret, plainResponse) {
					httpctx.SetResponseModified(req, "yaklang.hook")
					httpctx.SetHijackedResponseBytes(req, ret)
				}
			}), constClujore(func() {
				dropped.Set()
			}))
		}

		if dropped.IsSet() {
			httpctx.SetContextValueInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_IsDropped, true)
			return nil
		}

		if httpctx.GetResponseIsModified(req) {
			rsp = httpctx.GetHijackedResponseBytes(req)
		}

		httpctx.SetContextValueInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_AutoFoward, true)
		/*
			自动过滤下，不是所有 response 都应该替换
			应该替换的条件是不匹配过滤器的内容
		*/

		// 处理响应规则
		if replacer := replacer.Load(); replacer.HaveHijackingRules() {
			hookStart := time.Now()
			ruleCount := len(replacer.GetHijackingRules())
			urlStr := httpctx.GetRequestURL(req)
			rules, rspHooked, dropped := replacer.Hook(false, true, urlStr, rsp)
			hookDuration := time.Since(hookStart)

			// 监控慢规则 Hook（超过 300ms）
			if hookDuration > 300*time.Millisecond {
				now := time.Now()
				slowHookItem := &yakit.SlowRuleHookDescription{
					Duration:      hookDuration,
					DurationMs:    hookDuration.Milliseconds(),
					DurationStr:   hookDuration.String(),
					Type:          "hook_response",
					RuleCount:     ruleCount,
					URL:           urlStr,
					Timestamp:     now,
					TimestampUnix: now.Unix(),
				}
				yakit.AddSlowRuleHookItem(slowHookItem)
				yakit.TriggerSlowRuleHookCallbackThrottled()
				log.Warnf("MITM HookResponse took too long: %v, rule_count:%d, url:%s", hookDuration, ruleCount, urlStr)
			}

			if dropped {
				httpctx.SetContextValueInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_IsDropped, true)
				log.Warn("response should be dropped(VIA replacer.hook)")
				return nil
			}
			httpctx.AppendMatchedRule(req, rules...)
			// 规则在 FixHTTPResponse 规范化后的报文上匹配/替换, 因此判定基准是规范化报文
			// 而非原始报文: 未命中时 Hook 返回的规范化报文与基准一致, 不会误判为规则修改。
			ruleHookBaseline, _, err := lowhttp.FixHTTPResponse(rsp)
			if err != nil {
				ruleHookBaseline = rsp
			}
			if packetModified(ruleHookBaseline, rspHooked) {
				httpctx.SetResponseModified(req, "yakit.rule.hook")
				httpctx.SetHijackedResponseBytes(req, rspHooked)
				rsp = rspHooked
			}
		}

		if httpctx.IsWebsocketOpeningHandshake(req) {
			return rsp
		}

		ptr := fmt.Sprintf("%p", req)
		if !httpctx.GetContextBoolInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest) {
			return rsp
		}

		if taskInfo == nil || task == nil { // task not registered ,or deleted, should not hijack
			return rsp
		}

		var traceInfo *lowhttp.LowhttpTraceInfo
		if i, ok := httpctx.GetResponseTraceInfo(req).(*lowhttp.LowhttpTraceInfo); ok {
			traceInfo = i
		}

		taskInfo.Status = Hijack_Status_Response
		// Keep the same bounded editor representation when the task moves from
		// request hijacking to response hijacking. Restoring RequestBytes here
		// reintroduced the complete upload; hijackListFeedback would then turn
		// invalid UTF-8 into a multi-times-larger {{unquote}} packet and could
		// exceed the gRPC send limit.
		displayReq := getMITMDisplayRequestBytes(req)
		if len(displayReq) == 0 {
			displayReq = yakit.PrepareLargeHTTPFlowRequest(req, lowhttp.DeletePacketEncoding(httpctx.GetRequestBytes(req)))
		}
		taskInfo.Request = displayReq
		taskInfo.Response = rsp
		if viewReq, _, ok := lowhttp.AutoUnzipPacketEncoding(taskInfo.Request); ok {
			if httpctx.GetRequestTooLarge(req) && len(displayReq) > 0 {
				taskInfo.Request = displayReq
			} else {
				taskInfo.Request = viewReq
			}
		}
		if viewRsp, st, ok := lowhttp.AutoUnzipPacketEncoding(taskInfo.Response); ok && st != nil {
			taskInfo.Response = viewRsp
			hijackManger.autoUnzipResponse.Set(taskInfo.TaskID, st)
		}
		taskInfo.TraceInfo = model.ToLowhttpTraceInfoGRPCModel(traceInfo)
		httpctx.SetResponseViewedByUser(req)

		pipelineTracker.manualWaitStarted(req, true)
		defer pipelineTracker.manualWaitFinished(req, true)
		sendPacket := taskInfo.Response
		for {
			hijackListFeedback(Hijack_List_Update, taskInfo)
			select {
			case <-streamCtx.Done():
				return rsp
			case controlMessage, ok := <-task.messageChan:
				if !ok {
					return rsp
				}

				if controlMessage.GetUpdateTags() {
					taskInfo.Tags = controlMessage.GetTags()
					httpctx.SetFlowTags(req, controlMessage.GetTags())
				}

				if controlMessage.GetDrop() {
					return nil
				}
				if controlMessage.GetForward() {
					return rsp
				}

				if controlMessage.GetSendPacket() {
					response := controlMessage.GetResponse()
					taskInfo.Response = response // use for front, should not render fuzztag

					// Render ONLY {{unquote}} fuzztags if this response was converted by system
					// This prevents rendering user-added fuzztags like {{timestamp(ms)}} or {{int(1-10)}}
					wasFuzztagConverted, _ := hijackManger.fuzztagConvertedTask.Get(taskInfo.TaskID)
					// Note: cleanup is handled by defer unRegister() at function exit

					if wasFuzztagConverted {
						// Get response body
						_, body := lowhttp.SplitHTTPHeadersAndBodyFromPacket(response)

						// Only render {{unquote}} fuzztags, not other types
						// This is paired with lowhttp.ConvertHTTPRequestToFuzzTag
						renderedBody := renderOnlyUnquoteFuzztags(body)
						if !bytes.Equal(renderedBody, body) {
							// Body was modified, update the response
							response = lowhttp.ReplaceHTTPPacketBody(response, renderedBody, false)
						}
					}

					// 没改动的话，保持 forward 行为（避免因重新压缩导致“被修改”误判）
					if !packetModified(sendPacket, response) {
						return rsp
					}

					httpctx.SetResponseModified(req, "manual")
					httpctx.SetHijackedResponseBytes(req, response)
					decodeAndCachePlainResponseBytes(req, response)

					rspModified, _, err := lowhttp.FixHTTPResponse(response)
					if err != nil {
						log.Errorf("fix http response[req:%v] failed: %s", ptr, err.Error())
						return rsp
					}
					if rspModified == nil {
						log.Error("BUG: http response is empty... use origin")
						return rsp
					}

					if st, ok := hijackManger.autoUnzipResponse.Get(taskInfo.TaskID); ok && st != nil {
						if encoded, ok := lowhttp.AutoZipPacketEncoding(rspModified, st); ok {
							response = encoded
						}
					}

					return rspModified
				}
			}
		}
	}
	handleHijackWsRequest := func(raw []byte, req *http.Request, rsp *http.Response, ts int64) (finalResult []byte) {
		defer func() {
			if err := recover(); err != nil {
				log.Warnf("hijack ws websocket failed: %s", err)
				return
			}
		}()

		if filterWebSocket.IsSet() {
			httpctx.SetContextValueInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_RequestIsFiltered, true)
			return raw
		}

		_, urlStr := lowhttp.ExtractWebsocketURLFromHTTPRequest(req)
		var extName string
		u, _ := url.Parse(urlStr)
		extName = lowhttp.GetPathSuffix(u.EscapedPath())

		if !filterManager.Load().IsPassed(req.Method, req.Host, urlStr, extName) {
			httpctx.SetContextValueInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_RequestIsFiltered, true)
			return raw
		}
		wshash := httpctx.GetWebsocketRequestHash(req)
		if wshash == "" {
			wshash = utils.CalcSha1(fmt.Sprintf("%p", req), fmt.Sprintf("%p", rsp), ts)
		}

		originReqRaw := raw[:]
		finalResult = originReqRaw

		defer func() {
			wsFlow := yakit.BuildWebsocketFlow(false, wshash, requireWsFrameIndexByWSHash(wshash), finalResult[:])
			replacer.Load().HookColorWs(finalResult, wsFlow)
			yakit.SaveWebsocketFlowEx(s.GetProjectDatabase(), wsFlow, func(err error) {
				if err != nil {
					log.Warnf("save websocket flow(from server) failed: %s", err)
				}
			})
		}()
		// 根据条件劫持设置，注册当前任务或切换会话至手动劫持。
		hijackFilter := hijackFilterManager.Load()
		conditionalHijack := !hijackFilter.IsEmpty() && hijackFilter.IsPassed(req.Method, req.Host, urlStr, extName)
		if conditionalHijack {
			log.Infof("[mitm] hijack ws request by hijack filter")
			httpctx.SetContextValueInfoFromRequest(req, mitmConditionalHijackContextKey, true)
		}

		var encode []string
		if utils.IsGzip(raw) {
			encode = append(encode, "gzip")
		}
		feedbackOrigin := &ypb.SingleManualHijackInfoMessage{
			IsHttps:         httpctx.GetRequestHTTPSWithFallback(req) || enableGMTLS,
			URL:             urlStr,
			RemoteAddr:      httpctx.GetRemoteAddr(req),
			IsWebsocket:     true,
			Payload:         raw,
			Status:          Hijack_Status_WS,
			WebsocketEncode: encode,
			Method:          "WS",
		}

		task := hijackManger.register(feedbackOrigin, conditionalHijack)
		if task == nil {
			return raw
		}
		hijackListFeedback(Hijack_List_Add, task.infoMessage)

		defer hijackManger.unRegister(task.taskID)
		defer hijackListFeedback(Hijack_List_Delete, task.infoMessage)

		for {
			select {
			case <-streamCtx.Done():
				return raw
			case controlMessage, ok := <-task.messageChan:
				if !ok {
					return raw
				}
				if controlMessage.GetDrop() {
					return nil
				}
				if controlMessage.GetForward() {
					return raw
				}
				if controlMessage.GetSendPacket() {
					task.infoMessage.Payload = controlMessage.GetPayload()
					return task.infoMessage.Payload
				}
			}
		}
	}

	handleHijackRequest := func(isHttps bool, originReqIns *http.Request, req []byte) (hijackReq []byte) {
		pipelineTracker.requestObserved(originReqIns, filterWebSocket.IsSet())
		defer func() {
			if hijackReq == nil || httpctx.GetContextBoolInfoFromRequest(originReqIns, httpctx.REQUEST_CONTEXT_KEY_IsDropped) {
				pipelineTracker.requestDropped(originReqIns)
				return
			}
			pipelineTracker.requestDispatched(originReqIns, httpctx.GetShouldMockResponse(originReqIns))
		}()
		if httpctx.GetContextAnyFromRequest(originReqIns, mitmRequestHijackAtTimingKey) == nil {
			httpctx.SetContextValueInfoFromRequest(originReqIns, mitmRequestHijackAtTimingKey, time.Now().UnixMilli())
		}
		setModifiedRequest := func(id string, req []byte) {
			httpctx.SetRequestModified(originReqIns, id)
			httpctx.SetHijackedRequestBytes(originReqIns, req)
			// url from plainRequest
			var reqURL string
			if isHttps {
				reqURL = lowhttp.GetUrlFromHTTPRequest("https", req)
			} else {
				reqURL = lowhttp.GetUrlFromHTTPRequest("http", req)
			}
			httpctx.SetRequestURL(originReqIns, reqURL)
		}

		var urlPath string
		httpctx.SetResponseContentTypeFiltered(originReqIns, func(t string) bool {
			filter := filterManager.Load()
			ret := !filter.IsMIMEPassed(t)
			decision := mitmFilterResponseExcluded
			// 这里仅做“强路径”的提前过滤：避免影响普通 JS（弱路径由后续镜像阶段结合更多信号判定）。
			if filter.Data.GetFilterBundledStaticJS() && isJavaScriptMIME(t) && isBundledJavaScriptStrongPath(strings.ToLower(urlPath)) {
				ret = true
				decision = mitmFilterStaticJSExcluded
			}
			httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.RESPONSE_CONTEXT_KEY_ResponseIsFiltered, ret)
			if ret {
				pipelineTracker.observeFilterExclusion(originReqIns, decision)
			}
			return ret
		})

		httpctx.SetMatchedRule(originReqIns, make([]*ypb.MITMContentReplacer, 0))
		method := originReqIns.Method

		// handle rules

		defer func() {
			if err := recover(); err != nil {
				log.Warnf("Hijack warning: %v", err)
				utils.PrintCurrentGoroutineRuntimeStack()
			}
		}()

		/* 由 MITM Hooks 触发 */
		var (
			dropped  = utils.NewBool(false)
			urlStr   = ""
			hostname = originReqIns.Host
			extName  = ""
		)
		urlRaw, err := lowhttp.ExtractURLFromHTTPRequest(originReqIns, isHttps)
		if err != nil {
			log.Errorf("extract url from request failed: %s", err)
			fmt.Println(string(req))
		}
		if urlRaw != nil {
			urlStr = urlRaw.String()
			urlPath = urlRaw.EscapedPath()
			hostname = urlRaw.Host
			extName = lowhttp.GetPathSuffix(urlRaw.EscapedPath())
			if strings.ToUpper(method) == "CONNECT" {
				urlStr = hostname
			}
			httpctx.SetRequestURL(originReqIns, urlStr)
		}

		// 过滤
		if !filterManager.Load().IsPassed(method, hostname, urlStr, extName) {
			httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.REQUEST_CONTEXT_KEY_RequestIsFiltered, true)
			pipelineTracker.observeFilterExclusion(originReqIns, mitmFilterRequestExcluded)
			return req
		}

		pluginCtx := httpctx.GetPluginContext(originReqIns)

		defer func() {
			// Arguments are built lazily inside the hot-patch pipeline and only
			// materialized when a beforeRequest hook is actually going to run.
			// originReq always comes from the unmodified bare request; hijackReq
			// may still be wire-encoded (untouched or manual-hijack auto-zip) or
			// already plaintext, so it is decoded too.
			newHijackReq := hotPatchPipeline.CallBeforeRequestWithLazyCtx(
				pluginCtx, isHttps, urlStr,
				func() []byte {
					if plainOrigin := getMITMPlainOriginRequestBytes(originReqIns); len(plainOrigin) > 0 {
						return plainOrigin
					}
					return httpctx.GetBareRequestBytes(originReqIns)
				},
				func() []byte {
					if len(hijackReq) == 0 {
						return nil
					}
					if plainReq := lowhttp.DeletePacketEncoding(hijackReq); len(plainReq) > 0 {
						return plainReq
					}
					return hijackReq
				},
			)
			if len(newHijackReq) > 0 {
				hijackReq = newHijackReq
				setModifiedRequest("yaklang.hook beforeRequest", hijackReq)
			}
		}()

		replacer := replacer.Load()
		hookStart := time.Now()
		ruleCount := len(replacer.GetHijackingRules())
		urlStr = httpctx.GetRequestURL(originReqIns)
		rules, req1, shouldBeDropped := replacer.Hook(true, false, urlStr, req, isHttps)
		hookDuration := time.Since(hookStart)

		// 监控慢规则 Hook（超过 300ms）
		if hookDuration > 300*time.Millisecond {
			now := time.Now()
			slowHookItem := &yakit.SlowRuleHookDescription{
				Duration:      hookDuration,
				DurationMs:    hookDuration.Milliseconds(),
				DurationStr:   hookDuration.String(),
				Type:          "hook_request",
				RuleCount:     ruleCount,
				URL:           urlStr,
				Timestamp:     now,
				TimestampUnix: now.Unix(),
			}
			yakit.AddSlowRuleHookItem(slowHookItem)
			yakit.TriggerSlowRuleHookCallbackThrottled()
			log.Warnf("MITM HookRequest took too long: %v, rule_count:%d, url:%s", hookDuration, ruleCount, urlStr)
		}

		if shouldBeDropped {
			httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.REQUEST_CONTEXT_KEY_IsDropped, true)
			log.Warn("MITM: request dropped by hook (VIA replacer.hook)")
			return nil
		}
		httpctx.AppendMatchedRule(originReqIns, rules...)

		modifiedByRule := false
		if packetModified(req, req1) {
			req = req1
			modifiedByRule = true
			setModifiedRequest("yakit.mitm.replacer", req1)
		}

		hotPatchPipeline.CallMockHTTPRequestWithCtx(pluginCtx, isHttps, urlStr,
			func() interface{} {
				if modifiedByRule {
					return httpctx.GetHijackedRequestBytes(originReqIns)
				}
				return getPlainRequestBytes(originReqIns)
			}, func(rsp interface{}) {
				rspBytes := codec.AnyToBytes(rsp)
				fixedRsp, _, _ := lowhttp.FixHTTPResponse(rspBytes)
				if fixedRsp == nil {
					log.Warnf("failed to fix mock response, using 502 Bad Gateway")
					fixedRsp = []byte("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
				}
				httpctx.SetMockResponseBytes(originReqIns, fixedRsp)
				httpctx.SetShouldMockResponse(originReqIns, true)
			})

		hotPatchPipeline.CallHijackRequestWithCtx(pluginCtx, isHttps, urlStr,
			func() interface{} {
				if modifiedByRule {
					return httpctx.GetHijackedRequestBytes(originReqIns)
				}
				return getPlainRequestBytes(originReqIns)
			}, constClujore(func(replaced interface{}) {
				if dropped.IsSet() {
					return
				}
				if replaced != nil {
					if ret := codec.AnyToBytes(replaced); packetModified(getPlainRequestBytes(originReqIns), ret) {
						setModifiedRequest("yaklang.hook", lowhttp.FixHTTPRequest(ret))
					}
				}
			}),
			constClujore(func() {
				httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.REQUEST_CONTEXT_KEY_IsDropped, true)
				dropped.Set()
			}))

		// 如果丢弃就直接丢！
		if dropped.IsSet() {
			httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.REQUEST_CONTEXT_KEY_IsDropped, true)
			return nil
		}

		if httpctx.GetRequestIsModified(originReqIns) {
			req = httpctx.GetHijackedRequestBytes(originReqIns)
		}

		// 根据条件劫持设置，注册当前任务或切换会话至手动劫持。
		hijackFilter := hijackFilterManager.Load()
		conditionalHijack := !hijackFilter.IsEmpty() && hijackFilter.IsPassed(method, hostname, urlStr, extName)
		if conditionalHijack {
			log.Infof("[mitm] hijack request by hijack filter")
		}

		// IsHttps: 配置国密时强制视为 HTTPS（不再依赖 rsp.TLS）
		isHttpsVal := httpctx.GetRequestHTTPSWithFallback(originReqIns) || enableGMTLS
		wireReq := req
		displayReq := getPlainRequestBytes(originReqIns)
		if len(displayReq) == 0 {
			displayReq = yakit.PrepareLargeHTTPFlowRequest(originReqIns, lowhttp.DeletePacketEncoding(wireReq))
		}
		feedbackOrigin := &ypb.SingleManualHijackInfoMessage{
			Request:    displayReq,
			IsHttps:    isHttpsVal,
			URL:        urlStr,
			RemoteAddr: httpctx.GetRemoteAddr(originReqIns),
			Method:     lowhttp.GetHTTPRequestMethod(displayReq),
			Status:     Hijack_Status_Request,
		}

		task := hijackManger.register(feedbackOrigin, conditionalHijack)
		if task == nil {
			return req
		}

		taskInfo := task.infoMessage
		pipelineTracker.manualWaitStarted(originReqIns, false)
		defer pipelineTracker.manualWaitFinished(originReqIns, false)

		// Capture encoding from wire packet; UI shows plain (or truncated plain for oversized bodies).
		if viewReq, st, ok := lowhttp.AutoUnzipPacketEncoding(wireReq); ok && st != nil {
			hijackManger.autoUnzipRequest.Set(taskInfo.TaskID, st)
			if httpctx.GetRequestTooLarge(originReqIns) && len(displayReq) > 0 {
				taskInfo.Request = displayReq
			} else {
				taskInfo.Request = viewReq
			}
		}

		httpctx.SetResponseContentTypeFiltered(originReqIns, func(t string) bool { // update callback set resp filter feedback
			filter := filterManager.Load()
			ret := !filter.IsMIMEPassed(t)
			httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.RESPONSE_CONTEXT_KEY_ResponseIsFiltered, ret)
			if ret {
				pipelineTracker.observeFilterExclusion(originReqIns, mitmFilterResponseExcluded)
			}
			if ret && httpctx.GetContextBoolInfoFromRequest(originReqIns, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest) {
				hijackListFeedback(Hijack_List_Delete, taskInfo)
				hijackManger.unRegister(task.taskID)
			}
			return ret
		})

		hijackListFeedback(Hijack_List_Add, taskInfo)
		httpctx.SetRequestMITMTaskID(originReqIns, task.taskID)
		httpctx.SetResponseViewedByUser(originReqIns)
		defer func() {
			if !taskInfo.HijackResponse {
				hijackListFeedback(Hijack_List_Delete, taskInfo)
				hijackManger.unRegister(task.taskID)
			} else {
				taskInfo.Status = Hijack_Status_Waiting
				hijackListFeedback(Hijack_List_Update, taskInfo)
			}
		}()
		sendPacket := taskInfo.Request
		largeRequestBodyFile := httpctx.GetRequestTooLargeBodyFile(originReqIns)
		sendPacketIsMultipartSpill := yakit.IsMultipartSpillRequestPacket(sendPacket)
		sendPacketIsFlatSpill := yakit.IsFlatSpillRequestPacket(sendPacket)
		largeRequestReplacements := newManualLargeRequestReplacementStore()
		defer largeRequestReplacements.close()
		notifyLargeRequestReplacementError := func(err error) {
			log.Errorf("MITM large request file replacement failed: %v", err)
			sendLogged(&ypb.MITMV2Response{
				HaveNotification:    true,
				NotificationContent: []byte(fmt.Sprintf("替换超大请求文件失败：%v", err)),
			})
		}
		rebuildMultipartRequest := func(packet []byte) ([]byte, error) {
			return yakit.RebuildMultipartRequestPacket(
				packet,
				httpctx.GetRequestTooLargeBodyFile(originReqIns),
				largeRequestReplacements.multipartPaths(),
			)
		}
		rebuildFlatRequest := func(packet []byte) ([]byte, error) {
			return yakit.RebuildFlatSpillRequestPacket(
				packet,
				httpctx.GetRequestTooLargeBodyFile(originReqIns),
				largeRequestReplacements.bodyPath(),
			)
		}
		for {
			hijackListFeedback(Hijack_List_Update, taskInfo)
			select {
			case <-streamCtx.Done():
				return req
			case controlReq, ok := <-task.messageChan:
				if !ok {
					return req
				}
				if controlReq.GetHijackResponse() {
					taskInfo.HijackResponse = true
					httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest, true)
					log.Infof("the ptr: %p's mitm request is waiting for hijack response", originReqIns)
				}

				if controlReq.GetCancelHijackResponse() {
					taskInfo.HijackResponse = false
					httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest, false)
					log.Infof("the ptr: %p's mitm request cancel hijack response", originReqIns)
				}

				if controlReq.GetUpdateTags() {
					taskInfo.Tags = controlReq.GetTags()
					httpctx.SetFlowTags(originReqIns, controlReq.GetTags())
				}

				if controlReq.GetIsLargeRequestFileChunk() {
					replaceBody := controlReq.GetLargeRequestReplaceBody()
					if replaceBody && !sendPacketIsFlatSpill {
						notifyLargeRequestReplacementError(utils.Error("current request is not an oversized non-multipart body"))
						continue
					}
					if !replaceBody && !sendPacketIsMultipartSpill {
						notifyLargeRequestReplacementError(utils.Error("current request is not an oversized multipart skeleton"))
						continue
					}
					if err := largeRequestReplacements.consume(
						replaceBody,
						int(controlReq.GetLargeRequestPartIndex()),
						controlReq.GetLargeRequestFileData(),
						controlReq.GetLargeRequestFileStart(),
						controlReq.GetLargeRequestFileEOF(),
						controlReq.GetLargeRequestFileCancel(),
					); err != nil {
						notifyLargeRequestReplacementError(err)
					}
					continue
				}

				if controlReq.GetDrop() {
					log.Infof("MITM %v recv drop hijacked request[%v]", addr, task.taskID)
					httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest, false) // 设置无需劫持resp
					httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.REQUEST_CONTEXT_KEY_IsDropped, true)
					startCreateFlow := time.Now()
					flow, err := yakit.CreateHTTPFlowFromHTTPWithNoRspSaved(httpctx.GetRequestHTTPSWithFallback(originReqIns) || enableGMTLS, originReqIns, "mitm", originReqIns.URL.String(), remoteAddr)
					if err != nil {
						log.Errorf("save http flow[%v %v] from mitm failed: %s", originReqIns.Method, originReqIns.URL.String(), err)
						return nil
					}
					flow.Hash = flow.CalcHash()
					flow.AddTagToFirst(yakit.HTTPFlowTagDiscarded)
					flow.Purple()

					log.Debugf("mitmPluginCaller.HijackSaveHTTPFlow for %v cost: %s", truncate(originReqIns.URL.String()), time.Now().Sub(startCreateFlow))
					startCreateFlow = time.Now()

					flow.Hash = flow.CalcHash()
					flow.StatusCode = 200 // 这里先设置成200
					flow.Response = ""
					requestHijackAt, _ := httpctx.GetContextAnyFromRequest(originReqIns, mitmRequestHijackAtTimingKey).(int64)
					flow.RuntimeTiming = &schema.HTTPFlowRuntimeTiming{
						RequestHijackAtUnixMs: requestHijackAt,
						FlowBuiltAtUnixMs:     time.Now().UnixMilli(),
					}
					pipelineTracker.flowBuilt()
					persisted := false
					for i := 0; i < 3; i++ {
						startCreateFlow = time.Now()
						// 用户丢弃请求后，这个flow表现在http history中应该是不包含响应的
						insertErr := yakit.InsertHTTPFlowObserved(s.GetProjectDatabase(), flow, pipelineTracker.writeObserver(originReqIns))
						log.Debugf("insert http flow %v cost: %s", truncate(originReqIns.URL.String()), time.Now().Sub(startCreateFlow))
						if insertErr != nil {
							log.Errorf("create / save httpflow from mirror error: %s", insertErr)
							time.Sleep(time.Duration(rand.Intn(300)) * time.Millisecond)
							continue
						}
						persisted = true
						break
					}
					if !persisted {
						yakit.CleanupPreparedLargeHTTPFlowRequest(originReqIns)
					}
					return nil
				}

				if controlReq.GetForward() {
					// Forward is an explicit "send original" action. Uploaded
					// replacements and editor state are applied only by SendPacket.
					// The deferred replacement-store cleanup discards any abandoned
					// upload without changing the wire request or HTTPFlow semantics.
					return req
				}

				if controlReq.GetSendPacket() {
					if largeRequestReplacements.hasActive() {
						notifyLargeRequestReplacementError(utils.Error("large request replacement upload is still in progress"))
						continue
					}
					// 这里是用户自定义的请求
					current := controlReq.GetRequest()
					taskInfo.Request = current // use for front ,should not render fuzztag

					requestModified := packetModified(sendPacket, current)
					// 没改动且没有替换文件时，保持 forward 行为（避免因重新压缩导致“被修改”误判）
					if !requestModified && !largeRequestReplacements.hasCompleted() {
						return req
					}

					// The packet contains the file-compatible resource tag syntax. The
					// original sidecar/manifest context supplies replacement mapping;
					// no MITM-specific fuzztag dialect is involved.
					current, resourceCount, err := renderMITMV2SubmittedRequest(
						current,
						largeRequestBodyFile,
						sendPacketIsMultipartSpill,
						largeRequestReplacements,
					)
					if err != nil {
						notifyLargeRequestReplacementError(err)
						continue
					}

					largeRequestRebuilt := resourceCount > 0
					if resourceCount == 0 && yakit.IsMultipartSpillRequestPacket(current) {
						rebuilt, err := rebuildMultipartRequest(current)
						if err != nil {
							notifyLargeRequestReplacementError(err)
							continue
						}
						current = rebuilt
						largeRequestRebuilt = true
					} else if resourceCount == 0 && yakit.IsFlatSpillRequestPacket(current) {
						rebuilt, err := rebuildFlatRequest(current)
						if err != nil {
							notifyLargeRequestReplacementError(err)
							continue
						}
						current = rebuilt
						largeRequestRebuilt = true
					} else if resourceCount == 0 && largeRequestReplacements.hasCompleted() {
						notifyLargeRequestReplacementError(utils.Error("large request replacement marker was removed from the edited request"))
						continue
					} else if sendPacketIsMultipartSpill || sendPacketIsFlatSpill {
						// The user may replace the generated file tag with literal body
						// data. It is still a completed edit of a spilled request and the
						// HTTPFlow snapshot must be refreshed to match the wire packet.
						largeRequestRebuilt = true
					}
					if largeRequestRebuilt {
						if _, err := yakit.RefreshPreparedLargeHTTPFlowRequest(originReqIns, current); err != nil {
							notifyLargeRequestReplacementError(utils.Wrap(err, "refresh edited request spill"))
							continue
						}
					}

					if st, ok := hijackManger.autoUnzipRequest.Get(taskInfo.TaskID); ok && st != nil {
						if encoded, ok := lowhttp.AutoZipPacketEncoding(current, st); ok {
							current = encoded
						}
					}

					setModifiedRequest("user", current)
					return current
				}
			}
		}
	}

	streamRecorderFactory := minimartian.HTTPStreamRecorderFactory(func(isHTTPS bool, req *http.Request, rsp *http.Response, headerBytes []byte, sizeThreshold int64) (io.WriteCloser, error) {
		if httpctx.IsFiltered(req) {
			return nil, nil
		}
		return yakit.NewHTTPFlowStreamRecorderObserved(s.GetProjectDatabase(), isHTTPS, req, rsp, headerBytes, sizeThreshold, func() yakit.HTTPFlowWriteObserver {
			return pipelineTracker.writeObserver(req)
		})
	})

	handleMirrorResponse := func(isHttps bool, reqUrl string, req *http.Request, rsp *http.Response, remoteAddr string) {
		responseMirrorAtUnixMs := time.Now().UnixMilli()
		// Filtered responses skip the response-hijack callback, so mirror is also
		// the fallback terminal point for their upstream stage.
		upstreamSucceeded := httpctx.GetUpstreamRoundTripSucceeded(req)
		pipelineTracker.upstreamCompleted(req, upstreamSucceeded, rsp.StatusCode)
		defer pipelineTracker.responseProcessingFinished(req)
		addCounter()

		// 不符合劫持条件就不劫持
		isFilteredByResponse := httpctx.GetContextBoolInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_ResponseIsFiltered)
		isFilteredByRequest := httpctx.GetContextBoolInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_RequestIsFiltered)
		isRequestModified := httpctx.GetRequestIsModified(req)
		isResponseModified := httpctx.GetResponseIsModified(req)
		isResponseDropped := httpctx.GetContextBoolInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_IsDropped)
		isFilteredByWebSocket := filterWebSocket.IsSet() && httpctx.GetIsWebWebsocketRequest(req)
		isFiltered := isFilteredByResponse || isFilteredByRequest || isFilteredByWebSocket
		isViewed := httpctx.GetRequestViewedByUser(req) || httpctx.GetResponseViewedByUser(req)
		isModified := isRequestModified || isResponseModified

		plainRequest := getMITMPlainRequestBytes(req)
		hasMirrorHTTPFlowHooks := hotPatchPipeline.HasMirrorHTTPFlowHooks()
		plainResponse := getMITMMirrorPlainResponseBytes(req, hasMirrorHTTPFlowHooks)
		responseOverSize := false
		if len(plainResponse) > packetLimit {
			responseOverSize = true
		}
		// The synchronous filters below only read the body. Keep a view for the
		// common no-plugin path and snapshot it only when an asynchronous mirror
		// hook needs the historical independently owned body.
		header, body := splitMITMMirrorResponseView(plainResponse)
		if responseOverSize {
			plainResponse = []byte(header)
		}

		// 默认过滤 chunk/static JS（避免误伤：综合 path/mime/缓存头/少量 body 特征判定）
		isFilteredByStaticJS := false
		if filterManager.Load().Data.GetFilterBundledStaticJS() && rsp != nil {
			urlPath := ""
			if req != nil && req.URL != nil {
				urlPath = req.URL.EscapedPath()
			}
			if urlPath == "" {
				if u, err := url.Parse(reqUrl); err == nil && u != nil {
					urlPath = u.EscapedPath()
				}
				if urlPath == "" {
					urlPath = utils.ExtractRawPath(reqUrl)
					if i := strings.IndexByte(urlPath, '?'); i >= 0 {
						urlPath = urlPath[:i]
					}
				}
			}
			contentType := rsp.Header.Get("Content-Type")
			cacheControl := rsp.Header.Get("Cache-Control")
			contentLength := rsp.ContentLength
			if contentLength <= 0 {
				if cl := rsp.Header.Get("Content-Length"); cl != "" {
					contentLength = int64(codec.Atoi(cl))
				}
			}

			if shouldFilterBundledJavaScript(urlPath, contentType, cacheControl, contentLength, body) {
				httpctx.SetContextValueInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_ResponseIsFiltered, true)
				isFilteredByResponse = true
				isFiltered = true
				isFilteredByStaticJS = true
			}
		}

		filterDecision := mitmFilterPending
		switch {
		case isFilteredByRequest:
			filterDecision = mitmFilterRequestExcluded
		case isFilteredByWebSocket:
			filterDecision = mitmFilterWebSocketExcluded
		case isFilteredByStaticJS:
			filterDecision = mitmFilterStaticJSExcluded
		case isFilteredByResponse:
			filterDecision = mitmFilterResponseExcluded
		case upstreamSucceeded || httpctx.GetShouldMockResponse(req):
			filterDecision = mitmFilterPassed
		}
		pipelineTracker.responseMirrored(req, filterDecision)

		// 内置敏感信息检测(TrafficGuard): 在过滤判定之前无条件扫描(不受任何过滤策略影响)。
		// 命中敏感信息、且本应被过滤的流量, 改以"插件流量"(source_type=scan + FromPlugin)形式保存到插件输出,
		// 既留存证据, 又不污染 MITM History TAB。一次扫描, 复用结果, 不二次开销。
		// 用户可通过 MITMV2Request.DisableTrafficGuard 禁用内置规则, 并在运行中通过 UpdateDisableTrafficGuard 热更新。
		var tgFindings []trafficguard.Finding
		if !disableTrafficGuard.IsSet() {
			tgFindings = trafficguard.ScanFindings(reqUrl, plainRequest, plainResponse)
		}
		// tgSaveAsPlugin: 本应被过滤、但命中了敏感信息 -> 以插件流量形式保留(不进 MITM TAB)。
		tgSaveAsPlugin := isFiltered && len(tgFindings) > 0

		shouldBeHijacked := !isFiltered

		pluginCtx := httpctx.GetPluginContext(req)
		if hasMirrorHTTPFlowHooks {
			mirrorBody := snapshotMITMMirrorHookBody(body)
			go func() {
				hotPatchPipeline.MirrorHTTPFlowWithCtx(pluginCtx, isHttps, reqUrl, plainRequest, plainResponse, mirrorBody, shouldBeHijacked)
			}()
		}
		// 劫持过滤: 被过滤且未命中敏感信息的流量直接丢弃; 命中敏感信息的过滤流量继续走保存(以插件流量形式)。
		if isFiltered && !tgSaveAsPlugin {
			if recorder, ok := httpctx.GetResponseStreamRecorder(req).(*yakit.HTTPFlowStreamRecorder); ok {
				if err := recorder.Drop(); err != nil {
					log.Warnf("drop filtered HTTP stream flow failed: %v", err)
				}
			}
			yakit.CleanupPreparedLargeHTTPFlowRequest(req)
			return
		}
		saveBarePacketHandler := func(id uint) {
			// 存储KV，将flow ID作为key，bare request和bare response作为value
			if httpctx.GetRequestIsModified(req) {
				bareReq, externalized, originalBodyLen, limit, prepareErr := prepareMITMBareRequestForStorage(httpctx.GetBareRequestBytes(req))
				if prepareErr != nil {
					log.Errorf("prepare original MITM request for storage failed: %v", prepareErr)
					bareReq = nil
				}
				if externalized {
					sendLogged(&ypb.MITMV2Response{
						HaveNotification: true,
						NotificationContent: []byte(fmt.Sprintf(
							"原始请求 Body 大小为 %s，已按转储上限 %s 保存为可发送的文件资源引用",
							utils.ByteSize(uint64(originalBodyLen)),
							utils.ByteSize(uint64(limit)),
						)),
					})
				}
				log.Debugf("[KV] save bare Request(%d)", id)

				if len(bareReq) > 0 && id > 0 {
					keyStr := strconv.FormatUint(uint64(id), 10) + "_request"
					if err := yakit.SetProjectKeyWithGroup(s.GetProjectDatabase(), keyStr, bareReq, yakit.BARE_REQUEST_GROUP); err != nil {
						// The sidecar was created specifically for this KV snapshot.
						// If persistence fails there is no Flow deletion path left to
						// own it, so release it immediately.
						yakit.CleanupFuzzableHTTPRequestResources(bareReq)
						log.Errorf("save original MITM request failed: %v", err)
					}
				}
			}

			if httpctx.GetResponseIsModified(req) || isResponseDropped {
				bareRsp := httpctx.GetBareResponseBytes(req)
				log.Debugf("[KV] save bare Response(%d)", id)

				if len(bareRsp) > 0 && id > 0 {
					keyStr := strconv.FormatUint(uint64(id), 10) + "_response"
					yakit.SetProjectKeyWithGroup(s.GetProjectDatabase(), keyStr, bareRsp, yakit.BARE_RESPONSE_GROUP)
				}
			}
		}

		// 保存到数据库（配置国密时强制视为 HTTPS，与前端「国密」显示一致）
		saveIsHttps := httpctx.GetRequestHTTPSWithFallback(req) || enableGMTLS
		log.Debugf("start to create httpflow from mitm[%v %v]", req.Method, truncate(reqUrl))
		startCreateFlow := time.Now()
		var (
			flow    *schema.HTTPFlow
			flowErr error
		)
		reusableQuoteOpt := yakit.CreateHTTPFlowWithReusablePacketQuoteBuffer()
		if httpctx.GetContextBoolInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_NOLOG) {
			flow, flowErr = yakit.CreateHTTPFlowFromHTTPWithNoRspSaved(saveIsHttps, req, "mitm", reqUrl, remoteAddr, reusableQuoteOpt)
		} else {
			var duration time.Duration
			if i, ok := httpctx.GetResponseTraceInfo(req).(*lowhttp.LowhttpTraceInfo); ok {
				duration = i.TotalTime
			}
			flow, flowErr = yakit.CreateHTTPFlowFromHTTPWithBodySaved(
				saveIsHttps,
				req,
				rsp,
				"mitm",
				reqUrl,
				remoteAddr,
				yakit.CreateHTTPFlowWithDuration(duration),
				reusableQuoteOpt,
			) // , !responseOverSize)
		}
		if flowErr != nil {
			yakit.CleanupPreparedLargeHTTPFlowRequest(req)
			log.Errorf("save http flow[%v %v] from mitm failed: %s", req.Method, reqUrl, flowErr)
			return
		}
		if httpctx.GetContextBoolInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_NOLOG) {
			flow.StatusCode = 200 // 先设置成200
		}
		requestHijackAt, _ := httpctx.GetContextAnyFromRequest(req, mitmRequestHijackAtTimingKey).(int64)
		runtimeTiming := &schema.HTTPFlowRuntimeTiming{
			RequestHijackAtUnixMs:  requestHijackAt,
			ResponseMirrorAtUnixMs: responseMirrorAtUnixMs,
			FlowBuiltAtUnixMs:      time.Now().UnixMilli(),
		}
		flow.RuntimeTiming = runtimeTiming
		pipelineTracker.flowBuilt()
		log.Debugf("yakit.CreateHTTPFlowFromHTTPWithBodySaved for %v cost: %s", truncate(reqUrl), time.Now().Sub(startCreateFlow))
		startCreateFlow = time.Now()
		// 额外，获取进程名
		if name := httpctx.GetProcessName(req); name != "" {
			flow.ProcessName = sql.NullString{
				String: filepath.Base(name),
				Valid:  true,
			}
		}

		// 被 MITM 过滤、但命中内置敏感信息检测的流量: 改以"插件流量"形式保存(source_type=scan + FromPlugin),
		// 不进 MITM History(source_type=mitm) TAB, 而是进入"插件输出"。必须在 CalcHash 之前设置。
		if tgSaveAsPlugin {
			flow.SourceType = schema.HTTPFlow_SourceType_SCAN
			flow.FromPlugin = trafficguard.PluginName
		}

		flow.Hash = flow.CalcHash()
		if isModified {
			if isViewed {
				flow.AddTagToFirst(yakit.HTTPFlowTagManualEdit)
			} else {
				flow.AddTagToFirst(yakit.HTTPFlowTagRuleEdit)
			}
			flow.Orange()
		} else if isViewed {
			flow.AddTagToFirst(yakit.HTTPFlowTagManualHijack)
			flow.Yellow()
		}
		if isResponseDropped {
			flow.AddTagToFirst(yakit.HTTPFlowTagResponseDiscarded)
			flow.Purple()
		}

		// 处理ws升级请求包
		if httpctx.GetIsWebWebsocketRequest(req) {
			flow.IsWebsocket = true
			wshash := httpctx.GetWebsocketRequestHash(req)
			flow.WebsocketHash = wshash
			flow.HiddenIndex = wshash
		}
		hijackedFlowMutex := new(sync.Mutex)
		isDroppedSaveFlow := utils.NewBool(false)
		afterPersistCleanups := append([]func(*schema.HTTPFlow){}, flow.AfterPersistCleanups...)

		pluginCh := make(chan struct{})
		hotPatchPipeline.HijackSaveHTTPFlowEx(
			pluginCtx,
			flow,
			func() {
				close(pluginCh)
			},
			func(replaced *schema.HTTPFlow) {
				if replaced == nil {
					return
				}
				hijackedFlowMutex.Lock()
				defer hijackedFlowMutex.Unlock()

				*flow = *replaced
				// Runtime cleanup belongs to the engine-owned one-shot quote
				// buffers and must survive plugin replacement of the public model.
				flow.AfterPersistCleanups = afterPersistCleanups
			},
			func() {
				isDroppedSaveFlow.Set()
			},
		)
		log.Debugf("mitmPluginCaller.HijackSaveHTTPFlow for %v cost: %s", truncate(reqUrl), time.Now().Sub(startCreateFlow))

		// storage
		flow.Hash = flow.CalcHash()
		startCreateFlow = time.Now()
		colorCh := make(chan struct{})
		var extracted []*schema.ExtractedData

		// replacer hook color
		if replacer := replacer.Load(); replacer.HaveRules() {
			go func() {
				hookStart := time.Now()
				ruleCount := len(replacer.GetMirrorRules())
				urlStr := httpctx.GetRequestURL(req)
				extracted = replacer.HookColor(plainRequest, plainResponse, req, flow)
				hookDuration := time.Since(hookStart)
				close(colorCh)

				// 监控慢规则 Hook（超过 300ms）
				if hookDuration > 300*time.Millisecond {
					now := time.Now()
					slowHookItem := &yakit.SlowRuleHookDescription{
						Duration:      hookDuration,
						DurationMs:    hookDuration.Milliseconds(),
						DurationStr:   hookDuration.String(),
						Type:          "hook_color",
						RuleCount:     ruleCount,
						URL:           urlStr,
						Timestamp:     now,
						TimestampUnix: now.Unix(),
					}
					yakit.AddSlowRuleHookItem(slowHookItem)
					yakit.TriggerSlowRuleHookCallbackThrottled()
					log.Warnf("MITM HookColor took too long: %v, rule_count:%d, url:%s", hookDuration, ruleCount, urlStr)
				}

				for _, e := range extracted {
					persistErr := yakit.CreateOrUpdateExtractedDataEx(-1, e)
					if persistErr != nil {
						log.Errorf("save hookcolor error: %s", persistErr)
					}
				}
			}()
		} else {
			close(colorCh)
		}

		var needUpdate bool
		timeoutCtx, timeCancel := context.WithTimeout(streamCtx, 300*time.Millisecond)
		defer timeCancel()
		select {
		case <-colorCh:
		case <-timeoutCtx.Done(): // wait for max 300ms
			needUpdate = true
		}

		select {
		case <-pluginCh:
		case <-timeoutCtx.Done(): // wait for max 300ms
			needUpdate = true
		}

		if !isDroppedSaveFlow.IsSet() {
			// A hijackSaveHTTPFlow plugin may replace the public flow model. Keep
			// process-local diagnostics owned by the engine and out of plugin data.
			flow.RuntimeTiming = runtimeTiming
			// 额外添加用户手动设置的标签，确保其优先级最高
			userTags := httpctx.GetFlowTags(req)
			if len(userTags) > 0 {
				flow.AddTagToFirst(userTags...)
			}
			// 内置高危凭证检测(TrafficGuard): 复用上面过滤前已扫描的 tgFindings, 标红并生成 Risk。
			trafficguard.ApplyToFlow(s.GetProjectDatabase(), flow, tgFindings, plainRequest, plainResponse)
			if identity, ok := httpctx.GetBrowserInstance(req); ok {
				yakit.ApplyBrowserInstanceToHTTPFlow(flow, identity)
			}
			tags := flow.Tags
			var err error
			if recorder, ok := httpctx.GetResponseStreamRecorder(req).(*yakit.HTTPFlowStreamRecorder); ok {
				err = recorder.FinalizeObserved(flow, func() yakit.HTTPFlowWriteObserver {
					return pipelineTracker.writeObserver(req)
				})
				if err == nil {
					saveBarePacketHandler(flow.ID)
				}
			} else {
				err = yakit.InsertHTTPFlowExObserved(flow, false, pipelineTracker.writeObserver(req), func() {
					saveBarePacketHandler(flow.ID)
				})
			}
			if err != nil {
				yakit.ReleaseHTTPFlowPersistResources(flow)
				yakit.CleanupPreparedLargeHTTPFlowRequest(req)
				log.Errorf("create / save httpflow from mirror error: %s", err)
			} else {
				if needUpdate {
					go func() {
						<-colorCh
						<-pluginCh
						if tags != flow.Tags {
							err := yakit.UpdateHTTPFlowTagsEx(flow)
							if err != nil {
								log.Errorf("update http flow tags error: %s", err)
							}
						}
					}()
				}
			}

			log.Debugf("insert http flow %v cost: %s", truncate(reqUrl), time.Now().Sub(startCreateFlow))
		} else {
			if recorder, ok := httpctx.GetResponseStreamRecorder(req).(*yakit.HTTPFlowStreamRecorder); ok {
				if err := recorder.Drop(); err != nil {
					log.Warnf("drop HTTP stream flow rejected by save hook failed: %v", err)
				}
			}
			yakit.ReleaseHTTPFlowPersistResources(flow)
			yakit.CleanupPreparedLargeHTTPFlowRequest(req)
		}
	}
	// 核心 MITM 服务器
	var opts []crep.MITMConfig
	for _, cert := range firstReq.GetCertificates() {
		opts = append(opts, crep.MITM_MutualTLSClient(cert.CrtPem, cert.KeyPem, cert.GetCaCertificates()...))
	}

	extraIncome := yaklib.DefaultMitmExtraConnManager.Register(streamCtx, yaklib.DefaultGRPCMitmKey)
	defer yaklib.DefaultMitmExtraConnManager.Unregister(yaklib.DefaultGRPCMitmKey)
	wrapperConnChan := make(chan *minimartian.WrapperedConn, 100)
	publicIP, err := netutil.GetPublicHost()
	if err != nil {
		log.Errorf("get public route error: %s", err)
	}
	go func() {
		for {
			select {
			case conn, ok := <-extraIncome.OutputChannel():
				if !ok {
					return
				}
				if conn == nil {
					continue
				}
				wrapped, wrapErr := wrapMITMV2ExtraIncomingConn(conn, publicIP.String())
				if wrapErr != nil {
					log.Errorf("wrap mitm extra incoming connection failed: %v", wrapErr)
					_ = conn.Close()
					continue
				}
				select {
				case wrapperConnChan <- wrapped:
				case <-streamCtx.Done():
					_ = conn.Close()
					return
				}
			case <-streamCtx.Done():
				return
			}
		}
	}()

	if randomJA3 {
		opts = append(opts, crep.MITM_RandomJA3(true))
	}
	opts = append(opts,
		crep.MITM_EnableMITMCACertPage(!disableCACertPage),
		crep.MITM_UseEMudhra(firstReq.GetUseEMudhra()),
		crep.MITM_SetBoringFail(firstReq.GetBoringFail()),
		crep.MITM_EnableWebsocketCompression(!disableWebsocketCompression),
		crep.MITM_SetSNI(sni, overwriteSNI),
		crep.MITM_SetSNIMapping(sniMapping),
		crep.MITM_ProxyAuth(proxyUsername, proxyPassword),
		crep.MITM_SetDisableSystemProxy(disableSystemProxy),
		crep.MITM_SetHijackedMaxContentLength(packetLimit),
		crep.MITM_SetDownstreamProxy(downstreamProxy...),
		crep.MITM_SetDownstreamProxyRoutes(downstreamProxyRoutes),
		crep.MITM_SetHTTPResponseHijackRawWithModification(func(
			isHTTPS bool,
			req *http.Request,
			rsp *http.Response,
			packet []byte,
			remoteAddr string,
		) ([]byte, bool) {
			result := handleHijackResponse(isHTTPS, req, rsp, packet, remoteAddr)
			return result, httpctx.GetResponseIsModified(req)
		}),
		crep.MITM_SetHTTPRequestHijackRawWithModification(func(isHTTPS bool, req *http.Request, packet []byte) ([]byte, bool) {
			result := handleHijackRequest(isHTTPS, req, packet)
			return result, httpctx.GetRequestIsModified(req)
		}),
		crep.MITM_SetWebsocketRequestHijackRaw(handleHijackWsRequest),
		crep.MITM_SetWebsocketResponseHijackRaw(handleHijackWsResponse),
		crep.MITM_SetHTTPResponseMirror(handleMirrorResponse),
		crep.MITM_SetHTTPStreamRecorderFactory(streamRecorderFactory),
		crep.MITM_SetWebsocketHijackMode(true),
		crep.MITM_SetHTTP2(firstReq.GetEnableHttp2()),
		crep.MITM_MergeOptions(opts...),
		crep.MITM_SetGM(enableGMTLS),
		crep.MITM_SetGMPrefer(preferGMTLS),
		crep.MITM_SetGMOnly(onlyGMTLS),
		crep.MITM_SetFindProcessName(true),
		crep.MITM_SetDNSServers(dnsServers...),
		crep.MITM_SetHostMapping(hostMapping),
		crep.MITM_EnableHostsMappingBeforeDownstreamProxy(enableHostsMappingBeforeDownstreamProxy),
		crep.MITM_SetHTTPForceClose(forceDisableKeepAlive),
		crep.MITM_SetMaxReadWaitTime(time.Duration(firstReq.GetMaxReadWaitTime())*time.Second),
		mitmConnectionLimits(firstReq.GetConnectionLimits()),
		crep.MITM_SetExtraIncomingConnectionChannel(wrapperConnChan),
	)

	// 如果 mitm 启动时进行设置，优先使用mitm中的设置
	if firstReq.GetMaxContentLength() != 0 && firstReq.GetMaxContentLength() <= 10*1024*1024 {
		opts = append(opts, crep.MITM_SetMaxContentLength(firstReq.GetMaxContentLength()))
	}
	browserIngressOption, browserIngressReady, browserIngressCleanup := s.prepareBrowserMITMIngress(streamCtx, addr, proxyUsername != "" && proxyPassword != "")
	defer browserIngressCleanup()
	opts = append(opts, browserIngressOption)
	mServer, err = crep.NewMITMServer(opts...)
	if err != nil {
		log.Error(err)
		return err
	}

	// safeUTF8MITMV2Resp mutates the message, never send live rule objects.
	sendLogged(proto.Clone(snapshot()).(*ypb.MITMV2Response))
	sendLogged(proto.Clone(snapshot()).(*ypb.MITMV2Response))

	go session.Run(handleCommand, func(rsp *ypb.MITMV2Response, err error) {
		if err != nil {
			log.Errorf("MITMV2 command failed: %v", err)
			if rsp == nil {
				sendLogged(&ypb.MITMV2Response{HaveNotification: true, NotificationContent: []byte(err.Error())})
			}
		}
		if rsp != nil {
			sendLogged(rsp)
		}
	})
	go func() {
		for {
			req, err := stream.Recv()
			if err != nil {
				return
			}
			if session.Submit(req) != nil {
				return
			}
		}
	}()

	sendPipelineStats := func() {
		stats := pipelineTracker.snapshot(len(yakit.DBSaveAsyncChannel), cap(yakit.DBSaveAsyncChannel), yakit.DBSaveTakenUnfinished())
		if stats != nil {
			sendLogged(&ypb.MITMV2Response{PipelineStats: stats})
		}
	}
	sendPipelineStats()
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-streamCtx.Done():
				return
			case <-ticker.C:
				sendPipelineStats()
			}
		}
	}()

	extraPorts := firstReq.GetExtraPorts()
	if len(extraPorts) == 0 {
		// Single-port path: unchanged behaviour.
		log.Infof("start serve mitm server for %s", addr)
		err = mServer.ServeWithListenedCallback(streamCtx, addr, func() {
			session.Ready()
			browserIngressReady()
			feedbackToUser("MITM 服务器已启动 / starting mitm server")
		})
		if err != nil {
			log.Errorf("close mitm server for %s, reason: %v", addr, err)
			return err
		}
		return nil
	}

	// Multi-port path: build the deduplicated address list, primary first.
	allAddrs := make([]string, 0, 1+len(extraPorts))
	allAddrs = append(allAddrs, addr)
	for _, p := range extraPorts {
		allAddrs = append(allAddrs, utils.HostPort(host, int(p)))
	}
	log.Infof("start serve mitm server on ports: %v", allAddrs)

	// ServeWithMultipleAddresses deduplicates, binds all listeners, then
	// routes every accepted connection into the single underlying proxy loop.
	err = mServer.ServeWithMultipleAddresses(streamCtx, allAddrs, func() {
		session.Ready()
		browserIngressReady()
		feedbackToUser("MITM 服务器已启动 / starting mitm server")
	})
	if err != nil {
		log.Errorf("close mitm server for %v, reason: %v", allAddrs, err)
		return err
	}
	return nil
}

func packetModified(sendPacket, recvPacket []byte) bool {
	return codec.Sha256(sendPacket) != codec.Sha256(recvPacket)
}

type manualHijackTask struct {
	taskID      string
	messageChan <-chan *ypb.SingleManualHijackControlMessage
	infoMessage *ypb.SingleManualHijackInfoMessage
}

type manualHijackManager struct {
	hijackTask                 *omap.OrderedMap[string, *manualHijackTask]
	messageChan                map[string]chan<- *ypb.SingleManualHijackControlMessage
	manualHijacking            bool
	hijackToManual             bool
	conditionalManualHijacking bool
	hijackLock                 sync.Mutex
	fuzztagConvertedTask       *utils.SafeMap[bool] // Track which tasks had binary response converted to fuzztag
	autoUnzipRequest           *utils.SafeMap[*lowhttp.PacketEncodingState]
	autoUnzipResponse          *utils.SafeMap[*lowhttp.PacketEncodingState]
}

func newManualHijackManager() *manualHijackManager {
	return &manualHijackManager{
		hijackTask:           omap.NewOrderedMap[string, *manualHijackTask](make(map[string]*manualHijackTask)),
		messageChan:          make(map[string]chan<- *ypb.SingleManualHijackControlMessage),
		manualHijacking:      false,
		fuzztagConvertedTask: utils.NewSafeMap[bool](),
		autoUnzipRequest:     utils.NewSafeMap[*lowhttp.PacketEncodingState](),
		autoUnzipResponse:    utils.NewSafeMap[*lowhttp.PacketEncodingState](),
	}
}

func (m *manualHijackManager) setHijackToManual(b bool) {
	m.hijackLock.Lock()
	defer m.hijackLock.Unlock()
	m.hijackToManual = b
}

func (m *manualHijackManager) setCanRegister(b bool) {
	m.hijackLock.Lock()
	defer m.hijackLock.Unlock()
	if !b {
		for _, id := range m.hijackTask.Keys() {
			m.hijackTask.Delete(id)
			if ch, ok := m.messageChan[id]; ok {
				close(ch)
				delete(m.messageChan, id)
			}
			// Clean up fuzztag tracking to prevent memory leak
			m.fuzztagConvertedTask.Delete(id)
			m.autoUnzipRequest.Delete(id)
			m.autoUnzipResponse.Delete(id)
		}
	}
	m.manualHijacking = b
	if !b {
		m.conditionalManualHijacking = false
	}
}

func (m *manualHijackManager) getHijackingTaskInfo() []*ypb.SingleManualHijackInfoMessage {
	m.hijackLock.Lock()
	defer m.hijackLock.Unlock()
	var tasks []*ypb.SingleManualHijackInfoMessage
	m.hijackTask.ForEach(func(key string, value *manualHijackTask) bool {
		tasks = append(tasks, value.infoMessage)
		return true
	})
	return tasks
}

func (m *manualHijackManager) register(resp *ypb.SingleManualHijackInfoMessage, conditionalHijack bool) *manualHijackTask {
	m.hijackLock.Lock()
	defer m.hijackLock.Unlock()
	if !m.manualHijacking && !conditionalHijack {
		return nil
	}
	taskSourceIsConditional := !m.manualHijacking && conditionalHijack
	if taskSourceIsConditional && m.hijackToManual {
		m.manualHijacking = true
		m.conditionalManualHijacking = true
	}
	id := ksuid.New().String()
	ch := make(chan *ypb.SingleManualHijackControlMessage, 2)

	resp.TaskID = id
	resp.HijackTaskSource = resolveMITMHijackTaskSource(taskSourceIsConditional, m.conditionalManualHijacking)
	m.messageChan[id] = ch
	task := &manualHijackTask{
		taskID:      id,
		messageChan: ch,
		infoMessage: resp,
	}
	m.hijackTask.Set(id, task)
	return task
}

func (m *manualHijackManager) getTask(taskID string) (*manualHijackTask, bool) {
	return m.hijackTask.Get(taskID)
}

func (m *manualHijackManager) unRegister(id string) {
	m.hijackLock.Lock()
	defer m.hijackLock.Unlock()
	m.hijackTask.Delete(id)
	if ch, ok := m.messageChan[id]; ok {
		close(ch)
		delete(m.messageChan, id)
	}
	// Clean up fuzztag tracking to prevent memory leak
	m.fuzztagConvertedTask.Delete(id)
	m.autoUnzipRequest.Delete(id)
	m.autoUnzipResponse.Delete(id)
}

func (m *manualHijackManager) unicast(req *ypb.SingleManualHijackControlMessage) {
	m.hijackLock.Lock()
	defer m.hijackLock.Unlock()
	if ch, ok := m.messageChan[req.GetTaskID()]; ok {
		ch <- req
	}
}

func (m *manualHijackManager) broadcast(req *ypb.SingleManualHijackControlMessage) {
	m.hijackLock.Lock()
	defer m.hijackLock.Unlock()
	m.broadcastNeedLock(req)
}

func (m *manualHijackManager) broadcastNeedLock(req *ypb.SingleManualHijackControlMessage) {
	for _, ch := range m.messageChan {
		ch <- req
	}
}

// renderOnlyUnquoteFuzztags renders only {{unquote(...)}} fuzztags, leaving other fuzztags untouched.
// This is paired with lowhttp.ConvertHTTPRequestToFuzzTag (which converts binary to {{unquote}}).
// It ensures only system-generated fuzztags are rendered, not user-added ones like {{timestamp}}.
//
// Performance optimizations:
// - Fast path: early return if no {{unquote found
// - Single-pass: build result buffer in one pass without repeated allocations
// - Safety limit: max 100 iterations to prevent infinite loops
func renderOnlyUnquoteFuzztags(data []byte) []byte {
	// Fast path: check if there are any {{unquote fuzztags at all
	if !bytes.Contains(data, []byte("{{unquote")) {
		return data
	}

	// Build result buffer to avoid multiple allocations
	var result bytes.Buffer
	result.Grow(len(data)) // Pre-allocate expected size

	remaining := data
	maxIterations := 100 // Safety limit to prevent infinite loops
	iterations := 0

	for iterations < maxIterations {
		iterations++

		// Find {{unquote
		start := bytes.Index(remaining, []byte("{{unquote"))
		if start == -1 {
			// No more fuzztags, append rest and break
			result.Write(remaining)
			break
		}

		// Write everything before the fuzztag
		result.Write(remaining[:start])

		// Find the matching }}
		end := bytes.Index(remaining[start:], []byte("}}"))
		if end == -1 {
			// No closing }}, write rest as-is
			result.Write(remaining[start:])
			break
		}
		end += start + 2 // Adjust to absolute position and include }}

		// Extract and render the fuzztag
		fuzztagBytes := remaining[start:end]
		rendered := mutate.MutateQuick(fuzztagBytes)
		if len(rendered) > 0 {
			result.WriteString(rendered[0])
		} else {
			// If rendering failed, keep original
			result.Write(fuzztagBytes)
		}

		// Move to next part
		remaining = remaining[end:]

		// Check if there are more fuzztags
		if !bytes.Contains(remaining, []byte("{{unquote")) {
			result.Write(remaining)
			break
		}
	}

	return result.Bytes()
}

// PluginTrace 实现插件执行跟踪的双向流服务
func (s *Server) PluginTrace(stream ypb.Yak_PluginTraceServer) error {
	defer func() {
		if err := recover(); err != nil {
			log.Errorf("plugin trace panic: %v", err)
		}
	}()

	ctx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	log.Info("插件跟踪流连接建立")

	emptyResp := &ypb.PluginTraceResponse{
		ResponseType: "control_result",
		Success:      false,
	}

	var (
		mitmPluginCaller       *yak.MixPluginCaller
		mitmPluginCallerNotify chan struct{}
	)

	// 检测MixPluginCaller是否可用，不可用则定期检测
	for {
		mitmPluginCaller, mitmPluginCallerNotify = loadMITMPluginCallerGlobal()
		if mitmPluginCaller == nil || mitmPluginCallerNotify == nil {
			log.Debug("MITM 插件管理器未初始化，返回空trace列表，等待后端启动MITMv2...")
			_ = stream.Send(emptyResp)
			// 等待1秒后重试
			select {
			case <-time.After(time.Second):
				continue
			case <-ctx.Done():
				log.Info("client close the plugin trace stream during plugin caller check loop")
				return nil
			}
		} else {
			// 检测到可用，进入正常trace推送逻辑
			break
		}
	}

	go func() {
		select {
		case <-mitmPluginCallerNotify:
			log.Info("plugin trace shutdown due to MITM closed")
			cancel()
		case <-ctx.Done():
		}
	}()

	// 进入正常trace推送逻辑
	manager := mitmPluginCaller.GetNativeCaller()

	// 创建trace更新通道，增大容量以处理高并发
	traceUpdateChan := make(chan *yak.PluginExecutionTrace, 1000)

	// 用于跟踪已推送给前端的trace
	pushedTraces := make(map[string]bool) // traceID -> isPushed
	pushedTracesMutex := sync.RWMutex{}

	debouncedLog, _ := lo.NewDebounce(time.Second*5, func() { log.Warn("trace update channel is full, dropping trace update") })

	// 设置callback，推送状态变更（不包括running状态的时间检测）
	_, removeCallback := manager.AddExecutionTraceCallback(func(trace *yak.PluginExecutionTrace) {
		pushedTracesMutex.Lock()
		defer pushedTracesMutex.Unlock()

		wasPushed := pushedTraces[trace.TraceID]
		shouldPush := false

		switch trace.Status {
		case yak.PluginStatusCancelled:
			// cancelled状态总是推送（可能是用户手动取消或系统取消）
			shouldPush = true
		case yak.PluginStatusFailed:
			// failed状态总是推送（可能是长时间运行后失败）
			shouldPush = true
		case yak.PluginStatusCompleted:
			// 如果这个trace之前已经推送过（因为长时间运行），现在完成了，需要推送完成状态
			// 前端收到completed状态后应该清除这条trace
			shouldPush = wasPushed
		case yak.PluginStatusRunning:
			// running状态不在这里处理，由定时检查处理
			shouldPush = false
		}

		if shouldPush {
			// 记录已推送状态
			pushedTraces[trace.TraceID] = true

			select {
			case traceUpdateChan <- trace:
			case <-ctx.Done():
				log.Info("trace won't sent to client due to stream close")
				return
			default:
				debouncedLog()
			}

			if trace.Status != yak.PluginStatusRunning {
				delete(pushedTraces, trace.TraceID)
			}
		}
	})
	if removeCallback != nil {
		defer func() {
			removeCallback()
			log.Info("plugin trace callback removed")
		}()
	}
	// 启动goroutine处理trace批量更新推送和定时stats推送
	go func() {
		defer func() {
			if err := recover(); err != nil {
				log.Errorf("trace update goroutine panic: %v", err)
			}
			log.Info("trace push goroutine exit")
		}()

		// 批量处理的缓冲区
		traceBatch := make([]*yak.PluginExecutionTrace, 0, 50)

		// 定时器：2秒推送一次stats
		statsTicker := time.NewTicker(2 * time.Second)
		defer statsTicker.Stop()

		// 批量处理定时器：500ms收集一批trace进行推送
		batchTicker := time.NewTicker(500 * time.Millisecond)
		defer batchTicker.Stop()

		// 长时间运行trace检测定时器：每1秒检查一次
		longRunningTicker := time.NewTicker(1 * time.Second)
		defer longRunningTicker.Stop()

		for {
			select {
			case <-ctx.Done():
				return

			case trace, ok := <-traceUpdateChan:
				if !ok {
					return
				}
				// 收集trace到批处理缓冲区
				traceBatch = append(traceBatch, trace)

				// 如果批次达到上限，立即发送
				if len(traceBatch) >= 50 {
					s.sendTraceBatch(stream, traceBatch)
					traceBatch = traceBatch[:0] // 清空缓冲区
				}

			case <-batchTicker.C:
				// 定时发送批次（即使没有达到上限）
				if len(traceBatch) > 0 {
					s.sendTraceBatch(stream, traceBatch)
					traceBatch = traceBatch[:0] // 清空缓冲区
				}

			case <-statsTicker.C:
				// 定时推送统计信息
				stats := s.getPluginTraceStats(manager)
				resp := &ypb.PluginTraceResponse{
					ResponseType: "stats_update",
					Stats:        stats,
					Success:      true,
				}

				if err := stream.Send(resp); err != nil {
					log.Warnf("发送stats更新失败: %v", err)
					return
				}

			case <-longRunningTicker.C:
				// 检查长时间运行的trace
				s.checkLongRunningTraces(manager, traceUpdateChan, &pushedTraces, &pushedTracesMutex)
			}
		}
	}()

	// 处理客户端请求
	for {
		req, err := stream.Recv()
		if err != nil {
			if err == io.EOF {
				log.Info("plugin trace stream closed")
				return nil
			}
			log.Warnf("PluginTrace Recv error: %v", err)
			return nil
		}

		response := s.handlePluginTraceRequest(manager, req)
		_ = stream.Send(response)
	}
}

// handlePluginTraceRequest 处理插件跟踪请求
func (s *Server) handlePluginTraceRequest(manager *yak.YakToCallerManager, req *ypb.PluginTraceRequest) *ypb.PluginTraceResponse {
	switch req.ControlMode {
	case "start_stream":
		manager.EnableExecutionTracing(req.EnableTracing)
		return &ypb.PluginTraceResponse{
			ResponseType: "control_result",
			Success:      true,
		}

	case "cancel_trace":
		// 取消特定的跟踪
		if req.TraceID == "" {
			return &ypb.PluginTraceResponse{
				ResponseType: "control_result",
				Success:      false,
				Message:      "TraceID不能为空",
			}
		}

		success := manager.CancelExecutionTrace(req.TraceID)
		message := "取消成功"
		if !success {
			message = "取消失败：找不到指定的跟踪记录"
		}

		return &ypb.PluginTraceResponse{
			ResponseType: "control_result",
			Success:      success,
			Message:      message,
		}

	case "stop_stream":
		// 客户端请求停止流
		manager.EnableExecutionTracing(false)
		return &ypb.PluginTraceResponse{
			ResponseType: "control_result",
			Success:      true,
			Message:      "流已停止",
		}

	case "set_tracing":
		manager.EnableExecutionTracing(req.EnableTracing)
		return &ypb.PluginTraceResponse{
			ResponseType: "control_result",
			Success:      true,
		}

	default:
		return &ypb.PluginTraceResponse{
			ResponseType: "control_result",
			Success:      false,
			Message:      "未知的控制模式: " + req.ControlMode,
		}
	}
}

// checkLongRunningTraces 检查长时间运行的trace并推送给前端
func (s *Server) checkLongRunningTraces(manager *yak.YakToCallerManager, traceUpdateChan chan *yak.PluginExecutionTrace, pushedTraces *map[string]bool, pushedTracesMutex *sync.RWMutex) {
	pushedTracesMutex.Lock()
	defer pushedTracesMutex.Unlock()

	// 获取所有Running状态的trace
	allTraces := manager.GetRunningExecutionTraces()

	for _, trace := range allTraces {
		// 只检查running状态的trace
		if trace.Status != yak.PluginStatusRunning {
			continue
		}

		// 检查运行时间是否超过阈值，使用管理器中的可配置阈值
		if !trace.StartTime.IsZero() {
			elapsed := time.Since(trace.StartTime)
			threshold := manager.GetLongRunningThreshold()
			if elapsed > time.Duration(threshold)*time.Second {
				// 标记为已推送
				(*pushedTraces)[trace.TraceID] = true

				// 推送到通道
				select {
				case traceUpdateChan <- trace:
					log.Debugf("检测到长时间运行的trace: %s, 运行时间: %v, 阈值: %ds", trace.TraceID, elapsed, threshold)
				default:
					log.Warn("trace update channel is full, dropping long running trace update")
				}
			}
		}
	}
}

// sendTraceBatch 批量发送trace更新
// 前端处理逻辑说明：
// - running状态：显示在trace列表中，可提供取消按钮
// - cancelled状态：更新对应trace为已取消状态
// - failed状态：更新对应trace为失败状态，显示错误信息
// - completed状态：从trace列表中移除该trace（因为正常完成不需要用户关注）
func (s *Server) sendTraceBatch(stream ypb.Yak_PluginTraceServer, traces []*yak.PluginExecutionTrace) {
	if len(traces) == 0 {
		return
	}

	pbTraces := make([]*ypb.PluginExecutionTrace, 0, len(traces))
	for _, trace := range traces {
		argsBytes, _ := json.Marshal(trace.Args)
		var durationMS int64
		if trace.EndTime.IsZero() { // trace still running
			durationMS = time.Now().Sub(trace.StartTime).Milliseconds()
		} else {
			durationMS = trace.EndTime.Sub(trace.StartTime).Milliseconds()
		}
		pbTrace := &ypb.PluginExecutionTrace{
			TraceID:       trace.TraceID,
			PluginID:      trace.PluginID,
			HookName:      trace.HookName,
			Status:        string(trace.Status),
			StartTime:     trace.StartTime.Unix(),
			EndTime:       trace.EndTime.Unix(),
			ExecutionArgs: argsBytes,
			ErrorMessage:  trace.Error,
			DurationMs:    durationMS,
			RuntimeId:     "", // 暂时为空
		}
		pbTraces = append(pbTraces, pbTrace)
	}

	resp := &ypb.PluginTraceResponse{
		ResponseType: "trace_update",
		Traces:       pbTraces,
		Success:      true,
	}

	if err := stream.Send(resp); err != nil {
		log.Warnf("发送trace批量更新失败: %v", err)
	}
}

// getPluginTraceStats 获取插件跟踪统计信息
func (s *Server) getPluginTraceStats(manager *yak.YakToCallerManager) *ypb.PluginTraceStats {
	traces := manager.GetAllExecutionTraces()

	stats := &ypb.PluginTraceStats{
		TotalTraces: int64(len(traces)),
	}

	for _, trace := range traces {
		switch trace.Status {
		case yak.PluginStatusRunning:
			stats.RunningTraces++
		case yak.PluginStatusCompleted:
			stats.CompletedTraces++
		case yak.PluginStatusFailed:
			stats.FailedTraces++
		case yak.PluginStatusCancelled:
			stats.CancelledTraces++
		}
	}

	return stats
}
