package pcaputil

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// DisplayFieldSchemaVersion versions the stable filter/export field contract.
// ProtocolCatalog describes parsing coverage; this registry describes only the
// explicitly projected fields, not all fields of every dissector.
const DisplayFieldSchemaVersion = 1

type DisplayFieldType string

const (
	DisplayString   DisplayFieldType = "string"
	DisplayUnsigned DisplayFieldType = "unsigned"
	DisplayBoolean  DisplayFieldType = "boolean"
	DisplayAddress  DisplayFieldType = "address"
)

// DisplayFieldDescriptor is an immutable registration returned as a value copy.
// Name is the stable filter identifier, independent of translated UI labels.
// Origin distinguishes event metadata, logical PDU fields, observed connection
// context and computed facts. A PDU range is never a captured-frame offset.
type DisplayFieldDescriptor struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Protocol string `json:"protocol"`
	// Protocol preserves the historical primary owner. Protocols declares all
	// supported event protocols when a field is shared across multiple codecs.
	Protocols   []string           `json:"protocols,omitempty"`
	Type        DisplayFieldType   `json:"type"`
	Bits        int                `json:"bits,omitempty"`
	Origin      string             `json:"origin"`
	Description string             `json:"description"`
	Values      []DisplayFieldEnum `json:"values,omitempty"`
	AllowEmpty  bool               `json:"allow_empty,omitempty"`
}

type DisplayFieldEnum struct {
	Value uint64 `json:"value"`
	Label string `json:"label"`
}

type DisplayFieldRange struct {
	Offset int `json:"offset"`
	Length int `json:"length"`
}

type DisplayFieldValue struct {
	Name  string `json:"name"`
	Value any    `json:"value"`
	// ExactValue preserves unsigned values wider than JavaScript's safe
	// integer range even when a JSON client decodes value through float64.
	ExactValue string             `json:"exact_value,omitempty"`
	Origin     string             `json:"origin"`
	Range      *DisplayFieldRange `json:"pdu_range,omitempty"`
}

// DisplayFieldSnapshot owns its slices and values. Limits are explicit rather
// than silently presenting a sampled projection as exhaustive. Source refers
// to the whole logical PDU; byte spans are relative to ProtocolEvent.Raw only.
type DisplayFieldSnapshot struct {
	content       map[string]fieldTruth
	SchemaVersion int                 `json:"schema_version"`
	PDU           uint64              `json:"pdu"`
	Source        ByteSource          `json:"source"`
	Values        []DisplayFieldValue `json:"values"`
	Truncated     bool                `json:"truncated,omitempty"`
	Incomplete    bool                `json:"incomplete,omitempty"`
	Completeness  string              `json:"completeness,omitempty"`
}

const maxDisplayFieldValues = 4096

type displayFieldBinding struct {
	descriptor DisplayFieldDescriptor
	protocols  string
	path       []string
	rangeKey   string
	rangeFor   func(*ProtocolEvent, int) *DisplayFieldRange
	custom     func(*ProtocolEvent, func(any), *displayProjection)
	// An ingress adapter can collect values and their owned occurrence spans
	// together once, before any public event cache can be edited.
	collectWireFields func(*ProtocolEvent, func(any, *DisplayFieldRange))
}

func displayRoot(protocol, name, label string, typ DisplayFieldType, bits int, origin, key string) displayFieldBinding {
	return displayFieldBinding{
		descriptor: DisplayFieldDescriptor{Name: name, Label: label, Protocol: protocol, Type: typ, Bits: bits, Origin: origin, Description: "Observed " + label + "; absence is not a zero value"},
		protocols:  "|" + protocol + "|",
		path:       []string{key},
		rangeKey:   key,
	}
}

func displayCustom(protocol, name, label string, typ DisplayFieldType, bits int, origin string, fn func(*ProtocolEvent, func(any), *displayProjection)) displayFieldBinding {
	b := displayRoot(protocol, name, label, typ, bits, origin, "")
	b.path, b.custom = nil, fn
	return b
}

