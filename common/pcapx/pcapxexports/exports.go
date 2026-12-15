package pcapxexports

import (
	"github.com/yaklang/shark/pcaputil"
	"github.com/yaklang/yaklang/common/utils/tlsutils"
)

// Exports provides the Yak script standard library bindings for passive
// capture reading, offline replay, display filtering, and protocol decoding
// backed by github.com/yaklang/shark/pcaputil.
var Exports = map[string]any{
	"StartSniff":              pcaputil.Sniff,
	"OpenPcapFile":            pcaputil.OpenPcapFile,
	"ReplayPcapFile":          pcaputil.ReplayPcapFile,
	"ListDevices":             pcaputil.ListDevices,
	"CaptureContext":          pcaputil.CaptureContext,
	"NativeProtocolProfiles":  pcaputil.NativeProtocolProfiles,
	"pcap_protocolDecodeAs":   pcaputil.WithProtocolDecodeAs,
	"pcap_canDecodeAs":        pcaputil.WithCANDecodeAs,
	"ParseTLSKeyLog":          pcaputil.ParseTLSKeyLog,
	"pcap_tlsSecrets":         pcaputil.WithTLSSecrets,
	"CompileDisplayFilter":    pcaputil.CompileDisplayFilter,
	"RegisteredDisplayFields": pcaputil.RegisteredDisplayFields,
	"LookupDisplayField":      pcaputil.LookupDisplayField,
	"NewProtocolInspector":    pcaputil.NewProtocolInspector,
	"pcap_onProtocolMessage":  pcaputil.WithOnProtocolMessage,
	"pcap_onProtocolStats":    pcaputil.WithOnProtocolStats,
	"pcap_protocolDeferred":   pcaputil.WithProtocolDeferred,
	"pcap_protocolBudget":     pcaputil.WithProtocolBudget,
	"NewBinParserInspector":   pcaputil.NewBinParserInspector,
	"pcap_binParser":          pcaputil.WithBinParser,
	"pcap_binParserDeferred":  pcaputil.WithBinParserDeferred,
	"pcap_binParserStats":     pcaputil.WithBinParserStats,
	"pcap_captureWriter":      pcaputil.WithCaptureWriter,
	"pcap_outputFile":         pcaputil.WithOutputFile,
	"pcap_captureBufferSize":  pcaputil.WithCaptureBufferSize,
	"pcap_context":            pcaputil.WithContext,

	"pcap_bpfFilter":                    pcaputil.WithBPFFilter,
	"pcap_onFlowCreated":                pcaputil.WithOnTrafficFlowCreated,
	"pcap_onFlowClosed":                 pcaputil.WithOnTrafficFlowClosed,
	"pcap_onFlowDataFrameNoReassembled": pcaputil.WithOnTrafficFlowOnDataFrameArrived,
	"pcap_onFlowDataFrame":              pcaputil.WithOnTrafficFlowOnDataFrameReassembled,
	"pcap_onTLSClientHello":             WithTLSClientHello,
	"pcap_onHTTPRequest":                pcaputil.WithHTTPRequest,
	"pcap_onHTTPFlow":                   pcaputil.WithHTTPFlow,
	"pcap_everyPacket":                  pcaputil.WithEveryPacket,
	"pcap_debug":                        pcaputil.WithDebug,
	"pcap_disableAssembly":              pcaputil.WithDisableAssembly,
	"pcap_tcpReassemblyStream":          pcaputil.WithTCPReassemblyStream,
	"pcap_tcpReassemblyWorkers":         pcaputil.WithTCPReassemblyWorkers,
	"pcap_tcpReassemblyStats":           pcaputil.WithTCPReassemblyStats,
	"pcap_onTCPReassemblyStats":         pcaputil.WithOnTCPReassemblyStats,
}

// pcap_onTLSClientHello 注册一个回调，当从重组后的流量帧中解析出 TLS ClientHello 时触发。
// 在 yak 中通过 pcapx.pcap_onTLSClientHello 调用，配合 pcapx.StartSniff/OpenPcapFile 使用。
// 参数:
//   - h: 回调函数，参数为流量会话和解析出的 TLS ClientHello 握手信息
//
// 返回值:
//   - 一个抓包配置选项
//
// Example:
// ```
// // 该示例为示意性用法：监听 TLS ClientHello
// pcapx.StartSniff("eth0", pcapx.pcap_onTLSClientHello(func(flow, hello) { println("got tls client hello") }))~
// ```
func WithTLSClientHello(h func(flow *pcaputil.TrafficFlow, hello *tlsutils.HandshakeClientHello)) pcaputil.CaptureOption {
	return pcaputil.WithOnTrafficFlowOnDataFrameReassembled(func(flow *pcaputil.TrafficFlow, conn *pcaputil.TrafficConnection, frame *pcaputil.TrafficFrame) {
		if len(frame.Payload) <= 0 {
			return
		}
		if hello, err := tlsutils.ParseClientHello(frame.Payload); err == nil {
			h(flow, hello)
		}
	})
}
