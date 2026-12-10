package vpn

import (
	"bufio"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

func decodeKey(value string) (key [32]byte, err error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil || len(raw) != 32 {
		return key, errors.New("expected a base64-encoded 32-byte key")
	}
	return [32]byte(raw), nil
}

func endpoint(value string) (host, port string, err error) {
	host, port, err = net.SplitHostPort(value)
	if err != nil || host == "" || strings.ContainsAny(host, " \t\r\n#;'\"\\") {
		return "", "", errors.New("invalid VPN endpoint")
	}
	n, e := strconv.ParseUint(port, 10, 16)
	if e != nil || n == 0 {
		return "", "", errors.New("invalid VPN endpoint port")
	}
	if _, e := netip.ParseAddr(host); e != nil {
		for _, c := range host {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
				return "", "", errors.New("invalid VPN endpoint hostname")
			}
		}
	}
	return host, port, nil
}

func (n *Network) register(name, address, proto string, wg, psk, cert [32]byte) error {
	if address != "" {
		addr, err := n.address(address)
		if err != nil {
			return err
		}
		_, err = n.registerAddr(name, &addr, proto, wg, psk, cert)
		return err
	}
	_, err := n.registerAddr(name, nil, proto, wg, psk, cert)
	return err
}

func (n *Network) registerAddr(name string, requested *netip.Addr, proto string, wg, psk, cert [32]byte) (PeerInfo, error) {
	if name == "" || len(name) > 128 || strings.ContainsAny(name, "\x00\r\n") {
		return PeerInfo{}, errors.New("invalid peer name")
	}
	s := n.server
	s.mu.Lock()
	defer s.mu.Unlock()
	n.mu.Lock()
	defer n.mu.Unlock()
	if s.ctx.Err() != nil {
		return PeerInfo{}, net.ErrClosed
	}
	var addr netip.Addr
	var err error
	if requested != nil {
		addr = *requested
		if n.nodes[addr] != nil || n.peers[addr] != nil {
			return PeerInfo{}, fmt.Errorf("address %s is already assigned", addr)
		}
	} else {
		addr, err = n.nextFreeAddressLocked()
		if err != nil {
			return PeerInfo{}, err
		}
	}
	info := PeerInfo{Name: name, Network: n.name, Protocol: proto, Address: addr}
	p := &peer{info: info, network: n, wgPublic: wg, psk: psk, certID: cert, conns: make(map[*peerConn]struct{})}
	switch proto {
	case "wireguard":
		if wg == ([32]byte{}) || s.wgPeers[wg] != nil {
			return PeerInfo{}, errors.New("invalid or already registered WireGuard peer key")
		}
		s.wgPeers[wg] = p
	case "openvpn":
		if s.certPeers[cert] != nil {
			return PeerInfo{}, errors.New("OpenVPN certificate is already registered")
		}
		s.certPeers[cert] = p
	}
	p.ctx, p.cancel = context.WithCancel(s.ctx)
	n.peers[addr] = p
	return info, nil
}

func (n *Network) nextFreeAddressLocked() (netip.Addr, error) {
	base := n.prefix.Addr().Next()
	cur := n.nextAddr
	if !cur.IsValid() || !n.prefix.Contains(cur) || cur == n.prefix.Addr() || !n.prefix.Contains(cur.Next()) {
		cur = base
	}
	start := cur
	for {
		if cur.IsGlobalUnicast() && cur != n.prefix.Addr() && n.prefix.Contains(cur.Next()) && n.nodes[cur] == nil && n.peers[cur] == nil {
			next := cur.Next()
			if !next.IsValid() || !n.prefix.Contains(next) || !n.prefix.Contains(next.Next()) {
				next = base
			}
			n.nextAddr = next
			return cur, nil
		}
		cur = cur.Next()
		if !cur.IsValid() || !n.prefix.Contains(cur) || !n.prefix.Contains(cur.Next()) {
			cur = base
		}
		if cur == start {
			return netip.Addr{}, fmt.Errorf("no free IPv4 addresses remaining in %s", n.prefix)
		}
	}
}

// WireGuardPublicKey identifies the server in a client configuration.
func (s *Server) WireGuardPublicKey() string {
	return base64.StdEncoding.EncodeToString(s.wgKey.PublicKey().Bytes())
}

