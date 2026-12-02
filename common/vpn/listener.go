package vpn

import (
	"errors"
	"net"
	"net/netip"

	"github.com/yaklang/yaklang/common/netstackvm"
)

// serviceListener fans the node's internal listener and its credential-bound
// listeners into one application-facing net.Listener.
type serviceListener struct {
	node     *Node
	port     int
	incoming chan net.Conn
	done     chan struct{}
	sources  map[*netstackvm.NetworkVM]net.Listener // guarded by node.mu
}

func (l *serviceListener) Addr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.AddrPortFrom(l.node.addr, uint16(l.port)))
}

func (l *serviceListener) Accept() (net.Conn, error) {
	for {
		select {
		case <-l.done:
			return nil, net.ErrClosed
		case <-l.node.network.server.ctx.Done():
			return nil, net.ErrClosed
		case c := <-l.incoming:
			select {
			case <-l.done:
				c.Close()
				return nil, net.ErrClosed
			default:
			}
			if pc, ok := c.(*peerConn); ok && pc.peer.ctx.Err() != nil {
				c.Close()
				continue
			}
			return c, nil
		}
	}
}

func (l *serviceListener) Close() error {
	l.node.mu.Lock()
	defer l.node.mu.Unlock()
	if l.node.listeners[l.port] == l {
		l.closeLocked()
	}
	return nil
}

func (l *serviceListener) closeLocked() {
	delete(l.node.listeners, l.port)
	close(l.done)
	for vm := range l.sources {
		l.unbind(vm)
	}
}

func (l *serviceListener) unbind(vm *netstackvm.NetworkVM) {
	if listener := l.sources[vm]; listener != nil {
		listener.Close()
		delete(l.sources, vm)
	}
}

func (l *serviceListener) bind(vm *netstackvm.NetworkVM, p *peer) error {
	src, err := vm.ListenTCP(l.Addr().String())
	if err != nil {
		return err
	}
	l.sources[vm] = src
	ctx := l.node.network.server.ctx
	if p != nil {
		ctx = p.ctx
	}
	go func() {
		for {
			c, err := src.Accept()
			if err != nil {
				return
			}
			if p != nil {
				p.mu.Lock()
				if p.revoked || p.tunnel == nil {
					p.mu.Unlock()
					c.Close()
					continue
				}
				pc := &peerConn{Conn: c, peer: p}
				p.conns[pc] = struct{}{}
				p.mu.Unlock()
				c = pc
			}
			select {
			case l.incoming <- c:
			case <-ctx.Done():
				c.Close()
				return
			case <-l.done:
				c.Close()
				return
			}
		}
	}()
	return nil
}

// ListenTCP returns a listener for in-memory services, including http.Server.Serve.
func (node *Node) ListenTCP(port int) (net.Listener, error) {
	if port < 1 || port > 65535 {
		return nil, errors.New("invalid TCP port")
	}
	node.mu.Lock()
	defer node.mu.Unlock()
	if node.listeners[port] != nil {
		return nil, errors.New("virtual port is already in use")
	}
	l := &serviceListener{node: node, port: port, incoming: make(chan net.Conn), done: make(chan struct{}), sources: make(map[*netstackvm.NetworkVM]net.Listener)}
	node.listeners[port] = l
	if err := l.bind(node.vm, nil); err != nil {
		l.closeLocked()
		return nil, err
	}
	for p, vm := range node.replicas {
		if p.ctx.Err() != nil {
			continue
		}
		if err := l.bind(vm, p); err != nil {
			l.closeLocked()
			return nil, err
		}
	}
	return l, nil
}
