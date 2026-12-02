package vpn

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/netstackvm"
)

// Exports provides the vpn module for Yak scripts.
var Exports = map[string]interface{}{
	"NewServer":             NewServer,
	"NewServerFromIdentity": NewServerFromIdentity,
	"SaveClientProfile":     SaveClientProfile,
	"PeerOf":                PeerOf,
}

type serverIdentity struct {
	WireGuardKey     string
	CA, CAKey        string
	Certificate, Key string
}

type Server struct {
	resetSecret          [32]byte
	ctx                  context.Context
	cancel               context.CancelFunc
	mu                   sync.RWMutex
	networks             map[string]*Network
	wgPeers              map[[32]byte]*peer
	certPeers            map[[32]byte]*peer
	identity             serverIdentity
	wgKey                *ecdh.PrivateKey
	ca                   *x509.Certificate
	caKey                *ecdsa.PrivateKey
	tlsConfig            *tls.Config
	wgSocket, ovpnSocket *net.UDPConn
	serveErr             error
	onPeerEvent          func(PeerEvent)
	workers              sync.WaitGroup
	stopOnce             sync.Once
	done                 chan struct{}
}

// OnPeerEvent registers a callback invoked when VPN peers establish tunnels,
// probe virtual intranet destinations, or are revoked.
func (s *Server) OnPeerEvent(fn func(PeerEvent)) {
	s.mu.Lock()
	s.onPeerEvent = fn
	s.mu.Unlock()
}

func (s *Server) emitPeerEvent(ev PeerEvent) {
	s.mu.RLock()
	fn := s.onPeerEvent
	s.mu.RUnlock()
	if fn == nil {
		return
	}
	defer func() {
		_ = recover()
	}()
	fn(ev)
}

func issueCertificate(name string, usage x509.ExtKeyUsage, ca *x509.Certificate, signer *ecdsa.PrivateKey) (certPEM, keyPEM string, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return "", "", err
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(1, 0, 0),
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{usage},
	}
	if ca == nil {
		template.IsCA = true
		template.KeyUsage = x509.KeyUsageCertSign | x509.KeyUsageCRLSign
		template.ExtKeyUsage = nil
		template.NotAfter = now.AddDate(10, 0, 0)
		ca, signer = template, key
	} else if ca.NotAfter.Before(template.NotAfter) {
		template.NotAfter = ca.NotAfter
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca, &key.PublicKey, signer)
	if err != nil {
		return "", "", err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})), nil
}

func NewServer() (*Server, error) {
	wg, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	identity := serverIdentity{WireGuardKey: base64.StdEncoding.EncodeToString(wg.Bytes())}
	identity.CA, identity.CAKey, err = issueCertificate("Yak VPN CA", 0, nil, nil)
	if err != nil {
		return nil, err
	}
	caPair, err := tls.X509KeyPair([]byte(identity.CA), []byte(identity.CAKey))
	if err != nil {
		return nil, err
	}
	ca, err := x509.ParseCertificate(caPair.Certificate[0])
	if err != nil {
		return nil, err
	}
	identity.Certificate, identity.Key, err = issueCertificate("yak-vpn-server", x509.ExtKeyUsageServerAuth, ca, caPair.PrivateKey.(*ecdsa.PrivateKey))
	if err != nil {
		return nil, err
	}
	return serverFromIdentity(identity)
}

// ExportIdentity contains private keys. Store it with owner-only permissions.
func (s *Server) ExportIdentity() (string, error) {
	data, err := json.Marshal(s.identity)
	return string(data), err
}

func NewServerFromIdentity(encoded string) (*Server, error) {
	var identity serverIdentity
	if err := json.Unmarshal([]byte(encoded), &identity); err != nil {
		return nil, err
	}
	return serverFromIdentity(identity)
}

