package vpn

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/vpn/internal/wgcrypto"
)

const wgLifetime = 180 * time.Second
const wgRejectCounter = ^uint64(0) - 8192

// Sliding bitmap. Call only after authenticating the packet, under the
// transport's receive lock (or from its single reader).
type replayWindow struct {
	top   uint64
	words [128]uint64
}

func (r *replayWindow) accept(seq uint64) bool {
	if seq > r.top {
		distance := seq/64 - r.top/64
		if distance >= uint64(len(r.words)) {
			clear(r.words[:])
		} else {
			for i := uint64(1); i <= distance; i++ {
				r.words[(r.top/64+i)%uint64(len(r.words))] = 0
			}
		}
		r.top = seq
	} else if r.top/64-seq/64 >= uint64(len(r.words)) {
		return false
	}
	index := seq / 64 % uint64(len(r.words))
	mask := uint64(1) << (seq % 64)
	if r.words[index]&mask != 0 {
		return false
	}
	r.words[index] |= mask
	return true
}

func mix(hash [32]byte, data []byte) [32]byte { return wgcrypto.Hash(append(hash[:], data...)) }

func derive(chain [32]byte, input []byte, count int) (out [3][32]byte) {
	prk := wgcrypto.HMAC(chain, input)
	out[0] = wgcrypto.HMAC(prk, []byte{1})
	for i := 1; i < count; i++ {
		out[i] = wgcrypto.HMAC(prk, append(out[i-1][:], byte(i+1)))
	}
	return
}

func dh(key *ecdh.PrivateKey, raw []byte) ([]byte, error) {
	pub, err := ecdh.X25519().NewPublicKey(raw)
	if err != nil {
		return nil, err
	}
	return key.ECDH(pub)
}

type wgSession struct {
	peer               *peer
	socket             *net.UDPConn
	index, remote      uint32
	rx, tx             [32]byte
	replay             replayWindow
	born               time.Time
	confirmed          bool
	link               *tunnel
	mu                 sync.Mutex
	addr               netip.AddrPort
	counter            uint64
	lastData, lastSent time.Time
}

func nonce(counter uint64) (n [12]byte) { binary.LittleEndian.PutUint64(n[4:], counter); return }

func (k *wgSession) send(raw []byte) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.addr.IsValid() || time.Since(k.born) >= wgLifetime || k.counter >= wgRejectCounter {
		return
	}
	padded := min((len(raw)+15)&^15, tunnelMTU)
	if padded < len(raw) {
		return
	}
	body := make([]byte, padded)
	copy(body, raw)
	packet := make([]byte, 16, 16+padded+16)
	binary.LittleEndian.PutUint32(packet, 4)
	binary.LittleEndian.PutUint32(packet[4:], k.remote)
	binary.LittleEndian.PutUint64(packet[8:], k.counter)
	packet = append(packet, wgcrypto.Seal(k.tx, nonce(k.counter), body, nil)...)
	k.counter++
	k.lastSent = time.Now()
	k.socket.WriteToUDPAddrPort(packet, k.addr)
}

type wgReceiver struct {
	server                    *Server
	socket                    *net.UDPConn
	keys                      map[uint32]*wgSession
	latest, current           map[*peer]*wgSession
	macKey, cookieKey, secret [32]byte
	secretTime, rateTime      time.Time
	handshakes                int
}

func (s *Server) serveWireGuard(socket *net.UDPConn) error {
	pub := s.wgKey.PublicKey().Bytes()
	r := &wgReceiver{
		server: s, socket: socket,
		keys:      make(map[uint32]*wgSession),
		latest:    make(map[*peer]*wgSession),
		current:   make(map[*peer]*wgSession),
		macKey:    wgcrypto.Hash(append([]byte("mac1----"), pub...)),
		cookieKey: wgcrypto.Hash(append([]byte("cookie--"), pub...)),
	}
	buf := make([]byte, 65535)
	next := time.Now()
	for {
		if !time.Now().Before(next) {
			r.expire()
			next = time.Now().Add(time.Second)
			socket.SetReadDeadline(next)
		}
		n, addr, err := socket.ReadFromUDPAddrPort(buf)
		if err != nil {
			if e, ok := err.(net.Error); ok && e.Timeout() {
				continue
			}
			return err
		}
		if n < 4 {
			continue
		}
		switch binary.LittleEndian.Uint32(buf[:4]) {
		case 1:
			if n == 148 {
				r.initiation(buf[:n], addr)
			}
		case 4:
			if n >= 32 && n <= 16+16+tunnelMTU+15 {
				r.transport(buf[:n], addr)
			}
		}
	}
}

func (r *wgReceiver) expire() {
	for id, k := range r.keys {
		k.peer.mu.Lock()
		revoked := k.peer.revoked
		k.peer.mu.Unlock()
		if revoked || time.Since(k.born) >= wgLifetime {
			delete(r.keys, id)
			k.peer.detach(k.link)
			if r.current[k.peer] == k {
				delete(r.current, k.peer)
			}
			if r.latest[k.peer] == k {
				delete(r.latest, k.peer)
			}
			continue
		}
		k.mu.Lock()
		keepalive := k.lastData.After(k.lastSent) && time.Since(k.lastSent) >= 10*time.Second && time.Since(k.lastData) >= 10*time.Second
		k.mu.Unlock()
		if keepalive && r.current[k.peer] == k {
			k.send(nil)
		}
	}
}

