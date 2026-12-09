package crep

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pkg/errors"
	"github.com/yaklang/yaklang/common/log"
	logger "github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/minimartian"
	"github.com/yaklang/yaklang/common/minimartian/proxyutil"
	"github.com/yaklang/yaklang/common/netx"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httpctx"
)

type (
	websocketHijackHandler = func(req []byte, r *http.Request, rspIns *http.Response, startTs int64) []byte
	websocketMirrorHandler = func(rsp []byte)
	websocketUpgradeMirror = func(isHttps bool, req *http.Request, rsp *http.Response, startTs int64)
)

type WebSocketModifier struct {
	ProxyStr                       []string
	websocketHijackMode            *utils.AtomicBool
	forceTextFrame                 *utils.AtomicBool
	enableCompression              *utils.AtomicBool
	websocketRequestHijackHandler  websocketHijackHandler
	websocketResponseHijackHandler websocketHijackHandler
	websocketRequestMirror         websocketMirrorHandler
	websocketResponseMirror        websocketMirrorHandler
	websocketUpgradeRequestMirror  websocketUpgradeMirror
	writeExcludeHeader             map[string]bool
	wsCanonicalHeader              []string
	ProxyGetter                    func() *minimartian.Proxy
	RequestHijackCallback          func(req *http.Request) error
	ResponseHijackCallback         func(req *http.Request, rsp *http.Response, rspRaw []byte) []byte
}

var websocketTunnelSequence atomic.Uint64

func websocketLogTarget(req *http.Request) string {
	if req == nil || req.URL == nil {
		return "unknown"
	}
	host := req.URL.Host
	if host == "" {
		host = req.Host
	}
	path := req.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	return host + path
}

func websocketFrameTypeName(opcode int) string {
	switch opcode {
	case lowhttp.ContinueMessage:
		return "continuation"
	case lowhttp.TextMessage:
		return "text"
	case lowhttp.BinaryMessage:
		return "binary"
	case lowhttp.CloseMessage:
		return "close"
	case lowhttp.PingMessage:
		return "ping"
	case lowhttp.PongMessage:
		return "pong"
	default:
		return fmt.Sprintf("opcode-%d", opcode)
	}
}

func validateWebsocketUpgradeBytes(req *http.Request, raw []byte) (*http.Response, error) {
	rsp, err := lowhttp.ParseBytesToHTTPResponse(raw)
	if err != nil {
		return nil, utils.Wrap(err, "parse websocket upgrade response")
	}
	requestRaw, err := utils.DumpHTTPRequest(req, true)
	if err != nil {
		return nil, utils.Wrap(err, "dump websocket upgrade request")
	}
	if err := lowhttp.ValidateWebsocketUpgradeResponse(requestRaw, rsp); err != nil {
		return nil, err
	}
	if _, err := lowhttp.ValidateWebsocketExtensions(req.Header, rsp.Header); err != nil {
		return nil, err
	}
	rsp.Request = req
	return rsp, nil
}

// selectWebsocketUpgradeResponse prevents response replacers and hooks from
// accidentally emitting an invalid opening handshake. A malformed modified
// response falls back to the valid upstream response.
func selectWebsocketUpgradeResponse(req *http.Request, originalRaw, candidateRaw []byte) ([]byte, *http.Response, error) {
	candidateRsp, candidateErr := validateWebsocketUpgradeBytes(req, candidateRaw)
	if candidateErr == nil {
		return candidateRaw, candidateRsp, nil
	}
	originalRsp, originalErr := validateWebsocketUpgradeBytes(req, originalRaw)
	if originalErr != nil {
		return nil, nil, utils.Errorf("modified websocket handshake is invalid (%v) and upstream handshake is invalid (%v)", candidateErr, originalErr)
	}
	return originalRaw, originalRsp, utils.Errorf("modified websocket handshake is invalid, using upstream response: %v", candidateErr)
}

func (w *WebSocketModifier) modifyWebsocketOpeningHandshake(req *http.Request, rsp *http.Response, rspRaw []byte) []byte {
	httpctx.SetWebsocketOpeningHandshake(req, true)
	defer httpctx.SetWebsocketOpeningHandshake(req, false)
	if w.ResponseHijackCallback == nil {
		return rspRaw
	}
	return w.ResponseHijackCallback(req, rsp, rspRaw)
}

