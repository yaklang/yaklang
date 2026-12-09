package netx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/consts"

	"github.com/yaklang/yaklang/common/gmsm/gmtls"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
)

var currentCPS atomic.Int64
var lastCPS atomic.Int64

func GetDialxCPS() int64 {
	return lastCPS.Load()
}

func init() {
	go func() {
		rpsTick := time.NewTicker(1 * time.Second)
		for {
			select {
			case <-rpsTick.C:
				lastCPS.Store(currentCPS.Load())
				currentCPS.Store(0)
			}
		}
	}()
}

// candidateAddrs resolves every address through the configured resolver,
// preserving hosts overrides, DNS policy and callbacks. A literal IP bypasses DNS.
func candidateAddrs(ctx context.Context, host string, config *dialXConfig) []string {
	if net.ParseIP(utils.FixForParseIP(host)) != nil {
		return []string{host}
	}
	return lookupAllWithContext(ctx, host, config.DNSOpts...)
}

func dialOneTCP(ctx context.Context, dialTarget string, timeout time.Duration, config *dialXConfig, localAddr *net.TCPAddr) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var release func()
	if config.tcpLimiter != nil {
		var err error
		release, err = config.tcpLimiter.reserveSocket(config.limitTarget)
		if err != nil {
			return nil, err
		}
	}
	dial := func() (net.Conn, error) {
		var conn net.Conn
		var err error
		if ctxErr := ctx.Err(); ctxErr != nil {
			err = ctxErr
		} else if config.Dialer != nil {
			conn, err = config.Dialer(timeout, dialTarget)
		} else {
			dialer := net.Dialer{Timeout: timeout}
			if localAddr != nil {
				dialer.LocalAddr = localAddr
			}
			conn, err = dialer.DialContext(ctx, "tcp", dialTarget)
		}
		if err == nil && conn != nil {
			if release != nil {
				conn = &countedTCPConn{Conn: conn, release: release}
			}
			return conn, nil
		}
		if conn != nil {
			_ = conn.Close()
		}
		if release != nil {
			release()
		}
		if err == nil {
			err = errors.New("dial returned a nil connection")
		}
		return nil, err
	}
	if config.Dialer == nil || ctx.Done() == nil {
		return dial()
	}

	// Legacy callbacks cannot be interrupted. Keep their socket reservation
	// owned by the callback until it returns, and close any late connection.
	type result struct {
		conn net.Conn
		err  error
	}
	results := make(chan result)
	go func() {
		conn, err := dial()
		select {
		case results <- result{conn, err}:
		case <-ctx.Done():
			if conn != nil {
				_ = conn.Close()
			}
		}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-results:
		if err := ctx.Err(); err != nil {
			if res.conn != nil {
				_ = res.conn.Close()
			}
			return nil, err
		}
		return res.conn, res.err
	}
}

// interleaveTCPAddrs preserves each family's order while giving the other
// family the second attempt, rather than waiting behind several blackholes.
func interleaveTCPAddrs(ips []string) []string {
	if len(ips) < 2 {
		return ips
	}
	isV4 := func(ip string) bool { return net.ParseIP(utils.FixForParseIP(ip)).To4() != nil }
	firstV4 := isV4(ips[0])
	var first, other []string
	for _, ip := range ips {
		if isV4(ip) == firstV4 {
			first = append(first, ip)
		} else {
			other = append(other, ip)
		}
	}
	out := make([]string, 0, len(ips))
	for i := 0; i < len(first) || i < len(other); i++ {
		if i < len(first) {
			out = append(out, first[i])
		}
		if i < len(other) {
			out = append(out, other[i])
		}
	}
	return out
}

