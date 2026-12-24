// Copyright 2015 Google Inc. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package minimartian

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/minimartian/mitm"
	"github.com/yaklang/yaklang/common/netx"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/utils/sysproc"
)

var (
	errClose = errors.New("closing connection")
	noop     = Noop("martian")
)

func isCloseable(err error) bool {
	if err == nil {
		return false
	}

	if utils.IsErrorNetOpTimeout(err) {
		return true
	}

	switch {
	case err == io.EOF, errors.Is(err, io.ErrClosedPipe), errors.Is(err, errClose), errors.Is(err, io.ErrUnexpectedEOF):
		return true
	default:
		log.Debugf("Unhandled CONNECTION ERROR: %v", err.Error())
		return true
	}
}

// Proxy is an HTTP proxy with support for TLS MITM and customizable behavior.
type Proxy struct {
	dialer          func(time.Duration, string) (net.Conn, error)
	timeout         time.Duration
	mitm            *mitm.Config
	proxyURL        *url.URL
	conns           sync.WaitGroup
	connsMu         sync.Mutex // protects conns.Add/Wait from concurrent access
	closeCtx        context.Context
	cancelClose     context.CancelFunc
	http2           bool
	gmTLS           bool
	gmPrefer        bool
	gmTLSOnly       bool
	findProcessName bool
	reqmod          RequestModifier
	resmod          ResponseModifier

	// streamRecorder creates optional best-effort recorders for streaming
	// responses (e.g. SSE) to persist body chunks before EOF.
	streamRecorder HTTPStreamRecorderFactory

	// context cache
	ctxCacheLock     *sync.Mutex
	ctxCacheInitOnce *sync.Once
	ctxCache         *utils.Cache[*Context]

	// 限制用户名和密码
	proxyUsername string
	proxyPassword string

	// lowhttp config
	lowhttpConfig   []lowhttp.LowhttpOpt
	proxyUrlStrings []string
	// proxyBypassExact contains hosts that must bypass downstream proxies even when a default proxy is set.
	// The key is a normalized host (lowercase, no surrounding spaces).
	proxyBypassExact          map[string]struct{}
	proxyExactRoutes          map[string][]string
	proxyWildcardRoutes       []compiledProxyRoute
	proxyBypassWildcardRoutes []compiledProxyBypassRoute

	maxContentLength int
	maxReadWaitTime  time.Duration

	h2Cache sync.Map

	forceDisableKeepAlive bool
	disableSystemProxy    bool

	// connection pool for remote server connections
	connPool           *lowhttp.LowHttpConnPool
	strongHostConnPool *lowhttp.LowHttpConnPool
	limits             ConnectionLimits
	upstreamLimiter    *netx.TCPConnectionLimiter

	extraIncomingConnCh chan *WrapperedConn

	// SNI resolver function
	sniResolver func(host string) *string

	// disableBuiltinPage disables the built-in error/proxy page (navtab/template.html).
	// When true, proxy errors return plain 502 responses instead of branded HTML pages.
	disableBuiltinPage bool
}

func (p *Proxy) MergeExtraIncomingConnectionChannel(ctx context.Context, ch chan *WrapperedConn) {
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case conn, ok := <-ch:
				if !ok {
					return
				}
				select {
				case p.extraIncomingConnCh <- conn:
				case <-ctx.Done():
					if conn != nil && conn.Conn != nil {
						_ = conn.Close()
					}
					return
				}
			}
		}
	}()
}

