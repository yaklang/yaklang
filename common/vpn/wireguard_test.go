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
