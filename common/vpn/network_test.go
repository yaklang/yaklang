package vpn

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/netstackvm"
)

func must[T any](t *testing.T, v T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	s, err := NewServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func testNetwork(t *testing.T, s *Server, name string) *Network {
	t.Helper()
	n, e := s.NewNetwork(name, "10.77.0.0/24")
	return must(t, n, e)
}

func testNode(t *testing.T, n *Network, name, ip string) *Node {
	t.Helper()
	v, e := n.NewNode(name, ip)
	return must(t, v, e)
}

func joinMemoryPeer(t *testing.T, n *Network, name string) (*netstackvm.NetworkVM, *peer, *tunnel) {
	t.Helper()
	const addr = "10.77.0.2"
	if _, err := n.IssueWireGuard(name, addr, "127.0.0.1:51820"); err != nil {
		t.Fatal(err)
	}
	p := n.peers[netip.MustParseAddr(addr)]
	ctx, cancel := context.WithCancel(n.server.ctx)
	client, err := netstackvm.NewNetworkVM(ctx, netstackvm.NetworkVMConfig{Address: netip.MustParsePrefix(addr + "/24")})
	if err != nil {
		t.Fatal(err)
	}
	client.PacketEndpoint().SetMTU(tunnelMTU)
	link := &tunnel{send: func(b []byte) { inject(client, b) }}
	if !p.attach(link, netip.AddrPort{}) {
		t.Fatal("grant not active")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			pkt := client.PacketEndpoint().ReadContext(ctx)
			if pkt == nil {
				return
			}
			v := pkt.ToView()
			pkt.DecRef()
			p.receive(link, v.AsSlice())
			v.Release()
		}
	}()
	t.Cleanup(func() { cancel(); <-done; client.Close() })
	return client, p, link
}

