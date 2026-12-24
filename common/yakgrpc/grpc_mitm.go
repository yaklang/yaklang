//go:build !yakit_exclude

package yakgrpc

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/consts"

	"github.com/yaklang/yaklang/common/schema"

	"github.com/yaklang/yaklang/common/netx"

	"github.com/davecgh/go-spew/spew"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/crep"
	"github.com/yaklang/yaklang/common/crep/trafficguard"
	"github.com/yaklang/yaklang/common/go-funk"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/minimartian"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httpctx"
	"github.com/yaklang/yaklang/common/yak"
	"github.com/yaklang/yaklang/common/yak/yaklib"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
	"github.com/yaklang/yaklang/common/yakgrpc/model"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type hijackStatusCode int8

var (
	waitHijack   hijackStatusCode = -1
	hijack       hijackStatusCode = 0
	finishHijack hijackStatusCode = 1
	autoFoward   hijackStatusCode = 2
)

var enabledHooks = yak.MITMAndPortScanHooks

var mitmSaveToDBLock = new(sync.Mutex)

const mitmConditionalHijackContextKey = "yakit_mitm_conditional_hijack"

func resolveMITMHijackTaskSource(conditionalHijack, conditionalManual bool) ypb.MITMHijackTaskSource {
	if conditionalManual {
		return ypb.MITMHijackTaskSource_MITM_HIJACK_TASK_SOURCE_CONDITIONAL_MANUAL
	}
	if conditionalHijack {
		return ypb.MITMHijackTaskSource_MITM_HIJACK_TASK_SOURCE_CONDITIONAL
	}
	return ypb.MITMHijackTaskSource_MITM_HIJACK_TASK_SOURCE_MANUAL
}

func feedbackFactory(db *gorm.DB, caller func(result *ypb.ExecResult) error, saveToDb bool, yakScriptName string) func(i interface{}) {
	return func(i interface{}) {
		if caller == nil {
			return
		}

		t, msg := yaklib.MarshalYakitOutput(i)
		if t == "" {
			return
		}
		ylog := &yaklib.YakitLog{
			Level:     t,
			Data:      msg,
			Timestamp: time.Now().Unix(),
		}
		raw, err := yaklib.YakitMessageGenerator(ylog)
		if err != nil {
			return
		}

		result := &ypb.ExecResult{
			IsMessage: true,
			Message:   raw,
		}
		if saveToDb {
			mitmSaveToDBLock.Lock()
			yakit.SaveExecResult(db, yakScriptName, result)
			mitmSaveToDBLock.Unlock()
		}

		caller(result)
		if err != nil {
			return
		}
		return
	}
}

var constClujore = func(i interface{}) func() interface{} {
	return func() interface{} {
		return i
	}
}

