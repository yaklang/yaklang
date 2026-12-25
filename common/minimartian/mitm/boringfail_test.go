package mitm

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/netx"
	"github.com/yaklang/yaklang/common/utils"
)

func mustNormalCertDER(t *testing.T, host string) ([]byte, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: host},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{host},
	}
	raw, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	if _, err := x509.ParseCertificate(raw); err != nil {
		t.Fatalf("fresh cert should parse: %v", err)
	}
	return raw, key
}

func TestCorruptValidityTimes(t *testing.T) {
	raw, key := mustNormalCertDER(t, "example.com")
	malformed, err := CorruptValidityTimes(raw)
	if err != nil {
		t.Fatalf("CorruptValidityTimes: %v", err)
	}
	if len(malformed) != len(raw) {
		t.Fatalf("length changed: %d -> %d", len(raw), len(malformed))
	}
	if bytes.Equal(malformed, raw) {
		t.Fatalf("certificate bytes were not modified")
	}
	if _, err := x509.ParseCertificate(malformed); err == nil {
		t.Fatalf("malformed certificate should not parse")
	} else if !strings.Contains(err.Error(), "malformed UTCTime") {
		t.Fatalf("unexpected parse error: %v", err)
	}
	// The SPKI must stay untouched: minimal BoringSSL parsers rely on it.
	spki, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil {
		t.Fatalf("marshal spki: %v", err)
	}
	if !bytes.Contains(malformed, spki) {
		t.Fatalf("SPKI missing from malformed leaf")
	}
	// Only validity time payload bytes may differ.
	diff := 0
	for i := range raw {
		if raw[i] != malformed[i] {
			diff++
			if malformed[i] != 'X' {
				t.Fatalf("unexpected replacement byte %q at %d", malformed[i], i)
			}
		}
	}
	if diff == 0 {
		t.Fatalf("no validity bytes were corrupted")
	}
}

func TestCorruptValidityTimesRejectsBadDER(t *testing.T) {
	if _, err := CorruptValidityTimes([]byte("not der")); err == nil {
		t.Fatalf("expected error for invalid DER")
	}
	if _, err := CorruptValidityTimes([]byte{0x30, 0x03, 0x02, 0x01, 0x01}); err == nil {
		t.Fatalf("expected error for DER without TBSCertificate")
	}
}

func TestBuildBoringFailLeaf(t *testing.T) {
	key, err := GenerateBoringFailAttackerKey()
	if err != nil {
		t.Fatalf("generate attacker key: %v", err)
	}
	for _, host := range []string{"example.com", "127.0.0.1"} {
		leaf, err := BuildBoringFailLeaf(host, key)
		if err != nil {
			t.Fatalf("BuildBoringFailLeaf(%q): %v", host, err)
		}
		if _, err := x509.ParseCertificate(leaf); err == nil {
			t.Fatalf("malformed leaf for %q should not parse", host)
		}
		if !bytes.Contains(leaf, []byte(host)) {
			t.Fatalf("leaf for %q does not embed the host name", host)
		}
		spki, err := x509.MarshalPKIXPublicKey(key.Public())
		if err != nil {
			t.Fatalf("marshal spki: %v", err)
		}
		if !bytes.Contains(leaf, spki) {
			t.Fatalf("leaf for %q does not carry the attacker public key", host)
		}
	}
	if _, err := BuildBoringFailLeaf("", key); err == nil {
		t.Fatalf("expected error for empty host")
	}
	if _, err := BuildBoringFailLeaf("example.com", nil); err == nil {
		t.Fatalf("expected error for nil key")
	}
}

// startGenuineUpstream starts a TCP TLS server that presents a genuine-looking
// certificate chain and returns its address plus the raw DER chain.
func startGenuineUpstream(t *testing.T) (string, [][]byte) {
	t.Helper()
	rawLeaf, key := mustNormalCertDER(t, "127.0.0.1")
	leafCert := &tls.Certificate{Certificate: [][]byte{rawLeaf}, PrivateKey: key}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{*leafCert}})
	if err != nil {
		t.Fatalf("listen upstream: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				if tc, ok := c.(*tls.Conn); ok {
					_ = tc.Handshake()
				}
				_, _ = c.Write([]byte("ok"))
			}(c)
		}
	}()
	return ln.Addr().String(), [][]byte{rawLeaf}
}

func newBoringTestConfig(t *testing.T) *Config {
	t.Helper()
	ca, key, err := NewAuthority("test", "test", time.Hour)
	if err != nil {
		t.Fatalf("new authority: %v", err)
	}
	mc, err := NewConfig(ca, key)
	if err != nil {
		t.Fatalf("new config: %v", err)
	}
	return mc
}

