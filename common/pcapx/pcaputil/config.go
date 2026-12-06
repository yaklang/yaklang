package pcaputil

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/davecgh/go-spew/spew"
	"github.com/google/uuid"
	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httpctx"
	"github.com/yaklang/yaklang/common/utils/tlsutils"
)

var tsconst = uuid.New().String()

type DeviceAdapter struct {
	DeviceName string
	BPF        string
	Snaplen    int32
	Promisc    bool
	Timeout    time.Duration
}

type CaptureConfig struct {
	c37118Engineering           bool
	mavlinkSigning              *mavlinkSigningOptions
	tlsSecrets                  TLSSecretProvider
	datagramDecodeAs            map[uint16]string
	rtpsShapeWriters            map[uint16]RTPSShapeWriter
	canISOTransports            map[int][]CANISOTransport
	canDecodeAs                 map[int]string
	binParserConfig             *BinParserConfig
	binParser                   *binParser
	transportNormalizer         *binParser
	extendedTunnelDecapsulation bool
	recorder                    *captureWriter
	outputFile                  string
	captureBuffer               int
	normalizePcapLength         bool
	ignoreEmbeddedSecrets       bool
	reassemblyOptions           TCPReassemblyOptions
	reassemblyIdleExplicit      bool
	offlineReplayClock          bool
	requiresFullStream          bool
	Context                     context.Context
	mock                        PcapHandleOperation // TEST MOCK
	trafficPool                 *TrafficPool
	Output                      *pcapgo.Writer // output debug info
	onNetInterfaceCreated       func(handle *PcapHandleWrapper)
	onReassemblyStats           func(TCPReassemblyStats)
	onFlowCreated               func(*TrafficFlow)
	onFlowPacket                []func(*TrafficFlow, *TrafficConnection, []PacketReference, time.Time)
	wg                          *sync.WaitGroup
	Filename                    string
	OverrideCacheId             string
	BPFFilter                   string
	onPoolCreated               []func(*TrafficPool)
	Device                      []string
	onEveryPacket               []func(packet gopacket.Packet)
	beforeTransportPacket       []func(gopacket.Packet)
	onUDPDatagram               []func(UDPDatagramObservation)
	Debug                       bool // output debug info
	EnableCache                 bool //  cache for handler cache
	EmptyDeviceStop             bool
	DisableAssembly             bool
	deviceAdapter               *DeviceAdapter
	DeviceAdapter               []*DeviceAdapter
}

type CaptureOption func(*CaptureConfig) error

// WithLegacyPcapLengthNormalization explicitly normalizes classic PCAP original
// length metadata during offline replay only. Raw bytes and protocol bounds are
// unchanged; callbacks can recover PcapOriginalLength from AncillaryData.
// PCAPNG validation is unchanged. Native/live sources reject this option.
func WithLegacyPcapLengthNormalization(enabled bool) CaptureOption {
	return func(c *CaptureConfig) error { c.normalizePcapLength = enabled; return nil }
}

// WithIgnoreEmbeddedSecrets validates and discards PCAPNG secret blocks during
// offline replay. It never enables decryption; keys must be supplied separately.
func WithIgnoreEmbeddedSecrets(enabled bool) CaptureOption {
	return func(c *CaptureConfig) error { c.ignoreEmbeddedSecrets = enabled; return nil }
}

func emptyOption(_ *CaptureConfig) error {
	return nil
}

func WithDeviceAdapter(devices ...*DeviceAdapter) CaptureOption {
	return func(c *CaptureConfig) error {
		c.DeviceAdapter = devices
		return nil
	}

}

// pcap_everyPacket 注册一个回调，对抓包过程中捕获到的每一个数据包执行处理
// 在 yak 中通过 pcapx.pcap_everyPacket 调用，配合 pcapx.StartSniff/OpenPcapFile 使用
// 参数:
//   - h: 回调函数，参数为捕获到的单个数据包
//
// 返回值:
//   - 一个抓包配置选项
//
// Example:
// ```
// // 该示例为示意性用法：处理每个捕获到的数据包
// pcapx.StartSniff("eth0", pcapx.pcap_everyPacket(func(packet) { println("got a packet") }))~
// ```
func WithEveryPacket(h func(packet gopacket.Packet)) CaptureOption {
	return func(c *CaptureConfig) error {
		if c.onEveryPacket == nil {
			c.onEveryPacket = make([]func(packet gopacket.Packet), 0)
		}
		c.onEveryPacket = append(c.onEveryPacket, h)
		return nil
	}
}

