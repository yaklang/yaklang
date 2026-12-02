package vpn

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/vpn/internal/wgcrypto"
)

type wgInitiator struct {
	key, ephemeral   *ecdh.PrivateKey
	chain, hash, psk [32]byte
	server           [32]byte
}

func (i *wgInitiator) initiate(t *testing.T, stamp byte) []byte {
	t.Helper()
	e, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	i.ephemeral = e
	i.chain = wgcrypto.Hash([]byte("Noise_IKpsk2_25519_ChaChaPoly_BLAKE2s"))
	i.hash = mix(mix(i.chain, []byte("WireGuard v1 zx2c4 Jason@zx2c4.com")), i.server[:])
	msg := make([]byte, 148)
	msg[0] = 1
	msg[4] = 31
	copy(msg[8:], e.PublicKey().Bytes())
	i.hash = mix(i.hash, msg[8:40])
	i.chain = derive(i.chain, msg[8:40], 1)[0]
	encode := func(private *ecdh.PrivateKey, plain []byte) []byte {
		ss, e := dh(private, i.server[:])
		if e != nil {
			t.Fatal(e)
		}
		k := derive(i.chain, ss, 2)
		i.chain = k[0]
		enc := wgcrypto.Seal(k[1], [12]byte{}, plain, i.hash[:])
		i.hash = mix(i.hash, enc)
		return enc
	}
	copy(msg[40:], encode(e, i.key.PublicKey().Bytes()))
	var timestamp [12]byte
	timestamp[0], timestamp[11] = 0x40, stamp
	copy(msg[88:], encode(i.key, timestamp[:]))
	mac := wgcrypto.Hash(append([]byte("mac1----"), i.server[:]...))
	tag := wgcrypto.MAC(mac[:], msg[:116])
	copy(msg[116:], tag[:])
	return msg
}
func (i *wgInitiator) response(t *testing.T, msg []byte) (index uint32, send, recv [32]byte) {
	t.Helper()
	if len(msg) != 92 || msg[0] != 2 || binary.LittleEndian.Uint32(msg[8:12]) != 31 {
		t.Fatal("invalid WireGuard response")
	}
	mac := wgcrypto.Hash(append([]byte("mac1----"), i.key.PublicKey().Bytes()...))
	tag := wgcrypto.MAC(mac[:], msg[:60])
	if !bytes.Equal(tag[:], msg[60:76]) {
		t.Fatal("invalid response MAC")
	}
	ephemeral := msg[12:44]
	i.hash = mix(i.hash, ephemeral)
	i.chain = derive(i.chain, ephemeral, 1)[0]
	for _, key := range []*ecdh.PrivateKey{i.ephemeral, i.key} {
		ss, e := dh(key, ephemeral)
		if e != nil {
			t.Fatal(e)
		}
		i.chain = derive(i.chain, ss, 1)[0]
	}
	k := derive(i.chain, i.psk[:], 3)
	i.hash = mix(i.hash, k[1][:])
	if _, ok := wgcrypto.Open(k[2], [12]byte{}, msg[44:60], i.hash[:]); !ok {
		t.Fatal("unauthenticated handshake response")
	}
	k = derive(k[0], nil, 2)
	return binary.LittleEndian.Uint32(msg[4:]), k[0], k[1]
}

func checksum(data []byte) uint16 {
	var sum uint32
	for len(data) >= 2 {
		sum += uint32(binary.BigEndian.Uint16(data))
		data = data[2:]
	}
	if len(data) > 0 {
		sum += uint32(data[0]) << 8
	}
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}
func echoRequest() []byte {
	raw := make([]byte, 36)
	raw[0] = 0x45
	raw[3] = 36
	raw[8] = 64
	raw[9] = 1
	copy(raw[12:], netip.MustParseAddr("10.77.0.2").AsSlice())
	copy(raw[16:], netip.MustParseAddr("10.77.0.11").AsSlice())
	raw[20] = 8
	copy(raw[28:], []byte("vpn ping"))
	binary.BigEndian.PutUint16(raw[22:], checksum(raw[20:]))
	binary.BigEndian.PutUint16(raw[10:], checksum(raw[:20]))
	return raw
}