func readEcho(t *testing.T, vm *netstackvm.NetworkVM, endpoint string) (net.Conn, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := vm.DialContext(ctx, "tcp", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err = io.WriteString(c, "hello\n"); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return c, line
}

func TestServiceIdentityAndRevoke(t *testing.T) {
	s := newTestServer(t)
	a, b := testNetwork(t, s, "a"), testNetwork(t, s, "b")
	var calls atomic.Int32
	install := func(n *Network) *TCPService {
		node := testNode(t, n, "app", "10.77.0.11")
		svc, e := node.HandleTCP(8000, func(ctx context.Context, p PeerInfo, c net.Conn) {
			calls.Add(1)
			reader := bufio.NewReader(c)
			for {
				line, e := reader.ReadString('\n')
				if e != nil {
					return
				}
				fmt.Fprintf(c, "%s/%s/%s", p.Network, p.Name, line)
			}
		})
		return must(t, svc, e)
	}
	svc := install(a)
	install(b)
	if err := a.RouteTCP("10.77.0.100:7000", svc); err != nil {
		t.Fatal(err)
	}
	if err := b.RouteTCP("10.77.0.100:7000", svc); err == nil {
		t.Fatal("cross-network service accepted")
	}
	client, p, link := joinMemoryPeer(t, a, "first")
	other, _, _ := joinMemoryPeer(t, b, "other")
	c, line := readEcho(t, client, "10.77.0.100:7000")
	if line != "a/first/hello\n" {
		t.Fatal(line)
	}
	if _, line := readEcho(t, other, "10.77.0.11:8000"); line != "b/other/hello\n" {
		t.Fatal(line)
	}
	// A source not assigned to the authenticated peer must not instantiate a service stack.
	node := testNode(t, a, "fresh", "10.77.0.33")
	packet := make([]byte, 20)
	packet[0], packet[3] = 0x45, 20
	copy(packet[12:16], net.IPv4(10, 77, 0, 99).To4())
	copy(packet[16:20], node.addr.AsSlice())
	p.receive(link, packet)
	if len(node.replicas) != 0 {
		t.Fatal("accepted an unassigned source address")
	}
	copy(packet[12:16], p.info.Address.AsSlice())
	p.receive(&tunnel{}, packet)
	if len(node.replicas) != 0 {
		t.Fatal("accepted data before tunnel authentication")
	}
	if !a.RevokePeer("first") {
		t.Fatal("grant not revoked")
	}
	c.SetDeadline(time.Now().Add(time.Second))
	io.WriteString(c, "again\n")
	if _, err := bufio.NewReader(c).ReadByte(); err == nil {
		t.Fatal("revoked connection still active")
	}
	next, _, _ := joinMemoryPeer(t, a, "replacement")
	if _, line := readEcho(t, next, "10.77.0.11:8000"); line != "a/replacement/hello\n" {
		t.Fatal(line)
	}
	p.receive(link, packet)
	if len(node.replicas) != 0 || calls.Load() != 3 {
		t.Fatalf("old credential retained access, callbacks=%d", calls.Load())
	}
}

func TestClientProfileFilesAndIdentity(t *testing.T) {
	s := newTestServer(t)
	n := testNetwork(t, s, "original")
	wg, err := n.IssueWireGuard("wg", "10.77.0.2", "vpn.example:51820")
	if err != nil {
		t.Fatal(err)
	}
	ov, err := n.IssueOpenVPN("ov", "10.77.0.3", "vpn.example:1194")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	conf := filepath.Join(dir, "client.conf")
	ovpn := filepath.Join(dir, "client.ovpn")
	for name, data := range map[string]string{conf: wg, ovpn: ov} {
		if e := SaveClientProfile(name, data); e != nil {
			t.Fatal(e)
		}
		fi, e := os.Stat(name)
		if e != nil {
			t.Fatal(e)
		}
		if runtime.GOOS != "windows" && fi.Mode().Perm()&0077 != 0 {
			t.Fatal("client key is group/world accessible")
		}
	}
	id, err := s.ExportIdentity()
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewServerFromIdentity(id)
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()
	n2 := testNetwork(t, reloaded, "restored")
	if e := n2.LoadClientFile("wg", conf); e != nil {
		t.Fatal(e)
	}
	if e := n2.LoadClientFile("ov", ovpn, "10.77.0.3"); e != nil {
		t.Fatal(e)
	}
	if e := n2.LoadClientFile("duplicate", ovpn, "10.77.0.4"); e == nil {
		t.Fatal("duplicate certificate accepted")
	}
	if e := n2.LoadClientFile("ov", ovpn); e == nil {
		t.Fatal("missing pushed address")
	}
	if e := n2.LoadOpenVPNProfile("bad", "10.77.0.5", strings.Replace(ov, "proto udp", "proto tcp", 1)); e == nil {
		t.Fatal("unsupported transport accepted")
	}
	wrong := testNetwork(t, newTestServer(t), "different")
	if e := wrong.LoadWireGuardProfile("wrong", wg); e == nil {
		t.Fatal("wrong WireGuard server accepted")
	}
	if e := wrong.LoadOpenVPNProfile("wrong", "10.77.0.3", ov); e == nil {
		t.Fatal("wrong CA accepted")
	}
}

func TestStartRollsBackAndCloses(t *testing.T) {
	s := newTestServer(t)
	used, e := listenUDP("127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer used.Close()
	if e = s.Start(context.Background(), "127.0.0.1:0", used.LocalAddr().String()); e == nil {
		t.Fatal("expected second bind to fail")
	}
	if a, b := s.Endpoints(); a != "" || b != "" {
		t.Fatal(a, b)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if e = s.Start(ctx, "127.0.0.1:0", "127.0.0.1:0"); e != nil {
		t.Fatal(e)
	}
	cancel()
	select {
	case <-s.done:
	case <-time.After(3 * time.Second):
		t.Fatal("VPN listeners did not close")
	}
}

func TestTransportFailureClosesServer(t *testing.T) {
	s := newTestServer(t)
	if err := s.Start(context.Background(), "127.0.0.1:0", "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	s.ovpnSocket.Close()
	select {
	case <-s.done:
		if s.serveErr == nil {
			t.Fatal("lost the listener error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server is still running after a transport failed")
	}
}

func TestReplayWindow(t *testing.T) {
	var w replayWindow
	for _, n := range []uint64{0, 32, 7, 63, 64, 8191, 65, 8200} {
		if !w.accept(n) || w.accept(n) {
			t.Fatalf("failed replay at %d", n)
		}
	}
	for _, n := range []uint64{0, 7, 63, 64, 65} {
		if w.accept(n) {
			t.Fatalf("accepted replay %d", n)
		}
	}
	if !w.accept(20000) || w.accept(8200) {
		t.Fatal("incorrect replay window after jump")
	}
}