// AddWireGuardPeer enrolls a client that holds its own private key.
func (n *Network) AddWireGuardPeer(name, address, publicKey string, presharedKey ...string) error {
	pub, err := decodeKey(publicKey)
	if err != nil {
		return err
	}
	if len(presharedKey) > 1 {
		return errors.New("expected at most one WireGuard preshared key")
	}
	var psk [32]byte
	if len(presharedKey) == 1 {
		psk, err = decodeKey(presharedKey[0])
		if err != nil {
			return err
		}
	}
	return n.register(name, address, "wireguard", pub, psk, [32]byte{})
}

// IssueWireGuard returns a complete wg-quick client configuration.
func (n *Network) IssueWireGuard(name, address, remote string) (string, error) {
	addr, err := n.address(address)
	if err != nil {
		return "", err
	}
	_, profile, err := n.issueWireGuardWithAddr(name, &addr, remote)
	return profile, err
}

// IssueWireGuardAuto automatically allocates an unused virtual IPv4 address in
// the network and returns the assigned PeerInfo alongside a wg-quick config.
func (n *Network) IssueWireGuardAuto(name, remote string) (PeerInfo, string, error) {
	return n.issueWireGuardWithAddr(name, nil, remote)
}

func (n *Network) issueWireGuardWithAddr(name string, addr *netip.Addr, remote string) (PeerInfo, string, error) {
	if _, _, err := endpoint(remote); err != nil {
		return PeerInfo{}, "", err
	}
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return PeerInfo{}, "", err
	}
	var psk [32]byte
	if _, err = rand.Read(psk[:]); err != nil {
		return PeerInfo{}, "", err
	}
	info, err := n.registerAddr(name, addr, "wireguard", [32]byte(key.PublicKey().Bytes()), psk, [32]byte{})
	if err != nil {
		return PeerInfo{}, "", err
	}
	encode := base64.StdEncoding.EncodeToString
	const profile = `[Interface]
PrivateKey = %s
Address = %s/32
MTU = %d

[Peer]
PublicKey = %s
PresharedKey = %s
AllowedIPs = %s
Endpoint = %s
PersistentKeepalive = 25
`
	return info, fmt.Sprintf(profile, encode(key.Bytes()), info.Address, tunnelMTU, encode(n.server.wgKey.PublicKey().Bytes()), encode(psk[:]), n.prefix, remote), nil
}

