package yaklib

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/crep"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/minimartian"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httpctx"
)

var MitmExports = map[string]interface{}{
	"Start":  startMitm,
	"Bridge": startBridge,

	"maxContentLength":     mitmMaxContentLength,
	"isTransparent":        mitmConfigIsTransparent,
	"context":              mitmConfigContext,
	"host":                 mitmConfigHost,
	"callback":             mitmConfigCallback,
	"hijackHTTPRequest":    mitmConfigHijackHTTPRequest,
	"hijackHTTPResponse":   mitmConfigHijackHTTPResponse,
	"hijackHTTPResponseEx": mitmConfigHijackHTTPResponseEx,
	"mockHTTPRequest":      mitmConfigMockHTTPRequest,
	"wscallback":           mitmConfigWSCallback,
	"wsforcetext":          mitmConfigWSForceTextFrame,
	"rootCA":               mitmConfigCertAndKey,
	"gmRootCA":             mitmConfigGMCertAndKey,
	"useDefaultCA":         mitmConfigUseDefault,
	"emudhra":              mitmConfigEMudhra,
	"gmtls":                mitmConfigGMTLS,
	"gmtlsPrefer":          mitmConfigGMTLSPrefer,
	"gmtlsOnly":            mitmConfigGMTLSOnly,
	"randomJA3":            mitmConfigRandomJA3,
	"sni":                  mitmConfigSNI,
	"boringFail":           mitmConfigBoringFail,
	"extraIncomingConn":    mitmConfigExtraIncomingConn,
	"extraIncomingConnChanWithStrongLocalHost": mitmConfigExtraIncomingConnChanWithStrongLocalHost,

	// Certificate management functions
	"AddMITMRootCertIntoSystem":      crep.AddMITMRootCertIntoSystem,
	"WithdrawMITMRootCertFromSystem": crep.WithdrawMITMRootCertFromSystem,
	"VerifyMITMRootCertInstalled":    crep.VerifyMITMRootCertInstalled,
	"VerifyMITMRootCertNotInstalled": crep.VerifyMITMRootCertNotInstalled,
	"QuickVerifyMITMRootCert":        crep.QuickVerifyMITMRootCert,
	"TestCertificateOperations":      crep.TestCertificateOperations,

	"grpcMitmKey":                DefaultGRPCMitmKey,
	"GetDefaultExtraConnManager": getDefaultExtraConnManager,
}

// Start 启动一个 MITM (中间人)代理服务器，可接收零个到多个选项函数影响其行为
// 如果没有指定 CA 证书和私钥，那么将使用内置的证书和私钥
// 参数:
//   - port: 代理服务器监听端口
//   - opts: 可选配置，例如 mitm.host、mitm.callback、mitm.hijackHTTPRequest
//
// 返回值:
//   - 错误信息，启动失败或服务异常退出时返回非空
//
// Example:
// ```
// mitm.Start(8080, mitm.host("127.0.0.1"), mitm.callback(func(isHttps, urlStr, req, rsp) { http.dump(req); http.dump(rsp)  })) // 启动一个中间人代理服务器，并将请求和响应打印到标准输出
// ```
func startMitm(
	port int,
	opts ...MitmConfigOpt,
) error {
	return startBridge(port, "", opts...)
}

type mitmConfig struct {
	ctx                    context.Context
	host                   string
	callback               func(isHttps bool, urlStr string, r *http.Request, rsp *http.Response)
	wsForceTextFrame       bool
	wscallback             func(data []byte, isRequest bool) interface{}
	mitmCert, mitmPkey     []byte
	mitmGMCert, mitmGMPKey []byte
	useDefaultMitmCert     bool
	useEMudhra             bool
	maxContentLength       int
	gmtls                  bool
	gmtlsPrefer            bool
	gmtlsOnly              bool
	randomJA3              bool
	sni                    string
	overwriteSNI           bool
	boringFail             bool
	dialer                 func(timeout time.Duration, target string) (net.Conn, error)

	// 是否开启透明劫持
	isTransparent            bool
	hijackRequest            func(isHttps bool, urlStr string, req []byte, forward func([]byte), reject func())
	hijackWebsocketDataFrame func(isHttps bool, urlStr string, req []byte, forward func([]byte), reject func())
	hijackResponse           func(isHttps bool, urlStr string, rsp []byte, forward func([]byte), reject func())
	hijackResponseEx         func(isHttps bool, urlStr string, req, rsp []byte, forward func([]byte), reject func())
	mockHTTPRequest          func(isHttps bool, urlStr string, req []byte, mockResponse func(rsp interface{}))

	// extra incoming connection channels (legacy, for backward compatibility)
	extraIncomingConnChans []chan net.Conn
	// extra incoming connection channels with wrapperedConn
	extraIncomingConnChansEx []chan *minimartian.WrapperedConn
}