// dialTCPAddrs dials resolved addresses. One address keeps the caller's timeout,
// including a zero timeout (wait until the context ends). Several addresses use
// a 250ms head-start. Return the first success immediately, cancel other dials,
// and close any connection a legacy custom dialer returns after cancellation.
func dialTCPAddrs(ctx context.Context, ips []string, port string, config *dialXConfig, localAddr *net.TCPAddr) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, utils.Error("no address to dial")
	}
	if len(ips) == 1 {
		return dialOneTCP(ctx, utils.HostPort(ips[0], port), config.Timeout, config, localAddr)
	}
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	addresses := interleaveTCPAddrs(ips)
	if limit := config.tcpLimiter; limit != nil && (limit.total == 1 || limit.perTarget == 1) {
		// With one available socket per dial, share the remaining deadline
		// across sequential addresses so a slow address cannot hide another
		// address that would have won the normal parallel dial.
		deadline, _ := dialCtx.Deadline()
		var errs error
		for i, ip := range addresses {
			attemptTimeout := time.Until(deadline) / time.Duration(len(addresses)-i)
			attemptCtx, stopAttempt := context.WithTimeout(dialCtx, attemptTimeout)
			conn, err := dialOneTCP(attemptCtx, utils.HostPort(ip, port), attemptTimeout, config, localAddr)
			stopAttempt()
			if conn != nil || IsTCPConnectionLimit(err) {
				return conn, err
			}
			if err := dialCtx.Err(); err != nil {
				return nil, err
			}
			errs = utils.JoinErrors(errs, err)
		}
		return nil, errs
	}

	type dialResult struct {
		conn net.Conn
		err  error
	}
	// An unbuffered handoff transfers connection ownership to exactly one
	// receiver. Once it returns, cancellation makes every late dial close its
	// own connection; the caller never waits for an uninterruptible dialer.
	ch := make(chan dialResult)
	for i, ip := range addresses {
		delay := time.Duration(i) * 250 * time.Millisecond
		go func(ip string) {
			if delay > 0 {
				timer := time.NewTimer(delay)
				defer timer.Stop()
				select {
				case <-dialCtx.Done():
					return
				case <-timer.C:
				}
			}
			conn, err := dialOneTCP(dialCtx, utils.HostPort(ip, port), timeout, config, localAddr)
			select {
			case ch <- dialResult{conn: conn, err: err}:
			case <-dialCtx.Done():
				if conn != nil {
					_ = conn.Close()
				}
			}
		}(ip)
	}

	var errs error
	for pending := len(ips); pending > 0; pending-- {
		select {
		case <-dialCtx.Done():
			return nil, dialCtx.Err()
		case r := <-ch:
			if r.conn != nil {
				return r.conn, nil
			}
			errs = utils.JoinErrors(errs, r.err)
		}
	}
	return nil, errs
}