// LoadWireGuardProfile enrolls the client from a single-peer wg-quick profile.
// The private key is used only to derive its public key and is not retained.
func (n *Network) LoadWireGuardProfile(name, profile string) error {
	if len(profile) > maxProfileSize {
		return errors.New("WireGuard profile is too large")
	}
	fields := map[string]string{}
	section := ""
	sections := map[string]bool{}
	scanner := bufio.NewScanner(strings.NewReader(profile))
	for scanner.Scan() {
		line, _, _ := strings.Cut(scanner.Text(), "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if (line != "[Interface]" && line != "[Peer]") || sections[line] {
				return errors.New("expected one interface and one peer")
			}
			section = line
			sections[line] = true
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || section == "" {
			return errors.New("invalid WireGuard profile field")
		}
		k = section + strings.ToLower(strings.TrimSpace(k))
		if _, ok := fields[k]; ok {
			return errors.New("duplicate WireGuard profile field")
		}
		fields[k] = strings.TrimSpace(v)
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	server, err := decodeKey(fields["[Peer]publickey"])
	if err != nil || server != [32]byte(n.server.wgKey.PublicKey().Bytes()) {
		return errors.New("profile is for another WireGuard server")
	}
	private, err := decodeKey(fields["[Interface]privatekey"])
	if err != nil || private == ([32]byte{}) {
		return errors.New("invalid WireGuard client private key")
	}
	key, err := ecdh.X25519().NewPrivateKey(private[:])
	if err != nil {
		return err
	}
	var psk [32]byte
	if value := fields["[Peer]presharedkey"]; value != "" {
		psk, err = decodeKey(value)
		if err != nil {
			return err
		}
	}
	source, err := netip.ParsePrefix(fields["[Interface]address"])
	if err != nil {
		return errors.New("expected one IPv4 client address")
	}
	permitted := false
	for _, item := range strings.Split(fields["[Peer]allowedips"], ",") {
		route, e := netip.ParsePrefix(strings.TrimSpace(item))
		if e != nil {
			return errors.New("invalid WireGuard AllowedIPs")
		}
		if route.Contains(n.prefix.Addr()) && route.Bits() <= n.prefix.Bits() {
			permitted = true
		}
	}
	if !permitted {
		return errors.New("client profile does not route this virtual network")
	}
	return n.register(name, source.Addr().String(), "wireguard", [32]byte(key.PublicKey().Bytes()), psk, [32]byte{})
}

// IssueOpenVPN returns an inline, certificate-authenticated UDP/TUN profile.
func (n *Network) IssueOpenVPN(name, address, remote string) (string, error) {
	addr, err := n.address(address)
	if err != nil {
		return "", err
	}
	_, profile, err := n.issueOpenVPNWithAddr(name, &addr, remote)
	return profile, err
}

// IssueOpenVPNAuto automatically allocates an unused virtual IPv4 address in
// the network and returns the assigned PeerInfo alongside an inline .ovpn profile.
func (n *Network) IssueOpenVPNAuto(name, remote string) (PeerInfo, string, error) {
	return n.issueOpenVPNWithAddr(name, nil, remote)
}

func (n *Network) issueOpenVPNWithAddr(name string, addr *netip.Addr, remote string) (PeerInfo, string, error) {
	host, port, err := endpoint(remote)
	if err != nil {
		return PeerInfo{}, "", err
	}
	s := n.server
	cert, key, err := issueCertificate(name, x509.ExtKeyUsageClientAuth, s.ca, s.caKey)
	if err != nil {
		return PeerInfo{}, "", err
	}
	block, _ := pem.Decode([]byte(cert))
	info, err := n.registerAddr(name, addr, "openvpn", [32]byte{}, [32]byte{}, sha256.Sum256(block.Bytes))
	if err != nil {
		return PeerInfo{}, "", err
	}
	const profile = `client
dev tun
proto udp
remote %s %s
nobind
remote-cert-tls server
verify-x509-name %s name
data-ciphers AES-256-GCM
auth-nocache
tun-mtu %d
<ca>
%s</ca>
<cert>
%s</cert>
<key>
%s</key>
`
	return info, fmt.Sprintf(profile, host, port, s.serverName(), tunnelMTU, s.identity.CA, cert, key), nil
}

func (s *Server) serverName() string {
	cert, _ := x509.ParseCertificate(s.tlsConfig.Certificates[0].Certificate[0])
	return cert.Subject.CommonName
}

// LoadOpenVPNProfile enrolls an inline client certificate signed by this server's
// CA. The tunnel address is server-assigned, independent of client directives.
func (n *Network) LoadOpenVPNProfile(name, address, profile string) error {
	if len(profile) > maxProfileSize {
		return errors.New("OpenVPN profile is too large")
	}
	blocks, err := inlineOpenVPNProfile(profile)
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(blocks["ca"])) {
		return errors.New("invalid profile CA")
	}
	serverCert, err := x509.ParseCertificate(n.server.tlsConfig.Certificates[0].Certificate[0])
	if err != nil {
		return err
	}
	if _, err = serverCert.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		return errors.New("profile does not trust this OpenVPN server")
	}
	cert, key := blocks["cert"], blocks["key"]
	pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return err
	}
	if _, err = leaf.Verify(x509.VerifyOptions{Roots: n.server.tlsConfig.ClientCAs, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		return err
	}
	return n.register(name, address, "openvpn", [32]byte{}, [32]byte{}, sha256.Sum256(leaf.Raw))
}

// RevokePeer removes all credentials belonging to name in this network and
// closes accepted service connections before returning.
func (n *Network) RevokePeer(name string) bool {
	s := n.server
	s.mu.Lock()
	n.mu.Lock()
	var connections []*peerConn
	var retired []*peer
	var snaps []PeerInfo
	found := false
	for addr, p := range n.peers {
		if p.info.Name != name {
			continue
		}
		found = true
		p.mu.Lock()
		p.revoked = true
		p.cancel()
		retired = append(retired, p)
		snap := p.info
		snap.RemoteEndpoint = p.remote
		snaps = append(snaps, snap)
		p.tunnel = nil
		for c := range p.conns {
			connections = append(connections, c)
		}
		p.mu.Unlock()
		delete(n.peers, addr)
		delete(s.wgPeers, p.wgPublic)
		delete(s.certPeers, p.certID)
	}
	var nodes []*Node
	for _, node := range n.nodes {
		nodes = append(nodes, node)
	}
	n.mu.Unlock()
	s.mu.Unlock()
	for _, p := range retired {
		for _, node := range nodes {
			node.removePeer(p)
		}
	}
	for _, c := range connections {
		c.Close()
	}
	for _, snap := range snaps {
		s.emitPeerEvent(PeerEvent{Kind: PeerEventRevoked, Peer: snap})
	}
	return found
}