func droppedWebsocketUpgradeResponseBytes(req *http.Request) []byte {
	rsp := proxyutil.NewResponse(200, strings.NewReader(proxyutil.GetPrettyErrorRsp("响应被用户丢弃")), req)
	raw, err := utils.DumpHTTPResponse(rsp, true)
	if err != nil || len(raw) == 0 {
		return []byte("HTTP/1.1 200 OK\r\nContent-Type: text/html;charset=utf-8\r\nConnection: close\r\n\r\n")
	}
	return raw
}

func websocketUpgradeRequestDropped(req *http.Request) bool {
	return httpctx.GetContextBoolInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_IsDropped)
}

func websocketUpgradeResponseDropped(candidate []byte) bool {
	return candidate == nil
}

func websocketTerminalError(err error) string {
	if err == nil {
		return "none"
	}
	return err.Error()
}

func websocketPacketFingerprint(raw []byte) string {
	if len(raw) == 0 {
		return "none"
	}
	hash := utils.CalcSha1(raw)
	if len(hash) > 12 {
		return hash[:12]
	}
	return hash
}

func (w *WebSocketModifier) ModifyRequest(req *http.Request) (retErr error) {
	var err error
	tunnelID := websocketTunnelSequence.Add(1)
	target := websocketLogTarget(req)
	startedAt := time.Now()

	isHijack := w.websocketHijackMode != nil && w.websocketHijackMode.IsSet()

	// hijack request
	if w.RequestHijackCallback != nil {
		if err := w.RequestHijackCallback(req); err != nil {
			return err
		}
	}
	if websocketUpgradeRequestDropped(req) {
		log.Infof("websocket tunnel id=%d target=%s dropped by request hijack before upgrade", tunnelID, target)
		return nil
	}

	observer := httpctx.GetUpstreamObserver(req)
	defer func() {
		if retErr != nil {
			observer.Notify(httpctx.UpstreamEvent{Phase: httpctx.UpstreamFailed, Err: retErr})
		}
	}()

	proxy := w.ProxyGetter()
	ctx := minimartian.NewContext(req, proxy)
	if ctx == nil {
		return nil
	}
	ctx.SkipRoundTrip()

	localConn, brw, err := ctx.Session().Hijack()
	if err != nil {
		logger.Error(err)
		return err
	}
	if err = brw.Flush(); err != nil {
		logger.Error(err)
		return err
	}
	defer localConn.Close()
	tunnelCtx, cancelTunnel := context.WithCancel(req.Context())
	defer cancelTunnel()
	*req = *req.WithContext(tunnelCtx)
	stopWatchingDownstream := ctx.Session().WatchDownstreamDisconnect(cancelTunnel)
	defer stopWatchingDownstream()

	log.Infof("websocket tunnel id=%d starting target=%s downstream=%v", tunnelID, target, localConn.RemoteAddr())

	addr := ""
	isTLS := httpctx.GetRequestHTTPS(req)
	hostname := req.URL.Hostname()
	portStr := req.URL.Port()
	scheme := req.URL.Scheme
	if portStr == "" {
		switch scheme {
		case "http", "HTTP":
			portStr = "80"
			break
		case "https", "HTTPS":
			portStr = "443"
			break
		default:
			return utils.Errorf("unknown schema: %v", scheme)
		}
	}

	if strings.Contains(hostname, ":") {
		addr = fmt.Sprintf("[%s]:%s", hostname, portStr)
	} else {
		addr = fmt.Sprintf("%s:%s", hostname, portStr)
	}
	logger.Debugf("websocket tunnel id=%d dialing upstream=%s", tunnelID, addr)

	// parse port to int
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return utils.Wrap(err, "parse port to int error")
	}

	var (
		toClient, toServer        *lowhttp.WebsocketClient
		isClientClosed            atomic.Bool
		isServerClosed            atomic.Bool
		upgradeRspIns             *http.Response
		downstreamUpgradeWriteErr error
		upstreamFrames            atomic.Uint64
		upstreamBytes             atomic.Uint64
		downstreamFrames          atomic.Uint64
		downstreamBytes           atomic.Uint64
		firstUpstreamFrame        sync.Once
		firstDownstreamFrame      sync.Once
		handshakeTimings          lowhttp.WebsocketHandshakeTimings
		responseHookDuration      time.Duration
		downstreamWriteDuration   time.Duration
		manualResponseBypassed    bool
		upgradeResponseDropped    bool
		upstreamResponseRaw       []byte
		downstreamResponseRaw     []byte
		downstreamWriteBytes      int
	)

	forwardError := func(direction, frameType string, err error, shutdown func()) bool {
		if err == nil {
			return false
		}
		log.Errorf("websocket tunnel id=%d target=%s %s %s forwarding failed: %v", tunnelID, target, direction, frameType, err)
		shutdown()
		return true
	}

	serverAllFrameCallback := func(c *lowhttp.WebsocketClient, f *lowhttp.Frame, data []byte, shutdown func()) {
		opcode := f.Type()
		upstreamFrames.Add(1)
		upstreamBytes.Add(uint64(len(data)))
		firstUpstreamFrame.Do(func() {
			log.Infof("websocket tunnel id=%d target=%s first-frame direction=upstream-to-downstream type=%s fin=%t rsv1=%t bytes=%d", tunnelID, target, websocketFrameTypeName(opcode), f.FIN(), f.RSV1(), len(data))
		})
		if isServerClosed.Load() && opcode != lowhttp.CloseMessage {
			return
		}
		switch opcode {
		case lowhttp.PingMessage:
			if forwardError("upstream", "ping", c.WritePong(data, true), shutdown) {
				return
			}
		case lowhttp.TextMessage, lowhttp.BinaryMessage:
			var err error
			if isHijack {
				b := w.websocketResponseHijackHandler(data, upgradeRspIns.Request, upgradeRspIns, time.Now().UnixNano())
				err = toClient.WriteDirect(f.FIN(), f.RSV1(), opcode, f.GetMask(), b)
			} else {
				if w.websocketResponseMirror != nil {
					go w.websocketResponseMirror(data)
				}
				err = toClient.WriteDirect(f.FIN(), f.RSV1(), opcode, f.GetMask(), data)
			}
			if forwardError("upstream to downstream", "data", err, shutdown) {
				return
			}
		case lowhttp.CloseMessage:
			if forwardError("upstream to downstream", "close", toClient.WriteCloseEx(f.GetCloseCode(), string(f.GetData())), shutdown) {
				return
			}
			isServerClosed.Store(true)
			log.Debugf("[grpc-ws] [>server] write close message: %d %s", f.GetCloseCode(), f.GetData())
		default:
			if forwardError("upstream to downstream", "control", toClient.WriteDirect(f.FIN(), f.RSV1(), opcode, f.GetMask(), data), shutdown) {
				return
			}
			log.Debugf("[grpc-ws] [>server] write unknown message: %d", f.GetData())
		}
		if isClientClosed.Load() && isServerClosed.Load() {
			c.Close()
			toClient.Close()
			log.Debugf("[grpc-ws] [>server] close client and server")
		}
	}

	clientAllFrameCallback := func(c *lowhttp.WebsocketClient, f *lowhttp.Frame, data []byte, shutdown func()) {
		opcode := f.Type()
		downstreamFrames.Add(1)
		downstreamBytes.Add(uint64(len(data)))
		firstDownstreamFrame.Do(func() {
			log.Infof("websocket tunnel id=%d target=%s first-frame direction=downstream-to-upstream type=%s fin=%t rsv1=%t bytes=%d", tunnelID, target, websocketFrameTypeName(opcode), f.FIN(), f.RSV1(), len(data))
		})
		if isClientClosed.Load() && opcode != lowhttp.CloseMessage {
			return
		}
		switch opcode {
		case lowhttp.PingMessage:
			if forwardError("downstream", "ping", c.WritePong(data, false), shutdown) {
				return
			}
		case lowhttp.TextMessage, lowhttp.BinaryMessage:
			var err error
			if isHijack {
				b := w.websocketRequestHijackHandler(data, upgradeRspIns.Request, upgradeRspIns, time.Now().UnixNano())
				err = toServer.WriteDirect(f.FIN(), f.RSV1(), opcode, f.GetMask(), b)
			} else {
				if w.websocketRequestMirror != nil {
					go w.websocketRequestMirror(data)
				}
				err = toServer.WriteDirect(f.FIN(), f.RSV1(), opcode, f.GetMask(), data)
			}
			if forwardError("downstream to upstream", "data", err, shutdown) {
				return
			}
		case lowhttp.CloseMessage:
			if forwardError("downstream to upstream", "close", toServer.WriteCloseEx(f.GetCloseCode(), string(f.GetData())), shutdown) {
				return
			}
			isClientClosed.Store(true)
			log.Debugf("[grpc-ws] [>client] write close message: %d %s", f.GetCloseCode(), f.GetData())
		default:
			if forwardError("downstream to upstream", "control", toServer.WriteDirect(f.FIN(), f.RSV1(), opcode, f.GetMask(), data), shutdown) {
				return
			}
			log.Debugf("[grpc-ws] [>client] write unknown message: %d", f.GetData())
		}
		if isClientClosed.Load() && isServerClosed.Load() {
			c.Close()
			toServer.Close()
			log.Debugf("[grpc-ws] [>client] close client and server")
		}
	}

	toServerOptions := []lowhttp.WebsocketClientOpt{
		lowhttp.WithWebsocketHost(hostname),
		lowhttp.WithWebsocketPort(port),
		lowhttp.WithWebsocketProxy(w.ProxyStr...),
		lowhttp.WithWebsocketTLS(isTLS),
		lowhttp.WithWebsocketWithContext(tunnelCtx),
		lowhttp.WithWebsocketDialer(proxy.DialWebSocket),
		lowhttp.WithWebsocketStrictMode(true),
		lowhttp.WithWebsocketDisableReassembly(!isHijack), // if transparent mode, disable reassembly
		lowhttp.WithWebsocketHandshakeTimingsHandler(func(timings lowhttp.WebsocketHandshakeTimings) {
			handshakeTimings = timings
		}),
		lowhttp.WithWebsocketUpgradeResponseHandler(func(rsp *http.Response, rspRaw []byte, ext *lowhttp.WebsocketExtensions, err error) []byte {
			if err != nil {
				rsp = proxyutil.NewResponse(502, nil, req)
				rspRaw, _ = utils.DumpHTTPResponse(rsp, true)
				downstreamUpgradeWriteErr = utils.Wrap(err, "read upstream websocket upgrade response")
			} else {
				// The origin returned an HTTP response even if the upgrade
				// is subsequently rejected or dropped.
				httpctx.SetUpstreamRoundTripSucceeded(req, true)
				upstreamResponseRaw = bytes.Clone(rspRaw)
				httpctx.SetBareResponseBytes(req, rspRaw)
				manualResponseBypassed = httpctx.GetContextBoolInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_ShouldBeHijackedFromRequest)
				responseHookStartedAt := time.Now()
				fixRspRaw := w.modifyWebsocketOpeningHandshake(req, rsp, rspRaw)
				responseHookDuration = time.Since(responseHookStartedAt)
				if websocketUpgradeResponseDropped(fixRspRaw) {
					httpctx.SetContextValueInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_KEY_IsDropped, true)
					upgradeResponseDropped = true
					rspRaw = droppedWebsocketUpgradeResponseBytes(req)
					if parsed, parseErr := lowhttp.ParseBytesToHTTPResponse(rspRaw); parseErr == nil {
						parsed.Request = req
						rsp = parsed
					}
					downstreamUpgradeWriteErr = minimartian.IsDroppedError
				} else {
					selectedRaw, selectedRsp, selectionErr := selectWebsocketUpgradeResponse(req, rspRaw, fixRspRaw)
					if selectionErr != nil {
						if selectedRaw == nil {
							downstreamUpgradeWriteErr = selectionErr
							rsp = proxyutil.NewResponse(502, nil, req)
							rspRaw, _ = utils.DumpHTTPResponse(rsp, true)
						} else {
							log.Warnf("websocket tunnel id=%d target=%s %v", tunnelID, target, selectionErr)
							rspRaw = selectedRaw
							rsp = selectedRsp
						}
					} else {
						rspRaw = selectedRaw
						rsp = selectedRsp
					}
				}
			}

			// write back to client
			downstreamResponseRaw = bytes.Clone(rspRaw)
			downstreamWriteStartedAt := time.Now()
			written, writeErr := brw.Write(rspRaw)
			downstreamWriteBytes = written
			if writeErr != nil {
				downstreamUpgradeWriteErr = errors.Wrap(writeErr, "write websocket upgrade response to downstream failed")
			} else {
				if flushErr := brw.Flush(); flushErr != nil {
					downstreamUpgradeWriteErr = errors.Wrap(flushErr, "flush websocket upgrade response to downstream failed")
				}
			}
			downstreamWriteDuration = time.Since(downstreamWriteStartedAt)
			upgradeRspIns = rsp
			if rsp != nil {
				log.Infof("websocket tunnel id=%d target=%s handshake status=%d proto=%s connection=%q upgrade=%q subprotocol=%q extensions=%q content-length=%d transfer-encoding=%q headers=%d manual-response-bypassed=%t response-modified=%t upstream-response-bytes=%d upstream-response-fingerprint=%s downstream-response-bytes=%d downstream-response-fingerprint=%s downstream-written=%d dial=%s request-write=%s response-read=%s response-hook=%s downstream-write=%s", tunnelID, target, rsp.StatusCode, rsp.Proto, utils.GetHTTPHeader(rsp.Header, "Connection"), utils.GetHTTPHeader(rsp.Header, "Upgrade"), utils.GetHTTPHeader(rsp.Header, "Sec-WebSocket-Protocol"), utils.GetHTTPHeader(rsp.Header, "Sec-WebSocket-Extensions"), rsp.ContentLength, strings.Join(rsp.TransferEncoding, ","), len(rsp.Header), manualResponseBypassed, !bytes.Equal(upstreamResponseRaw, downstreamResponseRaw), len(upstreamResponseRaw), websocketPacketFingerprint(upstreamResponseRaw), len(downstreamResponseRaw), websocketPacketFingerprint(downstreamResponseRaw), downstreamWriteBytes, handshakeTimings.DialDuration.Round(time.Millisecond), handshakeTimings.RequestWriteDuration.Round(time.Millisecond), handshakeTimings.ResponseReadDuration.Round(time.Millisecond), responseHookDuration.Round(time.Millisecond), downstreamWriteDuration.Round(time.Millisecond))
			}

			// Save HTTPFlow
			if w.websocketUpgradeRequestMirror != nil {
				w.websocketUpgradeRequestMirror(isTLS, req, rsp, time.Now().Unix())
			}
			return rspRaw
		}),
		lowhttp.WithWebsocketAllFrameHandler(serverAllFrameCallback),
	}
	if !w.enableCompression.IsSet() {
		toServerOptions = append(toServerOptions, lowhttp.WithWebsocketCompress(false))
	}
	toServer, err = lowhttp.NewWebsocketClientByUpgradeRequest(req, toServerOptions...)
	if upgradeResponseDropped {
		if toServer != nil {
			_ = toServer.Close()
		}
		observer.Phase(httpctx.WebsocketClosed)
		log.Infof("websocket tunnel id=%d target=%s dropped by response hijack during upgrade", tunnelID, target)
		return nil
	}
	if err != nil {
		if netx.IsTCPConnectionLimit(err) {
			_, _ = brw.WriteString("HTTP/1.1 503 Service Unavailable\r\nConnection: close\r\nContent-Length: 0\r\n\r\n")
			_ = brw.Flush()
		}
		return err
	}
	if downstreamUpgradeWriteErr != nil {
		_ = toServer.Close()
		return downstreamUpgradeWriteErr
	}
	outgoingReq, parseOutgoingErr := lowhttp.ParseBytesToHttpRequest(toServer.Request)
	if parseOutgoingErr != nil {
		log.Warnf("websocket tunnel id=%d target=%s parse outbound request for diagnostics failed: %v", tunnelID, target, parseOutgoingErr)
	} else {
		bareRequest := httpctx.GetBareRequestBytes(req)
		log.Infof("websocket tunnel id=%d target=%s outbound-request proto=%s host=%q origin=%q connection=%q upgrade=%q version=%q subprotocol=%q extensions=%q headers=%d bytes=%d fingerprint=%s browser-request-bytes=%d browser-request-fingerprint=%s same-as-browser=%t upstream-local=%q upstream-remote=%q buffered-after-handshake=%d", tunnelID, target, outgoingReq.Proto, outgoingReq.Host, utils.GetHTTPHeader(outgoingReq.Header, "Origin"), utils.GetHTTPHeader(outgoingReq.Header, "Connection"), utils.GetHTTPHeader(outgoingReq.Header, "Upgrade"), utils.GetHTTPHeader(outgoingReq.Header, "Sec-WebSocket-Version"), utils.GetHTTPHeader(outgoingReq.Header, "Sec-WebSocket-Protocol"), utils.GetHTTPHeader(outgoingReq.Header, "Sec-WebSocket-Extensions"), len(outgoingReq.Header), len(toServer.Request), websocketPacketFingerprint(toServer.Request), len(bareRequest), websocketPacketFingerprint(bareRequest), bytes.Equal(lowhttp.FixHTTPRequest(bareRequest), toServer.Request), toServer.HandshakeTimings.LocalAddr, toServer.HandshakeTimings.RemoteAddr, toServer.BufferedAfterHandshake)
	}

	// init toClient
	isDeflate := toServer.Extensions.IsDeflate
	clientFrameReader := lowhttp.NewFrameReaderFromBufio(brw.Reader, isDeflate)
	clientFrameWriter := lowhttp.NewFrameWriterFromBufio(brw.Writer, isDeflate)
	toClient = lowhttp.NewWebsocketClientIns(
		localConn,
		clientFrameReader,
		clientFrameWriter,
		toServer.Extensions,
		lowhttp.WithWebsocketWithContext(tunnelCtx),
		lowhttp.WithWebsocketServerMode(true),
		lowhttp.WithWebsocketStrictMode(true),
		lowhttp.WithWebsocketDisableReassembly(!isHijack),
		lowhttp.WithWebsocketAllFrameHandler(clientAllFrameCallback),
	)

	observer.Phase(httpctx.WebsocketOnline)
	stopWatchingDownstream()
	toServer.Start()
	toClient.Start()

	closedBy := "upstream"
	var upstreamTerminalErr, downstreamTerminalErr error
	select { // server or client closed, another side should be closed too
	case <-toServer.WaitChannel():
		upstreamTerminalErr = toServer.TerminalError()
	case <-toClient.WaitChannel():
		closedBy = "downstream"
		downstreamTerminalErr = toClient.TerminalError()
	}
	terminalErr := upstreamTerminalErr
	if closedBy == "downstream" {
		terminalErr = downstreamTerminalErr
	}
	observer.Notify(httpctx.UpstreamEvent{Phase: httpctx.WebsocketClosed, Err: terminalErr})
	cancelTunnel()
	toServer.Close()
	toClient.Close()
	toServer.WaitForReader()
	toClient.WaitForReader()

	logger.Infof("websocket tunnel id=%d target=%s closed-by=%s duration=%s upstream-error=%q downstream-error=%q upstream-frames=%d upstream-bytes=%d downstream-frames=%d downstream-bytes=%d", tunnelID, target, closedBy, time.Since(startedAt).Round(time.Millisecond), websocketTerminalError(upstreamTerminalErr), websocketTerminalError(downstreamTerminalErr), upstreamFrames.Load(), upstreamBytes.Load(), downstreamFrames.Load(), downstreamBytes.Load())
	return nil
}

