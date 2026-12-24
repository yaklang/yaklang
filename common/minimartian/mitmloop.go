package minimartian

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/utils/lowhttp"

	"github.com/yaklang/yaklang/common/gmsm/gmtls"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/minimartian/nosigpipe"
	"github.com/yaklang/yaklang/common/minimartian/proxyutil"
	"github.com/yaklang/yaklang/common/netx"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httpctx"
)

var IsDroppedError = utils.Error("dropped")

// AcceptConnections transfers accepted sockets to handle. It retries temporary
// errors with a cancellable backoff and closes the listener on shutdown.
func AcceptConnections(ctx context.Context, listener net.Listener, handle func(net.Conn)) error {
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	defer listener.Close()
	var delay time.Duration
	var reportedFDExhaustion bool
	for ctx.Err() == nil {
		conn, err := listener.Accept()
		if ctx.Err() != nil {
			if conn != nil {
				_ = conn.Close()
			}
			return nil
		}
		if err == nil {
			delay = 0
			reportedFDExhaustion = false
			handle(conn)
			continue
		}
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		fdExhausted := errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE)
		var netErr net.Error
		if !fdExhausted && !(errors.As(err, &netErr) && netErr.Temporary()) {
			return fmt.Errorf("accept MITM connections: %w", err)
		}
		if fdExhausted && !reportedFDExhaustion {
			log.Warnf("mitm: file descriptor limit on %v: %v", listener.Addr(), err)
			reportedFDExhaustion = true
		}
		if delay == 0 {
			delay = 5 * time.Millisecond
		} else {
			delay = min(2*delay, time.Second)
		}
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil
		}
	}
	return nil
}

func logActiveClientConnections(ctx context.Context, clients chan struct{}) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	var last int
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if current := len(clients); current != last {
				log.Infof("mitm frontend active connections count: %d", current)
				last = current
			}
		}
	}
}

// Serve accepts connections from the listener and handles requests.
func (p *Proxy) Serve(l net.Listener, baseCtx context.Context) error {
	ctx, cancel := context.WithCancel(baseCtx)
	defer cancel()
	defer l.Close()
	stopClosing := context.AfterFunc(p.closeCtx, cancel)
	defer stopClosing()
	s5config := NewSocks5Config()
	s5config.HandshakeTimeout = p.limits.ClientHandshake
	s5config.S5RequestTimeout = p.limits.ClientHandshake

	host, port, err := utils.ParseStringToHostPort(l.Addr().String())
	if err != nil {
		return err
	}
	if host == "0.0.0.0" || host == `[::]` {
		host = "127.0.0.1"
	}
	s5config.DownstreamHTTPProxy = "http://" + utils.HostPort(host, port)
	s5config.ProxyPassword = p.proxyPassword
	s5config.ProxyUsername = p.proxyUsername
	if s5config.ProxyPassword != "" || s5config.ProxyUsername != "" {
		urlIns, err := url.Parse(s5config.DownstreamHTTPProxy)
		if err != nil {
			return utils.Errorf("parse s5 downstream url failed, err: %v", err)
		}
		urlIns.User = url.UserPassword(s5config.ProxyUsername, s5config.ProxyPassword)
		s5config.DownstreamHTTPProxy = urlIns.String()
	}

	incoming := make(chan net.Conn)
	acceptDone := make(chan error, 1)
	go func() {
		acceptDone <- AcceptConnections(ctx, l, func(conn net.Conn) {
			select {
			case incoming <- conn:
			case <-ctx.Done():
				_ = conn.Close()
			}
		})
	}()
	log.Infof("(mitm) ready for recv connection from: %v", l.Addr())

	clients := make(chan struct{}, p.limits.MaxClients)
	go logActiveClientConnections(ctx, clients)
	extra := p.extraIncomingConnCh
	for {
		var wrapped *WrapperedConn
		select {
		case <-ctx.Done():
			return nil
		case err := <-acceptDone:
			return err
		case conn := <-incoming:
			wrapped = NewWrapperedConnEx(conn, false, nil, true)
		case conn, ok := <-extra:
			if !ok {
				extra = nil
				continue
			}
			wrapped = conn
		}
		if wrapped == nil || wrapped.Conn == nil {
			continue
		}
		select {
		case clients <- struct{}{}:
		default:
			_ = wrapped.Close()
			continue
		}

		p.connsMu.Lock()
		if p.Closing() || ctx.Err() != nil {
			p.connsMu.Unlock()
			_ = wrapped.Close()
			<-clients
			return nil
		}
		p.conns.Add(1)
		p.connsMu.Unlock()
		go func(conn *WrapperedConn) {
			defer p.conns.Done()
			defer func() { <-clients }()
			p.serveClientConn(ctx, conn, s5config)
		}(wrapped)
	}
}

