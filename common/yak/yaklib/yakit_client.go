package yaklib

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/antlr4yak"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"net/http"
	"time"
)

func YakitOutputToExecResult(i interface{}) *ypb.ExecResult {
	switch ret := i.(type) {
	case *YakitProgress:
		raw, _ := YakitMessageGenerator(ret)
		return &ypb.ExecResult{
			IsMessage: true,
			Message:   raw,
		}
	case *YakitLog:
		raw, _ := YakitMessageGenerator(ret)
		if raw != nil {
			return &ypb.ExecResult{
				IsMessage: true,
				Message:   raw,
			}
		}
	case *ypb.ExecResult:
		return ret
	default:
		log.Warnf("YakitOutputToExecResult unknown type: %T", i)
	}
	return nil
}

// NewVirtualYakitClient 用于脚本执行结果在 grpc 调用时的消息传递
func NewVirtualYakitClient(h func(i *ypb.ExecResult) error) *YakitClient {
	remoteClient := NewYakitClient("")
	remoteClient.send = func(i interface{}) error { // 对于脚本传递的消息，需要封装成 ExecResult
		result := YakitOutputToExecResult(i)
		if result != nil && result.RuntimeID == "" && remoteClient.runtimeID != "" {
			result.RuntimeID = remoteClient.runtimeID
		}
		if h != nil && result != nil {
			return h(result)
		}
		return fmt.Errorf("convert to ExecResult failed: `%v`", i)
	}
	return remoteClient
}

func NewVirtualYakitClientWithRuntimeID(h func(i *ypb.ExecResult) error, runtimeID string) *YakitClient {
	yakitClient := NewVirtualYakitClient(h)
	yakitClient.runtimeID = runtimeID
	return yakitClient
}

func RawHandlerToExecOutput(h func(any) error) func(result *ypb.ExecResult) error {
	return func(result *ypb.ExecResult) error {
		return h(result)
	}
}

type YakitClient struct {
	addr      string
	client    *http.Client
	yakLogger *YakLogger
	send      func(i interface{}) error
	runtimeID string
}

// NewYakitClient 基于 webhook 地址创建一个 Yakit 客户端（导出名为 yakit.NewClient）
// 参数:
//   - addr: Yakit webhook 地址，为空时输出回退到日志
//
// 返回值:
//   - Yakit 客户端对象
//
// Example:
// ```
// client = yakit.NewClient("http://127.0.0.1:8080/webhook")
// yakit.InitYakit(client)
// ```
func NewYakitClient(addr string) *YakitClient {
	logger := CreateYakLogger()
	client := &YakitClient{
		addr: addr,
		client: &http.Client{
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{
					InsecureSkipVerify: true,
					MinVersion:         tls.VersionSSL30, // nolint[:staticcheck]
					MaxVersion:         tls.VersionTLS13,
				},
				TLSHandshakeTimeout:   10 * time.Second,
				DisableCompression:    true,
				MaxIdleConns:          1,
				MaxIdleConnsPerHost:   1,
				MaxConnsPerHost:       1,
				IdleConnTimeout:       5 * time.Minute,
				ResponseHeaderTimeout: 30 * time.Second,
				ExpectContinueTimeout: 30 * time.Second,
			},
			Timeout: 15 * time.Second,
		},
		yakLogger: logger,
	}

	client.send = func(i interface{}) error {
		if client == nil {
			return utils.Errorf("no client set")
		}

		if client.addr == "" {
			return nil
		}

		msgRaw, err := YakitMessageGenerator(i)
		if err != nil {
			return err
		}
		req, err := http.NewRequest("GET", client.addr, bytes.NewBuffer(msgRaw))
		if err != nil {
			return utils.Errorf("build http request failed: %s", err)
		}
		_, err = client.client.Do(req)
		if err != nil {
			log.Errorf("client failed: %s", err)
			return err
		}
		return nil
	}
	client.client.Timeout = 15 * time.Second
	return client
}
func (c *YakitClient) SetYakLog(logger *YakLogger) {
	c.yakLogger = logger
}

func (c *YakitClient) RawSend(i any) error {
	if c.send == nil {
		return nil
	}
	return c.send(i)
}