// WithBeforeTransportPacket observes the decoded network packet before TCP/UDP
// protocol delivery. When BIN Parser is enabled it follows network reassembly;
// this permits packet/session associations to exist before message callbacks.
// The packet is borrowed until this callback returns.
func WithBeforeTransportPacket(h func(gopacket.Packet)) CaptureOption {
	return func(c *CaptureConfig) error {
		if h == nil {
			return fmt.Errorf("nil transport packet callback")
		}
		c.beforeTransportPacket = append(c.beforeTransportPacket, h)
		return nil
	}
}

// UDPDatagramObservation describes the innermost observed UDP datagram without
// forcing TCP or UDP packets off the zero-copy offline decoder fast path.
// Payload is borrowed until the callback returns.
type UDPDatagramObservation struct {
	Refs            []PacketReference
	SourceIP        string
	DestinationIP   string
	SourcePort      uint16
	DestinationPort uint16
	Length          uint16
	Payload         []byte
	Truncated       bool
	Timestamp       time.Time
}

// WithOnUDPDatagram observes innermost UDP datagrams before protocol delivery
// while keeping TCP and ordinary UDP traffic on the fast offline decode path.
func WithOnUDPDatagram(h func(UDPDatagramObservation)) CaptureOption {
	return func(c *CaptureConfig) error {
		if h == nil {
			return fmt.Errorf("nil UDP datagram callback")
		}
		c.onUDPDatagram = append(c.onUDPDatagram, h)
		return nil
	}
}

// WithOnTrafficFlowPacket observes TCP packets associated with a flow before
// sequence validation and reassembly, including control packets and retransmissions.
// Association does not imply that a segment's sequence or payload is accepted.
// References own their slice. Callbacks must not retain pooled flows/connections.
func WithOnTrafficFlowPacket(h func(*TrafficFlow, *TrafficConnection, []PacketReference, time.Time)) CaptureOption {
	return func(c *CaptureConfig) error {
		if h == nil {
			return fmt.Errorf("nil TCP packet callback")
		}
		c.onFlowPacket = append(c.onFlowPacket, h)
		return nil
	}
}

func WithNetInterfaceCreated(h func(handle *PcapHandleWrapper)) CaptureOption {
	return func(c *CaptureConfig) error {
		c.onNetInterfaceCreated = h
		return nil
	}
}

func WithEmptyDeviceStop(b bool) CaptureOption {
	return func(c *CaptureConfig) error {
		c.EmptyDeviceStop = b
		return nil
	}
}

func WithEnableCache(b bool) CaptureOption {
	return func(c *CaptureConfig) error {
		c.EnableCache = b
		return nil
	}
}

// pcap_disableAssembly 设置是否禁用 TCP 流重组
// 在 yak 中通过 pcapx.pcap_disableAssembly 调用，配合 pcapx.StartSniff/OpenPcapFile 使用
// 参数:
//   - b: 为 true 时禁用流重组
//
// 返回值:
//   - 一个抓包配置选项
//
// Example:
// ```
// // 该示例为示意性用法：禁用 TCP 流重组
// pcapx.StartSniff("eth0", pcapx.pcap_disableAssembly(true))~
// ```
func WithDisableAssembly(b bool) CaptureOption {
	return func(c *CaptureConfig) error {
		c.DisableAssembly = b
		return nil
	}
}

func WithOverrideCacheId(id string) CaptureOption {
	return func(c *CaptureConfig) error {
		c.OverrideCacheId = id
		return nil
	}
}

// pcap_bpfFilter 设置 BPF 过滤表达式，仅捕获匹配的流量
// 在 yak 中通过 pcapx.pcap_bpfFilter 调用，配合 pcapx.StartSniff/OpenPcapFile 使用
// 参数:
//   - bpf: BPF 过滤表达式，如 "tcp port 80"
//
// 返回值:
//   - 一个抓包配置选项
//
// Example:
// ```
// // 该示例为示意性用法：仅抓取 80 端口的 TCP 流量
// pcapx.StartSniff("eth0", pcapx.pcap_bpfFilter("tcp port 80"))~
// ```
func WithBPFFilter(bpf string) CaptureOption {
	return func(c *CaptureConfig) error {
		c.BPFFilter = bpf
		return nil
	}
}