// MergeExtraIncomingConnectionChannelLegacy 兼容旧版本的 net.Conn channel
// 自动将 net.Conn 包装为 wrapperedConn
func (p *Proxy) MergeExtraIncomingConnectionChannelLegacy(ctx context.Context, ch chan net.Conn) {
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case conn, ok := <-ch:
				if !ok {
					return
				}
				wrapped := NewWrapperedConn(conn, false, nil)
				select {
				case p.extraIncomingConnCh <- wrapped:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
}

type compiledProxyRoute struct {
	pattern string
	matcher *ProxyHostMatcher
	proxies []string
}

type compiledProxyBypassRoute struct {
	pattern string
	matcher *ProxyHostMatcher
}

func (p *Proxy) saveCache(r *http.Request, ctx *Context) {
	if p == nil {
		return
	}
	p.ctxCacheLock.Lock()
	defer p.ctxCacheLock.Unlock()
	key := fmt.Sprintf("%p", r)
	if p.ctxCache == nil {
		p.ctxCacheInitOnce.Do(func() {
			p.ctxCache = utils.NewTTLCache[*Context](5 * time.Minute)
		})
	}
	p.ctxCache.Set(key, ctx)
}

func (p *Proxy) getCacheContext(r *http.Request) (*Context, bool) {
	if p == nil || p.ctxCache == nil {
		return nil, false
	}
	key := fmt.Sprintf("%p", r)
	ins, ok := p.ctxCache.Get(key)
	if !ok {
		return nil, false
	}
	return ins, true
}

func (p *Proxy) deleteCache(req *http.Request) {
	if p == nil || p.ctxCache == nil {
		return
	}
	key := fmt.Sprintf("%p", req)
	p.ctxCache.Remove(key)
}

// NewProxy returns a new HTTP proxy.
func NewProxy() *Proxy {
	closeCtx, cancelClose := context.WithCancel(context.Background())
	proxy := &Proxy{
		timeout:             5 * time.Minute,
		closeCtx:            closeCtx,
		cancelClose:         cancelClose,
		reqmod:              noop,
		resmod:              noop,
		ctxCacheInitOnce:    new(sync.Once),
		ctxCacheLock:        new(sync.Mutex),
		ctxCache:            utils.NewTTLCache[*Context](5 * time.Minute),
		proxyBypassExact:    make(map[string]struct{}),
		proxyExactRoutes:    make(map[string][]string),
		extraIncomingConnCh: make(chan *WrapperedConn),
	}
	proxy.SetConnectionLimits(ConnectionLimits{})
	return proxy
}

// SetDialer sets the proxy dialer
func (p *Proxy) SetDialer(dialer func(time.Duration, string) (net.Conn, error)) {
	p.dialer = dialer
}

// SetTimeout sets the request timeout of the proxy.
func (p *Proxy) SetTimeout(timeout time.Duration) {
	p.timeout = timeout
}

// SetMITM sets the config to use for MITMing of CONNECT requests.
func (p *Proxy) SetMITM(config *mitm.Config) {
	p.mitm = config
	if config != nil {
		config.SetGenuineChainFetcher(p.fetchGenuineCertificateChain)
	}
}

func (p *Proxy) SetMaxContentLength(i int) {
	p.maxContentLength = i
}

func (p *Proxy) SetMaxReadWaitTime(t time.Duration) {
	p.maxReadWaitTime = t
}

func (p *Proxy) GetMaxContentLength() int {
	if p == nil || p.maxContentLength <= 0 {
		return 0
	}
	return p.maxContentLength
}

// SetH2 sets the switch to turn on HTTP2 support
func (p *Proxy) SetH2(enable bool) {
	p.http2 = enable
}

// SetAuth sets the username and password for proxy authentication.
func (p *Proxy) SetAuth(user, pass string) {
	p.proxyUsername = user
	p.proxyPassword = pass
}

// SetGMTLS sets the switch to turn on GM support
func (p *Proxy) SetGMTLS(enable bool) {
	p.gmTLS = enable
}

// SetGMPrefer sets the switch to prefer using GM style TLS
func (p *Proxy) SetGMPrefer(enable bool) {
	p.gmPrefer = enable
}

// SetGMOnly sets the switch to use ONLY GM TLS
func (p *Proxy) SetGMOnly(enable bool) {
	p.gmTLSOnly = enable
}

// SetHTTPForceClose sets proxy no-keepalive
func (p *Proxy) SetHTTPForceClose(enable bool) {
	p.forceDisableKeepAlive = enable
}

// SetDial sets the dial func used to establish a connection.
//func (p *Proxy) SetDialContext(dial func(context.Context, string, string) (net.Conn, error)) {
//	p.dial = func(ctx context.Context, a, b string) (net.Conn, error) {
//		c, e := dial(ctx, a, b)
//		nosigpipe.IgnoreSIGPIPE(c)
//		return c, e
//	}
//
//	if tr, ok := p.roundTripper.(*http.Transport); ok {
//		tr.DialContext = p.dial
//	}
//}

// SetLowhttpConfig sets the lowhttp config
func (p *Proxy) SetLowhttpConfig(config []lowhttp.LowhttpOpt) {
	p.lowhttpConfig = config
}

// SetSNIResolver sets the SNI resolver function
func (p *Proxy) SetSNIResolver(resolver func(host string) *string) {
	p.sniResolver = resolver
}

// SetDownstreamProxyConfig updates the proxy routing configuration.
func (p *Proxy) SetDownstreamProxyConfig(defaultProxies []string, routeMap map[string][]string) {
	if len(defaultProxies) == 0 {
		p.proxyUrlStrings = nil
	} else {
		p.proxyUrlStrings = append([]string(nil), defaultProxies...)
	}

	if p.proxyBypassExact == nil {
		p.proxyBypassExact = make(map[string]struct{})
	}
	for k := range p.proxyBypassExact {
		delete(p.proxyBypassExact, k)
	}
	p.proxyBypassWildcardRoutes = nil

	if p.proxyExactRoutes == nil {
		p.proxyExactRoutes = make(map[string][]string)
	}
	for k := range p.proxyExactRoutes {
		delete(p.proxyExactRoutes, k)
	}
	p.proxyWildcardRoutes = nil

	if len(routeMap) == 0 {
		return
	}

	type wildcardEntry struct {
		pattern string
		matcher *ProxyHostMatcher
		proxies []string
	}
	var wildcardRoutes []wildcardEntry

	type wildcardBypassEntry struct {
		pattern string
		matcher *ProxyHostMatcher
	}
	var wildcardBypassRoutes []wildcardBypassEntry

	for pattern, proxies := range routeMap {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}
		isBypass := false
		compiledPattern := pattern
		if strings.HasPrefix(compiledPattern, "!") {
			isBypass = true
			compiledPattern = strings.TrimSpace(strings.TrimPrefix(compiledPattern, "!"))
			if compiledPattern == "" {
				continue
			}
		}

		lowerPattern := strings.ToLower(compiledPattern)

		isWildcard := strings.Contains(compiledPattern, "*") || strings.HasPrefix(compiledPattern, ".")
		if isBypass {
			if !isWildcard {
				p.proxyBypassExact[lowerPattern] = struct{}{}
				continue
			}
			matcher := NewProxyHostMatcher([]string{compiledPattern})
			if matcher == nil {
				continue
			}
			wildcardBypassRoutes = append(wildcardBypassRoutes, wildcardBypassEntry{
				pattern: compiledPattern,
				matcher: matcher,
			})
			continue
		}

		proxies = utils.StringArrayFilterEmpty(proxies)
		if len(proxies) == 0 {
			continue
		}
		proxyCopy := append([]string(nil), proxies...)

		if !isWildcard {
			p.proxyExactRoutes[lowerPattern] = proxyCopy
			continue
		}

		matcher := NewProxyHostMatcher([]string{compiledPattern})
		if matcher == nil {
			continue
		}
		wildcardRoutes = append(wildcardRoutes, wildcardEntry{
			pattern: compiledPattern,
			matcher: matcher,
			proxies: proxyCopy,
		})
	}

	if len(wildcardBypassRoutes) > 0 {
		sort.SliceStable(wildcardBypassRoutes, func(i, j int) bool {
			if wildcardBypassRoutes[i].pattern == wildcardBypassRoutes[j].pattern {
				return i < j
			}
			return wildcardBypassRoutes[i].pattern < wildcardBypassRoutes[j].pattern
		})
		for _, route := range wildcardBypassRoutes {
			p.proxyBypassWildcardRoutes = append(p.proxyBypassWildcardRoutes, compiledProxyBypassRoute{
				pattern: route.pattern,
				matcher: route.matcher,
			})
		}
	}

	if len(wildcardRoutes) > 0 {
		sort.SliceStable(wildcardRoutes, func(i, j int) bool {
			if wildcardRoutes[i].pattern == wildcardRoutes[j].pattern {
				return i < j
			}
			return wildcardRoutes[i].pattern < wildcardRoutes[j].pattern
		})
		for _, route := range wildcardRoutes {
			p.proxyWildcardRoutes = append(p.proxyWildcardRoutes, compiledProxyRoute{
				pattern: route.pattern,
				matcher: route.matcher,
				proxies: route.proxies,
			})
		}
	}
}

