package vpn

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

var ovPing = [16]byte{0x2a, 0x18, 0x7b, 0xf3, 0x64, 0x1e, 0xb4, 0xcb, 0x07, 0xed, 0x2d, 0x0a, 0x98, 0x1f, 0xc7, 0x48}

type ovDataKeys struct {
	rx, tx     cipher.AEAD
	rxIV, txIV [8]byte
	replay     replayWindow
	counter    uint32
	bytes      uint64
}

func dataKeys(material []byte) (*ovDataKeys, error) {
	makeAEAD := func(key []byte) (cipher.AEAD, error) {
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, err
		}
		return cipher.NewGCM(block)
	}
	rx, err := makeAEAD(material[:32])
	if err != nil {
		return nil, err
	}
	tx, err := makeAEAD(material[128:160])
	if err != nil {
		return nil, err
	}
	return &ovDataKeys{rx: rx, tx: tx, rxIV: [8]byte(material[64:72]), txIV: [8]byte(material[192:200])}, nil
}

func (c *ovClient) send(data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := c.active
	if k == nil || k.data == nil || len(data) > tunnelMTU || c.ctx.Err() != nil {
		return
	}
	d := k.data
	// Reconnect before a packet ID or the conservative per-key GCM usage limit is exhausted.
	if d.counter == ^uint32(0) || d.bytes+uint64(len(data)) >= 1<<36 {
		c.cancel()
		return
	}
	d.counter++
	d.bytes += uint64(len(data))
	packet := make([]byte, 8, 8+16+len(data))
	binary.BigEndian.PutUint32(packet, uint32(ovData<<3|k.id)<<24|c.peerID)
	binary.BigEndian.PutUint32(packet[4:], d.counter)
	var iv [12]byte
	copy(iv[:4], packet[4:])
	copy(iv[4:], d.txIV[:])
	sealed := d.tx.Seal(nil, iv[:], data, packet)
	packet = append(packet, sealed[len(data):]...)
	packet = append(packet, sealed[:len(data)]...)
	c.socket.WriteToUDPAddrPort(packet, c.addr)
}

func (c *ovClient) receive(packet []byte) {
	if len(packet) < 24 || len(packet) > 24+tunnelMTU {
		return
	}
	k := c.keys[packet[0]&7]
	if k == nil || k.data == nil || c.peer == nil {
		return
	}
	counter := binary.BigEndian.Uint32(packet[4:8])
	if counter == 0 {
		return
	}
	d := k.data
	var iv [12]byte
	copy(iv[:4], packet[4:8])
	copy(iv[4:], d.rxIV[:])
	sealed := make([]byte, 0, len(packet)-8)
	sealed = append(sealed, packet[24:]...)
	sealed = append(sealed, packet[8:24]...)
	plain, err := d.rx.Open(nil, iv[:], sealed, packet[:8])
	if err != nil || !d.replay.accept(uint64(counter)) {
		return
	}
	c.lastSeen = time.Now()
	if !bytes.Equal(plain, ovPing[:]) {
		c.peer.receive(c.link, plain)
	}
}

func ovString(r io.Reader, maxLen int) (string, error) {
	var header [2]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return "", err
	}
	n := int(binary.BigEndian.Uint16(header[:]))
	if n == 0 {
		return "", nil
	}
	if n > maxLen {
		return "", errors.New("oversized OpenVPN negotiation field")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return "", err
	}
	if data[n-1] != 0 || bytes.IndexByte(data[:n-1], 0) >= 0 {
		return "", errors.New("invalid OpenVPN negotiation string")
	}
	return string(data[:n-1]), nil
}

func appendOVString(data []byte, value string) []byte {
	if value == "" {
		return append(data, 0, 0)
	}
	data = binary.BigEndian.AppendUint16(data, uint16(len(value)+1))
	data = append(data, value...)
	return append(data, 0)
}

// The OpenVPN key-method 2 PRF used by clients without the TLS exporter
// capability is the TLS 1.0 dual-hash PRF, even when control TLS is 1.3.
func openVPNPRF(secret []byte, label string, seed []byte, size int) []byte {
	out := make([]byte, size)
	half := (len(secret) + 1) / 2
	data := append([]byte(label), seed...)
	pHash := func(newHash func() hash.Hash, key []byte) {
		mac := hmac.New(newHash, key)
		a := data
		for pos := 0; pos < size; {
			mac.Reset()
			mac.Write(a)
			a = mac.Sum(nil)
			mac.Reset()
			mac.Write(a)
			mac.Write(data)
			for _, b := range mac.Sum(nil) {
				if pos == size {
					break
				}
				out[pos] ^= b
				pos++
			}
		}
	}
	pHash(md5.New, secret[:half])
	pHash(sha1.New, secret[len(secret)-half:])
	return out
}

