package netx

import (
	"context"
	"crypto/tls"
	"net"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/consts"

	"github.com/yaklang/yaklang/common/gmsm/gmtls"
	utls "github.com/yaklang/yaklang/common/third_party/utls"
	"github.com/yaklang/yaklang/common/utils"
)

type DialXTraceInfo struct {
	durationMu sync.RWMutex
	// dial 耗时 (包括重试
	TotalTime time.Duration
	// tcp dial time
	TCPtime time.Duration
	// tls 握手耗时
	TLSHandshakeTime time.Duration
	// tls retry count
	TLSRetryCount int
	// tls retry tips
	TLSRetryTips []string
}

func NewDialXTraceInfo() *DialXTraceInfo {
	return &DialXTraceInfo{}
}

func (d *DialXTraceInfo) SetTLSHandshakeDuration(t time.Duration) {
	if d == nil {
		return
	}
	d.durationMu.Lock()
	d.TLSHandshakeTime = t
	d.durationMu.Unlock()
}

func (d *DialXTraceInfo) SetTotalDuration(t time.Duration) {
	if d == nil {
		return
	}
	d.durationMu.Lock()
	d.TotalTime = t
	d.durationMu.Unlock()
}

func (d *DialXTraceInfo) SetTCPDuration(t time.Duration) {
	if d == nil {
		return
	}
	d.durationMu.Lock()
	d.TCPtime = t
	d.durationMu.Unlock()
}

// Durations safely observes an in-flight dial when its caller is cancelled
// before the legacy/custom dialer returns.
func (d *DialXTraceInfo) Durations() (total, tcp, tlsHandshake time.Duration) {
	d.durationMu.RLock()
	defer d.durationMu.RUnlock()
	return d.TotalTime, d.TCPtime, d.TLSHandshakeTime
}

func (d *DialXTraceInfo) AddTLSRetryTip(tip string) {
	if d == nil || tip == "" {
		return
	}
	for _, exists := range d.TLSRetryTips {
		if exists == tip {
			return
		}
	}
	d.TLSRetryTips = append(d.TLSRetryTips, tip)
}

type dialXConfig struct {
	Context           context.Context
	Timeout           time.Duration
	tcpLimiter        *TCPConnectionLimiter
	limitTarget       string
	ForceDisableProxy bool
	// when empty proxy and EnableSystemProxyFromEnv(true),
	// fetch via getProxyFromEnv()
	EnableSystemProxyFromEnv bool
	ForceProxy               bool
	Proxy                    []string
	KeepAlive                time.Duration

	// EnableTLS is true, force to use TLS, auto upgrade
	EnableTLS               bool
	ShouldOverrideTLSConfig bool
	TLSConfig               *gmtls.Config
	//ShouldOverrideGMTLSConfig bool
	//GMTLSConfig               *gmtls.Config
	GMTLSSupport           bool
	GMTLSPrefer            bool
	GMTLSOnly              bool
	GMTLSDisableCompatMode bool // 关闭国密兼容模式；默认 false 表示兼容开启（四套 → ECC×2 → ECDHE×2）
	TLSTimeout             time.Duration
	ShouldOverrideSNI      bool // High priority (will overwrite TlsConfig)
	SNI                    string
	TLSNextProto           []string

	// Retry
	EnableTimeoutRetry  bool
	TimeoutRetryMax     int64
	TimeoutRetryMinWait time.Duration
	TimeoutRetryMaxWait time.Duration

	DNSOpts []DNSOption
	// ResolveBeforeProxy resolves the destination locally before a proxy CONNECT.
	// The default leaves domain names intact for server-side DNS (including socks://).
	ResolveBeforeProxy bool

	Debug bool

	// DisallowAddress
	DisallowAddress *utils.HostsFilter

	// ClientHelloSpec
	ClientHelloSpec *utls.ClientHelloSpec
	TLSFingerprint  string

	LocalAddr *net.UDPAddr

	TCPLocalAddr *net.TCPAddr // TCP local address for binding to specific network interface

	JustListen bool // just listen udp , not connect .

	TraceInfo *DialXTraceInfo

	Dialer func(duration time.Duration, target string) (net.Conn, error)

	// StrongHostMode: In strong host mode, bind to a specific local IP address
	// This is critical for transparent proxy scenarios where the connection must
	// be bound to a specific network interface
	StrongHostMode    bool
	StrongLocalAddrIP string // The local IP address to bind to (must be an IP, not hostname)
}

