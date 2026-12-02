package match

import (
	"net/netip"

	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
)

const (
	headerDirectionForward uint8 = 1 << iota
	headerDirectionReverse
)

// matcher ip
func ipMatcher(c *matchContext) error {
	nw := c.PK.NetworkLayer()
	if !c.Must(nw != nil) {
		return nil
	}
	var srcAddr, dstAddr netip.Addr
	switch network := nw.(type) {
	case *layers.IPv4:
		c.SetBuffer(modifier.IPv4HDR, network.LayerContents())
		if s := network.SrcIP.To4(); len(s) == 4 {
			srcAddr = netip.AddrFrom4([4]byte{s[0], s[1], s[2], s[3]})
		}
		if d := network.DstIP.To4(); len(d) == 4 {
			dstAddr = netip.AddrFrom4([4]byte{d[0], d[1], d[2], d[3]})
		}
	case *layers.IPv6:
		c.SetBuffer(modifier.IPv6HDR, extractIPv6HeaderChain(network))
		if s := network.SrcIP.To16(); len(s) == 16 {
			srcAddr = netip.AddrFrom16([16]byte(s)).Unmap()
		}
		if d := network.DstIP.To16(); len(d) == 16 {
			dstAddr = netip.AddrFrom16([16]byte(d)).Unmap()
		}
	}
	directions := uint8(0)
	if srcAddr.IsValid() && dstAddr.IsValid() {
		if c.Rule.SourceAddress.MatchAddr(srcAddr) && c.Rule.DestinationAddress.MatchAddr(dstAddr) {
			directions |= headerDirectionForward
		}
		if c.Rule.Direction == "<>" && c.Rule.SourceAddress.MatchAddr(dstAddr) && c.Rule.DestinationAddress.MatchAddr(srcAddr) {
			directions |= headerDirectionReverse
		}
	} else {
		flow := nw.NetworkFlow()
		srcStr, dstStr := flow.Src().String(), flow.Dst().String()
		if c.Rule.SourceAddress.Match(srcStr) && c.Rule.DestinationAddress.Match(dstStr) {
			directions |= headerDirectionForward
		}
		if c.Rule.Direction == "<>" && c.Rule.SourceAddress.Match(dstStr) && c.Rule.DestinationAddress.Match(srcStr) {
			directions |= headerDirectionReverse
		}
	}
	c.Value["headerDirections"] = directions
	c.Must(directions != 0)
	return nil
}

func isIPv6ExtHeader(next uint8) bool {
	switch next {
	case 0, // Hop-by-Hop Options
		43,  // Routing
		44,  // Fragment
		51,  // Authentication Header
		60,  // Destination Options
		135, // Mobility Header
		139, // Host Identity Protocol
		140: // Shim6
		return true
	default:
		return false
	}
}

// extractIPv6HeaderChain returns the 40-byte fixed IPv6 header followed by any
// contiguous IPv6 extension headers in the packet payload, matching Suricata's
// ipv6.hdr buffer semantics.
func extractIPv6HeaderChain(ipv6 *layers.IPv6) []byte {
	base := ipv6.LayerContents()
	if ipv6 == nil || !isIPv6ExtHeader(uint8(ipv6.NextHeader)) {
		return base
	}
	payload := ipv6.LayerPayload()
	next := uint8(ipv6.NextHeader)
	off := 0
	for i := 0; i < 16 && isIPv6ExtHeader(next); i++ {
		var hdrLen int
		switch next {
		case 44: // Fragment header is fixed 8 bytes
			hdrLen = 8
			if off+hdrLen > len(payload) {
				hdrLen = 0
			}
		case 51: // Authentication Header length is (Hdr Ext Len + 2) * 4 bytes
			if off+2 > len(payload) {
				break
			}
			hdrLen = (int(payload[off+1]) + 2) * 4
			if hdrLen < 8 || off+hdrLen > len(payload) {
				hdrLen = 0
			}
		default: // Hop-by-Hop, Routing, Destination, Mobility, HIP, Shim6: (Hdr Ext Len + 1) * 8 bytes
			if off+2 > len(payload) {
				break
			}
			hdrLen = (int(payload[off+1]) + 1) * 8
			if hdrLen < 8 || off+hdrLen > len(payload) {
				hdrLen = 0
			}
		}
		if hdrLen == 0 {
			break
		}
		next = payload[off]
		off += hdrLen
	}
	if off == 0 {
		return base
	}
	if len(base) > 0 && len(payload) >= off && cap(base) >= len(base)+off && &base[:len(base)+1][len(base)] == &payload[0] {
		return base[:len(base)+off]
	}
	out := make([]byte, 0, len(base)+off)
	out = append(out, base...)
	out = append(out, payload[:off]...)
	return out
}