// dialPlainTCPConnWithRetry just handle plain tcp connection
// no tls here, but proxy here
func dialPlainTCPConnWithRetry(target string, config *dialXConfig) (retConn net.Conn, err error) {
	ctx := config.Context
	if ctx == nil {
		ctx = context.Background()
	}
	waitRetry := func(delay time.Duration) error {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	}
	defer func() {
		if retConn != nil {
			currentCPS.Add(1)
		}
	}()

	var startTCP = time.Now()
	defer func() {
		if retConn != nil {
			config.TraceInfo.SetTCPDuration(time.Since(startTCP))
		}
	}()

	var retryMax int64 = 3
	if config.EnableTimeoutRetry {
		retryMax = config.TimeoutRetryMax
	}

	var timeoutRetries, refusedRetries int64

	minWait, maxWait := config.TimeoutRetryMinWait, config.TimeoutRetryMaxWait
	if minWait > maxWait {
		minWait, maxWait = maxWait, minWait
	}

RETRY:
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// handle plain
	// not need to upgrade
	var conn net.Conn

	if len(config.Proxy) == 0 && config.EnableSystemProxyFromEnv && FixProxy(GetProxyFromEnv()) != "" {
		config.Proxy = append(config.Proxy, FixProxy(GetProxyFromEnv()))
	}

	DnsConfig := NewDefaultReliableDNSConfig()
	for _, o := range config.DNSOpts {
		o(DnsConfig)
	}

	if DnsConfig.DisabledDomain != nil {
		host, _, err := utils.ParseStringToHostPort(target)
		if err == nil && DnsConfig.DisabledDomain.Contains(host) {
			return nil, utils.Errorf("disallow domain %v by config(check your yakit system/network config)", target)
		}
	}

	if len(config.Proxy) <= 0 || config.ForceDisableProxy {
		if len(config.Proxy) == 0 && !config.ForceDisableProxy && config.ForceProxy {
			return nil, utils.Errorf("force proxy but no proxy available for target: %v", target)
		}

		if config.Debug {
			log.Infof("dial %s without proxy", target)
		}
		host, port, err := utils.ParseStringToHostPort(target)
		if err != nil {
			return nil, utils.Errorf("invalid target %#v, cannot find host:port", target)
		}

		// Resolve hostname to every address. A blackholed family (broken IPv6
		// with a working IPv4, or the reverse) must not be the only attempt.
		ips := candidateAddrs(ctx, host, config)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		allowed := make([]string, 0, len(ips))
		for _, ip := range ips {
			if ip == "" {
				continue
			}
			if config.DisallowAddress != nil && config.DisallowAddress.Contains(ip) {
				continue
			}
			allowed = append(allowed, ip)
		}
		if len(allowed) == 0 {
			if len(ips) == 0 {
				return nil, utils.Errorf("cannot resolve %v", target)
			}
			return nil, utils.Errorf("disallow address %v by config(check your yakit system/network config)", ips[0])
		}

		// Handle strong host mode: bind to specific local IP address
		var localAddr *net.TCPAddr
		if config.StrongHostMode && config.StrongLocalAddrIP != "" {
			// Validate that StrongLocalAddrIP is actually an IP address
			localIP := net.ParseIP(utils.FixForParseIP(config.StrongLocalAddrIP))
			if localIP == nil {
				log.Warnf("strong host mode: StrongLocalAddrIP '%s' is not a valid IP address, ignoring", config.StrongLocalAddrIP)
			} else {
				localAddr = &net.TCPAddr{
					IP:   localIP,
					Port: 0, // Let system choose port
				}
				if config.Debug {
					log.Debugf("strong host mode: binding to local address %s", localAddr.String())
				}
			}
		}

		// Use TCPLocalAddr if explicitly set (takes precedence over strong host mode)
		if config.TCPLocalAddr != nil {
			localAddr = config.TCPLocalAddr
			if config.Debug {
				log.Debugf("using explicit TCPLocalAddr: %s", localAddr.String())
			}
		}

		conn, err = dialTCPAddrs(ctx, allowed, fmt.Sprint(port), config, localAddr)
		if err != nil {
			if config.Debug {
				log.Errorf("dial %s failed: %v", target, err)
			}

			if config.StrongHostMode && config.StrongLocalAddrIP != "" {
				log.Infof("strong host mode dial failed target [%s] |strong host [%s] |failed reason [%s]", target, localAddr, err.Error())
			}

			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			var opError *net.OpError
			if errors.As(err, &opError) {
				if opError.Timeout() && config.EnableTimeoutRetry && timeoutRetries < retryMax {
					if err := waitRetry(utils.JitterBackoff(minWait, maxWait, int(timeoutRetries))); err != nil {
						return nil, err
					}
					timeoutRetries++
					goto RETRY
				}
				if strings.Contains(opError.Error(), "refused") && refusedRetries < retryMax {
					if err := waitRetry(utils.JitterBackoff(minWait, maxWait, int(refusedRetries))); err != nil {
						return nil, err
					}
					refusedRetries++
					goto RETRY
				}
			}
			return nil, err
		}
		return conn, nil
	}

	var errs error
	proxyTarget := target
	if config.ResolveBeforeProxy {
		host, port, splitErr := net.SplitHostPort(target)
		if splitErr != nil {
			return nil, splitErr
		}
		if net.ParseIP(host) == nil {
			ip := lookupFirstWithContext(ctx, host, config.DNSOpts...)
			if ip == "" {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				return nil, fmt.Errorf("cannot resolve proxy target %q locally", host)
			}
			if config.DisallowAddress != nil && config.DisallowAddress.Contains(ip) {
				return nil, fmt.Errorf("disallow address %q by config", ip)
			}
			proxyTarget = net.JoinHostPort(ip, port)
		}
	}
	for _, proxy := range config.Proxy {
		conn, err := connectForceProxy(ctx, proxyTarget, proxy, config)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if IsTCPConnectionLimit(err) {
				return nil, err
			}
			log.Errorf("proxy conn failed: %s", err)
			var opError *net.OpError
			if errors.As(err, &opError) && opError.Timeout() && config.EnableTimeoutRetry && timeoutRetries < retryMax {
				if err := waitRetry(utils.JitterBackoff(minWait, maxWait, int(timeoutRetries))); err != nil {
					return nil, err
				}
				timeoutRetries++
				goto RETRY
			}
			errs = utils.JoinErrors(errs, err)
			continue
		}
		return conn, nil
	}
	return nil, utils.Wrapf(errs, "connect: %v failed: no proxy available (in %v)", target, config.Proxy)
}

