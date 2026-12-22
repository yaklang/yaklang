package httptpl

import (
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"time"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/cybertunnel/tpb"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"

	"github.com/davecgh/go-spew/spew"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/go-funk"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yak/cartesian"
	utils2 "github.com/yaklang/yaklang/common/yak/httptpl/utils"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
)

type requestRaw struct {
	Raw          []byte
	IsHttps      bool
	SNI          string
	Timeout      time.Duration
	OverrideHost string
	Params       map[string]interface{}
	Origin       *YakRequestBulkConfig

	// Template keeps the original raw request when execution defers variable
	// rendering until runtime. BaseVars holds URL-derived variables captured
	// during sequence generation so runtime can render template tags such as
	// {{Hostname}} together with updated extractor variables.
	Template       []byte
	BaseVars       map[string]any
	GenerationVars map[string]any
}

type RequestBulk struct {
	Requests      []*requestRaw
	RequestConfig *YakRequestBulkConfig
}

func (y *YakTemplate) GenerateRequestSequences(u string, renderPayload bool) []*RequestBulk {
	return y.generateRequestSequences(u, renderPayload, false)
}

// generateRequestSequences builds request sequences. When deferRawRender is
// true, raw HTTP requests keep their template so variables updated by
// extractors can be rendered at runtime instead of being frozen here.
func (y *YakTemplate) generateRequestSequences(u string, renderPayload bool, deferRawRender bool) []*RequestBulk {
	vars := utils.InterfaceToMapInterface(utils2.ExtractorVarsFromUrl(u))
	utils.MergeToMap(vars, y.Variables.ToMap())
	generationVars := make(map[string]any, len(vars))
	for k, v := range vars {
		generationVars[k] = v
	}

	// 分离出数组类型的变量和非数组类型的变量
	arrayVars := make(map[string][]string)
	staticVars := make(map[string]interface{})
	arrayVarKeys := make([]string, 0)

	for k, v := range vars {
		// 尝试转换为 []string
		if strSlice, ok := v.([]string); ok && len(strSlice) > 0 {
			arrayVars[k] = strSlice
			arrayVarKeys = append(arrayVarKeys, k)
		} else if strSlice := utils.StringArrayFilterEmpty(utils.InterfaceToStringSlice(v)); len(strSlice) > 0 {
			// 尝试通过 InterfaceToStringSlice 转换
			arrayVars[k] = strSlice
			arrayVarKeys = append(arrayVarKeys, k)
		} else {
			staticVars[k] = v
		}
	}

	// 如果没有数组变量，直接调用原函数
	if len(arrayVars) == 0 {
		return y._generateRequestSequences(u, renderPayload, vars, deferRawRender, generationVars)
	}

	// 准备笛卡尔积的输入
	cartesianInput := make([][]interface{}, len(arrayVarKeys))
	for i, key := range arrayVarKeys {
		values := arrayVars[key]
		cartesianInput[i] = make([]interface{}, len(values))
		for j, v := range values {
			cartesianInput[i][j] = v
		}
	}

	// 生成笛卡尔积并调用 _generateRequestSequences
	allBulks := make([]*RequestBulk, 0)
	err := cartesian.ProductEx(cartesianInput, func(combination []interface{}) error {
		// 创建当前组合的 vars
		currentVars := make(map[string]interface{})
		// 先复制静态变量
		for k, v := range staticVars {
			currentVars[k] = v
		}
		// 添加当前组合的数组变量值
		for i, key := range arrayVarKeys {
			currentVars[key] = combination[i]
		}

		// 调用原函数生成请求
		bulks := y._generateRequestSequences(u, renderPayload, currentVars, deferRawRender, generationVars)
		allBulks = append(allBulks, bulks...)
		return nil
	})

	if err != nil {
		log.Errorf("cartesian product failed: %v", err)
		return y._generateRequestSequences(u, renderPayload, vars, deferRawRender, generationVars)
	}

	return allBulks
}
func (y *YakTemplate) _generateRequestSequences(u string, renderPayload bool, vars map[string]interface{}, deferRawRender bool, generationVars map[string]any) []*RequestBulk {
	result := []*RequestBulk{}
	for _, sequenceCfg := range y.HTTPRequestSequences {
		var payloads map[string][]string
		seq := &RequestBulk{
			RequestConfig: sequenceCfg,
		}
		if renderPayload {
			payloads = sequenceCfg.Payloads.GetData()
		}
		for _, path := range sequenceCfg.Paths {
			pathsRaw, err := FuzzNucleiTag(path, vars, payloads, sequenceCfg.AttackMode)
			if err != nil {
				log.Error(err)
				continue
			}
			for _, pathRaw := range pathsRaw {
				path := string(pathRaw)
				isHttps := strings.HasPrefix(strings.ToLower(path), "https://")
				// isHttps, packet, err := lowhttp.ParseUrlToHttpRequestRaw(sequenceCfg.Method, path)
				uarlIns, err := url.Parse(path)
				if err != nil {
					log.Error(err)
					continue
				}
				packetStr := fmt.Sprintf(`%s %s HTTP/1.1
Host: %s
User-Agent: %s

`, sequenceCfg.Method, uarlIns.RequestURI(), uarlIns.Host, consts.DefaultUserAgent)

				packet := []byte(packetStr)
				for k, v := range sequenceCfg.Headers {
					packet = lowhttp.ReplaceHTTPPacketHeader(packet, k, v)
				}
				packet = append(packet, sequenceCfg.Body...)
				packetRaw, err := QuickFuzzNucleiTag(string(packet), vars)
				if err != nil {
					log.Error(err)
					continue
				}
				seq.Requests = append(seq.Requests, &requestRaw{
					Raw:     []byte(packetRaw),
					Origin:  sequenceCfg,
					IsHttps: isHttps,
				})
			}
		}
		for _, request := range sequenceCfg.HTTPRequests {
			isHttps := false
			v, ok := vars["Schema"]
			if ok {
				isHttps = v == "https"
			}
			if deferRawRender {
				baseVars := make(map[string]any, len(vars))
				for k, v := range vars {
					baseVars[k] = v
				}
				rawTemplate := []byte(request.Request)
				seq.Requests = append(seq.Requests, &requestRaw{
					Raw:            rawTemplate,
					Template:       rawTemplate,
					BaseVars:       baseVars,
					GenerationVars: generationVars,
					SNI:            request.SNI,
					Timeout:        request.Timeout,
					OverrideHost:   request.OverrideHost,
					Origin:         sequenceCfg,
					IsHttps:        isHttps,
				})
				continue
			}
			reqsRaw, err := FuzzNucleiTag(request.Request, vars, payloads, sequenceCfg.AttackMode)
			if err != nil {
				log.Error(err)
				continue
			}
			for _, reqRaw := range reqsRaw {
				seq.Requests = append(seq.Requests, &requestRaw{
					Raw:          reqRaw,
					SNI:          request.SNI,
					Timeout:      request.Timeout,
					OverrideHost: request.OverrideHost,
					Origin:       sequenceCfg,
					IsHttps:      isHttps,
				})
			}

		}
		result = append(result, seq)
	}
	return result
}