// pcap_onFlowCreated 注册一个回调，当有新的流量会话(Flow)创建时触发
// 在 yak 中通过 pcapx.pcap_onFlowCreated 调用，配合 pcapx.StartSniff/OpenPcapFile 使用
// 参数:
//   - h: 回调函数，参数为新创建的流量会话
//
// 返回值:
//   - 一个抓包配置选项
//
// Example:
// ```
// // 该示例为示意性用法：监听新流量会话创建
// pcapx.StartSniff("eth0", pcapx.pcap_onFlowCreated(func(flow) { println("new flow created") }))~
// ```
func WithOnTrafficFlowCreated(h func(flow *TrafficFlow)) CaptureOption {
	return func(capturer *CaptureConfig) error {
		capturer.onPoolCreated = append(capturer.onPoolCreated, func(pool *TrafficPool) {
			pool.onFlowCreated = h
		})
		return nil
	}
}

// pcap_onFlowClosed 注册一个回调，当某个流量会话(Flow)关闭时触发
// 在 yak 中通过 pcapx.pcap_onFlowClosed 调用，配合 pcapx.StartSniff/OpenPcapFile 使用
// 参数:
//   - h: 回调函数，参数为关闭原因和对应的流量会话
//
// 返回值:
//   - 一个抓包配置选项
//
// Example:
// ```
// // 该示例为示意性用法：监听流量会话关闭
// pcapx.StartSniff("eth0", pcapx.pcap_onFlowClosed(func(reason, flow) { println("flow closed") }))~
// ```
func WithOnTrafficFlowClosed(h func(reason TrafficFlowCloseReason, flow *TrafficFlow)) CaptureOption {
	return withPool(func(pool *TrafficPool) {
		pool.onFlowClosed = h
	})
}

// pcap_onFlowDataFrameNoReassembled 注册一个回调，当数据帧到达(未经流重组)时触发
// 在 yak 中通过 pcapx.pcap_onFlowDataFrameNoReassembled 调用，配合 pcapx.StartSniff/OpenPcapFile 使用
// 参数:
//   - h: 回调函数，参数为流量会话、连接和原始数据帧
//
// 返回值:
//   - 一个抓包配置选项
//
// Example:
// ```
// // 该示例为示意性用法：处理未重组的数据帧
// pcapx.StartSniff("eth0", pcapx.pcap_onFlowDataFrameNoReassembled(func(flow, conn, frame) { println("data frame arrived") }))~
// ```
func WithOnTrafficFlowOnDataFrameArrived(h func(flow *TrafficFlow, conn *TrafficConnection, frame *TrafficFrame)) CaptureOption {
	return withPool(func(pool *TrafficPool) {
		pool.onFlowFrameDataFrameArrived = append(pool.onFlowFrameDataFrameArrived, h)
	})
}

// pcap_onFlowDataFrame 注册一个回调，当数据帧经过流重组后触发
// 在 yak 中通过 pcapx.pcap_onFlowDataFrame 调用，配合 pcapx.StartSniff/OpenPcapFile 使用
// 参数:
//   - h: 回调函数，参数为流量会话、连接和重组后的数据帧
//
// 返回值:
//   - 一个抓包配置选项
//
// Example:
// ```
// // 该示例为示意性用法：处理重组后的数据帧
// pcapx.StartSniff("eth0", pcapx.pcap_onFlowDataFrame(func(flow, conn, frame) { println("reassembled data frame") }))~
// ```
func WithOnTrafficFlowOnDataFrameReassembled(h func(flow *TrafficFlow, conn *TrafficConnection, frame *TrafficFrame)) CaptureOption {
	return withPool(func(pool *TrafficPool) {
		pool.onFlowFrameDataFrameReassembled = append(pool.onFlowFrameDataFrameReassembled, h)
	})
}

func withPool(h func(pool *TrafficPool)) CaptureOption {
	return func(config *CaptureConfig) error {
		config.onPoolCreated = append(config.onPoolCreated, func(pool *TrafficPool) {
			h(pool)
		})
		return nil
	}
}