func buildDisplayFieldBindings() []displayFieldBinding {
	var out []displayFieldBinding
	meta := func(name, label string, typ DisplayFieldType, bits int, fn func(*ProtocolEvent) any) {
		b := displayCustom("", name, label, typ, bits, "event", func(e *ProtocolEvent, emit func(any), p *displayProjection) { emit(fn(e)) })
		b.protocols = ""
		out = append(out, b)
	}
	meta("protocol", "Protocol", DisplayString, 0, func(e *ProtocolEvent) any { return e.Protocol })
	meta("status", "Decode status", DisplayString, 0, func(e *ProtocolEvent) any { return e.Status })
	meta("expert", "Protocol diagnostic classification", DisplayString, 0, func(e *ProtocolEvent) any { return e.ExpertCode })
	meta("pdu.id", "PDU identifier", DisplayUnsigned, 64, func(e *ProtocolEvent) any { return e.ID })
	meta("pdu.length", "PDU length", DisplayUnsigned, 64, func(e *ProtocolEvent) any { return e.Length })
	meta("pdu.completed_in", "Complete message byte contributor", DisplayUnsigned, 64, func(e *ProtocolEvent) any {
		if e.SourceBytes.CompletedIn != nil {
			return e.SourceBytes.CompletedIn.Number
		}
		return nil
	})
	meta("source", "Source endpoint", DisplayString, 0, func(e *ProtocolEvent) any { return e.Source })
	meta("destination", "Destination endpoint", DisplayString, 0, func(e *ProtocolEvent) any { return e.Destination })
	meta("flow.id", "Protocol session identifier", DisplayUnsigned, 64, func(e *ProtocolEvent) any { return e.FlowID })
	meta("tcp.flow.id", "Captured TCP generation identifier", DisplayUnsigned, 64, func(e *ProtocolEvent) any {
		if e.TCPFlowID != 0 {
			return e.TCPFlowID
		}
		return nil
	})
	out = append(out, packetDisplayBindings()...)
	meta("pdu.response_to", "Response to PDU", DisplayUnsigned, 64, func(e *ProtocolEvent) any {
		if e.ResponseTo != 0 {
			return e.ResponseTo
		}
		return nil
	})
	b := displayCustom("ip", "ip.addr", "Endpoint address", DisplayAddress, 0, "event", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
		for _, endpoint := range []string{e.Source, e.Destination} {
			host, _, err := net.SplitHostPort(endpoint)
			if err != nil {
				host = endpoint
			}
			if addr, err := netip.ParseAddr(host); err == nil {
				emit(addr.Unmap().String())
			}
		}
	})
	b.protocols = ""
	out = append(out, b)
	path := func(protocols, owner, name, label string, typ DisplayFieldType, bits int, origin string, keys ...string) {
		b := displayRoot(owner, name, label, typ, bits, origin, "")
		b.protocols, b.path = "|"+protocols+"|", keys
		out = append(out, b)
	}
	for _, f := range []struct {
		name, label, key string
		bits             int
	}{
		{"dcerpc.cn_call_id", "RPC wire Call ID", "Call ID", 32},
		{"dcerpc.pkt_type", "RPC PDU type", "PType", 8},
		{"dcerpc.pfc_flags", "RPC per-PDU flags", "PFC Flags", 8},
		{"dcerpc.cn_ctx_id", "RPC presentation context", "Context ID", 16},
		{"dcerpc.opnum", "RPC request operation number", "OpNum", 16},
	} {
		path("dcerpc", "dcerpc", f.name, f.label, DisplayUnsigned, f.bits, "pdu", f.key)
	}
	path("dcerpc", "dcerpc", "dcerpc.packet_name", "RPC observed operation", DisplayString, 0, "context", "Packet Name")
	path("dcerpc", "dcerpc", "dcerpc.message_id", "RPC first message PDU", DisplayUnsigned, 64, "derived", "Message ID")
	path("dcerpc", "dcerpc", "dcerpc.message_complete_in", "RPC message completion PDU", DisplayUnsigned, 64, "derived", "Reassembled Message", "Complete In PDU")
	path("dcerpc", "dcerpc", "dcerpc.message_fragments", "RPC message fragment count", DisplayUnsigned, 32, "derived", "Reassembled Message", "Fragment Count")
	path("dcerpc", "dcerpc", "dcerpc.reassembled_length", "RPC reassembled opaque stub length", DisplayUnsigned, 64, "derived", "Reassembled Message", "Stub Bytes")
	path("dcerpc", "dcerpc", "dcerpc.reassembled_sha256", "RPC reassembled opaque stub digest", DisplayString, 0, "derived", "Reassembled Message", "Byte Source", "SHA256")
	path("dcerpc", "dcerpc", "dcerpc.message_parent", "RPC fragment source PDU", DisplayUnsigned, 64, "derived", "Reassembled Message", "Fragment Sources", "*", "PDU ID")
	path("dcerpc", "dcerpc", "dcerpc.message_stub_offset", "RPC stub offset in parent PDU", DisplayUnsigned, 32, "derived", "Reassembled Message", "Fragment Sources", "*", "Stub Offset")
	path("dcerpc", "dcerpc", "dcerpc.message_stub_length", "RPC stub bytes from parent PDU", DisplayUnsigned, 32, "derived", "Reassembled Message", "Fragment Sources", "*", "Stub Length")
	path("dcerpc", "dcerpc", "dcerpc.stub_decoded", "RPC reassembled stub semantics decoded", DisplayBoolean, 0, "derived", "Reassembled Message", "Stub Decoded")
	for _, f := range []struct {
		name, label, key string
		typ              DisplayFieldType
		bits             int
	}{
		{"dns.id", "DNS transaction ID", "ID", DisplayUnsigned, 16},
		{"dns.qry.name", "DNS question name", "Name", DisplayString, 0},
		{"dns.qry.type", "DNS question type", "Type", DisplayUnsigned, 16},
	} {
		keys := []string{"DNS", "Questions", "*", f.key}
		if f.key == "ID" {
			keys = []string{"DNS", "ID"}
		}
		path("dns|mdns|llmnr|dot|doh|doq", "dns", f.name, f.label, f.typ, f.bits, "pdu", keys...)
		if f.key == "Name" {
			out[len(out)-1].custom = func(e *ProtocolEvent, emit func(any), p *displayProjection) {
				p.walk(e.Session, []string{"DNS", "Questions", "*"}, func(v any) {
					if q, ok := v.(map[string]any); ok {
						if name, exists := q["Display Name"]; exists {
							emit(name)
						} else {
							emit(q["Name"])
						}
					}
				})
			}
		}
	}
	path("dns|mdns|llmnr|dot|doh|doq", "dns", "dns.qry.name.escaped", "Lossless escaped DNS question name", DisplayString, 0, "pdu", "DNS", "Questions", "*", "Name")
	out = append(out, analysisDisplayBindings()...)
	out = append(out, routingDisplayBindings()...)
	out = append(out, pimDisplayBindings()...)
	out = append(out, ospfv3DisplayBindings()...)
	out = append(out, ospfv2DisplayBindings()...)
	out = append(out, gtpv2DisplayBindings()...)
	out = append(out, rsvpDisplayBindings()...)
	out = append(out, l2tp3DisplayBindings()...)
	out = append(out, stpDisplayBindings()...)
	out = append(out, ripngDisplayBindings()...)
	out = append(out, isisDisplayBindings()...)
	out = append(out, netflowV9DisplayBindings()...)
	out = append(out, ldpSessionDisplayBindings()...)
	out = append(out, tlsResumptionDisplayBindings()...)
	out = append(out, tlsCertificateRequestDisplayBindings()...)
	out = append(out, tlsPHADisplayBindings()...)
	out = append(out, espDisplayBindings()...)
	out = append(out, smb1DisplayBindings()...)
	for _, f := range []struct {
		name, key string
		typ       DisplayFieldType
		bits      int
	}{
		{"ldp.hdr.version", "Version", DisplayUnsigned, 16}, {"ldp.hdr.pdu_len", "PDU Length", DisplayUnsigned, 16},
		{"ldp.hdr.ldpid.lsr", "LSR ID", DisplayAddress, 0}, {"ldp.hdr.ldpid.lsid", "Label Space ID", DisplayUnsigned, 16},
	} {
		path("ldp", "ldp", f.name, f.key, f.typ, f.bits, "pdu", f.key)
	}
	for _, f := range []struct {
		name, key string
		bits      int
	}{
		{"ldp.msg.type", "Message Type", 16}, {"ldp.msg.len", "Message Length", 16}, {"ldp.msg.id", "Message ID", 32},
	} {
		path("ldp", "ldp", f.name, f.key, DisplayUnsigned, f.bits, "pdu", "Messages", "*", f.key)
	}
	for _, f := range []struct {
		name, key string
		typ       DisplayFieldType
		bits      int
	}{
		{"ldp.msg.tlv.type", "TLV Type", DisplayUnsigned, 16}, {"ldp.msg.tlv.len", "TLV Length", DisplayUnsigned, 16},
		{"ldp.msg.tlv.hello.hold", "Hold Time", DisplayUnsigned, 16}, {"ldp.msg.tlv.hello.targeted", "Targeted", DisplayBoolean, 0},
		{"ldp.msg.tlv.hello.requested", "Requested", DisplayBoolean, 0}, {"ldp.msg.tlv.hello.gtsm", "GTSM", DisplayBoolean, 0},
		{"ldp.msg.tlv.hello.res", "Reserved", DisplayUnsigned, 13}, {"ldp.msg.tlv.hello.cnf_seqno", "Configuration Sequence Number", DisplayUnsigned, 32},
		{"ldp.msg.tlv.ipv4.taddr", "IPv4 Transport Address", DisplayAddress, 0}, {"ldp.msg.tlv.ipv6.taddr", "IPv6 Transport Address", DisplayAddress, 0},
	} {
		path("ldp", "ldp", f.name, f.key, f.typ, f.bits, "pdu", "Messages", "*", "TLVs", "*", f.key)
	}

	for _, f := range []struct {
		protocol, name, label, key, origin string
		typ                                DisplayFieldType
		bits                               int
	}{
		{"tls", "tls.handshake.extensions_server_name", "TLS server name", "SNI", "context", DisplayString, 0},
		{"rdpudp", "rdpudp.flags", "RDPUDP selected header flags", "Flags", "pdu", DisplayUnsigned, 16},
		{"bgp", "bgp.length", "BGP message length", "Length", "pdu", DisplayUnsigned, 16},
		{"bgp", "bgp.type", "BGP message type", "Type", "pdu", DisplayUnsigned, 8},
		{"bgp", "bgp.open.version", "BGP version", "Version", "pdu", DisplayUnsigned, 8},
		{"bgp", "bgp.open.myas", "BGP two-octet AS", "My AS", "pdu", DisplayUnsigned, 16},
		{"bgp", "bgp.open.holdtime", "BGP hold time", "Hold Time", "pdu", DisplayUnsigned, 16},
		{"bgp", "bgp.open.identifier", "BGP identifier", "BGP Identifier", "pdu", DisplayAddress, 0},
		{"ajp", "ajp13.magic", "AJP directional magic", "Magic", "pdu", DisplayUnsigned, 16},
		{"ajp", "ajp13.len", "AJP envelope payload length", "Length", "pdu", DisplayUnsigned, 16},
		{"ajp", "ajp13.code", "AJP typed message code", "Code", "pdu", DisplayUnsigned, 8},
		{"ajp", "ajp13.uri", "AJP request URI", "URI", "pdu", DisplayString, 0},
		{"ajp", "ajp13.ver", "AJP forwarded HTTP version", "Protocol", "pdu", DisplayString, 0},
		{"ajp", "ajp13.rstatus", "AJP response status", "Status Code", "pdu", DisplayUnsigned, 16},
		{"ajp", "ajp13.reusep", "AJP response permits connection reuse", "Reuse", "pdu", DisplayBoolean, 0},
		{"rtmp", "rtmp.chunk.csid", "RTMP chunk stream", "Chunk Stream ID", "pdu", DisplayUnsigned, 32},
		{"rtmp", "rtmp.chunk.format", "RTMP header format", "Format", "pdu", DisplayUnsigned, 8},
		{"rtmp", "rtmp.message.type", "RTMP message type", "Message Type", "pdu", DisplayUnsigned, 8},
		{"rtmp", "rtmp.message.length", "RTMP logical message length", "Message Length", "pdu", DisplayUnsigned, 24},
		{"rtmp", "rtmp.message.stream", "RTMP message stream", "Message Stream ID", "pdu", DisplayUnsigned, 32},
		{"rtmp", "rtmp.timestamp", "RTMP timestamp milliseconds", "Timestamp", "pdu", DisplayUnsigned, 32},
		{"rtmp", "rtmp.command", "RTMP AMF command", "Command", "pdu", DisplayString, 0},
		{"amf0", "amf0.command", "AMF0 RTMP command", "Command", "pdu", DisplayString, 0},
		{"rdpudp", "rdpudp.synex.version", "RDPUDP offered version", "Offered Version", "pdu", DisplayUnsigned, 16},
		{"rdpudp", "rdpudp.data.seqnum", "RDPUDP2 transport data sequence", "Data Sequence", "pdu", DisplayUnsigned, 16},
		{"rdpudp", "rdpudp.data.channelseqnumber", "RDPUDP2 reliable channel sequence", "Channel Sequence", "pdu", DisplayUnsigned, 16},
		{"rdpudp", "rdpudp.data.sourceStart", "RDPUDP reliable source sequence", "Source Sequence", "pdu", DisplayUnsigned, 32},
		{"tls", "tls.version", "Negotiated TLS version", "Negotiated Version", "context", DisplayUnsigned, 16},
		{"tls", "tls.record.authenticated", "TLS record authentication verified", "Authentication Verified", "derived", DisplayBoolean, 0},
		{"tls", "tls.record.key_epoch", "TLS authenticated record key epoch", "TLS Key Epoch", "derived", DisplayString, 0},
		{"tls", "tls.early_data.decision", "TLS observed early-data decision", "Early Data Decision", "context", DisplayString, 0},
		{"tls", "tls.early_data.cipher_suite", "TLS uniquely authenticated early-data cipher suite", "Early Cipher Suite", "derived", DisplayUnsigned, 16},
		{"tls", "tls.early_data.record_sequence", "TLS authenticated early-epoch record sequence", "Early Record Sequence", "derived", DisplayUnsigned, 64},
		{"tls", "tls.early_data.decision_pdu", "TLS early-data decision context PDU", "Early Data Decision PDU", "context", DisplayUnsigned, 64},
		{"tls", "tls.record.wire_type", "TLS on-wire record type", "Record Type", "pdu", DisplayUnsigned, 8},
		{"tls", "tls.record.version", "TLS legacy record version", "Record Version", "pdu", DisplayUnsigned, 16},
		{"tls", "tls.record.length", "TLS record payload length", "Record Length", "pdu", DisplayUnsigned, 16},
		{"tls", "tls.handshake.ciphersuite", "Negotiated TLS cipher suite", "Cipher Suite", "context", DisplayUnsigned, 16},
		{"ssh", "ssh.protocol", "SSH identification", "Identification", "context", DisplayString, 0},
		{"ssh", "ssh.message_code", "SSH message code", "Message Number", "pdu", DisplayUnsigned, 8},
		{"ssh", "ssh.kex_algorithms", "SSH advertised key exchanges", "Kex Algorithms", "pdu", DisplayString, 0},
		{"ssh", "ssh.server_host_key_algorithms", "SSH advertised host keys", "Host Key Algorithms", "pdu", DisplayString, 0},
		{"ssh", "ssh.negotiation.context", "SSH negotiation evidence limitation", "Negotiation Context", "context", DisplayString, 0},
		{"ssh", "ssh.identification.conformance", "SSH observed identification conformance", "Identification Conformance", "context", DisplayString, 0},
		{"ssh", "ssh.identification.warning", "SSH observed identification warning", "Identification Warning", "context", DisplayString, 0},
		{"ssh", "ssh.kex.selected", "Observed SSH key exchange", "Kex Algorithm", "context", DisplayString, 0},
		{"ssh", "ssh.host_key.selected", "Observed SSH host-key algorithm", "Host Key Algorithm", "context", DisplayString, 0},
		{"ssh", "ssh.host_key.sha256", "SSH public-key fingerprint", "Host Key Fingerprint", "derived", DisplayString, 0},
		{"ssh", "ssh.signature.verified", "SSH signature verified", "Signature Verified", "derived", DisplayBoolean, 0},
		{"imap", "imap.sasl.mechanism", "Observed IMAP SASL mechanism", "Mechanism", "context", DisplayString, 0},
		{"imap", "imap.sasl.stage", "Observed IMAP SASL stage", "SASL Stage", "context", DisplayString, 0},
		{"imap", "imap.sasl.server_result", "Observed IMAP server authentication result", "Server Result Observed", "pdu", DisplayString, 0},
		{"imap", "imap.authentication.verified", "IMAP authentication verified", "Authentication Verified", "derived", DisplayBoolean, 0},
		{"ssh", "ssh.peer_identity.verified", "SSH peer identity verified", "Peer Identity Verified", "derived", DisplayBoolean, 0},
		{"wireguard", "wg.type", "WireGuard message type", "Message Type", "pdu", DisplayUnsigned, 32},
		{"wireguard", "wg.sender", "WireGuard sender index", "Sender Index", "pdu", DisplayUnsigned, 32},
		{"wireguard", "wg.receiver", "WireGuard receiver index", "Receiver Index", "pdu", DisplayUnsigned, 32},
		{"wireguard", "wg.counter", "WireGuard counter", "Counter", "pdu", DisplayUnsigned, 64},
		{"wireguard", "wg.authentication.verified", "WireGuard authentication verified", "Authentication Verified", "derived", DisplayBoolean, 0},
		{"ike", "isakmp.version", "IKE version", "Version", "pdu", DisplayUnsigned, 8},
		{"ike", "isakmp.exchangetype", "IKE exchange type", "Exchange Type", "pdu", DisplayUnsigned, 8},
		{"ike", "isakmp.flags", "IKE flags", "Flags", "pdu", DisplayUnsigned, 8},
		{"ike", "isakmp.messageid", "IKE message ID", "Message ID", "pdu", DisplayUnsigned, 32},
		{"ike", "isakmp.length", "IKE message length", "Length", "pdu", DisplayUnsigned, 32},
		{"rip", "rip.command", "RIP command", "Command", "pdu", DisplayUnsigned, 8},
		{"rip", "rip.version", "RIP version", "Version", "pdu", DisplayUnsigned, 8},
		{"ntp", "ntp.flags.li", "NTP leap indicator", "Leap Indicator", "pdu", DisplayUnsigned, 2},
		{"ntp", "ntp.flags.vn", "NTP wire version", "Version", "pdu", DisplayUnsigned, 3},
		{"ntp", "ntp.flags.mode", "NTP mode", "Mode", "pdu", DisplayUnsigned, 3},
		{"ntp", "ntp.v1.reserved", "NTPv1 reserved low bits; not a modern mode", "Legacy Reserved", "pdu", DisplayUnsigned, 3},
		{"ntp", "ntp.legacy.distance.raw", "NTPv1/v2 unsigned16.16 synchronizing distance bits", "Synchronizing Distance Raw", "pdu", DisplayUnsigned, 32},
		{"ntp", "ntp.v1.drift.raw", "NTPv1 unsigned0.32 estimated drift bits", "Estimated Drift Rate Raw", "pdu", DisplayUnsigned, 32},
		{"ntp", "ntp.v2.dispersion.raw", "NTPv2 unsigned16.16 synchronizing dispersion bits", "Synchronizing Dispersion Raw", "pdu", DisplayUnsigned, 32},
		{"ntp", "ntp.stratum", "NTP reported stratum", "Stratum", "pdu", DisplayUnsigned, 8},
		{"ntp", "ntp.rootdelay.raw", "NTP signed16.16 delay bits", "Root Delay Raw", "pdu", DisplayUnsigned, 32},
		{"ntp", "ntp.rootdispersion.raw", "NTP unsigned16.16 dispersion bits", "Root Dispersion Raw", "pdu", DisplayUnsigned, 32},
		{"ntp", "ntp.refid", "NTP literal reference identifier hex", "Reference ID", "pdu", DisplayString, 0},
		{"ntp", "ntp.reftime.seconds", "NTP reference seconds without era inference", "Reference Timestamp Seconds", "pdu", DisplayUnsigned, 32},
		{"ntp", "ntp.reftime.fraction", "NTP reference fraction", "Reference Timestamp Fraction", "pdu", DisplayUnsigned, 32},
		{"ntp", "ntp.org.seconds", "NTP origin seconds without era inference", "Origin Timestamp Seconds", "pdu", DisplayUnsigned, 32},
		{"ntp", "ntp.org.fraction", "NTP origin fraction", "Origin Timestamp Fraction", "pdu", DisplayUnsigned, 32},
		{"ntp", "ntp.rec.seconds", "NTP receive seconds without era inference", "Receive Timestamp Seconds", "pdu", DisplayUnsigned, 32},
		{"ntp", "ntp.rec.fraction", "NTP receive fraction", "Receive Timestamp Fraction", "pdu", DisplayUnsigned, 32},
		{"ntp", "ntp.xmt.seconds", "NTP transmit seconds without era inference", "Transmit Timestamp Seconds", "pdu", DisplayUnsigned, 32},
		{"ntp", "ntp.xmt.fraction", "NTP transmit fraction", "Transmit Timestamp Fraction", "pdu", DisplayUnsigned, 32},
		{"ntp", "ntp.ctrl.flags2.r", "NTP control response flag", "Response", "pdu", DisplayBoolean, 0},
		{"ntp", "ntp.ctrl.flags2.error", "NTP control error flag", "Control Error", "pdu", DisplayBoolean, 0},
		{"ntp", "ntp.ctrl.flags2.more", "NTP control more-fragments flag", "More Fragments", "pdu", DisplayBoolean, 0},
		{"ntp", "ntp.ctrl.flags2.opcode", "NTP control opcode", "Opcode", "pdu", DisplayUnsigned, 5},
		{"ntp", "ntp.ctrl.sequence", "NTP control sequence", "Sequence Number", "pdu", DisplayUnsigned, 16},
		{"ntp", "ntp.ctrl.status", "NTP reported control status word", "Status Word", "pdu", DisplayUnsigned, 16},
		{"ntp", "ntp.ctrl.associd", "NTP control association identifier", "Association ID", "pdu", DisplayUnsigned, 16},
		{"ntp", "ntp.ctrl.offset", "NTP control fragment offset", "Fragment Offset", "pdu", DisplayUnsigned, 16},
		{"ntp", "ntp.ctrl.count", "NTP control data count", "Data Count", "pdu", DisplayUnsigned, 16},
		{"ntp", "ntp.control.complete", "NTP observed response data fully reassembled", "Reassembly Complete", "derived", DisplayBoolean, 0},
		{"ntp", "ntp.control.request_pdu", "NTP observed unambiguous request PDU", "Request PDU ID", "context", DisplayUnsigned, 64},
		{"ntp", "ntp.control.request_association", "NTP association identifier in observed request", "Requested Association ID", "context", DisplayUnsigned, 16},
		{"nbt-dg", "nbdgm.type", "NetBIOS datagram type", "Message Type", "pdu", DisplayUnsigned, 8},
		{"nbt-dg", "nbdgm.flags", "NetBIOS datagram flags", "Flags", "pdu", DisplayUnsigned, 8},
		{"nbt-dg", "nbdgm.dgram_id", "NetBIOS datagram ID", "Datagram ID", "pdu", DisplayUnsigned, 16},
		{"nbt-dg", "nbdgm.dgram_len", "NetBIOS datagram length", "Datagram Length", "pdu", DisplayUnsigned, 16},
		{"nbt-dg", "nbdgm.source_name", "NetBIOS source name", "Source Name", "pdu", DisplayString, 0},
		{"nbt-dg", "nbdgm.destination_name", "NetBIOS destination name", "Destination Name", "pdu", DisplayString, 0},
		{"onc-rpc", "rpc.xid", "RPC transaction ID", "XID", "pdu", DisplayUnsigned, 32},
		{"onc-rpc", "rpc.msgtyp", "RPC message type", "Message Type", "pdu", DisplayUnsigned, 32},
		{"onc-rpc", "rpc.program", "RPC program", "Program", "pdu", DisplayUnsigned, 32},
		{"onc-rpc", "rpc.programversion", "RPC program version", "Program Version", "pdu", DisplayUnsigned, 32},
		{"onc-rpc", "rpc.procedure", "RPC procedure", "Procedure", "pdu", DisplayUnsigned, 32},
		{"l2tp", "l2tp.flags", "L2TP flags", "Flags", "pdu", DisplayUnsigned, 16},
		{"l2tp", "l2tp.length", "L2TP length", "Length", "pdu", DisplayUnsigned, 16},
		{"l2tp", "l2tp.tunnel", "L2TP tunnel ID", "Tunnel ID", "pdu", DisplayUnsigned, 16},
		{"l2tp", "l2tp.Ns", "L2TP sequence number", "Ns", "pdu", DisplayUnsigned, 16},
		{"l2tp", "l2tp.Nr", "L2TP receive sequence", "Nr", "pdu", DisplayUnsigned, 16},
		{"l2tp", "l2tp.avp.message_type", "L2TP message type", "Message Type", "pdu", DisplayUnsigned, 16},
		{"openvpn", "openvpn.opcode", "OpenVPN opcode", "Opcode", "pdu", DisplayUnsigned, 8},
		{"openvpn", "openvpn.keyid", "OpenVPN key ID", "Key ID", "pdu", DisplayUnsigned, 8},
		{"ipmi", "rmcp.version", "RMCP version", "RMCP Version", "pdu", DisplayUnsigned, 8},
		{"ipmi", "rmcp.class", "RMCP class", "RMCP Class", "pdu", DisplayUnsigned, 8},
		{"ipmi", "ipmi.payload.encrypted", "IPMI payload encryption flag", "Payload Encrypted", "pdu", DisplayBoolean, 0},
		{"telnet", "telnet.command", "Telnet command", "Command", "pdu", DisplayUnsigned, 8},
		{"telnet", "telnet.option", "Telnet option", "Option", "pdu", DisplayUnsigned, 8},
		{"nbss", "nbss.type", "NBSS message type", "Type", "pdu", DisplayUnsigned, 8},
		{"nbss", "nbss.length", "NBSS payload length", "Length", "pdu", DisplayUnsigned, 17},
		{"nbss", "nbss.called_name", "NBSS called name", "Called Name", "pdu", DisplayString, 0},
		{"nbss", "nbss.calling_name", "NBSS calling name", "Calling Name", "pdu", DisplayString, 0},
	} {
		binding := displayRoot(f.protocol, f.name, f.label, f.typ, f.bits, f.origin, f.key)
		if f.protocol == "rtmp" {
			binding.protocols = "|rtmp|amf0|"
		}
		out = append(out, binding)
	}
	b = displayCustom("tls", "tls.record.content_type", "TLS interpreted content type", DisplayUnsigned, 8, "derived", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
		version, _ := displayUint(e.Session["Negotiated Version"])
		typ, _ := displayUint(e.Session["Record Type"])
		if version == 0 && typ == 23 {
			return // midstream framing cannot establish TLS 1.2 vs TLS 1.3 semantics
		}
		if version == 0x304 && typ == 23 {
			// TLS 1.3 outer application_data is an opaque envelope, not an
			// authenticated statement about its TLSInnerPlaintext content type.
			if e.Session["Authentication Verified"] == true {
				emit(e.Session["Inner Content Type"])
			}
			return
		}
		emit(e.Session["Record Type"])
	})
	b.descriptor.Description = "TLS 1.3 inner type only after authenticated decryption; otherwise clear/known legacy type. Midstream encrypted records without negotiation expose only tls.record.wire_type."
	out = append(out, b)
	b = displayCustom("tls", "tls.record.opaque_type", "TLS 1.3 opaque record type", DisplayUnsigned, 8, "pdu", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
		version, _ := displayUint(e.Session["Negotiated Version"])
		typ, _ := displayUint(e.Session["Record Type"])
		if version == 0x304 && typ == 23 {
			emit(typ)
		}
	})
	b.rangeKey = "Record Type"
	out = append(out, b)
	path("tls", "tls", "tls.handshake.key_update.request_update", "TLS KeyUpdate request decoded from authenticated handshake plaintext", DisplayUnsigned, 8, "derived", "Handshake Messages", "*", "Key Update Request")
	out[len(out)-1].descriptor.Description = "Literal request byte in authenticated KeyUpdate handshake plaintext; derived by decryption, with no ciphertext PDU or physical-frame span"
	path("rip", "rip", "rip.metric", "RIP route metric", DisplayUnsigned, 32, "pdu", "Entries", "*", "Metric")
	path("http2|grpc|doh", "http2", "http2.streamid", "HTTP/2 stream ID", DisplayUnsigned, 31, "pdu", "Stream ID")
	path("grpc", "grpc", "grpc.status", "gRPC status", DisplayUnsigned, 32, "pdu", "GRPC Status")
	for _, f := range []struct {
		name, label string
		typ         DisplayFieldType
		bits        int
	}{
		{"http.request.method", "HTTP request method decoded in this PDU; not inherited stream context", DisplayString, 0},
		{"http.response.code", "HTTP response status decoded in this PDU; not inherited stream context", DisplayUnsigned, 16},
	} {
		request := f.typ == DisplayString
		b := displayCustom("http", f.name, f.label, f.typ, f.bits, "pdu", func(e *ProtocolEvent, emit func(any), p *displayProjection) { displayHTTPValues(e, request, emit, p) })
		b.protocols = "|http|ipp|http2|grpc|doh|http3|"
		out = append(out, b)
	}
	b = displayCustom("quic", "quic.packet.authenticated", "QUIC packet authentication verified", DisplayBoolean, 0, "derived", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
		m := e.Session
		if e.nativeQUICObservation {
			m = e.semanticSession
		}
		emit(m["Authentication Verified"])
	})
	b.protocols = "|quic|http3|doq|"
	out = append(out, b)
	for _, padding := range []struct{ name, key string }{{"quic.datagram.padding_length", "Datagram Padding Length"}, {"quic.datagram.padding_offset", "Datagram Offset"}} {
		padding := padding
		b := displayCustom("quic", padding.name, "Observed unprotected UDP datagram padding; not a protected QUIC PADDING frame", DisplayUnsigned, 32, "derived", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
			if e.nativeQUICObservation && e.Admission == "observed-datagram-padding" {
				emit(e.semanticSession[padding.key])
			}
		})
		out = append(out, b)
	}
	for _, spec := range []struct {
		name, key string
		typ       DisplayFieldType
		bits      int
	}{
		{"quic.dcid", "DCID", DisplayString, 0},
		{"quic.scid", "SCID", DisplayString, 0},
		{"quic.dcil", "DCID Length", DisplayUnsigned, 8},
		{"quic.scil", "SCID Length", DisplayUnsigned, 8},
		{"quic.version", "Version", DisplayUnsigned, 32},
		{"quic.long.packet_type", "Long Packet Type", DisplayUnsigned, 2},
		{"quic.long.packet_type_v2", "Long Packet Type", DisplayUnsigned, 2},
		{"quic.token_length", "Initial Token Length", DisplayUnsigned, 62},
		{"quic.token", "Initial Token", DisplayString, 0},
		{"quic.retry_token", "Retry Token", DisplayString, 0},
		{"quic.retry_integrity_tag", "Retry Integrity Tag", DisplayString, 0},
	} {
		spec := spec
		b := displayCustom("quic", spec.name, "QUIC observed wire "+spec.key, spec.typ, spec.bits, "pdu", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
			if spec.key == "Long Packet Type" {
				version, ok := e.ownedQUICHeaderField("Version")
				v, valid := displayUint(version)
				if !ok || !valid || spec.name == "quic.long.packet_type" && v != uint64(quicVersion1) || spec.name == "quic.long.packet_type_v2" && v != uint64(quicVersion2) {
					return
				}
			}
			if value, ok := e.ownedQUICHeaderField(spec.key); ok {
				emit(value)
			}
		})
		b.protocols, b.rangeKey = "|quic|http3|doq|", spec.key
		b.descriptor.AllowEmpty = spec.typ == DisplayString
		b.descriptor.Description = "Private native header observation bound to literal logical PDU bytes; CID/token/tag strings are lowercase hexadecimal octets. Header fields do not prove peer identity, token validity or packet authentication."
		out = append(out, b)
	}
	b = displayCustom("quic", "quic.packet_number", "QUIC authenticated decoded packet number", DisplayUnsigned, 62, "derived", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
		if e.nativeQUICObservation && e.semanticSession["Authentication Verified"] == true {
			emit(e.semanticSession["Packet Number"])
		}
	})
	b.protocols = "|quic|http3|doq|"
	out = append(out, b)
	b = displayCustom("http3", "http3.streamid", "HTTP/3 stream ID", DisplayUnsigned, 62, "pdu", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
		p.maps(e.Session["Frames"], func(fr map[string]any) {
			if fr["HTTP3"] == true {
				emit(fr["Stream ID"])
			}
		})
	})
	out = append(out, b)
	for _, spec := range []struct{ name, key string }{{"http3.frame_type", "Frame Type Value"}, {"http3.frame_length", "Payload Length"}} {
		spec := spec
		out = append(out, displayCustom("http3", spec.name, "Literal application frame header; separate authenticated STREAM arena, never ciphertext PDU offsets", DisplayUnsigned, 62, "pdu", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
			displayHTTP3FrameValues(e, p, func(frame map[string]any) { emit(frame[spec.key]) })
		}))
	}
	for _, spec := range []struct {
		name, key string
		bits      int
	}{
		{"http3.late_association.request_pdu", "Request PDU ID", 64},
		{"http3.late_association.request_headers_pdu", "Request Headers PDU ID", 64},
		{"http3.late_association.response_pdu", "Response PDU ID", 64},
		{"http3.late_association.streamid", "Stream ID", 62},
	} {
		spec := spec
		out = append(out, displayCustom("http3", spec.name, "Later association of validated header observations; not a literal wire field or whole-message verdict", DisplayUnsigned, spec.bits, "context", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
			p.maps(e.Session["HTTP3 Late Associations"], func(link map[string]any) { emit(link[spec.key]) })
			p.maps(e.Session["HTTP3 Resolved Associations"], func(link map[string]any) { emit(link[spec.key]) })
		}))
	}
	out = append(out, displayCustom("http3", "pdu.resolved_response_to", "Request relation learned later in the retained capture view; original pdu.response_to is unchanged", DisplayUnsigned, 64, "context", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
		p.maps(e.Session["HTTP3 Resolved Associations"], func(link map[string]any) {
			if link["Ambiguous"] != true {
				emit(link["Request PDU ID"])
			}
		})
	}))
	for _, spec := range []struct {
		name, key string
		typ       DisplayFieldType
		bits      int
	}{
		{"http3.late_message.verdict", "Observation Verdict", DisplayString, 0},
		{"http3.late_message.length_check", "Length Check", DisplayString, 0},
		{"http3.late_message.request_method_class", "Request Method Class", DisplayString, 0},
		{"http3.late_message.request_method", "Request Method", DisplayString, 0},
		{"http3.late_message.observed_data_bytes", "Observed DATA Bytes", DisplayUnsigned, 64},
		{"http3.late_message.header_pdu", "Header PDU ID", DisplayUnsigned, 64},
		{"http3.late_message.observed_in_pdu", "Observed In PDU ID", DisplayUnsigned, 64},
		{"http3.late_message.streamid", "Stream ID", DisplayUnsigned, 62},
		{"http3.late_message.direction", "Direction", DisplayUnsigned, 1},
		{"http3.late_message.coverage_complete", "Body Coverage Complete", DisplayBoolean, 0},
	} {
		spec := spec
		out = append(out, displayCustom("http3", spec.name, "Later method check of retained response observations; no wire range or whole-message/peer-delivery certificate", spec.typ, spec.bits, "context", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
			displayHTTP3LateMessage(e, p, func(m map[string]any) { emit(m[spec.key]) })
		}))
	}
	out = append(out, displayCustom("http3", "http3.late_message.fin_pdu", "Original FIN observation, independent of the later contiguous delivery or method PDU", DisplayUnsigned, 64, "context", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
		displayHTTP3LateMessage(e, p, func(m map[string]any) {
			if f, ok := m["Observed FIN Source"].(map[string]any); ok && f["Available"] == true {
				emit(f["PDU ID"])
			}
		})
	}))
	for _, spec := range []struct {
		name, key string
		bits      int
	}{
		{"http3.connection.error_code", "Error Code", 62},
		{"http3.connection.error_pdu", "First PDU ID", 64},
		{"http3.connection.error_streamid", "Stream ID", 62},
		{"http3.connection.error_direction", "Direction", 1},
	} {
		spec := spec
		b := displayCustom("http3", spec.name, "Observed connection violation; not current packet validity or inferred peer closure", DisplayUnsigned, spec.bits, "derived", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
			m := e.Session
			if e.nativeQUICObservation {
				m = e.semanticSession
			}
			if fault, ok := m["HTTP3 Connection Error"].(map[string]any); ok {
				emit(fault[spec.key])
			}
		})
		b.protocols = "|quic|http3|"
		out = append(out, b)
	}
	for _, spec := range []struct {
		name, key string
		typ       DisplayFieldType
	}{
		{"http3.wire_only", "HTTP3 Wire Only", DisplayBoolean},
		{"http3.wire_observation", "HTTP3 Wire Observation", DisplayString},
	} {
		spec := spec
		out = append(out, displayCustom("http3", spec.name, "Known stream byte observation; does not certify message validity or replay application frames", spec.typ, 0, "derived", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
			m := e.Session
			if e.nativeQUICObservation {
				m = e.semanticSession
			}
			emit(m[spec.key])
		}))
	}
	for _, spec := range []struct {
		name, key string
		typ       DisplayFieldType
		bits      int
	}{
		{"http3.tunnel.error_code", "Error Code", DisplayUnsigned, 62},
		{"http3.tunnel.frame_type", "Frame Type Value", DisplayUnsigned, 62},
		{"http3.tunnel.frame_pdu", "Frame PDU ID", DisplayUnsigned, 64},
		{"http3.tunnel.observed_in_pdu", "Observed In PDU ID", DisplayUnsigned, 64},
		{"http3.tunnel.streamid", "Stream ID", DisplayUnsigned, 62},
		{"http3.tunnel.direction", "Direction", DisplayUnsigned, 1},
		{"http3.tunnel.frame_offset", "Frame Offset", DisplayUnsigned, 62},
		{"http3.tunnel.error_name", "Error Name", DisplayString, 0},
		{"http3.tunnel.verdict", "Observation Verdict", DisplayString, 0},
	} {
		spec := spec
		b := displayCustom("http3", spec.name, "Observed CONNECT frame-type violation and later context; not ciphertext offsets or inferred peer closure", spec.typ, spec.bits, "context", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
			if !e.nativeQUICObservation || e.semanticSession["Authentication Verified"] != true {
				return
			}
			for _, kind := range []string{"HTTP3 Tunnel Observations", "HTTP3 Resolved Tunnel Observations"} {
				p.maps(e.semanticSession[kind], func(m map[string]any) {
					if m["Ambiguous"] != true {
						emit(m[spec.key])
					}
				})
			}
		})
		b.protocols = "|quic|http3|"
		out = append(out, b)
	}
	for _, f := range []struct {
		name, label, key string
		typ              DisplayFieldType
		bits             int
		origin           string
	}{
		{"wcf.record_type", "MC-NMF record type", "Record Type", DisplayUnsigned, 8, "pdu"},
		{"wcf.record_name", "MC-NMF record name", "Record Name", DisplayString, 0, "context"},
		{"wcf.major_version", "MC-NMF major version", "Major Version", DisplayUnsigned, 8, "pdu"},
		{"wcf.minor_version", "MC-NMF minor version", "Minor Version", DisplayUnsigned, 8, "pdu"},
		{"wcf.mode", "MC-NMF communication mode", "Mode", DisplayUnsigned, 8, "pdu"},
		{"wcf.via", "MC-NMF Via URI", "Via", DisplayString, 0, "pdu"},
		{"wcf.via_length", "MC-NMF Via byte length", "Via Length", DisplayUnsigned, 31, "pdu"},
		{"wcf.encoding", "MC-NMF envelope encoding", "Encoding", DisplayUnsigned, 8, "pdu"},
		{"wcf.extensible_encoding", "MC-NMF extensible encoding MIME type", "Encoding Type", DisplayString, 0, "pdu"},
		{"wcf.extensible_encoding_length", "MC-NMF extensible encoding byte length", "Encoding Length", DisplayUnsigned, 31, "pdu"},
		{"wcf.upgrade_protocol", "MC-NMF requested upgrade protocol", "Upgrade Protocol", DisplayString, 0, "pdu"},
		{"wcf.upgrade_length", "MC-NMF upgrade protocol byte length", "Upgrade Length", DisplayUnsigned, 31, "pdu"},
		{"wcf.fault", "MC-NMF receiver fault", "Fault", DisplayString, 0, "pdu"},
		{"wcf.fault_length", "MC-NMF fault byte length", "Fault Length", DisplayUnsigned, 31, "pdu"},
		{"wcf.terminator", "MC-NMF unsized envelope terminator", "Terminator", DisplayUnsigned, 8, "pdu"},
		{"wcf.chunk_count", "Observed MC-NMF envelope chunks", "Chunk Count", DisplayUnsigned, 64, "derived"},
		{"wcf.encoding_name", "MC-NMF envelope encoding name", "Encoding Name", DisplayString, 0, "context"},
		{"wcf.envelope_kind", "MC-NMF envelope record kind", "Envelope Kind", DisplayString, 0, "context"},
		{"wcf.envelope_sequence", "Observed MC-NMF envelope ordinal", "Envelope Sequence", DisplayUnsigned, 64, "derived"},
		{"wcf.declared_length", "MC-NMF declared envelope length", "Declared Length", DisplayUnsigned, 64, "pdu"},
		{"wcf.payload_length", "MC-NMF opaque envelope bytes", "Payload Length", DisplayUnsigned, 64, "derived"},
		{"wcf.payload_sha256", "MC-NMF opaque envelope SHA-256", "Envelope Body SHA256", DisplayString, 0, "derived"},
		{"wcf.envelope_opaque", "MC-NMF envelope body remains opaque", "Envelope Body Opaque", DisplayBoolean, 0, "context"},
		{"wcf.role", "MC-NMF observed role", "Role", DisplayString, 0, "context"},
	} {
		b := displayRoot("wcf", f.name, f.label, f.typ, f.bits, f.origin, f.key)
		b.protocols = "|wcf|"
		if f.origin == "pdu" {
			key := f.key
			rangeKey := key
			if key == "Declared Length" {
				rangeKey = "Envelope Length"
			}
			b.custom = func(e *ProtocolEvent, emit func(any), _ *displayProjection) {
				// Legacy Session contains cached context too. Only a current
				// exact record's own span can publish a literal record alias.
				if e.nativeDiagnosticError == "" && e.displayPDUFieldRange(rangeKey) != nil {
					emit(e.Session[key])
				}
			}
		}
		switch f.key {
		case "Declared Length":
			b.rangeKey = "Envelope Length"
		}
		out = append(out, b)
	}
	for _, f := range []struct {
		name, key string
		typ       DisplayFieldType
		bits      int
	}{
		{"wcf.context.mode", "Mode", DisplayUnsigned, 8},
		{"wcf.context.via", "Via", DisplayString, 0},
		{"wcf.context.encoding", "Encoding", DisplayUnsigned, 8},
		{"wcf.context.version", "Version", DisplayString, 0},
		{"wcf.observed_session", "Observed Session Index", DisplayUnsigned, 64},
		{"wcf.context_ready_after_pdu", "Context Ready After PDU", DisplayUnsigned, 64},
	} {
		b := displayRoot("wcf", f.name, "Observed MC-NMF "+f.key, f.typ, f.bits, "context", f.key)
		if f.name == "wcf.observed_session" {
			b.descriptor.Origin = "derived"
		}
		out = append(out, b)
	}
	for _, f := range []struct {
		name, label, key string
		typ              DisplayFieldType
		bits             int
		origin           string
	}{
		{"cldap.message_id", "CLDAP message ID", "Message ID", DisplayUnsigned, 64, "context"},
		{"cldap.message_count", "CLDAP messages in this UDP datagram", "Message Count", DisplayUnsigned, 32, "derived"},
		{"cldap.operation", "CLDAP protocol operation tag", "Operation", DisplayUnsigned, 8, "context"},
		{"cldap.operation_name", "CLDAP protocol operation", "Message Name", DisplayString, 0, "context"},
		{"cldap.base_object", "CLDAP SearchRequest base object", "Base Object", DisplayString, 0, "context"},
		{"cldap.scope", "CLDAP SearchRequest scope", "Scope", DisplayUnsigned, 8, "context"},
		{"cldap.filter_present_attribute", "CLDAP present-filter attribute", "Present Attribute", DisplayString, 0, "context"},
		{"cldap.result_code", "Observed CLDAP SearchResultDone result code", "Result Code", DisplayUnsigned, 64, "context"},
		{"cldap.response_opaque", "CLDAP response body remains opaque", "Response Body Opaque", DisplayBoolean, 0, "context"},
	} {
		b := displayRoot("cldap", f.name, f.label, f.typ, f.bits, f.origin, f.key)
		b.protocols = "|cldap|"
		if f.name == "cldap.base_object" {
			b.descriptor.AllowEmpty = true
		}
		out = append(out, b)
	}
	b = displayCustom("cldap", "cldap.attribute", "CLDAP requested attributes", DisplayString, 0, "context", func(e *ProtocolEvent, emit func(any), p *displayProjection) {
		switch attributes := e.Session["Requested Attributes"].(type) {
		case []string:
			for _, attribute := range attributes {
				emit(attribute)
			}
		case []any:
			for _, attribute := range attributes {
				emit(attribute)
			}
		}
	})
	b.protocols = "|cldap|"
	out = append(out, b)
	out = append(out, nativeNetworkDisplayBindings()...)
	out = append(out, nativeMLDDisplayBindings()...)
	out = append(out, nativeIGMPDisplayBindings()...)
	out = append(out, wiresharkExtendedDisplayBindings()...)
	sort.Slice(out, func(i, j int) bool { return out[i].descriptor.Name < out[j].descriptor.Name })
	seen := map[string]bool{}
	for i, b := range out {
		out[i].descriptor.Values = displayFieldEnums(b.descriptor.Name)
		if scopes := strings.Split(strings.Trim(b.protocols, "|"), "|"); len(scopes) > 1 {
			out[i].descriptor.Protocols = scopes
		}
		if b.descriptor.Name == "" || seen[b.descriptor.Name] {
			panic("duplicate or empty display field registration")
		}
		seen[b.descriptor.Name] = true
	}
	return out
}

