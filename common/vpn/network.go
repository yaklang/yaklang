// Package vpn serves authenticated WireGuard and OpenVPN peers on isolated,
// in-process IPv4 networks. Only the two VPN transports bind host sockets.
package vpn

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"sync"

	"github.com/yaklang/yaklang/common/lowtun/netstack/gvisor/pkg/buffer"
	"github.com/yaklang/yaklang/common/lowtun/netstack/gvisor/pkg/tcpip/header"
	"github.com/yaklang/yaklang/common/lowtun/netstack/gvisor/pkg/tcpip/stack"
	"github.com/yaklang/yaklang/common/netstackvm"
)

const tunnelMTU = 1380

type PeerInfo struct {
	Name     string
	Network  string
	Protocol string
	Address  netip.Addr
}

type TCPHandler func(context.Context, PeerInfo, net.Conn)

type Network struct {
	server *Server
	name   string
	prefix netip.Prefix
	mu     sync.RWMutex
	nodes  map[netip.Addr]*Node
	peers  map[netip.Addr]*peer
}

type Node struct {
	network   *Network
	name      string
	addr      netip.Addr
	vm        *netstackvm.NetworkVM
	mu        sync.Mutex
	replicas  map[*peer]*netstackvm.NetworkVM
	listeners map[int]*serviceListener
}

type TCPService struct {
	network *Network
	handler TCPHandler
}

type peer struct {
	ctx           context.Context
	cancel        context.CancelFunc
	info          PeerInfo
	network       *Network
	mu            sync.Mutex
	revoked       bool
	conns         map[*peerConn]struct{}
	tunnel        *tunnel
	wgPublic, psk [32]byte
	stamp         [12]byte // guarded by the WireGuard intake loop
	certID        [32]byte
}

type tunnel struct{ send func([]byte) }

func (s *Server) NewNetwork(name, cidr string) (*Network, error) {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil || !prefix.Addr().Is4() || prefix.Bits() > 30 || prefix != prefix.Masked() || !prefix.Addr().IsGlobalUnicast() {
		return nil, fmt.Errorf("invalid IPv4 network %q", cidr)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return nil, net.ErrClosed
	}
	if name == "" || s.networks[name] != nil {
		return nil, fmt.Errorf("empty or duplicate network name %q", name)
	}
	n := &Network{server: s, name: name, prefix: prefix, nodes: make(map[netip.Addr]*Node), peers: make(map[netip.Addr]*peer)}
	s.networks[name] = n
	return n, nil
}

func (n *Network) address(text string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(text)
	if err != nil || !addr.Is4() || !addr.IsGlobalUnicast() || !n.prefix.Contains(addr) || addr == n.prefix.Addr() || !n.prefix.Contains(addr.Next()) {
		return netip.Addr{}, fmt.Errorf("%q is not a usable address in %s", text, n.prefix)
	}
	return addr, nil
}

func (n *Network) NewNode(name, address string) (*Node, error) {
	addr, err := n.address(address)
	if err != nil {
		return nil, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.newNodeLocked(name, addr)
}

func (n *Network) newNodeLocked(name string, addr netip.Addr) (*Node, error) {
	if n.nodes[addr] != nil || n.peers[addr] != nil {
		return nil, fmt.Errorf("address %s is already assigned", addr)
	}
	vm, err := netstackvm.NewNetworkVM(n.server.ctx, netstackvm.NetworkVMConfig{Mode: netstackvm.NetworkIsolated, Address: netip.PrefixFrom(addr, n.prefix.Bits())})
	if err != nil {
		return nil, err
	}
	vm.PacketEndpoint().SetMTU(tunnelMTU)
	node := &Node{network: n, name: name, addr: addr, vm: vm, replicas: make(map[*peer]*netstackvm.NetworkVM), listeners: make(map[int]*serviceListener)}
	n.nodes[addr] = node
	go node.transmit(n.server.ctx, vm, nil)
	return node, nil
}

func packetAddresses(raw []byte) (src, dst netip.Addr, packet []byte) {
	if len(raw) < 20 || raw[0]>>4 != 4 {
		return
	}
	hlen := int(raw[0]&15) * 4
	size := int(raw[2])<<8 | int(raw[3])
	if hlen < 20 || size < hlen || size > len(raw) {
		return
	}
	return netip.AddrFrom4([4]byte(raw[12:16])), netip.AddrFrom4([4]byte(raw[16:20])), raw[:size]
}

func inject(vm *netstackvm.NetworkVM, data []byte) {
	pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(bytes.Clone(data))})
	vm.PacketEndpoint().InjectInbound(header.IPv4ProtocolNumber, pkt)
	pkt.DecRef()
}

func (node *Node) transmit(ctx context.Context, vm *netstackvm.NetworkVM, principal *peer) {
	n := node.network
	for {
		pkt := vm.PacketEndpoint().ReadContext(ctx)
		if pkt == nil {
			return
		}
		view := pkt.ToView()
		pkt.DecRef()
		src, dst, raw := packetAddresses(view.AsSlice())
		if src == node.addr {
			if principal != nil {
				if dst == principal.info.Address {
					principal.write(raw)
				}
			} else {
				n.mu.RLock()
				target := n.nodes[dst]
				n.mu.RUnlock()
				if target != nil {
					inject(target.vm, raw)
				}
			}
		}
		view.Release()
	}
}