func WithFile(filename string) CaptureOption {
	return func(c *CaptureConfig) error {
		c.Filename = filename
		return nil
	}
}

func WithContext(ctx context.Context) CaptureOption {
	return func(c *CaptureConfig) error {
		c.Context = ctx
		return nil
	}
}

// pcap_debug 设置是否开启抓包调试模式(输出更详细的调试日志)
// 在 yak 中通过 pcapx.pcap_debug 调用，配合 pcapx.StartSniff/OpenPcapFile 使用
// 参数:
//   - b: 为 true 时开启调试模式
//
// 返回值:
//   - 一个抓包配置选项
//
// Example:
// ```
// // 该示例为示意性用法：开启抓包调试模式
// pcapx.StartSniff("eth0", pcapx.pcap_debug(true))~
// ```
func WithDebug(b bool) CaptureOption {
	return func(c *CaptureConfig) error {
		c.Debug = b
		return nil
	}
}

func WithMockPcapOperation(op PcapHandleOperation) CaptureOption {
	return func(config *CaptureConfig) error {
		config.mock = op
		return nil
	}
}

func WithDevice(devs ...string) CaptureOption {
	return func(c *CaptureConfig) error {
		c.Device = devs
		return nil
	}
}

func WithOutput(filename string) CaptureOption {
	return func(c *CaptureConfig) error {
		file, err := os.OpenFile(filename, os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return errors.New("open file failed")
		}
		c.Output = pcapgo.NewWriter(file)
		return c.Output.WriteFileHeader(65535, layers.LinkTypeEthernet)
	}
}

func (c *CaptureConfig) Save(pk gopacket.Packet) {
	if c.Output != nil {
		err := c.Output.WritePacket(pk.Metadata().CaptureInfo, pk.Data())
		if err != nil {
			log.Errorf("write packet data failed: %s", err)
		}
	}
}

// pcap_onTLSClientHello 注册一个回调，当捕获到 TLS ClientHello 报文时触发
// 在 yak 中通过 pcapx.pcap_onTLSClientHello 调用，配合 pcapx.StartSniff/OpenPcapFile 使用
// 参数:
//   - h: 回调函数，参数为流量会话和解析出的 ClientHello
//
// 返回值:
//   - 一个抓包配置选项
//
// Example:
// ```
// // 该示例为示意性用法：监听 TLS ClientHello
// pcapx.StartSniff("eth0", pcapx.pcap_onTLSClientHello(func(flow, hello) { println("got tls client hello") }))~
// ```
func WithTLSClientHello(h func(flow *TrafficFlow, hello *tlsutils.HandshakeClientHello)) CaptureOption {
	return withFullStreamPool(func(pool *TrafficPool) {
		pool.onFlowFrameDataFrameReassembled = append(pool.onFlowFrameDataFrameReassembled, func(flow *TrafficFlow, conn *TrafficConnection, frame *TrafficFrame) {
			if len(frame.Payload) <= 0 {
				return
			}

			if hello, err := tlsutils.ParseClientHello(frame.Payload); err == nil {
				h(flow, hello)
			}
		})
	})
}

// pcap_onHTTPRequest 注册一个回调，当从流量中解析出 HTTP 请求时触发
// 在 yak 中通过 pcapx.pcap_onHTTPRequest 调用，配合 pcapx.StartSniff/OpenPcapFile 使用
// 参数:
//   - h: 回调函数，参数为流量会话和解析出的 HTTP 请求
//
// 返回值:
//   - 一个抓包配置选项
//
// Example:
// ```
// // 该示例为示意性用法：监听 HTTP 请求
// pcapx.StartSniff("eth0", pcapx.pcap_onHTTPRequest(func(flow, req) { println("got http request") }))~
// ```
func WithHTTPRequest(h func(flow *TrafficFlow, req *http.Request)) CaptureOption {
	return withFullStreamPool(func(pool *TrafficPool) {
		pool.onFlowFrameDataFrameReassembled = append(pool.onFlowFrameDataFrameReassembled, func(flow *TrafficFlow, conn *TrafficConnection, frame *TrafficFrame) {
			if len(frame.Payload) <= 0 {
				return
			}

			if req, err := utils.ReadHTTPRequestFromBytes(frame.Payload); err == nil && utils.IsCommonHTTPRequestMethod(req) {
				h(flow, req)
			}
		})
	})
}