type MitmConfigOpt func(config *mitmConfig)

// isTransparent 是一个选项函数，用于指定中间人代理服务器是否开启透明劫持模式，默认为false
// 在开启透明模式下，所有流量都会被默认转发，所有的回调函数都会被忽略
// 参数:
//   - b: 是否开启透明劫持
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.isTransparent(true))
// ```
func mitmConfigIsTransparent(b bool) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.isTransparent = b
	}
}

// gmtls 是一个选项参数，用于指定中间人代理服务器是否开启 GMTLS 劫持模式，默认为false
// 在开启 GMTLS 劫持模式下，中间人代理服务器会劫持所有的 GMTLS 流量
// 参数:
//   - b: 是否开启 GMTLS 劫持模式
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.gmtls(true))
// ```
func mitmConfigGMTLS(b bool) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.gmtls = b
	}
}

// gmtlsPrefer 是一个选项参数，用于指定中间人代理服务器是否优先使用 GMTLS 劫持模式，默认为false
// 在开启 GMTLS 劫持模式下，中间人代理服务器会优先使用 GMTLS 劫持模式
// 参数:
//   - b: 是否优先使用 GMTLS 劫持模式
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.gmtlsPrefer(true))
// ```
func mitmConfigGMTLSPrefer(b bool) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.gmtlsPrefer = b
	}
}

// gmtlsOnly 是一个选项参数，用于指定中间人代理服务器是否只使用 GMTLS 劫持模式，默认为false
// 在开启 GMTLS 劫持模式下，中间人代理服务器只会使用 GMTLS 劫持模式
// 参数:
//   - b: 是否只使用 GMTLS 劫持模式
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.gmtlsOnly(true))
// ```
func mitmConfigGMTLSOnly(b bool) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.gmtlsOnly = b
	}
}

var MitmConfigContext = mitmConfigContext

// context 是一个选项函数，用于指定中间人代理服务器的上下文，可通过取消上下文来停止服务
// 参数:
//   - ctx: 上下文对象
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.context(context.Background()))
// ```
func mitmConfigContext(ctx context.Context) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.ctx = ctx
	}
}

// useDefaultCA 是一个选项函数，用于指定中间人代理服务器是否使用内置的证书和私钥，默认为true
// 默认的证书与私钥路径：~/yakit-projects/yak-mitm-ca.crt 和 ~/yakit-projects/yak-mitm-ca.key
// 参数:
//   - t: 是否使用内置证书和私钥
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.useDefaultCA(true))
// ```
func mitmConfigUseDefault(t bool) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.useDefaultMitmCert = t
	}
}

// emudhra 使用已公开泄露的 eMudhra 中间 CA 进行 TLS 信任测试，默认关闭。
// 已更新吊销信息或强制证书透明度的客户端会拒绝此证书。
// 不可与 mitm.rootCA 同时使用；不会覆盖本地保存的默认 CA。
//
// Example:
// ```
// mitm.Start(8080, mitm.emudhra(true))
// ```
func mitmConfigEMudhra(enabled bool) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.useEMudhra = enabled
	}
}

// host 是一个选项函数，用于指定中间人代理服务器的监听地址，默认为空，即监听所有网卡
// 参数:
//   - host: 监听地址
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.host("127.0.0.1"))
// ```
func mitmConfigHost(host string) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.host = host
	}
}

// callback 是一个选项函数，用于指定中间人代理服务器的回调函数，当接收到请求和响应后会调用该回调函数
// 参数:
//   - f: 回调函数，参数依次为是否 HTTPS、URL、请求对象、响应对象
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.callback(func(isHttps, urlStr, req, rsp) { http.dump(req); http.dump(rsp)  }))
// ```
func mitmConfigCallback(f func(bool, string, *http.Request, *http.Response)) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.callback = f
	}
}

