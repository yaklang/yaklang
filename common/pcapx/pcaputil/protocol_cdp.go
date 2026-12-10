package pcaputil

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"strings"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
)

func cdpEthernetCarrier(eth *layers.Ethernet) (wire []byte, selected bool, err error) {
	if len(eth.Contents) < 14 {
		return nil, false, nil
	}
	n := int(binary.BigEndian.Uint16(eth.Contents[12:14]))
	p := eth.Payload
	for depth := 0; n == 0x8100 || n == 0x88a8; depth++ {
		if depth >= 4 || len(p) < 4 {
			return nil, false, nil
		}
		n, p = int(binary.BigEndian.Uint16(p[2:4])), p[4:]
	}
	if n > 1500 || len(p) < 8 {
		return nil, false, nil
	}
	// LLC/SNAP: DSAP=0xaa, SSAP=0xaa, Control=0x03, OUI=00:00:0c (Cisco), PID=0x2000 (CDP).
	if p[0] != 0xaa || p[1] != 0xaa || p[2] != 0x03 || p[3] != 0x00 || p[4] != 0x00 || p[5] != 0x0c || p[6] != 0x20 || p[7] != 0x00 {
		return nil, false, nil
	}
	if n < 8 {
		return nil, true, protocolError(ErrMalformedMessage, "CDP 802.3 length excludes its LLC/SNAP header")
	}
	if n > len(p) {
		return p[8:], true, protocolError(ErrNeedMore, "CDP declared 802.3 carrier is not fully captured")
	}
	return p[8:n], true, nil
}

func cdpCapabilityNames(caps uint32) []string {
	flags := []struct {
		bit  uint32
		name string
	}{
		{0x01, "Router"},
		{0x02, "Transparent Bridge"},
		{0x04, "Source Route Bridge"},
		{0x08, "Switch"},
		{0x10, "Host"},
		{0x20, "IGMP"},
		{0x40, "Repeater"},
		{0x80, "VoIP Phone"},
		{0x100, "Remote Managed"},
		{0x200, "CVTA/STP Dispute"},
		{0x400, "Two-Port MAC Relay"},
	}
	var out []string
	for _, f := range flags {
		if caps&f.bit != 0 {
			out = append(out, f.name)
		}
	}
	return out
}

func decodeCDPAddresses(v []byte, maxElements int) ([]string, error) {
	if len(v) < 4 {
		return nil, protocolError(ErrMalformedMessage, "CDP Addresses TLV requires 4-byte count")
	}
	budget := maxElements
	if budget <= 0 {
		budget = 4096
	}
	rawCount := binary.BigEndian.Uint32(v[0:4])
	if uint64(rawCount) > uint64(budget) {
		return nil, protocolError(ErrResourceExceeded, "CDP address count exceeds collection budget")
	}
	if uint64(rawCount) > uint64(len(v)-4)/4 {
		return nil, protocolError(ErrMalformedMessage, "CDP address count %d exceeds TLV size", rawCount)
	}
	count := int(rawCount)
	var addrs []string
	at := 4
	for i := 0; i < count; i++ {
		if len(v)-at < 2 {
			return nil, protocolError(ErrMalformedMessage, "CDP address entry header truncated")
		}
		protoType := v[at]
		protoLen := int(v[at+1])
		at += 2
		if protoLen > len(v)-at {
			return nil, protocolError(ErrMalformedMessage, "CDP address protocol exceeds TLV")
		}
		proto := v[at : at+protoLen]
		at += protoLen
		if len(v)-at < 2 {
			return nil, protocolError(ErrMalformedMessage, "CDP address length truncated")
		}
		addrLen := int(binary.BigEndian.Uint16(v[at : at+2]))
		at += 2
		if addrLen > len(v)-at {
			return nil, protocolError(ErrMalformedMessage, "CDP address octets exceed TLV")
		}
		addrBytes := v[at : at+addrLen]
		at += addrLen
		if protoType == 1 && protoLen == 1 && proto[0] == 0xcc && addrLen == 4 {
			addrs = append(addrs, net.IP(addrBytes).String())
		} else if protoType == 2 && protoLen == 8 && addrLen == 16 && proto[6] == 0x86 && proto[7] == 0xdd {
			addrs = append(addrs, net.IP(addrBytes).String())
		} else if protoType == 1 && protoLen == 1 && proto[0] == 0x8e && addrLen == 16 {
			addrs = append(addrs, net.IP(addrBytes).String())
		}
	}
	return addrs, nil
}

