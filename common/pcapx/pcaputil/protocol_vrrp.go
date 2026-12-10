package pcaputil

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
)

const ipProtocolVRRP layers.IPProtocol = 112

func onesComplementChecksum(parts ...[]byte) uint16 {
	var sum uint32
	for _, b := range parts {
		for i := 0; i+1 < len(b); i += 2 {
			sum += uint32(binary.BigEndian.Uint16(b[i : i+2]))
		}
		if len(b)%2 == 1 {
			sum += uint32(b[len(b)-1]) << 8
		}
	}
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func vrrpChecksumValid(w []byte, version uint8, srcIP, dstIP net.IP, ipv6 bool) bool {
	if version == 2 {
		return onesComplementChecksum(w) == 0
	}
	// RFC 5798 section 5.2.8: VRRPv3 checksum includes IPv4 or IPv6 pseudo-header.
	if ipv6 {
		src16, dst16 := srcIP.To16(), dstIP.To16()
		if len(src16) != 16 || len(dst16) != 16 {
			return false
		}
		var pseudo [40]byte
		copy(pseudo[0:16], src16)
		copy(pseudo[16:32], dst16)
		binary.BigEndian.PutUint32(pseudo[32:36], uint32(len(w)))
		pseudo[39] = byte(ipProtocolVRRP)
		return onesComplementChecksum(pseudo[:], w) == 0
	}
	src4, dst4 := srcIP.To4(), dstIP.To4()
	if len(src4) != 4 || len(dst4) != 4 || len(w) > 0xffff {
		return false
	}
	var pseudo [12]byte
	copy(pseudo[0:4], src4)
	copy(pseudo[4:8], dst4)
	pseudo[9] = byte(ipProtocolVRRP)
	binary.BigEndian.PutUint16(pseudo[10:12], uint16(len(w)))
	return onesComplementChecksum(pseudo[:], w) == 0
}

// decodeVRRPWire dissects RFC 3768 VRRPv2 (IPv4) and RFC 5798 VRRPv3 (IPv4/IPv6).
// Advertised virtual routers, priorities and authentication octets are passive
// observations only; no router election, failover or authentication is inferred.
func decodeVRRPWire(w []byte, ipv6 bool, srcIP, dstIP net.IP, maxElements int) (map[string]any, string, error) {
	if len(w) < 8 {
		return nil, "", protocolError(ErrNeedMore, "VRRP fixed header requires at least 8 bytes")
	}
	version := w[0] >> 4
	msgType := w[0] & 0x0f
	if version != 2 && version != 3 {
		return nil, "", protocolError(ErrUnsupportedFeature, "VRRP version %d is not selected (supported: 2, 3)", version)
	}
	if version == 2 && ipv6 {
		return nil, "", protocolError(ErrMalformedMessage, "VRRPv2 is defined only over IPv4")
	}
	if msgType != 1 {
		return nil, "", protocolError(ErrMalformedMessage, "VRRP type %d is invalid (expected 1 Advertisement)", msgType)
	}
	vrid := w[1]
	if vrid == 0 {
		return nil, "", protocolError(ErrMalformedMessage, "VRRP Virtual Router ID must be 1..255")
	}
	priority := w[2]
	count := int(w[3])
	if count == 0 {
		return nil, "", protocolError(ErrMalformedMessage, "VRRP Count IP Addrs must be at least 1")
	}
	if maxElements > 0 && count > maxElements {
		return nil, "", protocolError(ErrResourceExceeded, "VRRP address count %d exceeds collection budget", count)
	}
	checksum := binary.BigEndian.Uint16(w[6:8])
	fields := map[string]any{
		"Version":           version,
		"Type":              msgType,
		"Packet Name":       "Advertisement",
		"Virtual Router ID": vrid,
		"Priority":          priority,
		"Address Count":     uint8(count),
		"Checksum":          checksum,
		"Observation":       "unverified-router-advertisement",
	}

	var addrSize, expected int
	var adverSummary string
	if version == 2 {
		authType := w[4]
		adverInt := w[5]
		addrSize = 4
		expected = 8 + count*addrSize + 8
		fields["Auth Type"] = authType
		fields["Adver Interval"] = uint16(adverInt)
		fields["Adver Interval Unit"] = "seconds"
		adverSummary = fmt.Sprintf("%ds", adverInt)
	} else {
		rsvd := w[4] >> 4
		adverInt := binary.BigEndian.Uint16(w[4:6]) & 0x0fff
		addrSize = 4
		if ipv6 {
			addrSize = 16
		}
		expected = 8 + count*addrSize
		fields["Reserved"] = rsvd
		fields["Adver Interval"] = adverInt
		fields["Adver Interval Unit"] = "centiseconds"
		adverSummary = fmt.Sprintf("%dcs", adverInt)
	}

	if len(w) < expected {
		return nil, "", protocolError(ErrNeedMore, "VRRPv%d message requires %d bytes, got %d", version, expected, len(w))
	}
	if len(w) > expected {
		return nil, "", protocolError(ErrMalformedMessage, "VRRPv%d message has %d trailing bytes beyond %d declared bytes", version, len(w)-expected, expected)
	}

	addrs := make([]string, 0, count)
	for i := 0; i < count; i++ {
		off := 8 + i*addrSize
		addrs = append(addrs, net.IP(w[off:off+addrSize]).String())
	}
	if ipv6 {
		fields["IPv6 Addresses"] = addrs
	} else {
		fields["IPv4 Addresses"] = addrs
	}
	if version == 2 {
		authOff := 8 + count*addrSize
		fields["Auth Data"] = bytes.Clone(w[authOff : authOff+8])
		fields["Authentication Verified"] = false
	}
	validChecksum := vrrpChecksumValid(w, version, srcIP, dstIP, ipv6)
	fields["Checksum Valid"] = validChecksum

	summary := fmt.Sprintf("VRRPv%d Advertisement · VRID=%d Prio=%d Int=%s · %d VIP (%s)",
		version, vrid, priority, adverSummary, count, addrs[0])
	if !validChecksum {
		summary += " · bad checksum"
	}
	return fields, summary, nil
}

func declaredVRRPWire(p gopacket.Packet) (wire []byte, srcIP, dstIP net.IP, ipv6, selected bool) {
	if p.ErrorLayer() != nil {
		return nil, nil, nil, false, false
	}
	for _, layer := range p.Layers() {
		switch v := layer.(type) {
		case *layers.IPv4:
			if v.Protocol != ipProtocolVRRP || v.FragOffset != 0 || v.Flags&layers.IPv4MoreFragments != 0 {
				continue
			}
			return v.LayerPayload(), v.SrcIP, v.DstIP, false, true
		case *layers.IPv6:
			next := v.NextHeader
			payload := v.LayerPayload()
			if v.HopByHop != nil {
				next = v.HopByHop.NextHeader
				payload = v.HopByHop.LayerPayload()
			}
			if next == ipProtocolVRRP {
				return payload, v.SrcIP, v.DstIP, true, true
			}
		case *layers.UDP, *layers.TCP, *layers.ICMPv4, *layers.ICMPv6, *layers.IPv6Fragment:
			return nil, nil, nil, false, false
		}
	}
	return nil, nil, nil, false, false
}

func (a *binParser) observeVRRP(p gopacket.Packet, evidence captureEvidence) bool {
	if evidence.normalizedTunnels != 0 {
		return false
	}
	wire, srcIP, dstIP, ipv6, selected := declaredVRRPWire(p)
	if !selected {
		return false
	}
	ci := p.Metadata().CaptureInfo
	limit := min(a.budget.MaxFrameBytes, a.config.MaxMessageBytes)
	e := &ProtocolEvent{
		Protocol:             "vrrp",
		Transport:            "network",
		Domain:               evidence.Ref.Domain,
		Timestamp:            ci.Timestamp,
		Source:               srcIP.String(),
		Destination:          dstIP.String(),
		Rule:                 "vrrp",
		Entry:                "VRRPFields",
		Profile:              "vrrp-v2-v3-advertisement",
		Admission:            "observed-IP-protocol-112",
		Completeness:         "message",
		SourceBytes:          networkObservationSource(evidence),
		CarrierLayers:        append([]string(nil), evidence.carrierLayers...),
		nativeSessionMessage: true,
	}
	if len(wire) > limit || len(p.Data()) > limit {
		e.Length, e.Completeness = len(wire), "limited"
		a.finishProtocolDatagram(e, nil, nil, protocolError(ErrResourceExceeded, "VRRP message exceeds parser byte budget"))
		a.messageBytes.Add(uint64(len(wire)))
		a.limited.Add(uint64(len(wire)))
		a.emit(e)
		return true
	}
	var err error
	if ci.CaptureLength < ci.Length {
		err = protocolError(ErrNeedMore, "VRRP capture is truncated; complete message is not proved")
	}
	var fields map[string]any
	var summary string
	if err == nil {
		fields, summary, err = decodeVRRPWire(wire, ipv6, srcIP, dstIP, a.budget.MaxCollectionElements)
	}
	if fields != nil {
		e.Session = fields
		e.semanticFields = cloneSession(fields)
		e.semanticSession = cloneSession(fields)
	}
	a.finishProtocolDatagram(e, wire, nil, err)
	if err != nil {
		e.Completeness = e.Status
	} else {
		e.Admission = "observed-IP-protocol-112-and-complete-vrrp-grammar"
		e.Summary = summary
	}
	a.emit(e)
	return true
}