func serverFromIdentity(id serverIdentity) (*Server, error) {
	raw, err := decodeKey(id.WireGuardKey)
	if err != nil {
		return nil, err
	}
	wg, err := ecdh.X25519().NewPrivateKey(raw[:])
	if err != nil {
		return nil, err
	}
	pair, err := tls.X509KeyPair([]byte(id.CA), []byte(id.CAKey))
	if err != nil {
		return nil, fmt.Errorf("VPN CA: %w", err)
	}
	ca, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, err
	}
	key, ok := pair.PrivateKey.(*ecdsa.PrivateKey)
	if !ok || !ca.IsCA {
		return nil, errors.New("invalid VPN signing identity")
	}
	cert, err := tls.X509KeyPair([]byte(id.Certificate), []byte(id.Key))
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return nil, err
	}
	if leaf.Subject.CommonName == "" || strings.IndexFunc(leaf.Subject.CommonName, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_')
	}) >= 0 {
		return nil, errors.New("server certificate name cannot be represented in a client profile")
	}
	if _, err = leaf.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		ctx: ctx, cancel: cancel,
		identity: id, wgKey: wg, ca: ca, caKey: key,
		networks:  make(map[string]*Network),
		wgPeers:   make(map[[32]byte]*peer),
		certPeers: make(map[[32]byte]*peer),
		done:      make(chan struct{}),
	}
	if _, err := rand.Read(s.resetSecret[:]); err != nil {
		cancel()
		return nil, err
	}
	s.tlsConfig = &tls.Config{
		MinVersion:             tls.VersionTLS12,
		Certificates:           []tls.Certificate{cert},
		ClientAuth:             tls.RequireAndVerifyClientCert,
		ClientCAs:              roots,
		SessionTicketsDisabled: true,
	}
	return s, nil
}

func listenUDP(addr string) (*net.UDPConn, error) {
	if addr == "" {
		return nil, errors.New("missing VPN listen address")
	}
	a, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	return net.ListenUDP("udp", a)
}

// Start binds both UDP listeners before publishing either endpoint.
func (s *Server) Start(ctx context.Context, wireGuardAddress, openVPNAddress string) error {
	if ctx == nil {
		return errors.New("nil VPN context")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.ctx.Err() != nil {
		return net.ErrClosed
	}
	if s.wgSocket != nil {
		return errors.New("VPN server is already running")
	}
	wg, err := listenUDP(wireGuardAddress)
	if err != nil {
		return err
	}
	ov, err := listenUDP(openVPNAddress)
	if err != nil {
		wg.Close()
		return err
	}
	s.wgSocket, s.ovpnSocket = wg, ov
	s.workers.Add(2)
	failures := make(chan error, 2)
	go func() { defer s.workers.Done(); failures <- s.serveWireGuard(wg) }()
	go func() { defer s.workers.Done(); failures <- s.serveOpenVPN(ov) }()
	go func() {
		select {
		case <-ctx.Done():
		case <-s.ctx.Done():
			return
		case err := <-failures:
			s.mu.Lock()
			if s.ctx.Err() == nil {
				s.serveErr = err
			}
			s.mu.Unlock()
		}
		s.Close()
	}()
	return nil
}

// Endpoints returns the WireGuard and OpenVPN UDP addresses in that order.
func (s *Server) Endpoints() (string, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.wgSocket == nil {
		return "", ""
	}
	return s.wgSocket.LocalAddr().String(), s.ovpnSocket.LocalAddr().String()
}

func (s *Server) Serve(ctx context.Context, wg, ovpn string) error {
	if err := s.Start(ctx, wg, ovpn); err != nil {
		return err
	}
	<-s.done
	if s.serveErr != nil {
		return s.serveErr
	}
	return ctx.Err()
}

func (s *Server) Close() error {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		s.cancel()
		if s.wgSocket != nil {
			s.wgSocket.Close()
			s.ovpnSocket.Close()
		}
		var networks []*Network
		for _, n := range s.networks {
			networks = append(networks, n)
		}
		s.mu.Unlock()
		s.workers.Wait()
		for _, n := range networks {
			n.mu.RLock()
			var nodes []*Node
			for _, node := range n.nodes {
				nodes = append(nodes, node)
			}
			n.mu.RUnlock()
			for _, node := range nodes {
				node.mu.Lock()
				for _, l := range node.listeners {
					l.closeLocked()
				}
				var replicas []*netstackvm.NetworkVM
				for _, vm := range node.replicas {
					replicas = append(replicas, vm)
				}
				node.mu.Unlock()
				for _, vm := range replicas {
					vm.Close()
				}
				node.vm.Close()
			}
		}
		close(s.done)
	})
	return nil
}