// hijackHTTPRequest 是一个选项函数，用于指定中间人代理服务器的请求劫持函数，当接收到请求后，会调用该回调函数
// 通过调用该回调函数的第四个参数，可以修改请求内容，通过调用该回调函数的第五个参数，可以丢弃请求
// 参数:
//   - h: 请求劫持回调，参数依次为是否 HTTPS、URL、请求报文、修改函数、丢弃函数
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.hijackHTTPRequest(func(isHttps, urlStr, req, modified, dropped) {
// // 添加一个额外的请求头
// req = poc.ReplaceHTTPPacketHeader(req, "AAA", "BBB")
// modified(req)
// }
// ))
// ```
func mitmConfigHijackHTTPRequest(h func(isHttps bool, u string, req []byte, modified func([]byte), dropped func())) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.hijackRequest = h
	}
}

var MITMConfigHijackHTTPResponse = mitmConfigHijackHTTPResponse

// hijackHTTPResponse 是一个选项函数，用于指定中间人代理服务器的响应劫持函数，当接收到响应后，会调用该回调函数
// 通过调用该回调函数的第四个参数，可以修改响应内容，通过调用该回调函数的第五个参数，可以丢弃响应
// 参数:
//   - h: 响应劫持回调，参数依次为是否 HTTPS、URL、响应报文、修改函数、丢弃函数
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.hijackHTTPResponse(func(isHttps, urlStr, rsp, modified, dropped) {
// // 修改响应体为hijacked
// rsp = poc.ReplaceBody(rsp, b"hijacked", false)
// modified(rsp)
// }
// ))
// ```
func mitmConfigHijackHTTPResponse(h func(isHttps bool, u string, rsp []byte, modified func([]byte), dropped func())) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.hijackResponse = h
	}
}

// hijackHTTPResponseEx 是一个选项函数，用于指定中间人代理服务器的响应劫持函数，当接收到响应后，会调用该回调函数
// 通过调用该回调函数的第五个参数，可以修改响应内容，通过调用该回调函数的第六个参数，可以丢弃响应
// 它与 hijackHTTPResponse 的区别在于，它可以获取到原始请求报文
// 参数:
//   - h: 响应劫持回调，参数依次为是否 HTTPS、URL、请求报文、响应报文、修改函数、丢弃函数
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.hijackHTTPResponseEx(func(isHttps, urlStr, req, rsp, modified, dropped) {
// // 修改响应体为hijacked
// rsp = poc.ReplaceBody(rsp, b"hijacked", false)
// modified(rsp)
// }
// ))
// ```
func mitmConfigHijackHTTPResponseEx(h func(bool, string, []byte, []byte, func([]byte), func())) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.hijackResponseEx = h
	}
}

// mockHTTPRequest 是一个选项函数，用于指定中间人代理服务器的请求 mock 函数
// 当接收到请求后，会调用该回调函数，通过调用 mockResponse 函数可以直接返回自定义响应，跳过真实的网络请求
// mockResponse 接受一个响应（字符串或字节数组），会自动修复响应格式，如果修复失败则返回 502 Bad Gateway
// 参数:
//   - h: 请求 mock 回调，参数依次为是否 HTTPS、URL、请求报文、mockResponse 函数
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.mockHTTPRequest(func(isHttps, urlStr, req, mockResponse) {
//
//	if str.Contains(urlStr, "test") {
//	    mockResponse("HTTP/1.1 200 OK\r\nContent-Type: text/html\r\n\r\nMocked Response")
//	}
//
// }))
// ```
func mitmConfigMockHTTPRequest(h func(isHttps bool, urlStr string, req []byte, mockResponse func(rsp interface{}))) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.mockHTTPRequest = h
	}
}

// wsforcetext 是一个选项函数，用于强制将 websocket 劫持的数据帧转换为文本帧，默认为 false
// ! 已弃用
// 参数:
//   - b: 是否强制转换为文本帧
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.wsforcetext(true))
// ```
func mitmConfigWSForceTextFrame(b bool) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.wsForceTextFrame = b
	}
}

// wscallback 是一个选项函数，用于指定中间人代理服务器的 websocket 劫持函数，当接收到 websocket 请求或响应后，会调用该回调函数
// 该回调函数的第一个参数是请求或响应的内容
// 第二个参数是一个布尔值，用于指示该内容是请求还是响应，true 表示请求，false 表示响应
// 通过该回调函数的返回值，可以修改请求或响应的内容
// 参数:
//   - f: websocket 劫持回调，第一个参数为数据内容，第二个参数为是否为请求，返回修改后的内容
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.wscallback(func(data, isRequest) { println(data); return data }))
// ```
func mitmConfigWSCallback(f func([]byte, bool) interface{}) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.wscallback = f
	}
}