func (p *Proxy) selectProxiesForHost(host string) []string {
	if p == nil {
		return nil
	}
	normalized := strings.ToLower(strings.TrimSpace(host))
	if normalized != "" {
		if p.isDownstreamProxyBypassedForHost(normalized) {
			return nil
		}

		if proxies, ok := p.proxyExactRoutes[normalized]; ok && len(proxies) > 0 {
			return proxies
		}
		for _, route := range p.proxyWildcardRoutes {
			if route.matcher != nil && route.matcher.Match(normalized) {
				return route.proxies
			}
		}
	}
	if len(p.proxyUrlStrings) > 0 {
		return p.proxyUrlStrings
	}
	return nil
}

func (p *Proxy) isDownstreamProxyBypassedForHost(host string) bool {
	if p == nil {
		return false
	}
	normalized := strings.ToLower(strings.TrimSpace(host))
	if normalized == "" {
		return false
	}
	if _, ok := p.proxyBypassExact[normalized]; ok {
		return true
	}
	for _, route := range p.proxyBypassWildcardRoutes {
		if route.matcher != nil && route.matcher.Match(normalized) {
			return true
		}
	}
	return false
}

func (p *Proxy) SetFindProcessName(b bool) {
	p.findProcessName = b
}

const sessionKeyProcessName = "__cached_process_name__"