func (p *Proxy) serveClientConn(ctx context.Context, wrapped *WrapperedConn, s5config *S5Config) {
	originConn := wrapped.Conn
	connCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer originConn.Close()
	stopClosing := context.AfterFunc(connCtx, func() { _ = originConn.Close() })
	defer stopClosing()
	defer func() {
		if err := recover(); err != nil {
			log.Errorf("handle mitm proxy loop failed: %v", err)
			utils.PrintCurrentGoroutineRuntimeStack()
		}
	}()
	nosigpipe.IgnoreSIGPIPE(originConn)

	// Transparently injected connections (for example MITMv2's TUN
	// input) already carry their original upstream target. They are not
	// frontend proxy connections and must never be interpreted as a
	// SOCKS5 greeting merely because their payload starts with 0x05.
	originalDestination := ""
	if wrapped != nil {
		originalDestination = wrapped.GetOriginalDestination()
	}
	if originalDestination != "" {
		targetHost, targetPort, err := utils.ParseStringToHostPort(originalDestination)
		if err != nil {
			log.Errorf("parse transparent connection target %q failed: %v", originalDestination, err)
			return
		}
		if targetHost == "" || targetPort <= 0 {
			log.Errorf("transparent connection target %q is invalid", originalDestination)
			return
		}

		handledConnection, protocol, err := p.detectTunnelProtocol(originConn)
		if err != nil {
			log.Errorf("detect transparent connection protocol failed: %s", err)
			return
		}
		if protocol == tunnelPayloadProtocolUnknown {
			if err := p.handleRawTunnel(connCtx, handledConnection, targetHost, targetPort, wrapped.GetStrongHostLocalAddr()); err != nil {
				log.Errorf("forward transparent raw tunnel failed: %s", err)
			}
			return
		}

		proxyContext, err := CreateProxyHandleContext(connCtx, handledConnection)
		if err != nil {
			log.Error(err)
			return
		}
		defer releaseProxyHandleContext(proxyContext)
		applyWrapperToSession(proxyContext.Session(), wrapped)
		sessionBindConnectTo(proxyContext.Session(), PROTO_TUNNEL, targetHost, targetPort)
		p.handleLoop(connCtx, protocol == tunnelPayloadProtocolTLS, handledConnection, proxyContext)
		return
	}

	if err := originConn.SetReadDeadline(time.Now().Add(p.limits.ClientHandshake)); err != nil {
		return
	}
	handledConnection, isS5, firstByte, err := IsSocks5HandleShake(originConn)
	_ = originConn.SetReadDeadline(time.Time{})
	if err != nil {
		log.Debugf("mitm: initial client protocol check failed: %v", err)
		return
	}
	isTls := firstByte == 0x16
	proxyContext, err := CreateProxyHandleContext(connCtx, handledConnection)
	if err != nil {
		log.Error(err)
		return
	}
	defer func() {
		releaseProxyHandleContext(proxyContext)
	}()

	// Apply metaInfo and strongHostMode from wrapperedConn to session.
	applyWrapperToSession(proxyContext.Session(), wrapped)

	if isS5 {
		dstHost, dstPort, err := s5config.ServerConnect(handledConnection)
		if err != nil {
			log.Errorf("server s5 connect failed: %s", err)
			return
		}
		strongHostLocalAddr := strongHostLocalAddrFromCtx(proxyContext)
		releaseProxyHandleContext(proxyContext)
		proxyContext = nil
		var protocol tunnelPayloadProtocol
		handledConnection, protocol, err = p.detectTunnelProtocol(handledConnection)
		if err != nil {
			log.Errorf("detect socks5 tunnel protocol failed: %s", err)
			return
		}
		if protocol == tunnelPayloadProtocolUnknown {
			if err := p.handleRawTunnel(connCtx, handledConnection, dstHost, dstPort, strongHostLocalAddr); err != nil {
				log.Errorf("forward socks5 raw tunnel failed: %s", err)
			}
			return
		}
		isTls = protocol == tunnelPayloadProtocolTLS
		proxyContext, err = CreateProxyHandleContext(connCtx, handledConnection)
		if err != nil {
			log.Error(err)
			return
		}
		// Re-apply metadata after recreating the SOCKS5 context.
		applyWrapperToSession(proxyContext.Session(), wrapped)
		sessionBindConnectTo(proxyContext.Session(), PROTO_S5, dstHost, dstPort)
	}
	p.handleLoop(connCtx, isTls, handledConnection, proxyContext)
}

func applyWrapperToSession(session *Session, wrapped *WrapperedConn) {
	if session == nil || wrapped == nil {
		return
	}
	if wrapped.IsStrongHostMode() {
		session.Set("StrongHostMode", true)
		if localAddr := wrapped.GetStrongHostLocalAddr(); localAddr != "" {
			session.Set("StrongHostLocalAddr", localAddr)
		}
	}
	if wrapped.isListened {
		session.Set(httpctx.REQUEST_CONTEXT_KEY_IsListenedConn, true)
	}
	if metaInfo := wrapped.GetMetaInfo(); len(metaInfo) > 0 {
		session.Set("ConnMetaInfo", metaInfo)
		for key, value := range metaInfo {
			session.Set("ConnMetaInfo_"+key, value)
		}
	}
}