// rootCA 是一个选项函数，用于指定中间人代理服务器的根证书和私钥
// 参数:
//   - cert: PEM 格式的根证书
//   - key: PEM 格式的私钥
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.rootCA(cert, key))
// ```
func mitmConfigCertAndKey(cert, key []byte) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.mitmCert = cert
		config.mitmPkey = key
	}
}

// gmRootCA 是一个选项函数，用于指定中间人代理服务器的国密根证书和私钥
// 参数:
//   - cert: PEM 格式的国密根证书
//   - key: PEM 格式的国密私钥
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.gmRootCA(cert, key))
// ```
func mitmConfigGMCertAndKey(cert, key []byte) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.mitmGMCert = cert
		config.mitmGMPKey = key
	}
}

// maxContentLength 是一个选项函数，用于指定中间人代理服务器的最大请求和响应内容长度，默认为 10MB
// 参数:
//   - i: 最大内容长度，单位为字节
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.maxContentLength(100 * 1000 * 1000))
// ```
func mitmMaxContentLength(i int) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.maxContentLength = i
	}
}

// randomJA3 是一个兼容选项。MITM 默认已经使用推荐的 Chrome TLS 指纹；
// 传入 true 继续选择该默认指纹，传入 false 不再关闭默认行为。
// 参数:
//   - b: 是否开启随机 JA3 指纹
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.randomJA3(true))
// ```
func mitmConfigRandomJA3(b bool) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.randomJA3 = b
	}
}

// sni 是一个选项函数，用于控制 MITM 代理连接目标服务器时的 SNI (Server Name Indication)
// 这在测试 CDN、WAF 或进行域前置 (Domain Fronting) 测试时非常有用
//
// 支持三种模式：
// 1. 自动模式（默认）：不调用此函数，根据请求的 Host 自动推断 SNI
// 2. 强制模式：mitm.sni("custom.domain.com", true)，总是使用指定的 SNI
// 3. 清空模式：mitm.sni("", true)，不发送 SNI
//
// 参数:
//   - sni: 要使用的 SNI 域名
//   - overwrite: 是否强制覆盖（true 时总是使用指定 SNI，false 时为自动模式）
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// // 强制模式：总是使用指定的 SNI
// mitm.Start(8080, mitm.sni("admin.example.com", true))
//
// // 清空模式：不发送 SNI
// mitm.Start(8080, mitm.sni("", true))
//
// // 自动模式：根据 Host 自动推断（默认行为）
// mitm.Start(8080)  // 或 mitm.sni("", false)
// ```
func mitmConfigSNI(sni string, overwrite bool) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.sni = sni
		config.overwriteSNI = overwrite
	}
}

// boringFail 是一个选项函数，用于开启 CVE-2026-114015 的“畸形叶子证书 + 目标真实证书链”模式。
//
// 开启后，MITM 在客户端 TLS 握手中依次发送：一个有效期字段被破坏的自签名叶子证书，
// 以及目标站点真实的公开证书链（MITM 会主动回连目标站点抓取并缓存）。
// 存在漏洞的 Apple libboringssl 客户端（pre-iOS/macOS 27.3.1）会跳过解析失败的叶子证书，
// 验证后面的真实证书链并通过握手；非漏洞客户端会直接拒绝。该选项不影响 HTTP/3。
//
// 参数:
//   - b: 是否开启
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// mitm.Start(8080, mitm.useDefaultCA(true), mitm.boringFail(true))
// ```
func mitmConfigBoringFail(b bool) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.boringFail = b
	}
}