func TestBoringFailCertBuildAndCache(t *testing.T) {
	upstreamAddr, genuineChain := startGenuineUpstream(t)
	mc := newBoringTestConfig(t)
	mc.SetBoringFail(true)

	cert, err := mc.GetCertificateByHostname(upstreamAddr)
	if err != nil {
		t.Fatalf("GetCertificateByHostname: %v", err)
	}
	if cert == nil {
		t.Fatalf("nil certificate")
	}
	if len(cert.Certificate) != 1+len(genuineChain) {
		t.Fatalf("expected malformed leaf + %d genuine certs, got %d", len(genuineChain), len(cert.Certificate))
	}
	if _, err := x509.ParseCertificate(cert.Certificate[0]); err == nil {
		t.Fatalf("first certificate must be the malformed leaf")
	}
	if !bytes.Equal(cert.Certificate[1], genuineChain[0]) {
		t.Fatalf("second certificate must be the genuine upstream leaf")
	}
	if cert.Leaf != nil {
		t.Fatalf("Leaf must stay nil so Go does not parse the malformed leaf")
	}
	if cert.PrivateKey != mc.boring.key {
		t.Fatalf("certificate must be signed with the cached attacker key")
	}

	// Cached per host:port: the same certificate pointer is returned.
	cached, err := mc.GetCertificateByHostname(upstreamAddr)
	if err != nil {
		t.Fatalf("second GetCertificateByHostname: %v", err)
	}
	if cached != cert {
		t.Fatalf("expected cached certificate pointer")
	}
}

func TestBoringFailNegativeCacheFallsBackToMitmCA(t *testing.T) {
	mc := newBoringTestConfig(t)
	mc.SetBoringFail(true)

	// Port 1 on loopback is not listening: the genuine chain fetch fails and
	// the handshake falls back to the regular MITM CA leaf.
	host := "127.0.0.1:1"
	cert, err := mc.GetCertificateByHostname(host)
	if err != nil {
		t.Fatalf("expected fallback certificate, got error: %v", err)
	}
	if cert == nil || cert.Leaf == nil {
		t.Fatalf("expected regular MITM CA certificate with parsed Leaf")
	}
	if _, err := cert.Leaf.Verify(x509.VerifyOptions{DNSName: "127.0.0.1", Roots: mc.roots}); err != nil {
		t.Fatalf("fallback certificate is not signed by the MITM CA: %v", err)
	}

	// Failed hosts are negatively cached.
	mc.boring.mu.Lock()
	entry, ok := mc.boring.certs["127.0.0.1:1"]
	mc.boring.mu.Unlock()
	if !ok || entry != nil {
		t.Fatalf("expected negative cache entry for failed host, ok=%v entry=%v", ok, entry)
	}
}

func TestBoringFailDisabledByDefault(t *testing.T) {
	mc := newBoringTestConfig(t)
	cert, err := mc.GetCertificateByHostname("example.com")
	if err != nil {
		t.Fatalf("GetCertificateByHostname: %v", err)
	}
	if cert == nil || cert.Leaf == nil {
		t.Fatalf("expected standard MITM CA certificate")
	}
	if _, err := x509.ParseCertificate(cert.Certificate[0]); err != nil {
		t.Fatalf("standard leaf should parse: %v", err)
	}
}

func TestBoringFailTLSForHostHandshake(t *testing.T) {
	upstreamAddr, _ := startGenuineUpstream(t)
	host, portStr, err := net.SplitHostPort(upstreamAddr)
	if err != nil {
		t.Fatalf("split upstream addr: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}

	mc := newBoringTestConfig(t)
	mc.SetBoringFail(true)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	serverErr := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			serverErr <- err
			return
		}
		// TLSForHost receives host:port so the genuine chain is fetched from
		// the right upstream port.
		tlsConn := tls.Server(conn, mc.TLSForHost(utils.HostPort(host, port), false))
		serverErr <- tlsConn.Handshake()
		_ = tlsConn.Close()
	}()

	_, err = netx.DialX(
		ln.Addr().String(),
		netx.DialX_WithTimeout(5*time.Second),
		netx.DialX_WithTLSTimeout(5*time.Second),
		netx.DialX_WithTLS(true),
		netx.DialX_WithSNI(host),
		netx.DialX_WithDisableProxy(true),
	)
	if err == nil {
		t.Fatalf("client must reject the malformed leaf")
	}
	if !strings.Contains(err.Error(), "malformed UTCTime") && !strings.Contains(err.Error(), "failed to parse certificate") {
		t.Fatalf("expected certificate parse failure, got: %v", err)
	}
	select {
	case <-serverErr:
	case <-time.After(5 * time.Second):
		t.Fatalf("server handshake did not finish")
	}
}