var cachedTLSConfig *tls.Config

func (p *Proxy) defaultTLSConfig() *tls.Config {
	if cachedTLSConfig == nil {
		cachedTLSConfig = &tls.Config{
			InsecureSkipVerify: true,
			GetCertificate: func(info *tls.ClientHelloInfo) (*tls.Certificate, error) {
				var hostname string
				if info.ServerName != "" {
					hostname = info.ServerName
				} else {
					hostname = "127.0.0.1"
				}
				return p.mitm.GetCertificateByHostname(hostname)
			},
			NextProtos: make([]string, 0),
		}
	}
	return cachedTLSConfig
}

func GetDialDetectionAddr(ctx *Context, conn net.Conn) string {
	connectedHost := ctx.GetSessionStringValue(httpctx.REQUEST_CONTEXT_KEY_ConnectedToHost)
	connectedPort := ctx.GetSessionIntValue(httpctx.REQUEST_CONTEXT_KEY_ConnectedToPort)
	if connectedHost == "" || connectedPort == 0 {
		// A legacy transparent entry may have no explicit upstream target.
		// conn.RemoteAddr() is the client's source, not the server, so it must
		// never be used as a fallback probe address.
		return ""
	}
	return utils.HostPort(connectedHost, connectedPort)
}

func (p *Proxy) handleLoop(connCtx context.Context, isTLSConn bool, conn net.Conn, ctx *Context) {
	session := ctx.Session()
	brw := session.brw
	if isTLSConn {
		session.MarkSecure()
		session.Set(httpctx.REQUEST_CONTEXT_ConnectToHTTPS, true)
		serverUseH2 := p.offerH2ToClient(GetDialDetectionAddr(ctx, conn))
		tlsConn, useH2, err := p.TLSHandshake(connCtx, conn, serverUseH2, GetDialDetectionAddr(ctx, conn))
		if err != nil {
			log.Debugf("MITM client TLS handshake: %v", err)
			return
		}
		if useH2 {
			if err := p.proxyH2(connCtx, tlsConn, nil, ctx); err != nil {
				log.Debugf("mitm proxy h2: %v", err)
			}
			return
		}
		brw.Reader.Reset(tlsConn)
		session.setConn(tlsConn, brw)
	}
	brw.Writer.Reset(&utils.WriteTimeoutConn{Conn: session.conn, Timeout: p.limits.ClientRequestIO})

	for connCtx.Err() == nil {
		err := p.handle(connCtx, ctx, session.conn, brw, "")
		if session.Hijacked() || err != nil {
			return
		}
	}
}

