package minimartian

import (
	"net"
	"time"

	"github.com/yaklang/yaklang/common/netx"
)

// ConnectionLimits applies to a single proxy session. Zero selects the
// default for that field. Upstream limits include dial attempts and idle
// sockets across HTTP, WebSocket, and raw tunnels.
type ConnectionLimits struct {
	MaxClients           int
	MaxUpstream          int
	MaxUpstreamPerTarget int
	UpstreamDialTimeout  time.Duration
	ClientHandshake      time.Duration
	ClientRequestIO      time.Duration
}

// SetConnectionLimits configures a proxy before Serve.
func (p *Proxy) SetConnectionLimits(limits ConnectionLimits) {
	if limits.MaxClients <= 0 {
		limits.MaxClients = 96
	}
	if limits.MaxUpstream <= 0 {
		limits.MaxUpstream = 96
	}
	if limits.MaxUpstreamPerTarget <= 0 {
		limits.MaxUpstreamPerTarget = 24
	}
	if limits.UpstreamDialTimeout <= 0 {
		limits.UpstreamDialTimeout = 8 * time.Second
	}
	if limits.ClientHandshake <= 0 {
		limits.ClientHandshake = 10 * time.Second
	}
	if limits.ClientRequestIO <= 0 {
		limits.ClientRequestIO = time.Minute
	}
	p.limits = limits
	p.upstreamLimiter = netx.NewTCPConnectionLimiter(limits.MaxUpstream, limits.MaxUpstreamPerTarget, func(target string) bool {
		return p.connPool.EvictIdleConnection(target) || p.strongHostConnPool.EvictIdleConnection(target)
	})
}

func (p *Proxy) detectTunnelProtocol(conn net.Conn) (net.Conn, tunnelPayloadProtocol, error) {
	if err := conn.SetReadDeadline(time.Now().Add(p.limits.ClientHandshake)); err != nil {
		return nil, tunnelPayloadProtocolUnknown, err
	}
	defer conn.SetReadDeadline(time.Time{})
	return detectTunnelPayloadProtocol(conn)
}
