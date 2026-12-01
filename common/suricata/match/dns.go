package match

import (
	"encoding/binary"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
)

// DNSBufferProvider exposes a pre-decoded DNS message (for example framed from
// a TCP port 53 stream) so StatefulEngine can parse once per message and share
// it across prefiltering and candidate DNS rule evaluation.
type DNSBufferProvider struct {
	dns *layers.DNS
	raw []byte
}

// DNS returns the decoded gopacket DNS layer.
func (p *DNSBufferProvider) DNS() *layers.DNS {
	if p == nil {
		return nil
	}
	return p.dns
}

// TCPDNSMessageFraming frames a RFC 1035/7766 2-byte length-prefixed DNS
// message in payload. It returns (totalConsumed, dnsWireBytes, true) when a
// complete plausible DNS message is present, and permanentlyInvalid=true when
// the header at offset 0 cannot ever form a valid DNS-over-TCP message.
func TCPDNSMessageFraming(payload []byte) (msgLen int, wire []byte, complete bool, invalid bool) {
	if len(payload) < 14 {
		return 0, nil, false, false
	}
	n := int(binary.BigEndian.Uint16(payload[0:2]))
	if n < 12 {
		return 0, nil, false, true
	}
	hdr := payload[2:]
	opcode := (hdr[2] >> 3) & 0x0f
	qdCount := binary.BigEndian.Uint16(hdr[4:6])
	if opcode > 5 || qdCount == 0 || qdCount > 64 {
		return 0, nil, false, true
	}
	total := 2 + n
	if total > len(payload) {
		return 0, nil, false, false
	}
	return total, payload[2:total], true, false
}

// ParseTCPDNSMessage decodes a wire DNS message (without the 2-byte TCP
// length prefix) into a DNSBufferProvider.
func ParseTCPDNSMessage(wire []byte) *DNSBufferProvider {
	if len(wire) < 12 {
		return nil
	}
	var dns layers.DNS
	if err := dns.DecodeFromBytes(wire, gopacket.NilDecodeFeedback); err != nil {
		return nil
	}
	if len(dns.Questions) == 0 {
		return nil
	}
	for _, q := range dns.Questions {
		switch q.Class {
		case layers.DNSClassIN, layers.DNSClassCS, layers.DNSClassCH, layers.DNSClassHS, layers.DNSClassAny, 254:
		default:
			return nil
		}
	}
	return &DNSBufferProvider{dns: &dns, raw: wire}
}

// ExtractDNSQueryName extracts the primary DNS query name, raw DNS layer bytes,
// QR response flag, and presence flag from a decoded packet.
func ExtractDNSQueryName(pk gopacket.Packet) (queryName []byte, rawDNS []byte, isResponse bool, ok bool) {
	dns := dnsLayer(pk)
	if dns == nil {
		return nil, nil, false, false
	}
	if len(dns.Questions) > 0 {
		queryName = dns.Questions[0].Name
	}
	return queryName, dns.LayerContents(), dns.QR, true
}

func dnsLayer(pk gopacket.Packet) *layers.DNS {
	if pk == nil {
		return nil
	}
	dns, _ := pk.Layer(layers.LayerTypeDNS).(*layers.DNS)
	return dns
}

func dnsParser(c *matchContext) error {
	if c.sharedDNS != nil && c.sharedDNS.dns != nil {
		c.dns = c.sharedDNS.dns
		raw := c.sharedDNS.raw
		c.SetBufferProvider(func(mdf modifier.Modifier) []byte {
			if mdf == modifier.Default {
				return raw
			}
			return nil
		})
		return nil
	}
	dns := dnsLayer(c.PK)
	if dns != nil {
		c.dns = dns
		c.SetBufferProvider(func(mdf modifier.Modifier) []byte {
			if mdf == modifier.Default {
				return dns.LayerContents()
			}
			return nil
		})
		return nil
	}
	if len(c.overridePayload) > 0 {
		if provider := ParseTCPDNSMessage(c.overridePayload); provider != nil && provider.dns != nil {
			c.dns = provider.dns
			raw := provider.raw
			c.SetBufferProvider(func(mdf modifier.Modifier) []byte {
				if mdf == modifier.Default {
					return raw
				}
				return nil
			})
			return nil
		}
	}
	c.Reject()
	return nil
}

func dnsMatcher(c *matchContext) error {
	if !c.Must(c.Rule.ContentRuleConfig != nil) {
		return nil
	}

	dns := c.dns
	config := c.Rule.ContentRuleConfig.DNS
	if config == nil {
		return nil
	}
	if config.OpcodeSet && !c.Must(negIf(config.OpcodeNegative, int(dns.OpCode) == config.Opcode)) {
		return nil
	}
	if config.RCode != nil && !c.Must(config.RCode.Match(int(dns.ResponseCode))) {
		return nil
	}
	if config.RRType != nil {
		matched := false
		for _, question := range dns.Questions {
			matched = matched || config.RRType.Match(int(question.Type))
		}
		for _, records := range [][]layers.DNSResourceRecord{dns.Answers, dns.Authorities, dns.Additionals} {
			for _, record := range records {
				matched = matched || config.RRType.Match(int(record.Type))
			}
		}
		if !c.Must(matched) {
			return nil
		}
	}
	return nil
}