// handleConnectionTunnel handles a CONNECT request.
func (p *Proxy) handleConnectionTunnel(req *http.Request, conn net.Conn, ctx *Context, session *Session, brw *bufio.ReadWriter, connectedTo string) error {
	var err error

	httpctx.SetRequestViaCONNECT(req, true)
	// set session ctx, session > httpctx
	parsedConnectedToPort := httpctx.GetContextIntInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_ConnectedToPort)
	parsedConnectedToHost := httpctx.GetContextStringInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_ConnectedToHost)
	sessionBindConnectTo(session, PROTO_HTTP, parsedConnectedToHost, parsedConnectedToPort)
	session.Set(httpctx.REQUEST_CONTEXT_KEY_ViaConnect, true)

	if err := p.reqmod.ModifyRequest(req); err != nil {
		if !strings.Contains(err.Error(), "ignore connect") {
			log.Errorf("mitm: error modifying CONNECT request: %v", err)
			proxyutil.Warning(req.Header, err)
		}
	}
	if session.Hijacked() {
		log.Debugf("mitm: connection hijacked by request modifier")
		return nil
	}

	if p.mitm == nil {
		conn.Close()
		return utils.Errorf("mitm: no MITM config set for CONNECT request: %s", req.Host)
	}

	log.Debugf("mitm: attempting MITM for connection: %s", req.Host)
	/*
		return a const response connection established...
	*/
	res := p.connectResponse(req)

	if err := p.resmod.ModifyResponse(res); err != nil {
		log.Errorf("mitm: error modifying CONNECT response: %v", err)
		proxyutil.Warning(res.Header, err)
	}
	if session.Hijacked() {
		log.Debugf("mitm: connection hijacked by response modifier")
		return nil
	}
	if err := utils.WriteHTTPResponse(res, true, brw); err != nil {
		return err
	}
	if err := brw.Flush(); err != nil {
		return err
	}

	// The HTTP parser may have read ahead into the tunnel. Transfer those
	// bytes before resetting the reader to the inner connection.
	if buffered := brw.Reader.Buffered(); buffered > 0 {
		prefix, _ := brw.Reader.Peek(buffered)
		conn = utils.NewReplayNetConn(conn, bytes.Clone(prefix))
		_, _ = brw.Reader.Discard(buffered)
	}
	var protocol tunnelPayloadProtocol
	conn, protocol, err = p.detectTunnelProtocol(conn)
	if err != nil {
		return err
	}
	isTLS := protocol == tunnelPayloadProtocolTLS
	// 22 is the TLS handshake.
	session.Set(httpctx.REQUEST_CONTEXT_ConnectToHTTPS, isTLS || httpctx.GetContextBoolInfoFromRequest(req, httpctx.REQUEST_CONTEXT_ConnectToHTTPS))
	if parsedConnectedToPort == 0 {
		if isTLS {
			parsedConnectedToPort = 443
		} else {
			parsedConnectedToPort = 80
		}
		session.Set(httpctx.REQUEST_CONTEXT_KEY_ConnectedToPort, parsedConnectedToPort)
	}
	if protocol == tunnelPayloadProtocolUnknown {
		return p.handleRawTunnel(req.Context(), conn, parsedConnectedToHost, parsedConnectedToPort, strongHostLocalAddrFromCtx(ctx))
	}

	// https://tools.ietf.org/html/rfc5246#section-6.2.1
	if isTLS {
		session.MarkSecure()

		serverUseH2 := p.offerH2ToClient(GetDialDetectionAddr(ctx, conn))

		// The client-facing certificate must be minted for the CONNECT target:
		// clients that CONNECT to an IP literal send no SNI (RFC 6066
		// section 3), so the authority is the only name they can verify.
		certHost := parsedConnectedToHost
		if certHost == "" {
			certHost = utils.ExtractHost(req.Host)
		}
		if certHost == "" {
			certHost = utils.ExtractHost(connectedTo)
		}
		certTarget := certHost
		if certHost != "" && parsedConnectedToPort > 0 {
			certTarget = utils.HostPort(certHost, parsedConnectedToPort)
		}

		// fallback: 最普通的情况，没有任何 http2 支持
		// do as ordinary https server and use *tls.Conn
		tlsConn, useH2, err := p.TLSHandshake(req.Context(), conn, serverUseH2, certTarget)
		if err != nil {
			p.mitm.HandshakeErrorCallback(req, err)
			return utils.Errorf("tls handshake faile:%v", err)
		}
		if useH2 {
			return p.proxyH2(req.Context(), tlsConn, nil, ctx)
		}
		brw.Writer.Reset(&utils.WriteTimeoutConn{Conn: tlsConn, Timeout: p.limits.ClientRequestIO})
		brw.Reader.Reset(tlsConn)
		session.setConn(tlsConn, brw)
		return p.handle(req.Context(), ctx, tlsConn, brw, connectedTo)
	}
	// -> Client Connection <- is plain HTTP connection
	// Prepend the previously read data to be read again.
	brw.Reader.Reset(conn)
	session.setConn(conn, brw)
	return p.handle(req.Context(), ctx, conn, brw, connectedTo)
}