func (r *wgReceiver) admitted(msg []byte, addr netip.AddrPort) bool {
	tag := wgcrypto.MAC(r.macKey[:], msg[:116])
	if subtle.ConstantTimeCompare(tag[:], msg[116:132]) != 1 {
		return false
	}
	now := time.Now()
	if now.Sub(r.rateTime) >= time.Second {
		r.rateTime = now
		r.handshakes = 0
	}
	r.handshakes++
	if r.handshakes <= 64 {
		return true
	}
	if r.handshakes > 512 {
		return false
	}
	if now.Sub(r.secretTime) >= 2*time.Minute {
		if _, err := rand.Read(r.secret[:]); err != nil {
			return false
		}
		r.secretTime = now
	}
	address, _ := addr.MarshalBinary()
	cookie := wgcrypto.MAC(r.secret[:], address)
	mac2 := wgcrypto.MAC(cookie[:], msg[:132])
	if subtle.ConstantTimeCompare(mac2[:], msg[132:]) == 1 {
		return true
	}
	reply := make([]byte, 32, 64)
	reply[0] = 3
	copy(reply[4:8], msg[4:8])
	var iv [24]byte
	if _, err := rand.Read(iv[:]); err != nil {
		return false
	}
	copy(reply[8:], iv[:])
	reply = append(reply, wgcrypto.XSeal(r.cookieKey, iv, cookie[:], tag[:])...)
	r.socket.WriteToUDPAddrPort(reply, addr)
	return false
}

func (r *wgReceiver) initiation(msg []byte, addr netip.AddrPort) {
	if !r.admitted(msg, addr) {
		return
	}
	static := r.server.wgKey
	chain := wgcrypto.Hash([]byte("Noise_IKpsk2_25519_ChaChaPoly_BLAKE2s"))
	h := mix(chain, []byte("WireGuard v1 zx2c4 Jason@zx2c4.com"))
	h = mix(h, static.PublicKey().Bytes())
	eph := msg[8:40]
	h = mix(h, eph)
	chain = derive(chain, eph, 1)[0]
	shared, err := dh(static, eph)
	if err != nil {
		return
	}
	keys := derive(chain, shared, 2)
	pub, ok := wgcrypto.Open(keys[1], [12]byte{}, msg[40:88], h[:])
	if !ok {
		return
	}
	r.server.mu.RLock()
	p := r.server.wgPeers[[32]byte(pub)]
	r.server.mu.RUnlock()
	if p == nil {
		return
	}
	h = mix(h, msg[40:88])
	shared, err = dh(static, pub)
	if err != nil {
		return
	}
	keys = derive(keys[0], shared, 2)
	stamp, ok := wgcrypto.Open(keys[1], [12]byte{}, msg[88:116], h[:])
	if !ok || bytes.Compare(stamp, p.stamp[:]) <= 0 {
		return
	}
	h = mix(h, msg[88:116])
	chain = keys[0]
	e, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return
	}
	epub := e.PublicKey().Bytes()
	h = mix(h, epub)
	chain = derive(chain, epub, 1)[0]
	for _, remote := range [][]byte{eph, pub} {
		shared, err = dh(e, remote)
		if err != nil {
			return
		}
		chain = derive(chain, shared, 1)[0]
	}
	keys = derive(chain, p.psk[:], 3)
	h = mix(h, keys[1][:])
	empty := wgcrypto.Seal(keys[2], [12]byte{}, nil, h[:])
	transport := derive(keys[0], nil, 2)
	var id [4]byte
	if _, err = rand.Read(id[:]); err != nil {
		return
	}
	index := binary.LittleEndian.Uint32(id[:])
	if r.keys[index] != nil {
		return
	}
	k := &wgSession{peer: p, socket: r.socket, index: index, remote: binary.LittleEndian.Uint32(msg[4:8]), rx: transport[0], tx: transport[1], born: time.Now()}
	k.link = &tunnel{send: k.send}
	// Keep the confirmed key until the initiator proves it received the response.
	for oldID, old := range r.keys {
		if old.peer == p && !old.confirmed {
			delete(r.keys, oldID)
		}
	}
	copy(p.stamp[:], stamp)
	r.keys[index], r.latest[p] = k, k
	reply := make([]byte, 92)
	reply[0] = 2
	copy(reply[4:8], id[:])
	copy(reply[8:12], msg[4:8])
	copy(reply[12:44], epub)
	copy(reply[44:60], empty)
	macKey := wgcrypto.Hash(append([]byte("mac1----"), pub...))
	tag := wgcrypto.MAC(macKey[:], reply[:60])
	copy(reply[60:], tag[:])
	r.socket.WriteToUDPAddrPort(reply, addr)
}

func (r *wgReceiver) transport(msg []byte, addr netip.AddrPort) {
	k := r.keys[binary.LittleEndian.Uint32(msg[4:8])]
	count := binary.LittleEndian.Uint64(msg[8:16])
	if k == nil || count >= wgRejectCounter || time.Since(k.born) >= wgLifetime {
		return
	}
	data, ok := wgcrypto.Open(k.rx, nonce(count), msg[16:], nil)
	if !ok || !k.replay.accept(count) {
		return
	}
	if !k.confirmed {
		if r.latest[k.peer] != k || !k.peer.attach(k.link, addr) {
			return
		}
		k.confirmed = true
		prev := r.current[k.peer]
		r.current[k.peer] = k
		for id, old := range r.keys {
			if old.peer == k.peer && old != k && old != prev {
				delete(r.keys, id)
			}
		}
	}
	k.mu.Lock()
	k.addr = addr
	if len(data) > 0 {
		k.lastData = time.Now()
	}
	k.mu.Unlock()
	k.peer.updateRemote(addr)
	if active := r.current[k.peer]; len(data) > 0 && active != nil {
		k.peer.receive(active.link, data)
	}
}