// pcap_onHTTPFlow 注册一个回调，当从流量中解析出完整的 HTTP 请求-响应对时触发
// 在 yak 中通过 pcapx.pcap_onHTTPFlow 调用，配合 pcapx.StartSniff/OpenPcapFile 使用
// 参数:
//   - h: 回调函数，参数为流量会话、HTTP 请求与 HTTP 响应
//
// 返回值:
//   - 一个抓包配置选项
//
// Example:
// ```
// // 该示例为示意性用法：监听完整 HTTP 流量
// pcapx.StartSniff("eth0", pcapx.pcap_onHTTPFlow(func(flow, req, rsp) { println("got http flow") }))~
// ```
func WithHTTPFlow(h func(flow *TrafficFlow, req *http.Request, rsp *http.Response)) CaptureOption {
	return withFullStreamPool(func(pool *TrafficPool) {
		pool._onHTTPFlow = h
		pool.onFlowFrameDataFrameReassembled = append(pool.onFlowFrameDataFrameReassembled, func(flow *TrafficFlow, conn *TrafficConnection, frame *TrafficFrame) {
			if len(frame.Payload) <= 0 {
				return
			}

			if !conn.IsMarkedAsHttpPacket() {
				if _, err := utils.ReadHTTPRequestFromBytes(frame.Payload); err == nil {
					flow.httpflowWg.Add(2)
					if flow.ClientConn == conn {
						flow.ClientConn.MarkAsHttpRequestConn(true)
						flow.ServerConn.MarkAsHttpRequestConn(false)
					} else {
						flow.ClientConn.MarkAsHttpRequestConn(false)
						flow.ServerConn.MarkAsHttpRequestConn(true)
					}
				} else if rsp, err := utils.ReadHTTPResponseFromBytes(frame.Payload, nil); err == nil && strings.HasPrefix(rsp.Proto, "HTTP/") {
					flow.httpflowWg.Add(2)
					if flow.ClientConn == conn {
						flow.ClientConn.MarkAsHttpRequestConn(false)
						flow.ServerConn.MarkAsHttpRequestConn(true)
					} else {
						flow.ClientConn.MarkAsHttpRequestConn(true)
						flow.ServerConn.MarkAsHttpRequestConn(false)
					}
				}
			}

			if conn.IsMarkedAsHttpPacket() {
				// recognized http packet direction
				flow.httpStarted.Do(func() {
					requestConn := flow.GetHTTPRequestConnection()
					responseConn := flow.GetHTTPResponseConnection()
					go func() {
						defer flow.httpflowWg.Done()
						defer func() {
							if flow.pool.parallel != nil {
								if err := recover(); err != nil {
									flow.pool.notePanic(err)
								}
							}
						}()
						reader := bufio.NewReader(requestConn.reader)
						for {
							req, err := utils.ReadHTTPRequestFromBufioReader(reader)
							if err != nil {
								return
							}
							offset := requestConn.reader.Count() - reader.Buffered()
							httpctx.SetRequestReaderOffset(req, offset)
							flow.StashHTTPRequest(req)
							flow.AutoTriggerHTTPFlow(h)
						}
					}()
					go func() {
						defer flow.httpflowWg.Done()
						defer func() {
							if err := recover(); err != nil {
								log.Errorf("http flow panic with: %v", err)
								flow.pool.notePanic(err)
							}
						}()
						reader := bufio.NewReader(responseConn.reader)
						for {
							rsp, err := utils.ReadHTTPResponseFromBufioReader(reader, nil)
							if err != nil {
								return
							}
							offset := responseConn.reader.Count() - reader.Buffered()
							rsp.Header.Set(tsconst, fmt.Sprint(offset))
							flow.StashHTTPResponse(rsp)
							flow.AutoTriggerHTTPFlow(h)
						}
					}()
				})
			}
		})
	})
}