func (p *Proxy) handle(connCtx context.Context, ctx *Context, conn net.Conn, brw *bufio.ReadWriter, connectedTo string) error {
	if err := conn.SetReadDeadline(time.Now().Add(p.limits.ClientRequestIO)); err != nil {
		return errClose
	}
	if _, err := brw.Reader.Peek(1); err != nil {
		return errClose
	}
	requestDeadline := time.Now().Add(p.limits.ClientRequestIO)
	if err := conn.SetReadDeadline(requestDeadline); err != nil {
		return errClose
	}
	req, err := utils.ReadHTTPRequestFromBufioReader(brw.Reader)
	_ = conn.SetReadDeadline(time.Time{})
	// The packet parser also accepts some truncated input for offline use.
	// A live read that expired must release the socket instead of forwarding it.
	if err != nil || req == nil || connCtx.Err() != nil || !time.Now().Before(requestDeadline) {
		return errClose
	}
	finishRequest := bindRequestLifetime(req, connCtx)
	defer finishRequest()
	if p.forceDisableKeepAlive {
		req.Close = true
	}
	defer req.Body.Close()

	session := ctx.Session()

	// set process name
	if p.findProcessName {
		name := p.getProcessNameCached(session, conn)
		if name != "" {
			httpctx.SetProcessName(req, name)
		}
	}
	ctx, err = withSession(session)
	if err != nil {
		log.Errorf("mitm: failed to build new context: %v", err)
		return err
	}

	httpctx.SetMITMFrontendReadWriter(req, brw)

	if httpctx.GetContextStringInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_ConnectedTo) == "" {
		if connectedTo != "" {
			host, port, parseErr := utils.ParseStringToHostPort(connectedTo)
			_ = parseErr
			if port > 0 && host != "" {
				httpctx.SetContextValueInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_ConnectedTo, connectedTo)
				httpctx.SetContextValueInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_ConnectedToHost, host)
				httpctx.SetContextValueInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_ConnectedToPort, port)
			}
		}
	}

	link(req, ctx, p)
	defer unlink(req, p)
	httpctx.SetMITMConnectionID(req, session.ID())
	applyBrowserInstance(req, ctx)

	// set plugin context
	httpctx.SetPluginContext(req, consts.NewPluginContext())

	// Set IsStrongHostMode in httpctx from session if enabled
	// This is critical for transparent hijacking of tun-generated data
	if ctx.GetSessionBoolValue("StrongHostMode") {
		httpctx.SetIsStrongHostMode(req, true)
		// Also set tag for backward compatibility and visibility
		existingTags := httpctx.GetFlowTags(req)
		hasTag := false
		for _, tag := range existingTags {
			if tag == "IsStrongHostMode" {
				hasTag = true
				break
			}
		}
		if !hasTag {
			existingTags = append(existingTags, "IsStrongHostMode")
			httpctx.SetFlowTags(req, existingTags)
		}

		// Get local IP address from session for strong host mode binding
		// This is set from WrapperedConn's GetStrongHostLocalAddr() method
		localAddrIP := ctx.GetSessionStringValue("StrongHostLocalAddr")

		// Set local IP address to httpctx if found
		if localAddrIP != "" {
			httpctx.SetContextValueInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_StrongHostLocalAddr, localAddrIP)
			log.Debugf("mitm: set StrongHostLocalAddr in httpctx: %s for request from extraIncomingConn: %v", localAddrIP, req.URL)
		} else {
			log.Debugf("mitm: strong host mode enabled but no StrongHostLocalAddr found in session for request: %v", req.URL)
		}

		log.Debugf("mitm: set IsStrongHostMode in httpctx for request from extraIncomingConn: %v", req.URL)
	}

	return p.handleProxyAuth(conn, req, ctx) // mitm mode should process proxy proto
}

// handleProxyAuth handles proxy authentication.
func (p *Proxy) handleProxyAuth(conn net.Conn, req *http.Request, ctx *Context) error {
	session := ctx.Session()
	brw := session.brw
	needAuth := (p.proxyUsername != "" || p.proxyPassword != "") && !ctx.GetSessionBoolValue(AUTH_FINISH)

	var isHttps bool
	if tconn, ok := conn.(*tls.Conn); ok { // check req self https or not
		session.MarkSecure()

		cs := tconn.ConnectionState()
		req.TLS = &cs
		isHttps = true
		httpctx.SetRequestHTTPS(req, true)
	} else if gmConn, ok := conn.(*gmtls.Conn); ok {
		session.MarkSecure()

		cs := gmConn.ConnectionState()
		req.TLS = &tls.ConnectionState{ // set simple message
			Version:            cs.Version,
			CipherSuite:        cs.CipherSuite,
			NegotiatedProtocol: cs.NegotiatedProtocol,
			ServerName:         cs.ServerName,
		}
		isHttps = true
		httpctx.SetRequestHTTPS(req, true)
	}

	if session.IsSecure() {
		log.Debugf("mitm: forcing HTTPS inside secure session")
	}

	req.RemoteAddr = conn.RemoteAddr().String()
	host := req.Host
	if host == "" {
		host = req.URL.Host
	}

	// Extract original host for TLS SNI before any modifications
	// This is critical when connectedHost is an IP address but we need a domain for SNI
	originalHostForSNI := host
	if originalHostForSNI != "" && net.ParseIP(utils.FixForParseIP(originalHostForSNI)) == nil {
		// originalHost is a domain name, extract hostname without port for SNI
		sniHost, _, err := utils.ParseStringToHostPort(originalHostForSNI)
		if err == nil && sniHost != "" {
			originalHostForSNI = sniHost
		}
		httpctx.SetContextValueInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_TLS_SNI, originalHostForSNI)
	}

	if host == "" {
		host = ctx.GetSessionStringValue(httpctx.REQUEST_CONTEXT_KEY_ConnectedToHost)
		port := ctx.GetSessionIntValue(httpctx.REQUEST_CONTEXT_KEY_ConnectedToPort)
		if (isHttps && port != 443) || (!isHttps && port != 80) {
			host = utils.HostPort(host, port)
		}

		if host == "" {
			conn.Close()
			return utils.Errorf("mitm: no host (and not connect to) in request: \n%v\n\n", string(httpctx.GetBareRequestBytes(req)))
		}
	}

	if req.URL.Host == "" {
		req.URL.Host = host
	}
	if req.Host == "" {
		req.Host = host
	}

	if ctx.GetSessionBoolValue(httpctx.REQUEST_CONTEXT_KEY_ViaConnect) {
		httpctx.SetRequestViaCONNECT(req, true)
		// CONNECT 隧道内的请求目标为 HTTPS，应标记为 isHttps（国密开启时应自动开启 HTTPS）
		if !isHttps && ctx.GetSessionBoolValue(httpctx.REQUEST_CONTEXT_ConnectToHTTPS) {
			isHttps = true
			httpctx.SetRequestHTTPS(req, true)
		}
	}

	if needAuth {
		// 开启认证
		failed := func(reason string) error {
			res := proxyutil.NewResponse(407, http.NoBody, req)
			res.Status = "407 Authentication Required"
			res.Header.Set("Proxy-Authenticate", "Basic realm=\"yakit proxy\", charset=\"UTF-8\"")
			e := fmt.Errorf("reason: %v", reason)
			proxyutil.Warning(res.Header, e)
			err := utils.WriteHTTPResponse(res, true, brw)
			if err != nil {
				// never happen
				err = errors.Join(err, e)
				log.Errorf("got error while writing failed response back to client: %v", err)
			}
			brw.Flush()
			conn.Close()
			return e
		}
		if req.Header.Get("Proxy-Authorization") == "" {
			return failed("empty Proxy-Authorization Header")
		}

		proxyAuth := req.Header.Get("Proxy-Authorization")
		originProxyAuth := proxyAuth
		if proxyAuth != "" {
			proxyAuth = strings.Replace(proxyAuth, "Basic ", "", -1)
			proxyAuth, err := base64.StdEncoding.DecodeString(proxyAuth)
			if err != nil {
				return failed("decode Proxy-Authorization[" + originProxyAuth + "] Header failed")
			}
			user, pass := lowhttp.SplitHTTPHeader(string(proxyAuth))
			if !(user == p.proxyUsername && pass == p.proxyPassword) {
				// 认证失败
				return failed("username/password is not valid!")
			}
			session.Set(AUTH_FINISH, true)
		} else {
			return failed("empty Proxy-Authorization Header")
		}
	}
	connectedTo, err := p.setHTTPCtxConnectTo(req)
	if err != nil {
		conn.Close()
		return err
	}
	if req.Method == "CONNECT" { // handle connect request
		return p.handleConnectionTunnel(req, conn, ctx, session, brw, connectedTo)
	}
	return p.handleRequest(conn, req, ctx)
}