// Prefer transport-attached application frames over their duplicated root
// summary; QPACK-resumed sections retain their original application stream.
func displayHTTP3FrameValues(e *ProtocolEvent, p *displayProjection, visit func(map[string]any)) {
	found := false
	p.maps(e.Session["Frames"], func(fr map[string]any) {
		p.maps(fr["HTTP3 Frames"], func(app map[string]any) { found = true; visit(app) })
	})
	p.maps(e.Session["QPACK Resumed Streams"], func(resumed map[string]any) {
		p.maps(resumed["HTTP3 Frames"], func(app map[string]any) { found = true; visit(app) })
	})
	if !found {
		p.maps(e.Session["HTTP3 Frames"], visit)
	}
}

func cloneDisplayFieldDescriptor(d DisplayFieldDescriptor) DisplayFieldDescriptor {
	d.Values = append([]DisplayFieldEnum(nil), d.Values...)
	d.Protocols = append([]string(nil), d.Protocols...)
	return d
}

var displayFieldBindings = buildDisplayFieldBindings()
var displayEventFieldBindings = func() []displayFieldBinding {
	var bindings []displayFieldBinding
	for _, b := range displayFieldBindings {
		if b.descriptor.Origin == "event" && b.protocols == "" {
			bindings = append(bindings, b)
		}
	}
	return bindings
}()
var displayFieldIndex = func() map[string]int {
	m := make(map[string]int, len(displayFieldBindings))
	for i, b := range displayFieldBindings {
		m[b.descriptor.Name] = i
	}
	return m
}()

