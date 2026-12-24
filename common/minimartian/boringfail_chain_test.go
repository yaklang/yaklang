package minimartian

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/minimartian/mitm"
	"github.com/yaklang/yaklang/common/netx"
)

func startBoringFailUpstream(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	raw, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{raw}, PrivateKey: key}},
	})
	if err != nil {
		t.Fatalf("listen upstream: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				if tlsConn, ok := conn.(*tls.Conn); ok {
					_ = tlsConn.Handshake()
				}
			}(conn)
		}
	}()
	return ln.Addr().String()
}

func TestMITMBoringFailFetchesChainThroughProxyDialer(t *testing.T) {
	upstreamAddr := startBoringFailUpstream(t)

	ca, key, err := mitm.NewAuthority("test", "test", time.Hour)
	if err != nil {
		t.Fatalf("new authority: %v", err)
	}
	mc, err := mitm.NewConfig(ca, key)
	if err != nil {
		t.Fatalf("new config: %v", err)
	}
	mc.SetBoringFail(true)

	var dialed atomic.Int32
	p := NewProxy()
	p.SetDialer(func(timeout time.Duration, addr string) (net.Conn, error) {
		dialed.Add(1)
		return netx.DialX(addr, netx.DialX_WithTimeout(timeout), netx.DialX_WithDisableProxy(true))
	})
	p.SetMITM(mc)

	cert, err := mc.GetCertificateByHostname(upstreamAddr)
	if err != nil {
		t.Fatalf("GetCertificateByHostname: %v", err)
	}
	if dialed.Load() == 0 {
		t.Fatal("genuine chain fetch did not use the proxy upstream dialer")
	}
	if len(cert.Certificate) != 2 {
		t.Fatalf("expected malformed leaf + genuine leaf, got %d certs", len(cert.Certificate))
	}
	if _, err := x509.ParseCertificate(cert.Certificate[0]); err == nil {
		t.Fatal("first certificate must be the malformed leaf")
	}
	if _, err := x509.ParseCertificate(cert.Certificate[1]); err != nil {
		t.Fatalf("second certificate must be the genuine upstream leaf: %v", err)
	}
}