func (s *Server) MITM(stream ypb.Yak_MITMServer) error {
	defer func() {
		if err := recover(); err != nil {
			log.Errorf("mitm panic... %v", err)
		}
	}()

	var mServer *crep.MITMServer
	streamCtx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	mitmSendResp := func(rsp *ypb.MITMResponse) (sendError error) {
		defer func() {
			if err := recover(); err != nil {
				rspRaw, _ := json.Marshal(rsp)
				spew.Dump(rspRaw)
				sendError = utils.Errorf("send error: %s", err)
			}
		}()

		sendError = stream.Send(safeUTF8MITMResp(rsp))
		return
	}
	mitmSendRespLogged := func(rsp *ypb.MITMResponse) {
		err := mitmSendResp(rsp)
		if err != nil {
			log.Errorf("send error: %s", err)
		}
	}
	notifyMITMStartFailed := func(reason string) {
		reason = strings.TrimSpace(reason)
		if reason == "" {
			return
		}
		mitmSendRespLogged(&ypb.MITMResponse{
			HaveNotification:    true,
			NotificationContent: []byte(fmt.Sprintf("启动 MITM 服务器 ERROR!\n%v", reason)),
		})
	}

	execFeedback := yak.YakitCallerIf(func(result *ypb.ExecResult) error {
		return mitmSendResp(&ypb.MITMResponse{Message: result, HaveMessage: true})
	})
	feedbackToUser := feedbackFactory(s.GetProjectDatabase(), execFeedback, false, "")

	getPlainRequestBytes := getMITMDisplayRequestBytes
	getPlainResponseBytes := func(req *http.Request) []byte {
		var plainResponse []byte
		if httpctx.GetResponseIsModified(req) {
			plainResponse = httpctx.GetHijackedResponseBytes(req)
		} else {
			plainResponse = httpctx.GetPlainResponseBytes(req)
			if len(plainResponse) <= 0 {
				plainResponse = decodeAndCachePlainResponseBytes(req, httpctx.GetBareResponseBytes(req))
			}
		}
		return plainResponse
	}

	firstReq, err := stream.Recv()
	if err != nil {
		return utils.Errorf("recv first req failed: %s", err)
	}
	feedbackToUser("接收到 MITM 启动参数 / receive mitm config request")

	hostMapping := make(map[string]string)
	getDownstreamProxy := func(request *ypb.MITMRequest) ([]string, error) {
		downstreamProxy := strings.TrimSpace(request.GetDownstreamProxy())
		// 容错处理一下代理
		downstreamProxy = strings.Trim(downstreamProxy, `":`)
		if downstreamProxy == "0" {
			downstreamProxy = ""
		}
		downstreamProxys := strings.Split(downstreamProxy, ",")
		var (
			proxys      []string
			proxyErrors []string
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
			conn, err := netx.ProxyCheck(proxyUrl.String(), 5*time.Second)
			if err != nil {
				errInfo := "代理不通（Proxy Cannot be connected）"
				if errors.Is(err, netx.ErrorProxyAuthFailed) {
					errInfo = "认证失败（Proxy Auth Fail）"
				}
				errMsg := fmt.Sprintf("下游代理检测失败 / downstream proxy failed:[%v] %v", proxyUrl.String(), errInfo)
				log.Errorf("代理检测失败 / proxy check failed:[%v] %v: %v", proxyUrl.String(), errInfo, err)
				feedbackToUser(errMsg)
				proxyErrors = append(proxyErrors, errMsg)
				continue
			}
			if conn != nil {
				conn.Close()
			}
			proxys = append(proxys, proxyUrl.String())
		}
		if len(proxys) == 0 && len(proxyErrors) > 0 {
			return nil, utils.Errorf(strings.Join(proxyErrors, "; "))
		}
		return proxys, nil
	}
	var (
		host                                    string = "127.0.0.1"
		port                                    int    = 8089
		enableGMTLS                                    = firstReq.GetEnableGMTLS()
		preferGMTLS                                    = firstReq.GetPreferGMTLS()
		onlyGMTLS                                      = firstReq.GetOnlyEnableGMTLS()
		proxyUsername                                  = firstReq.GetProxyUsername()
		proxyPassword                                  = firstReq.GetProxyPassword()
		dnsServers                                     = firstReq.GetDnsServers()
		enableHostsMappingBeforeDownstreamProxy        = firstReq.GetEnableHostsMappingBeforeDownstreamProxy()
		forceDisableKeepAlive                          = firstReq.GetForceDisableKeepAlive()
		disableCACertPage                              = firstReq.GetDisableCACertPage()
		disableWebsocketCompression                    = firstReq.GetDisableWebsocketCompression()
		randomJA3                                      = firstReq.GetRandomJA3()
		disableTrafficGuard                            = utils.NewBool(firstReq.GetDisableTrafficGuard())
	)

	if firstReq.GetHost() != "" {
		host = firstReq.GetHost()
	}
	if firstReq.GetPort() > 0 {
		port = int(firstReq.GetPort())
	}

	addr := utils.HostPort(host, port)

	downstreamProxy, err := getDownstreamProxy(firstReq)
	if err != nil {
		notifyMITMStartFailed(err.Error())
		log.Errorf("close mitm server for %s, reason: %v", addr, err)
		return err
	}
	for _, pair := range firstReq.Hosts {
		hostMapping[pair.GetKey()] = pair.GetValue()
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

	log.Infof("start to listening mitm for %v", addr)
	log.Infof("start to create mitm server instance for %v", addr)

	// 创建一个劫持流用来控制流程
	hijackingStream := make(chan int64, 1)
	defer func() {
		close(hijackingStream)
	}()

	feedbackToUser("初始化劫持流... / initializing hijacking stream")

	// 设置过滤器
	// 10M - 10 * 1000 * 1000
	packetLimit := 8 * 10 * 1000 * 1000 // 80M

	/*
		设置过滤器
	*/
	var (
		filterManager       = GetMITMFilterManager(s.GetProjectDatabase(), s.GetProfileDatabase())
		hijackFilterManager = GetMITMHijackFilterManager(s.GetProjectDatabase())
	)

	/*
		设置内容替换模块，通过正则驱动
	*/
	replacer := yakit.NewMITMReplacer(func() []*ypb.MITMContentReplacer {
		result := yakit.GetKey(s.GetProfileDatabase(), yakit.MITMReplacerKeyRecords)
		if result != "" {
			var rules []*ypb.MITMContentReplacer
			_ = json.Unmarshal([]byte(result), &rules)
			if len(rules) > 0 {
				return rules
			}
		}
		return nil
	})
	replacer.AutoSaveCallback(func(items ...*yakit.MITMReplaceRule) {
		if len(items) <= 0 {
			yakit.SetKey(s.GetProfileDatabase(), yakit.MITMReplacerKeyRecords, "[]")
			return
		}
		raw, err := json.Marshal(items)
		if err != nil {
			return
		}
		yakit.SetKey(s.GetProfileDatabase(), yakit.MITMReplacerKeyRecords, string(raw))
	})

	recoverFilterAndReplacerSend := func() {
		mitmSendRespLogged(&ypb.MITMResponse{
			JustFilter:          true,
			FilterData:          filterManager.Data,
			JustContentReplacer: true,
			Replacers:           replacer.GetRules(),
		})
	}

	feedbackToUser("初始化过滤器... / initializing filters")

	// 开始准备劫持
	// var hijackedResponseByRequestPTRMap = new(sync.Map)

	// callers := yak.NewYakToCallerManager()
	mitmPluginCaller, err := yak.NewMixPluginCaller()
	if err != nil {
		return utils.Errorf("create mitm plugin manager failed: %s", err)
	}
	mitmPluginCaller.SetFeedback(execFeedback)
	mitmPluginCaller.SetDividedContext(true)
	mitmPluginCaller.SetConcurrent(20)
	mitmPluginCaller.SetLoadPluginTimeout(consts.GetGlobalCallerLoadPluginTimeout())
	mitmPluginCaller.SetCallPluginTimeout(consts.GetGlobalCallerCallPluginTimeout())
	if downstreamProxy != nil {
		mitmPluginCaller.SetProxy(downstreamProxy...)
	}

	buildGlobalHotPatchCaller := func() (*yak.MixPluginCaller, error) {
		caller, err := yak.NewMixPluginCaller()
		if err != nil {
			return nil, err
		}
		caller.SetFeedback(execFeedback)
		caller.SetDividedContext(true)
		caller.SetConcurrent(20)
		caller.SetLoadPluginTimeout(consts.GetGlobalCallerLoadPluginTimeout())
		caller.SetCallPluginTimeout(consts.GetGlobalCallerCallPluginTimeout())
		if downstreamProxy != nil {
			caller.SetProxy(downstreamProxy...)
		}
		return caller, nil
	}
	globalHotPatchCaller, err := buildGlobalHotPatchCaller()
	if err != nil {
		return utils.Errorf("create global hotpatch caller failed: %s", err)
	}
	hotPatchPipeline := newMitmGlobalHotPatchPipeline(streamCtx, mitmPluginCaller, globalHotPatchCaller, buildGlobalHotPatchCaller)

	cacheDebounce, _ := lo.NewDebounce(1*time.Second, func() {
		err := mitmSendResp(&ypb.MITMResponse{
			HaveNotification:    true,
			NotificationContent: []byte("MITM 插件去重缓存已重置"),
		})
		if err != nil {
			log.Errorf("send reset filter cache failed: %s", err)
		}
	})

	clearPluginHTTPFlowCache := func() {
		if mitmPluginCaller != nil {
			mitmPluginCaller.ResetFilter()
		}
		cacheDebounce()
	}

	controller := &hijackTaskController{
		taskStatusMap:  make(map[string]*taskStatus),
		canDequeueCond: sync.NewCond(&sync.Mutex{}),
		queueMux:       &sync.Mutex{},
		statusMapMux:   &sync.Mutex{},
		currentTask:    "",
	}

	waitNewHijackTask := func() { // 等待队列有可劫持任务
		controller.canDequeueCond.L.Lock()
		defer controller.canDequeueCond.L.Unlock()
		for !controller.canDequeue.IsSet() {
			controller.canDequeueCond.Wait()
		}
	}

	waitHijackFinish := func(currentStatus *taskStatus) {
		currentStatus.statusChangeCond.L.Lock()
		defer currentStatus.statusChangeCond.L.Unlock()
		for currentStatus.status < 1 { // 完成或者放行
			currentStatus.statusChangeCond.Wait()
		}
	}
	go func() {
		for {
			waitNewHijackTask()
			controller.currentTask = controller.nextTask()
			if controller.currentTask == "" {
				continue
			}
			currentStatus := controller.getStatus(controller.currentTask)
			currentStatus.setStatus(hijack)
			waitHijackFinish(currentStatus)
		}
	}()

	autoForward := utils.NewBool(true)
	conditionalManualHijacking := false
	var hijackModeLock sync.Mutex
	hijackToManual := utils.NewBool(hijackFilterManager.Data.GetHijackToManual())
	autoForwardCh := make(chan struct{}, 1)

	// Keep the session mode and its source in sync when traffic and UI commands race.
	triggerConditionalManual := func() {
		hijackModeLock.Lock()
		defer hijackModeLock.Unlock()
		if hijackToManual.IsSet() && autoForward.IsSet() {
			conditionalManualHijacking = true
			autoForward.UnSet()
			clearPluginHTTPFlowCache()
		}
	}
	taskSource := func(conditional bool) ypb.MITMHijackTaskSource {
		hijackModeLock.Lock()
		defer hijackModeLock.Unlock()
		return resolveMITMHijackTaskSource(autoForward.IsSet() && conditional, conditionalManualHijacking)
	}

	filterWebSocket := utils.NewBool(firstReq.GetFilterWebsocket())

	go func() {
		defer close(autoForwardCh)
		for {
			select {
			case <-streamCtx.Done():
				return
			case <-autoForwardCh:
			}
			controller.clear()
		}
	}()

	// 消息循环
	messageChan := make(chan *ypb.MITMRequest, 10000)
	go func() {
		defer close(messageChan)

		for {
			reqInstance, err := stream.Recv()
			if err != nil {
				log.Errorf("stream recv error: %v", err)
				return
			}

			if reqInstance.GetSetResetFilter() {
				filterManager.Recover()
				mitmSendRespLogged(&ypb.MITMResponse{
					JustFilter: true,
					FilterData: filterManager.Data,
				})
				clearPluginHTTPFlowCache()
				continue
			}

			if reqInstance.SetContentReplacers {
				log.Infof("recv mitm content-replacers[%v]", len(reqInstance.Replacers))
				if len(reqInstance.Replacers) > 0 {
					replacer.SetRules(reqInstance.Replacers...)
				} else {
					log.Infof("remove all content-replacer")
					replacer.SetRules()
				}
				recoverFilterAndReplacerSend()
				clearPluginHTTPFlowCache()
				continue
			}

			// 自动加载所有 MITM 插件（基础插件）
			if reqInstance.SetPluginMode {
				clearPluginHTTPFlowCache()
				if len(reqInstance.GetInitPluginNames()) > 0 {
					var plugins []string
					if len(reqInstance.GetInitPluginNames()) > 200 && false {
						plugins = reqInstance.GetInitPluginNames()[:200]
						mitmSendRespLogged(&ypb.MITMResponse{HaveNotification: true, NotificationContent: []byte(
							"批量加载插件受限，最多一次性加载200个插件",
						)})
					} else {
						plugins = reqInstance.GetInitPluginNames()
					}
					var failedPlugins []string // 失败插件
					var loadedPlugins []string
					mitmSendRespLogged(&ypb.MITMResponse{HaveLoadingSetter: true, LoadingFlag: true})
					swg := utils.NewSizedWaitGroup(50)
					wg := &sync.WaitGroup{}
					successScriptNameChan := make(chan string)
					failedScriptNameChan := make(chan string)
					wg.Add(2)
					go func() {
						defer wg.Done()
						for i := range successScriptNameChan {
							loadedPlugins = append(loadedPlugins, i)
						}
					}()
					go func() {
						defer wg.Done()
						for i := range failedScriptNameChan {
							failedPlugins = append(failedPlugins, i)
						}
					}()
					startTime := time.Now()
					for _, script := range yakit.QueryYakScriptByNames(s.GetProfileDatabase(), plugins...) {
						swg.Add()
						script := script
						go func() {
							defer swg.Done()
							err := mitmPluginCaller.LoadPluginEx(
								streamCtx,
								script, reqInstance.GetYakScriptParams()...,
							)
							if err != nil {
								failedScriptNameChan <- script.ScriptName
								log.Errorf("load %v failed: %s", script.ScriptName, err)
							} else {
								successScriptNameChan <- script.ScriptName
							}
						}()
					}
					swg.Wait()
					close(successScriptNameChan)
					close(failedScriptNameChan)
					wg.Wait()
					duration := time.Now().Sub(startTime).Seconds()
					mitmSendRespLogged(&ypb.MITMResponse{HaveLoadingSetter: true, LoadingFlag: false})
					mitmSendRespLogged(&ypb.MITMResponse{HaveNotification: true, NotificationContent: []byte(fmt.Sprintf(
						"初始化加载插件完成，加载成功【%v】个，失败【%v】个, 共耗时 %f 秒。", len(loadedPlugins), len(failedPlugins), duration,
					))})
				}
				clearPluginHTTPFlowCache()
				continue
			}

			// 清除 MITM 缓存
			if reqInstance.SetClearMITMPluginContext {
				clearPluginHTTPFlowCache()
				continue
			}

			// 清除 hook (会执行 clear 来清除垃圾)
			if reqInstance.RemoveHook {
				clearPluginHTTPFlowCache()
				mitmPluginCaller.GetNativeCaller().Remove(reqInstance.GetRemoveHookParams())
				mitmSendRespLogged(&ypb.MITMResponse{
					GetCurrentHook: true,
					Hooks:          mitmPluginCaller.GetNativeCaller().GetCurrentHooksGRPCModel(),
				})
				continue
			}

			// 设置自动转发
			if reqInstance.GetSetAutoForward() {
				autoForwardValue := reqInstance.GetAutoForwardValue()
				hijackModeLock.Lock()
				if autoForwardValue {
					conditionalManualHijacking = false
				}
				if autoForwardValue != autoForward.IsSet() {
					clearPluginHTTPFlowCache()
					beforeAuto := autoForward.IsSet() // 存当前状态
					log.Debugf("mitm-auto-forward: %v", autoForwardValue)
					autoForward.SetTo(autoForwardValue)
					if !beforeAuto && autoForwardValue { // 当 f -> t 时发送信号
						autoForwardCh <- struct{}{}
					}
				}
				hijackModeLock.Unlock()
			}

			// 设置中间人插件
			if reqInstance.SetYakScript {
				clearPluginHTTPFlowCache()
				script, _ := yakit.GetYakScript(s.GetProfileDatabase(), reqInstance.GetYakScriptID())
				if script != nil && (script.Type == "mitm" || script.Type == "port-scan") {
					log.Infof("start to load yakScript[%v]: %v 's capabilities", script.ID, script.ScriptName)
					// appendCallers(script.Content, script.ScriptName, reqInstance.YakScriptParams)
					err = mitmPluginCaller.LoadPluginEx(streamCtx, script, reqInstance.GetYakScriptParams()...)
					if err != nil {
						//_ = stream.Send(&ypb.MITMResponse{
						//	HaveNotification:    true,
						//	NotificationContent: []byte(fmt.Sprintf("加载失败[%v]：%v", script.ScriptName, err)),
						//})

						if len(script.GetParams()) > 0 {
							yakit.BroadcastData(yakit.ServerPushType_Error, fmt.Sprintf("加载失败[%v]：%v", script.ScriptName, err))
						}
						log.Error(err)
					}
					mitmSendRespLogged(&ypb.MITMResponse{
						GetCurrentHook: true,
						Hooks:          mitmPluginCaller.GetNativeCaller().GetCurrentHooksGRPCModel(),
					})
					continue
				}

				if script == nil && reqInstance.GetYakScriptContent() != "" {
					hotPatchScript := reqInstance.GetYakScriptContent()
					log.Info("start to load yakScriptContent content")
					err := mitmPluginCaller.LoadHotPatch(streamCtx, reqInstance.GetYakScriptParams(), hotPatchScript)
					mitmSendRespLogged(&ypb.MITMResponse{
						GetCurrentHook: true,
						Hooks:          mitmPluginCaller.GetNativeCaller().GetCurrentHooksGRPCModel(),
					})

					if err != nil {
						if strings.Contains(err.Error(), "YakVM Panic:") {
							splitErr := strings.SplitN(err.Error(), "YakVM Panic:", 2)
							err = utils.Error(splitErr[1])
						}
						yakit.BroadcastData(yakit.ServerPushType_Error, fmt.Sprintf("mitm load hotpatch script error:%v", err))
					}

					continue
				}
				continue
			}

			// 获取当前已经启用的插件
			if reqInstance.GetCurrentHook {
				mitmSendRespLogged(&ypb.MITMResponse{
					GetCurrentHook: true,
					Hooks:          mitmPluginCaller.GetNativeCaller().GetCurrentHooksGRPCModel(),
				})
				continue
			}

			// 更新过滤器
			if reqInstance.UpdateFilter {
				clearPluginHTTPFlowCache()
				filterManager.Update(reqInstance.FilterData)
				filterManager.Save()
				recoverFilterAndReplacerSend()
				continue
			}

			if reqInstance.UpdateHijackFilter {
				hijackToManual.SetTo(reqInstance.GetHijackFilterData().GetHijackToManual())
				if hijackFilterManager == nil {
					hijackFilterManager = NewMITMFilter(reqInstance.HijackFilterData)
				} else {
					hijackFilterManager.Update(reqInstance.HijackFilterData)
				}
				continue
			}

			// 是否过滤ws
			if reqInstance.GetUpdateFilterWebsocket() {
				filterWebSocket.SetTo(reqInstance.GetFilterWebsocket())
				continue
			}

			// 运行中热更新内置 TrafficGuard 扫描开关
			if reqInstance.GetUpdateDisableTrafficGuard() {
				disableTrafficGuard.SetTo(reqInstance.GetDisableTrafficGuard())
				log.Infof("MITM update DisableTrafficGuard to %v", reqInstance.GetDisableTrafficGuard())
				continue
			}

			// 运行时更新代理
			if reqInstance.GetSetDownstreamProxy() {
				downstreamProxy, err := getDownstreamProxy(reqInstance)
				if err == nil && mServer != nil {
					err = mServer.Configure(crep.MITM_SetDownstreamProxy(downstreamProxy...))
					if err != nil {
						feedbackToUser(fmt.Sprintf("设置下游代理失败 / set downstream proxy failed: %v", err))
						log.Errorf("set downstream proxy failed: %s", err)
					}
					mitmPluginCaller.SetProxy(downstreamProxy...)
					if global := hotPatchPipeline.getGlobalCaller(); global != nil {
						global.SetProxy(downstreamProxy...)
					}
					feedbackToUser(fmt.Sprintf("设置下游代理成功 / set downstream proxy successful: %v", downstreamProxy))
				}
			}
			messageChan <- reqInstance
		}
	}()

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

		// 保存Websocket Flow
		_, urlStr := lowhttp.ExtractWebsocketURLFromHTTPRequest(req)
		wshash := httpctx.GetWebsocketRequestHash(req)
		if wshash == "" {
			wshash = utils.CalcSha1(fmt.Sprintf("%p", req), fmt.Sprintf("%p", rsp), ts)
		}

		defer func() {
			wsFlow := yakit.BuildWebsocketFlow(true, wshash, requireWsFrameIndexByWSHash(wshash), finalResult[:])
			replacer.HookColorWs(finalResult, wsFlow)
			yakit.SaveWebsocketFlowEx(s.GetProjectDatabase(), wsFlow, func(err error) {
				if err != nil {
					log.Warnf("save websocket flow(from server) failed: %s", err)
				}
			})
		}()

		conditionalHijack := httpctx.GetContextBoolInfoFromRequest(req, mitmConditionalHijackContextKey)
		if autoForward.IsSet() && !conditionalHijack {
			// 自动转发的内容，按理说这儿应该接入内部规则
			return originRspRaw
		}

		if !httpctx.GetContextBoolInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest) {
			return raw
		}
		//_, ok := hijackedResponseByRequestPTRMap.Load(wshash)
		//if !ok {
		// return raw
		//}
		taskID := utils.CalcSha1(fmt.Sprintf("ws:%p[%s]", req, time.Now().String())) // ws特殊处理 由于一对多的模式 所以不需要请求劫持响应一一对应 响应和请求同级
		controller.Register(taskID)
		if controller.waitHijack(taskID) == autoFoward {
			return raw
		}
		defer func() {
			controller.finishHijack(taskID)
		}()

		wsReq := getPlainRequestBytes(req)
		responseCounter := time.Now().UnixNano()
		feedbackRspIns := &ypb.MITMResponse{
			ForResponse:      true,
			Payload:          raw,
			Url:              urlStr,
			ResponseId:       responseCounter,
			Request:          wsReq,
			IsHttps:          httpctx.GetRequestHTTPSWithFallback(req) || enableGMTLS,
			RemoteAddr:       httpctx.GetRemoteAddr(req),
			IsWebsocket:      true,
			HijackTaskSource: taskSource(conditionalHijack),
		}

		err = mitmSendResp(feedbackRspIns)
		if err != nil {
			log.Errorf("send response failed: %s", err)
			return raw
		}

		for {
			reqInstance, ok := <-messageChan
			if !ok {
				return raw
			}

			// 如果出现了问题，丢失上下文，可以通过 recover 来恢复
			if reqInstance.GetRecover() {
				log.Infof("retry recover mitm session")
				mitmSendRespLogged(feedbackRspIns)
				mitmSendRespLogged(&ypb.MITMResponse{
					JustFilter:          true,
					FilterData:          filterManager.Data,
					JustContentReplacer: true,
					Replacers:           replacer.GetRules(),
				})
				continue
			}

			if reqInstance.GetResponseId() < responseCounter {
				continue
			}

			if reqInstance.GetDrop() {
				return nil
			}

			if reqInstance.GetForward() {
				return originRspRaw
			}

			return reqInstance.GetResponse()
		}
	}

	handleHijackResponse := func(isHttps bool, req *http.Request, rspInstance *http.Response, rsp []byte, remoteAddr string) (hijackRsp []byte) {
		pluginCtx := httpctx.GetPluginContext(req)
		urlStr := httpctx.GetRequestURL(req)

		defer func() {
			if err := recover(); err != nil {
				log.Errorf("hijack response error: %s", err)
				utils.PrintCurrentGoroutineRuntimeStack()
			}

			newHijackRsp := hotPatchPipeline.CallAfterRequestWithCtx(pluginCtx, isHttps, urlStr, httpctx.GetBareRequestBytes(req), httpctx.GetRequestBytes(req), httpctx.GetBareResponseBytes(req), hijackRsp)
			if len(newHijackRsp) > 0 {
				httpctx.SetResponseModified(req, "yaklang.hook(ex) afterRequest")
				httpctx.SetHijackedResponseBytes(req, newHijackRsp)
				hijackRsp = newHijackRsp
			}
		}()
		originRspRaw := rsp[:]
		plainResponse := getPlainResponseBytes(req)
		if len(plainResponse) > 0 {
			httpctx.SetPlainResponseBytes(req, plainResponse)
			rsp = plainResponse
		}
		plainResponseHash := codec.Sha256(plainResponse)

		// use handled request
		plainRequest := getPlainRequestBytes(req)

		// 插件 Hook 的判定基准: 插件收到的是原始 plainResponse, 原样返回时不应被误判为修改。
		handleResponseModified := func(r []byte) bool {
			if codec.Sha256(r) != plainResponseHash {
				return true
			}
			return false
		}
		// 规则 Hook 的判定基准: 规则在 FixHTTPResponse 规范化后的报文上匹配/替换,
		// 因此"是否被规则修改"应比较 规范化报文 vs 规则处理结果, 而不是原始报文 vs 结果;
		// 否则未命中规则时, 规范化造成的字节差异(如 Content-Type 重组)会被误判为规则修改。
		ruleHookBaseline, _, err := lowhttp.FixHTTPResponse(plainResponse)
		if err != nil {
			ruleHookBaseline = plainResponse
		}
		ruleHookBaselineHash := codec.Sha256(ruleHookBaseline)
		handleRuleResponseModified := func(r []byte) bool {
			if codec.Sha256(r) != ruleHookBaselineHash {
				return true
			}
			return false
		}

		dropped := utils.NewBool(false)
		hotPatchPipeline.CallHijackResponseExWithCtx(pluginCtx, isHttps, urlStr, func() interface{} {
			return plainRequest
		}, func() interface{} {
			return plainResponse
		}, constClujore(func(i interface{}) {
			if ret := codec.AnyToBytes(i); handleResponseModified(ret) {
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
					return plainResponse
				}
			}, constClujore(func(i interface{}) {
				if ret := codec.AnyToBytes(i); handleResponseModified(ret) {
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

		conditionalResponseHijack := httpctx.GetContextBoolInfoFromRequest(req, mitmConditionalHijackContextKey) &&
			httpctx.GetContextBoolInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest)

		// 自动转发与否
		if autoForward.IsSet() && !conditionalResponseHijack { // 如果其请求是自动转发的，响应也不应该劫持
			httpctx.SetContextValueInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_AutoFoward, true)
			/*
				自动过滤下，不是所有 response 都应该替换
				应该替换的条件是不匹配过滤器的内容
			*/

			// 处理响应规则
			if replacer.HaveHijackingRules() {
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
				if handleRuleResponseModified(rspHooked) {
					httpctx.SetResponseModified(req, "yakit.rule.hook")
					httpctx.SetHijackedResponseBytes(req, rspHooked)
				}
				return rspHooked
			}
			return rsp
		}

		// 非自动转发的情况下处理替换器
		hookStart := time.Now()
		ruleCount := len(replacer.GetHijackingRules())
		urlStr = httpctx.GetRequestURL(req)
		rules, rsp1, shouldBeDropped := replacer.Hook(false, true, urlStr, rsp)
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

		if shouldBeDropped {
			log.Warn("response should be dropped(VIA replacer.hook)")
			httpctx.SetContextValueInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_IsDropped, true)
			return nil
		}
		if handleRuleResponseModified(rsp1) {
			rsp = rsp1
		}
		httpctx.AppendMatchedRule(req, rules...)
		if httpctx.IsWebsocketOpeningHandshake(req) {
			// The 101 response must not enter ordinary HTTP response hijacking, but
			// the opening request still owns the current manual hijack task. Release
			// it here so subsequent WebSocket frame tasks can be dequeued.
			controller.finishHijack(utils.CalcSha1(fmt.Sprintf("%p", req)))
			return rsp
		}
		responseCounter := time.Now().UnixNano()

		ptr := fmt.Sprintf("%p", req)
		if !httpctx.GetContextBoolInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest) {
			return rsp
		}

		rsp, _, err = lowhttp.FixHTTPResponse(rsp)
		if err != nil {
			log.Errorf("fix http response packet failed: %s", err)
			return originRspRaw
		}

		taskID := utils.CalcSha1(fmt.Sprintf("%p", req))
		if taskID != controller.currentTask { //  只劫持当前请求对应的响应，避免超时请求导致的错误响应劫持
			log.Debugf("not want resp, auto forward")
			return originRspRaw
		}

		defer func() {
			controller.finishHijack(taskID)
		}()

		var traceInfo *lowhttp.LowhttpTraceInfo
		if i, ok := httpctx.GetResponseTraceInfo(req).(*lowhttp.LowhttpTraceInfo); ok {
			traceInfo = i
		}

		feedbackRspIns := &ypb.MITMResponse{
			ForResponse:      true,
			Response:         rsp,
			Request:          plainRequest,
			ResponseId:       responseCounter,
			RemoteAddr:       remoteAddr,
			TraceInfo:        model.ToLowhttpTraceInfoGRPCModel(traceInfo),
			HijackTaskSource: taskSource(conditionalResponseHijack),
		}
		err = mitmSendResp(feedbackRspIns)
		if err != nil {
			log.Errorf("send response failed: %s", err)
			return rsp
		}

		httpctx.SetResponseViewedByUser(req)
		for {
			if autoForward.IsSet() && !conditionalResponseHijack {
				return rsp
			}
			reqInstance, ok := <-messageChan
			if !ok {
				return rsp
			}

			// 如果出现了问题，丢失上下文，可以通过 recover 来恢复
			if reqInstance.GetRecover() {
				log.Infof("retry recover mitm session")
				mitmSendRespLogged(feedbackRspIns)
				recoverFilterAndReplacerSend()
				continue
			}

			if reqInstance.GetResponseId() < responseCounter {
				continue
			}

			if reqInstance.GetDrop() {
				return nil
			}

			if reqInstance.GetForward() {
				return originRspRaw
			}

			response := reqInstance.GetResponse()
			if handleRuleResponseModified(response) {
				httpctx.SetResponseModified(req, "manual")
				httpctx.SetHijackedResponseBytes(req, response)
			}

			rspModified, _, err := lowhttp.FixHTTPResponse(response)
			if err != nil {
				log.Errorf("fix http response[req:%v] failed: %s", ptr, err.Error())
				return originRspRaw
			}

			if rspModified == nil {
				log.Error("BUG: http response is empty... use origin")
				return originRspRaw
			}
			return rspModified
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

		if !filterManager.IsPassed(req.Method, req.Host, urlStr, extName) {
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
			replacer.HookColorWs(finalResult, wsFlow)
			yakit.SaveWebsocketFlowEx(s.GetProjectDatabase(), wsFlow, func(err error) {
				if err != nil {
					log.Warnf("save websocket flow(from server) failed: %s", err)
				}
			})
		}()
		// 默认仅劫持匹配请求；用户也可以选择命中后进入手动劫持。
		conditionalHijack := hijackFilterManager != nil && !hijackFilterManager.IsEmpty() && hijackFilterManager.IsPassed(req.Method, req.Host, urlStr, extName)
		if conditionalHijack {
			log.Infof("[mitm] hijack ws request by hijack filter")
			triggerConditionalManual()
			httpctx.SetContextValueInfoFromRequest(req, mitmConditionalHijackContextKey, true)
		}

		// MITM 自动转发
		if autoForward.IsSet() && !conditionalHijack {
			return raw
		}

		var encode []string
		if utils.IsGzip(raw) {
			encode = append(encode, "gzip")
		}
		//if utils.IsProtobuf() {
		//	encode = append(encode, "protobuf")
		//}

		taskID := utils.CalcSha1(fmt.Sprintf("ws:%p[%s]", req, time.Now().String())) // ws特殊处理 由于一对多的模式 所以不需要请求劫持响应一一对应。
		controller.Register(taskID)
		if controller.waitHijack(taskID) == autoFoward { // 自动放行
			return raw
		}

		defer func() {
			controller.finishHijack(taskID)
		}()

		wsReq := getPlainRequestBytes(req)
		counter := time.Now().UnixNano()
		select {
		case hijackingStream <- counter:
		case <-streamCtx.Done():
			return raw
		}

		select {
		case <-streamCtx.Done():
			return raw
		case id, ok := <-hijackingStream:
			if !ok {
				return raw
			}

			for {
				feedbackOrigin := &ypb.MITMResponse{
					Request:             wsReq,
					Payload:             raw,
					IsHttps:             httpctx.GetRequestHTTPSWithFallback(req) || enableGMTLS,
					Url:                 urlStr,
					Id:                  id,
					FilterData:          filterManager.Data,
					JustContentReplacer: true,
					Replacers:           replacer.GetRules(),
					IsWebsocket:         true,
					RemoteAddr:          httpctx.GetRemoteAddr(req),
					HijackTaskSource:    taskSource(conditionalHijack),
				}
				err = mitmSendResp(feedbackOrigin)
				if err != nil {
					log.Errorf("send ws to mitm client failed: %s", err)
					return raw
				}

			RECV:
				reqInstance, ok := <-messageChan
				if !ok {
					cancel()
					return raw
				}

				if reqInstance.GetRecover() {
					mitmSendRespLogged(feedbackOrigin)
				}

				// 如果 ID 对不上，返回来的是旧的，已经不需要处理的 ID，则重新接受等待新的
				if reqInstance.GetId() < id {
					log.Warnf("MITM %v recv old hijacked request[%v]", addr, reqInstance.GetId())
					goto RECV
				}

				// 直接丢包
				if reqInstance.GetDrop() {
					return nil
				}

				// 原封不动转发
				if reqInstance.GetForward() {
					httpctx.SetContextValueInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest, false)
					return originReqRaw
				}

				if reqInstance.GetHijackResponse() {
					// 设置需要劫持resp
					httpctx.SetContextValueInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest, true)
					log.Infof("the ws hash: %s's mitm ws response is waiting for hijack response", wshash)
					continue // 需要重新回到recv
				}
				if reqInstance.GetCancelhijackResponse() {
					// 设置不需要劫持resp
					httpctx.SetContextValueInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest, false)
					log.Infof("the ws hash: %s's mitm ws response cancel hijack response", wshash)
					continue
				}

				// 把修改后的请求放回去
				requestModified := reqInstance.GetRequest()
				return requestModified
			}
		}
	}

	handleHijackRequest := func(isHttps bool, originReqIns *http.Request, req []byte) (hijackReq []byte) {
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
			ret := !filterManager.IsMIMEPassed(t)
			// 这里仅做“强路径”的提前过滤：避免影响普通 JS（弱路径由后续镜像阶段结合更多信号判定）。
			if isJavaScriptMIME(t) && isBundledJavaScriptStrongPath(strings.ToLower(urlPath)) {
				ret = true
			}
			httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.RESPONSE_CONTEXT_KEY_ResponseIsFiltered, ret)
			return ret
		})

		httpctx.SetMatchedRule(originReqIns, make([]*ypb.MITMContentReplacer, 0))
		originReqRaw := req[:]
		fixReq := lowhttp.FixHTTPRequest(req)
		fixReqIns, _ := lowhttp.ParseBytesToHttpRequest(fixReq)
		method := originReqIns.Method

		// make it plain (hash uses full wire packet; display paths use truncated packet via getPlainRequestBytes)
		hashSource := httpctx.GetBareRequestBytes(originReqIns)
		if len(hashSource) == 0 {
			hashSource = fixReq
		} else {
			hashSource = lowhttp.DeletePacketEncoding(hashSource)
		}
		originRequestHash := codec.Sha256(hashSource)
		plainRequest := getPlainRequestBytes(originReqIns)

		// modified ?
		handleRequestModified := func(newReqBytes []byte) bool {
			return codec.Sha256(newReqBytes) != originRequestHash
		}

		// 保证始终只有一个 Goroutine 在处理请求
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
			urlStr = utils.Url2UnEscapeString(urlRaw)
			urlPath = urlRaw.EscapedPath()
			hostname = urlRaw.Host
			extName = lowhttp.GetPathSuffix(urlRaw.EscapedPath())
			if strings.ToUpper(method) == "CONNECT" {
				urlStr = hostname
			}
			httpctx.SetRequestURL(originReqIns, urlStr)
		}

		// 过滤
		if !filterManager.IsPassed(method, hostname, urlStr, extName) {
			httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.REQUEST_CONTEXT_KEY_RequestIsFiltered, true)
			return req
		}

		pluginCtx := httpctx.GetPluginContext(originReqIns)

		defer func() {
			newHijackReq := hotPatchPipeline.CallBeforeRequestWithCtx(pluginCtx, isHttps, urlStr, httpctx.GetBareRequestBytes(originReqIns), hijackReq)
			if len(newHijackReq) > 0 && handleRequestModified(newHijackReq) {
				hijackReq = newHijackReq
				setModifiedRequest("yaklang.hook beforeRequest", hijackReq)
			}
		}()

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
		if handleRequestModified(req1) {
			req = req1
			modifiedByRule = true
			setModifiedRequest("yakit.mitm.replacer", req1)
		}

		// Handle mockHTTPRequest hook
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
					if ret := codec.AnyToBytes(replaced); handleRequestModified(ret) {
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

		// 默认仅劫持匹配请求；用户也可以选择命中后进入手动劫持。
		conditionalHijack := hijackFilterManager != nil && !hijackFilterManager.IsEmpty() && hijackFilterManager.IsPassed(method, hostname, urlStr, extName)
		if conditionalHijack {
			log.Infof("[mitm] hijack request by hijack filter")
			triggerConditionalManual()
			httpctx.SetContextValueInfoFromRequest(originReqIns, mitmConditionalHijackContextKey, true)
		}

		// MITM 手动劫持放行
		if autoForward.IsSet() && !conditionalHijack {
			httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.REQUEST_CONTEXT_KEY_AutoFoward, true)
			return req
		}

		taskID := utils.CalcSha1(fmt.Sprintf("%p", originReqIns))
		controller.Register(taskID)                      // 加入队列
		if controller.waitHijack(taskID) == autoFoward { // 等待劫持
			return req
		}

		defer func() {
			if !httpctx.GetContextBoolInfoFromRequest(originReqIns, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest) { // 如果不需要劫持请求则可以直接设置此次hijack已完成
				controller.finishHijack(taskID)
			}
		}()

		// 开始劫持
		counter := time.Now().UnixNano()
		select {
		case hijackingStream <- counter:
		case <-streamCtx.Done():
			return req
		}

		select {
		case <-streamCtx.Done():
			return req
		case id, ok := <-hijackingStream:
			// channel 可以保证线程安全
			if !ok {
				return req
			}
			httpctx.SetRequestViewedByUser(originReqIns)
			for {
				// IsHttps: 前端配置国密时强制 HTTPS，否则从 httpctx/TLS/ConnectToHTTPS 获取
				isHttpsVal := httpctx.GetRequestHTTPSWithFallback(originReqIns) || enableGMTLS
				displayReq := plainRequest
				if len(displayReq) == 0 {
					displayReq = getPlainRequestBytes(originReqIns)
				}
				feedbackOrigin := &ypb.MITMResponse{
					Request:             displayReq,
					Refresh:             false,
					IsHttps:             isHttpsVal,
					Url:                 urlStr,
					Id:                  id,
					FilterData:          filterManager.Data,
					JustContentReplacer: true,
					Replacers:           replacer.GetRules(),
					RemoteAddr:          httpctx.GetRemoteAddr(originReqIns),
					HijackTaskSource:    taskSource(conditionalHijack),
				}

				if lowhttp.IsMultipartFormDataRequest(displayReq) || !utf8.Valid(displayReq) {
					feedbackOrigin.Request = lowhttp.ConvertHTTPRequestToFuzzTag(displayReq)
				}

				err = mitmSendResp(feedbackOrigin)
				if err != nil {
					log.Errorf("send to mitm client failed: %s", err)
					return req
				}

			RECV:
				reqInstance, ok := <-messageChan
				if !ok {
					cancel()
					return req
				}

				// 如果出现了问题，丢失上下文，可以通过 recover 来恢复
				if reqInstance.GetRecover() {
					log.Infof("retry recover mitm session")
					mitmSendRespLogged(feedbackOrigin)
					continue
				}

				tags := reqInstance.GetTags()
				if len(tags) > 0 {
					httpctx.SetFlowTags(originReqIns, tags)
				}

				if reqInstance.GetHijackResponse() {
					// 设置需要劫持resp
					httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest, true)
					hijackedPtr := fmt.Sprintf("%p", originReqIns)
					log.Infof("the ptr: %v's mitm request is waiting for hijack response", hijackedPtr)
					continue
				}
				if reqInstance.GetCancelhijackResponse() {
					httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest, false)
					hijackedPtr := fmt.Sprintf("%p", originReqIns)
					log.Infof("the ptr: %v's mitm request cancel hijack response", hijackedPtr)
					continue
				}
				// 如果 ID 对不上，返回来的是旧的，已经不需要处理的 ID，则重新接受等待新的
				if reqInstance.GetId() < id {
					log.Warnf("MITM %v recv old hijacked request[%v]", addr, reqInstance.GetId())
					goto RECV
				}

				// 直接丢包
				if reqInstance.GetDrop() {
					log.Infof("MITM %v recv drop hijacked request[%v]", addr, reqInstance.GetId())
					httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest, false) // 设置无需劫持resp
					httpctx.SetContextValueInfoFromRequest(originReqIns, httpctx.REQUEST_CONTEXT_KEY_IsDropped, true)
					// 保存到数据库
					log.Debugf("start to create httpflow from mitm[%v %v]", originReqIns.Method, truncate(originReqIns.URL.String()))
					startCreateFlow := time.Now()
					flow, err := yakit.CreateHTTPFlowFromHTTPWithNoRspSaved(httpctx.GetRequestHTTPSWithFallback(originReqIns) || enableGMTLS, originReqIns, "mitm", originReqIns.URL.String(), remoteAddr, yakit.CreateHTTPFlowWithRequestIns(fixReqIns))
					if err != nil {
						log.Errorf("save http flow[%v %v] from mitm failed: %s", originReqIns.Method, originReqIns.URL.String(), err)
						return nil
					}
					log.Debugf("yakit.CreateHTTPFlowFromHTTPWithBodySaved for %v cost: %s", truncate(originReqIns.URL.String()), time.Now().Sub(startCreateFlow))
					// Hidden Index 用来标注 MITM 劫持的顺序
					flow.Hash = flow.CalcHash()
					flow.AddTagToFirst(yakit.HTTPFlowTagDiscarded)
					flow.Purple()

					log.Debugf("mitmPluginCaller.HijackSaveHTTPFlow for %v cost: %s", truncate(originReqIns.URL.String()), time.Now().Sub(startCreateFlow))
					startCreateFlow = time.Now()

					// HOOK 存储过程
					flow.Hash = flow.CalcHash()
					flow.StatusCode = 200 // 这里先设置成200
					flow.Response = ""
					// log.Infof("start to do sth with tag")
					for i := 0; i < 3; i++ {
						startCreateFlow = time.Now()
						// 用户丢弃请求后，这个flow表现在http history中应该是不包含响应的
						err = yakit.InsertHTTPFlow(s.GetProjectDatabase(), flow)
						log.Debugf("insert http flow %v cost: %s", truncate(originReqIns.URL.String()), time.Now().Sub(startCreateFlow))
						if err != nil {
							log.Errorf("create / save httpflow from mirror error: %s", err)
							time.Sleep(time.Duration(rand.Intn(300)) * time.Millisecond)
							continue
						}
						break
					}
					return nil
				}

				// 原封不动转发
				if reqInstance.GetForward() {
					return originReqRaw
				}

				current, renderErr := renderMITMSubmittedRequest(reqInstance.GetRequest())
				if renderErr != nil {
					log.Errorf("render manually submitted MITM request failed: %v", renderErr)
					mitmSendRespLogged(&ypb.MITMResponse{
						HaveNotification:    true,
						NotificationContent: []byte(fmt.Sprintf("渲染请求中的 Fuzztag 失败：%v", renderErr)),
					})
					goto RECV
				}
				if handleRequestModified(current) {
					setModifiedRequest("user", current)
				}
				return current
			}
		}
	}

	streamRecorderFactory := minimartian.HTTPStreamRecorderFactory(func(isHTTPS bool, req *http.Request, rsp *http.Response, headerBytes []byte, sizeThreshold int64) (io.WriteCloser, error) {
		if httpctx.IsFiltered(req) {
			return nil, nil
		}
		return yakit.NewHTTPFlowStreamRecorder(s.GetProjectDatabase(), isHTTPS, req, rsp, headerBytes, sizeThreshold)
	})

	handleMirrorResponse := func(isHttps bool, reqUrl string, req *http.Request, rsp *http.Response, remoteAddr string) {
		addCounter()

		// 不符合劫持条件就不劫持
		isFilteredByResponse := httpctx.GetContextBoolInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_ResponseIsFiltered)
		isFilteredByRequest := httpctx.GetContextBoolInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_RequestIsFiltered)
		isRequestModified := httpctx.GetRequestIsModified(req)
		isResponseModified := httpctx.GetResponseIsModified(req)
		isResponseDropped := httpctx.GetContextBoolInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_IsDropped)
		isFiltered := isFilteredByResponse || isFilteredByRequest || (filterWebSocket.IsSet() && httpctx.GetIsWebWebsocketRequest(req))
		isViewed := httpctx.GetRequestViewedByUser(req) || httpctx.GetResponseViewedByUser(req)
		isModified := isRequestModified || isResponseModified

		plainRequest := getMITMPlainRequestBytes(req)
		plainResponse := getPlainResponseBytes(req)
		responseOverSize := false
		if len(plainResponse) > packetLimit {
			responseOverSize = true
		}
		header, body := lowhttp.SplitHTTPPacketFast(plainResponse)
		if responseOverSize {
			plainResponse = []byte(header)
		}

		// 默认过滤 chunk/static JS（避免误伤：综合 path/mime/缓存头/少量 body 特征判定）
		if rsp != nil {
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
			}
		}

		// 内置敏感信息检测(TrafficGuard): 在过滤判定之前无条件扫描(不受任何过滤策略影响)。
		// 与早期实现不同: 命中敏感信息的流量"不再"强制取消过滤进入 MITM History(避免污染 MITM TAB),
		// 而是当它本应被过滤时, 改以"插件流量"(source_type=scan + FromPlugin)形式保存到插件输出,
		// 既留存证据, 又不混入手动劫持/镜像列表。一次扫描, 复用结果, 不二次开销。
		// 用户可通过 MITMRequest.DisableTrafficGuard 禁用内置规则, 并在运行中通过 UpdateDisableTrafficGuard 热更新。
		var tgFindings []trafficguard.Finding
		if !disableTrafficGuard.IsSet() {
			tgFindings = trafficguard.ScanFindings(reqUrl, plainRequest, plainResponse)
		}
		// tgSaveAsPlugin: 本应被过滤、但命中了敏感信息 -> 以插件流量形式保留(不进 MITM TAB)。
		tgSaveAsPlugin := isFiltered && len(tgFindings) > 0

		shouldBeHijacked := !isFiltered

		pluginCtx := httpctx.GetPluginContext(req)
		go func() {
			hotPatchPipeline.MirrorHTTPFlowWithCtx(pluginCtx, isHttps, reqUrl, plainRequest, plainResponse, body, shouldBeHijacked)
		}()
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
				bareReq := httpctx.GetPlainRequestBytes(req)
				if len(bareReq) == 0 {
					bareReq = httpctx.GetBareRequestBytes(req)
				}
				log.Debugf("[KV] save bare Request(%d)", id)

				if len(bareReq) > 0 && id > 0 {
					keyStr := strconv.FormatUint(uint64(id), 10) + "_request"
					yakit.SetProjectKeyWithGroup(s.GetProjectDatabase(), keyStr, bareReq, yakit.BARE_REQUEST_GROUP)
				}
			}

			if httpctx.GetResponseIsModified(req) || isResponseDropped {
				bareRsp := httpctx.GetPlainResponseBytes(req)
				if len(bareRsp) == 0 {
					bareRsp = httpctx.GetBareResponseBytes(req)
				}
				log.Debugf("[KV] save bare Response(%d)", id)

				if len(bareRsp) > 0 && id > 0 {
					keyStr := strconv.FormatUint(uint64(id), 10) + "_response"
					yakit.SetProjectKeyWithGroup(s.GetProjectDatabase(), keyStr, bareRsp, yakit.BARE_RESPONSE_GROUP)
				}
			}
		}

		// 保存到数据库（前端配置国密时强制 HTTPS，否则从 req 的 httpctx/TLS/ConnectToHTTPS 获取）
		saveIsHttps := httpctx.GetRequestHTTPSWithFallback(req) || enableGMTLS
		log.Debugf("start to create httpflow from mitm[%v %v]", req.Method, truncate(reqUrl))
		startCreateFlow := time.Now()
		var flow *schema.HTTPFlow
		if httpctx.GetContextBoolInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_NOLOG) {
			flow, err = yakit.CreateHTTPFlowFromHTTPWithNoRspSaved(saveIsHttps, req, "mitm", reqUrl, remoteAddr)
			flow.StatusCode = 200 // 先设置成200
		} else {
			var duration time.Duration
			if i, ok := httpctx.GetResponseTraceInfo(req).(*lowhttp.LowhttpTraceInfo); ok {
				duration = i.TotalTime
			}
			flow, err = yakit.CreateHTTPFlowFromHTTPWithBodySaved(saveIsHttps, req, rsp, "mitm", reqUrl, remoteAddr, yakit.CreateHTTPFlowWithDuration(duration)) // , !responseOverSize)
		}
		if err != nil {
			log.Errorf("save http flow[%v %v] from mitm failed: %s", req.Method, reqUrl, err)
			return
		}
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
		// 这样它不会出现在 MITM History(source_type=mitm) TAB, 而是进入"插件输出", 既留证据又不污染列表。
		// 必须在 CalcHash 之前设置(SourceType/FromPlugin 参与 Hash 计算)。
		if tgSaveAsPlugin {
			flow.SourceType = schema.HTTPFlow_SourceType_SCAN
			flow.FromPlugin = trafficguard.PluginName
		}

		flow.Hash = flow.CalcHash()

		// Check if response was mocked
		if httpctx.GetShouldMockResponse(req) {
			flow.AddTagToFirst(yakit.HTTPFlowTagMockResponse)
			flow.Blue()
		}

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
		if replacer != nil {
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
					err = yakit.CreateOrUpdateExtractedDataEx(-1, e)
					if err != nil {
						log.Errorf("save hookcolor error: %s", err)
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
			// 额外添加用户手动设置的标签，确保其优先级最高
			userTags := httpctx.GetFlowTags(req)
			if len(userTags) > 0 {
				flow.AddTagToFirst(userTags...)
			}
			// 内置高危凭证检测(TrafficGuard): 默认随 MITM 开启, 可通过 DisableTrafficGuard 关闭(运行中支持热更新)。
			// 复用上面过滤前已扫描的 tgFindings(命中即把流量标红并生成"高危/中危" Risk), 避免二次扫描。
			trafficguard.ApplyToFlow(s.GetProjectDatabase(), flow, tgFindings, plainRequest, plainResponse)
			if identity, ok := httpctx.GetBrowserInstance(req); ok {
				yakit.ApplyBrowserInstanceToHTTPFlow(flow, identity)
			}
			tags := flow.Tags
			var err error
			if recorder, ok := httpctx.GetResponseStreamRecorder(req).(*yakit.HTTPFlowStreamRecorder); ok {
				err = recorder.Finalize(flow)
				if err == nil {
					saveBarePacketHandler(flow.ID)
				}
			} else {
				err = yakit.InsertHTTPFlowEx(flow, false, func() {
					saveBarePacketHandler(flow.ID)
				})
			}
			if err != nil {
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
		} else if recorder, ok := httpctx.GetResponseStreamRecorder(req).(*yakit.HTTPFlowStreamRecorder); ok {
			if err := recorder.Drop(); err != nil {
				log.Warnf("drop HTTP stream flow rejected by save hook failed: %v", err)
			}
		}
	}
	// 核心 MITM 服务器
	var opts []crep.MITMConfig
	for _, cert := range firstReq.GetCertificates() {
		opts = append(opts, crep.MITM_MutualTLSClient(cert.CrtPem, cert.KeyPem, cert.GetCaCertificates()...))
	}
	if randomJA3 {
		opts = append(opts, crep.MITM_RandomJA3(true))
	}
	opts = append(opts,
		crep.MITM_EnableMITMCACertPage(!disableCACertPage),
		crep.MITM_EnableWebsocketCompression(!disableWebsocketCompression),
		crep.MITM_ProxyAuth(proxyUsername, proxyPassword),
		crep.MITM_SetHijackedMaxContentLength(packetLimit),
		crep.MITM_SetDownstreamProxy(downstreamProxy...),
		crep.MITM_SetHTTPResponseHijackRaw(handleHijackResponse),
		crep.MITM_SetHTTPRequestHijackRaw(handleHijackRequest),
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

	// 发送第一个设置状态
	recoverFilterAndReplacerSend()
	// 发送第二个来设置 replacer
	recoverFilterAndReplacerSend()

	log.Infof("start serve mitm server for %s", addr)
	// err = mServer.Run(ctx)
	err = mServer.ServeWithListenedCallback(streamCtx, utils.HostPort(host, port), func() {
		browserIngressReady()
		feedbackToUser("MITM 服务器已启动 / starting mitm server")
	})
	if err != nil {
		log.Errorf("close mitm server for %s, reason: %v", addr, err)
		return err
	}

	return nil
}

func mitmConnectionLimits(limits *ypb.MITMConnectionLimits) crep.MITMConfig {
	return crep.MITM_SetConnectionLimits(minimartian.ConnectionLimits{
		MaxClients:           int(limits.GetMaxClientConnections()),
		MaxUpstream:          int(limits.GetMaxUpstreamConnections()),
		MaxUpstreamPerTarget: int(limits.GetMaxUpstreamConnectionsPerTarget()),
		UpstreamDialTimeout:  time.Duration(limits.GetUpstreamDialTimeoutSeconds()) * time.Second,
		ClientHandshake:      time.Duration(limits.GetClientHandshakeTimeoutSeconds()) * time.Second,
		ClientRequestIO:      time.Duration(limits.GetClientRequestIOTimeoutSeconds()) * time.Second,
	})
}

func (s *Server) DownloadMITMCert(ctx context.Context, _ *ypb.Empty) (*ypb.MITMCert, error) {
	crep.InitMITMCert()
	ca, _, err := crep.GetDefaultCaAndKey()
	if err != nil {
		return nil, utils.Errorf("fetch default ca/key failed: %s", err)
	}
	return &ypb.MITMCert{CaCerts: ca, LocalFile: crep.GetDefaultCaFilePath()}, nil
}

func (s *Server) DownloadMITMGMCert(ctx context.Context, _ *ypb.Empty) (*ypb.MITMCert, error) {
	crep.InitMITMCert()
	ca, _, err := crep.GetDefaultGMCaAndKey()
	if err != nil {
		return nil, utils.Errorf("fetch default GM ca/key failed: %s", err)
	}
	return &ypb.MITMCert{CaCerts: ca, LocalFile: crep.GetDefaultGMCaFilePath()}, nil
}

func (s *Server) ExportMITMReplacerRules(ctx context.Context, _ *ypb.Empty) (*ypb.ExportMITMReplacerRulesResponse, error) {
	result := yakit.GetKey(s.GetProfileDatabase(), yakit.MITMReplacerKeyRecords)
	if result != "" {
		var replacers []*ypb.MITMContentReplacer
		err := json.Unmarshal([]byte(result), &replacers)
		if err != nil {
			return nil, err
		}
		raw, err := json.MarshalIndent(replacers, "", "    ")
		if err != nil {
			return nil, err
		}
		return &ypb.ExportMITMReplacerRulesResponse{JsonRaw: raw}, nil
	}
	return nil, utils.Errorf("no existed key records")
}

func (s *Server) ImportMITMReplacerRules(ctx context.Context, req *ypb.ImportMITMReplacerRulesRequest) (*ypb.Empty, error) {
	replace := req.GetReplaceAll()

	var newRules []*ypb.MITMContentReplacer
	var newRule ypb.MITMContentReplacer
	_ = json.Unmarshal(req.GetJsonRaw(), &newRules)
	if len(newRules) < 0 {
		_ = json.Unmarshal(req.GetJsonRaw(), &newRule)
		if newRule.Rule == "" {
			return nil, utils.Error("cannot identify rule (json)")
		}
		newRules = append(newRules, &newRule)
	}

	if len(newRules) <= 0 {
		return nil, utils.Error("规则解析失败(没有新规则导入): no new rules found")
	}

	if replace {
		err := yakit.SetKey(s.GetProfileDatabase(), yakit.MITMReplacerKeyRecords, string(req.GetJsonRaw()))
		if err != nil {
			return nil, err
		}
		return &ypb.Empty{}, nil
	}

	var existed []*ypb.MITMContentReplacer
	result := yakit.GetKey(s.GetProfileDatabase(), yakit.MITMReplacerKeyRecords)
	if result != "" {
		_ = json.Unmarshal([]byte(result), &existed)
	}

	funk.ForEach(newRules, func(r *ypb.MITMContentReplacer) {
		r.Index += int32(len(existed))
	})
	existed = append(existed, newRules...)
	raw, err := json.Marshal(existed)
	if err != nil {
		return nil, err
	}
	_ = yakit.SetKey(s.GetProfileDatabase(), yakit.MITMReplacerKeyRecords, string(raw))
	if err != nil {
		return nil, err
	}
	return &ypb.Empty{}, nil
}

func (s *Server) SetCurrentRules(c context.Context, req *ypb.MITMContentReplacers) (*ypb.Empty, error) {
	raw, err := json.Marshal(req.GetRules())
	if err != nil {
		return nil, err
	}
	err = yakit.SetKey(s.GetProfileDatabase(), yakit.MITMReplacerKeyRecords, string(raw))
	if err != nil {
		return nil, err
	}
	return &ypb.Empty{}, nil
}

func (s *Server) GetCurrentRules(c context.Context, req *ypb.Empty) (*ypb.MITMContentReplacers, error) {
	result := yakit.GetKey(s.GetProfileDatabase(), yakit.MITMReplacerKeyRecords)
	var rules []*ypb.MITMContentReplacer
	_ = json.Unmarshal([]byte(result), &rules)
	return &ypb.MITMContentReplacers{Rules: rules}, nil
}

func (s *Server) QueryMITMReplacerRules(ctx context.Context, req *ypb.QueryMITMReplacerRulesRequest) (*ypb.QueryMITMReplacerRulesResponse, error) {
	// 所有替换规则
	result := yakit.GetKey(s.GetProfileDatabase(), yakit.MITMReplacerKeyRecords)
	var allRules []*ypb.MITMContentReplacer
	if result != "" {
		err := json.Unmarshal([]byte(result), &allRules)
		if err != nil {
			return nil, utils.Errorf("unmarshal MITM replacer rules failed: %s", err)
		}
	}

	keyword := strings.TrimSpace(req.GetKeyWord())

	// 如果没有关键字，返回所有规则
	if keyword == "" {
		return &ypb.QueryMITMReplacerRulesResponse{
			Rules: &ypb.MITMContentReplacers{Rules: allRules},
		}, nil
	}

	// 根据关键字过滤规则
	var filteredRules []*ypb.MITMContentReplacer
	keywordLower := strings.ToLower(keyword)

	for _, rule := range allRules {
		// 检查规则VerboseName
		if rule.GetVerboseName() != "" &&
			strings.Contains(strings.ToLower(rule.GetVerboseName()), keywordLower) {
			filteredRules = append(filteredRules, rule)
			continue
		}

		// 检查规则内容
		if rule.GetRule() != "" &&
			strings.Contains(strings.ToLower(rule.GetRule()), keywordLower) {
			filteredRules = append(filteredRules, rule)
			continue
		}

		// 检查替换结果
		if rule.GetResult() != "" &&
			strings.Contains(strings.ToLower(rule.GetResult()), keywordLower) {
			filteredRules = append(filteredRules, rule)
			continue
		}

		// 检查 ExtraTag
		for _, tag := range rule.GetExtraTag() {
			if tag != "" && strings.Contains(strings.ToLower(tag), keywordLower) {
				filteredRules = append(filteredRules, rule)
				break
			}
		}
	}

	return &ypb.QueryMITMReplacerRulesResponse{
		Rules: &ypb.MITMContentReplacers{Rules: filteredRules},
	}, nil
}

func (s *Server) DeduplicateMITMReplacerRules(ctx context.Context, _ *ypb.Empty) (*ypb.DbOperateMessage, error) {
	result := yakit.GetKey(s.GetProfileDatabase(), yakit.MITMReplacerKeyRecords)
	var allRules []*ypb.MITMContentReplacer
	if result != "" {
		if err := json.Unmarshal([]byte(result), &allRules); err != nil {
			return nil, utils.Errorf("unmarshal MITM replacer rules failed: %s", err)
		}
	}
	beforeCount := len(allRules)
	if beforeCount == 0 {
		return &ypb.DbOperateMessage{
			TableName:    "mitm_replacer_rules",
			Operation:    "deduplicate",
			EffectRows:   0,
			ExtraMessage: "no rules to deduplicate",
		}, nil
	}

	// 按 Rule+Result+VerboseName 去重，保留首次出现的（用结构体作 key 避免分隔符导致的哈希碰撞）
	type ruleKey struct {
		Rule, Result, VerboseName string
	}
	seen := make(map[ruleKey]bool)
	var deduped []*ypb.MITMContentReplacer
	for _, rule := range allRules {
		key := ruleKey{
			Rule:        rule.GetRule(),
			Result:      rule.GetResult(),
			VerboseName: rule.GetVerboseName(),
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		deduped = append(deduped, rule)
	}

	// 重新分配 Index
	for i := range deduped {
		deduped[i].Index = int32(i)
	}

	raw, err := json.Marshal(deduped)
	if err != nil {
		return nil, err
	}
	if err := yakit.SetKey(s.GetProfileDatabase(), yakit.MITMReplacerKeyRecords, string(raw)); err != nil {
		return nil, err
	}
	removed := int64(beforeCount - len(deduped))
	return &ypb.DbOperateMessage{
		TableName:    "mitm_replacer_rules",
		Operation:    "deduplicate",
		EffectRows:   removed,
		ExtraMessage: fmt.Sprintf("removed %d duplicate rules", removed),
	}, nil
}

func truncate(u string) string {
	if len(u) > 64 {
		return u[:64] + "..."
	}
	return u
}

func (s *Server) GenerateURL(ctx context.Context, req *ypb.GenerateURLRequest) (*ypb.GenerateURLResponse, error) {
	var userInfo *url.Userinfo
	var host string
	if req.GetUsername() != "" {
		if req.GetPassword() != "" {
			userInfo = url.UserPassword(req.GetUsername(), req.GetPassword())
		} else {
			userInfo = url.User(req.GetUsername())
		}
	}
	if req.GetScheme() == "http" && req.GetPort() == 80 {
		host = req.GetHost()
	} else if req.GetScheme() == "https" && req.GetPort() == 443 {
		host = req.GetHost()
	} else {
		host = fmt.Sprintf("%s:%d", req.GetHost(), req.GetPort())
	}
	u := url.URL{
		Scheme: req.GetScheme(),
		User:   userInfo,
		Host:   host,
	}

	return &ypb.GenerateURLResponse{
		URL: u.String(),
	}, nil
}

type hijackTaskController struct {
	taskQueue []string
	queueMux  *sync.Mutex

	taskStatusMap map[string]*taskStatus
	statusMapMux  *sync.Mutex

	currentTask string

	canDequeue     utils.AtomicBool
	canDequeueCond *sync.Cond
}

type taskStatus struct {
	status           hijackStatusCode
	statusChangeCond *sync.Cond
}

func (h *hijackTaskController) Register(taskID string) {
	h.enqueue(taskID)
	if h.queueSize() == 1 {
		h.canDequeueCond.L.Lock() // 第一个元素进入队列的时候，需要唤醒等待的线程
		h.canDequeue.Set()
		h.canDequeueCond.Broadcast()
		h.canDequeueCond.L.Unlock()
	}
}

func (h *hijackTaskController) waitHijack(taskID string) hijackStatusCode { // mitm 任务等待劫持 任务调用
	thisStatus := h.getStatus(taskID)
	if thisStatus == nil { // 如果没有查到状态则自动放行
		return autoFoward
	}
	thisStatus.statusChangeCond.L.Lock()
	defer thisStatus.statusChangeCond.L.Unlock()
	for thisStatus.status == waitHijack { // 状态不为等待即可放行
		thisStatus.statusChangeCond.Wait()
	}
	return thisStatus.status
}

func (h *hijackTaskController) finishHijack(taskID string) { // mitm 任务结束 任务调用
	thisStatus := h.getStatus(taskID)
	if thisStatus == nil { // 如果没有查到状态则自动放行
		return
	}
	thisStatus.setStatus(finishHijack)
}

func (h *hijackTaskController) nextTask() string {
	return h.dequeue()
}

func (h *hijackTaskController) clear() {
	h.queueMux.Lock()
	h.statusMapMux.Lock()
	defer func() {
		h.queueMux.Unlock()
		h.statusMapMux.Unlock()
	}()

	for key, t := range h.taskStatusMap {
		if key == h.currentTask {
			continue
		}
		t.setStatus(autoFoward)
		delete(h.taskStatusMap, key)
	}
	h.currentTask = ""
	h.taskQueue = h.taskQueue[:0]
	h.canDequeue.UnSet()
}

func (h *hijackTaskController) enqueue(s string) {
	h.queueMux.Lock()
	defer h.queueMux.Unlock()
	h.taskQueue = append(h.taskQueue, s)
	h.setStatus(s, &taskStatus{
		status:           waitHijack,
		statusChangeCond: sync.NewCond(&sync.Mutex{}),
	})
}

func (h *hijackTaskController) dequeue() string {
	h.queueMux.Lock()
	defer h.queueMux.Unlock()
	if len(h.taskQueue) == 0 {
		return ""
	}
	item := h.taskQueue[0]
	h.taskQueue = h.taskQueue[1:]
	if len(h.taskQueue) == 0 { // 队列空 则停止下次请求
		h.canDequeue.UnSet()
	}
	return item
}

func (h *hijackTaskController) queueSize() int {
	return len(h.taskQueue)
}

func (h *hijackTaskController) getStatus(s string) *taskStatus {
	h.statusMapMux.Lock()
	defer h.statusMapMux.Unlock()
	return h.taskStatusMap[s]
}

func (h *hijackTaskController) setStatus(r string, s *taskStatus) {
	h.statusMapMux.Lock()
	defer h.statusMapMux.Unlock()
	h.taskStatusMap[r] = s
}

func (t *taskStatus) setStatus(s hijackStatusCode) {
	t.statusChangeCond.L.Lock()
	t.status = s
	t.statusChangeCond.Broadcast()
	t.statusChangeCond.L.Unlock()
}

// parseDownstreamProxy 解析并校验下游代理，凭据含 @# 等特殊字符时能正确解析
func parseDownstreamProxy(proxy string) (*url.URL, error) {
	normalized, err := normalizeProxyURL(proxy)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(normalized)
	if err != nil {
		return nil, err
	}
	_, port, err := utils.ParseStringToHostPort(u.Host)
	if err != nil {
		return nil, utils.Errorf("parse host to host:port failed " + err.Error())
	}
	if port <= 0 {
		return nil, utils.Errorf("缺乏端口（Miss Port）")
	}
	return u, nil
}

// parseProxyCreds 按「最后 @」拆分 userinfo 与 host，返回 (scheme, user, pass, host)。无认证时 ok=false。
// 自实现原因：# 为 RFC fragment 分隔符，url.Parse 在 # 处截断，密码含 # 时 @host 被当 fragment 丢弃。
// 注：Go 的 url.Parse 对 @ 已用 LastIndex 且允许 userinfo 含 @，但 # 的问题无法规避，故统一自解析。
func parseProxyCreds(raw string) (scheme, user, pass, host string, ok bool, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", "", "", false, utils.Errorf("empty proxy")
	}
	idx := strings.Index(raw, "://")
	if idx < 0 {
		return "", "", "", "", false, utils.Errorf("invalid proxy format")
	}
	scheme, rest := raw[:idx], raw[idx+3:]
	lastAt := strings.LastIndex(rest, "@")
	if lastAt < 0 {
		return scheme, "", "", rest, false, nil
	}
	host = rest[lastAt+1:]
	if i := strings.Index(host, "#"); i >= 0 {
		host = host[:i]
	}
	user, pass = rest[:lastAt], ""
	if colon := strings.Index(user, ":"); colon >= 0 {
		user, pass = user[:colon], user[colon+1:]
	}
	return scheme, user, pass, host, true, nil
}

// normalizeProxyURL 凭据含 @# 等特殊字符时 url.Parse 可能解析错误，按「最后 @ 分隔」重解析并编码。
func normalizeProxyURL(raw string) (string, error) {
	scheme, user, pass, host, hasAuth, err := parseProxyCreds(raw)
	if err != nil {
		return "", err
	}
	if !hasAuth {
		return raw, nil
	}
	ui := url.User(user)
	if pass != "" {
		ui = url.UserPassword(user, pass)
	}
	return scheme + "://" + ui.String() + "@" + host, nil
}