func RegisteredDisplayFields() []DisplayFieldDescriptor {
	out := make([]DisplayFieldDescriptor, len(displayFieldBindings))
	for i, b := range displayFieldBindings {
		out[i] = cloneDisplayFieldDescriptor(b.descriptor)
	}
	return out
}

func LookupDisplayField(name string) (DisplayFieldDescriptor, bool) {
	i, ok := displayFieldIndex[name]
	if !ok {
		return DisplayFieldDescriptor{}, false
	}
	return cloneDisplayFieldDescriptor(displayFieldBindings[i].descriptor), true
}

// DisplayFields is the compatibility map projection of the same registration
// consumed by the typed filter compiler and exported occurrence snapshots.
func (e *ProtocolEvent) DisplayFields() map[string][]any {
	return e.DisplayFieldValues().FieldMap()
}

func (e *ProtocolEvent) DisplayFieldValues() DisplayFieldSnapshot {
	s := DisplayFieldSnapshot{SchemaVersion: DisplayFieldSchemaVersion, Values: []DisplayFieldValue{}}
	if e == nil {
		return s
	}
	if n := e.nativeNetworkFields; n != nil && n.frozen {
		owned := *e
		owned.Protocol, owned.Status, owned.Completeness = n.protocol, n.status, n.completeness
		owned.ID, owned.FlowID, owned.Length, owned.Domain = n.id, n.flow, n.length, n.domain
		owned.Source, owned.Destination, owned.SourceBytes = n.source, n.destination, cloneNativeNetworkSource(n.bytes)
		owned.Session = e.semanticSession
		e = &owned
	}
	if e.nativeQUICObservation {
		// Decode and field queries share the captured private context. Public
		// aliases and Session maps must not invent or retarget HTTP3/DoQ facts.
		owned := *e
		owned.Protocol, owned.Session = "quic", e.semanticSession
		if e.nativeQUICApplication == 1 || owned.Session["HTTP3"] == true {
			owned.Protocol = "http3"
		}
		if e.nativeQUICApplication == 2 || owned.Session["DoQ"] == true {
			owned.Protocol = "doq"
		}
		e = &owned
	}
	if e.nativeWCF != nil {
		owned := *e
		owned.Protocol, owned.Status, owned.Session = "wcf", e.nativeWCF.Status, e.semanticSession
		e = &owned
	}
	if e.nativeSSHObservation || e.nativeIMAPObservation || e.nativeDCERPCObservation || e.nativeTLSObservation || e.nativeESPObservation {
		owned := *e
		owned.Protocol, owned.Session = "ssh", e.semanticSession
		if e.nativeIMAPObservation {
			owned.Protocol = "imap"
		}
		if e.nativeESPObservation {
			owned.Protocol = "esp"
			owned.Status = "limited"
		}
		if e.nativeDCERPCObservation {
			owned.Protocol = "dcerpc"
		}
		if e.nativeTLSObservation {
			// TLS owns its complete wire observation and passive context in
			// semanticFields, as Decode/GetFields do. semanticSession is for
			// codecs which keep rule fields separate from connection context.
			owned.Protocol, owned.Session = "tls", e.semanticFields
		}
		if e.sessionError != nil {
			owned.Status, _ = classifySessionError(e.sessionError)
		}
		e = &owned
	} else if (e.nativeSessionMessage || e.Protocol == "ssh" && e.ownedRuleEnvelope) && e.semanticSession != nil {
		owned := *e
		owned.Session = e.semanticSession
		e = &owned
	}
	s.PDU, s.Source, s.Completeness = e.ID, e.SourceBytes, e.Completeness
	if e.nativeFieldsIncomplete {
		s.Incomplete = true
		// Field coverage and the wire outcome are different facts. Preserve the
		// former after finalizeEvidence changes event completeness to malformed
		// or context-required; do not misreport it as a projection/type failure.
		if s.Completeness != "evicted" {
			s.Completeness = "limited"
		}
	}
	if e.SourceBytes.CompletedIn != nil {
		owned := *e.SourceBytes.CompletedIn
		s.Source.CompletedIn = &owned
	}
	s.Source.ParentPDUs = append([]uint64(nil), e.SourceBytes.ParentPDUs...)
	s.Source.PacketRefs = append([]PacketReference(nil), e.SourceBytes.PacketRefs...)
	p := &displayProjection{snapshot: &s, remaining: maxDisplayFieldValues * 4}
	bindings := displayFieldBindings
	if e.Protocol == "" {
		bindings = displayEventFieldBindings
	}
	// Reserve event facts before spending the projection budget on PDU arrays.
	for _, origin := range []string{"event", "protocol"} {
		for _, b := range bindings {
			if (b.descriptor.Origin == "event") != (origin == "event") {
				continue
			}
			if b.protocols != "" && !strings.Contains(b.protocols, "|"+e.Protocol+"|") {
				continue
			}
			ordinal := -1
			emit := func(value any) {
				ordinal++
				if value == nil || value == "" && !b.descriptor.AllowEmpty {
					return
				}
				if b.descriptor.Name == "tls.version" || b.descriptor.Name == "tls.handshake.ciphersuite" {
					if v, ok := displayUint(value); ok && v == 0 {
						return
					}
				}
				v, ok := normalizeDisplayValue(value, b.descriptor)
				if !ok {
					s.Incomplete = true
					return
				}
				if len(s.Values) >= maxDisplayFieldValues {
					s.Truncated = true
					return
				}
				item := DisplayFieldValue{Name: b.descriptor.Name, Value: v, Origin: b.descriptor.Origin}
				if b.descriptor.Type == DisplayUnsigned && b.descriptor.Bits > 53 {
					item.ExactValue = strconv.FormatUint(v.(uint64), 10)
				}
				if b.descriptor.Origin == "pdu" {
					if b.rangeFor != nil {
						item.Range = b.rangeFor(e, ordinal)
					} else {
						item.Range = e.displayPDUFieldRange(b.rangeKey)
					}
				}
				s.Values = append(s.Values, item)
			}
			if b.custom != nil {
				b.custom(e, emit, p)
			} else {
				p.walk(e.Session, b.path, emit)
			}
		}
	}

	return s
}