func (c *ovClient) negotiate(k *ovKey) {
	conn := tls.Server(k.app, c.server.tlsConfig)
	k.app.SetDeadline(time.Now().Add(30 * time.Second))
	if err := conn.HandshakeContext(k.ctx); err != nil {
		return
	}
	state := conn.ConnectionState()
	if len(state.VerifiedChains) == 0 || len(state.PeerCertificates) == 0 {
		return
	}
	id := sha256.Sum256(state.PeerCertificates[0].Raw)
	c.server.mu.RLock()
	p := c.server.certPeers[id]
	c.server.mu.RUnlock()
	if p == nil {
		return
	}

	reader := bufio.NewReaderSize(conn, 8192)
	var request [5 + 48 + 64]byte
	if _, err := io.ReadFull(reader, request[:]); err != nil || request[4] != 2 {
		return
	}
	for _, limit := range []int{4096, 256, 256} {
		if _, e := ovString(reader, limit); e != nil {
			return
		}
	}
	info, err := ovString(reader, 16384)
	if err != nil {
		return
	}
	fields := map[string]string{}
	for _, line := range strings.Split(info, "\n") {
		if key, v, ok := strings.Cut(line, "="); ok {
			fields[key] = strings.TrimSpace(v)
		}
	}
	flags, _ := strconv.ParseUint(fields["IV_PROTO"], 10, 32)
	if flags&2 == 0 {
		return
	} // P_DATA_V2
	ciphers := strings.Split(fields["IV_CIPHERS"], ":")
	hasAES := false
	for _, c := range ciphers {
		if c == "AES-256-GCM" {
			hasAES = true
		}
	}
	if !hasAES && fields["IV_NCP"] != "2" {
		return
	}
	if fields["IV_CIPHERS"] != "" && !hasAES {
		return
	}
	var randoms [64]byte
	if _, err = rand.Read(randoms[:]); err != nil {
		return
	}
	response := append([]byte{0, 0, 0, 0, 2}, randoms[:]...)
	response = appendOVString(response, "V4,dev-type tun,tun-mtu 1380,proto UDPv4,cipher AES-256-GCM,keysize 256,key-method 2,tls-server")
	for i := 0; i < 3; i++ {
		response = appendOVString(response, "")
	}
	if _, err = conn.Write(response); err != nil {
		return
	}

	var material []byte
	exporter := flags&8 != 0
	if exporter {
		material, err = state.ExportKeyingMaterial("EXPORTER-OpenVPN-datakeys", nil, 256)
		if err != nil {
			return
		}
	} else {
		seed := append([]byte(nil), request[53:85]...)
		seed = append(seed, randoms[:32]...)
		master := openVPNPRF(request[5:53], "OpenVPN master secret", seed, 48)
		seed = append([]byte(nil), request[85:117]...)
		seed = append(seed, randoms[32:]...)
		seed = append(seed, c.remote[:]...)
		seed = append(seed, c.sid[:]...)
		material = openVPNPRF(master, "OpenVPN key expansion", seed, 256)
		clear(master)
	}
	keys, err := dataKeys(material)
	clear(material)
	if err != nil {
		return
	}
	c.emit(k, ovEvent{peer: p, data: keys})
	k.app.SetDeadline(time.Time{})
	prefix := p.network.prefix
	push := fmt.Sprintf("PUSH_REPLY,topology subnet,ifconfig %s %s,route-gateway %s,peer-id %d,cipher AES-256-GCM,ping 10,ping-restart 60", p.info.Address, net.IP(net.CIDRMask(prefix.Bits(), 32)), prefix.Addr().Next(), c.peerID)
	if exporter {
		push += ",key-derivation tls-ekm"
	}
	push += "\x00"
	if k.id == 0 && flags&4 != 0 {
		if _, err = io.WriteString(conn, push); err != nil {
			return
		}
	}
	for {
		command, e := reader.ReadSlice(0)
		if e != nil {
			return
		}
		switch string(command[:len(command)-1]) {
		case "PUSH_REQUEST":
			if _, e = io.WriteString(conn, push); e != nil {
				return
			}
		case "EXIT", "HALT":
			return
		}
	}
}