func (c *CaptureConfig) assemblyWithTS(flow gopacket.Packet, networkLayer gopacket.SerializableLayer, tcp *layers.TCP, ts time.Time, supplied ...captureEvidence) {
	if c.DisableAssembly {
		return
	}

	defer func() {
		if err := recover(); err != nil {
			log.Errorf("assembly panic with: %s\n    FLOW: %v\n    TCP: \n%v\n    Payload:\n%v", err, flow.String(), spew.Sdump(tcp.LayerContents()), spew.Sdump(tcp.Payload))
			c.trafficPool.notePanic(err)
			utils.PrintCurrentGoroutineRuntimeStack()
		}
	}()
	raw, _ := flow.Layer(layers.LayerTypeEthernet).(*layers.Ethernet)
	evidence := packetEvidence(flow)
	if len(supplied) > 0 {
		evidence = supplied[0]
	}
	c.trafficPool.feedEvidence(raw, networkLayer, tcp, evidence, ts)
}

func (c *CaptureConfig) packetHandler(ctx context.Context, packet gopacket.Packet) {
	defer func() {
		if err := recover(); err != nil {
			if c.trafficPool != nil {
				c.trafficPool.notePanic(err)
			}
			spew.Dump(err)
			utils.PrintCurrentGoroutineRuntimeStack()
		}
	}()

	save := true
	var ts time.Time
	if packet != nil && packet.Metadata() != nil {
		ts = packet.Metadata().Timestamp
	} else {
		ts = time.Now()
	}

	originalPacket := packet
	defer func() {
		if c.onEveryPacket != nil {
			for _, f := range c.onEveryPacket {
				f(originalPacket)
			}
		}
	}()

	if packet == nil {
		return
	}
	normalizer := c.binParser
	if normalizer == nil {
		normalizer = c.transportNormalizer
	}
	if normalizer != nil {
		packet = protocolAnalysisPacket(packet, normalizer.datagramDecodeAs)
		var rejectedVersion *ipVersionError
		if failure := packet.ErrorLayer(); failure != nil {
			errors.As(failure.Error(), &rejectedVersion)
		}
		var consumed bool
		packet, consumed = normalizer.networkPacket(packet)
		if consumed {
			if rejectedVersion != nil {
				// Publish the precise diagnostic while preserving the capture API's
				// existing decoder-error accounting and final error result. Later
				// valid packets still drain normally; invalid bytes enter no state.
				c.trafficPool.malformedPacket(rejectedVersion.Error())
			}
			return
		}
	}
	for _, h := range c.beforeTransportPacket {
		h(packet)
	}
	if len(c.onUDPDatagram) > 0 {
		c.emitUDPDatagramFromPacket(packet)
	}
	if failure := packet.ErrorLayer(); failure != nil {
		if _, refused := packet.(*ipv4IPIPExtentRefusedPacket); refused {
			c.trafficPool.malformedPacket(failure.Error().Error())
			return
		}
		if hasUnselectedEtherIP(packet) {
			// networkPacket already published the parent refusal. Keep the
			// original decoder failure for strict capture/error accounting, but
			// do not publish a second generic diagnostic or admit a child.
			c.trafficPool.malformedPacket(failure.Error().Error())
			return
		}
		if _, observedIGMP := packet.(*igmpObservedErrorPacket); observedIGMP {
			c.trafficPool.malformedPacket(failure.Error().Error())
			return
		}
		var pptp *pptpHeaderError
		var truncatedIP *ipHeaderTruncatedError
		var vxlan *vxlanHeaderError
		var esp *espHeaderTruncatedError
		var ah *ahHeaderError
		var options *ipv6OptionsHeaderError
		if errors.As(failure.Error(), &pptp) || errors.As(failure.Error(), &truncatedIP) || errors.As(failure.Error(), &vxlan) || errors.As(failure.Error(), &esp) || errors.As(failure.Error(), &ah) || errors.As(failure.Error(), &options) {
			// A selected UDP tunnel can retain its outer TransportLayer when an
			// inner header fails. The precise native refusal already owns this
			// packet; do not redispatch those bytes as an outer UDP application.
			// Other unselected parents returned above; an EtherIP failure has
			// already retained its original accounting without redispatch.
			c.trafficPool.malformedPacket(failure.Error().Error())
			return
		}
	}
	var matched bool
	ret, isOk := packet.TransportLayer().(*layers.TCP)
	if !isOk && packet.TransportLayer() != nil {
		if c.binParser != nil {
			if udp, ok := packet.TransportLayer().(*layers.UDP); ok {
				if !c.binParser.config.DisableCrossTransportSync {
					c.trafficPool.synchronizeProtocolContext()
				}
				c.binParser.datagram(packet, udp)
			}
		}
		return // Do not decode unrelated UDP applications just to inspect errors.
	}
	// A decoder can expose a partially populated TCP layer before returning
	// an option/header error. Never feed such a layer into stream state.
	if failure := packet.ErrorLayer(); failure != nil {
		if !isOk && c.binParser != nil && unsupportedNetworkDecode(packet) {
			c.binParser.networkDiagnostic(packetEvidence(packet), packet.Metadata().CaptureInfo, "unrecognized", "UnsupportedOrMalformedNetworkLayer")
			return
		}
		c.trafficPool.malformedPacket(failure.Error().Error())
		return
	}
	if !isOk || ret == nil {
		return
	}
	evidence := packetEvidence(packet)
	if packet.Metadata().Truncated {
		missing, ok := capturedTCPPayloadMissing(packet, ret)
		if !ok {
			c.trafficPool.malformedPacket("truncated or wire-invalid TCP headers")
			return
		}
		evidence.tcpMissingTail = missing
	}

	if netIPv4Layer, ipv4ok := packet.NetworkLayer().(*layers.IPv4); ipv4ok {
		if netIPv4Layer.Version != 4 || netIPv4Layer.FragOffset != 0 || netIPv4Layer.Flags&layers.IPv4MoreFragments != 0 {
			c.trafficPool.malformedPacket("invalid IPv4 version or fragmented TCP packet")
			return
		}
		c.assemblyWithTS(packet, netIPv4Layer, ret, ts, evidence)
	} else if netIPv6Layer, ipv6ok := packet.NetworkLayer().(*layers.IPv6); ipv6ok {
		if netIPv6Layer.Version != 6 || packet.Layer(layers.LayerTypeIPv6Fragment) != nil {
			c.trafficPool.malformedPacket("invalid IPv6 version or fragmented TCP packet")
			return
		}
		c.assemblyWithTS(packet, netIPv6Layer, ret, ts, evidence)
	} else {
		log.Warnf("unknown network layer: %v", packet.NetworkLayer())
	}

	if c.Debug && !matched {
		fmt.Println(packet.String())
	}

	if save {
		c.Save(originalPacket)
	}
}