func displayHTTP3LateMessage(e *ProtocolEvent, p *displayProjection, visit func(map[string]any)) {
	for _, kind := range []string{"HTTP3 Late Associations", "HTTP3 Resolved Associations"} {
		p.maps(e.Session[kind], func(link map[string]any) {
			if link["Ambiguous"] == true {
				return
			}
			if m, ok := link["Response Message Revalidation"].(map[string]any); ok {
				visit(m)
			}
		})
	}
}

func normalizeDisplayValue(value any, d DisplayFieldDescriptor) (any, bool) {
	if value == nil {
		return nil, false
	}
	switch d.Type {
	case DisplayString:
		v, ok := value.(string)
		return v, ok && (v != "" || d.AllowEmpty) && utf8.ValidString(v)
	case DisplayBoolean:
		v, ok := value.(bool)
		return v, ok
	case DisplayAddress:
		v, ok := value.(string)
		if !ok {
			return nil, false
		}
		a, err := netip.ParseAddr(v)
		if err != nil {
			return nil, false
		}
		if d.Bits == 128 {
			// A literal IPv6 wire field must retain all 128 bits, including
			// mapped addresses; generic endpoint fields still use Unmap.
			return a.String(), a.Is6()
		}
		if d.Bits == 32 && !a.Unmap().Is4() {
			return nil, false
		}
		return a.Unmap().String(), true
	case DisplayUnsigned:
		v, ok := displayUint(value)
		if !ok || d.Bits < 64 && v >= uint64(1)<<d.Bits {
			return nil, false
		}
		return v, true
	}
	return nil, false
}