func (p *peer) attach(t *tunnel) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.revoked {
		return false
	}
	p.tunnel = t
	return true
}

func (p *peer) detach(t *tunnel) {
	p.mu.Lock()
	if p.tunnel == t {
		p.tunnel = nil
	}
	p.mu.Unlock()
}

func (p *peer) receive(t *tunnel, data []byte) {
	src, dst, raw := packetAddresses(data)
	if src != p.info.Address {
		return
	}
	n := p.network
	n.mu.RLock()
	node := n.nodes[dst]
	n.mu.RUnlock()
	if node == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.revoked && p.tunnel == t {
		if vm, err := node.stackFor(p); err == nil {
			inject(vm, raw)
		}
	}
}

func (p *peer) write(raw []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.revoked && p.tunnel != nil {
		p.tunnel.send(raw)
	}
}

type peerConn struct {
	net.Conn
	peer *peer
	once sync.Once
}

func (c *peerConn) Close() error {
	var err error
	c.once.Do(func() {
		err = c.Conn.Close()
		c.peer.mu.Lock()
		delete(c.peer.conns, c)
		c.peer.mu.Unlock()
	})
	return err
}

// A credential owns its TCP state, including half-open connections and queued
// packets. Reassigning the tunnel address cannot transfer these to a new peer.
func (node *Node) stackFor(p *peer) (*netstackvm.NetworkVM, error) {
	node.mu.Lock()
	defer node.mu.Unlock()
	if err := p.ctx.Err(); err != nil {
		return nil, err
	}
	if vm := node.replicas[p]; vm != nil {
		return vm, nil
	}
	vm, err := netstackvm.NewNetworkVM(p.ctx, netstackvm.NetworkVMConfig{Mode: netstackvm.NetworkIsolated, Address: netip.PrefixFrom(node.addr, node.network.prefix.Bits())})
	if err != nil {
		return nil, err
	}
	vm.PacketEndpoint().SetMTU(tunnelMTU)
	for _, l := range node.listeners {
		if err = l.bind(vm, p); err != nil {
			for _, other := range node.listeners {
				other.unbind(vm)
			}
			vm.Close()
			return nil, err
		}
	}
	node.replicas[p] = vm
	go node.transmit(p.ctx, vm, p)
	return vm, nil
}

func (node *Node) removePeer(p *peer) {
	node.mu.Lock()
	vm := node.replicas[p]
	delete(node.replicas, p)
	for _, l := range node.listeners {
		l.unbind(vm)
	}
	node.mu.Unlock()
	if vm != nil {
		vm.Close()
	}
}

func (node *Node) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if ap, err := netip.ParseAddrPort(address); err == nil {
		n := node.network
		n.mu.RLock()
		p := n.peers[ap.Addr()]
		n.mu.RUnlock()
		if p != nil {
			vm, err := node.stackFor(p)
			if err != nil {
				return nil, err
			}
			return vm.DialContext(ctx, network, address)
		}
	}
	return node.vm.DialContext(ctx, network, address)
}

// HandleTCP dispatches accepted connections concurrently and closes them on return.
func (node *Node) HandleTCP(port int, handler TCPHandler) (*TCPService, error) {
	if handler == nil {
		return nil, errors.New("nil TCP handler")
	}
	service := &TCPService{node.network, handler}
	if err := service.listen(node, port); err != nil {
		return nil, err
	}
	return service, nil
}

func (svc *TCPService) listen(node *Node, port int) error {
	ln, err := node.ListenTCP(port)
	if err != nil {
		return err
	}
	go func() {
		defer ln.Close()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				defer func() {
					if recovered := recover(); recovered != nil {
						log.Printf("vpn: TCP handler panicked on %s: %v", c.LocalAddr(), recovered)
					}
				}()
				ctx := svc.network.server.ctx
				info := PeerInfo{Network: svc.network.name, Protocol: "internal"}
				if conn, ok := c.(*peerConn); ok {
					info = conn.peer.info
					ctx = conn.peer.ctx
				} else if a, e := netip.ParseAddrPort(c.RemoteAddr().String()); e == nil {
					info.Address = a.Addr()
				}
				svc.handler(ctx, info, c)
			}(c)
		}
	}()
	return nil
}

// RouteTCP binds a virtual IP:port to a service in this network.
func (n *Network) RouteTCP(address string, service *TCPService) error {
	if service == nil || service.network != n {
		return errors.New("service belongs to a different network")
	}
	ap, err := netip.ParseAddrPort(address)
	if err != nil || ap.Port() == 0 {
		return fmt.Errorf("invalid virtual TCP route %q", address)
	}
	if _, err = n.address(ap.Addr().String()); err != nil {
		return err
	}
	n.mu.Lock()
	node := n.nodes[ap.Addr()]
	if node == nil {
		node, err = n.newNodeLocked(ap.Addr().String(), ap.Addr())
	}
	n.mu.Unlock()
	if err != nil {
		return err
	}
	return service.listen(node, int(ap.Port()))
}
