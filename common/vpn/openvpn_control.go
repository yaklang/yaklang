package vpn

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"net"
	"net/netip"
	"sync"
	"time"
)

const (
	ovSoftReset   = 3
	ovControl     = 4
	ovAck         = 5
	ovClientReset = 7
	ovServerReset = 8
	ovData        = 9
	ovWindow      = 32
)

type ovPacket struct {
	op, id      byte
	sid, ackSID [8]byte
	acks        []uint32
	sequence    uint32
	body        []byte
}

func parseControl(raw []byte) (p ovPacket, ok bool) {
	if len(raw) < 10 {
		return
	}
	p.op, p.id = raw[0]>>3, raw[0]&7
	switch p.op {
	case ovSoftReset, ovControl, ovAck, ovClientReset:
	default:
		return
	}
	copy(p.sid[:], raw[1:9])
	count := int(raw[9])
	raw = raw[10:]
	if count > 8 || len(raw) < 4*count {
		return p, false
	}
	for i := 0; i < count; i++ {
		p.acks = append(p.acks, binary.BigEndian.Uint32(raw))
		raw = raw[4:]
	}
	if count > 0 {
		if len(raw) < 8 {
			return p, false
		}
		copy(p.ackSID[:], raw[:8])
		raw = raw[8:]
	}
	if p.op == ovAck {
		return p, len(raw) == 0 && count > 0
	}
	if len(raw) < 4 || len(raw) > 4096 {
		return p, false
	}
	p.sequence = binary.BigEndian.Uint32(raw)
	p.body = raw[4:]
	return p, true
}

type outstanding struct {
	packet  []byte
	next    time.Time
	delay   time.Duration
	created time.Time
}
type ovFrame struct {
	body []byte
	op   byte
}

type ovKey struct {
	id             byte
	ctx            context.Context
	cancel         context.CancelFunc
	bridge, app    net.Conn
	input          chan []byte
	txNext, rxNext uint32
	pending        map[uint32]*outstanding
	reorder        map[uint32]ovFrame
	since, retire  time.Time
	data           *ovDataKeys
}

type ovEvent struct {
	key    *ovKey
	frame  []byte
	peer   *peer
	data   *ovDataKeys
	closed bool
}
type ovClient struct {
	server             *Server
	socket             *net.UDPConn
	addr               netip.AddrPort
	ctx                context.Context
	cancel             context.CancelFunc
	sid, remote        [8]byte
	peerID             uint32
	in                 chan []byte
	out                chan ovEvent
	keys               [8]*ovKey
	mu                 sync.Mutex
	active             *ovKey
	peer               *peer
	link               *tunnel
	lastSeen, lastPing time.Time
	workers            sync.WaitGroup
}

type ovClientID struct {
	addr netip.AddrPort
	sid  [8]byte
}

// Authenticate the reset round trip before allocating TLS or retransmission
// state. OpenVPN echoes the server session ID in its acknowledgement.
func resetCookie(secret [32]byte, id ovClientID, period int64) (sid [8]byte) {
	mac := hmac.New(sha256.New, secret[:])
	address, _ := id.addr.MarshalBinary()
	mac.Write(address)
	mac.Write(id.sid[:])
	mac.Write(binary.BigEndian.AppendUint64(nil, uint64(period)))
	copy(sid[:], mac.Sum(nil))
	return
}

func (s *Server) admitOpenVPN(socket *net.UDPConn, id ovClientID, p ovPacket) bool {
	if p.id != 0 || p.sid == ([8]byte{}) {
		return false
	}
	period := time.Now().Unix() / 30
	cookie := resetCookie(s.resetSecret, id, period)
	if p.op == ovClientReset {
		if p.sequence != 0 || len(p.acks) != 0 || len(p.body) != 0 {
			return false
		}
		respond := ovClient{sid: cookie, remote: p.sid}
		var zero uint32
		msg := binary.BigEndian.AppendUint32(respond.packet(ovServerReset, 0, &zero), 0)
		socket.WriteToUDPAddrPort(msg, id.addr)
		return false
	}
	if p.op != ovAck && p.op != ovControl || len(p.acks) == 0 {
		return false
	}
	old := resetCookie(s.resetSecret, id, period-1)
	return hmac.Equal(p.ackSID[:], cookie[:]) || hmac.Equal(p.ackSID[:], old[:])
}