// deprecated
func (w *WebSocketModifier) legacyModifyRequest(req *http.Request) error {
	var (
		err error
		got bool
		// webSocketKey string
	)

	// check if it is a websocket upgrade request
	if req.Method != http.MethodGet {
		return nil
	}
	for _, vs := range req.Header["Connection"] {
		for _, v := range strings.Split(vs, ",") {
			if strings.TrimSpace(strings.ToLower(v)) == "upgrade" {
				got = true
			}
		}
	}
	if !got {
		return nil
	}
	if req.Header.Get("Upgrade") != "websocket" {
		return nil
	}

	isDeflate := false

	// hijack request
	if w.RequestHijackCallback != nil {
		if err := w.RequestHijackCallback(req); err != nil {
			return err
		}
	}
	if websocketUpgradeRequestDropped(req) {
		return nil
	}

	ctx := minimartian.NewContext(req, w.ProxyGetter())
	if ctx == nil {
		return nil
	}
	ctx.SkipRoundTrip()

	conn, brw, err := ctx.Session().Hijack()
	if err != nil {
		logger.Error(err)
		return err
	}
	if err = brw.Flush(); err != nil {
		logger.Error(err)
		return err
	}
	defer conn.Close()

	log.Infof("start to exec websocket hijack %v", conn.RemoteAddr())
	var addr string
	hostname := req.URL.Hostname()
	port := req.URL.Port()
	scheme := req.URL.Scheme
	if port == "" {
		switch scheme {
		case "http", "HTTP":
			port = "80"
			break
		case "https", "HTTPS":
			port = "443"
			break
		default:
			return utils.Errorf("unknown schema: %v", scheme)
		}
	}
	if strings.Contains(hostname, ":") {
		addr = fmt.Sprintf("[%s]:%s", hostname, port)
	} else {
		addr = fmt.Sprintf("%s:%s", hostname, port)
	}

	// dial remote
	var remoteConn net.Conn
	switch strings.ToLower(scheme) {
	case "https", "wss":
		logger.Infof("building websocket tls tunnel to %s", addr)
		remoteConn, err = netx.DialX(
			addr,
			netx.DialX_WithProxy(w.ProxyStr...),
			netx.DialX_WithTimeout(30*time.Second),
			netx.DialX_WithTLS(true),
		)
		break
	default:
		logger.Infof("building websocket tunnel to %s", addr)
		remoteConn, err = netx.DialX(
			addr,
			netx.DialX_WithProxy(w.ProxyStr...),
			netx.DialX_WithTimeout(30*time.Second),
			netx.DialX_WithTLS(false),
		)
	}
	if err != nil {
		logger.Error(err)
		return err
	}
	defer remoteConn.Close()
	req.RemoteAddr = remoteConn.RemoteAddr().String()
	httpctx.SetRemoteAddr(req, remoteConn.RemoteAddr().String())

	// client upgrade request to remote
	remoteConnReader := bufio.NewReader(remoteConn)
	remoteConnWriter := bufio.NewWriter(remoteConn)
	if _, err = w.writeWSReq(req, remoteConnWriter); err != nil {
		return err
	}
	remoteConnWriter.Flush()

	rspIns, err := utils.ReadHTTPResponseFromBufioReader(remoteConnReader, req)
	if err != nil {
		rspIns = proxyutil.NewResponse(502, nil, req)
		rspBytes, _ := utils.DumpHTTPResponse(rspIns, true)
		w.ResponseHijackCallback(req, rspIns, rspBytes)
		return errors.Wrap(err, "lowhttp.ReadHTTPResponseFromBufioReader")
	}

	rspBytes, err := utils.DumpHTTPResponse(rspIns, true)
	if err != nil {
		w.ResponseHijackCallback(req, rspIns, rspBytes)
		return errors.Wrap(err, "lowhttp.DumpHTTPResponse")
	}
	fixRsp := w.ResponseHijackCallback(req, rspIns, rspBytes)
	// 这里不校验，也没关系，反正本来就是为了更好兼容 "劫持部分"
	//websocketAccept := rsp.Header.Get("Sec-WebSocket-Accept")
	//checkSum := lowhttp.ComputeWebsocketAcceptKey(webSocketKey)
	//if webSocketKey != "" && websocketAccept != checkSum {
	//	return utils.Errorf("Sec-WebSocket-Accept header value invalid: %s != %s", websocketAccept, checkSum)
	//}
	rsp, err := lowhttp.ParseBytesToHTTPResponse(fixRsp)
	if err != nil {
		return utils.Errorf("parse 101 response bytes to http response failed; %s", err)
	}
	if rsp.StatusCode != 101 {
		return utils.Errorf("101 switch protocol failed: now %v", rsp.StatusCode)
	}

	extensions := lowhttp.GetWebsocketExtensions(rsp.Header)
	// 当服务端支持permessage-deflate扩展时，证明协商支持压缩
	if extensions.IsDeflate {
		isDeflate = true
	}

	if _, err = brw.Writer.Write(rspBytes); err != nil {
		return err
	}
	if err = brw.Writer.Flush(); err != nil {
		return err
	}

	hijackCtx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ts := time.Now().UnixNano()

	log.Infof("start to build websocket hijack tunnel: %v", conn.RemoteAddr())
	// 透明模式
	if w.websocketHijackMode == nil || !w.websocketHijackMode.IsSet() {
		go w.copySync(lowhttp.NewFrameWriter(remoteConn, isDeflate), lowhttp.NewFrameReader(brw.Reader, isDeflate), true, req, rsp, cancel, ts)
		go w.copySync(lowhttp.NewFrameWriter(brw.Writer, isDeflate), lowhttp.NewFrameReader(remoteConn, isDeflate), false, req, rsp, cancel, ts)
	} else {
		go w.copyHijack(remoteConnWriter, brw.Reader, true, req, rsp, cancel, ts, isDeflate)
		go w.copyHijack(brw.Writer, remoteConnReader, false, req, rsp, cancel, ts, isDeflate)
	}

	select {
	case <-hijackCtx.Done():
		break
	}
	logger.Infof("websocket tunnel for %s closed", addr)
	return nil
}