// DialX_WithContext binds connection establishment (DNS, TCP, proxies, and TLS)
// to the caller's lifetime. It does not close a successfully returned connection.
func DialX_WithContext(ctx context.Context) DialXOption {
	return func(c *dialXConfig) { c.Context = ctx }
}

func DialX_WithTCPConnectionLimiter(limiter *TCPConnectionLimiter) DialXOption {
	return func(c *dialXConfig) { c.tcpLimiter = limiter }
}

type DialXOption func(c *dialXConfig)

var (
	defaultDialXOptions      []DialXOption
	defaultDialXOptionsMutex = new(sync.Mutex)
)

func SetDefaultDialXConfig(opt ...DialXOption) {
	defaultDialXOptionsMutex.Lock()
	defer defaultDialXOptionsMutex.Unlock()

	defaultDialXOptions = opt
}

func DialX_WithDialTraceInfo(traceInfo *DialXTraceInfo) DialXOption {
	return func(c *dialXConfig) {
		c.TraceInfo = traceInfo
	}
}

func DialX_WithDisableProxy(b bool) DialXOption {
	return func(c *dialXConfig) {
		c.ForceDisableProxy = b
	}
}

func DialX_WithForceProxy(b bool) DialXOption {
	return func(c *dialXConfig) {
		c.ForceProxy = b
	}
}

func DialX_WithDisallowAddress(a ...string) DialXOption {
	return func(c *dialXConfig) {
		a = utils.StringArrayFilterEmpty(a)
		if len(a) == 0 {
			return
		}
		if c.DisallowAddress == nil {
			c.DisallowAddress = utils.NewHostsFilter()
		}
		c.DisallowAddress.Add(a...)
	}
}

func DialX_WithTimeoutRetry(max int) DialXOption {
	return func(c *dialXConfig) {
		c.EnableTimeoutRetry = true
		c.TimeoutRetryMax = int64(max)
	}
}

func DialX_WithDNSOptions(opt ...DNSOption) DialXOption {
	return func(c *dialXConfig) {
		c.DNSOpts = opt
	}
}

// DialX_WithResolveBeforeProxy explicitly sends the locally resolved IP to a
// proxy. Without it, SOCKS proxies receive the original domain name.
func DialX_WithResolveBeforeProxy(enabled bool) DialXOption {
	return func(c *dialXConfig) { c.ResolveBeforeProxy = enabled }
}

func DialX_WithTimeoutRetryWait(timeout time.Duration) DialXOption {
	return func(c *dialXConfig) {
		c.EnableTimeoutRetry = true
		c.TimeoutRetryMinWait = timeout
		c.TimeoutRetryMaxWait = timeout
	}
}

func DialX_WithKeepAlive(aliveTime time.Duration) DialXOption {
	return func(c *dialXConfig) {
		c.KeepAlive = aliveTime
	}
}

func DialX_WithTimeoutRetryWaitRange(min, max time.Duration) DialXOption {
	return func(c *dialXConfig) {
		c.EnableTimeoutRetry = true
		c.TimeoutRetryMinWait = min
		c.TimeoutRetryMaxWait = max
	}
}

func DialX_WithSNI(sni string) DialXOption {
	return func(c *dialXConfig) {
		c.ShouldOverrideSNI = true
		c.SNI = sni
	}
}

func DialX_WithTLSTimeout(t time.Duration) DialXOption {
	return func(c *dialXConfig) {
		c.TLSTimeout = t
	}
}

func DialX_Debug(b bool) DialXOption {
	return func(c *dialXConfig) {
		c.Debug = true
	}
}

func DialX_WithTLS(b bool) DialXOption {
	return func(c *dialXConfig) {
		c.EnableTLS = b
	}
}

func DialX_WithGMTLSConfig(config *gmtls.Config) DialXOption {
	return func(c *dialXConfig) {
		c.EnableTLS = true
		c.ShouldOverrideTLSConfig = true
		c.TLSConfig = initTlsConfigVersion(config)
	}
}

func DialX_WithGMTLSPrefer(b bool) DialXOption {
	return func(c *dialXConfig) {
		c.GMTLSPrefer = b
	}
}

func DialX_WithGMTLSOnly(b bool) DialXOption {
	return func(c *dialXConfig) {
		c.GMTLSOnly = b
	}
}