// 输入
func (c *YakitClient) YakitLog(level string, tmp string, items ...interface{}) error {
	var data = tmp
	if len(items) > 0 {
		data = fmt.Sprintf(tmp, items...)
	}
	logger := c.yakLogger.Info
	switch level {
	case "warn":
		logger = c.yakLogger.Warn
	case "debug":
		logger = c.yakLogger.Debug
	case "error":
		logger = c.yakLogger.Error
	}
	logger(yakitLogPreview(data))
	return c.send(&YakitLog{
		Level:     level,
		Data:      data,
		Timestamp: time.Now().Unix(),
	})
}

func yakitLogPreview(data string) string {
	if len(data) <= 256 {
		return data
	}
	var prefix [100]rune
	count := 0
	for _, char := range data {
		prefix[count] = char
		count++
		if count == len(prefix) {
			return string(prefix[:]) + "..."
		}
	}
	return data
}

func (c *YakitClient) YakitDraw(level string, data interface{}) {
	err := c.send(&YakitLog{
		Level:     level,
		Data:      utils.InterfaceToString(data),
		Timestamp: time.Now().Unix(),
	})
	if err != nil {
		log.Error(err)
	}
}

// Output 向 Yakit 输出任意可识别对象（自动按类型选择输出通道，导出名为 yakit.Output）
//
// 这是 Yakit 结构化输出的统一入口：传入对象后会按其类型自动选择正确的展示通道，无需关心底层协议。
// 支持的对象类型包括：yakit.NewTable 表格、yakit.New*Graph 图表、风险(risk)、HTTP 流量(schema.HTTPFlow)、
// 指纹扫描结果(servicescan/fp.MatchResult)、状态卡片、表格行(yakit.TableData) 等。
// 这意味着可以把扫描器的原生结果对象直接 Output 出去，由 Yakit 渲染成对应的卡片/表格。
//
// 参数:
//   - i: 要输出的对象（表格、图表、扫描结果对象等）
//
// 返回值:
//   - 错误信息（输出失败时返回）
//
// Example:
// ```
// // 1) 输出表格与图表
// table = yakit.NewTable("host", "port")
// table.Append("10.0.0.1", "80")
// yakit.Output(table)
//
// pie = yakit.NewPieGraph("severity"); pie.Add("high", 3); pie.Add("low", 7)
// yakit.Output(pie)
//
// // 2) 联动：把 servicescan 的原生结果对象直接 Output，由 Yakit 渲染为指纹卡片
// // （端口扫描依赖网络，示意性示例）
// // for result in servicescan.Scan("127.0.0.1", "80")~ { yakit.Output(result) }
// ```
func (c *YakitClient) Output(i interface{}) error {
	level, msg := MarshalYakitOutput(i)
	return c.YakitLog(level, msg)
}
func (c *YakitClient) SendRaw(y *YakitLog) error {
	if c == nil {
		return utils.Error("no client")
	}
	return c.send(y)
}

func SetEngineClient(e *antlr4yak.Engine, client *YakitClient) {
	BindEngineClient(e, client)

	// 修改全局默认客户端；显式绑定保留原有的默认客户端更新语义。
	InitYakit(client)
}

// BindEngineClient sets the engine's client without changing the global default.
func BindEngineClient(e *antlr4yak.Engine, client *YakitClient) {
	e.OverrideRuntimeGlobalVariables(map[string]any{
		"yakit": GetExtYakitLibByClient(client),
		"risk": map[string]any{
			"Save":                      YakitSaveRiskBuilder(client),
			"NewRisk":                   YakitNewRiskBuilder(client),
			"CheckDNSLogByToken":        yakit.YakitNewCheckDNSLogByToken(yakit.YakitPluginInfo{}),
			"CheckHTTPLogByToken":       yakit.YakitNewCheckHTTPLogByToken(yakit.YakitPluginInfo{}),
			"CheckRandomTriggerByToken": yakit.YakitNewCheckRandomTriggerByToken(yakit.YakitPluginInfo{}),
			"CheckICMPTriggerByLength":  yakit.YakitNewCheckICMPTriggerByLength(yakit.YakitPluginInfo{}),
		},
	})
}