func (w *WebSocketModifier) copyHijack(writer *bufio.Writer, reader *bufio.Reader, isRequest bool, req *http.Request, rsp *http.Response, cancel context.CancelFunc, ts int64, isDeflate bool) {
	defer cancel()

	var (
		b               []byte
		frame           *lowhttp.Frame
		err             error
		callbackHandler func([]byte, *http.Request, *http.Response, int64) []byte
		// forceTextFrame  bool = !(w.forceTextFrame == nil || !w.forceTextFrame.IsSet())
	)
	_ = b
	// hijack
	if isRequest {
		callbackHandler = w.websocketRequestHijackHandler
	} else {
		callbackHandler = w.websocketResponseHijackHandler
	}

	if callbackHandler == nil {
		callbackHandler = func(bytes []byte, request *http.Request, response *http.Response, i int64) []byte {
			return bytes
		}
	}
	// isDeflate = false
	frameReader := lowhttp.NewFrameReaderFromBufio(reader, isDeflate)
	frameWriter := lowhttp.NewFrameWriterFromBufio(writer, isDeflate)

	for {
		frame, err = frameReader.ReadFrame()
		if err != nil {
			if frame != nil {
				rawData, _ := frame.Bytes()
				switch frame.Type() {
				case lowhttp.BinaryMessage, lowhttp.TextMessage:
					callbackHandler(rawData, req, rsp, ts)
				}
				frameWriter.WriteRaw(rawData)
				frameWriter.Flush()
			}
			break
		}

		masked := frame.GetMask()

		showData := frame.GetData()
		switch frame.Type() {
		case lowhttp.TextMessage, lowhttp.BinaryMessage:
			b = callbackHandler(showData, req, rsp, ts)
			frameWriter.WriteDirect(frame.FIN(), frame.RSV1(), frame.Type(), masked, b)
		case lowhttp.PingMessage:
			frameWriter.WritePong(showData, masked)
		default:
			if err = frameWriter.WriteFrame(frame); err != nil {
				log.Errorf("write frame failed: %s", err)
			}
		}

		if err = frameWriter.Flush(); err != nil {
			break
		}

	}

	if err != nil {
		log.Errorf("websocket dial with hijack mode error: %v", err)
	}
}