// handleRequest handles an ordinary HTTP request.
func (p *Proxy) handleRequest(conn net.Conn, req *http.Request, ctx *Context) error {
	// Set IsStrongHostMode in httpctx from session if enabled (for tunnel mode and other paths)
	// This is critical for transparent hijacking of tun-generated data
	if ctx.GetSessionBoolValue("StrongHostMode") {
		httpctx.SetIsStrongHostMode(req, true)
		// Also set tag for backward compatibility and visibility
		existingTags := httpctx.GetFlowTags(req)
		hasTag := false
		for _, tag := range existingTags {
			if tag == "IsStrongHostMode" {
				hasTag = true
				break
			}
		}
		if !hasTag {
			existingTags = append(existingTags, "IsStrongHostMode")
			httpctx.SetFlowTags(req, existingTags)
		}
		log.Debugf("mitm: set IsStrongHostMode in httpctx for request in handleRequest: %v", req.URL)
	}

	if httpctx.GetRequestHTTPS(req) || ctx.GetSessionBoolValue(httpctx.REQUEST_CONTEXT_ConnectToHTTPS) {
		req.URL.Scheme = "https"
		httpctx.SetRequestHTTPS(req, true)
	}
	session := ctx.Session()
	brw := session.brw
	// Request modifiers can complete the request themselves, as with a
	// failed WebSocket upgrade. Bind the lifetime before they observe it.
	requestCtx, cancelRequest := context.WithCancel(req.Context())
	defer cancelRequest()
	*req = *req.WithContext(requestCtx)

	if err := p.reqmod.ModifyRequest(req); err != nil {
		log.Errorf("mitm: error modifying request: %v", err)
		proxyutil.Warning(req.Header, err)
	}
	if session.Hijacked() {
		log.Debugf("mitm: connection hijacked by request modifier")
		return nil
	}

	stopWatchingDownstream := watchHTTPDownstreamDisconnect(conn, brw.Reader, cancelRequest)
	defer stopWatchingDownstream()
	res, err := p.doHTTPRequest(ctx, req)
	if (err != nil && err != io.EOF) || res == nil {
		if netx.IsTCPConnectionLimit(err) {
			res = proxyutil.NewResponse(http.StatusServiceUnavailable, strings.NewReader(err.Error()), req)
		} else if p.disableBuiltinPage {
			res = proxyutil.NewResponse(502, nil, req)
			res.Status = "502 Proxy Error"
		} else if err != nil && strings.Contains(err.Error(), "no such host") {
			httpctx.SetContextValueInfoFromRequest(req, httpctx.RESPONSE_CONTEXT_NOLOG, true)
			res = proxyutil.NewResponse(200, strings.NewReader(proxyutil.GetPrettyErrorRsp(fmt.Sprintf("Unknown host: %s", req.Host))), req)
		} else {
			log.Debugf("mitm: failed to round trip: %v", err)
			friendlyErr := friendlyProxyError(err)
			body := proxyutil.GetPrettyErrorRsp(fmt.Sprintf("Proxy Error: %v", friendlyErr))
			res = proxyutil.NewResponse(502, strings.NewReader(body), req)
			res.Status = "502 Proxy Error"
			proxyutil.Warning(res.Header, friendlyErr)
		}
	}
	defer func() {
		if res == nil {
			return
		}
		if res.Body == nil {
			return
		}
		res.Body.Close()
	}()

	if !httpctx.GetContextBoolInfoFromRequest(req, httpctx.REQUEST_CONTEXT_KEY_IsDropped) {
		err := p.resmod.ModifyResponse(res)
		if err != nil {
			if errors.Is(err, IsDroppedError) {
				res = proxyutil.NewResponseFromOldResponse(200, strings.NewReader(proxyutil.GetPrettyErrorRsp("响应被用户丢弃")), req, res)
			} else {
				log.Errorf("mitm: error modifying response: %v", err)
				proxyutil.Warning(res.Header, err)
			}
		}
	}

	if session.Hijacked() {
		log.Debugf("mitm: connection hijacked by response modifier")
		return nil
	}

	var closing error
	if req.Close || res.Close || p.Closing() || p.forceDisableKeepAlive {
		log.Debugf("mitm: received close request: %v", req.RemoteAddr)
		res.Close = true
		closing = errClose
	}

	if httpctx.GetMITMSkipFrontendFeedback(req) {
		// skip frontend feedback
		// if met this case, means that "response" is handled.
		err = brw.Flush()
		if err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) {
				closing = errClose
			} else if strings.Contains(err.Error(), `write: broken pipe`) {
				closing = errClose
			}
			return closing
		}
		return nil
	}

	err = utils.WriteHTTPResponse(res, true, brw)
	if err != nil {
		if isExpectedDownstreamWriteError(err) {
			closing = errClose
			log.Debugf("ordinary response client disconnected while writing: method=%s target=%s status=%d error=%v", req.Method, ordinaryRequestLogTarget(req), res.StatusCode, err)
		} else {
			log.Errorf("handle ordinary request: got error while writing response back to client: method=%s target=%s status=%d error=%v", req.Method, ordinaryRequestLogTarget(req), res.StatusCode, err)
		}
	}

	// Handle proxy getting stuck when upstream stops responding midway
	// see https://github.com/google/martian/pull/349
	if errors.Is(err, io.ErrUnexpectedEOF) {
		closing = errClose
	}

	err = brw.Flush()
	if err != nil {
		if isExpectedDownstreamWriteError(err) {
			closing = errClose
			log.Debugf("ordinary response client disconnected while flushing: method=%s target=%s status=%d error=%v", req.Method, ordinaryRequestLogTarget(req), res.StatusCode, err)
		} else {
			log.Errorf("handle ordinary request: got error while flushing response back to client: method=%s target=%s status=%d error=%v", req.Method, ordinaryRequestLogTarget(req), res.StatusCode, err)
		}
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		closing = errClose
	}
	if p.forceDisableKeepAlive { // if http force close ,  just use only once
		conn.Close()
	}

	return closing
}