func displayUint(value any) (uint64, bool) {
	switch v := value.(type) {
	case uint64:
		return v, true
	case uint:
		return uint64(v), true
	case uint32:
		return uint64(v), true
	case uint16:
		return uint64(v), true
	case uint8:
		return uint64(v), true
	case int:
		return uint64(v), v >= 0
	case int64:
		return uint64(v), v >= 0
	case int32:
		return uint64(v), v >= 0
	case int16:
		return uint64(v), v >= 0
	case int8:
		return uint64(v), v >= 0
	case float64:
		// JSON users must retain json.Number for larger integers. A rounded
		// float is not evidence of an exact 64-bit protocol value.
		return uint64(v), v >= 0 && v <= 1<<53-1 && math.Trunc(v) == v
	case json.Number:
		n, err := strconv.ParseUint(string(v), 10, 64)
		return n, err == nil
	case string:
		n, err := strconv.ParseUint(v, 10, 64)
		return n, err == nil
	}
	return 0, false
}

type displayProjection struct {
	kerberosFacts  map[string]any
	kerberosLoaded bool
	snapshot       *DisplayFieldSnapshot
	remaining      int
	// One bounded traversal per event, rather than spending the graph budget
	// again for every registered information-element alias.
	netflowV9ByType map[uint64][]map[string]any
}