func (w *WebSocketModifier) copySync(writer *lowhttp.FrameWriter, reader *lowhttp.FrameReader, isRequest bool, req *http.Request, rsp *http.Response, cancel context.CancelFunc, ts int64) {
	defer cancel()

	var (
		frame           *lowhttp.Frame
		err             error
		callbackHandler func([]byte)
	)

	if isRequest {
		callbackHandler = w.websocketRequestMirror
	} else {
		callbackHandler = w.websocketResponseMirror
	}

	for {
		frame, err = reader.ReadFrame()
		switch frame.Type() {
		case lowhttp.BinaryMessage, lowhttp.TextMessage:

		case lowhttp.PingMessage:
			writer.WritePong(frame.GetData(), true)
		default:
			continue
		}

		if err != nil {
			if frame != nil {
				rawData, _ := frame.Bytes()
				if len(rawData) <= 0 {
					break
				}
				callbackHandler(rawData)
				writer.WriteRaw(rawData)
				writer.Flush()
				continue
			}
			break
		}

		// mirror
		if callbackHandler != nil {
			go callbackHandler(frame.GetData())
		}

		if err = writer.WriteFrame(frame); err != nil {
			break
		}

		if err = writer.Flush(); err != nil {
			break
		}
	}

	if err != nil {
		log.Errorf("websocket dial with hijack mode error: %v", err)
		cancel()
	}
}