/*
DialX is netx dial with more options

Proxy is a list of proxy servers, if empty, no proxy will be used, otherwise retry with each proxy until success (no redirect)
*/
func DialX(target string, opt ...DialXOption) (net.Conn, error) {
	config := &dialXConfig{
		Timeout:             10 * time.Second,
		TLSTimeout:          5 * time.Second,
		EnableTimeoutRetry:  false,
		TimeoutRetryMax:     3,
		TimeoutRetryMinWait: 100 * time.Millisecond,
		TimeoutRetryMaxWait: 500 * time.Millisecond,
		DisallowAddress:     utils.NewHostsFilter(),
		TLSNextProto:        []string{"http/1.1"},
	}

	// default init
	defaultDialXOptionsMutex.Lock()
	for _, o := range defaultDialXOptions {
		o(config)
	}
	defaultDialXOptionsMutex.Unlock()

	// user init
	for _, o := range opt {
		o(config)
	}

	if config.Context != nil {
		if err := config.Context.Err(); err != nil {
			return nil, err
		}
		if config.Timeout > 0 {
			ctx, cancel := context.WithTimeout(config.Context, config.Timeout)
			defer cancel()
			config.Context = ctx
		}
	}
	if config.tcpLimiter != nil && config.limitTarget == "" {
		config.limitTarget = TCPConnectionTarget(target)
		release, err := config.tcpLimiter.reserve(&config.tcpLimiter.dials, config.limitTarget)
		if err != nil {
			return nil, err
		}
		defer release()
	}

	startDialConn := time.Now() // dial all time
	defer func() {
		if config.TraceInfo != nil {
			config.TraceInfo.SetTotalDuration(time.Since(startDialConn))
		}
	}()

	clientHelloSpec := config.ClientHelloSpec
	var clientHelloProfile *ClientHelloProfile
	if clientHelloSpec == nil && config.TLSFingerprint != "" {
		var err error
		clientHelloProfile, err = GetClientHelloProfile(config.TLSFingerprint)
		if err != nil {
			return nil, err
		}
	}
	useTls := config.EnableTLS || config.GMTLSSupport

	if !useTls {
		if config.Debug {
			log.Infof("dial %s without tls", target)
		}
		return dialPlainTCPConnWithRetry(target, config)
	}

	// Enable TLS as default
	strategies := []TLSStrategy{TLS_Strategy_Ordinary}
	if config.GMTLSSupport {
		if config.GMTLSOnly {
			strategies = []TLSStrategy{TLS_Strategy_GMDail, TLS_Strategy_Ordinary}
		} else if config.GMTLSPrefer {
			strategies = []TLSStrategy{TLS_Strategy_GMDail, TLS_Strategy_Ordinary}
		} else {
			strategies = []TLSStrategy{TLS_Strategy_Ordinary, TLS_Strategy_GMDail}
		}
	}

	sni := utils.ExtractHost(target)

	minVer, maxVer := consts.GetGlobalTLSVersion()
	var tlsConfig = &gmtls.Config{
		ServerName:         sni,
		MinVersion:         minVer, // nolint[:staticcheck]
		MaxVersion:         maxVer,
		InsecureSkipVerify: true,
		Renegotiation:      gmtls.RenegotiateFreelyAsClient,
	}
	if config.ShouldOverrideTLSConfig {
		tlsConfig = config.TLSConfig
		if tlsConfig.ServerName == "" { // sni is empty , default sni require not empty
			tlsConfig.ServerName = sni
		}
	}
	if config.ShouldOverrideSNI {
		tlsConfig.ServerName = config.SNI
		// Also update sni variable so it's passed correctly to UpgradeToTLSConnectionWithTimeout
		sni = config.SNI
	}

	tlsTimeout := 10 * time.Second
	if config.TLSTimeout > 0 {
		tlsTimeout = config.TLSTimeout
	}

	errs := make([]error, 0, len(strategies))
	for _, strategy := range strategies {
		tempTlsConfig := tlsConfig.Clone()
		if config.Debug {
			log.Infof("dial %v with tls strategy: %v, SNI: %s", target, strategy, tempTlsConfig.ServerName)
		}
		var tlsConn net.Conn
		var tlsErr error
		var tlsHandshakeDur time.Duration

		switch strategy {
		case TLS_Strategy_Ordinary:
			tempTlsConfig.GMSupport = nil
			tlsConn, tlsHandshakeDur, tlsErr = dialTLSWithRetry(target, config, tempTlsConfig, sni, tlsTimeout, clientHelloSpec, clientHelloProfile, strategy)
		case TLS_Strategy_GMDail:
			if len(errs) > 0 {
				config.TraceInfo.AddTLSRetryTip("普通 TLS 失败，已尝试国密 TLS 兼容握手")
			} else {
				config.TraceInfo.AddTLSRetryTip("已尝试国密 TLS 兼容握手")
			}
			tlsConn, tlsHandshakeDur, tlsErr = dialTLSWithGMTLSCipherFallback(target, config, tempTlsConfig, sni, tlsTimeout)
		default:
			return nil, utils.Errorf("unknown tls strategy %v", strategy)
		}

		if tlsErr != nil {
			if config.Context != nil && config.Context.Err() != nil {
				return nil, config.Context.Err()
			}
			if IsTCPConnectionLimit(tlsErr) {
				return nil, tlsErr
			}
			errs = append(errs, tlsErr)
			continue
		}
		config.TraceInfo.SetTLSHandshakeDuration(tlsHandshakeDur)
		return tlsConn, nil
	}
	if len(errs) > 0 {
		lastErr := errs[len(errs)-1]
		displayErr := lastErr
		retrySummary := ""
		tlsReason := ""
		tlsSuggestion := ""
		var retryErr *tlsRetryError
		if errors.As(lastErr, &retryErr) {
			if retryErr.LastError() != nil {
				displayErr = retryErr.LastError()
			}
			tlsReason = retryErr.Reason()
			retrySummary = retryErr.RetrySummary()
			tlsSuggestion = retryErr.suggestion
		}
		_, reasonCN, suggestion := getFriendlyTLSError(displayErr)
		if tlsReason != "" {
			reasonCN = tlsReason
		}
		if tlsSuggestion != "" {
			suggestion = "建议: " + tlsSuggestion
		}
		errLines := []string{fmt.Sprintf("TLS连接失败(%s): %s", target, reasonCN)}
		if displayErr != nil {
			errLines = append(errLines, fmt.Sprintf("原始错误: %v", displayErr))
		}
		if retrySummary != "" {
			errLines = append(errLines, fmt.Sprintf("TLS重试: %s", retrySummary))
		}
		if suggestion != "" {
			errLines = append(errLines, suggestion)
		}
		return nil, utils.Error(strings.Join(errLines, "\n"))
	}
	return nil, utils.Error("unknown tls strategy error, BUG here!")
}