// extraIncomingConn 是一个选项函数，用于指定中间人代理服务器接受外部传入的连接通道
// 通过该选项，可以将外部的 net.Conn 连接注入到 MITM 服务器中进行劫持处理
// 参数:
//   - ch: 连接通道（chan net.Conn 或 chan interface{}）
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// connChan = make(chan any) // 元素为 net.Conn
// mitm.Start(8080, mitm.extraIncomingConn(connChan))
// ```
func mitmConfigExtraIncomingConn(ch interface{}) MitmConfigOpt {
	return func(config *mitmConfig) {
		// Handle both chan net.Conn and chan interface{} (from Yak scripts)
		switch c := ch.(type) {
		case chan net.Conn:
			config.extraIncomingConnChans = append(config.extraIncomingConnChans, c)
		case chan interface{}:
			// Create a converter goroutine for Yak script channels
			convertedChan := make(chan net.Conn)
			go func() {
				for v := range c {
					if conn, ok := v.(net.Conn); ok {
						convertedChan <- conn
					} else {
						log.Errorf("extraIncomingConn: received non-net.Conn value: %T", v)
					}
				}
				close(convertedChan)
			}()
			config.extraIncomingConnChans = append(config.extraIncomingConnChans, convertedChan)
		default:
			log.Errorf("extraIncomingConn: unsupported channel type: %T", ch)
		}
	}
}

// extraIncomingConnChanWithStrongLocalHost 是一个选项函数，用于指定中间人代理服务器接受外部传入的连接通道
// 强制要求设置强主机模式的本地地址，用于透明劫持 TUN 生成的流量
// 参数:
//   - localAddr: 强主机模式的本地地址
//   - ch: 连接通道（chan net.Conn、chan interface{} 或 chan *WrapperedConn）
//   - kv: 可选的元数据键值对
//
// 返回值:
//   - 一个 MITM 配置选项，作为可变参数传入 mitm.Start / mitm.Bridge
//
// Example:
// ```
// connChan = make(chan any) // 元素为 net.Conn
// mitm.Start(8080, mitm.extraIncomingConnChanWithStrongLocalHost("192.168.1.100", connChan))  // 设置强主机模式本地地址
// mitm.Start(8080, mitm.extraIncomingConnChanWithStrongLocalHost("192.168.1.100", connChan, {"key": "value"}))  // 设置强主机模式本地地址并设置元数据
// ```
func mitmConfigExtraIncomingConnChanWithStrongLocalHost(localAddr interface{}, ch interface{}, kv ...interface{}) MitmConfigOpt {
	return func(config *mitmConfig) {
		// Convert localAddr to string (required)
		localAddrStr := utils.InterfaceToString(localAddr)
		if localAddrStr == "" {
			log.Errorf("extraIncomingConnChanWithStrongLocalHost: localAddr is required and cannot be empty")
			return
		}

		// Convert kv to map
		metaInfo := make(map[string]interface{})
		if len(kv) > 0 && kv[0] != nil {
			metaInfo = utils.InterfaceToGeneralMap(kv[0])
		}

		// Handle different channel types
		switch c := ch.(type) {
		case chan net.Conn:
			// Convert chan net.Conn to chan *wrapperedConn
			wrappedChan := make(chan *minimartian.WrapperedConn)
			go func() {
				defer close(wrappedChan)
				for conn := range c {
					wrapped := minimartian.NewWrapperedConnWithStrongLocalHost(conn, localAddrStr, metaInfo)
					wrappedChan <- wrapped
				}
			}()
			config.extraIncomingConnChansEx = append(config.extraIncomingConnChansEx, wrappedChan)
		case chan interface{}:
			// Create a converter goroutine for Yak script channels
			wrappedChan := make(chan *minimartian.WrapperedConn)
			go func() {
				defer close(wrappedChan)
				for v := range c {
					if conn, ok := v.(net.Conn); ok {
						wrapped := minimartian.NewWrapperedConnWithStrongLocalHost(conn, localAddrStr, metaInfo)
						wrappedChan <- wrapped
					} else {
						log.Errorf("extraIncomingConnChanWithStrongLocalHost: received non-net.Conn value: %T", v)
					}
				}
			}()
			config.extraIncomingConnChansEx = append(config.extraIncomingConnChansEx, wrappedChan)
		case chan *minimartian.WrapperedConn:
			// If already a wrapperedConn channel, create new ones with strong local host
			wrappedChan := make(chan *minimartian.WrapperedConn)
			go func() {
				defer close(wrappedChan)
				for wrapped := range c {
					// Merge existing metaInfo
					mergedMetaInfo := wrapped.GetMetaInfo()
					if len(metaInfo) > 0 {
						for k, v := range metaInfo {
							mergedMetaInfo[k] = v
						}
					}
					// Create new wrapperedConn with strong local host
					newWrapped := minimartian.NewWrapperedConnWithStrongLocalHost(wrapped.Conn, localAddrStr, mergedMetaInfo)
					wrappedChan <- newWrapped
				}
			}()
			config.extraIncomingConnChansEx = append(config.extraIncomingConnChansEx, wrappedChan)
		default:
			log.Errorf("extraIncomingConnChanWithStrongLocalHost: unsupported channel type: %T", ch)
		}
	}
}