func (s *Server) serveOpenVPN(socket *net.UDPConn) error {
	clients := map[ovClientID]*ovClient{}
	dataPeers := map[uint32]*ovClient{}
	ended := make(chan *ovClient, 256)
	var runs sync.WaitGroup
	defer func() {
		for _, c := range clients {
			c.cancel()
		}
		runs.Wait()
	}()
	buf := make([]byte, 65535)
	var nextPeer uint32
	clearEnded := func() {
		for {
			select {
			case c := <-ended:
				delete(clients, ovClientID{c.addr, c.remote})
				delete(dataPeers, c.peerID)
			default:
				return
			}
		}
	}
	for {
		n, addr, err := socket.ReadFromUDPAddrPort(buf)
		if err != nil {
			return err
		}
		clearEnded()
		if n < 4 || n > 8192 {
			continue
		}
		op := buf[0] >> 3
		var c *ovClient
		if op == ovData {
			id := binary.BigEndian.Uint32(buf[:4]) & 0x00ffffff
			c = dataPeers[id]
			if c == nil || c.addr != addr {
				continue
			}
		} else {
			p, ok := parseControl(buf[:n])
			if !ok {
				continue
			}
			id := ovClientID{addr, p.sid}
			c = clients[id]
			if c == nil {
				if len(clients) >= 256 || !s.admitOpenVPN(socket, id, p) {
					continue
				}
				nextPeer = nextPeer%0x00fffffe + 1
				for dataPeers[nextPeer] != nil {
					nextPeer = nextPeer%0x00fffffe + 1
				}
				ctx, cancel := context.WithCancel(s.ctx)
				c = &ovClient{
					server: s, socket: socket, ctx: ctx, cancel: cancel,
					addr: addr, remote: p.sid, peerID: nextPeer,
					in:       make(chan []byte, 64),
					out:      make(chan ovEvent, 32),
					lastSeen: time.Now(),
				}
				c.sid = p.ackSID
				c.link = &tunnel{send: c.send}
				clients[id], dataPeers[nextPeer] = c, c
				runs.Add(1)
				go func(client *ovClient) {
					defer runs.Done()
					client.run()
					select {
					case ended <- client:
					case <-s.ctx.Done():
					}
				}(c)
			}
		}
		packet := append([]byte(nil), buf[:n]...)
		select {
		case c.in <- packet:
		default:
		} // Reliable control frames will be retransmitted.
	}
}

func (c *ovClient) emit(k *ovKey, event ovEvent) {
	event.key = k
	select {
	case c.out <- event:
	case <-k.ctx.Done():
	}
}

