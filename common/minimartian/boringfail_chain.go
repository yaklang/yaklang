package minimartian

import (
	"context"
	"time"

	"github.com/yaklang/yaklang/common/gmsm/gmtls"
	"github.com/yaklang/yaklang/common/gmsm/x509"
	"github.com/yaklang/yaklang/common/minimartian/mitm"
	"github.com/yaklang/yaklang/common/netx"
	"github.com/yaklang/yaklang/common/utils"
)

// fetchGenuineCertificateChain returns the real upstream certificate chain for
// host:port using the same upstream dialer, downstream proxy and DNS/hosts
// routing as ordinary MITM traffic.
func (p *Proxy) fetchGenuineCertificateChain(host string, port int, timeout time.Duration) ([][]byte, error) {
	host = mitm.NormalizeBoringFailHost(host)
	if host == "" {
		return nil, utils.Error("empty host name")
	}
	if port <= 0 {
		port = mitm.BoringFailDefaultPort
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	if p.limits.UpstreamDialTimeout > 0 && timeout > p.limits.UpstreamDialTimeout {
		timeout = p.limits.UpstreamDialTimeout
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var chain [][]byte
	tlsConfig := &gmtls.Config{
		ServerName:         host,
		InsecureSkipVerify: true,
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			chain = make([][]byte, 0, len(rawCerts))
			for _, raw := range rawCerts {
				chain = append(chain, append([]byte(nil), raw...))
			}
			return nil
		},
	}

	conn, err := p.dialTunnel(
		ctx,
		utils.HostPort(host, port),
		host,
		"",
		netx.DialX_WithTLSTimeout(timeout),
		netx.DialX_WithGMTLSConfig(tlsConfig),
	)
	if err != nil {
		return nil, utils.Wrapf(err, "could not fetch certificate chain for %s", host)
	}
	defer conn.Close()
	if len(chain) == 0 {
		return nil, utils.Errorf("no certificate chain returned by %s", host)
	}
	return chain, nil
}