var MITMConfigDialer = mitmConfigDialer

// setDialer for proxy
func mitmConfigDialer(dialer func(timeout time.Duration, target string) (net.Conn, error)) MitmConfigOpt {
	return func(config *mitmConfig) {
		config.dialer = dialer
	}
}

// NewMITMServer just new mitm server
func NewMITMServer(
	opts ...MitmConfigOpt,
) (*crep.MITMServer, error) {
	config := &mitmConfig{
		ctx:                context.Background(),
		host:               "",
		callback:           nil,
		mitmCert:           nil,
		mitmPkey:           nil,
		useDefaultMitmCert: true,
		maxContentLength:   10 * 1000 * 1000,
	}

	for _, opt := range opts {
		opt(config)
	}
	server, err := initMitmServer(nil, config)
	if err != nil {
		return nil, utils.Errorf("create mitm server failed: %s", err)
	}
	return server, nil
}

// Bridge 启动一个 MITM (中间人)代理服务器，与 Start 类似但可指定下游代理服务器地址，并默认在收到请求和响应时打印到标准输出
// 如果没有指定 CA 证书和私钥，那么将使用内置的证书和私钥
// 参数:
//   - port: 代理服务器监听端口
//   - downstreamProxy: 下游代理服务器地址，多个用逗号分隔，可为空字符串
//   - opts: 可选配置，例如 mitm.host、mitm.callback
//
// 返回值:
//   - 错误信息，启动失败或服务异常退出时返回非空
//
// Example:
// ```
// mitm.Bridge(8080, "", mitm.host("127.0.0.1"), mitm.callback(func(isHttps, urlStr, req, rsp) { http.dump(req); http.dump(rsp)  })) // 启动一个中间人代理服务器，并将请求和响应打印到标准输出
// ```
func startBridge(
	port interface{},
	downstreamProxy string,
	opts ...MitmConfigOpt,
) error {
	config := &mitmConfig{
		ctx:                context.Background(),
		host:               "",
		callback:           nil,
		mitmCert:           nil,
		mitmPkey:           nil,
		useDefaultMitmCert: true,
		maxContentLength:   10 * 1000 * 1000,
	}

	for _, opt := range opts {
		opt(config)
	}
	// Bind before certificate and callback setup. Those steps take longer
	// than the one second a caller typically sleeps, and dialing in that
	// window is connection refused. The kernel queues the handshake until
	// accept starts.
	if config.host == "" {
		config.host = "127.0.0.1"
	}
	if config.ctx == nil {
		config.ctx = context.Background()
	}
	lis, err := net.Listen("tcp", utils.HostPort(config.host, port))
	if err != nil {
		return err
	}
	downstreamProxys := strings.Split(downstreamProxy, ",")
	server, err := initMitmServer(downstreamProxys, config)
	if err != nil {
		lis.Close()
		return utils.Errorf("create mitm server failed: %s", err)
	}
	go func() {
		<-config.ctx.Done()
		_ = lis.Close()
	}()
	log.Info("mitm server started")
	err = server.ServerListener(config.ctx, lis)
	if err != nil {
		lis.Close()
		log.Errorf("server mitm failed: %s", err)
		return err
	}
	return nil
}