// todo: trailer
func (w *WebSocketModifier) writeWSReq(req *http.Request, bw io.Writer) (webSocketKey string, err error) {
	raw, err := utils.HttpDumpWithBody(req, true)
	if err != nil {
		log.Warnf("dump websocket first upgrade req failed: %s", err)
	}
	if len(raw) > 0 {
		bw.Write(raw)
		return "", nil
	}

	// can't use req.Header.Get
	if keys, ok := req.Header["Sec-WebSocket-Key"]; ok {
		webSocketKey = keys[0]
	}

	_, err = fmt.Fprintf(bw, "GET %s HTTP/1.1\r\n", req.URL.RequestURI())
	if err != nil {
		return
	}

	var host string
	if req.Host != "" {
		host = req.Host
	} else if req.URL.Host != "" {
		host = req.Host
	} else {
		err = utils.Errorf("missing host")
		return
	}
	_, err = fmt.Fprintf(bw, "Host: %s\r\n", host)
	if err != nil {
		return
	}

	if w.writeExcludeHeader == nil {
		w.writeExcludeHeader = map[string]bool{
			"Host":                     true,
			"Sec-Websocket-Extensions": true,
			"Sec-Websocket-Key":        true,
			"Sec-Websocket-Protocol":   true,
			"Sec-Websocket-Version":    true,
		}
		w.wsCanonicalHeader = []string{
			"Sec-WebSocket-Extensions",
			"Sec-WebSocket-Key",
			"Sec-WebSocket-Protocol",
			"Sec-WebSocket-Version",
		}
	}

	err = req.Header.WriteSubset(bw, w.writeExcludeHeader)
	if err != nil {
		return
	}

	// write WebSocket special headers
	headers := req.Header
	for _, k := range w.wsCanonicalHeader {
		if values, ok := headers[k]; ok {
			for _, v := range values {
				if v == "" {
					continue
				}
				_, err = fmt.Fprintf(bw, "%s: %s\r\n", k, v)
				if err != nil {
					return
				}
			}
		}
	}

	_, err = bw.Write([]byte("\r\n"))
	if err != nil {
		return
	}

	return
}