func TestWireGuardHandshakeRekeyReplay(t *testing.T) {
	s := newTestServer(t)
	n := testNetwork(t, s, "test")
	testNode(t, n, "host", "10.77.0.11")
	key, e := ecdh.X25519().GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	c := wgInitiator{key: key, server: [32]byte(s.wgKey.PublicKey().Bytes())}
	if _, e = rand.Read(c.psk[:]); e != nil {
		t.Fatal(e)
	}
	encode := base64.StdEncoding.EncodeToString
	if e = n.AddWireGuardPeer("alice", "10.77.0.2", encode(key.PublicKey().Bytes()), encode(c.psk[:])); e != nil {
		t.Fatal(e)
	}
	if e = s.Start(context.Background(), "127.0.0.1:0", "127.0.0.1:0"); e != nil {
		t.Fatal(e)
	}
	addr, _ := s.Endpoints()
	socket, e := net.Dial("udp4", addr)
	if e != nil {
		t.Fatal(e)
	}
	defer socket.Close()
	var buf [2048]byte
	for generation := byte(1); generation <= 2; generation++ {
		socket.SetDeadline(time.Now().Add(20 * time.Second))
		init := c.initiate(t, generation)
		if _, e = socket.Write(init); e != nil {
			t.Fatal(e)
		}
		length, e := socket.Read(buf[:])
		if e != nil {
			t.Fatal(e)
		}
		index, tx, rx := c.response(t, buf[:length])
		msg := make([]byte, 16)
		msg[0] = 4
		binary.LittleEndian.PutUint32(msg[4:], index)
		msg = append(msg, wgcrypto.Seal(tx, nonce(0), echoRequest(), nil)...)
		if _, e = socket.Write(msg); e != nil {
			t.Fatal(e)
		}
		length, e = socket.Read(buf[:])
		if e != nil {
			t.Fatal(e)
		}
		if length < 32 || buf[0] != 4 {
			t.Fatal("expected encrypted transport packet")
		}
		plain, ok := wgcrypto.Open(rx, nonce(binary.LittleEndian.Uint64(buf[8:16])), buf[16:length], nil)
		if !ok || len(plain) < 36 || plain[20] != 0 || string(plain[28:36]) != "vpn ping" {
			t.Fatal("wrong echo reply")
		}
		socket.Write(msg)
		socket.Write(init)
		socket.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		if _, e = socket.Read(buf[:]); e == nil {
			t.Fatal("accepted a replay")
		}
	}
}