func ordinaryRequestLogTarget(req *http.Request) string {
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

func isExpectedDownstreamWriteError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) || errors.Is(err, context.Canceled) {
		return true
	}
	message := strings.ToLower(err.Error())
	for _, expected := range []string{
		"broken pipe",
		"connection reset by peer",
		"use of closed network connection",
		"an established connection was aborted by the software in your host machine",
		"forcibly closed by the remote host",
	} {
		if strings.Contains(message, expected) {
			return true
		}
	}
	return false
}

const downstreamDisconnectPollInterval = 100 * time.Millisecond

// watchHTTPDownstreamDisconnect cancels the request context when the client
// connection closes while the proxy is waiting for the upstream response.
// Peek observes the connection without consuming a pipelined request byte.
func watchHTTPDownstreamDisconnect(conn net.Conn, reader *bufio.Reader, cancelRequest context.CancelFunc) func() {
	if conn == nil || reader == nil {
		return func() {}
	}

	stop := make(chan struct{})
	done := make(chan struct{})
	var deadlineMu sync.Mutex

	go func() {
		defer close(done)

		for {
			select {
			case <-stop:
				return
			default:
			}

			deadlineMu.Lock()
			select {
			case <-stop:
				deadlineMu.Unlock()
				return
			default:
			}
			err := conn.SetReadDeadline(time.Now().Add(downstreamDisconnectPollInterval))
			deadlineMu.Unlock()
			if err != nil {
				cancelRequest()
				return
			}

			// Ask for one byte beyond the current buffer. This observes the
			// underlying connection while preserving pipelined request bytes for
			// the next proxy loop.
			peekSize := reader.Buffered() + 1
			if peekSize > reader.Size() {
				<-stop
				return
			}
			_, err = reader.Peek(peekSize)
			if err == nil {
				continue
			}

			select {
			case <-stop:
				return
			default:
			}
			if timeoutErr, ok := err.(net.Error); ok && timeoutErr.Timeout() {
				continue
			}
			if errors.Is(err, bufio.ErrBufferFull) {
				<-stop
				return
			}

			// EOF only means that the peer closed its request/write direction.
			// A half-closing client may still be waiting for the response, so FIN
			// alone is not evidence that the response has been abandoned. Hard
			// read errors such as connection reset still cancel the upstream work.
			if !errors.Is(err, io.EOF) {
				cancelRequest()
			}
			return
		}
	}()

	var stopOnce sync.Once
	return func() {
		stopOnce.Do(func() {
			close(stop)

			// Wake a blocked Peek. Read deadlines do not affect the response
			// write, and the deadline is cleared before feedback begins.
			deadlineMu.Lock()
			_ = conn.SetReadDeadline(time.Now())
			deadlineMu.Unlock()
			<-done

			deadlineMu.Lock()
			_ = conn.SetReadDeadline(time.Time{})
			deadlineMu.Unlock()
		})
	}
}