func (c *ovClient) newKey(id, reset byte) *ovKey {
	if old := c.keys[id]; old != nil {
		c.closeKey(old)
	}
	ctx, cancel := context.WithCancel(c.ctx)
	app, bridge := net.Pipe()
	k := &ovKey{
		id: id, ctx: ctx, cancel: cancel,
		app: app, bridge: bridge,
		input:   make(chan []byte, ovWindow),
		pending: make(map[uint32]*outstanding),
		reorder: make(map[uint32]ovFrame),
		since:   time.Now(),
	}
	c.keys[id] = k
	if reset != 0 {
		c.queue(k, reset, nil)
	} else {
		// Sequence zero was exchanged in the stateless reset.
		k.rxNext, k.txNext = 1, 1
	}
	c.workers.Add(3)
	go func() {
		defer c.workers.Done()
		for {
			select {
			case raw := <-k.input:
				if _, err := bridge.Write(raw); err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		defer c.workers.Done()
		buf := make([]byte, 1000)
		for {
			n, err := bridge.Read(buf)
			if err != nil {
				return
			}
			c.emit(k, ovEvent{frame: append([]byte(nil), buf[:n]...)})
		}
	}()
	go func() { defer c.workers.Done(); c.negotiate(k); c.emit(k, ovEvent{closed: true}) }()
	return k
}

func (c *ovClient) closeKey(k *ovKey) {
	c.mu.Lock()
	if c.active == k {
		c.active = nil
	}
	c.mu.Unlock()
	k.cancel()
	k.bridge.Close()
	k.app.Close()
	c.keys[k.id] = nil
}

func (c *ovClient) packet(op, id byte, ack *uint32) []byte {
	msg := make([]byte, 10, 1024)
	msg[0] = op<<3 | id
	copy(msg[1:9], c.sid[:])
	if ack != nil {
		msg[9] = 1
		msg = binary.BigEndian.AppendUint32(msg, *ack)
		msg = append(msg, c.remote[:]...)
	}
	return msg
}

func (c *ovClient) queue(k *ovKey, op byte, body []byte) {
	if len(k.pending) >= 64 || k.txNext == ^uint32(0) {
		c.cancel()
		return
	}
	msg := binary.BigEndian.AppendUint32(c.packet(op, k.id, nil), k.txNext)
	msg = append(msg, body...)
	now := time.Now()
	k.pending[k.txNext] = &outstanding{msg, now.Add(400 * time.Millisecond), 400 * time.Millisecond, now}
	k.txNext++
	c.socket.WriteToUDPAddrPort(msg, c.addr)
}

func (c *ovClient) control(raw []byte) {
	p, ok := parseControl(raw)
	if !ok || p.sid != c.remote || len(p.acks) > 0 && p.ackSID != c.sid {
		return
	}
	k := c.keys[p.id]
	if k == nil {
		switch {
		case p.op == ovClientReset && p.id == 0 && c.peer == nil && p.sequence == 0:
			k = c.newKey(0, ovServerReset)
		case p.op == ovSoftReset && p.sequence == 0 && c.active != nil && p.id == nextOVKey(c.active.id):
			k = c.newKey(p.id, ovSoftReset)
		default:
			return
		}
	}
	for _, ack := range p.acks {
		delete(k.pending, ack)
	}
	if p.op == ovAck {
		return
	}
	if p.sequence >= k.rxNext && p.sequence-k.rxNext >= ovWindow {
		return
	}
	c.socket.WriteToUDPAddrPort(c.packet(ovAck, k.id, &p.sequence), c.addr)
	if p.sequence < k.rxNext {
		return
	}
	k.reorder[p.sequence] = ovFrame{p.body, p.op}
	for {
		frame, ok := k.reorder[k.rxNext]
		if !ok {
			return
		}
		delete(k.reorder, k.rxNext)
		k.rxNext++
		if frame.op == ovControl && len(frame.body) > 0 {
			select {
			case k.input <- frame.body:
			default:
				c.cancel()
				return
			}
		}
	}
}

func nextOVKey(id byte) byte { return id%7 + 1 }

func (c *ovClient) event(e ovEvent) {
	k := e.key
	if c.keys[k.id] != k {
		return
	}
	switch {
	case e.closed:
		if c.active == k || c.peer == nil {
			c.cancel()
		} else {
			c.closeKey(k)
		}
	case e.frame != nil:
		c.queue(k, ovControl, e.frame)
	case e.data != nil:
		if c.peer != nil && c.peer != e.peer {
			c.cancel()
			return
		}
		if !e.peer.attach(c.link, c.addr) {
			c.cancel()
			return
		}
		if old := c.active; old != nil {
			old.retire = time.Now().Add(30 * time.Second)
		}
		c.mu.Lock()
		k.data = e.data
		c.active = k
		c.mu.Unlock()
		c.peer = e.peer
		c.lastSeen = time.Now()
	}
}

func (c *ovClient) tick(now time.Time) {
	timeout := 2 * time.Minute
	if c.peer == nil {
		timeout = 30 * time.Second
	}
	if now.Sub(c.lastSeen) > timeout {
		c.cancel()
		return
	}
	if c.peer != nil {
		c.peer.mu.Lock()
		revoked := c.peer.revoked
		c.peer.mu.Unlock()
		if revoked {
			c.cancel()
			return
		}
	}
	for _, k := range c.keys {
		if k == nil {
			continue
		}
		if !k.retire.IsZero() && now.After(k.retire) || k.data == nil && now.Sub(k.since) > 30*time.Second {
			c.closeKey(k)
			continue
		}
		for _, p := range k.pending {
			if now.Sub(p.created) > 30*time.Second {
				c.cancel()
				return
			}
			if !now.Before(p.next) {
				c.socket.WriteToUDPAddrPort(p.packet, c.addr)
				p.delay = min(4*time.Second, 2*p.delay)
				p.next = now.Add(p.delay)
			}
		}
	}
	if k := c.active; k != nil {
		if now.Sub(k.since) > time.Hour+2*time.Minute {
			c.cancel()
			return
		}
		if now.Sub(k.since) >= time.Hour && c.keys[nextOVKey(k.id)] == nil {
			c.newKey(nextOVKey(k.id), ovSoftReset)
		}
		if now.Sub(c.lastPing) > 10*time.Second {
			c.send(ovPing[:])
			c.lastPing = now
		}
	}
}

func (c *ovClient) run() {
	c.newKey(0, 0)
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	defer func() {
		c.cancel()
		if c.peer != nil {
			c.peer.detach(c.link)
		}
		for _, k := range c.keys {
			if k != nil {
				c.closeKey(k)
			}
		}
		c.workers.Wait()
	}()
	for {
		select {
		case <-c.ctx.Done():
			return
		case now := <-tick.C:
			c.tick(now)
		case e := <-c.out:
			c.event(e)
		case raw := <-c.in:
			if raw[0]>>3 == ovData {
				c.receive(raw)
			} else {
				c.control(raw)
			}
		}
	}
}