// dialPlainUdpConn get abstract udp conn, with global netx config (disallow address, etc).
// A caller context bounds DNS and the dial. Direct UDP has no handshake, so a
// cancelled context must be checked before DialUDP returns a connected socket.
func dialPlainUdpConn(target string, config *dialXConfig) (udpConn *net.UDPConn, remoteAddr *net.UDPAddr, err error) {
	ctx := context.Background()
	if config != nil && config.Context != nil {
		ctx = config.Context
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	host, port, err := utils.ParseStringToHostPort(target)
	if err != nil {
		return nil, nil, utils.Errorf("invalid target %#v, cannot find host:port", target)
	}

	host = utils.FixForParseIP(host)
	ipIns := net.ParseIP(host)
	if ipIns == nil {
		host = lookupFirstWithContext(ctx, host, config.DNSOpts...)
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if ipIns = net.ParseIP(host); ipIns == nil {
			return nil, nil, utils.Errorf("cannot resolve %v", target)
		}
	}

	// handle ip address
	if config.DisallowAddress != nil {
		if config.DisallowAddress.Contains(host) {
			return nil, nil, utils.Errorf("disallow address %v by config(check your yakit system/network config)", host)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	remoteAddr = &net.UDPAddr{
		IP:   ipIns,
		Port: port,
	}

	if config.JustListen {
		udpConn, err = net.ListenUDP("udp", config.LocalAddr)
		return
	}

	var timeout time.Duration
	if config.Timeout > 0 {
		timeout = config.Timeout
	}
	conn, err := (&net.Dialer{Timeout: timeout, LocalAddr: config.LocalAddr}).DialContext(ctx, "udp", remoteAddr.String())
	if err != nil {
		return nil, remoteAddr, err
	}
	udpConn, _ = conn.(*net.UDPConn)
	if udpConn == nil {
		_ = conn.Close()
		return nil, remoteAddr, utils.Errorf("udp dial returned %T", conn)
	}
	return udpConn, remoteAddr, nil
}

func DialUdpX(target string, opt ...DialXOption) (*net.UDPConn, *net.UDPAddr, error) {
	config := &dialXConfig{
		DisallowAddress: utils.NewHostsFilter(),
	}

	// default init
	defaultDialXOptionsMutex.Lock()
	for _, o := range defaultDialXOptions {
		o(config)
	}
	defaultDialXOptionsMutex.Unlock()

	// user init
	for _, o := range opt {
		o(config)
	}
	return dialPlainUdpConn(target, config)
}

func getFriendlyTLSError(err error) (en, cn, suggestion string) {
	if err == nil {
		return "Unknown Error", "未知错误", ""
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "EOF"), strings.Contains(msg, "unexpected EOF"):
		return "Connection Closed by Remote", "连接被远程关闭(目标服务器主动断开连接)",
			"建议: 1.检查目标是否支持HTTPS 2.尝试切换TLS指纹 3.检查是否与其他代理软件冲突: 如Clash/V2Ray开启了TUN或Fake-IP模式请尝试关闭"
	case strings.Contains(msg, "permission denied"):
		return "Permission Denied", "连接被系统拒绝(权限不足或被防火墙拦截)",
			"建议: 1.检查防火墙设置 2.尝试以管理员权限运行 3.国产系统(如银河麒麟)请检查「安全中心」-「网络保护」-「应用程序联网」是否拦截了本程序"
	case strings.Contains(msg, "connection refused"):
		return "Connection Refused", "目标服务器拒绝连接(端口未开放或服务未启动)",
			"建议: 1.确认目标端口正确 2.确认目标服务已启动"
	case strings.Contains(msg, "connection reset"):
		return "Connection Reset", "连接被重置(可能被防火墙或安全设备拦截)",
			"建议: 1.尝试切换TLS指纹 2.检查是否被WAF拦截 3.尝试使用代理"
	case strings.Contains(msg, "i/o timeout"), strings.Contains(msg, "deadline exceeded"):
		return "Connection Timeout", "连接超时(网络不通或目标无响应)",
			"建议: 1.检查网络连接 2.确认目标可达 3.尝试增加超时时间"
	case strings.Contains(msg, "no such host"):
		return "DNS Lookup Failed", "域名解析失败(DNS无法解析该域名)",
			"建议: 1.检查域名拼写 2.尝试更换DNS服务器 3.检查网络连接"
	case strings.Contains(msg, "certificate"), strings.Contains(msg, "x509"):
		return "Certificate Verify Failed", "证书验证失败",
			"建议: 1.目标使用自签名证书属正常现象 2.如目标为国密站点可尝试开启「国密TLS」"
	case strings.Contains(msg, "handshake failure"):
		return "TLS Handshake Failed", "TLS握手失败(协议不兼容)",
			"建议: 1.尝试切换TLS指纹 2.如目标为国密站点可尝试开启「国密TLS」 3.检查TLS版本兼容性"
	case strings.Contains(msg, "network is unreachable"):
		return "Network Unreachable", "网络不可达",
			"建议: 1.检查网络连接 2.检查路由配置"
	case strings.Contains(msg, "no route to host"):
		return "No Route to Host", "无法路由到目标主机",
			"建议: 1.检查目标IP是否正确 2.检查网络和路由配置"
	case strings.Contains(msg, "protocol version"):
		return "TLS Version Mismatch", "TLS协议版本不兼容",
			"建议: 1.尝试切换TLS指纹 2.如目标为国密站点可尝试开启「国密TLS」"
	case strings.Contains(msg, "closed"):
		return "Connection Closed", "连接已关闭",
			"建议: 1.尝试切换TLS指纹 2.检查是否与其他代理软件冲突: 如Clash/V2Ray开启了TUN或Fake-IP模式请尝试关闭"
	default:
		return "Connection Failed", "连接失败",
			"建议: 1.尝试切换TLS指纹 2.检查网络连接"
	}
}