// getProcessNameCached 获取进程名，优先从 session 缓存读取
func (p *Proxy) getProcessNameCached(session *Session, conn net.Conn) string {
	if cached, ok := session.Get(sessionKeyProcessName); ok {
		if name, ok := cached.(string); ok {
			return name
		}
	}

	_, name, err := sysproc.FindProcessNameByConn(conn)
	if err != nil {
		log.Errorf("mitm: conn[%s->%s] failed to get process name: %v",
			conn.LocalAddr(), conn.RemoteAddr(), err)
		return ""
	}

	session.Set(sessionKeyProcessName, name)
	return name
}

func (p *Proxy) SetDisableSystemProxy(b bool) {
	p.disableSystemProxy = b
}

func (p *Proxy) SetDisableBuiltinPage(b bool) {
	p.disableBuiltinPage = b
}

// SetConnPool sets the connection pool for remote server connections
func (p *Proxy) SetConnPool(pool *lowhttp.LowHttpConnPool) {
	p.connPool = pool
}

func (p *Proxy) SetStrongHostConnPool(pool *lowhttp.LowHttpConnPool) {
	p.strongHostConnPool = pool
}

// Close stops accepting connections and cancels active client sessions.
func (p *Proxy) Close() {
	log.Infof("mitm: closing down proxy")

	p.cancelClose()

	log.Infof("mitm: waiting for connections to close")
	p.connsMu.Lock()
	p.connsMu.Unlock()
	p.conns.Wait()
	log.Infof("mitm: all connections closed")

	// Clean up connection pool if it exists
	if p.connPool != nil {
		log.Infof("mitm: clearing connection pool")
		p.connPool.Clear()
		log.Infof("mitm: connection pool cleared")
	}

	if p.strongHostConnPool != nil {
		log.Infof("mitm: clearing strong host connection pool")
		p.strongHostConnPool.Clear()
		log.Infof("mitm: strong host connection pool cleared")
	}
}

// Closing returns whether the proxy is in the closing state.
func (p *Proxy) Closing() bool {
	return p.closeCtx.Err() != nil
}

// SetRequestModifier sets the request modifier.
func (p *Proxy) SetRequestModifier(reqmod RequestModifier) {
	if reqmod == nil {
		reqmod = noop
	}

	p.reqmod = reqmod
}

// SetResponseModifier sets the response modifier.
func (p *Proxy) SetResponseModifier(resmod ResponseModifier) {
	if resmod == nil {
		resmod = noop
	}

	p.resmod = resmod
}

// SetHTTPStreamRecorderFactory configures an optional best-effort recorder for
// streaming responses such as SSE. A nil factory disables stream recording.
func (p *Proxy) SetHTTPStreamRecorderFactory(factory HTTPStreamRecorderFactory) {
	p.streamRecorder = factory
}