func (p *displayProjection) spend() bool {
	if p.remaining <= 0 {
		p.snapshot.Truncated = true
		return false
	}
	p.remaining--
	return true
}

func (p *displayProjection) walk(value any, path []string, emit func(any)) {
	if !p.spend() {
		return
	}
	if len(path) == 0 {
		emit(value)
		return
	}
	if path[0] == "*" {
		p.maps(value, func(m map[string]any) { p.walk(m, path[1:], emit) })
		return
	}
	if m, ok := value.(map[string]any); ok {
		p.walk(m[path[0]], path[1:], emit)
	}
}

func (p *displayProjection) maps(value any, fn func(map[string]any)) {
	switch v := value.(type) {
	case []map[string]any:
		for _, m := range v {
			if !p.spend() {
				return
			}
			fn(m)
		}
	case []any:
		for _, item := range v {
			if !p.spend() {
				return
			}
			if m, ok := item.(map[string]any); ok {
				fn(m)
			}
		}
	}
}

func displayHTTPValues(e *ProtocolEvent, request bool, emit func(any), p *displayProjection) {
	// A private framing refusal is not an admitted HTTP message. Opaque
	// continuation bytes may themselves contain a full-looking request or
	// response line; publishing aliases from them would invent a boundary.
	if e.nativeDiagnosticError != "" {
		return
	}
	if e.nativeHTTPHeaderObservation {
		// Header-only queries use the accepted literal snapshot, including
		// after public Raw/Fields/Session edits. This is header evidence only,
		// including an incomplete body with an observed request method.
		if !request {
			emit(e.semanticFields["Status Code"])
		}
		return
	}
	header := ":status"
	if request {
		header = ":method"
	}
	headers := func(value any) {
		p.maps(value, func(h map[string]any) {
			if h["Name"] == header {
				emit(h["Value"])
			}
		})
	}
	if e.Protocol == "http3" {
		// QPACK encoder data can complete a different stream's blocked field
		// section. Project that newly decoded section once, like frame scalars,
		// without copying cached method/status into subsequent wire observations.
		displayHTTP3FrameValues(e, p, func(f map[string]any) { headers(f["Headers"]) })
		return
	}
	if _, h2 := e.Session["Stream ID"]; h2 {
		headers(e.Session["Headers"])
		return
	}
	if e.Protocol != "http" && e.Protocol != "doh" && e.Protocol != "ipp" {
		return
	}
	// Read only an already-admitted HTTP/1 PDU's start line. No re-dissection,
	// heuristic port lookup or interpretation of HTTP/2 frame bytes occurs here.
	line := e.Raw[:min(len(e.Raw), 8192)]
	if at := strings.IndexByte(string(line), '\n'); at >= 0 {
		line = line[:at]
	}
	parts := strings.SplitN(string(line), " ", 3)
	if len(parts) < 2 {
		return
	}
	if strings.HasPrefix(parts[0], "HTTP/") {
		if !request {
			emit(parts[1])
		}
	} else if request {
		emit(parts[0])
	}
}