// DialX_WithGMTLSDisableCompatMode 关闭国密兼容模式；不传参等价于 true。
func DialX_WithGMTLSDisableCompatMode(disable ...bool) DialXOption {
	v := true
	if len(disable) > 0 {
		v = disable[0]
	}
	return func(c *dialXConfig) {
		c.GMTLSDisableCompatMode = v
	}
}

func DialX_WithTimeout(timeout time.Duration) DialXOption {
	return func(c *dialXConfig) {
		c.Timeout = timeout
	}
}

func DialX_WithProxy(proxy ...string) DialXOption {
	proxy = utils.StringArrayFilterEmpty(proxy)
	if len(proxy) == 0 {
		return func(c *dialXConfig) {}
	}

	return func(c *dialXConfig) {
		c.Proxy = proxy
	}
}

func DialX_WithTLSNextProto(nextProtos ...string) DialXOption {
	return func(c *dialXConfig) {
		c.TLSNextProto = nextProtos
	}
}

func DialX_WithAppendTLSNextProto(nextProtos ...string) DialXOption {
	return func(c *dialXConfig) {
		if c.TLSNextProto == nil {
			c.TLSNextProto = make([]string, 0)
		}
		c.TLSNextProto = append(c.TLSNextProto, nextProtos...)
	}
}

func DialX_WithTLSConfig(tlsConfig any) DialXOption {
	return func(c *dialXConfig) {
		c.EnableTLS = true
		switch ret := tlsConfig.(type) {
		case *tls.Config:
			if gmtlsConfig, err := gmtls.SimpleTlsConfigToGmTlsConfig(ret); err == nil {
				c.TLSConfig = initTlsConfigVersion(gmtlsConfig)
			}
		case *gmtls.Config:
			c.ShouldOverrideTLSConfig = true
			c.TLSConfig = initTlsConfigVersion(ret)
		case *gmtls.GMSupport:
			c.ShouldOverrideTLSConfig = true
			c.TLSConfig = initTlsConfigVersion(&gmtls.Config{
				GMSupport: ret,
			})
		}
	}
}

func DialX_WithGMTLSSupport(b bool) DialXOption {
	return func(c *dialXConfig) {
		if b {
			c.GMTLSSupport = true
			c.EnableTLS = true
		}
	}
}

func DialX_WithEnableSystemProxyFromEnv(b bool) DialXOption {
	return func(c *dialXConfig) {
		c.EnableSystemProxyFromEnv = b
	}
}

func DialX_WithClientHelloSpec(spec *utls.ClientHelloSpec) DialXOption {
	return func(c *dialXConfig) {
		c.ClientHelloSpec = spec
	}
}

func DialX_WithTLSFingerprint(name string) DialXOption {
	return func(c *dialXConfig) {
		c.TLSFingerprint = name
	}
}

func DialX_WithLocalAddr(addr *net.UDPAddr) DialXOption {
	return func(c *dialXConfig) {
		c.LocalAddr = addr
	}
}

func DialX_WithUdpJustListen(b bool) DialXOption {
	return func(c *dialXConfig) {
		c.JustListen = b
	}
}

func DialX_WithDialer(dialer func(duration time.Duration, target string) (net.Conn, error)) DialXOption {
	return func(c *dialXConfig) {
		c.Dialer = dialer
	}
}

// DialX_WithTCPLocalAddr sets the local TCP address for binding to a specific network interface
func DialX_WithTCPLocalAddr(addr *net.TCPAddr) DialXOption {
	return func(c *dialXConfig) {
		c.TCPLocalAddr = addr
	}
}

// DialX_WithStrongHostMode enables strong host mode for dialing
// In strong host mode, the connection will be bound to a specific local IP address
// This is important for transparent proxy scenarios where the connection must
// be bound to a specific network interface
func DialX_WithStrongHostMode(localIP string) DialXOption {
	return func(c *dialXConfig) {
		c.StrongHostMode = true
		c.StrongLocalAddrIP = localIP
	}
}

type TLSStrategy string

const (
	TLS_Strategy_GMDail                   TLSStrategy = "gmtls"
	TLS_Strategy_GMDial_Without_GMSupport TLSStrategy = "gmtls-ns"
	TLS_Strategy_Ordinary                 TLSStrategy = "tls"
)

func initTlsConfigVersion(config *gmtls.Config) *gmtls.Config {
	minVer, maxVer := consts.GetGlobalTLSVersion()
	if config.MinVersion == 0 {
		config.MinVersion = minVer
	}
	if config.MaxVersion == 0 {
		config.MaxVersion = maxVer
	}
	return config
}