func NewDefaultConfig() *CaptureConfig {
	// Protocol analysis is built in. Preparing plans is deferred until a
	// message or statistics consumer is attached, so raw capture stays cheap.
	return &CaptureConfig{wg: new(sync.WaitGroup), binParserConfig: &BinParserConfig{}}
}

// WithProtocolCrossTransportSync controls whether UDP datagrams synchronize
// TCP reassembly worker batches before protocol dissection (required only when
// cross-transport control->media protocols such as RTSP/SIP->RTP are active).
func WithProtocolCrossTransportSync(enabled bool) CaptureOption {
	return func(c *CaptureConfig) error {
		if c.binParserConfig == nil {
			c.binParserConfig = &BinParserConfig{}
		}
		c.binParserConfig.DisableCrossTransportSync = !enabled
		return nil
	}
}

// WithExtendedTunnelDecapsulation opts into decapsulating option-bearing
// version-0 Ethernet Geneve tunnels alongside VXLAN, GRE/ERSPAN, VLAN/QinQ,
// IP-in-IP, and Cisco HDLC. Default pcaputil strict admission is preserved
// when false.
func WithExtendedTunnelDecapsulation(enabled bool) CaptureOption {
	return func(c *CaptureConfig) error {
		c.extendedTunnelDecapsulation = enabled
		return nil
	}
}

func WithCaptureStartedCallback(callback func()) CaptureOption {
	return func(c *CaptureConfig) error {
		// 保存原始的onPoolCreated回调
		c.onPoolCreated = append(c.onPoolCreated, func(pool *TrafficPool) {
			// 在流量池创建后立即调用回调
			if callback != nil {
				callback()
			}
		})
		return nil
	}
}

func withFullStreamPool(h func(*TrafficPool)) CaptureOption {
	return func(c *CaptureConfig) error {
		c.requiresFullStream = true
		return withPool(h)(c)
	}
}
