package netstackvm

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAddrsContainIPv4(t *testing.T) {
	ipv6 := &net.IPNet{
		IP:   net.ParseIP("fe80::1"),
		Mask: net.CIDRMask(64, 128),
	}
	ipv4 := &net.IPNet{
		IP:   net.ParseIP("192.168.1.10"),
		Mask: net.CIDRMask(24, 32),
	}
	assert.False(t, addrsContainIPv4(nil))
	assert.False(t, addrsContainIPv4([]net.Addr{ipv6}))
	assert.True(t, addrsContainIPv4([]net.Addr{ipv6, ipv4}))
}