func (e *ProtocolEvent) displayPDUFieldRange(key string) *DisplayFieldRange {
	if e.nativeWCF != nil && !e.NativeWCFWireMatches() {
		return nil
	}
	if e.nativeTLSObservation {
		return e.displayTLSRecordHeaderRange(key)
	}
	if f, ok := e.ownedNativeNetworkField(key); ok {
		span := f.span
		return &span
	}
	if key == "" {
		return nil
	}
	m := e.Session
	if e.nativeQUICObservation || e.nativeESPObservation {
		m = e.semanticSession
	}
	return e.displayRowRange(m, key)
}

func (e *ProtocolEvent) displayRangeLimit() int {
	return max(len(e.Raw), e.storedWireLength)
}

func (e *ProtocolEvent) displayRowRange(m map[string]any, key string) *DisplayFieldRange {
	ranges, _ := m["Wire Field Ranges"].(map[string]any)
	span, _ := ranges[key].([]any)
	if len(span) != 2 {
		return nil
	}
	lo, ok := displayUint(span[0])
	hi, ok2 := displayUint(span[1])
	if !ok || !ok2 || hi < lo || hi > uint64(e.displayRangeLimit()) {
		return nil
	}
	return &DisplayFieldRange{Offset: int(lo), Length: int(hi - lo)}
}

// Native TLS already freezes literal record words, including on codec refusals.
// Publish their occurrence spans without adding metadata to the established
// GetFields tree. Public edits cannot grant spans to a different visible header;
// negotiated values and authenticated inner types have separate provenance.
func (e *ProtocolEvent) displayTLSRecordHeaderRange(key string) *DisplayFieldRange {
	if len(e.Raw) < 5 || e.semanticFields == nil {
		return nil
	}
	typ, typeOK := displayUint(e.semanticFields["Record Type"])
	version, versionOK := displayUint(e.semanticFields["Record Version"])
	length, lengthOK := displayUint(e.semanticFields["Record Length"])
	if !typeOK || !versionOK || !lengthOK || typ != uint64(e.Raw[0]) ||
		version != uint64(binary.BigEndian.Uint16(e.Raw[1:3])) ||
		length != uint64(binary.BigEndian.Uint16(e.Raw[3:5])) || length+5 != uint64(e.displayRangeLimit()) {
		return nil
	}
	switch key {
	case "Record Type":
		return &DisplayFieldRange{Offset: 0, Length: 1}
	case "Record Version":
		return &DisplayFieldRange{Offset: 1, Length: 2}
	case "Record Length":
		return &DisplayFieldRange{Offset: 3, Length: 2}
	default:
		return nil
	}
}

func validateDisplayFieldLiteral(d DisplayFieldDescriptor, op string, token filterToken) (any, error) {
	fail := func() (any, error) {
		return nil, fmt.Errorf("display field %s (%s) does not support %s %q", d.Name, d.Type, op, token.s)
	}
	if op == "in" {
		if d.Type != DisplayAddress {
			return fail()
		}
		p, err := netip.ParsePrefix(token.s)
		if err != nil {
			return fail()
		}
		if d.Bits == 128 && !p.Addr().Is6() {
			return fail()
		}
		if d.Bits == 32 && (!p.Addr().Unmap().Is4() || p.Addr().Is4In6() && p.Bits() < 96) {
			return fail()
		}
		if d.Bits != 128 && p.Addr().Is4In6() && p.Bits() >= 96 {
			p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
		}
		return p.Masked(), nil
	}
	if op == "contains" {
		if d.Type != DisplayString {
			return fail()
		}
		return token.s, nil
	}
	if (d.Type == DisplayBoolean || d.Type == DisplayAddress) && op != "==" && op != "!=" {
		return fail()
	}
	switch d.Type {
	case DisplayUnsigned:
		if token.quoted {
			return fail()
		}
		base := 10
		if strings.HasPrefix(token.s, "0x") || strings.HasPrefix(token.s, "0X") {
			base = 0
		}
		v, err := strconv.ParseUint(token.s, base, d.Bits)
		if err != nil {
			return fail()
		}
		return v, nil
	case DisplayBoolean:
		if token.quoted || token.s != "true" && token.s != "false" {
			return fail()
		}
		return token.s == "true", nil
	case DisplayAddress:
		a, err := netip.ParseAddr(token.s)
		if err != nil {
			return fail()
		}
		if d.Bits == 32 && !a.Unmap().Is4() {
			return fail()
		}
		if d.Bits == 128 {
			if !a.Is6() {
				return fail()
			}
			return a, nil
		}
		return a.Unmap(), nil
	case DisplayString:
		return token.s, nil
	}
	return fail()
}

func displayFieldEnums(name string) []DisplayFieldEnum {
	switch name {
	case "wg.type":
		return []DisplayFieldEnum{{1, "Handshake Initiation"}, {2, "Handshake Response"}, {3, "Cookie Reply"}, {4, "Transport Data"}}
	case "tls.record.content_type", "tls.record.wire_type":
		return []DisplayFieldEnum{{20, "Change Cipher Spec"}, {21, "Alert"}, {22, "Handshake"}, {23, "Application Data"}}
	case "tls.record.opaque_type":
		return []DisplayFieldEnum{{23, "TLS 1.3 opaque encrypted record"}}
	case "isakmp.exchangetype":
		return []DisplayFieldEnum{{34, "IKE_SA_INIT"}, {35, "IKE_AUTH"}, {36, "CREATE_CHILD_SA"}, {37, "INFORMATIONAL"}}
	case "rip.command", "ripng.cmd":
		return []DisplayFieldEnum{{1, "Request"}, {2, "Response"}}
	case "telnet.command":
		return []DisplayFieldEnum{{250, "Subnegotiation"}, {251, "WILL"}, {252, "WONT"}, {253, "DO"}, {254, "DONT"}, {255, "Escaped IAC"}}
	case "nbss.type":
		return []DisplayFieldEnum{{129, "Session Request"}, {130, "Positive Session Response"}, {131, "Negative Session Response"}, {132, "Retarget Session Response"}, {133, "Session Keepalive"}}
	case "cldap.operation":
		return []DisplayFieldEnum{
			{0x63, "Search Request"},
			{0x64, "Search Result Entry"},
			{0x65, "Search Result Done"},
			{0x73, "Search Result Reference"},
		}
	case "cldap.scope":
		return []DisplayFieldEnum{{0, "Base Object"}, {1, "Single Level"}, {2, "Whole Subtree"}}
	case "wcf.record_type":
		return []DisplayFieldEnum{
			{0x00, "Version"},
			{0x01, "Mode"},
			{0x02, "Via"},
			{0x03, "Known Encoding"},
			{0x04, "Extensible Encoding"},
			{0x05, "Unsized Envelope"},
			{0x06, "Sized Envelope"},
			{0x07, "End"},
			{0x08, "Fault"},
			{0x09, "Upgrade Request"},
			{0x0a, "Upgrade Response"},
			{0x0b, "Preamble Ack"},
			{0x0c, "Preamble End"},
		}
	}
	return nil
}

func (s DisplayFieldSnapshot) FieldMap() map[string][]any {
	m := map[string][]any{}
	for _, v := range s.Values {
		value := v.Value
		if d, ok := LookupDisplayField(v.Name); ok && d.Type == DisplayUnsigned && d.Bits > 53 && v.ExactValue != "" {
			if n, err := strconv.ParseUint(v.ExactValue, 10, d.Bits); err == nil {
				value = n
			}
		}
		m[v.Name] = append(m[v.Name], value)
	}
	return m
}