func (y *YakTemplate) ExecWithUrl(u string, config *Config, opts ...lowhttp.LowhttpOpt) (int, error) {
	defer func() {
		if err := recover(); err != nil {
			log.Error(err)
			utils.PrintCurrentGoroutineRuntimeStack()
		}
	}()

	if y.SelfContained {
		log.Debugf("skip self-contained template: %v", y.Name)
		return 0, nil
	}

	if config == nil {
		config = NewConfig()
	}

	applyCustomVariablesToTemplate(y, config)

	var count int64 = 0
	if y.ReverseConnectionNeed {
		var err error
		var require func(...float64) (string, string, error)
		if config.OOBRequireCallback == nil {
			require = RequireOOBAddr
		} else {
			require = config.OOBRequireCallback
		}
		reverse_url, reverse_dnslog_token, err := require(config.OOBTimeout)
		y.Variables.Set("interactsh-url", reverse_url)
		y.Variables.Set("interactsh", reverse_url)
		y.Variables.Set("interactsh_url", reverse_url)
		y.Variables.Set("reverse_dnslog_token", reverse_dnslog_token)
		if err != nil {
			log.Errorf("require oob addr failed: %v", err)
			return 0, err
		}
	}

	tplConcurrent := config.ConcurrentInTemplates
	if len(y.HTTPRequestSequences) > 0 {
		if y.Flow != "" {
			return y.execFlowWithUrl(u, config, opts)
		}
		return y.execConcurrentWithUrl(u, config, opts)
	} else if len(y.TCPRequestSequences) > 0 {
		swg := utils.NewSizedWaitGroup(tplConcurrent)
		for _, tcpReq := range y.TCPRequestSequences {
			swg.Add()
			tcpReq := tcpReq

			go func() {
				defer swg.Done()
				defer func() {
					if err := recover(); err != nil {
						utils.PrintCurrentGoroutineRuntimeStack()
					}
				}()
				p := y.Variables.ToMap()

				lowhttpConfig := lowhttp.NewLowhttpOption()
				for _, opt := range opts {
					opt(lowhttpConfig)
				}
				renderVars := utils2.ExtractorVarsFromUrl(u)
				err := tcpReq.Execute(config, p, renderVars, lowhttpConfig, y, func(response []*NucleiTcpResponse, matched bool, extractorResults map[string]any) {
					atomic.AddInt64(&count, 1)
					config.ExecuteTCPResultCallback(y, tcpReq, response, matched, extractorResults)
					if config.Debug || config.DebugResponse {
						fmt.Println("---------------------TCP RESPONSE---------------------")
						spew.Dump(response)
						fmt.Println("------------------------------------------------------")
					}

					if config.Debug {
						fmt.Println("---------------------TCP RESULT---------------------")
						fmt.Printf("%v Matched: %v\n", y.Name, matched)
						fmt.Println("--------------------- EXTRACTOR ----------------------")
						spew.Dump(extractorResults)
					} else {
						log.Infof("%v Matched: %v", y.Name, matched)
					}
				})
				if err != nil {
					log.Errorf("tcpReq.Execute failed: %s", err)
				}
			}()
		}
		swg.Wait()
		return int(count), nil
	} else {
		return 0, utils.Errorf("[%s] tcp/http is all empty!", y.Name)
	}
}

