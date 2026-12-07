package pcaputil

import (
	"encoding/hex"
	"fmt"
	"net"
	"reflect"
	"strings"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
)

// FrameDisplayInput describes one physical capture frame. All ranges returned
// by BuildFrameDisplayNodes are bit ranges relative to Raw.
type FrameDisplayInput struct {
	Raw            []byte
	LinkType       int
	PacketID       uint64
	CapturedLength int
	OriginalLength int
	Section        int64
	Interface      int
	TimestampNS    *int64
}

func displayLeaf(name string, value any, bitOffset, bitLength int64) DisplayNode {
	displayValue := fmt.Sprint(value)
	if raw, ok := value.([]byte); ok {
		displayValue = "0x" + hex.EncodeToString(raw)
	}
	node := DisplayNode{Name: name, DisplayValue: displayValue}
	if bitOffset >= 0 && bitLength > 0 {
		node.Ranges = []DisplayRange{{BitOffset: bitOffset, BitLength: bitLength}}
	}
	return node
}

// BuildFrameDisplayNodes parses a physical frame once for presentation. It
// decodes link/network/transport layers and nests an undecoded payload under
// the last valid protocol layer.
func BuildFrameDisplayNodes(input FrameDisplayInput) []DisplayNode {
	frame := []DisplayNode{
		displayLeaf("Number", input.PacketID, 0, 0),
		displayLeaf("Captured length", input.CapturedLength, 0, 0),
		displayLeaf("Original length", input.OriginalLength, 0, 0),
		displayLeaf("Link type", input.LinkType, 0, 0),
		displayLeaf("Section", input.Section, 0, 0),
		displayLeaf("Interface", input.Interface, 0, 0),
	}
	if input.TimestampNS != nil {
		frame = append(frame, displayLeaf("Timestamp (ns)", *input.TimestampNS, 0, 0))
	}
	result := []DisplayNode{{
		Name: fmt.Sprintf("Frame %d: %d bytes on wire, %d bytes captured",
			input.PacketID, input.OriginalLength, input.CapturedLength),
		Children: frame,
	}}
	decoder := captureLinkDecoder(layers.LinkType(input.LinkType))
	if decoder == nil {
		decoder = layers.LinkType(input.LinkType)
	}
	decoded := gopacket.NewPacket(input.Raw, decoder, gopacket.Default)
	offset := 0
	for _, layer := range decoded.Layers() {
		if layer.LayerType() == gopacket.LayerTypePayload || layer.LayerType() == gopacket.LayerTypeDecodeFailure {
			continue
		}
		header := layer.LayerContents()
		if len(header) == 0 {
			continue
		}
		start := offset * 8
		headerBits := len(header) * 8
		leaf := func(name string, value any, first, last int) DisplayNode {
			if first < 0 || last <= first || first >= len(header) {
				return displayLeaf(name, value, 0, 0)
			}
			if last > len(header) {
				last = len(header)
			}
			return displayLeaf(name, value, int64(start+first*8), int64((last-first)*8))
		}
		bitLeaf := func(name string, value any, bitOff, bitLen int) DisplayNode {
			if bitOff < 0 || bitLen <= 0 || bitOff >= headerBits {
				return displayLeaf(name, value, 0, 0)
			}
			if bitOff+bitLen > headerBits {
				bitLen = headerBits - bitOff
			}
			return displayLeaf(name, value, int64(start+bitOff), int64(bitLen))
		}
		var fields []DisplayNode
		var summary string
		switch v := layer.(type) {
		case *layers.Ethernet:
			fields = []DisplayNode{leaf("Destination", v.DstMAC, 0, 6), leaf("Source", v.SrcMAC, 6, 12), leaf("Type", v.EthernetType, 12, 14)}
			summary = fmt.Sprintf("%s → %s", v.SrcMAC, v.DstMAC)
		case *layers.LinuxSLL:
			addrEnd := 14
			if v.AddrLen > 0 && v.AddrLen <= 8 {
				addrEnd = 6 + int(v.AddrLen)
			}
			fields = []DisplayNode{
				leaf("Packet type", v.PacketType, 0, 2),
				leaf("ARPHRD type", v.AddrType, 2, 4),
				leaf("Address length", v.AddrLen, 4, 6),
				leaf("Link-layer address", v.Addr, 6, addrEnd),
				leaf("Protocol", v.EthernetType, 14, 16),
			}
			summary = fmt.Sprintf("%s · %s · %s", v.PacketType, v.Addr, v.EthernetType)
		case *layers.LinuxSLL2:
			addrEnd := 20
			if v.AddrLength > 0 && v.AddrLength <= 8 {
				addrEnd = 12 + int(v.AddrLength)
			}
			fields = []DisplayNode{
				leaf("Protocol", v.ProtocolType, 0, 2),
				leaf("Interface index", v.InterfaceIndex, 4, 8),
				leaf("ARPHRD type", v.ARPHardwareType, 8, 10),
				leaf("Packet type", v.PacketType, 10, 11),
				leaf("Address length", v.AddrLength, 11, 12),
				leaf("Link-layer address", v.Addr, 12, addrEnd),
			}
			summary = fmt.Sprintf("if=%d · %s · %s", v.InterfaceIndex, v.PacketType, v.ProtocolType)
		case *layers.Loopback:
			fields = []DisplayNode{leaf("Family", v.Family, 0, min(4, len(header)))}
			summary = v.Family.String()
		case *layers.Dot1Q:
			fields = []DisplayNode{
				bitLeaf("Priority", v.Priority, 0, 3),
				bitLeaf("Drop eligible", v.DropEligible, 3, 1),
				bitLeaf("VLAN ID", v.VLANIdentifier, 4, 12),
				leaf("Type", v.Type, 2, 4),
			}
			summary = fmt.Sprintf("VLAN %d · PCP %d", v.VLANIdentifier, v.Priority)
		case *layers.MPLS:
			fields = []DisplayNode{
				bitLeaf("Label", v.Label, 0, 20),
				bitLeaf("Traffic class", v.TrafficClass, 20, 3),
				bitLeaf("Bottom of stack", v.StackBottom, 23, 1),
				leaf("Time to live", v.TTL, 3, 4),
			}
			summary = fmt.Sprintf("Label %d · TC %d · S=%v · TTL %d", v.Label, v.TrafficClass, v.StackBottom, v.TTL)
		case *layers.PPPoE:
			fields = []DisplayNode{
				bitLeaf("Version", v.Version, 0, 4),
				bitLeaf("Type", v.Type, 4, 4),
				leaf("Code", v.Code, 1, 2),
				leaf("Session ID", fmt.Sprintf("0x%04x", v.SessionId), 2, 4),
				leaf("Payload length", v.Length, 4, 6),
			}
			summary = fmt.Sprintf("%s · Session 0x%04x · Len %d", v.Code, v.SessionId, v.Length)
		case *layers.IPv4:
			fields = []DisplayNode{leaf("Version", v.Version, 0, 1), leaf("Header length", int(v.IHL)*4, 0, 1), leaf("Type of service", v.TOS, 1, 2), leaf("Total length", v.Length, 2, 4), leaf("Identification", v.Id, 4, 6), leaf("Flags", v.Flags, 6, 8), leaf("Fragment offset", v.FragOffset, 6, 8), leaf("Time to live", v.TTL, 8, 9), leaf("Protocol", v.Protocol, 9, 10), leaf("Checksum", fmt.Sprintf("0x%04x", v.Checksum), 10, 12), leaf("Source address", v.SrcIP, 12, 16), leaf("Destination address", v.DstIP, 16, 20)}
			summary = fmt.Sprintf("%s → %s · %s · TTL %d", v.SrcIP, v.DstIP, v.Protocol, v.TTL)
			if len(header) > 20 {
				fields = append(fields, leaf("Options", header[20:], 20, len(header)))
			}
		case *layers.IPv6:
			fields = []DisplayNode{leaf("Version", v.Version, 0, 1), leaf("Traffic class", v.TrafficClass, 0, 2), leaf("Flow label", v.FlowLabel, 1, 4), leaf("Payload length", v.Length, 4, 6), leaf("Next header", v.NextHeader, 6, 7), leaf("Hop limit", v.HopLimit, 7, 8), leaf("Source address", v.SrcIP, 8, 24), leaf("Destination address", v.DstIP, 24, 40)}
			summary = fmt.Sprintf("%s → %s · %s · Hop limit %d", v.SrcIP, v.DstIP, v.NextHeader, v.HopLimit)
		case *layers.TCP:
			flags := TCPFlagNames(v)
			fields = []DisplayNode{leaf("Source port", uint16(v.SrcPort), 0, 2), leaf("Destination port", uint16(v.DstPort), 2, 4), leaf("Sequence number", v.Seq, 4, 8), leaf("Acknowledgment number", v.Ack, 8, 12), leaf("Header length", int(v.DataOffset)*4, 12, 13), leaf("Flags", strings.Join(flags, ", "), 12, 14), leaf("Window", v.Window, 14, 16), leaf("Checksum", fmt.Sprintf("0x%04x", v.Checksum), 16, 18), leaf("Urgent pointer", v.Urgent, 18, 20)}
			summary = fmt.Sprintf("%s · %s · Seq=%d Ack=%d Win=%d Len=%d",
				TCPTransportPorts(v).Arrow(), TCPFlagBracketed(v), v.Seq, v.Ack, v.Window, TCPPayloadLength(v))
			if len(header) > 20 {
				fields = append(fields, leaf("Options", header[20:], 20, len(header)))
			}
		case *layers.UDP:
			fields = []DisplayNode{leaf("Source port", uint16(v.SrcPort), 0, 2), leaf("Destination port", uint16(v.DstPort), 2, 4), leaf("Length", v.Length, 4, 6), leaf("Checksum", fmt.Sprintf("0x%04x", v.Checksum), 6, 8)}
			summary = fmt.Sprintf("%s · Len=%d · Payload=%d",
				UDPTransportPorts(v).Arrow(), v.Length, UDPPayloadLength(v))
		case *layers.SCTP:
			fields = []DisplayNode{
				leaf("Source port", uint16(v.SrcPort), 0, 2),
				leaf("Destination port", uint16(v.DstPort), 2, 4),
				leaf("Verification tag", fmt.Sprintf("0x%08x", v.VerificationTag), 4, 8),
				leaf("Checksum", fmt.Sprintf("0x%08x", v.Checksum), 8, 12),
			}
			summary = fmt.Sprintf("%d → %d · VTag=0x%08x", uint16(v.SrcPort), uint16(v.DstPort), v.VerificationTag)
		case *layers.GRE:
			fields = []DisplayNode{
				bitLeaf("Checksum present", v.ChecksumPresent, 0, 1),
				bitLeaf("Routing present", v.RoutingPresent, 1, 1),
				bitLeaf("Key present", v.KeyPresent, 2, 1),
				bitLeaf("Sequence present", v.SeqPresent, 3, 1),
				bitLeaf("Version", v.Version, 13, 3),
				leaf("Protocol", v.Protocol, 2, 4),
			}
			cur := 4
			if (v.ChecksumPresent || v.RoutingPresent) && cur+4 <= len(header) {
				fields = append(fields,
					leaf("Checksum", fmt.Sprintf("0x%04x", v.Checksum), cur, cur+2),
					leaf("Offset", v.Offset, cur+2, cur+4),
				)
				cur += 4
			}
			if v.KeyPresent && cur+4 <= len(header) {
				fields = append(fields, leaf("Key", fmt.Sprintf("0x%08x", v.Key), cur, cur+4))
				cur += 4
			}
			if v.SeqPresent && cur+4 <= len(header) {
				fields = append(fields, leaf("Sequence number", v.Seq, cur, cur+4))
				cur += 4
			}
			if v.AckPresent && cur+4 <= len(header) {
				fields = append(fields, leaf("Acknowledgment number", v.Ack, cur, cur+4))
				cur += 4
			}
			summary = fmt.Sprintf("v%d · %s", v.Version, v.Protocol)
			if v.KeyPresent {
				summary += fmt.Sprintf(" · Key=0x%08x", v.Key)
			}
		case *layers.VXLAN:
			fields = []DisplayNode{
				leaf("Flags", fmt.Sprintf("0x%02x", header[0]), 0, 1),
				bitLeaf("Valid VNI flag", v.ValidIDFlag, 4, 1),
				leaf("VNI", v.VNI, 4, 7),
			}
			summary = fmt.Sprintf("VNI %d", v.VNI)
		case *layers.Geneve:
			fields = []DisplayNode{
				bitLeaf("Version", v.Version, 0, 2),
				bitLeaf("Options length", int(v.OptionsLength)*4, 2, 6),
				bitLeaf("OAM packet", v.OAMPacket, 8, 1),
				bitLeaf("Critical options", v.CriticalOption, 9, 1),
				leaf("Protocol", v.Protocol, 2, 4),
				leaf("VNI", v.VNI, 4, 7),
			}
			if len(header) > 8 {
				fields = append(fields, leaf("Options", header[8:], 8, len(header)))
			}
			summary = fmt.Sprintf("VNI %d · %s", v.VNI, v.Protocol)
		case *layers.ARP:
			hlen, plen := int(v.HwAddressSize), int(v.ProtAddressSize)
			fields = []DisplayNode{
				leaf("Hardware type", v.AddrType, 0, 2),
				leaf("Protocol type", v.Protocol, 2, 4),
				leaf("Hardware size", v.HwAddressSize, 4, 5),
				leaf("Protocol size", v.ProtAddressSize, 5, 6),
				leaf("Opcode", v.Operation, 6, 8),
			}
			if len(header) >= 8+2*(hlen+plen) && hlen > 0 && plen > 0 {
				var srcHW, dstHW any = v.SourceHwAddress, v.DstHwAddress
				if hlen == 6 {
					srcHW = net.HardwareAddr(v.SourceHwAddress)
					dstHW = net.HardwareAddr(v.DstHwAddress)
				}
				var srcProt, dstProt any = v.SourceProtAddress, v.DstProtAddress
				if plen == 4 || plen == 16 {
					srcProt = net.IP(v.SourceProtAddress)
					dstProt = net.IP(v.DstProtAddress)
				}
				fields = append(fields,
					leaf("Sender MAC address", srcHW, 8, 8+hlen),
					leaf("Sender IP address", srcProt, 8+hlen, 8+hlen+plen),
					leaf("Target MAC address", dstHW, 8+hlen+plen, 8+2*hlen+plen),
					leaf("Target IP address", dstProt, 8+2*hlen+plen, 8+2*(hlen+plen)),
				)
			}
			switch v.Operation {
			case layers.ARPRequest:
				summary = fmt.Sprintf("Who has %s? Tell %s", net.IP(v.DstProtAddress), net.IP(v.SourceProtAddress))
			case layers.ARPReply:
				summary = fmt.Sprintf("%s is at %s", net.IP(v.SourceProtAddress), net.HardwareAddr(v.SourceHwAddress))
			default:
				summary = fmt.Sprintf("Operation %d", v.Operation)
			}
		case *layers.ICMPv4:
			fields = []DisplayNode{
				leaf("Type", v.TypeCode.Type(), 0, 1),
				leaf("Code", v.TypeCode.Code(), 1, 2),
				leaf("Checksum", fmt.Sprintf("0x%04x", v.Checksum), 2, 4),
			}
			if len(header) >= 8 {
				fields = append(fields,
					leaf("Identifier", v.Id, 4, 6),
					leaf("Sequence number", v.Seq, 6, 8),
				)
			}
			summary = v.TypeCode.String()
		case *layers.ICMPv6:
			fields = []DisplayNode{
				leaf("Type", v.TypeCode.Type(), 0, 1),
				leaf("Code", v.TypeCode.Code(), 1, 2),
				leaf("Checksum", fmt.Sprintf("0x%04x", v.Checksum), 2, 4),
			}
			summary = v.TypeCode.String()
		default:
			// Unknown headers remain inspectable without inventing field ranges.
			value := reflect.ValueOf(layer)
			if value.Kind() == reflect.Pointer {
				value = value.Elem()
			}
			if value.Kind() == reflect.Struct {
				typ := value.Type()
				for i := 0; i < value.NumField(); i++ {
					field := typ.Field(i)
					if field.PkgPath != "" || field.Anonymous || !value.Field(i).CanInterface() {
						continue
					}
					fields = append(fields, displayLeaf(field.Name, value.Field(i).Interface(), 0, 0))
				}
			}
		}
		fields = append(fields, leaf("Header bytes", header, 0, len(header)))
		result = append(result, DisplayNode{Name: layer.LayerType().String(), DisplayValue: summary, Children: fields})
		offset += len(header)
	}
	if offset < len(input.Raw) {
		payload := displayLeaf("Payload", input.Raw[offset:], int64(offset*8), int64((len(input.Raw)-offset)*8))
		if len(result) > 1 {
			last := &result[len(result)-1]
			last.Children = append(last.Children, payload)
			return result
		}
		// Preserve the bytes even when no protocol layer could be decoded.
		result = append(result, payload)
	}
	return result
}