// TLSHandshake performs the client-facing TLS handshake of a MITM connection.
//
// upstreamHosts carries the target this connection is tunnelled to (CONNECT
// authority, SOCKS5 destination, LISTEN original destination). It is required
// for correctness: a client connecting to an IP literal never sends SNI
// (RFC 6066 section 3), so without the real target the generated certificate
// can only be minted for a guessed host and the client rejects it.
func (p *Proxy) TLSHandshake(ctx context.Context, conn net.Conn, serverUseH2 bool, upstreamHosts ...string) (net.Conn, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, p.limits.ClientHandshake)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, false, err
	}
	defer conn.SetDeadline(time.Time{})

	fallbackHost := ""
	fallbackTarget := ""
	for _, candidate := range upstreamHosts {
		trimmed := strings.TrimSpace(candidate)
		if host := utils.ExtractHost(trimmed); host != "" {
			fallbackHost = host
			// Keep the upstream port when supplied as host:port so features
			// that need the real target (e.g. fetching the genuine certificate
			// chain for CVE-2026-114015) dial the right endpoint.
			if parsedHost, parsedPort, parseErr := utils.ParseStringToHostPort(trimmed); parseErr == nil && parsedHost != "" && parsedPort > 0 {
				fallbackHost = parsedHost
				fallbackTarget = utils.HostPort(parsedHost, parsedPort)
			} else {
				fallbackTarget = host
			}
			break
		}
	}
	if fallbackTarget == "" {
		fallbackTarget = fallbackHost
	}

	peekConn, version, err := peekTLSVersion(conn) // !!!!!! should use peekdConn for handshake!!!
	if err != nil {
		return nil, false, utils.Errorf("peek tls conn from client falied: %v", err)
	}
	var newConn net.Conn
	var useH2 bool
	if version < tls.VersionTLS12 {
		config := p.mitm.ObsoleteTLS(fallbackHost, p.http2 && serverUseH2)
		config.GMSupport = &gmtls.GMSupport{WorkMode: gmtls.ModeAutoSwitch}
		tlsConn := gmtls.Server(peekConn, config)
		if tlsConn != nil {
			err := tlsConn.HandshakeContext(ctx)
			if err != nil {
				return nil, false, utils.Errorf("mitm recv tls conn from client, but handshake error: %v", err)
			}
			useH2 = tlsConn.ConnectionState().NegotiatedProtocol == "h2"
			newConn = tlsConn
		}
	} else {
		tlsConn := tls.Server(peekConn, p.mitm.TLSForHost(fallbackTarget, p.http2 && serverUseH2))
		if tlsConn != nil {
			err = tlsConn.HandshakeContext(ctx)
			if err != nil {
				return nil, false, utils.Errorf("mitm recv tls conn from client, but handshake error: %v", err)
			}
			useH2 = tlsConn.ConnectionState().NegotiatedProtocol == "h2"
			newConn = tlsConn
		}
	}
	return newConn, useH2, nil
}

func friendlyProxyError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "i/o timeout"):
		return fmt.Errorf("proxy timeout: %s", msg)
	case strings.Contains(msg, "proxyconnect tcp"), strings.Contains(msg, "proxy connect"):
		return fmt.Errorf("proxy connect failed: %s", msg)
	case strings.Contains(msg, "connection refused"):
		return fmt.Errorf("proxy refused connection: %s", msg)
	case strings.Contains(msg, "no such host"), strings.Contains(msg, "lookup"):
		return fmt.Errorf("proxy DNS lookup failed: %s", msg)
	default:
		return fmt.Errorf("proxy request failed: %s", msg)
	}
}