func TestPeerRemoteEndpointEventsAndAutoIssue(t *testing.T) {
	s := newTestServer(t)
	var mu sync.Mutex
	var events []PeerEvent
	s.OnPeerEvent(func(ev PeerEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	})
	n, err := s.NewNetwork("corp", "10.77.0.0/29")
	if err != nil {
		t.Fatal(err)
	}
	node := testNode(t, n, "host", "10.77.0.2")
	var peerFromConn PeerInfo
	_, err = node.HandleTCP(80, func(_ context.Context, p PeerInfo, c net.Conn) {
		if got, ok := PeerOf(c); ok {
			mu.Lock()
			peerFromConn = got
			mu.Unlock()
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	p1, conf1, err := n.IssueWireGuardAuto("tok-1", "127.0.0.1:51820")
	if err != nil || !strings.Contains(conf1, p1.Address.String()+"/32") {
		t.Fatalf("IssueWireGuardAuto p1: info=%+v err=%v", p1, err)
	}
	p2, ovpn2, err := n.IssueOpenVPNAuto("tok-2", "127.0.0.1:1194")
	if err != nil || p2.Address == p1.Address || !strings.Contains(ovpn2, "<ca>") {
		t.Fatalf("IssueOpenVPNAuto p2: info=%+v err=%v", p2, err)
	}
	if n.Peers() == nil || len(n.Peers()) != 2 {
		t.Fatalf("expected 2 peers, got %d", len(n.Peers()))
	}

	// Verify real WireGuard UDP handshake populates PeerInfo.RemoteEndpoint & fires PeerEventTunnelUp/TargetProbe.
	if err = s.Start(context.Background(), "127.0.0.1:0", "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	addr, _ := s.Endpoints()
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var psk [32]byte
	if _, err = rand.Read(psk[:]); err != nil {
		t.Fatal(err)
	}
	enc := base64.StdEncoding.EncodeToString
	if err = n.AddWireGuardPeer("real-peer", "10.77.0.5", enc(key.PublicKey().Bytes()), enc(psk[:])); err != nil {
		t.Fatal(err)
	}
	c := wgInitiator{key: key, psk: psk, server: [32]byte(s.wgKey.PublicKey().Bytes())}
	sock, err := net.Dial("udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer sock.Close()
	sock.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err = sock.Write(c.initiate(t, 1)); err != nil {
		t.Fatal(err)
	}
	var rbuf [2048]byte
	nread, err := sock.Read(rbuf[:])
	if err != nil {
		t.Fatal(err)
	}
	index, tx, _ := c.response(t, rbuf[:nread])
	echo := func(ctr uint64, src, dst string) []byte {
		raw := make([]byte, 36)
		raw[0], raw[3], raw[8], raw[9] = 0x45, 36, 64, 1
		copy(raw[12:], netip.MustParseAddr(src).AsSlice())
		copy(raw[16:], netip.MustParseAddr(dst).AsSlice())
		raw[20] = 8
		copy(raw[28:], []byte("vpn ping"))
		binary.BigEndian.PutUint16(raw[22:], checksum(raw[20:]))
		binary.BigEndian.PutUint16(raw[10:], checksum(raw[:20]))
		pkt := make([]byte, 16)
		pkt[0] = 4
		binary.LittleEndian.PutUint32(pkt[4:], index)
		return append(pkt, wgcrypto.Seal(tx, nonce(ctr), raw, nil)...)
	}
	// Probe an unallocated IP 10.77.0.6 as well as allocated node 10.77.0.2.
	if _, err = sock.Write(echo(0, "10.77.0.5", "10.77.0.6")); err != nil {
		t.Fatal(err)
	}
	if _, err = sock.Write(echo(1, "10.77.0.5", "10.77.0.2")); err != nil {
		t.Fatal(err)
	}
	// Wait until the unallocated-IP probe event is observed before revoking.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		ready := false
		for _, ev := range events {
			if ev.Peer.Name == "real-peer" && ev.Kind == PeerEventTargetProbe && ev.TargetAddr == netip.MustParseAddr("10.77.0.6") {
				ready = true
				break
			}
		}
		mu.Unlock()
		if ready {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !n.RevokePeer("real-peer") {
		t.Fatal("expected RevokePeer true")
	}
	if !n.RevokePeer("tok-1") {
		t.Fatal("expected tok-1 RevokePeer true")
	}

	mu.Lock()
	defer mu.Unlock()
	_ = peerFromConn
	var sawUp, sawProbe, sawRevoked bool
	for _, ev := range events {
		if ev.Peer.Name == "real-peer" {
			if ev.Kind == PeerEventTunnelUp && ev.Peer.RemoteEndpoint.IsValid() {
				sawUp = true
			}
			if ev.Kind == PeerEventTargetProbe && ev.TargetAddr == netip.MustParseAddr("10.77.0.6") && ev.IPProtocol == 1 && ev.Peer.RemoteEndpoint.IsValid() {
				sawProbe = true
			}
			if ev.Kind == PeerEventRevoked {
				sawRevoked = true
			}
		}
	}
	if !sawUp || !sawProbe || !sawRevoked {
		t.Fatalf("missing expected peer events: up=%v probe=%v revoked=%v events=%+v", sawUp, sawProbe, sawRevoked, events)
	}
}