// decodeCDPWire dissects Cisco Discovery Protocol v1/v2 frames.
// Reported neighbor attributes are unverified link-local advertisements.
func decodeCDPWire(w []byte, maxElements int) (map[string]any, string, error) {
	if len(w) < 4 {
		return nil, "", protocolError(ErrNeedMore, "CDP header requires 4 bytes")
	}
	version := w[0]
	if version != 1 && version != 2 {
		return nil, "", protocolError(ErrUnsupportedFeature, "CDP version %d is not selected (supported: 1, 2)", version)
	}
	ttl := w[1]
	checksum := binary.BigEndian.Uint16(w[2:4])
	fields := map[string]any{
		"Version":     version,
		"TTL":         ttl,
		"Checksum":    checksum,
		"Observation": "unverified-neighbor",
	}

	budget := maxElements
	if budget <= 0 {
		budget = 4096
	}
	var tlvs []map[string]any
	var allIPs []string
	var deviceID, portID, platform string

	for at := 4; at < len(w); {
		if len(tlvs) >= budget {
			return nil, "", protocolError(ErrResourceExceeded, "CDP TLV count exceeds collection budget")
		}
		if len(w)-at < 4 {
			return nil, "", protocolError(ErrMalformedMessage, "CDP TLV header is truncated")
		}
		typ := binary.BigEndian.Uint16(w[at : at+2])
		length := int(binary.BigEndian.Uint16(w[at+2 : at+4]))
		if length < 4 || length > len(w)-at {
			return nil, "", protocolError(ErrMalformedMessage, "CDP TLV type 0x%04x has invalid length %d", typ, length)
		}
		val := w[at+4 : at+length]
		t := map[string]any{"Type": typ, "Length": uint16(length), "Offset": at}
		switch typ {
		case 0x0001: // Device ID
			s := string(val)
			t["Device ID"] = s
			fields["Device ID"] = s
			deviceID = s
		case 0x0002: // Addresses
			addrs, err := decodeCDPAddresses(val, maxElements)
			if err != nil {
				return nil, "", err
			}
			t["Addresses"] = addrs
			allIPs = append(allIPs, addrs...)
		case 0x0003: // Port ID
			s := string(val)
			t["Port ID"] = s
			fields["Port ID"] = s
			portID = s
		case 0x0004: // Capabilities
			if len(val) != 4 {
				return nil, "", protocolError(ErrMalformedMessage, "CDP Capabilities TLV must be 4 bytes")
			}
			caps := binary.BigEndian.Uint32(val)
			names := cdpCapabilityNames(caps)
			t["Capabilities"] = caps
			t["Capability Names"] = names
			fields["Capabilities"] = caps
			fields["Capability Names"] = names
		case 0x0005: // Software Version
			s := strings.TrimSpace(string(val))
			t["Software Version"] = s
			fields["Software Version"] = s
		case 0x0006: // Platform
			s := string(val)
			t["Platform"] = s
			fields["Platform"] = s
			platform = s
		case 0x0009: // VTP Management Domain
			s := string(val)
			t["VTP Management Domain"] = s
			fields["VTP Management Domain"] = s
		case 0x000a: // Native VLAN
			if len(val) != 2 {
				return nil, "", protocolError(ErrMalformedMessage, "CDP Native VLAN TLV must be 2 bytes")
			}
			vid := binary.BigEndian.Uint16(val)
			t["Native VLAN"] = vid
			fields["Native VLAN"] = vid
		case 0x000b: // Duplex
			if len(val) != 1 {
				return nil, "", protocolError(ErrMalformedMessage, "CDP Duplex TLV must be 1 byte")
			}
			duplex := "Half"
			if val[0] != 0 {
				duplex = "Full"
			}
			t["Duplex"] = duplex
			fields["Duplex"] = duplex
		case 0x0016: // Management Addresses
			addrs, err := decodeCDPAddresses(val, maxElements)
			if err != nil {
				return nil, "", err
			}
			t["Management Addresses"] = addrs
			fields["Management Addresses"] = addrs
			allIPs = append(allIPs, addrs...)
		default:
			t["Value"] = bytes.Clone(val)
		}
		tlvs = append(tlvs, t)
		at += length
	}
	fields["TLVs"] = tlvs
	if len(allIPs) > 0 {
		fields["Addresses"] = allIPs
	}

	parts := []string{fmt.Sprintf("CDPv%d", version)}
	if deviceID != "" {
		parts = append(parts, "Device="+deviceID)
	}
	if portID != "" {
		parts = append(parts, "Port="+portID)
	}
	if platform != "" {
		parts = append(parts, "Platform="+platform)
	}
	parts = append(parts, fmt.Sprintf("TTL=%ds", ttl))
	return fields, strings.Join(parts, " · "), nil
}

func (a *binParser) observeCDP(p gopacket.Packet, evidence captureEvidence) bool {
	for _, layer := range p.Layers() {
		if _, ok := layer.(gopacket.NetworkLayer); ok {
			return false
		}
		eth, ok := layer.(*layers.Ethernet)
		if !ok {
			continue
		}
		w, selected, err := cdpEthernetCarrier(eth)
		if !selected {
			return false
		}
		ci := p.Metadata().CaptureInfo
		e := &ProtocolEvent{
			Protocol:             "cdp",
			Transport:            "ethernet",
			Domain:               evidence.Ref.Domain,
			Timestamp:            ci.Timestamp,
			Source:               eth.SrcMAC.String(),
			Destination:          eth.DstMAC.String(),
			Rule:                 "cdp",
			Entry:                "CDPFields",
			Profile:              "cdp-bounded-discovery",
			Admission:            "observed-802.3-Cisco-SNAP-0x2000",
			Completeness:         "message",
			SourceBytes:          networkObservationSource(evidence),
			nativeSessionMessage: true,
		}
		if err == nil && ci.CaptureLength < ci.Length {
			err = protocolError(ErrNeedMore, "CDP capture is truncated; complete carrier is not proved")
		}
		wireLength := len(w)
		limit := min(a.budget.MaxFrameBytes, a.config.MaxMessageBytes)
		if len(w) > limit {
			err = protocolError(ErrResourceExceeded, "CDP PDU exceeds parser byte budget")
			w = nil
		}
		var fields map[string]any
		var summary string
		if err == nil {
			fields, summary, err = decodeCDPWire(w, a.budget.MaxCollectionElements)
		}
		if fields != nil {
			e.Session = fields
			e.semanticFields = cloneSession(fields)
			e.semanticSession = cloneSession(fields)
		}
		a.finishProtocolDatagram(e, w, nil, err)
		if wireLength > 0 && len(e.Raw) == 0 && e.Status == "limited" {
			e.Length = wireLength
			a.messageBytes.Add(uint64(wireLength))
			a.limited.Add(uint64(wireLength))
		}
		if err != nil {
			e.Completeness = e.Status
		} else {
			e.Admission += "-and-complete-cdp-grammar"
			e.Summary = summary
		}
		a.emit(e)
		return true
	}
	return false
}
