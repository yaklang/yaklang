package yak

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// Exercise the callback through the Yak VM, including a virtual IP alias.
func TestVPNYakService(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	dir := t.TempDir()
	_, err := NewScriptEngine(1).ExecuteExWithContext(ctx, `
s = vpn.NewServer()~
defer s.Close()
lan = s.NewNetwork("example", "10.77.0.0/24")~
app = lan.NewNode("app", "10.77.0.11")~
service = app.HandleTCP(9000, func(ctx, peer, conn) {
    conn.Write([]byte("hello from Yak\n"))~
})~
lan.RouteTCP("10.77.0.100:7000", service)~
caller = lan.NewNode("caller", "10.77.0.12")~
c = caller.DialContext(context.Seconds(15), "tcp", "10.77.0.100:7000")~
defer c.Close()
assert string(io.ReadAll(c)~) == "hello from Yak\n"
wg = lan.IssueWireGuard("alice", "10.77.0.2", "127.0.0.1:51820")~
ovpn = lan.IssueOpenVPN("bob", "10.77.0.3", "127.0.0.1:1194")~
vpn.SaveClientProfile(param("wg"), wg)~
vpn.SaveClientProfile(param("ovpn"), ovpn)~
restarted = vpn.NewServerFromIdentity(s.ExportIdentity()~)~
defer restarted.Close()
restored = restarted.NewNetwork("example", "10.77.0.0/24")~
restored.LoadClientFile("alice", param("wg"))~
restored.LoadClientFile("bob", param("ovpn"), "10.77.0.3")~
`, map[string]interface{}{"wg": filepath.Join(dir, "alice.conf"), "ovpn": filepath.Join(dir, "bob.ovpn")})
	if err != nil {
		t.Fatal(err)
	}
}