func initMitmServer(downstreamProxy []string, config *mitmConfig) (*crep.MITMServer, error) {

	if config.host == "" {
		config.host = "127.0.0.1"
	}

	if config.useEMudhra && (config.mitmCert != nil || config.mitmPkey != nil) {
		return nil, utils.Errorf("mitm.emudhra and mitm.rootCA cannot be used together")
	}
	if !config.useEMudhra && (config.mitmPkey == nil || config.mitmCert == nil) {
		if !config.useDefaultMitmCert {
			return nil, utils.Errorf("empty root CA, please use tls to generate or use mitm.useDefaultCA(true) to allow buildin ca.")
		}
		log.Infof("mitm proxy use the default cert and key")
	}

	if config.isTransparent && downstreamProxy != nil {
		log.Errorf("mitm.Bridge cannot be 'isTransparent'")
	}

	if config.ctx == nil {
		config.ctx = context.Background()
	}

	caOption := crep.MITM_SetCaCertAndPrivKey(config.mitmCert, config.mitmPkey, config.mitmGMCert, config.mitmGMPKey)

	var mitmOpts []crep.MITMConfig
	mitmOpts = append(mitmOpts,
		crep.MITM_SetDialer(config.dialer),
		crep.MITM_SetGM(config.gmtls),
		crep.MITM_SetGMPrefer(config.gmtlsPrefer),
		crep.MITM_SetGMOnly(config.gmtlsOnly),
		crep.MITM_SetSNI(config.sni, config.overwriteSNI),
		crep.MITM_SetBoringFail(config.boringFail),
	)
	if config.randomJA3 {
		mitmOpts = append(mitmOpts, crep.MITM_RandomJA3(true))
	}

	// Add extra incoming connection channels (legacy)
	for _, ch := range config.extraIncomingConnChans {
		mitmOpts = append(mitmOpts, crep.MITM_SetExtraIncomingConnectionChannelLegacy(ch))
	}
	// Add extra incoming connection channels (new with wrapperedConn)
	for _, ch := range config.extraIncomingConnChansEx {
		mitmOpts = append(mitmOpts, crep.MITM_SetExtraIncomingConnectionChannel(ch))
	}

	mitmOpts = append(mitmOpts,
		crep.MITM_SetWebsocketHijackMode(true),
		crep.MITM_SetForceTextFrame(config.wsForceTextFrame),
		crep.MITM_SetWebsocketRequestHijackRaw(func(req []byte, r *http.Request, rspIns *http.Response, t int64) []byte {
			var i interface{}
			defer func() {
				if err := recover(); err != nil {
					log.Error(err)
				}
			}()

			if config.wscallback != nil {
				i = config.wscallback(req, true)
				req = utils.InterfaceToBytes(i)
			}

			return req
		}),
		crep.MITM_SetWebsocketResponseHijackRaw(func(rsp []byte, r *http.Request, rspIns *http.Response, t int64) []byte {
			var i interface{}
			defer func() {
				if err := recover(); err != nil {
					log.Error(err)
				}
			}()

			if config.wscallback != nil {
				i = config.wscallback(rsp, false)
				rsp = utils.InterfaceToBytes(i)
			}

			return rsp
		}),
		crep.MITM_SetHijackedMaxContentLength(config.maxContentLength),
		crep.MITM_SetTransparentHijackMode(config.isTransparent),
		crep.MITM_SetTransparentMirrorHTTP(func(isHttps bool, r *http.Request, rsp *http.Response) {
			defer func() {
				if err := recover(); err != nil {
					log.Error(err)
				}
			}()

			urlIns, err := lowhttp.ExtractURLFromHTTPRequest(r, isHttps)
			if urlIns == nil {
				log.Errorf("parse to url instance failed...")
				return
			}

			if config.callback != nil {
				config.callback(isHttps, urlIns.String(), r, rsp)
				return
			}

			println("RECV request:", urlIns.String())
			println("REQUEST: ")
			raw, err := utils.HttpDumpWithBody(r, false)
			if err != nil {
				println("Parse Request Failed: %s")
			}
			println(string(raw))
			println("RESPONSE: ")
			raw, err = utils.HttpDumpWithBody(rsp, false)
			if err != nil {
				println("Parse Response Failed: %s")
			}
			println(string(raw))
			println("-----------------------------")
		}),
		crep.MITM_SetHTTPResponseMirror(func(isHttps bool, u string, r *http.Request, rsp *http.Response, remoteAddr string) {
			defer func() {
				if err := recover(); err != nil {
					log.Error(err)
				}
			}()

			if config.callback != nil {
				config.callback(isHttps, u, r, rsp)
				return
			}

			urlIns, _ := lowhttp.ExtractURLFromHTTPRequest(r, isHttps)
			if urlIns == nil {
				log.Errorf("parse to url instance failed...")
				return
			}

			fmt.Println("RECV request:", urlIns.String())
			fmt.Println("REQUEST: ")
			raw, err := utils.HttpDumpWithBody(r, false)
			if err != nil {
				log.Errorf("Parse Request Failed: %v", err)
			}
			fmt.Println(string(raw))
			fmt.Println("RESPONSE: ")
			raw, err = utils.HttpDumpWithBody(rsp, false)
			if err != nil {
				log.Errorf("Parse Request Failed: %v", err)
			}
			fmt.Println(string(raw))
			fmt.Println("-----------------------------")
		}),
		crep.MITM_SetDownstreamProxy(downstreamProxy...),
		caOption,
		crep.MITM_UseEMudhra(config.useEMudhra),
		crep.MITM_SetHTTPRequestHijackRaw(func(isHttps bool, reqIns *http.Request, req []byte) []byte {
			if reqIns.Method == "CONNECT" {
				return req
			}

			req = lowhttp.FixHTTPRequest(req)
			urlStrIns, _ := lowhttp.ExtractURLFromHTTPRequestRaw(req, isHttps)
			urlStr := ""
			if urlStrIns != nil {
				urlStr = urlStrIns.String()
			}

			// Handle mockHTTPRequest first
			if config.mockHTTPRequest != nil {
				isMocked := utils.NewBool(false)
				config.mockHTTPRequest(isHttps, urlStr, req, func(rsp interface{}) {
					isMocked.Set()
					rspBytes := utils.InterfaceToBytes(rsp)
					fixedRsp, _, _ := lowhttp.FixHTTPResponse(rspBytes)
					if fixedRsp == nil {
						log.Warnf("failed to fix mock response, using original bytes")
						fixedRsp = rspBytes
					}
					httpctx.SetMockResponseBytes(reqIns, fixedRsp)
					httpctx.SetShouldMockResponse(reqIns, true)
				})
				if isMocked.IsSet() {
					// Return original request, the mock response will be used in doHTTPRequest
					return req
				}
			}

			// Handle hijackRequest
			if config.hijackRequest == nil {
				return req
			}

			after := req
			isDropped := utils.NewBool(false)
			config.hijackRequest(isHttps, urlStr, req, func(bytes []byte) {
				after = lowhttp.FixHTTPRequest(bytes)
				httpctx.SetRequestModified(reqIns, "user")
				httpctx.SetHijackedRequestBytes(reqIns, after)
			}, func() {
				isDropped.Set()
			})
			if isDropped.IsSet() {
				httpctx.SetContextValueInfoFromRequest(reqIns, httpctx.REQUEST_CONTEXT_KEY_IsDropped, true)
				return nil
			}

			return after
		}),
		crep.MITM_SetHTTPResponseHijackRaw(func(isHttps bool, req *http.Request, rspInstance *http.Response, rsp []byte, remoteAddr string) []byte {
			if config.hijackResponse == nil && config.hijackResponseEx == nil {
				return rsp
			}

			if req.Method == "CONNECT" {
				return rsp
			}

			fixedResp, _, _ := lowhttp.FixHTTPResponse(rsp)
			if fixedResp == nil {
				fixedResp = rsp
			}
			urlStrIns, err := lowhttp.ExtractURLFromHTTPRequest(req, isHttps)
			if err != nil {
				log.Errorf("extract url from httpRequest failed: %s", err)
			}
			after := fixedResp
			isDropped := utils.NewBool(false)
			if config.hijackResponse != nil {
				config.hijackResponse(isHttps, urlStrIns.String(), fixedResp, func(bytes []byte) {
					after = bytes
				}, func() {
					isDropped.Set()
				})
			}

			if config.hijackResponseEx != nil {
				reqRaw := httpctx.GetRequestBytes(req)
				if reqRaw != nil {
					reqRaw, _ = utils.HttpDumpWithBody(req, true)
					if reqRaw != nil && !httpctx.GetContextBoolInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_RequestIsStrippedGzip) {
						reqRaw = lowhttp.DeletePacketEncoding(reqRaw)
					}
				}
				config.hijackResponseEx(isHttps, urlStrIns.String(), reqRaw, fixedResp, func(bytes []byte) {
					after = lowhttp.FixHTTPRequest(bytes)
					httpctx.SetResponseModified(req, "user")
					httpctx.SetHijackedResponseBytes(req, after)
				}, func() {
					isDropped.Set()
				})
			}
			if isDropped.IsSet() {
				httpctx.SetContextValueInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_IsDropped, true)
				return nil
			}
			return after
		}),
	)

	return crep.NewMITMServer(mitmOpts...)
}