func (y *YakTemplate) Exec(config *Config, isHttps bool, reqOrigin []byte, opts ...lowhttp.LowhttpOpt) (int, error) {
	urlIns, err := lowhttp.ExtractURLFromHTTPRequestRaw(reqOrigin, isHttps)
	if err != nil {
		return 0, err
	}
	return y.ExecWithUrl(urlIns.String(), config, opts...)
}

// handleRequestSequences 渲染、发包、匹配、提取
func (y *YakTemplate) handleRequestSequences(config *Config, reqOrigin *YakRequestBulkConfig, reqSeqs []*requestRaw, payload map[string][]string, sender func(raw []byte, req *requestRaw) (*lowhttp.LowhttpResponse, error)) ([]*lowhttp.LowhttpResponse, []bool, bool, map[string]interface{}, int64) {
	// The additional bool return value (flowMatched) includes internal matchers
	// and is used for flow control; matchResults excludes internal matchers.
	defer func() {
		if err := recover(); err != nil {
			log.Error(err)
			utils.PrintCurrentGoroutineRuntimeStack()
		}
	}()
	var count int64 = 0
	if reqOrigin == nil {
		log.Error("request origin cannot be nil")
		return nil, nil, false, map[string]interface{}{}, count
	}

	if reqOrigin.Matcher == nil && len(reqOrigin.Extractor) == 0 {
		log.Error("request sequence matcher and extractor all empty!")
		return nil, nil, false, map[string]interface{}{}, count
	}

	extracted := make(map[string]interface{})

	reqConfig := reqOrigin
	matcher := reqConfig.Matcher
	var matchers []*YakMatcher
	matchersCondition := "and"
	if matcher != nil {
		if len(matcher.SubMatchers) > 0 {
			matchers = matcher.SubMatchers
			matchersCondition = matcher.SubMatcherCondition
		} else {
			matchers = []*YakMatcher{matcher}
		}
	}
	var matchResults []bool
	var flowMatched bool // includes internal matchers, used for flow control
	var responses []*lowhttp.LowhttpResponse
	var requestPackets [][]byte // store request packets for matcher
	var requestIsHttps []bool   // store isHttps for each request
	cacheRes := make(map[string]bool)
	runtimeVars := map[string]any{}
	if y != nil && y.Variables != nil {
		for k, v := range y.Variables.ToMap() {
			runtimeVars[k] = v
		}
	}
	if config != nil && len(config.CustomVariables) > 0 {
		for k, v := range config.CustomVariables {
			runtimeVars[k] = v
		}
	}
	matchHelper := func(rsp *lowhttp.LowhttpResponse, index int) bool {
		var flowMatchersResult []any // flow result: includes all matchers
		for matcherIndex, matcher := range matchers {
			if matcher.Id == 0 {
				var reqPacket []byte
				var isHttps bool
				if index < len(requestPackets) {
					reqPacket = requestPackets[index]
					isHttps = requestIsHttps[index]
				}
				matchResult, err := matcher.ExecuteWithConfig(config, &RespForMatch{
					RawPacket:     rsp.RawPacket,
					Duration:      rsp.GetDurationFloat(),
					RequestPacket: reqPacket,
					IsHttps:       isHttps,
				}, runtimeVars)
				if err != nil {
					log.Error("matcher execute failed: ", err)
				}
				flowMatchersResult = append(flowMatchersResult, matchResult)
			} else {
				if matcher.Id != index+1 {
					targetIndex := matcher.Id - 1
					hashKey := fmt.Sprintf("%v-%v", matcherIndex, targetIndex)
					if v, ok := cacheRes[hashKey]; ok {
						flowMatchersResult = append(flowMatchersResult, v)
					} else {
						if targetIndex >= len(responses) {
							flowMatchersResult = append(flowMatchersResult, false)
						} else {
							var reqPacket []byte
							var isHttps bool
							if targetIndex < len(requestPackets) {
								reqPacket = requestPackets[targetIndex]
								isHttps = requestIsHttps[targetIndex]
							}
							matchResult, err := matcher.ExecuteWithConfig(config, &RespForMatch{
								RawPacket:     responses[targetIndex].RawPacket,
								Duration:      responses[targetIndex].GetDurationFloat(),
								RequestPacket: reqPacket,
								IsHttps:       isHttps,
							}, runtimeVars)
							if err != nil {
								log.Error("matcher execute failed: ", err)
							}
							flowMatchersResult = append(flowMatchersResult, matchResult)
							cacheRes[hashKey] = matchResult
						}
					}
					continue
				}
				var reqPacket []byte
				var isHttps bool
				if index < len(requestPackets) {
					reqPacket = requestPackets[index]
					isHttps = requestIsHttps[index]
				}
				matchResult, err := matcher.ExecuteWithConfig(config, &RespForMatch{
					RawPacket:     rsp.RawPacket,
					Duration:      rsp.GetDurationFloat(),
					RequestPacket: reqPacket,
					IsHttps:       isHttps,
				}, runtimeVars)
				if err != nil {
					log.Error("matcher execute failed: ", err)
				}
				flowMatchersResult = append(flowMatchersResult, matchResult)
				hashKey := fmt.Sprintf("%v-%v", matcherIndex, index)
				cacheRes[hashKey] = matchResult
			}
		}
		// vuln result: skip internal matchers
		var vulnMatchersResult []any
		for i := range flowMatchersResult {
			if !matchers[i].Internal {
				vulnMatchersResult = append(vulnMatchersResult, flowMatchersResult[i])
			}
		}
		var matchRes bool
		if len(vulnMatchersResult) > 0 {
			if matchersCondition == "or" {
				matchRes = funk.Any(vulnMatchersResult...)
			} else {
				matchRes = funk.All(vulnMatchersResult...)
			}
		}
		// flow result: includes all matchers (for flow control / StopAtFirstMatch)
		var flowRes bool
		if len(flowMatchersResult) > 0 {
			if matchersCondition == "or" {
				flowRes = funk.Any(flowMatchersResult...)
			} else {
				flowRes = funk.All(flowMatchersResult...)
			}
		}
		matchResults = append(matchResults, matchRes)
		flowMatched = flowMatched || flowRes
		return flowRes
	}
	for index, req := range reqSeqs {
		log.Debugf("sequence exec with Req Index:%v", index)
		raw := req.Raw
		renderVars := y.Variables.ToMap()
		if len(req.Template) > 0 {
			raw = req.Template
			mergedVars := make(map[string]any, len(req.BaseVars)+len(renderVars))
			for k, v := range req.BaseVars {
				mergedVars[k] = v
			}
			for k, v := range renderVars {
				if oldV, existed := req.GenerationVars[k]; existed && reflect.DeepEqual(oldV, v) {
					// Keep the resolved value from Cartesian payload expansion.
					continue
				}
				mergedVars[k] = v
			}
			renderVars = mergedVars
		}
		reqs, err := FuzzNucleiTag(string(raw), renderVars, payload, reqConfig.AttackMode)
		if err != nil {
			log.Errorf("cannot mutate request: %v", err)
			continue
		}
		if len(reqs) <= 0 {
			log.Error("mutate request failed, empty requests")
			continue
		}
		for _, reqRaw := range reqs {
			atomic.AddInt64(&count, 1)
			rsp, err := sender([]byte(reqRaw), req)
			if y.ReverseConnectionNeed { // check token even if send error
				if v, ok := y.Variables.Get("reverse_dnslog_token"); ok {
					if config.OOBRequireCheckingTrigger == nil {
						y.InjectInteractshVar(codec.AnyToString(v.Data), config.RuntimeId, runtimeVars)
					}
				}
			}
			if err == nil {
				responses = append(responses, rsp)
				requestPackets = append(requestPackets, []byte(reqRaw))
				requestIsHttps = append(requestIsHttps, req.IsHttps)
			} else {
				// log.Error(err)
				continue
			}
			varsInResponse := LoadVarFromRawResponse(rsp.RawPacket, rsp.GetDurationFloat(), fmt.Sprintf("_%d", index+1))
			for k, v := range varsInResponse {
				runtimeVars[k] = v
			}

			for _, extractor := range reqOrigin.Extractor {
				if extractor.Id != 0 && extractor.Id != index+1 {
					continue
				}
				varIns, err := extractor.ExecuteWithRequest(rsp.RawPacket, []byte(reqRaw), req.IsHttps, y.Variables.ToMap())
				if err != nil {
					log.Error("extractor execute failed: ", err)
					continue
				}
				if varIns != nil {
					for k, v := range varIns {
						if v != nil { // if v is nil, not cover last value
							v := ExtractResultToString(v)
							y.Variables.Set(k, v)
							extracted[k] = v
						}
					}
				}
			}
			for k, v := range y.Variables.ToMap() {
				runtimeVars[k] = v
			}
			if !reqOrigin.AfterRequested {
				matchRes := matchHelper(rsp, index)
				if matchRes && reqOrigin.StopAtFirstMatch {
					// 第一次匹配就退出
					return responses, matchResults, flowMatched, extracted, count
				}
			}
		}

	}
	//if len(responses) > 0 {
	//	lastRsp := responses[len(responses)-1]
	//
	//}
	if reqOrigin.AfterRequested {
		for index, rsp := range responses {
			matchHelper(rsp, index)
		}
	}
	return responses, matchResults, flowMatched, extracted, count
}

func (y *YakTemplate) InjectInteractshVar(token string, runtimeID string, vars map[string]any) {
	DnsLogEvents, err := yakit.CheckDNSLogByToken(token, yakit.YakitPluginInfo{
		PluginName: y.ScriptName,
		RuntimeId:  runtimeID,
	})
	if err != nil {
		log.Error("CheckDNSLogByToken failed: ", err)
	}
	vars["interactsh_protocol"] = strings.Join(lo.Uniq(lo.Map(DnsLogEvents, func(item *tpb.DNSLogEvent, index int) string {
		if item.Type == "A" || item.Type == "AAAA" || item.Type == "CNAME" {
			return "dns"
		}
		return item.Type
	})), ",")
}

func applyCustomVariablesToTemplate(y *YakTemplate, config *Config) {
	if y == nil || config == nil {
		return
	}
	if len(config.CustomVariables) == 0 {
		return
	}
	if y.Variables == nil {
		y.Variables = NewVars()
	}
	for k, v := range config.CustomVariables {
		y.Variables.AutoSet(k, v)
	}
}
